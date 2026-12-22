package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/compat"
)

func mustJSONBody(t *testing.T, v any) io.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	return bytes.NewReader(b)
}

func TestCompatHeadersAndInfoAndBootstrapMetadata(t *testing.T) {
	srv := New(Config{
		Version:  "1.2.3",
		Hostname: "test-host",
		DataDir:  t.TempDir(),
	})
	t.Cleanup(srv.Close)
	h := srv.Handler()

	// RD-HDR-01: /api/info emits X-Pebble-* headers & compat metadata.
	req := httptest.NewRequest(http.MethodGet, "/api/info", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/info status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get(compat.HeaderApp); got != compat.AppPebbleDesktop {
		t.Fatalf("X-Pebble-App = %q, want %q", got, compat.AppPebbleDesktop)
	}
	if got := rec.Header().Get(compat.HeaderVersion); got != "1.2.3" {
		t.Fatalf("X-Pebble-Version = %q, want 1.2.3", got)
	}
	if got := rec.Header().Get(compat.HeaderProtocol); got != "2" {
		t.Fatalf("X-Pebble-Protocol = %q, want 2", got)
	}

	var info infoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatalf("unmarshal info: %v", err)
	}
	if info.App != compat.AppPebbleDesktop || info.Version != "1.2.3" || info.ProtocolVersion != compat.CurrentProtocol || info.MinClientProtocol != 1 {
		t.Fatalf("unexpected info compat fields: %+v", info)
	}

	// RD-BOOT-01: /api/bootstrap embeds app, version, protocolVersion, minClientProtocol in info.
	bootReq := httptest.NewRequest(http.MethodGet, "/api/bootstrap", nil)
	bootReq.RemoteAddr = "127.0.0.1:54321"
	bootReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
	bootRec := httptest.NewRecorder()
	h.ServeHTTP(bootRec, bootReq)
	if bootRec.Code != http.StatusOK {
		t.Fatalf("GET /api/bootstrap status = %d, want 200; body=%s", bootRec.Code, bootRec.Body.String())
	}
	var boot struct {
		Info infoResponse `json:"info"`
	}
	if err := json.Unmarshal(bootRec.Body.Bytes(), &boot); err != nil {
		t.Fatalf("unmarshal bootstrap: %v", err)
	}
	if boot.Info.App != compat.AppPebbleDesktop || boot.Info.Version != "1.2.3" || boot.Info.ProtocolVersion != compat.CurrentProtocol {
		t.Fatalf("unexpected bootstrap info compat fields: %+v", boot.Info)
	}

	// RD-HDR-02: CORS exposes X-Pebble-* headers.
	corsReq := httptest.NewRequest(http.MethodOptions, "/api/info", nil)
	corsReq.Header.Set("Origin", "http://localhost:5173")
	corsRec := httptest.NewRecorder()
	h.ServeHTTP(corsRec, corsReq)
	if expose := corsRec.Header().Get("Access-Control-Expose-Headers"); expose != "" && !strings.Contains(expose, compat.HeaderVersion) {
		t.Fatalf("CORS Access-Control-Expose-Headers missing %s: %q", compat.HeaderVersion, expose)
	}
}

