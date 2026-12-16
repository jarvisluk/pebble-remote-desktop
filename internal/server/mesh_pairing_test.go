package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func newMeshTestServer(t *testing.T, dataDir string, now *time.Time, lanIPs []net.IP) *Server {
	t.Helper()
	srv := New(Config{
		Version:    "0.1.0",
		NodeID:     "node_macmini_01",
		Hostname:   "Zippy Mac Mini",
		DataDir:    dataDir,
		ListenAddr: "0.0.0.0:7890",
	})
	srv.meshPairing.nowFn = func() time.Time { return *now }
	srv.meshPairing.lanIPsFn = func() []net.IP { return lanIPs }
	return srv
}

func TestMeshInviteCreateAndQRURIParsing(t *testing.T) {
	now := time.Date(2026, 12, 17, 1, 30, 0, 0, time.UTC)
	srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("192.168.1.42")})
	h := srv.Handler()

	// POST /api/mesh/invites with empty body uses defaults (ttlSeconds=600, maxUses=5).
	rec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/mesh/invites status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Ensure enrollToken is not leaked as a separate JSON field.
	var rawMap map[string]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rawMap); err != nil {
		t.Fatalf("unmarshal raw invite: %v", err)
	}
	if _, leaked := rawMap["invite"]["enrollToken"]; leaked {
		t.Fatalf("enrollToken must not be serialized as a separate JSON field")
	}

	var resp struct {
		Invite MeshInvite `json:"invite"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal invite: %v", err)
	}
	inv := resp.Invite
	if !strings.HasPrefix(inv.ID, "inv_") || len(inv.ID) != len("inv_")+16 {
		t.Fatalf("unexpected invite id: %q", inv.ID)
	}
	if inv.HostURL != "http://192.168.1.42:7890" {
		t.Fatalf("hostUrl = %q, want http://192.168.1.42:7890", inv.HostURL)
	}
	if inv.PeerID != "node_macmini_01" || inv.Hostname != "Zippy Mac Mini" {
		t.Fatalf("unexpected peer/hostname: %+v", inv)
	}
	if inv.TTLSeconds != 600 || inv.MaxUses != 5 || inv.UsedCount != 0 {
		t.Fatalf("unexpected invite limits: %+v", inv)
	}
	if inv.CreatedAt != "2026-12-17T01:30:00Z" || inv.ExpiresAt != "2026-12-17T01:40:00Z" {
		t.Fatalf("unexpected timestamps: created=%s expires=%s", inv.CreatedAt, inv.ExpiresAt)
	}

	// Parse QR URI: pebble://pair?host=<url-encoded>&token=<hex>&peer=<nodeId>&name=<url-encoded>&invite=<id>
	u, err := url.Parse(inv.URI)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", inv.URI, err)
	}
	if u.Scheme != "pebble" || u.Host != "pair" {
		t.Fatalf("unexpected scheme/host: %s://%s", u.Scheme, u.Host)
	}
	q := u.Query()
	if q.Get("host") != inv.HostURL {
		t.Fatalf("uri host = %q, want %q", q.Get("host"), inv.HostURL)
	}
	if len(q.Get("token")) != 64 {
		t.Fatalf("expected 256-bit (64 hex char) token, got len=%d (%q)", len(q.Get("token")), q.Get("token"))
	}
	if q.Get("peer") != "node_macmini_01" {
		t.Fatalf("uri peer = %q, want node_macmini_01", q.Get("peer"))
	}
	if q.Get("name") != "Zippy Mac Mini" {
		t.Fatalf("uri name = %q, want Zippy Mac Mini", q.Get("name"))
	}
	if q.Get("invite") != inv.ID {
		t.Fatalf("uri invite = %q, want %q", q.Get("invite"), inv.ID)
	}
	if strings.Contains(inv.URI, "+") {
		t.Fatalf("expected %%20 encoding for spaces in URI, got %q", inv.URI)
	}
}

func TestMeshInviteHostURLFallbackToHostname(t *testing.T) {
	now := time.Date(2026, 12, 17, 1, 30, 0, 0, time.UTC)
	srv := New(Config{
		Version:    "0.1.0",
		NodeID:     "node_fallback",
		Hostname:   "mac-mini.local",
		ListenAddr: "127.0.0.1:7890",
	})
	srv.meshPairing.nowFn = func() time.Time { return now }
	srv.meshPairing.lanIPsFn = func() []net.IP { return nil }

	rec := doJSON(t, srv.Handler(), http.MethodPost, "/api/mesh/invites", map[string]any{
		"ttlSeconds": 120,
		"maxUses":    2,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Invite MeshInvite `json:"invite"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Invite.HostURL != "http://mac-mini.local:7890" {
		t.Fatalf("fallback hostUrl = %q, want http://mac-mini.local:7890", resp.Invite.HostURL)
	}
	if resp.Invite.TTLSeconds != 120 || resp.Invite.MaxUses != 2 {
		t.Fatalf("unexpected custom limits: %+v", resp.Invite)
	}
}

