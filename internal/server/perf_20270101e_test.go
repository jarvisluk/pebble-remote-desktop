package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func perf20270101eSampleEnvelope() MeshSettingsEnvelope {
	lockOnSleep := true
	requireBio := false
	return MeshSettingsEnvelope{
		Version:   meshSettingsSchemaVersion,
		UpdatedAt: "2027-01-01T12:00:00.000000000Z",
		UpdatedBy: "node-alpha",
		Settings: SharedRemoteDesktopSettings{
			DefaultPreset:    "balanced",
			DefaultFPS:       60,
			AudioEnabled:     true,
			CurtainEnabled:   false,
			AllowPeerView:    true,
			AllowPeerControl: true,
		},
		VaultSecurity: VaultSecuritySyncPayload{
			VaultAutoLockSeconds:     300,
			VaultLockOnSleep:         &lockOnSleep,
			ClipboardClearSeconds:    30,
			RequireBiometricAutofill: &requireBio,
			UpdatedAt:                "2027-01-01T12:00:00.000000000Z",
			UpdatedBy:                "node-alpha",
		},
	}
}

func perf20270101eSeedFullFrameCache(s *Server, nowNano int64, expiredCount int) {
	s.frameCache = make(map[frameCacheKey]*cachedFrameEntry, maxFrameCacheItems)
	payload := []byte("fake-jpeg")
	for i := 0; i < maxFrameCacheItems; i++ {
		k := frameCacheKey{target: fmt.Sprintf("peer-%02d", i)}
		staleUntil := nowNano + int64(time.Minute)
		if i < expiredCount {
			staleUntil = nowNano - int64(time.Second)
		}
		s.frameCache[k] = &cachedFrameEntry{
			key:        k,
			jpeg:       payload,
			storedAt:   nowNano - int64(maxFrameCacheItems-i)*int64(time.Millisecond),
			freshUntil: staleUntil - int64(time.Second),
			staleUntil: staleUntil,
		}
	}
}

func TestPerf20270101eStoreFrameCacheEvictSemantics(t *testing.T) {
	t.Run("evicts_expired_non_active_preserves_active", func(t *testing.T) {
		s := &Server{}
		now := time.Now().UnixNano()
		perf20270101eSeedFullFrameCache(s, now, 3)
		// peer-00 is active and expired; peer-01, peer-02 are non-active and expired.
		s.activeVideoStreams.Store(1)
		snap := map[string]bool{"peer-00": true}
		s.activeVideoTargetsSnap.Store(&snap)

		s.storeFrameCache(frameCacheKey{target: "new-entry"}, []byte("jpeg"))

		if _, ok := s.frameCache[frameCacheKey{target: "peer-00"}]; !ok {
			t.Fatalf("expected active target peer-00 to be preserved")
		}
		if _, ok := s.frameCache[frameCacheKey{target: "peer-01"}]; ok {
			t.Fatalf("expected expired non-active peer-01 to be evicted")
		}
		if _, ok := s.frameCache[frameCacheKey{target: "peer-02"}]; ok {
			t.Fatalf("expected expired non-active peer-02 to be evicted")
		}
		if _, ok := s.frameCache[frameCacheKey{target: "new-entry"}]; !ok {
			t.Fatalf("expected new-entry to be stored")
		}
	})

	t.Run("evicts_oldest_non_active_when_none_expired", func(t *testing.T) {
		s := &Server{}
		now := time.Now().UnixNano()
		perf20270101eSeedFullFrameCache(s, now, 0)
		// peer-00 is oldest but active; peer-01 is oldest non-active.
		s.activeVideoStreams.Store(1)
		snap := map[string]bool{"peer-00": true}
		s.activeVideoTargetsSnap.Store(&snap)

		s.storeFrameCache(frameCacheKey{target: "new-entry"}, []byte("jpeg"))

		if _, ok := s.frameCache[frameCacheKey{target: "peer-00"}]; !ok {
			t.Fatalf("expected active target peer-00 to be preserved")
		}
		if _, ok := s.frameCache[frameCacheKey{target: "peer-01"}]; ok {
			t.Fatalf("expected oldest non-active peer-01 to be evicted")
		}
		if len(s.frameCache) != maxFrameCacheItems {
			t.Fatalf("expected cache len %d, got %d", maxFrameCacheItems, len(s.frameCache))
		}
	})

	t.Run("evicts_oldest_any_when_all_active", func(t *testing.T) {
		s := &Server{}
		now := time.Now().UnixNano()
		perf20270101eSeedFullFrameCache(s, now, 0)
		snap := make(map[string]bool, maxFrameCacheItems)
		for i := 0; i < maxFrameCacheItems; i++ {
			snap[fmt.Sprintf("peer-%02d", i)] = true
		}
		s.activeVideoStreams.Store(1)
		s.activeVideoTargetsSnap.Store(&snap)

		s.storeFrameCache(frameCacheKey{target: "new-entry"}, []byte("jpeg"))

		if _, ok := s.frameCache[frameCacheKey{target: "peer-00"}]; ok {
			t.Fatalf("expected oldest entry peer-00 to be evicted when all targets active")
		}
		if _, ok := s.frameCache[frameCacheKey{target: "new-entry"}]; !ok {
			t.Fatalf("expected new-entry to be stored")
		}
	})

	t.Run("handles_nil_entry_safely", func(t *testing.T) {
		s := &Server{}
		now := time.Now().UnixNano()
		perf20270101eSeedFullFrameCache(s, now, 0)
		s.frameCache[frameCacheKey{target: "peer-05"}] = nil

		s.storeFrameCache(frameCacheKey{target: "new-entry"}, []byte("jpeg"))

		if _, ok := s.frameCache[frameCacheKey{target: "peer-05"}]; ok {
			t.Fatalf("expected nil entry peer-05 to be deleted during eviction")
		}
		if _, ok := s.frameCache[frameCacheKey{target: "new-entry"}]; !ok {
			t.Fatalf("expected new-entry to be stored")
		}
	})
}

