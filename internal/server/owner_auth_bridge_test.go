package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jarvisluk/pebble-kit/pairing"
)

func TestLoadOwnerAuthBridgeFromEnvValidation(t *testing.T) {
	t.Parallel()
	validToken := strings.Repeat("a", 64)

	if b := loadOwnerAuthBridgeFromEnv(func(string) string { return "" }); b != nil {
		t.Fatalf("expected nil bridge when env unset, got %+v", b)
	}
	if b := loadOwnerAuthBridgeFromEnv(func(k string) string {
		switch k {
		case envOwnerAuthURL:
			return "http://192.168.1.10:9999/owner-auth"
		case envOwnerAuthToken:
			return validToken
		default:
			return ""
		}
	}); b != nil {
		t.Fatalf("expected non-loopback URL to be rejected, got %+v", b)
	}
	if b := loadOwnerAuthBridgeFromEnv(func(k string) string {
		switch k {
		case envOwnerAuthURL:
			return "https://127.0.0.1:9999/owner-auth"
		case envOwnerAuthToken:
			return validToken
		default:
			return ""
		}
	}); b != nil {
		t.Fatalf("expected non-http scheme to be rejected, got %+v", b)
	}
	if b := loadOwnerAuthBridgeFromEnv(func(k string) string {
		switch k {
		case envOwnerAuthURL:
			return "http://127.0.0.1:9999/owner-auth"
		case envOwnerAuthToken:
			return "short-token"
		default:
			return ""
		}
	}); b != nil {
		t.Fatalf("expected short token to be rejected, got %+v", b)
	}
	b := loadOwnerAuthBridgeFromEnv(func(k string) string {
		switch k {
		case envOwnerAuthURL:
			return "http://127.0.0.1:54321/owner-auth"
		case envOwnerAuthToken:
			return validToken
		case envOwnerAuthBridgeID:
			return "bridge-uuid-123"
		default:
			return ""
		}
	})
	if b == nil || b.bridgeID != "bridge-uuid-123" || b.endpointURL != "http://127.0.0.1:54321/owner-auth" {
		t.Fatalf("expected valid loopback bridge, got %+v", b)
	}
}

func TestFormatFallbackOwnerAuthReasonPerOS(t *testing.T) {
	t.Parallel()
	// Known cross-language HMAC test vector verified in Swift OwnerAuthReasonTests too.
	const vectorToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const vectorNonce = "abcdef0123456789"
	const vectorAction = "approve_pairing"
	gotProof := computeOwnerAuthProof(vectorToken, vectorNonce, vectorAction)
	if !verifyOwnerAuthProof(vectorToken, vectorNonce, vectorAction, gotProof) {
		t.Fatalf("verifyOwnerAuthProof failed for self-generated proof %q", gotProof)
	}
	if verifyOwnerAuthProof(vectorToken, vectorNonce, "revoke_device", gotProof) {
		t.Fatal("proof bound to approve_pairing must not validate for revoke_device")
	}

	cases := []struct {
		goos string
		in   string
		want string
	}{
		{"darwin", "Approve pairing request from iPhone (code 724480).", "approve pairing request from iPhone (code 724480)"},
		{"darwin", "OTP code request", "OTP code request"},
		{"darwin", "", "authorize a sensitive Pebble Desktop action"},
		{"windows", "approve pairing request from iPhone (code 724480).", "Pebble Desktop — Approve pairing request from iPhone (code 724480)"},
		{"windows", "authorize a sensitive Pebble Desktop action", "Authorize a sensitive Pebble Desktop action"},
		{"linux", "revoke paired device iPhone.", "Pebble Desktop — Revoke paired device iPhone"},
	}
	for _, tc := range cases {
		if got := formatFallbackOwnerAuthReason(tc.in, tc.goos); got != tc.want {
			t.Errorf("formatFallbackOwnerAuthReason(%q, %q) = %q, want %q", tc.in, tc.goos, got, tc.want)
		}
	}
}

