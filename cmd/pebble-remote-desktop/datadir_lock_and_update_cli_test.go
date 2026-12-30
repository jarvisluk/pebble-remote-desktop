package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/procutil"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
	"github.com/jarvisluk/pebble-remote-desktop/internal/datalock"
	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
)

func TestDaemonRejectsDuplicateDataDirEvenOnDifferentPort(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping multi-process dataDir lock test in -short mode")
	}
	bin := sharedDaemonBinary(t)
	dataDir := t.TempDir()
	addr1 := reserveLoopbackPort(t)
	addr2 := reserveLoopbackPort(t)

	cmd1 := exec.Command(bin, "--addr", addr1, "--data-dir", dataDir)
	procutil.HideWindow(cmd1)
	if err := cmd1.Start(); err != nil {
		t.Fatalf("start primary daemon: %v", err)
	}
	defer func() {
		_ = cmd1.Process.Kill()
		_ = cmd1.Wait()
	}()

	tok1 := waitForLocalSessionToken(t, dataDir, 10*time.Second)
	waitForHTTPJSON(t, "http://"+addr1+"/api/health", "", 10*time.Second, func(status int, body map[string]any) bool {
		return status == http.StatusOK && body["ok"] == true
	})

	// Launch a second daemon on a DIFFERENT port pointing at the SAME dataDir.
	// It must fail-closed on daemon.lock without touching live local-session.token.
	cmd2 := exec.Command(bin, "--addr", addr2, "--data-dir", dataDir)
	procutil.HideWindow(cmd2)
	out, err := cmd2.CombinedOutput()
	if err == nil {
		t.Fatalf("expected second daemon sharing dataDir to fail-closed, but it exited 0; output=%s", string(out))
	}
	if !strings.Contains(string(out), "acquire dataDir lock") {
		t.Fatalf("expected dataDir lock error message, got: %s", string(out))
	}

	// Primary daemon's local-session.token must be untouched.
	rawTok, rErr := os.ReadFile(filepath.Join(dataDir, "local-session.token"))
	if rErr != nil {
		t.Fatalf("read local-session.token: %v", rErr)
	}
	if got := strings.TrimSpace(string(rawTok)); got != tok1 {
		t.Fatalf("primary local-session.token mutated: got %q want %q", got, tok1)
	}

	// Primary daemon must also hold the Vault runtime lock so rival processes cannot
	// overwrite agent-vault.token or hijack vault-ssh.sock.
	rivalStore, err := bridge.NewFileVaultStore("")
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}
	if rivalSvc, err := vault.NewService(vault.ServiceOptions{
		StateDir:           dataDir,
		Store:              rivalStore,
		RequireRuntimeLock: true,
	}); !errors.Is(err, vault.ErrRuntimeLockHeld) {
		if rivalSvc != nil {
			rivalSvc.Close()
		}
		t.Fatalf("expected vault.ErrRuntimeLockHeld while primary daemon holds dataDir, got %v", err)
	}
}

func TestUpdateCLIOfflineReadOnlyAndDaemonProxy(t *testing.T) {
	// 1. Offline status on a non-existent dataDir must not create directories.
	tmp := t.TempDir()
	missingDir := filepath.Join(tmp, "never-created")
	code := runUpdateCLI([]string{"--data-dir", missingDir, "--json", "status"})
	if code != 0 {
		t.Fatalf("offline update status exit=%d, want 0", code)
	}
	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatalf("offline update status must not create dataDir, stat err=%v", err)
	}

	// 2. When dataDir is locked by a live daemon and HTTP API is unreachable,
	// update apply must fail-closed (never run offline swap against a live daemon).
	lockedDir := filepath.Join(tmp, "locked-no-http")
	lk, err := datalock.TryAcquire(lockedDir, "live-daemon")
	if err != nil {
		t.Fatalf("TryAcquire: %v", err)
	}
	defer func() { _ = lk.Close() }()

	deadPort := reserveLoopbackPort(t)
	applyCode := runUpdateCLI([]string{"--data-dir", lockedDir, "--addr", deadPort, "apply"})
	if applyCode == 0 {
		t.Fatalf("expected update apply to fail-closed when daemon holds lock and HTTP is unreachable")
	}

	// 3. When dataDir is locked and daemon HTTP API is reachable, CLI proxies status/check
	// using X-Pebble-Local-Token.
	const testToken = "cli-proxy-local-token-123"
	if err := os.WriteFile(filepath.Join(lockedDir, "local-session.token"), []byte(testToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var statusHits, checkHits atomic.Int32
	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Pebble-Local-Token") != testToken {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/update/status":
			statusHits.Add(1)
			_ = json.NewEncoder(w).Encode(update.Status{
				CurrentVersion: "1.2.3",
				State:          update.StateUpToDate,
				Config:         update.DefaultConfig(),
			})
		case "/api/update/check":
			checkHits.Add(1)
			_ = json.NewEncoder(w).Encode(update.Status{
				CurrentVersion: "1.2.3",
				State:          update.StateUpToDate,
				Config:         update.DefaultConfig(),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockDaemon.Close()

	if c := runUpdateCLI([]string{"--data-dir", lockedDir, "--addr", mockDaemon.URL, "--json", "status"}); c != 0 {
		t.Fatalf("proxied update status exit=%d, want 0", c)
	}
	if c := runUpdateCLI([]string{"--data-dir", lockedDir, "--addr", mockDaemon.URL, "--json", "check"}); c != 0 {
		t.Fatalf("proxied update check exit=%d, want 0", c)
	}
	if statusHits.Load() != 1 || checkHits.Load() != 1 {
		t.Fatalf("expected proxied API hits status=1 check=1, got status=%d check=%d", statusHits.Load(), checkHits.Load())
	}
}
