package server

import (
	"github.com/jarvisluk/pebble-kit/mesh"
)

// SetMeshPunchNodeProvider configures the optional local mesh.Node used by POST /api/mesh/punch.
func (s *Server) SetMeshPunchNodeProvider(fn func() *mesh.Node) {
	if s == nil {
		return
	}
	s.meshPunchNodeMu.Lock()
	s.meshPunchNodeFn = fn
	s.meshPunchNodeMu.Unlock()
}

func (s *Server) meshPunchNode() *mesh.Node {
	if s == nil {
		return nil
	}
	s.meshPunchNodeMu.RLock()
	fn := s.meshPunchNodeFn
	s.meshPunchNodeMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn()
}
