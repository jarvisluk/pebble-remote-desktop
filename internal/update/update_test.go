package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseAndCompareSemVer(t *testing.T) {
	v1, ok := ParseVersion("v1.2.3")
	if !ok || v1.Normalized != "1.2.3" {
		t.Fatalf("unexpected parse v1.2.3: %+v ok=%v", v1, ok)
	}
	if !IsNewer("1.2.4", "1.2.3") {
		t.Fatalf("expected 1.2.4 > 1.2.3")
	}
	if !IsNewer("1.2.3", "1.2.3-beta.1") {
		t.Fatalf("expected 1.2.3 > 1.2.3-beta.1")
	}
	if !IsNewer("1.2.3-beta.10", "1.2.3-beta.2") {
		t.Fatalf("expected beta.10 > beta.2")
	}
	if IsNewer("1.2.3", "1.2.3") {
		t.Fatalf("expected 1.2.3 not newer than 1.2.3")
	}
}

func TestManifestEd25519AndEligibility(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes := []byte(`{"schemaVersion":1,"repo":"jarvisluk/pebble-remote-desktop","generatedAt":"2026-12-22T00:00:00Z","channels":{"stable":{"version":"2.0.0","build":40,"tag":"v2.0.0","url":"https://example.com/v2"}}}`)
	sig := ed25519.Sign(priv, manifestBytes)
	sigB64 := []byte(base64.StdEncoding.EncodeToString(sig))

	if err := VerifyManifestSignature(manifestBytes, sigB64, pub); err != nil {
		t.Fatalf("expected valid signature, got %v", err)
	}
	tampered := append([]byte(nil), manifestBytes...)
	tampered[0] = ' '
	if err := VerifyManifestSignature(tampered, sigB64, pub); ErrorCodeOf(err) != ErrCodeInvalidSignature {
		t.Fatalf("expected ErrCodeInvalidSignature for tampered body, got %v", err)
	}

	// Anti-downgrade monotonic build check
	olderBuild := &ReleaseInfo{Version: "2.0.0", Build: 35}
	if ok, reason := IsEligibleForUpdate(olderBuild, "1.2.3", 36, "node-1"); ok || reason != "build_downgrade" {
		t.Fatalf("expected build_downgrade rejection, got ok=%v reason=%q", ok, reason)
	}

	// Yanked check
	yanked := &ReleaseInfo{Version: "2.0.0", Build: 40, Yanked: true}
	if ok, reason := IsEligibleForUpdate(yanked, "1.2.3", 36, "node-1"); ok || reason != "yanked" {
		t.Fatalf("expected yanked rejection, got ok=%v reason=%q", ok, reason)
	}

	// Rollout percent check
	pctZero := 0
	if ok, reason := IsEligibleForUpdate(&ReleaseInfo{Version: "2.0.0", Build: 40, RolloutPercent: &pctZero}, "1.2.3", 36, "node-1"); ok || reason != "rollout_paused" {
		t.Fatalf("expected rollout_paused, got ok=%v reason=%q", ok, reason)
	}
	pctHundred := 100
	if ok, _ := IsEligibleForUpdate(&ReleaseInfo{Version: "2.0.0", Build: 40, RolloutPercent: &pctHundred}, "1.2.3", 36, "node-1"); !ok {
		t.Fatalf("expected eligible at rollout 100%%")
	}
}

func TestDownloadFallbackAndSHA256(t *testing.T) {
	payload := []byte("pebble-binary-v2")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "mirror down", http.StatusBadGateway)
	}))
	defer badSrv.Close()

	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer goodSrv.Close()

	tmpDir := t.TempDir()
	dest := filepath.Join(tmpDir, "bin")
	err := DownloadAssetWithFallback(context.Background(), nil, ReleaseAsset{
		URL:          badSrv.URL + "/broken",
		FallbackURLs: []string{goodSrv.URL + "/ok"},
		SHA256:       hexSum,
	}, dest, nil)
	if err != nil {
		t.Fatalf("expected fallback download to succeed, got %v", err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != string(payload) {
		t.Fatalf("downloaded bytes mismatch: %q", got)
	}

	// Bad SHA256 must fail.
	err = DownloadAssetWithFallback(context.Background(), nil, ReleaseAsset{
		URL:    goodSrv.URL + "/ok",
		SHA256: "deadbeef",
	}, filepath.Join(tmpDir, "bad"), nil)
	if ErrorCodeOf(err) != ErrCodeChecksumMismatch {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
}

func TestAtomicSwapAndRollback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "pebble-remote-desktop")
	staged := filepath.Join(dir, "staged-bin")
	if err := os.WriteFile(target, []byte("v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("v2"), 0o755); err != nil {
		t.Fatal(err)
	}

	bak, err := AtomicSwapBinary(target, staged)
	if err != nil {
		t.Fatalf("AtomicSwapBinary failed: %v", err)
	}
	if !HasPendingRollback(target) {
		t.Fatalf("expected pending rollback marker")
	}
	CleanupStaleBackup(target)
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("backup should be preserved while marker is active: %v", err)
	}
	if err := RollbackFromBackup(target); err != nil {
		t.Fatalf("RollbackFromBackup failed: %v", err)
	}
	data, _ := os.ReadFile(target)
	if string(data) != "v1" {
		t.Fatalf("expected rollback to restore v1, got %q", data)
	}
}

