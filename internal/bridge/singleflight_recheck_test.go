package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDaemonSingleflightRecheckSkipsFreshCache(t *testing.T) {
	t.Parallel()

	var healthCalls, vaultStatusCalls, clusterCalls, bootstrapCalls atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health":
			healthCalls.Add(1)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/vault/status":
			vaultStatusCalls.Add(1)
			_, _ = w.Write([]byte(`{"unlocked":true,"totalItems":3}`))
		case "/api/cluster/status":
			clusterCalls.Add(1)
			_, _ = w.Write([]byte(`{"meshId":"mesh-1","hosts":[]}`))
		case "/api/bootstrap":
			bootstrapCalls.Add(1)
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	cli := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: ts.URL, Token: "tok"})
	ctx := context.Background()

	// Ping
	ok, err := cli.refreshPing(ctx)
	if err != nil || !ok || healthCalls.Load() != 1 {
		t.Fatalf("ping warmup ok=%v err=%v calls=%d", ok, err, healthCalls.Load())
	}
	if ok2, err2 := cli.refreshPing(ctx); err2 != nil || !ok2 || healthCalls.Load() != 1 {
		t.Fatalf("ping recheck ok=%v err=%v calls=%d, want true/nil/1", ok2, err2, healthCalls.Load())
	}

	// Vault status
	if _, err := cli.refreshVaultStatus(ctx); err != nil || vaultStatusCalls.Load() != 1 {
		t.Fatalf("vault status warmup err=%v calls=%d", err, vaultStatusCalls.Load())
	}
	if _, err := cli.refreshVaultStatus(ctx); err != nil || vaultStatusCalls.Load() != 1 {
		t.Fatalf("vault status recheck err=%v calls=%d, want nil/1", err, vaultStatusCalls.Load())
	}

	// Mesh peers
	if _, err := cli.refreshMeshPeersInternal(ctx, true); err != nil || clusterCalls.Load() != 1 {
		t.Fatalf("peers warmup err=%v clusterCalls=%d", err, clusterCalls.Load())
	}
	if _, err := cli.refreshMeshPeersInternal(ctx, true); err != nil || clusterCalls.Load() != 1 {
		t.Fatalf("peers recheck err=%v clusterCalls=%d, want nil/1", err, clusterCalls.Load())
	}
}

func BenchmarkDaemonSingleflightRecheck_Ping(b *testing.B) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer ts.Close()
	cli := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: ts.URL, Token: "tok"})
	ctx := context.Background()
	_, _ = cli.refreshPing(ctx)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := cli.refreshPing(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDaemonSingleflightRecheck_VaultStatus(b *testing.B) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"unlocked":true,"totalItems":3}`))
	}))
	defer ts.Close()
	cli := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: ts.URL, Token: "tok"})
	ctx := context.Background()
	_, _ = cli.refreshVaultStatus(ctx)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := cli.refreshVaultStatus(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDaemonSingleflightRecheck_MeshPeers(b *testing.B) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/cluster/status":
			_, _ = w.Write([]byte(`{"meshId":"mesh-1","hosts":[]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer ts.Close()
	cli := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: ts.URL, Token: "tok"})
	ctx := context.Background()
	_, _ = cli.refreshMeshPeersInternal(ctx, true)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := cli.refreshMeshPeersInternal(ctx, true); err != nil {
			b.Fatal(err)
		}
	}
}
