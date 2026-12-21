package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

type mockSiblingDaemon struct {
	mu         sync.RWMutex
	token      string
	totalItems int
	healthy    atomic.Bool
	ln         net.Listener
	srv        *http.Server
	url        string
}

func startMockSiblingDaemon(t *testing.T, addr string, token string, initialItems int) *mockSiblingDaemon {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("listen mock sibling daemon on %s: %v", addr, err)
	}
	d := &mockSiblingDaemon{
		token:      token,
		totalItems: initialItems,
		ln:         ln,
		url:        "http://" + ln.Addr().String(),
	}
	d.healthy.Store(true)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		if !d.healthy.Load() {
			http.Error(w, `{"ok":false}`, http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"status":"ok"}`)
	})
	mux.HandleFunc("/api/vault/status", func(w http.ResponseWriter, r *http.Request) {
		d.mu.RLock()
		wantTok := d.token
		items := d.totalItems
		d.mu.RUnlock()
		if wantTok != "" {
			got := strings.TrimSpace(r.Header.Get("Authorization"))
			if got != "Bearer "+wantTok {
				http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"totalItems":  items,
			"total_items": items,
			"initialized": true,
		})
	})
	mux.HandleFunc("/api/vault/items", func(w http.ResponseWriter, r *http.Request) {
		d.mu.RLock()
		wantTok := d.token
		d.mu.RUnlock()
		if wantTok != "" && strings.TrimSpace(r.Header.Get("Authorization")) != "Bearer "+wantTok {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	})
	mux.HandleFunc("/api/cluster/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"peers":[]}`)
	})
	mux.HandleFunc("/api/bootstrap", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"peers":[]}`)
	})
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		fl, ok := w.(http.Flusher)
		if ok {
			_, _ = io.WriteString(w, ": ready\n\n")
			fl.Flush()
		}
		<-r.Context().Done()
	})

	d.srv = &http.Server{Handler: mux}
	go func() { _ = d.srv.Serve(ln) }()
	return d
}

func (d *mockSiblingDaemon) stop() {
	if d == nil || d.srv == nil {
		return
	}
	d.healthy.Store(false)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = d.srv.Shutdown(ctx)
	_ = d.ln.Close()
}

func reserveLoopbackPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func waitForHTTPJSON(t *testing.T, url string, bearerToken string, timeout time.Duration, pred func(status int, body map[string]any) bool) map[string]any {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	var lastErr error
	var lastStatus int
	var lastBody string
	for time.Now().Before(deadline) {
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			t.Fatalf("build request for %s: %v", url, err)
		}
		if bearerToken != "" {
			req.Header.Set("Authorization", "Bearer "+bearerToken)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			<-ticker.C
			continue
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		lastStatus = resp.StatusCode
		lastBody = string(raw)
		var decoded map[string]any
		if json.Unmarshal(raw, &decoded) == nil && pred(resp.StatusCode, decoded) {
			return decoded
		}
		<-ticker.C
	}
	t.Fatalf("timed out waiting for %s (lastStatus=%d lastErr=%v lastBody=%s)", url, lastStatus, lastErr, lastBody)
	return nil
}

func waitForLocalSessionToken(t *testing.T, dataDir string, timeout time.Duration) string {
	t.Helper()
	tokenPath := filepath.Join(dataDir, "local-session.token")
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(tokenPath)
		if err == nil {
			if tok := strings.TrimSpace(string(raw)); tok != "" {
				return tok
			}
		}
		<-ticker.C
	}
	t.Fatalf("timed out waiting for local-session.token at %s", tokenPath)
	return ""
}

func TestLinkPebbleDualProcessSmoke(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping dual-process --link-pebble smoke test in -short mode")
	}

	tmpHome := t.TempDir()
	pebbleDir := filepath.Join(tmpHome, ".pebble")
	dataDir := filepath.Join(tmpHome, "prd-data")
	if err := os.MkdirAll(pebbleDir, 0o700); err != nil {
		t.Fatalf("mkdir pebbleDir: %v", err)
	}

	// Provision a real post-quantum sibling Mesh identity under isolated HOME/.pebble.
	siblingIDPath := mesh.IdentityPath(pebbleDir)
	siblingID, err := bridge.LoadOrCreateIdentityAt(siblingIDPath)
	if err != nil {
		t.Fatalf("create sibling identity: %v", err)
	}
	wantNodeID := siblingID.PeerID.ShortString()
	if wantNodeID == "" {
		t.Fatalf("expected non-empty sibling peer short ID")
	}

	// Write sibling agent token used by PebbleDaemonClient.
	const initialToken = "tok-sibling-smoke-v1"
	tokenPath := filepath.Join(pebbleDir, "agent-vault.token")
	if err := os.WriteFile(tokenPath, []byte(initialToken+"\n"), 0o600); err != nil {
		t.Fatalf("write agent-vault.token: %v", err)
	}

	// Honor optional PEBBLE_BIN if provided; otherwise run the deterministic mock sibling daemon.
	siblingAddr := reserveLoopbackPort(t)
	siblingURL := "http://" + siblingAddr
	var siblingProc *exec.Cmd
	var mockSibling *mockSiblingDaemon
	if pebbleBin := strings.TrimSpace(os.Getenv("PEBBLE_BIN")); pebbleBin != "" {
		if _, statErr := os.Stat(pebbleBin); statErr != nil {
			t.Fatalf("PEBBLE_BIN=%q not accessible: %v", pebbleBin, statErr)
		}
		siblingProc = exec.Command(pebbleBin, "--addr", siblingAddr, "--data-dir", pebbleDir)
		siblingProc.Env = append(os.Environ(), "HOME="+tmpHome)
		if err := siblingProc.Start(); err != nil {
			t.Fatalf("start PEBBLE_BIN=%q: %v", pebbleBin, err)
		}
		defer func() {
			if siblingProc.Process != nil {
				_ = siblingProc.Process.Kill()
				_, _ = siblingProc.Process.Wait()
			}
		}()
	} else {
		mockSibling = startMockSiblingDaemon(t, siblingAddr, initialToken, 3)
		defer func() {
			if mockSibling != nil {
				mockSibling.stop()
			}
		}()
	}

	// Compile real pebble-remote-desktop binary into temp dir.
	prdBin := filepath.Join(t.TempDir(), "pebble-remote-desktop")
	buildCmd := exec.Command("go", "build", "-o", prdBin, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build pebble-remote-desktop binary: %v\n%s", err, string(out))
	}

	prdAddr := reserveLoopbackPort(t)
	prdURL := "http://" + prdAddr
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	prdCmd := exec.CommandContext(
		ctx,
		prdBin,
		"--link-pebble",
		"--addr", prdAddr,
		"--data-dir", dataDir,
		"--pebble-url", siblingURL,
	)
	prdCmd.Env = append(
		os.Environ(),
		"HOME="+tmpHome,
		"XDG_CONFIG_HOME="+filepath.Join(tmpHome, ".config"),
		"XDG_DATA_HOME="+filepath.Join(tmpHome, ".local", "share"),
		"PEBBLE_AGENT_TOKEN_PATH="+tokenPath,
	)
	var logBuf syncBuffer
	prdCmd.Stdout = &logBuf
	prdCmd.Stderr = &logBuf
	if err := prdCmd.Start(); err != nil {
		t.Fatalf("start pebble-remote-desktop: %v", err)
	}
	defer func() {
		cancel()
		_ = prdCmd.Wait()
	}()

	// Wait for loopback session token published by pebble-remote-desktop.
	prdToken := waitForLocalSessionToken(t, dataDir, 10*time.Second)

	// 1. Verify auto-discovered sibling identity & shared meshId (nodeId).
	info := waitForHTTPJSON(t, prdURL+"/api/info", prdToken, 10*time.Second, func(status int, body map[string]any) bool {
		return status == http.StatusOK && body["nodeId"] != nil
	})
	gotNodeID, _ := info["nodeId"].(string)
	if gotNodeID != wantNodeID {
		t.Fatalf("shared mesh nodeId mismatch: got %q, want %q\nlogs:\n%s", gotNodeID, wantNodeID, logBuf.String())
	}

	// If using an external PEBBLE_BIN, just verify health + vault status responds cleanly.
	if mockSibling == nil {
		waitForHTTPJSON(t, prdURL+"/api/vault/status", prdToken, 10*time.Second, func(status int, body map[string]any) bool {
			return status == http.StatusOK
		})
		return
	}

	// 2. Verify Vault proxy returns live sibling state (totalItems=3).
	waitForHTTPJSON(t, prdURL+"/api/vault/status", prdToken, 10*time.Second, func(status int, body map[string]any) bool {
		if status != http.StatusOK {
			return false
		}
		v, ok := body["totalItems"].(float64)
		return ok && int(v) == 3
	})

	// 3. Restart sibling daemon on the same address with refreshed state (totalItems=7)
	// and verify pebble-remote-desktop refreshes state without stale lock-in.
	mockSibling.stop()
	mockSibling = startMockSiblingDaemon(t, siblingAddr, initialToken, 7)

	waitForHTTPJSON(t, prdURL+"/api/vault/status", prdToken, 10*time.Second, func(status int, body map[string]any) bool {
		if status != http.StatusOK {
			return false
		}
		v, ok := body["totalItems"].(float64)
		return ok && int(v) == 7
	})

	// 4. Shut down sibling daemon and verify graceful fallback (no crash, no 500).
	mockSibling.stop()
	mockSibling = nil

	waitForHTTPJSON(t, prdURL+"/api/health", "", 5*time.Second, func(status int, body map[string]any) bool {
		return status == http.StatusOK
	})
	waitForHTTPJSON(t, prdURL+"/api/vault/status", prdToken, 5*time.Second, func(status int, _ map[string]any) bool {
		return status >= 200 && status < 500
	})
}

type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return fmt.Sprintf("%s", b.buf.String())
}
