package update

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	DefaultRepo               = "jarvisluk/pebble-remote-desktop"
	DefaultAPIBase            = "https://api.github.com"
	DefaultWebBase            = "https://github.com"
	ChannelStable             = "stable"
	ChannelPrerelease         = "prerelease"
	ErrCodeRateLimited        = "rate_limited"
	ErrCodeNetwork            = "network_error"
	ErrCodeInvalidResponse    = "invalid_response"
	ErrCodeInvalidProxy       = "invalid_proxy"
	ErrCodeInvalidSignature   = "invalid_signature"
	ErrCodeChecksumMismatch   = "checksum_mismatch"
	ErrCodeYanked             = "release_yanked"
	ErrCodeDowngrade          = "downgrade_rejected"
	ErrCodeNoAsset            = "asset_not_found"
	ErrCodeUnsupported        = "self_update_unsupported"
	ErrCodeNotWritable        = "not_writable"
	ErrCodeBusy               = "update_busy"
	ErrCodeApplyFailed        = "apply_failed"
	ErrCodeDraining           = "session_active_deferred"
	ErrCodeBundleIncompatible = "bundle_incompatible"
	maxNotesRunes             = 8000
	maxManifestBytes          = 2 << 20
)

// CheckError is a structured error with a machine-readable Code.
type CheckError struct {
	Code    string
	Message string
	Err     error
}

func (e *CheckError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

func (e *CheckError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// ErrorCodeOf extracts the structured error code from err if present.
func ErrorCodeOf(err error) string {
	var ce *CheckError
	if errors.As(err, &ce) && ce != nil {
		return ce.Code
	}
	return ""
}

// Checker fetches release metadata from the static update.json manifest (with optional
// Ed25519 signature verification) and falls back to the GitHub Releases API.
type Checker struct {
	Repo              string
	ManifestURL       string
	SignatureURL      string
	PublicKey         ed25519.PublicKey
	RequireSignature  bool
	APIBase           string
	CurrentVersion    string
	CurrentBuild      int
	Token             string
	HTTPClient        *http.Client
	AllowPrivateHosts bool
	verMu             sync.RWMutex
}

func (c *Checker) SetCurrentVersion(v string, build int) {
	c.verMu.Lock()
	c.CurrentVersion = strings.TrimSpace(v)
	c.CurrentBuild = build
	c.verMu.Unlock()
}

func (c *Checker) effectiveRepo() string {
	if v := strings.TrimSpace(os.Getenv("PEBBLE_UPDATE_REPO")); v != "" {
		return strings.Trim(v, "/")
	}
	if v := strings.TrimSpace(c.Repo); v != "" {
		return strings.Trim(v, "/")
	}
	return DefaultRepo
}

func (c *Checker) effectiveManifestURL(repo string) string {
	if v := strings.TrimSpace(os.Getenv("PEBBLE_UPDATE_MANIFEST_URL")); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.ManifestURL); v != "" {
		return v
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/update-manifest/update.json", repo)
}

func (c *Checker) effectiveAPIBase() string {
	if v := strings.TrimSpace(os.Getenv("PEBBLE_UPDATE_API_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	if v := strings.TrimSpace(c.APIBase); v != "" {
		return strings.TrimRight(v, "/")
	}
	return DefaultAPIBase
}

func (c *Checker) userAgent() string {
	c.verMu.RLock()
	v := c.CurrentVersion
	c.verMu.RUnlock()
	if v == "" {
		v = "0.1.0"
	}
	return "pebble-remote-desktop/" + v
}

// ValidateProxyURL checks that proxyURL is empty or a valid http/https/socks5 URL.
func ValidateProxyURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", &CheckError{Code: ErrCodeInvalidProxy, Message: fmt.Sprintf("invalid proxy URL %q", raw)}
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return s, nil
	default:
		return "", &CheckError{Code: ErrCodeInvalidProxy, Message: fmt.Sprintf("unsupported proxy scheme %q (use http, https, or socks5)", u.Scheme)}
	}
}

var (
	sharedArtifactTransport = &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     60 * time.Second,
		DisableCompression:  true,
	}
	sharedArtifactClient = &http.Client{
		Timeout:   60 * time.Second,
		Transport: sharedArtifactTransport,
	}
	sharedMetadataTransport = &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	}
	sharedMetadataClient = &http.Client{
		Timeout:   15 * time.Second,
		Transport: sharedMetadataTransport,
	}
)

