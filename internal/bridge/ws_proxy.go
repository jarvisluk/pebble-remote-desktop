package bridge

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/desktop/mediaqueue"
	desktopv2 "github.com/jarvisluk/pebble-kit/desktop/v2"
	"github.com/jarvisluk/pebble-kit/desktop/v2splice"
	"github.com/jarvisluk/pebble-kit/desktop/v2wire"
)

const (
	wsProxyReadLimitBytes = 16 << 20 // 16 MiB (accommodates 4K IDR frames & large clipboard syncs)
	wsProxyMaxPooledBytes = 4 << 20  // Do not retain oversized buffers in sync.Pool
	wsProxyInitBufBytes   = 64 << 10 // 64 KiB initial pooled frame buffer

	wsProxyVideoDeltaCap    = mediaqueue.DefaultMaxQueuedDeltas // 2; single source of truth from pebble-kit/desktop/mediaqueue
	wsProxyVideoMaxFrameAge = mediaqueue.DefaultMaxFrameAge     // 80ms; prevents stale P-frame bufferbloat
	wsProxyVideoPriorityCap = 256                               // Text control/handshake/pong messages on video WS
	wsProxyControlQueueCap  = 512                               // HID + control messages on control WS
	wsProxyAudioQueueCap    = 8                                 // ~160ms of 20ms PCM packets; drop-oldest under backpressure

	wsProxyVideoWriteTimeout   = 5 * time.Second
	wsProxyControlWriteTimeout = 3 * time.Second
	wsProxyAudioWriteTimeout   = 2 * time.Second
	wsProxyDialTimeout         = 10 * time.Second

	wsProxyKeepaliveInterval   = 20 * time.Second
	wsProxyPingTimeout         = 10 * time.Second
	wsProxyPLIMinInterval      = mediaqueue.DefaultPLICooldown // 250ms
	wsProxyCongestionCooldown  = v2splice.DefaultCongestionCooldown
	wsProxySmallInitBufBytes   = 2 * 1024
	wsProxySmallMaxPooledBytes = 16 * 1024
)

var (
	wsVideoFrameBufPool = sync.Pool{
		New: func() any {
			select {
			case raw := <-wsVideoRawChan:
				return bytes.NewBuffer(raw[:0])
			default:
				return bytes.NewBuffer(make([]byte, 0, wsProxyInitBufBytes))
			}
		},
	}

	wsSmallFrameBufPool = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, wsProxySmallInitBufBytes))
		},
	}

	// wsVideoRawChan recycles video frame backing slices inline in the channel
	// buffer (zero heap allocation on send/receive, avoiding per-frame
	// bytes.NewBuffer wrapper allocations on forwarded >=2 KiB video frames).
	wsVideoRawChan = make(chan []byte, 64)

	// wsSmallRawChan recycles small (2 KiB..16 KiB) detached video frame slices
	// so tiny keyframes / delta P-frames avoid per-frame make([]byte) allocations
	// while still releasing 64 KiB reader buffers immediately.
	wsSmallRawChan = make(chan []byte, 64)

	pliRequestPayload = v2wire.PLIRequestJSON
)

type wsWriteDeadline struct {
	timer *time.Timer
}

func (d *wsWriteDeadline) arm(timeout time.Duration, onExpire func()) {
	if d.timer == nil {
		d.timer = time.AfterFunc(timeout, onExpire)
		return
	}
	d.timer.Reset(timeout)
}

func (d *wsWriteDeadline) disarm() {
	if d.timer != nil {
		d.timer.Stop()
	}
}