func TestManagerCheckApplyWithSessionDrainAndSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("pebble-new-binary")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	platformKey := runtime.GOOS + "-" + runtime.GOARCH
	var manifestBytes []byte
	var sigBytes []byte

	mux := http.NewServeMux()
	mux.HandleFunc("GET /update.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(manifestBytes)
	})
	mux.HandleFunc("GET /update.json.sig", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(sigBytes)
	})
	mux.HandleFunc("GET /asset.bin", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	mDoc := Manifest{
		SchemaVersion: 1,
		Repo:          DefaultRepo,
		GeneratedAt:   "2026-12-22T00:00:00Z",
		Channels: map[string]*ReleaseInfo{
			"stable": {
				Version: "2.0.0",
				Build:   40,
				Tag:     "v2.0.0",
				URL:     ts.URL + "/releases/v2.0.0",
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
	sigBytes = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, manifestBytes)))

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "pebble-remote-desktop")
	if err := os.WriteFile(binPath, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	releaseDrain := make(chan struct{})
	var restarted atomic.Bool
	restartDone := make(chan RestartRequest, 1)

	mgr := NewManager(Options{
		StateDir:          filepath.Join(tmpDir, "state"),
		CurrentVersion:    "1.2.3",
		CurrentBuild:      36,
		ManifestURL:       ts.URL + "/update.json",
		PublicKey:         pub,
		RequireSignature:  true,
		InstallTargetPath: binPath,
		Drain: &DrainHooks{
			Snapshot: func() DrainStatus {
				select {
				case <-releaseDrain:
					return DrainStatus{}
				default:
					return DrainStatus{ActiveViewers: 1, ActiveControllers: 1}
				}
			},
			BeginDrain: func(string) DrainStatus {
				return DrainStatus{ActiveViewers: 1, ActiveControllers: 1}
			},
			WaitDrained: func(ctx context.Context, _ func(DrainStatus)) error {
				select {
				case <-releaseDrain:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			},
		},
		OnRestart: func(req RestartRequest) {
			restarted.Store(true)
			restartDone <- req
		},
	})
	defer mgr.Close()

	st := mgr.CheckNow(context.Background(), "", "")
	if st.State != StateAvailable || !st.HasUpdate {
		t.Fatalf("expected update available, got %+v", st)
	}

	if runtime.GOOS == "windows" {
		origSwap := scheduleWindowsBinarySwapFn
		scheduleWindowsBinarySwapFn = func(targetPath, stagedPath string, _ int) (string, error) {
			return AtomicSwapBinary(targetPath, stagedPath)
		}
		t.Cleanup(func() { scheduleWindowsBinarySwapFn = origSwap })
	}
	st, err = mgr.StartApply(context.Background(), ApplyOptions{DrainTimeoutSec: 5})
	if err != nil {
		t.Fatalf("StartApply failed: %v", err)
	}

	// Wait until deferred on active remote session.
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
waitDrain:
	for {
		cur := mgr.Status()
		if cur.State == StateReadyToInstall && cur.Drain != nil && cur.Drain.Deferred {
			break waitDrain
		}
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for session drain defer state, last=%+v", cur)
		case <-ticker.C:
		}
	}
	if restarted.Load() {
		t.Fatalf("must not restart while remote desktop session is active")
	}

	// Release active session and confirm swap + restart hook fire.
	close(releaseDrain)
	select {
	case req := <-restartDone:
		if req.Version != "2.0.0" || req.Build != 40 {
			t.Fatalf("unexpected restart request: %+v", req)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for restart hook after drain completed")
	}

	got, _ := os.ReadFile(binPath)
	if string(got) != string(payload) {
		t.Fatalf("expected swapped binary %q, got %q", payload, got)
	}
}
