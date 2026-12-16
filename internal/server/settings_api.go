package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const settingsFilename = "settings.json"

// HostSettings stores persisted host runtime preferences shared with mobile and web clients.
type HostSettings struct {
	DefaultPreset            string `json:"defaultPreset"`
	DefaultFPS               int    `json:"defaultFps"`
	AudioEnabled             bool   `json:"audioEnabled"`
	CurtainEnabled           bool   `json:"curtainEnabled"`
	AllowPeerView            bool   `json:"allowPeerView"`
	AllowPeerControl         bool   `json:"allowPeerControl"`
	RequireBiometricAutofill bool   `json:"requireBiometricAutofill"`
	ClipboardClearSeconds    int    `json:"clipboardClearSeconds"`
}

// HostSettingsPatch represents a partial update payload for PATCH /api/settings.
type HostSettingsPatch struct {
	DefaultPreset            *string `json:"defaultPreset,omitempty"`
	DefaultFPS               *int    `json:"defaultFps,omitempty"`
	AudioEnabled             *bool   `json:"audioEnabled,omitempty"`
	CurtainEnabled           *bool   `json:"curtainEnabled,omitempty"`
	AllowPeerView            *bool   `json:"allowPeerView,omitempty"`
	AllowPeerControl         *bool   `json:"allowPeerControl,omitempty"`
	RequireBiometricAutofill *bool   `json:"requireBiometricAutofill,omitempty"`
	ClipboardClearSeconds    *int    `json:"clipboardClearSeconds,omitempty"`
}

func defaultHostSettings() HostSettings {
	return HostSettings{
		DefaultPreset:            "auto",
		DefaultFPS:               30,
		AudioEnabled:             false,
		CurtainEnabled:           false,
		AllowPeerView:            true,
		AllowPeerControl:         true,
		RequireBiometricAutofill: true,
		ClipboardClearSeconds:    60,
	}
}

func isValidPreset(p string) bool {
	switch p {
	case "auto", "low", "medium", "high", "ultra":
		return true
	default:
		return false
	}
}

func isValidFPS(fps int) bool {
	switch fps {
	case 15, 30, 60:
		return true
	default:
		return false
	}
}

func validateHostSettings(s HostSettings) error {
	if !isValidPreset(s.DefaultPreset) {
		return fmt.Errorf("invalid defaultPreset %q: must be one of auto, low, medium, high, ultra", s.DefaultPreset)
	}
	if !isValidFPS(s.DefaultFPS) {
		return fmt.Errorf("invalid defaultFps %d: must be one of 15, 30, 60", s.DefaultFPS)
	}
	if s.ClipboardClearSeconds < 0 || s.ClipboardClearSeconds > 300 {
		return fmt.Errorf("invalid clipboardClearSeconds %d: must be between 0 and 300", s.ClipboardClearSeconds)
	}
	return nil
}

type settingsStore struct {
	mu       sync.RWMutex
	dataDir  string
	settings HostSettings
}

func newSettingsStore(dataDir string) *settingsStore {
	st := &settingsStore{
		dataDir:  strings.TrimSpace(dataDir),
		settings: defaultHostSettings(),
	}
	st.loadBestEffort()
	return st
}

func (st *settingsStore) filePath() string {
	if st.dataDir == "" {
		return ""
	}
	return filepath.Join(st.dataDir, settingsFilename)
}

func (st *settingsStore) loadBestEffort() {
	path := st.filePath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	loaded := defaultHostSettings()
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	loaded.DefaultPreset = strings.ToLower(strings.TrimSpace(loaded.DefaultPreset))
	if validateHostSettings(loaded) != nil {
		return
	}
	st.settings = loaded
}

func (st *settingsStore) Get() HostSettings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.settings
}

func (st *settingsStore) Patch(patch HostSettingsPatch) (HostSettings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()

	next := st.settings
	if patch.DefaultPreset != nil {
		next.DefaultPreset = strings.ToLower(strings.TrimSpace(*patch.DefaultPreset))
	}
	if patch.DefaultFPS != nil {
		next.DefaultFPS = *patch.DefaultFPS
	}
	if patch.AudioEnabled != nil {
		next.AudioEnabled = *patch.AudioEnabled
	}
	if patch.CurtainEnabled != nil {
		next.CurtainEnabled = *patch.CurtainEnabled
	}
	if patch.AllowPeerView != nil {
		next.AllowPeerView = *patch.AllowPeerView
	}
	if patch.AllowPeerControl != nil {
		next.AllowPeerControl = *patch.AllowPeerControl
	}
	if patch.RequireBiometricAutofill != nil {
		next.RequireBiometricAutofill = *patch.RequireBiometricAutofill
	}
	if patch.ClipboardClearSeconds != nil {
		next.ClipboardClearSeconds = *patch.ClipboardClearSeconds
	}

	if err := validateHostSettings(next); err != nil {
		return st.settings, err
	}

	if err := st.persistLocked(next); err != nil {
		return st.settings, err
	}
	st.settings = next
	return next, nil
}

func (st *settingsStore) persistLocked(s HostSettings) error {
	path := st.filePath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), "settings-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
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
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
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
	return nil
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.settings.Get())
}

func (s *Server) handleSettingsPatch(w http.ResponseWriter, r *http.Request) {
	var patch HostSettingsPatch
	if err := decodeJSON(r, &patch, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	updated, err := s.settings.Patch(patch)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.broadcastEvent("settings_changed", updated)
	writeJSON(w, http.StatusOK, updated)
}