func TestPerf20270101eEnvelopeJSONParity(t *testing.T) {
	bTrue, bFalse := true, false
	cases := []struct {
		name string
		env  MeshSettingsEnvelope
	}{
		{"sample_full", perf20270101eSampleEnvelope()},
		{"zero_value_omitempty", MeshSettingsEnvelope{}},
		{
			name: "ptrs_true_and_false_mixed",
			env: MeshSettingsEnvelope{
				Version: 1,
				Settings: SharedRemoteDesktopSettings{
					DefaultPreset: "sharp",
					DefaultFPS:    30,
				},
				VaultSecurity: VaultSecuritySyncPayload{
					VaultAutoLockSeconds:     0,
					VaultLockOnSleep:         &bFalse,
					ClipboardClearSeconds:    15,
					RequireBiometricAutofill: &bTrue,
					UpdatedAt:                "2027-01-01T00:00:00Z",
				},
			},
		},
		{
			name: "escaped_and_unicode_fields",
			env: MeshSettingsEnvelope{
				Version:   1,
				UpdatedAt: "2027-01-01T00:00:00Z",
				UpdatedBy: "node<1>&\"2\"\\é",
				Settings: SharedRemoteDesktopSettings{
					DefaultPreset: "a<b>c&d\"e\\f\n\t\x01",
					DefaultFPS:    120,
				},
				VaultSecurity: VaultSecuritySyncPayload{
					UpdatedBy: "中文-peer",
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, err := json.Marshal(tc.env)
			if err != nil {
				t.Fatalf("json.Marshal failed: %v", err)
			}
			got := appendMeshSettingsEnvelopeJSON(nil, tc.env)
			if !bytes.Equal(got, want) {
				t.Fatalf("mismatch:\n got: %s\nwant: %s", got, want)
			}
		})
	}
}

func TestPerf20270101ePushSettingsEnvelopeSlowPeerDoesNotBlock(t *testing.T) {
	releaseSlow := make(chan struct{})
	slowStarted := make(chan struct{}, 1)
	fastGot := make(chan []byte, 1)

	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case slowStarted <- struct{}{}:
		default:
		}
		select {
		case <-releaseSlow:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	fastSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		select {
		case fastGot <- body:
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer fastSrv.Close()

	closeCtx, cancelClose := context.WithCancel(context.Background())
	defer cancelClose()

	s := &Server{
		closeCtx: closeCtx,
		meshPairing: &meshPairingStore{
			peers: map[string]*MeshPeer{
				"slow": {ID: "slow", HostURL: slowSrv.URL},
				"fast": {ID: "fast", HostURL: fastSrv.URL},
			},
		},
	}

	env := perf20270101eSampleEnvelope()
	s.pushSettingsEnvelopeAsync(env)

	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("slow peer never received request")
	}

	var fastBody []byte
	select {
	case fastBody = <-fastGot:
	case <-time.After(1 * time.Second):
		close(releaseSlow)
		t.Fatal("fast peer was blocked by slow peer")
	}

	close(releaseSlow)
	s.bgWG.Wait()

	want, _ := json.Marshal(env)
	if !bytes.Equal(fastBody, want) {
		t.Fatalf("fast peer payload mismatch:\n got: %s\nwant: %s", fastBody, want)
	}
}

func BenchmarkPerf20270101eStoreFrameCacheEvict_NoActive(b *testing.B) {
	s := &Server{}
	payload := []byte("fake-jpeg")
	perf20270101eSeedFullFrameCache(s, time.Now().UnixNano(), 0)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		k := frameCacheKey{target: fmt.Sprintf("new-%d", i)}
		s.storeFrameCache(k, payload)
	}
}

func BenchmarkPerf20270101eStoreFrameCacheEvict_WithActive(b *testing.B) {
	s := &Server{}
	s.activeVideoStreams.Store(1)
	snap := map[string]bool{"peer-00": true, "peer-01": true}
	s.activeVideoTargetsSnap.Store(&snap)
	payload := []byte("fake-jpeg")
	perf20270101eSeedFullFrameCache(s, time.Now().UnixNano(), 0)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		k := frameCacheKey{target: fmt.Sprintf("new-%d", i)}
		s.storeFrameCache(k, payload)
	}
}

func BenchmarkPerf20270101eMarshalEnvelopeJSON_Std(b *testing.B) {
	env := perf20270101eSampleEnvelope()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		data, err := json.Marshal(env)
		if err != nil || len(data) == 0 {
			b.Fatalf("marshal failed: %v", err)
		}
	}
}

func BenchmarkPerf20270101eMarshalEnvelopeJSON_Fast(b *testing.B) {
	env := perf20270101eSampleEnvelope()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf := settingsSyncPayloadPool.Get().(*bytes.Buffer)
		buf.Reset()
		encoded := appendMeshSettingsEnvelopeJSON(buf.AvailableBuffer(), env)
		_, _ = buf.Write(encoded)
		if buf.Len() == 0 {
			b.Fatal("empty encoded payload")
		}
		buf.Reset()
		settingsSyncPayloadPool.Put(buf)
	}
}
