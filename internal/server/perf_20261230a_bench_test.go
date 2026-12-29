package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func BenchmarkOwnerAuthBridgeVerify200OK(b *testing.B) {
	token := strings.Repeat("c", 64)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req ownerAuthBridgeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		proof := computeOwnerAuthProof(token, req.Nonce, req.Action)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"verified":true,"method":"biometric","proof":"` + proof + `"}`))
	}))
	defer ts.Close()

	bridge := &ownerAuthBridge{
		endpointURL: ts.URL,
		token:       token,
		bridgeID:    "bench-bridge",
		client:      ts.Client(),
	}
	prompt := ownerAuthPrompt{
		Action:     ownerAuthActionApprovePairing,
		DeviceName: "Bench iPhone",
		Reason:     "Approve pairing request.",
	}
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		verified, fallback, err := bridge.Verify(ctx, prompt)
		if !verified || fallback || err != nil {
			b.Fatalf("unexpected Verify result: verified=%v fallback=%v err=%v", verified, fallback, err)
		}
	}
}

func BenchmarkOwnerAuthBridgeVerifyNon200(b *testing.B) {
	token := strings.Repeat("d", 64)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"busy","code":"unavailable"}`))
	}))
	defer ts.Close()

	bridge := &ownerAuthBridge{
		endpointURL: ts.URL,
		token:       token,
		bridgeID:    "bench-bridge-503",
		client:      ts.Client(),
	}
	prompt := ownerAuthPrompt{
		Action: ownerAuthActionSensitiveOperation,
		Reason: "Authorize action.",
	}
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		verified, fallback, err := bridge.Verify(ctx, prompt)
		if verified || !fallback || err != nil {
			b.Fatalf("unexpected Verify result: verified=%v fallback=%v err=%v", verified, fallback, err)
		}
	}
}

func BenchmarkSettingsSyncHTTPPush(b *testing.B) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"applied":false}`))
	}))
	defer ts.Close()

	payload := []byte(`{"version":1,"updatedAt":"2026-12-30T00:00:00.000000000Z","updatedBy":"mac-mini","settings":{"defaultPreset":"balanced","defaultFps":60,"audioEnabled":true,"curtainEnabled":false,"allowPeerView":true,"allowPeerControl":true},"vaultSecurity":{"vaultAutoLockSeconds":300,"clipboardClearSeconds":60}}`)
	endpoint := ts.URL + "/api/sync/settings"

	b.Run("FreshClientUndrained", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			cli := &http.Client{Timeout: 3 * time.Second}
			req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(payload))
			if err != nil {
				b.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := cli.Do(req)
			if err != nil {
				b.Fatal(err)
			}
			_ = resp.Body.Close()
		}
	})

	b.Run("SharedClientDrained", func(b *testing.B) {
		cli := &http.Client{
			Timeout: 3 * time.Second,
			Transport: &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				MaxIdleConns:        16,
				MaxIdleConnsPerHost: 4,
				IdleConnTimeout:     30 * time.Second,
			},
		}
		defer cli.CloseIdleConnections()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(payload))
			if err != nil {
				b.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := cli.Do(req)
			if err != nil {
				b.Fatal(err)
			}
			drainAndCloseBody(resp.Body, 4096)
		}
	})
}
