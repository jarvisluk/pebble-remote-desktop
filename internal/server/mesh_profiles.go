package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	meshProfilesDirName     = "mesh-profiles"
	meshProfileMetaFilename = "profile.json"
)

// meshProfileVaultFiles lists vault state filenames in dataDir that are backed up
// and restored alongside mesh-peers.json during per-Mesh profile switches.
var meshProfileVaultFiles = []string{
	"vault-store.json",
	"vault.json",
}

var meshProfileTmpSeq atomic.Uint64

// MeshProfileMetadata describes a backed-up Mesh profile stored under
// <dataDir>/mesh-profiles/<sanitizedMeshId>/profile.json.
type MeshProfileMetadata struct {
	MeshID    string `json:"meshId"`
	MeshName  string `json:"meshName"`
	SavedAt   string `json:"savedAt"`
	PeerCount int    `json:"peerCount"`
}

// MeshProfileSwitchResult reports the outcome of switching active Mesh profiles.
type MeshProfileSwitchResult struct {
	MeshID    string               `json:"meshId"`
	MeshName  string               `json:"meshName"`
	Restored  bool                 `json:"restored"`
	PeerCount int                  `json:"peerCount"`
	Backup    *MeshProfileMetadata `json:"backup,omitempty"`
}

// sanitizeMeshProfileID converts a Mesh ID into a safe single-segment directory name.
func sanitizeMeshProfileID(meshID string) (string, error) {
	trimmed := strings.TrimSpace(meshID)
	if trimmed == "" {
		return "", errors.New("mesh id is required")
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	safe := strings.Trim(b.String(), ".")
	if safe == "" || safe == "." || safe == ".." || strings.Contains(safe, "..") {
		return "", fmt.Errorf("invalid mesh id %q", meshID)
	}
	return safe, nil
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	return writeFileAtomicInDir(dst, data, perm, false)
}

func writeFileAtomicInDir(dst string, data []byte, perm os.FileMode, dirEnsured bool) error {
	dir := filepath.Dir(dst)
	if !dirEnsured {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmpPath := filepath.Join(dir, "."+filepath.Base(dst)+"-"+strconv.FormatUint(meshProfileTmpSeq.Add(1), 10)+".tmp")
	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		if dirEnsured && errors.Is(err, os.ErrNotExist) {
			if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
				return mkErr
			}
			f, err = os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
		}
		if err != nil {
			return err
		}
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func copyFileAtomicIfExists(src, dst string, perm os.FileMode) (bool, error) {
	copied, _, err := copyFileAtomicIfExistsInDir(src, dst, perm, false)
	return copied, err
}

func copyFileAtomicIfExistsInDir(src, dst string, perm os.FileMode, dirEnsured bool) (bool, []byte, error) {
	raw, err := os.ReadFile(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil, nil
		}
		return false, nil, err
	}
	if err := writeFileAtomicInDir(dst, raw, perm, dirEnsured); err != nil {
		return false, nil, err
	}
	return true, raw, nil
}

func appendMeshProfileMetadataJSON(b []byte, m MeshProfileMetadata) []byte {
	b = append(b, `{"meshId":`...)
	b = appendJSONString(b, m.MeshID)
	b = append(b, `,"meshName":`...)
	b = appendJSONString(b, m.MeshName)
	b = append(b, `,"savedAt":`...)
	b = appendJSONString(b, m.SavedAt)
	b = append(b, `,"peerCount":`...)
	b = strconv.AppendInt(b, int64(m.PeerCount), 10)
	b = append(b, '}')
	return b
}

func encodeMeshProfilesListResponse(currentMeshID string, profiles []MeshProfileMetadata) []byte {
	b := make([]byte, 0, 64+len(profiles)*128)
	b = append(b, `{"currentMeshId":`...)
	b = appendJSONString(b, currentMeshID)
	b = append(b, `,"profiles":[`...)
	for i := range profiles {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMeshProfileMetadataJSON(b, profiles[i])
	}
	b = append(b, "]}\n"...)
	return b
}

func removeFileIfExists(path string) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Server) meshProfilesRootDir() string {
	if s == nil || strings.TrimSpace(s.dataDir) == "" {
		return ""
	}
	return filepath.Join(s.dataDir, meshProfilesDirName)
}

func (s *Server) currentMeshNameLocked() string {
	if name := strings.TrimSpace(s.activeMeshName); name != "" {
		return name
	}
	return strings.TrimSpace(s.hostname)
}

