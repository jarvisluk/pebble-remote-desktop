package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
)

const DefaultMinClientVersion = "1.0.0"

// UpdateManager returns the lazily initialized update.Manager wired to active remote desktop sessions.
func (s *Server) UpdateManager() *update.Manager {
	s.updaterMu.Lock()
	defer s.updaterMu.Unlock()
	if s.updater != nil {
		return s.updater
	}
	opts := update.Options{
		StateDir:       s.dataDir,
		CurrentVersion: s.version,
		CurrentBuild:   s.currentBuild,
		DeviceID:       s.nodeID,
		ManifestURL:    s.updateManifestURL,
		PeerProvider:   s.collectTrustedPeerUpdateInfo,
		OnRestart:      s.onRestart,
		Drain:          s.drainHooks(),
	}
	if strings.TrimSpace(s.updatePublicKey) != "" {
		if pub, err := update.DecodeEd25519PublicKey(s.updatePublicKey); err == nil {
			opts.PublicKey = pub
			opts.RequireSignature = true
		}
	}
	s.updater = update.NewManager(opts)
	return s.updater
}

func (s *Server) drainHooks() *update.DrainHooks {
	return &update.DrainHooks{
		Snapshot: s.activeSessionDrainStatus,
		BeginDrain: func(_ string) update.DrainStatus {
			return s.activeSessionDrainStatus()
		},
		EndDrain: func() {},
		WaitDrained: func(ctx context.Context, onChange func(update.DrainStatus)) error {
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			var last update.DrainStatus
			hasLast := false
			for {
				st := s.activeSessionDrainStatus()
				if onChange != nil && (!hasLast ||
					st.ActiveViewers != last.ActiveViewers ||
					st.ActiveControllers != last.ActiveControllers ||
					st.ActiveTurns != last.ActiveTurns) {
					onChange(st)
				}
				last = st
				hasLast = true
				if st.ActiveViewers == 0 && st.ActiveControllers == 0 && st.ActiveTurns == 0 {
					return nil
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-ticker.C:
				}
			}
		},
	}
}

func (s *Server) activeSessionDrainStatus() update.DrainStatus {
	s.activeStreamsMu.Lock()
	defer s.activeStreamsMu.Unlock()
	var viewers, controllers int
	for _, entry := range s.activeStreams {
		switch entry.mode {
		case "control":
			controllers++
		case "video":
			viewers++
		}
	}
	return update.DrainStatus{
		ActiveViewers:     viewers,
		ActiveControllers: controllers,
		ActiveTurns:       viewers + controllers,
	}
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.UpdateManager().Status())
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Channel string `json:"channel"`
		Proxy   string `json:"proxy"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
			return
		}
	}
	if ch := strings.ToLower(strings.TrimSpace(body.Channel)); ch != "" && ch != update.ChannelStable && ch != update.ChannelPrerelease {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid update channel (expected stable or prerelease)"})
		return
	}
	if _, err := update.ValidateProxyURL(body.Proxy); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "code": update.ErrorCodeOf(err)})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	st := s.UpdateManager().CheckNow(ctx, body.Channel, body.Proxy)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	var body update.ApplyOptions
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
			return
		}
	}
	if body.DrainTimeoutSec < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "drainTimeoutSec must be >= 0"})
		return
	}
	st, err := s.UpdateManager().StartApply(r.Context(), body)
	if err != nil {
		code := update.ErrorCodeOf(err)
		httpStatus := http.StatusBadRequest
		switch code {
		case update.ErrCodeUnsupported:
			httpStatus = http.StatusNotImplemented
		case update.ErrCodeNotWritable:
			httpStatus = http.StatusForbidden
		case update.ErrCodeBusy:
			httpStatus = http.StatusConflict
		case update.ErrCodeNetwork, update.ErrCodeRateLimited:
			httpStatus = http.StatusBadGateway
		}
		payload := map[string]any{"error": err.Error()}
		if code != "" {
			payload["code"] = code
		}
		writeJSON(w, httpStatus, payload)
		return
	}
	if update.IsApplyingState(st.State) {
		writeJSON(w, http.StatusAccepted, st)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleUpdateCancel(w http.ResponseWriter, _ *http.Request) {
	st, err := s.UpdateManager().CancelApply()
	if err != nil {
		code := update.ErrorCodeOf(err)
		httpStatus := http.StatusBadRequest
		if code == update.ErrCodeBusy {
			httpStatus = http.StatusConflict
		}
		payload := map[string]any{"error": err.Error()}
		if code != "" {
			payload["code"] = code
		}
		writeJSON(w, httpStatus, payload)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var patch update.ConfigPatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&patch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	st, err := s.UpdateManager().UpdateConfig(patch)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func writeUpdateArtifactHeaders(w http.ResponseWriter, art *update.PreparedArtifact) {
	h := w.Header()
	h.Set(update.HeaderUpdateVersion, art.Version)
	h.Set(update.HeaderUpdateKind, art.Kind)
	h.Set(update.HeaderUpdateFormat, art.Format)
	h.Set(update.HeaderUpdateSHA256, art.SHA256)
	h.Set(update.HeaderUpdateOS, art.OS)
	h.Set(update.HeaderUpdateArch, art.Arch)
	h.Set(update.HeaderUpdateSource, art.Source)
	if art.SHA256 != "" {
		h.Set("ETag", `"`+art.SHA256+`"`)
	}
	if art.Source == update.ArtifactSourceSelfBundle {
		h.Set("Cache-Control", "private, no-cache")
	} else {
		h.Set("Cache-Control", "private, max-age=3600, immutable")
	}
}

func servePreparedUpdateArtifact(w http.ResponseWriter, r *http.Request, art *update.PreparedArtifact) {
	writeUpdateArtifactHeaders(w, art)
	if art.SHA256 != "" && ifNoneMatchMatches(r.Header.Get("If-None-Match"), `"`+art.SHA256+`"`) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	f, err := os.Open(art.Path)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to open prepared artifact"})
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to stat prepared artifact"})
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	if art.Filename != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(art.Filename, `"`, "")))
	}
	http.ServeContent(w, r, art.Filename, info.ModTime(), f)
}

