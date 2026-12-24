package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/jarvisluk/pebble-kit/guest"
	"github.com/jarvisluk/pebble-kit/rendezvous"
)

func newGuestTestServer(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	srv := New(Config{
		Version:     "0.1.0",
		NodeID:      "node-guest-test",
		Hostname:    "host.local",
		DataDir:     t.TempDir(),
		OwnerAuthFn: allowTestOwnerAuth,
	})
	t.Cleanup(srv.Close)
	return srv, srv.Handler(), srv.LocalSessionToken()
}

func decodeGuestResp(t *testing.T, body []byte) guestSessionResponse {
	t.Helper()
	var resp guestSessionResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode guestSessionResponse failed: %v (body=%s)", err, string(body))
	}
	return resp
}

func TestGuestAPIUnauthenticatedBlocked(t *testing.T) {
	_, h, _ := newGuestTestServer(t)

	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/guest/session"},
		{http.MethodGet, "/api/guest/session"},
		{http.MethodDelete, "/api/guest/session"},
		{http.MethodPost, "/api/guest/session/join"},
		{http.MethodPost, "/api/guest/session/approve"},
		{http.MethodPost, "/api/guest/session/reject"},
		{http.MethodPost, "/api/guest/session/pause"},
		{http.MethodPost, "/api/guest/session/blackout"},
		{http.MethodPost, "/api/guest/session/kill"},
	}

	for _, ep := range endpoints {
		rec := doRemoteJSON(t, h, ep.method, ep.path, "127.0.0.1:54321", "", nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d, want 401 (body=%s)", ep.method, ep.path, rec.Code, rec.Body.String())
		}
	}
}

