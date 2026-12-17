package server

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
)

const (
	defaultMeshPairingPort      = "7890"
	defaultMeshInviteTTLSeconds = 600
	maxMeshInviteTTLSeconds     = 3600
	defaultMeshInviteMaxUses    = 5
	maxMeshInviteMaxUses        = 20
	meshPeersFilename           = "mesh-peers.json"
)

// MeshInvite represents an active QR pairing invite issued by this host.
type MeshInvite struct {
	ID          string `json:"id"`
	EnrollToken string `json:"-"`
	URI         string `json:"uri"`
	HostURL     string `json:"hostUrl"`
	PeerID      string `json:"peerId"`
	Hostname    string `json:"hostname"`
	CreatedAt   string `json:"createdAt"`
	ExpiresAt   string `json:"expiresAt"`
	TTLSeconds  int    `json:"ttlSeconds"`
	MaxUses     int    `json:"maxUses"`
	UsedCount   int    `json:"usedCount"`

	createdAtTime time.Time
	expiresAtTime time.Time
}

// MeshPeer represents a paired client device or a live Pebble Mesh host peer.
type MeshPeer struct {
	ID               string `json:"id"`
	PeerID           string `json:"peerId"`
	DeviceName       string `json:"deviceName"`
	OS               string `json:"os,omitempty"`
	Arch             string `json:"arch,omitempty"`
	JoinedAt         string `json:"joinedAt"`
	LastSeenAt       string `json:"lastSeenAt"`
	Online           *bool  `json:"online,omitempty"`
	IsSelf           bool   `json:"isSelf,omitempty"`
	HostURL          string `json:"hostUrl,omitempty"`
	DesktopTarget    string `json:"desktopTarget,omitempty"`
	Source           string `json:"source,omitempty"`
	AllowPeerView    bool   `json:"allowPeerView,omitempty"`
	AllowPeerControl bool   `json:"allowPeerControl,omitempty"`
	SessionTokenHash string `json:"sessionTokenHash,omitempty"`
}

// MeshBootstrap is returned to a joining client after validating an invite token.
type MeshBootstrap struct {
	MeshID        string     `json:"meshId"`
	InviterPeerID string     `json:"inviterPeerId"`
	InviterName   string     `json:"inviterName"`
	HostURL       string     `json:"hostUrl"`
	SessionToken  string     `json:"sessionToken"`
	Role          string     `json:"role"`
	Peers         []MeshPeer `json:"peers"`
}

type persistedMeshPeers struct {
	Version int        `json:"version"`
	Peers   []MeshPeer `json:"peers"`
}

type meshPairingStore struct {
	mu             sync.RWMutex
	dataDir        string
	invites        map[string]*MeshInvite
	peers          map[string]*MeshPeer
	tokenHashIndex map[string]string
	peerIDIndex    map[string]string
	enforcedTokens atomic.Int64
	persistedEmpty bool
	dirEnsured     bool
	tmpSeq         atomic.Uint64

	// Optional overrides for deterministic testing.
	nowFn    func() time.Time
	lanIPsFn func() []net.IP
}

var meshPeersEncodePool = sync.Pool{
	New: func() any {
		buf := make([]byte, 0, 16*1024)
		return &buf
	},
}

func newMeshPairingStore(dataDir string) *meshPairingStore {
	st := &meshPairingStore{
		dataDir:        strings.TrimSpace(dataDir),
		invites:        make(map[string]*MeshInvite),
		peers:          make(map[string]*MeshPeer),
		tokenHashIndex: make(map[string]string),
		peerIDIndex:    make(map[string]string),
	}
	st.loadPeersBestEffort()
	return st
}

func (st *meshPairingStore) putPeerLocked(p *MeshPeer) {
	if p == nil || p.ID == "" {
		return
	}
	if old, ok := st.peers[p.ID]; ok && old != nil {
		if old.SessionTokenHash != "" {
			if st.tokenHashIndex[old.SessionTokenHash] == p.ID {
				delete(st.tokenHashIndex, old.SessionTokenHash)
			}
			st.enforcedTokens.Add(-1)
		}
		if old.PeerID != "" && st.peerIDIndex[old.PeerID] == p.ID {
			delete(st.peerIDIndex, old.PeerID)
		}
	}
	st.peers[p.ID] = p
	if p.SessionTokenHash != "" {
		st.tokenHashIndex[p.SessionTokenHash] = p.ID
		st.enforcedTokens.Add(1)
	}
	if p.PeerID != "" {
		st.peerIDIndex[p.PeerID] = p.ID
	}
	st.persistedEmpty = false
}

