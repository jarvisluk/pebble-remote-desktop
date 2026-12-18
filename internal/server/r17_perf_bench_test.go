package server

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/vault"
)

func sampleR17InfoResponse() infoResponse {
	return infoResponse{
		Hostname: "mac-mini-m4",
		OS:       "darwin",
		Arch:     "arm64",
		NodeID:   "node-mac-mini-01",
		Permissions: PermissionsSummary{
			Platform:        "darwin",
			Required:        true,
			ScreenRecording: true,
			Accessibility:   true,
		},
		Displays: []DisplayInfo{
			{ID: "1", Name: "Studio Display", Width: 5120, Height: 2880, Primary: true},
			{ID: "2", Name: "LG UltraFine", Width: 3840, Height: 2160, Primary: false},
		},
		PebbleLinked: true,
	}
}

func sampleR17PermissionsResponse() desktopPermissionsResponse {
	return desktopPermissionsResponse{
		PermissionsResponse: &desktop.PermissionsResponse{
			Target:       "local",
			Platform:     "darwin",
			NeedsRestart: false,
			Translocated: false,
			BundlePath:   "/Applications/PebbleRemoteDesktop.app",
			Items: []desktop.PermissionItem{
				{
					ID:              "screen_recording",
					Name:            "Screen Recording",
					Description:     "Capture desktop frames for remote streaming",
					Status:          "granted",
					CanPrompt:       true,
					CanOpenSettings: true,
				},
				{
					ID:              "accessibility",
					Name:            "Accessibility",
					Description:     "Inject remote keyboard and mouse input",
					Status:          "granted",
					CanPrompt:       true,
					CanOpenSettings: true,
					NeedsRestart:    true,
				},
			},
		},
		Required: true,
	}
}

func sampleR17Peers() []MeshPeer {
	onlineTrue := true
	return []MeshPeer{
		{
			ID:               "peer-1",
			PeerID:           "node-macbook-pro",
			DeviceName:       "MacBook Pro",
			OS:               "darwin",
			Arch:             "arm64",
			JoinedAt:         "2026-12-18T00:00:00Z",
			LastSeenAt:       "2026-12-18T10:00:00Z",
			Online:           &onlineTrue,
			HostURL:          "http://192.168.1.20:4243",
			DesktopTarget:    "host:macbook-pro",
			Source:           "pebble_mesh",
			AllowPeerView:    true,
			AllowPeerControl: true,
		},
		{
			ID:         "peer-2",
			PeerID:     "iphone-16-pro",
			DeviceName: "iPhone 16 Pro",
			OS:         "ios",
			Arch:       "arm64",
			JoinedAt:   "2026-12-18T01:00:00Z",
			LastSeenAt: "2026-12-18T10:05:00Z",
			Online:     &onlineTrue,
		},
	}
}

func sampleR17Invites() []MeshInvite {
	return []MeshInvite{
		{
			ID:         "inv-001",
			URI:        "pebble://pair?token=abc&host=http%3A%2F%2F192.168.1.10%3A4243",
			HostURL:    "http://192.168.1.10:4243",
			PeerID:     "node-mac-mini-01",
			Hostname:   "mac-mini-m4",
			MeshID:     "mesh-prod-01",
			MeshSize:   3,
			CreatedAt:  "2026-12-18T09:00:00Z",
			ExpiresAt:  "2026-12-18T09:15:00Z",
			TTLSeconds: 900,
			MaxUses:    1,
			UsedCount:  0,
		},
	}
}

func sampleR17JoinRequests() []PendingJoinRequest {
	return []PendingJoinRequest{
		{
			ID:             "req-001",
			InviteID:       "inv-001",
			DeviceName:     "Pixel 9 Pro",
			OS:             "android",
			Arch:           "arm64",
			PeerID:         "peer-pixel-9",
			RemoteAddr:     "192.168.1.44",
			HostURL:        "http://192.168.1.10:4243",
			Direction:      "join",
			TargetMeshID:   "mesh-prod-01",
			TargetMeshName: "Studio Mesh",
			SASCode:        "482-915",
			Status:         "pending",
			CreatedAt:      "2026-12-18T09:01:00Z",
			ExpiresAt:      "2026-12-18T09:06:00Z",
		},
	}
}

func sampleR17VaultStatus() vault.VaultStatus {
	return vault.VaultStatus{
		Unlocked:               true,
		Suite:                  "x25519-mlkem768-aes256gcm",
		ActiveKeyID:            "key-2026-01",
		KeyCount:               2,
		KEMPublicFingerprint:   "sha256:abcdef0123456789",
		TotalItems:             42,
		SystemKeyCount:         5,
		SSHKeyCount:            7,
		WebsiteLoginCount:      24,
		PasskeyCount:           6,
		ExternalAgentEnabled:   true,
		ExternalAgentTokenPath: "/tmp/pebble-agent.tok",
		SSHAgentSockEnabled:    true,
		SSHAgentSockPath:       "/tmp/pebble-ssh.sock",
		RecentAudit: []vault.AuditEntry{
			{
				ID:        101,
				ItemID:    "vlt_01",
				ItemTitle: "GitHub",
				ActorKind: "desktop",
				ActorID:   "peer-1",
				Action:    "reveal",
				CreatedAt: "2026-12-18T09:00:00Z",
			},
		},
	}
}

