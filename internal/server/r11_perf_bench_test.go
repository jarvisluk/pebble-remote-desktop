package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
)

// --- Correctness tests for Round-11 server optimizations ---

func TestR11LoopbackAndRemoteIPParity(t *testing.T) {
	loopbackCases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:54321", true},
		{" 127.0.0.1:80 ", true},
		{"127.0.0.1", true},
		{"[::1]:18790", true},
		{"[::1]", true},
		{"::1", true},
		{"[::ffff:127.0.0.1]:54321", true},
		{"::ffff:127.0.0.1", true},
		{"127.0.0.2:18790", true},
		{"127.0.0.1:99999", false},
		{"127.0.0.1:abc", false},
		{"192.168.1.10:54321", false},
		{"", false},
	}
	for _, tc := range loopbackCases {
		if got := isLoopbackRemoteAddr(tc.addr); got != tc.want {
			t.Fatalf("isLoopbackRemoteAddr(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}

	ipCases := []struct {
		addr string
		want string
	}{
		{"127.0.0.1:54321", "127.0.0.1"},
		{"192.168.1.42:18790", "192.168.1.42"},
		{"10.0.0.1", "10.0.0.1"},
		{"[::1]:18790", "::1"},
		{"::1", "::1"},
		{"[2001:db8::1]:443", "2001:db8::1"},
		{"", ""},
	}
	for _, tc := range ipCases {
		if got := remoteIPString(tc.addr); got != tc.want {
			t.Fatalf("remoteIPString(%q) = %q, want %q", tc.addr, got, tc.want)
		}
	}
}

func TestR11WriteErrorParity(t *testing.T) {
	msgs := []string{
		"unauthorized",
		"pebble host-daemon is not linked for remote target",
		`quoted "error" <tag> & \backslash`,
		strings.Repeat("x", 300),
	}
	for _, msg := range msgs {
		recFast := httptest.NewRecorder()
		writeError(recFast, http.StatusBadRequest, msg)

		recRef := httptest.NewRecorder()
		writeJSON(recRef, http.StatusBadRequest, errorResponse{Error: msg})

		if recFast.Code != recRef.Code {
			t.Fatalf("status mismatch for %q: %d vs %d", msg, recFast.Code, recRef.Code)
		}
		if !bytes.Equal(recFast.Body.Bytes(), recRef.Body.Bytes()) {
			t.Fatalf("body mismatch for %q:\ngot:  %q\nwant: %q", msg, recFast.Body.String(), recRef.Body.String())
		}
	}
}

func TestR11EventBrokerSingleBufferParity(t *testing.T) {
	b := newEventBroker()
	ch, unsub := b.subscribe()
	defer unsub()

	payload := map[string]any{"action": "updated", "id": "item-42"}
	n := b.publishInternal("vault_changed", payload, false)
	if n != 1 {
		t.Fatalf("publishInternal returned %d, want 1", n)
	}
	ev := <-ch
	wantData, _ := json.Marshal(payload)
	if !bytes.Contains(ev.Wire, []byte("event: vault_changed\n")) {
		t.Fatalf("SSE wire frame missing event header: %q", string(ev.Wire))
	}
	if !bytes.Contains(ev.Wire, []byte("id: "+ev.ID+"\n")) || ev.ID == "" {
		t.Fatalf("SSE wire frame missing epoch:seq id header: %q", string(ev.Wire))
	}
	if !bytes.Equal(ev.Data, wantData) {
		t.Fatalf("SSE data mismatch:\ngot:  %q\nwant: %q", string(ev.Data), string(wantData))
	}
}

func TestR11NormalizePermissionsOwnedParity(t *testing.T) {
	src := &desktop.PermissionsResponse{
		Platform: "darwin",
		Target:   "local",
		Items: []desktop.PermissionItem{
			{ID: "screen_recording", Status: "granted"},
			{ID: "accessibility", Status: "denied"},
		},
	}
	want := normalizePermissionsResponse(src, "host:peer-1")
	got := normalizePermissionsResponseOwned(cloneLocalPermissionsResponse(src), "host:peer-1")
	wb, _ := json.Marshal(want)
	gb, _ := json.Marshal(got)
	if !bytes.Equal(gb, wb) {
		t.Fatalf("normalizePermissionsResponseOwned mismatch:\ngot:  %s\nwant: %s", gb, wb)
	}
}

// --- Round-11 before/after benchmarks ---

func legacyIsLoopbackRemoteAddr(remoteAddr string) bool {
	addr := trimASCIIWhitespace(remoteAddr)
	if addr == "" {
		return false
	}
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		return ap.Addr().IsLoopback()
	}
	return false
}

func BenchmarkR11IsLoopbackRemoteAddr(b *testing.B) {
	addr := "127.0.0.1:54321"
	b.Run("before_netip_parse", func(b *testing.B) {
		b.ReportAllocs()
		var ok bool
		for i := 0; i < b.N; i++ {
			ok = legacyIsLoopbackRemoteAddr(addr)
		}
		if !ok {
			b.Fatal("expected true")
		}
	})
	b.Run("after_fast_loopback", func(b *testing.B) {
		b.ReportAllocs()
		var ok bool
		for i := 0; i < b.N; i++ {
			ok = isLoopbackRemoteAddr(addr)
		}
		if !ok {
			b.Fatal("expected true")
		}
	})
}

func legacyRemoteIPString(remoteAddr string) string {
	addr := trimASCIIWhitespace(remoteAddr)
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		return ap.Addr().String()
	}
	return addr
}

