package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/diaglog"
	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func TestIsLoopbackListenAddr(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"", true},
		{"127.0.0.1:7890", true},
		{"localhost:7890", true},
		{"[::1]:7890", true},
		{"0.0.0.0:7890", false},
		{"[::]:7890", false},
		{":7890", false},
		{"192.168.31.86:7890", false},
	}
	for _, tc := range cases {
		if got := mesh.IsLoopbackListenAddr(tc.addr); got != tc.want {
			t.Fatalf("mesh.IsLoopbackListenAddr(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}
}

func TestCleanLANHostname(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Junrongs-Mac-mini.local", "Junrongs-Mac-mini"},
		{"Junrongs-Mac-mini.local.", "Junrongs-Mac-mini"},
		{"Junrongs-Mac-mini (2)", "Junrongs-Mac-mini"},
		{"Junrongs-Mac-mini (2).local.", "Junrongs-Mac-mini"},
		{"Junrongs-Mac-mini (3) (2)", "Junrongs-Mac-mini"},
		{"host:predator.local", "predator"},
		{"Mac Studio", "Mac Studio"},
		{"workstation-7", "workstation-7"},
		{"Mac-Mini", "Mac-Mini"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := mesh.CleanDisplayHostname(tc.in); got != tc.want {
			t.Fatalf("mesh.CleanDisplayHostname(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildLANServiceInfoAndMDNSRoundTrip(t *testing.T) {
	s := New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini (2).local",
		ListenAddr: "[::]:7890",
	})
	info, ok := s.buildLANServiceInfo()
	if !ok {
		t.Fatal("expected buildLANServiceInfo to succeed")
	}
	if info.Name != "Junrongs-Mac-mini" || info.Hostname != "Junrongs-Mac-mini" {
		t.Fatalf("expected clean hostname without .local or (2), got name=%q hostname=%q", info.Name, info.Hostname)
	}
	if info.HTTPPort != 7890 {
		t.Fatalf("expected HTTPPort=7890, got %d", info.HTTPPort)
	}
	if info.Service != AppName {
		t.Fatalf("expected service=%q, got %q", AppName, info.Service)
	}
	if info.ServiceType != mesh.MDNSRemoteDesktopServiceType {
		t.Fatalf("expected primary service type %q, got %q", mesh.MDNSRemoteDesktopServiceType, info.ServiceType)
	}
	if len(info.ExtraServiceTypes) != 0 {
		t.Fatalf("expected zero ExtraServiceTypes to prevent double-advertising, got %v", info.ExtraServiceTypes)
	}

	info.IPs = []net.IP{net.ParseIP("192.168.31.86")}
	pkt, err := mesh.BuildMDNSResponsePacketForService(info, mesh.MDNSRemoteDesktopServiceType, 120)
	if err != nil {
		t.Fatalf("BuildMDNSResponsePacketForService failed: %v", err)
	}

	kitPeers, ok := mesh.ParseMDNSResponsePacketForServices(pkt, nil, []string{
		mesh.MDNSRemoteDesktopServiceType,
		mesh.MDNSDesktopLegacyServiceType,
	})
	if !ok || len(kitPeers) != 1 {
		t.Fatalf("mesh.ParseMDNSResponsePacketForServices failed: ok=%v len=%d", ok, len(kitPeers))
	}
	if kitPeers[0].HTTPPort != 7890 || kitPeers[0].Name != "Junrongs-Mac-mini" || kitPeers[0].Service != AppName ||
		len(kitPeers[0].Addrs) != 1 || kitPeers[0].Addrs[0] != "192.168.31.86:7890" {
		t.Fatalf("unexpected kit parsed peer: %+v", kitPeers[0])
	}
}

func TestDeduplicateLANPeers(t *testing.T) {
	input := []mesh.LANDiscoveredPeer{
		// Legacy _pebble-desktop._tcp for predator
		{
			PeerID:      "peer-predator",
			Name:        "predator",
			Hostname:    "predator",
			Service:     AppName,
			ServiceType: mesh.MDNSDesktopLegacyServiceType,
			HTTPPort:    7890,
			Addrs:       []string{"192.168.31.13:7890"},
		},
		// Canonical _pebble-remote._tcp for predator
		{
			PeerID:      "peer-predator",
			Name:        "predator",
			Hostname:    "predator",
			Service:     AppName,
			ServiceType: mesh.MDNSRemoteDesktopServiceType,
			HTTPPort:    7890,
			Addrs:       []string{"192.168.31.13:7890", "10.0.0.13:7890"},
		},
		// macOS Bonjour duplicate (2) on _pebble-desktop._tcp
		{
			PeerID:      "",
			Name:        "Junrongs-Mac-mini (2)",
			Hostname:    "Junrongs-Mac-mini (2).local",
			Service:     AppName,
			ServiceType: mesh.MDNSDesktopLegacyServiceType,
			HTTPPort:    7890,
			Addrs:       []string{"192.168.31.86:7890"},
		},
		// macOS canonical on _pebble-remote._tcp
		{
			PeerID:      "30c02bfeee01",
			Name:        "Junrongs-Mac-mini",
			Hostname:    "Junrongs-Mac-mini.local",
			Service:     AppName,
			ServiceType: mesh.MDNSRemoteDesktopServiceType,
			HTTPPort:    7890,
			Addrs:       []string{"192.168.31.86:7890"},
		},
		// Bot-hub _pebble._tcp node — must NEVER be mixed into remote-desktop peers!
		{
			PeerID:      "bot-hub-node-1",
			Name:        "Junrongs-Mac-mini",
			Hostname:    "Junrongs-Mac-mini",
			Service:     "pebble",
			ServiceType: mesh.MDNSServiceType,
			HTTPPort:    3789,
			Addrs:       []string{"192.168.31.86:3789"},
		},
	}

	got := mesh.DeduplicateRemoteDesktopLANPeers(input)
	if len(got) != 2 {
		t.Fatalf("expected 2 deduplicated remote-desktop peers, got %d: %+v", len(got), got)
	}
	if got[0].Name != "Junrongs-Mac-mini" || got[0].ServiceType != mesh.MDNSRemoteDesktopServiceType {
		t.Fatalf("unexpected peer[0]: %+v", got[0])
	}
	if got[1].Name != "predator" || got[1].ServiceType != mesh.MDNSRemoteDesktopServiceType || len(got[1].Addrs) != 2 {
		t.Fatalf("unexpected peer[1]: %+v", got[1])
	}
}

func TestBuildNativeDNSSDArgsIsolation(t *testing.T) {
	s := New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini (2).local",
		ListenAddr: "[::]:7890",
	})
	info, ok := s.buildLANServiceInfo()
	if !ok {
		t.Fatal("buildLANServiceInfo failed")
	}
	args, sig, ok := mesh.BuildNativeDNSSDArgs(info, mesh.MDNSRemoteDesktopServiceType)
	if !ok || sig == "" {
		t.Fatal("expected valid native dns-sd args")
	}
	if len(args) < 5 || args[0] != "-R" || args[1] != "Junrongs-Mac-mini" || args[2] != "_pebble-remote._tcp" || args[3] != "local" || args[4] != "7890" {
		t.Fatalf("unexpected dns-sd header args: %v", args)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "service=pebble-remote-desktop") {
		t.Fatalf("expected service=pebble-remote-desktop in dns-sd TXT args, got: %s", joined)
	}
}

func TestBuildLANServiceInfoTracksActiveMeshIDAndPacketTXT(t *testing.T) {
	s := New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini.local",
		ListenAddr: "[::]:7890",
	})
	defaultInfo, ok := s.buildLANServiceInfo()
	if !ok {
		t.Fatal("expected default buildLANServiceInfo to succeed")
	}
	if defaultInfo.MeshID != s.currentMeshID() {
		t.Fatalf("default mDNS MeshID = %q, want currentMeshID() = %q", defaultInfo.MeshID, s.currentMeshID())
	}

	// Simulate joining/switching to a different meshId (matching real 8e580a645df3 -> 2d71a2042bcd drift).
	const switchedMeshID = "2d71a2042bcd"
	s.meshProfileMu.Lock()
	s.activeMeshID = switchedMeshID
	s.meshProfileMu.Unlock()

	updatedInfo, ok := s.buildLANServiceInfo()
	if !ok {
		t.Fatal("expected updated buildLANServiceInfo to succeed")
	}
	if updatedInfo.MeshID != switchedMeshID {
		t.Fatalf("updated mDNS MeshID = %q, want %q", updatedInfo.MeshID, switchedMeshID)
	}
	if updatedInfo.MeshID != s.currentMeshID() {
		t.Fatalf("mDNS MeshID %q drifted from currentMeshID() %q", updatedInfo.MeshID, s.currentMeshID())
	}

	// Verify native dns-sd TXT args reflect the new meshId immediately.
	args, _, ok := mesh.BuildNativeDNSSDArgs(updatedInfo, mesh.MDNSRemoteDesktopServiceType)
	if !ok {
		t.Fatal("expected valid dns-sd args after mesh switch")
	}
	if joined := strings.Join(args, " "); !strings.Contains(joined, "mesh="+switchedMeshID) {
		t.Fatalf("expected mesh=%s in dns-sd TXT args, got: %s", switchedMeshID, joined)
	}

	// Verify UDP mDNS packet round-trip carries the refreshed mesh= TXT record.
	updatedInfo.IPs = []net.IP{net.ParseIP("192.168.31.86")}
	pkt, err := mesh.BuildMDNSResponsePacketForService(updatedInfo, mesh.MDNSRemoteDesktopServiceType, 120)
	if err != nil {
		t.Fatalf("BuildMDNSResponsePacketForService failed: %v", err)
	}
	peers, ok := mesh.ParseMDNSResponsePacketForServices(pkt, nil, []string{mesh.MDNSRemoteDesktopServiceType})
	if !ok || len(peers) != 1 {
		t.Fatalf("ParseMDNSResponsePacketForServices failed: ok=%v len=%d", ok, len(peers))
	}
	if peers[0].MeshID != switchedMeshID {
		t.Fatalf("parsed mDNS peer MeshID = %q, want %q", peers[0].MeshID, switchedMeshID)
	}

	// Verify a second server sharing the same static identity does NOT inherit activeMeshID
	// through the package-level lanServiceBaseCache.
	s2 := New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini.local",
		ListenAddr: "[::]:7890",
	})
	info2, ok := s2.buildLANServiceInfo()
	if !ok {
		t.Fatal("expected s2 buildLANServiceInfo to succeed")
	}
	if info2.MeshID != defaultInfo.MeshID {
		t.Fatalf("s2 leaked activeMeshID via cache: got %q, want %q", info2.MeshID, defaultInfo.MeshID)
	}
}

