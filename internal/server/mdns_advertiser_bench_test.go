package server

import (
	"net"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
)

func benchTestServer() *Server {
	return New(Config{
		Version:    "0.2.0",
		NodeID:     "30c02bfeee01",
		Hostname:   "Junrongs-Mac-mini.local",
		ListenAddr: "[::]:7890",
	})
}

func benchTestServiceInfo(s *Server) mesh.LANServiceInfo {
	info, _ := s.buildLANServiceInfo()
	info.IPs = []net.IP{net.ParseIP("192.168.31.86")}
	return info
}

func BenchmarkMDNS_BuildServiceInfo(b *testing.B) {
	s := benchTestServer()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		info, ok := s.buildLANServiceInfo()
		if !ok || info.HTTPPort == 0 {
			b.Fatal("invalid service info")
		}
	}
}

func BenchmarkMDNS_BuildResponsePacket(b *testing.B) {
	s := benchTestServer()
	info := benchTestServiceInfo(s)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pkt, err := mesh.BuildMDNSResponsePacketForService(info, mesh.MDNSRemoteDesktopServiceType, 120)
		if err != nil || len(pkt) == 0 {
			b.Fatalf("build packet failed: %v", err)
		}
	}
}

func BenchmarkMDNS_ParseResponsePacket(b *testing.B) {
	s := benchTestServer()
	info := benchTestServiceInfo(s)
	pkt, err := mesh.BuildMDNSResponsePacketForService(info, mesh.MDNSRemoteDesktopServiceType, 120)
	if err != nil {
		b.Fatal(err)
	}
	srcIP := net.ParseIP("192.168.31.86")
	allowed := []string{mesh.MDNSRemoteDesktopServiceType, mesh.MDNSDesktopLegacyServiceType}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		peers, ok := mesh.ParseMDNSResponsePacketForServices(pkt, srcIP, allowed)
		if !ok || len(peers) == 0 {
			b.Fatal("parse failed")
		}
	}
}

func BenchmarkMDNS_DeduplicateLANPeers(b *testing.B) {
	peers := []mesh.LANDiscoveredPeer{
		{PeerID: "p1", Name: "predator", Hostname: "predator", Service: AppName, ServiceType: mesh.MDNSDesktopLegacyServiceType, HTTPPort: 7890, Addrs: []string{"192.168.31.13:7890"}},
		{PeerID: "p1", Name: "predator", Hostname: "predator", Service: AppName, ServiceType: mesh.MDNSRemoteDesktopServiceType, HTTPPort: 7890, Addrs: []string{"192.168.31.13:7890"}},
		{PeerID: "p2", Name: "Junrongs-Mac-mini", Hostname: "Junrongs-Mac-mini.local", Service: AppName, ServiceType: mesh.MDNSRemoteDesktopServiceType, HTTPPort: 7890, Addrs: []string{"192.168.31.86:7890"}},
		{PeerID: "", Name: "Junrongs-Mac-mini (2)", Hostname: "Junrongs-Mac-mini (2).local", Service: AppName, ServiceType: mesh.MDNSDesktopLegacyServiceType, HTTPPort: 7890, Addrs: []string{"192.168.31.86:7890"}},
		{PeerID: "bot1", Name: "Junrongs-Mac-mini", Hostname: "Junrongs-Mac-mini", Service: "pebble", ServiceType: mesh.MDNSServiceType, HTTPPort: 3789, Addrs: []string{"192.168.31.86:3789"}},
		{PeerID: "p3", Name: "studio (2)", Hostname: "studio.local", Service: AppName, ServiceType: mesh.MDNSDesktopLegacyServiceType, HTTPPort: 7890, Addrs: []string{"192.168.31.90:7890"}},
		{PeerID: "p3", Name: "studio", Hostname: "studio.local", Service: AppName, ServiceType: mesh.MDNSRemoteDesktopServiceType, HTTPPort: 7890, Addrs: []string{"192.168.31.90:7890"}},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := mesh.DeduplicateRemoteDesktopLANPeers(peers)
		if len(out) != 3 {
			b.Fatalf("expected 3 peers, got %d", len(out))
		}
	}
}