func (s *Server) currentMeshIDLocked() string {
	if id := strings.TrimSpace(s.activeMeshID); id != "" {
		return id
	}
	return s.defaultMeshID()
}

// backupCurrentMeshProfile atomically backs up the current Mesh's mesh-peers.json
// and any vault state files in s.dataDir into <dataDir>/mesh-profiles/<sanitizedMeshId>/
// along with profile.json metadata.
func (s *Server) backupCurrentMeshProfile(meshID, meshName string) (MeshProfileMetadata, error) {
	if s == nil {
		return MeshProfileMetadata{}, nil
	}
	s.meshProfileMu.Lock()
	defer s.meshProfileMu.Unlock()
	return s.backupCurrentMeshProfileLocked(meshID, meshName)
}

func (s *Server) backupCurrentMeshProfileLocked(meshID, meshName string) (MeshProfileMetadata, error) {
	id := strings.TrimSpace(meshID)
	if id == "" {
		id = s.currentMeshIDLocked()
	}
	name := strings.TrimSpace(meshName)
	if name == "" {
		name = s.currentMeshNameLocked()
	}

	// Flush any pending coalesced peer writes before snapshotting disk state.
	if s.meshPairing != nil {
		if err := s.meshPairing.flushPeers(); err != nil {
			return MeshProfileMetadata{}, err
		}
	}

	peerCount := 0
	var now time.Time
	if s.meshPairing != nil {
		s.meshPairing.mu.RLock()
		peerCount = len(s.meshPairing.peers)
		s.meshPairing.mu.RUnlock()
		now = s.meshPairing.now()
	} else {
		now = time.Now().UTC()
	}

	meta := MeshProfileMetadata{
		MeshID:    id,
		MeshName:  name,
		SavedAt:   now.Format(time.RFC3339),
		PeerCount: peerCount,
	}

	rootDir := s.meshProfilesRootDir()
	if rootDir == "" {
		return meta, nil
	}
	safeID, err := sanitizeMeshProfileID(id)
	if err != nil {
		return MeshProfileMetadata{}, err
	}

	profileDir := filepath.Join(rootDir, safeID)
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return MeshProfileMetadata{}, err
	}

	// Copy mesh-peers.json if present; otherwise remove stale backup copy.
	srcPeers := filepath.Join(s.dataDir, meshPeersFilename)
	dstPeers := filepath.Join(profileDir, meshPeersFilename)
	copiedPeers, _, err := copyFileAtomicIfExistsInDir(srcPeers, dstPeers, 0o600, true)
	if err != nil {
		return MeshProfileMetadata{}, err
	}
	if !copiedPeers {
		if err := removeFileIfExists(dstPeers); err != nil {
			return MeshProfileMetadata{}, err
		}
	}

	// Copy any vault state files present in s.dataDir.
	for _, vf := range meshProfileVaultFiles {
		srcVault := filepath.Join(s.dataDir, vf)
		dstVault := filepath.Join(profileDir, vf)
		copiedVault, _, err := copyFileAtomicIfExistsInDir(srcVault, dstVault, 0o600, true)
		if err != nil {
			return MeshProfileMetadata{}, err
		}
		if !copiedVault {
			if err := removeFileIfExists(dstVault); err != nil {
				return MeshProfileMetadata{}, err
			}
		}
	}

	var metaBuf [256]byte
	metaBytes := appendMeshProfileMetadataJSON(metaBuf[:0], meta)
	metaBytes = append(metaBytes, '\n')
	if err := writeFileAtomicInDir(filepath.Join(profileDir, meshProfileMetaFilename), metaBytes, 0o600, true); err != nil {
		return MeshProfileMetadata{}, err
	}

	s.meshProfileVersion.Add(1)
	s.meshProfilesCache.Store(nil)

	return meta, nil
}

