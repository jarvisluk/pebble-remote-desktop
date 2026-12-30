package update

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// PeerOffer is a push notification or discovered advertisement from a trusted Mesh peer.
type PeerOffer struct {
	PeerID    string `json:"peerId,omitempty"`
	Version   string `json:"version"`
	Build     int    `json:"build,omitempty"`
	OS        string `json:"os,omitempty"`
	Arch      string `json:"arch,omitempty"`
	Kind      string `json:"kind,omitempty"`
	BaseURL   string `json:"baseUrl,omitempty"`
	AuthToken string `json:"-"`
	Source    string `json:"source,omitempty"`
}

// PeerInfo describes a trusted online Mesh peer discovered periodically.
type PeerInfo struct {
	PeerID    string
	Version   string
	Build     int
	OS        string
	Arch      string
	HostURL   string
	AuthToken string
	Draining  bool
}

// PeerOfferResult summarizes how the Manager responded to a peer update offer.
type PeerOfferResult struct {
	Accepted      bool   `json:"accepted"`
	Reason        string `json:"reason,omitempty"`
	TargetVersion string `json:"targetVersion,omitempty"`
	Source        string `json:"source,omitempty"`
	RetryAfterSec int64  `json:"retryAfterSec,omitempty"`
}

var peerBackoffSteps = []time.Duration{
	5 * time.Minute,
	15 * time.Minute,
	time.Hour,
	6 * time.Hour,
}

type peerFailureEntry struct {
	Failures  int
	Permanent bool
	NextRetry time.Time
	LastError string
}

type peerBackoffTracker struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]*peerFailureEntry
}

func newPeerBackoffTracker() *peerBackoffTracker {
	return &peerBackoffTracker{
		now:     time.Now,
		entries: make(map[string]*peerFailureEntry),
	}
}

