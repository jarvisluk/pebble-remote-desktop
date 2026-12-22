package guestguard

import (
	"sort"
	"strings"
	"sync"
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

// PrivacyShutter evaluates visible windows against built-in and custom
// sensitive application rules and returns rectangles to redact before encoding.
type PrivacyShutter struct {
	mu              sync.RWMutex
	rules           []PrivacyRule
	customBundleIDs map[string]struct{}
	customKeywords  []string
	lastMatchedApps []string
}

// NewPrivacyShutter returns a PrivacyShutter preloaded with DefaultPrivacyRules.
func NewPrivacyShutter() *PrivacyShutter {
	rulesCopy := make([]PrivacyRule, len(DefaultPrivacyRules))
	for i, r := range DefaultPrivacyRules {
		rulesCopy[i] = cloneRule(r)
	}
	return &PrivacyShutter{
		rules:           rulesCopy,
		customBundleIDs: make(map[string]struct{}),
	}
}

// AddRule appends a custom sensitive window matching rule.
func (p *PrivacyShutter) AddRule(rule PrivacyRule) {
	p.mu.Lock()
	p.rules = append(p.rules, cloneRule(rule))
	p.mu.Unlock()
}

// AddBlacklistBundleID adds a custom bundle ID to always redact.
func (p *PrivacyShutter) AddBlacklistBundleID(bundleID string) {
	norm := normalizeToken(bundleID)
	if norm == "" {
		return
	}
	p.mu.Lock()
	p.customBundleIDs[norm] = struct{}{}
	p.mu.Unlock()
}

// AddBlacklistKeyword adds a custom process/title keyword to always redact.
func (p *PrivacyShutter) AddBlacklistKeyword(keyword string) {
	norm := normalizeToken(keyword)
	if norm == "" {
		return
	}
	p.mu.Lock()
	p.customKeywords = append(p.customKeywords, norm)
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
	p.mu.RLock()
	rules := p.rules
	customBundles := p.customBundleIDs
	customKeywords := p.customKeywords
	p.mu.RUnlock()

	appSet := make(map[string]struct{})
	for _, w := range windows {
		if w.Hidden || w.Rect.IsEmpty() {
			continue
		}
		if appName, matched := matchWindow(w, rules, customBundles, customKeywords); matched {
			rects = append(rects, w.Rect)
			if appName != "" {
				appSet[appName] = struct{}{}
			}
		}
	}

	if len(appSet) > 0 {
		apps = make([]string, 0, len(appSet))
		for name := range appSet {
			apps = append(apps, name)
		}
		sort.Strings(apps)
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
	bundle := normalizeToken(w.BundleID)
	proc := normalizeToken(w.ProcessName)
	title := normalizeToken(w.Title)

	for _, r := range rules {
		for _, id := range r.BundleIDs {
			if bundle != "" && bundle == normalizeToken(id) {
				return r.Name, true
			}
		}
		for _, kw := range r.ProcessKeywords {
			normKW := normalizeToken(kw)
			if normKW != "" && proc != "" && strings.Contains(proc, normKW) {
				return r.Name, true
			}
		}
		for _, kw := range r.TitleKeywords {
			normKW := normalizeToken(kw)
			if normKW != "" && title != "" && strings.Contains(title, normKW) {
				return r.Name, true
			}
		}
	}

	if bundle != "" {
		if _, ok := customBundles[bundle]; ok {
			return displayAppName(w), true
		}
	}
	for _, kw := range customKeywords {
		if (proc != "" && strings.Contains(proc, kw)) || (title != "" && strings.Contains(title, kw)) {
			return displayAppName(w), true
		}
	}
	return "", false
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

func cloneRule(r PrivacyRule) PrivacyRule {
	out := PrivacyRule{Name: r.Name}
	if len(r.BundleIDs) > 0 {
		out.BundleIDs = append([]string(nil), r.BundleIDs...)
	}
	if len(r.ProcessKeywords) > 0 {
		out.ProcessKeywords = append([]string(nil), r.ProcessKeywords...)
	}
	if len(r.TitleKeywords) > 0 {
		out.TitleKeywords = append([]string(nil), r.TitleKeywords...)
	}
	return out
}
