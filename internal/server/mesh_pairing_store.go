package server

import (
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jarvisluk/pebble-kit/compat"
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
	joinPollMaxWait          = 25 * time.Second
	joinRateLimitMaxAttempts = 10
	joinRateLimitWindow      = 60 * time.Second
	joinRateLimiterShards    = 32
	peerPersistDebounce      = 25 * time.Millisecond
	lanIPsCacheTTL           = 5 * time.Second
)

var (
	meshPeerBoolTrue  = true
	meshPeerBoolFalse = false
)

// MeshInvite represents an active QR pairing invite issued by this host.
type MeshInvite struct {
	ID          string `json:"id"`
	EnrollToken string `json:"-"`
	PullEnroll  bool   `json:"-"`
	URI         string `json:"uri"`
	HostURL     string `json:"hostUrl"`
	PeerID      string `json:"peerId"`
	Hostname    string `json:"hostname"`
	MeshID      string `json:"meshId,omitempty"`
	MeshSize    int    `json:"meshSize,omitempty"`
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
	App              string `json:"app,omitempty"`
	Version          string `json:"version,omitempty"`
	ProtocolVersion  int    `json:"protocolVersion,omitempty"`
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
	MeshID            string         `json:"meshId"`
	InviterPeerID     string         `json:"inviterPeerId"`
	InviterName       string         `json:"inviterName"`
	HostURL           string         `json:"hostUrl"`
	SessionToken      string         `json:"sessionToken"`
	Role              string         `json:"role"`
	Direction         string         `json:"direction,omitempty"`
	ServerApp         string         `json:"serverApp,omitempty"`
	ServerVersion     string         `json:"serverVersion,omitempty"`
	ProtocolVersion   int            `json:"protocolVersion,omitempty"`
	MinClientProtocol int            `json:"minClientProtocol,omitempty"`
	Compat            *compat.Report `json:"compat,omitempty"`
	Peers             []MeshPeer     `json:"peers"`
}

// PendingJoinRequest represents a pairing request awaiting explicit host confirmation + OS owner auth.
type PendingJoinRequest struct {
	ID              string         `json:"requestId"`
	InviteID        string         `json:"inviteId"`
	DeviceName      string         `json:"deviceName"`
	OS              string         `json:"os,omitempty"`
	Arch            string         `json:"arch,omitempty"`
	App             string         `json:"app,omitempty"`
	Version         string         `json:"version,omitempty"`
	ProtocolVersion int            `json:"protocolVersion,omitempty"`
	Capabilities    []string       `json:"capabilities,omitempty"`
	Compat          *compat.Report `json:"compat,omitempty"`
	PeerID          string         `json:"peerId,omitempty"`
	RemoteAddr      string         `json:"remoteAddr,omitempty"`
	HostURL         string         `json:"hostUrl,omitempty"`
	Direction       string         `json:"direction,omitempty"`
	Rebind          bool           `json:"rebind,omitempty"`
	ExistingPeerID  string         `json:"existingPeerId,omitempty"`
	TargetMeshID             string         `json:"targetMeshId,omitempty"`
	TargetMeshName           string         `json:"targetMeshName,omitempty"`
	TargetHostURL            string         `json:"targetHostUrl,omitempty"`
	TargetInviteURI          string         `json:"-"`
	AllowReplaceNonEmptyMesh bool           `json:"allowReplaceNonEmptyMesh,omitempty"`
	SASCode                  string         `json:"sasCode"`
	Status          string         `json:"status"`
	CreatedAt       string         `json:"createdAt"`
	ExpiresAt       string         `json:"expiresAt"`

	pollNonce     string
	createdAtTime time.Time
	expiresAtTime time.Time
	bootstrap     *MeshBootstrap
	notifyCh      chan struct{}
}

func (req *PendingJoinRequest) signalResolvedLocked() {
	if req == nil || req.notifyCh == nil {
		return
	}
	select {
	case <-req.notifyCh:
	default:
		close(req.notifyCh)
	}
}

type peerAuthEntry struct {
	peerID       string
	principalAny any
}

type joinRateShard struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	_        [40]byte // pad to avoid false sharing across CPU cores
}

func rateShardIndex(ip string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(ip); i++ {
		h ^= uint32(ip[i])
		h *= 16777619
	}
	return h & (joinRateLimiterShards - 1)
}

type persistedMeshPeers struct {
	Version int        `json:"version"`
	Peers   []MeshPeer `json:"peers"`
}

