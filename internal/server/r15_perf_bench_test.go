package server

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/vault"
)

func TestR15ParseDesktopInputRequestFastParity(t *testing.T) {
	cases := []string{
		`{"kind":"mouse_move","nx":0.51234,"ny":0.25678}`,
		`{"kind":"mouse_down","x":640,"y":360,"button":"left","clickCount":1}`,
		`{"kind":"mouse_wheel","nx":0.5,"ny":0.5,"deltaX":0,"deltaY":-120,"scrollUnit":"pixel"}`,
		`{"kind":"mouse_wheel","nx":0.5,"ny":0.5,"dx":3,"dy":0,"scrollUnit":"line"}`,
		`{"kind":"scroll","nx":0.5,"ny":0.5,"dx":-4,"dy":12,"scrollUnit":"pixel","phase":"changed","momentumPhase":"began"}`,
		`{"kind":"scroll","nx":0.5,"ny":0.5,"dx":0,"dy":0,"scrollUnit":"pixel","phase":"ended","momentumPhase":"none"}`,
		`{"kind":"gesture","gesture":"pinch","nx":0.42,"ny":0.58,"scale":1.08,"phase":"began"}`,
		`{"kind":"gesture","gesture":"pinch","nx":0.42,"ny":0.58,"scale":0.95,"phase":"ended"}`,
		`{"kind":"key_down","key":"a","code":"KeyA","shift":true,"ctrl":false,"alt":false,"meta":true}`,
		`{"kind":"text","text":"hello pebble","target":"local"}`,
		`{"kind":"click","x":100.5,"y":200.25,"buttons":1,"buttonsSet":true,"relative":false,"windowId":"w1","app":"Safari"}`,
	}

	for _, raw := range cases {
		var want struct {
			desktop.UnifiedInput
			Target string `json:"target"`
		}
		if err := json.Unmarshal([]byte(raw), &want); err != nil {
			t.Fatalf("json.Unmarshal(%s) failed: %v", raw, err)
		}
		var got desktop.UnifiedInput
		var gotTarget string
		var coords [4]float64
		if !parseDesktopInputRequestFast([]byte(raw), &got, &gotTarget, &coords) {
			t.Fatalf("parseDesktopInputRequestFast(%s) unexpectedly returned false", raw)
		}
		if !reflect.DeepEqual(got, want.UnifiedInput) {
			t.Fatalf("UnifiedInput mismatch for %s:\ngot:  %+v\nwant: %+v", raw, got, want.UnifiedInput)
		}
		if gotTarget != want.Target {
			t.Fatalf("Target mismatch for %s: got %q want %q", raw, gotTarget, want.Target)
		}
	}

	fallbacks := []string{
		`{"kind":"text","text":"escaped \"quote\""}`,
		`{"kind":"key","key":"c","modifiers":["meta"]}`,
		`{"kind":"mouse_move","nx":null}`,
		`{"kind":"mouse_move"} trailing`,
		`not json`,
	}
	for _, raw := range fallbacks {
		var got desktop.UnifiedInput
		var gotTarget string
		var coords [4]float64
		if parseDesktopInputRequestFast([]byte(raw), &got, &gotTarget, &coords) {
			t.Fatalf("expected fallback (false) for %s", raw)
		}
	}
}

func TestR15AppendDiagnosticsResponseJSONParity(t *testing.T) {
	resp := DiagnosticsResponse{
		App:                   AppName,
		Version:               "1.1.17",
		Hostname:              "mac-mini.local",
		OS:                    "darwin",
		Arch:                  "arm64",
		UptimeSeconds:         86401,
		PebbleLinked:          true,
		PebbleDaemonReachable: true,
		PairedPeerCount:       5,
		ActiveInviteCount:     2,
		VaultItemCount:        42,
		AuditEventCount:       128,
	}
	want, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	want = append(want, '\n')
	got := appendDiagnosticsResponseJSON(nil, &resp)
	if !bytes.Equal(got, want) {
		t.Fatalf("diagnostics JSON mismatch:\ngot:  %s\nwant: %s", got, want)
	}
}

