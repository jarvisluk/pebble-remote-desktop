package server

import (
	"net"
	"runtime"
	"strconv"
	"strings"

	"github.com/jarvisluk/pebble-kit/mesh"
)

func isLoopbackListenAddr(addr string) bool {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return true
	}
	host := trimmed
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if host == "" || host == "0.0.0.0" || host == "::" || host == "*" {
		return false
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

// buildLANServiceInfo constructs the mDNS/Bonjour service metadata advertised on LAN.
func (s *Server) buildLANServiceInfo() (mesh.LANServiceInfo, bool) {
	if s == nil {
		return mesh.LANServiceInfo{}, false
	}
	portStr := s.resolveHostPort(nil)
	port, err := strconv.Atoi(strings.TrimSpace(portStr))
	if err != nil || port <= 0 || port > 65535 {
		return mesh.LANServiceInfo{}, false
	}
	displayName := mesh.CleanDisplayHostname(s.hostname)
	if displayName == "" {
		displayName = "Pebble"
	}
	peerID := strings.TrimSpace(s.nodeID)
	if peerID == "" {
		peerID = displayName
	}
	meshID := mesh.MeshIDFromSeed(peerID)
	if meshID == "" {
		meshID = mesh.MeshIDFromSeed(displayName)
	}
	meshPeers := 0
	if s.pebbleClient != nil {
		meshPeers = s.pebbleClient.CachedMeshPeerCount()
	}
	return mesh.LANServiceInfo{
		PeerID:            peerID,
		MeshID:            meshID,
		HostID:            displayName,
		Name:              displayName,
		Hostname:          displayName,
		OS:                runtime.GOOS,
		Arch:              runtime.GOARCH,
		Service:           AppName,
		ServiceType:       mesh.MDNSRemoteDesktopServiceType,
		ExtraServiceTypes: []string{mesh.MDNSDesktopLegacyServiceType},
		HTTPPort:          port,
		MeshPeers:         meshPeers,
		Version:           s.version,
	}, true
}

// StartLANAdvertiser starts mDNS/Bonjour LAN discovery advertisement for this server
// when listening on a non-loopback address. Returns nil, nil if bound to loopback only.
func (s *Server) StartLANAdvertiser() (*mesh.LANDiscoveryAdvertiser, error) {
	if s == nil || isLoopbackListenAddr(s.listenAddr) {
		return nil, nil
	}
	return mesh.StartLANDiscoveryAdvertiser(s.buildLANServiceInfo)
}
