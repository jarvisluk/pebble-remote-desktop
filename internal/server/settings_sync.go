package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	settingsSyncMetaFilename    = "settings-sync-meta.json"
	meshSettingsSchemaVersion   = 1
	settingsFixedWidthUTCFormat = "2006-01-02T15:04:05.000000000Z"
	settingsSyncPeerTimeout     = 3 * time.Second
	settingsSyncMaxConcurrency  = 4
)

type settingsSyncMetrics struct {
	peerPushSuccess         atomic.Int64
	peerPushFailure         atomic.Int64
	peerPushTimeout         atomic.Int64
	peerPushNon2xx          atomic.Int64
	peerPushCount           atomic.Int64
	peerPushTotalDurationNs atomic.Int64
	pebblePushSuccess       atomic.Int64
	pebblePushFailure       atomic.Int64
	pebblePushTimeout       atomic.Int64
	mergeApplied            atomic.Int64
	mergeSkipped            atomic.Int64
	mergeErrors             atomic.Int64
}

// SettingsSyncMetricsSnapshot is a read-only point-in-time snapshot of settings
// synchronization counters and latency aggregates.
type SettingsSyncMetricsSnapshot struct {
	PeerPushSuccess         int64 `json:"peerPushSuccess"`
	PeerPushFailure         int64 `json:"peerPushFailure"`
	PeerPushTimeout         int64 `json:"peerPushTimeout"`
	PeerPushNon2xx          int64 `json:"peerPushNon2xx"`
	PeerPushCount           int64 `json:"peerPushCount"`
	PeerPushTotalDurationNs int64 `json:"peerPushTotalDurationNs"`
	PebblePushSuccess       int64 `json:"pebblePushSuccess"`
	PebblePushFailure       int64 `json:"pebblePushFailure"`
	PebblePushTimeout       int64 `json:"pebblePushTimeout"`
	MergeApplied            int64 `json:"mergeApplied"`
	MergeSkipped            int64 `json:"mergeSkipped"`
	MergeErrors             int64 `json:"mergeErrors"`
}

// SettingsSyncMetrics returns a read-only snapshot of settings sync counters.
func (s *Server) SettingsSyncMetrics() SettingsSyncMetricsSnapshot {
	if s == nil {
		return SettingsSyncMetricsSnapshot{}
	}
	m := &s.settingsSyncMetrics
	return SettingsSyncMetricsSnapshot{
		PeerPushSuccess:         m.peerPushSuccess.Load(),
		PeerPushFailure:         m.peerPushFailure.Load(),
		PeerPushTimeout:         m.peerPushTimeout.Load(),
		PeerPushNon2xx:          m.peerPushNon2xx.Load(),
		PeerPushCount:           m.peerPushCount.Load(),
		PeerPushTotalDurationNs: m.peerPushTotalDurationNs.Load(),
		PebblePushSuccess:       m.pebblePushSuccess.Load(),
		PebblePushFailure:       m.pebblePushFailure.Load(),
		PebblePushTimeout:       m.pebblePushTimeout.Load(),
		MergeApplied:            m.mergeApplied.Load(),
		MergeSkipped:            m.mergeSkipped.Load(),
		MergeErrors:             m.mergeErrors.Load(),
	}
}

func (s *Server) peerSyncTimeout() time.Duration {
	if s != nil && s.settingsSyncTimeout > 0 {
		return s.settingsSyncTimeout
	}
	return settingsSyncPeerTimeout
}

