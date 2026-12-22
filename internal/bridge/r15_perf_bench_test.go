package bridge

import (
	"fmt"
	"path/filepath"
	"sort"
	"testing"

	"github.com/jarvisluk/pebble-kit/vault"
)

func TestR15FileVaultStoreAuditRingAndPersistence(t *testing.T) {
	t.Parallel()
	tmpPath := filepath.Join(t.TempDir(), "vault.json")
	store, err := NewFileVaultStore(tmpPath)
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}

	const testAuditCap = 32
	store.auditCap = testAuditCap
	total := testAuditCap + 25
	for i := 1; i <= total; i++ {
		if err := store.AppendVaultAudit(vault.AuditEntry{
			Action:  fmt.Sprintf("act-%d", i),
			ActorID: "tester",
		}); err != nil {
			t.Fatalf("AppendVaultAudit(%d): %v", i, err)
		}
	}

	got, err := store.ListVaultAudit(10)
	if err != nil {
		t.Fatalf("ListVaultAudit: %v", err)
	}
	if len(got) != 10 {
		t.Fatalf("expected 10 entries, got %d", len(got))
	}
	if got[0].ID != int64(total) || got[0].Action != fmt.Sprintf("act-%d", total) {
		t.Fatalf("unexpected newest entry: %+v", got[0])
	}
	if got[9].ID != int64(total-9) {
		t.Fatalf("unexpected 10th entry: %+v", got[9])
	}

	all, err := store.ListVaultAudit(0)
	if err != nil || len(all) != testAuditCap {
		t.Fatalf("expected %d entries, got %d (err=%v)", testAuditCap, len(all), err)
	}

	// Verify disk round-trip preserves exact newest-first ordering.
	reloaded, err := NewFileVaultStore(tmpPath)
	if err != nil {
		t.Fatalf("reload NewFileVaultStore: %v", err)
	}
	reloadedAll, err := reloaded.ListVaultAudit(0)
	if err != nil || len(reloadedAll) != testAuditCap {
		t.Fatalf("reloaded len=%d err=%v", len(reloadedAll), err)
	}
	if reloadedAll[0].ID != all[0].ID || reloadedAll[len(reloadedAll)-1].ID != all[len(all)-1].ID {
		t.Fatalf("reloaded order mismatch: first=%d/%d last=%d/%d",
			reloadedAll[0].ID, all[0].ID, reloadedAll[len(reloadedAll)-1].ID, all[len(all)-1].ID)
	}
}

func TestR15FileVaultStoreSnapshotActiveAliasing(t *testing.T) {
	store, err := NewFileVaultStore("")
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}
	for i := 0; i < 20; i++ {
		_ = store.UpsertVaultRecord(vault.StoredRecord{
			ID:        fmt.Sprintf("id-%02d", i),
			UpdatedAt: fmt.Sprintf("2026-12-18T16:%02d:00Z", i),
		})
	}
	active, err := store.ListVaultRecords(false)
	if err != nil || len(active) != 20 {
		t.Fatalf("active len=%d err=%v", len(active), err)
	}
	if active[0].ID != "id-19" || active[19].ID != "id-00" {
		t.Fatalf("unexpected sort order: first=%s last=%s", active[0].ID, active[19].ID)
	}

	// Soft-delete one record and verify active excludes it while all includes it.
	_ = store.UpsertVaultRecord(vault.StoredRecord{
		ID:        "id-19",
		UpdatedAt: "2026-12-18T16:19:00Z",
		DeletedAt: "2026-12-18T16:20:00Z",
	})
	active2, _ := store.ListVaultRecords(false)
	all2, _ := store.ListVaultRecords(true)
	if len(active2) != 19 || len(all2) != 20 {
		t.Fatalf("expected active=19 all=20, got %d/%d", len(active2), len(all2))
	}
}

func BenchmarkR15VaultAuditAppend_Before_ShiftSlice(b *testing.B) {
	audits := make([]vault.AuditEntry, maxStoredVaultAudits)
	entry := vault.AuditEntry{Action: "reveal", ActorID: "owner"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copy(audits[1:], audits[:len(audits)-1])
		entry.ID = int64(i + 1)
		audits[0] = entry
	}
}

func BenchmarkR15VaultAuditAppend_After_RingBuffer(b *testing.B) {
	store, _ := NewFileVaultStore("")
	for i := 0; i < maxStoredVaultAudits; i++ {
		_ = store.AppendVaultAudit(vault.AuditEntry{Action: "seed", ActorID: "owner"})
	}
	entry := vault.AuditEntry{Action: "reveal", ActorID: "owner"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := store.AppendVaultAudit(entry); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkR15VaultSnapshotBuild_Before_SortSliceDup(b *testing.B) {
	records := make(map[string]vault.StoredRecord, 200)
	for i := 0; i < 200; i++ {
		id := fmt.Sprintf("rec-%03d", i)
		records[id] = vault.StoredRecord{
			ID:        id,
			UpdatedAt: fmt.Sprintf("2026-12-18T%02d:%02d:00Z", i/60, i%60),
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		all := make([]vault.StoredRecord, 0, len(records))
		for _, rec := range records {
			all = append(all, rec)
		}
		sort.Slice(all, func(a, c int) bool {
			if all[a].UpdatedAt != all[c].UpdatedAt {
				return all[a].UpdatedAt > all[c].UpdatedAt
			}
			return all[a].ID < all[c].ID
		})
		active := make([]vault.StoredRecord, 0, len(all))
		for _, rec := range all {
			if rec.DeletedAt == "" {
				active = append(active, rec)
			}
		}
		_ = active
	}
}

func BenchmarkR15VaultSnapshotBuild_After_SlicesSortAlias(b *testing.B) {
	store, _ := NewFileVaultStore("")
	for i := 0; i < 200; i++ {
		id := fmt.Sprintf("rec-%03d", i)
		store.state.Records[id] = vault.StoredRecord{
			ID:        id,
			UpdatedAt: fmt.Sprintf("2026-12-18T%02d:%02d:00Z", i/60, i%60),
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := store.buildSnapshotLocked()
		_ = snap
	}
}
