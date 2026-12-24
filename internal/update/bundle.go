package update

import (
	"archive/zip"
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	HeaderUpdateVersion = "X-Pebble-Update-Version"
	HeaderUpdateKind    = "X-Pebble-Update-Kind"
	HeaderUpdateFormat  = "X-Pebble-Update-Format"
	HeaderUpdateSHA256  = "X-Pebble-Update-SHA256"
	HeaderUpdateOS      = "X-Pebble-Update-OS"
	HeaderUpdateArch    = "X-Pebble-Update-Arch"
	HeaderUpdateSource  = "X-Pebble-Update-Source"

	ArtifactFormatRaw = "raw"
	ArtifactFormatZip = "zip"
	ArtifactFormatAPK = "apk"

	ArtifactKindBinary    = "binary"
	ArtifactKindAppBundle = "app_bundle"
	ArtifactKindAPK       = "apk"

	ArtifactSourceSelfBundle    = "self_bundle"
	ArtifactSourceRelayCache    = "relay_cache"
	ArtifactSourceRelayDownload = "relay_download"

	defaultRelayCacheMaxBytes int64 = 512 << 20 // 512 MiB
	relayCacheDirName               = "update-relay-cache"
	sha256SumsCacheTTL              = 10 * time.Minute
	chtimesRefreshInterval          = time.Minute
	relayArtifactFetchTimeout       = 5 * time.Minute
	sha256SumsFetchTimeout          = 20 * time.Second
)

type cachedFileMeta struct {
	size        int64
	modTimeNano atomic.Int64
	sha256      string
	filename    string
	touched     atomic.Int64
}

func newCachedFileMeta(size int64, modTime time.Time, sum, filename string, touched time.Time) *cachedFileMeta {
	m := &cachedFileMeta{
		size:     size,
		sha256:   sum,
		filename: filename,
	}
	m.modTimeNano.Store(modTime.UnixNano())
	m.touched.Store(touched.UnixNano())
	return m
}

type sha256SumsCacheEntry struct {
	sums      map[string]string
	expiresAt time.Time
}

type sumsFlightCall struct {
	done chan struct{}
	val  map[string]string
	err  error
}

var (
	artifactMetaMu    sync.RWMutex
	selfBundleCache   = make(map[string]*cachedFileMeta)
	relayArtifactMeta = make(map[string]*cachedFileMeta)

	sumsCacheMu sync.RWMutex
	sumsCache   = make(map[string]sha256SumsCacheEntry)
	sumsFlight  = struct {
		mu sync.Mutex
		m  map[string]*sumsFlightCall
	}{m: make(map[string]*sumsFlightCall)}
)

func (m *Manager) invalidateRelayIndex(cachePath string) {
	artifactMetaMu.Lock()
	delete(relayArtifactMeta, cachePath)
	artifactMetaMu.Unlock()
}

// PreparedArtifact represents a verified local file ready to stream over HTTP.
type PreparedArtifact struct {
	Path     string
	Filename string
	Version  string
	Kind     string
	Format   string
	SHA256   string
	OS       string
	Arch     string
	Source   string
	Size     int64
}

// SelfBundleRequest specifies what local running bundle the peer wants to fetch.
type SelfBundleRequest struct {
	OS         string
	Arch       string
	Kind       string
	TargetPath string
}

// ReleaseArtifactRequest specifies a heterogeneous release artifact to relay via cache.
type ReleaseArtifactRequest struct {
	Version string
	OS      string
	Arch    string
	Kind    string
}

// artifactFlight deduplicates concurrent artifact downloads per key.
type artifactFlight struct {
	mu sync.Mutex
	m  map[string]*artifactCall
}

type artifactCall struct {
	done chan struct{}
	val  *PreparedArtifact
	err  error
}

func (g *artifactFlight) Do(key string, fn func() (*PreparedArtifact, error)) (*PreparedArtifact, error) {
	return g.DoContext(context.Background(), key, fn)
}

