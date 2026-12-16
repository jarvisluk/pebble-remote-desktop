package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/desktop"
)

func (s *Server) getDisplays(ctx context.Context) []DisplayInfo {
	if s.displaysFn != nil {
		d := s.displaysFn(ctx)
		if d == nil {
			return []DisplayInfo{}
		}
		return d
	}
	if s.desktop == nil {
		return []DisplayInfo{}
	}
	m := s.desktop.DisplayMetrics(ctx)
	w := m.PixelWidth
	h := m.PixelHeight
	if w <= 0 {
		w = int(math.Round(m.LogicalWidth))
	}
	if h <= 0 {
		h = int(math.Round(m.LogicalHeight))
	}
	if w <= 0 {
		w = 1440
	}
	if h <= 0 {
		h = 900
	}
	return []DisplayInfo{
		{
			ID:      "main",
			Name:    "Primary Display",
			Width:   w,
			Height:  h,
			Primary: true,
		},
	}
}

func (s *Server) handleDesktopDisplays(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"displays": s.getDisplays(r.Context()),
	})
}

const (
	minJPEGQuality = 30
	maxJPEGQuality = 95
)

func parseQualityParam(raw string, defaultVal int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultVal
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return defaultVal
	}
	if parsed < minJPEGQuality {
		return minJPEGQuality
	}
	if parsed > maxJPEGQuality {
		return maxJPEGQuality
	}
	return parsed
}

func (s *Server) hasDesktopBackend() bool {
	return s.desktop != nil || s.frameFn != nil
}

func (s *Server) captureFrameBase64(ctx context.Context, windowID string, maxWidth, quality int) (string, error) {
	if s.frameFn != nil {
		return s.frameFn(ctx, windowID, maxWidth, quality)
	}
	frame, err := s.desktop.Frame(ctx, windowID, maxWidth, quality)
	if err != nil {
		return "", err
	}
	return frame.JPEGBase64, nil
}

func (s *Server) dispatchInput(ctx context.Context, ev desktop.UnifiedInput) error {
	if s.sendInputFn != nil {
		return s.sendInputFn(ctx, ev)
	}
	if s.desktop == nil {
		return nil
	}
	return s.desktop.SendInput(ctx, ev)
}

func (s *Server) handleDesktopFrame(w http.ResponseWriter, r *http.Request) {
	if !s.hasDesktopBackend() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":              "desktop engine is not configured",
			"permissionRequired": false,
		})
		return
	}

	windowID := ""
	if d := strings.TrimSpace(r.URL.Query().Get("display")); d != "" && d != "main" && d != "primary" && d != "0" {
		windowID = d
	}
	quality := parseQualityParam(r.URL.Query().Get("quality"), 75)

	jpegBase64, err := s.captureFrameBase64(r.Context(), windowID, 1440, quality)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":              err.Error(),
			"permissionRequired": desktop.IsScreenRecordingDeniedError(err),
		})
		return
	}

	imgBytes, err := base64.StdEncoding.DecodeString(jpegBase64)
	if err != nil || len(imgBytes) == 0 {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":              "failed to decode captured frame",
			"permissionRequired": false,
		})
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(imgBytes)
}

type wsHIDMessage struct {
	Type       string   `json:"type"`
	Kind       string   `json:"kind,omitempty"`
	X          *float64 `json:"x,omitempty"`
	Y          *float64 `json:"y,omitempty"`
	NX         *float64 `json:"nx,omitempty"`
	NY         *float64 `json:"ny,omitempty"`
	Button     string   `json:"button,omitempty"`
	ClickCount int      `json:"clickCount,omitempty"`
	DX         float64  `json:"dx,omitempty"`
	DY         float64  `json:"dy,omitempty"`
	DeltaX     float64  `json:"deltaX,omitempty"`
	DeltaY     float64  `json:"deltaY,omitempty"`
	Key        string   `json:"key,omitempty"`
	Code       string   `json:"code,omitempty"`
	Modifiers  []string `json:"modifiers,omitempty"`
	Shift      bool     `json:"shift,omitempty"`
	Ctrl       bool     `json:"ctrl,omitempty"`
	Alt        bool     `json:"alt,omitempty"`
	Meta       bool     `json:"meta,omitempty"`
	Text       string   `json:"text,omitempty"`
}