func TestCrossVersionAndCrossAppMeshPairingMatrix(t *testing.T) {
	srv := New(Config{
		Version:        "1.2.3",
		MinPeerVersion: "1.1.0",
		Hostname:       "desktop-host",
		DataDir:        t.TempDir(),
	})
	t.Cleanup(srv.Close)
	h := srv.Handler()

	cases := []struct {
		name           string
		payload        map[string]any
		wantStatus     string
		wantReason     string
		wantCanPair    bool
		wantDegradedHr bool
	}{
		{
			name: "RD-PAIR-01_old_desktop_proto1",
			payload: map[string]any{
				"deviceName": "Old iPad", "os": "ios",
				"app": "pebble-desktop", "version": "0.9.0", "protocolVersion": 1, "peerId": "peer-old-ipad",
			},
			wantStatus:     compat.StatusDegraded,
			wantReason:     compat.ReasonProtocolMismatch,
			wantCanPair:    true,
			wantDegradedHr: true,
		},
		{
			name: "RD-PAIR-02_custom_min_peer_version_enforced",
			payload: map[string]any{
				"deviceName": "Desktop 1.0.5", "os": "darwin",
				"app": "pebble-desktop", "version": "1.0.5", "protocolVersion": 2, "peerId": "peer-105",
			},
			wantStatus:     compat.StatusDegraded,
			wantReason:     compat.ReasonPeerVersionTooOld,
			wantCanPair:    true,
			wantDegradedHr: true,
		},
		{
			name: "RD-PAIR-03_minor_diff_same_proto",
			payload: map[string]any{
				"deviceName": "Desktop 1.1.0", "os": "darwin",
				"app": "pebble-desktop", "version": "1.1.0", "protocolVersion": 2, "peerId": "peer-110",
			},
			wantStatus:  compat.StatusVersionMismatch,
			wantReason:  compat.ReasonPeerVersionOlder,
			wantCanPair: true,
		},
		{
			name: "RD-PAIR-04_cross_app_pebble_bot_no_semver_clash",
			payload: map[string]any{
				"deviceName": "Pebble Bot Hub", "os": "darwin",
				"app": "pebble", "version": "0.3.24", "protocolVersion": 2, "peerId": "peer-bot-hub",
			},
			wantStatus:  compat.StatusCompatible,
			wantReason:  "",
			wantCanPair: true,
		},
		{
			name: "RD-PAIR-05_cross_app_old_pebble_bot_proto1",
			payload: map[string]any{
				"deviceName": "Old Pebble Bot", "os": "linux",
				"app": "pebble", "version": "0.2.0", "protocolVersion": 1, "peerId": "peer-old-bot",
			},
			wantStatus:     compat.StatusDegraded,
			wantReason:     compat.ReasonProtocolMismatch,
			wantCanPair:    true,
			wantDegradedHr: true,
		},
		{
			name: "RD-PAIR-06_unheadered_legacy_client",
			payload: map[string]any{
				"deviceName": "Legacy Client", "os": "linux", "peerId": "peer-legacy",
			},
			wantStatus:  compat.StatusCompatible,
			wantReason:  "",
			wantCanPair: true,
		},
	}

	reqIDs := make(map[string]string, len(cases))
	for _, tc := range cases {
		lanReq := httptest.NewRequest(http.MethodPost, "/api/mesh/lan-join", mustJSONBody(t, tc.payload))
		lanReq.RemoteAddr = "192.168.1.42:50000"
		lanRec := httptest.NewRecorder()
		h.ServeHTTP(lanRec, lanReq)
		if lanRec.Code != http.StatusAccepted {
			t.Fatalf("%s: LAN join status = %d, want 202; body=%s", tc.name, lanRec.Code, lanRec.Body.String())
		}
		if tc.wantDegradedHr {
			if got := lanRec.Header().Get(compat.HeaderCompatStatus); got != compat.StatusDegraded {
				t.Fatalf("%s: X-Pebble-Compat-Status = %q, want degraded", tc.name, got)
			}
		}
		var resp struct {
			RequestID string `json:"requestId"`
		}
		if err := json.Unmarshal(lanRec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%s: unmarshal: %v", tc.name, err)
		}
		reqIDs[tc.name] = resp.RequestID
	}

	// Verify host sees concrete compat report for every pending request.
	listReq := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests", nil)
	listReq.RemoteAddr = "127.0.0.1:54321"
	listReq.Header.Set(localTokenHeaderName, srv.LocalSessionToken())
	listRec := httptest.NewRecorder()
	h.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list join requests status = %d, want 200", listRec.Code)
	}
	var listResp struct {
		Requests []PendingJoinRequest `json:"requests"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	byID := make(map[string]PendingJoinRequest, len(listResp.Requests))
	for _, r := range listResp.Requests {
		byID[r.ID] = r
	}
	for _, tc := range cases {
		rec, ok := byID[reqIDs[tc.name]]
		if !ok || rec.Compat == nil {
			t.Fatalf("%s: missing pending request or compat report", tc.name)
		}
		if rec.Compat.CanPair != tc.wantCanPair || rec.Compat.Status != tc.wantStatus || rec.Compat.Reason != tc.wantReason {
			t.Fatalf("%s: got compat=%+v, want CanPair=%v Status=%q Reason=%q", tc.name, rec.Compat, tc.wantCanPair, tc.wantStatus, tc.wantReason)
		}
	}
}