func (g *artifactFlight) DoContext(ctx context.Context, key string, fn func() (*PreparedArtifact, error)) (*PreparedArtifact, error) {
	g.mu.Lock()
	if g.m == nil {
		g.m = make(map[string]*artifactCall)
	}
	if c, ok := g.m[key]; ok {
		g.mu.Unlock()
		select {
		case <-c.done:
			return c.val, c.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c := &artifactCall{done: make(chan struct{})}
	g.m[key] = c
	g.mu.Unlock()

	go func() {
		defer func() {
			g.mu.Lock()
			delete(g.m, key)
			g.mu.Unlock()
			close(c.done)
		}()
		c.val, c.err = fn()
	}()

	select {
	case <-c.done:
		return c.val, c.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *Manager) ensureRelayCacheClean(cacheDir string) {
	m.relayCleanupOnce.Do(func() {
		cleanupOrphanRelayTempFiles(cacheDir)
	})
}

func cleanupOrphanRelayTempFiles(cacheDir string) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".part") {
			_ = os.Remove(filepath.Join(cacheDir, name))
		}
	}
}

func (m *Manager) relayCacheDir() string {
	if strings.TrimSpace(m.stateDir) != "" {
		return filepath.Join(m.stateDir, relayCacheDirName)
	}
	return filepath.Join(os.TempDir(), "pebble-remote-desktop-"+relayCacheDirName)
}

func (m *Manager) effectiveRelayMaxBytes() int64 {
	if m.relayMaxBytes > 0 {
		return m.relayMaxBytes
	}
	return defaultRelayCacheMaxBytes
}

func (m *Manager) effectiveReleaseDownloadBase() string {
	if v := strings.TrimSpace(os.Getenv("PEBBLE_UPDATE_RELEASE_BASE")); v != "" {
		return strings.TrimRight(v, "/")
	}
	if v := strings.TrimSpace(m.releaseDownloadBase); v != "" {
		return strings.TrimRight(v, "/")
	}
	repo := m.checker.effectiveRepo()
	return fmt.Sprintf("%s/%s/releases/download", DefaultWebBase, repo)
}

func sanitizeArtifactToken(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 128 {
		return "", false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			continue
		}
		return "", false
	}
	if strings.Contains(s, "..") {
		return "", false
	}
	return s, true
}

func normalizeTargetOS(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "darwin", "macos", "mac":
		return "darwin", true
	case "linux":
		return "linux", true
	case "windows", "win":
		return "windows", true
	case "android":
		return "android", true
	default:
		return "", false
	}
}

func normalizeTargetArch(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "arm64", "aarch64", "arm64-v8a":
		return "arm64", true
	case "amd64", "x86_64", "x64":
		return "amd64", true
	case "universal":
		return "universal", true
	case "armeabi-v7a":
		return "armeabi-v7a", true
	default:
		return "", false
	}
}

