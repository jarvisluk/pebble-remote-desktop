package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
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
	Direction     string     `json:"direction,omitempty"`
	Peers         []MeshPeer `json:"peers"`
}

// PendingJoinRequest represents a pairing request awaiting explicit host confirmation + OS owner auth.
type PendingJoinRequest struct {
	ID              string `json:"requestId"`
	InviteID        string `json:"inviteId"`
	DeviceName      string `json:"deviceName"`
	OS              string `json:"os,omitempty"`
	Arch            string `json:"arch,omitempty"`
	PeerID          string `json:"peerId,omitempty"`
	RemoteAddr      string `json:"remoteAddr,omitempty"`
	HostURL         string `json:"hostUrl,omitempty"`
	Direction       string `json:"direction,omitempty"`
	TargetMeshID    string `json:"targetMeshId,omitempty"`
	TargetMeshName  string `json:"targetMeshName,omitempty"`
	TargetHostURL   string `json:"targetHostUrl,omitempty"`
	TargetInviteURI string `json:"-"`
	SASCode         string `json:"sasCode"`
	Status          string `json:"status"`
	CreatedAt       string `json:"createdAt"`
	ExpiresAt       string `json:"expiresAt"`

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
	return appendMeshPeerJSONMode(b, p, true)
}

func appendMeshPeerJSONMode(b []byte, p *MeshPeer, includeTokenHash bool) []byte {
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
	if includeTokenHash && p.SessionTokenHash != "" {
		b = append(b, `,"sessionTokenHash":`...)
		b = appendJSONString(b, p.SessionTokenHash)
	}
	b = append(b, '}')
	return b
}

func appendPeersResponseJSON(b []byte, peers []MeshPeer) []byte {
	b = append(b, `{"peers":[`...)
	for i := range peers {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshPeerJSONMode(b, &peers[i], false)
	}
	b = append(b, "]}\n"...)
	return b
}

func appendMeshInviteJSON(b []byte, inv *MeshInvite) []byte {
	b = append(b, `{"id":`...)
	b = appendJSONString(b, inv.ID)
	b = append(b, `,"uri":`...)
	b = appendJSONString(b, inv.URI)
	b = append(b, `,"hostUrl":`...)
	b = appendJSONString(b, inv.HostURL)
	b = append(b, `,"peerId":`...)
	b = appendJSONString(b, inv.PeerID)
	b = append(b, `,"hostname":`...)
	b = appendJSONString(b, inv.Hostname)
	if inv.MeshID != "" {
		b = append(b, `,"meshId":`...)
		b = appendJSONString(b, inv.MeshID)
	}
	if inv.MeshSize != 0 {
		b = append(b, `,"meshSize":`...)
		b = strconv.AppendInt(b, int64(inv.MeshSize), 10)
	}
	b = append(b, `,"createdAt":`...)
	b = appendJSONString(b, inv.CreatedAt)
	b = append(b, `,"expiresAt":`...)
	b = appendJSONString(b, inv.ExpiresAt)
	b = append(b, `,"ttlSeconds":`...)
	b = strconv.AppendInt(b, int64(inv.TTLSeconds), 10)
	b = append(b, `,"maxUses":`...)
	b = strconv.AppendInt(b, int64(inv.MaxUses), 10)
	b = append(b, `,"usedCount":`...)
	b = strconv.AppendInt(b, int64(inv.UsedCount), 10)
	b = append(b, '}')
	return b
}

func appendMeshInvitesListJSON(b []byte, invites []MeshInvite, peers []MeshPeer) []byte {
	b = append(b, `{"invites":[`...)
	for i := range invites {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshInviteJSON(b, &invites[i])
	}
	b = append(b, `],"peers":[`...)
	for i := range peers {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshPeerJSONMode(b, &peers[i], false)
	}
	b = append(b, "]}\n"...)
	return b
}

func appendPendingJoinRequestJSON(b []byte, req *PendingJoinRequest) []byte {
	b = append(b, `{"requestId":`...)
	b = appendJSONString(b, req.ID)
	b = append(b, `,"inviteId":`...)
	b = appendJSONString(b, req.InviteID)
	b = append(b, `,"deviceName":`...)
	b = appendJSONString(b, req.DeviceName)
	if req.OS != "" {
		b = append(b, `,"os":`...)
		b = appendJSONString(b, req.OS)
	}
	if req.Arch != "" {
		b = append(b, `,"arch":`...)
		b = appendJSONString(b, req.Arch)
	}
	if req.PeerID != "" {
		b = append(b, `,"peerId":`...)
		b = appendJSONString(b, req.PeerID)
	}
	if req.RemoteAddr != "" {
		b = append(b, `,"remoteAddr":`...)
		b = appendJSONString(b, req.RemoteAddr)
	}
	if req.HostURL != "" {
		b = append(b, `,"hostUrl":`...)
		b = appendJSONString(b, req.HostURL)
	}
	if req.Direction != "" {
		b = append(b, `,"direction":`...)
		b = appendJSONString(b, req.Direction)
	}
	if req.TargetMeshID != "" {
		b = append(b, `,"targetMeshId":`...)
		b = appendJSONString(b, req.TargetMeshID)
	}
	if req.TargetMeshName != "" {
		b = append(b, `,"targetMeshName":`...)
		b = appendJSONString(b, req.TargetMeshName)
	}
	if req.TargetHostURL != "" {
		b = append(b, `,"targetHostUrl":`...)
		b = appendJSONString(b, req.TargetHostURL)
	}
	b = append(b, `,"sasCode":`...)
	b = appendJSONString(b, req.SASCode)
	b = append(b, `,"status":`...)
	b = appendJSONString(b, req.Status)
	b = append(b, `,"createdAt":`...)
	b = appendJSONString(b, req.CreatedAt)
	b = append(b, `,"expiresAt":`...)
	b = appendJSONString(b, req.ExpiresAt)
	b = append(b, '}')
	return b
}

func appendMeshJoinRequestsListJSON(b []byte, requests []PendingJoinRequest) []byte {
	b = append(b, `{"requests":[`...)
	for i := range requests {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendPendingJoinRequestJSON(b, &requests[i])
	}
	b = append(b, "]}\n"...)
	return b
}

