package server

import (
	"net"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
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
