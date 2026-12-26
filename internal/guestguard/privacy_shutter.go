package guestguard

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// WindowInfo describes a desktop window inspected before video encoding.
type WindowInfo struct {
	ID          uint64 `json:"id"`
	BundleID    string `json:"bundleId"`
	ProcessName string `json:"processName"`
	Title       string `json:"title"`
	Rect        Rect   `json:"rect"`
	Hidden      bool   `json:"hidden,omitempty"`
}

// PrivacyRule defines a sensitive window matching rule.
type PrivacyRule struct {
	Name            string
	BundleIDs       []string
	ProcessKeywords []string
	TitleKeywords   []string
}

// DefaultPrivacyRules contains the built-in sensitive application rules
// redacted before video encoding during temporary guest assistance.
var DefaultPrivacyRules = []PrivacyRule{
	{
		Name:            "Pebble Vault",
		ProcessKeywords: []string{"pebble vault"},
		TitleKeywords:   []string{"pebble vault"},
	},
	{
		Name:            "Keychain Access",
		BundleIDs:       []string{"com.apple.keychainaccess"},
		ProcessKeywords: []string{"keychain access"},
		TitleKeywords:   []string{"keychain access"},
	},
	{
		Name:            "1Password",
		BundleIDs:       []string{"com.1password.1password", "com.agilebits.onepassword7"},
		ProcessKeywords: []string{"1password"},
		TitleKeywords:   []string{"1password"},
	},
	{
		Name:            "Bitwarden",
		BundleIDs:       []string{"com.bitwarden.desktop"},
		ProcessKeywords: []string{"bitwarden"},
		TitleKeywords:   []string{"bitwarden"},
	},
	{
		Name:            "KeePassXC",
		BundleIDs:       []string{"org.keepassxc.keepassxc"},
		ProcessKeywords: []string{"keepassxc"},
		TitleKeywords:   []string{"keepassxc"},
	},
	{
		Name:            "System Settings",
		BundleIDs:       []string{"com.apple.systempreferences"},
		ProcessKeywords: []string{"system settings", "system preferences"},
		TitleKeywords:   []string{"privacy & security", "privacy and security"},
	},
}

// privacySnapshot is an immutable, pre-normalized view of all shutter rules.
// Writers copy-on-write and atomically swap the pointer so EvaluateWindowsWithApps
// is both lock-free and free of concurrent map read/write races.
type privacySnapshot struct {
	rules           []PrivacyRule
	customBundleIDs map[string]struct{}
	customKeywords  []string
}

// PrivacyShutter evaluates visible windows against built-in and custom
// sensitive application rules and returns rectangles to redact before encoding.
type PrivacyShutter struct {
	mu              sync.RWMutex
	snapshot        atomic.Pointer[privacySnapshot]
	lastMatchedApps []string
}

// NewPrivacyShutter returns a PrivacyShutter preloaded with DefaultPrivacyRules.
func NewPrivacyShutter() *PrivacyShutter {
	rulesCopy := make([]PrivacyRule, len(DefaultPrivacyRules))
	for i, r := range DefaultPrivacyRules {
		rulesCopy[i] = cloneNormalizedRule(r)
	}
	ps := &PrivacyShutter{}
	ps.snapshot.Store(&privacySnapshot{
		rules: rulesCopy,
	})
	return ps
}

// AddRule appends a custom sensitive window matching rule.
func (p *PrivacyShutter) AddRule(rule PrivacyRule) {
	norm := cloneNormalizedRule(rule)
	p.mu.Lock()
	cur := p.snapshot.Load()
	nextRules := make([]PrivacyRule, len(cur.rules)+1)
	copy(nextRules, cur.rules)
	nextRules[len(cur.rules)] = norm
	p.snapshot.Store(&privacySnapshot{
		rules:           nextRules,
		customBundleIDs: cur.customBundleIDs,
		customKeywords:  cur.customKeywords,
	})
	p.mu.Unlock()
}

// AddBlacklistBundleID adds a custom bundle ID to always redact.
func (p *PrivacyShutter) AddBlacklistBundleID(bundleID string) {
	norm := normalizeToken(bundleID)
	if norm == "" {
		return
	}
	p.mu.Lock()
	cur := p.snapshot.Load()
	if _, exists := cur.customBundleIDs[norm]; exists {
		p.mu.Unlock()
		return
	}
	nextBundles := make(map[string]struct{}, len(cur.customBundleIDs)+1)
	for k := range cur.customBundleIDs {
		nextBundles[k] = struct{}{}
	}
	nextBundles[norm] = struct{}{}
	p.snapshot.Store(&privacySnapshot{
		rules:           cur.rules,
		customBundleIDs: nextBundles,
		customKeywords:  cur.customKeywords,
	})
	p.mu.Unlock()
}

// AddBlacklistKeyword adds a custom process/title keyword to always redact.
func (p *PrivacyShutter) AddBlacklistKeyword(keyword string) {
	norm := normalizeToken(keyword)
	if norm == "" {
		return
	}
	p.mu.Lock()
	cur := p.snapshot.Load()
	nextKeywords := make([]string, len(cur.customKeywords)+1)
	copy(nextKeywords, cur.customKeywords)
	nextKeywords[len(cur.customKeywords)] = norm
	p.snapshot.Store(&privacySnapshot{
		rules:           cur.rules,
		customBundleIDs: cur.customBundleIDs,
		customKeywords:  nextKeywords,
	})
	p.mu.Unlock()
}

