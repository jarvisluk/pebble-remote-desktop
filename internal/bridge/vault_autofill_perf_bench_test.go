package bridge

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/vault"
)

func BenchmarkFileVaultStoreListRecords(b *testing.B) {
	store, err := NewFileVaultStore("")
	if err != nil {
		b.Fatalf("NewFileVaultStore: %v", err)
	}
	base := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 200; i++ {
		id := fmt.Sprintf("item-%03d", i)
		rec := vault.StoredRecord{
			ID:        id,
			Kind:      vault.KindWebsiteLogin,
			Title:     fmt.Sprintf("Service %d", i),
			URL:       fmt.Sprintf("https://service-%d.example.com/login", i),
			Username:  fmt.Sprintf("user%d@example.com", i),
			UpdatedAt: base.Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano),
		}
		if err := store.UpsertVaultRecord(rec); err != nil {
			b.Fatalf("UpsertVaultRecord: %v", err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		recs, err := store.ListVaultRecords(false)
		if err != nil || len(recs) != 200 {
			b.Fatalf("ListVaultRecords: len=%d err=%v", len(recs), err)
		}
	}
}

func BenchmarkFileVaultStoreUpsertPersist(b *testing.B) {
	tmpDir := b.TempDir()
	store, err := NewFileVaultStore(filepath.Join(tmpDir, "vault.json"))
	if err != nil {
		b.Fatalf("NewFileVaultStore: %v", err)
	}
	base := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("item-%03d", i)
		if err := store.UpsertVaultRecord(vault.StoredRecord{
			ID:        id,
			Kind:      vault.KindWebsiteLogin,
			Title:     fmt.Sprintf("Service %d", i),
			URL:       fmt.Sprintf("https://service-%d.example.com/login", i),
			Username:  fmt.Sprintf("user%d@example.com", i),
			UpdatedAt: base.Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano),
		}); err != nil {
			b.Fatalf("seed UpsertVaultRecord: %v", err)
		}
	}

	rec := vault.StoredRecord{
		ID:        "item-000",
		Kind:      vault.KindWebsiteLogin,
		Title:     "Service 0 Updated",
		URL:       "https://service-0.example.com/login",
		Username:  "user0@example.com",
		UpdatedAt: base.Add(time.Hour).Format(time.RFC3339Nano),
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := store.UpsertVaultRecord(rec); err != nil {
			b.Fatalf("UpsertVaultRecord: %v", err)
		}
	}
}

func BenchmarkRingAuditSinkRecord(b *testing.B) {
	sink := NewRingAuditSink(256)
	ctx := context.Background()
	ev := autofill.AuditEvent{
		ItemID:       "item-001",
		TargetNodeID: "mac-mini-01",
		Mode:         autofill.FillModeUserPass,
		Outcome:      "ok",
	}
	for i := 0; i < 256; i++ {
		_ = sink.RecordAudit(ctx, ev)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = sink.RecordAudit(ctx, ev)
	}
}

func BenchmarkVaultItemsToDescriptors(b *testing.B) {
	items := make([]vault.ItemSummary, 200)
	for i := range items {
		items[i] = vault.ItemSummary{
			ID:       fmt.Sprintf("item-%03d", i),
			Kind:     vault.KindWebsiteLogin,
			Title:    fmt.Sprintf("Service %d", i),
			URL:      fmt.Sprintf("https://service-%d.example.com", i),
			Username: fmt.Sprintf("user%d", i),
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := VaultItemsToDescriptors(items)
		if len(out) != 200 {
			b.Fatalf("unexpected len %d", len(out))
		}
	}
}

func TestFileVaultStoreSnapshotCacheAndInvalidation(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "vault.json")
	store, err := NewFileVaultStore(path)
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}

	if err := store.UpsertVaultRecord(vault.StoredRecord{
		ID:        "a",
		Title:     "Alpha",
		UpdatedAt: "2026-12-18T00:00:01Z",
	}); err != nil {
		t.Fatalf("Upsert a: %v", err)
	}
	if err := store.UpsertVaultRecord(vault.StoredRecord{
		ID:        "b",
		Title:     "Beta",
		UpdatedAt: "2026-12-18T00:00:02Z",
	}); err != nil {
		t.Fatalf("Upsert b: %v", err)
	}
	if err := store.UpsertVaultRecord(vault.StoredRecord{
		ID:        "c",
		Title:     "Deleted",
		UpdatedAt: "2026-12-18T00:00:03Z",
		DeletedAt: "2026-12-18T00:00:04Z",
	}); err != nil {
		t.Fatalf("Upsert c: %v", err)
	}

	active, err := store.ListVaultRecords(false)
	if err != nil {
		t.Fatalf("ListVaultRecords(false): %v", err)
	}
	if len(active) != 2 || active[0].ID != "b" || active[1].ID != "a" {
		t.Fatalf("unexpected active order: %+v", active)
	}

	// Mutating returned slice must not corrupt cached snapshot.
	active[0].Title = "Mutated"
	active2, err := store.ListVaultRecords(false)
	if err != nil || active2[0].Title != "Beta" {
		t.Fatalf("snapshot mutated through returned slice: %+v", active2)
	}

	all, err := store.ListVaultRecords(true)
	if err != nil || len(all) != 3 || all[0].ID != "c" {
		t.Fatalf("unexpected includeDeleted result: %+v", all)
	}

	// TouchVaultUsage must invalidate snapshot and update UsageCount.
	if err := store.TouchVaultUsage("a", "tester", "2026-12-18T00:01:00Z"); err != nil {
		t.Fatalf("TouchVaultUsage: %v", err)
	}
	afterTouch, err := store.ListVaultRecords(false)
	if err != nil || afterTouch[1].UsageCount != 1 {
		t.Fatalf("expected UsageCount=1 after TouchVaultUsage, got %+v", afterTouch)
	}

	// Reload from compact JSON on disk must preserve all records.
	reloaded, err := NewFileVaultStore(path)
	if err != nil {
		t.Fatalf("reload NewFileVaultStore: %v", err)
	}
	reloadedActive, err := reloaded.ListVaultRecords(false)
	if err != nil || len(reloadedActive) != 2 || reloadedActive[1].UsageCount != 1 {
		t.Fatalf("unexpected reloaded records: %+v", reloadedActive)
	}
}

func TestRingAuditSinkWraparoundOrder(t *testing.T) {
	sink := NewRingAuditSink(3)
	ctx := context.Background()
	for i := 1; i <= 5; i++ {
		_ = sink.RecordAudit(ctx, autofill.AuditEvent{ItemID: fmt.Sprintf("item-%d", i)})
	}
	if got := sink.Len(); got != 3 {
		t.Fatalf("Len() = %d, want 3", got)
	}
	events := sink.Events()
	if len(events) != 3 {
		t.Fatalf("Events() len = %d, want 3", len(events))
	}
	want := []string{"item-5", "item-4", "item-3"}
	for i, w := range want {
		if events[i].ItemID != w {
			t.Fatalf("events[%d].ItemID = %q, want %q", i, events[i].ItemID, w)
		}
	}
}
