package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
)

const (
	peerOfferBroadcastConcurrency = 8
	peerOfferBroadcastTimeout     = 2 * time.Second
)

var sharedPeerOfferClient = &http.Client{
	Timeout: peerOfferBroadcastTimeout,
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	},
}

func (s *Server) collectTrustedPeerUpdateInfo() []update.PeerInfo {
	if s.meshPairing == nil {
		return nil
	}
	s.meshPairing.mu.RLock()
	localPeers := s.meshPairing.snapshotPeersLocked()
	s.meshPairing.mu.RUnlock()

	out := make([]update.PeerInfo, 0, len(localPeers))
	for _, p := range localPeers {
		if p.IsSelf {
			continue
		}
		if p.Online != nil && !*p.Online {
			continue
		}
		if strings.TrimSpace(p.HostURL) == "" && strings.TrimSpace(p.Version) == "" {
			continue
		}
		out = append(out, update.PeerInfo{
			PeerID:  p.PeerID,
			Version: p.Version,
			OS:      p.OS,
			Arch:    p.Arch,
			HostURL: p.HostURL,
		})
	}
	return out
}

// CheckPeersForUpdate evaluates trusted online Mesh peers for a newer version
// and follows via self-bundle -> release-artifact -> GitHub Releases fallback when enabled.
func (s *Server) CheckPeersForUpdate(ctx context.Context) update.PeerOfferResult {
	return s.UpdateManager().CheckPeersForUpdate(ctx, s.collectTrustedPeerUpdateInfo())
}

// broadcastUpdatePeerOffer pushes a best-effort update offer notification to trusted online peers.
func (s *Server) broadcastUpdatePeerOffer(ctx context.Context, version, baseURL string) {
	peers := s.collectTrustedPeerUpdateInfo()
	if len(peers) == 0 || strings.TrimSpace(version) == "" {
		return
	}
	payload, err := json.Marshal(update.PeerOffer{
		PeerID:  s.nodeID,
		Version: version,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Source:  "peer_push",
	})
	if err != nil {
		return
	}
	sem := make(chan struct{}, peerOfferBroadcastConcurrency)
	var wg sync.WaitGroup
	for _, p := range peers {
		hostURL := strings.TrimSpace(p.HostURL)
		if hostURL == "" {
			continue
		}
		endpoint := strings.TrimRight(hostURL, "/") + "/api/update/peer-offer"
		tok := strings.TrimSpace(p.AuthToken)
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()

			reqCtx, cancel := context.WithTimeout(ctx, peerOfferBroadcastTimeout)
			defer cancel()
			req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
			if reqErr != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			if tok != "" {
				req.Header.Set("Authorization", "Bearer "+tok)
			}
			resp, doErr := sharedPeerOfferClient.Do(req)
			if doErr == nil {
				_ = resp.Body.Close()
			}
		}()
	}
	wg.Wait()
}
