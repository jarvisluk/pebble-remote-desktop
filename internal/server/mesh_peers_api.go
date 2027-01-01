package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/pairing"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

type meshPeersMergeResult struct {
	peers                   []MeshPeer
	degraded                bool
	pebbleDaemonUnreachable bool
	syncError               string
}

func isRemoteComputerPeer(p MeshPeer) bool {
	if p.IsSelf {
		return false
	}
	osName := strings.ToLower(strings.TrimSpace(p.OS))
	switch osName {
	case "ios", "ipados", "android", "watchos", "tvos", "visionos":
		return false
	}
	if osName == "darwin" || osName == "macos" || osName == "mac" ||
		osName == "windows" || osName == "win32" || osName == "win" ||
		osName == "linux" || strings.HasPrefix(osName, "windows") ||
		strings.HasPrefix(osName, "linux") || strings.HasPrefix(osName, "darwin") ||
		strings.HasPrefix(osName, "mac") {
		return true
	}
	return strings.TrimSpace(p.HostURL) != "" || strings.TrimSpace(p.DesktopTarget) != ""
}

func hasRemoteComputerPeer(peers []MeshPeer) bool {
	for _, p := range peers {
		if isRemoteComputerPeer(p) {
			return true
		}
	}
	return false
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

	raw, err := s.buildMeshPeersResponse(r, hostPort, lanFnPtr, pebbleLinked)
	if err != nil {
		if errors.Is(err, bridge.ErrPebbleDaemonUnreachable) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error":                   err.Error(),
				"code":                    "pebble_daemon_unreachable",
				"degraded":                true,
				"pebbleDaemonUnreachable": true,
				"syncError":               err.Error(),
			})
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writePreEncodedJSON(w, http.StatusOK, raw)
}

