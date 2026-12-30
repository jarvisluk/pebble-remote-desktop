package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/vault"
)

func TestFileVaultStoreReloadAndAtomicTempWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vault-store.json")

	store, err := NewFileVaultStore(path)
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}
	if err := store.UpsertVaultRecord(vault.StoredRecord{
		ID:        "rec_a",
		Title:     "Alpha Secret",
		UpdatedAt: "2026-12-30T01:00:00Z",
	}); err != nil {
		t.Fatalf("UpsertVaultRecord A: %v", err)
	}
	if err := store.SetVaultMeta("mesh", "A"); err != nil {
		t.Fatalf("SetVaultMeta A: %v", err)
	}
	if err := store.AppendVaultAudit(vault.AuditEntry{Action: "reveal", ItemID: "rec_a"}); err != nil {
		t.Fatalf("AppendVaultAudit A: %v", err)
	}

	// Ensure no leftover .tmp files remain after atomic persist.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range entries {
		if strings.HasSuffix(ent.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file %q after persist", ent.Name())
		}
	}

	rawA, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read vault A: %v", err)
	}

	// Invalid JSON must fail without corrupting existing in-memory state.
	if err := store.ReloadFromBytes([]byte("{invalid-json")); err == nil {
		t.Fatalf("expected ReloadFromBytes to reject invalid JSON")
	}
	if _, ok, _ := store.GetVaultRecord("rec_a", false); !ok {
		t.Fatalf("in-memory record must remain intact after failed ReloadFromBytes")
	}
	if got := store.GetVaultMeta("mesh"); got != "A" {
		t.Fatalf("in-memory meta = %q, want A", got)
	}

	// ReloadFromBytes(nil) clears in-memory state completely.
	if err := store.ReloadFromBytes(nil); err != nil {
		t.Fatalf("ReloadFromBytes(nil): %v", err)
	}
	recs, _ := store.ListVaultRecords(true)
	if len(recs) != 0 {
		t.Fatalf("expected 0 records after clear, got %d", len(recs))
	}
	if got := store.GetVaultMeta("mesh"); got != "" {
		t.Fatalf("expected empty meta after clear, got %q", got)
	}
	audits, _ := store.ListVaultAudit(10)
	if len(audits) != 0 {
		t.Fatalf("expected 0 audits after clear, got %d", len(audits))
	}

	// Reloading rawA restores records, meta, and audits.
	if err := store.ReloadFromBytes(rawA); err != nil {
		t.Fatalf("ReloadFromBytes(rawA): %v", err)
	}
	if rec, ok, _ := store.GetVaultRecord("rec_a", false); !ok || rec.Title != "Alpha Secret" {
		t.Fatalf("expected rec_a restored, got ok=%v rec=%+v", ok, rec)
	}
	if got := store.GetVaultMeta("mesh"); got != "A" {
		t.Fatalf("restored meta = %q, want A", got)
	}
	audits, _ = store.ListVaultAudit(10)
	if len(audits) != 1 || audits[0].ItemID != "rec_a" {
		t.Fatalf("restored audits = %+v, want 1 entry for rec_a", audits)
	}
}
