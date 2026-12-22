package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/vault"
)

func TestPebbleDaemonClientPingCacheAndSingleflight(t *testing.T) {
	var hits atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			select {
			case started <- struct{}{}:
			default:
			}
			<-gate
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer ts.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    ts.URL,
		Token:      "test-tok",
		HTTPClient: ts.Client(),
	})

	const workers = 8
	var wg sync.WaitGroup
	results := make([]bool, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = client.Ping(context.Background())
		}(i)
	}
	<-started
	close(gate)
	wg.Wait()

	for i, ok := range results {
		if !ok {
			t.Fatalf("worker %d: expected Ping true", i)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced upstream ping, got %d", got)
	}

	// Warm cache hit should not trigger another upstream request.
	if !client.Ping(context.Background()) {
		t.Fatal("expected cached Ping true")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected cached Ping to stay at 1 hit, got %d", got)
	}

	// Explicit invalidation forces a fresh probe.
	client.InvalidatePingCache()
	if !client.Ping(context.Background()) {
		t.Fatal("expected refreshed Ping true")
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("expected 2 hits after InvalidatePingCache, got %d", got)
	}
}

func TestPebbleDaemonClientVaultStatusCacheAndInvalidation(t *testing.T) {
	var hits atomic.Int32
	var total atomic.Int32
	total.Store(42)
	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			select {
			case started <- struct{}{}:
			default:
			}
			<-gate
		}
		w.Header().Set("Content-Type", "application/json")
		if total.Load() == 42 {
			_, _ = w.Write([]byte(`{"unlocked":true,"totalItems":42}`))
		} else {
			_, _ = w.Write([]byte(`{"unlocked":true,"totalItems":43}`))
		}
	}))
	defer ts.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    ts.URL,
		Token:      "test-tok",
		HTTPClient: ts.Client(),
	})

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			st, err := client.FetchVaultStatus(context.Background())
			if err != nil {
				errs[idx] = err
				return
			}
			if st == nil || st["totalItems"] != float64(42) {
				t.Errorf("worker %d: unexpected status %v", idx, st)
			}
		}(i)
	}
	<-started
	close(gate)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d error: %v", i, err)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced vault status fetch, got %d", got)
	}

	// FetchVaultItemCount should read from the warm cache with zero additional HTTP calls.
	count, ok := client.FetchVaultItemCount(context.Background())
	if !ok || count != 42 {
		t.Fatalf("FetchVaultItemCount = (%d, %v), want (42, true)", count, ok)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected FetchVaultItemCount to use cache (1 hit), got %d", got)
	}

	// Mutating via InvalidateVaultCache forces fresh read.
	total.Store(43)
	client.InvalidateVaultCache()
	count, ok = client.FetchVaultItemCount(context.Background())
	if !ok || count != 43 {
		t.Fatalf("after invalidation FetchVaultItemCount = (%d, %v), want (43, true)", count, ok)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("expected 2 hits after InvalidateVaultCache, got %d", got)
	}
}

func TestRingAuditSinkLen(t *testing.T) {
	sink := NewRingAuditSink(4)
	if got := sink.Len(); got != 0 {
		t.Fatalf("empty Len = %d, want 0", got)
	}
	for i := 1; i <= 7; i++ {
		_ = sink.RecordAudit(context.Background(), autofill.AuditEvent{Action: "fill"})
		want := i
		if want > 4 {
			want = 4
		}
		if got := sink.Len(); got != want {
			t.Fatalf("step %d: Len = %d, want %d", i, got, want)
		}
		if listLen := len(sink.Events()); listLen != want {
			t.Fatalf("step %d: Events len = %d, want %d", i, listLen, want)
		}
	}
}

func TestFileVaultStoreConcurrentReadsAndAuditCap(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store, err := NewFileVaultStore(filepath.Join(dir, "vault.json"))
	if err != nil {
		t.Fatalf("NewFileVaultStore: %v", err)
	}
	const testAuditCap = 32
	store.auditCap = testAuditCap
	for i := 0; i < testAuditCap+15; i++ {
		if err := store.AppendVaultAudit(vault.AuditEntry{
			Action: "read",
		}); err != nil {
			t.Fatalf("AppendVaultAudit: %v", err)
		}
	}
	audits, err := store.ListVaultAudit(testAuditCap + 50)
	if err != nil {
		t.Fatalf("ListVaultAudit: %v", err)
	}
	if got := len(audits); got != testAuditCap {
		t.Fatalf("audit len = %d, want %d", got, testAuditCap)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if _, err := store.ListVaultRecords(false); err != nil {
					t.Errorf("ListVaultRecords error: %v", err)
				}
				if _, err := store.ListVaultAudit(10); err != nil {
					t.Errorf("ListVaultAudit error: %v", err)
				}
			}
		}()
	}
	wg.Wait()
}

func BenchmarkPebbleDaemonClientPing(b *testing.B) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Microsecond) // sleep:allow simulated daemon IPC latency in benchmark
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer ts.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    ts.URL,
		Token:      "bench-tok",
		HTTPClient: ts.Client(),
	})

	// Warm once.
	if !client.Ping(context.Background()) {
		b.Fatal("expected ping true")
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !client.Ping(context.Background()) {
			b.Fatal("expected ping true")
		}
	}
}

func BenchmarkPebbleDaemonClientFetchVaultStatus(b *testing.B) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Microsecond) // sleep:allow simulated daemon IPC latency in benchmark
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"unlocked":true,"totalItems":42,"itemCounts":{"website_login":30,"ssh_key":12}}`))
	}))
	defer ts.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    ts.URL,
		Token:      "bench-tok",
		HTTPClient: ts.Client(),
	})

	// Warm once.
	if _, err := client.FetchVaultStatus(context.Background()); err != nil {
		b.Fatalf("warm FetchVaultStatus: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st, err := client.FetchVaultStatus(context.Background())
		if err != nil || st == nil {
			b.Fatalf("FetchVaultStatus: %v", err)
		}
	}
}
