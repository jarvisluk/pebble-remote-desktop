package server

import (
	"fmt"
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
	}
	meshID = s.activeMDNSMeshID(meshID)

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

// activeMDNSMeshID resolves the live meshId to advertise via mDNS TXT records.
// Precedence matches runtime truth:
//  1. Explicit activeMeshID (set by mesh join / profile switch)
//  2. Linked Pebble daemon cluster meshId (CachedMeshID)
//  3. Server defaultMeshIDVal override
//  4. Derived default meshId (MeshIDFromSeed(peerID / displayName))
func (s *Server) activeMDNSMeshID(defaultMeshID string) string {
	s.meshProfileMu.RLock()
	activeID := strings.TrimSpace(s.activeMeshID)
	s.meshProfileMu.RUnlock()
	if activeID != "" {
		return activeID
	}
	if s.pebbleClient != nil {
		if linkedMeshID := strings.TrimSpace(s.pebbleClient.CachedMeshID()); linkedMeshID != "" {
			return linkedMeshID
		}
	}
	if defOverride := strings.TrimSpace(s.defaultMeshIDVal); defOverride != "" {
		return defOverride
	}
	return defaultMeshID
}

// StartLANAdvertiser starts mDNS/Bonjour LAN discovery advertisement for this server
// when listening on a non-loopback address. Returns nil, nil if bound to loopback only.
func (s *Server) StartLANAdvertiser() (*LANAdvertiser, error) {
	if s == nil || mesh.IsLoopbackListenAddr(s.listenAddr) {
		return nil, nil
	}
	adv, err := mesh.StartLANDiscoveryAdvertiserWithConfig(mesh.LANAdvertiserConfig{
		InfoProvider:            s.buildLANServiceInfo,
		PreferNativeBonjourOnly: runtime.GOOS == "darwin",
	})
	if err != nil {
		return nil, err
	}
	meshID := ""
	if info, ok := s.buildLANServiceInfo(); ok {
		meshID = info.MeshID
	}
	s.lanAdvMu.Lock()
	s.lanAdv = adv
	s.lanAdvMeshID = meshID
	s.lanAdvMu.Unlock()
	return adv, nil
}

// LANAdvertiserRestartFailures returns the number of failed mDNS advertiser restarts.
func (s *Server) LANAdvertiserRestartFailures() int64 {
	if s == nil {
		return 0
	}
	return s.lanAdvRestartFailures.Load()
}

// refreshLANAdvertiser immediately updates the live mDNS/Bonjour advertisement
// when the server's active meshId changes (e.g., after mesh join or profile switch),
// avoiding the 30s polling delay in native Bonjour mode.
func (s *Server) refreshLANAdvertiser() {
	if s == nil {
		return
	}
	info, ok := s.buildLANServiceInfo()
	if !ok {
		return
	}

	s.lanAdvMu.Lock()
	if s.lanAdvMeshID == info.MeshID {
		s.lanAdvMu.Unlock()
		return
	}
	s.lanAdvMeshID = info.MeshID
	oldAdv := s.lanAdv
	refreshFn := s.lanAdvRefreshFn
	startFn := s.lanAdvStartFn
	closeFn := s.lanAdvCloseFn
	s.lanAdvMu.Unlock()

	if refreshFn != nil {
		refreshFn(info.MeshID)
	}
	if oldAdv == nil || mesh.IsLoopbackListenAddr(s.listenAddr) {
		return
	}

	// Close the previous advertiser so macOS dns-sd immediately stops broadcasting
	// the stale mesh= TXT record, then re-register with the refreshed info.
	if closeFn != nil {
		_ = closeFn()
	} else {
		_ = oldAdv.Close()
	}
	if startFn == nil {
		startFn = mesh.StartLANDiscoveryAdvertiserWithConfig
	}
	newAdv, err := startFn(mesh.LANAdvertiserConfig{
		InfoProvider:            s.buildLANServiceInfo,
		PreferNativeBonjourOnly: runtime.GOOS == "darwin",
	})
	if err != nil {
		s.lanAdvRestartFailures.Add(1)
		s.logDiag("warn", "mdns", fmt.Sprintf("mDNS advertiser restart failed for mesh=%s: %v", info.MeshID, err), map[string]string{
			"meshId": info.MeshID,
			"err":    err.Error(),
		})
		s.lanAdvMu.Lock()
		if s.lanAdv == oldAdv {
			s.lanAdvMeshID = ""
		}
		s.lanAdvMu.Unlock()
		return
	}
	s.lanAdvMu.Lock()
	if s.lanAdv == oldAdv {
		s.lanAdv = newAdv
	} else {
		s.lanAdvMu.Unlock()
		_ = newAdv.Close()
		return
	}
	s.lanAdvMu.Unlock()
}
