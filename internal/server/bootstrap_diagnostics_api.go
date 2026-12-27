package server

import (
	"context"
	"math"
	"net/http"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/compat"
)

// HostCapabilities advertises feature availability to mobile and web clients.
type HostCapabilities struct {
	HEVC         bool `json:"hevc"`
	H264         bool `json:"h264"`
	Audio        bool `json:"audio"`
	Files        bool `json:"files"`
	Curtain      bool `json:"curtain"`
	Autofill     bool `json:"autofill"`
	PebbleLinked bool `json:"pebbleLinked"`
	AutoUpdate   bool `json:"autoUpdate"`
}

// DiagnosticsResponse provides host health and telemetry counters.
type DiagnosticsResponse struct {
	App                   string `json:"app"`
	Version               string `json:"version"`
	Hostname              string `json:"hostname"`
	OS                    string `json:"os"`
	Arch                  string `json:"arch"`
	UptimeSeconds         int64  `json:"uptimeSeconds"`
	PebbleLinked          bool   `json:"pebbleLinked"`
	PebbleDaemonReachable bool   `json:"pebbleDaemonReachable"`
	PairedPeerCount       int    `json:"pairedPeerCount"`
	ActiveInviteCount     int    `json:"activeInviteCount"`
	VaultItemCount        int    `json:"vaultItemCount"`
	AuditEventCount       int    `json:"auditEventCount"`
}

func (s *Server) buildCapabilities() HostCapabilities {
	pebbleLinked := s.pebbleClient != nil
	return HostCapabilities{
		HEVC:         runtime.GOOS == "darwin" || pebbleLinked,
		H264:         true,
		Audio:        s.desktopV2 != nil,
		Files:        s.desktopV2 != nil,
		Curtain:      runtime.GOOS == "darwin" || pebbleLinked,
		Autofill:     s.autofill != nil,
		PebbleLinked: pebbleLinked,
		AutoUpdate:   true,
	}
}

func (s *Server) capabilityNames() []string {
	c := s.buildCapabilities()
	out := make([]string, 0, 7)
	if c.HEVC {
		out = append(out, "hevc")
	}
	if c.H264 {
		out = append(out, "h264")
	}
	if c.Audio {
		out = append(out, "audio")
	}
	if c.Files {
		out = append(out, "files")
	}
	if c.Curtain {
		out = append(out, "curtain")
	}
	if c.Autofill {
		out = append(out, "autofill")
	}
	if c.PebbleLinked {
		out = append(out, "pebbleLinked")
	}
	return out
}

var defaultVaultStatusJSON = []byte(`{"unlocked":false,"totalItems":0}`)

func appendHostCapabilitiesJSON(dst []byte, c HostCapabilities) []byte {
	dst = append(dst, `{"hevc":`...)
	dst = strconv.AppendBool(dst, c.HEVC)
	dst = append(dst, `,"h264":`...)
	dst = strconv.AppendBool(dst, c.H264)
	dst = append(dst, `,"audio":`...)
	dst = strconv.AppendBool(dst, c.Audio)
	dst = append(dst, `,"files":`...)
	dst = strconv.AppendBool(dst, c.Files)
	dst = append(dst, `,"curtain":`...)
	dst = strconv.AppendBool(dst, c.Curtain)
	dst = append(dst, `,"autofill":`...)
	dst = strconv.AppendBool(dst, c.Autofill)
	dst = append(dst, `,"pebbleLinked":`...)
	dst = strconv.AppendBool(dst, c.PebbleLinked)
	dst = append(dst, `,"autoUpdate":`...)
	dst = strconv.AppendBool(dst, c.AutoUpdate)
	dst = append(dst, '}')
	return dst
}

