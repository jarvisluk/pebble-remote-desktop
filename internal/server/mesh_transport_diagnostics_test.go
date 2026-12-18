package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/mesh/pathmgr"
)

func TestMeshTransportDiagnosticsEndpointAndDualLaneSnapshot(t *testing.T) {
	srv, cleanup := newTestServer(t, &testProber{}, &testInjector{})
	defer cleanup()

	pm := srv.PathManager()
	dialOK := func(_ context.Context, c pathmgr.Candidate) (any, error) {
		return "conn-" + c.ID, nil
	}

	// Dial both bulk (TCP/TLS 443) and media (LAN QUIC/UDP) lanes for peer-1.
	ctx := context.Background()
	if _, err := pm.DialPeer(ctx, "peer-1", pathmgr.LaneBulk, []pathmgr.Candidate{
		{ID: "bulk-tls", Addr: "relay.example.com:443", Class: pathmgr.TransportTCPTLS443, Lane: pathmgr.LaneBulk},
	}, dialOK); err != nil {
		t.Fatalf("DialPeer bulk failed: %v", err)
	}
	if _, err := pm.EnableMediaLane(ctx, "peer-1", []pathmgr.Candidate{
		{ID: "media-lan", Addr: "192.168.1.50:3789", Class: pathmgr.TransportLAN, Lane: pathmgr.LaneMedia},
	}, dialOK); err != nil {
		t.Fatalf("EnableMediaLane failed: %v", err)
	}

	// Format a multi-protocol mesh:// URI with quic, tcp, wss, and h2 endpoints.
	id, err := mesh.GenerateIdentity()
	if err != nil {
		t.Fatalf("GenerateIdentity: %v", err)
	}
	targetURI := mesh.FormatMeshEndpoints(id.PeerID, "192.168.1.50:3789", []mesh.EndpointRecord{
		{Proto: "wss", Addr: "relay.example.com:443", Path: "/mesh/ws", Priority: 30},
		{Proto: "quic", Addr: "192.168.1.50:3789", Priority: 10},
		{Proto: "tcp", Addr: "relay.example.com:443", SNI: "edge.example.com", Priority: 20},
		{Proto: "h2", Addr: "relay.example.com:443", Path: "/mesh/h2", Priority: 40},
	})

	h := hostTestHandler(srv)
	rec := doJSON(t, h, http.MethodGet, "/api/mesh/transport-status?uri="+url.QueryEscape(targetURI), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/transport-status status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var diag MeshTransportDiagnostics
	if err := json.Unmarshal(rec.Body.Bytes(), &diag); err != nil {
		t.Fatalf("unmarshal transport diagnostics: %v", err)
	}

	wantProtos := []string{"quic", "tcp_tls", "wss", "l7"}
	if !reflect.DeepEqual(diag.SupportedProtocols, wantProtos) {
		t.Fatalf("SupportedProtocols = %v, want %v", diag.SupportedProtocols, wantProtos)
	}
	if !diag.DualLaneSupported {
		t.Fatalf("expected DualLaneSupported=true")
	}
	if len(diag.Peers) != 1 {
		t.Fatalf("len(Peers) = %d, want 1", len(diag.Peers))
	}
	p := diag.Peers[0]
	if p.PeerID != "peer-1" || !p.DualLaneActive {
		t.Fatalf("unexpected peer dual-lane state: %+v", p)
	}
	if p.Bulk.Class != pathmgr.TransportTCPTLS443 || !p.Bulk.Active {
		t.Fatalf("unexpected bulk lane snapshot: %+v", p.Bulk)
	}
	if p.Media == nil || p.Media.Class != pathmgr.TransportLAN || !p.Media.Active {
		t.Fatalf("unexpected media lane snapshot: %+v", p.Media)
	}

	if diag.ParsedTarget == nil {
		t.Fatalf("expected ParsedTarget to be populated")
	}
	if diag.ParsedTarget.PeerID != id.PeerID.String() {
		t.Fatalf("ParsedTarget.PeerID = %q, want %q", diag.ParsedTarget.PeerID, id.PeerID.String())
	}
	if len(diag.ParsedTarget.Endpoints) != 4 {
		t.Fatalf("len(ParsedTarget.Endpoints) = %d, want 4", len(diag.ParsedTarget.Endpoints))
	}
	// Verify endpoints are sorted by priority: quic (10), tcp (20), wss (30), h2 (40).
	gotOrder := []string{
		diag.ParsedTarget.Endpoints[0].Proto,
		diag.ParsedTarget.Endpoints[1].Proto,
		diag.ParsedTarget.Endpoints[2].Proto,
		diag.ParsedTarget.Endpoints[3].Proto,
	}
	wantOrder := []string{"quic", "tcp", "wss", "h2"}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("sorted endpoint protos = %v, want %v", gotOrder, wantOrder)
	}

	// Invalid URI returns 400 Bad Request.
	badRec := doJSON(t, h, http.MethodGet, "/api/mesh/transport-status?uri="+url.QueryEscape("not-a-mesh-uri"), nil)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid uri status = %d, want 400", badRec.Code)
	}
}