func (b *peerBackoffTracker) canAttempt(version string) (ok bool, permanent bool, retryAfter time.Duration) {
	key := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if key == "" {
		return false, true, 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	e, exists := b.entries[key]
	if !exists {
		return true, false, 0
	}
	if e.Permanent {
		return false, true, 0
	}
	now := b.now()
	if now.Before(e.NextRetry) {
		return false, false, e.NextRetry.Sub(now)
	}
	return true, false, 0
}

func (b *peerBackoffTracker) recordFailure(version string, err error) {
	key := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if key == "" {
		return
	}
	code := ErrorCodeOf(err)
	isPermanent := false
	switch code {
	case ErrCodeUnsupported, ErrCodeDowngrade, ErrCodeYanked, ErrCodeInvalidSignature, ErrCodeNotWritable:
		isPermanent = true
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	e, exists := b.entries[key]
	if !exists {
		e = &peerFailureEntry{}
		b.entries[key] = e
	}
	e.Failures++
	e.LastError = err.Error()
	if isPermanent || e.Failures > len(peerBackoffSteps) {
		e.Permanent = true
		e.NextRetry = time.Time{}
		return
	}
	step := peerBackoffSteps[e.Failures-1]
	e.NextRetry = b.now().Add(step)
}

func (b *peerBackoffTracker) recordSuccess(version string) {
	key := strings.TrimPrefix(strings.TrimSpace(version), "v")
	b.mu.Lock()
	delete(b.entries, key)
	b.mu.Unlock()
}

// HandlePeerOffer evaluates an advertised newer version from a trusted Mesh peer.
// If AutoFollowPeers is enabled, no other peer is draining, and backoff allows it,
// it attempts: self-bundle -> release-artifact (on bundle_incompatible) -> GitHub Releases fallback.
func (m *Manager) HandlePeerOffer(ctx context.Context, offer PeerOffer) PeerOfferResult {
	cleanVer := strings.TrimPrefix(strings.TrimSpace(offer.Version), "v")
	if cleanVer == "" {
		return PeerOfferResult{Accepted: false, Reason: "missing_version"}
	}

	m.mu.Lock()
	if m.readOnly {
		m.mu.Unlock()
		return PeerOfferResult{Accepted: false, Reason: "read_only", TargetVersion: cleanVer}
	}
	cfg := m.cfg
	curVer := m.currentVersion
	curBuild := m.currentBuild
	busy := IsApplyingState(m.state)
	supported := m.installTarget.Supported
	targetPath := m.installTarget.Path
	targetKind := m.installTarget.Kind
	m.mu.Unlock()

	if !cfg.AutoFollowPeers {
		return PeerOfferResult{Accepted: false, Reason: "auto_follow_disabled", TargetVersion: cleanVer}
	}
	if !IsNewer(cleanVer, curVer) {
		if !(cleanVer == strings.TrimPrefix(curVer, "v") && offer.Build > curBuild && curBuild > 0) {
			return PeerOfferResult{Accepted: false, Reason: "not_newer", TargetVersion: cleanVer}
		}
	}
	if !supported {
		return PeerOfferResult{Accepted: false, Reason: "self_update_unsupported", TargetVersion: cleanVer}
	}
	if busy {
		return PeerOfferResult{Accepted: false, Reason: "update_busy", TargetVersion: cleanVer}
	}
	if m.peerProvider != nil {
		for _, p := range m.peerProvider() {
			if p.Draining && p.PeerID != offer.PeerID {
				return PeerOfferResult{Accepted: false, Reason: "peer_draining", TargetVersion: cleanVer}
			}
		}
	}
	if ok, permanent, retryAfter := m.peerBackoff.canAttempt(cleanVer); !ok {
		if permanent {
			return PeerOfferResult{Accepted: false, Reason: "circuit_open", TargetVersion: cleanVer}
		}
		return PeerOfferResult{
			Accepted:      false,
			Reason:        "backoff_active",
			TargetVersion: cleanVer,
			RetryAfterSec: int64(retryAfter.Seconds()),
		}
	}

	// Reserve applying state and launch background peer-follow workflow.
	runCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	if IsApplyingState(m.state) {
		m.mu.Unlock()
		cancel()
		return PeerOfferResult{Accepted: false, Reason: "update_busy", TargetVersion: cleanVer}
	}
	m.applyID++
	myID := m.applyID
	m.applyCancel = cancel
	doneCh := make(chan struct{})
	m.applyDone = doneCh
	m.targetVer = cleanVer
	m.state = StateDownloading
	m.progress = 0
	m.errMsg = ""
	m.errCode = ""
	m.drain = nil
	snap := m.snapshotLocked()
	m.mu.Unlock()
	m.emit(snap)

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer close(doneCh)
		defer cancel()
		m.runPeerFollow(runCtx, myID, offer, cleanVer, targetPath, targetKind, cfg.Proxy)
	}()

	return PeerOfferResult{
		Accepted:      true,
		Reason:        "started",
		TargetVersion: cleanVer,
		Source:        cmp.Or(offer.Source, "peer_offer"),
	}
}

// CheckPeersForUpdate inspects trusted online peers, skips if any peer is draining,
// and triggers HandlePeerOffer for the highest newer version advertised.
func (m *Manager) CheckPeersForUpdate(ctx context.Context, peers []PeerInfo) PeerOfferResult {
	var best *PeerInfo
	for i := range peers {
		p := &peers[i]
		if p.Draining {
			return PeerOfferResult{Accepted: false, Reason: "peer_draining"}
		}
		if strings.TrimSpace(p.Version) == "" || strings.TrimSpace(p.HostURL) == "" {
			continue
		}
		if best == nil || IsNewer(p.Version, best.Version) {
			best = p
		}
	}
	if best == nil {
		return PeerOfferResult{Accepted: false, Reason: "no_eligible_peer"}
	}
	return m.HandlePeerOffer(ctx, PeerOffer{
		PeerID:    best.PeerID,
		Version:   best.Version,
		Build:     best.Build,
		OS:        best.OS,
		Arch:      best.Arch,
		BaseURL:   best.HostURL,
		AuthToken: best.AuthToken,
		Source:    "peer_discovery",
	})
}

func (m *Manager) runPeerFollow(
	ctx context.Context,
	myID uint64,
	offer PeerOffer,
	targetVersion string,
	targetPath string,
	targetKind string,
	proxy string,
) {
	fail := func(err error) {
		m.peerBackoff.recordFailure(targetVersion, err)
		m.mu.Lock()
		if m.applyID != myID {
			m.mu.Unlock()
			return
		}
		if errors.Is(err, context.Canceled) {
			m.state = StateIdle
			m.errMsg = ""
			m.errCode = ""
		} else {
			m.state = StateError
			m.errMsg = err.Error()
			m.errCode = ErrorCodeOf(err)
		}
		m.progress = 0
		m.drain = nil
		snap := m.snapshotLocked()
		m.mu.Unlock()
		m.emit(snap)
	}

	client, cleanup, err := m.checker.artifactHTTPClient(proxy)
	if err != nil {
		fail(err)
		return
	}
	defer cleanup()

	stageDir := filepath.Dir(targetPath)
	if targetKind == InstallKindAppBundle {
		stageDir = filepath.Dir(targetPath)
	}
	stageFile, err := os.CreateTemp(stageDir, ".pebble-peer-stage-*")
	if err != nil {
		fail(&CheckError{Code: ErrCodeNotWritable, Message: fmt.Sprintf("create peer stage file: %v", err), Err: err})
		return
	}
	stagePath := stageFile.Name()
	_ = stageFile.Close()
	removeStage := true
	defer func() {
		if removeStage {
			_ = os.Remove(stagePath)
		}
	}()

	downloadedFormat := ArtifactFormatRaw
	var lastErr error

	// 1. Try peer /api/update/self-bundle -> on bundle_incompatible try /api/update/release-artifact.
	baseURL := strings.TrimRight(strings.TrimSpace(offer.BaseURL), "/")
	if baseURL != "" {
		selfURL := fmt.Sprintf("%s/api/update/self-bundle?os=%s&arch=%s&kind=%s",
			baseURL, url.QueryEscape(runtime.GOOS), url.QueryEscape(runtime.GOARCH), url.QueryEscape(targetKind))
		format, err := m.downloadFromPeerEndpoint(ctx, client, selfURL, offer.AuthToken, stagePath, myID)
		if err == nil {
			downloadedFormat = format
			lastErr = nil
		} else {
			lastErr = err
			if ErrorCodeOf(err) == ErrCodeBundleIncompatible {
				relayURL := fmt.Sprintf("%s/api/update/release-artifact?version=%s&os=%s&arch=%s&kind=%s",
					baseURL, url.QueryEscape(targetVersion), url.QueryEscape(runtime.GOOS), url.QueryEscape(runtime.GOARCH), url.QueryEscape(targetKind))
				format, relayErr := m.downloadFromPeerEndpoint(ctx, client, relayURL, offer.AuthToken, stagePath, myID)
				if relayErr == nil {
					downloadedFormat = format
					lastErr = nil
				} else {
					lastErr = relayErr
				}
			}
		}
	}

	// 2. Fallback to GitHub Releases / manifest if peer download was unavailable or failed.
	if baseURL == "" || lastErr != nil {
		if ctx.Err() != nil {
			fail(ctx.Err())
			return
		}
		info, _, checkErr := m.checker.Check(ctx, m.cfg.Channel, proxy, "", nil)
		if checkErr != nil {
			fail(cmp.Or(checkErr, lastErr))
			return
		}
		if info == nil {
			if lastErr == nil {
				lastErr = &CheckError{Code: ErrCodeNoAsset, Message: "no fallback release metadata available"}
			}
			fail(lastErr)
			return
		}
		asset, ok := info.AssetForPlatform(runtime.GOOS, runtime.GOARCH)
		if !ok {
			if lastErr == nil {
				lastErr = &CheckError{Code: ErrCodeNoAsset, Message: fmt.Sprintf("no downloadable asset for %s-%s", runtime.GOOS, runtime.GOARCH)}
			}
			fail(lastErr)
			return
		}
		if dlErr := DownloadAssetWithFallback(ctx, client, asset, stagePath, func(pct int) {
			m.mu.Lock()
			if m.applyID == myID {
				m.progress = pct
				snap := m.snapshotLocked()
				m.mu.Unlock()
				m.emit(snap)
				return
			}
			m.mu.Unlock()
		}); dlErr != nil {
			fail(dlErr)
			return
		}
		if strings.HasSuffix(strings.ToLower(asset.URL), ".zip") {
			downloadedFormat = ArtifactFormatZip
		}
	}

	m.peerBackoff.recordSuccess(targetVersion)

	rel := ReleaseInfo{
		Version: targetVersion,
		Build:   offer.Build,
		Tag:     "v" + targetVersion,
	}
	if m.finishApplyFromStage(ctx, myID, rel, stagePath, targetPath, targetKind, downloadedFormat, 60*time.Second) {
		removeStage = false
	}
}

func (m *Manager) downloadFromPeerEndpoint(
	ctx context.Context,
	client *http.Client,
	rawURL string,
	authToken string,
	destPath string,
	myID uint64,
) (format string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}
	if tok := strings.TrimSpace(authToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("peer update request failed: %v", err), Err: err}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusUnsupportedMediaType ||
		resp.StatusCode == http.StatusUnprocessableEntity || resp.StatusCode == http.StatusNotImplemented {
		var errPayload struct {
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&errPayload)
		code := cmp.Or(errPayload.Code, ErrCodeBundleIncompatible)
		return "", &CheckError{Code: code, Message: cmp.Or(errPayload.Error, fmt.Sprintf("peer returned HTTP %d", resp.StatusCode))}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("peer update returned HTTP %d", resp.StatusCode)}
	}

	expectedSHA := strings.ToLower(strings.TrimSpace(resp.Header.Get(HeaderUpdateSHA256)))
	format = cmp.Or(strings.ToLower(strings.TrimSpace(resp.Header.Get(HeaderUpdateFormat))), ArtifactFormatRaw)
	total := resp.ContentLength

	tmpPath := destPath + ".peerpart"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	committed := false
	defer func() {
		if !committed {
			_ = f.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	bufPtr := largeCopyBufPool.Get().(*[]byte)
	defer largeCopyBufPool.Put(bufPtr)
	buf := *bufPtr
	var written int64
	lastPct := -1
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				return "", &CheckError{Code: ErrCodeApplyFailed, Message: wErr.Error(), Err: wErr}
			}
			_, _ = hasher.Write(buf[:n])
			written += int64(n)
			if total > 0 {
				pct := int((written * 100) / total)
				if pct > 100 {
					pct = 100
				}
				if pct != lastPct {
					lastPct = pct
					m.mu.Lock()
					if m.applyID == myID {
						m.progress = pct
						s := m.snapshotLocked()
						m.mu.Unlock()
						m.emit(s)
					} else {
						m.mu.Unlock()
					}
				}
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return "", &CheckError{Code: ErrCodeNetwork, Message: rErr.Error(), Err: rErr}
		}
	}
	if err := f.Sync(); err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	if err := f.Close(); err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA != "" && gotSHA != expectedSHA {
		return "", &CheckError{
			Code:    ErrCodeChecksumMismatch,
			Message: fmt.Sprintf("peer artifact SHA-256 mismatch: expected %s, got %s", expectedSHA, gotSHA),
		}
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	committed = true
	return format, nil
}
