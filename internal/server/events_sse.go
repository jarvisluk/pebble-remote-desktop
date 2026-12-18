package server

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jarvisluk/pebble-kit/ssebroker"
)

const (
	defaultSSEHeartbeatInterval = 20 * time.Second
	defaultSSEHistorySize       = 512
	defaultSSESubscriberBuffer  = 128
	sseMaxBatchDrain            = 64
)

var (
	sseConnectedBytes       = []byte(": connected\n\n")
	sseKeepaliveBytes       = []byte(": keepalive\n\n")
	sseResyncGapBytes       = ssebroker.EncodeFrame("", "resync_required", []byte(`{"reason":"history_gap"}`))
	sseResyncSlowBytes      = ssebroker.EncodeFrame("", "resync_required", []byte(`{"reason":"slow_consumer"}`))
	sseContentTypeHeader    = []string{"text/event-stream"}
	sseCacheControlHeader   = []string{"no-cache, no-transform"}
	sseConnectionHeader     = []string{"keep-alive"}
	sseAccelBufferingHeader = []string{"no"}
)

// eventBroker wraps pebble-kit/ssebroker.Broker, adding epoch:seq event IDs,
// Last-Event-ID replay ring, batch-drained flushes, resync_required signaling,
// and disconnect-after-publish support for terminal events like mesh_left.
type eventBroker struct {
	broker        *ssebroker.Broker
	subCount      atomic.Int64
	disconnectSeq atomic.Uint64
}

func newEventBroker() *eventBroker {
	return &eventBroker{
		broker: ssebroker.New(ssebroker.Config{
			HistorySize:       defaultSSEHistorySize,
			SubscriberBuffer:  defaultSSESubscriberBuffer,
			HeartbeatInterval: defaultSSEHeartbeatInterval,
			ResyncEventName:   "resync_required",
		}),
	}
}

func (b *eventBroker) subscribe() (<-chan *ssebroker.Frame, func()) {
	sub := b.broker.Subscribe("")
	b.subCount.Add(1)
	var once atomic.Bool
	return sub.Events(), func() {
		if once.CompareAndSwap(false, true) {
			b.subCount.Add(-1)
			sub.Close()
		}
	}
}

func (b *eventBroker) close() {
	if b == nil || b.broker == nil {
		return
	}
	b.broker.Close()
}

func (b *eventBroker) publish(eventType string, payload any) {
	b.publishInternal(eventType, payload, false)
}

func (b *eventBroker) publishAndDisconnect(eventType string, payload any) int {
	return b.publishInternal(eventType, payload, true)
}

func (b *eventBroker) publishRawInternal(eventType string, data []byte, disconnect bool) int {
	if b == nil || b.broker == nil {
		return 0
	}
	count := b.broker.SubscriberCount()
	frame := b.broker.Publish(eventType, data)
	if disconnect && frame != nil {
		b.disconnectSeq.Store(frame.Seq)
	}
	return count
}

func (b *eventBroker) publishInternal(eventType string, payload any, disconnect bool) int {
	if b == nil || b.broker == nil {
		return 0
	}
	count := b.broker.SubscriberCount()

	p := jsonEncPool.Get().(*pooledJSONEncoder)
	p.buf.Reset()
	if err := p.enc.Encode(payload); err != nil {
		p.buf.Reset()
		p.buf.WriteString("{}\n")
	}
	raw := p.buf.Bytes()
	if len(raw) > 0 && raw[len(raw)-1] == '\n' {
		raw = raw[:len(raw)-1]
	}
	frame := b.broker.Publish(eventType, raw)
	if p.buf.Cap() <= 64<<10 {
		p.buf.Reset()
		jsonEncPool.Put(p)
	}
	if disconnect && frame != nil {
		b.disconnectSeq.Store(frame.Seq)
	}
	return count
}

func (s *Server) broadcastEvent(eventType string, payload any) {
	if s.events == nil {
		return
	}
	s.events.publish(eventType, payload)
}

func (s *Server) broadcastRawEvent(eventType string, rawJSON []byte) {
	if s.events == nil {
		return
	}
	s.events.publishRawInternal(eventType, rawJSON, false)
}

func (s *Server) broadcastEventAndDisconnect(eventType string, payload any) int {
	if s.events == nil {
		return 0
	}
	return s.events.publishAndDisconnect(eventType, payload)
}

func (s *Server) broadcastRawEventAndDisconnect(eventType string, rawJSON []byte) int {
	if s.events == nil {
		return 0
	}
	return s.events.publishRawInternal(eventType, rawJSON, true)
}