func normalizeArtifactKind(raw, normOS string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		if normOS == "android" {
			return ArtifactKindAPK
		}
		return ArtifactKindBinary
	case "binary", "bin":
		return ArtifactKindBinary
	case "app_bundle", "app", "appbundle":
		return ArtifactKindAppBundle
	case "apk":
		return ArtifactKindAPK
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// PrepareSelfBundle packages or resolves the locally running executable (or macOS .app bundle zip)
// for same-OS/Arch peer updates.
func (m *Manager) PrepareSelfBundle(req SelfBundleRequest) (*PreparedArtifact, error) {
	wantOS := strings.TrimSpace(req.OS)
	if wantOS != "" {
		normOS, ok := normalizeTargetOS(wantOS)
		if !ok || normOS != runtime.GOOS {
			return nil, &CheckError{
				Code:    ErrCodeBundleIncompatible,
				Message: fmt.Sprintf("requested os %q is incompatible with host os %q", wantOS, runtime.GOOS),
			}
		}
	}
	wantArch := strings.TrimSpace(req.Arch)
	if wantArch != "" {
		normArch, ok := normalizeTargetArch(wantArch)
		if !ok || normArch != runtime.GOARCH {
			return nil, &CheckError{
				Code:    ErrCodeBundleIncompatible,
				Message: fmt.Sprintf("requested arch %q is incompatible with host arch %q", wantArch, runtime.GOARCH),
			}
		}
	}

	m.mu.Lock()
	target := m.installTarget
	ver := m.currentVersion
	m.mu.Unlock()

	if strings.TrimSpace(req.TargetPath) != "" {
		target = DetectInstallTarget(req.TargetPath)
	}
	if target.Path == "" {
		return nil, &CheckError{Code: ErrCodeUnsupported, Message: "unable to locate running executable for self-bundle"}
	}
	wantKind := strings.ToLower(strings.TrimSpace(req.Kind))
	if wantKind != "" && wantKind != "auto" {
		if wantKind == "app" || wantKind == "appbundle" {
			wantKind = ArtifactKindAppBundle
		}
		if wantKind != target.Kind {
			return nil, &CheckError{
				Code:    ErrCodeBundleIncompatible,
				Message: fmt.Sprintf("requested kind %q is incompatible with host install kind %q", req.Kind, target.Kind),
			}
		}
	}

	if target.Kind == InstallKindAppBundle {
		cacheDir := m.relayCacheDir()
		if err := os.MkdirAll(cacheDir, 0o700); err != nil {
			return nil, &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("create cache dir: %v", err), Err: err}
		}
		safeVer := strings.TrimPrefix(strings.TrimSpace(ver), "v")
		zipName := fmt.Sprintf("pebble-remote-desktop-%s-%s-%s.app.zip", safeVer, runtime.GOOS, runtime.GOARCH)
		zipPath := filepath.Join(cacheDir, zipName)

		art, err := m.relayFlight.Do("self|"+zipName, func() (*PreparedArtifact, error) {
			appInfo, statErr := os.Stat(target.Path)
			if statErr != nil {
				return nil, &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("stat app bundle: %v", statErr), Err: statErr}
			}
			needZip := true
			if zInfo, err := os.Stat(zipPath); err == nil && zInfo.Size() > 0 && !zInfo.ModTime().Before(appInfo.ModTime()) {
				needZip = false
			}
			if needZip {
				tmpPath := zipPath + ".part"
				if err := zipDirectory(target.Path, tmpPath); err != nil {
					_ = os.Remove(tmpPath)
					return nil, err
				}
				if err := os.Rename(tmpPath, zipPath); err != nil {
					_ = os.Remove(tmpPath)
					return nil, &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
				}
				artifactMetaMu.Lock()
				delete(selfBundleCache, zipPath)
				artifactMetaMu.Unlock()
			}
			zInfo, statZipErr := os.Stat(zipPath)
			if statZipErr != nil {
				return nil, &CheckError{Code: ErrCodeApplyFailed, Message: statZipErr.Error(), Err: statZipErr}
			}
			sum, size, err := cachedFileSHA256AndSize(zipPath, zInfo, zipPath+".sha256")
			if err != nil {
				return nil, err
			}
			return &PreparedArtifact{
				Path:     zipPath,
				Filename: zipName,
				Version:  ver,
				Kind:     ArtifactKindAppBundle,
				Format:   ArtifactFormatZip,
				SHA256:   sum,
				OS:       runtime.GOOS,
				Arch:     runtime.GOARCH,
				Source:   ArtifactSourceSelfBundle,
				Size:     size,
			}, nil
		})
		return art, err
	}

	// Raw running binary.
	info, err := os.Stat(target.Path)
	if err != nil {
		return nil, &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("stat binary: %v", err), Err: err}
	}
	if !info.Mode().IsRegular() {
		return nil, &CheckError{Code: ErrCodeBundleIncompatible, Message: "running install target is not a regular file"}
	}
	sidecarPath := ""
	if cacheDir := m.relayCacheDir(); cacheDir != "" {
		pathKey := sha256.Sum256([]byte(target.Path))
		sidecarPath = filepath.Join(cacheDir, "self-"+hex.EncodeToString(pathKey[:8])+".sha256")
	}
	sum, size, err := cachedFileSHA256AndSize(target.Path, info, sidecarPath)
	if err != nil {
		return nil, err
	}
	return &PreparedArtifact{
		Path:     target.Path,
		Filename: filepath.Base(target.Path),
		Version:  ver,
		Kind:     ArtifactKindBinary,
		Format:   ArtifactFormatRaw,
		SHA256:   sum,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Source:   ArtifactSourceSelfBundle,
		Size:     size,
	}, nil
}

