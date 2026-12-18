package server

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
)

func assertJSONEquivalent(t *testing.T, label string, gotBytes, wantBytes []byte) {
	t.Helper()
	var gotObj, wantObj any
	if err := json.Unmarshal(gotBytes, &gotObj); err != nil {
		t.Fatalf("%s: fast JSON invalid: %v\nraw=%s", label, err, string(gotBytes))
	}
	if err := json.Unmarshal(wantBytes, &wantObj); err != nil {
		t.Fatalf("%s: stdlib JSON invalid: %v", label, err)
	}
	if !reflect.DeepEqual(gotObj, wantObj) {
		t.Fatalf("%s: JSON mismatch\n got: %s\nwant: %s", label, string(gotBytes), string(wantBytes))
	}
}

func sampleR18AutofillFixture() (autofill.FocusContext, autofill.MatchResult) {
	focus := autofill.FocusContext{
		App:            "Google Chrome",
		BundleID:       "com.google.Chrome",
		PID:            4210,
		WindowID:       98765,
		WindowTitle:    "Sign in — GitHub",
		URL:            "https://github.com/login",
		FocusedRole:    "AXTextField",
		FocusedSubrole: "AXSecureTextField",
		FocusedLabel:   "Password",
		IsSecureField:  true,
		TargetNodeID:   "host-mac-mini",
		ProbedAt:       time.Date(2026, 12, 18, 12, 34, 56, 789000000, time.UTC),
	}
	match := autofill.MatchResult{
		Candidates: []autofill.FillCandidate{
			{
				Item: autofill.CredentialDescriptor{
					ID:           "cred-1",
					Kind:         "login",
					Subkind:      "website",
					Title:        "GitHub Work",
					Subtitle:     "jarvis@example.com",
					URL:          "https://github.com",
					Hosts:        []string{"github.com", "gist.github.com"},
					Username:     "jarvis@example.com",
					TargetNodeID: "host-mac-mini",
					HasTOTP:      true,
					Tags:         []string{"dev", "work"},
					AutoApprove:  false,
					UsageCount:   14,
					LastUsedAt:   "2026-12-17T08:00:00Z",
				},
				Score:           98,
				Reason:          "exact host match",
				RecommendedMode: autofill.FillMode("username_and_password"),
			},
			{
				Item: autofill.CredentialDescriptor{
					ID:       "cred-2",
					Kind:     "login",
					Title:    "GitHub Personal",
					Hosts:    []string{"github.com"},
					Username: "personal@example.com",
					HasTOTP:  false,
				},
				Score:           82,
				Reason:          "domain match",
				RecommendedMode: autofill.FillModePasswordOnly,
			},
		},
		Ambiguous:       false,
		IsOSAuthContext: false,
		NormalizedHost:  "github.com",
	}
	return focus, match
}

func sampleR18MeshFixture() (MeshInvite, MeshBootstrap) {
	inv := MeshInvite{
		ID:         "inv_abc123",
		HostURL:    "http://192.168.1.50:7890",
		URI:        "pebble://pair?host=http%3A%2F%2F192.168.1.50%3A7890&token=tok_secret_xyz",
		PeerID:     "peer-mac-mini",
		Hostname:   "Mac Mini",
		MeshID:     "mesh-primary-01",
		MeshSize:   2,
		CreatedAt:  "2026-12-18T11:00:00Z",
		ExpiresAt:  "2026-12-18T11:10:00Z",
		TTLSeconds: 600,
		MaxUses:    1,
		UsedCount:  0,
	}
	bs := MeshBootstrap{
		MeshID:        "mesh-primary-01",
		InviterPeerID: "peer-mac-mini",
		InviterName:   "Mac Mini",
		HostURL:       "http://192.168.1.50:7890",
		SessionToken:  "sess_tok_1234567890",
		Role:          "peer",
		Direction:     "pull",
		Peers: []MeshPeer{
			{
				ID:               "peer-mac-mini",
				PeerID:           "peer-mac-mini",
				DeviceName:       "Mac Mini",
				OS:               "darwin",
				Arch:             "arm64",
				JoinedAt:         "2026-12-01T00:00:00Z",
				LastSeenAt:       "2026-12-18T11:00:00Z",
				Online:           &meshPeerBoolTrue,
				HostURL:          "http://192.168.1.50:7890",
				AllowPeerView:    true,
				AllowPeerControl: true,
			},
		},
	}
	return inv, bs
}

