package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
	"github.com/jarvisluk/pebble-kit/desktop/v2splice"
)

func makeV2TestFrame(msgType, codec, flags uint8, seq uint32, payloadSize int) *bytes.Buffer {
	buf := acquireWSFrameBuf()
	raw := make([]byte, v2.FrameHeaderLen+payloadSize)
	_ = v2.EncodeFrameHeader(raw[:v2.FrameHeaderLen], v2.FrameHeader{
		Version:    v2.WireVersion,
		MsgType:    msgType,
		Codec:      codec,
		Flags:      flags,
		Seq:        seq,
		PayloadLen: uint32(payloadSize),
		Width:      1920,
		Height:     1080,
	})
	for i := v2.FrameHeaderLen; i < len(raw); i++ {
		raw[i] = byte(seq)
	}
	_, _ = buf.Write(raw)
	return buf
}

func makeTextTestBuf(s string) *bytes.Buffer {
	buf := acquireWSFrameBuf()
	_, _ = buf.WriteString(s)
	return buf
}

func TestWSProxyQueuePriorityAndDropToIDR(t *testing.T) {
	q := newWSProxyQueue(wsProxyKindVideo)
	defer q.Close()

	// Enqueue CodecConfig, IDR, and a text control message:
	// Priority order MUST be: Text/HID > CodecConfig > IDR > Deltas.
	q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgCodecConfig, v2.CodecHEVC, 0, 1, 64))
	q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, v2.FlagKey, 2, 1024))
	q.Enqueue(websocket.MessageText, makeTextTestBuf(`{"type":"pong","ts":42}`))

	// 1. Text control/pong must preempt CodecConfig and IDR.
	item, ok := q.PopNext()
	if !ok || item.msgType != websocket.MessageText || item.buf.String() != `{"type":"pong","ts":42}` {
		t.Fatalf("expected text pong first, got ok=%v type=%v data=%q", ok, item.msgType, item.buf.String())
	}
	releaseWSFrameBuf(item.buf)

	// 2. CodecConfig must NOT be overwritten by IDR and must be popped before IDR.
	item, ok = q.PopNext()
	if !ok || item.msgType != websocket.MessageBinary || item.buf.Bytes()[1] != v2.MsgCodecConfig {
		t.Fatalf("expected CodecConfig second, got ok=%v msgType=%v v2Type=0x%02x", ok, item.msgType, item.buf.Bytes()[1])
	}
	releaseWSFrameBuf(item.buf)

	// 3. IDR keyframe popped third.
	item, ok = q.PopNext()
	if !ok || item.msgType != websocket.MessageBinary || item.buf.Bytes()[1] != v2.MsgVideoFrame || (item.buf.Bytes()[3]&v2.FlagKey) == 0 {
		t.Fatalf("expected IDR keyframe third, got ok=%v", ok)
	}
	releaseWSFrameBuf(item.buf)

	// 4. Fill delta cap and overflow -> must drop stale deltas, return needPLI=true, and skip orphaned deltas until next IDR.
	var sawPLI bool
	for seq := uint32(10); seq < 20; seq++ {
		if q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, 0, seq, 512)) {
			sawPLI = true
		}
	}
	if !sawPLI {
		t.Fatalf("expected delta overflow to trigger needPLI=true")
	}
	if _, ok := q.PopNext(); ok {
		t.Fatalf("expected queue to be empty while awaitingIDR")
	}

	// Next IDR clears awaitingIDR and is delivered immediately.
	if q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, v2.FlagKey, 21, 2048)) {
		t.Fatalf("IDR must not request PLI")
	}
	item, ok = q.PopNext()
	if !ok || (item.buf.Bytes()[3]&v2.FlagKey) == 0 {
		t.Fatalf("expected recovery IDR after awaitingIDR, got ok=%v", ok)
	}
	releaseWSFrameBuf(item.buf)

	stats := q.Stats()
	if stats.DeltasDropped != 10 {
		t.Fatalf("DeltasDropped = %d, want 10", stats.DeltasDropped)
	}
	if stats.OrphanBytesSaved == 0 {
		t.Fatalf("expected OrphanBytesSaved > 0")
	}
}