// PrepareReleaseArtifact resolves, downloads, SHA-256 verifies, and LRU-caches a heterogeneous
// release artifact (darwin, linux, windows, android APKs) with singleflight deduplication.
func (m *Manager) PrepareReleaseArtifact(ctx context.Context, req ReleaseArtifactRequest) (*PreparedArtifact, error) {
	rawVer := strings.TrimPrefix(strings.TrimSpace(req.Version), "v")
	if rawVer == "" {
		return nil, &CheckError{Code: ErrCodeInvalidResponse, Message: "version query parameter is required"}
	}
	cleanVer, ok := sanitizeArtifactToken(rawVer)
	if !ok {
		return nil, &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("invalid version %q", req.Version)}
	}
	normOS, ok := normalizeTargetOS(req.OS)
	if !ok {
		return nil, &CheckError{Code: ErrCodeBundleIncompatible, Message: fmt.Sprintf("unsupported os %q (expected darwin, linux, windows, or android)", req.OS)}
	}
	normArch, ok := normalizeTargetArch(req.Arch)
	if !ok {
		return nil, &CheckError{Code: ErrCodeBundleIncompatible, Message: fmt.Sprintf("unsupported arch %q", req.Arch)}
	}
	kind := normalizeArtifactKind(req.Kind, normOS)
	if kind != ArtifactKindBinary && kind != ArtifactKindAppBundle && kind != ArtifactKindAPK {
		return nil, &CheckError{Code: ErrCodeBundleIncompatible, Message: fmt.Sprintf("unsupported artifact kind %q", req.Kind)}
	}
	if normOS == "android" && kind != ArtifactKindAPK {
		kind = ArtifactKindAPK
	}

	format := ArtifactFormatRaw
	ext := ""
	switch kind {
	case ArtifactKindAppBundle:
		format = ArtifactFormatZip
		ext = ".app.zip"
	case ArtifactKindAPK:
		format = ArtifactFormatAPK
		ext = ".apk"
	default:
		if normOS == "windows" {
			ext = ".exe"
		}
	}

	cacheKey := fmt.Sprintf("%s-%s-%s-%s%s", cleanVer, normOS, normArch, kind, ext)
	cacheDir := m.relayCacheDir()
	m.ensureRelayCacheClean(cacheDir)
	cachePath := filepath.Join(cacheDir, cacheKey)
	sumPath := cachePath + ".sha256"

	// Lock-free warm cache hit before entering singleflight.
	if art := lookupWarmRelayArtifact(cachePath, sumPath, cacheKey, cleanVer, normOS, normArch, kind, format); art != nil {
		return art, nil
	}

	// Detach upstream download from first caller's cancelable context while keeping a bounded timeout.
	flightCtx, cancelFlight := context.WithTimeout(context.WithoutCancel(ctx), relayArtifactFetchTimeout)

	return m.relayFlight.DoContext(ctx, "relay|"+cacheKey, func() (*PreparedArtifact, error) {
		defer cancelFlight()

		// Re-check warm cache inside singleflight in case a concurrent flight just finished.
		if art := lookupWarmRelayArtifact(cachePath, sumPath, cacheKey, cleanVer, normOS, normArch, kind, format); art != nil {
			return art, nil
		}

		if err := os.MkdirAll(cacheDir, 0o700); err != nil {
			return nil, &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("create relay cache dir: %v", err), Err: err}
		}

		m.mu.Lock()
		proxy := m.cfg.Proxy
		var latestCopy *ReleaseInfo
		if m.latest != nil && strings.TrimPrefix(strings.TrimSpace(m.latest.Version), "v") == cleanVer {
			cp := *m.latest
			latestCopy = &cp
		}
		m.mu.Unlock()

		client, cleanup, err := m.checker.artifactHTTPClient(proxy)
		if err != nil {
			return nil, err
		}
		defer cleanup()

		asset, assetName, err := m.resolveRelayAsset(flightCtx, client, latestCopy, cleanVer, normOS, normArch, kind)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(asset.SHA256) == "" {
			return nil, &CheckError{
				Code:    ErrCodeChecksumMismatch,
				Message: fmt.Sprintf("refusing to relay unverified artifact %q: missing SHA-256 checksum", assetName),
			}
		}

		tmpPath := cachePath + ".part"
		defer os.Remove(tmpPath)
		gotSum, size, err := downloadAssetWithFallbackDigest(flightCtx, client, asset, tmpPath, nil)
		if err != nil {
			return nil, err
		}
		expectedSum := strings.ToLower(strings.TrimSpace(asset.SHA256))
		if gotSum != expectedSum {
			return nil, &CheckError{
				Code:    ErrCodeChecksumMismatch,
				Message: fmt.Sprintf("relay artifact SHA-256 mismatch: expected %s, got %s", expectedSum, gotSum),
			}
		}
		if err := os.WriteFile(sumPath, []byte(gotSum+"\n"), 0o600); err != nil {
			return nil, &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("write checksum sidecar: %v", err), Err: err}
		}
		if err := os.Rename(tmpPath, cachePath); err != nil {
			_ = os.Remove(sumPath)
			return nil, &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
		}
		if info, stErr := os.Stat(cachePath); stErr == nil {
			artifactMetaMu.Lock()
			relayArtifactMeta[cachePath] = newCachedFileMeta(
				info.Size(),
				info.ModTime(),
				gotSum,
				cmp.Or(assetName, cacheKey),
				time.Now(),
			)
			artifactMetaMu.Unlock()
		}
		evictRelayCacheLRU(cacheDir, m.effectiveRelayMaxBytes(), cacheKey)

		return &PreparedArtifact{
			Path:     cachePath,
			Filename: cmp.Or(assetName, cacheKey),
			Version:  cleanVer,
			Kind:     kind,
			Format:   format,
			SHA256:   gotSum,
			OS:       normOS,
			Arch:     normArch,
			Source:   ArtifactSourceRelayDownload,
			Size:     size,
		}, nil
	})
}