func (m wsHIDMessage) toUnifiedInput() (desktop.UnifiedInput, bool) {
	t := strings.ToLower(strings.TrimSpace(m.Type))
	if t == "" {
		t = strings.ToLower(strings.TrimSpace(m.Kind))
	}
	ev := desktop.UnifiedInput{
		X:          m.X,
		Y:          m.Y,
		NX:         m.NX,
		NY:         m.NY,
		Button:     m.Button,
		ClickCount: m.ClickCount,
		DX:         m.DX,
		DY:         m.DY,
		DeltaX:     m.DeltaX,
		DeltaY:     m.DeltaY,
		Key:        m.Key,
		Code:       m.Code,
		Modifiers:  m.Modifiers,
		Shift:      m.Shift,
		Ctrl:       m.Ctrl,
		Alt:        m.Alt,
		Meta:       m.Meta,
		Text:       m.Text,
	}
	switch t {
	case "mouse_move", "move":
		ev.Kind = "move"
	case "mouse_down", "down":
		ev.Kind = "mouse_down"
	case "mouse_up", "up":
		ev.Kind = "mouse_up"
	case "mouse_wheel", "wheel", "scroll":
		ev.Kind = "wheel"
	case "key_down", "keydown":
		ev.Kind = "key_down"
	case "key_up", "keyup":
		ev.Kind = "key_up"
	case "type_text", "text", "type":
		ev.Kind = "text"
	case "click", "double_click", "right_click", "key":
		ev.Kind = t
	default:
		return desktop.UnifiedInput{}, false
	}
	if ev.NX == nil && ev.NY == nil && ev.X != nil && ev.Y != nil && *ev.X >= 0 && *ev.X <= 1 && *ev.Y >= 0 && *ev.Y <= 1 {
		switch ev.Kind {
		case "move", "mouse_down", "mouse_up", "wheel", "click", "double_click", "right_click":
			nx, ny := *ev.X, *ev.Y
			ev.NX = &nx
			ev.NY = &ny
		}
	}
	return ev, true
}

func (s *Server) handleDesktopWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "closed")

	fps := 5
	if raw := strings.TrimSpace(r.URL.Query().Get("fps")); raw != "" {
		if parsed, pErr := strconv.Atoi(raw); pErr == nil && parsed > 0 {
			fps = parsed
		}
	}
	if fps > 30 {
		fps = 30
	}

	windowID := ""
	if d := strings.TrimSpace(r.URL.Query().Get("display")); d != "" && d != "main" && d != "primary" && d != "0" {
		windowID = d
	}

	quality := parseQualityParam(r.URL.Query().Get("quality"), 70)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Reader goroutine: handle incoming JSON HID input events.
	go func() {
		defer cancel()
		for {
			msgType, data, rErr := conn.Read(ctx)
			if rErr != nil {
				return
			}
			if msgType != websocket.MessageText || (s.desktop == nil && s.sendInputFn == nil) {
				continue
			}
			var msg wsHIDMessage
			if uErr := json.Unmarshal(data, &msg); uErr != nil {
				continue
			}
			if ev, ok := msg.toUnifiedInput(); ok {
				_ = s.dispatchInput(ctx, ev)
			}
		}
	}()

	interval := time.Second / time.Duration(fps)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var lastErrSent time.Time
	sendStatus := func(errMsg string, permReq bool) error {
		payload := map[string]any{
			"type":               "status",
			"connected":          true,
			"fps":                fps,
			"quality":            quality,
			"error":              errMsg,
			"permissionRequired": permReq,
		}
		raw, _ := json.Marshal(payload)
		return conn.Write(ctx, websocket.MessageText, raw)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !s.hasDesktopBackend() {
				if time.Since(lastErrSent) >= 2*time.Second {
					lastErrSent = time.Now()
					if wErr := sendStatus("desktop engine unavailable", false); wErr != nil {
						return
					}
				}
				continue
			}
			jpegBase64, fErr := s.captureFrameBase64(ctx, windowID, 1280, quality)
			if fErr != nil {
				if time.Since(lastErrSent) >= 2*time.Second {
					lastErrSent = time.Now()
					if wErr := sendStatus(fErr.Error(), desktop.IsScreenRecordingDeniedError(fErr)); wErr != nil {
						return
					}
				}
				continue
			}
			imgBytes, dErr := base64.StdEncoding.DecodeString(jpegBase64)
			if dErr != nil || len(imgBytes) == 0 {
				continue
			}
			if wErr := conn.Write(ctx, websocket.MessageBinary, imgBytes); wErr != nil {
				return
			}
		}
	}
}