func (c *Checker) httpClient(proxyURL string) (*http.Client, func(), error) {
	cleanProxy, err := ValidateProxyURL(proxyURL)
	if err != nil {
		return nil, nil, err
	}
	if cleanProxy == "" {
		if c.HTTPClient != nil {
			return c.HTTPClient, func() {}, nil
		}
		return sharedMetadataClient, func() {}, nil
	}
	u, _ := url.Parse(cleanProxy)
	tr := &http.Transport{
		Proxy:               http.ProxyURL(u),
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     15 * time.Second,
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: tr}, tr.CloseIdleConnections, nil
}

func (c *Checker) artifactHTTPClient(proxyURL string) (*http.Client, func(), error) {
	cleanProxy, err := ValidateProxyURL(proxyURL)
	if err != nil {
		return nil, nil, err
	}
	if cleanProxy == "" {
		if c.HTTPClient != nil {
			return c.HTTPClient, func() {}, nil
		}
		return sharedArtifactClient, func() {}, nil
	}
	u, _ := url.Parse(cleanProxy)
	tr := &http.Transport{
		Proxy:               http.ProxyURL(u),
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
		DisableCompression:  true,
	}
	return &http.Client{Timeout: 60 * time.Second, Transport: tr}, tr.CloseIdleConnections, nil
}

func normalizeReleaseInfo(r *ReleaseInfo, repo string) *ReleaseInfo {
	if r == nil {
		return nil
	}
	cp := *r
	if cp.HTMLURL == "" && cp.URL != "" {
		cp.HTMLURL = cp.URL
	} else if cp.URL == "" && cp.HTMLURL != "" {
		cp.URL = cp.HTMLURL
	} else if cp.URL == "" && cp.HTMLURL == "" && cp.Tag != "" {
		u := fmt.Sprintf("%s/%s/releases/tag/%s", DefaultWebBase, repo, cp.Tag)
		cp.URL = u
		cp.HTMLURL = u
	}
	if runes := []rune(strings.TrimSpace(cp.Notes)); len(runes) > maxNotesRunes {
		cp.Notes = string(runes[:maxNotesRunes-1]) + "…"
	}
	return &cp
}

func (c *Checker) Check(ctx context.Context, channel, proxyURL, cachedETag string, cached *ReleaseInfo) (*ReleaseInfo, string, error) {
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch == "" {
		ch = ChannelStable
	}
	if ch != ChannelStable && ch != ChannelPrerelease {
		return nil, "", fmt.Errorf("invalid update channel %q (expected stable or prerelease)", channel)
	}
	client, cleanup, err := c.httpClient(proxyURL)
	if err != nil {
		return nil, "", err
	}
	defer cleanup()

	repo := c.effectiveRepo()
	manifestURL := c.effectiveManifestURL(repo)

	info, etag, err := c.checkManifest(ctx, client, repo, ch, manifestURL, cachedETag, cached)
	if err == nil {
		return info, etag, nil
	}
	// Do not fall back on signature failure — treat as hard security error.
	if ErrorCodeOf(err) == ErrCodeInvalidSignature {
		return nil, "", err
	}
	if ctx.Err() != nil {
		return nil, "", &CheckError{Code: ErrCodeNetwork, Message: ctx.Err().Error(), Err: ctx.Err()}
	}
	// Fall back to GitHub Releases API only when no explicit manifest URL is set.
	if strings.TrimSpace(c.ManifestURL) == "" && strings.TrimSpace(os.Getenv("PEBBLE_UPDATE_MANIFEST_URL")) == "" {
		return c.checkGitHubAPI(ctx, client, repo, ch, c.effectiveAPIBase(), cachedETag, cached)
	}
	return nil, "", err
}