func acquireWSFrameBuf() *bytes.Buffer {
	buf := wsVideoFrameBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func acquireWSSmallFrameBuf() *bytes.Buffer {
	buf := wsSmallFrameBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func acquireWSFrameBufForKind(kind wsProxyStreamKind) *bytes.Buffer {
	if kind == wsProxyKindControl || kind == wsProxyKindAudio {
		return acquireWSSmallFrameBuf()
	}
	return acquireWSFrameBuf()
}

func releaseWSFrameBuf(buf *bytes.Buffer) {
	if buf == nil {
		return
	}
	capBytes := buf.Cap()
	if capBytes <= wsProxySmallMaxPooledBytes {
		buf.Reset()
		wsSmallFrameBufPool.Put(buf)
		return
	}
	if capBytes <= wsProxyMaxPooledBytes {
		buf.Reset()
		wsVideoFrameBufPool.Put(buf)
	}
}

const wsProxyZeroCopyMinBytes = 2048

// wsVideoPayloadForQueue returns the slice to hand to videoQ.
// For frames larger than wsProxyZeroCopyMinBytes, it transfers ownership of
// the pooled backing slice (zero copy; recycled in releaseWSQueuedFrame).
// For tiny frames inside a 64 KiB pooled buffer, it copies into a right-sized
// slice and returns the 64 KiB buffer immediately so backpressure flushes
// never churn the pool with 64 KiB reallocations.
func wsVideoPayloadForQueue(buf *bytes.Buffer, data []byte) (payload []byte, transferred bool) {
	if len(data) >= wsProxyZeroCopyMinBytes {
		return data, true
	}
	payload = acquireWSSmallRaw(len(data))
	copy(payload, data)
	releaseWSFrameBuf(buf)
	return payload, false
}

func acquireWSSmallRaw(n int) []byte {
	select {
	case raw := <-wsSmallRawChan:
		if cap(raw) >= n {
			return raw[:n]
		}
		select {
		case wsSmallRawChan <- raw[:0]:
		default:
		}
	default:
	}
	capBytes := wsProxySmallInitBufBytes
	if n > capBytes {
		capBytes = n
	}
	return make([]byte, n, capBytes)
}

func acquireWSVideoRaw() []byte {
	select {
	case raw := <-wsVideoRawChan:
		return raw[:0]
	default:
		return make([]byte, 0, wsProxyInitBufBytes)
	}
}

// releaseWSFrameRaw returns a detached pooled backing slice (previously owned
// by videoQ) back to wsSmallRawChan or wsVideoRawChan with zero heap allocations,
// falling back to wsVideoFrameBufPool only when the bounded channel is full.
func releaseWSFrameRaw(raw []byte) {
	if raw == nil {
		return
	}
	capBytes := cap(raw)
	if capBytes >= wsProxyZeroCopyMinBytes && capBytes <= wsProxySmallMaxPooledBytes {
		select {
		case wsSmallRawChan <- raw[:0]:
		default:
		}
		return
	}
	if capBytes > wsProxySmallMaxPooledBytes && capBytes <= wsProxyMaxPooledBytes {
		select {
		case wsVideoRawChan <- raw[:0]:
			return
		default:
			wsVideoFrameBufPool.Put(bytes.NewBuffer(raw[:0]))
		}
	}
}

func releaseWSQueuedFrame(f wsQueuedFrame) {
	if f.buf != nil {
		releaseWSFrameBuf(f.buf)
		return
	}
	if f.raw != nil {
		releaseWSFrameRaw(f.raw)
	}
}

func readWSVideoRaw(ctx context.Context, conn *websocket.Conn) (websocket.MessageType, []byte, error) {
	msgType, reader, err := conn.Reader(ctx)
	if err != nil {
		return 0, nil, err
	}
	raw := acquireWSVideoRaw()
	for {
		if len(raw) == cap(raw) {
			nextCap := cap(raw) * 2
			if nextCap < wsProxyInitBufBytes {
				nextCap = wsProxyInitBufBytes
			}
			if nextCap > wsProxyReadLimitBytes+1 {
				nextCap = wsProxyReadLimitBytes + 1
			}
			if nextCap <= cap(raw) {
				var one [1]byte
				n, rErr := reader.Read(one[:])
				if n > 0 {
					raw = append(raw, one[0])
				}
				if rErr == io.EOF {
					return msgType, raw, nil
				}
				if rErr != nil {
					releaseWSFrameRaw(raw)
					return 0, nil, rErr
				}
				continue
			}
			grown := make([]byte, len(raw), nextCap)
			copy(grown, raw)
			releaseWSFrameRaw(raw)
			raw = grown
		}
		n, rErr := reader.Read(raw[len(raw):cap(raw)])
		raw = raw[:len(raw)+n]
		if rErr == io.EOF {
			return msgType, raw, nil
		}
		if rErr != nil {
			releaseWSFrameRaw(raw)
			return 0, nil, rErr
		}
	}
}

func readWSMessagePooledForKind(ctx context.Context, conn *websocket.Conn, kind wsProxyStreamKind) (websocket.MessageType, *bytes.Buffer, error) {
	msgType, reader, err := conn.Reader(ctx)
	if err != nil {
		return 0, nil, err
	}
	buf := acquireWSFrameBufForKind(kind)
	if _, copyErr := buf.ReadFrom(reader); copyErr != nil {
		releaseWSFrameBuf(buf)
		return 0, nil, copyErr
	}
	return msgType, buf, nil
}

// isWebSocketUpgrade reports whether r is an HTTP WebSocket upgrade request.
func isWebSocketUpgrade(r *http.Request) bool {
	if r == nil || len(r.Header) == 0 {
		return false
	}
	upgVals := r.Header["Upgrade"]
	if len(upgVals) == 0 {
		return false
	}
	upg := trimASCIIWhitespaceBridge(upgVals[0])
	if upg != "websocket" && !strings.EqualFold(upg, "websocket") {
		return false
	}
	for _, v := range r.Header["Connection"] {
		for len(v) > 0 {
			var part string
			if comma := strings.IndexByte(v, ','); comma >= 0 {
				part = v[:comma]
				v = v[comma+1:]
			} else {
				part = v
				v = ""
			}
			part = trimASCIIWhitespaceBridge(part)
			if part == "Upgrade" || part == "upgrade" || strings.EqualFold(part, "upgrade") {
				return true
			}
		}
	}
	return false
}

type wsProxyStreamKind uint8

const (
	wsProxyKindVideo wsProxyStreamKind = iota
	wsProxyKindControl
	wsProxyKindAudio
)

func classifyWSProxyKind(upstreamPath string) wsProxyStreamKind {
	switch {
	case asciiContainsFoldBridge(upstreamPath, "control"):
		return wsProxyKindControl
	case asciiContainsFoldBridge(upstreamPath, "audio"):
		return wsProxyKindAudio
	default:
		return wsProxyKindVideo
	}
}

type wsQueuedFrame struct {
	msgType websocket.MessageType
	buf     *bytes.Buffer
	raw     []byte // owned slice from videoQ (avoids second copy into pooled bytes.Buffer)
}

func (f wsQueuedFrame) bytes() []byte {
	if f.buf != nil {
		return f.buf.Bytes()
	}
	return f.raw
}

// WSProxyStats tracks cumulative proxy forwarding and backpressure metrics.
type WSProxyStats struct {
	FramesForwarded  uint64
	PriorityFrames   uint64
	Keyframes        uint64
	DeltasDropped    uint64
	OrphanBytesSaved uint64
	PLIsSent         uint64
}

// wsProxyQueue is a lock-light, non-blocking preemptive queue for WebSocket
// proxy forwarding.
//
// Scheduling order (strictly preemptive):
//  1. priority (text control/handshake/HID/pong/non-V2 frames)
//  2. pendingConfig (V2 MsgCodecConfig — SPS/PPS/VPS; never overwritten by IDR)
//  3. pendingKey (V2 IDR Keyframe or MsgStillJPEG)
//  4. deltas (V2 inter-predicted P-frames, or bounded drop-oldest audio frames)
//
// Under backpressure on video streams, stale P-frames are dropped immediately
// and awaitingIDR is set until the next IDR arrives, eliminating multi-second
// double-hop bufferbloat.
type wsFrameRing struct {
	buf   []wsQueuedFrame
	head  int
	count int
}

func newWSFrameRing(capacity int) wsFrameRing {
	if capacity < 1 {
		capacity = 1
	}
	return wsFrameRing{
		buf: make([]wsQueuedFrame, capacity),
	}
}

func (r *wsFrameRing) len() int { return r.count }
func (r *wsFrameRing) cap() int { return len(r.buf) }

func (r *wsFrameRing) pushDropOldest(item wsQueuedFrame) (dropped wsQueuedFrame, didDrop bool) {
	if r.count == len(r.buf) {
		dropped = r.buf[r.head]
		didDrop = true
		r.buf[r.head] = item
		r.head++
		if r.head == len(r.buf) {
			r.head = 0
		}
		return dropped, true
	}
	tail := r.head + r.count
	if tail >= len(r.buf) {
		tail -= len(r.buf)
	}
	r.buf[tail] = item
	r.count++
	return wsQueuedFrame{}, false
}

func (r *wsFrameRing) pop() (wsQueuedFrame, bool) {
	if r.count == 0 {
		return wsQueuedFrame{}, false
	}
	item := r.buf[r.head]
	r.buf[r.head] = wsQueuedFrame{}
	r.head++
	if r.head == len(r.buf) {
		r.head = 0
	}
	r.count--
	return item, true
}

func (r *wsFrameRing) drain(fn func(wsQueuedFrame)) {
	n := r.count
	if n == 0 {
		return
	}
	capLen := len(r.buf)
	idx := r.head
	for i := 0; i < n; i++ {
		fn(r.buf[idx])
		r.buf[idx] = wsQueuedFrame{}
		idx++
		if idx == capLen {
			idx = 0
		}
	}
	r.head = 0
	r.count = 0
}

type wsProxyQueue struct {
	mu               sync.Mutex
	kind             wsProxyStreamKind
	priority         wsFrameRing
	pendingConfig    wsQueuedFrame
	hasPendingConfig bool
	videoQ           *mediaqueue.MediaVideoSendQueue
	collectDrops     bool
	dropInline       [4][]byte
	dropCount        int
	dropExtra        [][]byte
	queuedDeltaBytes uint64
	onPLI            func(reason string)
	onPLIBytes       func([]byte)
	onCongestion     func(v2splice.CongestionInfo)
	lastCongestionAt time.Time
	nowFn            func() time.Time
	pendingPLIReason string
	deltas           wsFrameRing // used only for audio stream drop-oldest ring
	eof              bool
	closed           bool
	notifyCh         chan struct{}

	framesForwarded  atomic.Uint64
	priorityFrames   atomic.Uint64
	keyframes        atomic.Uint64
	deltasDropped    atomic.Uint64
	orphanBytesSaved atomic.Uint64
}

func newWSProxyQueue(kind wsProxyStreamKind) *wsProxyQueue {
	return newWSProxyQueueInternal(kind, nil, nil, nil, nil)
}

func newWSProxyQueueWithCallbacks(kind wsProxyStreamKind, onPLI func([]byte), onCongestion func(v2splice.CongestionInfo)) *wsProxyQueue {
	return newWSProxyQueueInternal(kind, nil, onPLI, onCongestion, nil)
}

func newWSProxyQueueWithHooks(kind wsProxyStreamKind, onPLI func(reason string), nowFn func() time.Time) *wsProxyQueue {
	return newWSProxyQueueInternal(kind, onPLI, nil, nil, nowFn)
}

func newWSProxyQueueInternal(
	kind wsProxyStreamKind,
	onPLI func(reason string),
	onPLIBytes func([]byte),
	onCongestion func(v2splice.CongestionInfo),
	nowFn func() time.Time,
) *wsProxyQueue {
	prioCap := wsProxyVideoPriorityCap
	deltaCap := 1
	switch kind {
	case wsProxyKindControl:
		prioCap = wsProxyControlQueueCap
	case wsProxyKindAudio:
		prioCap = wsProxyVideoPriorityCap
		deltaCap = wsProxyAudioQueueCap
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	q := &wsProxyQueue{
		kind:         kind,
		priority:     newWSFrameRing(prioCap),
		onPLI:        onPLI,
		onPLIBytes:   onPLIBytes,
		onCongestion: onCongestion,
		nowFn:        nowFn,
		notifyCh:     make(chan struct{}, 1),
	}
	if kind == wsProxyKindVideo {
		q.videoQ = mediaqueue.NewMediaVideoSendQueue(mediaqueue.VideoQueueConfig{
			MaxQueuedDeltas: wsProxyVideoDeltaCap,
			MaxFrameAge:     wsProxyVideoMaxFrameAge,
			PLICooldown:     wsProxyPLIMinInterval,
			Now:             nowFn,
			OnRequestPLI: func(reason string) {
				q.pendingPLIReason = reason
			},
			OnDrop: func(frame mediaqueue.VideoFrame, _ string) {
				if q.collectDrops {
					if frame.Data == nil {
						return
					}
					if q.dropCount < len(q.dropInline) {
						q.dropInline[q.dropCount] = frame.Data
						q.dropCount++
						return
					}
					q.dropExtra = append(q.dropExtra, frame.Data)
					return
				}
				releaseWSFrameRaw(frame.Data)
			},
		})
	} else {
		q.deltas = newWSFrameRing(deltaCap)
	}
	return q
}

func (q *wsProxyQueue) signalLocked() {
	select {
	case q.notifyCh <- struct{}{}:
	default:
	}
}

func (q *wsProxyQueue) Notify() <-chan struct{} {
	return q.notifyCh
}

// Enqueue classifies and enqueues a pooled frame without blocking the reader.
// For video streams, returns needPLI=true when delta overflow or age shedding
// triggers a PLI request via pebble-kit/desktop/mediaqueue (emitting canonical
// v2wire.PLIRequestJSON = {"type":"keyframe"} and optional congestion callbacks).
func (q *wsProxyQueue) Enqueue(msgType websocket.MessageType, buf *bytes.Buffer) (needPLI bool) {
	return q.enqueueInternal(msgType, buf, nil)
}

// EnqueueVideoRaw enqueues a pooled video backing slice directly without a
// *bytes.Buffer wrapper, eliminating per-frame wrapper allocations on the
// proxy hot path.
func (q *wsProxyQueue) EnqueueVideoRaw(msgType websocket.MessageType, raw []byte) (needPLI bool) {
	return q.enqueueInternal(msgType, nil, raw)
}

func (q *wsProxyQueue) enqueueInternal(msgType websocket.MessageType, buf *bytes.Buffer, raw []byte) (needPLI bool) {
	var (
		pliReason      string
		onPLI          func(string)
		onPLIBytes     func([]byte)
		onCongestion   func(v2splice.CongestionInfo)
		fireCongestion bool
		congInfo       v2splice.CongestionInfo
		droppedFrame   wsQueuedFrame
		hasDropped     bool
		dropInline     [4][]byte
		dropCount      int
		dropExtra      [][]byte
	)

	// Pre-detach small (< wsProxyZeroCopyMinBytes) video keyframes/P-frames
	// before acquiring q.mu so acquireWSSmallRaw + copy + release happen
	// completely outside the queue critical section.
	if q.kind == wsProxyKindVideo && msgType != websocket.MessageText && q.videoQ != nil {
		var preData []byte
		if buf != nil {
			preData = buf.Bytes()
		} else {
			preData = raw
		}
		if len(preData) >= v2wire.FrameHeaderLen && len(preData) < wsProxyZeroCopyMinBytes && preData[0] == v2wire.WireVersion {
			v2Type := preData[1]
			if v2Type == v2wire.MsgVideoFrame || v2Type == v2wire.MsgStillJPEG {
				payload := acquireWSSmallRaw(len(preData))
				copy(payload, preData)
				if buf != nil {
					releaseWSFrameBuf(buf)
					buf = nil
				} else {
					releaseWSFrameRaw(raw)
				}
				raw = payload
			}
		}
	}

	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		if buf != nil {
			releaseWSFrameBuf(buf)
		} else {
			releaseWSFrameRaw(raw)
		}
		return false
	}

	// Control stream or any Text frame -> strict priority lane (never blocked by video).
	if q.kind == wsProxyKindControl || msgType == websocket.MessageText {
		droppedFrame, hasDropped = q.enqueuePriorityLocked(msgType, buf, raw)
		q.mu.Unlock()
		if hasDropped {
			releaseWSQueuedFrame(droppedFrame)
		}
		return false
	}

	// Audio stream binary packets -> bounded drop-oldest ring so audio stays live.
	if q.kind == wsProxyKindAudio {
		if oldest, dropped := q.deltas.pushDropOldest(wsQueuedFrame{msgType: msgType, buf: buf, raw: raw}); dropped {
			q.deltasDropped.Add(1)
			if ob := oldest.bytes(); len(ob) > 0 {
				q.orphanBytesSaved.Add(uint64(len(ob)))
			}
			droppedFrame = oldest
			hasDropped = true
		}
		q.signalLocked()
		q.mu.Unlock()
		if hasDropped {
			releaseWSQueuedFrame(droppedFrame)
		}
		return false
	}

	// Video stream binary frame: inspect Desktop V2 header.
	var data []byte
	if buf != nil {
		data = buf.Bytes()
	} else {
		data = raw
	}
	if len(data) < v2wire.FrameHeaderLen || data[0] != v2wire.WireVersion || q.videoQ == nil {
		// Non-V2 binary payload: preserve in priority lane.
		droppedFrame, hasDropped = q.enqueuePriorityLocked(msgType, buf, raw)
		q.mu.Unlock()
		if hasDropped {
			releaseWSQueuedFrame(droppedFrame)
		}
		return false
	}

	v2Type := data[1]
	flags := data[3]
	switch {
	case v2Type == v2wire.MsgCodecConfig:
		if q.hasPendingConfig {
			droppedFrame = q.pendingConfig
			hasDropped = true
		}
		q.pendingConfig = wsQueuedFrame{msgType: msgType, buf: buf, raw: raw}
		q.hasPendingConfig = true
		q.keyframes.Add(1)
		q.signalLocked()

	case (v2Type == v2wire.MsgVideoFrame && (flags&v2wire.FlagKey) != 0) || v2Type == v2wire.MsgStillJPEG:
		payload := data
		if buf != nil {
			payload, _ = wsVideoPayloadForQueue(buf, data)
		}
		if q.queuedDeltaBytes > 0 {
			q.orphanBytesSaved.Add(q.queuedDeltaBytes)
			q.queuedDeltaBytes = 0
		}
		q.collectDrops = true
		q.videoQ.Enqueue(mediaqueue.VideoFrame{
			Data:       payload,
			IsKeyFrame: true,
		})
		q.collectDrops = false
		if q.dropCount > 0 {
			dropInline = q.dropInline
			dropCount = q.dropCount
			q.dropCount = 0
			for i := 0; i < dropCount; i++ {
				q.dropInline[i] = nil
			}
			if len(q.dropExtra) > 0 {
				dropExtra = q.dropExtra
				q.dropExtra = nil
			}
		}
		q.keyframes.Add(1)
		q.signalLocked()

	case v2Type == v2wire.MsgVideoFrame:
		// Inter-predicted delta P-frame: delegate bounded queueing, age shedding,
		// awaitingIDR state, and PLI cooldown to pebble-kit/desktop/mediaqueue.
		var beforeShed uint64
		if q.onCongestion != nil {
			beforeShed = q.videoQ.Stats().ShedFrames
		}
		seq := binary.BigEndian.Uint32(data[16:20])
		payload := data
		if buf != nil {
			payload, _ = wsVideoPayloadForQueue(buf, data)
		}
		q.collectDrops = true
		enqueued := q.videoQ.Enqueue(mediaqueue.VideoFrame{
			Data:       payload,
			IsKeyFrame: false,
			Seq:        uint64(seq),
		})
		q.collectDrops = false
		if q.dropCount > 0 {
			dropInline = q.dropInline
			dropCount = q.dropCount
			q.dropCount = 0
			for i := 0; i < dropCount; i++ {
				q.dropInline[i] = nil
			}
			if len(q.dropExtra) > 0 {
				dropExtra = q.dropExtra
				q.dropExtra = nil
			}
		}
		if enqueued {
			q.queuedDeltaBytes += uint64(len(payload))
			q.signalLocked()
		} else {
			// payload is recycled via drops collector after unlock.
			saved := uint64(len(payload))
			if q.queuedDeltaBytes > 0 {
				saved += q.queuedDeltaBytes
				q.queuedDeltaBytes = 0
			}
			q.orphanBytesSaved.Add(saved)
			if q.onCongestion != nil {
				afterStats := q.videoQ.Stats()
				if afterStats.ShedFrames > beforeShed {
					now := q.nowFn()
					if q.lastCongestionAt.IsZero() || now.Sub(q.lastCongestionAt) >= wsProxyCongestionCooldown {
						q.lastCongestionAt = now
						onCongestion = q.onCongestion
						fireCongestion = true
						congInfo = v2splice.CongestionInfo{
							DroppedDeltas: afterStats.ShedFrames - beforeShed,
							TotalDropped:  afterStats.ShedFrames + afterStats.DroppedWhileAwaitingIDR,
							Seq:           seq,
							At:            now,
						}
					}
				}
			}
		}
		pliReason = q.pendingPLIReason
		q.pendingPLIReason = ""
		onPLI = q.onPLI
		onPLIBytes = q.onPLIBytes

	default:
		droppedFrame, hasDropped = q.enqueuePriorityLocked(msgType, buf, raw)
	}

	q.mu.Unlock()
	if hasDropped {
		releaseWSQueuedFrame(droppedFrame)
	}
	for i := 0; i < dropCount; i++ {
		releaseWSFrameRaw(dropInline[i])
	}
	for _, d := range dropExtra {
		releaseWSFrameRaw(d)
	}
	if pliReason != "" {
		if onPLI != nil {
			onPLI(pliReason)
		}
		if onPLIBytes != nil {
			onPLIBytes(pliRequestPayload)
		}
	}
	if fireCongestion && onCongestion != nil {
		onCongestion(congInfo)
	}
	return pliReason != ""
}

func (q *wsProxyQueue) enqueuePriorityLocked(msgType websocket.MessageType, buf *bytes.Buffer, raw []byte) (wsQueuedFrame, bool) {
	oldest, dropped := q.priority.pushDropOldest(wsQueuedFrame{msgType: msgType, buf: buf, raw: raw})
	q.priorityFrames.Add(1)
	q.signalLocked()
	return oldest, dropped
}

func (q *wsProxyQueue) popOneLocked() (wsQueuedFrame, bool) {
	if item, ok := q.priority.pop(); ok {
		return item, true
	}
	if q.hasPendingConfig {
		item := q.pendingConfig
		q.pendingConfig = wsQueuedFrame{}
		q.hasPendingConfig = false
		return item, true
	}
	if q.videoQ != nil {
		if vf, ok := q.videoQ.TryDequeue(); ok {
			if !vf.IsKeyFrame {
				if uint64(len(vf.Data)) <= q.queuedDeltaBytes {
					q.queuedDeltaBytes -= uint64(len(vf.Data))
				} else {
					q.queuedDeltaBytes = 0
				}
			}
			return wsQueuedFrame{msgType: websocket.MessageBinary, raw: vf.Data}, true
		}
		if q.queuedDeltaBytes > 0 {
			q.orphanBytesSaved.Add(q.queuedDeltaBytes)
			q.queuedDeltaBytes = 0
		}
		return wsQueuedFrame{}, false
	}
	if item, ok := q.deltas.pop(); ok {
		return item, true
	}
	return wsQueuedFrame{}, false
}

func (q *wsProxyQueue) PopNext() (wsQueuedFrame, bool) {
	q.mu.Lock()
	item, ok := q.popOneLocked()
	pliReason := q.pendingPLIReason
	q.pendingPLIReason = ""
	onPLI := q.onPLI
	onPLIBytes := q.onPLIBytes
	q.mu.Unlock()
	if pliReason != "" {
		if onPLI != nil {
			onPLI(pliReason)
		}
		if onPLIBytes != nil {
			onPLIBytes(pliRequestPayload)
		}
	}
	if ok {
		q.framesForwarded.Add(1)
	}
	return item, ok
}

// PopBatch drains up to len(dst) frames in strict priority order in a single
// mutex acquisition, and also reports whether the queue has reached EOF/closed.
func (q *wsProxyQueue) PopBatch(dst []wsQueuedFrame) (int, bool) {
	q.mu.Lock()
	n := 0
	for n < len(dst) {
		item, ok := q.popOneLocked()
		if !ok {
			break
		}
		dst[n] = item
		n++
	}
	eof := n == 0 && (q.eof || q.closed)
	pliReason := q.pendingPLIReason
	q.pendingPLIReason = ""
	onPLI := q.onPLI
	onPLIBytes := q.onPLIBytes
	q.mu.Unlock()
	if pliReason != "" {
		if onPLI != nil {
			onPLI(pliReason)
		}
		if onPLIBytes != nil {
			onPLIBytes(pliRequestPayload)
		}
	}
	if n > 0 {
		q.framesForwarded.Add(uint64(n))
	}
	return n, eof
}

func (q *wsProxyQueue) MarkEOF() {
	q.mu.Lock()
	q.eof = true
	q.signalLocked()
	q.mu.Unlock()
}

func (q *wsProxyQueue) IsEOF() bool {
	q.mu.Lock()
	eof := q.eof || q.closed
	q.mu.Unlock()
	return eof
}

func (q *wsProxyQueue) Close() {
	q.mu.Lock()
	q.closed = true
	q.priority.drain(func(f wsQueuedFrame) {
		releaseWSQueuedFrame(f)
	})
	if q.hasPendingConfig {
		releaseWSQueuedFrame(q.pendingConfig)
		q.pendingConfig = wsQueuedFrame{}
		q.hasPendingConfig = false
	}
	if q.videoQ != nil {
		q.videoQ.Close()
		q.queuedDeltaBytes = 0
	} else {
		q.deltas.drain(func(f wsQueuedFrame) {
			releaseWSQueuedFrame(f)
		})
	}
	q.signalLocked()
	q.mu.Unlock()
}

func (q *wsProxyQueue) Stats() WSProxyStats {
	stats := WSProxyStats{
		FramesForwarded:  q.framesForwarded.Load(),
		PriorityFrames:   q.priorityFrames.Load(),
		Keyframes:        q.keyframes.Load(),
		DeltasDropped:    q.deltasDropped.Load(),
		OrphanBytesSaved: q.orphanBytesSaved.Load(),
	}
	if q.videoQ != nil {
		vqStats := q.videoQ.Stats()
		stats.DeltasDropped = vqStats.ShedFrames + vqStats.DroppedWhileAwaitingIDR
		stats.PLIsSent = vqStats.PLITriggered
	}
	return stats
}

func (c *PebbleDaemonClient) buildUpstreamWSURL(upstreamPath, rawQuery string) (string, error) {
	if c.parsedBaseURL == nil {
		return "", fmt.Errorf("%w: invalid pebble daemon base URL %q", ErrPebbleDaemonUnreachable, c.baseURL)
	}
	if c.wsBaseURL != "" && (upstreamPath == "" || upstreamPath[0] == '/') {
		if rawQuery == "" {
			return c.wsBaseURL + upstreamPath, nil
		}
		return c.wsBaseURL + upstreamPath + "?" + rawQuery, nil
	}
	u := *c.parsedBaseURL
	switch strings.ToLower(u.Scheme) {
	case "https", "wss":
		u.Scheme = "wss"
	default:
		u.Scheme = "ws"
	}
	u.Path = upstreamPath
	u.RawPath = ""
	u.RawQuery = rawQuery
	return u.String(), nil
}

func normalizeOriginHostPort(scheme, hostPort string) string {
	hostPort = strings.TrimSpace(hostPort)
	if hostPort == "" {
		return ""
	}
	defPort := "80"
	if scheme == "https" {
		defPort = "443"
	}
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil {
		host = strings.Trim(hostPort, "[]")
		port = defPort
	}
	host = strings.ToLower(strings.TrimSpace(host))
	port = strings.TrimSpace(port)
	if port == "" {
		port = defPort
	}
	return net.JoinHostPort(host, port)
}

func hasOriginSpecialByteBridge(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '/', '?', '#', '@':
			return true
		}
	}
	return false
}

