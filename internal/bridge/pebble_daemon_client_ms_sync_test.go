package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiscoverPebbleAPITokenExpandsEnvAndSiblingDotEnv(t *testing.T) {
	t.Setenv("PEBBLE_API_TOKEN", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	t.Run("expands from sibling config/.env", func(t *testing.T) {
		home := t.TempDir()
		cfgDir := filepath.Join(home, ".config", "bot-hub", "config")
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, "bots.json"), []byte(`{"http":{"apiToken":"${ACER_PEBBLE_TOKEN}"}}`), 0o600); err != nil {
			t.Fatalf("write bots.json: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, ".env"), []byte("# comment\nexport ACER_PEBBLE_TOKEN=\"acer-secret-123\"\n"), 0o600); err != nil {
			t.Fatalf("write .env: %v", err)
		}

		got := DiscoverPebbleAPIToken(home)
		if got != "acer-secret-123" {
			t.Fatalf("DiscoverPebbleAPIToken = %q, want %q", got, "acer-secret-123")
		}
	})

	t.Run("expands from parent .env", func(t *testing.T) {
		home := t.TempDir()
		appDir := filepath.Join(home, ".config", "Pebble")
		cfgDir := filepath.Join(appDir, "config")
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, "bots.json"), []byte(`{"http":{"apiToken":"${PEBBLE_API_TOKEN}"}}`), 0o600); err != nil {
			t.Fatalf("write bots.json: %v", err)
		}
		if err := os.WriteFile(filepath.Join(appDir, ".env"), []byte("PEBBLE_API_TOKEN='parent-env-token'\n"), 0o600); err != nil {
			t.Fatalf("write parent .env: %v", err)
		}

		got := DiscoverPebbleAPIToken(home)
		if got != "parent-env-token" {
			t.Fatalf("DiscoverPebbleAPIToken = %q, want %q", got, "parent-env-token")
		}
	})

	t.Run("expands from process env var before .env", func(t *testing.T) {
		home := t.TempDir()
		cfgDir := filepath.Join(home, ".config", "bot-hub", "config")
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, "bots.json"), []byte(`{"http":{"apiToken":"${CUSTOM_DAEMON_TOK}"}}`), 0o600); err != nil {
			t.Fatalf("write bots.json: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, ".env"), []byte("CUSTOM_DAEMON_TOK=from-dotenv\n"), 0o600); err != nil {
			t.Fatalf("write .env: %v", err)
		}
		t.Setenv("CUSTOM_DAEMON_TOK", "from-process-env")

		got := DiscoverPebbleAPIToken(home)
		if got != "from-process-env" {
			t.Fatalf("DiscoverPebbleAPIToken = %q, want %q", got, "from-process-env")
		}
	})

	t.Run("unresolved placeholder falls back to agent-vault.token", func(t *testing.T) {
		home := t.TempDir()
		cfgDir := filepath.Join(home, ".config", "bot-hub", "config")
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, "bots.json"), []byte(`{"http":{"apiToken":"${UNRESOLVED_VAR_XYZ}"}}`), 0o600); err != nil {
			t.Fatalf("write bots.json: %v", err)
		}
		pebbleDir := filepath.Join(home, ".pebble")
		if err := os.MkdirAll(pebbleDir, 0o700); err != nil {
			t.Fatalf("mkdir .pebble: %v", err)
		}
		if err := os.WriteFile(filepath.Join(pebbleDir, "agent-vault.token"), []byte("fallback-agent-tok\n"), 0o600); err != nil {
			t.Fatalf("write agent-vault.token: %v", err)
		}

		got := DiscoverPebbleAPIToken(home)
		if got != "fallback-agent-tok" {
			t.Fatalf("DiscoverPebbleAPIToken = %q, want %q", got, "fallback-agent-tok")
		}
	})
}

func TestPebbleDaemonClientSSEInvalidatesCachesAndNotifies(t *testing.T) {
	pushCh := make(chan string, 8)
	connectedCh := make(chan struct{}, 2)
	var peerFetchCount atomic.Int32
	var vaultFetchCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-sse-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/events":
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "no flusher", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(": connected\n\n"))
			flusher.Flush()
			select {
			case connectedCh <- struct{}{}:
			default:
			}
			for {
				select {
				case <-r.Context().Done():
					return
				case frame := <-pushCh:
					_, _ = w.Write([]byte(frame))
					flusher.Flush()
				}
			}
		case "/api/cluster/status":
			n := peerFetchCount.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"selfHostId": "host:self",
				"peers": []map[string]any{
					{
						"id":     fmt.Sprintf("peer-%d", n),
						"name":   fmt.Sprintf("Peer %d", n),
						"online": true,
					},
				},
			})
		case "/api/vault/status":
			n := vaultFetchCount.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"totalItems": n})
		case "/api/health":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: srv.URL,
		Token:   "test-sse-token",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Warm caches before SSE connects.
	if _, err := client.FetchMeshPeers(ctx); err != nil {
		t.Fatalf("initial FetchMeshPeers: %v", err)
	}
	if _, err := client.FetchVaultStatus(ctx); err != nil {
		t.Fatalf("initial FetchVaultStatus: %v", err)
	}
	if peerFetchCount.Load() != 1 || vaultFetchCount.Load() != 1 {
		t.Fatalf("unexpected initial fetch counts: peers=%d vault=%d", peerFetchCount.Load(), vaultFetchCount.Load())
	}

	gotEvents := make(chan string, 8)
	client.StartEventSync(ctx, func(event, id string, data []byte) {
		gotEvents <- event
	})
	defer client.StopEventSync()

	select {
	case <-connectedCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for SSE client to connect")
	}

	// Re-warm caches after OnConnect invalidation.
	if _, err := client.FetchMeshPeers(ctx); err != nil {
		t.Fatalf("FetchMeshPeers after connect: %v", err)
	}
	if _, err := client.FetchVaultStatus(ctx); err != nil {
		t.Fatalf("FetchVaultStatus after connect: %v", err)
	}
	peersBefore := peerFetchCount.Load()
	vaultBefore := vaultFetchCount.Load()

	// Push peers_updated -> must immediately invalidate mesh peers cache and trigger callback.
	pushCh <- "id: e1:1\nevent: peers_updated\ndata: {\"reason\":\"peer_online\"}\n\n"
	select {
	case ev := <-gotEvents:
		if ev != "peers_updated" {
			t.Fatalf("event = %q, want peers_updated", ev)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for peers_updated callback")
	}

	if _, err := client.FetchMeshPeers(ctx); err != nil {
		t.Fatalf("FetchMeshPeers after SSE invalidation: %v", err)
	}
	if peerFetchCount.Load() != peersBefore+1 {
		t.Fatalf("expected peers cache to be invalidated immediately (fetches=%d, want %d)", peerFetchCount.Load(), peersBefore+1)
	}

	// Push vault_changed -> must immediately invalidate vault cache and trigger callback.
	pushCh <- "id: e1:2\nevent: vault_changed\ndata: {\"action\":\"updated\"}\n\n"
	select {
	case ev := <-gotEvents:
		if ev != "vault_changed" {
			t.Fatalf("event = %q, want vault_changed", ev)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for vault_changed callback")
	}

	if _, err := client.FetchVaultStatus(ctx); err != nil {
		t.Fatalf("FetchVaultStatus after SSE invalidation: %v", err)
	}
	if vaultFetchCount.Load() != vaultBefore+1 {
		t.Fatalf("expected vault cache to be invalidated immediately (fetches=%d, want %d)", vaultFetchCount.Load(), vaultBefore+1)
	}
}
