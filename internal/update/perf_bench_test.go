package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func benchPayload4MiB() ([]byte, string) {
	data := bytes.Repeat([]byte("pebble-mesh-auto-update-bench-01"), (4<<20)/32)
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

func BenchmarkPrepareSelfBundleCacheHit(b *testing.B) {
	tmp := b.TempDir()
	binPath := filepath.Join(tmp, "pebble-bin")
	payload, wantSum := benchPayload4MiB()
	if err := os.WriteFile(binPath, payload, 0o755); err != nil {
		b.Fatal(err)
	}
	mgr := NewManager(Options{
		StateDir:          filepath.Join(tmp, "state"),
		CurrentVersion:    "2.0.0",
		InstallTargetPath: binPath,
	})
	defer mgr.Close()

	req := SelfBundleRequest{
		OS:   runtime.GOOS,
		Arch: runtime.GOARCH,
		Kind: InstallKindBinary,
	}
	// Warm once.
	art, err := mgr.PrepareSelfBundle(req)
	if err != nil {
		b.Fatalf("warm PrepareSelfBundle failed: %v", err)
	}
	if art.SHA256 != wantSum {
		b.Fatalf("checksum mismatch: got %s want %s", art.SHA256, wantSum)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		a, err := mgr.PrepareSelfBundle(req)
		if err != nil {
			b.Fatalf("PrepareSelfBundle failed: %v", err)
		}
		if a.SHA256 != wantSum {
			b.Fatalf("checksum mismatch: got %s want %s", a.SHA256, wantSum)
		}
	}
}

func BenchmarkPrepareReleaseArtifactCacheHit(b *testing.B) {
	payload, wantSum := benchPayload4MiB()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2.1.0/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-linux-amd64\n", wantSum)
		case "/v2.1.0/pebble-remote-desktop-linux-amd64":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		StateDir:            b.TempDir(),
		CurrentVersion:      "1.0.0",
		ReleaseDownloadBase: srv.URL,
	})
	defer mgr.Close()

	ctx := context.Background()
	req := ReleaseArtifactRequest{
		Version: "2.1.0",
		OS:      "linux",
		Arch:    "amd64",
		Kind:    ArtifactKindBinary,
	}
	if _, err := mgr.PrepareReleaseArtifact(ctx, req); err != nil {
		b.Fatalf("warm PrepareReleaseArtifact failed: %v", err)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		a, err := mgr.PrepareReleaseArtifact(ctx, req)
		if err != nil {
			b.Fatalf("PrepareReleaseArtifact failed: %v", err)
		}
		if a.SHA256 != wantSum {
			b.Fatalf("checksum mismatch: got %s want %s", a.SHA256, wantSum)
		}
	}
}

func BenchmarkPrepareReleaseArtifactColdFetch(b *testing.B) {
	payload, wantSum := benchPayload4MiB()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2.2.0/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-linux-amd64\n", wantSum)
		case "/v2.2.0/pebble-remote-desktop-linux-amd64":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		StateDir:            b.TempDir(),
		CurrentVersion:      "1.0.0",
		ReleaseDownloadBase: srv.URL,
	})
	defer mgr.Close()

	ctx := context.Background()
	req := ReleaseArtifactRequest{
		Version: "2.2.0",
		OS:      "linux",
		Arch:    "amd64",
		Kind:    ArtifactKindBinary,
	}
	cacheDir := mgr.relayCacheDir()
	cachePath := filepath.Join(cacheDir, "2.2.0-linux-amd64-binary")
	sumPath := cachePath + ".sha256"

	b.SetBytes(int64(len(payload)))
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		_ = os.Remove(cachePath)
		_ = os.Remove(sumPath)
		mgr.invalidateRelayIndex(cachePath)
		b.StartTimer()

		a, err := mgr.PrepareReleaseArtifact(ctx, req)
		if err != nil {
			b.Fatalf("PrepareReleaseArtifact cold failed: %v", err)
		}
		if a.SHA256 != wantSum {
			b.Fatalf("checksum mismatch: got %s want %s", a.SHA256, wantSum)
		}
	}
}

