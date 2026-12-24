//go:build windows

package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/procutil"
)

func TestScheduleWindowsBinarySwapEndToEnd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Pebble & Co (x86)")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(dir, "pebble-remote-desktop.exe")
	stagedPath := filepath.Join(dir, ".pebble-update-stage-123")
	if err := os.WriteFile(targetPath, []byte("old-win-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stagedPath, []byte("new-win-binary-v2"), 0o755); err != nil {
		t.Fatal(err)
	}

	child := exec.Command("cmd.exe", "/D", "/C", "ping", "-n", "2", "127.0.0.1")
	procutil.HideWindowNoConsole(child)
	if err := child.Start(); err != nil {
		t.Fatalf("start child process: %v", err)
	}

	backupPath, err := scheduleWindowsBinarySwapWithOpts(targetPath, stagedPath, child.Process.Pid, false)
	if err != nil {
		_ = child.Process.Kill()
		_ = child.Wait()
		t.Fatalf("scheduleWindowsBinarySwapWithOpts failed: %v", err)
	}
	// Simulate caller defer os.Remove(stagedPath); swap must still succeed via localStage.
	_ = os.Remove(stagedPath)

	_ = child.Wait()

	deadline := time.Now().Add(15 * time.Second)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, rErr := os.ReadFile(targetPath)
		if rErr == nil && string(data) == "new-win-binary-v2" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for Windows swap helper; target=%q err=%v", string(data), rErr)
		}
		<-ticker.C
	}

	gotBackup, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("read backup file: %v", err)
	}
	if string(gotBackup) != "old-win-binary" {
		t.Fatalf("unexpected backup content: %q", string(gotBackup))
	}
	if !HasPendingRollback(targetPath) {
		t.Fatalf("expected rollback marker and backup to be present after Windows swap")
	}
	MarkUpdateHealthy(targetPath)
	CleanupStaleBackup(targetPath)
}

func TestRunApplyPreservesStageFileOnWindowsDeferredSwap(t *testing.T) {
	newBinary := []byte("windows-deferred-binary-payload")
	sumBytes := sha256.Sum256(newBinary)
	sumHex := hex.EncodeToString(sumBytes[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			m := Manifest{
				SchemaVersion: 1,
				Repo:          "jarvisluk/pebble-remote-desktop",
				Channels: map[string]*ReleaseInfo{
					ChannelStable: {
						Version: "2.0.0",
						Build:   99,
						Tag:     "v2.0.0",
						Assets: map[string]ReleaseAsset{
							runtime.GOOS + "-" + runtime.GOARCH: {
								URL:    srv.URL + "/bin",
								SHA256: sumHex,
								Size:   int64(len(newBinary)),
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/bin":
			_, _ = w.Write(newBinary)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tmpDir := t.TempDir()
	targetPath := filepath.Join(tmpDir, "pebble-remote-desktop.exe")
	if err := os.WriteFile(targetPath, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	stagedCh := make(chan string, 1)
	restartDone := make(chan RestartRequest, 1)
	origSwap := scheduleWindowsBinarySwapFn
	scheduleWindowsBinarySwapFn = func(target, staged string, _ int) (string, error) {
		stagedCh <- staged
		return target + ".bak", nil
	}
	t.Cleanup(func() { scheduleWindowsBinarySwapFn = origSwap })

	mgr := NewManager(Options{
		StateDir:          filepath.Join(tmpDir, "state"),
		CurrentVersion:    "1.0.0",
		CurrentBuild:      10,
		ManifestURL:       srv.URL + "/manifest.json",
		InstallTargetPath: targetPath,
		OnRestart: func(req RestartRequest) {
			restartDone <- req
		},
	})
	defer mgr.Close()

	st := mgr.CheckNow(context.Background(), "", "")
	if st.State != StateAvailable {
		t.Fatalf("expected StateAvailable, got %+v", st)
	}
	if _, err := mgr.StartApply(context.Background(), ApplyOptions{DrainTimeoutSec: 5}); err != nil {
		t.Fatalf("StartApply failed: %v", err)
	}

	var recordedStage string
	select {
	case recordedStage = <-stagedCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for scheduled Windows swap")
	}
	select {
	case <-restartDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for OnRestart")
	}
	mgr.mu.Lock()
	doneCh := mgr.applyDone
	mgr.mu.Unlock()
	if doneCh != nil {
		select {
		case <-doneCh:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for runApply goroutine to finish")
		}
	}

	// Even after runApply returns and defers execute, stagePath must remain intact for the detached helper.
	got, err := os.ReadFile(recordedStage)
	if err != nil {
		t.Fatalf("stage file was prematurely removed after runApply returned: %v", err)
	}
	if string(got) != string(newBinary) {
		t.Fatalf("unexpected stage file payload: %q", string(got))
	}
}
