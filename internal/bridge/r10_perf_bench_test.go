package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
)

// --- Correctness tests for Round-10 bridge optimizations ---

func TestR10ApplySnapshotToFocusParity(t *testing.T) {
	snap := &desktop.AXSnapshotResult{
		Refs: map[string]desktop.AXRefEntry{
			"e1": {Role: "AXButton", Name: "Reload", Value: ""},
			"e2": {Role: "AXTextField", Name: "Address and Search Bar", Value: "https://github.com/login"},
			"e3": {Role: "AXSecureTextField", Name: "Password", Value: "", Focused: true},
		},
	}
	var fc autofill.FocusContext
	applySnapshotToFocus(&fc, snap, true, true)
	if fc.URL != "https://github.com/login" {
		t.Fatalf("URL = %q, want https://github.com/login", fc.URL)
	}
	if !fc.IsSecureField || fc.FocusedRole != "AXSecureTextField" {
		t.Fatalf("expected secure field, got %+v", fc)
	}
}

func TestR10IsSameOriginWSRequestFastPath(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/v2/video", nil)
	req.Host = "127.0.0.1:18790"
	req.Header.Set("Origin", "http://127.0.0.1:18790")
	if !isSameOriginWSRequest(req) {
		t.Fatal("expected same-origin match")
	}

	reqEvil := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/v2/video", nil)
	reqEvil.Host = "127.0.0.1:18790"
	reqEvil.Header.Set("Origin", "http://evil.example:18790")
	if isSameOriginWSRequest(reqEvil) {
		t.Fatal("expected cross-origin rejection")
	}
}

func TestR10TieredWSFrameBufPool(t *testing.T) {
	small := acquireWSFrameBufForKind(wsProxyKindControl)
	if small.Cap() > wsProxySmallMaxPooledBytes {
		t.Fatalf("expected small pool cap <= %d, got %d", wsProxySmallMaxPooledBytes, small.Cap())
	}
	_, _ = small.WriteString(`{"type":"mouse_move","x":0.5,"y":0.5}`)
	releaseWSFrameBuf(small)

	vid := acquireWSFrameBufForKind(wsProxyKindVideo)
	if vid.Cap() < wsProxyInitBufBytes {
		t.Fatalf("expected video pool cap >= %d, got %d", wsProxyInitBufBytes, vid.Cap())
	}
	releaseWSFrameBuf(vid)
}

// --- Round-10 before/after benchmarks ---

func BenchmarkR10FetchDesktopPermissionsCacheHit(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "r10-bench-token",
	})
	resp := &desktop.PermissionsResponse{
		Platform: "darwin",
		Target:   "local",
		Items: []desktop.PermissionItem{
			{ID: "screen_recording", Status: "granted"},
			{ID: "accessibility", Status: "granted"},
		},
	}
	entry := cachedPermsEntry{
		resp:      resp,
		expiresAt: time.Now().Add(time.Hour).UnixNano(),
	}
	c.permsCache = map[string]cachedPermsEntry{"local": entry}
	c.lastPerms.Store(&lastPermsEntry{target: "local", entry: entry})

	b.Run("before_rlock_map", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				now := time.Now().UnixNano()
				c.permsMu.RLock()
				e, ok := c.permsCache["local"]
				c.permsMu.RUnlock()
				if !ok || now >= e.expiresAt {
					b.Fatal("miss")
				}
				_ = clonePermissionsResponse(e.resp)
			}
		})
	})

	b.Run("after_atomic_lastPerms", func(b *testing.B) {
		b.ReportAllocs()
		ctx := context.Background()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				got, err := c.FetchDesktopPermissions(ctx, "local")
				if err != nil || got == nil {
					b.Fatalf("unexpected err=%v", err)
				}
			}
		})
	})
}