func TestGuestAPIFullLifecycleAndCircuitBreaker(t *testing.T) {
	srv, h, tok := newGuestTestServer(t)
	var releases atomic.Int64
	srv.guestState.setOnReleaseModifiers(func() {
		releases.Add(1)
	})

	const addr = "127.0.0.1:54321"

	// 1. Create session with defaults (least privilege).
	rec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session", addr, tok, map[string]any{})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/guest/session status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}
	created := decodeGuestResp(t, rec.Body.Bytes())
	if created.State != "Waiting" {
		t.Fatalf("state = %q, want Waiting", created.State)
	}
	if len(created.AssistCode) != guest.AssistCodeLength {
		t.Fatalf("assist_code length = %d, want %d", len(created.AssistCode), guest.AssistCodeLength)
	}
	if !strings.Contains(created.FormattedCode, "-") {
		t.Fatalf("formatted_code = %q, want XXX-XXX-XXX", created.FormattedCode)
	}
	if !strings.Contains(created.InviteURL, "#") {
		t.Fatalf("invite_url = %q, must carry secret in #fragment", created.InviteURL)
	}
	if len(created.SASCode) != 6 {
		t.Fatalf("sas_code = %q, want 6 digits", created.SASCode)
	}
	if created.TTLSec != defaultGuestTTLSeconds {
		t.Fatalf("ttl_sec = %d, want %d", created.TTLSec, defaultGuestTTLSeconds)
	}
	if !created.Capabilities.View || created.Capabilities.AllowInput || created.Capabilities.AllowClipboard || created.Capabilities.AllowAudio || created.Capabilities.RelayOnly {
		t.Fatalf("unexpected default capabilities: %+v", created.Capabilities)
	}

	// 2. Three wrong join attempts trigger 429 GUEST_RATE_LIMITED circuit breaker.
	for i := 1; i <= 3; i++ {
		badCode := "000000000"
		if created.AssistCode == badCode {
			badCode = "999999999"
		}
		jrec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/join", addr, tok, map[string]any{
			"assist_code": badCode,
		})
		var jerr guestErrorResponse
		if err := json.Unmarshal(jrec.Body.Bytes(), &jerr); err != nil {
			t.Fatalf("decode error attempt %d: %v", i, err)
		}
		if i < 3 {
			if jrec.Code != http.StatusBadRequest || jerr.Code != guest.CodeInvalid {
				t.Fatalf("attempt %d: got status=%d code=%q, want 400 %s", i, jrec.Code, jerr.Code, guest.CodeInvalid)
			}
		} else {
			if jrec.Code != http.StatusTooManyRequests || jerr.Code != guest.CodeRateLimited {
				t.Fatalf("attempt %d: got status=%d code=%q, want 429 %s", i, jrec.Code, jerr.Code, guest.CodeRateLimited)
			}
		}
	}

	// 3. Recreate -> Join -> Reject returns GUEST_HOST_REJECTED.
	rec = doRemoteJSON(t, h, http.MethodPost, "/api/guest/session", addr, tok, map[string]any{})
	if rec.Code != http.StatusCreated {
		t.Fatalf("recreate status = %d, want 201", rec.Code)
	}
	created = decodeGuestResp(t, rec.Body.Bytes())

	jrec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/join", addr, tok, map[string]any{
		"assist_code": created.FormattedCode,
	})
	if jrec.Code != http.StatusOK {
		t.Fatalf("join status = %d, want 200 (body=%s)", jrec.Code, jrec.Body.String())
	}
	joined := decodeGuestResp(t, jrec.Body.Bytes())
	if joined.State != "PendingApproval" || joined.SASCode == "" {
		t.Fatalf("unexpected join state: %+v", joined)
	}

	rejRec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/reject", addr, tok, nil)
	if rejRec.Code != http.StatusOK {
		t.Fatalf("reject status = %d, want 200", rejRec.Code)
	}
	rejected := decodeGuestResp(t, rejRec.Body.Bytes())
	if rejected.Code != guest.CodeHostRejected || rejected.State != "Closed" {
		t.Fatalf("unexpected reject response: %+v", rejected)
	}

	// 4. Recreate -> Join -> Approve (default view-only, then verify GET).
	rec = doRemoteJSON(t, h, http.MethodPost, "/api/guest/session", addr, tok, map[string]any{})
	created = decodeGuestResp(t, rec.Body.Bytes())
	jrec = doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/join", addr, tok, map[string]any{
		"assist_code": created.AssistCode,
	})
	if jrec.Code != http.StatusOK {
		t.Fatalf("join status = %d, want 200", jrec.Code)
	}
	appRec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/approve", addr, tok, map[string]any{})
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve view-only status = %d, want 200 (body=%s)", appRec.Code, appRec.Body.String())
	}
	approved := decodeGuestResp(t, appRec.Body.Bytes())
	if approved.State != "Active" || approved.Capabilities.AllowInput {
		t.Fatalf("expected Active view-only session, got %+v", approved)
	}

	// 5. Recreate -> Join -> Approve with allow_input=true override.
	rec = doRemoteJSON(t, h, http.MethodPost, "/api/guest/session", addr, tok, map[string]any{
		"allow_input": false,
		"ttl_sec":     300,
	})
	created = decodeGuestResp(t, rec.Body.Bytes())
	_ = doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/join", addr, tok, map[string]any{
		"assist_code": created.AssistCode,
	})
	appRec = doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/approve", addr, tok, map[string]any{
		"allow_input": true,
	})
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve with control status = %d, want 200", appRec.Code)
	}
	approved = decodeGuestResp(t, appRec.Body.Bytes())
	if approved.State != "Active" || !approved.Capabilities.AllowInput || !approved.ReconnectTicketIssued {
		t.Fatalf("expected Active with allow_input=true and ticket issued, got %+v", approved)
	}

	srv.guestState.mu.Lock()
	ticketID := srv.guestState.lastTicketID
	srv.guestState.mu.Unlock()
	if ticketID == "" {
		t.Fatalf("expected non-empty reconnect ticket ID")
	}

	// 6. Pause input -> triggers ReleaseAllModifiers.
	beforePause := releases.Load()
	pauseRec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/pause", addr, tok, map[string]any{
		"paused": true,
	})
	if pauseRec.Code != http.StatusOK {
		t.Fatalf("pause status = %d, want 200", pauseRec.Code)
	}
	paused := decodeGuestResp(t, pauseRec.Body.Bytes())
	if !paused.PausedInput || paused.State != "PausedInput" {
		t.Fatalf("expected PausedInput, got %+v", paused)
	}
	if releases.Load() <= beforePause {
		t.Fatalf("pause must trigger ReleaseAllModifiers (before=%d after=%d)", beforePause, releases.Load())
	}

	// Resume from pause.
	resRec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/pause", addr, tok, map[string]any{
		"paused": false,
	})
	resumed := decodeGuestResp(t, resRec.Body.Bytes())
	if resumed.PausedInput || resumed.State != "Active" {
		t.Fatalf("expected resumed Active, got %+v", resumed)
	}

	// 7. Blackout -> triggers ReleaseAllModifiers.
	beforeBlackout := releases.Load()
	boRec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/blackout", addr, tok, map[string]any{
		"blackout": true,
	})
	if boRec.Code != http.StatusOK {
		t.Fatalf("blackout status = %d, want 200", boRec.Code)
	}
	blackout := decodeGuestResp(t, boRec.Body.Bytes())
	if !blackout.ScreenBlackout || blackout.State != "Blackout" {
		t.Fatalf("expected Blackout, got %+v", blackout)
	}
	if releases.Load() <= beforeBlackout {
		t.Fatalf("blackout must trigger ReleaseAllModifiers (before=%d after=%d)", beforeBlackout, releases.Load())
	}

	// Unblackout.
	unboRec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/blackout", addr, tok, map[string]any{
		"blackout": false,
	})
	unbo := decodeGuestResp(t, unboRec.Body.Bytes())
	if unbo.ScreenBlackout || unbo.State != "Active" {
		t.Fatalf("expected Active after unblackout, got %+v", unbo)
	}

	// GET snapshot check.
	getRec := doRemoteJSON(t, h, http.MethodGet, "/api/guest/session", addr, tok, nil)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/guest/session status = %d, want 200", getRec.Code)
	}
	snap := decodeGuestResp(t, getRec.Body.Bytes())
	if snap.State != "Active" || snap.OwnerPriorityPreempted {
		t.Fatalf("unexpected GET snapshot: %+v", snap)
	}

	// 8. Kill switch via POST /api/guest/session/kill.
	beforeKill := releases.Load()
	killRec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/kill", addr, tok, nil)
	if killRec.Code != http.StatusOK {
		t.Fatalf("kill status = %d, want 200", killRec.Code)
	}
	killed := decodeGuestResp(t, killRec.Body.Bytes())
	if !killed.Killed || killed.State != "Closed" || killed.ReconnectTicketIssued {
		t.Fatalf("expected Killed Closed state, got %+v", killed)
	}
	if releases.Load() <= beforeKill {
		t.Fatalf("kill must trigger ReleaseAllModifiers (before=%d after=%d)", beforeKill, releases.Load())
	}

	// Reconnect ticket must be revoked / unusable after kill switch.
	if _, err := srv.guestState.session.RedeemReconnectTicket(ticketID, []byte("n"), []byte("c"), []byte("m"), guest.CapView); err == nil {
		t.Fatalf("expected reconnect ticket redemption to fail after kill switch")
	}

	// DELETE /api/guest/session also works.
	delRec := doRemoteJSON(t, h, http.MethodDelete, "/api/guest/session", addr, tok, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/guest/session status = %d, want 200", delRec.Code)
	}
}