func lookupWarmRelayArtifact(cachePath, sumPath, cacheKey, cleanVer, normOS, normArch, kind, format string) *PreparedArtifact {
	info, err := os.Stat(cachePath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil
	}
	artifactMetaMu.RLock()
	meta, ok := relayArtifactMeta[cachePath]
	artifactMetaMu.RUnlock()
	if ok && meta.size == info.Size() && meta.modTimeNano.Load() == info.ModTime().UnixNano() && len(meta.sha256) == 64 {
		now := time.Now()
		nowNano := now.UnixNano()
		lastTouched := meta.touched.Load()
		if nowNano-lastTouched >= int64(chtimesRefreshInterval) && meta.touched.CompareAndSwap(lastTouched, nowNano) {
			_ = os.Chtimes(cachePath, now, now)
			_ = os.Chtimes(sumPath, now, now)
			if newInfo, stErr := os.Stat(cachePath); stErr == nil {
				meta.modTimeNano.Store(newInfo.ModTime().UnixNano())
			}
		}
		return &PreparedArtifact{
			Path:     cachePath,
			Filename: cmp.Or(meta.filename, cacheKey),
			Version:  cleanVer,
			Kind:     kind,
			Format:   format,
			SHA256:   meta.sha256,
			OS:       normOS,
			Arch:     normArch,
			Source:   ArtifactSourceRelayCache,
			Size:     info.Size(),
		}
	}

	// Warm disk cache hit: verify persisted SHA-256 sidecar and populate memory index.
	if rawSum, rErr := os.ReadFile(sumPath); rErr == nil {
		sum := strings.ToLower(strings.TrimSpace(string(rawSum)))
		if len(sum) == 64 {
			now := time.Now()
			_ = os.Chtimes(cachePath, now, now)
			_ = os.Chtimes(sumPath, now, now)
			modTime := info.ModTime()
			if newInfo, stErr := os.Stat(cachePath); stErr == nil {
				modTime = newInfo.ModTime()
			}
			artifactMetaMu.Lock()
			relayArtifactMeta[cachePath] = newCachedFileMeta(info.Size(), modTime, sum, cacheKey, now)
			artifactMetaMu.Unlock()
			return &PreparedArtifact{
				Path:     cachePath,
				Filename: cacheKey,
				Version:  cleanVer,
				Kind:     kind,
				Format:   format,
				SHA256:   sum,
				OS:       normOS,
				Arch:     normArch,
				Source:   ArtifactSourceRelayCache,
				Size:     info.Size(),
			}
		}
	}
	return nil
}