func BenchmarkR11RemoteIPString(b *testing.B) {
	addr := "192.168.1.42:54321"
	b.Run("before_netip_string_alloc", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for i := 0; i < b.N; i++ {
			s = legacyRemoteIPString(addr)
		}
		if s == "" {
			b.Fatal("empty")
		}
	})
	b.Run("after_zero_alloc_slice", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for i := 0; i < b.N; i++ {
			s = remoteIPString(addr)
		}
		if s == "" {
			b.Fatal("empty")
		}
	})
}

func BenchmarkR11WriteError(b *testing.B) {
	msg := "pebble host-daemon is not linked for remote target"
	b.Run("before_writeJSON_reflection", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			writeJSON(rec, http.StatusServiceUnavailable, errorResponse{Error: msg})
		}
	})
	b.Run("after_stack_fast_path", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			writeError(rec, http.StatusServiceUnavailable, msg)
		}
	})
}

func BenchmarkR11EventBrokerPublish(b *testing.B) {
	payload := struct {
		Action string `json:"action"`
		ID     string `json:"id"`
	}{Action: "updated", ID: "vault-item-123"}

	b.Run("before_marshal_plus_buildSSEFrame", func(b *testing.B) {
		br := newEventBroker()
		ch, unsub := br.subscribe()
		defer unsub()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			data, _ := json.Marshal(payload)
			br.publishRawInternal("vault_changed", data, false)
			<-ch
		}
	})
	b.Run("after_single_buffer_publish", func(b *testing.B) {
		br := newEventBroker()
		ch, unsub := br.subscribe()
		defer unsub()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			br.publishInternal("vault_changed", payload, false)
			<-ch
		}
	})
}

func BenchmarkR11NormalizePermissionsOwned(b *testing.B) {
	base := &desktop.PermissionsResponse{
		Platform: "darwin",
		Target:   "local",
		Items: []desktop.PermissionItem{
			{ID: "screen_recording", Status: "granted"},
			{ID: "accessibility", Status: "granted"},
		},
	}
	b.Run("before_double_clone", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			cloned := cloneLocalPermissionsResponse(base)
			_ = normalizePermissionsResponse(cloned, "local")
		}
	})
	b.Run("after_owned_in_place", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			cloned := cloneLocalPermissionsResponse(base)
			_ = normalizePermissionsResponseOwned(cloned, "local")
		}
	})
}

func BenchmarkR11RequirePeerPolicyDenied(b *testing.B) {
	s := New(Config{})
	deny := false
	_, _ = s.settings.Patch(HostSettingsPatch{AllowPeerView: &deny})
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/frame", nil)

	b.Run("before_map_writeJSON", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			writeJSON(rec, http.StatusForbidden, map[string]any{
				"error": "peer viewing is disabled by host policy",
				"code":  "peer_view_disabled",
			})
		}
	})
	b.Run("after_preencoded_json", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			rec := httptest.NewRecorder()
			_ = s.requirePeerViewPolicy(rec, req)
		}
	})
}