func appendPersistedPeersSliceJSON(b []byte, peers []MeshPeer) []byte {
	b = append(b, `{"version":1,"peers":[`...)
	for i := range peers {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshPeerJSON(b, &peers[i])
	}
	b = append(b, "]}\n"...)
	return b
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
	st.persistDirty.Store(true)
	if !st.persistQueued.CompareAndSwap(false, true) {
		return
	}
	st.persistTimerMu.Lock()
	st.persistTimer = time.AfterFunc(peerPersistDebounce, func() {
		st.persistQueued.Store(false)
		_ = st.flushPeers()
	})
	st.persistTimerMu.Unlock()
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

func generateSASCode() (string, error) {
	// Uniform 6-digit decimal via rejection sampling over uint32 (max multiple of 1,000,000 <= 2^32).
	const limit uint32 = 4_294_000_000
	var raw [4]byte
	for {
		if _, err := rand.Read(raw[:]); err != nil {
			return "", err
		}
		v := binary.LittleEndian.Uint32(raw[:])
		if v < limit {
			n := v % 1_000_000
			var out [6]byte
			out[5] = byte('0' + n%10)
			n /= 10
			out[4] = byte('0' + n%10)
			n /= 10
			out[3] = byte('0' + n%10)
			n /= 10
			out[2] = byte('0' + n%10)
			n /= 10
			out[1] = byte('0' + n%10)
			n /= 10
			out[0] = byte('0' + n)
			return string(out[:]), nil
		}
	}
}

// extractPortFast extracts the port from a host:port, [ipv6]:port, or :port
// string without allocating net.AddrError when no port is present.
func extractPortFast(addr string) string {
	addr = trimASCIIWhitespace(addr)
	if addr == "" {
		return ""
	}
	colon := strings.LastIndexByte(addr, ':')
	if colon < 0 {
		return ""
	}
	if addr[0] == '[' {
		if colon == 0 || addr[colon-1] != ']' {
			return ""
		}
	} else if strings.IndexByte(addr[:colon], ':') >= 0 {
		return ""
	}
	return trimASCIIWhitespace(addr[colon+1:])
}

func (s *Server) resolveHostPort(r *http.Request) string {
	if s.listenAddr != "" {
		if s.listenAddr == s.listenPortSource && s.listenPort != "" {
			return s.listenPort
		}
		if port := extractPortFast(s.listenAddr); port != "" {
			return port
		}
	}
	if r != nil && r.Host != "" {
		if port := extractPortFast(r.Host); port != "" {
			return port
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

const upperHex = "0123456789ABCDEF"

func appendQueryParam(b *strings.Builder, s string) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(upperHex[c>>4])
			b.WriteByte(upperHex[c&0x0f])
		}
	}
}

// BuildMeshPairURI builds the Pebble-compatible QR pairing URI.
func BuildMeshPairURI(hostURL, enrollToken, peerID, hostname, inviteID string) string {
	return BuildMeshPairURIWithMesh(hostURL, enrollToken, peerID, hostname, inviteID, "", 1)
}

// BuildMeshPairURIWithMesh builds the unified QR pairing URI carrying meshId and meshSize for automatic direction resolution.
func BuildMeshPairURIWithMesh(hostURL, enrollToken, peerID, hostname, inviteID, meshID string, meshSize int) string {
	m := strings.TrimSpace(meshID)
	if meshSize <= 0 {
		meshSize = 1
	}
	var b strings.Builder
	b.Grow(96 + len(hostURL)*2 + len(enrollToken) + len(peerID) + len(hostname)*2 + len(inviteID) + len(m))
	b.WriteString("pebble://pair?host=")
	appendQueryParam(&b, hostURL)
	b.WriteString("&token=")
	appendQueryParam(&b, enrollToken)
	b.WriteString("&peer=")
	appendQueryParam(&b, peerID)
	b.WriteString("&name=")
	appendQueryParam(&b, hostname)
	b.WriteString("&invite=")
	appendQueryParam(&b, inviteID)
	if m != "" {
		b.WriteString("&mesh=")
		appendQueryParam(&b, m)
	}
	b.WriteString("&size=")
	var numBuf [20]byte
	b.Write(strconv.AppendInt(numBuf[:0], int64(meshSize), 10))
	return b.String()
}

func computeDefaultMeshID(nodeID, hostname string) string {
	if id := mesh.MeshIDFromSeed(nodeID); id != "" {
		return id
	}
	return mesh.MeshIDFromSeed(hostname)
}

func (s *Server) defaultMeshID() string {
	if s.defaultMeshIDVal != "" {
		return s.defaultMeshIDVal
	}
	return computeDefaultMeshID(s.nodeID, s.hostname)
}

func (s *Server) currentMeshID() string {
	s.meshProfileMu.RLock()
	id := strings.TrimSpace(s.activeMeshID)
	s.meshProfileMu.RUnlock()
	if id != "" {
		return id
	}
	return s.defaultMeshID()
}

func (s *Server) currentMeshSize(ctx context.Context, r *http.Request) int {
	if s.pebbleClient == nil {
		s.meshPairing.mu.RLock()
		count := len(s.meshPairing.peers)
		hasSelf := false
		for _, p := range s.meshPairing.peers {
			if p != nil && (p.IsSelf || (s.nodeID != "" && strings.EqualFold(p.PeerID, s.nodeID))) {
				hasSelf = true
				break
			}
		}
		s.meshPairing.mu.RUnlock()
		if !hasSelf {
			count++
		}
		if count < 1 {
			count = 1
		}
		return count
	}
	s.meshPairing.mu.RLock()
	localPeers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.RUnlock()
	merged := s.mergePebbleMeshPeers(ctx, r, localPeers)
	hasSelf := false
	for _, p := range merged {
		if p.IsSelf || (s.nodeID != "" && strings.EqualFold(p.PeerID, s.nodeID)) {
			hasSelf = true
			break
		}
	}
	count := len(merged)
	if !hasSelf {
		count++
	}
	if count < 1 {
		count = 1
	}
	return count
}

func (s *Server) handleMeshInvitesCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TTLSeconds int  `json:"ttlSeconds"`
		MaxUses    int  `json:"maxUses"`
		PullEnroll bool `json:"pullEnroll"`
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
	if body.PullEnroll {
		maxUses = 1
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
	meshID := s.currentMeshID()
	meshSize := s.currentMeshSize(r.Context(), r)
	now := s.meshPairing.now()
	expiresAt := now.Add(time.Duration(ttlSec) * time.Second)
	uri := BuildMeshPairURIWithMesh(hostURL, enrollToken, s.nodeID, s.hostname, inviteID, meshID, meshSize)

	rec := &MeshInvite{
		ID:            inviteID,
		EnrollToken:   enrollToken,
		PullEnroll:    body.PullEnroll,
		URI:           uri,
		HostURL:       hostURL,
		PeerID:        s.nodeID,
		Hostname:      s.hostname,
		MeshID:        meshID,
		MeshSize:      meshSize,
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
	s.meshPairing.invitesVersion.Add(1)
	cp := *rec
	s.meshPairing.mu.Unlock()

	if s.events != nil && s.events.subCount.Load() > 0 {
		var evBuf [128]byte
		s.broadcastRawEvent("peers_updated", appendPeersUpdatedInviteEventJSON(evBuf[:0], "invite_created", cp.ID))
	}

	var respBuf [512]byte
	writePreEncodedJSON(w, http.StatusCreated, appendMeshInviteCreatedJSON(respBuf[:0], &cp))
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
	s.meshPairing.invitesVersion.Add(1)
	s.meshPairing.mu.Unlock()

	if s.events != nil && s.events.subCount.Load() > 0 {
		var evBuf [128]byte
		s.broadcastRawEvent("peers_updated", appendPeersUpdatedInviteEventJSON(evBuf[:0], "invite_revoked", id))
	}

	writePreEncodedJSON(w, http.StatusOK, desktopOKJSON)
}

type meshInvitesListResponse struct {
	Invites []MeshInvite `json:"invites"`
	Peers   []MeshPeer   `json:"peers"`
}

func (s *Server) handleMeshInvitesList(w http.ResponseWriter, r *http.Request) {
	now := s.meshPairing.now()
	nowNano := now.UnixNano()
	invitesVer := s.meshPairing.invitesVersion.Load()
	peersVer := s.meshPairing.peersVersion.Load()
	lanFnPtr := s.lanIPsFnPtr()
	hostPort := s.resolveHostPort(r)
	pebbleLinked := s.pebbleClient != nil

	if snap := s.invitesRespCache.Load(); snap != nil &&
		nowNano < snap.expiresAt &&
		snap.invitesVersion == invitesVer &&
		snap.peersVersion == peersVer &&
		snap.lanIPsFnPtr == lanFnPtr &&
		snap.hostPort == hostPort &&
		snap.pebbleLinked == pebbleLinked {
		writePreEncodedJSONWithLength(w, http.StatusOK, snap.jsonBytes, snap.contentLength)
		return
	}

	s.meshPairing.mu.Lock()
	s.meshPairing.pruneInvitesLocked(now)
	invites := s.meshPairing.snapshotInvitesLocked()
	peers := s.meshPairing.snapshotPeersLocked()
	nextExpiry := int64(math.MaxInt64)
	for _, inv := range s.meshPairing.invites {
		if exp := inv.expiresAtTime.UnixNano(); exp < nextExpiry {
			nextExpiry = exp
		}
	}
	invitesVer = s.meshPairing.invitesVersion.Load()
	peersVer = s.meshPairing.peersVersion.Load()
	s.meshPairing.mu.Unlock()

	peers = s.mergePebbleMeshPeers(r.Context(), r, peers)

	encoded := appendMeshInvitesListJSON(make([]byte, 0, 64+len(invites)*256+len(peers)*220), invites, peers)
	expiresAt := nextExpiry
	if pebbleLinked {
		if ttlExp := now.Add(peersRespCacheTTL).UnixNano(); ttlExp < expiresAt {
			expiresAt = ttlExp
		}
	}
	clHeader := contentLengthHeader(len(encoded))
	s.invitesRespCache.Store(&cachedInvitesRespPayload{
		jsonBytes:      encoded,
		contentLength:  clHeader,
		expiresAt:      expiresAt,
		invitesVersion: invitesVer,
		peersVersion:   peersVer,
		lanIPsFnPtr:    lanFnPtr,
		hostPort:       hostPort,
		pebbleLinked:   pebbleLinked,
	})
	writePreEncodedJSONWithLength(w, http.StatusOK, encoded, clHeader)
}

func normalizeDeviceName(primary, fallback string) string {
	name := strings.TrimSpace(primary)
	if name == "" {
		name = strings.TrimSpace(fallback)
	}
	if name == "" {
		name = "Paired Device"
	}
	if len(name) > 128 {
		name = name[:128]
	}
	return name
}

func (s *Server) handleMeshJoin(w http.ResponseWriter, r *http.Request) {
	now := s.meshPairing.now()
	clientIP := remoteIPString(r.RemoteAddr)

	if !s.meshPairing.checkJoinRateLimit(clientIP, now) {
		writeCodeError(w, http.StatusTooManyRequests, "rate_limited", "too many pairing requests")
		return
	}

	var body struct {
		InviteID        string `json:"inviteId"`
		Token           string `json:"token"`
		EnrollToken     string `json:"enrollToken"`
		DeviceName      string `json:"deviceName"`
		Name            string `json:"name"`
		OS              string `json:"os"`
		Arch            string `json:"arch"`
		PeerID          string `json:"peerId"`
		HostURL         string `json:"hostUrl"`
		Direction       string `json:"direction"`
		TargetMeshID    string `json:"targetMeshId"`
		TargetMeshName  string `json:"targetMeshName"`
		TargetHostURL   string `json:"targetHostUrl"`
		TargetInviteURI string `json:"targetInviteUri"`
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
		writeCodeError(w, http.StatusUnauthorized, "invalid_token", "token is required")
		return
	}

	inviteID := strings.TrimSpace(body.InviteID)
	deviceName := normalizeDeviceName(body.DeviceName, body.Name)

	reqPeerID := strings.TrimSpace(body.PeerID)
	reqOS := strings.TrimSpace(body.OS)
	reqArch := strings.TrimSpace(body.Arch)

	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(now)

	var matched *MeshInvite
	if inviteID != "" {
		matched = s.meshPairing.invites[inviteID]
		if matched == nil {
			s.meshPairing.mu.Unlock()
			writeCodeError(w, http.StatusUnauthorized, "invalid_or_expired_invite", "invite not found")
			return
		}
		if !now.Before(matched.expiresAtTime) {
			delete(s.meshPairing.invites, matched.ID)
			s.meshPairing.invitesVersion.Add(1)
			s.meshPairing.mu.Unlock()
			writeCodeError(w, http.StatusUnauthorized, "invite_expired", "invite has expired")
			return
		}
		if matched.UsedCount >= matched.MaxUses {
			s.meshPairing.mu.Unlock()
			writeCodeError(w, http.StatusUnauthorized, "invite_exhausted", "invite max uses exhausted")
			return
		}
		if subtle.ConstantTimeCompare([]byte(token), []byte(matched.EnrollToken)) != 1 {
			s.meshPairing.mu.Unlock()
			writeCodeError(w, http.StatusUnauthorized, "invalid_token", "invalid invite token")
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
			writeCodeError(w, http.StatusUnauthorized, "invalid_or_expired_invite", "invite is invalid, expired, or exhausted")
			return
		}
	}

	// Forbid silently overwriting an already-paired PeerID.
	if reqPeerID != "" && s.meshPairing.hasPairedPeerIDLocked(reqPeerID) {
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "peer_already_paired", "peer id is already paired")
		return
	}

	// Burn invite use immediately so the invite token cannot be replayed while awaiting host confirmation.
	matched.UsedCount++
	s.meshPairing.invitesVersion.Add(1)
	hostURL := matched.HostURL
	matchedInviteID := matched.ID
	isPullEnrollInvite := matched.PullEnroll
	if matched.UsedCount >= matched.MaxUses {
		delete(s.meshPairing.invites, matched.ID)
	}

	// Pre-authorized single-use pull-enroll invite (minted by an authenticated existing Mesh member
	// and redeemed by a newly approved computer joining this Mesh).
	if isPullEnrollInvite {
		s.meshPairing.mu.Unlock()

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
		tokenHash := hashSessionToken(sessionToken)
		meshID := s.currentMeshID()
		var timeBuf [32]byte
		nowStr := string(now.AppendFormat(timeBuf[:0], time.RFC3339))
		createdID := "peer_" + newPeerHex
		peerID := reqPeerID
		if peerID == "" {
			peerID = createdID
		}
		online := true
		newPeer := &MeshPeer{
			ID:               createdID,
			PeerID:           peerID,
			DeviceName:       deviceName,
			OS:               reqOS,
			Arch:             reqArch,
			HostURL:          strings.TrimSpace(body.HostURL),
			Online:           &online,
			Source:           "mesh-pull",
			JoinedAt:         nowStr,
			LastSeenAt:       nowStr,
			SessionTokenHash: tokenHash,
		}
		s.meshPairing.mu.Lock()
		s.meshPairing.putPeerLocked(newPeer)
		s.meshPairing.peerIDs[createdID] = struct{}{}
		if peerID != "" {
			s.meshPairing.peerIDs[peerID] = struct{}{}
		}
		s.meshPairing.rebuildTokenIndexLocked()
		localPeers := s.meshPairing.snapshotPeersLocked()
		s.meshPairing.mu.Unlock()

		mergedPeers := s.mergePebbleMeshPeers(r.Context(), r, localPeers)
		s.meshPairing.schedulePersist()
		if s.events != nil && s.events.subCount.Load() > 0 {
			s.broadcastEvent("peers_updated", map[string]any{"reason": "peer_pulled", "peerId": createdID})
		}

		bootstrap := MeshBootstrap{
			MeshID:        meshID,
			InviterPeerID: s.nodeID,
			InviterName:   s.hostname,
			HostURL:       hostURL,
			SessionToken:  sessionToken,
			Role:          "peer",
			Direction:     "pull",
			Peers:         mergedPeers,
		}
		raw := appendMeshJoinApprovedJSON(make([]byte, 0, 512+len(mergedPeers)*256), "", &bootstrap)
		writePreEncodedJSON(w, http.StatusOK, raw)
		return
	}
	s.meshPairing.mu.Unlock()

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

	direction := strings.ToLower(strings.TrimSpace(body.Direction))
	if direction != "pull" {
		direction = "join"
	}

	expiresAt := now.Add(pendingJoinRequestTTL)
	pending := &PendingJoinRequest{
		ID:              "req_" + reqIDHex,
		InviteID:        matchedInviteID,
		DeviceName:      deviceName,
		OS:              reqOS,
		Arch:            reqArch,
		PeerID:          reqPeerID,
		RemoteAddr:      clientIP,
		HostURL:         hostURL,
		Direction:       direction,
		TargetMeshID:    strings.TrimSpace(body.TargetMeshID),
		TargetMeshName:  strings.TrimSpace(body.TargetMeshName),
		TargetHostURL:   strings.TrimSpace(body.TargetHostURL),
		TargetInviteURI: strings.TrimSpace(body.TargetInviteURI),
		SASCode:         sasCode,
		Status:          "pending",
		CreatedAt:       now.Format(time.RFC3339),
		ExpiresAt:       expiresAt.Format(time.RFC3339),
		pollNonce:       pollNonce,
		createdAtTime:   now,
		expiresAtTime:   expiresAt,
		notifyCh:        make(chan struct{}),
	}
	s.meshPairing.mu.Lock()
	s.meshPairing.pendingJoins[pending.ID] = pending
	s.meshPairing.pendingJoinsVersion.Add(1)
	s.meshPairing.mu.Unlock()

	if s.events != nil && s.events.subCount.Load() > 0 {
		s.broadcastEvent("pairing_request", map[string]any{
			"requestId":      pending.ID,
			"inviteId":       pending.InviteID,
			"deviceName":     pending.DeviceName,
			"os":             pending.OS,
			"arch":           pending.Arch,
			"peerId":         pending.PeerID,
			"remoteAddr":     pending.RemoteAddr,
			"direction":      pending.Direction,
			"targetMeshId":   pending.TargetMeshID,
			"targetMeshName": pending.TargetMeshName,
			"sasCode":        pending.SASCode,
			"status":         pending.Status,
			"createdAt":      pending.CreatedAt,
			"expiresAt":      pending.ExpiresAt,
		})
	}

	var respBuf [384]byte
	writePreEncodedJSON(w, http.StatusAccepted, appendMeshJoinPendingJSON(respBuf[:0], pending.ID, pending.SASCode, pollNonce, "", pending.ExpiresAt))
}

func (s *Server) handleMeshLANJoin(w http.ResponseWriter, r *http.Request) {
	if !isPrivateOrLoopbackRemoteAddr(r.RemoteAddr) {
		writeCodeError(w, http.StatusForbidden, "lan_only", "LAN pairing is only available on a private local network")
		return
	}

	now := s.meshPairing.now()
	clientIP := remoteIPString(r.RemoteAddr)

	if !s.meshPairing.checkJoinRateLimit(clientIP, now) {
		writeCodeError(w, http.StatusTooManyRequests, "rate_limited", "too many pairing requests")
		return
	}

	var body struct {
		DeviceName string `json:"deviceName"`
		Name       string `json:"name"`
		OS         string `json:"os"`
		Arch       string `json:"arch"`
		PeerID     string `json:"peerId"`
	}
	if err := decodeJSON(r, &body, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	deviceName := normalizeDeviceName(body.DeviceName, body.Name)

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

	hostURL := s.bestReachableHostURL(r)

	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(now)

	if reqPeerID != "" && s.meshPairing.hasPairedPeerIDLocked(reqPeerID) {
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "peer_already_paired", "peer id is already paired")
		return
	}

	expiresAt := now.Add(pendingJoinRequestTTL)
	pending := &PendingJoinRequest{
		ID:            "req_" + reqIDHex,
		InviteID:      "lan",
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
		notifyCh:      make(chan struct{}),
	}
	s.meshPairing.pendingJoins[pending.ID] = pending
	s.meshPairing.pendingJoinsVersion.Add(1)
	inviterName := s.hostname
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

	var respBuf [448]byte
	writePreEncodedJSON(w, http.StatusAccepted, appendMeshJoinPendingJSON(respBuf[:0], pending.ID, pending.SASCode, pollNonce, inviterName, pending.ExpiresAt))
}

var (
	hostOnlyErrorJSON           = []byte("{\"code\":\"host_only\",\"error\":\"host session required\"}\n")
	joinPollNonceRequiredJSON   = []byte("{\"code\":\"invalid_poll_nonce\",\"error\":\"join poll nonce is required\"}\n")
	joinRequestNotFoundJSON     = []byte("{\"code\":\"join_request_not_found\",\"error\":\"join request not found\"}\n")
	invalidJoinPollNonceJSON    = []byte("{\"code\":\"invalid_poll_nonce\",\"error\":\"invalid join poll nonce\"}\n")
	bootstrapAlreadyClaimedJSON = []byte("{\"code\":\"bootstrap_already_claimed\",\"error\":\"pairing bootstrap already claimed\"}\n")
)

type meshJoinRequestsListResponse struct {
	Requests []PendingJoinRequest `json:"requests"`
}

type joinRequestApprovedPollResponse struct {
	Status    string         `json:"status"`
	RequestID string         `json:"requestId"`
	Bootstrap *MeshBootstrap `json:"bootstrap"`
}

func appendPeersUpdatedInviteEventJSON(dst []byte, reason, inviteID string) []byte {
	dst = append(dst, `{"inviteId":`...)
	dst = appendJSONString(dst, inviteID)
	dst = append(dst, `,"reason":`...)
	dst = appendJSONString(dst, reason)
	return append(dst, '}')
}

func appendMeshInviteCreatedJSON(dst []byte, inv *MeshInvite) []byte {
	dst = append(dst, `{"invite":`...)
	dst = appendMeshInviteJSON(dst, inv)
	return append(dst, "}\n"...)
}

func appendMeshBootstrapJSON(dst []byte, bs *MeshBootstrap) []byte {
	if bs == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, `{"meshId":`...)
	dst = appendJSONString(dst, bs.MeshID)
	dst = append(dst, `,"inviterPeerId":`...)
	dst = appendJSONString(dst, bs.InviterPeerID)
	dst = append(dst, `,"inviterName":`...)
	dst = appendJSONString(dst, bs.InviterName)
	dst = append(dst, `,"hostUrl":`...)
	dst = appendJSONString(dst, bs.HostURL)
	dst = append(dst, `,"sessionToken":`...)
	dst = appendJSONString(dst, bs.SessionToken)
	dst = append(dst, `,"role":`...)
	dst = appendJSONString(dst, bs.Role)
	if bs.Direction != "" {
		dst = append(dst, `,"direction":`...)
		dst = appendJSONString(dst, bs.Direction)
	}
	dst = append(dst, `,"peers":`...)
	if bs.Peers == nil {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, '[')
		for i := range bs.Peers {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendMeshPeerJSONMode(dst, &bs.Peers[i], false)
		}
		dst = append(dst, ']')
	}
	return append(dst, '}')
}

