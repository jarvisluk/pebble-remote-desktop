package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
)

func BenchmarkR8WSProxyQueue_BurstDrain(b *testing.B) {
	q := newWSProxyQueue(wsProxyKindControl)
	payload := []byte(`{"id":42,"type":"mouse_move","nx":0.5,"ny":0.5}`)
	var batch [16]wsQueuedFrame

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := 0; j < 16; j++ {
			buf := acquireWSFrameBuf()
			buf.Write(payload)
			q.Enqueue(websocket.MessageText, buf)
		}
		for {
			n, eof := q.PopBatch(batch[:])
			if n == 0 {
				_ = eof
				break
			}
			for j := 0; j < n; j++ {
				releaseWSFrameBuf(batch[j].buf)
				batch[j] = wsQueuedFrame{}
			}
		}
	}
}

func TestR8WSProxyQueuePopBatchOrder(t *testing.T) {
	q := newWSProxyQueue(wsProxyKindControl)
	for i := 0; i < 5; i++ {
		buf := acquireWSFrameBuf()
		buf.WriteByte(byte('0' + i))
		q.Enqueue(websocket.MessageText, buf)
	}
	q.MarkEOF()

	var batch [3]wsQueuedFrame
	n, eof := q.PopBatch(batch[:])
	if n != 3 || eof {
		t.Fatalf("first PopBatch: n=%d eof=%v, want n=3 eof=false", n, eof)
	}
	for i := 0; i < n; i++ {
		if got := batch[i].buf.String(); got != string(rune('0'+i)) {
			t.Fatalf("batch[%d]=%q, want %q", i, got, string(rune('0'+i)))
		}
		releaseWSFrameBuf(batch[i].buf)
	}

	n, eof = q.PopBatch(batch[:])
	if n != 2 || eof {
		t.Fatalf("second PopBatch: n=%d eof=%v, want n=2 eof=false", n, eof)
	}
	for i := 0; i < n; i++ {
		releaseWSFrameBuf(batch[i].buf)
	}

	n, eof = q.PopBatch(batch[:])
	if n != 0 || !eof {
		t.Fatalf("third PopBatch: n=%d eof=%v, want n=0 eof=true", n, eof)
	}
}

func BenchmarkR8FetchMeshPeersCached(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/cluster/status" {
			_, _ = w.Write([]byte(`{"selfHostId":"self-1","peers":[{"id":"self-1","peerId":"p1","name":"Mac Mini","os":"darwin","arch":"arm64","online":true,"isSelf":true,"sourceKind":"host"},{"id":"remote-2","peerId":"p2","name":"Windows PC","os":"windows","arch":"amd64","online":true,"sourceKind":"host","lanIp":"192.168.1.20"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"meshEntryLinks":[]}`))
	}))
	defer srv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: srv.URL, Token: "tok"})
	ctx := context.Background()
	if _, err := client.FetchMeshPeers(ctx); err != nil {
		b.Fatalf("warm FetchMeshPeers: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		peers, err := client.FetchMeshPeers(ctx)
		if err != nil || len(peers) != 2 {
			b.Fatalf("peers=%d err=%v", len(peers), err)
		}
	}
}

func BenchmarkR8FetchDesktopFrameJSONFallback(b *testing.B) {
	rawJPEG := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0xAA, 0xBB, 0xCC, 0xDD}, 8192)
	jsonBody := []byte(`{"jpegBase64":"` + base64.StdEncoding.EncodeToString(rawJPEG) + `"}`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(jsonBody)
	}))
	defer srv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: srv.URL, Token: "daemon-tok-r8"})
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := client.fetchDesktopFrameJPEGUncached(ctx, "local", 1440, 75)
		if err != nil || len(out) != len(rawJPEG) {
			b.Fatalf("len=%d err=%v", len(out), err)
		}
	}
}

func BenchmarkR8ProxyAutofillRequest(b *testing.B) {
	respBody := bytes.Repeat([]byte(`{"ok":true,"candidates":[{"id":"1"}]}`), 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respBody)
	}))
	defer srv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: srv.URL, Token: "daemon-tok-r8"})
	reqPayload := []byte(`{"url":"https://example.com"}`)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7890/api/autofill/match", bytes.NewReader(reqPayload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		if err := client.ProxyAutofillRequest(rec, req); err != nil {
			b.Fatalf("proxy autofill: %v", err)
		}
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}
