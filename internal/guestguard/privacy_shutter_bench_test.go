package guestguard

import "testing"

func benchWindowsNoMatch() []WindowInfo {
	return []WindowInfo{
		{ID: 1, BundleID: "com.apple.Safari", ProcessName: "Safari", Title: "Pebble Docs", Rect: Rect{0, 0, 1200, 800}},
		{ID: 2, BundleID: "com.apple.Terminal", ProcessName: "Terminal", Title: "zsh — 120x36", Rect: Rect{40, 40, 900, 600}},
		{ID: 3, BundleID: "com.microsoft.VSCode", ProcessName: "Code", Title: "privacy_shutter.go", Rect: Rect{80, 60, 1400, 900}},
		{ID: 4, BundleID: "com.apple.finder", ProcessName: "Finder", Title: "Downloads", Rect: Rect{120, 100, 800, 500}},
		{ID: 5, BundleID: "com.apple.Notes", ProcessName: "Notes", Title: "Roadmap", Rect: Rect{160, 120, 700, 600}},
		{ID: 6, BundleID: "com.apple.Preview", ProcessName: "Preview", Title: "diagram.pdf", Rect: Rect{200, 140, 850, 700}},
		{ID: 7, BundleID: "com.apple.ActivityMonitor", ProcessName: "Activity Monitor", Title: "CPU", Rect: Rect{240, 160, 760, 520}},
		{ID: 8, BundleID: "com.apple.dt.Xcode", ProcessName: "Xcode", Title: "PebbleRemoteDesktop", Rect: Rect{280, 180, 1300, 850}},
	}
}

func benchWindowsMixedMatch() []WindowInfo {
	ws := benchWindowsNoMatch()
	ws[2] = WindowInfo{ID: 3, BundleID: "com.1password.1password", ProcessName: "1Password", Title: "Personal", Rect: Rect{80, 60, 600, 500}}
	ws[6] = WindowInfo{ID: 7, BundleID: "com.apple.systempreferences", ProcessName: "System Settings", Title: "Privacy & Security", Rect: Rect{240, 160, 760, 520}}
	return ws
}

func BenchmarkPrivacyShutterEvaluateNoMatch(b *testing.B) {
	shutter := NewPrivacyShutter()
	windows := benchWindowsNoMatch()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rects, apps := shutter.EvaluateWindowsWithApps(windows)
		if len(rects) != 0 || len(apps) != 0 {
			b.Fatalf("unexpected match: rects=%d apps=%d", len(rects), len(apps))
		}
	}
}

func BenchmarkPrivacyShutterEvaluateMixedMatch(b *testing.B) {
	shutter := NewPrivacyShutter()
	windows := benchWindowsMixedMatch()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rects, apps := shutter.EvaluateWindowsWithApps(windows)
		if len(rects) != 2 || len(apps) != 2 {
			b.Fatalf("unexpected match: rects=%d apps=%d", len(rects), len(apps))
		}
	}
}

func BenchmarkPrivacyShutterEvaluateSingleMatch(b *testing.B) {
	shutter := NewPrivacyShutter()
	windows := benchWindowsNoMatch()
	windows[3] = WindowInfo{ID: 4, BundleID: "com.bitwarden.desktop", ProcessName: "Bitwarden", Title: "Vault", Rect: Rect{120, 100, 800, 500}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rects, apps := shutter.EvaluateWindowsWithApps(windows)
		if len(rects) != 1 || len(apps) != 1 {
			b.Fatalf("unexpected match: rects=%d apps=%d", len(rects), len(apps))
		}
	}
}

func BenchmarkPrivacyShutterEvaluateNoMatchParallel(b *testing.B) {
	shutter := NewPrivacyShutter()
	windows := benchWindowsNoMatch()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			rects, apps := shutter.EvaluateWindowsWithApps(windows)
			if len(rects) != 0 || len(apps) != 0 {
				b.Fatalf("unexpected match: rects=%d apps=%d", len(rects), len(apps))
			}
		}
	})
}
