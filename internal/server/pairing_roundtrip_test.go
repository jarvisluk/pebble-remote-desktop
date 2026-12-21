package server

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestPairingRoundtripL2(t *testing.T) {
	now := time.Now().UTC()
	srv := newMeshTestServer(t, t.TempDir(), &now, []net.IP{net.ParseIP("192.168.31.86")})
	h := srv.Handler()
	hostH := hostTestHandler(srv)

	// 1. Host creates invite
	invRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", map[string]any{"ttlSeconds": 120, "maxUses": 1})
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create invite = %d, want 201: %s", invRec.Code, invRec.Body.String())
	}
	var invResp struct {
		Invite MeshInvite `json:"invite"`
	}
	if err := json.Unmarshal(invRec.Body.Bytes(), &invResp); err != nil {
		t.Fatalf("unmarshal invite: %v", err)
	}
	// Extract token from URI query
	u := invResp.Invite.URI
	if u == "" {
		t.Fatal("invite URI is empty")
	}
	// Parse token param
	tok := queryParamFromURI(t, u, "token")
	if tok == "" {
		t.Fatal("invite URI missing token param")
	}

	peerID := "peer-roundtrip-001"
	remote := "192.168.1.44:50001"

	// 2. Wrong token -> 401
	badTokRec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", remote, "", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      "wrong-token",
		"deviceName": "iPhone Test",
		"peerId":     peerID,
	})
	if badTokRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token join = %d, want 401: %s", badTokRec.Code, badTokRec.Body.String())
	}

	// 3. First join with enrollToken alias -> 202 pending + SAS + pollNonce
	joinRec1 := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", remote, "", map[string]any{
		"inviteId":    invResp.Invite.ID,
		"enrollToken": tok,
		"name":        "iPhone Test",
		"os":          "ios",
		"peerId":      peerID,
	})
	if joinRec1.Code != http.StatusAccepted {
		t.Fatalf("join1 = %d, want 202: %s", joinRec1.Code, joinRec1.Body.String())
	}
	var p1 struct {
		Status    string `json:"status"`
		RequestID string `json:"requestId"`
		SASCode   string `json:"sasCode"`
		PollNonce string `json:"pollNonce"`
	}
	if err := json.Unmarshal(joinRec1.Body.Bytes(), &p1); err != nil {
		t.Fatalf("unmarshal join1: %v", err)
	}
	if p1.Status != "pending" || len(p1.SASCode) != 6 || p1.PollNonce == "" || p1.RequestID == "" {
		t.Fatalf("unexpected pending join response: %+v", p1)
	}

	// 4. Idempotent pending replay for same peerId + inviteId returns same requestId (no 401/409, doesn't burn invite)
	joinRec2 := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", remote, "", map[string]any{
		"inviteId":   invResp.Invite.ID,
		"token":      tok,
		"deviceName": "iPhone Test",
		"peerId":     peerID,
	})
	if joinRec2.Code != http.StatusAccepted {
		t.Fatalf("idempotent replay join2 = %d, want 202: %s", joinRec2.Code, joinRec2.Body.String())
	}
	var p2 struct {
		RequestID string `json:"requestId"`
		SASCode   string `json:"sasCode"`
	}
	_ = json.Unmarshal(joinRec2.Body.Bytes(), &p2)
	if p2.RequestID != p1.RequestID || p2.SASCode != p1.SASCode {
		t.Fatalf("idempotent replay mismatch: got %+v, want req=%s sas=%s", p2, p1.RequestID, p1.SASCode)
	}

	// 5. Poll with wrong nonce -> 401
	badPoll := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+p1.RequestID, nil)
	badPoll.Header.Set("X-Pebble-Join-Nonce", "bad-nonce")
	badPollRec := httptest.NewRecorder()
	h.ServeHTTP(badPollRec, badPoll)
	if badPollRec.Code != http.StatusUnauthorized {
		t.Fatalf("bad nonce poll = %d, want 401: %s", badPollRec.Code, badPollRec.Body.String())
	}

	// 6. Host approves -> client polls with valid nonce -> gets sessionToken1
	appRec := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+p1.RequestID+"/approve", nil)
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve1 = %d, want 200: %s", appRec.Code, appRec.Body.String())
	}
	okPoll := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+p1.RequestID, nil)
	okPoll.Header.Set("X-Pebble-Join-Nonce", p1.PollNonce)
	okPollRec := httptest.NewRecorder()
	h.ServeHTTP(okPollRec, okPoll)
	if okPollRec.Code != http.StatusOK {
		t.Fatalf("ok poll1 = %d, want 200: %s", okPollRec.Code, okPollRec.Body.String())
	}
	var pollResp1 struct {
		Status    string        `json:"status"`
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	_ = json.Unmarshal(okPollRec.Body.Bytes(), &pollResp1)
	if pollResp1.Status != "approved" || pollResp1.Bootstrap.SessionToken == "" {
		t.Fatalf("unexpected approved poll1: %+v", pollResp1)
	}
	tok1 := pollResp1.Bootstrap.SessionToken

	// 7. Authorized call with tok1 -> 200
	infoRec1 := doRemoteJSON(t, h, http.MethodGet, "/api/mesh/peers", remote, tok1, nil)
	if infoRec1.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/peers with tok1 = %d, want 200: %s", infoRec1.Code, infoRec1.Body.String())
	}

	// 8. Re-scan / rebind with same peerID using a fresh invite -> must NOT 409 peer_already_paired!
	invRec2 := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", map[string]any{"ttlSeconds": 120, "maxUses": 1})
	if invRec2.Code != http.StatusCreated {
		t.Fatalf("create invite2 = %d, want 201", invRec2.Code)
	}
	var invResp2 struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec2.Body.Bytes(), &invResp2)
	tokInvite2 := queryParamFromURI(t, invResp2.Invite.URI, "token")

	rebindJoinRec := doRemoteJSON(t, h, http.MethodPost, "/api/mesh/join", remote, "", map[string]any{
		"inviteId":   invResp2.Invite.ID,
		"token":      tokInvite2,
		"deviceName": "iPhone Rebound",
		"peerId":     peerID,
	})
	if rebindJoinRec.Code != http.StatusAccepted {
		t.Fatalf("rebind join = %d, want 202 (not 409): %s", rebindJoinRec.Code, rebindJoinRec.Body.String())
	}
	var pRebind struct {
		RequestID string `json:"requestId"`
		PollNonce string `json:"pollNonce"`
	}
	_ = json.Unmarshal(rebindJoinRec.Body.Bytes(), &pRebind)

	appRec2 := doJSON(t, hostH, http.MethodPost, "/api/mesh/join-requests/"+pRebind.RequestID+"/approve", nil)
	if appRec2.Code != http.StatusOK {
		t.Fatalf("rebind approve = %d, want 200: %s", appRec2.Code, appRec2.Body.String())
	}
	pollRebind := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/"+pRebind.RequestID, nil)
	pollRebind.Header.Set("X-Pebble-Join-Nonce", pRebind.PollNonce)
	pollRebindRec := httptest.NewRecorder()
	h.ServeHTTP(pollRebindRec, pollRebind)
	var pr2 struct {
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	_ = json.Unmarshal(pollRebindRec.Body.Bytes(), &pr2)
	tok2 := pr2.Bootstrap.SessionToken
	if tok2 == "" || tok2 == tok1 {
		t.Fatalf("expected rotated sessionToken on rebind, tok1=%q tok2=%q", tok1, tok2)
	}

	// Old token must now be revoked (401), new token must work (200)
	if rOld := doRemoteJSON(t, h, http.MethodGet, "/api/mesh/peers", remote, tok1, nil); rOld.Code != http.StatusUnauthorized {
		t.Fatalf("old token after rebind = %d, want 401", rOld.Code)
	}
	if rNew := doRemoteJSON(t, h, http.MethodGet, "/api/mesh/peers", remote, tok2, nil); rNew.Code != http.StatusOK {
		t.Fatalf("new token after rebind = %d, want 200", rNew.Code)
	}

	// 9. Expired invite -> 401
	invRec3 := doJSON(t, hostH, http.MethodPost, "/api/mesh/invites", map[string]any{"ttlSeconds": 60, "maxUses": 1})
	var invResp3 struct {
		Invite MeshInvite `json:"invite"`
	}
	_ = json.Unmarshal(invRec3.Body.Bytes(), &invResp3)
	tokInvite3 := queryParamFromURI(t, invResp3.Invite.URI, "token")
	srv.meshPairing.nowFn = func() time.Time { return now.Add(5 * time.Minute) }
	expBody, _ := json.Marshal(map[string]any{"inviteId": invResp3.Invite.ID, "token": tokInvite3, "deviceName": "Late"})
	expReq := httptest.NewRequest(http.MethodPost, "/api/mesh/join", bytes.NewReader(expBody))
	expReq.Header.Set("Content-Type", "application/json")
	expRec := httptest.NewRecorder()
	h.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusUnauthorized {
		t.Fatalf("expired invite join = %d, want 401: %s", expRec.Code, expRec.Body.String())
	}
}

func queryParamFromURI(t *testing.T, rawURI, key string) string {
	t.Helper()
	parsed, err := url.Parse(rawURI)
	if err != nil {
		t.Fatalf("parse uri %q: %v", rawURI, err)
	}
	return parsed.Query().Get(key)
}