func (st *meshPairingStore) deletePeerLocked(id string) *MeshPeer {
	p, ok := st.peers[id]
	if !ok {
		return nil
	}
	delete(st.peers, id)
	if p != nil {
		if p.SessionTokenHash != "" {
			if st.tokenHashIndex[p.SessionTokenHash] == id {
				delete(st.tokenHashIndex, p.SessionTokenHash)
			}
			st.enforcedTokens.Add(-1)
		}
		if p.PeerID != "" && st.peerIDIndex[p.PeerID] == id {
			delete(st.peerIDIndex, p.PeerID)
		}
	}
	return p
}

func (st *meshPairingStore) rebuildIndexesLocked() {
	clear(st.tokenHashIndex)
	clear(st.peerIDIndex)
	var enforced int64
	for id, p := range st.peers {
		if p == nil {
			continue
		}
		if p.SessionTokenHash != "" {
			st.tokenHashIndex[p.SessionTokenHash] = id
			enforced++
		}
		if p.PeerID != "" {
			st.peerIDIndex[p.PeerID] = id
		}
	}
	st.enforcedTokens.Store(enforced)
}

func (st *meshPairingStore) now() time.Time {
	if st.nowFn != nil {
		return st.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (st *meshPairingStore) lanIPs() []net.IP {
	if st.lanIPsFn != nil {
		return st.lanIPsFn()
	}
	return mesh.CollectLANIPv4s()
}

func (st *meshPairingStore) peersFilePath() string {
	if st.dataDir == "" {
		return ""
	}
	return filepath.Join(st.dataDir, meshPeersFilename)
}

func (st *meshPairingStore) loadPeersBestEffort() {
	path := st.peersFilePath()
	if path == "" {
		st.persistedEmpty = true
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			st.persistedEmpty = true
		}
		return
	}
	var doc persistedMeshPeers
	if err := json.Unmarshal(raw, &doc); err != nil {
		return
	}
	for _, p := range doc.Peers {
		if strings.TrimSpace(p.ID) == "" {
			continue
		}
		cp := p
		st.putPeerLocked(&cp)
	}
	st.persistedEmpty = len(st.peers) == 0
}

func appendJSONString(b []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == '"' || c == '\\' || c >= 0x80 {
			encoded, err := json.Marshal(s)
			if err != nil {
				return append(b, `""`...)
			}
			return append(b, encoded...)
		}
	}
	b = append(b, '"')
	b = append(b, s...)
	b = append(b, '"')
	return b
}

func appendMeshPeerJSON(b []byte, p *MeshPeer) []byte {
	b = append(b, `{"id":`...)
	b = appendJSONString(b, p.ID)
	b = append(b, `,"peerId":`...)
	b = appendJSONString(b, p.PeerID)
	b = append(b, `,"deviceName":`...)
	b = appendJSONString(b, p.DeviceName)
	if p.OS != "" {
		b = append(b, `,"os":`...)
		b = appendJSONString(b, p.OS)
	}
	if p.Arch != "" {
		b = append(b, `,"arch":`...)
		b = appendJSONString(b, p.Arch)
	}
	b = append(b, `,"joinedAt":`...)
	b = appendJSONString(b, p.JoinedAt)
	b = append(b, `,"lastSeenAt":`...)
	b = appendJSONString(b, p.LastSeenAt)
	if p.Online != nil {
		b = append(b, `,"online":`...)
		b = strconv.AppendBool(b, *p.Online)
	}
	if p.IsSelf {
		b = append(b, `,"isSelf":true`...)
	}
	if p.HostURL != "" {
		b = append(b, `,"hostUrl":`...)
		b = appendJSONString(b, p.HostURL)
	}
	if p.DesktopTarget != "" {
		b = append(b, `,"desktopTarget":`...)
		b = appendJSONString(b, p.DesktopTarget)
	}
	if p.Source != "" {
		b = append(b, `,"source":`...)
		b = appendJSONString(b, p.Source)
	}
	if p.AllowPeerView {
		b = append(b, `,"allowPeerView":true`...)
	}
	if p.AllowPeerControl {
		b = append(b, `,"allowPeerControl":true`...)
	}
	if p.SessionTokenHash != "" {
		b = append(b, `,"sessionTokenHash":`...)
		b = appendJSONString(b, p.SessionTokenHash)
	}
	b = append(b, '}')
	return b
}

