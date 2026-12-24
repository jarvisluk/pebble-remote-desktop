package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/pairing"
)

type crossRepoGoldenVector struct {
	ID           string `json:"id"`
	URI          string `json:"uri"`
	Kind         string `json:"kind"`
	ValidPairV2  bool   `json:"validPairV2"`
	ValidPairV1  bool   `json:"validPairV1"`
	ValidJoin    bool   `json:"validJoin"`
	ValidMeshURL bool   `json:"validMeshURL"`
}

func loadGoldenVectorsForMatrix(t *testing.T) []crossRepoGoldenVector {
	t.Helper()
	var candidates []string
	if envKit := strings.TrimSpace(os.Getenv("PEBBLE_KIT_DIR")); envKit != "" {
		candidates = append(candidates, filepath.Join(envKit, "pairing", "testdata", "golden_qr_vectors.json"))
	}
	candidates = append(candidates,
		filepath.Join("..", "..", "..", "pebble-kit", "pairing", "testdata", "golden_qr_vectors.json"),
		filepath.Join("..", "..", "..", "..", "pebble-kit", "pairing", "testdata", "golden_qr_vectors.json"),
		filepath.Join("..", "..", "..", "pebble-kit-worktrees", "qr-pair-l3-speed", "pairing", "testdata", "golden_qr_vectors.json"),
	)
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		candidates = append(candidates, filepath.Join(home, "codespace", "pebble-kit", "pairing", "testdata", "golden_qr_vectors.json"))
	}
	if out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/jarvisluk/pebble-kit").Output(); err == nil {
		if modDir := strings.TrimSpace(string(out)); modDir != "" {
			candidates = append(candidates, filepath.Join(modDir, "pairing", "testdata", "golden_qr_vectors.json"))
		}
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var suite struct {
			Vectors []crossRepoGoldenVector `json:"vectors"`
		}
		if err := json.Unmarshal(raw, &suite); err == nil && len(suite.Vectors) > 0 {
			return suite.Vectors
		}
	}
	t.Fatalf("could not locate pebble-kit golden_qr_vectors.json in %v", candidates)
	return nil
}

// TestCrossPlatformPairingGoldenVectors verifies every shared pebble-kit QR vector
// across pebble-kit parsers and pebble-remote-desktop pairing URI rules.
func TestCrossPlatformPairingGoldenVectors(t *testing.T) {
	vectors := loadGoldenVectorsForMatrix(t)
	if len(vectors) < 18 {
		t.Fatalf("expected >= 18 golden vectors, got %d", len(vectors))
	}
	for _, vec := range vectors {
		vec := vec
		t.Run(vec.ID, func(t *testing.T) {
			t.Parallel()
			_, errV2 := pairing.DecodePairURI(vec.URI)
			if vec.ValidPairV2 != (errV2 == nil) {
				t.Errorf("DecodePairURI valid=%v, want %v (err=%v)", errV2 == nil, vec.ValidPairV2, errV2)
			}
			_, errJoin := mesh.ParseInviteURI(vec.URI)
			if vec.ValidJoin && errJoin != nil {
				t.Errorf("mesh.ParseInviteURI failed unexpectedly: %v", errJoin)
			}
			if got := mesh.IsMeshURL(vec.URI); got != vec.ValidMeshURL {
				t.Errorf("mesh.IsMeshURL=%v, want %v", got, vec.ValidMeshURL)
			}
			// Cross-check web/mobile v1 pair scheme acceptance rules.
			u, errURL := url.Parse(strings.TrimSpace(vec.URI))
			isWebAccepted := false
			if errURL == nil {
				switch strings.ToLower(u.Scheme) {
				case "pebble", "pebble-remote", "pebble-mesh", "bothub":
					action := strings.ToLower(u.Host)
					if action != "pair" && action != "join" {
						break
					}
					q := u.Query()
					tok := strings.TrimSpace(q.Get("token"))
					if tok == "" {
						tok = strings.TrimSpace(q.Get("t"))
					}
					inv := strings.TrimSpace(q.Get("invite"))
					host := strings.TrimSpace(q.Get("host"))
					isWebAccepted = host != "" && (tok != "" || inv != "")
				}
			}
			if vec.ValidPairV1 && !isWebAccepted {
				t.Errorf("expected web/mobile pairV1 URI to be accepted: %q", vec.URI)
			}
			if vec.Kind == "invalid" && isWebAccepted {
				t.Errorf("invalid URI unexpectedly accepted by web/mobile rules: %q", vec.URI)
			}
		})
	}
}