func TestSwitchMeshProfileRefreshesLANAdvertiser(t *testing.T) {
	s := New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini.local",
		ListenAddr: "[::]:7890",
		DataDir:    t.TempDir(),
	})
	initialMeshID := s.currentMeshID()
	refreshed := make(chan string, 4)
	s.lanAdvMu.Lock()
	s.lanAdvMeshID = initialMeshID
	s.lanAdvRefreshFn = func(meshID string) {
		refreshed <- meshID
	}
	s.lanAdvMu.Unlock()

	const targetMeshID = "2d71a2042bcd"
	if _, err := s.switchMeshProfile(targetMeshID, "Home Mesh"); err != nil {
		t.Fatalf("switchMeshProfile(target): %v", err)
	}
	select {
	case got := <-refreshed:
		if got != targetMeshID {
			t.Fatalf("refreshed meshID = %q, want %q", got, targetMeshID)
		}
	default:
		t.Fatal("expected switchMeshProfile to immediately refresh LAN advertiser")
	}

	if info, ok := s.buildLANServiceInfo(); !ok || info.MeshID != targetMeshID {
		t.Fatalf("buildLANServiceInfo after switch: ok=%v meshID=%q want %q", ok, info.MeshID, targetMeshID)
	}

	// Switching to the same meshId must not trigger a redundant refresh.
	if _, err := s.switchMeshProfile(targetMeshID, "Home Mesh"); err != nil {
		t.Fatalf("switchMeshProfile(same): %v", err)
	}
	select {
	case extra := <-refreshed:
		t.Fatalf("unexpected redundant refresh for unchanged meshID %q", extra)
	default:
	}

	// Switching back must refresh immediately back to initialMeshID.
	if _, err := s.switchMeshProfile(initialMeshID, "Default Mesh"); err != nil {
		t.Fatalf("switchMeshProfile(initial): %v", err)
	}
	select {
	case got := <-refreshed:
		if got != initialMeshID {
			t.Fatalf("refreshed back meshID = %q, want %q", got, initialMeshID)
		}
	default:
		t.Fatal("expected switchMeshProfile back to initial mesh to refresh LAN advertiser")
	}
}