func appendPersistedPeersJSON(b []byte, peers map[string]*MeshPeer) []byte {
	b = append(b, `{"version":1,"peers":[`...)
	first := true
	for _, p := range peers {
		if p == nil {
			continue
		}
		if !first {
			b = append(b, ',')
		}
		first = false
		b = appendMeshPeerJSON(b, p)
	}
	b = append(b, "]}\n"...)
	return b
}

func (st *meshPairingStore) persistPeersLocked() error {
	path := st.peersFilePath()
	if path == "" {
		return nil
	}
	if len(st.peers) == 0 {
		if st.persistedEmpty {
			return nil
		}
		err := os.Remove(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		st.persistedEmpty = true
		return nil
	}

	dir := filepath.Dir(path)
	if !st.dirEnsured {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		st.dirEnsured = true
	}

	bufPtr := meshPeersEncodePool.Get().(*[]byte)
	data := appendPersistedPeersJSON((*bufPtr)[:0], st.peers)
	defer func() {
		if cap(data) <= 4<<20 {
			*bufPtr = data[:0]
			meshPeersEncodePool.Put(bufPtr)
		}
	}()

	tmpPath := filepath.Join(dir, ".mesh-peers-"+strconv.FormatUint(st.tmpSeq.Add(1), 10)+".tmp")
	tmp, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
				return mkErr
			}
			tmp, err = os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		}
		if err != nil {
			return err
		}
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	st.persistedEmpty = false
	return nil
}

func (st *meshPairingStore) pruneInvitesLocked(now time.Time) {
	for id, inv := range st.invites {
		if !now.Before(inv.expiresAtTime) || inv.UsedCount >= inv.MaxUses {
			delete(st.invites, id)
		}
	}
}

