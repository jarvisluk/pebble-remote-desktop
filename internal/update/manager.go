package update

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	StateIdle           = "idle"
	StateChecking       = "checking"
	StateUpToDate       = "up_to_date"
	StateAvailable      = "available"
	StateDownloading    = "downloading"
	StateStaging        = "staging"
	StateReadyToInstall = "ready_to_install"
	StateApplying       = "applying"
	StatePendingRestart = "pending_restart"
	StateError          = "error"
	DefaultInterval     = "6h"
	defaultInitWait     = 15 * time.Second
)

// IsApplyingState reports whether s represents an in-flight download/stage/apply phase.
func IsApplyingState(s string) bool {
	switch s {
	case StateDownloading, StateStaging, StateReadyToInstall, StateApplying:
		return true
	default:
		return false
	}
}

// Config holds persisted auto-update preferences.
type Config struct {
	AutoCheck       bool   `json:"autoCheck"`
	AutoApply       bool   `json:"autoApply"`
	AutoFollowPeers bool   `json:"autoFollowPeers"`
	Interval        string `json:"interval"`
	Channel         string `json:"channel"`
	Proxy           string `json:"proxy,omitempty"`
}

// ConfigPatch represents a partial update to Config.
type ConfigPatch struct {
	AutoCheck       *bool   `json:"autoCheck,omitempty"`
	AutoApply       *bool   `json:"autoApply,omitempty"`
	AutoFollowPeers *bool   `json:"autoFollowPeers,omitempty"`
	Interval        *string `json:"interval,omitempty"`
	Channel         *string `json:"channel,omitempty"`
	Proxy           *string `json:"proxy,omitempty"`
}

// DrainStatus reports active remote desktop sessions preventing immediate restart.
type DrainStatus struct {
	ActiveViewers     int    `json:"activeViewers"`
	ActiveControllers int    `json:"activeControllers"`
	ActiveTurns       int    `json:"activeTurns"`
	Deferred          bool   `json:"deferred"`
	Reason            string `json:"reason,omitempty"`
}

// DrainHooks lets the host server coordinate graceful idle-deferred restarts.
type DrainHooks struct {
	Snapshot    func() DrainStatus
	BeginDrain  func(reason string) DrainStatus
	EndDrain    func()
	WaitDrained func(ctx context.Context, onChange func(DrainStatus)) error
}

// RestartRequest is emitted to the host runtime after a new binary is swapped into place.
type RestartRequest struct {
	TargetPath string
	BackupPath string
	Version    string
	Build      int
}

// Status is the JSON payload returned by GET/POST/PATCH /api/update/*.
type Status struct {
	CurrentVersion      string       `json:"currentVersion"`
	CurrentBuild        int          `json:"currentBuild,omitempty"`
	State               string       `json:"state"`
	HasUpdate           bool         `json:"hasUpdate"`
	Latest              *ReleaseInfo `json:"latest,omitempty"`
	CheckedAt           string       `json:"checkedAt,omitempty"`
	Error               string       `json:"error,omitempty"`
	ErrorCode           string       `json:"errorCode,omitempty"`
	Config              Config       `json:"config"`
	SelfUpdateSupported bool         `json:"selfUpdateSupported"`
	SelfUpdateReason    string       `json:"selfUpdateReason,omitempty"`
	InstallKind         string       `json:"installKind,omitempty"`
	TargetVersion       string       `json:"targetVersion,omitempty"`
	Progress            int          `json:"progress,omitempty"`
	Drain               *DrainStatus `json:"drain,omitempty"`
}

// ApplyOptions configures StartApply.
type ApplyOptions struct {
	Version         string `json:"version,omitempty"`
	Channel         string `json:"channel,omitempty"`
	Proxy           string `json:"proxy,omitempty"`
	DrainTimeoutSec int    `json:"drainTimeoutSec,omitempty"`
	Force           bool   `json:"force,omitempty"`
}

// Options configures a Manager instance.
type Options struct {
	StateDir            string
	CurrentVersion      string
	CurrentBuild        int
	DeviceID            string
	Repo                string
	ManifestURL         string
	SignatureURL        string
	ReleaseDownloadBase string
	RelayCacheMaxBytes  int64
	PublicKey           ed25519.PublicKey
	RequireSignature    bool
	APIBase             string
	HTTPClient          *http.Client
	InitialDelay        time.Duration
	InstallTargetPath   string
	PeerProvider        func() []PeerInfo
	Drain               *DrainHooks
	OnRestart           func(RestartRequest)
	OnChange            func(Status)
	// ReadOnly disables all local disk writes and binary mutations (for read-only CLI inspection).
	ReadOnly bool
}