func (c *Checker) checkManifest(ctx context.Context, client *http.Client, repo, ch, manifestURL, cachedETag string, cached *ReleaseInfo) (*ReleaseInfo, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, "", &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent())
	if cachedETag != "" && cached != nil && len(c.PublicKey) == 0 {
		req.Header.Set("If-None-Match", cachedETag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("unable to fetch update manifest: %v", err), Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && cached != nil {
		etag := strings.TrimSpace(resp.Header.Get("ETag"))
		if etag == "" {
			etag = cachedETag
		}
		cp := *cached
		return &cp, etag, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("update manifest returned HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes))
	if err != nil {
		return nil, "", &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}

	if len(c.PublicKey) > 0 {
		sigURL := strings.TrimSpace(c.SignatureURL)
		if sigURL == "" {
			sigURL = manifestURL + ".sig"
		}
		sigBytes, sigErr := c.fetchSignature(ctx, client, sigURL)
		if sigErr != nil {
			if c.RequireSignature {
				return nil, "", &CheckError{Code: ErrCodeInvalidSignature, Message: fmt.Sprintf("failed to fetch manifest signature: %v", sigErr), Err: sigErr}
			}
		} else if err := VerifyManifestSignature(body, sigBytes, c.PublicKey); err != nil {
			return nil, "", err
		}
	} else if c.RequireSignature {
		return nil, "", &CheckError{Code: ErrCodeInvalidSignature, Message: "manifest signature verification required but no public key configured"}
	}

	m, err := ParseManifest(body)
	if err != nil {
		return nil, "", err
	}
	entry := m.Channels[ch]
	if entry == nil && ch == ChannelPrerelease {
		entry = m.Channels[ChannelStable]
	}
	etag := strings.TrimSpace(resp.Header.Get("ETag"))
	if entry == nil {
		return nil, etag, nil
	}
	return normalizeReleaseInfo(entry, repo), etag, nil
}

func (c *Checker) fetchSignature(ctx context.Context, client *http.Client, sigURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sigURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4096))
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
}

func (c *Checker) checkGitHubAPI(ctx context.Context, client *http.Client, repo, ch, apiBase, cachedETag string, cached *ReleaseInfo) (*ReleaseInfo, string, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, repo)
	if ch == ChannelPrerelease {
		endpoint = fmt.Sprintf("%s/repos/%s/releases?per_page=10", apiBase, repo)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", c.userAgent())
	if tok := strings.TrimSpace(c.Token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if cachedETag != "" && cached != nil {
		req.Header.Set("If-None-Match", cachedETag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("unable to reach GitHub: %v", err), Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && cached != nil {
		cp := *cached
		return &cp, cachedETag, nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes))
	if err != nil {
		return nil, "", &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}
	if resp.StatusCode == http.StatusTooManyRequests || (resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0") {
		return nil, "", &CheckError{Code: ErrCodeRateLimited, Message: "GitHub API rate limit reached; try again later"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("GitHub API returned HTTP %d", resp.StatusCode)}
	}
	etag := strings.TrimSpace(resp.Header.Get("ETag"))
	toInfo := func(rel githubRelease) (*ReleaseInfo, bool) {
		v, ok := ParseVersion(rel.TagName)
		if !ok {
			return nil, false
		}
		return normalizeReleaseInfo(&ReleaseInfo{
			Version:     v.Normalized,
			Tag:         strings.TrimSpace(rel.TagName),
			Name:        strings.TrimSpace(rel.Name),
			URL:         strings.TrimSpace(rel.HTMLURL),
			HTMLURL:     strings.TrimSpace(rel.HTMLURL),
			Notes:       rel.Body,
			PublishedAt: strings.TrimSpace(rel.PublishedAt),
			Prerelease:  rel.Prerelease || len(v.Prerelease) > 0,
		}, repo), true
	}
	if ch == ChannelStable {
		var rel githubRelease
		if err := json.Unmarshal(body, &rel); err != nil {
			return nil, "", &CheckError{Code: ErrCodeInvalidResponse, Message: "invalid release JSON from GitHub", Err: err}
		}
		if rel.Draft {
			return nil, etag, nil
		}
		info, ok := toInfo(rel)
		if !ok {
			return nil, "", &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("invalid release metadata for tag %q", rel.TagName)}
		}
		return info, etag, nil
	}
	var list []githubRelease
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, "", &CheckError{Code: ErrCodeInvalidResponse, Message: "invalid releases JSON from GitHub", Err: err}
	}
	var best *ReleaseInfo
	var bestVer Version
	for _, rel := range list {
		if rel.Draft {
			continue
		}
		info, ok := toInfo(rel)
		if !ok {
			continue
		}
		v, _ := ParseVersion(info.Version)
		if best == nil || Compare(v, bestVer) > 0 {
			best = info
			bestVer = v
		}
	}
	return best, etag, nil
}