func (st *meshPairingStore) snapshotInvitesLocked() []MeshInvite {
	out := make([]MeshInvite, 0, len(st.invites))
	for _, inv := range st.invites {
		out = append(out, *inv)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].createdAtTime.Equal(out[j].createdAtTime) {
			return out[i].createdAtTime.After(out[j].createdAtTime)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (st *meshPairingStore) snapshotPeersForDiskLocked() []MeshPeer {
	out := make([]MeshPeer, 0, len(st.peers))
	for _, p := range st.peers {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].JoinedAt != out[j].JoinedAt {
			return out[i].JoinedAt > out[j].JoinedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (st *meshPairingStore) snapshotPeersLocked() []MeshPeer {
	out := st.snapshotPeersForDiskLocked()
	for i := range out {
		out[i].SessionTokenHash = ""
	}
	return out
}

func (st *meshPairingStore) hasEnforcedTokens() bool {
	if st == nil {
		return false
	}
	if st.enforcedTokens.Load() > 0 {
		return true
	}
	st.mu.RLock()
	defer st.mu.RUnlock()
	if len(st.peers) == 0 {
		return false
	}
	for _, p := range st.peers {
		if p != nil && strings.TrimSpace(p.SessionTokenHash) != "" {
			return true
		}
	}
	return false
}

func (st *meshPairingStore) validateSessionToken(token string) bool {
	candidate := hashSessionToken(token)
	return st.validateSessionTokenHash(candidate)
}

func (st *meshPairingStore) validateSessionTokenHash(candidate string) bool {
	if candidate == "" {
		return false
	}
	st.mu.RLock()
	key, _ := st.findPeerByTokenHashLocked(candidate)
	st.mu.RUnlock()
	return key != ""
}

func (st *meshPairingStore) findPeerByTokenHashLocked(candidate string) (string, *MeshPeer) {
	if candidate == "" {
		return "", nil
	}
	if id, ok := st.tokenHashIndex[candidate]; ok {
		if p := st.peers[id]; p != nil && subtle.ConstantTimeCompare([]byte(candidate), []byte(p.SessionTokenHash)) == 1 {
			return id, p
		}
	}
	if len(st.tokenHashIndex) < len(st.peers) {
		for k, p := range st.peers {
			if p == nil || p.SessionTokenHash == "" {
				continue
			}
			if subtle.ConstantTimeCompare([]byte(candidate), []byte(p.SessionTokenHash)) == 1 {
				return k, p
			}
		}
	}
	return "", nil
}

func (s *Server) resolveHostPort(r *http.Request) string {
	if addr := strings.TrimSpace(s.listenAddr); addr != "" {
		if _, port, err := net.SplitHostPort(addr); err == nil && strings.TrimSpace(port) != "" {
			return strings.TrimSpace(port)
		}
	}
	if r != nil && strings.TrimSpace(r.Host) != "" {
		if _, port, err := net.SplitHostPort(strings.TrimSpace(r.Host)); err == nil && strings.TrimSpace(port) != "" {
			return strings.TrimSpace(port)
		}
	}
	return defaultMeshPairingPort
}

func (s *Server) bestReachableHostURL(r *http.Request) string {
	port := s.resolveHostPort(r)
	for _, ip := range s.meshPairing.lanIPs() {
		if ip4 := ip.To4(); ip4 != nil && !ip4.IsLoopback() {
			return "http://" + net.JoinHostPort(ip4.String(), port)
		}
	}
	host := strings.TrimSpace(s.hostname)
	if h, _, err := net.SplitHostPort(host); err == nil && strings.TrimSpace(h) != "" {
		host = strings.TrimSpace(h)
	}
	if host == "" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func encodeQueryParam(v string) string {
	return strings.ReplaceAll(url.QueryEscape(v), "+", "%20")
}

// BuildMeshPairURI builds the Pebble-compatible QR pairing URI.
func BuildMeshPairURI(hostURL, enrollToken, peerID, hostname, inviteID string) string {
	return fmt.Sprintf(
		"pebble://pair?host=%s&token=%s&peer=%s&name=%s&invite=%s",
		encodeQueryParam(hostURL),
		encodeQueryParam(enrollToken),
		encodeQueryParam(peerID),
		encodeQueryParam(hostname),
		encodeQueryParam(inviteID),
	)
}

func (s *Server) handleMeshInvitesCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TTLSeconds int `json:"ttlSeconds"`
		MaxUses    int `json:"maxUses"`
	}
	if err := decodeJSON(r, &body, true); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	ttlSec := body.TTLSeconds
	if ttlSec <= 0 {
		ttlSec = defaultMeshInviteTTLSeconds
	}
	if ttlSec > maxMeshInviteTTLSeconds {
		ttlSec = maxMeshInviteTTLSeconds
	}

	maxUses := body.MaxUses
	if maxUses <= 0 {
		maxUses = defaultMeshInviteMaxUses
	}
	if maxUses > maxMeshInviteMaxUses {
		maxUses = maxMeshInviteMaxUses
	}

	idHex, err := mesh.RandomHexToken(8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate invite id")
		return
	}
	enrollToken, err := mesh.RandomHexToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate enroll token")
		return
	}

	inviteID := "inv_" + idHex
	hostURL := s.bestReachableHostURL(r)
	now := s.meshPairing.now()
	expiresAt := now.Add(time.Duration(ttlSec) * time.Second)
	uri := BuildMeshPairURI(hostURL, enrollToken, s.nodeID, s.hostname, inviteID)

	rec := &MeshInvite{
		ID:            inviteID,
		EnrollToken:   enrollToken,
		URI:           uri,
		HostURL:       hostURL,
		PeerID:        s.nodeID,
		Hostname:      s.hostname,
		CreatedAt:     now.Format(time.RFC3339),
		ExpiresAt:     expiresAt.Format(time.RFC3339),
		TTLSeconds:    ttlSec,
		MaxUses:       maxUses,
		UsedCount:     0,
		createdAtTime: now,
		expiresAtTime: expiresAt,
	}

	s.meshPairing.mu.Lock()
	s.meshPairing.pruneInvitesLocked(now)
	s.meshPairing.invites[rec.ID] = rec
	cp := *rec
	s.meshPairing.mu.Unlock()

	s.broadcastEvent("peers_updated", map[string]any{"reason": "invite_created", "inviteId": cp.ID})

	writeJSON(w, http.StatusCreated, map[string]any{
		"invite": cp,
	})
}

func (s *Server) handleMeshInviteDelete(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "invite id is required")
		return
	}

	s.meshPairing.mu.Lock()
	if _, ok := s.meshPairing.invites[id]; !ok {
		s.meshPairing.mu.Unlock()
		writeError(w, http.StatusNotFound, "invite not found")
		return
	}
	delete(s.meshPairing.invites, id)
	s.meshPairing.mu.Unlock()

	s.broadcastEvent("peers_updated", map[string]any{"reason": "invite_revoked", "inviteId": id})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
	})
}

