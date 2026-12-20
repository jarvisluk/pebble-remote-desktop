package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/diaglog"
)

type debugLogsGetResp struct {
	Entries   []diaglog.Entry         `json:"entries"`
	LatestSeq uint64                  `json:"latestSeq"`
	Sources   []diaglog.SourceSummary `json:"sources"`
	Total     int                     `json:"total"`
	Enabled   bool                    `json:"enabled"`
}

func localHostHandler(srv *Server) http.Handler {
	base := srv.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
		base.ServeHTTP(w, r)
	})
}

func TestDebugLogsCRUDFiltersAndPersistence(t *testing.T) {
	tmpDir := t.TempDir()
	srv := New(Config{
		NodeID:   "node-diag-1",
		Hostname: "host-diag-1",
		DataDir:  tmpDir,
	})
	h := localHostHandler(srv)

	// 1. POST batch with header fallback for source & sourceId
	body := `{"entries":[{"level":"info","category":"perf","message":"app_cold_start","fields":{"durMs":"42"}},{"level":"warn","category":"desktop","message":"desktop_decode_stall","fields":{"gapMs":"310"}}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/debug/logs", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Pebble-Client", "web")
	req.Header.Set("X-Pebble-Client-Id", "web-abc123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/debug/logs status=%d body=%s", rec.Code, rec.Body.String())
	}
	var postResp struct {
		Accepted  int    `json:"accepted"`
		LatestSeq uint64 `json:"latestSeq"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &postResp); err != nil {
		t.Fatalf("decode postResp: %v", err)
	}
	if postResp.Accepted != 2 || postResp.LatestSeq < 2 {
		t.Fatalf("unexpected postResp: %+v", postResp)
	}

	// 2. GET with category & level filters
	req = httptest.NewRequest(http.MethodGet, "/api/debug/logs?source=web&sourceId=web-abc123&category=desktop&level=warn&q=stall&limit=10", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/debug/logs status=%d body=%s", rec.Code, rec.Body.String())
	}
	var getResp debugLogsGetResp
	if err := json.Unmarshal(rec.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode getResp: %v", err)
	}
	if !getResp.Enabled || len(getResp.Entries) != 1 {
		t.Fatalf("expected 1 filtered entry, got %+v", getResp)
	}
	if getResp.Entries[0].Source != "web" || getResp.Entries[0].SourceID != "web-abc123" || getResp.Entries[0].Message != "desktop_decode_stall" {
		t.Fatalf("unexpected filtered entry: %+v", getResp.Entries[0])
	}

	// 3. Verify JSONL persistence on disk and reload on new Server
	srv.diagLogs.Flush()
	t.Cleanup(func() { _ = srv.diagLogs.Close() })
	jsonlPath := filepath.Join(tmpDir, "debug-logs.jsonl")
	if _, err := os.Stat(jsonlPath); err != nil {
		t.Fatalf("expected debug-logs.jsonl at %s: %v", jsonlPath, err)
	}
	srv2 := New(Config{
		NodeID:   "node-diag-1",
		Hostname: "host-diag-1",
		DataDir:  tmpDir,
	})
	t.Cleanup(func() { _ = srv2.diagLogs.Close() })
	h2 := localHostHandler(srv2)
	req = httptest.NewRequest(http.MethodGet, "/api/debug/logs?sinceSeq=1", nil)
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET reloaded logs status=%d", rec.Code)
	}
	var reloaded debugLogsGetResp
	if err := json.Unmarshal(rec.Body.Bytes(), &reloaded); err != nil {
		t.Fatalf("decode reloaded: %v", err)
	}
	if len(reloaded.Entries) != 1 || reloaded.Entries[0].Seq != 2 {
		t.Fatalf("expected 1 entry with seq=2 after reload, got %+v", reloaded.Entries)
	}

	// 4. DELETE clears logs
	req = httptest.NewRequest(http.MethodDelete, "/api/debug/logs", nil)
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/debug/logs status=%d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/debug/logs", nil)
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, req)
	var afterClear debugLogsGetResp
	if err := json.Unmarshal(rec.Body.Bytes(), &afterClear); err != nil {
		t.Fatalf("decode afterClear: %v", err)
	}
	if len(afterClear.Entries) != 0 || afterClear.Total != 0 {
		t.Fatalf("expected empty logs after clear, got %+v", afterClear)
	}
}

