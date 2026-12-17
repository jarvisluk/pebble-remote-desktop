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
		if got := isLoopbackListenAddr(tc.addr); got != tc.want {
			t.Fatalf("isLoopbackListenAddr(%q) = %v, want %v", tc.addr, got, tc.want)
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
		if got := cleanLANHostname(tc.in); got != tc.want {
			t.Fatalf("cleanLANHostname(%q) = %q, want %q", tc.in, got, tc.want)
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
	pkt, err := buildMDNSResponsePacketFast(info, 120)
	if err != nil {
		t.Fatalf("buildMDNSResponsePacketFast failed: %v", err)
	}

	// Must be 100% wire-compatible with upstream pebble-kit parser.
	kitPeers, ok := mesh.ParseMDNSResponsePacket(pkt, nil)
	if !ok || len(kitPeers) != 1 {
		t.Fatalf("mesh.ParseMDNSResponsePacket failed: ok=%v len=%d", ok, len(kitPeers))
	}
	if kitPeers[0].HTTPPort != 7890 || kitPeers[0].Name != "Junrongs-Mac-mini" || kitPeers[0].Service != AppName {
		t.Fatalf("unexpected kit parsed peer: %+v", kitPeers[0])
	}

	// Must also parse cleanly with our fast-path parser.
	fastPeers, ok := parseMDNSResponseFast(pkt, nil)
	if !ok || len(fastPeers) != 1 {
		t.Fatalf("parseMDNSResponseFast failed: ok=%v len=%d", ok, len(fastPeers))
	}
	if fastPeers[0].HTTPPort != 7890 || fastPeers[0].Name != "Junrongs-Mac-mini" ||
		fastPeers[0].Service != AppName || len(fastPeers[0].Addrs) != 1 || fastPeers[0].Addrs[0] != "192.168.31.86:7890" {
		t.Fatalf("unexpected fast parsed peer: %+v", fastPeers[0])
	}
}

func TestMDNSPacketCacheHitAndInvalidation(t *testing.T) {
	s := New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini.local",
		ListenAddr: "[::]:7890",
	})
	info, _ := s.buildLANServiceInfo()
	info.IPs = []net.IP{net.ParseIP("192.168.31.86")}

	var cache mdnsPacketCache
	p1, err := cache.Get(info, 120)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := cache.Get(info, 120)
	if err != nil {
		t.Fatal(err)
	}
	if &p1[0] != &p2[0] {
		t.Fatal("expected identical cached backing slice on unchanged state")
	}

	// Mutating MeshPeers must invalidate cache.
	info.MeshPeers = 3
	p3, err := cache.Get(info, 120)
	if err != nil {
		t.Fatal(err)
	}
	if &p1[0] == &p3[0] {
		t.Fatal("expected cache invalidation when MeshPeers changed")
	}
}

func TestMatchMDNSQueryFast(t *testing.T) {
	qRemote, err := mesh.BuildMDNSQueryPacket(mesh.MDNSRemoteDesktopServiceType)
	if err != nil {
		t.Fatal(err)
	}
	if matched, wantsUnicast, _ := matchMDNSQueryFast(qRemote, canonicalMDNSServiceType); !matched || wantsUnicast {
		t.Fatalf("expected PTR query for _pebble-remote._tcp.local. to match multicast, got matched=%v unicast=%v", matched, wantsUnicast)
	}

	// Set QU (unicast response) bit on question class and non-zero txID.
	qUnicast := append([]byte(nil), qRemote...)
	qUnicast[0], qUnicast[1] = 0x12, 0x34
	qUnicast[len(qUnicast)-2] |= 0x80
	if matched, wantsUnicast, txID := matchMDNSQueryFast(qUnicast, canonicalMDNSServiceType); !matched || !wantsUnicast || txID != 0x1234 {
		t.Fatalf("expected unicast match txID=0x1234, got matched=%v unicast=%v txID=0x%x", matched, wantsUnicast, txID)
	}

	// Bot-hub _pebble._tcp.local. query must NOT match remote-desktop advertiser.
	qBotHub, err := mesh.BuildMDNSQueryPacket(mesh.MDNSServiceType)
	if err != nil {
		t.Fatal(err)
	}
	if matched, _, _ := matchMDNSQueryFast(qBotHub, canonicalMDNSServiceType); matched {
		t.Fatal("expected _pebble._tcp.local. query NOT to match _pebble-remote._tcp.local.")
	}

	// Unrelated AirPlay query must NOT match.
	qAirPlay, err := mesh.BuildMDNSQueryPacket("_airplay._tcp.local.")
	if err != nil {
		t.Fatal(err)
	}
	if matched, _, _ := matchMDNSQueryFast(qAirPlay, canonicalMDNSServiceType); matched {
		t.Fatal("expected _airplay._tcp.local. query NOT to match")
	}

	// Response packets (QR=1) must NOT match as queries.
	s := New(Config{Version: "0.2.0", NodeID: "30c02bfeee01", Hostname: "predator", ListenAddr: ":7890"})
	info, _ := s.buildLANServiceInfo()
	info.IPs = []net.IP{net.ParseIP("192.168.31.13")}
	respPkt, err := buildMDNSResponsePacketFast(info, 120)
	if err != nil {
		t.Fatal(err)
	}
	if matched, _, _ := matchMDNSQueryFast(respPkt, canonicalMDNSServiceType); matched {
		t.Fatal("expected mDNS response packet NOT to match as a query")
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

	got := deduplicateLANPeers(input)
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
	args, sig, ok := buildNativeDNSSDArgs(info)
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