func TestOwnerAuthBridgeVerifyHMACProofAndFailClosed(t *testing.T) {
	t.Parallel()
	token := strings.Repeat("b", 64)

	var mode atomic.Int32 // 0=ok, 1=bad_proof, 2=cancelled, 3=unavailable
	var lastReq atomic.Value
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req ownerAuthBridgeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		lastReq.Store(req)
		w.Header().Set("Content-Type", "application/json")
		switch mode.Load() {
		case 0:
			_ = json.NewEncoder(w).Encode(ownerAuthBridgeResponse{
				Verified: true,
				Method:   "macos_touch_id_or_passcode",
				Proof:    computeOwnerAuthProof(token, req.Nonce, req.Action),
			})
		case 1:
			_ = json.NewEncoder(w).Encode(ownerAuthBridgeResponse{
				Verified: true,
				Method:   "macos_touch_id_or_passcode",
				Proof:    strings.Repeat("0", 64),
			})
		case 2:
			_ = json.NewEncoder(w).Encode(ownerAuthBridgeResponse{
				Verified: false,
				Code:     pairing.ErrCodeOwnerAuthCancelled,
				Message:  "user cancelled Touch ID",
			})
		case 3:
			_ = json.NewEncoder(w).Encode(ownerAuthBridgeResponse{
				Verified: false,
				Code:     pairing.ErrCodeOwnerAuthUnavailable,
				Message:  "Touch ID unavailable",
			})
		}
	}))
	defer ts.Close()

	bridge := &ownerAuthBridge{
		endpointURL: ts.URL + "/owner-auth",
		token:       token,
		bridgeID:    "bridge-test-1",
		client:      ts.Client(),
	}

	prompt := ownerAuthPrompt{
		Action:     ownerAuthActionApprovePairing,
		DeviceName: "iPhone",
		SASCode:    "724480",
		Reason:     "Approve pairing request from iPhone (code 724480).",
	}

	// 1. Valid HMAC proof succeeds.
	ok, fb, err := bridge.Verify(context.Background(), prompt)
	if !ok || fb || err != nil {
		t.Fatalf("valid bridge response: ok=%v fb=%v err=%v", ok, fb, err)
	}
	gotReq, _ := lastReq.Load().(ownerAuthBridgeRequest)
	if gotReq.Action != ownerAuthActionApprovePairing || gotReq.DeviceName != "iPhone" || gotReq.SASCode != "724480" {
		t.Fatalf("unexpected bridge request: %+v", gotReq)
	}
	if gotReq.Reason != "approve pairing request from iPhone (code 724480)" {
		t.Fatalf("expected HIG-formatted lowercase reason without period, got %q", gotReq.Reason)
	}

	// 2. Forged proof fails closed (no fallback).
	mode.Store(1)
	ok, fb, err = bridge.Verify(context.Background(), prompt)
	if ok || fb || !errors.Is(err, pairing.ErrOwnerAuthFailed) {
		t.Fatalf("forged proof must fail closed: ok=%v fb=%v err=%v", ok, fb, err)
	}

	// 3. Cancellation returns ErrOwnerAuthCancelled without falling back to CLI prompt.
	mode.Store(2)
	ok, fb, err = bridge.Verify(context.Background(), prompt)
	if ok || fb || !errors.Is(err, pairing.ErrOwnerAuthCancelled) {
		t.Fatalf("cancelled must not fallback: ok=%v fb=%v err=%v", ok, fb, err)
	}

	// 4. Unavailable returns ErrOwnerAuthUnavailable without falling back to CLI prompt.
	mode.Store(3)
	ok, fb, err = bridge.Verify(context.Background(), prompt)
	if ok || fb || !errors.Is(err, pairing.ErrOwnerAuthUnavailable) {
		t.Fatalf("unavailable: ok=%v fb=%v err=%v", ok, fb, err)
	}

	// 5. Dead/closed bridge signals fallback so host does not brick if parent app exited.
	ts.Close()
	ok, fb, err = bridge.Verify(context.Background(), prompt)
	if ok || !fb || err != nil {
		t.Fatalf("unreachable bridge should request fallback: ok=%v fb=%v err=%v", ok, fb, err)
	}
}

