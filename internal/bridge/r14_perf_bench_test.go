package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestR14NewDaemonRequestParity(t *testing.T) {
	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "tok-r14",
	})
	ctx := context.Background()
	body := []byte(`{"focus":{"app":"Safari"}}`)

	got, err := client.newDaemonRequest(ctx, http.MethodPost, "/api/autofill/match", "target=local", body)
	if err != nil {
		t.Fatalf("newDaemonRequest: %v", err)
	}
	want, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:3789/api/autofill/match?target=local", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequestWithContext: %v", err)
	}
	if got.Method != want.Method || got.URL.String() != want.URL.String() || got.Host != want.Host || got.ContentLength != want.ContentLength {
		t.Fatalf("mismatch: got=(%s %s host=%s cl=%d) want=(%s %s host=%s cl=%d)",
			got.Method, got.URL.String(), got.Host, got.ContentLength,
			want.Method, want.URL.String(), want.Host, want.ContentLength)
	}
	gotBody, err := io.ReadAll(got.Body)
	if err != nil || !bytes.Equal(gotBody, body) {
		t.Fatalf("body mismatch: got=%q err=%v", string(gotBody), err)
	}
}

func TestR14RevealVaultItemTOTPParity(t *testing.T) {
	payload := `{"item":{"id":"it-1","title":"GitHub","username":"alice","hosts":["github.com"],"tags":["work"]},"secret":{"password":"super-secret","totpSecret":"JBSWY3DPEHPK3PXP","note":"backup codes","env":{"A":"1","B":"2"}}}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer ts.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    ts.URL,
		Token:      "tok-r14",
		HTTPClient: ts.Client(),
	})

	secret, status, err := client.RevealVaultItemTOTP(context.Background(), "it-1")
	if err != nil || status != http.StatusOK || secret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("RevealVaultItemTOTP got=(%q, %d, %v)", secret, status, err)
	}
}

func TestR14ProxyAutofillGetNoBody(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/autofill/probe" || r.URL.RawQuery != "target=local" {
			t.Errorf("unexpected upstream request %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"isSecureField":true}`))
	}))
	defer ts.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:    ts.URL,
		Token:      "tok-r14",
		HTTPClient: ts.Client(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/autofill/probe?target=local", http.NoBody)
	rec := httptest.NewRecorder()
	if err := client.ProxyAutofillRequest(rec, req); err != nil {
		t.Fatalf("ProxyAutofillRequest: %v", err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != `{"isSecureField":true}` {
		t.Fatalf("unexpected response code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func BenchmarkR14_NewDaemonRequest_Legacy(b *testing.B) {
	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "tok-r14",
	})
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, client.baseURL+"/api/autofill/probe?target=local", nil)
		if err != nil || req == nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkR14_NewDaemonRequest_Fast(b *testing.B) {
	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "tok-r14",
	})
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req, err := client.newDaemonRequest(ctx, http.MethodGet, "/api/autofill/probe", "target=local", nil)
		if err != nil || req == nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkR14_RevealTOTPDecode_Legacy(b *testing.B) {
	raw := []byte(`{"item":{"id":"it-1","title":"GitHub","username":"alice","hosts":["github.com","api.github.com"],"tags":["work","prod"]},"secret":{"password":"super-secret-password-value","totpSecret":"JBSWY3DPEHPK3PXP","note":"recovery codes line 1\nline 2","env":{"API_KEY":"k1","API_SECRET":"s2"}}}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			b.Fatal(err)
		}
		sec, _ := out["secret"].(map[string]any)
		tok, _ := sec["totpSecret"].(string)
		if tok == "" {
			b.Fatal("missing totp")
		}
	}
}

func BenchmarkR14_RevealTOTPDecode_Fast(b *testing.B) {
	raw := []byte(`{"item":{"id":"it-1","title":"GitHub","username":"alice","hosts":["github.com","api.github.com"],"tags":["work","prod"]},"secret":{"password":"super-secret-password-value","totpSecret":"JBSWY3DPEHPK3PXP","note":"recovery codes line 1\nline 2","env":{"API_KEY":"k1","API_SECRET":"s2"}}}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var out revealVaultItemTOTPResponse
		if err := json.Unmarshal(raw, &out); err != nil {
			b.Fatal(err)
		}
		if out.Secret.TOTPSecret == "" {
			b.Fatal("missing totp")
		}
	}
}

func BenchmarkR14_NormalizeMeshPeers(b *testing.B) {
	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL:           "http://127.0.0.1:3789",
		RemoteDesktopPort: "7890",
	})
	status := &clusterStatusResponse{
		SelfHostID: "host-0",
		Peers:      make([]clusterPeerRecord, 32),
	}
	peerIPs := make(map[string]string, 32)
	for i := range status.Peers {
		id := "host-" + string(rune('a'+(i%26)))
		status.Peers[i] = clusterPeerRecord{
			ID:               id,
			PeerID:           "12D3KooW" + id,
			Name:             "Workstation " + id,
			OS:               "darwin",
			Arch:             "arm64",
			Online:           true,
			IsSelf:           i == 0,
			AllowPeerView:    true,
			AllowPeerControl: true,
			SourceKind:       "host",
			LastSyncAt:       "2026-12-18T12:00:00Z",
		}
		peerIPs["12D3KooW"+id] = "192.168.1.42"
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		peers := client.normalizeMeshPeers(status, peerIPs)
		if len(peers) != 32 {
			b.Fatalf("len=%d", len(peers))
		}
	}
}
