package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPrepareReleaseArtifactSingleflightContextIsolation(t *testing.T) {
	payload := []byte("isolated-singleflight-release-artifact-payload")
	sumBytes := sha256.Sum256(payload)
	wantSum := hex.EncodeToString(sumBytes[:])

	started := make(chan struct{})
	release := make(chan struct{})
	var artifactHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v9.0.1/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-linux-amd64\n", wantSum)
		case "/v9.0.1/pebble-remote-desktop-linux-amd64":
			if artifactHits.Add(1) == 1 {
				close(started)
				<-release
			}
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		StateDir:            t.TempDir(),
		CurrentVersion:      "1.0.0",
		ReleaseDownloadBase: srv.URL,
	})
	defer mgr.Close()

	req := ReleaseArtifactRequest{
		Version: "9.0.1",
		OS:      "linux",
		Arch:    "amd64",
		Kind:    ArtifactKindBinary,
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	errChA := make(chan error, 1)
	go func() {
		_, err := mgr.PrepareReleaseArtifact(ctxA, req)
		errChA <- err
	}()

	<-started

	// Caller B joins the same singleflight key before Caller A cancels.
	resChB := make(chan struct {
		art *PreparedArtifact
		err error
	}, 1)
	go func() {
		art, err := mgr.PrepareReleaseArtifact(context.Background(), req)
		resChB <- struct {
			art *PreparedArtifact
			err error
		}{art: art, err: err}
	}()

	// Cancel Caller A mid-flight; Caller A must return context.Canceled immediately.
	cancelA()
	if errA := <-errChA; !errors.Is(errA, context.Canceled) {
		t.Fatalf("expected Caller A to fail with context.Canceled, got %v", errA)
	}

	// Now unblock the upstream server; Caller B must succeed using the singleflight result.
	close(release)
	resB := <-resChB
	if resB.err != nil {
		t.Fatalf("expected Caller B to succeed despite Caller A canceling, got %v", resB.err)
	}
	if resB.art == nil || resB.art.SHA256 != wantSum {
		t.Fatalf("unexpected Caller B artifact: %+v", resB.art)
	}
	if got := artifactHits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream artifact fetch, got %d", got)
	}
}

func TestFetchSHA256SumsSingleflightContextIsolation(t *testing.T) {
	wantSum := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	started := make(chan struct{})
	release := make(chan struct{})
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(started)
			<-release
		}
		_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-linux-amd64\n", wantSum)
	}))
	defer srv.Close()

	sumsURL := srv.URL + "/v9.0.2/SHA256SUMS.txt"
	client := srv.Client()

	ctxA, cancelA := context.WithCancel(context.Background())
	errChA := make(chan error, 1)
	go func() {
		_, err := fetchSHA256Sums(ctxA, client, sumsURL)
		errChA <- err
	}()

	<-started

	resChB := make(chan struct {
		sums map[string]string
		err  error
	}, 1)
	go func() {
		sums, err := fetchSHA256Sums(context.Background(), client, sumsURL)
		resChB <- struct {
			sums map[string]string
			err  error
		}{sums: sums, err: err}
	}()

	cancelA()
	if errA := <-errChA; !errors.Is(errA, context.Canceled) {
		t.Fatalf("expected Caller A to fail with context.Canceled, got %v", errA)
	}

	close(release)
	resB := <-resChB
	if resB.err != nil {
		t.Fatalf("expected Caller B to succeed despite Caller A canceling, got %v", resB.err)
	}
	if resB.sums["pebble-remote-desktop-linux-amd64"] != wantSum {
		t.Fatalf("unexpected sums result: %+v", resB.sums)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream SHA256SUMS fetch, got %d", got)
	}
}

func TestRelayCacheStartupOrphanCleanup(t *testing.T) {
	payload := []byte("orphan-cleanup-test-artifact")
	sumBytes := sha256.Sum256(payload)
	wantSum := hex.EncodeToString(sumBytes[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v9.0.3/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-linux-amd64\n", wantSum)
		case "/v9.0.3/pebble-remote-desktop-linux-amd64":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		StateDir:            t.TempDir(),
		CurrentVersion:      "1.0.0",
		ReleaseDownloadBase: srv.URL,
	})
	defer mgr.Close()

	cacheDir := mgr.relayCacheDir()
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	staleTmp := filepath.Join(cacheDir, "crashed-download.tmp")
	stalePart := filepath.Join(cacheDir, "interrupted-download.part")
	keepFile := filepath.Join(cacheDir, "existing-artifact")
	for _, p := range []string{staleTmp, stalePart, keepFile} {
		if err := os.WriteFile(p, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	_, err := mgr.PrepareReleaseArtifact(context.Background(), ReleaseArtifactRequest{
		Version: "9.0.3",
		OS:      "linux",
		Arch:    "amd64",
		Kind:    ArtifactKindBinary,
	})
	if err != nil {
		t.Fatalf("PrepareReleaseArtifact failed: %v", err)
	}

	if _, err := os.Stat(staleTmp); !os.IsNotExist(err) {
		t.Fatalf("expected stale .tmp file to be cleaned up, stat err=%v", err)
	}
	if _, err := os.Stat(stalePart); !os.IsNotExist(err) {
		t.Fatalf("expected stale .part file to be cleaned up, stat err=%v", err)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("expected non-temp file to remain, stat err=%v", err)
	}
}

func TestPrepareReleaseArtifactWarmCacheParallelRace(t *testing.T) {
	payload := []byte("parallel-warm-cache-race-test")
	sumBytes := sha256.Sum256(payload)
	wantSum := hex.EncodeToString(sumBytes[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v9.0.4/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-linux-amd64\n", wantSum)
		case "/v9.0.4/pebble-remote-desktop-linux-amd64":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(Options{
		StateDir:            t.TempDir(),
		CurrentVersion:      "1.0.0",
		ReleaseDownloadBase: srv.URL,
	})
	defer mgr.Close()

	req := ReleaseArtifactRequest{
		Version: "9.0.4",
		OS:      "linux",
		Arch:    "amd64",
		Kind:    ArtifactKindBinary,
	}
	if _, err := mgr.PrepareReleaseArtifact(context.Background(), req); err != nil {
		t.Fatalf("warm PrepareReleaseArtifact failed: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				art, err := mgr.PrepareReleaseArtifact(context.Background(), req)
				if err != nil {
					errCh <- err
					return
				}
				if art.SHA256 != wantSum {
					errCh <- fmt.Errorf("checksum mismatch: got %s want %s", art.SHA256, wantSum)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}
