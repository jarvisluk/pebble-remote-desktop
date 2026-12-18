package bridge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/vault"
)

// DesktopContextProber implements autofill.ContextProber by inspecting the
// foreground application, focused window, and Accessibility tree via pebble-kit/desktop.
type DesktopContextProber struct {
	NodeID   string
	StateDir string

	// Optional hooks for unit testing without live macOS Accessibility APIs.
	listAppsFn    func(ctx context.Context) ([]desktop.AXAppInfo, error)
	listWindowsFn func(ctx context.Context, app string) ([]desktop.AXWindowInfo, error)
	snapshotFn    func(ctx context.Context, session string, opts desktop.AXSnapshotOptions) (*desktop.AXSnapshotResult, error)
	nowFn         func() time.Time
}

var _ autofill.ContextProber = (*DesktopContextProber)(nil)

// NewDesktopContextProber constructs a live DesktopContextProber for the given node ID.
func NewDesktopContextProber(nodeID string) *DesktopContextProber {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		nodeID = "local"
	}
	return &DesktopContextProber{NodeID: nodeID}
}

// ProbeFocus inspects the active app, focused window, and AX refs to build a FocusContext.
func (p *DesktopContextProber) ProbeFocus(ctx context.Context, req autofill.ContextProbeRequest) (autofill.FocusContext, error) {
	listApps := p.listAppsFn
	if listApps == nil {
		listApps = desktop.AXListApps
	}
	listWindows := p.listWindowsFn
	if listWindows == nil {
		listWindows = desktop.AXListWindows
	}
	snapshot := p.snapshotFn
	if snapshot == nil {
		snapshot = desktop.AXSnapshot
	}
	nowFn := p.nowFn
	if nowFn == nil {
		nowFn = time.Now
	}

	targetNode := strings.TrimSpace(req.TargetNodeID)
	if targetNode == "" {
		targetNode = strings.TrimSpace(p.NodeID)
	}
	if targetNode == "" {
		targetNode = "local"
	}

	fc := autofill.FocusContext{
		TargetNodeID: targetNode,
		ProbedAt:     nowFn().UTC(),
	}

	apps, err := listApps(ctx)
	if err != nil {
		return fc, fmt.Errorf("bridge: list apps: %w", err)
	}

	var activeApp *desktop.AXAppInfo
	for i := range apps {
		if apps[i].Active {
			activeApp = &apps[i]
			break
		}
	}
	if activeApp == nil && len(apps) > 0 {
		activeApp = &apps[0]
	}
	if activeApp == nil {
		return fc, nil
	}

	fc.App = activeApp.Name
	fc.BundleID = activeApp.BundleID
	fc.PID = activeApp.PID

	if windows, wErr := listWindows(ctx, activeApp.Name); wErr == nil && len(windows) > 0 {
		var focusedWin *desktop.AXWindowInfo
		for i := range windows {
			if windows[i].Focused {
				focusedWin = &windows[i]
				break
			}
		}
		if focusedWin == nil {
			focusedWin = &windows[0]
		}
		fc.WindowID = focusedWin.WindowID
		fc.WindowTitle = focusedWin.Title
	}

	if req.IncludeAXFocus || req.IncludeURL {
		snap, sErr := snapshot(ctx, "pebble-remote-desktop-autofill", desktop.AXSnapshotOptions{
			App:      fc.App,
			PID:      fc.PID,
			WindowID: fc.WindowID,
			MaxDepth: 8,
			MaxNodes: 200,
			StateDir: p.StateDir,
		})
		if sErr == nil && snap != nil {
			applySnapshotToFocus(&fc, snap, req.IncludeURL, req.IncludeAXFocus)
		}
	}

	fc.IsSecureField = autofill.IsSecureField(fc)
	return fc, nil
}

func trimASCIIWhitespaceBridge(s string) string {
	start := 0
	for start < len(s) {
		c := s[start]
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			break
		}
		start++
	}
	end := len(s)
	for end > start {
		c := s[end-1]
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			break
		}
		end--
	}
	return s[start:end]
}