func appendBootstrapResponseJSON(dst []byte, info *infoResponse, caps HostCapabilities, perms PermissionsSummary, peers []MeshPeer, vaultStatusJSON, settingsJSON []byte) []byte {
	dst = append(dst, `{"info":`...)
	dst = appendInfoResponseJSON(dst, info)
	dst = append(dst, `,"capabilities":`...)
	dst = appendHostCapabilitiesJSON(dst, caps)
	dst = append(dst, `,"permissions":`...)
	dst = appendPermissionsSummaryJSON(dst, perms)
	dst = append(dst, `,"peers":`...)
	if peers == nil {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, '[')
		for i := range peers {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendMeshPeerJSONMode(dst, &peers[i], false)
		}
		dst = append(dst, ']')
	}
	dst = append(dst, `,"vaultStatus":`...)
	if len(vaultStatusJSON) > 0 {
		dst = append(dst, vaultStatusJSON...)
	} else {
		dst = append(dst, defaultVaultStatusJSON...)
	}
	dst = append(dst, `,"settings":`...)
	dst = append(dst, settingsJSON...)
	dst = append(dst, "}\n"...)
	return dst
}

func (s *Server) fetchVaultStatusSummaryJSON(ctx context.Context) []byte {
	if s.pebbleClient != nil {
		if raw, err := s.pebbleClient.FetchVaultStatusRawJSON(ctx); err == nil && len(raw) > 0 {
			return raw
		}
	}
	if s.vault != nil {
		if snap, err := s.loadVaultStatusCached(); err == nil && snap != nil && len(snap.jsonBytes) > 0 {
			raw := snap.jsonBytes
			if raw[len(raw)-1] == '\n' {
				raw = raw[:len(raw)-1]
			}
			return raw
		}
	}
	return defaultVaultStatusJSON
}

func (s *Server) fetchVaultStatusSummary(ctx context.Context) any {
	if s.pebbleClient != nil {
		if statusMap, err := s.pebbleClient.FetchVaultStatus(ctx); err == nil && statusMap != nil {
			return statusMap
		}
	}
	if s.vault != nil {
		if snap, err := s.loadVaultStatusCached(); err == nil && snap != nil {
			return snap.status
		}
	}
	return map[string]any{
		"unlocked":   false,
		"totalItems": 0,
	}
}

func (s *Server) localVaultItemCount() int {
	if s.vault != nil {
		if snap, err := s.loadVaultStatusCached(); err == nil && snap != nil {
			return snap.status.TotalItems
		}
	}
	return 0
}

func (s *Server) countVaultItems(ctx context.Context) int {
	if s.pebbleClient != nil {
		if count, ok := s.pebbleClient.FetchVaultItemCount(ctx); ok {
			return count
		}
	}
	return s.localVaultItemCount()
}

type bootstrapResponsePayload struct {
	Info         infoResponse       `json:"info"`
	Capabilities HostCapabilities   `json:"capabilities"`
	Permissions  PermissionsSummary `json:"permissions"`
	Peers        []MeshPeer         `json:"peers"`
	VaultStatus  any                `json:"vaultStatus"`
	Settings     HostSettings       `json:"settings"`
}

// PrewarmBootstrap populates the /api/bootstrap SWR cache asynchronously so the
// first client cold-start hits a pre-encoded JSON buffer without blocking.
func (s *Server) PrewarmBootstrap() {
	if s == nil {
		return
	}
	if !s.bootstrapRefreshing.CompareAndSwap(false, true) {
		return
	}
	if !s.trackBG() {
		s.bootstrapRefreshing.Store(false)
		return
	}
	hostPort := s.resolveHostPort(nil)
	permsPtr := s.permissionsFnPtr()
	listPermsPtr := s.listPermissionsFnPtr()
	displaysPtr := s.displaysFnPtr()
	lanIPsPtr := s.lanIPsFnPtr()
	pebbleLinked := s.pebbleClient != nil
	go func() {
		defer s.bgWG.Done()
		defer s.bootstrapRefreshing.Store(false)
		_, _ = s.buildBootstrapPayload(s.closeCtx, nil, hostPort, permsPtr, listPermsPtr, displaysPtr, lanIPsPtr, pebbleLinked)
	}()
}

func (c *cachedBootstrapPayload) matches(peersVer, settingsVer uint64, permsPtr, listPermsPtr, displaysPtr, lanIPsPtr uintptr, hostPort string, pebbleLinked bool, meshID string) bool {
	return c != nil &&
		c.peersVersion == peersVer &&
		c.settingsVersion == settingsVer &&
		c.permsFnPtr == permsPtr &&
		c.listPermsFnPtr == listPermsPtr &&
		c.displaysFnPtr == displaysPtr &&
		c.lanIPsFnPtr == lanIPsPtr &&
		c.hostPort == hostPort &&
		c.pebbleLinked == pebbleLinked &&
		c.meshID == meshID
}