func appendMeshJoinApprovedJSON(dst []byte, requestID string, bs *MeshBootstrap) []byte {
	dst = append(dst, `{"status":"approved"`...)
	if requestID != "" {
		dst = append(dst, `,"requestId":`...)
		dst = appendJSONString(dst, requestID)
	}
	dst = append(dst, `,"bootstrap":`...)
	dst = appendMeshBootstrapJSON(dst, bs)
	return append(dst, "}\n"...)
}

func appendMeshJoinPendingJSON(dst []byte, requestID, sasCode, pollNonce, inviterName, expiresAt string) []byte {
	dst = append(dst, `{"status":"pending","requestId":`...)
	dst = appendJSONString(dst, requestID)
	dst = append(dst, `,"sasCode":`...)
	dst = appendJSONString(dst, sasCode)
	dst = append(dst, `,"pollNonce":`...)
	dst = appendJSONString(dst, pollNonce)
	if inviterName != "" {
		dst = append(dst, `,"inviterName":`...)
		dst = appendJSONString(dst, inviterName)
	}
	dst = append(dst, `,"expiresAt":`...)
	dst = appendJSONString(dst, expiresAt)
	return append(dst, "}\n"...)
}

func appendJoinPollResponseJSON(dst []byte, status, requestID, sasCode, expiresAt string) []byte {
	dst = append(dst, `{"status":`...)
	dst = appendJSONString(dst, status)
	dst = append(dst, `,"requestId":`...)
	dst = appendJSONString(dst, requestID)
	if status == "pending" {
		dst = append(dst, `,"sasCode":`...)
		dst = appendJSONString(dst, sasCode)
		dst = append(dst, `,"expiresAt":`...)
		dst = appendJSONString(dst, expiresAt)
	}
	dst = append(dst, "}\n"...)
	return dst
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

func (s *Server) handleMeshJoinRequestsList(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
		return
	}
	now := s.meshPairing.now()
	nowNano := now.UnixNano()
	ver := s.meshPairing.pendingJoinsVersion.Load()

	if snap := s.pendingJoinsRespCache.Load(); snap != nil &&
		nowNano < snap.nextExpiryNano &&
		snap.pendingJoinsVersion == ver {
		writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
		return
	}

	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(now)
	requests := s.meshPairing.snapshotPendingJoinsLocked()
	nextExpiry := int64(math.MaxInt64)
	for _, req := range s.meshPairing.pendingJoins {
		if req.Status == "pending" {
			if exp := req.expiresAtTime.UnixNano(); exp < nextExpiry {
				nextExpiry = exp
			}
		}
	}
	ver = s.meshPairing.pendingJoinsVersion.Load()
	s.meshPairing.mu.Unlock()

	encoded := appendMeshJoinRequestsListJSON(make([]byte, 0, 32+len(requests)*256), requests)
	s.pendingJoinsRespCache.Store(&cachedPendingJoinsRespPayload{
		jsonBytes:           encoded,
		nextExpiryNano:      nextExpiry,
		pendingJoinsVersion: ver,
	})
	writePreEncodedJSON(w, http.StatusOK, encoded)
}