// EvaluateWindows returns the rectangles that must be blacked out before video
// encoding and records the triggered sensitive application names.
func (p *PrivacyShutter) EvaluateWindows(windows []WindowInfo) []Rect {
	rects, apps := p.EvaluateWindowsWithApps(windows)
	p.mu.Lock()
	p.lastMatchedApps = apps
	p.mu.Unlock()
	return rects
}

// EvaluateWindowsWithApps returns both the redaction rectangles and the
// deduplicated, sorted list of sensitive app names that triggered redaction.
func (p *PrivacyShutter) EvaluateWindowsWithApps(windows []WindowInfo) (rects []Rect, apps []string) {
	snap := p.snapshot.Load()
	rules := snap.rules
	customBundles := snap.customBundleIDs
	customKeywords := snap.customKeywords

	var firstApp string
	var appSet map[string]struct{}

	for _, w := range windows {
		if w.Hidden || w.Rect.IsEmpty() {
			continue
		}
		if appName, matched := matchWindow(w, rules, customBundles, customKeywords); matched {
			rects = append(rects, w.Rect)
			if appName == "" {
				continue
			}
			if appSet != nil {
				appSet[appName] = struct{}{}
			} else if firstApp == "" {
				firstApp = appName
			} else if appName != firstApp {
				appSet = make(map[string]struct{}, 4)
				appSet[firstApp] = struct{}{}
				appSet[appName] = struct{}{}
			}
		}
	}

	if appSet != nil {
		apps = make([]string, 0, len(appSet))
		for name := range appSet {
			apps = append(apps, name)
		}
		sort.Strings(apps)
	} else if firstApp != "" {
		apps = []string{firstApp}
	}
	return rects, apps
}

// MatchedApps returns the deduplicated list of sensitive app names triggered
// during the most recent EvaluateWindows call.
func (p *PrivacyShutter) MatchedApps() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.lastMatchedApps) == 0 {
		return nil
	}
	out := make([]string, len(p.lastMatchedApps))
	copy(out, p.lastMatchedApps)
	return out
}

func matchWindow(w WindowInfo, rules []PrivacyRule, customBundles map[string]struct{}, customKeywords []string) (string, bool) {
	bundle := w.BundleID
	proc := w.ProcessName
	title := w.Title

	for _, r := range rules {
		if bundle != "" {
			for _, id := range r.BundleIDs {
				if equalNormalized(bundle, id) {
					return r.Name, true
				}
			}
		}
		if proc != "" {
			for _, kw := range r.ProcessKeywords {
				if containsNormalized(proc, kw) {
					return r.Name, true
				}
			}
		}
		if title != "" {
			for _, kw := range r.TitleKeywords {
				if containsNormalized(title, kw) {
					return r.Name, true
				}
			}
		}
	}

	if bundle != "" && len(customBundles) > 0 {
		key := bundle
		if !isLowerTrimmedASCII(bundle) {
			key = normalizeToken(bundle)
		}
		if key != "" {
			if _, ok := customBundles[key]; ok {
				return displayAppName(w), true
			}
		}
	}
	if len(customKeywords) > 0 && (proc != "" || title != "") {
		for _, kw := range customKeywords {
			if (proc != "" && containsNormalized(proc, kw)) || (title != "" && containsNormalized(title, kw)) {
				return displayAppName(w), true
			}
		}
	}
	return "", false
}

func isLowerTrimmedASCII(s string) bool {
	n := len(s)
	if n == 0 {
		return true
	}
	if s[0] <= ' ' || s[n-1] <= ' ' {
		return false
	}
	for i := 0; i < n; i++ {
		c := s[i]
		if c >= 0x80 || (c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

func equalNormalized(raw, norm string) bool {
	if norm == "" {
		return false
	}
	start := 0
	end := len(raw)
	for start < end && raw[start] <= ' ' {
		if raw[start] != ' ' && raw[start] != '\t' && raw[start] != '\n' && raw[start] != '\r' && raw[start] != '\v' && raw[start] != '\f' {
			break
		}
		start++
	}
	for end > start && raw[end-1] <= ' ' {
		c := raw[end-1]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\v' && c != '\f' {
			break
		}
		end--
	}
	trimmed := raw[start:end]
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] >= 0x80 {
			return normalizeToken(trimmed) == norm
		}
	}
	if len(trimmed) != len(norm) {
		return false
	}
	for i := 0; i < len(norm); i++ {
		c := trimmed[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != norm[i] {
			return false
		}
	}
	return true
}

func containsNormalized(raw, normNeedle string) bool {
	if normNeedle == "" {
		return false
	}
	nLen := len(normNeedle)
	if len(raw) < nLen {
		return false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] >= 0x80 {
			return strings.Contains(normalizeToken(raw), normNeedle)
		}
	}
	first := normNeedle[0]
	limit := len(raw) - nLen
	for i := 0; i <= limit; i++ {
		c := raw[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != first {
			continue
		}
		matched := true
		for j := 1; j < nLen; j++ {
			b := raw[i+j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != normNeedle[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func displayAppName(w WindowInfo) string {
	if s := strings.TrimSpace(w.ProcessName); s != "" {
		return s
	}
	if s := strings.TrimSpace(w.BundleID); s != "" {
		return s
	}
	return strings.TrimSpace(w.Title)
}

func normalizeStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if norm := normalizeToken(s); norm != "" {
			out = append(out, norm)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneNormalizedRule(r PrivacyRule) PrivacyRule {
	return PrivacyRule{
		Name:            r.Name,
		BundleIDs:       normalizeStringSlice(r.BundleIDs),
		ProcessKeywords: normalizeStringSlice(r.ProcessKeywords),
		TitleKeywords:   normalizeStringSlice(r.TitleKeywords),
	}
}