type persistedState struct {
	Config        Config       `json:"config"`
	ETag          string       `json:"etag,omitempty"`
	ETagChannel   string       `json:"etagChannel,omitempty"`
	Latest        *ReleaseInfo `json:"latest,omitempty"`
	LatestChannel string       `json:"latestChannel,omitempty"`
	CheckedAt     string       `json:"checkedAt,omitempty"`
}

// DefaultConfig returns sensible defaults (auto-check on, idle-only auto-apply off by default).
func DefaultConfig() Config {
	return Config{
		AutoCheck:       true,
		AutoApply:       false,
		AutoFollowPeers: true,
		Interval:        DefaultInterval,
		Channel:         ChannelStable,
	}
}

// IntervalDuration maps a config interval string to time.Duration.
func IntervalDuration(interval string) (time.Duration, bool) {
	switch strings.ToLower(strings.TrimSpace(interval)) {
	case "30m":
		return 30 * time.Minute, true
	case "1h":
		return time.Hour, true
	case "6h":
		return 6 * time.Hour, true
	case "24h":
		return 24 * time.Hour, true
	default:
		return 0, false
	}
}

// ValidateConfig validates and normalizes a Config.
func ValidateConfig(cfg Config) (Config, error) {
	iv := cmp.Or(strings.ToLower(strings.TrimSpace(cfg.Interval)), DefaultInterval)
	if _, ok := IntervalDuration(iv); !ok {
		return Config{}, fmt.Errorf("invalid update interval %q (expected 30m, 1h, 6h, or 24h)", cfg.Interval)
	}
	ch := cmp.Or(strings.ToLower(strings.TrimSpace(cfg.Channel)), ChannelStable)
	if ch != ChannelStable && ch != ChannelPrerelease {
		return Config{}, fmt.Errorf("invalid update channel %q (expected stable or prerelease)", cfg.Channel)
	}
	proxy, err := ValidateProxyURL(cfg.Proxy)
	if err != nil {
		return Config{}, err
	}
	return Config{
		AutoCheck:       cfg.AutoCheck,
		AutoApply:       cfg.AutoApply,
		AutoFollowPeers: cfg.AutoFollowPeers,
		Interval:        iv,
		Channel:         ch,
		Proxy:           proxy,
	}, nil
}

// Manager coordinates update checks, downloads, verification, draining, and atomic swaps.
type Manager struct {
	stateDir            string
	statePath           string
	currentVersion      string
	currentBuild        int
	deviceID            string
	checker             *Checker
	releaseDownloadBase string
	relayMaxBytes       int64
	relayFlight         artifactFlight
	relayCleanupOnce    sync.Once
	peerBackoff         *peerBackoffTracker
	peerProvider        func() []PeerInfo
	initialDelay        time.Duration
	installTargetPath   string
	drainHooks          *DrainHooks
	onRestart           func(RestartRequest)
	onChange            func(Status)
	readOnly            bool

	mu            sync.Mutex
	cfg           Config
	etag          string
	etagCh        string
	latest        *ReleaseInfo
	latestCh      string
	checkedAt     string
	state         string
	errMsg        string
	errCode       string
	installTarget InstallTarget
	targetVer     string
	progress      int
	drain         *DrainStatus
	applyID       uint64
	applyCancel   context.CancelFunc
	applyDone     chan struct{}
	wakeCh        chan struct{}
	wg            sync.WaitGroup
}

