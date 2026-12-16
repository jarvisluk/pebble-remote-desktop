package server

import (
	"context"
	"encoding/base64"
	"math"
	"net/http"
	"strconv"
	"strings"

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

// handleDesktopV2FilesPath bridges `/api/desktop/v2/files/{name}` to `pebble-kit/desktop/v2`'s
// ServeFiles router while also supporting direct `GET /api/desktop/v2/files/{name}` downloads.
func (s *Server) handleDesktopV2FilesPath(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	switch strings.ToLower(name) {
	case "", "upload", "download", "list":
		s.desktopV2.ServeFiles(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	r2 := r.Clone(r.Context())
	q := r2.URL.Query()
	q.Set("name", name)
	r2.URL.RawQuery = q.Encode()
	s.desktopV2.ServeFileDownload(w, r2)
}