func splitHostPortFastBridge(raw, defPort string) (host, port string, ok bool) {
	raw = trimASCIIWhitespaceBridge(raw)
	if raw == "" {
		return "", "", false
	}
	if raw[0] == '[' {
		end := strings.IndexByte(raw, ']')
		if end <= 1 {
			return "", "", false
		}
		host = raw[1:end]
		rest := raw[end+1:]
		if rest == "" {
			return host, defPort, true
		}
		if rest[0] == ':' && len(rest) > 1 {
			return host, rest[1:], true
		}
		return "", "", false
	}
	colon := strings.LastIndexByte(raw, ':')
	if colon < 0 {
		return raw, defPort, true
	}
	if strings.IndexByte(raw[:colon], ':') >= 0 {
		return raw, defPort, true
	}
	if colon == 0 || colon == len(raw)-1 {
		return "", "", false
	}
	return raw[:colon], raw[colon+1:], true
}

// isSameOriginWSRequest allows native clients without an Origin header, and strictly
// enforces exact same-origin scheme+host:port matching against r.Host whenever an
// Origin header is present (matching internal/server/auth.go isSameOriginRequest).
func isSameOriginWSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	rawOrigin := ""
	if vals := r.Header["Origin"]; len(vals) > 0 {
		rawOrigin = trimASCIIWhitespaceBridge(vals[0])
	}
	if rawOrigin == "" {
		return true
	}
	reqHost := trimASCIIWhitespaceBridge(r.Host)
	if reqHost == "" {
		return false
	}

	var originAuthority, defPort string
	if r.TLS != nil {
		if len(rawOrigin) <= len("https://") {
			return false
		}
		if rawOrigin[:len("https://")] != "https://" && !strings.EqualFold(rawOrigin[:len("https://")], "https://") {
			return false
		}
		originAuthority = rawOrigin[len("https://"):]
		defPort = "443"
	} else {
		if len(rawOrigin) <= len("http://") {
			return false
		}
		if rawOrigin[:len("http://")] != "http://" && !strings.EqualFold(rawOrigin[:len("http://")], "http://") {
			return false
		}
		originAuthority = rawOrigin[len("http://"):]
		defPort = "80"
	}

	// Zero-alloc fast path for standard Origin headers (handles default ports, case folding, and IPv6).
	if !hasOriginSpecialByteBridge(originAuthority) {
		if originAuthority == "" {
			return false
		}
		if originAuthority == reqHost || strings.EqualFold(originAuthority, reqHost) {
			return true
		}
		oh, op, ok1 := splitHostPortFastBridge(originAuthority, defPort)
		rh, rp, ok2 := splitHostPortFastBridge(reqHost, defPort)
		if ok1 && ok2 {
			return op == rp && (oh == rh || strings.EqualFold(oh, rh))
		}
	}

	u, err := url.Parse(rawOrigin)
	if err != nil {
		return false
	}
	originScheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if originScheme != "http" && originScheme != "https" {
		return false
	}
	if strings.TrimSpace(u.Host) == "" {
		return false
	}
	reqScheme := "http"
	if r.TLS != nil {
		reqScheme = "https"
	}
	if originScheme != reqScheme {
		return false
	}
	return normalizeOriginHostPort(originScheme, u.Host) == normalizeOriginHostPort(reqScheme, reqHost)
}

