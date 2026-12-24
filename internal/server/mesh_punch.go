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
	if s.meshPunchNode() == nil && s.pebbleClient != nil && !hasDesktopProxyHop(r) {
		if err := s.pebbleClient.ProxyDesktopRequest(w, r, "/api/mesh/punch"); err != nil {
			writeCodeError(w, http.StatusBadGateway, "mesh_punch_proxy_failed", err.Error())
		}
		return
	}
	mesh.NewMeshPunchHandler(mesh.MeshPunchHandlerOptions{
		Node:      s.meshPunchNode,
		WriteJSON: writeJSON,
	})(w, r)
}