func TestGuestAPIExpiredCodeReturns410(t *testing.T) {
	srv, h, tok := newGuestTestServer(t)
	fakeNow := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	srv.guestState.clock = func() time.Time { return fakeNow }

	const addr = "127.0.0.1:54321"
	rec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session", addr, tok, map[string]any{
		"ttl_sec": 10,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201", rec.Code)
	}
	created := decodeGuestResp(t, rec.Body.Bytes())

	// Advance clock past TTL.
	fakeNow = fakeNow.Add(11 * time.Second)

	jrec := doRemoteJSON(t, h, http.MethodPost, "/api/guest/session/join", addr, tok, map[string]any{
		"assist_code": created.AssistCode,
	})
	if jrec.Code != http.StatusGone {
		t.Fatalf("expired join status = %d, want 410 (body=%s)", jrec.Code, jrec.Body.String())
	}
	var jerr guestErrorResponse
	if err := json.Unmarshal(jrec.Body.Bytes(), &jerr); err != nil {
		t.Fatalf("decode expired error: %v", err)
	}
	if jerr.Code != guest.CodeExpired {
		t.Fatalf("expired error code = %q, want %s", jerr.Code, guest.CodeExpired)
	}
}

func TestGuestAPINoChineseHardcoded(t *testing.T) {
	raw, err := os.ReadFile("guest_api.go")
	if err != nil {
		t.Fatalf("read guest_api.go: %v", err)
	}
	for _, r := range string(raw) {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("guest_api.go contains hardcoded Chinese character %q", r)
		}
	}
}

