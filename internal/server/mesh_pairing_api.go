package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/compat"
	"github.com/jarvisluk/pebble-kit/mesh"
)

func (s *Server) evaluateJoinCompat(r *http.Request, bodyApp, bodyVersion string, bodyProto int, bodyCaps []string) (string, string, int, *compat.Report) {
	hdr := compat.ParseRequestDescriptor(r)
	remoteApp := compat.NormalizeApp(bodyApp)
	if remoteApp == "" {
		remoteApp = hdr.App
	}
	remoteVer := strings.TrimSpace(bodyVersion)
	if remoteVer == "" {
		remoteVer = hdr.Version
	}
	remoteProto := bodyProto
	if remoteProto <= 0 {
		remoteProto = hdr.ProtocolVersion
	}
	local := compat.EndpointDescriptor{
		App:             compat.AppPebbleDesktop,
		Version:         s.version,
		MinVersion:      s.minPeerVersion,
		ProtocolVersion: compat.CurrentProtocol,
		MinProtocol:     1,
		Capabilities:    s.capabilityNames(),
	}
	remote := compat.EndpointDescriptor{
		App:             remoteApp,
		Version:         remoteVer,
		ProtocolVersion: remoteProto,
		Capabilities:    bodyCaps,
	}
	rep := compat.Evaluate(local, remote, nil)
	return remoteApp, remoteVer, remoteProto, &rep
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
	return buildMeshPairURIInternal(hostURL, enrollToken, peerID, hostname, inviteID, meshID, meshSize, 0, nil)
}

// BuildMeshPairURIWithContext builds the unified QR pairing URI carrying meshId, meshSize,
// remote peerCount (pc), and pebbleLinked (pl=1|0) capability metadata.
func BuildMeshPairURIWithContext(hostURL, enrollToken, peerID, hostname, inviteID, meshID string, meshSize, peerCount int, pebbleLinked bool) string {
	return buildMeshPairURIInternal(hostURL, enrollToken, peerID, hostname, inviteID, meshID, meshSize, peerCount, &pebbleLinked)
}

