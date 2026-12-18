package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/paths"
	"github.com/jarvisluk/pebble-kit/vault"
)

type archiveSyncCacheKey struct {
	local *vault.Service
	path  string
}

type archiveSyncCacheEntry struct {
	archiveModNano int64
	archiveSize    int64
	passphraseHash [32]byte
	localCount     int
	localDigest    uint64
}

const maxArchiveSyncCacheEntries = 32

var (
	archiveSyncMu    sync.Mutex
	archiveSyncCache map[archiveSyncCacheKey]archiveSyncCacheEntry
)

const (
	// DefaultSharedArchiveName is the standard filename for an encrypted
	// cross-process Pebble vault archive stored under ~/.pebble/.
	DefaultSharedArchiveName = "shared-vault.pebble-vault"

	// DefaultArchiveSyncInterval is the default polling interval for
	// StartPeriodicArchiveSync when no interval is specified.
	DefaultArchiveSyncInterval = 30 * time.Second
)

// LocalPebbleInfo describes same-device Pebble-Bot directories and files
// discovered by DiscoverLocalPebble. It never contains secret values or tokens.
type LocalPebbleInfo struct {
	HomeDir           string
	PebbleDir         string
	HasPebbleDir      bool
	AgentTokenPath    string
	HasAgentToken     bool
	BotHubVaultDir    string
	HasBotHubVaultDir bool
	MeshIdentityPath  string
	HasMeshIdentity   bool
	SharedArchivePath string
	HasSharedArchive  bool
	PreferredStateDir string
	Detected          bool
}

// VaultSyncStats summarizes the outcome of a Vault synchronization pass.
// It contains counts and status flags only — never plaintext credentials.
type VaultSyncStats struct {
	LocalKeysImported  int
	RemoteKeysImported int
	LocalItemsMerged   int
	RemoteItemsMerged  int
	PulledItems        int
	PushedItems        int
	ArchiveUpdated     bool
}

// ArchiveSyncOptions configures StartPeriodicArchiveSync.
type ArchiveSyncOptions struct {
	Vault       *vault.Service
	ArchivePath string
	Passphrase  string
	Interval    time.Duration
	OnSync      func(stats VaultSyncStats, err error)
}

