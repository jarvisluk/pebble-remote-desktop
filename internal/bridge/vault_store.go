package bridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jarvisluk/pebble-kit/vault"
)

const maxStoredVaultAudits = 500

type fileVaultState struct {
	Records map[string]vault.StoredRecord `json:"records"`
	Audits  []vault.AuditEntry            `json:"audits"`
	Meta    map[string]string             `json:"meta"`
	NextSeq int64                         `json:"nextSeq"`
}

type vaultRecordsSnapshot struct {
	active []vault.StoredRecord
	all    []vault.StoredRecord
}

// FileVaultStore is a thread-safe, JSON file-backed implementation of vault.StorageBackend.
// Only encrypted ciphertexts and redacted metadata are stored on disk.
type FileVaultStore struct {
	mu         sync.RWMutex
	path       string
	dirEnsured bool
	state      fileVaultState
	auditRing  []vault.AuditEntry
	auditHead  int
	auditCount int
	auditCap   int
	snap       atomic.Pointer[vaultRecordsSnapshot]
}

func (s *FileVaultStore) maxAudits() int {
	if s.auditCap > 0 {
		return s.auditCap
	}
	return maxStoredVaultAudits
}

var _ vault.StorageBackend = (*FileVaultStore)(nil)

// NewFileVaultStore opens or initializes a file-backed vault store at path.
// If path is empty, the store operates in-memory only (useful for tests).
func NewFileVaultStore(path string) (*FileVaultStore, error) {
	s := &FileVaultStore{
		path: strings.TrimSpace(path),
		state: fileVaultState{
			Records: make(map[string]vault.StoredRecord),
			Meta:    make(map[string]string),
		},
	}
	if s.path == "" {
		return s, nil
	}
	if err := s.ReloadFromDisk(); err != nil {
		return nil, err
	}
	return s, nil
}

// ReloadFromBytes replaces the in-memory vault state from raw JSON bytes without
// writing to disk. When raw is empty, the in-memory state is reset to empty.
// If JSON decoding fails, the existing in-memory state is left untouched.
func (s *FileVaultStore) ReloadFromBytes(raw []byte) error {
	if s == nil {
		return nil
	}
	next := fileVaultState{
		Records: make(map[string]vault.StoredRecord),
		Meta:    make(map[string]string),
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &next); err != nil {
			return err
		}
		if next.Records == nil {
			next.Records = make(map[string]vault.StoredRecord)
		}
		if next.Meta == nil {
			next.Meta = make(map[string]string)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.state = next
	capN := s.maxAudits()
	if n := len(next.Audits); n > 0 {
		if n > capN {
			n = capN
		}
		s.auditRing = make([]vault.AuditEntry, capN)
		for i := 0; i < n; i++ {
			s.auditRing[i] = next.Audits[n-1-i]
		}
		s.auditHead = n % capN
		s.auditCount = n
	} else {
		s.auditRing = nil
		s.auditHead = 0
		s.auditCount = 0
	}
	s.snap.Store(nil)
	return nil
}

// ReloadFromDisk reads the backing JSON file from disk and reloads the in-memory state.
// If the file does not exist, the in-memory state is cleared.
func (s *FileVaultStore) ReloadFromDisk() error {
	if s == nil || s.path == "" {
		return nil
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s.ReloadFromBytes(nil)
		}
		return err
	}
	return s.ReloadFromBytes(raw)
}

func (s *FileVaultStore) persistLocked() error {
	if s.path == "" {
		return nil
	}
	dir := filepath.Dir(s.path)
	if !s.dirEnsured {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		s.dirEnsured = true
	}
	if s.auditCount == 0 {
		s.state.Audits = s.state.Audits[:0]
	} else {
		if cap(s.state.Audits) < s.auditCount {
			s.state.Audits = make([]vault.AuditEntry, s.auditCount)
		} else {
			s.state.Audits = s.state.Audits[:s.auditCount]
		}
		capN := s.maxAudits()
		idx := s.auditHead - 1
		for i := 0; i < s.auditCount; i++ {
			if idx < 0 {
				idx = capN - 1
			}
			s.state.Audits[i] = s.auditRing[idx]
			idx--
		}
	}
	data, err := json.Marshal(s.state)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".vault-store-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	committed = true
	return nil
}

