package server

import (
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/jarvisluk/pebble-kit/mesh"
)

// LANAdvertiser manages LAN mDNS/Bonjour discovery advertisement for pebble-remote-desktop,
// delegating transport, packet caching, and macOS native dns-sd registration to pebble-kit/mesh.
type LANAdvertiser = mesh.LANDiscoveryAdvertiser

type cachedLANBase struct {
	rawHostname   string
	rawNodeID     string
	rawListenAddr string
	rawVersion    string
	displayName   string
	peerID        string
	meshID        string
	port          int
}

var lanServiceBaseCache atomic.Pointer[cachedLANBase]

// buildLANServiceInfo constructs the mDNS/Bonjour service metadata advertised on LAN.
// Uses a lock-free cache for static server identity fields (hostname, peerID, meshID, port)
// to avoid repeated blake2b hashing and string allocations on every refresh/query.
func (s *Server) buildLANServiceInfo() (mesh.LANServiceInfo, bool) {
	if s == nil {
		return mesh.LANServiceInfo{}, false
	}

	var displayName, peerID, meshID string
	var port int

	if c := lanServiceBaseCache.Load(); c != nil &&
		c.rawHostname == s.hostname &&
		c.rawNodeID == s.nodeID &&
		c.rawListenAddr == s.listenAddr &&
		c.rawVersion == s.version &&
		c.port > 0 {
		displayName = c.displayName
		peerID = c.peerID
		meshID = c.meshID
		port = c.port
	} else {
		portStr := s.resolveHostPort(nil)
		p, err := strconv.Atoi(strings.TrimSpace(portStr))
		if err != nil || p <= 0 || p > 65535 {
			return mesh.LANServiceInfo{}, false
		}
		port = p
		displayName = mesh.CleanDisplayHostname(s.hostname)
		if displayName == "" {
			displayName = "Pebble"
		}
		peerID = strings.TrimSpace(s.nodeID)
		if peerID == "" {
			peerID = displayName
		}
		meshID = mesh.MeshIDFromSeed(peerID)
		if meshID == "" {
			meshID = mesh.MeshIDFromSeed(displayName)
		}
		lanServiceBaseCache.Store(&cachedLANBase{
			rawHostname:   s.hostname,
			rawNodeID:     s.nodeID,
			rawListenAddr: s.listenAddr,
			rawVersion:    s.version,
			displayName:   displayName,
			peerID:        peerID,
			meshID:        meshID,
			port:          port,
		})
	}

	meshPeers := 0
	if s.pebbleClient != nil {
		meshPeers = s.pebbleClient.CachedMeshPeerCount()
		if linkedMeshID := s.pebbleClient.CachedMeshID(); linkedMeshID != "" {
			meshID = linkedMeshID
		}
	}

	// Advertise ONLY the canonical _pebble-remote._tcp.local. service with explicit
	// service=pebble-remote-desktop isolation (no legacy _pebble-desktop._tcp double-advertising).
	return mesh.LANServiceInfo{
		PeerID:      peerID,
		MeshID:      meshID,
		HostID:      displayName,
		Name:        displayName,
		Hostname:    displayName,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		Service:     AppName,
		ServiceType: mesh.MDNSRemoteDesktopServiceType,
		HTTPPort:    port,
		MeshPeers:   meshPeers,
		Version:     s.version,
	}, true
}

// StartLANAdvertiser starts mDNS/Bonjour LAN discovery advertisement for this server
// when listening on a non-loopback address. Returns nil, nil if bound to loopback only.
func (s *Server) StartLANAdvertiser() (*LANAdvertiser, error) {
	if s == nil || mesh.IsLoopbackListenAddr(s.listenAddr) {
		return nil, nil
	}
	return mesh.StartLANDiscoveryAdvertiserWithConfig(mesh.LANAdvertiserConfig{
		InfoProvider:            s.buildLANServiceInfo,
		PreferNativeBonjourOnly: runtime.GOOS == "darwin",
	})
}
