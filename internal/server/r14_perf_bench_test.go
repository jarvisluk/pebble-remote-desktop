package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func sampleR14MeshPeers(n int) []MeshPeer {
	peers := make([]MeshPeer, n)
	for i := 0; i < n; i++ {
		online := i%2 == 0
		peers[i] = MeshPeer{
			ID:               "peer-host-" + string(rune('a'+(i%26))),
			PeerID:           "12D3KooWPeer" + string(rune('A'+(i%26))),
			DeviceName:       "Mac Studio " + string(rune('A'+(i%26))),
			OS:               "darwin",
			Arch:             "arm64",
			JoinedAt:         "2026-12-18T00:00:00Z",
			LastSeenAt:       "2026-12-18T12:00:00Z",
			Online:           &online,
			IsSelf:           i == 0,
			HostURL:          "http://192.168.1.10:7890",
			DesktopTarget:    "host:peer-host",
			Source:           "pebble-mesh",
			AllowPeerView:    true,
			AllowPeerControl: true,
			SessionTokenHash: "should-never-appear-in-http-response",
		}
	}
	return peers
}

func TestR14AppendPeersResponseJSONParity(t *testing.T) {
	peers := sampleR14MeshPeers(8)
	got := appendPeersResponseJSON(make([]byte, 0, 16+len(peers)*320), peers)

	// HTTP response must never include sessionTokenHash
	if bytes.Contains(got, []byte("sessionTokenHash")) {
		t.Fatalf("appendPeersResponseJSON leaked sessionTokenHash: %s", string(got))
	}

	sanitized := make([]MeshPeer, len(peers))
	copy(sanitized, peers)
	for i := range sanitized {
		sanitized[i].SessionTokenHash = ""
	}
	want, err := json.Marshal(struct {
		Peers []MeshPeer `json:"peers"`
	}{Peers: sanitized})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	want = append(want, '\n')
	if !bytes.Equal(got, want) {
		t.Fatalf("appendPeersResponseJSON mismatch:\ngot:  %s\nwant: %s", string(got), string(want))
	}
}

func TestR14AppendHostSettingsJSONParity(t *testing.T) {
	settings := HostSettings{
		DefaultPreset:            "ultra",
		DefaultFPS:               60,
		AudioEnabled:             true,
		CurtainEnabled:           true,
		AllowPeerView:            false,
		AllowPeerControl:         true,
		RequireBiometricAutofill: true,
		ClipboardClearSeconds:    120,
	}
	got := encodeSettingsJSON(settings)
	want, err := json.Marshal(settings)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	want = append(want, '\n')
	if !bytes.Equal(got, want) {
		t.Fatalf("encodeSettingsJSON mismatch:\ngot:  %s\nwant: %s", string(got), string(want))
	}
}

func TestR14AppendJoinPollResponseJSONParity(t *testing.T) {
	var buf [256]byte
	gotPending := appendJoinPollResponseJSON(buf[:0], "pending", "req-42", "123-456", "2026-12-18T12:05:00Z")
	var decoded map[string]any
	if err := json.Unmarshal(gotPending, &decoded); err != nil {
		t.Fatalf("unmarshal pending: %v", err)
	}
	if decoded["status"] != "pending" || decoded["requestId"] != "req-42" ||
		decoded["sasCode"] != "123-456" || decoded["expiresAt"] != "2026-12-18T12:05:00Z" {
		t.Fatalf("unexpected pending decoded payload: %#v", decoded)
	}

	gotRejected := appendJoinPollResponseJSON(buf[:0], "rejected", "req-43", "", "")
	decoded = nil
	if err := json.Unmarshal(gotRejected, &decoded); err != nil {
		t.Fatalf("unmarshal rejected: %v", err)
	}
	if decoded["status"] != "rejected" || decoded["requestId"] != "req-43" || len(decoded) != 2 {
		t.Fatalf("unexpected rejected decoded payload: %#v", decoded)
	}
}

