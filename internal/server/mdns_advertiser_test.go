package server

import (
	"net"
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

func TestBuildLANServiceInfoAndMDNSRoundTrip(t *testing.T) {
	s := New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini.local",
		ListenAddr: "[::]:7890",
	})
	info, ok := s.buildLANServiceInfo()
	if !ok {
		t.Fatal("expected buildLANServiceInfo to succeed")
	}
	if info.Name != "Junrongs-Mac-mini" || info.Hostname != "Junrongs-Mac-mini" {
		t.Fatalf("expected clean hostname without .local, got name=%q hostname=%q", info.Name, info.Hostname)
	}
	if info.HTTPPort != 7890 {
		t.Fatalf("expected HTTPPort=7890, got %d", info.HTTPPort)
	}
	if info.ServiceType != mesh.MDNSRemoteDesktopServiceType {
		t.Fatalf("expected primary service type %q, got %q", mesh.MDNSRemoteDesktopServiceType, info.ServiceType)
	}
	if len(info.ExtraServiceTypes) != 1 || info.ExtraServiceTypes[0] != mesh.MDNSDesktopLegacyServiceType {
		t.Fatalf("unexpected extra service types: %v", info.ExtraServiceTypes)
	}

	info.IPs = []net.IP{net.ParseIP("192.168.31.86")}
	pkt, err := mesh.BuildMDNSResponsePacket(info, 120)
	if err != nil {
		t.Fatalf("BuildMDNSResponsePacket failed: %v", err)
	}
	peers, ok := mesh.ParseMDNSResponsePacket(pkt, nil)
	if !ok || len(peers) != 1 {
		t.Fatalf("expected 1 parsed peer, got ok=%v len=%d", ok, len(peers))
	}
	if peers[0].HTTPPort != 7890 || peers[0].Name != "Junrongs-Mac-mini" || peers[0].Service != AppName {
		t.Fatalf("unexpected parsed peer: %+v", peers[0])
	}
}
