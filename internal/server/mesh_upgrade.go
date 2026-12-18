package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/mesh/upgrade"
	"github.com/jarvisluk/pebble-kit/paths"
)

func (s *Server) ensureMeshUpgradeReady() (*upgrade.Migrator, *upgrade.PeerCardStore, error) {
	s.meshUpgradeOnce.Do(func() {
		dir := strings.TrimSpace(s.dataDir)
		if dir == "" {
			dir = paths.PebbleRemoteDesktopDataDir()
		}
		m := upgrade.NewMigrator(dir)
		// Run idempotent schema migration with backup of mesh-peers.json.
		_, _ = m.Run("", []string{filepath.Join(dir, "mesh-peers.json")})
		store, err := upgrade.NewPeerCardStore(dir)
		s.meshMigrator = m
		s.peerCardStore = store
		s.meshUpgradeInitErr = err
	})
	return s.meshMigrator, s.peerCardStore, s.meshUpgradeInitErr
}

func (s *Server) isTrustedPeerID(peerID string) bool {
	target := strings.ToLower(strings.TrimSpace(peerID))
	if target == "" {
		return false
	}
	if s.dataDir != "" {
		if id, err := mesh.LoadIdentity(mesh.IdentityPath(s.dataDir)); err == nil && id != nil {
			if strings.EqualFold(id.PeerID.String(), target) {
				return true
			}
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

func (s *Server) buildLocalPeerCard() *upgrade.PeerCard {
	dir := strings.TrimSpace(s.dataDir)
	if dir == "" {
		return nil
	}
	id, err := mesh.LoadIdentity(mesh.IdentityPath(dir))
	if err != nil || id == nil {
		return nil
	}
	port, _ := strconv.Atoi(strings.TrimSpace(s.listenPort))
	var endpoints []string
	if s.listenAddr != "" {
		endpoints = append(endpoints, s.listenAddr)
	}
	card, err := upgrade.BuildPeerCardFromIdentity(id, upgrade.PeerCardBuildOptions{
		DeviceName: s.hostname,
		CardSeq:    1,
		ListenPort: port,
		Endpoints:  endpoints,
	})
	if err != nil {
		return nil
	}
	return &card
}

func (s *Server) handleMeshUpgradeStatus(w http.ResponseWriter, _ *http.Request) {
	migrator, store, err := s.ensureMeshUpgradeReady()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "failed to initialize mesh upgrade state",
			"code":  "mesh_upgrade_init_failed",
		})
		return
	}
	state, err := migrator.LoadState()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "failed to load mesh migration state",
			"code":  "mesh_upgrade_state_failed",
		})
		return
	}

	var peerURLs []string
	if s.meshPairing != nil {
		s.meshPairing.mu.RLock()
		for _, p := range s.meshPairing.peers {
			if p != nil && strings.TrimSpace(p.HostURL) != "" {
				peerURLs = append(peerURLs, p.HostURL)
			}
		}
		s.meshPairing.mu.RUnlock()
	}

	report := upgrade.BuildUpgradeStatusReport(upgrade.StatusReportOptions{
		App:        paths.AppPebbleRemoteDesktop,
		State:      state,
		Resolution: paths.ResolveCanonicalPebbleDir(),
		PeerURLs:   peerURLs,
		PeerCards:  store.List(),
		LocalCard:  s.buildLocalPeerCard(),
	})
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleMeshPeerCard(w http.ResponseWriter, r *http.Request) {
	_, store, err := s.ensureMeshUpgradeReady()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "failed to initialize peer card store",
			"code":  "mesh_peercard_init_failed",
		})
		return
	}

	var card upgrade.PeerCard
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&card); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "invalid peer card JSON payload",
			"code":  "invalid_peer_card_json",
		})
		return
	}

	updated, canonicalURL, err := store.Apply(card, s.isTrustedPeerID)
	if err != nil {
		status := http.StatusBadRequest
		code := "invalid_peer_card"
		switch {
		case errors.Is(err, upgrade.ErrUntrustedPeerCard):
			status = http.StatusForbidden
			code = "untrusted_peer_card"
		case errors.Is(err, upgrade.ErrStalePeerCard):
			status = http.StatusConflict
			code = "stale_peer_card"
		case errors.Is(err, upgrade.ErrSecurityDowngrade):
			status = http.StatusConflict
			code = "security_downgrade_rejected"
		case errors.Is(err, upgrade.ErrProtocolDowngrade):
			status = http.StatusConflict
			code = "protocol_downgrade_rejected"
		case errors.Is(err, upgrade.ErrBadCardSignature):
			status = http.StatusBadRequest
			code = "invalid_peer_card_signature"
		}
		writeJSON(w, status, map[string]any{
			"error": err.Error(),
			"code":  code,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"updated":      updated,
		"peerId":       strings.ToLower(strings.TrimSpace(card.PeerID)),
		"cardSeq":      card.CardSeq,
		"canonicalUrl": canonicalURL,
	})
}