type cachedLANIPs struct {
	ips       []net.IP
	expiresAt int64
	fnPtr     uintptr
}

type meshPairingStore struct {
	mu                  sync.RWMutex
	dataDir             string
	invites             map[string]*MeshInvite
	peers               map[string]*MeshPeer
	peerIDs             map[string]struct{}
	pendingJoins        map[string]*PendingJoinRequest
	tokenHashIndex      map[string]string
	peerIDIndex         map[string]string
	enforcedTokens      atomic.Int64
	peersVersion        atomic.Uint64
	invitesVersion      atomic.Uint64
	pendingJoinsVersion atomic.Uint64
	persistedEmpty      atomic.Bool
	dirEnsured          bool
	tmpSeq              atomic.Uint64

	// Lock-free immutable index mapping raw SHA-256(sessionToken) -> peerAuthEntry.
	tokenIndex atomic.Pointer[map[[32]byte]peerAuthEntry]

	// Short-TTL cached LAN IPv4 addresses to avoid OS net.Interfaces() syscalls on every poll.
	lanIPsCache atomic.Pointer[cachedLANIPs]

	// Sharded per-IP join rate limiter (eliminates global mutex contention).
	rateShards [joinRateLimiterShards]joinRateShard

	// Coalesced async disk persistence for mesh-peers.json.
	persistMu      sync.Mutex
	persistDirty   atomic.Bool
	persistQueued  atomic.Bool
	persistTimerMu sync.Mutex
	persistTimer   *time.Timer
	persistClosed  bool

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
		peerIDs:        make(map[string]struct{}),
		pendingJoins:   make(map[string]*PendingJoinRequest),
		tokenHashIndex: make(map[string]string),
		peerIDIndex:    make(map[string]string),
	}
	for i := range st.rateShards {
		st.rateShards[i].attempts = make(map[string][]time.Time)
	}
	emptyIdx := make(map[[32]byte]peerAuthEntry)
	st.tokenIndex.Store(&emptyIdx)
	st.loadPeersBestEffort()
	return st
}

func (st *meshPairingStore) localPeerCount() int {
	if st == nil {
		return 0
	}
	st.mu.RLock()
	n := len(st.peers)
	st.mu.RUnlock()
	return n
}

func (st *meshPairingStore) snapshotTokenHashes() []string {
	if st == nil {
		return nil
	}
	st.mu.RLock()
	defer st.mu.RUnlock()
	if len(st.peers) == 0 {
		return nil
	}
	hashes := make([]string, 0, len(st.peers))
	for _, p := range st.peers {
		if p != nil && strings.TrimSpace(p.SessionTokenHash) != "" {
			hashes = append(hashes, strings.TrimSpace(p.SessionTokenHash))
		}
	}
	return hashes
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
	st.peersVersion.Add(1)
	st.persistedEmpty.Store(false)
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
	st.peersVersion.Add(1)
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
	now := time.Now().UnixNano()
	if snap := st.lanIPsCache.Load(); snap != nil && snap.fnPtr == 0 && now < snap.expiresAt {
		return snap.ips
	}
	ips := mesh.CollectLANIPv4s()
	st.lanIPsCache.Store(&cachedLANIPs{
		ips:       ips,
		expiresAt: time.Now().Add(lanIPsCacheTTL).UnixNano(),
		fnPtr:     0,
	})
	return ips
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
		st.persistedEmpty.Store(true)
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			st.persistedEmpty.Store(true)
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
		st.peerIDs[cp.ID] = struct{}{}
		if cp.PeerID != "" {
			st.peerIDs[cp.PeerID] = struct{}{}
		}
	}
	st.rebuildTokenIndexLocked()
	st.persistedEmpty.Store(len(st.peers) == 0)
}

func (st *meshPairingStore) hasPeers() bool {
	if st == nil {
		return false
	}
	st.mu.RLock()
	n := len(st.peers)
	st.mu.RUnlock()
	return n > 0
}

// reloadFromDisk discards any pending async persist timer, clears in-memory peers/invites/indexes
// (preserving active pendingJoins), and reloads mesh-peers.json from disk.
func (st *meshPairingStore) reloadFromDisk() int {
	var raw []byte
	if path := st.peersFilePath(); path != "" {
		if b, err := os.ReadFile(path); err == nil {
			raw = b
		}
	}
	return st.reloadFromBytes(raw)
}

