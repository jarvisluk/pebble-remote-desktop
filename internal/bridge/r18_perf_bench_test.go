package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestR18VaultStatusRawJSONAndTotalItemsParity(t *testing.T) {
	payload := `{"unlocked":true,"suite":"ml-kem-768+x25519","activeKeyId":"k1","keyCount":2,"totalItems":42,"systemKeyCount":3,"sshKeyCount":5,"websiteLoginCount":30,"passkeyCount":4,"externalAgentEnabled":true,"sshAgentSockEnabled":false,"recentAudit":[{"id":1,"itemId":"i1","itemTitle":"GitHub","actorKind":"peer","actorId":"p1","action":"reveal","createdAt":"2026-12-18T00:00:00Z"}]}`
	got, ok := extractVaultTotalItemsFast([]byte(payload))
	if !ok || got != 42 {
		t.Fatalf("extractVaultTotalItemsFast = (%d, %v), want (42, true)", got, ok)
	}

	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload + "\n"))
	}))
	defer srv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: srv.URL})
	raw, err := client.FetchVaultStatusRawJSON(context.Background())
	if err != nil {
		t.Fatalf("FetchVaultStatusRawJSON error: %v", err)
	}
	if string(raw) != payload {
		t.Fatalf("raw JSON mismatch:\n got: %s\nwant: %s", string(raw), payload)
	}
	count, ok := client.FetchVaultItemCount(context.Background())
	if !ok || count != 42 {
		t.Fatalf("FetchVaultItemCount = (%d, %v), want (42, true)", count, ok)
	}
	statusMap, err := client.FetchVaultStatus(context.Background())
	if err != nil {
		t.Fatalf("FetchVaultStatus error: %v", err)
	}
	if extractVaultTotalItems(statusMap) != 42 {
		t.Fatalf("FetchVaultStatus totalItems = %v, want 42", statusMap["totalItems"])
	}
	if calls != 1 {
		t.Fatalf("expected 1 daemon HTTP call with cache hit, got %d", calls)
	}
}

func TestR18VaultStatusRawJSONRejectsInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}))
	defer srv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: srv.URL})
	if _, err := client.FetchVaultStatusRawJSON(context.Background()); err == nil {
		t.Fatalf("expected error for malformed JSON from /api/vault/status")
	}
}

var r18VaultStatusPayload = []byte(`{"unlocked":true,"suite":"ml-kem-768+x25519","activeKeyId":"k-2026-12","keyCount":3,"kemPublicFingerprint":"sha256:abcdef0123456789","totalItems":128,"systemKeyCount":4,"sshKeyCount":18,"websiteLoginCount":96,"passkeyCount":10,"externalAgentEnabled":true,"externalAgentTokenPath":"/Users/test/.pebble/agent.token","sshAgentSockEnabled":true,"sshAgentSockPath":"/Users/test/.pebble/ssh-agent.sock","recentAudit":[{"id":101,"itemId":"item-1","itemTitle":"GitHub","actorKind":"peer","actorId":"peer-1","action":"reveal","createdAt":"2026-12-18T10:00:00Z"},{"id":102,"itemId":"item-2","itemTitle":"AWS","actorKind":"peer","actorId":"peer-1","action":"reveal","createdAt":"2026-12-18T10:05:00Z"}]}`)

func BenchmarkR18VaultStatusTotalItems_LegacyUnmarshal(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var m map[string]any
		if err := json.Unmarshal(r18VaultStatusPayload, &m); err != nil {
			b.Fatal(err)
		}
		if extractVaultTotalItems(m) != 128 {
			b.Fatal("unexpected count")
		}
	}
}

func BenchmarkR18VaultStatusTotalItems_FastExtract(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		n, ok := extractVaultTotalItemsFast(r18VaultStatusPayload)
		if !ok || n != 128 {
			b.Fatal("unexpected count")
		}
	}
}

func BenchmarkR18FetchVaultStatusJSON_LegacyMapCloneMarshal(b *testing.B) {
	var parsed map[string]any
	if err := json.Unmarshal(r18VaultStatusPayload, &parsed); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cloned := cloneShallowMap(parsed)
		out, err := json.Marshal(cloned)
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR18FetchVaultStatusJSON_RawJSONCached(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(r18VaultStatusPayload)
	}))
	defer srv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: srv.URL})
	ctx := context.Background()
	if _, err := client.FetchVaultStatusRawJSON(ctx); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := client.FetchVaultStatusRawJSON(ctx)
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}