func (s *Server) buildMeshPeersResponse(r *http.Request, hostPort string, lanFnPtr uintptr, pebbleLinked bool) ([]byte, error) {
	return s.peersRespFlight.Do("peers|"+hostPort, func() ([]byte, error) {
		if snap := s.peersRespCache.Load(); snap != nil &&
			time.Now().UnixNano() < snap.expiresAt &&
			snap.peersVersion == s.meshPairing.peersVersion.Load() &&
			snap.lanIPsFnPtr == lanFnPtr &&
			snap.hostPort == hostPort &&
			snap.pebbleLinked == pebbleLinked {
			return snap.jsonBytes, nil
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Second)
		defer cancel()

		s.meshPairing.mu.RLock()
		localPeers := s.meshPairing.snapshotPeersLocked()
		ver := s.meshPairing.peersVersion.Load()
		s.meshPairing.mu.RUnlock()

		res := s.mergePebbleMeshPeersWithStatus(ctx, r, localPeers)
		if res.degraded {
			if len(res.peers) == 0 || !hasRemoteComputerPeer(res.peers) {
				if res.syncError != "" {
					if res.pebbleDaemonUnreachable {
						return nil, fmt.Errorf("%w: %s", bridge.ErrPebbleDaemonUnreachable, res.syncError)
					}
					return nil, errors.New(res.syncError)
				}
				return nil, bridge.ErrPebbleDaemonUnreachable
			}
			encoded := appendDegradedPeersResponseJSON(
				make([]byte, 0, 128+len(res.peers)*384),
				res.peers,
				res.pebbleDaemonUnreachable,
				res.syncError,
			)
			// Do not cache degraded responses so recovery is immediate when host-daemon reconnects.
			return encoded, nil
		}

		encoded := appendPeersResponseJSON(make([]byte, 0, 16+len(res.peers)*384), res.peers)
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
}

func (s *Server) mergePebbleMeshPeers(ctx context.Context, r *http.Request, localPeers []MeshPeer) []MeshPeer {
	return s.mergePebbleMeshPeersWithStatus(ctx, r, localPeers).peers
}

func (s *Server) mergePebbleMeshPeersWithStatus(ctx context.Context, r *http.Request, localPeers []MeshPeer) meshPeersMergeResult {
	if s.pebbleClient == nil {
		return meshPeersMergeResult{peers: localPeers}
	}
	pebblePeers, err := s.pebbleClient.FetchMeshPeers(ctx)
	degraded := false
	pebbleDaemonUnreachable := false
	syncError := ""
	if err != nil {
		degraded = true
		pebbleDaemonUnreachable = errors.Is(err, bridge.ErrPebbleDaemonUnreachable)
		syncError = err.Error()
		cached := s.pebbleClient.CachedMeshPeers()
		if len(cached) == 0 {
			return meshPeersMergeResult{
				peers:                   localPeers,
				degraded:                true,
				pebbleDaemonUnreachable: pebbleDaemonUnreachable,
				syncError:               syncError,
			}
		}
		for i := range cached {
			cached[i].Online = false
		}
		pebblePeers = cached
	}
	if len(pebblePeers) == 0 {
		return meshPeersMergeResult{peers: localPeers}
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

	return meshPeersMergeResult{
		peers:                   merged,
		degraded:                degraded,
		pebbleDaemonUnreachable: pebbleDaemonUnreachable,
		syncError:               syncError,
	}
}

func (s *Server) handleMeshPeerDelete(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "peer id is required")
		return
	}

	// Resolve human-readable device name before prompting owner authentication so the OS
	// dialog displays e.g. "revoke paired device iPhone" rather than a raw internal peer ID.
	peerDisplayName := id
	s.meshPairing.mu.RLock()
	var previewPeer *MeshPeer
	if p, ok := s.meshPairing.peers[id]; ok {
		previewPeer = p
	} else if mappedID, ok := s.meshPairing.peerIDIndex[id]; ok {
		previewPeer = s.meshPairing.peers[mappedID]
	} else {
		for _, p := range s.meshPairing.peers {
			if p.PeerID == id {
				previewPeer = p
				break
			}
		}
	}
	if previewPeer != nil && strings.TrimSpace(previewPeer.DeviceName) != "" {
		peerDisplayName = strings.TrimSpace(previewPeer.DeviceName)
	}
	s.meshPairing.mu.RUnlock()

	if !s.requireHostOwnerAuthPrompt(w, r, ownerAuthPrompt{
		Action:     ownerAuthActionRevokeDevice,
		DeviceName: peerDisplayName,
		Reason:     "revoke paired device " + peerDisplayName,
	}) {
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

	s.broadcastPeersUpdated("peer_revoked", targetKey)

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
	n := 0
	var readErr error
	for n < len(stackBuf) {
		nr, err := r.Body.Read(stackBuf[n:])
		if nr > 0 {
			n += nr
		}
		if err != nil {
			readErr = err
			break
		}
	}
	if readErr == io.EOF && n == 0 {
		return "network", nil
	}
	if readErr != nil && readErr != io.EOF {
		return "", readErr
	}

	var raw []byte
	if readErr == io.EOF {
		raw = bytes.TrimSpace(stackBuf[:n])
	} else {
		overflowBuf := acquirePairingBodyBuf()
		defer releasePairingBodyBuf(overflowBuf)
		overflowBuf.Write(stackBuf[:n])
		if rErr := readLimitedBodyIntoBuf(overflowBuf, r.Body, (2<<20)-int64(n)); rErr != nil {
			return "", rErr
		}
		raw = bytes.TrimSpace(overflowBuf.Bytes())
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
	var clearedTokenHashes []string
	var backedUp bool
	prevMeshID := s.currentMeshID()
	if s.meshPairing.hasPeers() {
		clearedTokenHashes = s.meshPairing.snapshotTokenHashes()
		if _, bErr := s.backupCurrentMeshProfile("", ""); bErr == nil {
			backedUp = true
		}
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

	if len(clearedTokenHashes) > 0 && s.graceTokens != nil {
		s.graceTokens.RecordSwitchedTokenHashes(clearedTokenHashes, pairing.GraceBatchMetadata{
			Reason:           pairing.GraceReasonProfileSwitched,
			PreviousMeshID:   prevMeshID,
			CanRestoreBackup: backedUp,
		})
	}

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