func writeUpdateArtifactError(w http.ResponseWriter, err error) {
	code := update.ErrorCodeOf(err)
	status := http.StatusBadGateway
	switch code {
	case update.ErrCodeBundleIncompatible:
		status = http.StatusConflict
	case update.ErrCodeInvalidResponse:
		status = http.StatusBadRequest
	case update.ErrCodeNoAsset:
		status = http.StatusNotFound
	case update.ErrCodeUnsupported:
		status = http.StatusNotImplemented
	case update.ErrCodeChecksumMismatch:
		status = http.StatusBadGateway
	}
	payload := map[string]any{"error": err.Error()}
	if code != "" {
		payload["code"] = code
	}
	writeJSON(w, status, payload)
}

func (s *Server) handleUpdateSelfBundle(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	art, err := s.UpdateManager().PrepareSelfBundle(update.SelfBundleRequest{
		OS:   q.Get("os"),
		Arch: q.Get("arch"),
		Kind: q.Get("kind"),
	})
	if err != nil {
		writeUpdateArtifactError(w, err)
		return
	}
	servePreparedUpdateArtifact(w, r, art)
}

func (s *Server) handleUpdateReleaseArtifact(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	art, err := s.UpdateManager().PrepareReleaseArtifact(ctx, update.ReleaseArtifactRequest{
		Version: q.Get("version"),
		OS:      q.Get("os"),
		Arch:    q.Get("arch"),
		Kind:    q.Get("kind"),
	})
	if err != nil {
		writeUpdateArtifactError(w, err)
		return
	}
	servePreparedUpdateArtifact(w, r, art)
}

const maxPeerOfferBodyBytes = 16 * 1024

func (s *Server) handleUpdatePeerOffer(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing json body"})
		return
	}
	raw, err := readLimitedBody(r.Body, maxPeerOfferBodyBytes+1)
	_ = r.Body.Close()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read request body"})
		return
	}
	if len(raw) > maxPeerOfferBodyBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "peer offer payload exceeds 16 KiB limit"})
		return
	}
	var offer update.PeerOffer
	if err := json.Unmarshal(raw, &offer); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	if dedup, retryAfterSec := checkAndRecordPeerOfferDedup(offer.PeerID, r.RemoteAddr, offer.Version); dedup {
		writeJSON(w, http.StatusOK, update.PeerOfferResult{
			Accepted:      false,
			Reason:        "duplicate_offer",
			TargetVersion: strings.TrimPrefix(strings.TrimSpace(offer.Version), "v"),
			RetryAfterSec: retryAfterSec,
		})
		return
	}
	if offer.AuthToken == "" {
		offer.AuthToken = extractRequestToken(r)
	}
	res := s.UpdateManager().HandlePeerOffer(r.Context(), offer)
	if res.Accepted {
		writeJSON(w, http.StatusAccepted, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