var proxyForwardWSHeaderKeys = [4]string{
	"X-Pebble-Client",
	"X-Pebble-Client-Id",
	"X-Pebble-Protocol",
	"User-Agent",
}

type WSProxyTelemetryFunc func(level, category, msg string, fields map[string]string)

type wsProxyTelemetryCtxKey struct{}

func WithWSProxyTelemetry(ctx context.Context, fn WSProxyTelemetryFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, wsProxyTelemetryCtxKey{}, fn)
}

func wsProxyTelemetryFromContext(ctx context.Context) WSProxyTelemetryFunc {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(wsProxyTelemetryCtxKey{}).(WSProxyTelemetryFunc)
	return fn
}

type wsProxyTrafficCounters struct {
	activeFrames atomic.Uint64
	idleFrames   atomic.Uint64
	bytes        atomic.Uint64
}

const (
	canonicalHeaderTraceID              = "X-Pebble-Trace-Id"
	canonicalHeaderClientTransportClass = "X-Pebble-Client-Transport"
	canonicalHeaderClientNet            = "X-Pebble-Client-Net"
	canonicalHeaderForwardedFor         = "X-Forwarded-For"
)

var (
	transportSliceLAN       = []string{"lan"}
	transportSliceTailscale = []string{"tailscale"}
	transportSliceTailcat   = []string{"tailcat"}
	transportSliceWAN       = []string{"wan"}
	transportSliceCellular  = []string{"cellular"}
)

