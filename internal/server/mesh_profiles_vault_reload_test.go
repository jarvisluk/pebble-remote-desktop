package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func newVaultBackedMeshProfileServer(t *testing.T, dataDir string) (*Server, *bridge.FileVaultStore, *vault.Service) {
	t.Helper()
	vaultStore, err := bridge.NewFileVaultStore(filepath.Join(dataDir, "vault-store.json"))
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}
	vaultSvc, err := vault.NewService(vault.ServiceOptions{
		StateDir:               dataDir,
		Store:                  vaultStore,
		DeferAgentTokenPublish: true,
	})
	if err != nil {
		t.Fatalf("vault.NewService: %v", err)
	}
	t.Cleanup(vaultSvc.Close)

	srv := New(Config{
		Version:     "1.2.3",
		NodeID:      "node_vault_profile",
		Hostname:    "Vault Profile Host",
		DataDir:     dataDir,
		Vault:       vaultSvc,
		VaultStore:  vaultStore,
		OwnerAuthFn: allowTestOwnerAuth,
	})
	t.Cleanup(srv.Close)
	return srv, vaultStore, vaultSvc
}

func TestMeshProfileSwitchReloadsInMemoryVaultStore(t *testing.T) {
	dataDir := t.TempDir()
	srv, _, vaultSvc := newVaultBackedMeshProfileServer(t, dataDir)
	meshA := srv.currentMeshID()
	meshB := "mesh_vault_isolation_b"

	// 1. Store credential A in Mesh A and warm the vault HTTP cache.
	pwA := "secret-a-password"
	itemA, err := vaultSvc.UpsertItem(vault.UpsertInput{
		Kind:     vault.KindWebsiteLogin,
		Title:    "Mesh A Admin",
		Username: "alice",
		Password: &pwA,
	})
	if err != nil {
		t.Fatalf("UpsertItem A: %v", err)
	}
	h := hostTestHandler(srv)
	recA := doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if recA.Code != http.StatusOK {
		t.Fatalf("GET /api/vault/items A status=%d body=%s", recA.Code, recA.Body.String())
	}

	// 2. Switch to clean Mesh B: in-memory FileVaultStore & HTTP cache must be cleared.
	if _, err := srv.switchMeshProfile(meshB, "Work Mesh B"); err != nil {
		t.Fatalf("switch to Mesh B: %v", err)
	}
	itemsInB, err := vaultSvc.ListItems("", "", "")
	if err != nil {
		t.Fatalf("ListItems in Mesh B: %v", err)
	}
	if len(itemsInB) != 0 {
		t.Fatalf("expected 0 vault items after switching to clean Mesh B, got %d (%+v)", len(itemsInB), itemsInB)
	}

	// 3. Create credential B in Mesh B; persisting B must NOT re-write Mesh A items onto disk.
	pwB := "secret-b-password"
	itemB, err := vaultSvc.UpsertItem(vault.UpsertInput{
		Kind:     vault.KindWebsiteLogin,
		Title:    "Mesh B Service",
		Username: "bob",
		Password: &pwB,
	})
	if err != nil {
		t.Fatalf("UpsertItem B: %v", err)
	}
	recB := doJSON(t, h, http.MethodGet, "/api/vault/items", nil)
	if recB.Code != http.StatusOK {
		t.Fatalf("GET /api/vault/items B status=%d body=%s", recB.Code, recB.Body.String())
	}
	var listB struct {
		Items []VaultItemDTO `json:"items"`
	}
	if err := json.Unmarshal(recB.Body.Bytes(), &listB); err != nil {
		t.Fatalf("decode items B: %v", err)
	}
	if len(listB.Items) != 1 || listB.Items[0].ID != itemB.ID {
		t.Fatalf("expected only Mesh B item %s, got %+v", itemB.ID, listB.Items)
	}

	// 4. Switch back to Mesh A: item A returns, item B disappears; revealing A persists audit cleanly.
	if _, err := srv.switchMeshProfile(meshA, "Home Mesh A"); err != nil {
		t.Fatalf("switch back to Mesh A: %v", err)
	}
	revealedA, err := vaultSvc.RevealItem(itemA.ID)
	if err != nil {
		t.Fatalf("RevealItem A after switch back: %v", err)
	}
	if revealedA.Secret.Password != "secret-a-password" {
		t.Fatalf("unexpected revealed A password: %q", revealedA.Secret.Password)
	}
	if _, err := vaultSvc.RevealItem(itemB.ID); err == nil {
		t.Fatalf("Mesh B item must not be accessible while on Mesh A")
	}

	// 5. Switch back to Mesh B: item B must still be intact (not overwritten by Mesh A reveal).
	if _, err := srv.switchMeshProfile(meshB, "Work Mesh B"); err != nil {
		t.Fatalf("switch back to Mesh B: %v", err)
	}
	revealedB, err := vaultSvc.RevealItem(itemB.ID)
	if err != nil {
		t.Fatalf("RevealItem B after round-trip: %v", err)
	}
	if revealedB.Secret.Password != "secret-b-password" {
		t.Fatalf("unexpected revealed B password: %q", revealedB.Secret.Password)
	}
	if _, err := vaultSvc.RevealItem(itemA.ID); err == nil {
		t.Fatalf("Mesh A item must not leak into Mesh B")
	}
}

func TestMeshProfileSwitchRollbackRestoresInMemoryVaultStore(t *testing.T) {
	dataDir := t.TempDir()
	srv, _, vaultSvc := newVaultBackedMeshProfileServer(t, dataDir)
	origMeshID := srv.currentMeshID()

	pwStay := "stay-intact-password"
	itemA, err := vaultSvc.UpsertItem(vault.UpsertInput{
		Kind:     vault.KindWebsiteLogin,
		Title:    "Rollback Protected Secret",
		Username: "carol",
		Password: &pwStay,
	})
	if err != nil {
		t.Fatalf("UpsertItem: %v", err)
	}

	injectedErr := errors.New("simulated commit failure")
	_, swErr := srv.switchMeshProfileWithOptions(context.Background(), "mesh_aborted_vault", "Aborted", mesh.SwitchOptions{
		ExpectedCurrentMeshID: origMeshID,
		AllowCreateEmpty:      true,
		CommitHook: func(_ context.Context, _ *mesh.ProfileSwitchResult) error {
			return injectedErr
		},
	})
	if !errors.Is(swErr, injectedErr) {
		t.Fatalf("expected injected commit error, got %v", swErr)
	}

	// Both on-disk and in-memory Vault must be fully restored to Mesh A.
	revealed, err := vaultSvc.RevealItem(itemA.ID)
	if err != nil {
		t.Fatalf("RevealItem after rollback failed: %v", err)
	}
	if revealed.Secret.Password != "stay-intact-password" {
		t.Fatalf("unexpected password after rollback: %q", revealed.Secret.Password)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "vault-store.json")); err != nil {
		t.Fatalf("vault-store.json missing after rollback: %v", err)
	}
}

func TestMeshUpgradeStatusRunsMigrationAtStartupNotOnGET(t *testing.T) {
	dir := t.TempDir()
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "startup-migrated-host",
	})
	defer srv.Close()

	// Migration must already be initialized during New(), before any GET request arrives.
	if srv.meshMigrator == nil || srv.peerCardStore == nil {
		t.Fatalf("expected mesh upgrade migrator and peer card store to initialize during Server startup")
	}
	if srv.meshUpgradeInitErr != nil {
		t.Fatalf("unexpected meshUpgradeInitErr: %v", srv.meshUpgradeInitErr)
	}
}
