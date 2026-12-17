package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/diaglog"
)

func TestSpeedtestGetPingAndBytes(t *testing.T) {
	srv := New(Config{NodeID: "node-st"})
	h := localHostHandler(srv)

	tests := []struct {
		name      string
		url       string
		wantBytes int
	}{
		{name: "ping", url: "/api/debug/speedtest?ping=1", wantBytes: 0},
		{name: "default", url: "/api/debug/speedtest", wantBytes: defaultSpeedtestBytes},
		{name: "custom", url: "/api/debug/speedtest?bytes=65536", wantBytes: 65536},
		{name: "clamp_max", url: "/api/debug/speedtest?bytes=99999999", wantBytes: maxSpeedtestBytes},
		{name: "clamp_min", url: "/api/debug/speedtest?bytes=-5", wantBytes: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control=%q want no-store", got)
			}
			if rec.Header().Get("X-Speedtest-Server-Ts") == "" {
				t.Fatalf("missing X-Speedtest-Server-Ts")
			}
			if rec.Body.Len() != tc.wantBytes {
				t.Fatalf("body len=%d want %d", rec.Body.Len(), tc.wantBytes)
			}
		})
	}
}

func TestSpeedtestPostBinaryUplink(t *testing.T) {
	srv := New(Config{NodeID: "node-st-up"})
	h := localHostHandler(srv)

	payload := bytes.Repeat([]byte{0x5a}, 131072)
	req := httptest.NewRequest(http.MethodPost, "/api/debug/speedtest", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/octet-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK           bool    `json:"ok"`
		Bytes        int64   `json:"bytes"`
		ServerRecvMs float64 `json:"serverRecvMs"`
		UplinkMbps   float64 `json:"uplinkMbps"`
		ServerTs     int64   `json:"serverTs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	if !resp.OK || resp.Bytes != 131072 || resp.ServerTs <= 0 {
		t.Fatalf("unexpected uplink resp: %+v", resp)
	}
}

func TestSpeedtestPostSummaryReportLogging(t *testing.T) {
	srv := New(Config{NodeID: "node-st-report"})
	h := localHostHandler(srv)

	// 1. Healthy report -> info level
	okReport := `{"rttMinMs":8.2,"rttAvgMs":12.4,"rttP95Ms":18.1,"jitterMs":2.1,"downlinkMbps":420.5,"uplinkMbps":310.2,"payloadBytes":524288,"samples":5,"transport":"http","target":"local","status":"ok"}`
	req := httptest.NewRequest(http.MethodPost, "/api/debug/speedtest", strings.NewReader(okReport))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ok report status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. High RTT report (>= 150ms) -> warn level
	highRTT := `{"rttMinMs":140,"rttAvgMs":182.5,"rttP95Ms":220,"jitterMs":19.3,"downlinkMbps":25.0,"uplinkMbps":12.5,"payloadBytes":524288,"samples":5,"transport":"http","target":"peer-1","status":"ok"}`
	req = httptest.NewRequest(http.MethodPost, "/api/debug/speedtest", strings.NewReader(highRTT))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("highRTT report status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Error status report -> warn level with err field
	errReport := `{"rttMinMs":10,"rttAvgMs":15,"rttP95Ms":20,"jitterMs":1.2,"downlinkMbps":0,"uplinkMbps":0,"payloadBytes":524288,"samples":5,"transport":"http","target":"peer-2","status":"error","err":"uplink timeout"}`
	req = httptest.NewRequest(http.MethodPost, "/api/debug/speedtest", strings.NewReader(errReport))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("errReport status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 4. Invalid JSON -> 400
	req = httptest.NewRequest(http.MethodPost, "/api/debug/speedtest", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid json, got %d", rec.Code)
	}

	res := srv.getDiagLogs().Query(diaglog.QueryFilter{Category: "perf", Query: "desktop_speedtest"})
	if len(res.Entries) != 3 {
		t.Fatalf("expected 3 desktop_speedtest entries, got %d: %+v", len(res.Entries), res.Entries)
	}
	if res.Entries[0].Level != "info" {
		t.Fatalf("entry 0 expected info, got %s", res.Entries[0].Level)
	}
	if res.Entries[1].Level != "warn" || res.Entries[1].Fields["target"] != "peer-1" {
		t.Fatalf("entry 1 expected warn for high RTT, got %+v", res.Entries[1])
	}
	if res.Entries[2].Level != "warn" || res.Entries[2].Fields["err"] != "uplink timeout" {
		t.Fatalf("entry 2 expected warn with err, got %+v", res.Entries[2])
	}
}