func (s *Server) handleMeshInvitesList(w http.ResponseWriter, r *http.Request) {
	now := s.meshPairing.now()
	s.meshPairing.mu.Lock()
	s.meshPairing.pruneInvitesLocked(now)
	invites := s.meshPairing.snapshotInvitesLocked()
	peers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.Unlock()

	s.broadcastEvent("peers_updated", map[string]any{"reason": "peer_joined"})

	peers = s.mergePebbleMeshPeers(r.Context(), r, peers)

	writeJSON(w, http.StatusOK, map[string]any{
		"invites": invites,
		"peers":   peers,
	})
}

func (s *Server) handleMeshJoin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InviteID    string `json:"inviteId"`
		Token       string `json:"token"`
		EnrollToken string `json:"enrollToken"`
		DeviceName  string `json:"deviceName"`
		Name        string `json:"name"`
		OS          string `json:"os"`
		Arch        string `json:"arch"`
		PeerID      string `json:"peerId"`
	}
	if err := decodeJSON(r, &body, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	token := strings.TrimSpace(body.Token)
	if token == "" {
		token = strings.TrimSpace(body.EnrollToken)
	}
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "token is required",
			"code":  "invalid_token",
		})
		return
	}

	inviteID := strings.TrimSpace(body.InviteID)
	deviceName := strings.TrimSpace(body.DeviceName)
	if deviceName == "" {
		deviceName = strings.TrimSpace(body.Name)
	}
	if deviceName == "" {
		deviceName = "Paired Device"
	}
	if len(deviceName) > 128 {
		deviceName = deviceName[:128]
	}

	reqPeerID := strings.TrimSpace(body.PeerID)
	reqOS := strings.TrimSpace(body.OS)
	reqArch := strings.TrimSpace(body.Arch)

	sessionToken, err := mesh.RandomHexToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate session token")
		return
	}
	newPeerHex, err := mesh.RandomHexToken(8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate peer id")
		return
	}

	now := s.meshPairing.now()
	nowStr := now.Format(time.RFC3339)

	s.meshPairing.mu.Lock()
	var matched *MeshInvite
	if inviteID != "" {
		matched = s.meshPairing.invites[inviteID]
		if matched == nil {
			s.meshPairing.mu.Unlock()
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "invite not found",
				"code":  "invalid_or_expired_invite",
			})
			return
		}
		if !now.Before(matched.expiresAtTime) {
			delete(s.meshPairing.invites, matched.ID)
			s.meshPairing.mu.Unlock()
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "invite has expired",
				"code":  "invite_expired",
			})
			return
		}
		if matched.UsedCount >= matched.MaxUses {
			s.meshPairing.mu.Unlock()
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "invite max uses exhausted",
				"code":  "invite_exhausted",
			})
			return
		}
		if subtle.ConstantTimeCompare([]byte(token), []byte(matched.EnrollToken)) != 1 {
			s.meshPairing.mu.Unlock()
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "invalid invite token",
				"code":  "invalid_token",
			})
			return
		}
	} else {
		s.meshPairing.pruneInvitesLocked(now)
		for _, inv := range s.meshPairing.invites {
			if subtle.ConstantTimeCompare([]byte(token), []byte(inv.EnrollToken)) == 1 {
				matched = inv
				break
			}
		}
		if matched == nil {
			s.meshPairing.mu.Unlock()
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "invite is invalid, expired, or exhausted",
				"code":  "invalid_or_expired_invite",
			})
			return
		}
	}

	matched.UsedCount++
	hostURL := matched.HostURL

	var existing *MeshPeer
	if reqPeerID != "" {
		if id, ok := s.meshPairing.peerIDIndex[reqPeerID]; ok {
			existing = s.meshPairing.peers[id]
		} else {
			for _, p := range s.meshPairing.peers {
				if p.PeerID == reqPeerID {
					existing = p
					break
				}
			}
		}
	}

	sessionTokenHash := hashSessionToken(sessionToken)

	var prevCopy *MeshPeer
	var createdID string
	if existing != nil {
		cp := *existing
		prevCopy = &cp
		updated := *existing
		updated.DeviceName = deviceName
		updated.OS = reqOS
		updated.Arch = reqArch
		updated.LastSeenAt = nowStr
		updated.SessionTokenHash = sessionTokenHash
		s.meshPairing.putPeerLocked(&updated)
	} else {
		createdID = "peer_" + newPeerHex
		peerID := reqPeerID
		if peerID == "" {
			peerID = createdID
		}
		s.meshPairing.putPeerLocked(&MeshPeer{
			ID:               createdID,
			PeerID:           peerID,
			DeviceName:       deviceName,
			OS:               reqOS,
			Arch:             reqArch,
			JoinedAt:         nowStr,
			LastSeenAt:       nowStr,
			SessionTokenHash: sessionTokenHash,
		})
	}

	if err := s.meshPairing.persistPeersLocked(); err != nil {
		// Roll back in-memory mutations if persistence fails.
		matched.UsedCount--
		if prevCopy != nil {
			s.meshPairing.putPeerLocked(prevCopy)
		} else if createdID != "" {
			s.meshPairing.deletePeerLocked(createdID)
		}
		s.meshPairing.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "failed to persist paired peers")
		return
	}

	peers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.Unlock()

	s.broadcastEvent("peers_updated", map[string]any{"reason": "peer_joined"})

	peers = s.mergePebbleMeshPeers(r.Context(), r, peers)

	if hostURL == "" {
		hostURL = s.bestReachableHostURL(r)
	}
	meshID := mesh.MeshIDFromSeed(s.nodeID)
	if meshID == "" {
		meshID = mesh.MeshIDFromSeed(s.hostname)
	}

	bootstrap := MeshBootstrap{
		MeshID:        meshID,
		InviterPeerID: s.nodeID,
		InviterName:   s.hostname,
		HostURL:       hostURL,
		SessionToken:  sessionToken,
		Role:          "client",
		Peers:         peers,
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"bootstrap": bootstrap,
	})
}

