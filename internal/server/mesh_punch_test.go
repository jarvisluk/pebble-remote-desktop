package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestMeshPunchEndpoint(t *testing.T) {
	srv, _ := newTestServer(t, nil, nil)
	h := hostTestHandler(srv)

	// 1. Standalone without mesh.Node returns 503 mesh_unavailable.
	rec := doJSON(t, h, http.MethodPost, "/api/mesh/punch", map[string]any{
		"udpAddrs": []string{"198.51.100.10:12345"},
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when mesh node unavailable, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 2. With a real mesh.Node, private LAN addresses are skipped and valid WAN addresses are punched.
	id, err := mesh.GenerateIdentity()
	if err != nil {
		t.Fatalf("generate identity: %v", err)
	}
	node, err := mesh.NewNode(mesh.NodeConfig{Identity: id})
	if err != nil {
		t.Fatalf("new mesh node: %v", err)
	}
	defer func() { _ = node.Close() }()

	srv.SetMeshPunchNodeProvider(func() *mesh.Node { return node })

	// Invalid JSON body -> 400.
	badReq := httptest.NewRequest(http.MethodPost, "/api/mesh/punch", strings.NewReader(`{invalid`))
	badReq.Host = "127.0.0.1:7890"
	badReq.RemoteAddr = "127.0.0.1:12345"
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("Origin", "http://127.0.0.1:7890")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid JSON, got %d body=%s", badRec.Code, badRec.Body.String())
	}

	okRec := doJSON(t, h, http.MethodPost, "/api/mesh/punch", map[string]any{
		"udpAddrs": []string{"192.168.1.10:7890", "198.51.100.20:41641"},
	})
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on punch, got %d body=%s", okRec.Code, okRec.Body.String())
	}
	var resp struct {
		OK      bool     `json:"ok"`
		Punched []string `json:"punched"`
		Skipped int      `json:"skipped"`
	}
	if err := json.Unmarshal(okRec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal punch response: %v body=%s", err, okRec.Body.String())
	}
	if !resp.OK || resp.Skipped != 1 {
		t.Fatalf("expected ok=true skipped=1, got %+v", resp)
	}
}

func TestMeshPunchProxiesToLinkedPebbleDaemon(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"punched":["198.51.100.30:41641"],"skipped":0}`))
	}))
	defer daemon.Close()

	srv := New(Config{
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: daemon.URL,
		}),
	})
	h := hostTestHandler(srv)

	rec := doJSON(t, h, http.MethodPost, "/api/mesh/punch", map[string]any{
		"udpAddrs": []string{"198.51.100.30:41641"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from proxied punch, got %d body=%s", rec.Code, rec.Body.String())
	}
	if gotMethod != http.MethodPost || gotPath != "/api/mesh/punch" {
		t.Fatalf("unexpected proxied request %s %s", gotMethod, gotPath)
	}
	if !strings.Contains(gotBody, "198.51.100.30:41641") {
		t.Fatalf("expected proxied body to contain target addr, got %q", gotBody)
	}
	if !strings.Contains(rec.Body.String(), `"punched":["198.51.100.30:41641"]`) {
		t.Fatalf("unexpected proxied response body=%s", rec.Body.String())
	}

	loopReq := httptest.NewRequest(http.MethodPost, "/api/mesh/punch", strings.NewReader(`{"udpAddrs":["198.51.100.30:41641"]}`))
	loopReq.Host = "127.0.0.1:7890"
	loopReq.RemoteAddr = "127.0.0.1:12345"
	loopReq.Header.Set("Content-Type", "application/json")
	loopReq.Header.Set("Origin", "http://127.0.0.1:7890")
	loopReq.Header.Set(bridge.DesktopProxyHopHeader, "1")
	loopRec := httptest.NewRecorder()
	h.ServeHTTP(loopRec, loopReq)
	if loopRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when proxy hop header prevents loop, got %d body=%s", loopRec.Code, loopRec.Body.String())
	}

	// Regression: unreachable linked daemon must produce a single 502 response without double-write corruption.
	deadDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := deadDaemon.URL
	deadDaemon.Close()
	deadSrv := New(Config{
		PebbleClient: bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: deadURL,
		}),
	})
	deadRec := doJSON(t, hostTestHandler(deadSrv), http.MethodPost, "/api/mesh/punch", map[string]any{
		"udpAddrs": []string{"198.51.100.30:41641"},
	})
	if deadRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for unreachable daemon, got %d body=%s", deadRec.Code, deadRec.Body.String())
	}
	if strings.Contains(deadRec.Body.String(), "mesh_punch_proxy_failed") {
		t.Fatalf("unexpected double-written JSON body after proxy error: %q", deadRec.Body.String())
	}
}
