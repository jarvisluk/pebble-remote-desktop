package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func BenchmarkDesktopInputLocalHTTP(b *testing.B) {
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_r6_bench",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()
	srv.sendInputFn = func(context.Context, desktop.UnifiedInput) error { return nil }
	h := srv.Handler()
	tok := srv.LocalSessionToken()
	payload := []byte(`{"kind":"mouse_move","nx":0.5,"ny":0.5}`)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/desktop/input", bytes.NewReader(payload))
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set(localTokenHeaderName, tok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkDesktopFrameCachedHTTP(b *testing.B) {
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_r6_frame_bench",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()
	fakeJPEG := bytes.Repeat([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10}, 64)
	fakeB64 := base64.StdEncoding.EncodeToString(fakeJPEG)
	srv.frameFn = func(context.Context, string, int, int) (string, error) {
		return fakeB64, nil
	}
	h := srv.Handler()
	tok := srv.LocalSessionToken()

	// Prime cache.
	warmReq := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?target=local&maxWidth=1440&quality=75", nil)
	warmReq.Host = "127.0.0.1:7890"
	warmReq.RemoteAddr = "127.0.0.1:12345"
	warmReq.Header.Set(localTokenHeaderName, tok)
	warmRec := httptest.NewRecorder()
	h.ServeHTTP(warmRec, warmReq)
	if warmRec.Code != http.StatusOK {
		b.Fatalf("warm status = %d", warmRec.Code)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/desktop/frame?target=local&maxWidth=1440&quality=75", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set(localTokenHeaderName, tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkWriteJSON(b *testing.B) {
	payload := DiagnosticsResponse{
		App:               AppName,
		Version:           "1.1.10",
		Hostname:          "Mac-Mini.local",
		OS:                "darwin",
		Arch:              "arm64",
		UptimeSeconds:     3600,
		PairedPeerCount:   4,
		ActiveInviteCount: 1,
		VaultItemCount:    42,
		AuditEventCount:   12,
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		writeJSON(rec, http.StatusOK, payload)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func BenchmarkVaultListItemsLocalHTTP(b *testing.B) {
	tmpDir := b.TempDir()
	store, err := bridge.NewFileVaultStore("")
	if err != nil {
		b.Fatalf("NewFileVaultStore: %v", err)
	}
	svc, err := vault.NewService(vault.ServiceOptions{
		StateDir:       tmpDir,
		Store:          store,
		HostIDProvider: func() string { return "mac-mini-bench" },
	})
	if err != nil {
		b.Fatalf("vault.NewService: %v", err)
	}
	defer svc.Close()

	pw := "BenchPass123!"
	for i := 0; i < 100; i++ {
		if _, err := svc.UpsertItem(vault.UpsertInput{
			Kind:     vault.KindWebsiteLogin,
			Title:    fmt.Sprintf("Service %d", i),
			URL:      fmt.Sprintf("https://service-%d.example.com", i),
			Username: fmt.Sprintf("user%d@example.com", i),
			Password: &pw,
		}); err != nil {
			b.Fatalf("UpsertItem: %v", err)
		}
	}

	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node_r6_vault_bench",
		Hostname:    "Mac-Mini.local",
		ListenAddr:  "0.0.0.0:7890",
		Vault:       svc,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()
	h := srv.Handler()
	tok := srv.LocalSessionToken()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/vault/items", nil)
		req.Host = "127.0.0.1:7890"
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set(localTokenHeaderName, tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}

func TestQueryParamFastEdgeCases(t *testing.T) {
	cases := []struct {
		raw  string
		key  string
		want string
	}{
		{"", "target", ""},
		{"target=local", "target", "local"},
		{"maxWidth=1440&quality=75&target=host%3Amini-01", "target", "host:mini-01"},
		{"q=hello+world&kind=login", "q", "hello world"},
		{"a=1&a=2", "a", "1"},
		{"flag&target=local", "flag", ""},
		{"flag&target=local", "target", "local"},
		{"other=1", "target", ""},
	}
	for _, tc := range cases {
		if got := queryParamFast(tc.raw, tc.key); got != tc.want {
			t.Errorf("queryParamFast(%q, %q) = %q, want %q", tc.raw, tc.key, got, tc.want)
		}
	}
}