func (s *Server) handleMeshPeersList(w http.ResponseWriter, r *http.Request) {
	s.meshPairing.mu.RLock()
	peers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.RUnlock()

	s.broadcastEvent("peers_updated", map[string]any{"reason": "peer_joined"})

	peers = s.mergePebbleMeshPeers(r.Context(), r, peers)

	writeJSON(w, http.StatusOK, map[string]any{
		"peers": peers,
	})
}

func (s *Server) mergePebbleMeshPeers(ctx context.Context, r *http.Request, localPeers []MeshPeer) []MeshPeer {
	if s.pebbleClient == nil {
		return localPeers
	}
	pebblePeers, err := s.pebbleClient.FetchMeshPeers(ctx)
	if err != nil || len(pebblePeers) == 0 {
		return localPeers
	}

	localByID := make(map[string]MeshPeer, len(localPeers))
	localByPeerID := make(map[string]MeshPeer, len(localPeers))
	for _, lp := range localPeers {
		if lp.ID != "" {
			localByID[lp.ID] = lp
		}
		if lp.PeerID != "" {
			localByPeerID[lp.PeerID] = lp
		}
	}

	nowStr := s.meshPairing.now().Format(time.RFC3339)
	seenID := make(map[string]struct{}, len(pebblePeers)+len(localPeers))
	seenPeerID := make(map[string]struct{}, len(pebblePeers)+len(localPeers))
	merged := make([]MeshPeer, 0, len(pebblePeers)+len(localPeers))

	for _, pp := range pebblePeers {
		if pp.ID != "" {
			if _, dup := seenID[pp.ID]; dup {
				continue
			}
		}
		if pp.PeerID != "" {
			if _, dup := seenPeerID[pp.PeerID]; dup {
				continue
			}
		}

		online := pp.Online
		hostURL := pp.HostURL
		if pp.IsSelf {
			hostURL = s.bestReachableHostURL(r)
		}
		lastSeen := pp.LastSeenAt
		if lastSeen == "" {
			lastSeen = nowStr
		}
		joinedAt := lastSeen
		if existing, ok := localByID[pp.ID]; ok && existing.JoinedAt != "" {
			joinedAt = existing.JoinedAt
		} else if existing, ok := localByPeerID[pp.PeerID]; ok && existing.JoinedAt != "" {
			joinedAt = existing.JoinedAt
		}
		source := pp.Source
		if source == "" {
			source = "pebble-mesh"
		}

		merged = append(merged, MeshPeer{
			ID:               pp.ID,
			PeerID:           pp.PeerID,
			DeviceName:       pp.DeviceName,
			OS:               pp.OS,
			Arch:             pp.Arch,
			JoinedAt:         joinedAt,
			LastSeenAt:       lastSeen,
			Online:           &online,
			IsSelf:           pp.IsSelf,
			HostURL:          hostURL,
			DesktopTarget:    pp.DesktopTarget,
			Source:           source,
			AllowPeerView:    pp.AllowPeerView,
			AllowPeerControl: pp.AllowPeerControl,
		})
		if pp.ID != "" {
			seenID[pp.ID] = struct{}{}
		}
		if pp.PeerID != "" {
			seenPeerID[pp.PeerID] = struct{}{}
		}
	}

	for _, lp := range localPeers {
		if lp.ID != "" {
			if _, dup := seenID[lp.ID]; dup {
				continue
			}
		}
		if lp.PeerID != "" {
			if _, dup := seenPeerID[lp.PeerID]; dup {
				continue
			}
		}
		merged = append(merged, lp)
		if lp.ID != "" {
			seenID[lp.ID] = struct{}{}
		}
		if lp.PeerID != "" {
			seenPeerID[lp.PeerID] = struct{}{}
		}
	}

	return merged
}

