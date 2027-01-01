package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func legacyEnvelopeDigestHex(env MeshSettingsEnvelope) string {
	b, _ := json.Marshal(struct {
		Settings      SharedRemoteDesktopSettings `json:"settings"`
		VaultSecurity VaultSecuritySyncPayload    `json:"vaultSecurity"`
	}{
		Settings: env.Settings,
		VaultSecurity: VaultSecuritySyncPayload{
			VaultAutoLockSeconds:     env.VaultSecurity.VaultAutoLockSeconds,
			VaultLockOnSleep:         env.VaultSecurity.VaultLockOnSleep,
			ClipboardClearSeconds:    env.VaultSecurity.ClipboardClearSeconds,
			RequireBiometricAutofill: env.VaultSecurity.RequireBiometricAutofill,
		},
	})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func TestPerf20270101dEnvelopeDigestParity(t *testing.T) {
	boolTrue := true
	boolFalse := false
	cases := []struct {
		name string
		env  MeshSettingsEnvelope
	}{
		{
			name: "default_with_ptrs_true",
			env: MeshSettingsEnvelope{
				Version:   1,
				UpdatedAt: "2027-01-01T00:00:00.000000000Z",
				UpdatedBy: "node-a",
				Settings: SharedRemoteDesktopSettings{
					DefaultPreset:    "balanced",
					DefaultFPS:       60,
					AudioEnabled:     true,
					CurtainEnabled:   false,
					AllowPeerView:    true,
					AllowPeerControl: false,
				},
				VaultSecurity: VaultSecuritySyncPayload{
					VaultAutoLockSeconds:     300,
					VaultLockOnSleep:         &boolTrue,
					ClipboardClearSeconds:    30,
					RequireBiometricAutofill: &boolTrue,
					UpdatedAt:                "2027-01-01T00:00:00.000000000Z",
					UpdatedBy:                "node-a",
				},
			},
		},
		{
			name: "ptrs_false_must_not_omit",
			env: MeshSettingsEnvelope{
				Settings: SharedRemoteDesktopSettings{
					DefaultPreset:    "sharp",
					DefaultFPS:       30,
					AudioEnabled:     false,
					CurtainEnabled:   true,
					AllowPeerView:    false,
					AllowPeerControl: true,
				},
				VaultSecurity: VaultSecuritySyncPayload{
					VaultAutoLockSeconds:     0,
					VaultLockOnSleep:         &boolFalse,
					ClipboardClearSeconds:    0,
					RequireBiometricAutofill: &boolFalse,
				},
			},
		},
		{
			name: "ptrs_nil_must_omit",
			env: MeshSettingsEnvelope{
				Settings: SharedRemoteDesktopSettings{
					DefaultPreset: "",
					DefaultFPS:    -1,
				},
				VaultSecurity: VaultSecuritySyncPayload{
					VaultAutoLockSeconds:     -60,
					VaultLockOnSleep:         nil,
					ClipboardClearSeconds:    999999,
					RequireBiometricAutofill: nil,
				},
			},
		},
		{
			name: "mixed_ptr_and_html_escape",
			env: MeshSettingsEnvelope{
				Settings: SharedRemoteDesktopSettings{
					DefaultPreset: "a<b>c&d\"e\\f\n\t\x01é",
					DefaultFPS:    120,
				},
				VaultSecurity: VaultSecuritySyncPayload{
					VaultAutoLockSeconds:     60,
					VaultLockOnSleep:         &boolFalse,
					ClipboardClearSeconds:    15,
					RequireBiometricAutofill: nil,
				},
			},
		},
		{
			name: "mixed_ptr_reverse",
			env: MeshSettingsEnvelope{
				Settings: SharedRemoteDesktopSettings{
					DefaultPreset: "smooth",
					DefaultFPS:    45,
				},
				VaultSecurity: VaultSecuritySyncPayload{
					VaultAutoLockSeconds:     120,
					VaultLockOnSleep:         nil,
					ClipboardClearSeconds:    10,
					RequireBiometricAutofill: &boolTrue,
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := legacyEnvelopeDigestHex(tc.env)
			got := envelopeDigestHex(tc.env)
			if got != want {
				t.Fatalf("envelopeDigestHex mismatch: got %q, want %q", got, want)
			}
		})
	}
}

func TestPerf20270101dEventBrokerReplayWhenZeroSubscribers(t *testing.T) {
	b := newEventBroker()
	sub0 := b.broker.Subscribe("")
	sub0.Close()

	// Publish first event with zero subscribers so we have a valid epoch:seq anchor.
	n1 := b.publishInternal("vault_changed", map[string]string{"action": "created", "id": "1"}, false)
	if n1 != 0 {
		t.Fatalf("expected 0 subscribers, got %d", n1)
	}
	anchorID := b.broker.LatestID()
	if anchorID == "" {
		t.Fatal("expected non-empty anchorID after publish with 0 subscribers")
	}

	// Publish second event while still having zero subscribers.
	n2 := b.publishInternal("settings_changed", map[string]any{"preset": "balanced", "fps": 60}, false)
	if n2 != 0 {
		t.Fatalf("expected 0 subscribers, got %d", n2)
	}

	// Reconnect using anchorID and verify the missed event is replayed.
	sub := b.broker.Subscribe(anchorID)
	defer sub.Close()
	if sub.NeedsInitialResync() {
		t.Fatal("unexpected NeedsInitialResync on valid anchorID")
	}
	replay := sub.Replay()
	if len(replay) != 1 {
		t.Fatalf("expected 1 replayed frame, got %d", len(replay))
	}
	if replay[0].Event != "settings_changed" {
		t.Fatalf("expected settings_changed event, got %q", replay[0].Event)
	}
	if string(replay[0].Data) != `{"fps":60,"preset":"balanced"}` {
		t.Fatalf("unexpected replay payload: %s", replay[0].Data)
	}
}

func BenchmarkPerf20270101dEnvelopeDigest(b *testing.B) {
	lockOnSleep := true
	requireBio := false
	env := MeshSettingsEnvelope{
		Version:   1,
		UpdatedAt: "2027-01-01T00:00:00.000000000Z",
		UpdatedBy: "node-a",
		Settings: SharedRemoteDesktopSettings{
			DefaultPreset:    "balanced",
			DefaultFPS:       60,
			AudioEnabled:     true,
			CurtainEnabled:   false,
			AllowPeerView:    true,
			AllowPeerControl: true,
		},
		VaultSecurity: VaultSecuritySyncPayload{
			VaultAutoLockSeconds:     300,
			VaultLockOnSleep:         &lockOnSleep,
			ClipboardClearSeconds:    30,
			RequireBiometricAutofill: &requireBio,
			UpdatedAt:                "2027-01-01T00:00:00.000000000Z",
			UpdatedBy:                "node-a",
		},
	}

	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = envelopeDigestHex(env)
	}
	if sink == "" {
		b.Fatal("empty digest")
	}
}

func BenchmarkPerf20270101dEventBrokerPublishZeroSubs(b *testing.B) {
	br := newEventBroker()
	payload := struct {
		Action string `json:"action"`
		ID     string `json:"id"`
	}{Action: "updated", ID: "vault-item-123"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		br.publishInternal("vault_changed", payload, false)
	}
}

func BenchmarkPerf20270101dEventBrokerPublishOneSub(b *testing.B) {
	br := newEventBroker()
	ch, unsub := br.subscribe()
	defer unsub()
	payload := struct {
		Action string `json:"action"`
		ID     string `json:"id"`
	}{Action: "updated", ID: "vault-item-123"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		br.publishInternal("vault_changed", payload, false)
		<-ch
	}
}

func BenchmarkPerf20270101dEventBrokerPublishNil(b *testing.B) {
	br := newEventBroker()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		br.publishInternal("heartbeat", nil, false)
	}
}