func TestLinkedPebbleMeshIDConvergenceRefreshesLANAdvertiser(t *testing.T) {
	var curMeshID atomic.Value
	curMeshID.Store("080f13819d0e")

	mockDaemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/cluster/status":
			mid := curMeshID.Load().(string)
			_, _ = w.Write([]byte(`{"meshId":"` + mid + `","peers":[{"peerId":"4908b6bec6d81234","name":"MBP","online":true}]}`))
		case "/api/bootstrap":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockDaemon.Close()

	pebbleClient := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: mockDaemon.URL,
		Token:   "tok-mdns",
	})
	s := New(Config{
		Version:      "0.2.0",
		NodeID:       "30c02bfeee01",
		Hostname:     "MBP.local",
		ListenAddr:   "[::]:7890",
		PebbleClient: pebbleClient,
	})
	refreshed := make(chan string, 4)
	s.lanAdvMu.Lock()
	s.lanAdvMeshID = "080f13819d0e"
	s.lanAdvRefreshFn = func(meshID string) {
		refreshed <- meshID
	}
	s.lanAdvMu.Unlock()

	if _, err := pebbleClient.FetchMeshPeers(context.Background()); err != nil {
		t.Fatalf("initial FetchMeshPeers: %v", err)
	}

	// Simulate linked Pebble daemon converging its legacy mesh_id.
	curMeshID.Store("f3bb99851e18")
	// Force fresh fetch by creating a fresh cache cycle via SetOnMeshIDChange trigger on new fetch.
	pebbleClient2 := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL: mockDaemon.URL,
		Token:   "tok-mdns",
	})
	s2 := New(Config{
		Version:      "0.2.0",
		NodeID:       "30c02bfeee01",
		Hostname:     "MBP.local",
		ListenAddr:   "[::]:7890",
		PebbleClient: pebbleClient2,
	})
	s2.lanAdvMu.Lock()
	s2.lanAdvMeshID = "080f13819d0e"
	s2.lanAdvRefreshFn = func(meshID string) {
		refreshed <- meshID
	}
	s2.lanAdvMu.Unlock()

	if _, err := pebbleClient2.FetchMeshPeers(context.Background()); err != nil {
		t.Fatalf("converged FetchMeshPeers: %v", err)
	}
	select {
	case got := <-refreshed:
		if got != "f3bb99851e18" {
			t.Fatalf("refreshed meshID = %q, want f3bb99851e18", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected linked Pebble daemon mesh_id convergence to refresh LAN advertiser")
	}
}

func TestRefreshLANAdvertiserFailureClearsMeshIDAndRecordsMetric(t *testing.T) {
	s := New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini.local",
		ListenAddr: "[::]:7890",
		DataDir:    t.TempDir(),
	})
	defer s.Close()

	fakeAdv := &LANAdvertiser{}
	s.lanAdvMu.Lock()
	s.lanAdv = fakeAdv
	s.lanAdvMeshID = "old-mesh-id"
	s.lanAdvStartFn = func(_ mesh.LANAdvertiserConfig) (*LANAdvertiser, error) {
		return nil, errors.New("simulated bonjour bind failure")
	}
	s.lanAdvCloseFn = func() error { return nil }
	s.lanAdvMu.Unlock()

	s.meshProfileMu.Lock()
	s.activeMeshID = "new-mesh-id"
	s.meshProfileMu.Unlock()

	s.refreshLANAdvertiser()

	s.lanAdvMu.Lock()
	gotMeshID := s.lanAdvMeshID
	gotAdv := s.lanAdv
	s.lanAdvMu.Unlock()

	if gotMeshID != "" {
		t.Fatalf("expected lanAdvMeshID to be cleared after restart failure, got %q", gotMeshID)
	}
	if gotAdv != fakeAdv {
		t.Fatalf("expected lanAdv pointer to remain unchanged on failed restart")
	}
	if gotFails := s.LANAdvertiserRestartFailures(); gotFails != 1 {
		t.Fatalf("expected LANAdvertiserRestartFailures() = 1, got %d", gotFails)
	}

	res := s.getDiagLogs().Query(diaglog.QueryFilter{Category: "mdns", Level: "warn", Limit: 10})
	if len(res.Entries) == 0 {
		t.Fatal("expected warn diag log entry for mDNS advertiser restart failure")
	}
}

