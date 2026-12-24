package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"

	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
)

func TestUpdateMeshRelayAndPeerOfferEndpoints(t *testing.T) {
	apkBytes := []byte("mesh-relay-test-apk-bytes")
	apkSumBytes := sha256.Sum256(apkBytes)
	apkSum := hex.EncodeToString(apkSumBytes[:])

	releaseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v3.0.0/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  pebble-remote-desktop-android-arm64-v8a.apk\n", apkSum)
		case "/v3.0.0/pebble-remote-desktop-android-arm64-v8a.apk":
			_, _ = w.Write(apkBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer releaseSrv.Close()
	t.Setenv("PEBBLE_UPDATE_RELEASE_BASE", releaseSrv.URL)

	srv := New(Config{
		Version: "1.2.3",
		Build:   36,
		DataDir: t.TempDir(),
	})
	defer srv.Close()

	handler := hostTestHandler(srv)
	newReq := func(method, path string, body []byte) *http.Request {
		var r *http.Request
		if body != nil {
			r = httptest.NewRequest(method, path, bytes.NewReader(body))
		} else {
			r = httptest.NewRequest(method, path, nil)
		}
		r.RemoteAddr = "127.0.0.1:12345"
		return r
	}

	// 1. GET /api/update/self-bundle incompatible OS -> 409 bundle_incompatible
	wrongOS := "windows"
	if runtime.GOOS == "windows" {
		wrongOS = "linux"
	}
	req := newReq(http.MethodGet, "/api/update/self-bundle?os="+wrongOS+"&arch="+runtime.GOARCH, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for incompatible self-bundle, got %d: %s", rec.Code, rec.Body.String())
	}
	var errResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if errResp["code"] != update.ErrCodeBundleIncompatible {
		t.Fatalf("expected code %q, got %v", update.ErrCodeBundleIncompatible, errResp["code"])
	}

	// 2. GET /api/update/release-artifact for Android APK -> 200 with all 7 X-Pebble-Update-* headers
	req = newReq(http.MethodGet, "/api/update/release-artifact?version=3.0.0&os=android&arch=arm64-v8a&kind=apk", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("release-artifact status %d: %s", rec.Code, rec.Body.String())
	}
	for _, hdr := range []string{
		update.HeaderUpdateVersion,
		update.HeaderUpdateKind,
		update.HeaderUpdateFormat,
		update.HeaderUpdateSHA256,
		update.HeaderUpdateOS,
		update.HeaderUpdateArch,
		update.HeaderUpdateSource,
	} {
		if rec.Header().Get(hdr) == "" {
			t.Fatalf("missing required header %s", hdr)
		}
	}
	if rec.Header().Get(update.HeaderUpdateSHA256) != apkSum {
		t.Fatalf("unexpected SHA256 header: got %s want %s", rec.Header().Get(update.HeaderUpdateSHA256), apkSum)
	}
	if rec.Body.String() != string(apkBytes) {
		t.Fatalf("unexpected artifact body: %q", rec.Body.String())
	}

	// 3. Conditional request with ETag -> 304 Not Modified
	etag := rec.Header().Get("ETag")
	req = newReq(http.MethodGet, "/api/update/release-artifact?version=3.0.0&os=android&arch=arm64-v8a&kind=apk", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec.Code)
	}

	// 4. POST /api/update/peer-offer with older version -> 200 accepted=false
	req = newReq(http.MethodPost, "/api/update/peer-offer", []byte(`{"peerId":"p1","version":"1.0.0"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for older peer-offer, got %d: %s", rec.Code, rec.Body.String())
	}
	var offerRes update.PeerOfferResult
	if err := json.Unmarshal(rec.Body.Bytes(), &offerRes); err != nil {
		t.Fatalf("decode peer-offer result: %v", err)
	}
	if offerRes.Accepted || offerRes.Reason != "not_newer" {
		t.Fatalf("unexpected peer-offer result: %+v", offerRes)
	}
}

func TestUpdatePeerOfferDedupAndOversizedPayload(t *testing.T) {
	resetPeerOfferDedupForTest()
	defer resetPeerOfferDedupForTest()

	srv := New(Config{
		Version: "1.2.3",
		Build:   36,
		DataDir: t.TempDir(),
	})
	defer srv.Close()

	handler := hostTestHandler(srv)
	postOffer := func(body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/update/peer-offer", bytes.NewReader(body))
		req.RemoteAddr = "127.0.0.1:23456"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Oversized payload (> 16 KiB) -> 413 Request Entity Too Large
	oversized := bytes.Repeat([]byte("a"), 17*1024)
	rec := postOffer(oversized)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized peer-offer, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. First offer for (peer-dedup-1, 1.0.0) passes through dedup to manager (reason: not_newer).
	body := []byte(`{"peerId":"peer-dedup-1","version":"1.0.0"}`)
	rec = postOffer(body)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for first offer, got %d: %s", rec.Code, rec.Body.String())
	}
	var first update.PeerOfferResult
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode first offer result: %v", err)
	}
	if first.Reason != "not_newer" {
		t.Fatalf("expected first offer reason 'not_newer', got %+v", first)
	}

	// 3. Duplicate offer for same (peer-dedup-1, 1.0.0) within 30s -> reason: duplicate_offer.
	rec = postOffer(body)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for duplicate offer, got %d: %s", rec.Code, rec.Body.String())
	}
	var dup update.PeerOfferResult
	if err := json.Unmarshal(rec.Body.Bytes(), &dup); err != nil {
		t.Fatalf("decode duplicate offer result: %v", err)
	}
	if dup.Accepted || dup.Reason != "duplicate_offer" {
		t.Fatalf("expected duplicate_offer, got %+v", dup)
	}
	if dup.RetryAfterSec <= 0 {
		t.Fatalf("expected positive retryAfterSec, got %+v", dup)
	}

	// 4. Different peerID for the same version is NOT deduplicated.
	rec = postOffer([]byte(`{"peerId":"peer-dedup-2","version":"1.0.0"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for different peer offer, got %d: %s", rec.Code, rec.Body.String())
	}
	var other update.PeerOfferResult
	if err := json.Unmarshal(rec.Body.Bytes(), &other); err != nil {
		t.Fatalf("decode other peer offer result: %v", err)
	}
	if other.Reason != "not_newer" {
		t.Fatalf("expected other peer reason 'not_newer', got %+v", other)
	}
}