// switchMeshProfile atomically backs up the current Mesh profile and either restores
// an existing backed-up profile for targetMeshID or initializes a clean peer/vault state,
// reloading s.meshPairing peers and token index in place.
func (s *Server) switchMeshProfile(targetMeshID, targetMeshName string) (MeshProfileSwitchResult, error) {
	if s == nil {
		return MeshProfileSwitchResult{}, errors.New("server is nil")
	}
	targetID := strings.TrimSpace(targetMeshID)
	if targetID == "" {
		return MeshProfileSwitchResult{}, errors.New("target mesh id is required")
	}
	safeTargetID, err := sanitizeMeshProfileID(targetID)
	if err != nil {
		return MeshProfileSwitchResult{}, err
	}
	targetName := strings.TrimSpace(targetMeshName)

	s.meshProfileMu.Lock()
	defer s.meshProfileMu.Unlock()

	curID := s.currentMeshIDLocked()
	curName := s.currentMeshNameLocked()

	var backupMeta *MeshProfileMetadata
	if rootDir := s.meshProfilesRootDir(); rootDir != "" {
		safeCurID, curErr := sanitizeMeshProfileID(curID)
		// Only back up current profile when switching away to a different Mesh ID,
		// so restoring the same Mesh ID after a leave does not overwrite its backup with empty state.
		if curErr == nil && safeCurID != safeTargetID {
			meta, err := s.backupCurrentMeshProfileLocked(curID, curName)
			if err != nil {
				return MeshProfileSwitchResult{}, fmt.Errorf("backup current mesh profile: %w", err)
			}
			backupMeta = &meta
		}

		targetDir := filepath.Join(rootDir, safeTargetID)
		info, statErr := os.Stat(targetDir)
		restored := statErr == nil && info.IsDir()

		var restoredPeersRaw []byte
		if restored {
			// Load stored meshName if caller did not supply one.
			if targetName == "" {
				if rawMeta, readErr := os.ReadFile(filepath.Join(targetDir, meshProfileMetaFilename)); readErr == nil {
					var savedMeta MeshProfileMetadata
					if json.Unmarshal(rawMeta, &savedMeta) == nil && strings.TrimSpace(savedMeta.MeshName) != "" {
						targetName = strings.TrimSpace(savedMeta.MeshName)
					}
				}
			}

			// Restore mesh-peers.json (or remove active file if target backup had none).
			copiedPeers, peersRaw, err := copyFileAtomicIfExistsInDir(
				filepath.Join(targetDir, meshPeersFilename),
				filepath.Join(s.dataDir, meshPeersFilename),
				0o600,
				true,
			)
			if err != nil {
				return MeshProfileSwitchResult{}, fmt.Errorf("restore mesh peers: %w", err)
			}
			if copiedPeers {
				restoredPeersRaw = peersRaw
			} else {
				if err := removeFileIfExists(filepath.Join(s.dataDir, meshPeersFilename)); err != nil {
					return MeshProfileSwitchResult{}, fmt.Errorf("clear mesh peers: %w", err)
				}
			}

			// Restore vault state files (or remove active file if absent in target backup).
			for _, vf := range meshProfileVaultFiles {
				copiedVault, _, err := copyFileAtomicIfExistsInDir(
					filepath.Join(targetDir, vf),
					filepath.Join(s.dataDir, vf),
					0o600,
					true,
				)
				if err != nil {
					return MeshProfileSwitchResult{}, fmt.Errorf("restore vault file %s: %w", vf, err)
				}
				if !copiedVault {
					if err := removeFileIfExists(filepath.Join(s.dataDir, vf)); err != nil {
						return MeshProfileSwitchResult{}, fmt.Errorf("clear vault file %s: %w", vf, err)
					}
				}
			}
		} else {
			// Target profile does not exist yet: start with a clean empty peer/vault state.
			if err := removeFileIfExists(filepath.Join(s.dataDir, meshPeersFilename)); err != nil {
				return MeshProfileSwitchResult{}, fmt.Errorf("clear mesh peers: %w", err)
			}
			for _, vf := range meshProfileVaultFiles {
				if err := removeFileIfExists(filepath.Join(s.dataDir, vf)); err != nil {
					return MeshProfileSwitchResult{}, fmt.Errorf("clear vault file %s: %w", vf, err)
				}
			}
		}

		// Reload in-memory meshPairing peers and token index directly from already-read bytes.
		peerCount := 0
		if s.meshPairing != nil {
			peerCount = s.meshPairing.reloadFromBytes(restoredPeersRaw)
		}

		s.activeMeshID = targetID
		s.activeMeshName = targetName
		s.meshProfileVersion.Add(1)
		s.meshProfilesCache.Store(nil)

		if s.events != nil && s.events.subCount.Load() > 0 {
			s.broadcastEvent("peers_updated", map[string]any{
				"reason":   "mesh_profile_switched",
				"meshId":   targetID,
				"restored": restored,
			})
		}

		return MeshProfileSwitchResult{
			MeshID:    targetID,
			MeshName:  targetName,
			Restored:  restored,
			PeerCount: peerCount,
			Backup:    backupMeta,
		}, nil
	}

	// No dataDir configured (in-memory only mode): update active mesh identity cleanly.
	s.activeMeshID = targetID
	s.activeMeshName = targetName
	peerCount := 0
	if s.meshPairing != nil {
		s.meshPairing.mu.RLock()
		peerCount = len(s.meshPairing.peers)
		s.meshPairing.mu.RUnlock()
	}
	return MeshProfileSwitchResult{
		MeshID:    targetID,
		MeshName:  targetName,
		Restored:  false,
		PeerCount: peerCount,
	}, nil
}

