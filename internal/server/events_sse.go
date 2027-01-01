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
	sseEmptyJSONBytes       = []byte("{}")
	sseNullJSONBytes        = []byte("null")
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

	// Replay ring must still receive frames when count == 0 so clients
	// reconnecting with Last-Event-Id / ?since= observe events published during
	// a brief disconnect.
	if payload == nil {
		frame := b.broker.Publish(eventType, sseNullJSONBytes)
		if disconnect && frame != nil {
			b.disconnectSeq.Store(frame.Seq)
		}
		return count
	}

	p := jsonEncPool.Get().(*pooledJSONEncoder)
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

var (
	vaultChangedCreatedJSON  = []byte(`{"action":"created"}`)
	vaultChangedUpdatedJSON  = []byte(`{"action":"updated"}`)
	vaultChangedDeletedJSON  = []byte(`{"action":"deleted"}`)
	vaultChangedImportedJSON = []byte(`{"action":"imported"}`)
)

func (s *Server) broadcastVaultChanged(action, id string) {
	if s.events == nil {
		return
	}
	if id == "" {
		switch action {
		case "created":
			s.events.publishRawInternal("vault_changed", vaultChangedCreatedJSON, false)
			return
		case "updated":
			s.events.publishRawInternal("vault_changed", vaultChangedUpdatedJSON, false)
			return
		case "deleted":
			s.events.publishRawInternal("vault_changed", vaultChangedDeletedJSON, false)
			return
		case "imported":
			s.events.publishRawInternal("vault_changed", vaultChangedImportedJSON, false)
			return
		}
	}
	var stackBuf [160]byte
	b := append(stackBuf[:0], `{"action":`...)
	b = appendJSONString(b, action)
	if id != "" {
		b = append(b, `,"id":`...)
		b = appendJSONString(b, id)
	}
	b = append(b, '}')
	s.events.publishRawInternal("vault_changed", b, false)
}

func (s *Server) broadcastPeersUpdated(reason, peerID string) {
	if s.events == nil {
		return
	}
	var stackBuf [160]byte
	b := append(stackBuf[:0], `{"reason":`...)
	b = appendJSONString(b, reason)
	if peerID != "" {
		b = append(b, `,"peerId":`...)
		b = appendJSONString(b, peerID)
	}
	b = append(b, '}')
	s.events.publishRawInternal("peers_updated", b, false)
}

func (s *Server) broadcastTerminalUpdated(action, id, target string) {
	if s.events == nil {
		return
	}
	var stackBuf [224]byte
	b := append(stackBuf[:0], `{"action":`...)
	b = appendJSONString(b, action)
	b = append(b, `,"id":`...)
	b = appendJSONString(b, id)
	b = append(b, `,"target":`...)
	b = appendJSONString(b, target)
	b = append(b, '}')
	s.events.publishRawInternal("terminal_updated", b, false)
}

func (s *Server) broadcastTerminalClosed(id string) {
	if s.events == nil {
		return
	}
	var stackBuf [128]byte
	b := append(stackBuf[:0], `{"id":`...)
	b = appendJSONString(b, id)
	b = append(b, '}')
	s.events.publishRawInternal("terminal_closed", b, false)
}

// appendJSONStringValue appends a JSON-quoted string value to dst without
// reflection or map allocations on the SSE bridge hot path.
func appendJSONStringValue(dst []byte, s string) []byte {
	dst = append(dst, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"', '\\':
			dst = append(dst, '\\', c)
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\r':
			dst = append(dst, '\\', 'r')
		case '\t':
			dst = append(dst, '\\', 't')
		default:
			if c < 0x20 {
				dst = append(dst, ' ')
			} else {
				dst = append(dst, c)
			}
		}
	}
	return append(dst, '"')
}

func appendDaemonSourceJSON(dst []byte, key, val, sourceEvent string) []byte {
	dst = append(dst, `{"`...)
	dst = append(dst, key...)
	dst = append(dst, `":"`...)
	dst = append(dst, val...)
	dst = append(dst, `","sourceEvent":`...)
	dst = appendJSONStringValue(dst, sourceEvent)
	return append(dst, '}')
}

