package bridge

import (
	"context"
	"crypto/mldsa"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/vault"
)

func strPtr(s string) *string { return &s }

func newTestVaultService(t *testing.T, stateDir, hostID string, id *mesh.Identity, peerPQ func(mesh.PeerID) *mldsa.PublicKey) *vault.Service {
	t.Helper()
	store, err := NewFileVaultStore(filepath.Join(stateDir, "vault-store.json"))
	if err != nil {
		t.Fatalf("NewFileVaultStore(%s): %v", stateDir, err)
	}
	svc, err := vault.NewService(vault.ServiceOptions{
		StateDir:          stateDir,
		Store:             store,
		IdentityProvider:  func() *mesh.Identity { return id },
		PeerPQKeyProvider: peerPQ,
		HostIDProvider:    func() string { return hostID },
	})
	if err != nil {
		t.Fatalf("vault.NewService(%s): %v", stateDir, err)
	}
	t.Cleanup(svc.Close)
	return svc
}

func TestDiscoverLocalPebble(t *testing.T) {
	emptyHome := t.TempDir()
	absent := DiscoverLocalPebble(emptyHome)
	if absent.Detected {
		t.Fatalf("expected Detected=false in empty home, got %+v", absent)
	}
	if absent.HasPebbleDir || absent.HasAgentToken || absent.HasBotHubVaultDir || absent.HasMeshIdentity || absent.HasSharedArchive {
		t.Fatalf("expected all presence flags false in empty home, got %+v", absent)
	}
	if absent.PreferredStateDir != "" {
		t.Fatalf("expected empty PreferredStateDir, got %q", absent.PreferredStateDir)
	}

	home := t.TempDir()
	pebbleDir := filepath.Join(home, ".pebble")
	botVaultDir := filepath.Join(home, "codespace", "bot-hub", "state", "vault")
	if err := os.MkdirAll(pebbleDir, 0o700); err != nil {
		t.Fatalf("mkdir .pebble: %v", err)
	}
	if err := os.MkdirAll(botVaultDir, 0o700); err != nil {
		t.Fatalf("mkdir bot-hub vault: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pebbleDir, "agent-vault.token"), []byte("pbl_vag_dummy\n"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pebbleDir, DefaultSharedArchiveName), []byte("{}"), 0o600); err != nil {
		t.Fatalf("write archive placeholder: %v", err)
	}
	if _, err := mesh.LoadOrCreateIdentity(pebbleDir); err != nil {
		t.Fatalf("create mesh identity: %v", err)
	}

	found := DiscoverLocalPebble(home)
	if !found.Detected || !found.HasPebbleDir || !found.HasAgentToken || !found.HasBotHubVaultDir || !found.HasMeshIdentity || !found.HasSharedArchive {
		t.Fatalf("expected all Pebble-Bot artifacts discovered, got %+v", found)
	}
	if found.PreferredStateDir != pebbleDir {
		t.Fatalf("expected PreferredStateDir=%q, got %q", pebbleDir, found.PreferredStateDir)
	}
	if found.MeshIdentityPath != mesh.IdentityPath(pebbleDir) {
		t.Fatalf("expected MeshIdentityPath=%q, got %q", mesh.IdentityPath(pebbleDir), found.MeshIdentityPath)
	}
}

func TestDiscoverLocalPebbleMacOSAppSupport(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "Library", "Application Support", "Pebble", "state")
	vaultDir := filepath.Join(stateDir, "vault")
	cfgDir := filepath.Join(home, "Library", "Application Support", "Pebble", "config")
	if err := os.MkdirAll(vaultDir, 0o700); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	if _, err := mesh.LoadOrCreateIdentity(stateDir); err != nil {
		t.Fatalf("create identity: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "bots.json"), []byte(`{"http":{"apiToken":"pbl_test_local_tok"}}`), 0o600); err != nil {
		t.Fatalf("write bots.json: %v", err)
	}

	found := DiscoverLocalPebble(home)
	if !found.Detected || !found.HasMeshIdentity || !found.HasBotHubVaultDir {
		t.Fatalf("expected macOS Pebble App Support discovery, got %+v", found)
	}
	if found.PreferredStateDir != stateDir {
		t.Fatalf("expected PreferredStateDir=%q, got %q", stateDir, found.PreferredStateDir)
	}
	t.Setenv("PEBBLE_API_TOKEN", "")
	if tok := DiscoverPebbleAPIToken(home); tok != "pbl_test_local_tok" {
		t.Fatalf("expected DiscoverPebbleAPIToken to find macOS Pebble token, got %q", tok)
	}
}

func TestSharedIdentityPathAndLoad(t *testing.T) {
	dataDir := t.TempDir()
	sharedDir := t.TempDir()

	standalonePath := SharedIdentityPath(dataDir, "")
	if standalonePath != filepath.Join(dataDir, mesh.DefaultIdentityFile) {
		t.Fatalf("unexpected standalone identity path: %q", standalonePath)
	}

	sharedPath := SharedIdentityPath(dataDir, sharedDir)
	if sharedPath != filepath.Join(sharedDir, mesh.DefaultIdentityFile) {
		t.Fatalf("unexpected shared identity path: %q", sharedPath)
	}

	// Passing an explicit mesh-identity.json file path should not double-append.
	if got := SharedIdentityPath(dataDir, sharedPath); got != sharedPath {
		t.Fatalf("expected idempotent path %q, got %q", sharedPath, got)
	}

	// Both Pebble-Bot and Pebble Remote Desktop loading from sharedPath get identical PeerID.
	botID, err := LoadOrCreateIdentityAt(sharedPath)
	if err != nil {
		t.Fatalf("LoadOrCreateIdentityAt(bot): %v", err)
	}
	rdID, err := LoadOrCreateIdentityAt(sharedPath)
	if err != nil {
		t.Fatalf("LoadOrCreateIdentityAt(remote-desktop): %v", err)
	}
	if botID.PeerID != rdID.PeerID {
		t.Fatalf("expected shared PeerID, got %s vs %s", botID.PeerID, rdID.PeerID)
	}
}

func TestSyncVaultsEndToEnd(t *testing.T) {
	ctx := context.Background()

	botDir := t.TempDir()
	rdDir := t.TempDir()

	botID, err := LoadOrCreateIdentityAt(SharedIdentityPath(botDir, ""))
	if err != nil {
		t.Fatalf("bot identity: %v", err)
	}
	rdID, err := LoadOrCreateIdentityAt(SharedIdentityPath(rdDir, ""))
	if err != nil {
		t.Fatalf("remote desktop identity: %v", err)
	}

	// Cross-register PQ public keys to prove hybrid Ed25519 + ML-DSA-65 verification succeeds.
	peerPQ := func(pid mesh.PeerID) *mldsa.PublicKey {
		switch pid {
		case botID.PeerID:
			return botID.PQPublicKey
		case rdID.PeerID:
			return rdID.PQPublicKey
		default:
			return nil
		}
	}

	pebbleBotVault := newTestVaultService(t, botDir, "pebble-bot-host", botID, peerPQ)
	remoteDesktopVault := newTestVaultService(t, rdDir, "pebble-rd-host", rdID, peerPQ)

	const (
		totpSecret     = "JBSWY3DPEHPK3PXP"
		loginPassV1    = "bot-login-pass-v1!"
		loginPassV2    = "rd-login-pass-v2-lww!"
		osPassV1       = "mac-sudo-pass-v1!"
		osPassV2       = "bot-sudo-pass-v2-lww!"
		apiTokenSecret = "sk-test-pebble-bridge-987654"
	)

	// 1. Add website_login (with TOTP) + api_env in Pebble-Bot.
	loginSummary, err := pebbleBotVault.UpsertItem(vault.UpsertInput{
		Kind:       vault.KindWebsiteLogin,
		Title:      "GitHub Prod",
		URL:        "https://github.com/login",
		Username:   "jarvisluk",
		Password:   strPtr(loginPassV1),
		TOTPSecret: strPtr(totpSecret),
		Note:       strPtr("primary dev account"),
	})
	if err != nil {
		t.Fatalf("bot UpsertItem(website_login): %v", err)
	}

	envSummary, err := pebbleBotVault.UpsertItem(vault.UpsertInput{
		Kind:    vault.KindSystemKey,
		Subkind: vault.SubkindAPIEnv,
		Title:   "OpenAI API",
		Env:     map[string]string{"OPENAI_API_KEY": apiTokenSecret},
	})
	if err != nil {
		t.Fatalf("bot UpsertItem(api_env): %v", err)
	}

	// 2. Add os_password + ssh_key in Pebble Remote Desktop.
	osSummary, err := remoteDesktopVault.UpsertItem(vault.UpsertInput{
		Kind:         vault.KindSystemKey,
		Subkind:      vault.SubkindOSPassword,
		Title:        "Mac Mini sudo",
		Username:     "zippy",
		Password:     strPtr(osPassV1),
		TargetNodeID: "mac-mini",
	})
	if err != nil {
		t.Fatalf("rd UpsertItem(os_password): %v", err)
	}

	sshSummary, err := remoteDesktopVault.UpsertItem(vault.UpsertInput{
		Kind:        vault.KindSSHKey,
		Title:       "Prod Bastion",
		SSHHost:     "bastion.example.com",
		Username:    "ops",
		GenerateSSH: true,
	})
	if err != nil {
		t.Fatalf("rd UpsertItem(ssh_key): %v", err)
	}

	// 3. Run SyncVaults between Pebble Remote Desktop (local) and Pebble-Bot (remote).
	stats, err := SyncVaults(ctx, remoteDesktopVault, pebbleBotVault)
	if err != nil {
		t.Fatalf("SyncVaults initial: %v", err)
	}
	if stats.LocalKeysImported == 0 || stats.RemoteKeysImported == 0 {
		t.Fatalf("expected PQC key grants exchanged in both directions, got %+v", stats)
	}
	if stats.LocalItemsMerged < 2 || stats.RemoteItemsMerged < 2 {
		t.Fatalf("expected items merged in both directions, got %+v", stats)
	}

	// 4. Verify BOTH vaults converge with identical decrypted secrets + valid TOTP codes.
	botLogin, err := pebbleBotVault.RevealItem(loginSummary.ID)
	if err != nil {
		t.Fatalf("bot RevealItem(login): %v", err)
	}
	rdLogin, err := remoteDesktopVault.RevealItem(loginSummary.ID)
	if err != nil {
		t.Fatalf("rd RevealItem(login): %v", err)
	}
	if botLogin.Secret.Password != loginPassV1 || rdLogin.Secret.Password != loginPassV1 {
		t.Fatalf("login password mismatch: bot=%q rd=%q", botLogin.Secret.Password, rdLogin.Secret.Password)
	}
	if botLogin.Secret.TOTPSecret != totpSecret || rdLogin.Secret.TOTPSecret != totpSecret {
		t.Fatalf("TOTP secret mismatch: bot=%q rd=%q", botLogin.Secret.TOTPSecret, rdLogin.Secret.TOTPSecret)
	}
	if len(botLogin.TOTPCode) != 6 || len(rdLogin.TOTPCode) != 6 {
		t.Fatalf("expected valid 6-digit TOTP codes, got bot=%q rd=%q", botLogin.TOTPCode, rdLogin.TOTPCode)
	}
	// Verify TOTP code matches independent RFC 6238 generation at the same instant.
	expectedCode, _, err := vault.GenerateTOTP(totpSecret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateTOTP: %v", err)
	}
	if rdLogin.TOTPCode != expectedCode && botLogin.TOTPCode != expectedCode {
		t.Fatalf("expected TOTP code to match RFC 6238 %q, got bot=%q rd=%q", expectedCode, botLogin.TOTPCode, rdLogin.TOTPCode)
	}

	botOS, err := pebbleBotVault.RevealItem(osSummary.ID)
	if err != nil {
		t.Fatalf("bot RevealItem(os_password): %v", err)
	}
	rdOS, err := remoteDesktopVault.RevealItem(osSummary.ID)
	if err != nil {
		t.Fatalf("rd RevealItem(os_password): %v", err)
	}
	if botOS.Secret.Password != osPassV1 || rdOS.Secret.Password != osPassV1 {
		t.Fatalf("os_password mismatch: bot=%q rd=%q", botOS.Secret.Password, rdOS.Secret.Password)
	}

	rdEnv, err := remoteDesktopVault.RevealItem(envSummary.ID)
	if err != nil {
		t.Fatalf("rd RevealItem(api_env): %v", err)
	}
	if rdEnv.Secret.Env["OPENAI_API_KEY"] != apiTokenSecret {
		t.Fatalf("api_env mismatch: got %q", rdEnv.Secret.Env["OPENAI_API_KEY"])
	}

	botSSH, err := pebbleBotVault.RevealItem(sshSummary.ID)
	if err != nil {
		t.Fatalf("bot RevealItem(ssh_key): %v", err)
	}
	rdSSH, err := remoteDesktopVault.RevealItem(sshSummary.ID)
	if err != nil {
		t.Fatalf("rd RevealItem(ssh_key): %v", err)
	}
	if botSSH.Secret.PrivateKey == "" || botSSH.Secret.PrivateKey != rdSSH.Secret.PrivateKey {
		t.Fatalf("ssh_key private key mismatch after sync")
	}

	// 5. Test LWW updates in both directions.
	time.Sleep(5 * time.Millisecond)

	if _, err := remoteDesktopVault.UpsertItem(vault.UpsertInput{
		ID:       loginSummary.ID,
		Password: strPtr(loginPassV2),
	}); err != nil {
		t.Fatalf("rd LWW update login: %v", err)
	}
	if _, err := pebbleBotVault.UpsertItem(vault.UpsertInput{
		ID:       osSummary.ID,
		Password: strPtr(osPassV2),
	}); err != nil {
		t.Fatalf("bot LWW update os_password: %v", err)
	}

	lwwStats, err := SyncVaults(ctx, remoteDesktopVault, pebbleBotVault)
	if err != nil {
		t.Fatalf("SyncVaults LWW: %v", err)
	}
	if lwwStats.LocalItemsMerged < 1 || lwwStats.RemoteItemsMerged < 1 {
		t.Fatalf("expected LWW updates merged on both sides, got %+v", lwwStats)
	}

	botLoginAfter, err := pebbleBotVault.RevealItem(loginSummary.ID)
	if err != nil {
		t.Fatalf("bot RevealItem(login after LWW): %v", err)
	}
	rdLoginAfter, err := remoteDesktopVault.RevealItem(loginSummary.ID)
	if err != nil {
		t.Fatalf("rd RevealItem(login after LWW): %v", err)
	}
	if botLoginAfter.Secret.Password != loginPassV2 || rdLoginAfter.Secret.Password != loginPassV2 {
		t.Fatalf("LWW login convergence failed: bot=%q rd=%q", botLoginAfter.Secret.Password, rdLoginAfter.Secret.Password)
	}

	botOSAfter, err := pebbleBotVault.RevealItem(osSummary.ID)
	if err != nil {
		t.Fatalf("bot RevealItem(os after LWW): %v", err)
	}
	rdOSAfter, err := remoteDesktopVault.RevealItem(osSummary.ID)
	if err != nil {
		t.Fatalf("rd RevealItem(os after LWW): %v", err)
	}
	if botOSAfter.Secret.Password != osPassV2 || rdOSAfter.Secret.Password != osPassV2 {
		t.Fatalf("LWW os_password convergence failed: bot=%q rd=%q", botOSAfter.Secret.Password, rdOSAfter.Secret.Password)
	}
}

func TestSyncWithPebbleArchiveAndPeriodicSync(t *testing.T) {
	// Run sequentially so concurrent Argon2id (64MiB x 4 threads) tests do not contend under -race.
	ctx := context.Background()
	archivePath := filepath.Join(t.TempDir(), DefaultSharedArchiveName)
	const passphrase = "test-shared-archive-passphrase"

	botVault := newTestVaultService(t, t.TempDir(), "bot-host", nil, nil)
	rdVault := newTestVaultService(t, t.TempDir(), "rd-host", nil, nil)

	loginItem, err := botVault.UpsertItem(vault.UpsertInput{
		Kind:       vault.KindWebsiteLogin,
		Title:      "Cloudflare",
		URL:        "https://dash.cloudflare.com",
		Username:   "ops@example.com",
		Password:   strPtr("cf-pass-1"),
		TOTPSecret: strPtr("JBSWY3DPEHPK3PXP"),
	})
	if err != nil {
		t.Fatalf("bot UpsertItem: %v", err)
	}
	osItem, err := rdVault.UpsertItem(vault.UpsertInput{
		Kind:     vault.KindSystemKey,
		Subkind:  vault.SubkindOSPassword,
		Title:    "Workstation sudo",
		Username: "zippy",
		Password: strPtr("sudo-pass-1"),
	})
	if err != nil {
		t.Fatalf("rd UpsertItem: %v", err)
	}

	// Bot initializes the shared encrypted archive.
	s1, err := SyncWithPebbleArchive(ctx, botVault, archivePath, passphrase)
	if err != nil {
		t.Fatalf("bot SyncWithPebbleArchive: %v", err)
	}
	if !s1.ArchiveUpdated || s1.PushedItems != 1 {
		t.Fatalf("expected archive created with 1 pushed item, got %+v", s1)
	}

	// Remote Desktop pulls bot's item and pushes its own item into the archive.
	s2, err := SyncWithPebbleArchive(ctx, rdVault, archivePath, passphrase)
	if err != nil {
		t.Fatalf("rd SyncWithPebbleArchive: %v", err)
	}
	if s2.PulledItems != 1 || s2.PushedItems != 1 || !s2.ArchiveUpdated {
		t.Fatalf("expected rd pull=1 push=1 archiveUpdated=true, got %+v", s2)
	}

	// Start periodic background sync on botVault to pull Remote Desktop's item automatically.
	syncCtx, cancel := context.WithCancel(ctx)
	var syncCallbacks atomic.Int32
	syncedCh := make(chan struct{}, 1)
	done, err := StartPeriodicArchiveSync(syncCtx, ArchiveSyncOptions{
		Vault:       botVault,
		ArchivePath: archivePath,
		Passphrase:  passphrase,
		Interval:    20 * time.Millisecond,
		OnSync: func(_ VaultSyncStats, sErr error) {
			if sErr == nil {
				syncCallbacks.Add(1)
				select {
				case syncedCh <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("StartPeriodicArchiveSync: %v", err)
	}

	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-syncedCh:
			if _, rErr := botVault.RevealItem(osItem.ID); rErr == nil {
				goto synced
			}
		case <-deadline.C:
			t.Fatal("timed out waiting for periodic archive sync to pull osItem")
		}
	}
synced:
	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("periodic archive sync goroutine did not exit after cancel")
	}

	botOS, err := botVault.RevealItem(osItem.ID)
	if err != nil {
		t.Fatalf("bot RevealItem(osItem) after periodic sync: %v", err)
	}
	if botOS.Secret.Password != "sudo-pass-1" {
		t.Fatalf("expected bot os password %q, got %q", "sudo-pass-1", botOS.Secret.Password)
	}

	rdLogin, err := rdVault.RevealItem(loginItem.ID)
	if err != nil {
		t.Fatalf("rd RevealItem(loginItem) after archive sync: %v", err)
	}
	if rdLogin.Secret.Password != "cf-pass-1" || len(rdLogin.TOTPCode) != 6 {
		t.Fatalf("unexpected rd login secret/totp after archive sync: pass=%q totpLen=%d", rdLogin.Secret.Password, len(rdLogin.TOTPCode))
	}
}
