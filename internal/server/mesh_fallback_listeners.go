package server

import (
	"context"
	"sync"

	"github.com/jarvisluk/pebble-kit/mesh"
)

// MeshFallbackPaths lists the production HTTP-based T3/T4 fallback endpoints
// mounted on the server mux.
var MeshFallbackPaths = []string{
	mesh.DefaultWSSMeshPath,
	mesh.DefaultH2StreamPath,
	mesh.DefaultPollPath,
}

type meshFallbackHandlers struct {
	mu        sync.Mutex
	identity  *mesh.Identity
	wss       *mesh.WSSDriverHandler
	h2        *mesh.H2StreamHandler
	poll      *mesh.PollHandler
	ready     bool
	initError error
}

func (m *meshFallbackHandlers) ensureInit() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ready {
		return nil
	}
	if m.initError != nil {
		return m.initError
	}
	id, err := mesh.GenerateIdentity()
	if err != nil {
		m.initError = err
		return err
	}
	onSess := func(ds *mesh.DriverMuxSession) {
		if ds != nil {
			// Keep accepted session open until closed by peer/context.
			_ = ds.Close()
		}
	}
	wssH, err := mesh.NewWSSDriverHandler(mesh.WSSDriverConfig{Identity: id}, onSess)
	if err != nil {
		m.initError = err
		return err
	}
	l7Cfg := mesh.L7DriverConfig{Identity: id}
	h2H, err := mesh.NewH2StreamHandler(l7Cfg, onSess)
	if err != nil {
		_ = wssH.Close()
		m.initError = err
		return err
	}
	pollH, err := mesh.NewPollHandler(l7Cfg, onSess)
	if err != nil {
		_ = wssH.Close()
		_ = h2H.Close()
		m.initError = err
		return err
	}
	m.identity = id
	m.wss = wssH
	m.h2 = h2H
	m.poll = pollH
	m.ready = true
	return nil
}

var defaultMeshFallbacks meshFallbackHandlers

func (s *Server) registerMeshFallbackRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	if err := defaultMeshFallbacks.ensureInit(); err != nil {
		return
	}
	s.mux.Handle(mesh.DefaultWSSMeshPath, defaultMeshFallbacks.wss)
	s.mux.Handle(mesh.DefaultH2StreamPath, defaultMeshFallbacks.h2)
	s.mux.Handle(mesh.DefaultPollPath, defaultMeshFallbacks.poll)
}

// ListenMeshTCPTLS starts an optional T2 TCP/TLS 1.3 mTLS + Yamux listener bound to addr.
func (s *Server) ListenMeshTCPTLS(ctx context.Context, addr string) (mesh.TransportListener, error) {
	if err := defaultMeshFallbacks.ensureInit(); err != nil {
		return nil, err
	}
	drv := &mesh.TCPTLSDriver{}
	return drv.Listen(ctx, addr, mesh.SessionAuthConfig{
		Identity: defaultMeshFallbacks.identity,
	})
}
