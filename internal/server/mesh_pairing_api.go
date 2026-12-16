package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
)

const (
	defaultMeshPairingPort      = "7890"
	defaultMeshInviteTTLSeconds = 120
	maxMeshInviteTTLSeconds     = 3600
	defaultMeshInviteMaxUses    = 1
	maxMeshInviteMaxUses        = 20
	meshPeersFilename           = "mesh-peers.json"

	pendingJoinRequestTTL    = 90 * time.Second
	resolvedJoinRetainTTL    = 5 * time.Minute
	joinPollNonceHeader      = "X-Pebble-Join-Nonce"
	joinRateLimitMaxAttempts = 10
	joinRateLimitWindow      = 60 * time.Second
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

// MeshBootstrap is returned to a joining client after host approval and OS owner authentication.
type MeshBootstrap struct {
	MeshID        string     `json:"meshId"`
	InviterPeerID string     `json:"inviterPeerId"`
	InviterName   string     `json:"inviterName"`
	HostURL       string     `json:"hostUrl"`
	SessionToken  string     `json:"sessionToken"`
	Role          string     `json:"role"`
	Peers         []MeshPeer `json:"peers"`
}

// PendingJoinRequest represents a pairing request awaiting explicit host confirmation + OS owner auth.
type PendingJoinRequest struct {
	ID         string `json:"requestId"`
	InviteID   string `json:"inviteId"`
	DeviceName string `json:"deviceName"`
	OS         string `json:"os,omitempty"`
	Arch       string `json:"arch,omitempty"`
	PeerID     string `json:"peerId,omitempty"`
	RemoteAddr string `json:"remoteAddr,omitempty"`
	HostURL    string `json:"hostUrl,omitempty"`
	SASCode    string `json:"sasCode"`
	Status     string `json:"status"`
	CreatedAt  string `json:"createdAt"`
	ExpiresAt  string `json:"expiresAt"`

	pollNonce     string
	createdAtTime time.Time
	expiresAtTime time.Time
	bootstrap     *MeshBootstrap
}

type persistedMeshPeers struct {
	Version int        `json:"version"`
	Peers   []MeshPeer `json:"peers"`
}

type meshPairingStore struct {
	mu           sync.Mutex
	dataDir      string
	invites      map[string]*MeshInvite
	peers        map[string]*MeshPeer
	pendingJoins map[string]*PendingJoinRequest
	joinAttempts map[string][]time.Time

	// Optional overrides for deterministic testing.
	nowFn    func() time.Time
	lanIPsFn func() []net.IP
}

func newMeshPairingStore(dataDir string) *meshPairingStore {
	st := &meshPairingStore{
		dataDir:      strings.TrimSpace(dataDir),
		invites:      make(map[string]*MeshInvite),
		peers:        make(map[string]*MeshPeer),
		pendingJoins: make(map[string]*PendingJoinRequest),
		joinAttempts: make(map[string][]time.Time),
	}
	st.loadPeersBestEffort()
	return st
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
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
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
		st.peers[cp.ID] = &cp
	}
}

func (st *meshPairingStore) persistPeersLocked() error {
	path := st.peersFilePath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	doc := persistedMeshPeers{
		Version: 1,
		Peers:   st.snapshotPeersForDiskLocked(),
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), "mesh-peers-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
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
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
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
	return nil
}

func (st *meshPairingStore) pruneInvitesLocked(now time.Time) {
	for id, inv := range st.invites {
		if !now.Before(inv.expiresAtTime) || inv.UsedCount >= inv.MaxUses {
			delete(st.invites, id)
		}
	}
}

func (st *meshPairingStore) prunePendingJoinsLocked(now time.Time) {
	for id, req := range st.pendingJoins {
		if req.Status == "pending" && !now.Before(req.expiresAtTime) {
			req.Status = "expired"
			req.bootstrap = nil
		}
		if now.After(req.expiresAtTime.Add(resolvedJoinRetainTTL)) {
			delete(st.pendingJoins, id)
		}
	}
}

