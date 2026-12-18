package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/terminal"
)

const defaultTerminalBotScope = "direct"

type terminalCreateRequest struct {
	Target     string `json:"target,omitempty"`
	TargetName string `json:"targetName,omitempty"`
	HostID     string `json:"hostId,omitempty"`
	HostName   string `json:"hostName,omitempty"`
	Title      string `json:"title,omitempty"`
	Cwd        string `json:"cwd,omitempty"`
	Shell      string `json:"shell,omitempty"`
	Cols       uint16 `json:"cols,omitempty"`
	Rows       uint16 `json:"rows,omitempty"`
}

func isMobileOSName(osName string) bool {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "ios", "ipados", "android":
		return true
	default:
		return false
	}
}

func (s *Server) collectTerminalTargets(ctx context.Context, r *http.Request) []terminal.TargetInfo {
	targets := make([]terminal.TargetInfo, 0, 8)
	seen := make(map[string]struct{}, 8)

	localName := strings.TrimSpace(s.hostname)
	if localName == "" {
		localName = "localhost"
	}
	targets = append(targets, terminal.TargetInfo{
		ID:      "local",
		Name:    localName,
		Local:   true,
		HostID:  s.nodeID,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Online:  true,
		Kind:    "host",
		HostURL: s.bestReachableHostURL(r),
	})
	seen["local"] = struct{}{}
	if s.nodeID != "" {
		seen[s.nodeID] = struct{}{}
	}

	s.meshPairing.mu.RLock()
	localPeers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.RUnlock()

	peers := s.mergePebbleMeshPeers(ctx, r, localPeers)
	for i := range peers {
		p := &peers[i]
		if p.IsSelf {
			continue
		}
		if isMobileOSName(p.OS) && strings.TrimSpace(p.DesktopTarget) == "" && strings.TrimSpace(p.HostURL) == "" {
			continue
		}
		id := strings.TrimSpace(p.DesktopTarget)
		if id == "" {
			id = strings.TrimSpace(p.PeerID)
		}
		if id == "" {
			id = strings.TrimSpace(p.ID)
		}
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if pid := strings.TrimSpace(p.PeerID); pid != "" {
			seen[pid] = struct{}{}
		}
		name := strings.TrimSpace(p.DeviceName)
		if name == "" {
			name = id
		}
		online := true
		if p.Online != nil {
			online = *p.Online
		}
		kind := strings.TrimSpace(p.Source)
		if kind == "" {
			kind = "mesh"
		}
		targets = append(targets, terminal.TargetInfo{
			ID:      id,
			Name:    name,
			Local:   false,
			HostID:  strings.TrimSpace(p.PeerID),
			OS:      strings.TrimSpace(p.OS),
			Arch:    strings.TrimSpace(p.Arch),
			Online:  online,
			Kind:    kind,
			HostURL: strings.TrimSpace(p.HostURL),
		})
	}

	if s.pebbleClient != nil {
		if extra, err := s.pebbleClient.FetchTerminalTargets(ctx); err == nil {
			for _, t := range extra {
				id := strings.TrimSpace(t.ID)
				if id == "" || t.Local {
					continue
				}
				if _, dup := seen[id]; dup {
					continue
				}
				if hid := strings.TrimSpace(t.HostID); hid != "" {
					if _, dup := seen[hid]; dup {
						continue
					}
					seen[hid] = struct{}{}
				}
				seen[id] = struct{}{}
				targets = append(targets, t)
			}
		}
	}

	return targets
}

func (s *Server) handleTerminalTargets(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	targets := s.collectTerminalTargets(ctx, r)
	writeJSON(w, http.StatusOK, map[string]any{
		"targets": targets,
	})
}

func (s *Server) handleTerminalsList(w http.ResponseWriter, _ *http.Request) {
	items := s.terminals.List("")
	if items == nil {
		items = []terminal.SessionInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"terminals": items,
	})
}

func (s *Server) isLocalTerminalTarget(target string) bool {
	t := strings.TrimSpace(target)
	if t == "" || strings.EqualFold(t, "local") {
		return true
	}
	if s.nodeID != "" && t == s.nodeID {
		return true
	}
	return false
}

