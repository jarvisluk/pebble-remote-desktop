package guestguard

import "testing"

func BenchmarkHitGuardRemoteInputAllowed(b *testing.B) {
	hg := NewHitGuard()
	hg.UpdateProtectedRects([]Rect{
		{X: 100, Y: 100, W: 300, H: 200},
		{X: 1200, Y: 10, W: 220, H: 44},
	})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		blocked, _ := hg.ShouldBlockRemoteInput(600, 500, "com.apple.Safari", true)
		if blocked {
			b.Fatal("unexpected block")
		}
	}
}

func BenchmarkHitGuardRemoteInputProtectedBundle(b *testing.B) {
	hg := NewHitGuard()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		blocked, reason := hg.ShouldBlockRemoteInput(600, 500, "com.apple.SecurityAgent", true)
		if !blocked || reason != "protected_bundle" {
			b.Fatalf("unexpected result: blocked=%v reason=%q", blocked, reason)
		}
	}
}

func BenchmarkHitGuardRemoteInputParallel(b *testing.B) {
	hg := NewHitGuard()
	hg.UpdateProtectedRects([]Rect{
		{X: 100, Y: 100, W: 300, H: 200},
		{X: 1200, Y: 10, W: 220, H: 44},
	})
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			blocked, _ := hg.ShouldBlockRemoteInput(600, 500, "com.apple.Safari", true)
			if blocked {
				b.Fatal("unexpected block")
			}
		}
	})
}

func BenchmarkHitGuardKeyEventRegular(b *testing.B) {
	hg := NewHitGuard()
	ev := KeyEvent{Key: "A", Cmd: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		blocked, _ := hg.ShouldBlockRemoteKeyEvent(ev, "com.apple.Safari", true)
		if blocked {
			b.Fatal("unexpected block")
		}
	}
}

func BenchmarkHitGuardKillSwitchChord(b *testing.B) {
	ev := KeyEvent{Key: "Esc", Ctrl: true, Alt: true, Cmd: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !IsKillSwitchChord(ev) {
			b.Fatal("expected kill switch match")
		}
	}
}

func BenchmarkClipboardGuardEvaluateText(b *testing.B) {
	cg := NewClipboardGuard(0, DirectionGuestToHost)
	payload := ClipboardPayload{
		ContentType: "Text/Plain; charset=utf-8",
		Data:        []byte("hello remote desktop clipboard"),
		PasteboardTypes: []string{
			"public.utf8-plain-text",
			"NSStringPboardType",
		},
		Direction: DirectionGuestToHost,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dec := cg.Evaluate(payload)
		if !dec.Allowed {
			b.Fatalf("unexpected deny: %+v", dec)
		}
	}
}

func BenchmarkClipboardGuardEvaluateSensitive(b *testing.B) {
	cg := NewClipboardGuard(0, DirectionGuestToHost)
	payload := ClipboardPayload{
		ContentType:     "public.utf8-plain-text",
		Data:            []byte("secret-token"),
		PasteboardTypes: []string{PasteboardTypeConcealed},
		Direction:       DirectionGuestToHost,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dec := cg.Evaluate(payload)
		if dec.Allowed || dec.Reason != "sensitive_pasteboard_type" {
			b.Fatalf("unexpected decision: %+v", dec)
		}
	}
}

func BenchmarkOwnerPriorityAllowRemoteInput(b *testing.B) {
	op := NewOwnerPriorityGuard(OwnerPriorityConfig{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !op.AllowRemoteInput() {
			b.Fatal("unexpected deny")
		}
	}
}

func BenchmarkOwnerPriorityAllowRemoteInputParallel(b *testing.B) {
	op := NewOwnerPriorityGuard(OwnerPriorityConfig{})
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if !op.AllowRemoteInput() {
				b.Fatal("unexpected deny")
			}
		}
	})
}