// NewManager creates a new update Manager and loads any persisted state from StateDir.
func NewManager(opts Options) *Manager {
	initDelay := opts.InitialDelay
	if initDelay <= 0 {
		initDelay = defaultInitWait
	}
	stateDir := strings.TrimSpace(opts.StateDir)
	statePath := ""
	if stateDir != "" {
		statePath = filepath.Join(stateDir, "update.json")
	}
	ver := cmp.Or(strings.TrimSpace(opts.CurrentVersion), "0.1.0")
	var target InstallTarget
	if opts.ReadOnly {
		target = DetectInstallTargetReadOnly(opts.InstallTargetPath)
	} else {
		target = DetectInstallTarget(opts.InstallTargetPath)
		if target.Supported && target.Kind == InstallKindBinary {
			CleanupStaleBackup(target.Path)
		}
	}
	m := &Manager{
		stateDir:            stateDir,
		statePath:           statePath,
		currentVersion:      ver,
		currentBuild:        opts.CurrentBuild,
		deviceID:            strings.TrimSpace(opts.DeviceID),
		releaseDownloadBase: strings.TrimSpace(opts.ReleaseDownloadBase),
		relayMaxBytes:       opts.RelayCacheMaxBytes,
		peerBackoff:         newPeerBackoffTracker(),
		peerProvider:        opts.PeerProvider,
		checker: &Checker{
			Repo:             opts.Repo,
			ManifestURL:      opts.ManifestURL,
			SignatureURL:     opts.SignatureURL,
			PublicKey:        opts.PublicKey,
			RequireSignature: opts.RequireSignature,
			APIBase:          opts.APIBase,
			CurrentVersion:   ver,
			CurrentBuild:     opts.CurrentBuild,
			HTTPClient:       opts.HTTPClient,
		},
		initialDelay:      initDelay,
		installTargetPath: opts.InstallTargetPath,
		drainHooks:        opts.Drain,
		onRestart:         opts.OnRestart,
		onChange:          opts.OnChange,
		readOnly:          opts.ReadOnly,
		cfg:               DefaultConfig(),
		state:             StateIdle,
		installTarget:     target,
		wakeCh:            make(chan struct{}, 1),
	}
	m.load()
	return m
}

func (m *Manager) load() {
	if m.statePath == "" {
		return
	}
	raw, err := os.ReadFile(m.statePath)
	if err != nil {
		return
	}
	var ps persistedState
	if json.Unmarshal(raw, &ps) != nil {
		return
	}
	if norm, err := ValidateConfig(ps.Config); err == nil {
		m.cfg = norm
	}
	m.etag = strings.TrimSpace(ps.ETag)
	m.etagCh = strings.TrimSpace(ps.ETagChannel)
	m.latest = ps.Latest
	m.latestCh = strings.TrimSpace(ps.LatestChannel)
	m.checkedAt = strings.TrimSpace(ps.CheckedAt)
	if m.latest != nil {
		eligible, _ := IsEligibleForUpdate(m.latest, m.currentVersion, m.currentBuild, m.deviceID)
		if eligible {
			m.state = StateAvailable
		} else {
			m.state = StateUpToDate
		}
	} else if m.checkedAt != "" {
		m.state = StateUpToDate
	}
}

func (m *Manager) saveLocked() error {
	if m.readOnly || m.statePath == "" {
		return nil
	}
	dir := filepath.Dir(m.statePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var latestCopy *ReleaseInfo
	if m.latest != nil {
		cp := *m.latest
		latestCopy = &cp
	}
	ps := persistedState{
		Config:        m.cfg,
		ETag:          m.etag,
		ETagChannel:   m.etagCh,
		Latest:        latestCopy,
		LatestChannel: m.latestCh,
		CheckedAt:     m.checkedAt,
	}
	raw, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, ".update-*.json.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, m.statePath); err != nil {
		return err
	}
	committed = true
	return nil
}

func (m *Manager) snapshotLocked() Status {
	var latestCopy *ReleaseInfo
	hasUpdate := false
	if m.latest != nil {
		cp := *m.latest
		latestCopy = &cp
		eligible, _ := IsEligibleForUpdate(&cp, m.currentVersion, m.currentBuild, m.deviceID)
		hasUpdate = eligible
	}
	st := cmp.Or(m.state, StateIdle)
	if st == StateUpToDate && hasUpdate {
		st = StateAvailable
	} else if st == StateAvailable && !hasUpdate {
		st = StateUpToDate
	}
	var drainCopy *DrainStatus
	if m.drain != nil {
		d := *m.drain
		drainCopy = &d
	} else if m.drainHooks != nil && m.drainHooks.Snapshot != nil {
		d := m.drainHooks.Snapshot()
		drainCopy = &d
	}
	return Status{
		CurrentVersion:      m.currentVersion,
		CurrentBuild:        m.currentBuild,
		State:               st,
		HasUpdate:           hasUpdate,
		Latest:              latestCopy,
		CheckedAt:           m.checkedAt,
		Error:               m.errMsg,
		ErrorCode:           m.errCode,
		Config:              m.cfg,
		SelfUpdateSupported: m.installTarget.Supported,
		SelfUpdateReason:    m.installTarget.Reason,
		InstallKind:         m.installTarget.Kind,
		TargetVersion:       m.targetVer,
		Progress:            m.progress,
		Drain:               drainCopy,
	}
}