// handleDaemonSSEEvent bridges upstream Pebble host-daemon SSE events from
// pebble-kit/sseclient into PRD's ssebroker so connected Web/native clients
// receive 0ms state updates with already-invalidated daemon HTTP caches.
func (s *Server) handleDaemonSSEEvent(event, _ string, data []byte) {
	if s == nil || s.events == nil {
		return
	}
	ev := strings.TrimSpace(event)
	lower := strings.ToLower(ev)
	payload := data
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}

	switch lower {
	case "peers_updated", "vault_changed", "pairing_request", "pairing_request_resolved", "settings_changed", "resync_required":
		s.broadcastRawEvent(lower, payload)
	default:
		switch {
		case strings.Contains(lower, "vault") || strings.Contains(lower, "autofill"):
			s.broadcastEvent("vault_changed", map[string]any{"action": "daemon_sse", "sourceEvent": ev})
		case strings.Contains(lower, "peer") || strings.Contains(lower, "cluster") || strings.Contains(lower, "mesh") ||
			strings.Contains(lower, "host") || strings.Contains(lower, "pair") || strings.Contains(lower, "status") ||
			strings.Contains(lower, "device") || strings.Contains(lower, "permission"):
			s.broadcastEvent("peers_updated", map[string]any{"reason": "daemon_sse", "sourceEvent": ev})
		case strings.Contains(lower, "setting"):
			s.broadcastEvent("settings_changed", map[string]any{"reason": "daemon_sse", "sourceEvent": ev})
		}
	}
}

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	lastID := r.Header.Get("Last-Event-ID")
	if lastID == "" {
		lastID = r.URL.Query().Get("since")
	}

	sub := s.events.broker.Subscribe(lastID)
	s.events.subCount.Add(1)
	defer func() {
		s.events.subCount.Add(-1)
		sub.Close()
	}()

	h := w.Header()
	h["Content-Type"] = sseContentTypeHeader
	h["Cache-Control"] = sseCacheControlHeader
	h["Connection"] = sseConnectionHeader
	h["X-Accel-Buffering"] = sseAccelBufferingHeader
	w.WriteHeader(http.StatusOK)

	// Send initial comment so clients observe open stream immediately.
	if _, err := w.Write(sseConnectedBytes); err != nil {
		return
	}

	var lastSeq uint64
	if sub.NeedsInitialResync() {
		if _, err := w.Write(sseResyncGapBytes); err != nil {
			return
		}
	} else if replay := sub.Replay(); len(replay) > 0 {
		for _, f := range replay {
			if _, err := w.Write(f.Wire); err != nil {
				return
			}
			lastSeq = f.Seq
		}
	}
	flusher.Flush()

	interval := s.sseHeartbeatInterval
	if interval <= 0 {
		interval = defaultSSEHeartbeatInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	ctx := r.Context()
	if peerID := requestPeerID(r); peerID != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		unreg := s.peerSessions.register(peerID, cancel)
		defer unreg()
	}

	eventsCh := sub.Events()
	resyncCh := sub.ResyncNotify()
	doneCh := sub.Done()

	isDisconnectFrame := func(f *ssebroker.Frame) bool {
		if f == nil {
			return false
		}
		if f.Event == "mesh_left" {
			return true
		}
		dSeq := s.events.disconnectSeq.Load()
		return dSeq > 0 && f.Seq == dSeq
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-doneCh:
			return
		case <-resyncCh:
			if sub.ConsumeResync() {
				for {
					select {
					case f := <-eventsCh:
						if f.Seq > lastSeq {
							lastSeq = f.Seq
						}
					default:
						goto emitSlowResync
					}
				}
			emitSlowResync:
				if _, err := w.Write(sseResyncSlowBytes); err != nil {
					return
				}
				flusher.Flush()
			}
		case frame := <-eventsCh:
			if sub.ConsumeResync() {
				for {
					select {
					case f := <-eventsCh:
						if f.Seq > lastSeq {
							lastSeq = f.Seq
						}
					default:
						goto emitSlowResync2
					}
				}
			emitSlowResync2:
				if _, err := w.Write(sseResyncSlowBytes); err != nil {
					return
				}
				flusher.Flush()
				continue
			}

			wrote := false
			shouldDisconnect := false
			if frame.Seq > lastSeq {
				if _, err := w.Write(frame.Wire); err != nil {
					return
				}
				lastSeq = frame.Seq
				wrote = true
				if isDisconnectFrame(frame) {
					shouldDisconnect = true
				}
			}

			// Batch-drain ready frames in the channel and flush once per burst.
			for n := 1; n < sseMaxBatchDrain && !shouldDisconnect; n++ {
				select {
				case next := <-eventsCh:
					if next.Seq > lastSeq {
						if _, err := w.Write(next.Wire); err != nil {
							return
						}
						lastSeq = next.Seq
						wrote = true
						if isDisconnectFrame(next) {
							shouldDisconnect = true
						}
					}
				default:
					n = sseMaxBatchDrain
				}
			}
			if wrote {
				flusher.Flush()
			}
			if shouldDisconnect {
				return
			}
		case <-ticker.C:
			if _, err := w.Write(sseKeepaliveBytes); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
