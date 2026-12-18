package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/mesh/upgrade"
	"github.com/jarvisluk/pebble-kit/paths"
)

func TestR16ServerPerfParity(t *testing.T) {
	// 1. writeCodeError fast path vs json.Encoder (simple ASCII and special-char fallback).
	for _, tc := range []struct {
		code string
		msg  string
	}{
		{"untrusted_peer_card", "peer card is not trusted"},
		{"invalid_json", `bad "quote" & <tag>`},
	} {
		recFast := httptest.NewRecorder()
		writeCodeError(recFast, http.StatusForbidden, tc.code, tc.msg)
		recRef := httptest.NewRecorder()
		writeJSON(recRef, http.StatusForbidden, codeErrorResponse{Error: tc.msg, Code: tc.code})
		if recFast.Body.String() != recRef.Body.String() {
			t.Fatalf("writeCodeError mismatch for %q: got=%q want=%q", tc.code, recFast.Body.String(), recRef.Body.String())
		}
	}

	// 2. appendDisplaysJSON parity with json.Marshal.
	displays := []DisplayInfo{
		{ID: "main", Name: "Studio Display", Width: 5120, Height: 2880, Primary: true},
		{ID: "ext-1", Name: `HDMI "Side" <2>`, Width: 2560, Height: 1440, Primary: false},
	}
	fastDisp := appendDisplaysJSON(nil, displays)
	refDisp, err := json.Marshal(displaysListResponse{Displays: displays})
	if err != nil {
		t.Fatal(err)
	}
	refDisp = append(refDisp, '\n')
	if !bytes.Equal(fastDisp, refDisp) {
		t.Fatalf("appendDisplaysJSON mismatch:\n got=%s\nwant=%s", fastDisp, refDisp)
	}

	// 3. appendMeshPeerCardResponseJSON parity with json.Marshal.
	fastCard := appendMeshPeerCardResponseJSON(nil, true, "abc123", 7, "https://192.168.1.10:7890")
	var gotMap map[string]any
	if err := json.Unmarshal(fastCard, &gotMap); err != nil {
		t.Fatalf("unmarshal fastCard: %v", err)
	}
	if gotMap["ok"] != true || gotMap["updated"] != true || gotMap["peerId"] != "abc123" ||
		gotMap["cardSeq"] != float64(7) || gotMap["canonicalUrl"] != "https://192.168.1.10:7890" {
		t.Fatalf("unexpected fastCard decoded map: %+v", gotMap)
	}

	// 4. corePermissionsGrantedCount parity.
	perms := &desktop.PermissionsResponse{
		Items: []desktop.PermissionItem{
			{ID: "  Screen_Recording ", Status: "granted"},
			{ID: "ACCESSIBILITY", Status: "granted"},
			{ID: "other", Status: "granted"},
		},
	}
	if got := corePermissionsGrantedCount(perms); got != 2 {
		t.Fatalf("expected 2 core permissions granted, got %d", got)
	}

	// 5. Mesh upgrade-status cache invalidates immediately when a peer card is applied.
	dir := t.TempDir()
	localID, err := mesh.LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "r16-test-host",
	})
	defer srv.Close()
	h := hostTestHandler(srv)

	rec1 := doJSON(t, h, http.MethodGet, "/api/mesh/upgrade-status", nil)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first upgrade-status failed: %d", rec1.Code)
	}
	var rep1 upgrade.UpgradeStatusReport
	if err := json.Unmarshal(rec1.Body.Bytes(), &rep1); err != nil {
		t.Fatal(err)
	}
	if len(rep1.PeerCards) != 0 {
		t.Fatalf("expected 0 peer cards initially, got %d", len(rep1.PeerCards))
	}

	selfCard, err := upgrade.BuildPeerCardFromIdentity(localID, upgrade.PeerCardBuildOptions{
		DeviceName: "r16-test-host",
		CardSeq:    2,
		Endpoints:  []string{"192.168.1.20:7890"},
	})
	if err != nil {
		t.Fatal(err)
	}
	recApply := doJSON(t, h, http.MethodPost, "/api/mesh/peer-card", selfCard)
	if recApply.Code != http.StatusOK {
		t.Fatalf("apply peer card failed: %d %s", recApply.Code, recApply.Body.String())
	}

	rec2 := doJSON(t, h, http.MethodGet, "/api/mesh/upgrade-status", nil)
	if rec2.Code != http.StatusOK {
		t.Fatalf("second upgrade-status failed: %d", rec2.Code)
	}
	var rep2 upgrade.UpgradeStatusReport
	if err := json.Unmarshal(rec2.Body.Bytes(), &rep2); err != nil {
		t.Fatal(err)
	}
	if len(rep2.PeerCards) != 1 {
		t.Fatalf("expected cache invalidation to show 1 peer card, got %d", len(rep2.PeerCards))
	}
}