func TestR17ZeroReflectionJSONEquivalence(t *testing.T) {
	t.Run("infoResponse", func(t *testing.T) {
		info := sampleR17InfoResponse()
		want, err := json.Marshal(info)
		if err != nil {
			t.Fatal(err)
		}
		got := appendInfoResponseJSON(nil, &info)
		if !bytes.Equal(got, want) {
			t.Fatalf("mismatch:\ngot:  %s\nwant: %s", got, want)
		}
	})

	t.Run("permissionsResponse", func(t *testing.T) {
		perms := sampleR17PermissionsResponse()
		want, err := json.Marshal(perms)
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, '\n')
		got := appendDesktopPermissionsResponseJSON(nil, perms)
		if !bytes.Equal(got, want) {
			t.Fatalf("mismatch:\ngot:  %s\nwant: %s", got, want)
		}
	})

	t.Run("meshInvitesList", func(t *testing.T) {
		invites := sampleR17Invites()
		peers := sampleR17Peers()
		var wantBuf bytes.Buffer
		enc := json.NewEncoder(&wantBuf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(meshInvitesListResponse{Invites: invites, Peers: peers}); err != nil {
			t.Fatal(err)
		}
		got := appendMeshInvitesListJSON(nil, invites, peers)
		if !bytes.Equal(got, wantBuf.Bytes()) {
			t.Fatalf("mismatch:\ngot:  %s\nwant: %s", got, wantBuf.Bytes())
		}
	})

	t.Run("meshJoinRequestsList", func(t *testing.T) {
		reqs := sampleR17JoinRequests()
		want, err := json.Marshal(meshJoinRequestsListResponse{Requests: reqs})
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, '\n')
		got := appendMeshJoinRequestsListJSON(nil, reqs)
		if !bytes.Equal(got, want) {
			t.Fatalf("mismatch:\ngot:  %s\nwant: %s", got, want)
		}
	})

	t.Run("vaultStatus", func(t *testing.T) {
		st := sampleR17VaultStatus()
		want, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, '\n')
		got := appendVaultStatusJSON(nil, &st)
		if !bytes.Equal(got, want) {
			t.Fatalf("mismatch:\ngot:  %s\nwant: %s", got, want)
		}
	})

	t.Run("bootstrapResponse", func(t *testing.T) {
		info := sampleR17InfoResponse()
		caps := HostCapabilities{HEVC: true, H264: true, Audio: true, Files: true, Curtain: true, Autofill: true, PebbleLinked: true}
		peers := sampleR17Peers()
		vs := sampleR17VaultStatus()
		settings := defaultHostSettings()
		want, err := json.Marshal(bootstrapResponsePayload{
			Info:         info,
			Capabilities: caps,
			Permissions:  info.Permissions,
			Peers:        peers,
			VaultStatus:  vs,
			Settings:     settings,
		})
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, '\n')

		vsRaw := appendVaultStatusJSON(nil, &vs)
		vsRaw = vsRaw[:len(vsRaw)-1]
		settingsRaw := appendHostSettingsJSON(nil, settings)
		settingsRaw = settingsRaw[:len(settingsRaw)-1]
		got := appendBootstrapResponseJSON(nil, &info, caps, info.Permissions, peers, vsRaw, settingsRaw)
		if !bytes.Equal(got, want) {
			t.Fatalf("mismatch:\ngot:  %s\nwant: %s", got, want)
		}
	})
}

func BenchmarkR17InfoResponseEncode_Before(b *testing.B) {
	info := sampleR17InfoResponse()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(info)
		if err != nil || len(raw) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR17InfoResponseEncode_After(b *testing.B) {
	info := sampleR17InfoResponse()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := appendInfoResponseJSON(make([]byte, 0, 512), &info)
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR17BootstrapResponseEncode_Before(b *testing.B) {
	info := sampleR17InfoResponse()
	caps := HostCapabilities{HEVC: true, H264: true, Audio: true, Files: true, Curtain: true, Autofill: true, PebbleLinked: true}
	peers := sampleR17Peers()
	vs := sampleR17VaultStatus()
	settings := defaultHostSettings()
	payload := bootstrapResponsePayload{
		Info:         info,
		Capabilities: caps,
		Permissions:  info.Permissions,
		Peers:        peers,
		VaultStatus:  vs,
		Settings:     settings,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(payload)
		if err != nil || len(raw) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR17BootstrapResponseEncode_After(b *testing.B) {
	info := sampleR17InfoResponse()
	caps := HostCapabilities{HEVC: true, H264: true, Audio: true, Files: true, Curtain: true, Autofill: true, PebbleLinked: true}
	peers := sampleR17Peers()
	vs := sampleR17VaultStatus()
	vsRaw := appendVaultStatusJSON(nil, &vs)
	vsRaw = vsRaw[:len(vsRaw)-1]
	settingsRaw := appendHostSettingsJSON(nil, defaultHostSettings())
	settingsRaw = settingsRaw[:len(settingsRaw)-1]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := appendBootstrapResponseJSON(make([]byte, 0, 2048), &info, caps, info.Permissions, peers, vsRaw, settingsRaw)
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR17PermissionsResponseEncode_Before(b *testing.B) {
	perms := sampleR17PermissionsResponse()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(perms)
		if err != nil || len(raw) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR17PermissionsResponseEncode_After(b *testing.B) {
	perms := sampleR17PermissionsResponse()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := appendDesktopPermissionsResponseJSON(make([]byte, 0, 512), perms)
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR17MeshInvitesListEncode_Before(b *testing.B) {
	resp := meshInvitesListResponse{Invites: sampleR17Invites(), Peers: sampleR17Peers()}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(resp)
		if err != nil || len(raw) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR17MeshInvitesListEncode_After(b *testing.B) {
	invites := sampleR17Invites()
	peers := sampleR17Peers()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := appendMeshInvitesListJSON(make([]byte, 0, 1024), invites, peers)
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR17VaultStatusEncode_Before(b *testing.B) {
	st := sampleR17VaultStatus()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(st)
		if err != nil || len(raw) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR17VaultStatusEncode_After(b *testing.B) {
	st := sampleR17VaultStatus()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := appendVaultStatusJSON(make([]byte, 0, 512), &st)
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}