func (m *Manager) resolveRelayAsset(
	ctx context.Context,
	client *http.Client,
	latest *ReleaseInfo,
	version, normOS, normArch, kind string,
) (ReleaseAsset, string, error) {
	// 1. Try current manifest entry if it matches the requested version.
	if latest != nil {
		if kind == ArtifactKindAPK {
			for _, key := range []string{
				"android-" + normArch,
				"android_" + normArch,
				"android-universal",
				"android",
			} {
				if a, ok := latest.Assets[key]; ok && strings.TrimSpace(a.URL) != "" {
					return a, filepath.Base(a.URL), nil
				}
			}
		} else if a, ok := latest.AssetForPlatform(normOS, normArch); ok {
			return a, filepath.Base(a.URL), nil
		}
	}

	// 2. Fallback: fetch SHA256SUMS.txt from GitHub Releases (or configured ReleaseDownloadBase).
	base := m.effectiveReleaseDownloadBase()
	tag := "v" + strings.TrimPrefix(version, "v")
	sumsURL := fmt.Sprintf("%s/%s/SHA256SUMS.txt", base, tag)
	sums, err := fetchSHA256Sums(ctx, client, sumsURL)
	if err != nil {
		return ReleaseAsset{}, "", err
	}
	assetName, expectedSum, ok := matchChecksumAsset(sums, normOS, normArch, kind)
	if !ok {
		return ReleaseAsset{}, "", &CheckError{
			Code:    ErrCodeNoAsset,
			Message: fmt.Sprintf("no release asset found in SHA256SUMS.txt for %s/%s (%s) version %s", normOS, normArch, kind, version),
		}
	}
	return ReleaseAsset{
		URL:    fmt.Sprintf("%s/%s/%s", base, tag, assetName),
		SHA256: expectedSum,
	}, assetName, nil
}