func BenchmarkR16_MeshUpgradeStatus_LegacyUncached(b *testing.B) {
	dir := b.TempDir()
	if _, err := mesh.LoadOrCreateIdentity(dir); err != nil {
		b.Fatal(err)
	}
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "r16-bench-host",
	})
	defer srv.Close()
	migrator, store, err := srv.ensureMeshUpgradeReady()
	if err != nil {
		b.Fatal(err)
	}
	port, _ := strconv.Atoi(strings.TrimSpace(srv.listenPort))

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		state, _ := migrator.LoadState()
		id, _ := mesh.LoadIdentity(mesh.IdentityPath(dir))
		card, _ := upgrade.BuildPeerCardFromIdentity(id, upgrade.PeerCardBuildOptions{
			DeviceName: srv.hostname,
			CardSeq:    1,
			ListenPort: port,
			Endpoints:  []string{srv.listenAddr},
		})
		report := upgrade.BuildUpgradeStatusReport(upgrade.StatusReportOptions{
			App:        paths.AppPebbleRemoteDesktop,
			State:      state,
			Resolution: paths.ResolveCanonicalPebbleDir(),
			PeerCards:  store.List(),
			LocalCard:  &card,
		})
		writeJSON(rec, http.StatusOK, report)
	}
}

func BenchmarkR16_MeshUpgradeStatus_FastCached(b *testing.B) {
	dir := b.TempDir()
	if _, err := mesh.LoadOrCreateIdentity(dir); err != nil {
		b.Fatal(err)
	}
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "r16-bench-host",
	})
	defer srv.Close()
	req := httptest.NewRequest(http.MethodGet, "/api/mesh/upgrade-status", nil)
	// Warmup cache
	srv.handleMeshUpgradeStatus(httptest.NewRecorder(), req)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		srv.handleMeshUpgradeStatus(rec, req)
	}
}

func BenchmarkR16_IsTrustedPeerID_LegacyDiskRead(b *testing.B) {
	dir := b.TempDir()
	id, err := mesh.LoadOrCreateIdentity(dir)
	if err != nil {
		b.Fatal(err)
	}
	peerID := id.PeerID.String()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		target := strings.ToLower(strings.TrimSpace(peerID))
		loaded, err := mesh.LoadIdentity(mesh.IdentityPath(dir))
		if err != nil || loaded == nil || !strings.EqualFold(loaded.PeerID.String(), target) {
			b.Fatal("expected match")
		}
	}
}

func BenchmarkR16_IsTrustedPeerID_FastCached(b *testing.B) {
	dir := b.TempDir()
	id, err := mesh.LoadOrCreateIdentity(dir)
	if err != nil {
		b.Fatal(err)
	}
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "r16-bench-host",
	})
	defer srv.Close()
	peerID := id.PeerID.String()
	// Warmup
	if !srv.isTrustedPeerID(peerID) {
		b.Fatal("expected trusted")
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !srv.isTrustedPeerID(peerID) {
			b.Fatal("expected trusted")
		}
	}
}

func BenchmarkR16_WriteCodeError_LegacyReflection(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		writeJSON(rec, http.StatusForbidden, codeErrorResponse{
			Error: "peer card is not trusted",
			Code:  "untrusted_peer_card",
		})
	}
}

func BenchmarkR16_WriteCodeError_FastPooled(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		rec := httptest.NewRecorder()
		writeCodeError(rec, http.StatusForbidden, "untrusted_peer_card", "peer card is not trusted")
	}
}

func BenchmarkR16_DisplaysJSON_LegacyMarshal(b *testing.B) {
	displays := []DisplayInfo{
		{ID: "main", Name: "Studio Display", Width: 5120, Height: 2880, Primary: true},
		{ID: "ext-1", Name: "Pro Display XDR", Width: 6016, Height: 3384, Primary: false},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		encoded, _ := json.Marshal(displaysListResponse{Displays: displays})
		encoded = append(encoded, '\n')
		if len(encoded) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR16_DisplaysJSON_FastAppend(b *testing.B) {
	displays := []DisplayInfo{
		{ID: "main", Name: "Studio Display", Width: 5120, Height: 2880, Primary: true},
		{ID: "ext-1", Name: "Pro Display XDR", Width: 6016, Height: 3384, Primary: false},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		encoded := appendDisplaysJSON(make([]byte, 0, 32+len(displays)*96), displays)
		if len(encoded) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR16_CorePermissionsGrantedCount_LegacyToLower(b *testing.B) {
	resp := &desktop.PermissionsResponse{
		Items: []desktop.PermissionItem{
			{ID: "Screen_Recording", Status: "granted"},
			{ID: "Accessibility", Status: "granted"},
			{ID: "Automation", Status: "denied"},
		},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		count := 0
		for _, it := range resp.Items {
			switch strings.ToLower(strings.TrimSpace(it.ID)) {
			case "screen_recording", "accessibility":
				if isPermissionStatusGranted(it.Status) {
					count++
				}
			}
		}
		if count != 2 {
			b.Fatal("unexpected count")
		}
	}
}

func BenchmarkR16_CorePermissionsGrantedCount_FastZeroAlloc(b *testing.B) {
	resp := &desktop.PermissionsResponse{
		Items: []desktop.PermissionItem{
			{ID: "Screen_Recording", Status: "granted"},
			{ID: "Accessibility", Status: "granted"},
			{ID: "Automation", Status: "denied"},
		},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if corePermissionsGrantedCount(resp) != 2 {
			b.Fatal("unexpected count")
		}
	}
}
