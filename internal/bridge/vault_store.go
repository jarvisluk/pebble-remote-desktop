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
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, err
	}
	if len(raw) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(raw, &s.state); err != nil {
		return nil, err
	}
	if s.state.Records == nil {
		s.state.Records = make(map[string]vault.StoredRecord)
	}
	if s.state.Meta == nil {
		s.state.Meta = make(map[string]string)
	}
	if n := len(s.state.Audits); n > 0 {
		if n > maxStoredVaultAudits {
			n = maxStoredVaultAudits
		}
		s.auditRing = make([]vault.AuditEntry, maxStoredVaultAudits)
		for i := 0; i < n; i++ {
			s.auditRing[i] = s.state.Audits[n-1-i]
		}
		s.auditHead = n % maxStoredVaultAudits
		s.auditCount = n
	}
	return s, nil
}

func (s *FileVaultStore) persistLocked() error {
	if s.path == "" {
		return nil
	}
	if !s.dirEnsured {
		if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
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
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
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
