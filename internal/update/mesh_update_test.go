package update

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDetectInstallTargetAppBundle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS app bundle detection only applies on darwin")
	}
	tmp := t.TempDir()
	appRoot := filepath.Join(tmp, "PebbleRemoteDesktop.app")
	exePath := filepath.Join(appRoot, "Contents", "MacOS", "PebbleRemoteDesktop")
	if err := os.MkdirAll(filepath.Dir(exePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exePath, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := DetectInstallTarget(exePath)
	if target.Kind != InstallKindAppBundle {
		t.Fatalf("expected kind %q, got %q", InstallKindAppBundle, target.Kind)
	}
	if !target.Supported {
		t.Fatalf("expected Supported=true for writable app bundle, reason=%s", target.Reason)
	}
	if target.Path != appRoot {
		t.Fatalf("expected target path %q, got %q", appRoot, target.Path)
	}
}

func TestPrepareSelfBundleAndCompatibility(t *testing.T) {
	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "pebble-bin")
	payload := []byte("fake-executable-bytes-123456")
	if err := os.WriteFile(binPath, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	wantSumBytes := sha256.Sum256(payload)
	wantSum := hex.EncodeToString(wantSumBytes[:])

	mgr := NewManager(Options{
		StateDir:          filepath.Join(tmp, "state"),
		CurrentVersion:    "1.5.0",
		InstallTargetPath: binPath,
	})
	defer mgr.Close()

	art, err := mgr.PrepareSelfBundle(SelfBundleRequest{
		OS:   runtime.GOOS,
		Arch: runtime.GOARCH,
		Kind: InstallKindBinary,
	})
	if err != nil {
		t.Fatalf("PrepareSelfBundle failed: %v", err)
	}
	if art.SHA256 != wantSum || art.Source != ArtifactSourceSelfBundle || art.Format != ArtifactFormatRaw {
		t.Fatalf("unexpected self-bundle artifact: %+v", art)
	}

	// Wrong OS must return bundle_incompatible.
	wrongOS := "windows"
	if runtime.GOOS == "windows" {
		wrongOS = "linux"
	}
	if _, err := mgr.PrepareSelfBundle(SelfBundleRequest{OS: wrongOS}); ErrorCodeOf(err) != ErrCodeBundleIncompatible {
		t.Fatalf("expected %s for wrong os, got %v", ErrCodeBundleIncompatible, err)
	}
	// Wrong kind must return bundle_incompatible.
	if _, err := mgr.PrepareSelfBundle(SelfBundleRequest{Kind: InstallKindAppBundle}); ErrorCodeOf(err) != ErrCodeBundleIncompatible {
		t.Fatalf("expected %s for wrong kind, got %v", ErrCodeBundleIncompatible, err)
	}
}

func TestPrepareReleaseArtifactRelayAndLRU(t *testing.T) {
	apkBytes := []byte("android-apk-payload-content")
	apkSumBytes := sha256.Sum256(apkBytes)
	apkSum := hex.EncodeToString(apkSumBytes[:])

	winBytes := []byte("windows-exe-payload-content-extra-bytes")
	winSumBytes := sha256.Sum256(winBytes)
	winSum := hex.EncodeToString(winSumBytes[:])

	var apkHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2.1.0/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-android-arm64-v8a.apk\n", apkSum)
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-windows-amd64.exe\n", winSum)
		case "/v2.1.0/pebble-remote-desktop-android-arm64-v8a.apk":
			apkHits.Add(1)
			time.Sleep(30 * time.Millisecond) // sleep:allow - widen singleflight overlap window in mock server
			_, _ = w.Write(apkBytes)
		case "/v2.1.0/pebble-remote-desktop-windows-amd64.exe":
			_, _ = w.Write(winBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	stateDir := t.TempDir()
	mgr := NewManager(Options{
		StateDir:            stateDir,
		CurrentVersion:      "1.0.0",
		ReleaseDownloadBase: srv.URL,
		RelayCacheMaxBytes:  int64(len(winBytes) + 5), // force LRU eviction when second item arrives
	})
	defer mgr.Close()

	// Concurrent singleflight requests for Android APK must download only once.
	var wg sync.WaitGroup
	errs := make([]error, 4)
	arts := make([]*PreparedArtifact, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			arts[idx], errs[idx] = mgr.PrepareReleaseArtifact(context.Background(), ReleaseArtifactRequest{
				Version: "2.1.0",
				OS:      "android",
				Arch:    "arm64-v8a",
				Kind:    "apk",
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent request %d failed: %v", i, err)
		}
		if arts[i].SHA256 != apkSum || arts[i].Format != ArtifactFormatAPK {
			t.Fatalf("unexpected artifact[%d]: %+v", i, arts[i])
		}
	}
	if apkHits.Load() != 1 {
		t.Fatalf("expected singleflight to download APK once, got %d", apkHits.Load())
	}

	// Second call must be served from disk cache.
	cached, err := mgr.PrepareReleaseArtifact(context.Background(), ReleaseArtifactRequest{
		Version: "2.1.0",
		OS:      "android",
		Arch:    "arm64",
		Kind:    "apk",
	})
	if err != nil {
		t.Fatalf("cache hit failed: %v", err)
	}
	if cached.Source != ArtifactSourceRelayCache {
		t.Fatalf("expected source %q, got %q", ArtifactSourceRelayCache, cached.Source)
	}

	// Download Windows exe -> should trigger LRU eviction of APK.
	winArt, err := mgr.PrepareReleaseArtifact(context.Background(), ReleaseArtifactRequest{
		Version: "2.1.0",
		OS:      "windows",
		Arch:    "amd64",
		Kind:    "binary",
	})
	if err != nil {
		t.Fatalf("windows relay failed: %v", err)
	}
	if winArt.SHA256 != winSum {
		t.Fatalf("windows checksum mismatch: got %s want %s", winArt.SHA256, winSum)
	}
	if _, err := os.Stat(cached.Path); !os.IsNotExist(err) {
		t.Fatalf("expected older APK entry to be evicted by LRU, stat err=%v", err)
	}
}

func TestPeerBackoffAndCircuitBreaker(t *testing.T) {
	b := newPeerBackoffTracker()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	b.now = func() time.Time { return now }

	expected := []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour}
	for i, step := range expected {
		b.recordFailure("2.0.0", errors.New("network blip"))
		ok, perm, retry := b.canAttempt("2.0.0")
		if ok || perm {
			t.Fatalf("step %d: expected backoff (ok=%v perm=%v)", i, ok, perm)
		}
		if retry != step {
			t.Fatalf("step %d: expected retry=%v, got %v", i, step, retry)
		}
		now = now.Add(step)
		if ok, _, _ := b.canAttempt("2.0.0"); !ok {
			t.Fatalf("step %d: expected retry allowed after %v", i, step)
		}
	}

	// Fifth failure opens permanent circuit breaker.
	b.recordFailure("2.0.0", errors.New("still broken"))
	ok, perm, _ := b.canAttempt("2.0.0")
	if ok || !perm {
		t.Fatalf("expected permanent circuit breaker open, got ok=%v perm=%v", ok, perm)
	}

	// Permanent error code opens circuit immediately.
	b.recordFailure("3.0.0", &CheckError{Code: ErrCodeUnsupported, Message: "unsupported"})
	ok, perm, _ = b.canAttempt("3.0.0")
	if ok || !perm {
		t.Fatalf("expected immediate circuit breaker on permanent error, got ok=%v perm=%v", ok, perm)
	}
}

func TestHandlePeerOfferRelayFallback(t *testing.T) {
	newBin := []byte("new-version-binary-bytes-2.0.0")
	sumBytes := sha256.Sum256(newBin)
	sum := hex.EncodeToString(sumBytes[:])

	var sawSelfBundle, sawRelay atomic.Bool
	peerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/update/self-bundle":
			sawSelfBundle.Store(true)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"code":"bundle_incompatible","error":"different os"}`))
		case "/api/update/release-artifact":
			sawRelay.Store(true)
			w.Header().Set(HeaderUpdateVersion, "2.0.0")
			w.Header().Set(HeaderUpdateKind, ArtifactKindBinary)
			w.Header().Set(HeaderUpdateFormat, ArtifactFormatRaw)
			w.Header().Set(HeaderUpdateSHA256, sum)
			w.Header().Set(HeaderUpdateOS, runtime.GOOS)
			w.Header().Set(HeaderUpdateArch, runtime.GOARCH)
			w.Header().Set(HeaderUpdateSource, ArtifactSourceRelayCache)
			_, _ = w.Write(newBin)
		default:
			http.NotFound(w, r)
		}
	}))
	defer peerSrv.Close()

	tmp := t.TempDir()
	binPath := filepath.Join(tmp, "pebble-bin")
	if err := os.WriteFile(binPath, []byte("old-binary-1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	restarted := make(chan RestartRequest, 1)
	mgr := NewManager(Options{
		StateDir:          filepath.Join(tmp, "state"),
		CurrentVersion:    "1.0.0",
		InstallTargetPath: binPath,
		OnRestart: func(req RestartRequest) {
			restarted <- req
		},
	})
	defer mgr.Close()

	if runtime.GOOS == "windows" {
		origSwap := scheduleWindowsBinarySwapFn
		scheduleWindowsBinarySwapFn = func(targetPath, stagedPath string, _ int) (string, error) {
			return AtomicSwapBinary(targetPath, stagedPath)
		}
		t.Cleanup(func() { scheduleWindowsBinarySwapFn = origSwap })
	}
	res := mgr.HandlePeerOffer(context.Background(), PeerOffer{
		PeerID:  "peer-1",
		Version: "2.0.0",
		BaseURL: peerSrv.URL,
	})
	if !res.Accepted {
		t.Fatalf("expected offer accepted, got %+v", res)
	}
	select {
	case req := <-restarted:
		if req.Version != "2.0.0" {
			t.Fatalf("expected restart version 2.0.0, got %s", req.Version)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for peer-follow restart")
	}
	if !sawSelfBundle.Load() || !sawRelay.Load() {
		t.Fatalf("expected self-bundle then release-artifact fallback (self=%v relay=%v)", sawSelfBundle.Load(), sawRelay.Load())
	}
	gotBin, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBin) != string(newBin) {
		t.Fatalf("expected swapped binary content %q, got %q", newBin, gotBin)
	}
}

func TestExtractAppBundleFromZipRejectsTraversal(t *testing.T) {
	tmp := t.TempDir()
	badZip := filepath.Join(tmp, "bad.zip")
	f, err := os.Create(badZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../escape.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("evil"))
	_ = zw.Close()
	_ = f.Close()

	if _, err := ExtractAppBundleFromZip(badZip, filepath.Join(tmp, "out")); err == nil {
		t.Fatal("expected zip-slip traversal error")
	}
}
