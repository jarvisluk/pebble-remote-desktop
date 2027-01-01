package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

type chaosPeersResponse struct {
	Code                    string     `json:"code"`
	Error                   string     `json:"error"`
	Peers                   []MeshPeer `json:"peers"`
	Degraded                bool       `json:"degraded"`
	PebbleDaemonUnreachable bool       `json:"pebbleDaemonUnreachable"`
	SyncError               string     `json:"syncError"`
}

func startMockPebbleHostDaemon(t *testing.T, addr string) *httptest.Server {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("listen on %s: %v", addr, err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/cluster/status":
			_, _ = w.Write([]byte(`{"selfHostId":"local-mac","peers":[{"id":"peer-remote-1","peerId":"peer-remote-1","name":"studio-mac","os":"darwin","arch":"arm64","online":true,"sourceKind":"host","desktopUrl":"http://10.0.0.2:7890"}]}`))
		case "/api/bootstrap":
			_, _ = w.Write([]byte(`{"meshId":"mesh-chaos-1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	srv.Listener = ln
	srv.Start()
	return srv
}

func reserveLocalTCPAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve tcp addr: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func getMeshPeersViaHTTP(t *testing.T, baseURL string) (int, chaosPeersResponse) {
	t.Helper()
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get(baseURL + "/api/mesh/peers")
	if err != nil {
		t.Fatalf("GET /api/mesh/peers: %v", err)
	}
	defer resp.Body.Close()
	var body chaosPeersResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode /api/mesh/peers (status=%d): %v", resp.StatusCode, err)
	}
	return resp.StatusCode, body
}

func TestMeshPeersChaos_HostDaemonDisconnectAndRecovery(t *testing.T) {
	t.Run("cold_cache_disconnect_returns_503_then_recovers", func(t *testing.T) {
		daemonAddr := reserveLocalTCPAddr(t)
		daemonURL := "http://" + daemonAddr

		srv := New(Config{
			Hostname: "local-mac",
			PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
				BaseURL: daemonURL,
			}),
		})
		defer srv.Close()

		apiSrv := httptest.NewServer(hostTestHandler(srv))
		defer apiSrv.Close()

		// 1. Daemon is down with empty cache -> must return 503, never healthy 200 [].
		status, body := getMeshPeersViaHTTP(t, apiSrv.URL)
		if status != http.StatusServiceUnavailable {
			t.Fatalf("down status = %d, want 503; body=%+v", status, body)
		}
		if !body.Degraded || !body.PebbleDaemonUnreachable || body.Code != "pebble_daemon_unreachable" {
			t.Fatalf("unexpected 503 body: %+v", body)
		}

		// 2. Bring mock host-daemon up on the exact same port -> must immediately recover 200 healthy.
		daemon := startMockPebbleHostDaemon(t, daemonAddr)
		defer daemon.Close()

		status, body = getMeshPeersViaHTTP(t, apiSrv.URL)
		if status != http.StatusOK {
			t.Fatalf("recovered status = %d, want 200; body=%+v", status, body)
		}
		if body.Degraded || body.PebbleDaemonUnreachable {
			t.Fatalf("expected healthy recovery without degraded flags, got %+v", body)
		}
		if len(body.Peers) != 1 || body.Peers[0].ID != "peer-remote-1" || body.Peers[0].Online == nil || !*body.Peers[0].Online {
			t.Fatalf("expected 1 online peer after recovery, got %+v", body.Peers)
		}
	})

	t.Run("warm_cache_disconnect_returns_degraded_then_recovers", func(t *testing.T) {
		daemonAddr := reserveLocalTCPAddr(t)
		daemonURL := "http://" + daemonAddr

		daemon := startMockPebbleHostDaemon(t, daemonAddr)
		pc := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: daemonURL,
		})
		srv := New(Config{
			Hostname:     "local-mac",
			PebbleClient: pc,
		})
		defer srv.Close()

		apiSrv := httptest.NewServer(hostTestHandler(srv))
		defer apiSrv.Close()

		// 1. Healthy pull warms both server response cache and bridge cache.
		status, body := getMeshPeersViaHTTP(t, apiSrv.URL)
		if status != http.StatusOK || body.Degraded || len(body.Peers) != 1 || body.Peers[0].Online == nil || !*body.Peers[0].Online {
			t.Fatalf("initial healthy fetch failed: status=%d body=%+v", status, body)
		}

		// Seed local peer record matching the cached remote computer so a live miss with
		// empty bridge cache still exercises the degraded-200 HTTP path without sleeping 30s.
		srv.meshPairing.mu.Lock()
		srv.meshPairing.putPeerLocked(&MeshPeer{
			ID:         "peer-remote-1",
			PeerID:     "peer-remote-1",
			DeviceName: "studio-mac",
			OS:         "darwin",
			Arch:       "arm64",
			HostURL:    "http://10.0.0.2:7890",
			JoinedAt:   time.Now().Format(time.RFC3339),
			LastSeenAt: time.Now().Format(time.RFC3339),
		})
		srv.meshPairing.mu.Unlock()

		// 2. Kill mock host-daemon (simulate :3789 crash) and expire in-process caches.
		daemon.Close()
		srv.peersRespCache.Store(nil)
		pc.InvalidateMeshPeersCache()

		// 3. Must NEVER return healthy empty 200 []; must return degraded 200 preserving cached peer.
		status, body = getMeshPeersViaHTTP(t, apiSrv.URL)
		if status != http.StatusOK {
			t.Fatalf("degraded status = %d, want 200; body=%+v", status, body)
		}
		if !body.Degraded || !body.PebbleDaemonUnreachable || body.SyncError == "" {
			t.Fatalf("expected degraded=true and pebbleDaemonUnreachable=true, got %+v", body)
		}
		if len(body.Peers) == 0 {
			t.Fatalf("must never return empty peers on degraded fallback, got %+v", body)
		}
		if body.Peers[0].ID != "peer-remote-1" {
			t.Fatalf("expected preserved peer-remote-1, got %+v", body.Peers)
		}
		if srv.peersRespCache.Load() != nil {
			t.Fatal("degraded response must not be cached")
		}

		// 4. Restart mock host-daemon on the same address -> next request recovers immediately.
		daemon = startMockPebbleHostDaemon(t, daemonAddr)
		defer daemon.Close()

		status, body = getMeshPeersViaHTTP(t, apiSrv.URL)
		if status != http.StatusOK {
			t.Fatalf("recovery status = %d, want 200; body=%+v", status, body)
		}
		if body.Degraded || body.PebbleDaemonUnreachable {
			t.Fatalf("expected degraded=false after recovery, got %+v", body)
		}
		if len(body.Peers) != 1 || body.Peers[0].ID != "peer-remote-1" || body.Peers[0].Online == nil || !*body.Peers[0].Online {
			t.Fatalf("expected online peer-remote-1 after recovery, got %+v", body.Peers)
		}
	})
}
