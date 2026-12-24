package server

import (
	"net/http"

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

func (s *Server) handleMeshPunch(w http.ResponseWriter, r *http.Request) {
	node := s.meshPunchNode()
	if node == nil && s.pebbleClient != nil && !hasDesktopProxyHop(r) {
		// ProxyDesktopRequest writes HTTP error responses via desktopProxy.ErrorHandler,
		// so do not write a second response body on error.
		_ = s.pebbleClient.ProxyDesktopRequest(w, r, "/api/mesh/punch")
		return
	}
	mesh.NewMeshPunchHandler(mesh.MeshPunchHandlerOptions{
		Node:      func() *mesh.Node { return node },
		WriteJSON: writeJSON,
	})(w, r)
}
