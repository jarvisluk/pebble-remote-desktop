package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

func TestLANAdvertiserDynamicMeshIDRefresh(t *testing.T) {
	var currentMesh atomic.Value
	currentMesh.Store("2d71a2042bcd")

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/cluster/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"meshId": currentMesh.Load().(string),
				"peers":  []map[string]any{},
			})
		case "/api/bootstrap":
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	client := bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
		BaseURL:    ts.URL,
		Token:      "tok-test",
		HTTPClient: ts.Client(),
	})
	s := New(Config{
		Version:      "1.2.3",
		NodeID:       "30c02bfeee01",
		Hostname:     "Junrongs-Mac-mini",
		ListenAddr:   "[::]:7890",
		PebbleClient: client,
	})
	defer s.Close()

	refreshed := make(chan string, 4)
	s.lanAdvMu.Lock()
	s.lanAdvActive = true
	s.lanAdvMeshID = mesh.MeshIDFromSeed("30c02bfeee01")
	s.lanAdvRefreshFn = func(meshID string) {
		refreshed <- meshID
	}
	s.lanAdvMu.Unlock()

	client.SetMeshIDChangeHandler(func(string) {
		s.RefreshLANAdvertiser()
	})

	// 1. Cold buildLANServiceInfo falls back to standalone seed AND auto-warms cache.
	info0, ok := s.buildLANServiceInfo()
	if !ok {
		t.Fatal("expected buildLANServiceInfo to succeed")
	}
	if info0.MeshID != mesh.MeshIDFromSeed("30c02bfeee01") {
		t.Fatalf("expected initial fallback meshID, got %q", info0.MeshID)
	}

	select {
	case got := <-refreshed:
		if got != "2d71a2042bcd" {
			t.Fatalf("expected refresh to meshID 2d71a2042bcd, got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for dynamic mDNS meshID refresh")
	}

	// 2. Repeating RefreshLANAdvertiser with unchanged meshID must be a no-op.
	s.RefreshLANAdvertiser()
	select {
	case dup := <-refreshed:
		t.Fatalf("unexpected duplicate refresh for unchanged meshID: %q", dup)
	default:
	}

	// 3. When linked daemon switches mesh and emits nodes_changed, advertiser refreshes again.
	currentMesh.Store("abcdef123456")
	client.InvalidateMeshPeersCache()
	s.handleDaemonSSEEvent("nodes_changed", "", []byte(`{}`))
	// Trigger explicit warm with 0 cooldown so test stays instant & deterministic.
	client.EnsureMeshPeersWarm(s.closeCtx, 0)

	select {
	case got := <-refreshed:
		if got != "abcdef123456" {
			t.Fatalf("expected refresh to meshID abcdef123456, got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for second dynamic mDNS meshID refresh")
	}

	infoFinal, ok := s.buildLANServiceInfo()
	if !ok || infoFinal.MeshID != "abcdef123456" {
		t.Fatalf("expected final buildLANServiceInfo meshID abcdef123456, got %+v (ok=%v)", infoFinal, ok)
	}
}
