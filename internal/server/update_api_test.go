package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
)

func TestUpdateEndpointsAndCapabilities(t *testing.T) {
	manifestSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schemaVersion": 1,
			"repo":          "jarvisluk/pebble-remote-desktop",
			"generatedAt":   "2026-12-22T00:00:00Z",
			"channels": map[string]any{
				"stable": map[string]any{
					"version": "2.0.0",
					"build":   40,
					"tag":     "v2.0.0",
					"url":     "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v2.0.0",
					"notes":   "New release",
				},
			},
		})
	}))
	defer manifestSrv.Close()

	srv := New(Config{
		Version:           "1.2.3",
		Build:             36,
		DataDir:           t.TempDir(),
		UpdateManifestURL: manifestSrv.URL,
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

	// 1. GET /api/bootstrap exposes capabilities.autoUpdate and info.compat.minClientVersion
	req := newReq(http.MethodGet, "/api/bootstrap", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap status %d: %s", rec.Code, rec.Body.String())
	}
	var bs struct {
		Info struct {
			Compat struct {
				MinClientVersion string `json:"minClientVersion"`
			} `json:"compat"`
		} `json:"info"`
		Capabilities HostCapabilities `json:"capabilities"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &bs); err != nil {
		t.Fatalf("decode bootstrap: %v", err)
	}
	if !bs.Capabilities.AutoUpdate {
		t.Fatalf("expected capabilities.autoUpdate=true")
	}
	if bs.Info.Compat.MinClientVersion != DefaultMinClientVersion {
		t.Fatalf("expected compat.minClientVersion=%q, got %q", DefaultMinClientVersion, bs.Info.Compat.MinClientVersion)
	}

	// 2. GET /api/update/status
	req = newReq(http.MethodGet, "/api/update/status", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status code %d: %s", rec.Code, rec.Body.String())
	}
	var st update.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if st.CurrentVersion != "1.2.3" || st.State != update.StateIdle {
		t.Fatalf("unexpected initial status: %+v", st)
	}

	// 3. POST /api/update/check
	req = newReq(http.MethodPost, "/api/update/check", []byte(`{}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("check code %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode check: %v", err)
	}
	if !st.HasUpdate || st.State != update.StateAvailable || st.Latest == nil || st.Latest.Version != "2.0.0" {
		t.Fatalf("unexpected check result: %+v", st)
	}

	// 4. PATCH /api/update/config
	req = newReq(http.MethodPatch, "/api/update/config", []byte(`{"autoApply":true,"channel":"prerelease"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("config code %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if !st.Config.AutoApply || st.Config.Channel != "prerelease" {
		t.Fatalf("unexpected updated config: %+v", st.Config)
	}

	// 5. POST /api/update/cancel (no active apply -> idempotent 200)
	req = newReq(http.MethodPost, "/api/update/cancel", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel code %d: %s", rec.Code, rec.Body.String())
	}
}
