package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jarvisluk/pebble-kit/mesh"
)

// MeshFallbackPaths lists the production HTTP-based T3/T4 fallback endpoints
// mounted on the server mux.
var MeshFallbackPaths = []string{
	mesh.DefaultWSSMeshPath,
	mesh.DefaultH2StreamPath,
	mesh.DefaultPollPath,
}

const (
	meshPingRequestLine  = "PEBBLE-PING\n"
	meshPingResponseLine = "PEBBLE-PONG\n"
)

type fallbackStreamListener struct {
	addr     net.Addr
	acceptCh chan net.Conn
	closedCh chan struct{}
	once     sync.Once
}

func newFallbackStreamListener(addr net.Addr) *fallbackStreamListener {
	if addr == nil {
		addr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	}
	return &fallbackStreamListener{
		addr:     addr,
		acceptCh: make(chan net.Conn, 64),
		closedCh: make(chan struct{}),
	}
}

func (l *fallbackStreamListener) enqueue(c net.Conn) bool {
	select {
	case l.acceptCh <- c:
		return true
	case <-l.closedCh:
		return false
	}
}

func (l *fallbackStreamListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.acceptCh:
		return c, nil
	case <-l.closedCh:
		return nil, net.ErrClosed
	}
}

func (l *fallbackStreamListener) Close() error {
	l.once.Do(func() {
		close(l.closedCh)
	})
	return nil
}

func (l *fallbackStreamListener) Addr() net.Addr { return l.addr }

type meshFallbackHandlers struct {
	initMu    sync.Mutex
	mu        sync.Mutex
	server    *Server
	identity  *mesh.Identity
	wss       *mesh.WSSDriverHandler
	h2        *mesh.H2StreamHandler
	poll      *mesh.PollHandler
	httpLn    *fallbackStreamListener
	httpSrv   *http.Server
	sessions  map[*mesh.MuxSession]struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	ready     bool
	closed    bool
	initError error
}

func (s *Server) resolvePersistedMeshIdentity() (*mesh.Identity, error) {
	if s != nil && s.meshIdentity != nil {
		pid := s.meshIdentity.PeerID.String()
		s.meshLocalPeerID.Store(&pid)
		return s.meshIdentity, nil
	}
	if s != nil {
		if dir := trimASCIIWhitespace(s.dataDir); dir != "" {
			id, err := mesh.LoadOrCreateIdentity(dir)
			if err != nil {
				return nil, err
			}
			if id != nil {
				pid := id.PeerID.String()
				s.meshLocalPeerID.Store(&pid)
			}
			return id, nil
		}
	}
	// Ephemeral fallback only when no MeshIdentity or DataDir was provided (e.g. unit tests).
	id, err := mesh.GenerateIdentity()
	if err == nil && id != nil && s != nil {
		pid := id.PeerID.String()
		s.meshLocalPeerID.Store(&pid)
	}
	return id, err
}

func (m *meshFallbackHandlers) ensureInit(s *Server) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return net.ErrClosed
	}
	if m.ready {
		m.mu.Unlock()
		return nil
	}
	if m.initError != nil {
		err := m.initError
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()

	m.initMu.Lock()
	defer m.initMu.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return net.ErrClosed
	}
	if m.ready {
		m.mu.Unlock()
		return nil
	}
	if m.initError != nil {
		err := m.initError
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()

	id, err := s.resolvePersistedMeshIdentity()
	if err != nil {
		m.mu.Lock()
		m.initError = err
		m.mu.Unlock()
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	httpLn := newFallbackStreamListener(nil)
	localPeerID := id.PeerID
	httpSrv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ConnContext: func(cctx context.Context, c net.Conn) context.Context {
			if mp, ok := c.(interface{ PeerID() mesh.PeerID }); ok {
				peer := mp.PeerID()
				if !peer.IsZero() {
					return context.WithValue(cctx, mtlsPeerPrincipalCtxKey{}, authPrincipal{
						IsHost: peer == localPeerID,
						PeerID: peer.String(),
					})
				}
			}
			return cctx
		},
	}

	isTrusted := func(peer mesh.PeerID) bool {
		if peer.IsZero() {
			return false
		}
		if peer == localPeerID {
			return true
		}
		return s.isTrustedPeerID(peer.String())
	}

	onSess := func(ds *mesh.DriverMuxSession) {
		if ds == nil {
			return
		}
		if err := m.serveDriverSession(ds, mesh.ClassRelayWSS); err != nil {
			_ = ds.Close()
		}
	}

	wssH, err := mesh.NewWSSDriverHandler(mesh.WSSDriverConfig{
		Identity:      id,
		IsTrustedPeer: isTrusted,
	}, onSess)
	if err != nil {
		cancel()
		_ = httpLn.Close()
		m.mu.Lock()
		m.initError = err
		m.mu.Unlock()
		return err
	}
	l7Cfg := mesh.L7DriverConfig{
		Identity:      id,
		IsTrustedPeer: isTrusted,
	}
	h2H, err := mesh.NewH2StreamHandler(l7Cfg, onSess)
	if err != nil {
		_ = wssH.Close()
		cancel()
		_ = httpLn.Close()
		m.mu.Lock()
		m.initError = err
		m.mu.Unlock()
		return err
	}
	pollH, err := mesh.NewPollHandler(l7Cfg, onSess)
	if err != nil {
		_ = wssH.Close()
		_ = h2H.Close()
		cancel()
		_ = httpLn.Close()
		m.mu.Lock()
		m.initError = err
		m.mu.Unlock()
		return err
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = wssH.Close()
		_ = h2H.Close()
		_ = pollH.Close()
		cancel()
		_ = httpLn.Close()
		return net.ErrClosed
	}
	m.server = s
	m.identity = id
	m.httpLn = httpLn
	m.httpSrv = httpSrv
	m.sessions = make(map[*mesh.MuxSession]struct{})
	m.ctx = ctx
	m.cancel = cancel
	m.wss = wssH
	m.h2 = h2H
	m.poll = pollH
	m.ready = true
	m.wg.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.wg.Done()
		_ = httpSrv.Serve(httpLn)
	}()
	return nil
}