func (s *Server) buildBootstrapPayload(baseCtx context.Context, r *http.Request, hostPort string, permsPtr, listPermsPtr, displaysPtr, lanIPsPtr uintptr, pebbleLinked bool) ([]byte, error) {
	return s.bootstrapFlight.Do("bootstrap|"+hostPort, func() ([]byte, error) {
		// Re-check the cache inside singleflight: a concurrent request that
		// saw a cold cache right before the previous flight finished and
		// populated bootstrapCache would otherwise start a redundant second
		// build immediately after the first flight exits.
		if snap := s.bootstrapCache.Load(); snap.matches(
			s.meshPairing.peersVersion.Load(),
			s.settings.Version(),
			permsPtr,
			listPermsPtr,
			displaysPtr,
			lanIPsPtr,
			hostPort,
			pebbleLinked,
			s.currentMeshID(),
		) && time.Now().UnixNano() < snap.expiresAt {
			return snap.jsonBytes, nil
		}

		ctx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), 4*time.Second)
		defer cancel()

		var (
			perms           PermissionsSummary
			displays        []DisplayInfo
			peers           []MeshPeer
			vaultStatusJSON []byte
			localVer        uint64
			wg              sync.WaitGroup
		)
		wg.Add(4)
		go func() {
			defer wg.Done()
			perms = s.getPermissions(ctx)
		}()
		go func() {
			defer wg.Done()
			displays = s.getDisplays(ctx)
		}()
		go func() {
			defer wg.Done()
			s.meshPairing.mu.RLock()
			localPeers := s.meshPairing.snapshotPeersLocked()
			localVer = s.meshPairing.peersVersion.Load()
			s.meshPairing.mu.RUnlock()
			peers = s.mergePebbleMeshPeers(ctx, r, localPeers)
		}()
		go func() {
			defer wg.Done()
			vaultStatusJSON = s.fetchVaultStatusSummaryJSON(ctx)
		}()
		wg.Wait()

		curMeshID := s.currentMeshID()
		info := infoResponse{
			Hostname:            s.hostname,
			OS:                  runtime.GOOS,
			Arch:                runtime.GOARCH,
			NodeID:              s.nodeID,
			MeshID:              curMeshID,
			MeshName:            s.currentMeshName(),
			App:                 compat.AppPebbleDesktop,
			Version:             s.version,
			ProtocolVersion:     compat.CurrentProtocol,
			MinClientProtocol:   1,
			Permissions:         perms,
			Displays:            displays,
			PebbleLinked:        pebbleLinked,
			LocalPebbleDetected: s.localPebbleDetected && !pebbleLinked,
			Compat:              &CompatInfo{MinClientVersion: DefaultMinClientVersion},
		}
		settingsRaw := s.settings.JSON()
		if len(settingsRaw) > 0 && settingsRaw[len(settingsRaw)-1] == '\n' {
			settingsRaw = settingsRaw[:len(settingsRaw)-1]
		}
		encoded := appendBootstrapResponseJSON(
			make([]byte, 0, 512+len(displays)*96+len(peers)*220+len(vaultStatusJSON)+len(settingsRaw)),
			&info,
			s.buildCapabilities(),
			perms,
			peers,
			vaultStatusJSON,
			settingsRaw,
		)
		now := time.Now()
		s.bootstrapCache.Store(&cachedBootstrapPayload{
			jsonBytes:       encoded,
			expiresAt:       now.Add(bootstrapCacheTTL).UnixNano(),
			staleUntil:      now.Add(bootstrapCacheTTL + bootstrapCacheStaleTTL).UnixNano(),
			peersVersion:    localVer,
			settingsVersion: s.settings.Version(),
			permsFnPtr:      permsPtr,
			listPermsFnPtr:  listPermsPtr,
			displaysFnPtr:   displaysPtr,
			lanIPsFnPtr:     lanIPsPtr,
			hostPort:        hostPort,
			pebbleLinked:    pebbleLinked,
			meshID:          curMeshID,
		})
		return encoded, nil
	})
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	peersVer := s.meshPairing.peersVersion.Load()
	settingsVer := s.settings.Version()
	permsPtr := s.permissionsFnPtr()
	listPermsPtr := s.listPermissionsFnPtr()
	displaysPtr := s.displaysFnPtr()
	lanIPsPtr := s.lanIPsFnPtr()
	hostPort := s.resolveHostPort(r)
	pebbleLinked := s.pebbleClient != nil
	curMeshID := s.currentMeshID()

	now := time.Now().UnixNano()
	if snap := s.bootstrapCache.Load(); snap.matches(peersVer, settingsVer, permsPtr, listPermsPtr, displaysPtr, lanIPsPtr, hostPort, pebbleLinked, curMeshID) {
		if now < snap.expiresAt {
			writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
			return
		}
		if now < snap.staleUntil {
			if s.bootstrapRefreshing.CompareAndSwap(false, true) {
				if s.trackBG() {
					go func() {
						defer s.bgWG.Done()
						defer s.bootstrapRefreshing.Store(false)
						_, _ = s.buildBootstrapPayload(s.closeCtx, nil, hostPort, permsPtr, listPermsPtr, displaysPtr, lanIPsPtr, pebbleLinked)
					}()
				} else {
					s.bootstrapRefreshing.Store(false)
				}
			}
			writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
			return
		}
	}

	raw, err := s.buildBootstrapPayload(r.Context(), r, hostPort, permsPtr, listPermsPtr, displaysPtr, lanIPsPtr, pebbleLinked)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writePreEncodedJSON(w, http.StatusOK, raw)
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uptime := int64(time.Since(s.startedAt).Seconds())
	if uptime < 0 {
		uptime = 0
	}

	pebbleLinked := s.pebbleClient != nil
	var (
		pebbleReachable bool
		vaultItemCount  int
	)
	if pebbleLinked {
		pingVal, pingHit := s.pebbleClient.TryCachedPing()
		vaultCount, vaultValid, vaultHit := s.pebbleClient.TryCachedVaultItemCount()
		if pingHit && vaultHit {
			pebbleReachable = pingVal
			if vaultValid {
				vaultItemCount = vaultCount
			} else {
				vaultItemCount = s.localVaultItemCount()
			}
		} else if pingHit {
			pebbleReachable = pingVal
			vaultItemCount = s.countVaultItems(ctx)
		} else if vaultHit {
			if vaultValid {
				vaultItemCount = vaultCount
			} else {
				vaultItemCount = s.localVaultItemCount()
			}
			pebbleReachable = s.pebbleClient.Ping(ctx)
		} else {
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				pebbleReachable = s.pebbleClient.Ping(ctx)
			}()
			go func() {
				defer wg.Done()
				vaultItemCount = s.countVaultItems(ctx)
			}()
			wg.Wait()
		}
	} else {
		vaultItemCount = s.countVaultItems(ctx)
	}

	auditEventCount := 0
	if s.audit != nil {
		auditEventCount = s.audit.Len()
	}

	now := s.meshPairing.now()
	nowNano := now.UnixNano()
	peersVer := s.meshPairing.peersVersion.Load()
	invitesVer := s.meshPairing.invitesVersion.Load()

	if snap := s.diagnosticsCache.Load(); snap != nil &&
		snap.uptimeSec == uptime &&
		snap.peersVersion == peersVer &&
		snap.invitesVersion == invitesVer &&
		snap.vaultItemCount == vaultItemCount &&
		snap.auditEventCount == auditEventCount &&
		snap.pebbleLinked == pebbleLinked &&
		snap.pebbleReachable == pebbleReachable &&
		nowNano < snap.inviteNextExp &&
		nowNano < snap.expiresAt {
		writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
		return
	}

	s.meshPairing.mu.RLock()
	pairedPeerCount := len(s.meshPairing.peers)
	activeInviteCount := len(s.meshPairing.invites)
	nextInviteExp := int64(math.MaxInt64)
	needsPrune := false
	for _, inv := range s.meshPairing.invites {
		if !now.Before(inv.expiresAtTime) || inv.UsedCount >= inv.MaxUses {
			needsPrune = true
			break
		}
		if exp := inv.expiresAtTime.UnixNano(); exp < nextInviteExp {
			nextInviteExp = exp
		}
	}
	s.meshPairing.mu.RUnlock()
	if needsPrune {
		s.meshPairing.mu.Lock()
		s.meshPairing.pruneInvitesLocked(now)
		pairedPeerCount = len(s.meshPairing.peers)
		activeInviteCount = len(s.meshPairing.invites)
		nextInviteExp = math.MaxInt64
		for _, inv := range s.meshPairing.invites {
			if exp := inv.expiresAtTime.UnixNano(); exp < nextInviteExp {
				nextInviteExp = exp
			}
		}
		peersVer = s.meshPairing.peersVersion.Load()
		invitesVer = s.meshPairing.invitesVersion.Load()
		s.meshPairing.mu.Unlock()
	}

	resp := DiagnosticsResponse{
		App:                   AppName,
		Version:               s.version,
		Hostname:              s.hostname,
		OS:                    runtime.GOOS,
		Arch:                  runtime.GOARCH,
		UptimeSeconds:         uptime,
		PebbleLinked:          pebbleLinked,
		PebbleDaemonReachable: pebbleReachable,
		PairedPeerCount:       pairedPeerCount,
		ActiveInviteCount:     activeInviteCount,
		VaultItemCount:        vaultItemCount,
		AuditEventCount:       auditEventCount,
	}
	var stackBuf [384]byte
	encodedSlice := appendDiagnosticsResponseJSON(stackBuf[:0], &resp)
	encoded := make([]byte, len(encodedSlice))
	copy(encoded, encodedSlice)
	s.diagnosticsCache.Store(&cachedDiagnosticsPayload{
		jsonBytes:       encoded,
		uptimeSec:       uptime,
		peersVersion:    peersVer,
		invitesVersion:  invitesVer,
		inviteNextExp:   nextInviteExp,
		vaultItemCount:  vaultItemCount,
		auditEventCount: auditEventCount,
		pebbleLinked:    pebbleLinked,
		pebbleReachable: pebbleReachable,
		expiresAt:       now.Add(vaultCacheTTL).UnixNano(),
	})
	writePreEncodedJSON(w, http.StatusOK, encoded)
}