// DiscoverLocalPebble probes standard same-device Pebble-Bot local paths
// (~/.pebble/, ~/.pebble/agent-vault.token, ~/codespace/bot-hub/state/vault/)
// without failing if any path is absent.
func DiscoverLocalPebble(homeDir string) LocalPebbleInfo {
	home := strings.TrimSpace(homeDir)
	useDefaultPaths := home == ""
	if useDefaultPaths {
		if h, err := os.UserHomeDir(); err == nil {
			home = strings.TrimSpace(h)
		}
	}

	info := LocalPebbleInfo{HomeDir: home}
	if home == "" {
		return info
	}

	var (
		pebbleDir        string
		agentToken       string
		siblingBuf       [4]string
		siblingStateDirs = siblingBuf[:0]
	)
	if useDefaultPaths {
		pebbleDir = paths.PebbleDataDir()
		agentToken = paths.AgentVaultTokenPath()
		cleanPebble := filepath.Clean(pebbleDir)
		for _, d := range paths.CandidateSiblingDirs(paths.AppPebbleRemoteDesktop) {
			if filepath.Clean(d) == cleanPebble {
				continue
			}
			siblingStateDirs = append(siblingStateDirs, filepath.Join(d, "state"))
		}
	} else {
		pebbleDir = filepath.Join(home, ".pebble")
		agentToken = filepath.Join(pebbleDir, "agent-vault.token")
		siblingStateDirs = append(siblingStateDirs,
			filepath.Join(home, "Library", "Application Support", "Pebble", "state"),
			filepath.Join(home, "Library", "Application Support", "bot-hub", "state"),
		)
	}
	sharedArchive := filepath.Join(pebbleDir, DefaultSharedArchiveName)
	botHubStateDir := filepath.Join(home, "codespace", "bot-hub", "state")

	botHubVaultDir := filepath.Join(botHubStateDir, "vault")
	hasBotHubVaultDir := false
	for _, sd := range siblingStateDirs {
		cand := filepath.Join(sd, "vault")
		if dirExists(cand) {
			botHubVaultDir = cand
			hasBotHubVaultDir = true
			break
		}
	}
	if !hasBotHubVaultDir && dirExists(botHubVaultDir) {
		hasBotHubVaultDir = true
	}

	info.PebbleDir = pebbleDir
	info.HasPebbleDir = dirExists(pebbleDir)

	info.AgentTokenPath = agentToken
	info.SharedArchivePath = sharedArchive
	if info.HasPebbleDir {
		info.HasAgentToken = fileExists(agentToken)
		info.HasSharedArchive = fileExists(sharedArchive)
	}

	info.BotHubVaultDir = botHubVaultDir
	info.HasBotHubVaultDir = hasBotHubVaultDir

	// Probe standard locations for an existing Pebble-Bot Mesh identity using
	// authority-scored canonical directory resolution so active Pebble/bot-hub
	// directories always win over empty stubs.
	var canonicalRoots []string
	if useDefaultPaths {
		canonicalRoots = paths.DefaultPebbleCandidateDirs(filepath.Join(home, "codespace", "bot-hub"))
	} else {
		canonicalRoots = []string{
			pebbleDir,
			filepath.Join(home, "Library", "Application Support", "Pebble"),
			filepath.Join(home, "Library", "Application Support", "bot-hub"),
			filepath.Join(home, "codespace", "bot-hub"),
		}
	}
	canonicalRes := paths.ResolveCanonicalPebbleDirFromCandidates(canonicalRoots)
	for _, cand := range canonicalRes.Candidates {
		if cand.HasIdentity && cand.IdentityPath != "" && fileExists(cand.IdentityPath) {
			info.MeshIdentityPath = cand.IdentityPath
			info.HasMeshIdentity = true
			break
		}
	}
	if !info.HasMeshIdentity {
		for _, sd := range siblingStateDirs {
			cand := mesh.IdentityPath(sd)
			if fileExists(cand) {
				info.MeshIdentityPath = cand
				info.HasMeshIdentity = true
				break
			}
		}
	}
	if !info.HasMeshIdentity {
		var extraBuf [3]string
		extra := extraBuf[:0]
		if info.HasPebbleDir {
			extra = append(extra, mesh.IdentityPath(pebbleDir))
		}
		extra = append(extra, mesh.IdentityPath(botHubStateDir))
		if info.HasBotHubVaultDir {
			extra = append(extra, mesh.IdentityPath(botHubVaultDir))
		}
		for _, cand := range extra {
			if fileExists(cand) {
				info.MeshIdentityPath = cand
				info.HasMeshIdentity = true
				break
			}
		}
	}

	switch {
	case info.HasMeshIdentity:
		info.PreferredStateDir = filepath.Dir(info.MeshIdentityPath)
	case canonicalRes.CanonicalStateDir != "" && dirExists(canonicalRes.CanonicalStateDir):
		info.PreferredStateDir = canonicalRes.CanonicalStateDir
	case info.HasPebbleDir:
		info.PreferredStateDir = pebbleDir
	case info.HasBotHubVaultDir:
		info.PreferredStateDir = botHubVaultDir
	}

	info.Detected = info.HasPebbleDir || info.HasAgentToken || info.HasBotHubVaultDir || info.HasMeshIdentity || info.HasSharedArchive
	return info
}

// SharedIdentityPath resolves the Mesh identity file path. When sharedPebbleDir
// is non-empty, it resolves inside sharedPebbleDir so Pebble-Bot and Pebble
// Remote Desktop can share one cryptographic Mesh identity; otherwise it falls
// back to dataDir so they operate as distinct paired peers.
func SharedIdentityPath(dataDir, sharedPebbleDir string) string {
	dir := strings.TrimSpace(sharedPebbleDir)
	if dir == "" {
		dir = strings.TrimSpace(dataDir)
	}
	if dir == "" {
		return mesh.DefaultIdentityFile
	}
	cleaned := filepath.Clean(dir)
	if filepath.Base(cleaned) == mesh.DefaultIdentityFile {
		return cleaned
	}
	return mesh.IdentityPath(cleaned)
}

