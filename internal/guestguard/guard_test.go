package guestguard

import (
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHitGuardProtectedRectsAndBundles(t *testing.T) {
	g := NewHitGuard()
	rects := []Rect{
		{X: 100, Y: 100, W: 300, H: 200},
		{X: 1200, Y: 10, W: 220, H: 44},
		{X: 0, Y: 0, W: 0, H: 50}, // ignored empty rect
	}
	g.UpdateProtectedRects(rects)
	// Mutating caller slice must not affect guard state.
	rects[0].X = 9999

	if got := len(g.ProtectedRects()); got != 2 {
		t.Fatalf("expected 2 non-empty protected rects, got %d", got)
	}

	tests := []struct {
		name        string
		x, y        float64
		bundleID    string
		isSynthetic bool
		wantBlock   bool
		wantReason  string
	}{
		{"inside main window", 150, 150, "com.apple.Safari", true, true, "protected_rect"},
		{"on floating bar edge", 1200, 10, "com.apple.Safari", true, true, "protected_rect"},
		{"outside all rects", 600, 500, "com.apple.Safari", true, false, ""},
		{"pebble app focused", 600, 500, "com.jarvislu.pebble-remote-desktop", true, true, "protected_bundle"},
		{"security agent focused", 600, 500, "COM.APPLE.SECURITYAGENT", true, true, "protected_bundle"},
		{"system settings focused", 600, 500, "com.apple.systempreferences", true, true, "protected_bundle"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			blocked, reason := g.ShouldBlockRemoteInput(tc.x, tc.y, tc.bundleID, tc.isSynthetic)
			if blocked != tc.wantBlock || reason != tc.wantReason {
				t.Fatalf("got (%v, %q), want (%v, %q)", blocked, reason, tc.wantBlock, tc.wantReason)
			}
		})
	}
}

func TestHitGuardKillSwitchChords(t *testing.T) {
	g := NewHitGuard()

	chords := []struct {
		name        string
		ev          KeyEvent
		isSynthetic bool
		wantBlock   bool
		wantReason  string
	}{
		{
			name:        "synthetic Ctrl+Alt+Cmd+Esc blocked",
			ev:          KeyEvent{Key: "Esc", Ctrl: true, Alt: true, Cmd: true},
			isSynthetic: true,
			wantBlock:   true,
			wantReason:  "synthetic_kill_switch",
		},
		{
			name:        "synthetic Ctrl+Alt+Meta+Escape blocked",
			ev:          KeyEvent{Key: "escape", Ctrl: true, Alt: true, Meta: true},
			isSynthetic: true,
			wantBlock:   true,
			wantReason:  "synthetic_kill_switch",
		},
		{
			name:        "synthetic Ctrl+Alt+Shift+K blocked",
			ev:          KeyEvent{Key: "K", Ctrl: true, Alt: true, Shift: true},
			isSynthetic: true,
			wantBlock:   true,
			wantReason:  "synthetic_kill_switch",
		},
		{
			name:        "local physical kill switch chord not blocked",
			ev:          KeyEvent{Key: "Esc", Ctrl: true, Alt: true, Cmd: true},
			isSynthetic: false,
			wantBlock:   false,
			wantReason:  "",
		},
		{
			name:        "regular shortcut allowed",
			ev:          KeyEvent{Key: "c", Cmd: true},
			isSynthetic: true,
			wantBlock:   false,
			wantReason:  "",
		},
	}

	for _, tc := range chords {
		t.Run(tc.name, func(t *testing.T) {
			blocked, reason := g.ShouldBlockRemoteKeyEvent(tc.ev, "com.apple.Safari", tc.isSynthetic)
			if blocked != tc.wantBlock || reason != tc.wantReason {
				t.Fatalf("got (%v, %q), want (%v, %q)", blocked, reason, tc.wantBlock, tc.wantReason)
			}
		})
	}
}