func BenchmarkSHA256SUMSFetchAndLookup(b *testing.B) {
	_, wantSum := benchPayload4MiB()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2.3.0/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-linux-amd64\n", wantSum)
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-darwin-arm64.app.zip\n", wantSum)
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-android-arm64-v8a.apk\n", wantSum)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		StateDir:            b.TempDir(),
		CurrentVersion:      "1.0.0",
		ReleaseDownloadBase: srv.URL,
	})
	defer mgr.Close()

	ctx := context.Background()
	client, cleanup, err := mgr.checker.httpClient("")
	if err != nil {
		b.Fatal(err)
	}
	defer cleanup()

	sumsURL := srv.URL + "/v2.3.0/SHA256SUMS.txt"

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		sums, err := fetchSHA256Sums(ctx, client, sumsURL)
		if err != nil {
			b.Fatalf("fetchSHA256Sums failed: %v", err)
		}
		if _, _, ok := matchChecksumAsset(sums, "linux", "amd64", ArtifactKindBinary); !ok {
			b.Fatalf("expected matching asset")
		}
	}
}

func BenchmarkPrepareSelfBundleCacheHitParallel(b *testing.B) {
	tmp := b.TempDir()
	binPath := filepath.Join(tmp, "pebble-bin")
	payload, wantSum := benchPayload4MiB()
	if err := os.WriteFile(binPath, payload, 0o755); err != nil {
		b.Fatal(err)
	}
	mgr := NewManager(Options{
		StateDir:          filepath.Join(tmp, "state"),
		CurrentVersion:    "2.0.0",
		InstallTargetPath: binPath,
	})
	defer mgr.Close()

	req := SelfBundleRequest{
		OS:   runtime.GOOS,
		Arch: runtime.GOARCH,
		Kind: InstallKindBinary,
	}
	art, err := mgr.PrepareSelfBundle(req)
	if err != nil {
		b.Fatalf("warm PrepareSelfBundle failed: %v", err)
	}
	if art.SHA256 != wantSum {
		b.Fatalf("checksum mismatch: got %s want %s", art.SHA256, wantSum)
	}

	b.ResetTimer()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			a, err := mgr.PrepareSelfBundle(req)
			if err != nil {
				b.Fatalf("PrepareSelfBundle failed: %v", err)
			}
			if a.SHA256 != wantSum {
				b.Fatalf("checksum mismatch: got %s want %s", a.SHA256, wantSum)
			}
		}
	})
}

func BenchmarkPrepareReleaseArtifactCacheHitParallel(b *testing.B) {
	payload, wantSum := benchPayload4MiB()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2.4.0/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-linux-amd64\n", wantSum)
		case "/v2.4.0/pebble-remote-desktop-linux-amd64":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		StateDir:            b.TempDir(),
		CurrentVersion:      "1.0.0",
		ReleaseDownloadBase: srv.URL,
	})
	defer mgr.Close()

	ctx := context.Background()
	req := ReleaseArtifactRequest{
		Version: "2.4.0",
		OS:      "linux",
		Arch:    "amd64",
		Kind:    ArtifactKindBinary,
	}
	if _, err := mgr.PrepareReleaseArtifact(ctx, req); err != nil {
		b.Fatalf("warm PrepareReleaseArtifact failed: %v", err)
	}

	b.ResetTimer()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			a, err := mgr.PrepareReleaseArtifact(ctx, req)
			if err != nil {
				b.Fatalf("PrepareReleaseArtifact failed: %v", err)
			}
			if a.SHA256 != wantSum {
				b.Fatalf("checksum mismatch: got %s want %s", a.SHA256, wantSum)
			}
		}
	})
}