func (s *Server) handleMeshPeerDelete(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "peer id is required")
		return
	}

	s.meshPairing.mu.Lock()
	targetKey := ""
	var removed *MeshPeer
	if p, ok := s.meshPairing.peers[id]; ok {
		targetKey = id
		removed = p
	} else if mappedID, ok := s.meshPairing.peerIDIndex[id]; ok {
		if p, exists := s.meshPairing.peers[mappedID]; exists {
			targetKey = mappedID
			removed = p
		}
	} else {
		for k, p := range s.meshPairing.peers {
			if p.PeerID == id {
				targetKey = k
				removed = p
				break
			}
		}
	}
	if removed == nil {
		s.meshPairing.mu.Unlock()
		writeError(w, http.StatusNotFound, errors.New("peer not found").Error())
		return
	}

	s.meshPairing.deletePeerLocked(targetKey)
	if err := s.meshPairing.persistPeersLocked(); err != nil {
		s.meshPairing.putPeerLocked(removed)
		s.meshPairing.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "failed to persist paired peers")
		return
	}
	s.meshPairing.mu.Unlock()

	s.broadcastEvent("peers_updated", map[string]any{"reason": "peer_revoked", "peerId": targetKey})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
	})
}

var (
	leaveBodyEmptyObj     = []byte(`{}`)
	leaveBodyScopeNetwork = []byte(`{"scope":"network"}`)
	leaveBodyScopeSelf    = []byte(`{"scope":"self"}`)
)

