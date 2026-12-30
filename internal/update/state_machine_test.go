package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPendingRestartDoesNotBlockSubsequentOps(t *testing.T) {
	payload := []byte("pebble-headless-v2-binary")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	platformKey := runtime.GOOS + "-" + runtime.GOARCH
	var manifestBytes []byte

	mux := http.NewServeMux()
	mux.HandleFunc("GET /update.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(manifestBytes)
	})
	mux.HandleFunc("GET /asset.bin", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	mDoc := Manifest{
		SchemaVersion: 1,
		Repo:          DefaultRepo,
		GeneratedAt:   "2026-12-30T00:00:00Z",
		Channels: map[string]*ReleaseInfo{
			"stable": {
				Version: "2.1.0",
				Build:   42,
				Tag:     "v2.1.0",
				URL:     ts.URL + "/releases/v2.1.0",
				Assets: map[string]ReleaseAsset{
					platformKey: {
						URL:    ts.URL + "/asset.bin",
						SHA256: hexSum,
						Size:   int64(len(payload)),
					},
				},
			},
		},
	}
	manifestBytes, _ = json.Marshal(mDoc)

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "pebble-remote-desktop")
	if err := os.WriteFile(binPath, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS == "windows" {
		origSwap := scheduleWindowsBinarySwapFn
		scheduleWindowsBinarySwapFn = func(targetPath, stagedPath string, _ int) (string, error) {
			return AtomicSwapBinary(targetPath, stagedPath)
		}
		t.Cleanup(func() { scheduleWindowsBinarySwapFn = origSwap })
	}

	// Headless manager with nil OnRestart must transition to StatePendingRestart
	// instead of getting stuck in IsApplyingState(StateReadyToInstall).
	mgr := NewManager(Options{
		StateDir:          filepath.Join(tmpDir, "state"),
		CurrentVersion:    "1.2.3",
		CurrentBuild:      36,
		ManifestURL:       ts.URL + "/update.json",
		InstallTargetPath: binPath,
		OnRestart:         nil,
	})
	defer mgr.Close()

	st := mgr.CheckNow(context.Background(), "", "")
	if st.State != StateAvailable {
		t.Fatalf("expected StateAvailable, got %+v", st)
	}
	if _, err := mgr.StartApply(context.Background(), ApplyOptions{}); err != nil {
		t.Fatalf("StartApply: %v", err)
	}

	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		cur := mgr.Status()
		if cur.State == StatePendingRestart {
			break
		}
		if cur.State == StateError {
			t.Fatalf("apply failed unexpectedly: %+v", cur)
		}
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for StatePendingRestart, last=%+v", cur)
		case <-ticker.C:
		}
	}

	if IsApplyingState(StatePendingRestart) {
		t.Fatalf("StatePendingRestart must not be treated as an active applying state")
	}

	// CancelApply must return immediately without error.
	if _, err := mgr.CancelApply(); err != nil {
		t.Fatalf("CancelApply after pending_restart failed: %v", err)
	}
	// CheckNow must not be permanently locked out.
	checked := mgr.CheckNow(context.Background(), "", "")
	if checked.State != StateAvailable {
		t.Fatalf("expected CheckNow to proceed after pending_restart, got %+v", checked)
	}
}