func TestDebugLogsPostBodyLimitAndValidation(t *testing.T) {
	srv := New(Config{NodeID: "node-limit"})
	h := localHostHandler(srv)

	// Invalid JSON -> 400
	req := httptest.NewRequest(http.MethodPost, "/api/debug/logs", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad json, got %d", rec.Code)
	}

	// Oversized payload > 256KB -> 413
	huge := `{"entries":[{"level":"info","category":"general","message":"` + strings.Repeat("a", 300*1024) + `"}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/debug/logs", strings.NewReader(huge))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized payload, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSlowHTTPAPIMiddleware(t *testing.T) {
	t.Parallel()
	srv := New(Config{NodeID: "node-slow"})
	srv.slowAPIThreshold = 25 * time.Millisecond
	srv.mux.HandleFunc("GET /api/test/slow", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(40 * time.Millisecond) // sleep:allow simulate slow HTTP handler
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	h := localHostHandler(srv)

	req := httptest.NewRequest(http.MethodGet, "/api/test/slow", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("slow route status=%d", rec.Code)
	}

	res := srv.getDiagLogs().Query(diaglog.QueryFilter{Category: "perf", Level: "warn", Query: "slow_http_api"})
	if len(res.Entries) == 0 {
		t.Fatalf("expected slow_http_api warning entry, got none")
	}
	e := res.Entries[len(res.Entries)-1]
	if e.Fields["method"] != http.MethodGet || e.Fields["path"] != "/api/test/slow" || e.Fields["status"] != "200" || e.Fields["durMs"] == "" {
		t.Fatalf("unexpected slow_http_api fields: %+v", e.Fields)
	}
}

func TestDesktopTelemetryInstrumentation(t *testing.T) {
	t.Parallel()
	srv := New(Config{NodeID: "node-desk"})
	srv.sendInputFn = func(_ context.Context, _ desktop.UnifiedInput) error {
		time.Sleep(130 * time.Millisecond) // sleep:allow simulate slow input RTT
		return nil
	}
	srv.frameFn = func(_ context.Context, _ string, _, _ int) (string, error) {
		time.Sleep(315 * time.Millisecond) // sleep:allow simulate slow frame capture
		return base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xd9}), nil
	}
	h := localHostHandler(srv)

	// 1. Slow /api/desktop/input -> desktop_input_rtt
	req := httptest.NewRequest(http.MethodPost, "/api/desktop/input", bytes.NewBufferString(`{"kind":"mouse_click","x":10,"y":20}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("input status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Slow /api/desktop/frame -> desktop_frame_perf
	req = httptest.NewRequest(http.MethodGet, "/api/desktop/frame", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("frame status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. V2 WS lifecycle (non-upgrade request still runs serveDesktopV2Stream open/close)
	req = httptest.NewRequest(http.MethodGet, "/ws/desktop/v2?target=remote-peer-1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for unlinked remote target, got %d", rec.Code)
	}

	res := srv.getDiagLogs().Query(diaglog.QueryFilter{Category: "desktop", Limit: 50})
	var sawInput, sawFrame, sawOpen, sawClose bool
	for _, e := range res.Entries {
		switch {
		case strings.Contains(e.Message, "desktop_input_rtt"):
			sawInput = true
		case strings.Contains(e.Message, "desktop_frame_perf"):
			sawFrame = true
		case strings.Contains(e.Message, "desktop_session_open"):
			sawOpen = true
		case strings.Contains(e.Message, "desktop_session_close"):
			if e.Fields["sessionMs"] != "" && e.Fields["durationMs"] != "" && e.Fields["mode"] == "video" {
				sawClose = true
			}
		}
	}
	if !sawInput || !sawFrame || !sawOpen || !sawClose {
		t.Fatalf("missing desktop telemetry entries: input=%v frame=%v open=%v close=%v entries=%+v", sawInput, sawFrame, sawOpen, sawClose, res.Entries)
	}
}

func TestDebugLogsConcurrentRace(t *testing.T) {
	t.Parallel()
	srv := New(Config{NodeID: "node-race"})
	h := localHostHandler(srv)

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				srv.logDiag("info", "perf", "concurrent_event", map[string]string{"k": "v"})
				req := httptest.NewRequest(http.MethodPost, "/api/debug/logs", strings.NewReader(`{"source":"web","entries":[{"level":"info","category":"desktop","message":"ping"}]}`))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				req2 := httptest.NewRequest(http.MethodGet, "/api/debug/logs?limit=20", nil)
				rec2 := httptest.NewRecorder()
				h.ServeHTTP(rec2, req2)
			}
		}()
	}
	wg.Wait()
}
