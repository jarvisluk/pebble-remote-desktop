package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const defaultSSEHeartbeatInterval = 20 * time.Second

type sseEvent struct {
	Event      string
	Data       []byte
	Disconnect bool
}

type eventBroker struct {
	mu          sync.Mutex
	subscribers map[chan sseEvent]struct{}
}

func newEventBroker() *eventBroker {
	return &eventBroker{
		subscribers: make(map[chan sseEvent]struct{}),
	}
}

func (b *eventBroker) subscribe() (chan sseEvent, func()) {
	ch := make(chan sseEvent, 16)
	b.mu.Lock()
	b.subscribers[ch] = struct{}{}
	b.mu.Unlock()

	unsub := func() {
		b.mu.Lock()
		delete(b.subscribers, ch)
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *eventBroker) publish(eventType string, payload any) {
	b.publishInternal(eventType, payload, false)
}

func (b *eventBroker) publishAndDisconnect(eventType string, payload any) int {
	return b.publishInternal(eventType, payload, true)
}

func (b *eventBroker) publishInternal(eventType string, payload any, disconnect bool) int {
	if b == nil {
		return 0
	}
	data, err := json.Marshal(payload)
	if err != nil {
		data = []byte("{}")
	}
	ev := sseEvent{
		Event:      eventType,
		Data:       data,
		Disconnect: disconnect,
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	count := len(b.subscribers)
	for ch := range b.subscribers {
		select {
		case ch <- ev:
		default:
			// Drop for slow consumers so publishers never block.
		}
	}
	return count
}

func (s *Server) broadcastEvent(eventType string, payload any) {
	if s.events == nil {
		return
	}
	s.events.publish(eventType, payload)
}

func (s *Server) broadcastEventAndDisconnect(eventType string, payload any) int {
	if s.events == nil {
		return 0
	}
	return s.events.publishAndDisconnect(eventType, payload)
}

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	// Send initial comment so clients observe open stream immediately.
	_, _ = fmt.Fprint(w, ": connected\n\n")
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
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, string(ev.Data))
			flusher.Flush()
			if ev.Disconnect {
				return
			}
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}
