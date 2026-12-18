package bridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
)

const (
	wsProxyReadLimitBytes = 16 << 20 // 16 MiB (accommodates 4K IDR frames & large clipboard syncs)
	wsProxyMaxPooledBytes = 4 << 20  // Do not retain oversized buffers in sync.Pool
	wsProxyInitBufBytes   = 64 << 10 // 64 KiB initial pooled frame buffer

	wsProxyVideoDeltaCap    = 3   // ~50ms at 60fps; prevents multi-second P-frame bufferbloat
	wsProxyVideoPriorityCap = 256 // Text control/handshake/pong messages on video WS
	wsProxyControlQueueCap  = 512 // HID + control messages on control WS
	wsProxyAudioQueueCap    = 8   // ~160ms of 20ms PCM packets; drop-oldest under backpressure

	wsProxyVideoWriteTimeout   = 5 * time.Second
	wsProxyControlWriteTimeout = 3 * time.Second
	wsProxyAudioWriteTimeout   = 2 * time.Second
	wsProxyDialTimeout         = 10 * time.Second

	wsProxyKeepaliveInterval = 20 * time.Second
	wsProxyPingTimeout       = 10 * time.Second
	wsProxyPLIMinInterval    = 250 * time.Millisecond
	wsProxySmallInitBufBytes   = 2 * 1024
	wsProxySmallMaxPooledBytes = 16 * 1024
)

var (
	wsVideoFrameBufPool = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, wsProxyInitBufBytes))
		},
	}

	wsSmallFrameBufPool = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, wsProxySmallInitBufBytes))
		},
	}

	pliRequestPayload = []byte(`{"type":"request_keyframe"}`)
)

type wsWriteDeadline struct {
	deadlineUnixNano atomic.Int64
}

func (d *wsWriteDeadline) arm(timeout time.Duration) {
	d.deadlineUnixNano.Store(time.Now().Add(timeout).UnixNano())
}

func (d *wsWriteDeadline) disarm() {
	d.deadlineUnixNano.Store(0)
}

