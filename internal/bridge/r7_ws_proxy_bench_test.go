package bridge

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
)

func TestR7IsWebSocketUpgrade(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/desktop/v2/stream", nil)
	req.Header.Set("Upgrade", "WebSocket")
	req.Header.Set("Connection", "keep-alive, Upgrade")
	if !isWebSocketUpgrade(req) {
		t.Fatal("expected true for keep-alive, Upgrade")
	}
	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/desktop/v2/stream", nil)
	req2.Header.Set("Upgrade", "websocket")
	req2.Header.Set("Connection", "keep-alive")
	if isWebSocketUpgrade(req2) {
		t.Fatal("expected false without Connection: Upgrade")
	}
}

func BenchmarkR7IsWebSocketUpgrade(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4193/api/desktop/v2/stream", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "keep-alive, Upgrade")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !isWebSocketUpgrade(req) {
			b.Fatal("expected websocket upgrade")
		}
	}
}

func BenchmarkR7WSProxyQueue_BackpressureDrain(b *testing.B) {
	q := newWSProxyQueue(wsProxyKindVideo)

	deltaPayload := make([]byte, v2.FrameHeaderLen+512)
	deltaPayload[0] = v2.WireVersion
	deltaPayload[1] = v2.MsgVideoFrame
	deltaPayload[3] = 0

	keyPayload := make([]byte, v2.FrameHeaderLen+1024)
	keyPayload[0] = v2.WireVersion
	keyPayload[1] = v2.MsgVideoFrame
	keyPayload[3] = v2.FlagKey

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := 0; j < wsProxyVideoDeltaCap+1; j++ {
			buf := acquireWSFrameBuf()
			buf.Write(deltaPayload)
			q.Enqueue(websocket.MessageBinary, buf)
		}
		kbuf := acquireWSFrameBuf()
		kbuf.Write(keyPayload)
		q.Enqueue(websocket.MessageBinary, kbuf)
		if item, ok := q.PopNext(); ok {
			releaseWSFrameBuf(item.buf)
		}
	}
}

func BenchmarkR7WSProxy_EndToEndVideoFramePump(b *testing.B) {
	// In-process mock upstream WS server that echoes binary frames back,
	// fronted by proxyDesktopWebSocket, to measure per-frame read+write overhead
	// (context/timer management and pooled reader copies).
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		for {
			mt, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if err := conn.Write(ctx, mt, data); err != nil {
				return
			}
		}
	}))
	defer upstreamSrv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: upstreamSrv.URL})
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = client.proxyDesktopWebSocket(w, r, "/api/desktop/v2/control")
	}))
	defer proxySrv.Close()

	wsURL := "ws" + strings.TrimPrefix(proxySrv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		b.Fatalf("dial proxy: %v", err)
	}
	defer conn.CloseNow()

	payload := bytes.Repeat([]byte("a"), 256)

	// Warmup
	if err := conn.Write(ctx, websocket.MessageBinary, payload); err != nil {
		b.Fatalf("warmup write: %v", err)
	}
	if _, _, err := conn.Read(ctx); err != nil {
		b.Fatalf("warmup read: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := conn.Write(ctx, websocket.MessageBinary, payload); err != nil {
			b.Fatalf("write: %v", err)
		}
		if _, _, err := conn.Read(ctx); err != nil {
			b.Fatalf("read: %v", err)
		}
	}
	b.StopTimer()
}