func isSyncTimeoutErr(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// SharedRemoteDesktopSettings holds the non-secret remote-desktop preferences
// that sync across paired pebble-remote-desktop peers over the Mesh.
//
// Device-local settings (window geometry, monitor selection, listen port,
// local session tokens, host PINs, OS keyring files, and ephemeral UI state)
// are intentionally excluded and never serialized on the wire.
type SharedRemoteDesktopSettings struct {
	DefaultPreset    string `json:"defaultPreset"`
	DefaultFPS       int    `json:"defaultFps"`
	AudioEnabled     bool   `json:"audioEnabled"`
	CurtainEnabled   bool   `json:"curtainEnabled"`
	AllowPeerView    bool   `json:"allowPeerView"`
	AllowPeerControl bool   `json:"allowPeerControl"`
}

// VaultSecuritySyncPayload mirrors pebble-kit/vault.SecuritySettings and
// bot-hub/internal/config.PortableVaultSecurity for bidirectional cross-app sync.
type VaultSecuritySyncPayload struct {
	VaultAutoLockSeconds     int    `json:"vaultAutoLockSeconds"`
	VaultLockOnSleep         *bool  `json:"vaultLockOnSleep,omitempty"`
	ClipboardClearSeconds    int    `json:"clipboardClearSeconds"`
	RequireBiometricAutofill *bool  `json:"requireBiometricAutofill,omitempty"`
	UpdatedAt                string `json:"updatedAt,omitempty"`
	UpdatedBy                string `json:"updatedBy,omitempty"`
}

// MeshSettingsEnvelope is the versioned LWW envelope exchanged over
// GET/POST /api/sync/settings between pebble-remote-desktop peers.
type MeshSettingsEnvelope struct {
	Version       int                         `json:"version"`
	UpdatedAt     string                      `json:"updatedAt,omitempty"`
	UpdatedBy     string                      `json:"updatedBy,omitempty"`
	Settings      SharedRemoteDesktopSettings `json:"settings"`
	VaultSecurity VaultSecuritySyncPayload    `json:"vaultSecurity"`
}

type settingsSyncMeta struct {
	UpdatedAt string `json:"updatedAt,omitempty"`
	UpdatedBy string `json:"updatedBy,omitempty"`
}

func (st *settingsStore) syncMetaPath() string {
	if st.dataDir == "" {
		return ""
	}
	return filepath.Join(st.dataDir, settingsSyncMetaFilename)
}

func (st *settingsStore) loadSyncMetaLocked() {
	path := st.syncMetaPath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var m settingsSyncMeta
	if err := json.Unmarshal(raw, &m); err != nil {
		return
	}
	st.updatedAt = strings.TrimSpace(m.UpdatedAt)
	st.updatedBy = strings.TrimSpace(m.UpdatedBy)
}

func (st *settingsStore) persistSyncMetaLocked(updatedAt, updatedBy string) error {
	path := st.syncMetaPath()
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(settingsSyncMeta{UpdatedAt: updatedAt, UpdatedBy: updatedBy}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, "settings-sync-meta-*.tmp", append(data, '\n'), true)
}

func buildEnvelopeLocked(s HostSettings, updatedAt, updatedBy string) MeshSettingsEnvelope {
	lockOnSleep := s.VaultLockOnSleep
	requireBio := s.RequireBiometricAutofill
	return MeshSettingsEnvelope{
		Version:   meshSettingsSchemaVersion,
		UpdatedAt: updatedAt,
		UpdatedBy: updatedBy,
		Settings: SharedRemoteDesktopSettings{
			DefaultPreset:    s.DefaultPreset,
			DefaultFPS:       s.DefaultFPS,
			AudioEnabled:     s.AudioEnabled,
			CurtainEnabled:   s.CurtainEnabled,
			AllowPeerView:    s.AllowPeerView,
			AllowPeerControl: s.AllowPeerControl,
		},
		VaultSecurity: VaultSecuritySyncPayload{
			VaultAutoLockSeconds:     s.VaultAutoLockSeconds,
			VaultLockOnSleep:         &lockOnSleep,
			ClipboardClearSeconds:    s.ClipboardClearSeconds,
			RequireBiometricAutofill: &requireBio,
			UpdatedAt:                updatedAt,
			UpdatedBy:                updatedBy,
		},
	}
}

func (st *settingsStore) SyncEnvelope() MeshSettingsEnvelope {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.updatedAt == "" {
		st.loadSyncMetaLocked()
	}
	return buildEnvelopeLocked(st.settings, st.updatedAt, st.updatedBy)
}

func (st *settingsStore) StampSyncMeta(nodeID string) MeshSettingsEnvelope {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now().UTC()
	if prev, ok := parseSyncTimestamp(st.updatedAt); ok && !now.After(prev) {
		now = prev.Add(time.Nanosecond)
	}
	st.updatedAt = now.Format(settingsFixedWidthUTCFormat)
	st.updatedBy = strings.TrimSpace(nodeID)
	_ = st.persistSyncMetaLocked(st.updatedAt, st.updatedBy)
	return buildEnvelopeLocked(st.settings, st.updatedAt, st.updatedBy)
}

func parseSyncTimestamp(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

func appendCanonicalJSONString(b []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' || c >= 0x80 {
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

// envelopeDigestHex computes the deterministic SHA-256 prefix digest over the
// canonical JSON encoding of the LWW-comparable settings fields without
// anonymous struct or reflection json.Marshal allocations on the ASCII fast path.
func envelopeDigestHex(env MeshSettingsEnvelope) string {
	var stackBuf [512]byte
	b := append(stackBuf[:0], `{"settings":{"defaultPreset":`...)
	b = appendCanonicalJSONString(b, env.Settings.DefaultPreset)
	b = append(b, `,"defaultFps":`...)
	b = strconv.AppendInt(b, int64(env.Settings.DefaultFPS), 10)
	if env.Settings.AudioEnabled {
		b = append(b, `,"audioEnabled":true`...)
	} else {
		b = append(b, `,"audioEnabled":false`...)
	}
	if env.Settings.CurtainEnabled {
		b = append(b, `,"curtainEnabled":true`...)
	} else {
		b = append(b, `,"curtainEnabled":false`...)
	}
	if env.Settings.AllowPeerView {
		b = append(b, `,"allowPeerView":true`...)
	} else {
		b = append(b, `,"allowPeerView":false`...)
	}
	if env.Settings.AllowPeerControl {
		b = append(b, `,"allowPeerControl":true`...)
	} else {
		b = append(b, `,"allowPeerControl":false`...)
	}
	b = append(b, `},"vaultSecurity":{"vaultAutoLockSeconds":`...)
	b = strconv.AppendInt(b, int64(env.VaultSecurity.VaultAutoLockSeconds), 10)
	if env.VaultSecurity.VaultLockOnSleep != nil {
		if *env.VaultSecurity.VaultLockOnSleep {
			b = append(b, `,"vaultLockOnSleep":true`...)
		} else {
			b = append(b, `,"vaultLockOnSleep":false`...)
		}
	}
	b = append(b, `,"clipboardClearSeconds":`...)
	b = strconv.AppendInt(b, int64(env.VaultSecurity.ClipboardClearSeconds), 10)
	if env.VaultSecurity.RequireBiometricAutofill != nil {
		if *env.VaultSecurity.RequireBiometricAutofill {
			b = append(b, `,"requireBiometricAutofill":true`...)
		} else {
			b = append(b, `,"requireBiometricAutofill":false`...)
		}
	}
	b = append(b, `}}`...)
	sum := sha256.Sum256(b)
	var hexBuf [16]byte
	hex.Encode(hexBuf[:], sum[:8])
	return string(hexBuf[:])
}

func isRemoteSettingsEnvelopeNewer(remote, local MeshSettingsEnvelope) bool {
	rt, rOK := parseSyncTimestamp(remote.UpdatedAt)
	lt, lOK := parseSyncTimestamp(local.UpdatedAt)
	if rOK && !lOK {
		return true
	}
	if !rOK && lOK {
		return false
	}
	if rOK && lOK && !rt.Equal(lt) {
		return rt.After(lt)
	}
	rBy, lBy := strings.TrimSpace(remote.UpdatedBy), strings.TrimSpace(local.UpdatedBy)
	if rBy != lBy {
		return rBy > lBy
	}
	return envelopeDigestHex(remote) > envelopeDigestHex(local)
}

func mergeEnvelopeIntoHostSettings(cur HostSettings, env MeshSettingsEnvelope) (HostSettings, error) {
	next := cur
	next.DefaultPreset = strings.ToLower(strings.TrimSpace(env.Settings.DefaultPreset))
	next.DefaultFPS = env.Settings.DefaultFPS
	next.AudioEnabled = env.Settings.AudioEnabled
	next.CurtainEnabled = env.Settings.CurtainEnabled
	next.AllowPeerView = env.Settings.AllowPeerView
	next.AllowPeerControl = env.Settings.AllowPeerControl
	next.VaultAutoLockSeconds = env.VaultSecurity.VaultAutoLockSeconds
	if env.VaultSecurity.VaultLockOnSleep != nil {
		next.VaultLockOnSleep = *env.VaultSecurity.VaultLockOnSleep
	}
	next.ClipboardClearSeconds = env.VaultSecurity.ClipboardClearSeconds
	if env.VaultSecurity.RequireBiometricAutofill != nil {
		next.RequireBiometricAutofill = *env.VaultSecurity.RequireBiometricAutofill
	}
	if err := validateHostSettings(next); err != nil {
		return cur, err
	}
	return next, nil
}

// MergeSyncEnvelope validates and merges an incoming MeshSettingsEnvelope using
// deterministic last-writer-wins (LWW) ordering. It returns the winning envelope
// and applied=true only when the incoming envelope supersedes local state.
func (st *settingsStore) MergeSyncEnvelope(remote MeshSettingsEnvelope) (MeshSettingsEnvelope, bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.updatedAt == "" {
		st.loadSyncMetaLocked()
	}
	if remote.Version != 0 && remote.Version != meshSettingsSchemaVersion {
		return buildEnvelopeLocked(st.settings, st.updatedAt, st.updatedBy), false, fmt.Errorf("unsupported settings sync version %d", remote.Version)
	}
	next, err := mergeEnvelopeIntoHostSettings(st.settings, remote)
	if err != nil {
		return buildEnvelopeLocked(st.settings, st.updatedAt, st.updatedBy), false, err
	}
	localEnv := buildEnvelopeLocked(st.settings, st.updatedAt, st.updatedBy)
	if !isRemoteSettingsEnvelopeNewer(remote, localEnv) {
		return localEnv, false, nil
	}
	nextAt := strings.TrimSpace(remote.UpdatedAt)
	if rt, ok := parseSyncTimestamp(nextAt); ok {
		nextAt = rt.Format(settingsFixedWidthUTCFormat)
	}
	nextBy := strings.TrimSpace(remote.UpdatedBy)
	if next == st.settings && nextAt == st.updatedAt && nextBy == st.updatedBy {
		return localEnv, false, nil
	}
	if err := st.persistLocked(next); err != nil {
		return localEnv, false, err
	}
	if err := st.persistSyncMetaLocked(nextAt, nextBy); err != nil {
		return localEnv, false, err
	}
	st.settings = next
	st.updatedAt = nextAt
	st.updatedBy = nextBy
	st.storeCachedLocked()
	return buildEnvelopeLocked(st.settings, st.updatedAt, st.updatedBy), true, nil
}

type syncSettingsPostReply struct {
	OK       bool                 `json:"ok"`
	Applied  bool                 `json:"applied"`
	Envelope MeshSettingsEnvelope `json:"envelope"`
}

func (s *Server) handleSyncSettingsGet(w http.ResponseWriter, _ *http.Request) {
	env := s.settings.SyncEnvelope()
	writeJSON(w, http.StatusOK, env)
}

func (s *Server) handleSyncSettingsPost(w http.ResponseWriter, r *http.Request) {
	var incoming MeshSettingsEnvelope
	if err := decodeJSON(r, &incoming, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	env, applied, err := s.settings.MergeSyncEnvelope(incoming)
	if err != nil {
		s.settingsSyncMetrics.mergeErrors.Add(1)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if applied {
		s.settingsSyncMetrics.mergeApplied.Add(1)
		s.bootstrapCache.Store(nil)
		rawJSON := s.settings.JSON()
		eventJSON := rawJSON
		if len(eventJSON) > 0 && eventJSON[len(eventJSON)-1] == '\n' {
			eventJSON = eventJSON[:len(eventJSON)-1]
		}
		s.broadcastRawEvent("settings_changed", eventJSON)
	} else {
		s.settingsSyncMetrics.mergeSkipped.Add(1)
	}
	writeJSON(w, http.StatusOK, syncSettingsPostReply{
		OK:       true,
		Applied:  applied,
		Envelope: env,
	})
}

var sharedSettingsSyncClient = &http.Client{
	Timeout: 3 * time.Second,
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	},
}

// drainAndCloseBody drains up to maxBytes using a stack scratch buffer so
// HTTP/1.1 keep-alive connections remain reusable without allocating.
func drainAndCloseBody(body io.ReadCloser, maxBytes int64) {
	if body == nil || body == http.NoBody {
		return
	}
	var scratch [512]byte
	for remaining := maxBytes; remaining > 0; {
		chunk := scratch[:]
		if int64(len(chunk)) > remaining {
			chunk = chunk[:remaining]
		}
		n, err := body.Read(chunk)
		remaining -= int64(n)
		if err != nil {
			break
		}
	}
	_ = body.Close()
}

var settingsSyncPayloadPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 512))
	},
}