// reloadFromBytes discards any pending async persist timer, clears in-memory peers/invites/indexes
// (preserving active pendingJoins), and parses persisted peers directly from raw JSON bytes without
// re-reading mesh-peers.json from disk.
func (st *meshPairingStore) reloadFromBytes(raw []byte) int {
	st.persistTimerMu.Lock()
	if st.persistTimer != nil {
		st.persistTimer.Stop()
		st.persistTimer = nil
	}
	st.persistTimerMu.Unlock()
	st.persistQueued.Store(false)
	st.persistDirty.Store(false)

	var doc persistedMeshPeers
	hasPeersDoc := len(raw) > 0 && json.Unmarshal(raw, &doc) == nil

	st.persistMu.Lock()
	defer st.persistMu.Unlock()

	st.mu.Lock()
	defer st.mu.Unlock()

	st.peers = make(map[string]*MeshPeer, len(doc.Peers))
	clear(st.peerIDs)
	clear(st.tokenHashIndex)
	clear(st.peerIDIndex)
	st.invites = make(map[string]*MeshInvite)
	st.enforcedTokens.Store(0)

	if hasPeersDoc {
		for _, p := range doc.Peers {
			if strings.TrimSpace(p.ID) == "" {
				continue
			}
			cp := p
			st.putPeerLocked(&cp)
			st.peerIDs[cp.ID] = struct{}{}
			if cp.PeerID != "" {
				st.peerIDs[cp.PeerID] = struct{}{}
			}
		}
	}
	st.peersVersion.Add(1)
	st.invitesVersion.Add(1)
	st.rebuildTokenIndexLocked()
	st.persistedEmpty.Store(len(st.peers) == 0)
	return len(st.peers)
}

func (st *meshPairingStore) rebuildTokenIndexLocked() {
	idx := make(map[[32]byte]peerAuthEntry, len(st.peers))
	for _, p := range st.peers {
		if p == nil || len(p.SessionTokenHash) != 64 {
			continue
		}
		var key [32]byte
		if n, err := hex.Decode(key[:], []byte(p.SessionTokenHash)); err == nil && n == 32 {
			idx[key] = peerAuthEntry{
				peerID:       p.ID,
				principalAny: authPrincipal{IsHost: false, PeerID: p.ID},
			}
		}
	}
	st.tokenIndex.Store(&idx)
}

func (st *meshPairingStore) persistPeersLocked() error {
	peers := st.snapshotPeersForDiskLocked()
	st.persistMu.Lock()
	defer st.persistMu.Unlock()
	return st.writePeersFile(peers)
}

