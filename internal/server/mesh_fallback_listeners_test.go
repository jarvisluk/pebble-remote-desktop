package server

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
)

func TestMeshFallbackUsesPersistedHostIdentity(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	persisted, err := mesh.LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity: %v", err)
	}

	srv1 := New(Config{
		NodeID:   "rd-host-1",
		Hostname: "rd-host-1",
		DataDir:  dir,
	})
	defer srv1.Close()

	got1 := srv1.MeshFallbackIdentity()
	if got1 == nil || got1.PeerID != persisted.PeerID {
		t.Fatalf("srv1 MeshFallbackIdentity = %v, want persisted %s", got1, persisted.PeerID.ShortString())
	}

	// Second Server instance with the same DataDir must bind the exact same persisted identity.
	srv2 := New(Config{
		NodeID:   "rd-host-1",
		Hostname: "rd-host-1",
		DataDir:  dir,
	})
	defer srv2.Close()

	got2 := srv2.MeshFallbackIdentity()
	if got2 == nil || got2.PeerID != persisted.PeerID {
		t.Fatalf("srv2 MeshFallbackIdentity = %v, want persisted %s", got2, persisted.PeerID.ShortString())
	}

	// Explicit Config.MeshIdentity takes precedence.
	explicit, err := mesh.GenerateIdentity()
	if err != nil {
		t.Fatalf("GenerateIdentity: %v", err)
	}
	srv3 := New(Config{
		NodeID:       "rd-host-explicit",
		Hostname:     "rd-host-explicit",
		DataDir:      dir,
		MeshIdentity: explicit,
	})
	defer srv3.Close()

	got3 := srv3.MeshFallbackIdentity()
	if got3 == nil || got3.PeerID != explicit.PeerID {
		t.Fatalf("srv3 MeshFallbackIdentity = %v, want explicit %s", got3, explicit.PeerID.ShortString())
	}
}

func TestMeshFallbackListenersDispatchAndEnforcePeerTrust(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		proto string
		path  string
	}{
		{name: "T3_WSS", proto: "wss", path: mesh.DefaultWSSMeshPath},
		{name: "T4a_H2Stream", proto: "h2", path: mesh.DefaultH2StreamPath},
		{name: "T4b_Poll", proto: "poll", path: mesh.DefaultPollPath},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			srv := New(Config{
				NodeID:   "rd-fallback-host",
				Hostname: "rd-fallback-host",
				DataDir:  dir,
				PermissionsFn: func(context.Context) PermissionsSummary {
					return PermissionsSummary{Required: false}
				},
				DisplaysFn: func(context.Context) []DisplayInfo {
					return []DisplayInfo{{ID: "0", Name: "Main", Width: 1920, Height: 1080, Primary: true}}
				},
			})
			ts := httptest.NewUnstartedServer(srv.Handler())
			ts.EnableHTTP2 = true
			ts.StartTLS()
			defer func() {
				srv.Close()
				ts.CloseClientConnections()
				ts.Close()
			}()

			hostID := srv.MeshFallbackIdentity()
			if hostID == nil || hostID.PeerID.IsZero() {
				t.Fatal("expected non-nil persisted host MeshFallbackIdentity")
			}

			outerTLS := &tls.Config{InsecureSkipVerify: true}
			newClientNode := func() *mesh.Node {
				reg := mesh.NewDriverRegistry(
					&mesh.TCPTLSDriver{},
					&mesh.WSSDriver{OuterTLSConfig: outerTLS},
					&mesh.L7Driver{OuterTLSConfig: outerTLS},
				)
				n, err := mesh.NewNode(mesh.NodeConfig{
					ListenAddr:        "127.0.0.1:0",
					DirectDialTimeout: 150 * time.Millisecond,
					DialTimeout:       5 * time.Second,
					DriverRegistry:    reg,
				})
				if err != nil {
					t.Fatalf("NewNode client: %v", err)
				}
				return n
			}

			hostPort := strings.TrimPrefix(ts.URL, "https://")
			link := mesh.FormatMeshEndpoints(hostID.PeerID, "127.0.0.1:1", []mesh.EndpointRecord{
				{Proto: tc.proto, Addr: hostPort, Path: tc.path},
			})

			// 1. Untrusted peer must be rejected (in TLS 1.3, client handshake may finish
			// before the server's bad_certificate alert arrives, so either DialTarget or
			// the first Ping stream must fail).
			stranger := newClientNode()
			defer func() { _ = stranger.Close() }()
			untrustedCtx, untrustedCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer untrustedCancel()
			if sp, err := stranger.DialTarget(untrustedCtx, link); err == nil {
				if _, perr := stranger.Ping(untrustedCtx, sp); perr == nil {
					t.Fatalf("expected untrusted peer Ping(%s) to fail", tc.proto)
				}
			}

			// 2. Trusted paired peer succeeds on Ping (StreamControlRPC) and authenticated GET /api/info (StreamHTTP).
			trusted := newClientNode()
			defer func() { _ = trusted.Close() }()
			srv.meshPairing.mu.Lock()
			srv.meshPairing.peerIDs[strings.ToLower(trusted.PeerID().String())] = struct{}{}
			srv.meshPairing.mu.Unlock()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			gotPeer, err := trusted.DialTarget(ctx, link)
			if err != nil {
				t.Fatalf("trusted DialTarget(%s) failed: %v", tc.proto, err)
			}
			if gotPeer != hostID.PeerID {
				t.Fatalf("DialTarget peer = %s, want %s", gotPeer.ShortString(), hostID.PeerID.ShortString())
			}

			if _, err := trusted.Ping(ctx, gotPeer); err != nil {
				t.Fatalf("Ping over %s failed: %v", tc.proto, err)
			}

			httpCli := &http.Client{
				Transport: &http.Transport{
					DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
						st, serr := trusted.OpenStream(dctx, gotPeer, mesh.StreamHTTP)
						if serr != nil {
							return nil, serr
						}
						nc, ok := st.(net.Conn)
						if !ok {
							_ = st.Close()
							return nil, io.ErrUnexpectedEOF
						}
						return nc, nil
					},
				},
			}
			defer httpCli.CloseIdleConnections()

			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://mesh.local/api/info", nil)
			resp, err := httpCli.Do(req)
			if err != nil {
				t.Fatalf("GET /api/info over %s StreamHTTP: %v", tc.proto, err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "rd-fallback-host") {
				t.Fatalf("GET /api/info over %s status=%d body=%s", tc.proto, resp.StatusCode, string(body))
			}
		})
	}
}