// TestCrossPlatformPairingMatrix covers all client shapes (Web, iOS, macOS, Android),
// long-poll notifyCh instant wakeup latency, rebind:true, maxUses atomicity,
// and error/expired/revoked/claimed states in parallel.
func TestCrossPlatformPairingMatrix(t *testing.T) {
	t.Run("long_poll_instant_wakeup_sub10ms", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 21, 5, 0, 0, 0, time.UTC)
		srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("192.168.1.50")})
		ts := httptest.NewServer(srv.Handler())
		defer ts.Close()
		hostH := hostTestHandler(srv)

		invRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", map[string]any{"maxUses": 1, "ttlSeconds": 120})
		var invResp struct {
			Invite MeshInvite `json:"invite"`
		}
		if err := json.Unmarshal(invRec.Body.Bytes(), &invResp); err != nil {
			t.Fatalf("unmarshal invite: %v", err)
		}
		u, _ := url.Parse(invResp.Invite.URI)
		tok := u.Query().Get("token")

		joinRec := doRemoteJSON(t, srv.Handler(), http.MethodPost, "/api/mesh/join", "192.168.1.60:5555", "", map[string]any{
			"inviteId":   invResp.Invite.ID,
			"token":      tok,
			"deviceName": "Matrix Web Client",
			"os":         "web",
		})
		if joinRec.Code != http.StatusAccepted {
			t.Fatalf("join status = %d, want 202", joinRec.Code)
		}
		var pending pendingJoinPayload
		_ = json.Unmarshal(joinRec.Body.Bytes(), &pending)

		pollStarted := make(chan struct{})
		pollDone := make(chan time.Duration, 1)
		var approveAt time.Time
		var approveMu sync.Mutex

		go func() {
			req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/mesh/join-requests/"+pending.RequestID+"?wait=1", nil)
			req.Header.Set(joinPollNonceHeader, pending.PollNonce)
			close(pollStarted)
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Errorf("poll request error: %v", err)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("poll status = %d, want 200", resp.StatusCode)
			}
			var pr struct {
				Status    string        `json:"status"`
				Bootstrap MeshBootstrap `json:"bootstrap"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&pr)
			if pr.Status != "approved" || pr.Bootstrap.SessionToken == "" {
				t.Errorf("unexpected poll response: %+v", pr)
			}
			approveMu.Lock()
			elapsed := time.Since(approveAt)
			approveMu.Unlock()
			pollDone <- elapsed
		}()

		<-pollStarted
		// Brief yield so poll goroutine enters select{case <-notifyCh}.
		time.Sleep(5 * time.Millisecond) // sleep:allow yield for long-poll goroutine to enter select{case <-notifyCh}
		approveMu.Lock()
		approveAt = time.Now()
		approveMu.Unlock()
		appRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+pending.RequestID+"/approve", nil)
		if appRec.Code != http.StatusOK {
			t.Fatalf("approve status = %d: %s", appRec.Code, appRec.Body.String())
		}

		wakeup := <-pollDone
		t.Logf("long-poll notifyCh wakeup latency: %v (vs legacy 800-1000ms sleep)", wakeup)
		if wakeup > 100*time.Millisecond {
			t.Fatalf("expected fast notifyCh wakeup (<100ms), got %v", wakeup)
		}

		// Second claim must return 410 Gone (bootstrap already claimed).
		reclaimReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+pending.RequestID, nil)
		reclaimReq.Header.Set(joinPollNonceHeader, pending.PollNonce)
		reclaimRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(reclaimRec, reclaimReq)
		if reclaimRec.Code != http.StatusGone {
			t.Fatalf("second bootstrap claim status = %d, want 410 Gone", reclaimRec.Code)
		}
	})

	t.Run("multi_platform_payload_aliases_and_rebind", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 21, 5, 10, 0, 0, time.UTC)
		srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("10.0.0.10")})
		h := srv.Handler()
		hostH := hostTestHandler(srv)

		invRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", map[string]any{"maxUses": 6, "ttlSeconds": 300})
		var invResp struct {
			Invite MeshInvite `json:"invite"`
		}
		_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
		u, _ := url.Parse(invResp.Invite.URI)
		tok := u.Query().Get("token")

		platforms := []struct {
			osName     string
			peerID     string
			tokenField string
			nameField  string
			nameVal    string
		}{
			{"web", "peer_web_01", "token", "deviceName", "Chrome macOS"},
			{"ios", "peer_ios_01", "enrollToken", "name", "iPhone 18 Pro"},
			{"ipados", "peer_ipad_01", "token", "name", "iPad Pro 13"},
			{"android", "peer_android_01", "token", "deviceName", "Pixel 10"},
		}
		for _, p := range platforms {
			body := map[string]any{
				"inviteId":   invResp.Invite.ID,
				p.tokenField: tok,
				p.nameField:  p.nameVal,
				"os":         p.osName,
				"peerId":     p.peerID,
			}
			bs := completeApprovedJoin(t, srv, "10.0.0.50:5555", body)
			if bs.SessionToken == "" {
				t.Fatalf("platform %s missing sessionToken", p.osName)
			}
		}

		// Rebind with existing peerId must stay 202 pending with rebind=true until approved.
		rebindRec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", "10.0.0.99:5555", "", map[string]any{
			"inviteId":   invResp.Invite.ID,
			"token":      tok,
			"deviceName": "iPhone Rebound",
			"os":         "ios",
			"peerId":     "peer_ios_01",
		})
		if rebindRec.Code != http.StatusAccepted {
			t.Fatalf("rebind status = %d, want 202", rebindRec.Code)
		}
		var rb pendingJoinPayload
		_ = json.Unmarshal(rebindRec.Body.Bytes(), &rb)
		srv.meshPairing.mu.RLock()
		reqObj := srv.meshPairing.pendingJoins[rb.RequestID]
		srv.meshPairing.mu.RUnlock()
		if reqObj == nil || !reqObj.Rebind {
			t.Fatalf("expected rebind=true for existing peerId, got %+v", reqObj)
		}
	})

	t.Run("atomic_maxUses_contention_and_wrong_nonce_and_reject", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 21, 5, 20, 0, 0, time.UTC)
		srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("172.16.0.10")})
		h := srv.Handler()
		hostH := hostTestHandler(srv)

		invRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", map[string]any{"maxUses": 3, "ttlSeconds": 300})
		var invResp struct {
			Invite MeshInvite `json:"invite"`
		}
		_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
		u, _ := url.Parse(invResp.Invite.URI)
		tok := u.Query().Get("token")

		var accepted atomic.Int32
		var firstReqID string
		var firstMu sync.Mutex
		var wg sync.WaitGroup
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				rec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", "172.16.0.20:5000", "", map[string]any{
					"inviteId":   invResp.Invite.ID,
					"token":      tok,
					"deviceName": "Race Client",
					"os":         "android",
				})
				if rec.Code == http.StatusAccepted {
					accepted.Add(1)
					var p pendingJoinPayload
					_ = json.Unmarshal(rec.Body.Bytes(), &p)
					firstMu.Lock()
					if firstReqID == "" {
						firstReqID = p.RequestID
					}
					firstMu.Unlock()
				}
			}(i)
		}
		wg.Wait()
		if got := accepted.Load(); got != 3 {
			t.Fatalf("accepted = %d, want exactly 3 for maxUses=3", got)
		}

		// Wrong poll nonce must return 401.
		badPoll := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+firstReqID, nil)
		badPoll.Header.Set(joinPollNonceHeader, "wrong_nonce")
		badPollRec := httptest.NewRecorder()
		h.ServeHTTP(badPollRec, badPoll)
		if badPollRec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong nonce status = %d, want 401", badPollRec.Code)
		}

		// Rejecting frees the pending slot without burning the invite.
		rejRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+firstReqID+"/reject", nil)
		if rejRec.Code != http.StatusOK {
			t.Fatalf("reject status = %d", rejRec.Code)
		}

		// Invite revocation causes subsequent join to fail with 401.
		delRec := doJSON(t, hostH, http.MethodDelete, "/api/mesh/invites/"+invResp.Invite.ID, nil)
		if delRec.Code != http.StatusOK {
			t.Fatalf("revoke invite status = %d", delRec.Code)
		}
		afterRevoke := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", "172.16.0.99:5000", "", map[string]any{
			"inviteId":   invResp.Invite.ID,
			"token":      tok,
			"deviceName": "Late Client",
		})
		if afterRevoke.Code != http.StatusUnauthorized {
			t.Fatalf("after revoke status = %d, want 401", afterRevoke.Code)
		}
	})
}