func transportClassHeaderSlice(class string) []string {
	switch class {
	case "lan":
		return transportSliceLAN
	case "tailscale":
		return transportSliceTailscale
	case "tailcat":
		return transportSliceTailcat
	case "wan":
		return transportSliceWAN
	case "cellular":
		return transportSliceCellular
	default:
		return []string{class}
	}
}

// headerFirstValueBridge returns the first value for canonicalKey using a
// zero-allocation direct map lookup, falling back to a case-insensitive key
// scan if the header map contains a non-canonical key.
func headerFirstValueBridge(h http.Header, canonicalKey string) string {
	if len(h) == 0 {
		return ""
	}
	if vals := h[canonicalKey]; len(vals) > 0 {
		return vals[0]
	}
	keyLen := len(canonicalKey)
	for k, vals := range h {
		if len(k) == keyLen && len(vals) > 0 && strings.EqualFold(k, canonicalKey) {
			return vals[0]
		}
	}
	return ""
}

func realClientTransportClass(r *http.Request) string {
	if r == nil {
		return ""
	}
	if netHint := trimASCIIWhitespaceBridge(headerFirstValueBridge(r.Header, canonicalHeaderClientNet)); netHint != "" {
		if len(netHint) == len("cellular") && strings.EqualFold(netHint, "cellular") {
			return "cellular"
		}
	}
	sanitized := http.Request{
		RemoteAddr: r.RemoteAddr,
		URL:        r.URL,
	}
	return string(desktopv2.ClassifyTransportClass(&sanitized))
}