func TestWSProxyQueueEmitsCanonicalKeyframePLIAndCongestion(t *testing.T) {
	var (
		mu         sync.Mutex
		pliFrames  []string
		congEvents []v2splice.CongestionInfo
	)
	q := newWSProxyQueueWithCallbacks(
		wsProxyKindVideo,
		func(payload []byte) {
			mu.Lock()
			pliFrames = append(pliFrames, string(payload))
			mu.Unlock()
		},
		func(info v2splice.CongestionInfo) {
			mu.Lock()
			congEvents = append(congEvents, info)
			mu.Unlock()
		},
	)
	defer q.Close()

	// Overflow delta queue (DeltaCap + 1 deltas).
	for seq := uint32(1); seq <= uint32(wsProxyVideoDeltaCap+2); seq++ {
		q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, 0, seq, 256))
	}

	mu.Lock()
	defer mu.Unlock()
	if len(pliFrames) == 0 {
		t.Fatalf("expected at least 1 PLI emission on delta overflow")
	}
	for i, raw := range pliFrames {
		if strings.Contains(raw, "request_keyframe") {
			t.Fatalf("pli[%d] used broken legacy request_keyframe: %s", i, raw)
		}
		if raw != `{"type":"keyframe"}` {
			t.Fatalf("pli[%d] = %q, want %q", i, raw, `{"type":"keyframe"}`)
		}
	}
	if len(congEvents) == 0 {
		t.Fatalf("expected immediate OnCongestion callback on delta overflow")
	}
	if congEvents[0].DroppedDeltas == 0 {
		t.Fatalf("expected DroppedDeltas > 0 in CongestionInfo")
	}
}

func TestWSProxyQueueMediaQueueSheddingAndPLICooldown(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	var pliReasons []string
	q := newWSProxyQueueWithHooks(wsProxyKindVideo, func(reason string) {
		pliReasons = append(pliReasons, reason)
	}, func() time.Time {
		return now
	})
	defer q.Close()

	// 1. Depth cap = 2: first two deltas enqueue cleanly; third triggers shedding + PLI.
	if q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, 0, 1, 256)) {
		t.Fatalf("delta 1 must not trigger PLI")
	}
	if q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, 0, 2, 256)) {
		t.Fatalf("delta 2 must not trigger PLI")
	}
	if !q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, 0, 3, 256)) {
		t.Fatalf("delta 3 must exceed MaxQueuedDeltas=2 and trigger PLI")
	}
	if len(pliReasons) != 1 || pliReasons[0] != "queue_depth_exceeded" {
		t.Fatalf("pliReasons = %v, want [queue_depth_exceeded]", pliReasons)
	}

	// Recover with an IDR and drain it.
	q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, v2.FlagKey, 4, 1024))
	if item, ok := q.PopNext(); !ok {
		t.Fatalf("expected recovery IDR")
	} else {
		releaseWSFrameBuf(item.buf)
	}

	// 2. Age shedding (>80ms) within 250ms PLI cooldown: sheds stale delta, suppresses duplicate PLI.
	q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, 0, 5, 256))
	now = now.Add(90 * time.Millisecond)
	if _, ok := q.PopNext(); ok {
		t.Fatalf("expected stale delta (>80ms) to be shed on dequeue")
	}
	if len(pliReasons) != 1 {
		t.Fatalf("expected PLI to be suppressed within 250ms cooldown, got %v", pliReasons)
	}

	// 3. Recover with IDR, advance past 250ms cooldown, then trigger age shedding on enqueue.
	q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, v2.FlagKey, 6, 1024))
	if item, ok := q.PopNext(); !ok {
		t.Fatalf("expected second recovery IDR")
	} else {
		releaseWSFrameBuf(item.buf)
	}
	now = now.Add(200 * time.Millisecond) // total 290ms since first PLI
	q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, 0, 7, 256))
	now = now.Add(85 * time.Millisecond)
	if !q.Enqueue(websocket.MessageBinary, makeV2TestFrame(v2.MsgVideoFrame, v2.CodecHEVC, 0, 8, 256)) {
		t.Fatalf("expected head_frame_age_exceeded to trigger PLI after cooldown")
	}
	if len(pliReasons) != 2 || pliReasons[1] != "head_frame_age_exceeded" {
		t.Fatalf("pliReasons = %v, want [queue_depth_exceeded head_frame_age_exceeded]", pliReasons)
	}
	stats := q.Stats()
	if stats.PLIsSent != 2 {
		t.Fatalf("PLIsSent = %d, want 2", stats.PLIsSent)
	}
	if stats.DeltasDropped != 6 {
		t.Fatalf("DeltasDropped = %d, want 6", stats.DeltasDropped)
	}
}