func TestPrivacyShutterDefaultAndCustomRules(t *testing.T) {
	shutter := NewPrivacyShutter()
	shutter.AddBlacklistBundleID("com.example.secretapp")
	shutter.AddBlacklistKeyword("private ledger")

	windows := []WindowInfo{
		{ID: 1, BundleID: "com.apple.Safari", ProcessName: "Safari", Title: "Docs", Rect: Rect{0, 0, 800, 600}},
		{ID: 2, BundleID: "com.apple.keychainaccess", ProcessName: "Keychain Access", Title: "login", Rect: Rect{10, 10, 400, 300}},
		{ID: 3, BundleID: "com.1password.1password", ProcessName: "1Password", Title: "Personal", Rect: Rect{20, 20, 500, 400}},
		{ID: 4, BundleID: "com.bitwarden.desktop", ProcessName: "Bitwarden", Title: "Vault", Rect: Rect{30, 30, 500, 400}},
		{ID: 5, BundleID: "org.keepassxc.keepassxc", ProcessName: "KeePassXC", Title: "keys.kdbx", Rect: Rect{40, 40, 500, 400}},
		{ID: 6, BundleID: "com.apple.systempreferences", ProcessName: "System Settings", Title: "Privacy & Security", Rect: Rect{50, 50, 600, 450}},
		{ID: 7, BundleID: "com.jarvislu.pebble-remote-desktop", ProcessName: "Pebble", Title: "Pebble Vault", Rect: Rect{60, 60, 400, 300}},
		{ID: 8, BundleID: "com.example.secretapp", ProcessName: "SecretApp", Title: "Home", Rect: Rect{70, 70, 300, 200}},
		{ID: 9, BundleID: "com.apple.TextEdit", ProcessName: "TextEdit", Title: "My Private Ledger.txt", Rect: Rect{80, 80, 300, 200}},
		{ID: 10, BundleID: "com.1password.1password", ProcessName: "1Password", Title: "Hidden", Rect: Rect{90, 90, 300, 200}, Hidden: true},
	}

	rects := shutter.EvaluateWindows(windows)
	if len(rects) != 8 {
		t.Fatalf("expected 8 redacted rects, got %d: %+v", len(rects), rects)
	}

	wantApps := []string{
		"1Password",
		"Bitwarden",
		"KeePassXC",
		"Keychain Access",
		"Pebble Vault",
		"SecretApp",
		"System Settings",
		"TextEdit",
	}
	gotApps := shutter.MatchedApps()
	if !reflect.DeepEqual(gotApps, wantApps) {
		t.Fatalf("matched apps = %v, want %v", gotApps, wantApps)
	}
}

func TestOwnerPriorityPreemptionAndKillSwitch(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var releaseCalls atomic.Int32

	guard := NewOwnerPriorityGuard(OwnerPriorityConfig{
		PreemptDuration: 1500 * time.Millisecond,
		Clock: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		},
		OnReleaseModifiers: func() {
			releaseCalls.Add(1)
		},
	})

	if !guard.AllowRemoteInput() {
		t.Fatal("expected remote input allowed initially")
	}

	// Local physical input preempts for 1.5s and immediately releases modifiers.
	guard.OnLocalPhysicalInput()
	if releaseCalls.Load() != 1 {
		t.Fatalf("expected 1 modifier release call, got %d", releaseCalls.Load())
	}
	if guard.AllowRemoteInput() {
		t.Fatal("expected remote input blocked immediately after local physical input")
	}

	// Advance 1499ms: still preempted.
	mu.Lock()
	now = now.Add(1499 * time.Millisecond)
	mu.Unlock()
	if guard.AllowRemoteInput() || !guard.IsPreempted() {
		t.Fatal("expected remote input still blocked at 1499ms")
	}

	// Advance 1ms more (total 1500ms): preemption expires.
	mu.Lock()
	now = now.Add(1 * time.Millisecond)
	mu.Unlock()
	if !guard.AllowRemoteInput() || guard.IsPreempted() {
		t.Fatal("expected remote input allowed at 1500ms")
	}

	// Manual pause triggers modifier release on false->true transition.
	guard.SetPausedInput(true)
	if releaseCalls.Load() != 2 {
		t.Fatalf("expected 2 modifier release calls after pause, got %d", releaseCalls.Load())
	}
	if guard.AllowRemoteInput() {
		t.Fatal("expected remote input blocked while paused")
	}
	guard.SetPausedInput(false)
	if !guard.AllowRemoteInput() {
		t.Fatal("expected remote input allowed after unpause")
	}

	// Screen blackout state.
	guard.SetScreenBlackout(true)
	if !guard.IsScreenBlackout() {
		t.Fatal("expected screen blackout active")
	}

	// Kill switch locks out input and triggers modifier release immediately.
	guard.TriggerKillSwitch()
	if releaseCalls.Load() != 3 {
		t.Fatalf("expected 3 modifier release calls after kill switch, got %d", releaseCalls.Load())
	}
	if !guard.IsKilled() || guard.AllowRemoteInput() {
		t.Fatal("expected killed state and remote input blocked")
	}

	guard.ResetKillSwitch()
	if guard.IsKilled() || !guard.AllowRemoteInput() {
		t.Fatal("expected reset to restore remote input")
	}
}