// appendMeshSettingsEnvelopeJSON encodes MeshSettingsEnvelope in the exact
// wire shape of json.Marshal without reflection allocations on the ASCII path.
func appendMeshSettingsEnvelopeJSON(b []byte, env MeshSettingsEnvelope) []byte {
	b = append(b, `{"version":`...)
	b = strconv.AppendInt(b, int64(env.Version), 10)
	if env.UpdatedAt != "" {
		b = append(b, `,"updatedAt":`...)
		b = appendCanonicalJSONString(b, env.UpdatedAt)
	}
	if env.UpdatedBy != "" {
		b = append(b, `,"updatedBy":`...)
		b = appendCanonicalJSONString(b, env.UpdatedBy)
	}
	b = append(b, `,"settings":{"defaultPreset":`...)
	b = appendCanonicalJSONString(b, env.Settings.DefaultPreset)
	b = append(b, `,"defaultFps":`...)
	b = strconv.AppendInt(b, int64(env.Settings.DefaultFPS), 10)
	if env.Settings.AudioEnabled {
		b = append(b, `,"audioEnabled":true`...)
	} else {
		b = append(b, `,"audioEnabled":false`...)
	}
	if env.Settings.CurtainEnabled {
		b = append(b, `,"curtainEnabled":true`...)
	} else {
		b = append(b, `,"curtainEnabled":false`...)
	}
	if env.Settings.AllowPeerView {
		b = append(b, `,"allowPeerView":true`...)
	} else {
		b = append(b, `,"allowPeerView":false`...)
	}
	if env.Settings.AllowPeerControl {
		b = append(b, `,"allowPeerControl":true`...)
	} else {
		b = append(b, `,"allowPeerControl":false`...)
	}
	b = append(b, `},"vaultSecurity":{"vaultAutoLockSeconds":`...)
	b = strconv.AppendInt(b, int64(env.VaultSecurity.VaultAutoLockSeconds), 10)
	if env.VaultSecurity.VaultLockOnSleep != nil {
		if *env.VaultSecurity.VaultLockOnSleep {
			b = append(b, `,"vaultLockOnSleep":true`...)
		} else {
			b = append(b, `,"vaultLockOnSleep":false`...)
		}
	}
	b = append(b, `,"clipboardClearSeconds":`...)
	b = strconv.AppendInt(b, int64(env.VaultSecurity.ClipboardClearSeconds), 10)
	if env.VaultSecurity.RequireBiometricAutofill != nil {
		if *env.VaultSecurity.RequireBiometricAutofill {
			b = append(b, `,"requireBiometricAutofill":true`...)
		} else {
			b = append(b, `,"requireBiometricAutofill":false`...)
		}
	}
	if env.VaultSecurity.UpdatedAt != "" {
		b = append(b, `,"updatedAt":`...)
		b = appendCanonicalJSONString(b, env.VaultSecurity.UpdatedAt)
	}
	if env.VaultSecurity.UpdatedBy != "" {
		b = append(b, `,"updatedBy":`...)
		b = appendCanonicalJSONString(b, env.VaultSecurity.UpdatedBy)
	}
	return append(b, `}}`...)
}

