package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/ssebroker"
	"github.com/jarvisluk/pebble-kit/vault"
)

func TestR9EventBrokerCOWPublish(t *testing.T) {
	b := newEventBroker()
	ch1, unsub1 := b.subscribe()
	ch2, unsub2 := b.subscribe()
	defer unsub2()

	n := b.publishRawInternal("settings_changed", []byte(`{"ok":true}`), false)
	if n != 2 {
		t.Fatalf("publish count=%d, want 2", n)
	}
	for idx, ch := range []<-chan *ssebroker.Frame{ch1, ch2} {
		select {
		case ev := <-ch:
			if ev.Event != "settings_changed" || !bytes.Contains(ev.Wire, []byte(`{"ok":true}`)) {
				t.Fatalf("sub[%d] unexpected event: %+v", idx, ev)
			}
		default:
			t.Fatalf("sub[%d] did not receive event", idx)
		}
	}

	unsub1()
	n = b.publishRawInternal("settings_changed", []byte(`{"v":2}`), false)
	if n != 1 {
		t.Fatalf("after unsub1 publish count=%d, want 1", n)
	}
	select {
	case <-ch2:
	default:
		t.Fatalf("sub2 did not receive second event")
	}
}

func TestR9DecodeJSONSmallAndLarge(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}

	// Empty with allowEmpty=true
	reqEmpty := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("   "))
	var p0 payload
	if err := decodeJSON(reqEmpty, &p0, true); err != nil {
		t.Fatalf("allowEmpty failed: %v", err)
	}

	// Empty with allowEmpty=false
	reqEmptyErr := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(""))
	if err := decodeJSON(reqEmptyErr, &p0, false); err == nil {
		t.Fatalf("expected error for empty body when allowEmpty=false")
	}

	// Small stack-buffered payload (<512B)
	reqSmall := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(`{"name":"small","data":"ok"}`))
	var p1 payload
	if err := decodeJSON(reqSmall, &p1, false); err != nil {
		t.Fatalf("small decode failed: %v", err)
	}
	if p1.Name != "small" || p1.Data != "ok" {
		t.Fatalf("unexpected small payload: %+v", p1)
	}

	// Large payload (>512B)
	big := strings.Repeat("x", 2048)
	reqLarge := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(`{"name":"large","data":"`+big+`"}`))
	var p2 payload
	if err := decodeJSON(reqLarge, &p2, false); err != nil {
		t.Fatalf("large decode failed: %v", err)
	}
	if p2.Name != "large" || len(p2.Data) != 2048 {
		t.Fatalf("unexpected large payload: name=%q len=%d", p2.Name, len(p2.Data))
	}
}

func TestR9CORSMiddlewareOriginCache(t *testing.T) {
	h := lanCORSMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, origin := range []string{"http://127.0.0.1:7890", "http://127.0.0.1:7890", "http://localhost:7890"} {
		req := httptest.NewRequest(http.MethodGet, origin+"/api/settings", nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
			t.Fatalf("origin=%q got ACAO=%q", origin, got)
		}
	}
}

func TestR9DesktopFrameLastFrameFastPath(t *testing.T) {
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_r9_frame",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()

	key := frameCacheKey{target: "local", maxWidth: 1440, quality: 75}
	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x01, 0x02, 0xFF, 0xD9}
	srv.storeFrameCache(key, jpegBytes)

	if last := srv.lastFrame.Load(); last == nil || last.key != key || !bytes.Equal(last.entry.jpeg, jpegBytes) {
		t.Fatalf("lastFrame fast-path not populated")
	}

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/desktop/frame", nil)
	req = req.WithContext(withAuthPrincipal(req.Context(), authPrincipal{IsHost: true}))
	rec := httptest.NewRecorder()
	srv.handleDesktopFrame(rec, req)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), jpegBytes) {
		t.Fatalf("unexpected response: code=%d len=%d", rec.Code, rec.Body.Len())
	}

	srv.clearFrameCache()
	if srv.lastFrame.Load() != nil {
		t.Fatalf("clearFrameCache did not clear lastFrame")
	}
}

// Legacy baseline for R9 SSE broker comparison.
type legacySSEEvent struct {
	Event string
	Data  []byte
	Frame []byte
}

func legacyBuildSSEFrame(eventType string, data []byte) []byte {
	frame := make([]byte, 0, len("event: \ndata: \n\n")+len(eventType)+len(data))
	frame = append(frame, "event: "...)
	frame = append(frame, eventType...)
	frame = append(frame, "\ndata: "...)
	frame = append(frame, data...)
	frame = append(frame, "\n\n"...)
	return frame
}

type legacyEventBroker struct {
	mu          sync.RWMutex
	subscribers map[chan legacySSEEvent]struct{}
}

func (b *legacyEventBroker) publishRaw(eventType string, data []byte) int {
	ev := legacySSEEvent{Event: eventType, Data: data, Frame: legacyBuildSSEFrame(eventType, data)}
	b.mu.RLock()
	count := len(b.subscribers)
	for ch := range b.subscribers {
		select {
		case ch <- ev:
		default:
		}
	}
	b.mu.RUnlock()
	return count
}