// LoadOrCreateIdentityAt loads or creates a post-quantum Mesh identity at the
// exact file path returned by SharedIdentityPath.
func LoadOrCreateIdentityAt(identityPath string) (*mesh.Identity, error) {
	p := strings.TrimSpace(identityPath)
	if p == "" {
		return nil, errors.New("bridge: identity path is required")
	}
	cleaned := filepath.Clean(p)
	if filepath.Base(cleaned) == mesh.DefaultIdentityFile {
		return mesh.LoadOrCreateIdentity(filepath.Dir(cleaned))
	}
	id, err := mesh.LoadIdentity(cleaned)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	id, err = mesh.GenerateIdentity()
	if err != nil {
		return nil, err
	}
	if err := mesh.SaveIdentity(cleaned, id); err != nil {
		return nil, err
	}
	return id, nil
}

// SyncVaults performs a bidirectional post-quantum Vault sync between two
// vault.Service instances using pebble-kit/vault's BuildSyncBundle and
// ApplySyncBundle APIs (X25519 + ML-KEM-1024 key grants and LWW record merge).
// Plaintext secrets are never inspected or logged during synchronization.
func SyncVaults(ctx context.Context, local *vault.Service, remote *vault.Service) (VaultSyncStats, error) {
	var stats VaultSyncStats
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	if local == nil || remote == nil {
		return stats, errors.New("bridge: both local and remote vault services are required")
	}
	if local == remote {
		return stats, nil
	}

	// Step 1: Discover local peer metadata & KEM public key via BuildSyncBundle.
	localMeta, err := local.BuildSyncBundle("", nil, "", nil)
	if err != nil {
		return stats, fmt.Errorf("bridge: build local sync metadata: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}

	// Step 2: Pull remote records + PQC key grants encrypted to local's KEM key.
	localKEM := localMeta.KEMPublic.KEMPublic
	remoteBundle, err := remote.BuildSyncBundle("", &localKEM, localMeta.PeerID, localMeta.KeyIDs)
	if err != nil {
		return stats, fmt.Errorf("bridge: build remote sync bundle: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}

	localKeys, localMerged, err := local.ApplySyncBundle(remoteBundle)
	if err != nil {
		return stats, fmt.Errorf("bridge: apply remote sync bundle to local: %w", err)
	}
	stats.LocalKeysImported = localKeys
	stats.LocalItemsMerged = localMerged
	stats.PulledItems = localMerged

	if err := ctx.Err(); err != nil {
		return stats, err
	}

	// Step 3: Push local records + PQC key grants encrypted to remote's KEM key.
	remoteKEM := remoteBundle.KEMPublic.KEMPublic
	localBundle, err := local.BuildSyncBundle("", &remoteKEM, remoteBundle.PeerID, remoteBundle.KeyIDs)
	if err != nil {
		return stats, fmt.Errorf("bridge: build local sync bundle: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}

	remoteKeys, remoteMerged, err := remote.ApplySyncBundle(localBundle)
	if err != nil {
		return stats, fmt.Errorf("bridge: apply local sync bundle to remote: %w", err)
	}
	stats.RemoteKeysImported = remoteKeys
	stats.RemoteItemsMerged = remoteMerged
	stats.PushedItems = remoteMerged

	return stats, nil
}

// SyncWithPebbleArchive bidirectionally synchronizes local with an encrypted
// .pebble-vault archive at archivePath using LWW timestamp comparison.
// If passphrase is non-empty, passphrase mode (Argon2id + XChaCha20-Poly1305)
// is used; otherwise cluster_kem mode (X25519 + ML-KEM-1024) is used.
func SyncWithPebbleArchive(ctx context.Context, local *vault.Service, archivePath string, passphrase string) (VaultSyncStats, error) {
	var stats VaultSyncStats
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	if local == nil {
		return stats, errors.New("bridge: local vault service is required")
	}
	targetPath := strings.TrimSpace(archivePath)
	if targetPath == "" {
		return stats, errors.New("bridge: archive path is required")
	}

	cleanPath := filepath.Clean(targetPath)
	passHash := sha256.Sum256([]byte(passphrase))
	archMod, archSize, archOK := fileStamp(cleanPath)

	var (
		localItems  []vault.ItemSummary
		localCount  int
		localDigest uint64
		listedLocal bool
	)
	if archOK {
		archiveSyncMu.Lock()
		cached, hasCached := archiveSyncCache[archiveSyncCacheKey{local: local, path: cleanPath}]
		archiveSyncMu.Unlock()

		if hasCached &&
			cached.archiveModNano == archMod.UnixNano() &&
			cached.archiveSize == archSize &&
			cached.passphraseHash == passHash {
			var listErr error
			localItems, listErr = local.ListItems("", "", "")
			if listErr != nil {
				return stats, fmt.Errorf("bridge: list local vault items: %w", listErr)
			}
			listedLocal = true
			localCount, localDigest = computeVaultItemsDigest(localItems)
			if localCount == cached.localCount && localDigest == cached.localDigest {
				return stats, nil
			}
		}
	}

	var archiveEntries []vault.ArchiveEntry
	archiveExists := false

	raw, err := os.ReadFile(cleanPath)
	if err == nil {
		if len(bytes.TrimSpace(raw)) > 0 {
			payload, openErr := vault.OpenArchive(raw, passphrase, local.Keyring())
			if openErr != nil {
				return stats, fmt.Errorf("bridge: open pebble archive: %w", openErr)
			}
			archiveEntries = payload.Items
			archiveExists = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return stats, fmt.Errorf("bridge: read pebble archive: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return stats, err
	}

	if !listedLocal {
		localItems, err = local.ListItems("", "", "")
		if err != nil {
			return stats, fmt.Errorf("bridge: list local vault items: %w", err)
		}
		localCount, localDigest = computeVaultItemsDigest(localItems)
	}

	localByID := make(map[string]vault.ItemSummary, len(localItems))
	localByDedup := make(map[string]vault.ItemSummary, len(localItems))
	localDedupKeys := make([]string, len(localItems))
	for i, it := range localItems {
		localByID[it.ID] = it
		dk := vault.NaturalDedupKey(it.Kind, it.Subkind, it.Hosts, it.Username, it.EnvKeys, it.SSHFingerprint, it.TargetNodeID, it.Title)
		localDedupKeys[i] = dk
		localByDedup[dk] = it
	}

	archiveByID := make(map[string]vault.ArchiveEntry, len(archiveEntries))
	archiveByDedup := make(map[string]vault.ArchiveEntry, len(archiveEntries))
	archiveDedupKeys := make([]string, len(archiveEntries))
	for i, entry := range archiveEntries {
		if entry.ID != "" {
			archiveByID[entry.ID] = entry
		}
		dk := archiveEntryDedupKey(entry)
		archiveDedupKeys[i] = dk
		archiveByDedup[dk] = entry
	}

	// Step 1: Pull entries from archive that are missing locally or newer (LWW).
	for i, entry := range archiveEntries {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		dk := archiveDedupKeys[i]
		existing, found := localByID[entry.ID]
		if !found {
			existing, found = localByDedup[dk]
		}

		if found && !isTimestampNewer(entry.UpdatedAt, existing.UpdatedAt) {
			continue
		}

		targetID := strings.TrimSpace(entry.ID)
		if found {
			targetID = existing.ID
		}
		upIn := archiveEntryToUpsertInput(targetID, entry)
		updated, uErr := local.UpsertItem(upIn)
		if uErr != nil {
			return stats, fmt.Errorf("bridge: merge archive item %q: %w", entry.Title, uErr)
		}
		localByID[updated.ID] = updated
		localByDedup[vault.NaturalDedupKey(updated.Kind, updated.Subkind, updated.Hosts, updated.Username, updated.EnvKeys, updated.SSHFingerprint, updated.TargetNodeID, updated.Title)] = updated
		stats.PulledItems++
		stats.LocalItemsMerged++
	}

	// Step 2: Check whether local has items missing from or newer than the archive.
	for i, it := range localItems {
		dk := localDedupKeys[i]
		archEntry, found := archiveByID[it.ID]
		if !found {
			archEntry, found = archiveByDedup[dk]
		}
		if !found || isTimestampNewer(it.UpdatedAt, archEntry.UpdatedAt) {
			stats.PushedItems++
		}
	}

	if err := ctx.Err(); err != nil {
		return stats, err
	}

	// Step 3: Write updated encrypted archive if it did not exist or local has newer data.
	if !archiveExists || stats.PushedItems > 0 {
		mode := vault.ExportModeClusterKEM
		if strings.TrimSpace(passphrase) != "" {
			mode = vault.ExportModePassphrase
		}
		expRes, expErr := local.Export(vault.ExportRequest{
			Format:     vault.ExportFormatVault,
			Mode:       mode,
			Passphrase: passphrase,
		})
		if expErr != nil {
			return stats, fmt.Errorf("bridge: export pebble archive: %w", expErr)
		}
		if err := writeFileAtomic(cleanPath, []byte(expRes.Content), 0o600); err != nil {
			return stats, fmt.Errorf("bridge: write pebble archive: %w", err)
		}
		stats.ArchiveUpdated = true
	}

	if stats.ArchiveUpdated || !archOK {
		archMod, archSize, archOK = fileStamp(cleanPath)
	}
	if archOK {
		postCount, postDigest := localCount, localDigest
		if stats.PulledItems > 0 {
			if updatedItems, lErr := local.ListItems("", "", ""); lErr == nil {
				postCount, postDigest = computeVaultItemsDigest(updatedItems)
			}
		}
		archiveSyncMu.Lock()
		if archiveSyncCache == nil {
			archiveSyncCache = make(map[archiveSyncCacheKey]archiveSyncCacheEntry, 8)
		} else if len(archiveSyncCache) >= maxArchiveSyncCacheEntries {
			clear(archiveSyncCache)
		}
		archiveSyncCache[archiveSyncCacheKey{local: local, path: cleanPath}] = archiveSyncCacheEntry{
			archiveModNano: archMod.UnixNano(),
			archiveSize:    archSize,
			passphraseHash: passHash,
			localCount:     postCount,
			localDigest:    postDigest,
		}
		archiveSyncMu.Unlock()
	}

	return stats, nil
}

// StartPeriodicArchiveSync starts a lightweight background syncer that keeps
// opts.Vault synchronized with opts.ArchivePath until ctx is canceled.
// It returns a done channel that closes when the background goroutine exits.
func StartPeriodicArchiveSync(ctx context.Context, opts ArchiveSyncOptions) (<-chan struct{}, error) {
	if opts.Vault == nil {
		return nil, errors.New("bridge: vault service is required for periodic archive sync")
	}
	archivePath := strings.TrimSpace(opts.ArchivePath)
	if archivePath == "" {
		return nil, errors.New("bridge: archive path is required for periodic archive sync")
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultArchiveSyncInterval
	}

	done := make(chan struct{})
	go func() {
		defer close(done)

		var (
			hasSynced       bool
			lastArchMod     time.Time
			lastArchSize    int64
			lastLocalCount  int
			lastLocalDigest uint64
		)

		runOnce := func() {
			archMod, archSize, archOK := fileStamp(archivePath)
			localCount, localDigest, localOK := localVaultDigest(opts.Vault)

			// Skip expensive Argon2id / KEM archive sync when neither side changed.
			if hasSynced && archOK && localOK &&
				archMod.Equal(lastArchMod) && archSize == lastArchSize &&
				localCount == lastLocalCount && localDigest == lastLocalDigest {
				return
			}

			stats, err := SyncWithPebbleArchive(ctx, opts.Vault, archivePath, opts.Passphrase)
			if err == nil {
				hasSynced = true
				lastArchMod, lastArchSize, _ = fileStamp(archivePath)
				lastLocalCount, lastLocalDigest, _ = localVaultDigest(opts.Vault)
			}
			if opts.OnSync != nil {
				opts.OnSync(stats, err)
			}
		}

		if ctx.Err() == nil {
			runOnce()
		}

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runOnce()
			}
		}
	}()

	return done, nil
}

func archiveEntryDedupKey(e vault.ArchiveEntry) string {
	var envKeys []string
	for k := range e.Secret.Env {
		envKeys = append(envKeys, k)
	}
	sort.Strings(envKeys)
	hosts := vault.NormalizeHosts(e.URL, e.Hosts)
	return vault.NaturalDedupKey(e.Kind, e.Subkind, hosts, e.Username, envKeys, e.SSHFingerprint, e.TargetNodeID, e.Title)
}

func archiveEntryToUpsertInput(targetID string, e vault.ArchiveEntry) vault.UpsertInput {
	pw := e.Secret.Password
	priv := e.Secret.PrivateKey
	pp := e.Secret.Passphrase
	totp := e.Secret.TOTPSecret
	note := e.Secret.Note
	aa := e.AutoApprove

	in := vault.UpsertInput{
		ID:           targetID,
		Kind:         e.Kind,
		Subkind:      e.Subkind,
		Title:        e.Title,
		URL:          e.URL,
		Hosts:        e.Hosts,
		Username:     e.Username,
		Env:          e.Secret.Env,
		SSHHost:      e.SSHHost,
		SSHPort:      e.SSHPort,
		CustomFields: e.Secret.CustomFields,
		Note:         &note,
		TargetNodeID: e.TargetNodeID,
		Tags:         e.Tags,
		AutoApprove:  &aa,
		AllowedBots:  e.AllowedBots,
	}
	switch e.Kind {
	case vault.KindWebsiteLogin:
		in.Password = &pw
		in.TOTPSecret = &totp
	case vault.KindSSHKey:
		in.PrivateKey = &priv
		in.Passphrase = &pp
	case vault.KindSystemKey:
		if e.Subkind == vault.SubkindOSPassword || len(e.Secret.Env) == 0 {
			in.Password = &pw
		}
	default:
		in.Password = &pw
	}
	return in
}

var rfc3339DaysInMonth = [13]byte{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

func isValidRFC3339UTCSecond(s string) bool {
	if len(s) != 20 || s[4] != '-' || s[7] != '-' || s[10] != 'T' || s[13] != ':' || s[16] != ':' || s[19] != 'Z' {
		return false
	}
	for _, i := range [14]int{0, 1, 2, 3, 5, 6, 8, 9, 11, 12, 14, 15, 17, 18} {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	month := (s[5]-'0')*10 + (s[6] - '0')
	if month < 1 || month > 12 {
		return false
	}
	day := (s[8]-'0')*10 + (s[9] - '0')
	if day < 1 || day > rfc3339DaysInMonth[month] {
		return false
	}
	hour := (s[11]-'0')*10 + (s[12] - '0')
	min := (s[14]-'0')*10 + (s[15] - '0')
	sec := (s[17]-'0')*10 + (s[18] - '0')
	return hour <= 23 && min <= 59 && sec <= 59
}

func isTimestampNewer(candidate, current string) bool {
	c := trimASCIIWhitespaceBridge(candidate)
	cur := trimASCIIWhitespaceBridge(current)
	if c == cur {
		return false
	}
	if isValidRFC3339UTCSecond(c) && isValidRFC3339UTCSecond(cur) {
		return c > cur
	}
	ct, cErr := time.Parse(time.RFC3339Nano, c)
	if cErr != nil {
		return false
	}
	lt, lErr := time.Parse(time.RFC3339Nano, cur)
	if lErr != nil {
		return true
	}
	return ct.After(lt)
}

func fnv1aString(h uint64, s string) uint64 {
	const prime = 1099511628211
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime
	}
	return h
}

func computeVaultItemsDigest(items []vault.ItemSummary) (int, uint64) {
	const offset = 14695981039346656037
	const prime = 1099511628211
	var xorSum, addSum uint64
	for i := range items {
		h := uint64(offset)
		h = fnv1aString(h, items[i].ID)
		h = (h ^ 0) * prime
		h = fnv1aString(h, items[i].UpdatedAt)
		h = (h ^ 0) * prime
		h = fnv1aString(h, items[i].Title)
		xorSum ^= h
		addSum += h
	}
	return len(items), xorSum ^ (addSum * prime)
}

func localVaultDigest(svc *vault.Service) (int, uint64, bool) {
	if svc == nil {
		return 0, 0, false
	}
	items, err := svc.ListItems("", "", "")
	if err != nil {
		return 0, 0, false
	}
	n, digest := computeVaultItemsDigest(items)
	return n, digest, true
}

func fileStamp(path string) (time.Time, int64, bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return time.Time{}, 0, false
	}
	return st.ModTime(), st.Size(), true
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pebble-vault-sync-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