func TestReadOnlyManagerHasZeroDiskSideEffects(t *testing.T) {
	tmpDir := t.TempDir()
	binDir := filepath.Join(tmpDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(binDir, "pebble-remote-desktop")
	bakPath := binPath + ".bak"
	if err := os.WriteFile(binPath, []byte("current-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bakPath, []byte("backup-bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	missingStateDir := filepath.Join(tmpDir, "missing-state")
	manifestSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{
			SchemaVersion: 1,
			Repo:          DefaultRepo,
			Channels: map[string]*ReleaseInfo{
				"stable": {Version: "3.0.0", Build: 99},
			},
		})
	}))
	defer manifestSrv.Close()

	mgr := NewManager(Options{
		StateDir:          missingStateDir,
		CurrentVersion:    "1.0.0",
		ManifestURL:       manifestSrv.URL,
		InstallTargetPath: binPath,
		ReadOnly:          true,
	})
	defer mgr.Close()

	// Must preserve .bak file (no CleanupStaleBackup in ReadOnly mode).
	if _, err := os.Stat(bakPath); err != nil {
		t.Fatalf("ReadOnly NewManager deleted .bak file: %v", err)
	}
	// Must not create any writecheck probe files in binDir.
	entries, err := os.ReadDir(binDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range entries {
		if strings.HasPrefix(ent.Name(), ".pebble-update-writecheck") {
			t.Fatalf("ReadOnly NewManager left writecheck probe %q", ent.Name())
		}
	}

	// CheckNow in ReadOnly mode must succeed in memory without creating stateDir or update.json.
	st := mgr.CheckNow(context.Background(), "", "")
	if !st.HasUpdate || st.State != StateAvailable {
		t.Fatalf("expected ReadOnly CheckNow to detect update, got %+v", st)
	}
	if _, err := os.Stat(missingStateDir); !os.IsNotExist(err) {
		t.Fatalf("ReadOnly CheckNow must not create stateDir, stat err=%v", err)
	}

	// Mutating calls must be rejected in ReadOnly mode.
	autoCheck := false
	if _, err := mgr.UpdateConfig(ConfigPatch{AutoCheck: &autoCheck}); err == nil {
		t.Fatalf("expected UpdateConfig to fail in ReadOnly mode")
	}
	if _, err := mgr.StartApply(context.Background(), ApplyOptions{}); err == nil {
		t.Fatalf("expected StartApply to fail in ReadOnly mode")
	}
	if res := mgr.HandlePeerOffer(context.Background(), PeerOffer{Version: "3.0.0", Build: 99}); res.Accepted || res.Reason != "read_only" {
		t.Fatalf("expected HandlePeerOffer rejected with read_only, got %+v", res)
	}
}

func TestCheckPendingRollbackAndConfirmHealthy(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "pebble-remote-desktop")
	staged := filepath.Join(dir, "staged-v2")
	if err := os.WriteFile(target, []byte("v1-good"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("v2-candidate"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := AtomicSwapBinary(target, staged); err != nil {
		t.Fatalf("AtomicSwapBinary: %v", err)
	}

	// Boot 1: increments attempt from 0 -> 1, allows boot to proceed.
	rolledBack, err := CheckPendingRollback(target)
	if err != nil || rolledBack {
		t.Fatalf("first boot CheckPendingRollback = (%v, %v), want (false, nil)", rolledBack, err)
	}

	// Simulate crash before ConfirmHealthy -> Boot 2 must automatically roll back to v1-good.
	rolledBack, err = CheckPendingRollback(target)
	if err != nil || !rolledBack {
		t.Fatalf("second unconfirmed boot CheckPendingRollback = (%v, %v), want (true, nil)", rolledBack, err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "v1-good" {
		t.Fatalf("expected rollback to restore v1-good, err=%v got=%q", err, string(got))
	}
	if HasPendingRollback(target) {
		t.Fatalf("marker should be cleared after rollback")
	}

	// Swap again, boot once, confirm healthy -> marker & .bak are cleaned and future boots stay on v2.
	if err := os.WriteFile(staged, []byte("v2-healthy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := AtomicSwapBinary(target, staged); err != nil {
		t.Fatalf("second AtomicSwapBinary: %v", err)
	}
	if rb, err := CheckPendingRollback(target); err != nil || rb {
		t.Fatalf("healthy boot CheckPendingRollback = (%v, %v), want (false, nil)", rb, err)
	}
	ConfirmHealthy(target)
	if HasPendingRollback(target) {
		t.Fatalf("expected HasPendingRollback == false after ConfirmHealthy")
	}
	if _, err := os.Stat(target + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("expected .bak cleaned up after ConfirmHealthy, stat err=%v", err)
	}
	if rb, err := CheckPendingRollback(target); err != nil || rb {
		t.Fatalf("post-healthy boot CheckPendingRollback = (%v, %v), want (false, nil)", rb, err)
	}
	got, _ = os.ReadFile(target)
	if string(got) != "v2-healthy" {
		t.Fatalf("expected binary to remain v2-healthy, got %q", string(got))
	}
}