func (st *meshPairingStore) allowJoinAttemptLocked(ip string, now time.Time) bool {
	if ip == "" {
		ip = "unknown"
	}
	cutoff := now.Add(-joinRateLimitWindow)
	prev := st.joinAttempts[ip]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= joinRateLimitMaxAttempts {
		st.joinAttempts[ip] = kept
		return false
	}
	kept = append(kept, now)
	st.joinAttempts[ip] = kept
	return true
}

func (st *meshPairingStore) hasPairedPeerIDLocked(peerID string) bool {
	peerID = strings.TrimSpace(peerID)
	if peerID == "" {
		return false
	}
	for _, p := range st.peers {
		if p != nil && (p.PeerID == peerID || p.ID == peerID) {
			return true
		}
	}
	return false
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

func (st *meshPairingStore) snapshotPendingJoinsLocked() []PendingJoinRequest {
	out := make([]PendingJoinRequest, 0, len(st.pendingJoins))
	for _, req := range st.pendingJoins {
		if req.Status != "pending" {
			continue
		}
		cp := *req
		cp.pollNonce = ""
		cp.bootstrap = nil
		out = append(out, cp)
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

func (st *meshPairingStore) validateSessionTokenPeer(token string) (string, bool) {
	candidate := hashSessionToken(token)
	if candidate == "" {
		return "", false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	matched := 0
	var matchedID string
	for _, p := range st.peers {
		if p == nil || p.SessionTokenHash == "" {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(p.SessionTokenHash)) == 1 {
			matched = 1
			matchedID = p.ID
		}
	}
	return matchedID, matched == 1
}

func (st *meshPairingStore) validateSessionToken(token string) bool {
	_, ok := st.validateSessionTokenPeer(token)
	return ok
}

func generateSASCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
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

	peers = s.mergePebbleMeshPeers(r.Context(), r, peers)

	writeJSON(w, http.StatusOK, map[string]any{
		"invites": invites,
		"peers":   peers,
	})
}

func (s *Server) handleMeshJoin(w http.ResponseWriter, r *http.Request) {
	now := s.meshPairing.now()
	clientIP := remoteIPString(r.RemoteAddr)

	s.meshPairing.mu.Lock()
	allowed := s.meshPairing.allowJoinAttemptLocked(clientIP, now)
	s.meshPairing.mu.Unlock()
	if !allowed {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": "too many pairing requests",
			"code":  "rate_limited",
		})
		return
	}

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

	reqIDHex, err := mesh.RandomHexToken(8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate join request id")
		return
	}
	pollNonce, err := mesh.RandomHexToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate poll nonce")
		return
	}
	sasCode, err := generateSASCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate verification code")
		return
	}

	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(now)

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

	// Forbid silently overwriting an already-paired PeerID.
	if reqPeerID != "" && s.meshPairing.hasPairedPeerIDLocked(reqPeerID) {
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "peer id is already paired",
			"code":  "peer_already_paired",
		})
		return
	}

	// Burn invite use immediately so the invite token cannot be replayed while awaiting host confirmation.
	matched.UsedCount++
	hostURL := matched.HostURL
	matchedInviteID := matched.ID
	if matched.UsedCount >= matched.MaxUses {
		delete(s.meshPairing.invites, matched.ID)
	}

	expiresAt := now.Add(pendingJoinRequestTTL)
	pending := &PendingJoinRequest{
		ID:            "req_" + reqIDHex,
		InviteID:      matchedInviteID,
		DeviceName:    deviceName,
		OS:            reqOS,
		Arch:          reqArch,
		PeerID:        reqPeerID,
		RemoteAddr:    clientIP,
		HostURL:       hostURL,
		SASCode:       sasCode,
		Status:        "pending",
		CreatedAt:     now.Format(time.RFC3339),
		ExpiresAt:     expiresAt.Format(time.RFC3339),
		pollNonce:     pollNonce,
		createdAtTime: now,
		expiresAtTime: expiresAt,
	}
	s.meshPairing.pendingJoins[pending.ID] = pending
	eventPayload := map[string]any{
		"requestId":  pending.ID,
		"inviteId":   pending.InviteID,
		"deviceName": pending.DeviceName,
		"os":         pending.OS,
		"arch":       pending.Arch,
		"peerId":     pending.PeerID,
		"remoteAddr": pending.RemoteAddr,
		"sasCode":    pending.SASCode,
		"status":     pending.Status,
		"createdAt":  pending.CreatedAt,
		"expiresAt":  pending.ExpiresAt,
	}
	s.meshPairing.mu.Unlock()

	s.broadcastEvent("pairing_request", eventPayload)

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":    "pending",
		"requestId": pending.ID,
		"sasCode":   pending.SASCode,
		"pollNonce": pollNonce,
		"expiresAt": pending.ExpiresAt,
	})
}