func (m *Manager) emit(st Status) {
	if m.onChange != nil {
		m.onChange(st)
	}
}

func (m *Manager) signalWake() {
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

// Status returns a snapshot of the current update state.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

// UpdateConfig merges patch into Config, persists it, and wakes the background loop if needed.
func (m *Manager) UpdateConfig(patch ConfigPatch) (Status, error) {
	m.mu.Lock()
	if m.readOnly {
		m.mu.Unlock()
		return Status{}, &CheckError{Code: ErrCodeUnsupported, Message: "update manager is in read-only mode"}
	}
	next := m.cfg
	if patch.AutoCheck != nil {
		next.AutoCheck = *patch.AutoCheck
	}
	if patch.AutoApply != nil {
		next.AutoApply = *patch.AutoApply
	}
	if patch.AutoFollowPeers != nil {
		next.AutoFollowPeers = *patch.AutoFollowPeers
	}
	if patch.Interval != nil {
		next.Interval = *patch.Interval
	}
	if patch.Channel != nil {
		next.Channel = *patch.Channel
	}
	if patch.Proxy != nil {
		next.Proxy = *patch.Proxy
	}
	validated, err := ValidateConfig(next)
	if err != nil {
		m.mu.Unlock()
		return Status{}, err
	}
	channelChanged := validated.Channel != m.cfg.Channel
	scheduleChanged := validated.AutoCheck != m.cfg.AutoCheck || validated.Interval != m.cfg.Interval || channelChanged
	m.cfg = validated
	if channelChanged {
		m.etag = ""
		m.etagCh = ""
		m.latest = nil
		m.latestCh = ""
		m.checkedAt = ""
		m.errMsg = ""
		m.errCode = ""
		if !IsApplyingState(m.state) {
			m.state = StateIdle
		}
	}
	if err := m.saveLocked(); err != nil {
		m.mu.Unlock()
		return Status{}, err
	}
	snap := m.snapshotLocked()
	m.mu.Unlock()
	if scheduleChanged {
		m.signalWake()
	}
	m.emit(snap)
	return snap, nil
}

// CheckNow performs an immediate update check and returns the updated Status.
func (m *Manager) CheckNow(ctx context.Context, overrideChannel, overrideProxy string) Status {
	m.mu.Lock()
	if IsApplyingState(m.state) {
		snap := m.snapshotLocked()
		m.mu.Unlock()
		return snap
	}
	ch := m.cfg.Channel
	if s := strings.ToLower(strings.TrimSpace(overrideChannel)); s != "" {
		ch = s
	}
	proxy := m.cfg.Proxy
	if s := strings.TrimSpace(overrideProxy); s != "" {
		proxy = s
	}
	isOverride := ch != m.cfg.Channel
	cachedETag := ""
	var cachedLatest *ReleaseInfo
	if !isOverride && m.etagCh == ch && m.latestCh == ch && m.latest != nil {
		cachedETag = m.etag
		cp := *m.latest
		cachedLatest = &cp
	}
	m.state = StateChecking
	m.errMsg = ""
	m.errCode = ""
	checkingSnap := m.snapshotLocked()
	m.mu.Unlock()
	m.emit(checkingSnap)

	info, etag, err := m.checker.Check(ctx, ch, proxy, cachedETag, cachedLatest)
	nowStr := time.Now().UTC().Format(time.RFC3339)

	m.mu.Lock()
	if IsApplyingState(m.state) {
		snap := m.snapshotLocked()
		m.mu.Unlock()
		return snap
	}
	m.checkedAt = nowStr
	if err != nil {
		m.state = StateError
		m.errMsg = err.Error()
		m.errCode = ErrorCodeOf(err)
		_ = m.saveLocked()
		snap := m.snapshotLocked()
		m.mu.Unlock()
		m.emit(snap)
		return snap
	}
	m.etag = etag
	m.etagCh = ch
	m.latest = info
	m.latestCh = ch
	m.errMsg = ""
	m.errCode = ""
	if info != nil {
		eligible, reason := IsEligibleForUpdate(info, m.currentVersion, m.currentBuild, m.deviceID)
		if eligible {
			m.state = StateAvailable
		} else {
			m.state = StateUpToDate
			if reason == "yanked" {
				m.errCode = ErrCodeYanked
				m.errMsg = "latest release was yanked"
			} else if reason == "build_downgrade" {
				m.errCode = ErrCodeDowngrade
				m.errMsg = "candidate build is lower than current build"
			}
		}
	} else {
		m.state = StateUpToDate
	}
	_ = m.saveLocked()
	snap := m.snapshotLocked()
	m.mu.Unlock()
	m.emit(snap)
	return snap
}

// StartApply begins downloading, verifying, draining active remote sessions, and swapping.
func (m *Manager) StartApply(ctx context.Context, opts ApplyOptions) (Status, error) {
	m.mu.Lock()
	if m.readOnly {
		m.mu.Unlock()
		return Status{}, &CheckError{Code: ErrCodeUnsupported, Message: "update manager is in read-only mode"}
	}
	if IsApplyingState(m.state) {
		snap := m.snapshotLocked()
		m.mu.Unlock()
		return snap, &CheckError{Code: ErrCodeBusy, Message: "an update is already in progress"}
	}
	if !m.installTarget.Supported {
		reason := cmp.Or(m.installTarget.Reason, "self-update is not supported for this install target")
		m.mu.Unlock()
		return Status{}, &CheckError{Code: ErrCodeUnsupported, Message: reason}
	}
	latest := m.latest
	if latest == nil {
		m.mu.Unlock()
		return Status{}, &CheckError{Code: ErrCodeNoAsset, Message: "no release metadata available; run check first"}
	}
	if latest.Yanked && !opts.Force {
		m.mu.Unlock()
		return Status{}, &CheckError{Code: ErrCodeYanked, Message: "release is yanked and cannot be installed"}
	}
	eligible, reason := IsEligibleForUpdate(latest, m.currentVersion, m.currentBuild, m.deviceID)
	if !eligible && !opts.Force {
		if reason == "build_downgrade" {
			m.mu.Unlock()
			return Status{}, &CheckError{Code: ErrCodeDowngrade, Message: "refusing to downgrade to lower build number"}
		}
		m.mu.Unlock()
		return m.snapshotLocked(), nil
	}
	asset, ok := latest.AssetForPlatform(runtime.GOOS, runtime.GOARCH)
	if !ok {
		m.mu.Unlock()
		return Status{}, &CheckError{
			Code:    ErrCodeNoAsset,
			Message: fmt.Sprintf("no downloadable asset found for %s-%s", runtime.GOOS, runtime.GOARCH),
		}
	}

	proxy := m.cfg.Proxy
	if s := strings.TrimSpace(opts.Proxy); s != "" {
		proxy = s
	}
	targetPath := m.installTarget.Path
	targetCopy := *latest
	drainTimeout := 60 * time.Second
	if opts.DrainTimeoutSec > 0 {
		drainTimeout = time.Duration(opts.DrainTimeoutSec) * time.Second
	}

	runCtx, cancel := context.WithCancel(context.Background())
	m.applyID++
	myID := m.applyID
	m.applyCancel = cancel
	doneCh := make(chan struct{})
	m.applyDone = doneCh
	m.targetVer = targetCopy.Version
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
		m.runApply(runCtx, myID, targetCopy, asset, proxy, targetPath, drainTimeout)
	}()
	return snap, nil
}