func buildMeshPairURIInternal(hostURL, enrollToken, peerID, hostname, inviteID, meshID string, meshSize, peerCount int, pebbleLinked *bool) string {
	m := strings.TrimSpace(meshID)
	if meshSize <= 0 {
		meshSize = 1
	}
	var b strings.Builder
	b.Grow(112 + len(hostURL)*2 + len(enrollToken) + len(peerID) + len(hostname)*2 + len(inviteID) + len(m))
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
	if peerCount > 0 {
		b.WriteString("&pc=")
		b.Write(strconv.AppendInt(numBuf[:0], int64(peerCount), 10))
	}
	if pebbleLinked != nil {
		if *pebbleLinked {
			b.WriteString("&pl=1")
		} else {
			b.WriteString("&pl=0")
		}
	}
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
	peerCount := s.meshPairing.localPeerCount()
	if meshSize-1 > peerCount {
		peerCount = meshSize - 1
	}
	pebbleLinked := s.pebbleClient != nil
	now := s.meshPairing.now()
	expiresAt := now.Add(time.Duration(ttlSec) * time.Second)
	uri := BuildMeshPairURIWithContext(hostURL, enrollToken, s.nodeID, s.hostname, inviteID, meshID, meshSize, peerCount, pebbleLinked)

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
		InviteID                 string   `json:"inviteId"`
		Token                    string   `json:"token"`
		EnrollToken              string   `json:"enrollToken"`
		DeviceName               string   `json:"deviceName"`
		Name                     string   `json:"name"`
		OS                       string   `json:"os"`
		Arch                     string   `json:"arch"`
		App                      string   `json:"app"`
		Version                  string   `json:"version"`
		ClientVersion            string   `json:"clientVersion"`
		ProtocolVersion          int      `json:"protocolVersion"`
		Capabilities             []string `json:"capabilities"`
		PeerID                   string   `json:"peerId"`
		HostURL                  string   `json:"hostUrl"`
		Direction                string   `json:"direction"`
		TargetMeshID             string   `json:"targetMeshId"`
		TargetMeshName           string   `json:"targetMeshName"`
		TargetHostURL            string   `json:"targetHostUrl"`
		TargetInviteURI          string   `json:"targetInviteUri"`
		AllowReplaceNonEmptyMesh bool     `json:"allowReplaceNonEmptyMesh"`
		PebbleLinked             *bool    `json:"pebbleLinked"`
		SourcePebbleLinked       *bool    `json:"sourcePebbleLinked"`
		SourcePeerCount          int      `json:"sourcePeerCount"`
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
	reqBodyVer := strings.TrimSpace(body.Version)
	if reqBodyVer == "" {
		reqBodyVer = strings.TrimSpace(body.ClientVersion)
	}
	reqApp, reqVer, reqProto, joinCompat := s.evaluateJoinCompat(r, body.App, reqBodyVer, body.ProtocolVersion, body.Capabilities)
	if joinCompat != nil && joinCompat.Status != "" && joinCompat.Status != compat.StatusCompatible {
		w.Header().Set(compat.HeaderCompatStatus, joinCompat.Status)
	}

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

	isPullEnrollInvite := matched.PullEnroll
	hostURL := matched.HostURL
	matchedInviteID := matched.ID

	// Idempotent pending replay: if the same peer already has a pending request for this invite,
	// return the existing pending request instead of burning Uses or returning 401/409.
	if !isPullEnrollInvite && reqPeerID != "" {
		if existingPending := s.meshPairing.findPendingJoinByInviteAndPeerLocked(matchedInviteID, reqPeerID); existingPending != nil {
			reqID := existingPending.ID
			sas := existingPending.SASCode
			nonce := existingPending.pollNonce
			exp := existingPending.ExpiresAt
			s.meshPairing.mu.Unlock()
			var respBuf [384]byte
			writePreEncodedJSON(w, http.StatusAccepted, appendMeshJoinPendingJSON(respBuf[:0], reqID, sas, nonce, "", exp))
			return
		}
	}

	// Enforce MaxUses across both already-approved uses and active pending requests from distinct peers,
	// while still deferring UsedCount increment until explicit host approval so rejected/expired attempts don't burn the invite.
	if !isPullEnrollInvite {
		pendingForInvite := 0
		for _, pr := range s.meshPairing.pendingJoins {
			if pr != nil && pr.Status == "pending" && pr.InviteID == matchedInviteID {
				pendingForInvite++
			}
		}
		if matched.UsedCount+pendingForInvite >= matched.MaxUses {
			s.meshPairing.mu.Unlock()
			writeCodeError(w, http.StatusUnauthorized, "invite_exhausted", "invite max uses exhausted")
			return
		}
	}

	isRebind := reqPeerID != "" && s.meshPairing.hasPairedPeerIDLocked(reqPeerID)
	existingPeerID := ""
	if isRebind {
		existingPeerID = s.meshPairing.peerIDIndex[reqPeerID]
	}

	// Pre-authorized single-use pull-enroll invite (minted by an authenticated existing Mesh member
	// and redeemed by a newly approved computer joining this Mesh).
	if isPullEnrollInvite {
		if body.PebbleLinked != nil && !*body.PebbleLinked {
			s.meshPairing.mu.Unlock()
			writePairingPreflightError(w, &mesh.PairingPreflightError{
				Code:         mesh.PairingErrCodeStandalonePullUnsupported,
				Message:      mesh.ErrPullUnsupportedStandalone.Error(),
				Cause:        mesh.ErrPullUnsupportedStandalone,
				LocalMeshID:  s.currentMeshID(),
				TargetMeshID: strings.TrimSpace(body.TargetMeshID),
			})
			return
		}
		if declaredMesh := strings.TrimSpace(body.TargetMeshID); declaredMesh != "" && !strings.EqualFold(declaredMesh, s.currentMeshID()) {
			s.meshPairing.mu.Unlock()
			writePairingPreflightError(w, &mesh.PairingPreflightError{
				Code:         mesh.PairingErrCodeUntrustedMeshID,
				Message:      "target meshId does not match inviter meshId",
				Cause:        mesh.ErrUntrustedMeshID,
				LocalMeshID:  s.currentMeshID(),
				TargetMeshID: declaredMesh,
			})
			return
		}
		matched.UsedCount++
		s.meshPairing.invitesVersion.Add(1)
		if matched.UsedCount >= matched.MaxUses {
			delete(s.meshPairing.invites, matched.ID)
		}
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
			MeshID:            meshID,
			InviterPeerID:     s.nodeID,
			InviterName:       s.hostname,
			HostURL:           hostURL,
			SessionToken:      sessionToken,
			Role:              "peer",
			Direction:         "pull",
			ServerApp:         compat.AppPebbleDesktop,
			ServerVersion:     s.version,
			ProtocolVersion:   compat.CurrentProtocol,
			MinClientProtocol: 1,
			Compat:            joinCompat,
			Peers:             mergedPeers,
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
	if direction == "pull" {
		sourceCtx := parsePullSourceContext(
			body.TargetInviteURI,
			body.TargetMeshID,
			body.TargetMeshName,
			body.TargetHostURL,
			reqPeerID,
			body.SourcePebbleLinked,
			body.SourcePeerCount,
		)
		targetCtx := s.localPairingNodeContext(r.Context(), r, hostURL)
		if preflightErr := mesh.ValidatePullEnrollPreflight(sourceCtx, targetCtx, mesh.PullPreflightOptions{
			AllowReplaceNonEmptyMesh: body.AllowReplaceNonEmptyMesh,
		}); preflightErr != nil {
			writePairingPreflightError(w, preflightErr)
			return
		}
	}

	expiresAt := now.Add(pendingJoinRequestTTL)
	pending := &PendingJoinRequest{
		ID:                       "req_" + reqIDHex,
		InviteID:                 matchedInviteID,
		DeviceName:               deviceName,
		OS:                       reqOS,
		Arch:                     reqArch,
		App:                      reqApp,
		Version:                  reqVer,
		ProtocolVersion:          reqProto,
		Capabilities:             body.Capabilities,
		Compat:                   joinCompat,
		PeerID:                   reqPeerID,
		RemoteAddr:               clientIP,
		HostURL:                  hostURL,
		Direction:                direction,
		Rebind:                   isRebind,
		ExistingPeerID:           existingPeerID,
		TargetMeshID:             strings.TrimSpace(body.TargetMeshID),
		TargetMeshName:           strings.TrimSpace(body.TargetMeshName),
		TargetHostURL:            strings.TrimSpace(body.TargetHostURL),
		TargetInviteURI:          strings.TrimSpace(body.TargetInviteURI),
		AllowReplaceNonEmptyMesh: body.AllowReplaceNonEmptyMesh,
		SASCode:                  sasCode,
		Status:                   "pending",
		CreatedAt:                now.Format(time.RFC3339),
		ExpiresAt:                expiresAt.Format(time.RFC3339),
		pollNonce:                pollNonce,
		createdAtTime:            now,
		expiresAtTime:            expiresAt,
		notifyCh:                 make(chan struct{}),
	}
	s.meshPairing.mu.Lock()
	s.meshPairing.pruneInvitesLocked(now)
	s.meshPairing.prunePendingJoinsLocked(now)
	inv := s.meshPairing.invites[matchedInviteID]
	if inv == nil {
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusUnauthorized, "invite_exhausted", "invite max uses exhausted")
		return
	}
	if reqPeerID != "" {
		if existingPending := s.meshPairing.findPendingJoinByInviteAndPeerLocked(matchedInviteID, reqPeerID); existingPending != nil {
			reqID := existingPending.ID
			sas := existingPending.SASCode
			nonce := existingPending.pollNonce
			exp := existingPending.ExpiresAt
			s.meshPairing.mu.Unlock()
			var respBuf [384]byte
			writePreEncodedJSON(w, http.StatusAccepted, appendMeshJoinPendingJSON(respBuf[:0], reqID, sas, nonce, "", exp))
			return
		}
	}
	pendingForInvite := 0
	for _, pr := range s.meshPairing.pendingJoins {
		if pr != nil && pr.Status == "pending" && pr.InviteID == matchedInviteID {
			pendingForInvite++
		}
	}
	if inv.UsedCount+pendingForInvite >= inv.MaxUses {
		s.meshPairing.mu.Unlock()
		writeCodeError(w, http.StatusUnauthorized, "invite_exhausted", "invite max uses exhausted")
		return
	}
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
			"rebind":         pending.Rebind,
			"existingPeerId": pending.ExistingPeerID,
			"targetMeshId":   pending.TargetMeshID,
			"targetMeshName": pending.TargetMeshName,
			"sasCode":        pending.SASCode,
			"status":         pending.Status,
			"createdAt":      pending.CreatedAt,
			"expiresAt":      pending.ExpiresAt,
		})
	}
	s.notifyPairingRequest()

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
		DeviceName      string   `json:"deviceName"`
		Name            string   `json:"name"`
		OS              string   `json:"os"`
		Arch            string   `json:"arch"`
		App             string   `json:"app"`
		Version         string   `json:"version"`
		ClientVersion   string   `json:"clientVersion"`
		ProtocolVersion int      `json:"protocolVersion"`
		Capabilities    []string `json:"capabilities"`
		PeerID          string   `json:"peerId"`
	}
	if err := decodeJSON(r, &body, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	deviceName := normalizeDeviceName(body.DeviceName, body.Name)

	reqPeerID := strings.TrimSpace(body.PeerID)
	reqOS := strings.TrimSpace(body.OS)
	reqArch := strings.TrimSpace(body.Arch)
	reqBodyVer := strings.TrimSpace(body.Version)
	if reqBodyVer == "" {
		reqBodyVer = strings.TrimSpace(body.ClientVersion)
	}
	reqApp, reqVer, reqProto, joinCompat := s.evaluateJoinCompat(r, body.App, reqBodyVer, body.ProtocolVersion, body.Capabilities)
	if joinCompat != nil && joinCompat.Status != "" && joinCompat.Status != compat.StatusCompatible {
		w.Header().Set(compat.HeaderCompatStatus, joinCompat.Status)
	}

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

	isRebind := reqPeerID != "" && s.meshPairing.hasPairedPeerIDLocked(reqPeerID)
	existingPeerID := ""
	if isRebind {
		existingPeerID = s.meshPairing.peerIDIndex[reqPeerID]
	}

	expiresAt := now.Add(pendingJoinRequestTTL)
	pending := &PendingJoinRequest{
		ID:              "req_" + reqIDHex,
		InviteID:        "lan",
		DeviceName:      deviceName,
		OS:              reqOS,
		Arch:            reqArch,
		App:             reqApp,
		Version:         reqVer,
		ProtocolVersion: reqProto,
		Capabilities:    body.Capabilities,
		Compat:          joinCompat,
		PeerID:          reqPeerID,
		RemoteAddr:      clientIP,
		HostURL:         hostURL,
		Rebind:          isRebind,
		ExistingPeerID:  existingPeerID,
		SASCode:         sasCode,
		Status:          "pending",
		CreatedAt:       now.Format(time.RFC3339),
		ExpiresAt:       expiresAt.Format(time.RFC3339),
		pollNonce:       pollNonce,
		createdAtTime:   now,
		expiresAtTime:   expiresAt,
		notifyCh:        make(chan struct{}),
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
	s.notifyPairingRequest()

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

	var approveBody struct {
		AllowReplaceNonEmptyMesh bool `json:"allowReplaceNonEmptyMesh"`
	}
	if err := decodeJSON(r, &approveBody, true); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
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
	reqTargetMeshID := req.TargetMeshID
	reqTargetMeshName := req.TargetMeshName
	reqTargetHostURL := req.TargetHostURL
	reqTargetInviteURI := req.TargetInviteURI
	reqPeerID := req.PeerID
	reqHostURL := req.HostURL
	reqAllowReplace := req.AllowReplaceNonEmptyMesh || approveBody.AllowReplaceNonEmptyMesh
	s.meshPairing.mu.Unlock()

	var existingPeerCount int
	if reqDirection == "pull" {
		sourceCtx := parsePullSourceContext(
			reqTargetInviteURI,
			reqTargetMeshID,
			reqTargetMeshName,
			reqTargetHostURL,
			reqPeerID,
			nil,
			0,
		)
		targetCtx := s.localPairingNodeContext(r.Context(), r, reqHostURL)
		existingPeerCount = targetCtx.EffectivePeerCount()
		if preflightErr := mesh.ValidatePullEnrollPreflight(sourceCtx, targetCtx, mesh.PullPreflightOptions{
			AllowReplaceNonEmptyMesh: reqAllowReplace,
		}); preflightErr != nil {
			writePairingPreflightError(w, preflightErr)
			return
		}
	}

	// Mandatory host OS owner authentication (Touch ID / macOS login password / host PIN).
	authPrompt := ownerAuthPrompt{
		Action:     ownerAuthActionApprovePairing,
		DeviceName: deviceName,
		SASCode:    sasCode,
		Reason:     fmt.Sprintf("approve pairing request from %s (code %s)", deviceName, sasCode),
	}
	if reqDirection == "pull" && reqTargetMeshName != "" {
		authPrompt.Action = ownerAuthActionPullEnroll
		authPrompt.TargetName = reqTargetMeshName
		if existingPeerCount > 0 {
			authPrompt.Reason = fmt.Sprintf("join %s requested by %s (will replace %d paired device(s), code %s)", reqTargetMeshName, deviceName, existingPeerCount, sasCode)
		} else {
			authPrompt.Reason = fmt.Sprintf("join %s requested by %s (code %s)", reqTargetMeshName, deviceName, sasCode)
		}
	}
	if !s.requireHostOwnerAuthPrompt(w, r, authPrompt) {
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
	tokenHash := hashSessionToken(sessionToken)

	// If this is a pull-enroll request from an existing Mesh member, complete pull-enroll,
	// perform reverse authentication verification before touching live state, and commit the
	// profile switch + peer registration + request approval inside one two-phase transaction
	// with automatic rollback on any failure.
	if reqDirection == "pull" && reqTargetInviteURI != "" {
		selfHostURL := s.bestReachableHostURL(r)
		pulledBootstrap, targetHost, pullErr := s.completePullEnroll(r.Context(), reqTargetInviteURI, reqTargetMeshID, selfHostURL)
		if pullErr != nil {
			writeCodeError(w, http.StatusBadGateway, "pull_enroll_failed", fmt.Sprintf("failed to join target mesh: %v", pullErr))
			return
		}

		expectedMeshID := s.currentMeshID()
		var (
			createdID string
			revokeID  string
			peerDTO   MeshPeer
		)
		_, swErr := s.switchMeshProfileWithOptions(r.Context(), pulledBootstrap.MeshID, reqTargetMeshName, mesh.SwitchOptions{
			ExpectedCurrentMeshID: expectedMeshID,
			AllowCreateEmpty:      reqAllowReplace || s.meshPairing.localPeerCount() == 0,
			VerifyBeforeCommit: func(vctx context.Context, _ *mesh.ProfileSwitchResult) error {
				return s.verifyPulledBootstrap(vctx, targetHost, pulledBootstrap)
			},
			CommitHook: func(_ context.Context, _ *mesh.ProfileSwitchResult) error {
				approveNow := s.meshPairing.now()
				nowStr := approveNow.Format(time.RFC3339)

				s.meshPairing.mu.Lock()
				defer s.meshPairing.mu.Unlock()

				s.meshPairing.prunePendingJoinsLocked(approveNow)
				curReq := s.meshPairing.pendingJoins[id]
				if curReq == nil {
					return errApproveJoinNotFound
				}
				if curReq.Status != "pending" {
					return errApproveJoinNotPending{status: curReq.Status}
				}
				if curReq.InviteID != "" && curReq.InviteID != "lan" {
					if inv := s.meshPairing.invites[curReq.InviteID]; inv != nil {
						inv.UsedCount++
						s.meshPairing.invitesVersion.Add(1)
						if inv.UsedCount >= inv.MaxUses {
							delete(s.meshPairing.invites, inv.ID)
						}
					}
				}

				created, rev, dto := s.upsertApprovedPeerLocked(curReq, newPeerHex, tokenHash, nowStr)
				createdID = created
				revokeID = rev
				peerDTO = dto

				hostURL := curReq.HostURL
				if hostURL == "" {
					hostURL = selfHostURL
				}
				localPeers := s.meshPairing.snapshotPeersLocked()
				mergedPeers := mergePeerListsUnique(pulledBootstrap.Peers, localPeers)

				bs := MeshBootstrap{
					MeshID:            pulledBootstrap.MeshID,
					InviterPeerID:     s.nodeID,
					InviterName:       s.hostname,
					HostURL:           hostURL,
					SessionToken:      sessionToken,
					Role:              "client",
					Direction:         reqDirection,
					ServerApp:         compat.AppPebbleDesktop,
					ServerVersion:     s.version,
					ProtocolVersion:   compat.CurrentProtocol,
					MinClientProtocol: 1,
					Compat:            curReq.Compat,
					Peers:             mergedPeers,
				}
				if pErr := s.meshPairing.persistPeersLocked(); pErr != nil {
					return pErr
				}
				curReq.Status = "approved"
				curReq.bootstrap = &bs
				curReq.signalResolvedLocked()
				s.meshPairing.pendingJoinsVersion.Add(1)
				return nil
			},
		})
		if swErr != nil {
			var notPending errApproveJoinNotPending
			switch {
			case errors.Is(swErr, errApproveJoinNotFound):
				writeCodeError(w, http.StatusNotFound, "join_request_not_found", "join request not found")
			case errors.As(swErr, &notPending):
				writeCodeError(w, http.StatusConflict, "join_request_"+notPending.status, "join request is no longer pending")
			case errors.Is(swErr, mesh.ErrSwitchVerificationFailed):
				writeCodeError(w, http.StatusBadGateway, "pull_enroll_verify_failed", fmt.Sprintf("pull-enroll reverse verification failed: %v", swErr))
			case errors.Is(swErr, mesh.ErrRefuseWipeToEmptyProfile):
				writeCodeError(w, http.StatusConflict, mesh.PairingErrCodeNonEmptyMeshSwitchBlocked, swErr.Error())
			case errors.Is(swErr, mesh.ErrMeshIDMismatch):
				writeCodeError(w, http.StatusConflict, "mesh_id_mismatch", swErr.Error())
			default:
				writeCodeError(w, http.StatusInternalServerError, "mesh_profile_switch_failed", fmt.Sprintf("failed to switch mesh profile: %v", swErr))
			}
			return
		}

		if revokeID != "" && s.peerSessions != nil {
			s.peerSessions.revoke(revokeID)
		}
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
		return
	}

	// Non-pull standard join approval path.
	meshID := s.currentMeshID()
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
	// Burn invite use upon explicit host approval (prevents failed/retried 202 pending attempts from burning invites).
	if req.InviteID != "" && req.InviteID != "lan" {
		if inv := s.meshPairing.invites[req.InviteID]; inv != nil {
			inv.UsedCount++
			s.meshPairing.invitesVersion.Add(1)
			if inv.UsedCount >= inv.MaxUses {
				delete(s.meshPairing.invites, inv.ID)
			}
		}
	}

	createdID, revokeID, peerDTO := s.upsertApprovedPeerLocked(req, newPeerHex, tokenHash, nowStr)

	hostURL := req.HostURL
	localPeers := s.meshPairing.snapshotPeersLocked()

	bootstrap := MeshBootstrap{
		MeshID:            meshID,
		InviterPeerID:     s.nodeID,
		InviterName:       s.hostname,
		HostURL:           hostURL,
		SessionToken:      sessionToken,
		Role:              "client",
		Direction:         reqDirection,
		ServerApp:         compat.AppPebbleDesktop,
		ServerVersion:     s.version,
		ProtocolVersion:   compat.CurrentProtocol,
		MinClientProtocol: 1,
		Compat:            req.Compat,
		Peers:             localPeers,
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
	if revokeID != "" && s.peerSessions != nil {
		s.peerSessions.revoke(revokeID)
	}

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

var errApproveJoinNotFound = errors.New("join request not found")

type errApproveJoinNotPending struct {
	status string
}

func (e errApproveJoinNotPending) Error() string {
	return "join request is no longer pending: " + e.status
}

func (s *Server) upsertApprovedPeerLocked(req *PendingJoinRequest, newPeerHex, tokenHash, nowStr string) (createdID, revokeID string, peerDTO MeshPeer) {
	var (
		peerID  string
		newPeer *MeshPeer
	)
	if req.PeerID != "" && s.meshPairing.hasPairedPeerIDLocked(req.PeerID) {
		existingID := s.meshPairing.peerIDIndex[req.PeerID]
		if existingID == "" {
			existingID = req.ExistingPeerID
		}
		if existingID != "" && s.meshPairing.peers[existingID] != nil {
			createdID = existingID
			revokeID = existingID
			peerID = req.PeerID
			curPeer := s.meshPairing.peers[existingID]
			curPeer.DeviceName = req.DeviceName
			if req.OS != "" {
				curPeer.OS = req.OS
			}
			if req.Arch != "" {
				curPeer.Arch = req.Arch
			}
			if req.App != "" {
				curPeer.App = req.App
			}
			if req.Version != "" {
				curPeer.Version = req.Version
			}
			if req.ProtocolVersion > 0 {
				curPeer.ProtocolVersion = req.ProtocolVersion
			}
			curPeer.LastSeenAt = nowStr
			curPeer.SessionTokenHash = tokenHash
			newPeer = curPeer
		}
	}
	if newPeer == nil {
		createdID = "peer_" + newPeerHex
		peerID = req.PeerID
		if peerID == "" {
			peerID = createdID
		}
		newPeer = &MeshPeer{
			ID:               createdID,
			PeerID:           peerID,
			DeviceName:       req.DeviceName,
			OS:               req.OS,
			Arch:             req.Arch,
			App:              req.App,
			Version:          req.Version,
			ProtocolVersion:  req.ProtocolVersion,
			JoinedAt:         nowStr,
			LastSeenAt:       nowStr,
			SessionTokenHash: tokenHash,
		}
	}
	s.meshPairing.putPeerLocked(newPeer)
	s.meshPairing.peerIDs[createdID] = struct{}{}
	if peerID != "" {
		s.meshPairing.peerIDs[peerID] = struct{}{}
	}
	s.meshPairing.rebuildTokenIndexLocked()
	peerDTO = *newPeer
	peerDTO.SessionTokenHash = ""
	return createdID, revokeID, peerDTO
}

func mergePeerListsUnique(primary, secondary []MeshPeer) []MeshPeer {
	if len(primary) == 0 {
		return secondary
	}
	if len(secondary) == 0 {
		return primary
	}
	seenID := make(map[string]struct{}, len(primary)+len(secondary))
	seenPeerID := make(map[string]struct{}, len(primary)+len(secondary))
	out := make([]MeshPeer, 0, len(primary)+len(secondary))
	add := func(p MeshPeer) {
		if p.ID != "" {
			if _, ok := seenID[p.ID]; ok {
				return
			}
		}
		if p.PeerID != "" {
			if _, ok := seenPeerID[p.PeerID]; ok {
				return
			}
		}
		p.SessionTokenHash = ""
		out = append(out, p)
		if p.ID != "" {
			seenID[p.ID] = struct{}{}
		}
		if p.PeerID != "" {
			seenPeerID[p.PeerID] = struct{}{}
		}
	}
	for _, p := range primary {
		add(p)
	}
	for _, p := range secondary {
		add(p)
	}
	return out
}

func parseOptionalBoolParam(raw string) *bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		v := true
		return &v
	case "0", "false", "no":
		v := false
		return &v
	default:
		return nil
	}
}

func parsePullSourceContext(targetInviteURI, targetMeshID, targetMeshName, targetHostURL, fallbackPeerID string, sourcePebbleLinked *bool, sourcePeerCount int) mesh.PairingNodeContext {
	ctx := mesh.PairingNodeContext{
		PeerID:       strings.TrimSpace(fallbackPeerID),
		MeshID:       strings.TrimSpace(targetMeshID),
		MeshName:     strings.TrimSpace(targetMeshName),
		HostURL:      strings.TrimRight(strings.TrimSpace(targetHostURL), "/"),
		PebbleLinked: sourcePebbleLinked,
		PeerCount:    sourcePeerCount,
	}
	if rawURI := strings.TrimSpace(targetInviteURI); rawURI != "" {
		if u, err := url.Parse(rawURI); err == nil {
			q := u.Query()
			if host := strings.TrimRight(strings.TrimSpace(q.Get("host")), "/"); host != "" {
				ctx.HostURL = host
			}
			if peer := strings.TrimSpace(q.Get("peer")); peer != "" {
				ctx.PeerID = peer
			} else if peer := strings.TrimSpace(q.Get("p")); peer != "" {
				ctx.PeerID = peer
			}
			if m := strings.TrimSpace(q.Get("mesh")); m != "" && ctx.MeshID == "" {
				ctx.MeshID = m
			} else if m := strings.TrimSpace(q.Get("m")); m != "" && ctx.MeshID == "" {
				ctx.MeshID = m
			}
			if sz := strings.TrimSpace(q.Get("size")); sz != "" {
				if n, nErr := strconv.Atoi(sz); nErr == nil && n > 0 {
					ctx.MeshSize = n
				}
			} else if sz := strings.TrimSpace(q.Get("s")); sz != "" {
				if n, nErr := strconv.Atoi(sz); nErr == nil && n > 0 {
					ctx.MeshSize = n
				}
			}
			if pc := strings.TrimSpace(q.Get("pc")); pc != "" && ctx.PeerCount == 0 {
				if n, nErr := strconv.Atoi(pc); nErr == nil && n > 0 {
					ctx.PeerCount = n
				}
			}
			if pl := parseOptionalBoolParam(q.Get("pl")); pl != nil && ctx.PebbleLinked == nil {
				ctx.PebbleLinked = pl
			}
		}
	}
	return ctx
}

func (s *Server) localPairingNodeContext(ctx context.Context, r *http.Request, hostURL string) mesh.PairingNodeContext {
	pebbleLinked := s.pebbleClient != nil
	peerCount := s.meshPairing.localPeerCount()
	meshSize := s.currentMeshSize(ctx, r)
	if strings.TrimSpace(hostURL) == "" {
		hostURL = s.bestReachableHostURL(r)
	}
	return mesh.PairingNodeContext{
		PeerID:       s.nodeID,
		MeshID:       s.currentMeshID(),
		MeshName:     s.currentMeshName(),
		MeshSize:     meshSize,
		PeerCount:    peerCount,
		PebbleLinked: &pebbleLinked,
		HostURL:      strings.TrimRight(strings.TrimSpace(hostURL), "/"),
	}
}

func writePairingPreflightError(w http.ResponseWriter, err error) {
	code := mesh.PairingPreflightErrorCode(err)
	if code == "" {
		code = "pairing_preflight_blocked"
	}
	payload := map[string]any{
		"code":  code,
		"error": err.Error(),
	}
	var pe *mesh.PairingPreflightError
	if errors.As(err, &pe) && pe != nil {
		if pe.LocalMeshID != "" {
			payload["localMeshId"] = pe.LocalMeshID
		}
		if pe.TargetMeshID != "" {
			payload["targetMeshId"] = pe.TargetMeshID
		}
		if pe.TargetPeerCount > 0 {
			payload["targetPeerCount"] = pe.TargetPeerCount
		}
		if pe.RequireConfirmation {
			payload["requireConfirmation"] = true
		}
	}
	writeJSON(w, http.StatusConflict, payload)
}

var (
	pairingJSONContentTypeHeader = []string{"application/json"}
	pairingJSONAcceptHeader      = []string{"application/json"}
	pairingBodyBufPool           = sync.Pool{
		New: func() any {
			return bytes.NewBuffer(make([]byte, 0, 4096))
		},
	}
)

func acquirePairingBodyBuf() *bytes.Buffer {
	buf := pairingBodyBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releasePairingBodyBuf(buf *bytes.Buffer) {
	if buf.Cap() <= 256*1024 {
		buf.Reset()
		pairingBodyBufPool.Put(buf)
	}
}

func readLimitedBodyIntoBuf(buf *bytes.Buffer, r io.Reader, limit int64) error {
	if r == nil || limit <= 0 {
		return nil
	}
	var total int64
	for total < limit {
		rem := limit - total
		if buf.Cap()-buf.Len() < 512 {
			grow := 512
			if rem < int64(grow) {
				grow = int(rem)
			}
			buf.Grow(grow)
		}
		avail := buf.AvailableBuffer()
		avail = avail[:cap(avail)]
		if int64(len(avail)) > rem {
			avail = avail[:int(rem)]
		}
		nr, err := r.Read(avail)
		if nr > 0 {
			buf.Write(avail[:nr])
			total += int64(nr)
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}
	}
	return nil
}

func readLimitedBody(r io.Reader, limit int64) ([]byte, error) {
	if r == nil || limit <= 0 {
		return nil, nil
	}
	buf := acquirePairingBodyBuf()
	defer releasePairingBodyBuf(buf)
	if err := readLimitedBodyIntoBuf(buf, r, limit); err != nil {
		return nil, err
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return out, nil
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
	InviteID     string `json:"inviteId"`
	Token        string `json:"token"`
	DeviceName   string `json:"deviceName"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	PeerID       string `json:"peerId"`
	HostURL      string `json:"hostUrl"`
	TargetMeshID string `json:"targetMeshId,omitempty"`
	PebbleLinked *bool  `json:"pebbleLinked,omitempty"`
}

func (s *Server) completePullEnroll(ctx context.Context, rawInviteURI, expectedTargetMeshID, selfHostURL string) (MeshBootstrap, string, error) {
	u, err := url.Parse(strings.TrimSpace(rawInviteURI))
	if err != nil {
		return MeshBootstrap{}, "", fmt.Errorf("invalid target invite uri: %w", err)
	}
	q := u.Query()
	targetHost := strings.TrimRight(strings.TrimSpace(q.Get("host")), "/")
	token := strings.TrimSpace(q.Get("token"))
	inviteID := strings.TrimSpace(q.Get("invite"))
	if targetHost == "" || token == "" {
		return MeshBootstrap{}, "", errors.New("target invite uri missing host or token")
	}

	pebbleLinked := s.pebbleClient != nil
	payload := pullEnrollPayload{
		InviteID:     inviteID,
		Token:        token,
		DeviceName:   s.hostname,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		PeerID:       s.nodeID,
		HostURL:      selfHostURL,
		TargetMeshID: strings.TrimSpace(expectedTargetMeshID),
		PebbleLinked: &pebbleLinked,
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return MeshBootstrap{}, "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetHost+"/api/mesh/join", bytes.NewReader(rawBody))
	if err != nil {
		return MeshBootstrap{}, "", err
	}
	httpReq.Header["Content-Type"] = pairingJSONContentTypeHeader
	httpReq.Header["Accept"] = pairingJSONAcceptHeader
	resp, err := pullEnrollHTTPClient.Do(httpReq)
	if err != nil {
		return MeshBootstrap{}, "", err
	}
	defer resp.Body.Close()
	respBytes, err := readLimitedBody(resp.Body, 1<<20)
	if err != nil {
		return MeshBootstrap{}, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return MeshBootstrap{}, "", fmt.Errorf("target mesh returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var env struct {
		Status    string        `json:"status"`
		Bootstrap MeshBootstrap `json:"bootstrap"`
	}
	if err := json.Unmarshal(respBytes, &env); err != nil {
		return MeshBootstrap{}, "", err
	}
	bs := env.Bootstrap
	if !mesh.IsTrustedMeshID(bs.MeshID) {
		return MeshBootstrap{}, "", errors.New("pull-enroll bootstrap missing trusted meshId")
	}
	if strings.TrimSpace(bs.SessionToken) == "" {
		return MeshBootstrap{}, "", errors.New("pull-enroll bootstrap missing sessionToken")
	}
	if len(bs.Peers) == 0 {
		return MeshBootstrap{}, "", errors.New("pull-enroll bootstrap returned empty peer list")
	}
	return bs, targetHost, nil
}

// verifyPulledBootstrap performs Phase-1 reverse authentication against the target Mesh host
// using the newly issued sessionToken:
//  1. GET <targetHost>/api/info -> must return 200 OK and consistent meshId (when reported).
//  2. GET <targetHost>/api/mesh/peers -> must return 200 OK and include this host's nodeID.
func (s *Server) verifyPulledBootstrap(ctx context.Context, targetHost string, bs MeshBootstrap) error {
	base := strings.TrimRight(strings.TrimSpace(targetHost), "/")
	tok := strings.TrimSpace(bs.SessionToken)
	if base == "" || tok == "" {
		return errors.New("missing target host or session token for reverse verification")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	// 1. Reverse probe GET /api/info.
	infoReq, err := http.NewRequestWithContext(probeCtx, http.MethodGet, base+"/api/info", nil)
	if err != nil {
		return fmt.Errorf("build reverse /api/info request: %w", err)
	}
	infoReq.Header.Set("Authorization", "Bearer "+tok)
	infoReq.Header["Accept"] = pairingJSONAcceptHeader
	infoResp, err := pullEnrollHTTPClient.Do(infoReq)
	if err != nil {
		return fmt.Errorf("reverse /api/info probe failed: %w", err)
	}
	infoBody, readErr := readLimitedBody(infoResp.Body, 512<<10)
	_ = infoResp.Body.Close()
	if readErr != nil {
		return fmt.Errorf("read reverse /api/info response: %w", readErr)
	}
	if infoResp.StatusCode != http.StatusOK {
		return fmt.Errorf("reverse /api/info returned status %d", infoResp.StatusCode)
	}
	var infoDoc struct {
		MeshID string `json:"meshId"`
		NodeID string `json:"nodeId"`
	}
	if err := json.Unmarshal(infoBody, &infoDoc); err != nil {
		return fmt.Errorf("parse reverse /api/info response: %w", err)
	}
	if remoteMesh := strings.TrimSpace(infoDoc.MeshID); remoteMesh != "" && !strings.EqualFold(remoteMesh, strings.TrimSpace(bs.MeshID)) {
		return fmt.Errorf("reverse /api/info meshId mismatch: got %q want %q", remoteMesh, bs.MeshID)
	}

	// 2. Reverse probe GET /api/mesh/peers.
	peersReq, err := http.NewRequestWithContext(probeCtx, http.MethodGet, base+"/api/mesh/peers", nil)
	if err != nil {
		return fmt.Errorf("build reverse /api/mesh/peers request: %w", err)
	}
	peersReq.Header.Set("Authorization", "Bearer "+tok)
	peersReq.Header["Accept"] = pairingJSONAcceptHeader
	peersResp, err := pullEnrollHTTPClient.Do(peersReq)
	if err != nil {
		return fmt.Errorf("reverse /api/mesh/peers probe failed: %w", err)
	}
	peersBody, readErr := readLimitedBody(peersResp.Body, 1<<20)
	_ = peersResp.Body.Close()
	if readErr != nil {
		return fmt.Errorf("read reverse /api/mesh/peers response: %w", readErr)
	}
	if peersResp.StatusCode != http.StatusOK {
		return fmt.Errorf("reverse /api/mesh/peers returned status %d", peersResp.StatusCode)
	}
	var peersDoc struct {
		Peers []MeshPeer `json:"peers"`
	}
	if err := json.Unmarshal(peersBody, &peersDoc); err != nil {
		return fmt.Errorf("parse reverse /api/mesh/peers response: %w", err)
	}
	if len(peersDoc.Peers) == 0 {
		return errors.New("reverse /api/mesh/peers returned zero peers")
	}
	foundSelf := false
	for _, p := range peersDoc.Peers {
		if s.nodeID != "" && strings.EqualFold(strings.TrimSpace(p.PeerID), strings.TrimSpace(s.nodeID)) {
			foundSelf = true
			break
		}
		if s.nodeID == "" && s.hostname != "" && strings.EqualFold(strings.TrimSpace(p.DeviceName), strings.TrimSpace(s.hostname)) {
			foundSelf = true
			break
		}
	}
	if !foundSelf {
		return fmt.Errorf("reverse /api/mesh/peers did not include local node %q", s.nodeID)
	}
	return nil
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