func asciiContainsFoldBridge(s, substr string) bool {
	n := len(substr)
	if n == 0 {
		return true
	}
	if len(s) < n {
		return false
	}
	for i := 0; i <= len(s)-n; i++ {
		match := true
		for j := 0; j < n; j++ {
			a := s[i+j]
			b := substr[j]
			if a == b {
				continue
			}
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func isAddressBarRef(ref desktop.AXRefEntry) bool {
	role := trimASCIIWhitespaceBridge(ref.Role)
	isTextInput := strings.EqualFold(role, "axtextfield") ||
		strings.EqualFold(role, "axcombobox") ||
		strings.EqualFold(role, "axsearchfield") ||
		strings.EqualFold(role, "edit") ||
		strings.EqualFold(role, "combobox")
	if !isTextInput {
		return false
	}
	subrole := trimASCIIWhitespaceBridge(ref.Subrole)
	if asciiContainsFoldBridge(subrole, "url") || asciiContainsFoldBridge(subrole, "searchfield") {
		return true
	}
	return asciiContainsFoldBridge(ref.Name, "address") ||
		asciiContainsFoldBridge(ref.Name, "url") ||
		asciiContainsFoldBridge(ref.Name, "location") ||
		asciiContainsFoldBridge(ref.Name, "omnibox")
}

func isSecureAXRef(ref desktop.AXRefEntry) bool {
	role := trimASCIIWhitespaceBridge(ref.Role)
	subrole := trimASCIIWhitespaceBridge(ref.Subrole)
	return asciiContainsFoldBridge(role, "securetextfield") ||
		asciiContainsFoldBridge(role, "password") ||
		asciiContainsFoldBridge(subrole, "securetextfield") ||
		asciiContainsFoldBridge(subrole, "password")
}

func applySnapshotToFocus(fc *autofill.FocusContext, snap *desktop.AXSnapshotResult, includeURL, includeAX bool) {
	if fc == nil || snap == nil {
		return
	}
	foundFocused := false
	for _, ref := range snap.Refs {
		needURL := includeURL && fc.URL == ""
		needAX := includeAX && !foundFocused
		if !needURL && !needAX {
			break
		}

		// URL MUST come strictly from a browser address-bar / URL-field control,
		// never from arbitrary page body links (AXLink), static text, or chat inputs.
		if needURL && isAddressBarRef(ref) {
			val := trimASCIIWhitespaceBridge(ref.Value)
			if val != "" && looksLikeURL(val) {
				fc.URL = val
			}
		}

		// AX focus detection MUST only trust the element that actually holds OS focus.
		// Never mark IsSecureField=true merely because an unfocused password field
		// exists elsewhere in the same window.
		if needAX && ref.Focused {
			foundFocused = true
			fc.FocusedRole = ref.Role
			fc.FocusedLabel = ref.Name
			fc.IsSecureField = isSecureAXRef(ref)
		}
	}
}

func looksLikeURL(s string) bool {
	s = trimASCIIWhitespaceBridge(s)
	return (len(s) >= 8 && strings.EqualFold(s[:8], "https://")) ||
		(len(s) >= 7 && strings.EqualFold(s[:7], "http://"))
}

// DesktopKeystrokeInjector implements autofill.KeystrokeInjector via pebble-kit/desktop
// without touching the system clipboard.
type DesktopKeystrokeInjector struct {
	engine *desktop.Engine
}

var _ autofill.KeystrokeInjector = (*DesktopKeystrokeInjector)(nil)

// NewDesktopKeystrokeInjector creates a zero-clipboard keystroke injector backed by desktop.Engine.
func NewDesktopKeystrokeInjector(engine *desktop.Engine) *DesktopKeystrokeInjector {
	return &DesktopKeystrokeInjector{engine: engine}
}

// TypeText synthesizes direct OS-level keystrokes for text without reading or writing the clipboard.
func (inj *DesktopKeystrokeInjector) TypeText(ctx context.Context, text []byte) error {
	if len(text) == 0 {
		return nil
	}
	if inj.engine != nil {
		return inj.engine.SendInput(ctx, desktop.UnifiedInput{
			Kind: "text",
			Text: string(text),
		})
	}
	return desktop.AXTypeText(ctx, "", "pebble-remote-desktop-autofill", "", string(text))
}

// PressKey synthesizes a single key press (e.g., "Tab", "Enter") via native HID injection.
func (inj *DesktopKeystrokeInjector) PressKey(ctx context.Context, key string) error {
	k := strings.TrimSpace(key)
	if k == "" {
		return errors.New("bridge: empty key")
	}
	if inj.engine != nil {
		return inj.engine.SendInput(ctx, desktop.UnifiedInput{
			Kind: "key",
			Key:  k,
		})
	}
	return desktop.AXPressKey(ctx, k)
}

// VaultSecretProvider implements autofill.SecretProvider backed by pebble-kit/vault.Service.
type VaultSecretProvider struct {
	vault *vault.Service
}

var _ autofill.SecretProvider = (*VaultSecretProvider)(nil)

// NewVaultSecretProvider wraps a vault.Service for ephemeral secret resolution.
func NewVaultSecretProvider(svc *vault.Service) *VaultSecretProvider {
	return &VaultSecretProvider{vault: svc}
}

// ResolveSecret decrypts the requested vault item into ephemeral byte slices that
// the autofill engine wipes immediately after keystroke injection.
func (p *VaultSecretProvider) ResolveSecret(_ context.Context, itemID string, _ autofill.FillMode) (*autofill.SecretValue, error) {
	if p == nil || p.vault == nil {
		return nil, errors.New("bridge: vault service is not configured")
	}
	revealed, err := p.vault.RevealItem(itemID)
	if err != nil {
		return nil, err
	}

	sv := &autofill.SecretValue{}
	if revealed.Item.Username != "" {
		sv.Username = []byte(revealed.Item.Username)
	}
	if revealed.Secret.Password != "" {
		sv.Password = []byte(revealed.Secret.Password)
	}
	if revealed.TOTPCode != "" {
		sv.TOTPCode = []byte(revealed.TOTPCode)
	} else if strings.TrimSpace(revealed.Secret.TOTPSecret) != "" {
		code, _, tErr := vault.GenerateTOTP(revealed.Secret.TOTPSecret, time.Now().UTC())
		if tErr != nil {
			sv.Wipe()
			return nil, fmt.Errorf("bridge: generate totp: %w", tErr)
		}
		sv.TOTPCode = []byte(code)
	}
	return sv, nil
}

// RingAuditSink is a bounded, thread-safe in-memory AuditSink that retains the most recent events
// using an O(1) circular ring buffer.
type RingAuditSink struct {
	mu     sync.RWMutex
	max    int
	events []autofill.AuditEvent
	head   int
	count  int
}

var _ autofill.AuditSink = (*RingAuditSink)(nil)

// NewRingAuditSink creates a RingAuditSink retaining up to capacity events (default 256).
func NewRingAuditSink(capacity int) *RingAuditSink {
	if capacity <= 0 {
		capacity = 256
	}
	return &RingAuditSink{
		max:    capacity,
		events: make([]autofill.AuditEvent, capacity),
	}
}

// RecordAudit appends an audit event in O(1) time, evicting the oldest event when full.
func (r *RingAuditSink) RecordAudit(_ context.Context, event autofill.AuditEvent) error {
	r.mu.Lock()
	r.events[r.head] = event
	r.head++
	if r.head >= r.max {
		r.head = 0
	}
	if r.count < r.max {
		r.count++
	}
	r.mu.Unlock()
	return nil
}

// Len returns the number of recorded audit events without allocating a snapshot slice.
func (r *RingAuditSink) Len() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	n := r.count
	r.mu.RUnlock()
	return n
}

// Events returns a snapshot of recorded audit events ordered newest-first.
func (r *RingAuditSink) Events() []autofill.AuditEvent {
	r.mu.RLock()
	n := r.count
	out := make([]autofill.AuditEvent, n)
	idx := r.head - 1
	for i := 0; i < n; i++ {
		if idx < 0 {
			idx = r.max - 1
		}
		out[i] = r.events[idx]
		idx--
	}
	r.mu.RUnlock()
	return out
}

// VaultItemsToDescriptors converts redacted vault.ItemSummary values to autofill.CredentialDescriptor.
// Uses a single contiguous backing slice for all hosts and tags to cut per-item heap allocations
// from up to 2*N+1 down to at most 2.
func VaultItemsToDescriptors(items []vault.ItemSummary) []autofill.CredentialDescriptor {
	if len(items) == 0 {
		return []autofill.CredentialDescriptor{}
	}
	totalStrings := 0
	for i := range items {
		totalStrings += len(items[i].Hosts) + len(items[i].Tags)
	}
	var slab []string
	if totalStrings > 0 {
		slab = make([]string, totalStrings)
	}
	slabOff := 0
	out := make([]autofill.CredentialDescriptor, len(items))
	for i := range items {
		it := &items[i]
		var hosts []string
		if n := len(it.Hosts); n > 0 {
			hosts = slab[slabOff : slabOff+n : slabOff+n]
			copy(hosts, it.Hosts)
			slabOff += n
		}
		var tags []string
		if n := len(it.Tags); n > 0 {
			tags = slab[slabOff : slabOff+n : slabOff+n]
			copy(tags, it.Tags)
			slabOff += n
		}
		out[i] = autofill.CredentialDescriptor{
			ID:           it.ID,
			Kind:         it.Kind,
			Subkind:      it.Subkind,
			Title:        it.Title,
			Subtitle:     it.Subtitle,
			URL:          it.URL,
			Hosts:        hosts,
			Username:     it.Username,
			TargetNodeID: it.TargetNodeID,
			HasTOTP:      it.HasTOTP,
			Tags:         tags,
			AutoApprove:  it.AutoApprove,
			UsageCount:   it.UsageCount,
			LastUsedAt:   it.LastUsedAt,
		}
	}
	return out
}
