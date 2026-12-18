package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/mesh/upgrade"
	"github.com/jarvisluk/pebble-kit/paths"
)

const meshUpgradeStatusCacheTTL = 2 * time.Second

type cachedMeshUpgradeStatusPayload struct {
	jsonBytes     []byte
	contentLength []string
	expiresAt     int64
	peersVersion  uint64
}

func (s *Server) ensureMeshUpgradeReady() (*upgrade.Migrator, *upgrade.PeerCardStore, error) {
	s.meshUpgradeOnce.Do(func() {
		dir := strings.TrimSpace(s.dataDir)
		if dir == "" {
			dir = paths.PebbleRemoteDesktopDataDir()
		}
		m := upgrade.NewMigrator(dir)
		_, _ = m.Run("", []string{filepath.Join(dir, "mesh-peers.json")})
		store, err := upgrade.NewPeerCardStore(dir)
		s.meshMigrator, s.peerCardStore, s.meshUpgradeInitErr = m, store, err
	})
	return s.meshMigrator, s.peerCardStore, s.meshUpgradeInitErr
}

func (s *Server) loadLocalIdentity() (*mesh.Identity, error) {
	id, err := mesh.LoadIdentity(mesh.IdentityPath(strings.TrimSpace(s.dataDir)))
	if err == nil && id != nil {
		pid := id.PeerID.String()
		s.meshLocalPeerID.Store(&pid)
	}
	return id, err
}

func (s *Server) isTrustedPeerID(peerID string) bool {
	target := strings.ToLower(strings.TrimSpace(peerID))
	if target == "" {
		return false
	}
	if p := s.meshLocalPeerID.Load(); p != nil {
		if strings.EqualFold(*p, target) {
			return true
		}
	} else if strings.TrimSpace(s.dataDir) != "" {
		if id, err := s.loadLocalIdentity(); err == nil && id != nil && strings.EqualFold(id.PeerID.String(), target) {
			return true
		}
	}
	if s.meshPairing == nil {
		return false
	}
	s.meshPairing.mu.RLock()
	defer s.meshPairing.mu.RUnlock()
	if _, ok := s.meshPairing.peerIDs[target]; ok {
		return true
	}
	for _, p := range s.meshPairing.peers {
		if p != nil && strings.EqualFold(strings.TrimSpace(p.PeerID), target) {
			return true
		}
	}
	return false
}

func (s *Server) localPeerCard() *upgrade.PeerCard {
	if strings.TrimSpace(s.dataDir) == "" {
		return nil
	}
	port, _ := strconv.Atoi(strings.TrimSpace(s.listenPort))
	var endpoints []string
	if s.listenAddr != "" {
		endpoints = []string{s.listenAddr}
	}
	var peerID string
	if p := s.meshLocalPeerID.Load(); p != nil {
		peerID = *p
	}
	card, err := s.meshLocalCardCache.GetOrLoad(peerID, upgrade.PeerCardBuildOptions{
		DeviceName: s.hostname, CardSeq: 1, ListenPort: port, Endpoints: endpoints,
	}, s.loadLocalIdentity)
	if err != nil {
		return nil
	}
	return &card
}

func (s *Server) handleMeshUpgradeStatus(w http.ResponseWriter, _ *http.Request) {
	var peersVer uint64
	if s.meshPairing != nil {
		peersVer = s.meshPairing.peersVersion.Load()
	}
	if snap := s.meshUpgradeStatusCache.Load(); snap != nil && snap.peersVersion == peersVer && time.Now().UnixNano() < snap.expiresAt {
		writePreEncodedJSONWithLength(w, http.StatusOK, snap.jsonBytes, snap.contentLength)
		return
	}

	migrator, store, err := s.ensureMeshUpgradeReady()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to initialize mesh upgrade state", "code": "mesh_upgrade_init_failed"})
		return
	}
	state, err := migrator.LoadState()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to load mesh migration state", "code": "mesh_upgrade_state_failed"})
		return
	}

	var peerURLs []string
	if s.meshPairing != nil {
		s.meshPairing.mu.RLock()
		peersVer = s.meshPairing.peersVersion.Load()
		for _, p := range s.meshPairing.peers {
			if p != nil && strings.TrimSpace(p.HostURL) != "" {
				peerURLs = append(peerURLs, p.HostURL)
			}
		}
		s.meshPairing.mu.RUnlock()
	}

	raw, err := json.Marshal(upgrade.BuildUpgradeStatusReport(upgrade.StatusReportOptions{
		App:        paths.AppPebbleRemoteDesktop,
		State:      state,
		Resolution: paths.ResolveCanonicalPebbleDir(),
		PeerURLs:   peerURLs,
		PeerCards:  store.List(),
		LocalCard:  s.localPeerCard(),
	}))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to encode mesh upgrade status", "code": "mesh_upgrade_encode_failed"})
		return
	}
	cl := contentLengthHeader(len(raw))
	s.meshUpgradeStatusCache.Store(&cachedMeshUpgradeStatusPayload{
		jsonBytes: raw, contentLength: cl, expiresAt: time.Now().Add(meshUpgradeStatusCacheTTL).UnixNano(), peersVersion: peersVer,
	})
	writePreEncodedJSONWithLength(w, http.StatusOK, raw, cl)
}

func (s *Server) handleMeshPeerCard(w http.ResponseWriter, r *http.Request) {
	_, store, err := s.ensureMeshUpgradeReady()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to initialize peer card store", "code": "mesh_peercard_init_failed"})
		return
	}
	var card upgrade.PeerCard
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&card); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid peer card JSON payload", "code": "invalid_peer_card_json"})
		return
	}
	updated, canonicalURL, err := store.Apply(card, s.isTrustedPeerID)
	if err != nil {
		status, code := upgrade.HTTPStatusForError(err)
		writeJSON(w, status, map[string]any{"error": err.Error(), "code": code})
		return
	}
	s.meshUpgradeStatusCache.Store(nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "updated": updated, "peerId": strings.ToLower(strings.TrimSpace(card.PeerID)), "cardSeq": card.CardSeq, "canonicalUrl": canonicalURL,
	})
}