func TestGuestAPIRendezvousCreateAndJoin(t *testing.T) {
	rvSrv := rendezvous.NewServer(rendezvous.Config{
		DisableRateLimit: true,
		SweepInterval:    -1,
	})
	t.Cleanup(func() { _ = rvSrv.Close() })
	rvHTTP := httptest.NewServer(rvSrv)
	t.Cleanup(rvHTTP.Close)

	hostSrv := New(Config{
		Version:       "0.1.0",
		NodeID:        "node-rv-host",
		Hostname:      "host-rv.local",
		DataDir:       t.TempDir(),
		OwnerAuthFn:   allowTestOwnerAuth,
		RendezvousURL: rvHTTP.URL,
	})
	t.Cleanup(hostSrv.Close)

	guestSrv := New(Config{
		Version:       "0.1.0",
		NodeID:        "node-rv-guest",
		Hostname:      "guest-rv.local",
		DataDir:       t.TempDir(),
		OwnerAuthFn:   allowTestOwnerAuth,
		RendezvousURL: rvHTTP.URL,
	})
	t.Cleanup(guestSrv.Close)

	const addr = "127.0.0.1:54321"
	crec := doRemoteJSON(t, hostSrv.Handler(), http.MethodPost, "/api/guest/session", addr, hostSrv.LocalSessionToken(), map[string]any{
		"ttl_sec": 600,
	})
	if crec.Code != http.StatusCreated {
		t.Fatalf("host create status = %d, want 201 (body=%s)", crec.Code, crec.Body.String())
	}
	created := decodeGuestResp(t, crec.Body.Bytes())
	if !created.RendezvousConfigured {
		t.Fatalf("expected rendezvous_configured = true")
	}
	if created.AssistCode == "" || created.SessionID == "" {
		t.Fatalf("expected non-empty assist_code and session_id, got %+v", created)
	}

	// Second independent server (acting as Guest) joins via Rendezvous using only the short assist code.
	jrec := doRemoteJSON(t, guestSrv.Handler(), http.MethodPost, "/api/guest/session/join", addr, guestSrv.LocalSessionToken(), map[string]any{
		"assist_code": created.FormattedCode,
	})
	if jrec.Code != http.StatusOK {
		t.Fatalf("guest join via rendezvous status = %d, want 200 (body=%s)", jrec.Code, jrec.Body.String())
	}
	joined := decodeGuestResp(t, jrec.Body.Bytes())
	if joined.SessionID != created.SessionID {
		t.Fatalf("joined session_id = %q, want %q", joined.SessionID, created.SessionID)
	}
	if !joined.RendezvousConfigured {
		t.Fatalf("expected joined rendezvous_configured = true")
	}

	// Second join with same single-use assist code should be rejected as session full / already used.
	jrec2 := doRemoteJSON(t, guestSrv.Handler(), http.MethodPost, "/api/guest/session/join", addr, guestSrv.LocalSessionToken(), map[string]any{
		"assist_code": created.AssistCode,
	})
	if jrec2.Code != http.StatusConflict {
		t.Fatalf("duplicate rendezvous join status = %d, want 409 (body=%s)", jrec2.Code, jrec2.Body.String())
	}
}

func TestNormalizeAssistCodeDigits(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"ABC123DEF", "ABC123DEF"},
		{"abc-123-def", "ABC123DEF"},
		{"  7k9-m2p-4qx \n", "7K9M2P4QX"},
		{"---", ""},
	}
	for _, tc := range cases {
		if got := normalizeAssistCodeDigits(tc.in); got != tc.want {
			t.Fatalf("normalizeAssistCodeDigits(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func BenchmarkNormalizeAssistCodeDigits(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = normalizeAssistCodeDigits("7K9M2P4QX")
		_ = normalizeAssistCodeDigits("7k9-m2p-4qx")
	}
}