func appendDiagnosticsResponseJSON(dst []byte, resp *DiagnosticsResponse) []byte {
	dst = append(dst, `{"app":`...)
	dst = appendJSONString(dst, resp.App)
	dst = append(dst, `,"version":`...)
	dst = appendJSONString(dst, resp.Version)
	dst = append(dst, `,"hostname":`...)
	dst = appendJSONString(dst, resp.Hostname)
	dst = append(dst, `,"os":`...)
	dst = appendJSONString(dst, resp.OS)
	dst = append(dst, `,"arch":`...)
	dst = appendJSONString(dst, resp.Arch)
	dst = append(dst, `,"uptimeSeconds":`...)
	dst = strconv.AppendInt(dst, resp.UptimeSeconds, 10)
	dst = append(dst, `,"pebbleLinked":`...)
	dst = strconv.AppendBool(dst, resp.PebbleLinked)
	dst = append(dst, `,"pebbleDaemonReachable":`...)
	dst = strconv.AppendBool(dst, resp.PebbleDaemonReachable)
	dst = append(dst, `,"pairedPeerCount":`...)
	dst = strconv.AppendInt(dst, int64(resp.PairedPeerCount), 10)
	dst = append(dst, `,"activeInviteCount":`...)
	dst = strconv.AppendInt(dst, int64(resp.ActiveInviteCount), 10)
	dst = append(dst, `,"vaultItemCount":`...)
	dst = strconv.AppendInt(dst, int64(resp.VaultItemCount), 10)
	dst = append(dst, `,"auditEventCount":`...)
	dst = strconv.AppendInt(dst, int64(resp.AuditEventCount), 10)
	dst = append(dst, "}\n"...)
	return dst
}