func (s *Server) handleMeshJoinRequestPoll(w http.ResponseWriter, r *http.Request) {
	id := trimASCIIWhitespace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "request id is required")
		return
	}
	nonce := trimASCIIWhitespace(headerFirstFast(r.Header, joinPollNonceHeader))
	if nonce == "" {
		writePreEncodedJSON(w, http.StatusUnauthorized, joinPollNonceRequiredJSON)
		return
	}

	waitParam := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "wait"))
	shouldWait := waitParam == "1" || strings.EqualFold(waitParam, "true")

	now := s.meshPairing.now()

	var (
		status        string
		sasCode       string
		expiresAt     string
		expiresAtTime time.Time
		notifyCh      chan struct{}
		bs            *MeshBootstrap
		needWait      bool
	)

	// Read-only fast path: avoid acquiring exclusive write lock on high-frequency
	// pending polls when no pending join requests have expired and no bootstrap is claimed.
	s.meshPairing.mu.RLock()
	needsPrune := s.meshPairing.hasExpiredPendingJoinsLocked(now)
	req := s.meshPairing.pendingJoins[id]
	if !needsPrune && (req == nil || req.Status != "approved") {
		if req == nil {
			s.meshPairing.mu.RUnlock()
			writePreEncodedJSON(w, http.StatusNotFound, joinRequestNotFoundJSON)
			return
		}
		if subtle.ConstantTimeCompare([]byte(nonce), []byte(req.pollNonce)) != 1 {
			s.meshPairing.mu.RUnlock()
			writePreEncodedJSON(w, http.StatusUnauthorized, invalidJoinPollNonceJSON)
			return
		}
		status = req.Status
		sasCode = req.SASCode
		expiresAt = req.ExpiresAt
		expiresAtTime = req.expiresAtTime
		notifyCh = req.notifyCh
		needWait = shouldWait && status == "pending" && notifyCh != nil
		s.meshPairing.mu.RUnlock()
	} else {
		s.meshPairing.mu.RUnlock()
		s.meshPairing.mu.Lock()
		s.meshPairing.prunePendingJoinsLocked(now)
		req = s.meshPairing.pendingJoins[id]
		if req == nil {
			s.meshPairing.mu.Unlock()
			writePreEncodedJSON(w, http.StatusNotFound, joinRequestNotFoundJSON)
			return
		}
		if subtle.ConstantTimeCompare([]byte(nonce), []byte(req.pollNonce)) != 1 {
			s.meshPairing.mu.Unlock()
			writePreEncodedJSON(w, http.StatusUnauthorized, invalidJoinPollNonceJSON)
			return
		}
		status = req.Status
		sasCode = req.SASCode
		expiresAt = req.ExpiresAt
		expiresAtTime = req.expiresAtTime
		notifyCh = req.notifyCh
		needWait = shouldWait && status == "pending" && notifyCh != nil
		if !needWait && status == "approved" {
			if req.bootstrap == nil {
				s.meshPairing.mu.Unlock()
				writePreEncodedJSON(w, http.StatusGone, bootstrapAlreadyClaimedJSON)
				return
			}
			cp := *req.bootstrap
			bs = &cp
			req.bootstrap = nil
		}
		s.meshPairing.mu.Unlock()
	}

	if needWait {
		waitDur := joinPollMaxWait
		if rem := expiresAtTime.Sub(now); rem > 0 && rem < waitDur {
			waitDur = rem
		} else if rem <= 0 {
			waitDur = 0
		}

		if waitDur > 0 {
			timer := time.NewTimer(waitDur)
			select {
			case <-notifyCh:
				timer.Stop()
			case <-timer.C:
			case <-r.Context().Done():
				timer.Stop()
				return
			}
		}

		now = s.meshPairing.now()
		s.meshPairing.mu.Lock()
		s.meshPairing.prunePendingJoinsLocked(now)
		req = s.meshPairing.pendingJoins[id]
		if req == nil {
			s.meshPairing.mu.Unlock()
			writePreEncodedJSON(w, http.StatusNotFound, joinRequestNotFoundJSON)
			return
		}
		status = req.Status
		sasCode = req.SASCode
		expiresAt = req.ExpiresAt
		if status == "approved" {
			if req.bootstrap == nil {
				s.meshPairing.mu.Unlock()
				writePreEncodedJSON(w, http.StatusGone, bootstrapAlreadyClaimedJSON)
				return
			}
			cp := *req.bootstrap
			bs = &cp
			req.bootstrap = nil
		}
		s.meshPairing.mu.Unlock()
	}

	if status == "approved" {
		estPeers := 0
		if bs != nil {
			estPeers = len(bs.Peers)
		}
		raw := appendMeshJoinApprovedJSON(make([]byte, 0, 512+estPeers*256), id, bs)
		writePreEncodedJSON(w, http.StatusOK, raw)
		return
	}

	var stackBuf [256]byte
	encoded := appendJoinPollResponseJSON(stackBuf[:0], status, id, sasCode, expiresAt)
	writePreEncodedJSON(w, http.StatusOK, encoded)
}