// loadMeshProfilesSnapshot returns a cached snapshot of backed-up Mesh profiles and
// pre-encoded HTTP response bytes, scanning <dataDir>/mesh-profiles/ only on cache miss.
func (s *Server) loadMeshProfilesSnapshot() (*cachedMeshProfilesPayload, error) {
	nowNano := time.Now().UnixNano()
	ver := s.meshProfileVersion.Load()
	if snap := s.meshProfilesCache.Load(); snap != nil &&
		nowNano < snap.expiresAt &&
		snap.profileVersion == ver {
		return snap, nil
	}

	s.meshProfileMu.RLock()
	curID := s.currentMeshIDLocked()
	ver = s.meshProfileVersion.Load()
	rootDir := s.meshProfilesRootDir()
	var profiles []MeshProfileMetadata
	if rootDir == "" {
		profiles = []MeshProfileMetadata{}
	} else {
		entries, err := os.ReadDir(rootDir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				profiles = []MeshProfileMetadata{}
			} else {
				s.meshProfileMu.RUnlock()
				return nil, err
			}
		} else {
			profiles = make([]MeshProfileMetadata, 0, len(entries))
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				metaPath := filepath.Join(rootDir, entry.Name(), meshProfileMetaFilename)
				raw, err := os.ReadFile(metaPath)
				if err != nil {
					continue
				}
				var meta MeshProfileMetadata
				if err := json.Unmarshal(raw, &meta); err != nil {
					continue
				}
				if strings.TrimSpace(meta.MeshID) == "" {
					meta.MeshID = entry.Name()
				}
				profiles = append(profiles, meta)
			}
			sort.Slice(profiles, func(i, j int) bool {
				if profiles[i].SavedAt != profiles[j].SavedAt {
					return profiles[i].SavedAt > profiles[j].SavedAt
				}
				return profiles[i].MeshID < profiles[j].MeshID
			})
		}
	}
	s.meshProfileMu.RUnlock()

	snap := &cachedMeshProfilesPayload{
		profiles:       profiles,
		jsonBytes:      encodeMeshProfilesListResponse(curID, profiles),
		currentMeshID:  curID,
		profileVersion: ver,
		expiresAt:      time.Now().Add(meshProfilesCacheTTL).UnixNano(),
	}
	if s.meshProfileVersion.Load() == ver {
		s.meshProfilesCache.Store(snap)
	}
	return snap, nil
}

// listMeshProfiles returns metadata for all backed-up Mesh profiles in <dataDir>/mesh-profiles/.
func (s *Server) listMeshProfiles() ([]MeshProfileMetadata, error) {
	snap, err := s.loadMeshProfilesSnapshot()
	if err != nil {
		return nil, err
	}
	out := make([]MeshProfileMetadata, len(snap.profiles))
	copy(out, snap.profiles)
	return out, nil
}

func (s *Server) handleMeshProfilesList(w http.ResponseWriter, r *http.Request) {
	snap, err := s.loadMeshProfilesSnapshot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list mesh profiles")
		return
	}
	writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
}

func (s *Server) handleMeshProfileSwitch(w http.ResponseWriter, r *http.Request) {
	if !isHostRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "host session required",
			"code":  "host_only",
		})
		return
	}
	meshID := strings.TrimSpace(r.PathValue("meshId"))
	if meshID == "" {
		writeError(w, http.StatusBadRequest, "meshId is required")
		return
	}

	var body struct {
		MeshName string `json:"meshName"`
	}
	if err := decodeJSON(r, &body, true); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	res, err := s.switchMeshProfile(meshID, body.MeshName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"meshId":    res.MeshID,
		"meshName":  res.MeshName,
		"restored":  res.Restored,
		"peerCount": res.PeerCount,
		"backup":    res.Backup,
	})
}
