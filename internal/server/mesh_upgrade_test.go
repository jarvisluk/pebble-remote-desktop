package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/mesh/upgrade"
)

func TestMeshUpgradeStatusAndPeerCardEndpoints(t *testing.T) {
	dir := t.TempDir()
	localID, err := mesh.LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Config{
		DataDir:    dir,
		ListenAddr: "127.0.0.1:7890",
		Hostname:   "test-macbook",
	})
	defer srv.Close()

	h := hostTestHandler(srv)

	// 1. GET /api/mesh/upgrade-status runs idempotent migration and returns schema v2 report.
	rec := doJSON(t, h, http.MethodGet, "/api/mesh/upgrade-status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/upgrade-status status=%d body=%s", rec.Code, rec.Body.String())
	}
	var report upgrade.UpgradeStatusReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.SchemaVersion != upgrade.CurrentSchemaVersion || report.NeedsMigration {
		t.Fatalf("expected migrated schema v%d, got %+v", upgrade.CurrentSchemaVersion, report)
	}
	if report.LocalCard == nil || report.LocalCard.PeerID != localID.PeerID.String() {
		t.Fatalf("expected LocalCard with peerId %s, got %+v", localID.PeerID.String(), report.LocalCard)
	}

	// 2. POST /api/mesh/peer-card rejects untrusted peer with 403.
	strangerID, err := mesh.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	strangerCard, err := upgrade.BuildPeerCardFromIdentity(strangerID, upgrade.PeerCardBuildOptions{
		DeviceName: "stranger",
		CardSeq:    1,
		Endpoints:  []string{"192.168.1.50:63223"},
	})
	if err != nil {
		t.Fatal(err)
	}
	recUntrusted := doJSON(t, h, http.MethodPost, "/api/mesh/peer-card", strangerCard)
	if recUntrusted.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for untrusted peer card, got %d body=%s", recUntrusted.Code, recUntrusted.Body.String())
	}

	// 3. POST /api/mesh/peer-card accepts trusted peer (self) and rejects replay (409).
	selfCard, err := upgrade.BuildPeerCardFromIdentity(localID, upgrade.PeerCardBuildOptions{
		DeviceName:  "test-macbook",
		CardSeq:     1,
		Endpoints:   []string{"192.168.31.6:7890"},
		TailcatAddr: "fd7a:115c:a1e0::6",
	})
	if err != nil {
		t.Fatal(err)
	}
	recOK := doJSON(t, h, http.MethodPost, "/api/mesh/peer-card", selfCard)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for trusted peer card, got %d body=%s", recOK.Code, recOK.Body.String())
	}
	recReplay := doJSON(t, h, http.MethodPost, "/api/mesh/peer-card", selfCard)
	if recReplay.Code != http.StatusConflict {
		t.Fatalf("expected 409 for replayed peer card, got %d body=%s", recReplay.Code, recReplay.Body.String())
	}

	// 4. GET /api/mesh/upgrade-status immediately reflects newly applied PeerCard (cache invalidated on POST).
	recAfterCard := doJSON(t, h, http.MethodGet, "/api/mesh/upgrade-status", nil)
	if recAfterCard.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/upgrade-status after peer-card status=%d body=%s", recAfterCard.Code, recAfterCard.Body.String())
	}
	var reportAfterCard upgrade.UpgradeStatusReport
	if err := json.Unmarshal(recAfterCard.Body.Bytes(), &reportAfterCard); err != nil {
		t.Fatalf("decode reportAfterCard: %v", err)
	}
	if len(reportAfterCard.PeerCards) != 1 || reportAfterCard.PeerCards[0].PeerID != localID.PeerID.String() {
		t.Fatalf("expected 1 PeerCard after POST invalidation, got %+v", reportAfterCard.PeerCards)
	}

	// 5. Mutating meshPairing peers bumps peersVersion and immediately invalidates upgrade-status cache.
	srv.meshPairing.mu.Lock()
	srv.meshPairing.putPeerLocked(&MeshPeer{
		ID:         "peer_legacy",
		PeerID:     "pid_legacy",
		DeviceName: "Legacy Peer",
		HostURL:    "http://192.168.1.99:7890",
		OS:         "ios",
		Arch:       "arm64",
		JoinedAt:   "2026-12-18T00:00:00Z",
		LastSeenAt: "2026-12-18T00:00:00Z",
	})
	srv.meshPairing.mu.Unlock()

	recAfterPeer := doJSON(t, h, http.MethodGet, "/api/mesh/upgrade-status", nil)
	if recAfterPeer.Code != http.StatusOK {
		t.Fatalf("GET /api/mesh/upgrade-status after peer add status=%d body=%s", recAfterPeer.Code, recAfterPeer.Body.String())
	}
	var reportAfterPeer upgrade.UpgradeStatusReport
	if err := json.Unmarshal(recAfterPeer.Body.Bytes(), &reportAfterPeer); err != nil {
		t.Fatalf("decode reportAfterPeer: %v", err)
	}
	if len(reportAfterPeer.PeerURLAudits) != 1 {
		t.Fatalf("expected 1 PeerURLAudit after peersVersion bump, got %+v", reportAfterPeer.PeerURLAudits)
	}
}