func (s *FileVaultStore) buildSnapshotLocked() *vaultRecordsSnapshot {
	all := make([]vault.StoredRecord, 0, len(s.state.Records))
	deletedCount := 0
	for _, rec := range s.state.Records {
		all = append(all, rec)
		if rec.DeletedAt != "" {
			deletedCount++
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].UpdatedAt != all[j].UpdatedAt {
			return all[i].UpdatedAt > all[j].UpdatedAt
		}
		return all[i].ID < all[j].ID
	})
	var active []vault.StoredRecord
	if deletedCount == 0 {
		active = all
	} else {
		active = make([]vault.StoredRecord, 0, len(all)-deletedCount)
		for i := range all {
			if all[i].DeletedAt == "" {
				active = append(active, all[i])
			}
		}
	}
	snap := &vaultRecordsSnapshot{
		active: active,
		all:    all,
	}
	s.snap.Store(snap)
	return snap
}

func (s *FileVaultStore) ListVaultRecords(includeDeleted bool) ([]vault.StoredRecord, error) {
	snap := s.snap.Load()
	if snap == nil {
		s.mu.Lock()
		snap = s.snap.Load()
		if snap == nil {
			snap = s.buildSnapshotLocked()
		}
		s.mu.Unlock()
	}

	src := snap.active
	if includeDeleted {
		src = snap.all
	}
	out := make([]vault.StoredRecord, len(src))
	copy(out, src)
	return out, nil
}

func (s *FileVaultStore) GetVaultRecord(id string, includeDeleted bool) (vault.StoredRecord, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rec, ok := s.state.Records[id]
	if !ok || (!includeDeleted && rec.DeletedAt != "") {
		return vault.StoredRecord{}, false, nil
	}
	return rec, true, nil
}

func (s *FileVaultStore) UpsertVaultRecord(rec vault.StoredRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state.Records[rec.ID] = rec
	s.snap.Store(nil)
	return s.persistLocked()
}

func (s *FileVaultStore) TouchVaultUsage(id, actor, usedAt string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.state.Records[id]
	if !ok {
		return nil
	}
	rec.LastUsedAt = usedAt
	rec.LastUsedBy = actor
	rec.UsageCount++
	s.state.Records[id] = rec
	s.snap.Store(nil)
	return s.persistLocked()
}

func (s *FileVaultStore) AppendVaultAudit(entry vault.AuditEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.state.NextSeq++
	entry.ID = s.state.NextSeq
	capN := s.maxAudits()
	if s.auditRing == nil {
		s.auditRing = make([]vault.AuditEntry, capN)
	}
	s.auditRing[s.auditHead] = entry
	s.auditHead++
	if s.auditHead >= capN {
		s.auditHead = 0
	}
	if s.auditCount < capN {
		s.auditCount++
	}
	return s.persistLocked()
}

func (s *FileVaultStore) ListVaultAudit(limit int) ([]vault.AuditEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	capN := s.maxAudits()
	n := s.auditCount
	if limit > 0 && limit < n {
		n = limit
	}
	out := make([]vault.AuditEntry, n)
	idx := s.auditHead - 1
	for i := 0; i < n; i++ {
		if idx < 0 {
			idx = capN - 1
		}
		out[i] = s.auditRing[idx]
		idx--
	}
	return out, nil
}

func (s *FileVaultStore) GetVaultMeta(key string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Meta[key]
}

func (s *FileVaultStore) SetVaultMeta(key, val string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Meta[key] = val
	return s.persistLocked()
}