func TestServerPairingApproveAndPeerRevokeUseStructuredOwnerAuthBridge(t *testing.T) {
	t.Parallel()
	token := strings.Repeat("c", 64)
	bridgeID := "bridge-e2e-uuid"

	var recorded []ownerAuthBridgeRequest
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req ownerAuthBridgeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		recorded = append(recorded, req)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ownerAuthBridgeResponse{
			Verified: true,
			Method:   "macos_touch_id_or_passcode",
			Proof:    computeOwnerAuthProof(token, req.Nonce, req.Action),
		})
	}))
	defer ts.Close()

	srv := New(Config{
		Hostname: "mac-mini",
		DataDir:  t.TempDir(),
	})
	defer srv.Close()
	srv.ownerAuthBridge = &ownerAuthBridge{
		endpointURL: ts.URL + "/owner-auth",
		token:       token,
		bridgeID:    bridgeID,
		client:      ts.Client(),
	}
	h := hostTestHandler(srv)

	// 1. GET /api/info exposes public ownerAuthBridgeId and never leaks secret token.
	infoRec := doJSON(t, h, http.MethodGet, "/api/info", nil)
	if infoRec.Code != http.StatusOK {
		t.Fatalf("GET /api/info status=%d body=%s", infoRec.Code, infoRec.Body.String())
	}
	if strings.Contains(infoRec.Body.String(), token) {
		t.Fatal("GET /api/info leaked secret owner auth bridge token")
	}
	var infoMap map[string]any
	if err := json.Unmarshal(infoRec.Body.Bytes(), &infoMap); err != nil {
		t.Fatalf("decode /api/info: %v", err)
	}
	if infoMap["ownerAuthBridgeId"] != bridgeID {
		t.Fatalf("ownerAuthBridgeId = %v, want %q", infoMap["ownerAuthBridgeId"], bridgeID)
	}

	// 2. Create invite, submit join request, and approve it -> bridge receives structured approve_pairing.
	invRec := doJSON(t, h, http.MethodPost, "/api/mesh/invites", map[string]any{"maxUses": 2, "ttlSeconds": 300})
	if invRec.Code != http.StatusOK && invRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/mesh/invites status=%d body=%s", invRec.Code, invRec.Body.String())
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	if err := json.Unmarshal(invRec.Body.Bytes(), &invResp); err != nil {
		t.Fatalf("decode invite resp: %v", err)
	}
	parsedInviteURL, err := url.Parse(invResp.Invite.URI)
	if err != nil {
		t.Fatalf("parse invite URI: %v", err)
	}
	enrollToken := parsedInviteURL.Query().Get("token")

	joinRec := doRemoteJSON(t, srv.Handler(), http.MethodPost, "/api/mesh/join", "192.168.1.50:55555", "", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      enrollToken,
		"deviceName": "Junrong iPhone",
		"os":         "ios",
		"arch":       "arm64",
		"peerId":     "ios_junrong_01",
	})
	if joinRec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/mesh/join status=%d body=%s", joinRec.Code, joinRec.Body.String())
	}
	var joinResp struct {
		RequestID string `json:"requestId"`
		SASCode   string `json:"sasCode"`
	}
	if err := json.Unmarshal(joinRec.Body.Bytes(), &joinResp); err != nil {
		t.Fatalf("decode join resp: %v", err)
	}

	approveRec := doJSON(t, h, http.MethodPost, "/api/mesh/join-requests/"+joinResp.RequestID+"/approve", nil)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve status=%d body=%s", approveRec.Code, approveRec.Body.String())
	}
	if len(recorded) != 1 {
		t.Fatalf("expected 1 bridge call, got %d", len(recorded))
	}
	if recorded[0].Action != ownerAuthActionApprovePairing ||
		recorded[0].DeviceName != "Junrong iPhone" ||
		recorded[0].SASCode != joinResp.SASCode ||
		recorded[0].AllowSessionCache {
		t.Fatalf("unexpected approve bridge payload: %+v", recorded[0])
	}

	// 3. Revoke the newly paired peer -> bridge receives human-readable device name, not raw peer ID.
	peersRec := doJSON(t, h, http.MethodGet, "/api/mesh/peers", nil)
	var peersResp struct {
		Peers []struct {
			ID         string `json:"id"`
			DeviceName string `json:"deviceName"`
		} `json:"peers"`
	}
	if err := json.Unmarshal(peersRec.Body.Bytes(), &peersResp); err != nil || len(peersResp.Peers) == 0 {
		t.Fatalf("list peers failed: err=%v body=%s", err, peersRec.Body.String())
	}
	peerID := peersResp.Peers[0].ID

	revokeRec := doJSON(t, h, http.MethodDelete, "/api/mesh/peers/"+peerID, nil)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status=%d body=%s", revokeRec.Code, revokeRec.Body.String())
	}
	if len(recorded) != 2 {
		t.Fatalf("expected 2 bridge calls, got %d", len(recorded))
	}
	if recorded[1].Action != ownerAuthActionRevokeDevice ||
		recorded[1].DeviceName != "Junrong iPhone" ||
		recorded[1].Reason != "revoke paired device Junrong iPhone" {
		t.Fatalf("unexpected revoke bridge payload: %+v", recorded[1])
	}
}