func TestWSProxyBackpressureDropsToIDRAndSendsPLI(t *testing.T) {
	const (
		deltaPayloadBytes = 128 << 10
		maxBurstDeltas    = 1024 // Up to 128 MiB; guarantees saturation even with large Linux loopback TCP buffers
		recoveryIDRSeq    = uint32(1_000_000)
	)

	pliForUpstream := make(chan struct{}, 1)
	pliObservedByTest := make(chan struct{}, 1)
	releaseUpstream := make(chan struct{})
	var deltasSent atomic.Int64

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		conn.SetReadLimit(wsProxyReadLimitBytes)

		ctx := r.Context()
		// Read PLI requests from proxy.
		go func() {
			for {
				mt, data, err := conn.Read(ctx)
				if err != nil {
					return
				}
				if mt == websocket.MessageText {
					if strings.Contains(string(data), "request_keyframe") {
						t.Errorf("proxy emitted legacy/broken request_keyframe PLI payload: %s", string(data))
					}
					var pliMsg struct {
						Type string `json:"type"`
					}
					if json.Unmarshal(data, &pliMsg) == nil && pliMsg.Type == "keyframe" {
						select {
						case pliForUpstream <- struct{}{}:
						default:
						}
						select {
						case pliObservedByTest <- struct{}{}:
						default:
						}
					}
				}
			}
		}()

		// Blast CodecConfig + IDR + delta P-frames until the client loopback socket saturates
		// and the proxy triggers drop-to-IDR + PLI (Linux loopback buffers can exceed 4-6 MiB).
		sendFrame := func(msgType, flags uint8, seq uint32, payloadSize int) error {
			buf := makeV2TestFrame(msgType, v2.CodecHEVC, flags, seq, payloadSize)
			defer releaseWSFrameBuf(buf)
			return conn.Write(ctx, websocket.MessageBinary, buf.Bytes())
		}
		_ = sendFrame(v2.MsgCodecConfig, 0, 1, 64)
		_ = sendFrame(v2.MsgVideoFrame, v2.FlagKey, 2, 16<<10)

		gotPLI := false
		for seq := uint32(3); seq < 3+maxBurstDeltas; seq++ {
			select {
			case <-pliForUpstream:
				gotPLI = true
			case <-releaseUpstream:
				return
			case <-ctx.Done():
				return
			default:
			}
			if gotPLI {
				break
			}
			if err := sendFrame(v2.MsgVideoFrame, 0, seq, deltaPayloadBytes); err != nil {
				return
			}
			deltasSent.Add(1)
		}

		// If the burst finished just before the PLI arrived, wait until proxy triggers PLI or test releases.
		if !gotPLI {
			select {
			case <-pliForUpstream:
				gotPLI = true
			case <-releaseUpstream:
			case <-ctx.Done():
				return
			}
		}
		if gotPLI {
			_ = sendFrame(v2.MsgVideoFrame, v2.FlagKey, recoveryIDRSeq, 1024)
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"pong","ts":999}`))
		}
		<-ctx.Done()
	}))
	defer upstream.Close()
	defer close(releaseUpstream)

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: upstream.URL,
		Token:   "soak-tok",
	})

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = client.ProxyDesktopRequest(w, r, "/api/desktop/v2/video/ws")
	}))
	defer proxySrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	wsURL := "ws" + strings.TrimPrefix(proxySrv.URL, "http") + "/ws/desktop/v2?target=host:mac-mini"
	conn, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial proxy failed: %v", err)
	}
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")
	conn.SetReadLimit(wsProxyReadLimitBytes)

	// Wait until upstream observes the proxy's PLI (proving backpressure triggered drop-to-IDR
	// while the client wasn't reading yet).
	select {
	case <-pliObservedByTest:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for proxy PLI under backpressure (deltasSent=%d)", deltasSent.Load())
	}

	// Drain until we see the recovery IDR and priority pong; count total delta frames received.
	var (
		deltasReceived int
		gotRecoveryIDR bool
		gotPong        bool
	)
	for !(gotRecoveryIDR && gotPong) {
		mt, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read failed (deltas=%d sent=%d idr=%v pong=%v): %v", deltasReceived, deltasSent.Load(), gotRecoveryIDR, gotPong, err)
		}
		if mt == websocket.MessageText {
			var msg map[string]any
			if json.Unmarshal(data, &msg) == nil && msg["type"] == "pong" {
				gotPong = true
			}
			continue
		}
		hdr, _, err := v2.DecodeFrame(data)
		if err != nil {
			t.Fatalf("DecodeFrame failed: %v", err)
		}
		if hdr.MsgType == v2.MsgVideoFrame && (hdr.Flags&v2.FlagKey) == 0 {
			deltasReceived++
		}
		if hdr.MsgType == v2.MsgVideoFrame && (hdr.Flags&v2.FlagKey) != 0 && hdr.Seq == recoveryIDRSeq {
			gotRecoveryIDR = true
		}
	}

	sent := deltasSent.Load()
	if sent == 0 {
		t.Fatalf("expected upstream to send deltas before PLI")
	}
	if int64(deltasReceived) >= sent {
		t.Fatalf("expected stale deltas to be dropped under backpressure, but received %d/%d", deltasReceived, sent)
	}
}

func TestWSProxySustainedHighRateSoakZeroGoroutineLeak(t *testing.T) {
	const (
		totalVideoFrames = 600 // Equivalent to 10s @ 60fps burst at full speed
		totalControlMsgs = 120
	)

	var upstreamReceivedHID atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		conn.SetReadLimit(wsProxyReadLimitBytes)

		ctx := r.Context()
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mt, data, err := conn.Read(ctx)
				if err != nil {
					return
				}
				if mt == websocket.MessageText && strings.Contains(string(data), "hid") {
					upstreamReceivedHID.Add(1)
					_ = conn.Write(ctx, websocket.MessageText, data)
				}
			}
		}()

		for i := uint32(1); i <= totalVideoFrames; i++ {
			msgType := v2.MsgVideoFrame
			flags := uint8(0)
			if i == 1 {
				msgType = v2.MsgCodecConfig
			} else if i%60 == 2 {
				flags = v2.FlagKey
			}
			buf := makeV2TestFrame(msgType, v2.CodecHEVC, flags, i, 8<<10)
			err := conn.Write(ctx, websocket.MessageBinary, buf.Bytes())
			releaseWSFrameBuf(buf)
			if err != nil {
				break
			}
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"done"}`))
		wg.Wait()
	}))
	defer upstream.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: upstream.URL,
		Token:   "soak-tok",
	})
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = client.ProxyDesktopRequest(w, r, "/api/desktop/v2/video/ws")
	}))
	defer proxySrv.Close()

	// Stabilize baseline goroutine count.
	runtime.GC()
	runtime.Gosched()
	baseGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	wsURL := "ws" + strings.TrimPrefix(proxySrv.URL, "http") + "/ws/desktop/v2?target=host:mac-mini"
	conn, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial proxy failed: %v", err)
	}
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	conn.SetReadLimit(wsProxyReadLimitBytes)

	// Concurrently write HID/control messages upstream while reading video downstream.
	var writeWG sync.WaitGroup
	writeWG.Add(1)
	go func() {
		defer writeWG.Done()
		for i := 0; i < totalControlMsgs; i++ {
			if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"hid","seq":1}`)); err != nil {
				return
			}
		}
	}()

	var (
		binCount  int
		hidEchoes int
		sawDone   bool
	)
	for !(sawDone && hidEchoes >= totalControlMsgs) {
		mt, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("soak read failed (bin=%d hid=%d done=%v): %v", binCount, hidEchoes, sawDone, err)
		}
		if mt == websocket.MessageBinary {
			binCount++
			continue
		}
		s := string(data)
		if strings.Contains(s, `"done"`) {
			sawDone = true
		} else if strings.Contains(s, `"hid"`) {
			hidEchoes++
		}
	}
	writeWG.Wait()
	_ = conn.Close(websocket.StatusNormalClosure, "soak complete")

	if binCount == 0 {
		t.Fatalf("expected binary video frames forwarded during soak, got 0")
	}
	if upstreamReceivedHID.Load() != totalControlMsgs {
		t.Fatalf("upstreamReceivedHID = %d, want %d", upstreamReceivedHID.Load(), totalControlMsgs)
	}

	// Wait briefly for proxy goroutines to exit cleanly and check for leaks.
	deadline := time.Now().Add(2 * time.Second)
	pollTicker := time.NewTicker(10 * time.Millisecond)
	defer pollTicker.Stop()
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseGoroutines+4 {
			break
		}
		<-pollTicker.C
	}
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+6 {
		t.Fatalf("potential goroutine leak after WS proxy close: before=%d after=%d", baseGoroutines, afterGoroutines)
	}
}

func TestWSProxyOriginValidationBeforeUpstreamDial(t *testing.T) {
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"type":"ok"}`))
		<-r.Context().Done()
	}))
	defer upstream.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: upstream.URL,
		Token:   "origin-tok",
	})
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = client.ProxyDesktopRequest(w, r, "/api/desktop/v2/video/ws")
	}))
	defer proxySrv.Close()

	wsURL := "ws" + strings.TrimPrefix(proxySrv.URL, "http") + "/ws/desktop/v2?target=host:mac-mini"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Cross-origin Origin must be rejected with 403 Forbidden WITHOUT dialing upstream.
	_, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Origin": []string{"https://evil.example"},
		},
	})
	if err == nil {
		t.Fatalf("expected cross-origin WS upgrade to fail, but it succeeded")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		code := 0
		if resp != nil {
			code = resp.StatusCode
		}
		t.Fatalf("cross-origin status = %d, want 403 Forbidden (err=%v)", code, err)
	}
	if resp.Body != nil {
		resp.Body.Close()
	}
	if hits := upstreamHits.Load(); hits != 0 {
		t.Fatalf("upstream was dialed %d times on rejected cross-origin upgrade, want 0", hits)
	}

	// 2. Empty Origin (native clients) must succeed.
	connEmpty, respEmpty, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("empty Origin WS dial failed: %v", err)
	}
	if respEmpty != nil && respEmpty.Body != nil {
		respEmpty.Body.Close()
	}
	mt, data, err := connEmpty.Read(ctx)
	if err != nil || mt != websocket.MessageText || string(data) != `{"type":"ok"}` {
		t.Fatalf("empty Origin read = (%v, %q, %v), want ok", mt, string(data), err)
	}
	_ = connEmpty.Close(websocket.StatusNormalClosure, "done")

	// 3. Same-origin Origin must succeed.
	connSame, respSame, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Origin": []string{proxySrv.URL},
		},
	})
	if err != nil {
		t.Fatalf("same-origin WS dial failed: %v", err)
	}
	if respSame != nil && respSame.Body != nil {
		respSame.Body.Close()
	}
	mt, data, err = connSame.Read(ctx)
	if err != nil || mt != websocket.MessageText || string(data) != `{"type":"ok"}` {
		t.Fatalf("same-origin read = (%v, %q, %v), want ok", mt, string(data), err)
	}
	_ = connSame.Close(websocket.StatusNormalClosure, "done")

	if hits := upstreamHits.Load(); hits != 2 {
		t.Fatalf("expected 2 upstream dials (empty + same-origin), got %d", hits)
	}
}

func BenchmarkWSProxyQueueEnqueuePop(b *testing.B) {
	q := newWSProxyQueue(wsProxyKindVideo)
	defer q.Close()

	rawDelta := make([]byte, v2.FrameHeaderLen+4096)
	_ = v2.EncodeFrameHeader(rawDelta[:v2.FrameHeaderLen], v2.FrameHeader{
		Version:    v2.WireVersion,
		MsgType:    v2.MsgVideoFrame,
		Codec:      v2.CodecHEVC,
		Flags:      0,
		Seq:        1,
		PayloadLen: 4096,
		Width:      1920,
		Height:     1080,
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf := acquireWSFrameBuf()
		_, _ = buf.Write(rawDelta)
		q.Enqueue(websocket.MessageBinary, buf)
		if item, ok := q.PopNext(); ok {
			releaseWSFrameBuf(item.buf)
		}
	}
}
