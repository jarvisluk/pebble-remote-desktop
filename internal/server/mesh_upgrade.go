package server

import (
	"encoding/json"
	"errors"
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
	jsonBytes        []byte
	contentLength    []string
	expiresAt        int64
	peersVersion     uint64
	peerCardsVersion uint64
}

var errMeshUpgradeDataDirRequired = errors.New("mesh upgrade state requires a configured data directory")

func (s *Server) ensureMeshUpgradeReady() (*upgrade.Migrator, *upgrade.PeerCardStore, error) {
	s.meshUpgradeOnce.Do(func() {
		dir := trimASCIIWhitespace(s.dataDir)
		if dir == "" {
			s.meshUpgradeInitErr = errMeshUpgradeDataDirRequired
			return
		}
		m := upgrade.NewMigrator(dir)
		if _, err := m.Run("", []string{filepath.Join(dir, "mesh-peers.json")}); err != nil {
			s.meshMigrator, s.meshUpgradeInitErr = m, err
			return
		}
		store, err := upgrade.NewPeerCardStore(dir)
		s.meshMigrator, s.peerCardStore, s.meshUpgradeInitErr = m, store, err
	})
	return s.meshMigrator, s.peerCardStore, s.meshUpgradeInitErr
}

func (s *Server) loadLocalIdentity() (*mesh.Identity, error) {
	id, err := mesh.LoadIdentity(mesh.IdentityPath(trimASCIIWhitespace(s.dataDir)))
	if err == nil && id != nil {
		pid := id.PeerID.String()
		s.meshLocalPeerID.Store(&pid)
	}
	return id, err
}

func (s *Server) isTrustedPeerID(peerID string) bool {
	target := trimASCIIWhitespace(peerID)
	if target == "" {
		return false
	}
	if p := s.meshLocalPeerID.Load(); p != nil {
		if *p == target || strings.EqualFold(*p, target) {
			return true
		}
	} else if trimASCIIWhitespace(s.dataDir) != "" {
		if id, err := s.loadLocalIdentity(); err == nil && id != nil && strings.EqualFold(id.PeerID.String(), target) {
			return true
		}
	}
	if s.meshPairing == nil {
		return false
	}
	s.meshPairing.mu.RLock()
	defer s.meshPairing.mu.RUnlock()
	if _, ok := s.meshPairing.peerIDIndex[target]; ok {
		return true
	}
	if _, ok := s.meshPairing.peerIDs[target]; ok {
		return true
	}
	targetLower := asciiLowerIfNeeded(target)
	if targetLower != target {
		if _, ok := s.meshPairing.peerIDs[targetLower]; ok {
			return true
		}
	}
	for _, p := range s.meshPairing.peers {
		if p != nil && strings.EqualFold(trimASCIIWhitespace(p.PeerID), targetLower) {
			return true
		}
	}
	return false
}

func (s *Server) localPeerCard() *upgrade.PeerCard {
	if trimASCIIWhitespace(s.dataDir) == "" {
		return nil
	}
	port, _ := strconv.Atoi(trimASCIIWhitespace(s.listenPort))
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

func appendMeshPeerCardResponseJSON(dst []byte, updated bool, peerID string, cardSeq uint64, canonicalURL string) []byte {
	dst = append(dst, `{"ok":true,"updated":`...)
	dst = strconv.AppendBool(dst, updated)
	dst = append(dst, `,"peerId":`...)
	dst = appendJSONString(dst, peerID)
	dst = append(dst, `,"cardSeq":`...)
	dst = strconv.AppendUint(dst, cardSeq, 10)
	dst = append(dst, `,"canonicalUrl":`...)
	dst = appendJSONString(dst, canonicalURL)
	dst = append(dst, "}\n"...)
	return dst
}

func (s *Server) handleMeshUpgradeStatus(w http.ResponseWriter, _ *http.Request) {
	var peersVer uint64
	if s.meshPairing != nil {
		peersVer = s.meshPairing.peersVersion.Load()
	}
	cardsVer := s.peerCardsVersion.Load()
	if snap := s.meshUpgradeStatusCache.Load(); snap != nil &&
		snap.peersVersion == peersVer &&
		snap.peerCardsVersion == cardsVer &&
		time.Now().UnixNano() < snap.expiresAt {
		writePreEncodedJSONWithLength(w, http.StatusOK, snap.jsonBytes, snap.contentLength)
		return
	}

	migrator, store, err := s.ensureMeshUpgradeReady()
	if err != nil {
		writeCodeError(w, http.StatusInternalServerError, "mesh_upgrade_init_failed", "failed to initialize mesh upgrade state")
		return
	}

	state, err := migrator.LoadState()
	if err != nil {
		writeCodeError(w, http.StatusInternalServerError, "mesh_upgrade_state_failed", "failed to load mesh migration state")
		return
	}

	var peerURLs []string
	if s.meshPairing != nil {
		s.meshPairing.mu.RLock()
		if len(s.meshPairing.peers) > 0 {
			peerURLs = make([]string, 0, len(s.meshPairing.peers))
			for _, p := range s.meshPairing.peers {
				if p != nil && trimASCIIWhitespace(p.HostURL) != "" {
					peerURLs = append(peerURLs, p.HostURL)
				}
			}
		}
		peersVer = s.meshPairing.peersVersion.Load()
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
		writeCodeError(w, http.StatusInternalServerError, "mesh_upgrade_encode_failed", "failed to encode mesh upgrade status")
		return
	}
	raw = append(raw, '\n')
	cl := contentLengthHeader(len(raw))
	s.meshUpgradeStatusCache.Store(&cachedMeshUpgradeStatusPayload{
		jsonBytes:        raw,
		contentLength:    cl,
		expiresAt:        time.Now().Add(meshUpgradeStatusCacheTTL).UnixNano(),
		peersVersion:     peersVer,
		peerCardsVersion: cardsVer,
	})
	writePreEncodedJSONWithLength(w, http.StatusOK, raw, cl)
}

func (s *Server) handleMeshPeerCard(w http.ResponseWriter, r *http.Request) {
	_, store, err := s.ensureMeshUpgradeReady()
	if err != nil {
		writeCodeError(w, http.StatusInternalServerError, "mesh_peercard_init_failed", "failed to initialize peer card store")
		return
	}
	var card upgrade.PeerCard
	if err := decodeJSON(r, &card, false); err != nil {
		writeCodeError(w, http.StatusBadRequest, "invalid_peer_card_json", "invalid peer card JSON payload")
		return
	}
	updated, canonicalURL, err := store.Apply(card, s.isTrustedPeerID)
	if err != nil {
		status, code := upgrade.HTTPStatusForError(err)
		writeCodeError(w, status, code, err.Error())
		return
	}
	if updated {
		s.peerCardsVersion.Add(1)
	}
	s.meshUpgradeStatusCache.Store(nil)

	peerIDLower := asciiLowerIfNeeded(trimASCIIWhitespace(card.PeerID))
	bp := errorBufPool.Get().(*[]byte)
	b := appendMeshPeerCardResponseJSON((*bp)[:0], updated, peerIDLower, card.CardSeq, canonicalURL)
	writePreEncodedJSON(w, http.StatusOK, b)
	if cap(b) <= 4096 {
		*bp = b[:0]
		errorBufPool.Put(bp)
	}
}