func fetchSHA256Sums(ctx context.Context, client *http.Client, rawURL string) (map[string]string, error) {
	now := time.Now()
	sumsCacheMu.RLock()
	if entry, ok := sumsCache[rawURL]; ok && now.Before(entry.expiresAt) {
		sumsCacheMu.RUnlock()
		return entry.sums, nil
	}
	sumsCacheMu.RUnlock()

	sumsFlight.mu.Lock()
	if c, ok := sumsFlight.m[rawURL]; ok {
		sumsFlight.mu.Unlock()
		select {
		case <-c.done:
			return c.val, c.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c := &sumsFlightCall{done: make(chan struct{})}
	sumsFlight.m[rawURL] = c
	sumsFlight.mu.Unlock()

	// Detach upstream fetch from first caller's cancelable context with a bounded timeout.
	flightCtx, cancelFlight := context.WithTimeout(context.WithoutCancel(ctx), sha256SumsFetchTimeout)
	go func() {
		defer func() {
			cancelFlight()
			sumsFlight.mu.Lock()
			delete(sumsFlight.m, rawURL)
			sumsFlight.mu.Unlock()
			close(c.done)
		}()
		c.val, c.err = fetchSHA256SumsUncached(flightCtx, client, rawURL)
		if c.err == nil && len(c.val) > 0 {
			sumsCacheMu.Lock()
			sumsCache[rawURL] = sha256SumsCacheEntry{
				sums:      c.val,
				expiresAt: time.Now().Add(sha256SumsCacheTTL),
			}
			sumsCacheMu.Unlock()
		}
	}()

	select {
	case <-c.done:
		return c.val, c.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func fetchSHA256SumsUncached(ctx context.Context, client *http.Client, rawURL string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("fetch SHA256SUMS.txt: %v", err), Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, &CheckError{Code: ErrCodeNoAsset, Message: fmt.Sprintf("SHA256SUMS.txt not found at %s", rawURL)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("SHA256SUMS.txt returned HTTP %d", resp.StatusCode)}
	}
	out := make(map[string]string)
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimPrefix(fields[0], "sha256:"))
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		name = filepath.Base(name)
		if len(sum) == 64 && name != "" && name != "." {
			out[name] = sum
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}
	return out, nil
}

func matchChecksumAsset(sums map[string]string, normOS, normArch, kind string) (name, sum string, ok bool) {
	keys := make([]string, 0, len(sums))
	for k := range sums {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	archMatches := func(lower string) bool {
		switch normArch {
		case "arm64":
			return strings.Contains(lower, "arm64") || strings.Contains(lower, "aarch64") || strings.Contains(lower, "arm64-v8a")
		case "amd64":
			return strings.Contains(lower, "amd64") || strings.Contains(lower, "x86_64") || strings.Contains(lower, "x64")
		case "universal":
			return strings.Contains(lower, "universal")
		default:
			return strings.Contains(lower, normArch)
		}
	}

	if kind == ArtifactKindAPK || normOS == "android" {
		for _, k := range keys {
			lower := strings.ToLower(k)
			if strings.HasSuffix(lower, ".apk") && archMatches(lower) {
				return k, sums[k], true
			}
		}
		for _, k := range keys {
			lower := strings.ToLower(k)
			if strings.HasSuffix(lower, ".apk") && strings.Contains(lower, "universal") {
				return k, sums[k], true
			}
		}
		for _, k := range keys {
			if strings.HasSuffix(strings.ToLower(k), ".apk") {
				return k, sums[k], true
			}
		}
		return "", "", false
	}

	if kind == ArtifactKindAppBundle {
		for _, k := range keys {
			lower := strings.ToLower(k)
			if strings.Contains(lower, normOS) && archMatches(lower) && strings.HasSuffix(lower, ".zip") {
				return k, sums[k], true
			}
		}
		return "", "", false
	}

	// Binary asset matching: prefer exact OS+Arch non-zip/non-dmg binary first, then zip/archive fallback.
	for _, k := range keys {
		lower := strings.ToLower(k)
		if strings.Contains(lower, normOS) && archMatches(lower) && !strings.HasSuffix(lower, ".dmg") && !strings.HasSuffix(lower, ".apk") {
			if normOS == "windows" && strings.HasSuffix(lower, ".exe") {
				return k, sums[k], true
			}
			if normOS != "windows" && !strings.HasSuffix(lower, ".zip") && !strings.HasSuffix(lower, ".tar.gz") {
				return k, sums[k], true
			}
		}
	}
	for _, k := range keys {
		lower := strings.ToLower(k)
		if strings.Contains(lower, normOS) && archMatches(lower) && !strings.HasSuffix(lower, ".dmg") && !strings.HasSuffix(lower, ".apk") {
			return k, sums[k], true
		}
	}
	return "", "", false
}

func evictRelayCacheLRU(cacheDir string, maxBytes int64, keepName string) {
	if maxBytes <= 0 {
		return
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	type cacheEntry struct {
		name    string
		size    int64
		modTime time.Time
	}
	var items []cacheEntry
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".sha256") || strings.HasSuffix(name, ".part") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		items = append(items, cacheEntry{name: name, size: info.Size(), modTime: info.ModTime()})
	}
	if total <= maxBytes {
		return
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].modTime.Before(items[j].modTime)
	})
	for _, item := range items {
		if total <= maxBytes {
			break
		}
		if item.name == keepName {
			continue
		}
		_ = os.Remove(filepath.Join(cacheDir, item.name))
		_ = os.Remove(filepath.Join(cacheDir, item.name+".sha256"))
		total -= item.size
	}
}

