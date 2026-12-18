package bridge

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/vault"
)

type fakeProber struct {
	mu      sync.Mutex
	focuses []autofill.FocusContext
	calls   int
}

func (f *fakeProber) ProbeFocus(_ context.Context, _ autofill.ContextProbeRequest) (autofill.FocusContext, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	idx := f.calls
	if idx >= len(f.focuses) {
		idx = len(f.focuses) - 1
	}
	f.calls++
	return f.focuses[idx], nil
}

type fakeInjector struct {
	mu     sync.Mutex
	typed  []string
	keys   []string
	events []string
}

func (f *fakeInjector) TypeText(_ context.Context, text []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := string(text)
	f.typed = append(f.typed, s)
	f.events = append(f.events, "type:"+s)
	return nil
}

func (f *fakeInjector) PressKey(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = append(f.keys, key)
	f.events = append(f.events, "key:"+key)
	return nil
}

type spySecretProvider struct {
	inner      autofill.SecretProvider
	lastSecret *autofill.SecretValue
}

func (s *spySecretProvider) ResolveSecret(ctx context.Context, itemID string, mode autofill.FillMode) (*autofill.SecretValue, error) {
	sv, err := s.inner.ResolveSecret(ctx, itemID, mode)
	s.lastSecret = sv
	return sv, err
}

