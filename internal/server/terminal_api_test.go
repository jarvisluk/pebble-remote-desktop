package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/terminal"
)

func TestDirectTerminalLocalLifecycleAndZeroVideoOverhead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix shell PTY test")
	}

	var displaysCalled atomic.Int32
	srv := New(Config{
		Hostname: "test-mac",
		NodeID:   "node-local-1",
		DisplaysFn: func(context.Context) []DisplayInfo {
			displaysCalled.Add(1)
			return nil
		},
	})
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	token := srv.LocalSessionToken()

	doReq := func(method, path string, body any) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
		req, err := http.NewRequest(method, ts.URL+path, &buf)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", method, path, err)
		}
		return resp
	}

	// 1. Targets includes local host.
	resp := doReq(http.MethodGet, "/api/terminal/targets", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("targets status = %d, want 200", resp.StatusCode)
	}
	var targetsResp struct {
		Targets []terminal.TargetInfo `json:"targets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&targetsResp); err != nil {
		t.Fatalf("decode targets: %v", err)
	}
	resp.Body.Close()
	if len(targetsResp.Targets) == 0 || !targetsResp.Targets[0].Local || targetsResp.Targets[0].Name != "test-mac" {
		t.Fatalf("unexpected targets: %+v", targetsResp.Targets)
	}

	// 2. Create two simultaneous terminal sessions (multi-tab isolation).
	resp1 := doReq(http.MethodPost, "/api/terminals", map[string]any{
		"target": "local",
		"cols":   100,
		"rows":   30,
	})
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("create terminal 1 status = %d, want 201", resp1.StatusCode)
	}
	var meta1 terminal.SessionInfo
	if err := json.NewDecoder(resp1.Body).Decode(&meta1); err != nil {
		t.Fatalf("decode meta1: %v", err)
	}
	resp1.Body.Close()

	resp2 := doReq(http.MethodPost, "/api/terminals", map[string]any{
		"target": "local",
		"cols":   80,
		"rows":   24,
	})
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("create terminal 2 status = %d, want 201", resp2.StatusCode)
	}
	var meta2 terminal.SessionInfo
	if err := json.NewDecoder(resp2.Body).Decode(&meta2); err != nil {
		t.Fatalf("decode meta2: %v", err)
	}
	resp2.Body.Close()
	if meta1.ID == "" || meta2.ID == "" || meta1.ID == meta2.ID {
		t.Fatalf("expected distinct terminal IDs, got %q and %q", meta1.ID, meta2.ID)
	}

	// 3. Connect WebSocket via query token (like browsers) and verify PTY echo.
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/terminals/" + meta1.ID + "/ws?token=" + token
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial terminal ws: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	inputMsg, _ := json.Marshal(terminal.WSClientMsg{Type: "input", Data: "echo PEBBLE_DIRECT_TERM_OK\n"})
	if err := conn.Write(ctx, websocket.MessageText, inputMsg); err != nil {
		t.Fatalf("write input: %v", err)
	}

	var out strings.Builder
	for !strings.Contains(out.String(), "PEBBLE_DIRECT_TERM_OK") {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read ws output: %v (collected=%q)", err, out.String())
		}
		var sm terminal.WSServerMsg
		if err := json.Unmarshal(raw, &sm); err != nil {
			continue
		}
		if sm.Type == "output" {
			decoded, _ := base64.StdEncoding.DecodeString(sm.Data)
			out.Write(decoded)
		}
	}

	// 4. Verify ZERO desktop video / capture overhead.
	if srv.hasAnyActiveVideoStream() {
		t.Fatalf("expected activeVideoStreams == 0 for terminal-only session")
	}
	if displaysCalled.Load() != 0 {
		t.Fatalf("expected zero display calls, got displays=%d", displaysCalled.Load())
	}

	// 5. List terminals returns both sessions.
	listResp := doReq(http.MethodGet, "/api/terminals", nil)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list terminals status = %d", listResp.StatusCode)
	}
	var listBody struct {
		Terminals []terminal.SessionInfo `json:"terminals"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	listResp.Body.Close()
	if len(listBody.Terminals) != 2 {
		t.Fatalf("expected 2 terminals, got %d", len(listBody.Terminals))
	}

	// 6. Delete terminal 1 cleanly without affecting terminal 2.
	delResp := doReq(http.MethodDelete, "/api/terminals/"+meta1.ID, nil)
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete terminal 1 status = %d", delResp.StatusCode)
	}
	delResp.Body.Close()

	listResp2 := doReq(http.MethodGet, "/api/terminals", nil)
	var listBody2 struct {
		Terminals []terminal.SessionInfo `json:"terminals"`
	}
	_ = json.NewDecoder(listResp2.Body).Decode(&listBody2)
	listResp2.Body.Close()
	if len(listBody2.Terminals) != 1 || listBody2.Terminals[0].ID != meta2.ID {
		t.Fatalf("expected only terminal 2 remaining, got %+v", listBody2.Terminals)
	}
}

func TestDirectTerminalRequiresControlPolicyForPeers(t *testing.T) {
	srv := New(Config{Hostname: "policy-mac", NodeID: "node-policy"})
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Disable peer control via PATCH /api/settings as local host.
	patchReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/settings", strings.NewReader(`{"allowPeerControl":false}`))
	patchReq.Header.Set("Authorization", "Bearer "+srv.LocalSessionToken())
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil {
		t.Fatalf("patch settings: %v", err)
	}
	patchResp.Body.Close()
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("patch settings status = %d", patchResp.StatusCode)
	}

	// Register a paired peer session token.
	peerToken := "peer-session-token-123456"
	srv.meshPairing.mu.Lock()
	srv.meshPairing.peers["peer-1"] = &MeshPeer{
		ID:               "peer-1",
		PeerID:           "peer-1",
		DeviceName:       "iPhone",
		SessionTokenHash: hashSessionToken(peerToken),
	}
	srv.meshPairing.rebuildTokenIndexLocked()
	srv.meshPairing.mu.Unlock()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/terminals", strings.NewReader(`{"target":"local"}`))
	req.Header.Set("Authorization", "Bearer "+peerToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do post: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for peer without control policy, got %d", resp.StatusCode)
	}
}