func (s *Server) pushSettingsEnvelopeAsync(env MeshSettingsEnvelope) {
	if s == nil {
		return
	}
	s.meshPairing.mu.RLock()
	peers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.RUnlock()

	var targets []string
	if len(peers) > 0 {
		targets = make([]string, 0, len(peers))
		for _, p := range peers {
			if p.IsSelf {
				continue
			}
			base := strings.TrimRight(strings.TrimSpace(p.HostURL), "/")
			if base == "" {
				continue
			}
			targets = append(targets, base)
		}
	}
	hasPeers := len(targets) > 0
	hasPebble := s.pebbleClient != nil
	if !hasPeers && !hasPebble {
		return
	}
	if !s.trackBG() {
		return
	}
	go func() {
		defer s.bgWG.Done()
		parentCtx := s.closeCtx
		if parentCtx == nil {
			parentCtx = context.Background()
		}
		if parentCtx.Err() != nil {
			return
		}

		var buf *bytes.Buffer
		var payload []byte
		if hasPeers {
			buf = settingsSyncPayloadPool.Get().(*bytes.Buffer)
			buf.Reset()
			encoded := appendMeshSettingsEnvelopeJSON(buf.AvailableBuffer(), env)
			_, _ = buf.Write(encoded)
			payload = buf.Bytes()
		}

		peerTimeout := s.peerSyncTimeout()
		postPeer := func(base string) {
			if parentCtx.Err() != nil {
				return
			}
			start := time.Now()
			ctx, cancel := context.WithTimeout(parentCtx, peerTimeout)
			defer cancel()
			req, rErr := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/sync/settings", bytes.NewReader(payload))
			if rErr != nil {
				dur := time.Since(start)
				s.settingsSyncMetrics.peerPushCount.Add(1)
				s.settingsSyncMetrics.peerPushTotalDurationNs.Add(dur.Nanoseconds())
				s.settingsSyncMetrics.peerPushFailure.Add(1)
				s.logDiag("warn", "settings_sync", fmt.Sprintf("settings_sync peer request build failed peer=%s: %v", base, rErr), map[string]string{
					"peer":  base,
					"durMs": strconv.FormatInt(dur.Milliseconds(), 10),
					"err":   rErr.Error(),
				})
				return
			}
			req.Header.Set("Content-Type", "application/json")
			resp, dErr := sharedSettingsSyncClient.Do(req)
			dur := time.Since(start)
			s.settingsSyncMetrics.peerPushCount.Add(1)
			s.settingsSyncMetrics.peerPushTotalDurationNs.Add(dur.Nanoseconds())
			if dErr != nil {
				s.settingsSyncMetrics.peerPushFailure.Add(1)
				if isSyncTimeoutErr(ctx, dErr) {
					s.settingsSyncMetrics.peerPushTimeout.Add(1)
				}
				s.logDiag("warn", "settings_sync", fmt.Sprintf("settings_sync peer push failed peer=%s durMs=%d: %v", base, dur.Milliseconds(), dErr), map[string]string{
					"peer":  base,
					"durMs": strconv.FormatInt(dur.Milliseconds(), 10),
					"err":   dErr.Error(),
				})
				return
			}
			drainAndCloseBody(resp.Body, 4096)
			if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
				s.settingsSyncMetrics.peerPushFailure.Add(1)
				s.settingsSyncMetrics.peerPushNon2xx.Add(1)
				statusStr := strconv.Itoa(resp.StatusCode)
				s.logDiag("warn", "settings_sync", fmt.Sprintf("settings_sync peer returned non-2xx peer=%s status=%s durMs=%d", base, statusStr, dur.Milliseconds()), map[string]string{
					"peer":   base,
					"status": statusStr,
					"durMs":  strconv.FormatInt(dur.Milliseconds(), 10),
				})
				return
			}
			s.settingsSyncMetrics.peerPushSuccess.Add(1)
		}

		if len(targets) == 1 && !hasPebble {
			postPeer(targets[0])
		} else {
			var wg sync.WaitGroup
			if hasPeers {
				workers := len(targets)
				if workers > settingsSyncMaxConcurrency {
					workers = settingsSyncMaxConcurrency
				}
				var nextIdx atomic.Int64
				for w := 0; w < workers; w++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						for {
							i := int(nextIdx.Add(1) - 1)
							if i >= len(targets) || parentCtx.Err() != nil {
								return
							}
							postPeer(targets[i])
						}
					}()
				}
			}
			if hasPebble && parentCtx.Err() == nil {
				wg.Add(1)
				go func() {
					defer wg.Done()
					start := time.Now()
					ctx, cancel := context.WithTimeout(parentCtx, peerTimeout)
					defer cancel()
					if err := s.pebbleClient.PushVaultSecurity(ctx, env.VaultSecurity, env.UpdatedBy); err != nil {
						dur := time.Since(start)
						s.settingsSyncMetrics.pebblePushFailure.Add(1)
						if isSyncTimeoutErr(ctx, err) {
							s.settingsSyncMetrics.pebblePushTimeout.Add(1)
						}
						s.logDiag("warn", "settings_sync", fmt.Sprintf("settings_sync pebble daemon push failed durMs=%d: %v", dur.Milliseconds(), err), map[string]string{
							"durMs": strconv.FormatInt(dur.Milliseconds(), 10),
							"err":   err.Error(),
						})
						return
					}
					s.settingsSyncMetrics.pebblePushSuccess.Add(1)
				}()
			}
			wg.Wait()
		}

		if buf != nil {
			if buf.Cap() <= 16*1024 {
				buf.Reset()
				settingsSyncPayloadPool.Put(buf)
			}
		}
	}()
}
