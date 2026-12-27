package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/jarvisluk/pebble-kit/desktop"
)

func TestSingleflightRecheckSkipsFreshCache(t *testing.T) {
	t.Parallel()

	t.Run("getDisplays", func(t *testing.T) {
		var calls atomic.Int64
		srv := New(Config{
			DisplaysFn: func(context.Context) []DisplayInfo {
				calls.Add(1)
				return []DisplayInfo{{ID: "main", Name: "Display 1", Width: 1920, Height: 1080, Primary: true}}
			},
		})
		defer srv.Close()

		// Prime cache.
		got := srv.getDisplays(context.Background())
		if len(got) != 1 || calls.Load() != 1 {
			t.Fatalf("warmup got=%d calls=%d, want 1/1", len(got), calls.Load())
		}
		// Calling getDisplays when cache is fresh should hit outer cache.
		got2 := srv.getDisplays(context.Background())
		if len(got2) != 1 || calls.Load() != 1 {
			t.Fatalf("second got=%d calls=%d, want 1/1", len(got2), calls.Load())
		}
		// Simulate stale-read caller entering displaysFlight directly after cache population.
		fnPtr := srv.displaysFnPtr()
		res, err := srv.fetchDisplaysSingleflight(context.Background(), fnPtr)
		if err != nil {
			t.Fatalf("fetchDisplaysSingleflight err: %v", err)
		}
		if len(res) != 1 || calls.Load() != 1 {
			t.Fatalf("singleflight recheck got=%d calls=%d, want 1/1", len(res), calls.Load())
		}
	})

	t.Run("inspectLocalPermissionsCached", func(t *testing.T) {
		var calls atomic.Int64
		srv := New(Config{})
		srv.listPermissionsFn = func(context.Context) (*desktop.PermissionsResponse, error) {
			calls.Add(1)
			return &desktop.PermissionsResponse{
				Platform: "darwin",
				Items:    []desktop.PermissionItem{{ID: "screen_recording", Status: "granted"}},
			}, nil
		}
		defer srv.Close()

		if _, err := srv.inspectLocalPermissionsCached(context.Background()); err != nil {
			t.Fatalf("warmup err: %v", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("warmup calls=%d, want 1", calls.Load())
		}
		if _, err := srv.fetchLocalPermissionsSingleflight(context.Background(), srv.listPermissionsFnPtr()); err != nil {
			t.Fatalf("singleflight recheck err: %v", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("singleflight recheck calls=%d, want 1", calls.Load())
		}
	})

	t.Run("handleInfo", func(t *testing.T) {
		var dispCalls atomic.Int64
		srv := New(Config{
			Hostname: "test-host",
			PermissionsFn: func(context.Context) PermissionsSummary {
				return PermissionsSummary{Platform: "darwin", ScreenRecording: true, Accessibility: true}
			},
			DisplaysFn: func(context.Context) []DisplayInfo {
				dispCalls.Add(1)
				return []DisplayInfo{{ID: "main", Name: "Display 1", Width: 1920, Height: 1080, Primary: true}}
			},
		})
		defer srv.Close()

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/info", nil)
		srv.handleInfo(rec, req)
		if rec.Code != http.StatusOK || dispCalls.Load() != 1 {
			t.Fatalf("warmup code=%d dispCalls=%d, want 200/1", rec.Code, dispCalls.Load())
		}
		if _, err := srv.buildInfoPayload(req.Context(), srv.permissionsFnPtr(), srv.listPermissionsFnPtr(), srv.displaysFnPtr(), srv.currentMeshID()); err != nil {
			t.Fatalf("buildInfoPayload err: %v", err)
		}
		if dispCalls.Load() != 1 {
			t.Fatalf("singleflight recheck dispCalls=%d, want 1", dispCalls.Load())
		}
	})

	t.Run("handleMeshPeersList", func(t *testing.T) {
		srv := New(Config{Hostname: "test-host"})
		defer srv.Close()

		req := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
		req.Host = "127.0.0.1:7890"
		rec := httptest.NewRecorder()
		srv.handleMeshPeersList(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("warmup code=%d, want 200", rec.Code)
		}
		// Force re-entry with a fresh cache: should reuse cached bytes pointer.
		cached := srv.peersRespCache.Load()
		if cached == nil {
			t.Fatal("expected cached peersRespCache")
		}
		raw, err := srv.buildMeshPeersResponse(req, srv.resolveHostPort(req), srv.lanIPsFnPtr(), srv.pebbleClient != nil)
		if err != nil {
			t.Fatalf("buildMeshPeersResponse err: %v", err)
		}
		if len(raw) == 0 || &raw[0] != &cached.jsonBytes[0] {
			t.Fatalf("expected singleflight recheck to return cached jsonBytes slice")
		}
	})
}

func BenchmarkSingleflightRecheck_Displays(b *testing.B) {
	srv := New(Config{
		DisplaysFn: func(context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Display 1", Width: 1920, Height: 1080, Primary: true}}
		},
	})
	defer srv.Close()
	_ = srv.getDisplays(context.Background())
	fnPtr := srv.displaysFnPtr()
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := srv.fetchDisplaysSingleflight(ctx, fnPtr); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSingleflightRecheck_LocalPerms(b *testing.B) {
	srv := New(Config{})
	srv.listPermissionsFn = func(context.Context) (*desktop.PermissionsResponse, error) {
		return &desktop.PermissionsResponse{
			Platform: "darwin",
			Items:    []desktop.PermissionItem{{ID: "screen_recording", Status: "granted"}},
		}, nil
	}
	defer srv.Close()
	_, _ = srv.inspectLocalPermissionsCached(context.Background())
	fnPtr := srv.listPermissionsFnPtr()
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := srv.fetchLocalPermissionsSingleflight(ctx, fnPtr); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSingleflightRecheck_Info(b *testing.B) {
	srv := New(Config{
		Hostname: "bench-host",
		PermissionsFn: func(context.Context) PermissionsSummary {
			return PermissionsSummary{Platform: "darwin", ScreenRecording: true, Accessibility: true}
		},
		DisplaysFn: func(context.Context) []DisplayInfo {
			return []DisplayInfo{{ID: "main", Name: "Display 1", Width: 1920, Height: 1080, Primary: true}}
		},
	})
	defer srv.Close()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/info", nil)
	srv.handleInfo(rec, req)
	permsPtr := srv.permissionsFnPtr()
	listPermsPtr := srv.listPermissionsFnPtr()
	displaysPtr := srv.displaysFnPtr()
	meshID := srv.currentMeshID()
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := srv.buildInfoPayload(ctx, permsPtr, listPermsPtr, displaysPtr, meshID); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSingleflightRecheck_MeshPeers(b *testing.B) {
	srv := New(Config{Hostname: "bench-host"})
	defer srv.Close()
	req := httptest.NewRequest(http.MethodGet, "/api/mesh/peers", nil)
	req.Host = "127.0.0.1:7890"
	rec := httptest.NewRecorder()
	srv.handleMeshPeersList(rec, req)
	hostPort := srv.resolveHostPort(req)
	lanFnPtr := srv.lanIPsFnPtr()
	pebbleLinked := srv.pebbleClient != nil

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := srv.buildMeshPeersResponse(req, hostPort, lanFnPtr, pebbleLinked); err != nil {
			b.Fatal(err)
		}
	}
}
