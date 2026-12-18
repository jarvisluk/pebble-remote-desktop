package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/mesh/pathmgr"
)

// ParsedMeshEndpointSummary exposes parsed multi-protocol mesh:// endpoints
// sorted by effective preference priority.
type ParsedMeshEndpointSummary struct {
	PeerID      string                `json:"peerId,omitempty"`
	PrimaryAddr string                `json:"primaryAddr,omitempty"`
	Relay       string                `json:"relay,omitempty"`
	TailcatAddr string                `json:"tailcatAddr,omitempty"`
	ExtraAddrs  []string              `json:"extraAddrs,omitempty"`
	Endpoints   []mesh.EndpointRecord `json:"endpoints,omitempty"`
}

// TransportLaneStatus is a JSON-serializable view of a pathmgr.LaneSnapshot.
type TransportLaneStatus struct {
	Lane          pathmgr.Lane           `json:"lane"`
	Active        bool                   `json:"active"`
	Class         pathmgr.TransportClass `json:"class,omitempty"`
	Addr          string                 `json:"addr,omitempty"`
	Score         int                    `json:"score"`
	MTU           int                    `json:"mtu"`
	PMTUDState    pathmgr.PMTUDState     `json:"pmtudState,omitempty"`
	FlipFlopCount int                    `json:"flipFlopCount"`
	BackoffMs     int64                  `json:"backoffMs"`
}

// TransportPeerStatus summarizes a peer's dual-lane (bulk + optional media) transport state.
type TransportPeerStatus struct {
	PeerID         string               `json:"peerId"`
	DualLaneActive bool                 `json:"dualLaneActive"`
	Bulk           TransportLaneStatus  `json:"bulk"`
	Media          *TransportLaneStatus `json:"media,omitempty"`
}

// MeshTransportDiagnostics reports multi-protocol transport capabilities,
// PathManager snapshot state, and optional parsed multi-protocol endpoints.
type MeshTransportDiagnostics struct {
	SupportedProtocols []string                   `json:"supportedProtocols"`
	DualLaneSupported   bool                       `json:"dualLaneSupported"`
	ActiveFallbackPaths []string                   `json:"activeFallbackPaths,omitempty"`
	LinkedDaemonPeers   int                        `json:"linkedDaemonPeers"`
	PowerState          pathmgr.PowerState         `json:"powerState"`
	RebindCount        int                        `json:"rebindCount"`
	CacheEntries       int                        `json:"cacheEntries"`
	Peers              []TransportPeerStatus      `json:"peers"`
	ParsedTarget       *ParsedMeshEndpointSummary `json:"parsedTarget,omitempty"`
	CapturedAt         time.Time                  `json:"capturedAt"`
}

// ParseMeshEndpointsSummary parses a mesh:// URI via pebble-kit/mesh and returns
// its peer identity, legacy addresses, and priority-sorted multi-protocol endpoints.
func ParseMeshEndpointsSummary(raw string) (ParsedMeshEndpointSummary, error) {
	parsed, err := mesh.ParseMeshEndpoints(raw)
	if err != nil {
		return ParsedMeshEndpointSummary{}, err
	}
	var peerID string
	if parsed.Peer != nil {
		peerID = parsed.Peer.String()
	}
	return ParsedMeshEndpointSummary{
		PeerID:      peerID,
		PrimaryAddr: parsed.PrimaryAddr,
		Relay:       parsed.Relay,
		TailcatAddr: parsed.TailcatAddr,
		ExtraAddrs:  parsed.ExtraAddrs,
		Endpoints:   mesh.SortEndpoints(parsed.Endpoints),
	}, nil
}

// SupportedTransportProtocols returns the ordered list of supported mesh transport
// protocols ("quic" plus all registered stream-muxed fallback drivers).
func SupportedTransportProtocols(reg *mesh.DriverRegistry) []string {
	if reg == nil {
		reg = mesh.NewDefaultDriverRegistry()
	}
	drivers := reg.Drivers()
	protos := make([]string, 0, 1+len(drivers))
	protos = append(protos, "quic")
	seen := map[string]struct{}{"quic": {}}
	for _, d := range drivers {
		if d == nil {
			continue
		}
		name := strings.TrimSpace(d.Name())
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		protos = append(protos, name)
	}
	return protos
}