func TestMeshJoinValidWrongTokenAndPersistence(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("10.0.0.15")})
	h := srv.Handler()

	// Create invite
	rec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", map[string]any{
		"ttlSeconds": 300,
		"maxUses":    3,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	token := u.Query().Get("token")

	// Wrong token must be rejected with 401 and must not consume a use.
	badRec := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      strings.Repeat("0", 64),
		"deviceName": "Rogue Phone",
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     "peer_rogue",
	})
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401, body = %s", badRec.Code, badRec.Body.String())
	}

	// Valid join
	joinRec := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      token,
		"deviceName": "Jarvis iPhone 16 Pro",
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     "ios_peer_abc",
	})
	if joinRec.Code != http.StatusOK {
		t.Fatalf("valid join status = %d, body = %s", joinRec.Code, joinRec.Body.String())
	}
	var joinResp struct {
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	if err := json.Unmarshal(joinRec.Body.Bytes(), &joinResp); err != nil {
		t.Fatalf("unmarshal join: %v", err)
	}
	bs := joinResp.Bootstrap
	wantMeshID := mesh.MeshIDFromSeed("node_macmini_01")
	if bs.MeshID != wantMeshID {
		t.Fatalf("meshId = %q, want %q", bs.MeshID, wantMeshID)
	}
	if bs.InviterPeerID != "node_macmini_01" || bs.InviterName != "Zippy Mac Mini" {
		t.Fatalf("unexpected inviter fields: %+v", bs)
	}
	if bs.HostURL != "http://10.0.0.15:7890" || bs.Role != "client" {
		t.Fatalf("unexpected hostUrl/role: %+v", bs)
	}
	if len(bs.SessionToken) != 64 {
		t.Fatalf("expected 64-char sessionToken, got %q", bs.SessionToken)
	}
	if len(bs.Peers) != 1 || bs.Peers[0].PeerID != "ios_peer_abc" || bs.Peers[0].DeviceName != "Jarvis iPhone 16 Pro" {
		t.Fatalf("unexpected bootstrap peers: %+v", bs.Peers)
	}

	// Verify atomic persistence file exists on disk.
	peersPath := filepath.Join(dataDir, meshPeersFilename)
	if _, err := os.Stat(peersPath); err != nil {
		t.Fatalf("expected persisted peers file at %s: %v", peersPath, err)
	}

	// Re-joining with same peerId updates existing peer instead of duplicating.
	now = now.Add(30 * time.Second)
	joinRec2 := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      token,
		"deviceName": "Jarvis iPhone 16 Pro (Renamed)",
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     "ios_peer_abc",
	})
	if joinRec2.Code != http.StatusOK {
		t.Fatalf("second join status = %d, body = %s", joinRec2.Code, joinRec2.Body.String())
	}

	// Verify a fresh Server initialized with the same dataDir loads the persisted peer.
	srvReloaded := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("10.0.0.15")})
	peersRec := doJSON(t, srvReloaded.Handler(), http.MethodGet, "/api/mesh/peers", nil)
	if peersRec.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/peers status = %d", peersRec.Code)
	}
	var peersResp struct {
		Peers []MeshPeer `json:"peers"`
	}
	if err := json.Unmarshal(peersRec.Body.Bytes(), &peersResp); err != nil {
		t.Fatalf("unmarshal peers: %v", err)
	}
	if len(peersResp.Peers) != 1 || peersResp.Peers[0].DeviceName != "Jarvis iPhone 16 Pro (Renamed)" {
		t.Fatalf("unexpected reloaded peers: %+v", peersResp.Peers)
	}
	if peersResp.Peers[0].JoinedAt != "2026-12-17T02:00:00Z" || peersResp.Peers[0].LastSeenAt != "2026-12-17T02:00:30Z" {
		t.Fatalf("expected joinedAt preserved and lastSeenAt updated: %+v", peersResp.Peers[0])
	}
}