func TestBridgeEndToEndVaultToAutofillAndWipe(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	store, err := NewFileVaultStore(filepath.Join(tmpDir, "vault.json"))
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}
	svc, err := vault.NewService(vault.ServiceOptions{
		StateDir:       tmpDir,
		Store:          store,
		HostIDProvider: func() string { return "mac-mini-01" },
	})
	if err != nil {
		t.Fatalf("vault.NewService: %v", err)
	}
	defer svc.Close()

	pw := "S3cur3-P@ssw0rd!"
	totp := "JBSWY3DPEHPK3PXP"
	created, err := svc.UpsertItem(vault.UpsertInput{
		Kind:       vault.KindWebsiteLogin,
		Title:      "GitHub",
		URL:        "https://github.com/login",
		Username:   "jarvisluk",
		Password:   &pw,
		TOTPSecret: &totp,
	})
	if err != nil {
		t.Fatalf("UpsertItem: %v", err)
	}

	// Step 1: Convert vault items to redacted descriptors and match against focus.
	items, err := svc.ListItems("", "", "")
	if err != nil {
		t.Fatalf("ListItems: %v", err)
	}
	descriptors := VaultItemsToDescriptors(items)
	if len(descriptors) != 1 || descriptors[0].ID != created.ID || !descriptors[0].HasTOTP {
		t.Fatalf("unexpected descriptors: %+v", descriptors)
	}

	initialFocus := autofill.FocusContext{
		App:          "Safari",
		BundleID:     "com.apple.Safari",
		WindowTitle:  "Sign in to GitHub",
		URL:          "https://github.com/login",
		FocusedRole:  "AXTextField",
		FocusedLabel: "Username",
		TargetNodeID: "mac-mini-01",
		ProbedAt:     time.Now().UTC(),
	}
	postTabFocus := initialFocus
	postTabFocus.FocusedRole = "AXSecureTextField"
	postTabFocus.FocusedLabel = "Password"
	postTabFocus.IsSecureField = true

	match := autofill.MatchCandidates(initialFocus, descriptors)
	if len(match.Candidates) != 1 {
		t.Fatalf("expected 1 match candidate, got %d", len(match.Candidates))
	}
	if match.Candidates[0].Item.ID != created.ID {
		t.Fatalf("matched wrong item: %s", match.Candidates[0].Item.ID)
	}
	if match.Candidates[0].RecommendedMode != autofill.FillModeUserPassTOTP {
		t.Fatalf("expected user_pass_totp recommended mode, got %s", match.Candidates[0].RecommendedMode)
	}

	// Step 2: Issue challenge -> ExecuteFill -> verify keystrokes, secret wipe, and audit.
	prober := &fakeProber{focuses: []autofill.FocusContext{initialFocus, postTabFocus}}
	injector := &fakeInjector{}
	spySecrets := &spySecretProvider{inner: NewVaultSecretProvider(svc)}
	auditSink := NewRingAuditSink(32)

	engine := autofill.NewEngine(autofill.EngineConfig{
		Prober:   prober,
		Secrets:  spySecrets,
		Injector: injector,
		Audit:    auditSink,
	})

	ch, err := engine.IssueChallenge(ctx, initialFocus, created.ID, autofill.FillModeUserPassTOTP)
	if err != nil {
		t.Fatalf("IssueChallenge: %v", err)
	}

	res, err := engine.ExecuteFill(ctx, autofill.FillExecuteRequest{
		ChallengeID:     ch.ChallengeID,
		Nonce:           ch.Nonce,
		ItemID:          created.ID,
		TargetNodeID:    "mac-mini-01",
		Mode:            autofill.FillModeUserPassTOTP,
		ConfirmedBy:     "user:jarvis",
		SubmitAfterFill: true,
	})
	if err != nil {
		t.Fatalf("ExecuteFill failed: %v (result=%+v)", err, res)
	}
	if !res.Success || res.Receipt == nil {
		t.Fatalf("expected success with receipt, got %+v", res)
	}
	if res.Receipt.ClipboardTouched {
		t.Fatalf("expected ClipboardTouched=false")
	}

	// Verify keystroke sequence: username, Tab, password, Tab, 6-digit TOTP, Enter.
	if len(injector.typed) != 3 {
		t.Fatalf("expected 3 typed segments (user, pass, totp), got %d: %v", len(injector.typed), injector.typed)
	}
	if injector.typed[0] != "jarvisluk" || injector.typed[1] != pw || len(injector.typed[2]) != 6 {
		t.Fatalf("unexpected typed values: user=%q passMatch=%v totpLen=%d", injector.typed[0], injector.typed[1] == pw, len(injector.typed[2]))
	}
	if len(injector.keys) != 3 || injector.keys[0] != "Tab" || injector.keys[1] != "Tab" || injector.keys[2] != "Enter" {
		t.Fatalf("unexpected keys pressed: %v", injector.keys)
	}

	// Verify secret buffer was wiped after execution.
	if spySecrets.lastSecret == nil {
		t.Fatalf("expected spySecrets to capture resolved secret")
	}
	if spySecrets.lastSecret.Password != nil || spySecrets.lastSecret.Username != nil || spySecrets.lastSecret.TOTPCode != nil {
		t.Fatalf("expected secret slices to be wiped to nil, got %+v", spySecrets.lastSecret)
	}

	// Verify audit trail recorded challenge_issued and fill_succeeded (newest-first).
	events := auditSink.Events()
	if len(events) != 2 {
		t.Fatalf("expected 2 audit events, got %d", len(events))
	}
	if events[0].Action != "fill_succeeded" || events[1].Action != "challenge_issued" {
		t.Fatalf("unexpected audit event order: %+v", events)
	}

	// Verify replay is rejected.
	_, replayErr := engine.ExecuteFill(ctx, autofill.FillExecuteRequest{
		ChallengeID:  ch.ChallengeID,
		Nonce:        ch.Nonce,
		ItemID:       created.ID,
		TargetNodeID: "mac-mini-01",
		Mode:         autofill.FillModeUserPassTOTP,
		ConfirmedBy:  "user:jarvis",
	})
	if !errors.Is(replayErr, autofill.ErrChallengeReplayed) {
		t.Fatalf("expected ErrChallengeReplayed, got %v", replayErr)
	}
}