func (m *meshFallbackHandlers) serveDriverSession(ds *mesh.DriverMuxSession, class mesh.TransportClass) error {
	if ds == nil {
		return errors.New("nil driver mux session")
	}
	peer := ds.RemotePeer
	if peer.IsZero() {
		return mesh.ErrInvalidPeerID
	}
	m.mu.Lock()
	if m.closed || !m.ready || m.server == nil {
		m.mu.Unlock()
		return net.ErrClosed
	}
	srv := m.server
	localID := m.identity.PeerID
	if peer != localID && !srv.isTrustedPeerID(peer.String()) {
		m.mu.Unlock()
		return mesh.ErrPeerUntrusted
	}
	ms, err := mesh.NewMuxSessionFromDriver(ds, mesh.LaneBulk, mesh.SessionCapabilities{
		TransportClass: class,
		Protocol:       ds.Transport,
	})
	if err != nil {
		m.mu.Unlock()
		return err
	}
	m.sessions[ms] = struct{}{}
	ctx := m.ctx
	httpLn := m.httpLn
	m.wg.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.wg.Done()
		defer func() {
			m.mu.Lock()
			delete(m.sessions, ms)
			m.mu.Unlock()
			_ = ms.CloseWithError(0, "session closed")
		}()
		for {
			kind, st, aerr := ms.AcceptStream(ctx)
			if aerr != nil {
				return
			}
			if peer != localID && !srv.isTrustedPeerID(peer.String()) {
				_ = st.Close()
				return
			}
			switch kind {
			case mesh.StreamControlRPC:
				m.wg.Add(1)
				go func(s mesh.TransportStream) {
					defer m.wg.Done()
					defer func() { _ = s.Close() }()
					serveFallbackControlPing(s)
				}(st)
			case mesh.StreamHTTP:
				if !httpLn.enqueue(st) {
					_ = st.Close()
					return
				}
			default:
				_ = st.Close()
			}
		}
	}()
	return nil
}

func serveFallbackControlPing(stream io.ReadWriteCloser) {
	r := bufio.NewReader(stream)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		if line != meshPingRequestLine {
			return
		}
		if _, err := io.WriteString(stream, meshPingResponseLine); err != nil {
			return
		}
	}
}

func (m *meshFallbackHandlers) close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	wssH, h2H, pollH := m.wss, m.h2, m.poll
	httpLn, httpSrv := m.httpLn, m.httpSrv
	cancel := m.cancel
	sessions := make([]*mesh.MuxSession, 0, len(m.sessions))
	for sess := range m.sessions {
		sessions = append(sessions, sess)
	}
	clear(m.sessions)
	m.wss, m.h2, m.poll = nil, nil, nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if wssH != nil {
		_ = wssH.Close()
	}
	if h2H != nil {
		_ = h2H.Close()
	}
	if pollH != nil {
		_ = pollH.Close()
	}
	for _, sess := range sessions {
		_ = sess.CloseWithError(0, "server closing")
	}
	if httpSrv != nil {
		_ = httpSrv.Close()
	}
	if httpLn != nil {
		_ = httpLn.Close()
	}
	m.wg.Wait()
}

func (s *Server) registerMeshFallbackRoutes() {
	if s == nil || s.mux == nil {
		return
	}
	if err := s.meshFallbacks.ensureInit(s); err != nil {
		s.logDiag("error", "mesh", "failed to initialize mesh fallback listeners", map[string]string{
			"err": err.Error(),
		})
		return
	}
	s.mux.Handle("GET "+mesh.DefaultWSSMeshPath, s.meshFallbacks.wss)
	s.mux.Handle("POST "+mesh.DefaultH2StreamPath, s.meshFallbacks.h2)
	s.mux.Handle("GET "+mesh.DefaultPollPath, s.meshFallbacks.poll)
	s.mux.Handle("POST "+mesh.DefaultPollPath, s.meshFallbacks.poll)
}

func (s *Server) closeMeshFallbacks() {
	if s == nil {
		return
	}
	s.meshFallbacks.close()
}

// MeshFallbackIdentity returns the persisted host mesh identity bound to the
// server's T2/T3/T4 fallback listeners.
func (s *Server) MeshFallbackIdentity() *mesh.Identity {
	if s == nil {
		return nil
	}
	s.meshFallbacks.mu.Lock()
	defer s.meshFallbacks.mu.Unlock()
	return s.meshFallbacks.identity
}

// ListenMeshTCPTLS starts an optional T2 TCP/TLS 1.3 mTLS + Yamux listener bound to addr.
func (s *Server) ListenMeshTCPTLS(ctx context.Context, addr string) (mesh.TransportListener, error) {
	if err := s.meshFallbacks.ensureInit(s); err != nil {
		return nil, err
	}
	id := s.MeshFallbackIdentity()
	localPeerID := id.PeerID
	drv := &mesh.TCPTLSDriver{}
	return drv.Listen(ctx, addr, mesh.SessionAuthConfig{
		Identity: id,
		IsTrustedPeer: func(peer mesh.PeerID) bool {
			if peer.IsZero() {
				return false
			}
			if peer == localPeerID {
				return true
			}
			return s.isTrustedPeerID(peer.String())
		},
	})
}