func decodeMeshLeaveScope(r *http.Request) (string, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return "network", nil
	}
	defer r.Body.Close()

	var stackBuf [256]byte
	n, err := io.ReadFull(io.LimitReader(r.Body, 2<<20), stackBuf[:])
	if err == io.EOF {
		return "network", nil
	}
	if err != nil && err != io.ErrUnexpectedEOF {
		return "", err
	}

	var raw []byte
	if err == io.ErrUnexpectedEOF {
		raw = bytes.TrimSpace(stackBuf[:n])
	} else {
		rest, readErr := io.ReadAll(io.LimitReader(r.Body, (2<<20)-int64(n)))
		if readErr != nil {
			return "", readErr
		}
		combined := make([]byte, n+len(rest))
		copy(combined, stackBuf[:n])
		copy(combined[n:], rest)
		raw = bytes.TrimSpace(combined)
	}

	if len(raw) == 0 || bytes.Equal(raw, leaveBodyEmptyObj) || bytes.Equal(raw, leaveBodyScopeNetwork) {
		return "network", nil
	}
	if bytes.Equal(raw, leaveBodyScopeSelf) {
		return "self", nil
	}

	var body struct {
		Scope string `json:"scope"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", err
	}
	scope := strings.ToLower(strings.TrimSpace(body.Scope))
	if scope == "" {
		scope = "network"
	}
	return scope, nil
}

func writeMeshLeaveResponse(w http.ResponseWriter, scope string, clearedPeers, clearedInvites, disconnectedStreams int, leftAt string) {
	var buf [256]byte
	b := buf[:0]
	b = append(b, `{"ok":true,"scope":"`...)
	b = append(b, scope...)
	b = append(b, `","clearedPeers":`...)
	b = strconv.AppendInt(b, int64(clearedPeers), 10)
	b = append(b, `,"clearedInvites":`...)
	b = strconv.AppendInt(b, int64(clearedInvites), 10)
	b = append(b, `,"disconnectedStreams":`...)
	b = strconv.AppendInt(b, int64(disconnectedStreams), 10)
	b = append(b, `,"leftAt":"`...)
	b = append(b, leftAt...)
	b = append(b, "\"}\n"...)

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (s *Server) handleMeshLeave(w http.ResponseWriter, r *http.Request) {
	isLoopback := isLoopbackRemoteAddr(r.RemoteAddr)
	tokenHash, hasVerified := r.Context().Value(verifiedTokenHashCtxKey{}).(string)
	if !isLoopback && !hasVerified {
		tokenHash = hashSessionToken(extractRequestToken(r))
		if !s.meshPairing.validateSessionTokenHash(tokenHash) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "authentication required to leave network",
				"code":  "unauthorized",
			})
			return
		}
	}

	scope, err := decodeMeshLeaveScope(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "invalid json body",
			"code":  "invalid_json",
		})
		return
	}
	if scope != "network" && scope != "self" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "invalid scope: must be network or self",
			"code":  "invalid_scope",
		})
		return
	}

	var timeBuf [32]byte
	nowStr := string(s.meshPairing.now().AppendFormat(timeBuf[:0], time.RFC3339))

	if scope == "self" {
		if tokenHash == "" {
			tokenHash = hashSessionToken(extractRequestToken(r))
		}
		if tokenHash == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "session token required for self leave",
				"code":  "session_token_required",
			})
			return
		}
		s.meshPairing.mu.Lock()
		targetKey, removed := s.meshPairing.findPeerByTokenHashLocked(tokenHash)
		if targetKey == "" || removed == nil {
			s.meshPairing.mu.Unlock()
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "session token required for self leave",
				"code":  "session_token_required",
			})
			return
		}
		s.meshPairing.deletePeerLocked(targetKey)
		if err := s.meshPairing.persistPeersLocked(); err != nil {
			s.meshPairing.putPeerLocked(removed)
			s.meshPairing.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to persist paired peers")
			return
		}
		s.meshPairing.mu.Unlock()

		if s.events != nil && s.events.subCount.Load() > 0 {
			var evBuf [128]byte
			evPayload := evBuf[:0]
			evPayload = append(evPayload, `{"reason":"peer_left","peerId":`...)
			evPayload = appendJSONString(evPayload, targetKey)
			evPayload = append(evPayload, '}')
			s.broadcastRawEvent("peers_updated", evPayload)
		}

		writeMeshLeaveResponse(w, "self", 1, 0, 0, nowStr)
		return
	}

	// Full mesh network teardown: clear all paired peers, active invites, and persisted membership state.
	var clearedPeers, clearedInvites int
	s.meshPairing.mu.Lock()
	clearedPeers = len(s.meshPairing.peers)
	clearedInvites = len(s.meshPairing.invites)
	if clearedPeers > 0 || clearedInvites > 0 || !s.meshPairing.persistedEmpty {
		prevPeers := s.meshPairing.peers
		prevInvites := s.meshPairing.invites
		prevPersistedEmpty := s.meshPairing.persistedEmpty

		if clearedPeers > 0 {
			s.meshPairing.peers = make(map[string]*MeshPeer)
			clear(s.meshPairing.tokenHashIndex)
			clear(s.meshPairing.peerIDIndex)
			s.meshPairing.enforcedTokens.Store(0)
		}
		if clearedInvites > 0 {
			s.meshPairing.invites = make(map[string]*MeshInvite)
		}
		if err := s.meshPairing.persistPeersLocked(); err != nil {
			s.meshPairing.peers = prevPeers
			s.meshPairing.invites = prevInvites
			s.meshPairing.persistedEmpty = prevPersistedEmpty
			s.meshPairing.rebuildIndexesLocked()
			s.meshPairing.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to clear persisted network state")
			return
		}
	}
	s.meshPairing.mu.Unlock()

	s.clearFrameCache()
	disconnectedStreams := s.disconnectActiveStreams()
	var sseDisconnected int
	if s.events != nil && s.events.subCount.Load() > 0 {
		var evBuf [96]byte
		evPayload := evBuf[:0]
		evPayload = append(evPayload, `{"reason":"network_left","leftAt":"`...)
		evPayload = append(evPayload, nowStr...)
		evPayload = append(evPayload, `"}`...)
		sseDisconnected = s.broadcastRawEventAndDisconnect("mesh_left", evPayload)
	}

	writeMeshLeaveResponse(w, "network", clearedPeers, clearedInvites, disconnectedStreams+sseDisconnected, nowStr)
}