func (d *wsWriteDeadline) expired(nowUnixNano int64) bool {
	dl := d.deadlineUnixNano.Load()
	return dl > 0 && nowUnixNano >= dl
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

func readWSMessagePooled(ctx context.Context, conn *websocket.Conn) (websocket.MessageType, *bytes.Buffer, error) {
	return readWSMessagePooledForKind(ctx, conn, wsProxyKindVideo)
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
	pendingKey       wsQueuedFrame
	hasPendingKey    bool
	deltas           wsFrameRing
	awaitingIDR      bool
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
	prioCap := wsProxyVideoPriorityCap
	deltaCap := wsProxyVideoDeltaCap
	switch kind {
	case wsProxyKindControl:
		prioCap = wsProxyControlQueueCap
		deltaCap = 1
	case wsProxyKindAudio:
		prioCap = wsProxyVideoPriorityCap
		deltaCap = wsProxyAudioQueueCap
	}
	return &wsProxyQueue{
		kind:     kind,
		priority: newWSFrameRing(prioCap),
		deltas:   newWSFrameRing(deltaCap),
		notifyCh: make(chan struct{}, 1),
	}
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
// For video streams, returns needPLI=true when delta overflow transitions the
// queue into awaitingIDR state so the caller can trigger a deduplicated PLI.
func (q *wsProxyQueue) Enqueue(msgType websocket.MessageType, buf *bytes.Buffer) (needPLI bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.closed {
		releaseWSFrameBuf(buf)
		return false
	}

	// Control stream or any Text frame -> strict priority lane (never blocked by video).
	if q.kind == wsProxyKindControl || msgType == websocket.MessageText {
		q.enqueuePriorityLocked(msgType, buf)
		return false
	}

	// Audio stream binary packets -> bounded drop-oldest ring so audio stays live.
	if q.kind == wsProxyKindAudio {
		if oldest, dropped := q.deltas.pushDropOldest(wsQueuedFrame{msgType: msgType, buf: buf}); dropped {
			q.deltasDropped.Add(1)
			if oldest.buf != nil {
				q.orphanBytesSaved.Add(uint64(oldest.buf.Len()))
				releaseWSFrameBuf(oldest.buf)
			}
		}
		q.signalLocked()
		return false
	}

	// Video stream binary frame: inspect 4-byte Desktop V2 header.
	data := buf.Bytes()
	if len(data) < v2.FrameHeaderLen || data[0] != v2.WireVersion {
		// Non-V2 binary payload: preserve in priority lane.
		q.enqueuePriorityLocked(msgType, buf)
		return false
	}

	v2Type := data[1]
	flags := data[3]

	switch {
	case v2Type == v2.MsgCodecConfig:
		if q.hasPendingConfig {
			releaseWSFrameBuf(q.pendingConfig.buf)
		}
		q.pendingConfig = wsQueuedFrame{msgType: msgType, buf: buf}
		q.hasPendingConfig = true
		q.keyframes.Add(1)
		q.signalLocked()
		return false

	case (v2Type == v2.MsgVideoFrame && (flags&v2.FlagKey) != 0) || v2Type == v2.MsgStillJPEG:
		if q.hasPendingKey {
			releaseWSFrameBuf(q.pendingKey.buf)
		}
		var savedBytes uint64
		for q.deltas.count > 0 {
			f, _ := q.deltas.pop()
			if f.buf != nil {
				savedBytes += uint64(f.buf.Len())
				releaseWSFrameBuf(f.buf)
			}
		}
		if savedBytes > 0 {
			q.orphanBytesSaved.Add(savedBytes)
		}
		q.awaitingIDR = false
		q.pendingKey = wsQueuedFrame{msgType: msgType, buf: buf}
		q.hasPendingKey = true
		q.keyframes.Add(1)
		q.signalLocked()
		return false

	case v2Type == v2.MsgVideoFrame:
		// Inter-predicted delta P-frame.
		if q.awaitingIDR {
			q.deltasDropped.Add(1)
			q.orphanBytesSaved.Add(uint64(buf.Len()))
			releaseWSFrameBuf(buf)
			return false
		}
		if q.deltas.len() < q.deltas.cap() {
			q.deltas.pushDropOldest(wsQueuedFrame{msgType: msgType, buf: buf})
			q.signalLocked()
			return false
		}
		// Backpressure: drop all queued stale deltas + current delta and await fresh IDR.
		var dropped uint64 = 1
		savedBytes := uint64(buf.Len())
		for q.deltas.count > 0 {
			f, _ := q.deltas.pop()
			dropped++
			if f.buf != nil {
				savedBytes += uint64(f.buf.Len())
				releaseWSFrameBuf(f.buf)
			}
		}
		releaseWSFrameBuf(buf)
		q.deltasDropped.Add(dropped)
		q.orphanBytesSaved.Add(savedBytes)
		q.awaitingIDR = true
		return true

	default:
		q.enqueuePriorityLocked(msgType, buf)
		return false
	}
}

func (q *wsProxyQueue) enqueuePriorityLocked(msgType websocket.MessageType, buf *bytes.Buffer) {
	if oldest, dropped := q.priority.pushDropOldest(wsQueuedFrame{msgType: msgType, buf: buf}); dropped {
		if oldest.buf != nil {
			releaseWSFrameBuf(oldest.buf)
		}
	}
	q.priorityFrames.Add(1)
	q.signalLocked()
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
	if q.hasPendingKey {
		item := q.pendingKey
		q.pendingKey = wsQueuedFrame{}
		q.hasPendingKey = false
		return item, true
	}
	if item, ok := q.deltas.pop(); ok {
		return item, true
	}
	return wsQueuedFrame{}, false
}

func (q *wsProxyQueue) PopNext() (wsQueuedFrame, bool) {
	q.mu.Lock()
	item, ok := q.popOneLocked()
	q.mu.Unlock()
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
	q.mu.Unlock()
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
		releaseWSFrameBuf(f.buf)
	})
	if q.hasPendingConfig {
		releaseWSFrameBuf(q.pendingConfig.buf)
		q.pendingConfig = wsQueuedFrame{}
		q.hasPendingConfig = false
	}
	if q.hasPendingKey {
		releaseWSFrameBuf(q.pendingKey.buf)
		q.pendingKey = wsQueuedFrame{}
		q.hasPendingKey = false
	}
	q.deltas.drain(func(f wsQueuedFrame) {
		releaseWSFrameBuf(f.buf)
	})
	q.signalLocked()
	q.mu.Unlock()
}