func TestClipboardGuard(t *testing.T) {
	cg := NewClipboardGuard(0, "") // defaults: 1 MiB, GuestToHost
	if cg.MaxBytes() != DefaultMaxClipboardBytes {
		t.Fatalf("expected default max bytes %d, got %d", DefaultMaxClipboardBytes, cg.MaxBytes())
	}
	if cg.AllowedDirection() != DirectionGuestToHost {
		t.Fatalf("expected default direction %q, got %q", DirectionGuestToHost, cg.AllowedDirection())
	}

	okDec := cg.Evaluate(ClipboardPayload{
		ContentType: "text/plain; charset=utf-8",
		Data:        []byte("hello guest"),
		Direction:   DirectionGuestToHost,
	})
	if !okDec.Allowed {
		t.Fatalf("expected valid text payload allowed, got %+v", okDec)
	}

	cases := []struct {
		name       string
		payload    ClipboardPayload
		wantReason string
	}{
		{
			name: "wrong direction host to guest",
			payload: ClipboardPayload{
				ContentType: "text/plain",
				Data:        []byte("secret"),
				Direction:   DirectionHostToGuest,
			},
			wantReason: "direction_blocked",
		},
		{
			name: "oversize payload",
			payload: ClipboardPayload{
				ContentType: "text/plain",
				Data:        make([]byte, DefaultMaxClipboardBytes+1),
				Direction:   DirectionGuestToHost,
			},
			wantReason: "payload_too_large",
		},
		{
			name: "non-text image payload",
			payload: ClipboardPayload{
				ContentType: "image/png",
				Data:        []byte{0x89, 0x50, 0x4e, 0x47},
				Direction:   DirectionGuestToHost,
			},
			wantReason: "non_text_content",
		},
		{
			name: "concealed pasteboard marker",
			payload: ClipboardPayload{
				ContentType:     "public.utf8-plain-text",
				Data:            []byte("p@ssword"),
				PasteboardTypes: []string{PasteboardTypeConcealed},
				Direction:       DirectionGuestToHost,
			},
			wantReason: "sensitive_pasteboard_type",
		},
		{
			name: "transient pasteboard marker",
			payload: ClipboardPayload{
				ContentType:     "text/plain",
				Data:            []byte("otp"),
				PasteboardTypes: []string{PasteboardTypeTransient},
				Direction:       DirectionGuestToHost,
			},
			wantReason: "sensitive_pasteboard_type",
		},
		{
			name: "auto-generated pasteboard marker",
			payload: ClipboardPayload{
				ContentType:     "text/plain",
				Data:            []byte("generated"),
				PasteboardTypes: []string{PasteboardTypeAutoGenerated},
				Direction:       DirectionGuestToHost,
			},
			wantReason: "sensitive_pasteboard_type",
		},
		{
			name: "invalid utf8",
			payload: ClipboardPayload{
				ContentType: "text/plain",
				Data:        []byte{0xff, 0xfe},
				Direction:   DirectionGuestToHost,
			},
			wantReason: "invalid_utf8",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec := cg.Evaluate(tc.payload)
			if dec.Allowed || dec.Reason != tc.wantReason {
				t.Fatalf("got %+v, want Allowed=false Reason=%q", dec, tc.wantReason)
			}
		})
	}
}