// TestRefreshLANAdvertiser_ClearsCachedMeshIDOnRestartFailure guards d92050c8:
// ensures that when restarting the mDNS advertiser fails after a meshId change,
// s.lanAdvMeshID is cleared so a subsequent refresh retries instead of getting stuck.
func TestRefreshLANAdvertiser_ClearsCachedMeshIDOnRestartFailure(t *testing.T) {
	s := New(Config{
		Version:    "1.2.62",
		NodeID:     "node-mdns-fail",
		Hostname:   "MBP-fail.local",
		ListenAddr: "[::]:7890",
	})
	defer s.Close()

	oldAdv := &LANAdvertiser{}
	var attempts atomic.Int64
	s.lanAdvMu.Lock()
	s.lanAdv = oldAdv
	s.lanAdvMeshID = "080f13819d0e"
	s.lanAdvCloseFn = func() error { return nil }
	s.lanAdvStartFn = func(_ mesh.LANAdvertiserConfig) (*LANAdvertiser, error) {
		n := attempts.Add(1)
		if n == 1 {
			return nil, context.DeadlineExceeded
		}
		return &LANAdvertiser{}, nil
	}
	s.lanAdvMu.Unlock()

	s.refreshLANAdvertiser()
	if got := attempts.Load(); got != 1 {
		t.Fatalf("attempts after failed refresh = %d, want 1", got)
	}
	s.lanAdvMu.Lock()
	cachedAfterFail := s.lanAdvMeshID
	advAfterFail := s.lanAdv
	s.lanAdvMu.Unlock()
	if cachedAfterFail != "" {
		t.Fatalf("lanAdvMeshID after restart failure = %q, want empty string", cachedAfterFail)
	}
	if advAfterFail != oldAdv {
		t.Fatal("expected oldAdv pointer to remain until restart succeeds")
	}

	s.refreshLANAdvertiser()
	if got := attempts.Load(); got != 2 {
		t.Fatalf("attempts after retry refresh = %d, want 2", got)
	}
	s.lanAdvMu.Lock()
	cachedAfterRetry := s.lanAdvMeshID
	advAfterRetry := s.lanAdv
	s.lanAdvMu.Unlock()
	if cachedAfterRetry == "" {
		t.Fatal("expected lanAdvMeshID to be populated after successful retry")
	}
	if advAfterRetry == oldAdv {
		t.Fatal("expected lanAdv to be replaced after successful retry")
	}
}
