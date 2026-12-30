package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/pairing"
)

const vaultStoreFilename = "vault-store.json"

// meshProfileVaultFiles lists vault state filenames in dataDir that are backed up
// and restored alongside mesh-peers.json during per-Mesh profile switches.
var meshProfileVaultFiles = []string{
	vaultStoreFilename,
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
			CaptureRestoredFiles: []string{meshPeersFilename, vaultStoreFilename},
			SanitizeID:           mesh.SanitizeProfileIDPermissive,
			PreserveRawMeshID:    true,
			CurrentMeshID:        s.currentMeshID,
			CurrentMeshName:      s.currentMeshName,
			PeerCount: func() int {
				if s.meshPairing == nil {
					return 0
				}
				return s.meshPairing.localPeerCount()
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
					if s.vaultStore != nil {
						if err := s.vaultStore.ReloadFromBytes(res.RestoredFiles[vaultStoreFilename]); err != nil {
							return 0, fmt.Errorf("reload vault store: %w", err)
						}
					}
					if s.meshPairing != nil {
						peerCount = s.meshPairing.reloadFromBytes(res.RestoredFiles[meshPeersFilename])
					}
				} else if s.meshPairing != nil {
					peerCount = s.meshPairing.localPeerCount()
				}
				s.meshProfileMu.Lock()
				s.activeMeshID = res.MeshID
				s.activeMeshName = res.MeshName
				s.meshProfileMu.Unlock()
				s.invalidateVaultCaches()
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

// switchMeshProfileWithOptions performs a guarded two-phase Mesh profile switch using
// pebble-kit's ProfileStore.SwitchWithOptions, recording superseded peer token hashes
// into GraceTokenRing on commit so clients receive structured mesh_profile_switched diagnostics.
func (s *Server) switchMeshProfileWithOptions(ctx context.Context, targetMeshID, targetMeshName string, opts mesh.SwitchOptions) (MeshProfileSwitchResult, error) {
	if s == nil {
		return MeshProfileSwitchResult{}, errors.New("server is nil")
	}
	var priorTokenHashes []string
	if s.meshPairing != nil {
		priorTokenHashes = s.meshPairing.snapshotTokenHashes()
	}

	res, err := s.profileStore().SwitchWithOptions(ctx, targetMeshID, targetMeshName, opts)
	if err != nil {
		return MeshProfileSwitchResult{}, err
	}

	if len(priorTokenHashes) > 0 && s.graceTokens != nil && !strings.EqualFold(res.PreviousMeshID, res.MeshID) {
		canRestore := res.Backup != nil && res.Backup.PeerCount > 0
		s.graceTokens.RecordSwitchedTokenHashes(priorTokenHashes, pairing.GraceBatchMetadata{
			Reason:           pairing.GraceReasonProfileSwitched,
			PreviousMeshID:   res.PreviousMeshID,
			CurrentMeshID:    res.MeshID,
			CanRestoreBackup: canRestore,
		})
	}

	s.infoCache.Store(nil)
	s.bootstrapCache.Store(nil)
	s.peersRespCache.Store(nil)
	s.invitesRespCache.Store(nil)
	s.invalidateVaultCaches()
	s.refreshLANAdvertiser()
	if strings.TrimSpace(s.dataDir) != "" && s.events != nil && s.events.subCount.Load() > 0 {
		s.broadcastEvent("peers_updated", map[string]any{
			"reason":   "mesh_profile_switched",
			"meshId":   res.MeshID,
			"restored": res.Restored,
		})
	}
	return *res, nil
}

// switchMeshProfile atomically backs up the current Mesh profile and either restores
// an existing backed-up profile for targetMeshID or initializes a clean peer/vault state,
// reloading s.meshPairing peers and token index in place.
func (s *Server) switchMeshProfile(targetMeshID, targetMeshName string) (MeshProfileSwitchResult, error) {
	return s.switchMeshProfileWithOptions(context.Background(), targetMeshID, targetMeshName, mesh.SwitchOptions{
		AllowCreateEmpty: true,
	})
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
		writePreEncodedJSON(w, http.StatusForbidden, hostOnlyErrorJSON)
		return
	}
	meshID := strings.TrimSpace(r.PathValue("meshId"))
	if meshID == "" {
		writeError(w, http.StatusBadRequest, "meshId is required")
		return
	}

	var body struct {
		MeshName              string `json:"meshName"`
		AllowCreateEmpty      *bool  `json:"allowCreateEmpty"`
		ExpectedCurrentMeshID string `json:"expectedCurrentMeshId"`
	}
	if err := decodeJSON(r, &body, true); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	allowCreateEmpty := true
	if body.AllowCreateEmpty != nil {
		allowCreateEmpty = *body.AllowCreateEmpty
	}

	res, err := s.switchMeshProfileWithOptions(r.Context(), meshID, body.MeshName, mesh.SwitchOptions{
		AllowCreateEmpty:      allowCreateEmpty,
		ExpectedCurrentMeshID: strings.TrimSpace(body.ExpectedCurrentMeshID),
	})
	if err != nil {
		switch {
		case errors.Is(err, mesh.ErrRefuseWipeToEmptyProfile):
			writeCodeError(w, http.StatusConflict, mesh.PairingErrCodeNonEmptyMeshSwitchBlocked, err.Error())
		case errors.Is(err, mesh.ErrMeshIDMismatch):
			writeCodeError(w, http.StatusConflict, "mesh_id_mismatch", err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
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
