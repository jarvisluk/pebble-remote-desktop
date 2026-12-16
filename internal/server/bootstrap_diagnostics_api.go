package server

import (
	"context"
	"net/http"
	"runtime"
	"time"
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

func (s *Server) buildInfoPayload(ctx context.Context) map[string]any {
	perms := s.getPermissions(ctx)
	displays := s.getDisplays(ctx)
	resp := map[string]any{
		"hostname":    s.hostname,
		"os":          runtime.GOOS,
		"arch":        runtime.GOARCH,
		"nodeId":      s.nodeID,
		"permissions": perms,
		"displays":    displays,
	}
	if s.pebbleClient != nil {
		resp["pebbleLinked"] = true
	}
	return resp
}

func (s *Server) buildCapabilities() HostCapabilities {
	pebbleLinked := s.pebbleClient != nil
	return HostCapabilities{
		HEVC:         runtime.GOOS == "darwin" || pebbleLinked,
		H264:         true,
		Audio:        s.desktopV2 != nil,
		Files:        s.desktopV2 != nil,
		Curtain:      runtime.GOOS == "darwin" || pebbleLinked,
		Autofill:     s.autofill != nil || pebbleLinked,
		PebbleLinked: pebbleLinked,
	}
}

func (s *Server) fetchVaultStatusSummary(ctx context.Context) any {
	if s.pebbleClient != nil {
		if statusMap, err := s.pebbleClient.FetchVaultStatus(ctx); err == nil && statusMap != nil {
			return statusMap
		}
	}
	if s.vault != nil {
		if st, err := s.vault.Status(); err == nil {
			return st
		}
	}
	return map[string]any{
		"unlocked":   false,
		"totalItems": 0,
	}
}

func (s *Server) countVaultItems(ctx context.Context) int {
	if s.pebbleClient != nil {
		if statusMap, err := s.pebbleClient.FetchVaultStatus(ctx); err == nil && statusMap != nil {
			if raw, ok := statusMap["totalItems"]; ok {
				switch v := raw.(type) {
				case float64:
					return int(v)
				case int:
					return v
				}
			}
		}
	}
	if s.vault != nil {
		if st, err := s.vault.Status(); err == nil {
			return st.TotalItems
		}
	}
	return 0
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	perms := s.getPermissions(ctx)
	info := s.buildInfoPayload(ctx)
	caps := s.buildCapabilities()

	s.meshPairing.mu.Lock()
	localPeers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.Unlock()
	peers := s.mergePebbleMeshPeers(ctx, r, localPeers)

	vaultStatus := s.fetchVaultStatusSummary(ctx)
	settings := s.settings.Get()

	writeJSON(w, http.StatusOK, map[string]any{
		"info":         info,
		"capabilities": caps,
		"permissions":  perms,
		"peers":        peers,
		"vaultStatus":  vaultStatus,
		"settings":     settings,
	})
}

func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uptime := int64(time.Since(s.startedAt).Seconds())
	if uptime < 0 {
		uptime = 0
	}

	pebbleLinked := s.pebbleClient != nil
	pebbleReachable := false
	if pebbleLinked {
		pebbleReachable = s.pebbleClient.Ping(ctx)
	}

	now := s.meshPairing.now()
	s.meshPairing.mu.Lock()
	s.meshPairing.pruneInvitesLocked(now)
	pairedPeerCount := len(s.meshPairing.peers)
	activeInviteCount := len(s.meshPairing.invites)
	s.meshPairing.mu.Unlock()

	vaultItemCount := s.countVaultItems(ctx)
	auditEventCount := 0
	if s.audit != nil {
		auditEventCount = len(s.audit.Events())
	}

	writeJSON(w, http.StatusOK, DiagnosticsResponse{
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
	})
}