func TestR18FastJSONEncodersParity(t *testing.T) {
	focus, match := sampleR18AutofillFixture()

	probeFast := appendAutofillProbeResponseJSON(nil, &focus, focus.IsSecureField, focus.FocusHash())
	probeStd, err := json.Marshal(autofillProbeResponse{
		Focus:         focus,
		IsSecureField: focus.IsSecureField,
		FocusHash:     focus.FocusHash(),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEquivalent(t, "autofillProbeResponse", probeFast, probeStd)

	matchFast := appendAutofillMatchResponseJSON(nil, &focus, focus.IsSecureField, &match)
	matchStd, err := json.Marshal(autofillMatchResponse{
		Focus:         focus,
		IsSecureField: focus.IsSecureField,
		Match:         match,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEquivalent(t, "autofillMatchResponse", matchFast, matchStd)

	inv, bs := sampleR18MeshFixture()

	invFast := appendMeshInviteCreatedJSON(nil, &inv)
	invStd, err := json.Marshal(map[string]any{"invite": inv})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEquivalent(t, "meshInviteCreated", invFast, invStd)

	approvedFast := appendMeshJoinApprovedJSON(nil, "req_123", &bs)
	approvedStd, err := json.Marshal(joinRequestApprovedPollResponse{
		Status:    "approved",
		RequestID: "req_123",
		Bootstrap: &bs,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEquivalent(t, "meshJoinApprovedPoll", approvedFast, approvedStd)

	approvedNoReqFast := appendMeshJoinApprovedJSON(nil, "", &bs)
	approvedNoReqStd, err := json.Marshal(map[string]any{"status": "approved", "bootstrap": bs})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEquivalent(t, "meshJoinApprovedDirect", approvedNoReqFast, approvedNoReqStd)

	pendingFast := appendMeshJoinPendingJSON(nil, "req_123", "482-910", "nonce_xyz", "Mac Mini", "2026-12-18T11:10:00Z")
	pendingStd, err := json.Marshal(map[string]any{
		"status":      "pending",
		"requestId":   "req_123",
		"sasCode":     "482-910",
		"pollNonce":   "nonce_xyz",
		"inviterName": "Mac Mini",
		"expiresAt":   "2026-12-18T11:10:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEquivalent(t, "meshJoinPending", pendingFast, pendingStd)

	evFast := appendPeersUpdatedInviteEventJSON(nil, "invite_created", "inv_abc123")
	evStd, err := json.Marshal(map[string]any{"reason": "invite_created", "inviteId": "inv_abc123"})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEquivalent(t, "peersUpdatedEvent", evFast, evStd)
}

func BenchmarkR18AutofillProbeJSON_LegacyMarshal(b *testing.B) {
	focus, _ := sampleR18AutofillFixture()
	hash := focus.FocusHash()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := json.Marshal(autofillProbeResponse{
			Focus:         focus,
			IsSecureField: true,
			FocusHash:     hash,
		})
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR18AutofillProbeJSON_Fast(b *testing.B) {
	focus, _ := sampleR18AutofillFixture()
	hash := focus.FocusHash()
	buf := make([]byte, 0, 1024)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := appendAutofillProbeResponseJSON(buf[:0], &focus, true, hash)
		if len(out) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR18AutofillMatchJSON_LegacyMarshal(b *testing.B) {
	focus, match := sampleR18AutofillFixture()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := json.Marshal(autofillMatchResponse{
			Focus:         focus,
			IsSecureField: true,
			Match:         match,
		})
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR18AutofillMatchJSON_Fast(b *testing.B) {
	focus, match := sampleR18AutofillFixture()
	buf := make([]byte, 0, 2048)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := appendAutofillMatchResponseJSON(buf[:0], &focus, true, &match)
		if len(out) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR18MeshInviteCreatedJSON_LegacyMapMarshal(b *testing.B) {
	inv, _ := sampleR18MeshFixture()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := json.Marshal(map[string]any{"invite": inv})
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR18MeshInviteCreatedJSON_Fast(b *testing.B) {
	inv, _ := sampleR18MeshFixture()
	var stackBuf [512]byte
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := appendMeshInviteCreatedJSON(stackBuf[:0], &inv)
		if len(out) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR18MeshJoinApprovedJSON_LegacyMarshal(b *testing.B) {
	_, bs := sampleR18MeshFixture()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := json.Marshal(joinRequestApprovedPollResponse{
			Status:    "approved",
			RequestID: "req_123",
			Bootstrap: &bs,
		})
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR18MeshJoinApprovedJSON_Fast(b *testing.B) {
	_, bs := sampleR18MeshFixture()
	buf := make([]byte, 0, 1024)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := appendMeshJoinApprovedJSON(buf[:0], "req_123", &bs)
		if len(out) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR18MeshJoinPendingJSON_LegacyMapMarshal(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := json.Marshal(map[string]any{
			"status":      "pending",
			"requestId":   "req_123",
			"sasCode":     "482-910",
			"pollNonce":   "nonce_xyz",
			"inviterName": "Mac Mini",
			"expiresAt":   "2026-12-18T11:10:00Z",
		})
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR18MeshJoinPendingJSON_Fast(b *testing.B) {
	var stackBuf [448]byte
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := appendMeshJoinPendingJSON(stackBuf[:0], "req_123", "482-910", "nonce_xyz", "Mac Mini", "2026-12-18T11:10:00Z")
		if len(out) == 0 {
			b.Fatal("empty")
		}
	}
}