func TestMeshInviteTTLExpiryAndMaxUsesExhaustion(t *testing.T) {
	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("192.168.50.10")})
	h := srv.Handler()

	// 1. Test TTL expiry
	rec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", map[string]any{
		"ttlSeconds": 60,
		"maxUses":    5,
	})
	var expInv struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &expInv)
	expURI, _ := url.Parse(expInv.Invite.URI)
	expToken := expURI.Query().Get("token")

	// Advance clock past TTL
	now = now.Add(61 * time.Second)
	joinExp := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
		"inviteId":   expInv.Invite.ID,
		"token":      expToken,
		"deviceName": "Late Pixel",
		"os":         "android",
		"arch":       "arm64",
		"peerId":     "android_late",
	})
	if joinExp.Code != http.StatusUnauthorized {
		t.Fatalf("expired invite join status = %d, want 401, body = %s", joinExp.Code, joinExp.Body.String())
	}

	// GET /api/mesh/invites should return empty non-null slices after pruning.
	listRec := doJSON(t, h, http.MethodGet, "/api/mesh/invites", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/invites status = %d", listRec.Code)
	}
	var listResp struct {
		Invites []MeshInvite `json:"invites"`
		Peers   []MeshPeer   `json:"peers"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(listResp.Invites) != 0 || listResp.Invites == nil || listResp.Peers == nil {
		t.Fatalf("expected empty non-null slices, got %+v", listResp)
	}

	// 2. Test maxUses exhaustion
	rec2 := doJSON(t, h, http.MethodPost, "/api/mesh/invites", map[string]any{
		"ttlSeconds": 300,
		"maxUses":    2,
	})
	var maxInv struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &maxInv)
	maxURI, _ := url.Parse(maxInv.Invite.URI)
	maxToken := maxURI.Query().Get("token")

	for i, name := range []string{"Device 1", "Device 2"} {
		jr := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
			"inviteId":   maxInv.Invite.ID,
			"token":      maxToken,
			"deviceName": name,
			"os":         "android",
			"arch":       "arm64",
			"peerId":     name,
		})
		if jr.Code != http.StatusOK {
			t.Fatalf("join #%d status = %d, body = %s", i+1, jr.Code, jr.Body.String())
		}
	}

	// 3rd join must fail because maxUses=2 is exhausted.
	jr3 := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
		"inviteId":   maxInv.Invite.ID,
		"token":      maxToken,
		"deviceName": "Device 3",
		"os":         "android",
		"arch":       "arm64",
		"peerId":     "Device 3",
	})
	if jr3.Code != http.StatusUnauthorized {
		t.Fatalf("exhausted invite join status = %d, want 401, body = %s", jr3.Code, jr3.Body.String())
	}

	// GET /api/mesh/invites should prune exhausted invite and still list the 2 paired peers.
	listRec2 := doJSON(t, h, http.MethodGet, "/api/mesh/invites", nil)
	_ = json.Unmarshal(listRec2.Body.Bytes(), &listResp)
	if len(listResp.Invites) != 0 {
		t.Fatalf("expected exhausted invite pruned, got %d", len(listResp.Invites))
	}
	if len(listResp.Peers) != 2 {
		t.Fatalf("expected 2 paired peers, got %d", len(listResp.Peers))
	}
}

func TestMeshPeerListAndRevocation(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.99")})
	h := srv.Handler()

	rec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", nil)
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	token := u.Query().Get("token")

	joinRec := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      token,
		"deviceName": "iPad Pro",
		"os":         "ipados",
		"arch":       "arm64",
		"peerId":     "ipad_peer_01",
	})
	if joinRec.Code != http.StatusOK {
		t.Fatalf("join status = %d, body = %s", joinRec.Code, joinRec.Body.String())
	}
	var joinResp struct {
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	_ = json.Unmarshal(joinRec.Body.Bytes(), &joinResp)
	peerRecordID := joinResp.Bootstrap.Peers[0].ID

	// DELETE /api/mesh/peers/{id}
	delRec := doJSON(t, h, http.MethodDelete, "/api/mesh/peers/"+peerRecordID, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE peer status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
	var delResp map[string]any
	_ = json.Unmarshal(delRec.Body.Bytes(), &delResp)
	if delResp["ok"] != true {
		t.Fatalf("expected {\"ok\": true}, got %+v", delResp)
	}

	// Deleting again returns 404.
	delAgain := doJSON(t, h, http.MethodDelete, "/api/mesh/peers/"+peerRecordID, nil)
	if delAgain.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing peer status = %d, want 404", delAgain.Code)
	}

	// Verify peer list is empty both in memory and after reload.
	listRec := doJSON(t, h, http.MethodGet, "/api/mesh/peers", nil)
	var peersResp struct {
		Peers []MeshPeer `json:"peers"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &peersResp)
	if len(peersResp.Peers) != 0 {
		t.Fatalf("expected 0 peers after revoke, got %d", len(peersResp.Peers))
	}

	srvReloaded := newMeshTestServer(t, dataDir, &now, []net.IP{net.ParseIP("192.168.1.99")})
	listReloaded := doJSON(t, srvReloaded.Handler(), http.MethodGet, "/api/mesh/peers", nil)
	_ = json.Unmarshal(listReloaded.Body.Bytes(), &peersResp)
	if len(peersResp.Peers) != 0 {
		t.Fatalf("expected 0 persisted peers after revoke, got %d", len(peersResp.Peers))
	}
}