func BenchmarkR9EventBrokerPublish_LegacyRWMutexMap(b *testing.B) {
	lb := &legacyEventBroker{subscribers: make(map[chan legacySSEEvent]struct{}, 8)}
	for i := 0; i < 8; i++ {
		lb.subscribers[make(chan legacySSEEvent, 16)] = struct{}{}
	}
	payload := []byte(`{"action":"updated","id":"item-1"}`)

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if n := lb.publishRaw("vault_changed", payload); n != 8 {
				b.Fatalf("n=%d", n)
			}
		}
	})
}

func BenchmarkR9EventBrokerPublish_COWLockFree(b *testing.B) {
	eb := newEventBroker()
	for i := 0; i < 8; i++ {
		_, unsub := eb.subscribe()
		defer unsub()
	}
	payload := []byte(`{"action":"updated","id":"item-1"}`)

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if n := eb.publishRawInternal("vault_changed", payload, false); n != 8 {
				b.Fatalf("n=%d", n)
			}
		}
	})
}

func BenchmarkR9DecodeJSON_LegacyNewDecoder(b *testing.B) {
	raw := []byte(`{"kind":"mouse_move","x":0.51234,"y":0.67891,"display":"main"}`)
	type msg struct {
		Kind    string  `json:"kind"`
		X       float64 `json:"x"`
		Y       float64 `json:"y"`
		Display string  `json:"display"`
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var dst msg
		dec := json.NewDecoder(io.LimitReader(bytes.NewReader(raw), maxJSONBodyBytes))
		if err := dec.Decode(&dst); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkR9DecodeJSON_StackBuffered(b *testing.B) {
	raw := []byte(`{"kind":"mouse_move","x":0.51234,"y":0.67891,"display":"main"}`)
	type msg struct {
		Kind    string  `json:"kind"`
		X       float64 `json:"x"`
		Y       float64 `json:"y"`
		Display string  `json:"display"`
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7890/api/settings", nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var dst msg
		req.Body = io.NopCloser(bytes.NewReader(raw))
		if err := decodeJSON(req, &dst, false); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkR9CORSMiddleware_LegacyPerReqOrigin(b *testing.B) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := trimASCIIWhitespace(headerFirstFast(r.Header, "Origin"))
		if origin != "" && isSameOrigin(origin, r) {
			hdr := w.Header()
			hdr["Access-Control-Allow-Origin"] = []string{origin}
			hdr["Access-Control-Allow-Credentials"] = corsAllowCredentialsHeader
			hdr["Vary"] = corsVaryOriginHeader
			hdr["Access-Control-Allow-Methods"] = corsAllowMethodsHeader
			hdr["Access-Control-Allow-Headers"] = corsAllowHeadersHeader
		}
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/settings", nil)
	req.Header.Set("Origin", "http://127.0.0.1:7890")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
	}
}

func BenchmarkR9CORSMiddleware_CachedOriginSlice(b *testing.B) {
	h := lanCORSMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/settings", nil)
	req.Header.Set("Origin", "http://127.0.0.1:7890")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
	}
}

func BenchmarkR9DesktopFrameCacheHit_Parallel(b *testing.B) {
	srv := newR8BenchServer(b)
	key := frameCacheKey{target: "local", maxWidth: 1440, quality: 75}
	srv.storeFrameCache(key, bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xD9}, 64))
	// Extend TTL so cache hits stay deterministic across any -benchtime.
	if last := srv.lastFrame.Load(); last != nil {
		future := time.Now().Add(time.Hour).UnixNano()
		last.entry.freshUntil = future
		last.entry.staleUntil = future
	}

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7890/api/desktop/frame", nil)
	req = req.WithContext(withAuthPrincipal(req.Context(), authPrincipal{IsHost: true}))

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			rec := httptest.NewRecorder()
			srv.handleDesktopFrame(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("status=%d", rec.Code)
			}
		}
	})
}

func BenchmarkR9AutofillProbeJSON_LegacyMap(b *testing.B) {
	focus := autofill.FocusContext{App: "Chrome", URL: "https://example.com/login", WindowTitle: "Sign In"}
	hash := focus.FocusHash()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		writeJSON(rec, http.StatusOK, map[string]any{
			"focus":         focus,
			"isSecureField": true,
			"focusHash":     hash,
		})
	}
}

func BenchmarkR9AutofillProbeJSON_TypedStruct(b *testing.B) {
	focus := autofill.FocusContext{App: "Chrome", URL: "https://example.com/login", WindowTitle: "Sign In"}
	hash := focus.FocusHash()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		writeJSON(rec, http.StatusOK, autofillProbeResponse{
			Focus:         focus,
			IsSecureField: true,
			FocusHash:     hash,
		})
	}
}

func BenchmarkR9ToVaultItemDTO(b *testing.B) {
	it := vault.ItemSummary{
		ID:       "item-1",
		Kind:     "password",
		Subkind:  "login",
		Title:    "GitHub",
		Username: "jarvis",
		URL:      "https://github.com",
		Hosts:    []string{"github.com"},
		Tags:     []string{"work", "dev", "prod"},
		EnvKeys:  []string{"GITHUB_TOKEN", "SSH_AUTH_SOCK"},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dto := toVaultItemDTO(it)
		if dto.ID == "" {
			b.Fatal("empty")
		}
	}
}
