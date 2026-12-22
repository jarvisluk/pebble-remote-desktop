package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jarvisluk/pebble-kit/vault"
)

func BenchmarkAuditSyncWithPebbleArchiveSteadyState(b *testing.B) {
	ctx := context.Background()
	stateDir := b.TempDir()
	archivePath := filepath.Join(b.TempDir(), DefaultSharedArchiveName)
	const passphrase = "audit-bench-shared-archive-passphrase"

	store, err := NewFileVaultStore(filepath.Join(stateDir, "vault-store.json"))
	if err != nil {
		b.Fatalf("NewFileVaultStore: %v", err)
	}
	svc, err := vault.NewService(vault.ServiceOptions{
		StateDir:       stateDir,
		Store:          store,
		HostIDProvider: func() string { return "audit-bench-host" },
	})
	if err != nil {
		b.Fatalf("vault.NewService: %v", err)
	}
	b.Cleanup(svc.Close)

	for i := 0; i < 8; i++ {
		pw := fmt.Sprintf("bench-secret-%d", i)
		if _, err := svc.UpsertItem(vault.UpsertInput{
			Kind:     vault.KindWebsiteLogin,
			Title:    fmt.Sprintf("Service %d", i),
			URL:      fmt.Sprintf("https://service-%d.example.com", i),
			Username: fmt.Sprintf("user%d@example.com", i),
			Password: &pw,
		}); err != nil {
			b.Fatalf("UpsertItem(%d): %v", i, err)
		}
	}

	// Initial sync populates the encrypted archive on disk.
	if _, err := SyncWithPebbleArchive(ctx, svc, archivePath, passphrase); err != nil {
		b.Fatalf("initial SyncWithPebbleArchive: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stats, err := SyncWithPebbleArchive(ctx, svc, archivePath, passphrase)
		if err != nil {
			b.Fatalf("SyncWithPebbleArchive: %v", err)
		}
		if stats.ArchiveUpdated || stats.PulledItems != 0 || stats.PushedItems != 0 {
			b.Fatalf("unexpected steady-state sync stats: %+v", stats)
		}
	}
}

func BenchmarkAuditDiscoverPebbleAPIToken(b *testing.B) {
	b.Setenv("PEBBLE_API_TOKEN", "")
	b.Setenv("XDG_CONFIG_HOME", "")

	home := b.TempDir()
	cfgPath := filepath.Join(home, "Library", "Application Support", "Pebble", "config", "bots.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		b.Fatalf("mkdir config: %v", err)
	}

	// Realistic multi-bot Pebble config (~45 KB JSON) with http.apiToken.
	type botEntry struct {
		ID           string            `json:"id"`
		Name         string            `json:"name"`
		Provider     string            `json:"provider"`
		Model        string            `json:"model"`
		SystemPrompt string            `json:"systemPrompt"`
		Tags         []string          `json:"tags"`
		Env          map[string]string `json:"env"`
	}
	bots := make([]botEntry, 60)
	for i := range bots {
		bots[i] = botEntry{
			ID:           fmt.Sprintf("bot-%02d", i),
			Name:         fmt.Sprintf("Workspace Assistant %02d", i),
			Provider:     "anthropic",
			Model:        "claude-sonnet-4-20250514",
			SystemPrompt: "You are a helpful local assistant running on a Pebble node with access to local tools, memory, and workspace files. Follow project conventions strictly.",
			Tags:         []string{"local", "workspace", "daemon", "mesh"},
			Env: map[string]string{
				"PEBBLE_WORKSPACE": fmt.Sprintf("/Users/example/projects/app-%02d", i),
				"PEBBLE_LOG_LEVEL": "info",
				"PEBBLE_REGION":    "us-west-2",
			},
		}
	}
	payload := map[string]any{
		"version": 2,
		"bots":    bots,
		"http": map[string]any{
			"host":     "127.0.0.1",
			"port":     3789,
			"apiToken": "pbl_audit_bench_token_0123456789abcdef",
		},
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		b.Fatalf("marshal bots.json: %v", err)
	}
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		b.Fatalf("write bots.json: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tok := DiscoverPebbleAPIToken(home)
		if tok != "pbl_audit_bench_token_0123456789abcdef" {
			b.Fatalf("unexpected token %q", tok)
		}
	}
}

func BenchmarkAuditIsTimestampNewer(b *testing.B) {
	pairs := [][2]string{
		{"2026-12-18T06:25:10Z", "2026-12-18T06:25:10Z"},
		{"2026-12-18T06:25:11Z", "2026-12-18T06:25:10Z"},
		{"2026-12-18T06:25:09Z", "2026-12-18T06:25:10Z"},
		{"2026-12-18T06:25:10.123456789Z", "2026-12-18T06:25:10.123456789Z"},
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink bool
	for i := 0; i < b.N; i++ {
		p := pairs[i&3]
		sink = isTimestampNewer(p[0], p[1])
	}
	_ = sink
}

func BenchmarkAuditDiscoverLocalPebble(b *testing.B) {
	home := b.TempDir()
	pebbleDir := filepath.Join(home, ".pebble")
	if err := os.MkdirAll(pebbleDir, 0o700); err != nil {
		b.Fatalf("mkdir .pebble: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pebbleDir, "agent-vault.token"), []byte("tok\n"), 0o600); err != nil {
		b.Fatalf("write token: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		info := DiscoverLocalPebble(home)
		if !info.Detected || !info.HasPebbleDir || !info.HasAgentToken {
			b.Fatalf("unexpected LocalPebbleInfo: %+v", info)
		}
	}
}

func TestAuditSyncWithPebbleArchiveCacheInvalidation(t *testing.T) {
	// Run sequentially so concurrent Argon2id (64MiB x 4 threads) tests do not contend under -race.
	ctx := context.Background()
	archivePath := filepath.Join(t.TempDir(), DefaultSharedArchiveName)
	const passphrase = "audit-invalidation-passphrase"

	v1 := newTestVaultService(t, t.TempDir(), "host-1", nil, nil)
	v2 := newTestVaultService(t, t.TempDir(), "host-2", nil, nil)

	if _, err := v1.UpsertItem(vault.UpsertInput{
		Kind:     vault.KindWebsiteLogin,
		Title:    "Initial",
		URL:      "https://initial.example.com",
		Username: "u1",
		Password: strPtr("p1"),
	}); err != nil {
		t.Fatalf("v1 UpsertItem: %v", err)
	}

	s1, err := SyncWithPebbleArchive(ctx, v1, archivePath, passphrase)
	if err != nil || !s1.ArchiveUpdated || s1.PushedItems != 1 {
		t.Fatalf("initial sync failed: stats=%+v err=%v", s1, err)
	}

	// Steady-state cached hit must be a no-op.
	s2, err := SyncWithPebbleArchive(ctx, v1, archivePath, passphrase)
	if err != nil || s2.ArchiveUpdated || s2.PulledItems != 0 || s2.PushedItems != 0 {
		t.Fatalf("expected steady-state no-op, got stats=%+v err=%v", s2, err)
	}

	// Wrong passphrase must bypass cache and fail decryption.
	if _, err := SyncWithPebbleArchive(ctx, v1, archivePath, "wrong-passphrase"); err == nil {
		t.Fatal("expected decryption error with wrong passphrase")
	}

	// Local vault change must bypass cache and push new item.
	if _, err := v1.UpsertItem(vault.UpsertInput{
		Kind:     vault.KindWebsiteLogin,
		Title:    "Second",
		URL:      "https://second.example.com",
		Username: "u2",
		Password: strPtr("p2"),
	}); err != nil {
		t.Fatalf("v1 second UpsertItem: %v", err)
	}
	s3, err := SyncWithPebbleArchive(ctx, v1, archivePath, passphrase)
	if err != nil || !s3.ArchiveUpdated || s3.PushedItems != 1 {
		t.Fatalf("expected push after local mutation, got stats=%+v err=%v", s3, err)
	}

	// External archive update by v2 must invalidate v1's cache and pull item.
	v2Item, err := v2.UpsertItem(vault.UpsertInput{
		Kind:     vault.KindWebsiteLogin,
		Title:    "FromV2",
		URL:      "https://v2.example.com",
		Username: "u3",
		Password: strPtr("p3"),
	})
	if err != nil {
		t.Fatalf("v2 UpsertItem: %v", err)
	}
	if _, err := SyncWithPebbleArchive(ctx, v2, archivePath, passphrase); err != nil {
		t.Fatalf("v2 sync: %v", err)
	}
	s4, err := SyncWithPebbleArchive(ctx, v1, archivePath, passphrase)
	if err != nil || s4.PulledItems < 1 {
		t.Fatalf("expected v1 to pull updated archive items, got stats=%+v err=%v", s4, err)
	}
	rev, err := v1.RevealItem(v2Item.ID)
	if err != nil || rev.Secret.Password != "p3" {
		t.Fatalf("expected v1 to contain v2 item after cache invalidation, got rev=%+v err=%v", rev, err)
	}
}

func TestAuditDiscoverPebbleAPITokenCacheInvalidation(t *testing.T) {
	t.Setenv("PEBBLE_API_TOKEN", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	home := t.TempDir()
	cfgPath := filepath.Join(home, "Library", "Application Support", "Pebble", "config", "bots.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"http":{"apiToken":"tok-v1"}}`), 0o600); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	if got := DiscoverPebbleAPIToken(home); got != "tok-v1" {
		t.Fatalf("got %q, want tok-v1", got)
	}
	if got := DiscoverPebbleAPIToken(home); got != "tok-v1" {
		t.Fatalf("cached got %q, want tok-v1", got)
	}
	// Update file with different content/size -> must invalidate immediately.
	if err := os.WriteFile(cfgPath, []byte(`{"http":{"apiToken":"tok-v2-updated"}}`), 0o600); err != nil {
		t.Fatalf("write v2: %v", err)
	}
	if got := DiscoverPebbleAPIToken(home); got != "tok-v2-updated" {
		t.Fatalf("after update got %q, want tok-v2-updated", got)
	}
}

func TestAuditIsTimestampNewerEdgeCases(t *testing.T) {
	cases := []struct {
		cand, cur string
		want      bool
	}{
		{"2026-12-18T06:25:10Z", "2026-12-18T06:25:10Z", false},
		{"2026-12-18T06:25:11Z", "2026-12-18T06:25:10Z", true},
		{"2026-12-18T06:25:09Z", "2026-12-18T06:25:10Z", false},
		{"2026-12-18T06:25:10.5Z", "2026-12-18T06:25:10Z", true},
		{"2026-12-18T06:25:10Z", "2026-12-18T06:25:10.5Z", false},
		{"2026-12-18T14:25:11+08:00", "2026-12-18T06:25:10Z", true},
		{"2024-02-29T12:00:00Z", "2024-02-28T23:59:59Z", true},
		{"2026-02-31T12:00:00Z", "2026-02-28T23:59:59Z", false},
		{"not-a-timestamp", "2026-12-18T06:25:10Z", false},
		{"2026-12-18T06:25:10Z", "not-a-timestamp", true},
		{"not-a-timestamp", "not-a-timestamp", false},
	}
	for _, tc := range cases {
		if got := isTimestampNewer(tc.cand, tc.cur); got != tc.want {
			t.Errorf("isTimestampNewer(%q, %q) = %v, want %v", tc.cand, tc.cur, got, tc.want)
		}
	}
}