func (s *Server) handleTerminalsCreate(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerControlPolicy(w, r) {
		return
	}
	var req terminalCreateRequest
	if r.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
		if err := dec.Decode(&req); err != nil && !errors.Is(err, context.Canceled) && err.Error() != "EOF" {
			writeError(w, http.StatusBadRequest, "invalid terminal create payload")
			return
		}
	}

	target := strings.TrimSpace(req.Target)
	if target == "" {
		target = strings.TrimSpace(req.HostID)
	}
	if req.Cols == 0 {
		req.Cols = 120
	}
	if req.Rows == 0 {
		req.Rows = 36
	}

	// Direct local interactive PTY — zero video/ScreenCaptureKit/encoder overhead.
	if s.isLocalTerminalTarget(target) {
		targetName := strings.TrimSpace(req.TargetName)
		if targetName == "" {
			targetName = strings.TrimSpace(req.HostName)
		}
		if targetName == "" {
			targetName = s.hostname
		}
		sess, err := s.terminals.Create(terminal.CreateOptions{
			BotID:      defaultTerminalBotScope,
			Title:      strings.TrimSpace(req.Title),
			Target:     "local",
			TargetName: targetName,
			Cwd:        strings.TrimSpace(req.Cwd),
			Shell:      strings.TrimSpace(req.Shell),
			Cols:       req.Cols,
			Rows:       req.Rows,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		meta := sess.Info()
		s.broadcastEvent("terminal_updated", map[string]any{
			"action": "created",
			"id":     meta.ID,
			"target": meta.Target,
		})
		writeJSON(w, http.StatusCreated, meta)
		return
	}

	// Remote mesh target proxied through linked Pebble daemon (still zero video overhead).
	if s.pebbleClient == nil {
		writeError(w, http.StatusBadRequest, "remote terminal target requires a direct host connection or linked Pebble daemon")
		return
	}

	targetName := strings.TrimSpace(req.TargetName)
	if targetName == "" {
		targetName = strings.TrimSpace(req.HostName)
	}
	pebbleClient := s.pebbleClient
	sess, err := s.terminals.Create(terminal.CreateOptions{
		BotID:      defaultTerminalBotScope,
		Title:      strings.TrimSpace(req.Title),
		Target:     target,
		TargetName: targetName,
		Cwd:        strings.TrimSpace(req.Cwd),
		Shell:      strings.TrimSpace(req.Shell),
		Cols:       req.Cols,
		Rows:       req.Rows,
		RemoteOpener: func(ctx context.Context, opts terminal.CreateOptions) (*terminal.OpenResult, error) {
			dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()

			remoteMeta, err := pebbleClient.OpenTerminal(dialCtx, opts.Target, opts.Cwd, opts.Shell, int(opts.Cols), int(opts.Rows))
			if err != nil {
				return nil, err
			}
			conn, err := pebbleClient.DialTerminalWebSocket(dialCtx, remoteMeta.ID)
			if err != nil {
				closeCtx, closeCancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = pebbleClient.CloseTerminal(closeCtx, remoteMeta.ID)
				closeCancel()
				return nil, err
			}
			remoteID := remoteMeta.ID
			backend := terminal.NewRemoteWSBackend(conn, nil, func() {
				closeCtx, closeCancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer closeCancel()
				_ = pebbleClient.CloseTerminal(closeCtx, remoteID)
			})
			resolvedName := strings.TrimSpace(opts.TargetName)
			if resolvedName == "" {
				resolvedName = strings.TrimSpace(remoteMeta.TargetName)
			}
			if resolvedName == "" {
				resolvedName = opts.Target
			}
			return &terminal.OpenResult{
				Backend:    backend,
				Target:     opts.Target,
				TargetName: resolvedName,
				Cwd:        strings.TrimSpace(remoteMeta.Cwd),
				Shell:      strings.TrimSpace(remoteMeta.Shell),
				Title:      strings.TrimSpace(opts.Title),
			}, nil
		},
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	meta := sess.Info()
	s.broadcastEvent("terminal_updated", map[string]any{
		"action": "created",
		"id":     meta.ID,
		"target": meta.Target,
	})
	writeJSON(w, http.StatusCreated, meta)
}

func (s *Server) handleTerminalsDelete(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerControlPolicy(w, r) {
		return
	}
	termID := strings.TrimSpace(r.PathValue("termId"))
	if termID == "" {
		writeError(w, http.StatusBadRequest, "missing terminal id")
		return
	}
	if err := s.terminals.Delete(termID); err != nil {
		if errors.Is(err, terminal.ErrSessionNotFound) {
			writeError(w, http.StatusNotFound, "terminal session not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastEvent("terminal_closed", map[string]any{
		"id": termID,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"id": termID,
	})
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerControlPolicy(w, r) {
		return
	}
	if !isSameOriginRequest(r) {
		writeError(w, http.StatusForbidden, "origin not allowed")
		return
	}
	termID := strings.TrimSpace(r.PathValue("termId"))
	if termID == "" {
		writeError(w, http.StatusBadRequest, "missing terminal id")
		return
	}
	sess, ok := s.terminals.Get(termID)
	if !ok {
		writeError(w, http.StatusNotFound, "terminal session not found")
		return
	}
	if !s.trackBG() {
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	defer s.bgWG.Done()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	meta := sess.Info()
	streamID := s.registerActiveStreamForTarget(meta.Target, "terminal", cancel)
	defer s.unregisterActiveStream(streamID)

	unregPeer := s.peerSessions.register(requestPeerID(r), cancel)
	defer unregPeer()

	_ = terminal.ServeWebSocket(w, r.WithContext(ctx), sess, terminal.WSOptions{
		InsecureSkipVerify: true, // Origin strictly checked via isSameOriginRequest above.
		CancelCh:           ctx.Done(),
		CancelReason:       "session revoked",
	})
}
