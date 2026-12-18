package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

// auditResponseWriter is a reusable http.ResponseWriter that avoids per-iteration
// httptest.ResponseRecorder buffer-growth allocations so benchmarks measure the
// server handler's own CPU and memory cost accurately.
type auditResponseWriter struct {
	hdr    http.Header
	status int
	bytes  int
}

func newAuditResponseWriter() *auditResponseWriter {
	return &auditResponseWriter{hdr: make(http.Header, 8)}
}

func (w *auditResponseWriter) Reset() {
	clear(w.hdr)
	w.status = 0
	w.bytes = 0
}

func (w *auditResponseWriter) Header() http.Header { return w.hdr }

func (w *auditResponseWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}

func (w *auditResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.bytes += len(p)
	return len(p), nil
}

func newAuditVaultServer(b *testing.B, itemCount int) (*Server, func()) {
	b.Helper()
	tmpDir := b.TempDir()
	store, err := bridge.NewFileVaultStore(filepath.Join(tmpDir, "vault.json"))
	if err != nil {
		b.Fatalf("NewFileVaultStore: %v", err)
	}
	vSvc, err := vault.NewService(vault.ServiceOptions{
		StateDir:       tmpDir,
		Store:          store,
		HostIDProvider: func() string { return "audit-node" },
	})
	if err != nil {
		b.Fatalf("vault.NewService: %v", err)
	}
	pw := "s3cret-pass-value"
	for i := 0; i < itemCount; i++ {
		host := fmt.Sprintf("app-%02d.example.com", i)
		if _, err := vSvc.UpsertItem(vault.UpsertInput{
			Kind:     "website_login",
			Title:    fmt.Sprintf("Service Login %02d", i),
			URL:      "https://" + host + "/login",
			Hosts:    []string{host},
			Username: fmt.Sprintf("user%02d@example.com", i),
			Password: &pw,
			Tags:     []string{"work", "web"},
		}); err != nil {
			b.Fatalf("UpsertItem %d: %v", i, err)
		}
	}
	auditSink := bridge.NewRingAuditSink(64)
	srv := New(Config{
		Version:     "1.1.17",
		NodeID:      "audit-node",
		Hostname:    "mac-mini.local",
		DataDir:     tmpDir,
		Vault:       vSvc,
		Audit:       auditSink,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	return srv, func() {
		srv.Close()
		vSvc.Close()
	}
}

func seedAuditMeshState(b *testing.B, srv *Server, peerCount, inviteCount, pendingCount int) {
	b.Helper()
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	exp := now.Add(10 * time.Minute)
	expStr := exp.Format(time.RFC3339)

	srv.meshPairing.mu.Lock()
	for i := 0; i < peerCount; i++ {
		id := fmt.Sprintf("peer_%02d", i)
		online := i%2 == 0
		srv.meshPairing.putPeerLocked(&MeshPeer{
			ID:               id,
			PeerID:           fmt.Sprintf("node-%02d", i),
			DeviceName:       fmt.Sprintf("Device %02d", i),
			OS:               "darwin",
			Arch:             "arm64",
			JoinedAt:         nowStr,
			LastSeenAt:       nowStr,
			Online:           &online,
			HostURL:          fmt.Sprintf("http://192.168.1.%d:7890", 20+i),
			Source:           "mesh",
			SessionTokenHash: hashSessionToken(fmt.Sprintf("tok-%02d", i)),
		})
	}
	for i := 0; i < inviteCount; i++ {
		id := fmt.Sprintf("inv_%02d", i)
		srv.meshPairing.invites[id] = &MeshInvite{
			ID:            id,
			EnrollToken:   fmt.Sprintf("enroll-%02d", i),
			URI:           "pebble://pair?host=http%3A%2F%2F192.168.1.10%3A7890&invite=" + id,
			HostURL:       "http://192.168.1.10:7890",
			PeerID:        srv.nodeID,
			Hostname:      srv.hostname,
			MeshID:        srv.defaultMeshID(),
			MeshSize:      peerCount + 1,
			CreatedAt:     nowStr,
			ExpiresAt:     expStr,
			TTLSeconds:    600,
			MaxUses:       5,
			UsedCount:     0,
			createdAtTime: now.Add(-time.Duration(i) * time.Second),
			expiresAtTime: exp,
		}
	}
	for i := 0; i < pendingCount; i++ {
		id := fmt.Sprintf("req_%02d", i)
		srv.meshPairing.pendingJoins[id] = &PendingJoinRequest{
			ID:            id,
			InviteID:      "inv_00",
			DeviceName:    fmt.Sprintf("iPhone %02d", i),
			OS:            "ios",
			Arch:          "arm64",
			PeerID:        fmt.Sprintf("ios-%02d", i),
			RemoteAddr:    fmt.Sprintf("192.168.1.%d", 100+i),
			HostURL:       "http://192.168.1.10:7890",
			Direction:     "join",
			SASCode:       fmt.Sprintf("%06d", 100000+i),
			Status:        "pending",
			CreatedAt:     nowStr,
			ExpiresAt:     expStr,
			pollNonce:     fmt.Sprintf("nonce-%02d", i),
			createdAtTime: now.Add(-time.Duration(i) * time.Second),
			expiresAtTime: exp,
			notifyCh:      make(chan struct{}),
		}
	}
	srv.meshPairing.rebuildTokenIndexLocked()
	srv.meshPairing.mu.Unlock()
}

func BenchmarkAuditVaultListItems(b *testing.B) {
	srv, cleanup := newAuditVaultServer(b, 50)
	defer cleanup()

	req := httptest.NewRequest(http.MethodGet, "/api/vault/items", nil)
	rw := newAuditResponseWriter()
	srv.handleVaultListItems(rw, req)
	if rw.status != http.StatusOK || rw.bytes == 0 {
		b.Fatalf("warm status = %d, bytes = %d", rw.status, rw.bytes)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rw.Reset()
		srv.handleVaultListItems(rw, req)
		if rw.status != http.StatusOK || rw.bytes == 0 {
			b.Fatalf("status = %d bytes = %d", rw.status, rw.bytes)
		}
	}
}

func BenchmarkAuditVaultStatus(b *testing.B) {
	srv, cleanup := newAuditVaultServer(b, 50)
	defer cleanup()

	req := httptest.NewRequest(http.MethodGet, "/api/vault/status", nil)
	rw := newAuditResponseWriter()
	srv.handleVaultStatus(rw, req)
	if rw.status != http.StatusOK || rw.bytes == 0 {
		b.Fatalf("warm status = %d, bytes = %d", rw.status, rw.bytes)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rw.Reset()
		srv.handleVaultStatus(rw, req)
		if rw.status != http.StatusOK || rw.bytes == 0 {
			b.Fatalf("status = %d bytes = %d", rw.status, rw.bytes)
		}
	}
}

func BenchmarkAuditDiagnostics(b *testing.B) {
	srv, cleanup := newAuditVaultServer(b, 50)
	defer cleanup()
	seedAuditMeshState(b, srv, 15, 5, 5)

	req := httptest.NewRequest(http.MethodGet, "/api/diagnostics", nil)
	rw := newAuditResponseWriter()
	srv.handleDiagnostics(rw, req)
	if rw.status != http.StatusOK || rw.bytes == 0 {
		b.Fatalf("warm status = %d, bytes = %d", rw.status, rw.bytes)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rw.Reset()
		srv.handleDiagnostics(rw, req)
		if rw.status != http.StatusOK || rw.bytes == 0 {
			b.Fatalf("status = %d bytes = %d", rw.status, rw.bytes)
		}
	}
}

func BenchmarkAuditAutofillMatch(b *testing.B) {
	srv, cleanup := newAuditVaultServer(b, 50)
	defer cleanup()

	body := []byte(`{"focus":{"app":"Google Chrome","bundleId":"com.google.Chrome","url":"https://app-25.example.com/login","windowTitle":"Sign in","fieldRole":"AXTextField","isSecureField":true,"targetNodeId":"audit-node"}}`)
	rw := newAuditResponseWriter()
	warmReq := httptest.NewRequest(http.MethodPost, "/api/autofill/match", bytes.NewReader(body))
	srv.handleAutofillMatch(rw, warmReq)
	if rw.status != http.StatusOK || rw.bytes == 0 {
		b.Fatalf("warm status = %d, bytes = %d", rw.status, rw.bytes)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rw.Reset()
		req := httptest.NewRequest(http.MethodPost, "/api/autofill/match", bytes.NewReader(body))
		srv.handleAutofillMatch(rw, req)
		if rw.status != http.StatusOK || rw.bytes == 0 {
			b.Fatalf("status = %d bytes = %d", rw.status, rw.bytes)
		}
	}
}

func BenchmarkAuditMeshInvitesList(b *testing.B) {
	srv := New(Config{
		Version:     "1.1.17",
		NodeID:      "audit-node",
		Hostname:    "mac-mini.local",
		ListenAddr:  "127.0.0.1:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()
	seedAuditMeshState(b, srv, 20, 10, 0)

	req := httptest.NewRequest(http.MethodGet, "/api/mesh/invites", nil)
	rw := newAuditResponseWriter()
	srv.handleMeshInvitesList(rw, req)
	if rw.status != http.StatusOK || rw.bytes == 0 {
		b.Fatalf("warm status = %d, bytes = %d", rw.status, rw.bytes)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rw.Reset()
		srv.handleMeshInvitesList(rw, req)
		if rw.status != http.StatusOK || rw.bytes == 0 {
			b.Fatalf("status = %d bytes = %d", rw.status, rw.bytes)
		}
	}
}

func BenchmarkAuditMeshJoinRequestsList(b *testing.B) {
	srv := New(Config{
		Version:     "1.1.17",
		NodeID:      "audit-node",
		Hostname:    "mac-mini.local",
		ListenAddr:  "127.0.0.1:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()
	seedAuditMeshState(b, srv, 10, 5, 10)

	req := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests", nil)
	req = req.WithContext(withAuthPrincipal(req.Context(), authPrincipal{IsHost: true}))
	rw := newAuditResponseWriter()
	srv.handleMeshJoinRequestsList(rw, req)
	if rw.status != http.StatusOK || rw.bytes == 0 {
		b.Fatalf("warm status = %d, bytes = %d", rw.status, rw.bytes)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rw.Reset()
		srv.handleMeshJoinRequestsList(rw, req)
		if rw.status != http.StatusOK || rw.bytes == 0 {
			b.Fatalf("status = %d bytes = %d", rw.status, rw.bytes)
		}
	}
}

func BenchmarkAuditStaticAsset200(b *testing.B) {
	payload := bytes.Repeat([]byte("export const pebble = 1;\n"), 1600) // ~40 KiB
	fsys := fstest.MapFS{
		"index.html":            &fstest.MapFile{Data: []byte("<!doctype html><title>Pebble</title>")},
		"assets/main-abc123.js": &fstest.MapFile{Data: payload},
	}
	h := newStaticAssetHandler(fsys)
	req := httptest.NewRequest(http.MethodGet, "/assets/main-abc123.js", nil)
	rw := newAuditResponseWriter()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rw.Reset()
		h.ServeHTTP(rw, req)
		if rw.status != http.StatusOK || rw.bytes != len(payload) {
			b.Fatalf("unexpected response: status=%d bytes=%d", rw.status, rw.bytes)
		}
	}
}

func TestAuditVaultCacheInvalidation(t *testing.T) {
	srv, cleanup := newVaultTestServerWithPebble(t, nil)
	defer cleanup()
	h := hostTestHandler(srv)

	// Warm both caches on empty vault.
	rec := doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"items":[]`)) {
		t.Fatalf("initial list: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/vault/status", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"totalItems":0`)) {
		t.Fatalf("initial status: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Create item -> caches must immediately invalidate.
	rec = doJSON(t, h, http.MethodPost, "/api/vault/items", map[string]any{
		"kind":     "website_login",
		"title":    "Audit Login",
		"url":      "https://audit.example.com",
		"username": "alice",
		"password": "secret",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var created VaultItemDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}

	rec = doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Audit Login")) {
		t.Fatalf("post-create list stale: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/vault/status", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"totalItems":1`)) {
		t.Fatalf("post-create status stale: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Update item -> caches must immediately invalidate.
	rec = doJSON(t, h, http.MethodPut, "/api/vault/items/"+created.ID, map[string]any{
		"kind":     "website_login",
		"title":    "Audit Login Updated",
		"url":      "https://audit.example.com",
		"username": "alice",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Audit Login Updated")) {
		t.Fatalf("post-update list stale: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Delete item -> caches must immediately invalidate.
	rec = doJSON(t, h, http.MethodDelete, "/api/vault/items/"+created.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"items":[]`)) {
		t.Fatalf("post-delete list stale: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/vault/status", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"totalItems":0`)) {
		t.Fatalf("post-delete status stale: code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuditMeshCachesAndExpiry(t *testing.T) {
	srv := New(Config{
		Version:     "1.1.17",
		NodeID:      "audit-node",
		Hostname:    "mac-mini.local",
		ListenAddr:  "127.0.0.1:7890",
		OwnerAuthFn: allowTestOwnerAuth,
	})
	defer srv.Close()

	now := time.Now().UTC().Truncate(time.Second)
	srv.meshPairing.nowFn = func() time.Time { return now }
	h := hostTestHandler(srv)

	// Warm invites & diagnostics caches (0 invites).
	rec := doJSON(t, h, http.MethodGet, "/api/mesh/invites", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"invites":[]`)) {
		t.Fatalf("initial invites: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/diagnostics", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"activeInviteCount":0`)) {
		t.Fatalf("initial diagnostics: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Create a 30s invite -> both invites list and diagnostics immediately reflect it.
	rec = doJSON(t, h, http.MethodPost, "/api/mesh/invites", map[string]any{"ttlSeconds": 30})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/mesh/invites", nil)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"invites":[]`)) {
		t.Fatalf("post-create invites stale: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/diagnostics", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"activeInviteCount":1`)) {
		t.Fatalf("post-create diagnostics stale: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Advance clock past 30s -> caches expire cleanly without waiting for TTL.
	now = now.Add(31 * time.Second)
	rec = doJSON(t, h, http.MethodGet, "/api/mesh/invites", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"invites":[]`)) {
		t.Fatalf("post-expiry invites stale: code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, http.MethodGet, "/api/diagnostics", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"activeInviteCount":0`)) {
		t.Fatalf("post-expiry diagnostics stale: code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuditStaticAsset200AndRangeParity(t *testing.T) {
	payload := []byte("export const pebble = 1;\n")
	fsys := fstest.MapFS{
		"index.html":            &fstest.MapFile{Data: []byte("<!doctype html><title>Pebble</title>")},
		"assets/main-abc123.js": &fstest.MapFile{Data: payload},
	}
	h := newStaticAssetHandler(fsys)

	// HEAD returns headers and empty body.
	recHead := httptest.NewRecorder()
	h.ServeHTTP(recHead, httptest.NewRequest(http.MethodHead, "/assets/main-abc123.js", nil))
	if recHead.Code != http.StatusOK || recHead.Body.Len() != 0 {
		t.Fatalf("HEAD: code=%d len=%d", recHead.Code, recHead.Body.Len())
	}
	if recHead.Header().Get("Content-Type") == "" || recHead.Header().Get("Content-Length") == "" {
		t.Fatalf("HEAD missing headers: %+v", recHead.Header())
	}

	// Range request falls through to http.FileServer and returns 206 Partial Content.
	reqRange := httptest.NewRequest(http.MethodGet, "/assets/main-abc123.js", nil)
	reqRange.Header.Set("Range", "bytes=0-5")
	recRange := httptest.NewRecorder()
	h.ServeHTTP(recRange, reqRange)
	if recRange.Code != http.StatusPartialContent || recRange.Body.String() != "export" {
		t.Fatalf("Range: code=%d body=%q", recRange.Code, recRange.Body.String())
	}
}

var _ = autofill.FocusContext{}
