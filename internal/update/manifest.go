package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
)

// CompatInfo advertises minimum compatible versions across Pebble components.
type CompatInfo struct {
	MinPeerVersion   string `json:"minPeerVersion,omitempty"`
	MinNodeVersion   string `json:"minNodeVersion,omitempty"`
	MinClientVersion string `json:"minClientVersion,omitempty"`
}

// ReleaseAsset describes a downloadable platform binary/archive in update.json.
type ReleaseAsset struct {
	URL          string   `json:"url"`
	SHA256       string   `json:"sha256,omitempty"`
	Size         int64    `json:"size,omitempty"`
	FallbackURLs []string `json:"fallbackUrls,omitempty"`
}

// ReleaseInfo describes a single release entry from update.json or GitHub API.
type ReleaseInfo struct {
	Version        string                  `json:"version"`
	Build          int                     `json:"build,omitempty"`
	Tag            string                  `json:"tag"`
	Name           string                  `json:"name,omitempty"`
	URL            string                  `json:"url,omitempty"`
	HTMLURL        string                  `json:"htmlUrl,omitempty"`
	Notes          string                  `json:"notes,omitempty"`
	PublishedAt    string                  `json:"publishedAt,omitempty"`
	Prerelease     bool                    `json:"prerelease,omitempty"`
	RolloutPercent *int                    `json:"rolloutPercent,omitempty"`
	Yanked         bool                    `json:"yanked,omitempty"`
	Compat         *CompatInfo             `json:"compat,omitempty"`
	Assets         map[string]ReleaseAsset `json:"assets,omitempty"`
}

// EffectiveURL returns the release page URL regardless of whether htmlUrl or url was set.
func (r *ReleaseInfo) EffectiveURL() string {
	if r == nil {
		return ""
	}
	if u := strings.TrimSpace(r.HTMLURL); u != "" {
		return u
	}
	return strings.TrimSpace(r.URL)
}

// AssetForPlatform returns the best matching ReleaseAsset for goos/goarch.
func (r *ReleaseInfo) AssetForPlatform(goos, goarch string) (ReleaseAsset, bool) {
	if r == nil || len(r.Assets) == 0 {
		return ReleaseAsset{}, false
	}
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	key := strings.ToLower(goos) + "-" + strings.ToLower(goarch)
	if a, ok := r.Assets[key]; ok && strings.TrimSpace(a.URL) != "" {
		return a, true
	}
	alt := strings.ToLower(goos) + "_" + strings.ToLower(goarch)
	if a, ok := r.Assets[alt]; ok && strings.TrimSpace(a.URL) != "" {
		return a, true
	}
	return ReleaseAsset{}, false
}

// CandidateURLs returns the primary asset URL followed by fallbackUrls, deduplicated.
func (a ReleaseAsset) CandidateURLs() []string {
	seen := make(map[string]struct{}, 1+len(a.FallbackURLs))
	out := make([]string, 0, 1+len(a.FallbackURLs))
	add := func(raw string) {
		u := strings.TrimSpace(raw)
		if u == "" {
			return
		}
		if _, exists := seen[u]; exists {
			return
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	add(a.URL)
	for _, fb := range a.FallbackURLs {
		add(fb)
	}
	return out
}

// Manifest represents the static update.json published to GitHub.
type Manifest struct {
	SchemaVersion int                     `json:"schemaVersion"`
	Repo          string                  `json:"repo"`
	GeneratedAt   string                  `json:"generatedAt"`
	Channels      map[string]*ReleaseInfo `json:"channels"`
}

// ParseManifest decodes and validates a static update.json manifest.
func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("invalid update manifest JSON: %v", err), Err: err}
	}
	if m.SchemaVersion <= 0 {
		return nil, &CheckError{Code: ErrCodeInvalidResponse, Message: "update manifest missing valid schemaVersion"}
	}
	return &m, nil
}

// DecodeEd25519PublicKey decodes a 32-byte Ed25519 public key from hex or base64.
func DecodeEd25519PublicKey(raw string) (ed25519.PublicKey, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("empty public key")
	}
	if b, err := hex.DecodeString(s); err == nil && len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil && len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	return nil, fmt.Errorf("invalid Ed25519 public key (expected %d-byte hex or base64)", ed25519.PublicKeySize)
}

// DecodeEd25519Signature decodes a 64-byte Ed25519 signature from raw bytes, base64, or hex.
func DecodeEd25519Signature(raw []byte) ([]byte, error) {
	if len(raw) == ed25519.SignatureSize {
		return raw, nil
	}
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return nil, fmt.Errorf("empty signature")
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == ed25519.SignatureSize {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil && len(b) == ed25519.SignatureSize {
		return b, nil
	}
	if b, err := hex.DecodeString(s); err == nil && len(b) == ed25519.SignatureSize {
		return b, nil
	}
	return nil, fmt.Errorf("invalid Ed25519 signature (expected %d bytes)", ed25519.SignatureSize)
}

// VerifyManifestSignature verifies an Ed25519 signature over manifestBytes.
func VerifyManifestSignature(manifestBytes, sigRaw []byte, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return &CheckError{Code: ErrCodeInvalidSignature, Message: "invalid Ed25519 public key length"}
	}
	sig, err := DecodeEd25519Signature(sigRaw)
	if err != nil {
		return &CheckError{Code: ErrCodeInvalidSignature, Message: err.Error(), Err: err}
	}
	if !ed25519.Verify(pub, manifestBytes, sig) {
		return &CheckError{Code: ErrCodeInvalidSignature, Message: "update manifest Ed25519 signature verification failed"}
	}
	return nil
}

// RolloutBucket returns a deterministic bucket in [0, 99] for (deviceID, version).
func RolloutBucket(deviceID, version string) int {
	h := sha256.Sum256([]byte(strings.TrimSpace(deviceID) + ":" + strings.TrimSpace(version)))
	return int(binary.BigEndian.Uint32(h[:4]) % 100)
}

// IsEligibleForUpdate checks yanked, anti-downgrade build/semver, and rollout percentage.
func IsEligibleForUpdate(candidate *ReleaseInfo, currentVersion string, currentBuild int, deviceID string) (bool, string) {
	if candidate == nil {
		return false, "no_release"
	}
	if candidate.Yanked {
		return false, "yanked"
	}
	// Anti-downgrade: monotonic build check when both builds are present.
	if candidate.Build > 0 && currentBuild > 0 && candidate.Build < currentBuild {
		return false, "build_downgrade"
	}
	if !IsNewer(candidate.Version, currentVersion) {
		// Allow same semver only if candidate build is strictly higher.
		if !(candidate.Version == currentVersion && candidate.Build > currentBuild && currentBuild > 0) {
			return false, "not_newer"
		}
	}
	if candidate.RolloutPercent != nil {
		pct := *candidate.RolloutPercent
		if pct <= 0 {
			return false, "rollout_paused"
		}
		if pct < 100 && strings.TrimSpace(deviceID) != "" {
			if RolloutBucket(deviceID, candidate.Version) >= pct {
				return false, "rollout_holdback"
			}
		}
	}
	return true, ""
}