// PathManager returns the server's pathmgr.PathManager, lazily initializing it if needed.
func (s *Server) PathManager() *pathmgr.PathManager {
	s.pathManagerOnce.Do(func() {
		if s.pathManager == nil {
			s.pathManager = pathmgr.NewPathManager(pathmgr.ManagerConfig{})
		}
	})
	return s.pathManager
}

func (s *Server) transportDriverRegistry() *mesh.DriverRegistry {
	s.driverRegistryOnce.Do(func() {
		if s.driverRegistry == nil {
			s.driverRegistry = mesh.NewDefaultDriverRegistry()
		}
	})
	return s.driverRegistry
}

func mapLaneSnapshot(ls pathmgr.LaneSnapshot) TransportLaneStatus {
	return TransportLaneStatus{
		Lane:          ls.Lane,
		Active:        ls.Active,
		Class:         ls.Class,
		Addr:          ls.Addr,
		Score:         ls.Score,
		MTU:           ls.MTU,
		PMTUDState:    ls.PMTUDState,
		FlipFlopCount: ls.FlipFlopCount,
		BackoffMs:     ls.Backoff.Milliseconds(),
	}
}

// BuildMeshTransportDiagnostics constructs a multi-protocol transport snapshot
// combining PathManager telemetry, registered transport protocols, and optional
// parsed multi-protocol endpoint metadata when targetURI is non-empty.
func (s *Server) BuildMeshTransportDiagnostics(targetURI string) (MeshTransportDiagnostics, error) {
	snap := s.PathManager().Snapshot()
	peers := make([]TransportPeerStatus, 0, len(snap.Peers))
	for _, p := range snap.Peers {
		ps := TransportPeerStatus{
			PeerID:         p.PeerID,
			DualLaneActive: p.Bulk.Active && p.MediaActive,
			Bulk:           mapLaneSnapshot(p.Bulk),
		}
		if p.Media != nil {
			ms := mapLaneSnapshot(*p.Media)
			ps.Media = &ms
		}
		peers = append(peers, ps)
	}

	linkedPeers := 0
	if s.pebbleClient != nil {
		cached := s.pebbleClient.CachedMeshPeers()
		linkedPeers = len(cached)
		if len(peers) == 0 && len(cached) > 0 {
			for _, cp := range cached {
				pid := strings.TrimSpace(cp.PeerID)
				if pid == "" {
					pid = strings.TrimSpace(cp.ID)
				}
				peers = append(peers, TransportPeerStatus{
					PeerID: pid,
					Bulk: TransportLaneStatus{
						Lane:   pathmgr.LaneBulk,
						Active: cp.Online,
						Addr:   strings.TrimSpace(cp.HostURL),
					},
				})
			}
		}
	}

	diag := MeshTransportDiagnostics{
		SupportedProtocols:  SupportedTransportProtocols(s.transportDriverRegistry()),
		DualLaneSupported:   true,
		ActiveFallbackPaths: append([]string(nil), MeshFallbackPaths...),
		LinkedDaemonPeers:   linkedPeers,
		PowerState:          snap.PowerState,
		RebindCount:        snap.RebindCount,
		CacheEntries:       snap.CacheEntries,
		Peers:              peers,
		CapturedAt:         snap.CapturedAt,
	}

	if raw := strings.TrimSpace(targetURI); raw != "" {
		parsed, err := ParseMeshEndpointsSummary(raw)
		if err != nil {
			return MeshTransportDiagnostics{}, err
		}
		diag.ParsedTarget = &parsed
	}
	return diag, nil
}

func (s *Server) handleMeshTransportStatus(w http.ResponseWriter, r *http.Request) {
	targetURI := strings.TrimSpace(r.URL.Query().Get("uri"))
	diag, err := s.BuildMeshTransportDiagnostics(targetURI)
	if err != nil {
		writeCodeError(w, http.StatusBadRequest, "invalid_mesh_uri", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, diag)
}