func (s *Server) handleMeshJoinRequestsList(w http.ResponseWriter, r *http.Request) {
	if !isHostRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "host session required",
			"code":  "host_only",
		})
		return
	}
	now := s.meshPairing.now()
	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(now)
	requests := s.meshPairing.snapshotPendingJoinsLocked()
	s.meshPairing.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"requests": requests,
	})
}

func (s *Server) handleMeshJoinRequestPoll(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "request id is required")
		return
	}
	nonce := strings.TrimSpace(r.Header.Get(joinPollNonceHeader))
	if nonce == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "join poll nonce is required",
			"code":  "invalid_poll_nonce",
		})
		return
	}

	now := s.meshPairing.now()
	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(now)
	req := s.meshPairing.pendingJoins[id]
	if req == nil {
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": "join request not found",
			"code":  "join_request_not_found",
		})
		return
	}
	if subtle.ConstantTimeCompare([]byte(nonce), []byte(req.pollNonce)) != 1 {
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "invalid join poll nonce",
			"code":  "invalid_poll_nonce",
		})
		return
	}

	status := req.Status
	sasCode := req.SASCode
	expiresAt := req.ExpiresAt
	var bs *MeshBootstrap
	if status == "approved" {
		if req.bootstrap == nil {
			s.meshPairing.mu.Unlock()
			writeJSON(w, http.StatusGone, map[string]any{
				"error": "pairing bootstrap already claimed",
				"code":  "bootstrap_already_claimed",
			})
			return
		}
		cp := *req.bootstrap
		bs = &cp
		req.bootstrap = nil
	}
	s.meshPairing.mu.Unlock()

	resp := map[string]any{
		"status":    status,
		"requestId": id,
	}
	switch status {
	case "pending":
		resp["sasCode"] = sasCode
		resp["expiresAt"] = expiresAt
	case "approved":
		resp["bootstrap"] = bs
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMeshJoinRequestApprove(w http.ResponseWriter, r *http.Request) {
	if !isHostRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "host session required",
			"code":  "host_only",
		})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "request id is required")
		return
	}

	now := s.meshPairing.now()
	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(now)
	req := s.meshPairing.pendingJoins[id]
	if req == nil {
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": "join request not found",
			"code":  "join_request_not_found",
		})
		return
	}
	if req.Status != "pending" {
		st := req.Status
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "join request is no longer pending",
			"code":  "join_request_" + st,
		})
		return
	}
	deviceName := req.DeviceName
	sasCode := req.SASCode
	s.meshPairing.mu.Unlock()

	// Mandatory host OS owner authentication (Touch ID / macOS login password / host PIN).
	reason := fmt.Sprintf("Approve pairing request from %s (code %s)", deviceName, sasCode)
	if !s.requireHostOwnerAuth(w, r, reason) {
		return
	}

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

	approveNow := s.meshPairing.now()
	nowStr := approveNow.Format(time.RFC3339)

	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(approveNow)
	req = s.meshPairing.pendingJoins[id]
	if req == nil {
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": "join request not found",
			"code":  "join_request_not_found",
		})
		return
	}
	if req.Status != "pending" {
		st := req.Status
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "join request is no longer pending",
			"code":  "join_request_" + st,
		})
		return
	}
	if req.PeerID != "" && s.meshPairing.hasPairedPeerIDLocked(req.PeerID) {
		req.Status = "rejected"
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "peer id is already paired",
			"code":  "peer_already_paired",
		})
		return
	}

	createdID := "peer_" + newPeerHex
	peerID := req.PeerID
	if peerID == "" {
		peerID = createdID
	}
	newPeer := &MeshPeer{
		ID:               createdID,
		PeerID:           peerID,
		DeviceName:       req.DeviceName,
		OS:               req.OS,
		Arch:             req.Arch,
		JoinedAt:         nowStr,
		LastSeenAt:       nowStr,
		SessionTokenHash: hashSessionToken(sessionToken),
	}
	s.meshPairing.peers[createdID] = newPeer
	if err := s.meshPairing.persistPeersLocked(); err != nil {
		delete(s.meshPairing.peers, createdID)
		s.meshPairing.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "failed to persist paired peers")
		return
	}

	hostURL := req.HostURL
	localPeers := s.meshPairing.snapshotPeersLocked()
	peerDTO := *newPeer
	peerDTO.SessionTokenHash = ""
	s.meshPairing.mu.Unlock()

	mergedPeers := s.mergePebbleMeshPeers(r.Context(), r, localPeers)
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
		Peers:         mergedPeers,
	}

	s.meshPairing.mu.Lock()
	if cur := s.meshPairing.pendingJoins[id]; cur != nil {
		cur.Status = "approved"
		cur.bootstrap = &bootstrap
	}
	s.meshPairing.mu.Unlock()

	s.broadcastEvent("peers_updated", map[string]any{"reason": "peer_joined", "peerId": createdID})
	s.broadcastEvent("pairing_request_resolved", map[string]any{
		"requestId": id,
		"status":    "approved",
		"peerId":    createdID,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"status":    "approved",
		"requestId": id,
		"peer":      peerDTO,
	})
}

