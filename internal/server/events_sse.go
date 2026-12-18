package server

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const defaultSSEHeartbeatInterval = 20 * time.Second

var (
	sseConnectedBytes       = []byte(": connected\n\n")
	sseKeepaliveBytes       = []byte(": keepalive\n\n")
	sseContentTypeHeader    = []string{"text/event-stream"}
	sseCacheControlHeader   = []string{"no-cache"}
	sseConnectionHeader     = []string{"keep-alive"}
	sseAccelBufferingHeader = []string{"no"}
)

type sseEvent struct {
	Event      string
	Data       []byte
	Frame      []byte
	Disconnect bool
}

type eventBroker struct {
	mu          sync.Mutex
	subscribers map[chan sseEvent]struct{}
	snap        atomic.Pointer[[]chan sseEvent]
	subCount    atomic.Int64
}

func newEventBroker() *eventBroker {
	return &eventBroker{
		subscribers: make(map[chan sseEvent]struct{}),
	}
}

func (b *eventBroker) rebuildSnapLocked() {
	if len(b.subscribers) == 0 {
		b.snap.Store(nil)
		return
	}
	list := make([]chan sseEvent, 0, len(b.subscribers))
	for ch := range b.subscribers {
		list = append(list, ch)
	}
	b.snap.Store(&list)
}

func (b *eventBroker) subscribe() (chan sseEvent, func()) {
	ch := make(chan sseEvent, 16)
	b.mu.Lock()
	b.subscribers[ch] = struct{}{}
	b.rebuildSnapLocked()
	b.subCount.Add(1)
	b.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			if _, ok := b.subscribers[ch]; ok {
				delete(b.subscribers, ch)
				b.rebuildSnapLocked()
				b.subCount.Add(-1)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsub
}

func (b *eventBroker) publish(eventType string, payload any) {
	b.publishInternal(eventType, payload, false)
}

func (b *eventBroker) publishAndDisconnect(eventType string, payload any) int {
	return b.publishInternal(eventType, payload, true)
}

func buildSSEFrame(eventType string, data []byte) []byte {
	frame := make([]byte, 0, len("event: \ndata: \n\n")+len(eventType)+len(data))
	frame = append(frame, "event: "...)
	frame = append(frame, eventType...)
	frame = append(frame, "\ndata: "...)
	frame = append(frame, data...)
	frame = append(frame, "\n\n"...)
	return frame
}

func (b *eventBroker) publishRawInternal(eventType string, data []byte, disconnect bool) int {
	if b == nil {
		return 0
	}
	snapPtr := b.snap.Load()
	if snapPtr == nil {
		return 0
	}
	subs := *snapPtr
	if len(subs) == 0 {
		return 0
	}
	ev := sseEvent{
		Event:      eventType,
		Data:       data,
		Frame:      buildSSEFrame(eventType, data),
		Disconnect: disconnect,
	}

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
			// Drop for slow consumers so publishers never block.
		}
	}
	return len(subs)
}

func (b *eventBroker) publishInternal(eventType string, payload any, disconnect bool) int {
	if b == nil {
		return 0
	}
	snapPtr := b.snap.Load()
	if snapPtr == nil {
		return 0
	}
	subs := *snapPtr
	if len(subs) == 0 {
		return 0
	}

	// Single-buffer SSE frame encoding: marshal JSON directly into a pooled encoder
	// buffer after "event: ...\ndata: ", avoiding separate json.Marshal + buildSSEFrame
	// double allocation and copy.
	p := jsonEncPool.Get().(*pooledJSONEncoder)
	p.buf.Reset()
	p.buf.WriteString("event: ")
	p.buf.WriteString(eventType)
	p.buf.WriteString("\ndata: ")
	dataStart := p.buf.Len()
	if err := p.enc.Encode(payload); err != nil {
		p.buf.Truncate(dataStart)
		p.buf.WriteString("{}\n")
	}
	// json.Encoder.Encode appends a single '\n'; append one more '\n' to terminate the SSE frame.
	dataEnd := p.buf.Len() - 1
	p.buf.WriteByte('\n')

	raw := p.buf.Bytes()
	frame := make([]byte, len(raw))
	copy(frame, raw)
	if p.buf.Cap() <= 64<<10 {
		p.buf.Reset()
		jsonEncPool.Put(p)
	}

	ev := sseEvent{
		Event:      eventType,
		Data:       frame[dataStart:dataEnd],
		Frame:      frame,
		Disconnect: disconnect,
	}
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
			// Drop for slow consumers so publishers never block.
		}
	}
	return len(subs)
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

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	h := w.Header()
	h["Content-Type"] = sseContentTypeHeader
	h["Cache-Control"] = sseCacheControlHeader
	h["Connection"] = sseConnectionHeader
	h["X-Accel-Buffering"] = sseAccelBufferingHeader
	w.WriteHeader(http.StatusOK)

	// Send initial comment so clients observe open stream immediately.
	_, _ = w.Write(sseConnectedBytes)
	flusher.Flush()

	ch, unsub := s.events.subscribe()
	defer unsub()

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

	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			if len(ev.Frame) > 0 {
				_, _ = w.Write(ev.Frame)
			} else {
				_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, string(ev.Data))
			}
			flusher.Flush()
			if ev.Disconnect {
				return
			}
		case <-ticker.C:
			_, _ = w.Write(sseKeepaliveBytes)
			flusher.Flush()
		}
	}
}