func (s *Server) handleMeshJoinRequestApprove(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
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
		writeCodeError(w, http.StatusNotFound, "join_request_not_found", "join request not found")
		return
	}
	if req.Status != "pending" {
		st := req.Status
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "join_request_"+st, "join request is no longer pending")
		return
	}
	deviceName := req.DeviceName
	sasCode := req.SASCode
	reqDirection := req.Direction
	reqTargetMeshName := req.TargetMeshName
	reqTargetInviteURI := req.TargetInviteURI
	s.meshPairing.mu.Unlock()

	// Mandatory host OS owner authentication (Touch ID / macOS login password / host PIN).
	reason := fmt.Sprintf("Approve pairing request from %s (code %s)", deviceName, sasCode)
	if reqDirection == "pull" && reqTargetMeshName != "" {
		reason = fmt.Sprintf("Join %s requested by %s (code %s)", reqTargetMeshName, deviceName, sasCode)
	}
	if !s.requireHostOwnerAuth(w, r, reason) {
		return
	}

	// If this is a pull-enroll request from an existing Mesh member, register this host into the target Mesh.
	var pulledBootstrap *MeshBootstrap
	if reqDirection == "pull" && reqTargetInviteURI != "" {
		bs, pullErr := s.completePullEnroll(r.Context(), reqTargetInviteURI, s.bestReachableHostURL(r))
		if pullErr != nil {
			writeCodeError(w, http.StatusBadGateway, "pull_enroll_failed", fmt.Sprintf("failed to join target mesh: %v", pullErr))
			return
		}
		pulledBootstrap = &bs
		if pulledBootstrap.MeshID != "" {
			// Back up the old standalone/mesh profile before switching to the target Mesh.
			if _, swErr := s.switchMeshProfile(pulledBootstrap.MeshID, reqTargetMeshName); swErr != nil {
				writeCodeError(w, http.StatusInternalServerError, "mesh_profile_switch_failed", fmt.Sprintf("failed to switch mesh profile: %v", swErr))
				return
			}
		}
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

	// Compute SHA-256 hash and meshID outside the mutex.
	tokenHash := hashSessionToken(sessionToken)
	meshID := s.defaultMeshID()
	approveNow := s.meshPairing.now()
	nowStr := approveNow.Format(time.RFC3339)

	s.meshPairing.mu.Lock()
	s.meshPairing.prunePendingJoinsLocked(approveNow)
	req = s.meshPairing.pendingJoins[id]
	if req == nil {
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusNotFound, "join_request_not_found", "join request not found")
		return
	}
	if req.Status != "pending" {
		st := req.Status
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "join_request_"+st, "join request is no longer pending")
		return
	}
	if req.PeerID != "" && s.meshPairing.hasPairedPeerIDLocked(req.PeerID) {
		req.Status = "rejected"
		req.bootstrap = nil
		req.signalResolvedLocked()
		s.meshPairing.pendingJoinsVersion.Add(1)
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "peer_already_paired", "peer id is already paired")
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
		SessionTokenHash: tokenHash,
	}
	s.meshPairing.putPeerLocked(newPeer)
	s.meshPairing.peerIDs[createdID] = struct{}{}
	if peerID != "" {
		s.meshPairing.peerIDs[peerID] = struct{}{}
	}
	s.meshPairing.rebuildTokenIndexLocked()

	hostURL := req.HostURL
	localPeers := s.meshPairing.snapshotPeersLocked()
	peerDTO := *newPeer
	peerDTO.SessionTokenHash = ""

	bootstrap := MeshBootstrap{
		MeshID:        meshID,
		InviterPeerID: s.nodeID,
		InviterName:   s.hostname,
		HostURL:       hostURL,
		SessionToken:  sessionToken,
		Role:          "client",
		Direction:     reqDirection,
		Peers:         localPeers,
	}
	if pulledBootstrap != nil && pulledBootstrap.MeshID != "" {
		bootstrap.MeshID = pulledBootstrap.MeshID
	}

	if s.pebbleClient == nil && hostURL != "" {
		req.Status = "approved"
		req.bootstrap = &bootstrap
		req.signalResolvedLocked()
		s.meshPairing.pendingJoinsVersion.Add(1)
		s.meshPairing.mu.Unlock()
	} else {
		s.meshPairing.mu.Unlock()

		bootstrap.Peers = s.mergePebbleMeshPeers(r.Context(), r, localPeers)
		if bootstrap.HostURL == "" {
			bootstrap.HostURL = s.bestReachableHostURL(r)
		}

		s.meshPairing.mu.Lock()
		if cur := s.meshPairing.pendingJoins[id]; cur != nil {
			cur.Status = "approved"
			cur.bootstrap = &bootstrap
			cur.signalResolvedLocked()
			s.meshPairing.pendingJoinsVersion.Add(1)
		}
		s.meshPairing.mu.Unlock()
	}

	// Schedule coalesced async persistence outside the mutex.
	s.meshPairing.schedulePersist()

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

var pullEnrollHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	},
}

type pullEnrollPayload struct {
	InviteID   string `json:"inviteId"`
	Token      string `json:"token"`
	DeviceName string `json:"deviceName"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	PeerID     string `json:"peerId"`
	HostURL    string `json:"hostUrl"`
}

func (s *Server) completePullEnroll(ctx context.Context, rawInviteURI, selfHostURL string) (MeshBootstrap, error) {
	u, err := url.Parse(strings.TrimSpace(rawInviteURI))
	if err != nil {
		return MeshBootstrap{}, fmt.Errorf("invalid target invite uri: %w", err)
	}
	q := u.Query()
	targetHost := strings.TrimRight(strings.TrimSpace(q.Get("host")), "/")
	token := strings.TrimSpace(q.Get("token"))
	inviteID := strings.TrimSpace(q.Get("invite"))
	if targetHost == "" || token == "" {
		return MeshBootstrap{}, errors.New("target invite uri missing host or token")
	}

	payload := pullEnrollPayload{
		InviteID:   inviteID,
		Token:      token,
		DeviceName: s.hostname,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		PeerID:     s.nodeID,
		HostURL:    selfHostURL,
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return MeshBootstrap{}, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetHost+"/api/mesh/join", bytes.NewReader(rawBody))
	if err != nil {
		return MeshBootstrap{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	resp, err := pullEnrollHTTPClient.Do(httpReq)
	if err != nil {
		return MeshBootstrap{}, err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return MeshBootstrap{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return MeshBootstrap{}, fmt.Errorf("target mesh returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var env struct {
		Status    string        `json:"status"`
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	if err := json.Unmarshal(respBytes, &env); err != nil {
		return MeshBootstrap{}, err
	}
	return env.Bootstrap, nil
}

func (s *Server) handleMeshJoinRequestReject(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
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
		writeCodeError(w, http.StatusNotFound, "join_request_not_found", "join request not found")
		return
	}
	if req.Status != "pending" {
		st := req.Status
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusConflict, "join_request_"+st, "join request is no longer pending")
		return
	}
	req.Status = "rejected"
	req.bootstrap = nil
	req.signalResolvedLocked()
	s.meshPairing.pendingJoinsVersion.Add(1)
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
	peersVer := s.meshPairing.peersVersion.Load()
	lanFnPtr := s.lanIPsFnPtr()
	hostPort := s.resolveHostPort(r)
	pebbleLinked := s.pebbleClient != nil

	now := time.Now().UnixNano()
	if snap := s.peersRespCache.Load(); snap != nil &&
		now < snap.expiresAt &&
		snap.peersVersion == peersVer &&
		snap.lanIPsFnPtr == lanFnPtr &&
		snap.hostPort == hostPort &&
		snap.pebbleLinked == pebbleLinked {
		writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
		return
	}

	raw, err := s.peersRespFlight.Do("peers|"+hostPort, func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Second)
		defer cancel()

		s.meshPairing.mu.RLock()
		localPeers := s.meshPairing.snapshotPeersLocked()
		ver := s.meshPairing.peersVersion.Load()
		s.meshPairing.mu.RUnlock()

		peers := s.mergePebbleMeshPeers(ctx, r, localPeers)
		encoded := appendPeersResponseJSON(make([]byte, 0, 16+len(peers)*384), peers)
		s.peersRespCache.Store(&cachedPeersRespPayload{
			jsonBytes:    encoded,
			expiresAt:    time.Now().Add(peersRespCacheTTL).UnixNano(),
			peersVersion: ver,
			lanIPsFnPtr:  lanFnPtr,
			hostPort:     hostPort,
			pebbleLinked: pebbleLinked,
		})
		return encoded, nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writePreEncodedJSON(w, http.StatusOK, raw)
}

func (s *Server) mergePebbleMeshPeers(ctx context.Context, r *http.Request, localPeers []MeshPeer) []MeshPeer {
	if s.pebbleClient == nil {
		return localPeers
	}
	pebblePeers, err := s.pebbleClient.FetchMeshPeers(ctx)
	if err != nil || len(pebblePeers) == 0 {
		return localPeers
	}

	var (
		localByID     map[string]MeshPeer
		localByPeerID map[string]MeshPeer
	)
	if len(localPeers) > 0 {
		localByID = make(map[string]MeshPeer, len(localPeers))
		localByPeerID = make(map[string]MeshPeer, len(localPeers))
		for _, lp := range localPeers {
			if lp.ID != "" {
				localByID[lp.ID] = lp
			}
			if lp.PeerID != "" {
				localByPeerID[lp.PeerID] = lp
			}
		}
	}

	nowStr := s.meshPairing.now().Format(time.RFC3339)
	needDedup := len(localPeers) > 0 || len(pebblePeers) > 1
	var seenID, seenPeerID map[string]struct{}
	if needDedup {
		seenID = make(map[string]struct{}, len(pebblePeers)+len(localPeers))
		seenPeerID = make(map[string]struct{}, len(pebblePeers)+len(localPeers))
	}
	merged := make([]MeshPeer, 0, len(pebblePeers)+len(localPeers))

	for i := range pebblePeers {
		pp := &pebblePeers[i]
		if needDedup {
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
		}

		onlinePtr := &meshPeerBoolFalse
		if pp.Online {
			onlinePtr = &meshPeerBoolTrue
		}
		hostURL := pp.HostURL
		if pp.IsSelf {
			hostURL = s.bestReachableHostURL(r)
		}
		lastSeen := pp.LastSeenAt
		if lastSeen == "" {
			lastSeen = nowStr
		}
		joinedAt := lastSeen
		if len(localPeers) > 0 {
			if existing, ok := localByID[pp.ID]; ok && existing.JoinedAt != "" {
				joinedAt = existing.JoinedAt
			} else if existing, ok := localByPeerID[pp.PeerID]; ok && existing.JoinedAt != "" {
				joinedAt = existing.JoinedAt
			}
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
			Online:           onlinePtr,
			IsSelf:           pp.IsSelf,
			HostURL:          hostURL,
			DesktopTarget:    pp.DesktopTarget,
			Source:           source,
			AllowPeerView:    pp.AllowPeerView,
			AllowPeerControl: pp.AllowPeerControl,
		})
		if needDedup {
			if pp.ID != "" {
				seenID[pp.ID] = struct{}{}
			}
			if pp.PeerID != "" {
				seenPeerID[pp.PeerID] = struct{}{}
			}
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
	delete(s.meshPairing.peerIDs, targetKey)
	if removed.PeerID != "" {
		delete(s.meshPairing.peerIDs, removed.PeerID)
	}
	s.meshPairing.rebuildTokenIndexLocked()
	removedPeerID := removed.PeerID
	removed.SessionTokenHash = ""
	s.meshPairing.mu.Unlock()

	// Schedule coalesced async persistence outside the mutex.
	s.meshPairing.schedulePersist()

	// Immediately terminate any active WebSocket or SSE sessions belonging to the revoked peer.
	s.peerSessions.revoke(targetKey)
	if removedPeerID != "" && removedPeerID != targetKey {
		s.peerSessions.revoke(removedPeerID)
	}

	s.broadcastEvent("peers_updated", map[string]any{"reason": "peer_revoked", "peerId": targetKey})

	writePreEncodedJSON(w, http.StatusOK, desktopOKJSON)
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

	writePreEncodedJSON(w, http.StatusOK, b)
}

func (s *Server) handleMeshLeave(w http.ResponseWriter, r *http.Request) {
	isHost := isHostRequest(r)
	tokenHash, hasVerified := r.Context().Value(verifiedTokenHashCtxKey{}).(string)
	if !isHost && !hasVerified {
		tokenHash = hashSessionToken(extractRequestToken(r))
		if !s.meshPairing.validateSessionTokenHash(tokenHash) {
			writeCodeError(w, http.StatusUnauthorized, "unauthorized", "authentication required to leave network")
			return
		}
	}

	scope, err := decodeMeshLeaveScope(r)
	if err != nil {
		writeCodeError(w, http.StatusBadRequest, "invalid_json", "invalid json body")
		return
	}
	if scope != "network" && scope != "self" {
		writeCodeError(w, http.StatusBadRequest, "invalid_scope", "invalid scope: must be network or self")
		return
	}

	var timeBuf [32]byte
	nowStr := string(s.meshPairing.now().AppendFormat(timeBuf[:0], time.RFC3339))

	if scope == "self" {
		if tokenHash == "" {
			tokenHash = hashSessionToken(extractRequestToken(r))
		}
		if tokenHash == "" {
			writeCodeError(w, http.StatusBadRequest, "session_token_required", "session token required for self leave")
			return
		}
		s.meshPairing.mu.Lock()
		targetKey, removed := s.meshPairing.findPeerByTokenHashLocked(tokenHash)
		if targetKey == "" || removed == nil {
			s.meshPairing.mu.Unlock()
			writeCodeError(w, http.StatusBadRequest, "session_token_required", "session token required for self leave")
			return
		}
		s.meshPairing.deletePeerLocked(targetKey)
		delete(s.meshPairing.peerIDs, targetKey)
		if removed.PeerID != "" {
			delete(s.meshPairing.peerIDs, removed.PeerID)
		}
		s.meshPairing.rebuildTokenIndexLocked()
		if err := s.meshPairing.persistPeersLocked(); err != nil {
			s.meshPairing.putPeerLocked(removed)
			s.meshPairing.peerIDs[targetKey] = struct{}{}
			if removed.PeerID != "" {
				s.meshPairing.peerIDs[removed.PeerID] = struct{}{}
			}
			s.meshPairing.rebuildTokenIndexLocked()
			s.meshPairing.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to persist paired peers")
			return
		}
		removedPeerID := removed.PeerID
		s.meshPairing.mu.Unlock()

		s.peerSessions.revoke(targetKey)
		if removedPeerID != "" && removedPeerID != targetKey {
			s.peerSessions.revoke(removedPeerID)
		}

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

	// Full mesh network teardown: back up current Mesh profile first, then clear all paired peers, active invites, and persisted membership state.
	if s.meshPairing.hasPeers() {
		_, _ = s.backupCurrentMeshProfile("", "")
	}
	var clearedPeers, clearedInvites int
	s.meshPairing.mu.Lock()
	clearedPeers = len(s.meshPairing.peers)
	clearedInvites = len(s.meshPairing.invites)
	if clearedPeers > 0 || clearedInvites > 0 || !s.meshPairing.persistedEmpty.Load() {
		prevPeers := s.meshPairing.peers
		prevInvites := s.meshPairing.invites
		prevPersistedEmpty := s.meshPairing.persistedEmpty.Load()

		if clearedPeers > 0 {
			s.meshPairing.peers = make(map[string]*MeshPeer)
			clear(s.meshPairing.peerIDs)
			clear(s.meshPairing.tokenHashIndex)
			clear(s.meshPairing.peerIDIndex)
			s.meshPairing.enforcedTokens.Store(0)
			s.meshPairing.peersVersion.Add(1)
			s.meshPairing.rebuildTokenIndexLocked()
		}
		if clearedInvites > 0 {
			s.meshPairing.invites = make(map[string]*MeshInvite)
			s.meshPairing.invitesVersion.Add(1)
		}
		if err := s.meshPairing.persistPeersLocked(); err != nil {
			s.meshPairing.peers = prevPeers
			s.meshPairing.invites = prevInvites
			s.meshPairing.persistedEmpty.Store(prevPersistedEmpty)
			s.meshPairing.rebuildIndexesLocked()
			for id, p := range prevPeers {
				s.meshPairing.peerIDs[id] = struct{}{}
				if p != nil && p.PeerID != "" {
					s.meshPairing.peerIDs[p.PeerID] = struct{}{}
				}
			}
			s.meshPairing.rebuildTokenIndexLocked()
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