func TestR15AppendVaultItemsListJSONParity(t *testing.T) {
	items := []vault.ItemSummary{
		{
			ID:           "item-1",
			Kind:         "login",
			Subkind:      "website",
			Title:        "GitHub \"Main\"",
			Username:     "jarvis",
			URL:          "https://github.com/login",
			Hosts:        []string{"github.com", "api.github.com"},
			TargetNodeID: "node-1",
			HasTOTP:      true,
			HasNote:      true,
			Tags:         []string{"dev", "work"},
			UpdatedAt:    "2026-12-18T16:00:00Z",
		},
		{
			ID:           "item-2",
			Kind:         "ssh_key",
			Title:        "Prod Server",
			SSHHost:      "10.0.0.5",
			SSHPort:      2222,
			EnvKeys:      []string{"API_KEY", "SECRET"},
			TargetNodeID: "node-2",
			UpdatedAt:    "2026-12-18T15:00:00Z",
		},
	}

	dtos := make([]VaultItemDTO, len(items))
	for i, it := range items {
		dtos[i] = toVaultItemDTO(it)
	}
	want, err := json.Marshal(vaultItemsListResponse{Items: dtos})
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	want = append(want, '\n')
	got := appendVaultItemsListJSON(nil, items)
	if !bytes.Equal(got, want) {
		t.Fatalf("vault items JSON mismatch:\ngot:  %s\nwant: %s", got, want)
	}
}

func BenchmarkR15DesktopInputParse_Before_JSONUnmarshal(b *testing.B) {
	payload := []byte(`{"kind":"mouse_move","nx":0.51234,"ny":0.25678,"target":"local"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var req struct {
			desktop.UnifiedInput
			Target string `json:"target"`
		}
		if err := json.Unmarshal(payload, &req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkR15DesktopInputParse_After_Fast(b *testing.B) {
	payload := []byte(`{"kind":"mouse_move","nx":0.51234,"ny":0.25678,"target":"local"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var ev desktop.UnifiedInput
		var target string
		var coords [4]float64
		if !parseDesktopInputRequestFast(payload, &ev, &target, &coords) {
			b.Fatal("expected fast path")
		}
	}
}

func BenchmarkR15DiagnosticsJSON_Before_Marshal(b *testing.B) {
	resp := DiagnosticsResponse{
		App:                   AppName,
		Version:               "1.1.17",
		Hostname:              "mac-mini.local",
		OS:                    "darwin",
		Arch:                  "arm64",
		UptimeSeconds:         86401,
		PebbleLinked:          true,
		PebbleDaemonReachable: true,
		PairedPeerCount:       5,
		ActiveInviteCount:     2,
		VaultItemCount:        42,
		AuditEventCount:       128,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(resp)
		if err != nil {
			b.Fatal(err)
		}
		raw = append(raw, '\n')
		_ = raw
	}
}

func BenchmarkR15DiagnosticsJSON_After_ZeroReflection(b *testing.B) {
	resp := DiagnosticsResponse{
		App:                   AppName,
		Version:               "1.1.17",
		Hostname:              "mac-mini.local",
		OS:                    "darwin",
		Arch:                  "arm64",
		UptimeSeconds:         86401,
		PebbleLinked:          true,
		PebbleDaemonReachable: true,
		PairedPeerCount:       5,
		ActiveInviteCount:     2,
		VaultItemCount:        42,
		AuditEventCount:       128,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var stackBuf [384]byte
		out := appendDiagnosticsResponseJSON(stackBuf[:0], &resp)
		_ = out
	}
}

func makeBenchmarkVaultItems(n int) []vault.ItemSummary {
	items := make([]vault.ItemSummary, n)
	for i := range items {
		items[i] = vault.ItemSummary{
			ID:           "item-id-12345678",
			Kind:         "login",
			Subkind:      "website",
			Title:        "Example Service Login",
			Username:     "user@example.com",
			URL:          "https://app.example.com/login",
			Hosts:        []string{"app.example.com"},
			TargetNodeID: "node-mac-mini",
			HasTOTP:      i%2 == 0,
			Tags:         []string{"work"},
			UpdatedAt:    "2026-12-18T16:00:00Z",
		}
	}
	return items
}

func BenchmarkR15VaultItemsListJSON_Before_Marshal(b *testing.B) {
	items := makeBenchmarkVaultItems(50)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := make([]VaultItemDTO, len(items))
		for j, it := range items {
			out[j] = toVaultItemDTO(it)
		}
		raw, err := json.Marshal(vaultItemsListResponse{Items: out})
		if err != nil {
			b.Fatal(err)
		}
		raw = append(raw, '\n')
		_ = raw
	}
}

func BenchmarkR15VaultItemsListJSON_After_ZeroReflection(b *testing.B) {
	items := makeBenchmarkVaultItems(50)
	buf := make([]byte, 0, 16+len(items)*384)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := appendVaultItemsListJSON(buf[:0], items)
		_ = raw
	}
}