func (q *wsProxyQueue) Stats() WSProxyStats {
	return WSProxyStats{
		FramesForwarded:  q.framesForwarded.Load(),
		PriorityFrames:   q.priorityFrames.Load(),
		Keyframes:        q.keyframes.Load(),
		DeltasDropped:    q.deltasDropped.Load(),
		OrphanBytesSaved: q.orphanBytesSaved.Load(),
	}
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

func (c *PebbleDaemonClient) buildProxyWSHeaders(r *http.Request) http.Header {
	upHeaders := make(http.Header, 8)
	if len(c.authHeaderSlice) > 0 {
		upHeaders["Authorization"] = c.authHeaderSlice
	}
	upHeaders[DesktopProxyHopHeader] = c.hopHeaderSlice
	upHeaders["Origin"] = c.originHeaderSlice
	for _, hdr := range proxyForwardWSHeaderKeys {
		vals := r.Header[hdr]
		if len(vals) == 0 {
			continue
		}
		trimmed := trimASCIIWhitespaceBridge(vals[0])
		if trimmed == "" {
			continue
		}
		if trimmed == vals[0] {
			upHeaders[hdr] = vals[:1]
		} else {
			upHeaders[hdr] = []string{trimmed}
		}
	}
	return upHeaders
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

	upHeaders := c.buildProxyWSHeaders(r)
	subprotocols := parseWSSubprotocolsFast(r.Header)

	dialCtx, dialCancel := context.WithTimeout(r.Context(), wsProxyDialTimeout)
	upstreamConn, upResp, dialErr := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
		HTTPClient:      c.wsHTTPClient,
		HTTPHeader:      upHeaders,
		Subprotocols:    subprotocols,
		CompressionMode: websocket.CompressionDisabled,
	})
	dialCancel()
	if dialErr != nil {
		if upResp != nil && upResp.Body != nil {
			defer upResp.Body.Close()
			if upResp.StatusCode >= 400 && upResp.StatusCode < 600 {
				if ct := upResp.Header.Get("Content-Type"); ct != "" {
					w.Header().Set("Content-Type", ct)
				}
				w.WriteHeader(upResp.StatusCode)
				_, _ = io.Copy(w, io.LimitReader(upResp.Body, 64<<10))
				return fmt.Errorf("%w: upstream status %d", ErrPebbleDaemonUnreachable, upResp.StatusCode)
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

	// Downstream queue: upstream (host-daemon) -> client (PebbleRemoteDesktop.app).
	// Uses V2 frame-aware scheduling (HID/text > CodecConfig > IDR > bounded deltas).
	downQ := newWSProxyQueue(kind)
	// Upstream queue: client -> upstream (HID/control/PLI/ping; always strict priority).
	upQ := newWSProxyQueue(wsProxyKindControl)

	var lastPLINano atomic.Int64
	sendPLI := func() {
		now := time.Now().UnixNano()
		prev := lastPLINano.Load()
		if now-prev < wsProxyPLIMinInterval.Nanoseconds() {
			return
		}
		if !lastPLINano.CompareAndSwap(prev, now) {
			return
		}
		buf := acquireWSSmallFrameBuf()
		_, _ = buf.Write(pliRequestPayload)
		upQ.Enqueue(websocket.MessageText, buf)
	}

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
		for {
			msgType, buf, err := readWSMessagePooledForKind(sessionCtx, upstreamConn, kind)
			if err != nil {
				return
			}
			if needPLI := downQ.Enqueue(msgType, buf); needPLI {
				sendPLI()
			}
		}
	}()

	var (
		downDeadline wsWriteDeadline
		upDeadline   wsWriteDeadline
	)

	// 2. Downstream writer: strictly pops priority > CodecConfig > IDR > deltas and writes to client.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer shutdown()
		var batch [16]wsQueuedFrame
		for {
			for {
				n, eof := downQ.PopBatch(batch[:])
				if n == 0 {
					if eof {
						return
					}
					break
				}
				downDeadline.arm(writeTimeout)
				for i := 0; i < n; i++ {
					item := batch[i]
					batch[i] = wsQueuedFrame{}
					err := clientConn.Write(sessionCtx, item.msgType, item.buf.Bytes())
					releaseWSFrameBuf(item.buf)
					if err != nil {
						downDeadline.disarm()
						for j := i + 1; j < n; j++ {
							releaseWSFrameBuf(batch[j].buf)
							batch[j] = wsQueuedFrame{}
						}
						return
					}
				}
				downDeadline.disarm()
			}
			select {
			case <-sessionCtx.Done():
				return
			case <-downQ.Notify():
			}
		}
	}()

	// 3. Client reader: immediately forwards HID/control/PLI/ping from client to upQ.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer shutdown()
		for {
			msgType, buf, err := readWSMessagePooledForKind(sessionCtx, clientConn, wsProxyKindControl)
			if err != nil {
				return
			}
			upQ.Enqueue(msgType, buf)
		}
	}()

	// 4. Upstream writer: flushes client HID/control/PLI messages immediately to 127.0.0.1:3789.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer shutdown()
		var batch [16]wsQueuedFrame
		for {
			for {
				n, eof := upQ.PopBatch(batch[:])
				if n == 0 {
					if eof {
						return
					}
					break
				}
				upDeadline.arm(wsProxyControlWriteTimeout)
				for i := 0; i < n; i++ {
					item := batch[i]
					batch[i] = wsQueuedFrame{}
					err := upstreamConn.Write(sessionCtx, item.msgType, item.buf.Bytes())
					releaseWSFrameBuf(item.buf)
					if err != nil {
						upDeadline.disarm()
						for j := i + 1; j < n; j++ {
							releaseWSFrameBuf(batch[j].buf)
							batch[j] = wsQueuedFrame{}
						}
						return
					}
				}
				upDeadline.disarm()
			}
			select {
			case <-sessionCtx.Done():
				return
			case <-upQ.Notify():
			}
		}
	}()

	// 5. Keepalive ping & write-deadline watchdog loop: detects stalled writes and half-open TCP drops.
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		lastPingAt := time.Now()
		for {
			select {
			case <-sessionCtx.Done():
				return
			case now := <-ticker.C:
				nowUnix := now.UnixNano()
				if downDeadline.expired(nowUnix) || upDeadline.expired(nowUnix) {
					shutdown()
					return
				}
				if now.Sub(lastPingAt) < wsProxyKeepaliveInterval {
					continue
				}
				lastPingAt = now
				pCtx, pCancel := context.WithTimeout(sessionCtx, wsProxyPingTimeout)
				errUp := upstreamConn.Ping(pCtx)
				errClient := clientConn.Ping(pCtx)
				pCancel()
				if errUp != nil || errClient != nil {
					shutdown()
					return
				}
			}
		}
	}()

	wg.Wait()
	return nil
}