func TestMeshPairingConcurrentAccess(t *testing.T) {
	now := time.Date(2026, 12, 17, 5, 0, 0, 0, time.UTC)
	srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("192.168.1.10")})
	h := srv.Handler()

	rec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", map[string]any{
		"ttlSeconds": 600,
		"maxUses":    5,
	})
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	token := u.Query().Get("token")

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			jr := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
				"inviteId":   invResp.Invite.ID,
				"token":      token,
				"deviceName": "Concurrent Device",
				"os":         "ios",
				"arch":       "arm64",
			})
			if jr.Code == http.StatusOK {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCount != 5 {
		t.Fatalf("expected exactly 5 concurrent joins to succeed for maxUses=5, got %d", okCount)
	}
}

func TestMeshPeersMergedWithPebbleDaemon(t *testing.T) {
	const wantToken = "mesh-admin-token"
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/cluster/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"selfHostId": "junrongs-mac-mini-local-5c08",
				"mesh": map[string]any{
					"enabled": true,
					"peerId":  "e36449b4self",
				},
				"peers": []map[string]any{
					{
						"id":               "junrongs-mac-mini-local-5c08",
						"name":             "Junrongs-Mac-mini.local",
						"os":               "darwin",
						"arch":             "arm64",
						"online":           true,
						"isSelf":           true,
						"isClientDevice":   false,
						"allowPeerView":    true,
						"allowPeerControl": true,
						"desktopTarget":    "local",
						"sourceKind":       "host",
						"lastSyncAt":       "2026-12-16T19:24:06Z",
					},
					{
						"id":               "predator-a0c1",
						"peerId":           "5d433508remote",
						"name":             "predator",
						"os":               "linux",
						"arch":             "amd64",
						"online":           true,
						"isSelf":           false,
						"isClientDevice":   false,
						"allowPeerView":    true,
						"allowPeerControl": true,
						"desktopTarget":    "host:predator-a0c1",
						"sourceKind":       "host",
						"lastSyncAt":       "2026-12-16T19:24:06Z",
					},
				},
			})
		case "/api/bootstrap":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"meshEntryLinks": []string{
					"mesh://e36449b4self@192.168.31.86:4433",
					"mesh://5d433508remote@192.168.31.13:43237",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL:    mock.URL,
		Token:      wantToken,
		HTTPClient: mock.Client(),
	})
	srv := New(Config{
		Version:      "0.1.0",
		NodeID:       "e36449b4self",
		Hostname:     "Junrongs-Mac-mini.local",
		DataDir:      t.TempDir(),
		ListenAddr:   "0.0.0.0:7890",
		PebbleClient: pebbleClient,
	})
	srv.meshPairing.nowFn = func() time.Time { return now }
	srv.meshPairing.lanIPsFn = func() []net.IP { return []net.IP{net.ParseIP("192.168.31.86")} }
	h := srv.Handler()

	// GET /api/info should report pebbleLinked: true
	infoRec := doJSON(t, h, http.MethodGet, "/api/info", nil)
	if infoRec.Code != http.StatusOK {
		t.Fatalf("GET /api/info status = %d", infoRec.Code)
	}
	var infoMap map[string]any
	_ = json.Unmarshal(infoRec.Body.Bytes(), &infoMap)
	if infoMap["pebbleLinked"] != true {
		t.Fatalf("expected pebbleLinked=true in /api/info, got %+v", infoMap)
	}

	// Create invite and join a local iOS client peer.
	invRec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", nil)
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	u, _ := url.Parse(invResp.Invite.URI)
	token := u.Query().Get("token")

	joinRec := doJSON(t, h, http.MethodPost, "/api/mesh/join", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      token,
		"deviceName": "Jarvis iPhone",
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     "ios_client_01",
	})
	if joinRec.Code != http.StatusOK {
		t.Fatalf("POST /api/mesh/join status = %d, body = %s", joinRec.Code, joinRec.Body.String())
	}
	var joinResp struct {
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	if err := json.Unmarshal(joinRec.Body.Bytes(), &joinResp); err != nil {
		t.Fatalf("unmarshal join: %v", err)
	}
	if len(joinResp.Bootstrap.Peers) != 3 {
		t.Fatalf("expected 3 merged peers in bootstrap (2 Pebble hosts + 1 local iOS), got %d: %+v", len(joinResp.Bootstrap.Peers), joinResp.Bootstrap.Peers)
	}

	// Verify GET /api/mesh/peers returns all 3 merged peers with exact fields.
	peersRec := doJSON(t, h, http.MethodGet, "/api/mesh/peers", nil)
	if peersRec.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/peers status = %d", peersRec.Code)
	}
	var peersResp struct {
		Peers []MeshPeer `json:"peers"`
	}
	if err := json.Unmarshal(peersRec.Body.Bytes(), &peersResp); err != nil {
		t.Fatalf("unmarshal peers: %v", err)
	}
	if len(peersResp.Peers) != 3 {
		t.Fatalf("expected 3 merged peers, got %d", len(peersResp.Peers))
	}

	byID := make(map[string]MeshPeer, len(peersResp.Peers))
	for _, p := range peersResp.Peers {
		byID[p.ID] = p
	}
	selfPeer, ok := byID["junrongs-mac-mini-local-5c08"]
	if !ok || !selfPeer.IsSelf || selfPeer.HostURL != "http://192.168.31.86:7890" || selfPeer.DesktopTarget != "local" || selfPeer.Source != "pebble-mesh" || selfPeer.Online == nil || !*selfPeer.Online {
		t.Fatalf("unexpected self peer: %+v", selfPeer)
	}
	remotePeer, ok := byID["predator-a0c1"]
	if !ok || remotePeer.IsSelf || remotePeer.HostURL != "http://192.168.31.13:7890" || remotePeer.DesktopTarget != "host:predator-a0c1" || remotePeer.Source != "pebble-mesh" || !remotePeer.AllowPeerView || !remotePeer.AllowPeerControl {
		t.Fatalf("unexpected remote peer: %+v", remotePeer)
	}

	// Verify GET /api/mesh/invites also includes merged peers.
	invListRec := doJSON(t, h, http.MethodGet, "/api/mesh/invites", nil)
	var invListResp struct {
		Peers []MeshPeer `json:"peers"`
	}
	_ = json.Unmarshal(invListRec.Body.Bytes(), &invListResp)
	if len(invListResp.Peers) != 3 {
		t.Fatalf("expected 3 merged peers in /api/mesh/invites, got %d", len(invListResp.Peers))
	}
}