func cachedFileSHA256AndSize(path string, info os.FileInfo, sidecarPath string) (sum string, size int64, err error) {
	modNano := info.ModTime().UnixNano()
	artifactMetaMu.RLock()
	if meta, ok := selfBundleCache[path]; ok && meta.size == info.Size() && meta.modTimeNano.Load() == modNano && len(meta.sha256) == 64 {
		meta.touched.Store(time.Now().UnixNano())
		artifactMetaMu.RUnlock()
		return meta.sha256, meta.size, nil
	}
	artifactMetaMu.RUnlock()

	if sidecarPath != "" {
		if raw, rErr := os.ReadFile(sidecarPath); rErr == nil {
			var s string
			var sz int64
			var storedModNano int64
			if n, _ := fmt.Sscanf(strings.TrimSpace(string(raw)), "%s %d %d", &s, &sz, &storedModNano); n == 3 {
				s = strings.ToLower(s)
				if len(s) == 64 && sz == info.Size() && storedModNano == modNano {
					artifactMetaMu.Lock()
					selfBundleCache[path] = newCachedFileMeta(sz, info.ModTime(), s, "", time.Now())
					artifactMetaMu.Unlock()
					return s, sz, nil
				}
			}
		}
	}

	sum, size, err = fileSHA256AndSize(path)
	if err != nil {
		return "", 0, err
	}
	artifactMetaMu.Lock()
	selfBundleCache[path] = newCachedFileMeta(size, info.ModTime(), sum, "", time.Now())
	artifactMetaMu.Unlock()
	if sidecarPath != "" {
		_ = os.MkdirAll(filepath.Dir(sidecarPath), 0o700)
		_ = os.WriteFile(sidecarPath, []byte(fmt.Sprintf("%s %d %d\n", sum, size, modNano)), 0o600)
	}
	return sum, size, nil
}

func fileSHA256AndSize(path string) (sum string, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	defer f.Close()
	h := sha256.New()
	bufPtr := largeCopyBufPool.Get().(*[]byte)
	n, err := io.CopyBuffer(h, f, *bufPtr)
	largeCopyBufPool.Put(bufPtr)
	if err != nil {
		return "", 0, &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func zipDirectory(srcDir, destZipPath string) error {
	baseName := filepath.Base(srcDir)
	outFile, err := os.OpenFile(destZipPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("create zip: %v", err), Err: err}
	}
	zw := zip.NewWriter(outFile)
	walkErr := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		entryName := filepath.ToSlash(baseName)
		if rel != "." {
			entryName = filepath.ToSlash(filepath.Join(baseName, rel))
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = entryName
		if d.IsDir() {
			hdr.Name += "/"
			_, err = zw.CreateHeader(hdr)
			return err
		}
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_, err = w.Write([]byte(linkTarget))
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		bufPtr := largeCopyBufPool.Get().(*[]byte)
		_, copyErr := io.CopyBuffer(w, f, *bufPtr)
		largeCopyBufPool.Put(bufPtr)
		closeErr := f.Close()
		return errors.Join(copyErr, closeErr)
	})
	closeZipErr := zw.Close()
	closeFileErr := outFile.Close()
	if err := errors.Join(walkErr, closeZipErr, closeFileErr); err != nil {
		return &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("zip app bundle: %v", err), Err: err}
	}
	return nil
}