// asciiLowerIfNeeded lowercases an already-trimmed string without allocating
// when s is already lowercase ASCII.
func asciiLowerIfNeeded(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 0x80 {
			return strings.ToLower(s)
		}
	}
	return s
}

// asciiLowerTrim trims ASCII whitespace and lowercases s without allocating
// when s is already trimmed lowercase ASCII (the common daemon SSE case).
func asciiLowerTrim(s string) string {
	return asciiLowerIfNeeded(strings.TrimSpace(s))
}

// handleDaemonSSEEvent bridges upstream Pebble host-daemon SSE events from
// pebble-kit/sseclient into PRD's ssebroker so connected Web/native clients
// receive sub-millisecond state updates with already-invalidated daemon HTTP caches.
func (s *Server) handleDaemonSSEEvent(event, _ string, data []byte) {
	if s == nil || s.events == nil {
		return
	}
	ev := strings.TrimSpace(event)
	if ev == "" {
		return
	}
	lower := asciiLowerIfNeeded(ev)
	payload := data
	if len(payload) == 0 {
		payload = sseEmptyJSONBytes
	}

	switch lower {
	case "peers_updated", "vault_changed", "pairing_request", "pairing_request_resolved",
		"settings_changed", "resync_required", "desktop", "desktop_target", "takeover":
		s.broadcastRawEvent(lower, payload)
		if lower == "pairing_request" {
			s.notifyPairingRequest()
		}
	case "nodes_changed":
		s.broadcastRawEvent("peers_updated", payload)
	case "ready":
		s.broadcastRawEvent("daemon_ready", payload)
	default:
		var stackBuf [256]byte
		switch {
		case strings.Contains(lower, "vault") || strings.Contains(lower, "autofill"):
			s.broadcastRawEvent("vault_changed", appendDaemonSourceJSON(stackBuf[:0], "action", "daemon_sse", ev))
		case strings.Contains(lower, "node") || strings.Contains(lower, "peer") || strings.Contains(lower, "cluster") ||
			strings.Contains(lower, "mesh") || strings.Contains(lower, "host") || strings.Contains(lower, "pair") ||
			strings.Contains(lower, "status") || strings.Contains(lower, "device") || strings.Contains(lower, "permission"):
			s.broadcastRawEvent("peers_updated", appendDaemonSourceJSON(stackBuf[:0], "reason", "daemon_sse", ev))
		case strings.Contains(lower, "setting"):
			s.broadcastRawEvent("settings_changed", appendDaemonSourceJSON(stackBuf[:0], "reason", "daemon_sse", ev))
		default:
			// Forward any other upstream daemon event verbatim so live :3789
			// events are never silently dropped by :7890.
			s.broadcastRawEvent(lower, payload)
		}
	}
}

func resolveSSEFlusher(w http.ResponseWriter) (func(), bool) {
	if flusher, ok := w.(http.Flusher); ok {
		return flusher.Flush, true
	}
	cur := w
	for {
		u, ok := cur.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil, false
		}
		cur = u.Unwrap()
		if cur == nil {
			return nil, false
		}
		if flusher, ok := cur.(http.Flusher); ok {
			rc := http.NewResponseController(w)
			return func() {
				if rc.Flush() != nil {
					flusher.Flush()
				}
			}, true
		}
	}
}

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flush, ok := resolveSSEFlusher(w)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	lastID := headerFirstFast(r.Header, "Last-Event-Id")
	if lastID == "" {
		lastID = queryParamFast(r.URL.RawQuery, "since")
	}

	ctx := r.Context()
	if peerID := requestPeerID(r); peerID != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		unreg := s.peerSessions.register(peerID, cancel)
		defer unreg()
	}

	sub := s.events.broker.Subscribe(lastID)
	s.events.subCount.Add(1)
	defer func() {
		s.events.subCount.Add(-1)
		sub.Close()
	}()

	if ctx.Err() != nil {
		return
	}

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
	flush()

	interval := s.sseHeartbeatInterval
	if interval <= 0 {
		interval = defaultSSEHeartbeatInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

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
				flush()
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
				flush()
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
				flush()
			}
			if shouldDisconnect {
				return
			}
		case <-ticker.C:
			if _, err := w.Write(sseKeepaliveBytes); err != nil {
				return
			}
			flush()
		}
	}
}
