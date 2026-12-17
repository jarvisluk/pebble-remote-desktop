package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
)

// meshProfileVaultFiles lists vault state filenames in dataDir that are backed up
// and restored alongside mesh-peers.json during per-Mesh profile switches.
var meshProfileVaultFiles = []string{
	"vault-store.json",
	"vault.json",
}

// MeshProfileMetadata describes a backed-up Mesh profile stored under
// <dataDir>/mesh-profiles/<sanitizedMeshId>/profile.json.
type MeshProfileMetadata = mesh.ProfileMetadata

// MeshProfileSwitchResult reports the outcome of switching active Mesh profiles.
type MeshProfileSwitchResult = mesh.ProfileSwitchResult

func (s *Server) currentMeshName() string {
	s.meshProfileMu.RLock()
	name := strings.TrimSpace(s.activeMeshName)
	s.meshProfileMu.RUnlock()
	if name != "" {
		return name
	}
	return strings.TrimSpace(s.hostname)
}

func (s *Server) profileStore() *mesh.ProfileStore {
	s.meshProfileStoreOnce.Do(func() {
		tracked := make([]string, 0, 1+len(meshProfileVaultFiles))
		tracked = append(tracked, meshPeersFilename)
		tracked = append(tracked, meshProfileVaultFiles...)
		s.meshProfileStore = mesh.NewProfileStore(mesh.ProfileStoreConfig{
			StateDir:             func() string { return strings.TrimSpace(s.dataDir) },
			AllowInMemory:        true,
			TrackedFiles:         tracked,
			CaptureRestoredFiles: []string{meshPeersFilename},
			SanitizeID:           mesh.SanitizeProfileIDPermissive,
			PreserveRawMeshID:    true,
			CurrentMeshID:        s.currentMeshID,
			CurrentMeshName:      s.currentMeshName,
			PeerCount: func() int {
				if s.meshPairing == nil {
					return 0
				}
				s.meshPairing.mu.RLock()
				n := len(s.meshPairing.peers)
				s.meshPairing.mu.RUnlock()
				return n
			},
			BeforeBackup: func() error {
				if s.meshPairing != nil {
					return s.meshPairing.flushPeers()
				}
				return nil
			},
			AfterSwitch: func(res *mesh.ProfileSwitchResult) (int, error) {
				peerCount := 0
				if strings.TrimSpace(s.dataDir) != "" {
					if s.meshPairing != nil {
						peerCount = s.meshPairing.reloadFromBytes(res.RestoredFiles[meshPeersFilename])
					}
				} else if s.meshPairing != nil {
					s.meshPairing.mu.RLock()
					peerCount = len(s.meshPairing.peers)
					s.meshPairing.mu.RUnlock()
				}
				s.meshProfileMu.Lock()
				s.activeMeshID = res.MeshID
				s.activeMeshName = res.MeshName
				s.meshProfileMu.Unlock()
				return peerCount, nil
			},
			Now: func() time.Time {
				if s.meshPairing != nil {
					return s.meshPairing.now()
				}
				return time.Now().UTC()
			},
			CacheTTL: meshProfilesCacheTTL,
		})
	})
	return s.meshProfileStore
}

// backupCurrentMeshProfile atomically backs up the current Mesh's mesh-peers.json
// and any vault state files in s.dataDir into <dataDir>/mesh-profiles/<sanitizedMeshId>/
// along with profile.json metadata.
func (s *Server) backupCurrentMeshProfile(meshID, meshName string) (MeshProfileMetadata, error) {
	if s == nil {
		return MeshProfileMetadata{}, nil
	}
	meta, err := s.profileStore().Backup(meshID, meshName)
	if err != nil {
		return MeshProfileMetadata{}, err
	}
	if meta == nil {
		return MeshProfileMetadata{}, nil
	}
	return *meta, nil
}

// switchMeshProfile atomically backs up the current Mesh profile and either restores
// an existing backed-up profile for targetMeshID or initializes a clean peer/vault state,
// reloading s.meshPairing peers and token index in place.
func (s *Server) switchMeshProfile(targetMeshID, targetMeshName string) (MeshProfileSwitchResult, error) {
	if s == nil {
		return MeshProfileSwitchResult{}, errors.New("server is nil")
	}
	res, err := s.profileStore().Switch(targetMeshID, targetMeshName)
	if err != nil {
		return MeshProfileSwitchResult{}, err
	}
	if strings.TrimSpace(s.dataDir) != "" && s.events != nil && s.events.subCount.Load() > 0 {
		s.broadcastEvent("peers_updated", map[string]any{
			"reason":   "mesh_profile_switched",
			"meshId":   res.MeshID,
			"restored": res.Restored,
		})
	}
	return *res, nil
}

// listMeshProfiles returns metadata for all backed-up Mesh profiles in <dataDir>/mesh-profiles/.
func (s *Server) listMeshProfiles() ([]MeshProfileMetadata, error) {
	return s.profileStore().List()
}

func (s *Server) handleMeshProfilesList(w http.ResponseWriter, r *http.Request) {
	snap, err := s.profileStore().ListSnapshot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list mesh profiles")
		return
	}
	writePreEncodedJSON(w, http.StatusOK, snap.JSONBytes)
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