func TestR14SettingsPatchBroadcastsPreEncodedJSON(t *testing.T) {
	srv := New(Config{Hostname: "r14-host", NodeID: "r14-node"})
	defer srv.Close()

	ch, unsub := srv.events.subscribe()
	defer unsub()

	req := httptest.NewRequest(http.MethodPatch, "/api/settings", bytes.NewBufferString(`{"defaultFps":30,"curtainEnabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.handleSettingsPatch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	select {
	case ev := <-ch:
		if ev.Event != "settings_changed" {
			t.Fatalf("unexpected event %q", ev.Event)
		}
		var got HostSettings
		if err := json.Unmarshal(ev.Data, &got); err != nil {
			t.Fatalf("invalid SSE JSON %q: %v", string(ev.Data), err)
		}
		if got.DefaultFPS != 30 || !got.CurtainEnabled {
			t.Fatalf("unexpected settings in SSE event: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for settings_changed SSE event")
	}
}

func BenchmarkR14_PeersResponseJSON_Legacy(b *testing.B) {
	peers := sampleR14MeshPeers(24)
	for i := range peers {
		peers[i].SessionTokenHash = ""
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(struct {
			Peers []MeshPeer `json:"peers"`
		}{Peers: peers})
		if err != nil {
			b.Fatal(err)
		}
		raw = append(raw, '\n')
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR14_PeersResponseJSON_Fast(b *testing.B) {
	peers := sampleR14MeshPeers(24)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := appendPeersResponseJSON(make([]byte, 0, 16+len(peers)*320), peers)
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR14_HostSettingsJSON_Legacy(b *testing.B) {
	s := defaultHostSettings()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(s)
		if err != nil {
			b.Fatal(err)
		}
		raw = append(raw, '\n')
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR14_HostSettingsJSON_Fast(b *testing.B) {
	s := defaultHostSettings()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := encodeSettingsJSON(s)
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR14_JoinRequestPoll_Legacy(b *testing.B) {
	srv := New(Config{Hostname: "r14-host", NodeID: "r14-node"})
	defer srv.Close()

	now := srv.meshPairing.now()
	srv.meshPairing.pendingJoins["req-1"] = &PendingJoinRequest{
		ID:            "req-1",
		Status:        "pending",
		SASCode:       "482-915",
		ExpiresAt:     now.Add(2 * time.Minute).Format(time.RFC3339),
		expiresAtTime: now.Add(2 * time.Minute),
		pollNonce:     "nonce-secret-123456",
	}

	req := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/req-1?wait=0", nil)
	req.SetPathValue("id", "req-1")
	req.Header.Set(joinPollNonceHeader, "nonce-secret-123456")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		_ = req.URL.Query().Get("wait")
		srv.meshPairing.mu.Lock()
		srv.meshPairing.prunePendingJoinsLocked(now)
		p := srv.meshPairing.pendingJoins["req-1"]
		status, sas, exp := p.Status, p.SASCode, p.ExpiresAt
		srv.meshPairing.mu.Unlock()
		writeJSON(rec, http.StatusOK, map[string]any{
			"status":    status,
			"requestId": "req-1",
			"sasCode":   sas,
			"expiresAt": exp,
		})
	}
}

func BenchmarkR14_JoinRequestPoll_Fast(b *testing.B) {
	srv := New(Config{Hostname: "r14-host", NodeID: "r14-node"})
	defer srv.Close()

	now := srv.meshPairing.now()
	srv.meshPairing.pendingJoins["req-1"] = &PendingJoinRequest{
		ID:            "req-1",
		Status:        "pending",
		SASCode:       "482-915",
		ExpiresAt:     now.Add(2 * time.Minute).Format(time.RFC3339),
		expiresAtTime: now.Add(2 * time.Minute),
		pollNonce:     "nonce-secret-123456",
	}

	req := httptest.NewRequest(http.MethodGet, "/api/mesh/join-requests/req-1?wait=0", nil)
	req.SetPathValue("id", "req-1")
	req.Header.Set(joinPollNonceHeader, "nonce-secret-123456")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.handleMeshJoinRequestPoll(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkR14_SettingsBroadcast_Legacy(b *testing.B) {
	broker := newEventBroker()
	ch, unsub := broker.subscribe()
	defer unsub()
	s := defaultHostSettings()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		broker.publish("settings_changed", s)
		select {
		case <-ch:
		default:
		}
	}
}

func BenchmarkR14_SettingsBroadcast_Fast(b *testing.B) {
	broker := newEventBroker()
	ch, unsub := broker.subscribe()
	defer unsub()
	raw := encodeSettingsJSON(defaultHostSettings())
	eventJSON := raw[:len(raw)-1]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		broker.publishRawInternal("settings_changed", eventJSON, false)
		select {
		case <-ch:
		default:
		}
	}
}