func BenchmarkR10ProxyVaultRequestCacheHit(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "r10-bench-token",
	})
	body := []byte(`{"items":[{"id":"1","title":"GitHub"}]}`)
	entry := cachedVaultResponse{
		statusCode:         http.StatusOK,
		contentTypeSlice:   defaultVaultContentTypeHeader,
		contentLengthSlice: []string{"38"},
		body:               body,
		expiresAt:          time.Now().Add(time.Hour).UnixNano(),
	}
	c.vaultCache = map[string]cachedVaultResponse{"/api/vault/items": entry}
	c.lastVault.Store(&lastVaultEntry{key: "/api/vault/items", entry: entry})

	b.Run("before_rlock_map", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				now := time.Now().UnixNano()
				c.vaultMu.RLock()
				e, ok := c.vaultCache["/api/vault/items"]
				c.vaultMu.RUnlock()
				if !ok || now >= e.expiresAt {
					b.Fatal("miss")
				}
				rec := httptest.NewRecorder()
				writeCachedVaultResponse(rec, e)
			}
		})
	})

	b.Run("after_atomic_lastVault", func(b *testing.B) {
		b.ReportAllocs()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/vault/items", nil)
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				rec := httptest.NewRecorder()
				if err := c.ProxyVaultRequest(rec, req); err != nil {
					b.Fatal(err)
				}
			}
		})
	})
}

func legacyIsSameOriginWSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	rawOrigin := strings.TrimSpace(r.Header.Get("Origin"))
	if rawOrigin == "" {
		return true
	}
	reqHost := strings.TrimSpace(r.Host)
	if reqHost == "" {
		return false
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

func BenchmarkR10IsSameOriginWSRequest(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18790/api/desktop/v2/video", nil)
	req.Host = "127.0.0.1:18790"
	req.Header.Set("Origin", "http://127.0.0.1:18790")

	b.Run("before_urlParse", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if !legacyIsSameOriginWSRequest(req) {
				b.Fatal("expected match")
			}
		}
	})
	b.Run("after_fastPath", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if !isSameOriginWSRequest(req) {
				b.Fatal("expected match")
			}
		}
	})
}

func legacyApplySnapshotToFocus(fc *autofill.FocusContext, snap *desktop.AXSnapshotResult, includeURL, includeAX bool) {
	if fc == nil || snap == nil {
		return
	}
	for _, ref := range snap.Refs {
		needURL := includeURL && fc.URL == ""
		needAX := includeAX && !fc.IsSecureField
		if !needURL && !needAX {
			break
		}
		if needURL {
			val := strings.TrimSpace(ref.Value)
			if val != "" {
				if looksLikeURL(val) {
					fc.URL = val
				} else {
					nameLower := strings.ToLower(strings.TrimSpace(ref.Name))
					if strings.Contains(nameLower, "address") || strings.Contains(nameLower, "url") {
						fc.URL = val
					}
				}
			}
		}
		if needAX {
			roleLower := strings.ToLower(strings.TrimSpace(ref.Role))
			if strings.Contains(roleLower, "securetextfield") || strings.Contains(roleLower, "password") {
				fc.FocusedRole = ref.Role
				fc.FocusedLabel = ref.Name
				fc.IsSecureField = true
			} else if fc.FocusedRole == "" && (roleLower == "axtextfield" || roleLower == "axtextarea" || roleLower == "axcombobox") {
				fc.FocusedRole = ref.Role
				fc.FocusedLabel = ref.Name
			}
		}
	}
}

func BenchmarkR10ApplySnapshotToFocus(b *testing.B) {
	refs := make(map[string]desktop.AXRefEntry, 100)
	for i := 0; i < 98; i++ {
		refs["e"+strconv.Itoa(i)] = desktop.AXRefEntry{Role: "AXStaticText", Name: "Toolbar Label Item", Value: "Some Text Value"}
	}
	refs["e98"] = desktop.AXRefEntry{Role: "AXTextField", Name: "Address Bar", Value: "https://example.com/signin"}
	refs["e99"] = desktop.AXRefEntry{Role: "AXSecureTextField", Name: "Password", Value: "", Focused: true}
	snap := &desktop.AXSnapshotResult{Refs: refs}

	b.Run("before_toLower_allocs", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var fc autofill.FocusContext
			legacyApplySnapshotToFocus(&fc, snap, true, true)
			if !fc.IsSecureField {
				b.Fatal("expected secure")
			}
		}
	})
	b.Run("after_zeroAlloc_asciiFold", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			var fc autofill.FocusContext
			applySnapshotToFocus(&fc, snap, true, true)
			if !fc.IsSecureField {
				b.Fatal("expected secure")
			}
		}
	})
}