func isValidPortDigitsBridge(s string) bool {
	if len(s) == 0 || len(s) > 5 {
		return false
	}
	v := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
		v = v*10 + int(c-'0')
	}
	return v <= 65535
}

func isCanonicalIPv4Bridge(s string) bool {
	if len(s) < 7 || len(s) > 15 {
		return false
	}
	dots := 0
	partLen := 0
	val := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if partLen == 0 || dots == 3 {
				return false
			}
			dots++
			partLen = 0
			val = 0
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
		if partLen == 1 && val == 0 {
			return false
		}
		partLen++
		if partLen > 3 {
			return false
		}
		val = val*10 + int(c-'0')
		if val > 255 {
			return false
		}
	}
	return dots == 3 && partLen > 0
}

func clientIPFromRemoteAddr(remoteAddr string) string {
	host := trimASCIIWhitespaceBridge(remoteAddr)
	if host == "" {
		return ""
	}
	if host == "::1" || host == "[::1]" || (strings.HasPrefix(host, "[::1]:") && isValidPortDigitsBridge(host[len("[::1]:"):])) {
		return "::1"
	}
	if colon := strings.LastIndexByte(host, ':'); colon > 0 {
		if isValidPortDigitsBridge(host[colon+1:]) && isCanonicalIPv4Bridge(host[:colon]) {
			return host[:colon]
		}
	} else if isCanonicalIPv4Bridge(host) {
		return host
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if zone := strings.IndexByte(host, '%'); zone >= 0 {
		host = host[:zone]
	}
	return trimASCIIWhitespaceBridge(host)
}

func resolveForwardedForHeader(r *http.Request) string {
	if r == nil {
		return ""
	}
	existing := trimASCIIWhitespaceBridge(headerFirstValueBridge(r.Header, canonicalHeaderForwardedFor))
	clientIP := clientIPFromRemoteAddr(r.RemoteAddr)
	if clientIP == "" {
		return existing
	}
	if existing == "" {
		return clientIP
	}
	if clientIP == "127.0.0.1" || clientIP == "::1" {
		return existing + ", " + clientIP
	}
	if addr, err := netip.ParseAddr(clientIP); err == nil && addr.Unmap().IsLoopback() {
		return existing + ", " + clientIP
	}
	return clientIP
}

func (c *PebbleDaemonClient) buildProxyWSHeadersResolved(r *http.Request, auth *daemonAuthState, traceID, transportClass string) http.Header {
	upHeaders := make(http.Header, 12)
	if auth != nil && len(auth.authHeaderSlice) > 0 {
		upHeaders["Authorization"] = auth.authHeaderSlice
	}
	hop := c.hopHeaderSlice
	if len(hop) == 0 {
		hop = []string{"1"}
	}
	upHeaders[DesktopProxyHopHeader] = hop
	upHeaders[v2wire.HeaderDesktopProxy] = hop
	upHeaders["Origin"] = c.originHeaderSlice
	if r != nil {
		for _, hdr := range proxyForwardWSHeaderKeys {
			copyTrimmedHeader(upHeaders, r.Header, hdr)
		}
	}
	if traceID != "" {
		upHeaders[canonicalHeaderTraceID] = []string{traceID}
	}
	if transportClass != "" {
		upHeaders[canonicalHeaderClientTransportClass] = transportClassHeaderSlice(transportClass)
	}
	if xff := resolveForwardedForHeader(r); xff != "" {
		upHeaders[canonicalHeaderForwardedFor] = []string{xff}
	}
	return upHeaders
}

func rawQueryParamBridge(rawQuery, key string) string {
	for len(rawQuery) > 0 {
		part := rawQuery
		if amp := strings.IndexByte(rawQuery, '&'); amp >= 0 {
			part = rawQuery[:amp]
			rawQuery = rawQuery[amp+1:]
		} else {
			rawQuery = ""
		}
		if part == "" {
			continue
		}
		if eq := strings.IndexByte(part, '='); eq >= 0 {
			if part[:eq] == key {
				val := part[eq+1:]
				if strings.IndexByte(val, '%') >= 0 || strings.IndexByte(val, '+') >= 0 {
					if unescaped, err := url.QueryUnescape(val); err == nil {
						return unescaped
					}
				}
				return val
			}
		}
	}
	return ""
}

func (c *PebbleDaemonClient) buildProxyWSHeadersWithAuth(r *http.Request, auth *daemonAuthState) http.Header {
	var queryTraceID string
	if r != nil && r.URL != nil {
		queryTraceID = rawQueryParamBridge(r.URL.RawQuery, "trace_id")
	}
	var headerTraceID string
	if r != nil {
		headerTraceID = headerFirstValueBridge(r.Header, canonicalHeaderTraceID)
	}
	traceID := v2wire.ResolveTraceID(queryTraceID, headerTraceID)
	return c.buildProxyWSHeadersResolved(r, auth, traceID, realClientTransportClass(r))
}

func (c *PebbleDaemonClient) buildProxyWSHeaders(r *http.Request) http.Header {
	return c.buildProxyWSHeadersWithAuth(r, c.currentAuthState())
}

func parseWSSubprotocolsFast(h http.Header) []string {
	vals := h["Sec-Websocket-Protocol"]
	if len(vals) == 0 {
		return nil
	}
	var subprotocols []string
	for _, raw := range vals {
		for len(raw) > 0 {
			var part string
			if comma := strings.IndexByte(raw, ','); comma >= 0 {
				part = raw[:comma]
				raw = raw[comma+1:]
			} else {
				part = raw
				raw = ""
			}
			if part = trimASCIIWhitespaceBridge(part); part != "" {
				subprotocols = append(subprotocols, part)
			}
		}
	}
	return subprotocols
}

// proxyDesktopWebSocket performs a zero-copy / pooled, V2-frame-aware WebSocket
// proxy between a client connected to pebble-remote-desktop and the linked local
// Pebble host-daemon.
func (c *PebbleDaemonClient) proxyDesktopWebSocket(w http.ResponseWriter, r *http.Request, upstreamPath string) error {
	if !isSameOriginWSRequest(r) {
		http.Error(w, "websocket origin not allowed", http.StatusForbidden)
		return errors.New("bridge: websocket origin not allowed")
	}

	wsURL, err := c.buildUpstreamWSURL(upstreamPath, r.URL.RawQuery)
	if err != nil {
		http.Error(w, fmt.Sprintf("pebble daemon proxy error: %v", err), http.StatusBadGateway)
		return err
	}

	traceID := v2wire.ResolveTraceID(rawQueryParamBridge(r.URL.RawQuery, "trace_id"), headerFirstValueBridge(r.Header, canonicalHeaderTraceID))
	transportClass := realClientTransportClass(r)
	proxyStart := time.Now()
	const (
		wsProxyStatusClosed int32 = iota
		wsProxyStatusUpstreamEOF
		wsProxyStatusUpstreamReadErr
		wsProxyStatusClientReadErr
		wsProxyStatusDownWriteErr
		wsProxyStatusUpWriteErr
		wsProxyStatusPingErr
	)
	var proxyStatusCode atomic.Int32
	recordProxyStatus := func(code int32) {
		if code != wsProxyStatusClosed {
			proxyStatusCode.CompareAndSwap(wsProxyStatusClosed, code)
		}
	}
	telemetryFn := wsProxyTelemetryFromContext(r.Context())

	auth := c.currentAuthState()
	upHeaders := c.buildProxyWSHeadersResolved(r, auth, traceID, transportClass)
	subprotocols := parseWSSubprotocolsFast(r.Header)

	dialOnce := func(hdrs http.Header) (*websocket.Conn, *http.Response, error) {
		dialCtx, dialCancel := context.WithTimeout(r.Context(), wsProxyDialTimeout)
		defer dialCancel()
		return websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
			HTTPClient:      c.wsHTTPClient,
			HTTPHeader:      hdrs,
			Subprotocols:    subprotocols,
			CompressionMode: websocket.CompressionDisabled,
		})
	}

	upstreamConn, upResp, dialErr := dialOnce(upHeaders)
	if dialErr != nil && upResp != nil && upResp.StatusCode == http.StatusUnauthorized {
		if upResp.Body != nil {
			drainHTTPBody(upResp.Body)
			_ = upResp.Body.Close()
			upResp.Body = nil
		}
		if nextAuth, changed := c.refreshTokenAfter401(auth.token); changed {
			upstreamConn, upResp, dialErr = dialOnce(c.buildProxyWSHeadersResolved(r, nextAuth, traceID, transportClass))
		}
	}
	if dialErr != nil {
		if upResp != nil {
			if upResp.StatusCode == http.StatusUnauthorized {
				if upResp.Body != nil {
					drainHTTPBody(upResp.Body)
					_ = upResp.Body.Close()
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write(upstreamAuthFailedJSON)
				return ErrPebbleDaemonUnauthorized
			}
			if upResp.Body != nil {
				defer upResp.Body.Close()
				if upResp.StatusCode >= 400 && upResp.StatusCode < 600 {
					if ct := headerFirstValueBridge(upResp.Header, "Content-Type"); ct != "" {
						w.Header().Set("Content-Type", ct)
					}
					w.WriteHeader(upResp.StatusCode)
					_, _ = copyBounded(w, upResp.Body, 64<<10)
					return fmt.Errorf("%w: upstream status %d", ErrPebbleDaemonUnreachable, upResp.StatusCode)
				}
			}
		}
		if errors.Is(dialErr, context.Canceled) {
			return dialErr
		}
		http.Error(w, fmt.Sprintf("pebble daemon proxy error: %v", dialErr), http.StatusBadGateway)
		return fmt.Errorf("%w: %v", ErrPebbleDaemonUnreachable, dialErr)
	}
	if upResp != nil && upResp.Body != nil {
		_ = upResp.Body.Close()
	}

	var acceptSubprotocols []string
	if negotiated := strings.TrimSpace(upstreamConn.Subprotocol()); negotiated != "" {
		acceptSubprotocols = []string{negotiated}
	}
	clientConn, acceptErr := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:    acceptSubprotocols,
		CompressionMode: websocket.CompressionDisabled,
	})
	if acceptErr != nil {
		_ = upstreamConn.Close(websocket.StatusInternalError, "client accept failed")
		return acceptErr
	}

	upstreamConn.SetReadLimit(wsProxyReadLimitBytes)
	clientConn.SetReadLimit(wsProxyReadLimitBytes)

	kind := classifyWSProxyKind(upstreamPath)
	writeTimeout := wsProxyVideoWriteTimeout
	switch kind {
	case wsProxyKindControl:
		writeTimeout = wsProxyControlWriteTimeout
	case wsProxyKindAudio:
		writeTimeout = wsProxyAudioWriteTimeout
	}

	sessionCtx, sessionCancel := context.WithCancel(r.Context())
	defer sessionCancel()

	// Upstream queue: client -> upstream (HID/control/PLI/ping; always strict priority).
	upQ := newWSProxyQueue(wsProxyKindControl)

	sendPLI := func(_ string) {
		buf := acquireWSSmallFrameBuf()
		_, _ = buf.Write(pliRequestPayload)
		upQ.Enqueue(websocket.MessageText, buf)
	}

	// Downstream queue: upstream (host-daemon) -> client (PebbleRemoteDesktop.app).
	// Uses V2 frame-aware scheduling backed by pebble-kit/desktop/mediaqueue
	// (HID/text > CodecConfig > IDR > bounded deltas with 80ms max age & 250ms PLI cooldown)
	// and emits canonical v2wire.PLIRequestJSON ({"type":"keyframe"}).
	downQ := newWSProxyQueueWithHooks(kind, sendPLI, nil)

	var (
		closeOnce sync.Once
		wg        sync.WaitGroup
	)
	shutdown := func() {
		closeOnce.Do(func() {
			sessionCancel()
			downQ.Close()
			upQ.Close()
			_ = clientConn.Close(websocket.StatusNormalClosure, "")
			_ = upstreamConn.Close(websocket.StatusNormalClosure, "")
		})
	}
	defer shutdown()

	// 1. Upstream reader: continuously drains 127.0.0.1:3789 without ever blocking on client writes.
	// On EOF/close, marks downQ EOF so the downstream writer drains any final queued messages
	// (e.g. terminal error frames or echo replies) before closing clientConn.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer downQ.MarkEOF()
		if kind == wsProxyKindVideo {
			for {
				msgType, raw, err := readWSVideoRaw(sessionCtx, upstreamConn)
				if err != nil {
					if errors.Is(err, io.EOF) || websocket.CloseStatus(err) == websocket.StatusNormalClosure {
						recordProxyStatus(wsProxyStatusUpstreamEOF)
					} else if sessionCtx.Err() == nil {
						recordProxyStatus(wsProxyStatusUpstreamReadErr)
					}
					return
				}
				downQ.EnqueueVideoRaw(msgType, raw)
			}
		}
		for {
			msgType, buf, err := readWSMessagePooledForKind(sessionCtx, upstreamConn, kind)
			if err != nil {
				if errors.Is(err, io.EOF) || websocket.CloseStatus(err) == websocket.StatusNormalClosure {
					recordProxyStatus(wsProxyStatusUpstreamEOF)
				} else if sessionCtx.Err() == nil {
					recordProxyStatus(wsProxyStatusUpstreamReadErr)
				}
				return
			}
			downQ.Enqueue(msgType, buf)
		}
	}()

	var (
		downDeadline wsWriteDeadline
		upDeadline   wsWriteDeadline
		downCounters wsProxyTrafficCounters
	)

	// 2. Downstream writer: strictly pops priority > CodecConfig > IDR > deltas and writes to client.
	wg.Add(1)
	go func() {
		defer wg.Done()
		runWSProxyWriter(sessionCtx, downQ, clientConn, &downDeadline, writeTimeout, &downCounters, shutdown, func() {
			if sessionCtx.Err() == nil {
				recordProxyStatus(wsProxyStatusDownWriteErr)
			}
		})
	}()

	// 3. Client reader: immediately forwards HID/control/PLI/ping from client to upQ.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer shutdown()
		for {
			msgType, buf, err := readWSMessagePooledForKind(sessionCtx, clientConn, wsProxyKindControl)
			if err != nil {
				if !errors.Is(err, io.EOF) && websocket.CloseStatus(err) != websocket.StatusNormalClosure && sessionCtx.Err() == nil {
					recordProxyStatus(wsProxyStatusClientReadErr)
				}
				return
			}
			upQ.Enqueue(msgType, buf)
		}
	}()

	// 4. Upstream writer: flushes client HID/control/PLI messages immediately to 127.0.0.1:3789.
	wg.Add(1)
	go func() {
		defer wg.Done()
		runWSProxyWriter(sessionCtx, upQ, upstreamConn, &upDeadline, wsProxyControlWriteTimeout, nil, shutdown, func() {
			if sessionCtx.Err() == nil {
				recordProxyStatus(wsProxyStatusUpWriteErr)
			}
		})
	}()

	// 5. Event-driven keepalive ping loop with reusable channel and 1 spawned goroutine per tick.
	wg.Add(1)
	go func() {
		defer wg.Done()
		timer := time.NewTimer(wsProxyKeepaliveInterval)
		defer timer.Stop()
		errCh := make(chan error, 1)
		for {
			select {
			case <-sessionCtx.Done():
				return
			case <-timer.C:
				pCtx, pCancel := context.WithTimeout(sessionCtx, wsProxyPingTimeout)
				go func() { errCh <- upstreamConn.Ping(pCtx) }()
				clientErr := clientConn.Ping(pCtx)
				upErr := <-errCh
				pCancel()
				if upErr != nil || clientErr != nil {
					if sessionCtx.Err() == nil {
						recordProxyStatus(wsProxyStatusPingErr)
					}
					shutdown()
					return
				}
				timer.Reset(wsProxyKeepaliveInterval)
			}
		}
	}()

	wg.Wait()
	if telemetryFn != nil {
		proxyStatus := "closed"
		switch proxyStatusCode.Load() {
		case wsProxyStatusUpstreamEOF:
			proxyStatus = "upstream_eof"
		case wsProxyStatusUpstreamReadErr:
			proxyStatus = "upstream_read_err"
		case wsProxyStatusClientReadErr:
			proxyStatus = "client_read_err"
		case wsProxyStatusDownWriteErr:
			proxyStatus = "down_write_err"
		case wsProxyStatusUpWriteErr:
			proxyStatus = "up_write_err"
		case wsProxyStatusPingErr:
			proxyStatus = "ping_err"
		}
		stats := downQ.Stats()
		target := trimASCIIWhitespaceBridge(rawQueryParamBridge(r.URL.RawQuery, "target"))
		if target == "" {
			target = "local"
		}
		summary := v2wire.SessionSummary{
			Side:         "proxy",
			TraceID:      traceID,
			Target:       target,
			Route:        "proxy",
			Transport:    transportClass,
			Status:       proxyStatus,
			DurationMs:   time.Since(proxyStart).Milliseconds(),
			ActiveFrames: downCounters.activeFrames.Load(),
			IdleFrames:   downCounters.idleFrames.Load(),
			Bytes:        downCounters.bytes.Load(),
			PxyDrop:      stats.DeltasDropped,
			PxySavedB:    stats.OrphanBytesSaved,
			PxyPLIs:      stats.PLIsSent,
		}
		fields := summary.Fields()
		telemetryFn("info", "perf", "desktop_session_summary side=proxy route=proxy traceId="+traceID+" dur="+fields["durationMs"]+"ms status="+proxyStatus, fields)
	}
	return nil
}