func TestConcurrentAccess(t *testing.T) {
	hg := NewHitGuard()
	ps := NewPrivacyShutter()
	op := NewOwnerPriorityGuard(OwnerPriorityConfig{})
	cg := NewClipboardGuard(0, DirectionBidirectional)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				hg.UpdateProtectedRects([]Rect{{X: float64(id), Y: float64(j), W: 100, H: 100}})
				_, _ = hg.ShouldBlockRemoteInput(float64(id)+1, float64(j)+1, "com.apple.Safari", true)
				if j%10 == 0 {
					ps.AddBlacklistBundleID(fmt.Sprintf("com.example.dyn%d_%d", id, j))
					ps.AddBlacklistKeyword(fmt.Sprintf("dynkw%d_%d", id, j))
					ps.AddRule(PrivacyRule{Name: "DynRule", TitleKeywords: []string{fmt.Sprintf("secret%d_%d", id, j)}})
				}
				_ = ps.EvaluateWindows([]WindowInfo{
					{BundleID: "com.1password.1password", ProcessName: "1Password", Rect: Rect{0, 0, 10, 10}},
					{BundleID: "COM.EXAMPLE.DYN0_0", ProcessName: "DynApp", Title: "标题 Private", Rect: Rect{5, 5, 20, 20}},
				})
				_ = ps.MatchedApps()
				op.OnLocalPhysicalInput()
				_ = op.AllowRemoteInput()
				_ = cg.Evaluate(ClipboardPayload{ContentType: "text/plain", Data: []byte("ok"), Direction: DirectionGuestToHost})
			}
		}(i)
	}
	wg.Wait()
}

func TestPrivacyShutterEdgeCasesAndDedup(t *testing.T) {
	ps := NewPrivacyShutter()
	ps.AddRule(PrivacyRule{
		Name:            "Unicode App",
		BundleIDs:       []string{"  COM.EXAMPLE.UNI  "},
		ProcessKeywords: []string{"  密钥  "},
		TitleKeywords:   []string{"  Confidential  "},
	})
	ps.AddBlacklistBundleID("  com.example.custom  ")
	ps.AddBlacklistKeyword("  ledger  ")

	windows := []WindowInfo{
		{ID: 1, BundleID: "com.example.uni", ProcessName: "App", Title: "Main", Rect: Rect{0, 0, 100, 100}},
		{ID: 2, BundleID: "com.other", ProcessName: "我的密钥工具", Title: "Main", Rect: Rect{10, 10, 100, 100}},
		{ID: 3, BundleID: "com.other", ProcessName: "Editor", Title: "Q4 CONFIDENTIAL Draft", Rect: Rect{20, 20, 100, 100}},
		{ID: 4, BundleID: "  COM.EXAMPLE.CUSTOM  ", ProcessName: "CustomProc", Rect: Rect{30, 30, 100, 100}},
		{ID: 5, BundleID: "com.other", ProcessName: "Docs", Title: "Personal LEDGER", Rect: Rect{40, 40, 100, 100}},
	}
	rects, apps := ps.EvaluateWindowsWithApps(windows)
	if len(rects) != 5 {
		t.Fatalf("expected 5 matched rects, got %d", len(rects))
	}
	wantApps := []string{"CustomProc", "Docs", "Unicode App"}
	if !reflect.DeepEqual(apps, wantApps) {
		t.Fatalf("got apps %v, want %v", apps, wantApps)
	}

	// Single matched app fast path (deduped across multiple windows).
	rectsSingle, appsSingle := ps.EvaluateWindowsWithApps([]WindowInfo{
		{ID: 1, BundleID: "COM.1PASSWORD.1PASSWORD", ProcessName: "1Password", Rect: Rect{0, 0, 100, 100}},
		{ID: 2, BundleID: "com.agilebits.onepassword7", ProcessName: "1Password 7", Rect: Rect{10, 10, 100, 100}},
	})
	if len(rectsSingle) != 2 || !reflect.DeepEqual(appsSingle, []string{"1Password"}) {
		t.Fatalf("unexpected single-app dedup: rects=%d apps=%v", len(rectsSingle), appsSingle)
	}
}