func (m *Manager) runApply(
	ctx context.Context,
	myID uint64,
	rel ReleaseInfo,
	asset ReleaseAsset,
	proxy string,
	targetPath string,
	drainTimeout time.Duration,
) {
	fail := func(err error) {
		m.mu.Lock()
		if m.applyID != myID {
			m.mu.Unlock()
			return
		}
		if errors.Is(err, context.Canceled) {
			if m.latest != nil {
				m.state = StateAvailable
			} else {
				m.state = StateIdle
			}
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

	client, cleanup, err := m.checker.httpClient(proxy)
	if err != nil {
		fail(err)
		return
	}
	defer cleanup()

	stageDir := filepath.Dir(targetPath)
	stageFile, err := os.CreateTemp(stageDir, ".pebble-update-stage-*")
	if err != nil {
		fail(&CheckError{Code: ErrCodeNotWritable, Message: fmt.Sprintf("create stage file: %v", err), Err: err})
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

	err = DownloadAssetWithFallback(ctx, client, asset, stagePath, func(pct int) {
		m.mu.Lock()
		if m.applyID == myID {
			m.progress = pct
			snap := m.snapshotLocked()
			m.mu.Unlock()
			m.emit(snap)
			return
		}
		m.mu.Unlock()
	})
	if err != nil {
		fail(err)
		return
	}

	m.mu.Lock()
	targetKind := m.installTarget.Kind
	m.mu.Unlock()
	format := ArtifactFormatRaw
	if strings.HasSuffix(strings.ToLower(asset.URL), ".zip") {
		format = ArtifactFormatZip
	}
	if m.finishApplyFromStage(ctx, myID, rel, stagePath, targetPath, targetKind, format, drainTimeout) {
		removeStage = false
	}
}

// finishApplyFromStage runs staging, session draining, binary/bundle swap, and restart notification.
// It returns true when ownership of stagePath has been handed off to an asynchronous swap helper
// (e.g. Windows deferred swap) so the caller must not delete stagePath on return.
func (m *Manager) finishApplyFromStage(
	ctx context.Context,
	myID uint64,
	rel ReleaseInfo,
	stagePath string,
	targetPath string,
	targetKind string,
	format string,
	drainTimeout time.Duration,
) (keepStage bool) {
	fail := func(err error) {
		m.mu.Lock()
		if m.applyID != myID {
			m.mu.Unlock()
			return
		}
		if errors.Is(err, context.Canceled) {
			if m.latest != nil {
				m.state = StateAvailable
			} else {
				m.state = StateIdle
			}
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

	// Transition to staging.
	m.mu.Lock()
	if m.applyID != myID {
		m.mu.Unlock()
		return
	}
	m.state = StateStaging
	m.progress = 100
	snap := m.snapshotLocked()
	m.mu.Unlock()
	m.emit(snap)

	// Drain active remote desktop viewer/controller sessions before swapping/restarting.
	if m.drainHooks != nil {
		var ds DrainStatus
		if m.drainHooks.BeginDrain != nil {
			ds = m.drainHooks.BeginDrain("update_" + rel.Version)
		} else if m.drainHooks.Snapshot != nil {
			ds = m.drainHooks.Snapshot()
		}
		if ds.ActiveViewers > 0 || ds.ActiveControllers > 0 || ds.ActiveTurns > 0 {
			ds.Deferred = true
			ds.Reason = "waiting for active remote desktop sessions to finish"
			m.mu.Lock()
			if m.applyID == myID {
				m.state = StateReadyToInstall
				m.drain = &ds
				s := m.snapshotLocked()
				m.mu.Unlock()
				m.emit(s)
			} else {
				m.mu.Unlock()
			}
			if m.drainHooks.WaitDrained != nil {
				waitCtx, waitCancel := context.WithTimeout(ctx, drainTimeout)
				waitErr := m.drainHooks.WaitDrained(waitCtx, func(cur DrainStatus) {
					m.mu.Lock()
					if m.applyID == myID {
						cur.Deferred = cur.ActiveViewers > 0 || cur.ActiveControllers > 0 || cur.ActiveTurns > 0
						m.drain = &cur
						s := m.snapshotLocked()
						m.mu.Unlock()
						m.emit(s)
						return
					}
					m.mu.Unlock()
				})
				waitCancel()
				if waitErr != nil {
					if m.drainHooks.EndDrain != nil {
						m.drainHooks.EndDrain()
					}
					if errors.Is(ctx.Err(), context.Canceled) {
						fail(ctx.Err())
						return
					}
					fail(&CheckError{Code: ErrCodeDraining, Message: "update deferred: active remote desktop session did not end before timeout"})
					return
				}
			}
		}
		if m.drainHooks.EndDrain != nil {
			defer m.drainHooks.EndDrain()
		}
	}

	if ctx.Err() != nil {
		fail(ctx.Err())
		return
	}

	// Transition to applying and perform atomic swap.
	m.mu.Lock()
	if m.applyID != myID {
		m.mu.Unlock()
		return
	}
	m.state = StateApplying
	m.drain = nil
	snap = m.snapshotLocked()
	m.mu.Unlock()
	m.emit(snap)

	var (
		backupPath string
		err        error
	)
	if targetKind == InstallKindAppBundle && runtime.GOOS == "darwin" {
		if format != ArtifactFormatZip {
			fail(&CheckError{Code: ErrCodeBundleIncompatible, Message: "expected zip archive for macOS app bundle update"})
			return
		}
		extractDir, mkErr := os.MkdirTemp(filepath.Dir(targetPath), ".pebble-app-stage-*")
		if mkErr != nil {
			fail(&CheckError{Code: ErrCodeNotWritable, Message: fmt.Sprintf("create app stage dir: %v", mkErr), Err: mkErr})
			return
		}
		stagedApp, exErr := ExtractAppBundleFromZip(stagePath, extractDir)
		if exErr != nil {
			_ = os.RemoveAll(extractDir)
			fail(exErr)
			return
		}
		backupPath, err = ScheduleAppBundleSwap(targetPath, stagedApp, os.Getpid())
		if err != nil {
			_ = os.RemoveAll(extractDir)
			fail(err)
			return
		}
	} else if runtime.GOOS == "windows" {
		backupPath, err = scheduleWindowsBinarySwapFn(targetPath, stagePath, os.Getpid())
		if err != nil {
			fail(err)
			return false
		}
		keepStage = true
	} else {
		backupPath, err = AtomicSwapBinary(targetPath, stagePath)
		if err != nil {
			fail(err)
			return
		}
	}

	m.mu.Lock()
	if m.applyID == myID {
		m.state = StatePendingRestart
		m.applyCancel = nil
		m.applyDone = nil
		m.drain = nil
		m.errMsg = ""
		m.errCode = ""
		snap = m.snapshotLocked()
		m.mu.Unlock()
		m.emit(snap)
	} else {
		m.mu.Unlock()
	}

	if m.onRestart != nil {
		m.onRestart(RestartRequest{
			TargetPath: targetPath,
			BackupPath: backupPath,
			Version:    rel.Version,
			Build:      rel.Build,
		})
	}
	return keepStage
}

// scheduleWindowsBinarySwapFn is overridden in unit tests on Windows so tests can verify
// swap semantics without spawning a detached cmd.exe waiting on the test runner PID.
var scheduleWindowsBinarySwapFn = ScheduleWindowsBinarySwap

// CancelApply cancels any in-flight download or drain waiting phase.
func (m *Manager) CancelApply() (Status, error) {
	m.mu.Lock()
	if !IsApplyingState(m.state) || m.applyCancel == nil {
		snap := m.snapshotLocked()
		m.mu.Unlock()
		return snap, nil
	}
	if m.state == StateApplying {
		snap := m.snapshotLocked()
		m.mu.Unlock()
		return snap, &CheckError{Code: ErrCodeBusy, Message: "cannot cancel while binary swap is in progress"}
	}
	cancel := m.applyCancel
	done := m.applyDone
	m.mu.Unlock()

	cancel()
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	return m.Status(), nil
}

// Start runs the background auto-check loop until ctx is cancelled.
func (m *Manager) Start(ctx context.Context) {
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		initTimer := time.NewTimer(m.initialDelay)
		select {
		case <-ctx.Done():
			initTimer.Stop()
			return
		case <-m.wakeCh:
			initTimer.Stop()
		case <-initTimer.C:
		}
		for {
			if ctx.Err() != nil {
				return
			}
			m.mu.Lock()
			cfg := m.cfg
			m.mu.Unlock()

			if cfg.AutoCheck {
				st := m.CheckNow(ctx, "", "")
				if cfg.AutoApply && st.HasUpdate && st.SelfUpdateSupported && !IsApplyingState(st.State) {
					_, _ = m.StartApply(ctx, ApplyOptions{})
				}
			}

			wait, ok := IntervalDuration(cfg.Interval)
			if !ok {
				wait = 6 * time.Hour
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-m.wakeCh:
				timer.Stop()
			case <-timer.C:
			}
		}
	}()
}

// Close cancels any background work and waits for goroutines to finish.
func (m *Manager) Close() {
	m.mu.Lock()
	cancel := m.applyCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
}