func TestDesktopContextProberWithMockedAX(t *testing.T) {
	prober := &DesktopContextProber{
		NodeID: "mac-mini",
		listAppsFn: func(context.Context) ([]desktop.AXAppInfo, error) {
			return []desktop.AXAppInfo{
				{PID: 101, Name: "Finder", BundleID: "com.apple.finder", Active: false},
				{PID: 202, Name: "Safari", BundleID: "com.apple.Safari", Active: true},
			}, nil
		},
		listWindowsFn: func(_ context.Context, app string) ([]desktop.AXWindowInfo, error) {
			return []desktop.AXWindowInfo{
				{ID: "w-1", WindowID: 42, PID: 202, App: app, Title: "GitHub Login", Focused: true},
			}, nil
		},
		snapshotFn: func(_ context.Context, _ string, _ desktop.AXSnapshotOptions) (*desktop.AXSnapshotResult, error) {
			return &desktop.AXSnapshotResult{
				App:      "Safari",
				PID:      202,
				WindowID: 42,
				Refs: map[string]desktop.AXRefEntry{
					"@e1": {Ref: "@e1", Role: "AXTextField", Name: "Address and Search", Value: "https://github.com/login"},
					"@e2": {Ref: "@e2", Role: "AXSecureTextField", Name: "Password", Focused: true},
				},
			}, nil
		},
	}

	fc, err := prober.ProbeFocus(context.Background(), autofill.ContextProbeRequest{
		IncludeURL:     true,
		IncludeAXFocus: true,
	})
	if err != nil {
		t.Fatalf("ProbeFocus: %v", err)
	}
	if fc.App != "Safari" || fc.BundleID != "com.apple.Safari" || fc.WindowTitle != "GitHub Login" {
		t.Fatalf("unexpected focus metadata: %+v", fc)
	}
	if fc.URL != "https://github.com/login" {
		t.Fatalf("expected URL https://github.com/login, got %q", fc.URL)
	}
	if !fc.IsSecureField || fc.FocusedRole != "AXSecureTextField" {
		t.Fatalf("expected secure field detection, got %+v", fc)
	}
}

func TestApplySnapshotIgnoresUnfocusedPasswordAndPageLinks(t *testing.T) {
	// Window has an unfocused password field and a page-body AXLink with a URL,
	// while the user's actual focus is on a non-secure chat/search text field.
	snap := &desktop.AXSnapshotResult{
		App: "Safari",
		Refs: map[string]desktop.AXRefEntry{
			"@e1": {Ref: "@e1", Role: "AXLink", Name: "Login Link", Value: "https://github.com/login"},
			"@e2": {Ref: "@e2", Role: "AXSecureTextField", Name: "Password", Focused: false},
			"@e3": {Ref: "@e3", Role: "AXTextField", Name: "Search messages", Focused: true},
		},
	}
	fc := &autofill.FocusContext{}
	applySnapshotToFocus(fc, snap, true, true)

	if fc.IsSecureField {
		t.Fatalf("unfocused AXSecureTextField must NOT set IsSecureField=true")
	}
	if fc.FocusedRole != "AXTextField" || fc.FocusedLabel != "Search messages" {
		t.Fatalf("expected focused AXTextField 'Search messages', got role=%q label=%q", fc.FocusedRole, fc.FocusedLabel)
	}
	if fc.URL != "" {
		t.Fatalf("AXLink page-body URL must NOT be adopted as browser address bar URL, got %q", fc.URL)
	}

	// Verify address-bar role IS accepted, and unfocused password stays false.
	snap2 := &desktop.AXSnapshotResult{
		App: "Safari",
		Refs: map[string]desktop.AXRefEntry{
			"@e1": {Ref: "@e1", Role: "AXTextField", Name: "Address and Search", Value: "https://example.com/login"},
			"@e2": {Ref: "@e2", Role: "AXSecureTextField", Name: "Password", Focused: false},
		},
	}
	fc2 := &autofill.FocusContext{}
	applySnapshotToFocus(fc2, snap2, true, true)
	if fc2.URL != "https://example.com/login" {
		t.Fatalf("expected address bar URL https://example.com/login, got %q", fc2.URL)
	}
	if fc2.IsSecureField {
		t.Fatalf("expected IsSecureField=false when no ref has Focused=true")
	}
}

func TestRingAuditSinkEviction(t *testing.T) {
	sink := NewRingAuditSink(2)
	_ = sink.RecordAudit(context.Background(), autofill.AuditEvent{EventID: "1", Action: "a1"})
	_ = sink.RecordAudit(context.Background(), autofill.AuditEvent{EventID: "2", Action: "a2"})
	_ = sink.RecordAudit(context.Background(), autofill.AuditEvent{EventID: "3", Action: "a3"})

	events := sink.Events()
	if len(events) != 2 || events[0].EventID != "3" || events[1].EventID != "2" {
		t.Fatalf("expected newest 2 events [3, 2], got %+v", events)
	}
}