func (s *Server) handleMeshJoinRequestReject(w http.ResponseWriter, r *http.Request) {
	if !isHostRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "host session required",
			"code":  "host_only",
		})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "request id is required")
		return
	}

	now := s.meshPairing.now()
	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(now)
	req := s.meshPairing.pendingJoins[id]
	if req == nil {
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": "join request not found",
			"code":  "join_request_not_found",
		})
		return
	}
	if req.Status != "pending" {
		st := req.Status
		s.meshPairing.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "join request is no longer pending",
			"code":  "join_request_" + st,
		})
		return
	}
	req.Status = "rejected"
	req.bootstrap = nil
	s.meshPairing.mu.Unlock()

	s.broadcastEvent("pairing_request_resolved", map[string]any{
		"requestId": id,
		"status":    "rejected",
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"status":    "rejected",
		"requestId": id,
	})
}

func (s *Server) handleMeshPeersList(w http.ResponseWriter, r *http.Request) {
	s.meshPairing.mu.Lock()
	peers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.Unlock()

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

	if !s.requireHostOwnerAuth(w, r, "Revoke paired device "+id) {
		return
	}

	s.meshPairing.mu.Lock()
	targetKey := ""
	var removed *MeshPeer
	if p, ok := s.meshPairing.peers[id]; ok {
		targetKey = id
		removed = p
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

	delete(s.meshPairing.peers, targetKey)
	if err := s.meshPairing.persistPeersLocked(); err != nil {
		s.meshPairing.peers[targetKey] = removed
		s.meshPairing.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "failed to persist paired peers")
		return
	}
	removedPeerID := removed.PeerID
	removed.SessionTokenHash = ""
	s.meshPairing.mu.Unlock()

	// Immediately terminate any active WebSocket or SSE sessions belonging to the revoked peer.
	s.peerSessions.revoke(targetKey)
	if removedPeerID != "" && removedPeerID != targetKey {
		s.peerSessions.revoke(removedPeerID)
	}

	s.broadcastEvent("peers_updated", map[string]any{"reason": "peer_revoked", "peerId": targetKey})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
	})
}