func (st *meshPairingStore) writePeersFile(peers []MeshPeer) error {
	path := st.peersFilePath()
	if path == "" {
		return nil
	}
	if len(peers) == 0 {
		if st.persistedEmpty.Load() {
			return nil
		}
		err := os.Remove(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		st.persistedEmpty.Store(true)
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
	data := appendPersistedPeersSliceJSON((*bufPtr)[:0], peers)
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
	st.persistedEmpty.Store(false)
	return nil
}

func (st *meshPairingStore) schedulePersist() {
	if st.dataDir == "" {
		return
	}
	st.persistTimerMu.Lock()
	if st.persistClosed {
		st.persistTimerMu.Unlock()
		return
	}
	st.persistDirty.Store(true)
	if !st.persistQueued.CompareAndSwap(false, true) {
		st.persistTimerMu.Unlock()
		return
	}
	st.persistTimer = time.AfterFunc(peerPersistDebounce, func() {
		st.persistQueued.Store(false)
		_ = st.flushPeers()
	})
	st.persistTimerMu.Unlock()
}

// Close stops any pending coalesced persist timer, blocks new async schedules,
// and synchronously flushes any dirty peer state to disk before returning.
func (st *meshPairingStore) Close() {
	if st == nil {
		return
	}
	st.persistTimerMu.Lock()
	st.persistClosed = true
	if st.persistTimer != nil {
		st.persistTimer.Stop()
		st.persistTimer = nil
	}
	st.persistTimerMu.Unlock()
	st.persistQueued.Store(false)
	_ = st.flushPeers()
}

func (st *meshPairingStore) flushPeers() error {
	if st.dataDir == "" {
		return nil
	}
	st.persistTimerMu.Lock()
	if st.persistTimer != nil {
		st.persistTimer.Stop()
		st.persistTimer = nil
	}
	st.persistTimerMu.Unlock()
	st.persistQueued.Store(false)

	st.persistMu.Lock()
	defer st.persistMu.Unlock()
	if !st.persistDirty.Swap(false) {
		return nil
	}
	st.mu.Lock()
	peers := st.snapshotPeersForDiskLocked()
	st.mu.Unlock()

	if err := st.writePeersFile(peers); err != nil {
		st.persistDirty.Store(true)
		return err
	}
	return nil
}

// FlushPeers synchronously flushes any pending coalesced mesh-peers.json writes to disk.
// Call this on graceful shutdown or in tests that inspect mesh-peers.json immediately.
func (s *Server) FlushPeers() error {
	if s == nil || s.meshPairing == nil {
		return nil
	}
	return s.meshPairing.flushPeers()
}

func (st *meshPairingStore) pruneInvitesLocked(now time.Time) {
	changed := false
	for id, inv := range st.invites {
		if !now.Before(inv.expiresAtTime) || inv.UsedCount >= inv.MaxUses {
			delete(st.invites, id)
			changed = true
		}
	}
	if changed {
		st.invitesVersion.Add(1)
	}
}

func (st *meshPairingStore) prunePendingJoinsLocked(now time.Time) {
	changed := false
	for id, req := range st.pendingJoins {
		if req.Status == "pending" && !now.Before(req.expiresAtTime) {
			req.Status = "expired"
			req.bootstrap = nil
			req.signalResolvedLocked()
			changed = true
		}
		if now.After(req.expiresAtTime.Add(resolvedJoinRetainTTL)) {
			delete(st.pendingJoins, id)
			changed = true
		}
	}
	if changed {
		st.pendingJoinsVersion.Add(1)
	}
}

func (st *meshPairingStore) checkJoinRateLimit(ip string, now time.Time) bool {
	if ip == "" {
		ip = "unknown"
	}
	shard := &st.rateShards[rateShardIndex(ip)]
	cutoff := now.Add(-joinRateLimitWindow)

	shard.mu.Lock()
	prev := shard.attempts[ip]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= joinRateLimitMaxAttempts {
		shard.attempts[ip] = kept
		shard.mu.Unlock()
		return false
	}
	kept = append(kept, now)
	shard.attempts[ip] = kept
	shard.mu.Unlock()
	return true
}

func (st *meshPairingStore) resetRateLimitForBench() {
	for i := range st.rateShards {
		st.rateShards[i].mu.Lock()
		clear(st.rateShards[i].attempts)
		st.rateShards[i].mu.Unlock()
	}
}

func (st *meshPairingStore) hasPairedPeerIDLocked(peerID string) bool {
	peerID = trimASCIIWhitespace(peerID)
	if peerID == "" {
		return false
	}
	_, ok := st.peerIDs[peerID]
	return ok
}

func (st *meshPairingStore) findPendingJoinByInviteAndPeerLocked(inviteID, peerID string) *PendingJoinRequest {
	inviteID = trimASCIIWhitespace(inviteID)
	peerID = trimASCIIWhitespace(peerID)
	if inviteID == "" || peerID == "" {
		return nil
	}
	for _, req := range st.pendingJoins {
		if req != nil && req.Status == "pending" && req.InviteID == inviteID && req.PeerID == peerID {
			return req
		}
	}
	return nil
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

func (st *meshPairingStore) validateSessionTokenEntry(token string) (peerAuthEntry, bool) {
	key, ok := hashSessionTokenBytes(token)
	if !ok {
		return peerAuthEntry{}, false
	}
	idxPtr := st.tokenIndex.Load()
	if idxPtr == nil {
		return peerAuthEntry{}, false
	}
	entry, found := (*idxPtr)[key]
	if !found {
		return peerAuthEntry{}, false
	}
	return entry, true
}

func (st *meshPairingStore) validateSessionTokenPeer(token string) (string, bool) {
	entry, ok := st.validateSessionTokenEntry(token)
	if !ok {
		return "", false
	}
	return entry.peerID, true
}

func (st *meshPairingStore) validateSessionTokenPrincipal(token string) (any, bool) {
	entry, ok := st.validateSessionTokenEntry(token)
	if !ok {
		return nil, false
	}
	return entry.principalAny, true
}

func (st *meshPairingStore) validateSessionToken(token string) bool {
	_, ok := st.validateSessionTokenPeer(token)
	return ok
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

func (st *meshPairingStore) hasExpiredPendingJoinsLocked(now time.Time) bool {
	for _, req := range st.pendingJoins {
		if req.Status == "pending" && !now.Before(req.expiresAtTime) {
			return true
		}
		if req.Status != "pending" && !now.Before(req.expiresAtTime.Add(5*time.Minute)) {
			return true
		}
	}
	return false
}