func runWSProxyWriter(ctx context.Context, q *wsProxyQueue, conn *websocket.Conn, dl *wsWriteDeadline, writeTimeout time.Duration, counters *wsProxyTrafficCounters, shutdown func(), onWriteErr func()) {
	defer dl.disarm()
	defer shutdown()
	var batch [16]wsQueuedFrame
	for {
		for {
			n, eof := q.PopBatch(batch[:])
			if n == 0 {
				if eof {
					return
				}
				break
			}
			dl.arm(writeTimeout, shutdown)
			var batchBytes, batchActive, batchIdle uint64
			flushCounters := func() {
				if counters == nil {
					return
				}
				if batchBytes > 0 {
					counters.bytes.Add(batchBytes)
				}
				if batchActive > 0 {
					counters.activeFrames.Add(batchActive)
				}
				if batchIdle > 0 {
					counters.idleFrames.Add(batchIdle)
				}
			}
			for i := 0; i < n; i++ {
				item := batch[i]
				batch[i] = wsQueuedFrame{}
				payload := item.bytes()
				err := conn.Write(ctx, item.msgType, payload)
				if err == nil && counters != nil {
					batchBytes += uint64(len(payload))
					if item.msgType == websocket.MessageBinary && len(payload) >= v2wire.FrameHeaderLen && payload[0] == v2wire.WireVersion {
						switch payload[1] {
						case v2wire.MsgVideoFrame:
							if (payload[3] & v2wire.FlagIdleHeartbeat) != 0 {
								batchIdle++
							} else {
								batchActive++
							}
						case v2wire.MsgStillJPEG:
							batchActive++
						}
					}
				}
				releaseWSQueuedFrame(item)
				if err != nil {
					if onWriteErr != nil {
						onWriteErr()
					}
					flushCounters()
					dl.disarm()
					for j := i + 1; j < n; j++ {
						releaseWSQueuedFrame(batch[j])
						batch[j] = wsQueuedFrame{}
					}
					return
				}
			}
			flushCounters()
			dl.disarm()
		}
		select {
		case <-ctx.Done():
			return
		case <-q.Notify():
		}
	}
}
