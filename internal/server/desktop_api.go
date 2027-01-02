package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jarvisluk/pebble-kit/desktop"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
	"github.com/jarvisluk/pebble-kit/diaglog"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func (s *Server) getDisplays(ctx context.Context) []DisplayInfo {
	fnPtr := s.displaysFnPtr()
	now := time.Now().UnixNano()
	if snap := s.displaysCache.Load(); snap != nil && snap.fnPtr == fnPtr && now < snap.expiresAt {
		return snap.displays
	}

	displays, _ := s.fetchDisplaysSingleflight(ctx, fnPtr)
	if displays == nil {
		return []DisplayInfo{}
	}
	return displays
}

func (s *Server) fetchDisplaysSingleflight(ctx context.Context, fnPtr uintptr) ([]DisplayInfo, error) {
	return s.displaysFlight.Do("displays", func() ([]DisplayInfo, error) {
		if snap := s.displaysCache.Load(); snap != nil && snap.fnPtr == fnPtr && time.Now().UnixNano() < snap.expiresAt {
			return snap.displays, nil
		}
		var out []DisplayInfo
		if s.displaysFn != nil {
			out = s.displaysFn(ctx)
			if out == nil {
				out = []DisplayInfo{}
			}
		} else if s.desktop == nil {
			out = []DisplayInfo{}
		} else {
			m := s.desktop.DisplayMetrics(ctx)
			if len(m.Displays) > 0 {
				out = make([]DisplayInfo, 0, len(m.Displays))
				for i, d := range m.Displays {
					id := strings.TrimSpace(d.ID)
					if id == "" {
						id = strconv.Itoa(i)
					}
					name := strings.TrimSpace(d.Name)
					if name == "" {
						if d.Primary {
							name = "Primary Display"
						} else {
							name = "Display " + strconv.Itoa(i+1)
						}
					}
					w := d.Width
					h := d.Height
					if w <= 0 {
						w = int(math.Round(d.LogicalWidth))
					}
					if h <= 0 {
						h = int(math.Round(d.LogicalHeight))
					}
					out = append(out, DisplayInfo{
						ID:      id,
						Name:    name,
						Width:   w,
						Height:  h,
						Primary: d.Primary,
					})
				}
			} else {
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
				out = []DisplayInfo{
					{
						ID:      "main",
						Name:    "Primary Display",
						Width:   w,
						Height:  h,
						Primary: true,
					},
				}
			}
		}
		encoded := appendDisplaysJSON(make([]byte, 0, 32+len(out)*96), out)
		s.displaysCache.Store(&cachedDisplays{
			displays:  out,
			jsonBytes: encoded,
			expiresAt: time.Now().Add(displaysCacheTTL).UnixNano(),
			fnPtr:     fnPtr,
		})
		return out, nil
	})
}

var (
	peerViewDisabledJSON    = []byte("{\"code\":\"peer_view_disabled\",\"error\":\"peer viewing is disabled by host policy\"}\n")
	peerControlDisabledJSON = []byte("{\"code\":\"peer_control_disabled\",\"error\":\"peer control is disabled by host policy\"}\n")
	controlHeldJSON         = []byte("{\"code\":\"control_held\",\"error\":\"another session holds active desktop control\"}\n")
)

func (s *Server) requireHTTPInputControlLease(w http.ResponseWriter, r *http.Request) bool {
	if s.desktopSessionCoord == nil {
		return true
	}
	snap := s.desktopSessionCoord.Snapshot()
	if snap.ControllerID == "" {
		return true
	}
	sid := trimASCIIWhitespace(headerFirstFast(r.Header, "X-Pebble-Session-Id"))
	if sid == "" {
		sid = trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "sessionId"))
	}
	if sid != "" && sid != snap.ControllerID {
		writePreEncodedJSON(w, http.StatusConflict, controlHeldJSON)
		return false
	}
	if sid == "" && !isHostRequest(r) {
		writePreEncodedJSON(w, http.StatusConflict, controlHeldJSON)
		return false
	}
	return true
}

func (s *Server) requirePeerViewPolicy(w http.ResponseWriter, r *http.Request) bool {
	if isHostRequest(r) {
		return true
	}
	if !s.settings.Get().AllowPeerView {
		writePreEncodedJSON(w, http.StatusForbidden, peerViewDisabledJSON)
		return false
	}
	return true
}

func (s *Server) requirePeerControlPolicy(w http.ResponseWriter, r *http.Request) bool {
	if isHostRequest(r) {
		return true
	}
	if !s.settings.Get().AllowPeerControl {
		writePreEncodedJSON(w, http.StatusForbidden, peerControlDisabledJSON)
		return false
	}
	return true
}

type displaysListResponse struct {
	Displays []DisplayInfo `json:"displays"`
}

func appendDisplaysArrayJSON(dst []byte, displays []DisplayInfo) []byte {
	dst = append(dst, '[')
	for i := range displays {
		if i > 0 {
			dst = append(dst, ',')
		}
		d := &displays[i]
		dst = append(dst, `{"id":`...)
		dst = appendJSONString(dst, d.ID)
		dst = append(dst, `,"name":`...)
		dst = appendJSONString(dst, d.Name)
		dst = append(dst, `,"width":`...)
		dst = strconv.AppendInt(dst, int64(d.Width), 10)
		dst = append(dst, `,"height":`...)
		dst = strconv.AppendInt(dst, int64(d.Height), 10)
		dst = append(dst, `,"primary":`...)
		dst = strconv.AppendBool(dst, d.Primary)
		dst = append(dst, '}')
	}
	dst = append(dst, ']')
	return dst
}

func appendDisplaysJSON(dst []byte, displays []DisplayInfo) []byte {
	dst = append(dst, `{"displays":`...)
	dst = appendDisplaysArrayJSON(dst, displays)
	dst = append(dst, "}\n"...)
	return dst
}

func appendPermissionItemJSON(dst []byte, item *desktop.PermissionItem) []byte {
	dst = append(dst, `{"id":`...)
	dst = appendJSONString(dst, item.ID)
	dst = append(dst, `,"name":`...)
	dst = appendJSONString(dst, item.Name)
	dst = append(dst, `,"description":`...)
	dst = appendJSONString(dst, item.Description)
	dst = append(dst, `,"status":`...)
	dst = appendJSONString(dst, item.Status)
	dst = append(dst, `,"canPrompt":`...)
	dst = strconv.AppendBool(dst, item.CanPrompt)
	dst = append(dst, `,"canOpenSettings":`...)
	dst = strconv.AppendBool(dst, item.CanOpenSettings)
	if item.NeedsRestart {
		dst = append(dst, `,"needsRestart":true`...)
	}
	dst = append(dst, '}')
	return dst
}

func appendDesktopPermissionsResponseJSON(dst []byte, resp desktopPermissionsResponse) []byte {
	dst = append(dst, '{')
	needComma := false
	if p := resp.PermissionsResponse; p != nil {
		if p.Target != "" {
			dst = append(dst, `"target":`...)
			dst = appendJSONString(dst, p.Target)
			needComma = true
		}
		if needComma {
			dst = append(dst, ',')
		}
		dst = append(dst, `"platform":`...)
		dst = appendJSONString(dst, p.Platform)
		dst = append(dst, `,"items":[`...)
		for i := range p.Items {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendPermissionItemJSON(dst, &p.Items[i])
		}
		dst = append(dst, ']')
		if p.NeedsRestart {
			dst = append(dst, `,"needsRestart":true`...)
		}
		if p.Translocated {
			dst = append(dst, `,"translocated":true`...)
		}
		if p.BundlePath != "" {
			dst = append(dst, `,"bundlePath":`...)
			dst = appendJSONString(dst, p.BundlePath)
		}
		needComma = true
	}
	if needComma {
		dst = append(dst, ',')
	}
	dst = append(dst, `"required":`...)
	dst = strconv.AppendBool(dst, resp.Required)
	dst = append(dst, "}\n"...)
	return dst
}

func (s *Server) handleDesktopDisplays(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerViewPolicy(w, r) {
		return
	}
	target := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "target"))
	if isRemoteDesktopTarget(target) {
		if s.pebbleClient == nil || hasDesktopProxyHop(r) {
			writeError(w, http.StatusServiceUnavailable, "pebble host-daemon is not linked for remote target")
			return
		}
		_ = s.pebbleClient.ProxyDesktopRequest(w, r, "/api/desktop/displays")
		return
	}
	fnPtr := s.displaysFnPtr()
	now := time.Now().UnixNano()
	if snap := s.displaysCache.Load(); snap != nil && snap.fnPtr == fnPtr && now < snap.expiresAt && len(snap.jsonBytes) > 0 {
		writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
		return
	}
	displays := s.getDisplays(r.Context())
	if snap := s.displaysCache.Load(); snap != nil && snap.fnPtr == fnPtr && len(snap.jsonBytes) > 0 {
		writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
		return
	}
	writeJSON(w, http.StatusOK, displaysListResponse{Displays: displays})
}

const (
	minJPEGQuality            = 30
	maxJPEGQuality            = 95
	slowDesktopInputThreshold = 120 * time.Millisecond
	slowDesktopFrameThreshold = 300 * time.Millisecond
)

func parseQualityParam(raw string, defaultVal int) int {
	raw = trimASCIIWhitespace(raw)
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
	if windowID == "" {
		frame, _, _, err := s.desktop.FrameIfAwake(ctx, maxWidth, quality)
		if err != nil {
			return "", err
		}
		return frame.JPEGBase64, nil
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

func isRemoteDesktopTarget(target string) bool {
	t := trimASCIIWhitespace(target)
	return t != "" && !strings.EqualFold(t, "local")
}

func hasDesktopProxyHop(r *http.Request) bool {
	return r != nil && trimASCIIWhitespace(headerFirstFast(r.Header, bridge.DesktopProxyHopHeader)) != ""
}

func (s *Server) shouldProxyDesktopToPebble(r *http.Request, target string, requireAccessibility bool) bool {
	if s.pebbleClient == nil {
		return false
	}
	if hasDesktopProxyHop(r) {
		return false
	}
	if isRemoteDesktopTarget(target) {
		return true
	}
	if s.desktop == nil {
		return true
	}
	snap, err := s.inspectLocalPermissionsCached(context.Background())
	if err != nil || snap == nil {
		return true
	}
	if !snap.summary.Required {
		return false
	}
	if requireAccessibility {
		return !snap.summary.Accessibility || !snap.summary.ScreenRecording
	}
	return !snap.summary.ScreenRecording
}

func (s *Server) handleDesktopVideoWS(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerViewPolicy(w, r) {
		return
	}
	s.serveDesktopV2Stream(w, r, "/api/desktop/v2/video/ws", false, s.desktopV2.ServeVideoWS)
}

func (s *Server) handleDesktopControlWS(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerControlPolicy(w, r) {
		return
	}
	s.serveDesktopV2Stream(w, r, "/api/desktop/v2/control/ws", true, s.desktopV2.ServeControlWS)
}

func (s *Server) handleDesktopAudioWS(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerViewPolicy(w, r) {
		return
	}
	s.serveDesktopV2Stream(w, r, "/api/desktop/v2/audio/ws", false, s.desktopV2.ServeAudioWS)
}

func desktopStreamMode(upstreamPath string) string {
	switch {
	case strings.Contains(upstreamPath, "control"):
		return "control"
	case strings.Contains(upstreamPath, "audio"):
		return "audio"
	default:
		return "video"
	}
}

func (s *Server) logDesktopDiag(level, category, msg string, fields map[string]string) {
	st := s.getDiagLogs()
	if st == nil {
		return
	}
	lvl := diaglog.NormalizeLevel(level)
	st.Append(diaglog.Entry{
		Level:      lvl,
		Source:     "peer",
		SourceID:   s.nodeID,
		SourceName: s.hostname,
		Category:   category,
		Message:    msg,
		Fields:     fields,
	})
	if lvl == "warn" || lvl == "error" {
		log.Printf("[diag/%s][%s] %s %s", category, lvl, msg, diaglog.FormatFieldsRedacted(fields))
	}
}

func (s *Server) serveDesktopV2Stream(w http.ResponseWriter, r *http.Request, upstreamPath string, requireAccessibility bool, localHandler http.HandlerFunc) {
	if !s.trackBG() {
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	defer s.bgWG.Done()

	ctx, cancel := context.WithCancel(r.Context())
	target := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "target"))
	normTarget := target
	if normTarget == "" {
		normTarget = "local"
	}
	mode := desktopStreamMode(upstreamPath)
	traceID := v2.ResolveTraceIDFromRequest(r)
	streamID := s.registerActiveStreamForTarget(normTarget, mode, cancel)
	unreg := s.peerSessions.register(requestPeerID(r), cancel)
	proxied := s.shouldProxyDesktopToPebble(r, target, requireAccessibility)
	transport := "ws"
	side := "server"
	route := "local"
	if proxied {
		transport = "proxy"
		side = "proxy"
		route = "proxy"
	}

	start := time.Now()
	sessionStatus := "closed"
	sessionErr := ""

	if s.getDiagLogs() != nil {
		s.logDesktopDiag("info", "desktop",
			"desktop_session_open mode="+mode+" target="+normTarget+" transport="+transport+" side="+side+" route="+route+" traceId="+traceID,
			map[string]string{
				"target":    normTarget,
				"mode":      mode,
				"transport": transport,
				"side":      side,
				"route":     route,
				"traceId":   traceID,
				"status":    "open",
			})
	}

	defer func() {
		unreg()
		s.unregisterActiveStream(streamID)
		cancel()
		if s.getDiagLogs() == nil {
			return
		}
		durMs := strconv.FormatInt(time.Since(start).Milliseconds(), 10)
		fields := map[string]string{
			"target":     normTarget,
			"mode":       mode,
			"transport":  transport,
			"side":       side,
			"route":      route,
			"traceId":    traceID,
			"sessionMs":  durMs,
			"durationMs": durMs,
			"status":     sessionStatus,
		}
		level := "info"
		if sessionErr != "" {
			fields["err"] = sessionErr
			level = "warn"
		}
		s.logDesktopDiag(level, "desktop",
			"desktop_session_close mode="+mode+" target="+normTarget+" side="+side+" route="+route+" traceId="+traceID+" dur="+durMs+"ms status="+sessionStatus,
			fields)
	}()
	ctx = bridge.WithWSProxyTelemetry(ctx, s.logDesktopDiag)
	if headerFirstFast(r.Header, v2.HeaderTraceID) == traceID {
		r = r.WithContext(ctx)
	} else {
		r = r.Clone(ctx)
		r.Header.Set(v2.HeaderTraceID, traceID)
	}

	if proxied {
		if err := s.pebbleClient.ProxyDesktopRequest(w, r, upstreamPath); err != nil {
			sessionStatus = "error"
			sessionErr = err.Error()
		}
		return
	}
	if isRemoteDesktopTarget(target) {
		sessionStatus = "error"
		sessionErr = "pebble host-daemon is not linked for remote target"
		writeError(w, http.StatusServiceUnavailable, sessionErr)
		return
	}
	localHandler(w, r)
}

const frameErrorFallbackMaxAge = 30 * time.Second

var (
	desktopOKJSON              = []byte("{\"ok\":true}\n")
	frameThrottledActiveHeader = []string{"active-stream"}
	frameThrottledOtherHeader  = []string{"other-active-stream"}
	frameStaleFallbackHeader   = []string{"1"}
)

func readSmallRequestBody(body io.ReadCloser, maxBytes int64, stackBuf []byte) ([]byte, error) {
	if body == nil || body == http.NoBody {
		return nil, nil
	}
	defer body.Close()
	if maxBytes <= 0 {
		return nil, nil
	}
	stackCap := len(stackBuf)
	if int64(stackCap) > maxBytes {
		stackCap = int(maxBytes)
	}
	var n int
	for n < stackCap {
		nr, err := body.Read(stackBuf[n:stackCap])
		if nr > 0 {
			n += nr
		}
		if err == io.EOF {
			if n == 0 {
				return nil, nil
			}
			return stackBuf[:n], nil
		}
		if err != nil {
			return nil, err
		}
	}
	rem := maxBytes - int64(n)
	if rem <= 0 {
		return stackBuf[:n], nil
	}
	var probe [1]byte
	probeN, probeErr := body.Read(probe[:])
	if probeN == 0 && probeErr == io.EOF {
		return stackBuf[:n], nil
	}
	if probeErr != nil && probeErr != io.EOF {
		return nil, probeErr
	}
	buf := acquireDesktopBodyBuf()
	defer releaseDesktopBodyBuf(buf)
	buf.Write(stackBuf[:n])
	if probeN > 0 {
		buf.Write(probe[:probeN])
		rem -= int64(probeN)
	}
	if probeErr == nil && rem > 0 {
		var total int64
		for total < rem {
			left := rem - total
			if buf.Cap()-buf.Len() < 512 {
				grow := 512
				if left < int64(grow) {
					grow = int(left)
				}
				buf.Grow(grow)
			}
			avail := buf.AvailableBuffer()
			avail = avail[:cap(avail)]
			if int64(len(avail)) > left {
				avail = avail[:int(left)]
			}
			nr, err := body.Read(avail)
			if nr > 0 {
				buf.Write(avail[:nr])
				total += int64(nr)
			}
			if err != nil {
				if err == io.EOF {
					break
				}
				return nil, err
			}
		}
	}
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return out, nil
}

var desktopBodyBufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 4096))
	},
}

func acquireDesktopBodyBuf() *bytes.Buffer {
	buf := desktopBodyBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseDesktopBodyBuf(buf *bytes.Buffer) {
	if buf != nil && buf.Cap() <= 256*1024 {
		buf.Reset()
		desktopBodyBufPool.Put(buf)
	}
}

func (s *Server) proxyDesktopInputFast(w http.ResponseWriter, r *http.Request, normTarget string, bodyBytes []byte, start time.Time) {
	status, respBody, contentType, err := s.pebbleClient.ProxyDesktopInput(r.Context(), r.URL.RawQuery, bodyBytes)
	if dur := time.Since(start); dur >= slowDesktopInputThreshold && s.getDiagLogs() != nil {
		durMs := strconv.FormatInt(dur.Milliseconds(), 10)
		fields := map[string]string{
			"target":    normTarget,
			"transport": "proxy",
			"durMs":     durMs,
			"status":    "ok",
		}
		if err != nil {
			fields["status"] = "error"
			fields["err"] = err.Error()
		}
		s.logDiag("warn", "desktop", "desktop_input_rtt slow proxied input ("+durMs+"ms)", fields)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		writeError(w, pebbleDaemonErrorStatus(err), err.Error())
		return
	}
	if status == http.StatusOK && respBody == nil {
		writePreEncodedJSON(w, http.StatusOK, desktopOKJSON)
		return
	}
	if contentType == "" || contentType == "application/json" {
		w.Header()["Content-Type"] = pairingJSONContentTypeHeader
	} else if contentType == "application/json; charset=utf-8" {
		w.Header()["Content-Type"] = jsonContentTypeHeader
	} else {
		w.Header()["Content-Type"] = []string{contentType}
	}
	w.WriteHeader(status)
	if len(respBody) > 0 {
		_, _ = w.Write(respBody)
	}
}

func internInputLiteral(b []byte) string {
	switch string(b) {
	case "mouse_move":
		return "mouse_move"
	case "mouse_down":
		return "mouse_down"
	case "mouse_up":
		return "mouse_up"
	case "click":
		return "click"
	case "double_click":
		return "double_click"
	case "scroll":
		return "scroll"
	case "mouse_wheel":
		return "mouse_wheel"
	case "gesture":
		return "gesture"
	case "pinch":
		return "pinch"
	case "space_left":
		return "space_left"
	case "space_right":
		return "space_right"
	case "mission_control":
		return "mission_control"
	case "app_expose":
		return "app_expose"
	case "swipe_left":
		return "swipe_left"
	case "swipe_right":
		return "swipe_right"
	case "none":
		return "none"
	case "may_begin":
		return "may_begin"
	case "began":
		return "began"
	case "changed":
		return "changed"
	case "ended":
		return "ended"
	case "cancelled":
		return "cancelled"
	case "key":
		return "key"
	case "key_down":
		return "key_down"
	case "key_up":
		return "key_up"
	case "text":
		return "text"
	case "left":
		return "left"
	case "right":
		return "right"
	case "middle":
		return "middle"
	case "pixel":
		return "pixel"
	case "line":
		return "line"
	case "local":
		return "local"
	case "":
		return ""
	default:
		return string(b)
	}
}

func skipJSONWS(b []byte, i int) int {
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

func parsePlainJSONString(b []byte, i int) ([]byte, int, bool) {
	if i >= len(b) || b[i] != '"' {
		return nil, i, false
	}
	i++
	start := i
	for i < len(b) {
		c := b[i]
		if c == '"' {
			return b[start:i], i + 1, true
		}
		if c == '\\' || c < 0x20 {
			return nil, i, false
		}
		i++
	}
	return nil, i, false
}

func parseFastJSONFloat(b []byte, i int) (float64, int, bool) {
	start := i
	for i < len(b) {
		c := b[i]
		if (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E' {
			i++
			continue
		}
		break
	}
	if i == start {
		return 0, i, false
	}
	s := unsafe.String(unsafe.SliceData(b[start:i]), i-start)
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, i, false
	}
	return v, i, true
}

func parseFastJSONBool(b []byte, i int) (bool, int, bool) {
	if i+4 <= len(b) && string(b[i:i+4]) == "true" {
		return true, i + 4, true
	}
	if i+5 <= len(b) && string(b[i:i+5]) == "false" {
		return false, i + 5, true
	}
	return false, i, false
}

var (
	inputStaticTrue  = true
	inputStaticFalse = false
)

func internInputBoolPtr(v bool) *bool {
	if v {
		return &inputStaticTrue
	}
	return &inputStaticFalse
}

// parseDesktopInputRequestFast parses flat JSON desktop input requests without
// encoding/json reflection. Returns false on any escape sequence, unknown field,
// non-primitive value, or malformed syntax so callers fall back to json.Unmarshal.
func parseDesktopInputRequestFast(body []byte, out *desktop.UnifiedInput, target *string, coords *[4]float64) bool {
	i := skipJSONWS(body, 0)
	if i >= len(body) || body[i] != '{' {
		return false
	}
	i = skipJSONWS(body, i+1)
	if i >= len(body) {
		return false
	}
	if body[i] == '}' {
		return skipJSONWS(body, i+1) == len(body)
	}

	for {
		keyBytes, next, ok := parsePlainJSONString(body, i)
		if !ok {
			return false
		}
		i = skipJSONWS(body, next)
		if i >= len(body) || body[i] != ':' {
			return false
		}
		i = skipJSONWS(body, i+1)
		if i >= len(body) {
			return false
		}

		switch string(keyBytes) {
		case "kind":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.Kind = internInputLiteral(val)
			i = end
		case "target":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			*target = internInputLiteral(val)
			i = end
		case "button":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.Button = internInputLiteral(val)
			i = end
		case "scrollUnit":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.ScrollUnit = internInputLiteral(val)
			i = end
		case "gesture":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.Gesture = internInputLiteral(val)
			i = end
		case "phase":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.Phase = internInputLiteral(val)
			i = end
		case "momentumPhase":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.MomentumPhase = internInputLiteral(val)
			i = end
		case "key":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.Key = string(val)
			i = end
		case "code":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.Code = string(val)
			i = end
		case "text":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.Text = string(val)
			i = end
		case "windowId":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.WindowID = string(val)
			i = end
		case "app":
			val, end, ok := parsePlainJSONString(body, i)
			if !ok {
				return false
			}
			out.App = string(val)
			i = end
		case "x":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			coords[0] = v
			out.X = &coords[0]
			i = end
		case "y":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			coords[1] = v
			out.Y = &coords[1]
			i = end
		case "nx":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			coords[2] = v
			out.NX = &coords[2]
			i = end
		case "ny":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			coords[3] = v
			out.NY = &coords[3]
			i = end
		case "dx":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			out.DX = v
			i = end
		case "dy":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			out.DY = v
			i = end
		case "deltaX":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			out.DeltaX = v
			i = end
		case "deltaY":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			out.DeltaY = v
			i = end
		case "scale":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			out.Scale = v
			i = end
		case "rotation":
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok {
				return false
			}
			out.Rotation = v
			i = end
		case "directionInverted":
			v, end, ok := parseFastJSONBool(body, i)
			if !ok {
				return false
			}
			out.DirectionInverted = internInputBoolPtr(v)
			i = end
		case "clickCount":
			numStart := i
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok || v != math.Trunc(v) || bytes.IndexAny(body[numStart:end], ".eE") >= 0 {
				return false
			}
			out.ClickCount = int(v)
			i = end
		case "buttons":
			numStart := i
			v, end, ok := parseFastJSONFloat(body, i)
			if !ok || v < 0 || v > 255 || v != math.Trunc(v) || bytes.IndexAny(body[numStart:end], ".eE") >= 0 {
				return false
			}
			out.Buttons = uint8(v)
			i = end
		case "buttonsSet":
			v, end, ok := parseFastJSONBool(body, i)
			if !ok {
				return false
			}
			out.ButtonsSet = v
			i = end
		case "relative":
			v, end, ok := parseFastJSONBool(body, i)
			if !ok {
				return false
			}
			out.Relative = v
			i = end
		case "shift":
			v, end, ok := parseFastJSONBool(body, i)
			if !ok {
				return false
			}
			out.Shift = v
			i = end
		case "ctrl":
			v, end, ok := parseFastJSONBool(body, i)
			if !ok {
				return false
			}
			out.Ctrl = v
			i = end
		case "alt":
			v, end, ok := parseFastJSONBool(body, i)
			if !ok {
				return false
			}
			out.Alt = v
			i = end
		case "meta":
			v, end, ok := parseFastJSONBool(body, i)
			if !ok {
				return false
			}
			out.Meta = v
			i = end
		default:
			return false
		}

		i = skipJSONWS(body, i)
		if i >= len(body) {
			return false
		}
		if body[i] == ',' {
			i = skipJSONWS(body, i+1)
			continue
		}
		if body[i] == '}' {
			return skipJSONWS(body, i+1) == len(body)
		}
		return false
	}
}

var desktopInputBodyBufPool = sync.Pool{
	New: func() any {
		return new([512]byte)
	},
}

// desktopInputFastParseHits / desktopInputFastParseFallbacks count HTTP
// desktop input requests handled by parseDesktopInputRequestFast vs json.Unmarshal.
var (
	desktopInputFastParseHits      atomic.Int64
	desktopInputFastParseFallbacks atomic.Int64
)

// DesktopInputFastParseStats returns cumulative read-only counters for HTTP
// desktop input requests handled by parseDesktopInputRequestFast vs json.Unmarshal.
func DesktopInputFastParseStats() (hits int64, fallbacks int64) {
	return desktopInputFastParseHits.Load(), desktopInputFastParseFallbacks.Load()
}

func (s *Server) handleDesktopInput(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerControlPolicy(w, r) {
		return
	}
	if !s.requireHTTPInputControlLease(w, r) {
		return
	}

	target := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "target"))
	start := time.Now()

	// Fast path: when target is already specified in query params or no test sendInputFn override
	// is installed and we should proxy to Pebble daemon (e.g. local macOS TCC denied), read the
	// small body into a pooled buffer and forward directly without JSON unmarshaling or ReverseProxy.
	if (target != "" || s.sendInputFn == nil) && s.shouldProxyDesktopToPebble(r, target, true) {
		normTarget := target
		if normTarget == "" {
			normTarget = "local"
		}
		bufPtr := desktopInputBodyBufPool.Get().(*[512]byte)
		defer desktopInputBodyBufPool.Put(bufPtr)
		bodyBytes, err := readSmallRequestBody(r.Body, 2<<20, bufPtr[:])
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read request body")
			return
		}
		s.proxyDesktopInputFast(w, r, normTarget, bodyBytes, start)
		return
	}

	bufPtr := desktopInputBodyBufPool.Get().(*[512]byte)
	defer desktopInputBodyBufPool.Put(bufPtr)
	bodyBytes, err := readSmallRequestBody(r.Body, 2<<20, bufPtr[:])
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	var inputReq struct {
		desktop.UnifiedInput
		Target string `json:"target"`
	}
	var coordBuf [4]float64
	var unmarshalErr error
	if len(bodyBytes) > 0 {
		if parseDesktopInputRequestFast(bodyBytes, &inputReq.UnifiedInput, &inputReq.Target, &coordBuf) {
			desktopInputFastParseHits.Add(1)
		} else {
			desktopInputFastParseFallbacks.Add(1)
			var fallbackReq struct {
				desktop.UnifiedInput
				Target string `json:"target"`
			}
			unmarshalErr = json.Unmarshal(bodyBytes, &fallbackReq)
			inputReq = fallbackReq
		}
	} else {
		unmarshalErr = io.EOF
	}

	if target == "" && unmarshalErr == nil {
		target = strings.TrimSpace(inputReq.Target)
	}

	normTarget := target
	if normTarget == "" {
		normTarget = "local"
	}

	if s.shouldProxyDesktopToPebble(r, target, true) {
		s.proxyDesktopInputFast(w, r, normTarget, bodyBytes, start)
		return
	}
	if isRemoteDesktopTarget(target) {
		writeError(w, http.StatusServiceUnavailable, "pebble host-daemon is not linked for remote target")
		return
	}

	if unmarshalErr != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	ev := inputReq.UnifiedInput
	if strings.TrimSpace(ev.Kind) == "" {
		writeError(w, http.StatusBadRequest, "input kind is required")
		return
	}
	err = s.dispatchInput(r.Context(), ev)
	if dur := time.Since(start); dur >= slowDesktopInputThreshold {
		fields := map[string]string{
			"target":    normTarget,
			"kind":      ev.Kind,
			"transport": "http",
			"durMs":     strconv.FormatInt(dur.Milliseconds(), 10),
			"status":    "ok",
		}
		if err != nil {
			fields["status"] = "error"
			fields["err"] = err.Error()
		}
		s.logDiag("warn", "desktop", fmt.Sprintf("desktop_input_rtt slow input kind=%s (%dms)", ev.Kind, dur.Milliseconds()), fields)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writePreEncodedJSON(w, http.StatusOK, desktopOKJSON)
}

func parseMaxWidthParam(r *http.Request, defaultVal int) int {
	raw := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "maxWidth"))
	if raw == "" {
		raw = trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "maxDim"))
	}
	if raw == "" {
		return defaultVal
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return defaultVal
	}
	if parsed < 320 {
		return 320
	}
	if parsed > 3840 {
		return 3840
	}
	return parsed
}

func isPermissionDeniedError(err error) bool {
	if err == nil {
		return false
	}
	if desktop.IsScreenRecordingDeniedError(err) {
		return true
	}
	var httpErr *bridge.PebbleDaemonHTTPError
	if errors.As(err, &httpErr) && strings.EqualFold(httpErr.Code, "screen_recording_denied") {
		return true
	}
	return false
}

func displayUnavailableErrorCode(err error) string {
	if err == nil {
		return ""
	}
	if desktop.IsScreenLockedError(err) {
		return v2.ErrCodeScreenLocked
	}
	if desktop.IsDisplayAsleepError(err) {
		return v2.ErrCodeDisplayAsleep
	}
	var httpErr *bridge.PebbleDaemonHTTPError
	if errors.As(err, &httpErr) {
		if strings.EqualFold(httpErr.Code, v2.ErrCodeScreenLocked) {
			return v2.ErrCodeScreenLocked
		}
		if strings.EqualFold(httpErr.Code, v2.ErrCodeDisplayAsleep) {
			return v2.ErrCodeDisplayAsleep
		}
	}
	return ""
}

func isDisplayUnavailableError(err error) bool {
	return displayUnavailableErrorCode(err) != ""
}

func pebbleDaemonErrorStatus(err error) int {
	if errors.Is(err, bridge.ErrPebbleDaemonUnreachable) {
		return http.StatusServiceUnavailable
	}
	if errors.Is(err, bridge.ErrPebbleDaemonUnauthorized) {
		return http.StatusBadGateway
	}
	var httpErr *bridge.PebbleDaemonHTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode >= 400 && httpErr.StatusCode < 600 {
		// Never forward upstream 401/407 as a :7890 session 401 — frontends treat
		// HTTP 401 from :7890 as local session expiration.
		if httpErr.StatusCode == http.StatusUnauthorized || httpErr.StatusCode == http.StatusProxyAuthRequired {
			return http.StatusBadGateway
		}
		return httpErr.StatusCode
	}
	return http.StatusBadGateway
}

func writeJPEGFrame(w http.ResponseWriter, imgBytes []byte) {
	writeJPEGFrameWithLength(w, imgBytes, contentLengthHeader(len(imgBytes)))
}

func writeJPEGFrameWithLength(w http.ResponseWriter, imgBytes []byte, clHeader []string) {
	h := w.Header()
	h["Content-Type"] = jpegContentTypeHeader
	h["Cache-Control"] = noStoreCacheControlHeader
	h["Content-Length"] = clHeader
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(imgBytes)
}

const (
	desktopFrameJSONPrefix  = `{"jpegBase64":"`
	desktopFrameJSONSuffix  = "\"}\n"
	maxPooledFrameJSONBytes = 2 << 20 // 2 MiB cap avoids pinning outlier frames
)

var desktopFrameJSONBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 128*1024)
		return &b
	},
}

func writeDesktopFrameOutput(w http.ResponseWriter, wantsJSON bool, imgBytes []byte) {
	writeDesktopFrameOutputWithLength(w, wantsJSON, imgBytes, nil)
}

func writeDesktopFrameOutputWithLength(w http.ResponseWriter, wantsJSON bool, imgBytes []byte, clHeader []string) {
	if !wantsJSON {
		if clHeader == nil {
			clHeader = contentLengthHeader(len(imgBytes))
		}
		writeJPEGFrameWithLength(w, imgBytes, clHeader)
		return
	}
	b64Len := base64.StdEncoding.EncodedLen(len(imgBytes))
	need := len(desktopFrameJSONPrefix) + b64Len + len(desktopFrameJSONSuffix)
	bufPtr := desktopFrameJSONBufPool.Get().(*[]byte)
	buf := *bufPtr
	if cap(buf) < need {
		buf = make([]byte, need)
	} else {
		buf = buf[:need]
	}
	copy(buf, desktopFrameJSONPrefix)
	base64.StdEncoding.Encode(buf[len(desktopFrameJSONPrefix):len(desktopFrameJSONPrefix)+b64Len], imgBytes)
	copy(buf[len(desktopFrameJSONPrefix)+b64Len:], desktopFrameJSONSuffix)
	writePreEncodedJSON(w, http.StatusOK, buf)
	if cap(buf) <= maxPooledFrameJSONBytes {
		*bufPtr = buf[:0]
		desktopFrameJSONBufPool.Put(bufPtr)
	}
}

func cloneLocalPermissionsResponse(in *desktop.PermissionsResponse) *desktop.PermissionsResponse {
	if in == nil {
		return nil
	}
	cp := *in
	if in.Items != nil {
		cp.Items = make([]desktop.PermissionItem, len(in.Items))
		copy(cp.Items, in.Items)
	} else {
		cp.Items = []desktop.PermissionItem{}
	}
	return &cp
}

func (s *Server) inspectLocalPermissionsUncached(ctx context.Context) (*desktop.PermissionsResponse, error) {
	if s.listPermissionsFn != nil {
		return s.listPermissionsFn(ctx)
	}
	if s.desktop != nil {
		return s.desktop.Permissions(ctx)
	}
	return desktop.ListPermissions(ctx)
}

func (s *Server) inspectLocalPermissionsCached(ctx context.Context) (*cachedLocalPerms, error) {
	fnPtr := s.listPermissionsFnPtr()
	now := time.Now().UnixNano()
	if snap := s.localPermsCache.Load(); snap != nil && snap.fnPtr == fnPtr && now < snap.expiresAt {
		return snap, nil
	}

	return s.fetchLocalPermissionsSingleflight(ctx, fnPtr)
}

func (s *Server) fetchLocalPermissionsSingleflight(ctx context.Context, fnPtr uintptr) (*cachedLocalPerms, error) {
	return s.localPermsFlight.Do("local", func() (*cachedLocalPerms, error) {
		if snap := s.localPermsCache.Load(); snap != nil && snap.fnPtr == fnPtr && time.Now().UnixNano() < snap.expiresAt {
			return snap, nil
		}
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()

		resp, err := s.inspectLocalPermissionsUncached(fetchCtx)
		if err != nil {
			return nil, err
		}
		if resp == nil {
			return nil, nil
		}
		cloned := cloneLocalPermissionsResponse(resp)
		normalized := normalizePermissionsResponse(cloned, "local")
		localJSON := appendDesktopPermissionsResponseJSON(make([]byte, 0, 512), normalized)
		snap := &cachedLocalPerms{
			resp:      cloned,
			summary:   permissionsSummaryFromResponse(cloned),
			localJSON: localJSON,
			expiresAt: time.Now().Add(localPermsCacheTTL).UnixNano(),
			fnPtr:     fnPtr,
		}
		s.localPermsCache.Store(snap)
		return snap, nil
	})
}

func (s *Server) inspectLocalPermissions(ctx context.Context) (*desktop.PermissionsResponse, error) {
	snap, err := s.inspectLocalPermissionsCached(ctx)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, nil
	}
	return cloneLocalPermissionsResponse(snap.resp), nil
}

func (s *Server) requestLocalPermission(ctx context.Context, opts desktop.PermissionRequestOptions) (*desktop.PermissionRequestResult, error) {
	if s.requestPermissionFn != nil {
		return s.requestPermissionFn(ctx, opts)
	}
	if s.desktop != nil {
		return s.desktop.RequestPermissionWithOptions(ctx, opts)
	}
	return desktop.RequestSystemPermissionWithOptions(ctx, opts)
}

type frameCacheMetrics struct {
	hits                  atomic.Int64
	misses                atomic.Int64
	expiredEvictions      atomic.Int64
	activeStreamProtected atomic.Int64
	oldestEvictions       atomic.Int64
	stores                atomic.Int64
}

// FrameCacheMetricsSnapshot is a read-only point-in-time snapshot of desktop
// frame cache hit/miss, eviction, and active-stream protection counters.
type FrameCacheMetricsSnapshot struct {
	Hits                  int64 `json:"hits"`
	Misses                int64 `json:"misses"`
	ExpiredEvictions      int64 `json:"expiredEvictions"`
	ActiveStreamProtected int64 `json:"activeStreamProtected"`
	OldestEvictions       int64 `json:"oldestEvictions"`
	Stores                int64 `json:"stores"`
}

// FrameCacheMetrics returns a read-only snapshot of desktop frame cache counters.
func (s *Server) FrameCacheMetrics() FrameCacheMetricsSnapshot {
	if s == nil {
		return FrameCacheMetricsSnapshot{}
	}
	m := &s.frameCacheMetrics
	return FrameCacheMetricsSnapshot{
		Hits:                  m.hits.Load(),
		Misses:                m.misses.Load(),
		ExpiredEvictions:      m.expiredEvictions.Load(),
		ActiveStreamProtected: m.activeStreamProtected.Load(),
		OldestEvictions:       m.oldestEvictions.Load(),
		Stores:                m.stores.Load(),
	}
}

func (s *Server) storeFrameCache(key frameCacheKey, imgBytes []byte) {
	s.frameCacheMetrics.stores.Add(1)
	now := time.Now()
	nowNano := now.UnixNano()
	entry := &cachedFrameEntry{
		key:        key,
		jpeg:       imgBytes,
		clHeader:   contentLengthHeader(len(imgBytes)),
		storedAt:   nowNano,
		freshUntil: now.Add(frameFreshTTL).UnixNano(),
		staleUntil: now.Add(frameStaleTTL).UnixNano(),
	}
	s.frameCacheMu.Lock()
	if s.frameCache == nil {
		s.frameCache = make(map[frameCacheKey]*cachedFrameEntry, 8)
		s.frameCache[key] = entry
		s.frameCacheMu.Unlock()
		s.lastFrame.Store(entry)
		return
	}
	if _, exists := s.frameCache[key]; exists || len(s.frameCache) < maxFrameCacheItems {
		s.frameCache[key] = entry
		s.frameCacheMu.Unlock()
		s.lastFrame.Store(entry)
		return
	}

	// Single-pass eviction: snapshotActiveVideoTargets is a lock-free atomic
	// load returning an immutable map (zero alloc, safe under frameCacheMu).
	// Delete expired non-active entries while tracking the oldest non-active
	// and overall candidates in the same scan so we never traverse twice.
	activeTargets := s.snapshotActiveVideoTargets()
	hasActive := len(activeTargets) > 0
	var (
		oldestNonActiveKey frameCacheKey
		oldestNonActiveAt  int64 = math.MaxInt64
		foundNonActive     bool
		oldestAnyKey       frameCacheKey
		oldestAnyAt        int64 = math.MaxInt64
		foundAny           bool
	)
	for k, v := range s.frameCache {
		var isActive bool
		if hasActive {
			norm := k.target
			if norm == "" {
				norm = "local"
			} else if norm[0] <= ' ' || norm[len(norm)-1] <= ' ' {
				norm = trimASCIIWhitespace(norm)
				if norm == "" {
					norm = "local"
				}
			}
			isActive = activeTargets[norm]
		}
		if v == nil || (nowNano >= v.staleUntil && !isActive) {
			delete(s.frameCache, k)
			s.frameCacheMetrics.expiredEvictions.Add(1)
			continue
		}
		if nowNano >= v.staleUntil && isActive {
			s.frameCacheMetrics.activeStreamProtected.Add(1)
		}
		ts := v.storedAt
		if !foundAny || ts < oldestAnyAt {
			oldestAnyAt = ts
			oldestAnyKey = k
			foundAny = true
		}
		if !isActive && (!foundNonActive || ts < oldestNonActiveAt) {
			oldestNonActiveAt = ts
			oldestNonActiveKey = k
			foundNonActive = true
		}
	}
	// Never clear(s.frameCache) while active streams exist: if no expired
	// non-active entry was removed, evict only the oldest non-active entry
	// (or oldest entry overall if every entry is active).
	if len(s.frameCache) >= maxFrameCacheItems {
		if foundNonActive {
			delete(s.frameCache, oldestNonActiveKey)
			s.frameCacheMetrics.oldestEvictions.Add(1)
		} else if foundAny {
			delete(s.frameCache, oldestAnyKey)
			s.frameCacheMetrics.oldestEvictions.Add(1)
		}
	}
	s.frameCache[key] = entry
	s.frameCacheMu.Unlock()
	s.lastFrame.Store(entry)
}

func (s *Server) evictTargetFrameCache(normTarget string) {
	s.frameCacheMu.Lock()
	for k := range s.frameCache {
		if k.target == normTarget {
			delete(s.frameCache, k)
		}
	}
	s.frameCacheMu.Unlock()
	if last := s.lastFrame.Load(); last != nil && last.key.target == normTarget {
		s.lastFrame.CompareAndSwap(last, nil)
	}
}

func (s *Server) lookupAnyTargetFrameCacheLocked(normTarget string, frameFnPtr uintptr, now int64, maxAge time.Duration) *cachedFrameEntry {
	var best *cachedFrameEntry
	maxAgeNano := maxAge.Nanoseconds()
	for k, v := range s.frameCache {
		if k.target != normTarget || k.frameFnPtr != frameFnPtr || v == nil || len(v.jpeg) == 0 {
			continue
		}
		if now-v.storedAt > maxAgeNano {
			continue
		}
		if best == nil || v.storedAt > best.storedAt {
			best = v
		}
	}
	return best
}

func (s *Server) fetchDesktopFrameUncached(ctx context.Context, target, windowID string, maxWidth, quality int, hasHop bool) ([]byte, error) {
	// Remote Mesh target: proxy directly via linked Pebble host-daemon.
	if isRemoteDesktopTarget(target) {
		if s.pebbleClient == nil || hasHop {
			return nil, errors.New("pebble host-daemon is not linked for remote target")
		}
		return s.pebbleClient.FetchDesktopFrameJPEG(ctx, target, maxWidth, quality)
	}

	// Fast fallback: when local macOS Screen Recording TCC is already known denied,
	// skip the doomed local capture attempt and query the linked Pebble host-daemon first.
	triedPebbleFirst := false
	if s.pebbleClient != nil && !hasHop && windowID == "" && s.frameFn == nil && s.desktop != nil {
		if snap, pErr := s.inspectLocalPermissionsCached(ctx); pErr == nil && snap != nil && snap.summary.Required && !snap.summary.ScreenRecording {
			triedPebbleFirst = true
			imgBytes, proxyErr := s.pebbleClient.FetchDesktopFrameJPEG(ctx, "local", maxWidth, quality)
			if proxyErr == nil && len(imgBytes) > 0 {
				return imgBytes, nil
			}
			if isDisplayUnavailableError(proxyErr) {
				return nil, proxyErr
			}
		}
	}

	var localErr error
	if s.hasDesktopBackend() {
		jpegBase64, err := s.captureFrameBase64(ctx, windowID, maxWidth, quality)
		if err == nil {
			imgBytes, decErr := decodeBase64FrameFast(jpegBase64)
			if decErr == nil && len(imgBytes) > 0 {
				return imgBytes, nil
			}
			localErr = errors.New("failed to decode captured frame")
		} else {
			localErr = err
		}
	} else {
		localErr = errors.New("desktop engine is not configured")
	}

	if isDisplayUnavailableError(localErr) {
		return nil, localErr
	}

	// Automatic fallback to linked local Pebble host-daemon when local capture fails
	// (e.g., unsigned CLI binary lacks macOS Screen Recording TCC grant) or is unavailable.
	// Skip fallback if X-Pebble-Desktop-Hop is already present to prevent proxy loops.
	if s.pebbleClient != nil && !hasHop && !triedPebbleFirst {
		imgBytes, proxyErr := s.pebbleClient.FetchDesktopFrameJPEG(ctx, "local", maxWidth, quality)
		if proxyErr == nil && len(imgBytes) > 0 {
			return imgBytes, nil
		}
		if isDisplayUnavailableError(proxyErr) {
			return nil, proxyErr
		}
	}

	return nil, localErr
}

type frameQueryParams struct {
	target    string
	maxWidth  int
	quality   int
	display   string
	wantsJSON bool
}

func unescapeQueryComponent(s string) string {
	if strings.IndexAny(s, "%+") >= 0 {
		if unesc, err := url.QueryUnescape(s); err == nil {
			return unesc
		}
	}
	return s
}

func clampMaxWidth(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return fallback
	}
	if parsed < 320 {
		return 320
	}
	if parsed > 3840 {
		return 3840
	}
	return parsed
}

// parseFrameQueryParams extracts target, maxWidth/maxDim, quality, and display
// in a single zero-allocation scan over rawQuery.
func parseFrameQueryParams(rawQuery string, defaultMaxWidth, defaultQuality int) frameQueryParams {
	out := frameQueryParams{
		maxWidth: defaultMaxWidth,
		quality:  defaultQuality,
	}
	if rawQuery == "" {
		return out
	}
	var (
		hasTarget   bool
		hasMaxWidth bool
		hasMaxDim   bool
		hasQuality  bool
		hasDisplay  bool
		hasRaw      bool
		rawExplicit bool
		hasFormat   bool
		formatJSON  bool
		maxDimRaw   string
	)
	for len(rawQuery) > 0 {
		var pair string
		if amp := strings.IndexByte(rawQuery, '&'); amp >= 0 {
			pair = rawQuery[:amp]
			rawQuery = rawQuery[amp+1:]
		} else {
			pair = rawQuery
			rawQuery = ""
		}
		if pair == "" {
			continue
		}
		k := pair
		v := ""
		if eq := strings.IndexByte(pair, '='); eq >= 0 {
			k = pair[:eq]
			v = pair[eq+1:]
		}
		k = unescapeQueryComponent(k)
		switch k {
		case "target":
			if !hasTarget {
				hasTarget = true
				out.target = trimASCIIWhitespace(unescapeQueryComponent(v))
			}
		case "maxWidth":
			if !hasMaxWidth {
				hasMaxWidth = true
				out.maxWidth = clampMaxWidth(trimASCIIWhitespace(unescapeQueryComponent(v)), defaultMaxWidth)
			}
		case "maxDim":
			if !hasMaxDim {
				hasMaxDim = true
				maxDimRaw = trimASCIIWhitespace(unescapeQueryComponent(v))
			}
		case "quality":
			if !hasQuality {
				hasQuality = true
				out.quality = parseQualityParam(unescapeQueryComponent(v), defaultQuality)
			}
		case "display":
			if !hasDisplay {
				hasDisplay = true
				out.display = trimASCIIWhitespace(unescapeQueryComponent(v))
			}
		case "raw":
			if !hasRaw {
				hasRaw = true
				rv := trimASCIIWhitespace(unescapeQueryComponent(v))
				rawExplicit = rv == "1" || strings.EqualFold(rv, "true")
			}
		case "format":
			if !hasFormat {
				hasFormat = true
				formatJSON = strings.EqualFold(trimASCIIWhitespace(unescapeQueryComponent(v)), "json")
			}
		}
	}
	if !hasMaxWidth && maxDimRaw != "" {
		out.maxWidth = clampMaxWidth(maxDimRaw, defaultMaxWidth)
	}
	out.wantsJSON = formatJSON && !rawExplicit
	return out
}

func desktopFrameFlightKey(key frameCacheKey, activeForTarget bool) string {
	if activeForTarget {
		var buf [96]byte
		b := append(buf[:0], "active|"...)
		b = append(b, key.target...)
		b = append(b, '|')
		b = append(b, key.windowID...)
		if key.hasHop {
			b = append(b, "|1"...)
		} else {
			b = append(b, "|0"...)
		}
		return string(b)
	}
	return key.flightKey()
}

func (s *Server) refreshFrameAsync(entry *cachedFrameEntry, key frameCacheKey, target, windowID string, maxWidth, quality int, hasHop bool) {
	if !entry.refreshing.CompareAndSwap(false, true) {
		return
	}
	if !s.trackBG() {
		entry.refreshing.Store(false)
		return
	}
	flightKey := key.flightKey()
	go func() {
		defer s.bgWG.Done()
		defer entry.refreshing.Store(false)
		if s.hasActiveVideoStreamForTarget(key.target) {
			return
		}
		_, _ = s.frameFlight.Do(flightKey, func() ([]byte, error) {
			if s.hasActiveVideoStreamForTarget(key.target) {
				return entry.jpeg, nil
			}
			now := time.Now().UnixNano()
			if last := s.lastFrame.Load(); last != nil && last.key == key && now < last.freshUntil {
				return last.jpeg, nil
			}
			parentCtx := s.closeCtx
			if parentCtx == nil {
				parentCtx = context.Background()
			}
			bgCtx, cancel := context.WithTimeout(parentCtx, 2*time.Second)
			defer cancel()
			imgBytes, err := s.fetchDesktopFrameUncached(bgCtx, target, windowID, maxWidth, quality, hasHop)
			if err != nil || len(imgBytes) == 0 {
				if isDisplayUnavailableError(err) || isPermissionDeniedError(err) {
					s.evictTargetFrameCache(key.target)
				}
				return nil, err
			}
			s.storeFrameCache(key, imgBytes)
			return imgBytes, nil
		})
	}()
}

func (s *Server) handleDesktopFrame(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerViewPolicy(w, r) {
		return
	}
	params := parseFrameQueryParams(r.URL.RawQuery, 1440, 75)
	target := params.target
	maxWidth := params.maxWidth
	quality := params.quality
	wantsJSON := params.wantsJSON
	hasHop := hasDesktopProxyHop(r)

	isRemote := isRemoteDesktopTarget(target)
	// Reject remote proxy loops immediately before touching cache or singleflight.
	if isRemote && (s.pebbleClient == nil || hasHop) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":              "pebble host-daemon is not linked for remote target",
			"permissionRequired": false,
		})
		return
	}

	normTarget := target
	if normTarget == "" {
		normTarget = "local"
	}
	windowID := ""
	if !isRemote {
		if d := params.display; d != "" && d != "main" && d != "primary" && d != "0" {
			windowID = d
		}
	}

	key := frameCacheKey{
		target:     normTarget,
		windowID:   windowID,
		maxWidth:   maxWidth,
		quality:    quality,
		hasHop:     hasHop,
		frameFnPtr: s.frameFnPtr(),
	}

	now := time.Now().UnixNano()
	activeMaxAgeNano := activeStreamFrameMaxAge.Nanoseconds()
	activeForTarget, anyActiveVideo := s.activeVideoStreamState(normTarget)

	var entry *cachedFrameEntry
	if last := s.lastFrame.Load(); last != nil {
		if last.key == key {
			entry = last
		} else if activeForTarget && last.key.target == normTarget && last.key.frameFnPtr == key.frameFnPtr &&
			now-last.storedAt <= activeMaxAgeNano {
			entry = last
		}
	}
	if entry == nil {
		s.frameCacheMu.RLock()
		entry = s.frameCache[key]
		if entry == nil && activeForTarget {
			entry = s.lookupAnyTargetFrameCacheLocked(normTarget, key.frameFnPtr, now, activeStreamFrameMaxAge)
		} else if entry == nil && anyActiveVideo && isRemote {
			entry = s.lookupAnyTargetFrameCacheLocked(normTarget, key.frameFnPtr, now, otherTargetActiveStreamStaleTTL)
		}
		s.frameCacheMu.RUnlock()
	}

	// Pause background /api/desktop/frame polling for any target with an active live V2 video
	// stream so thumbnail captures never contend with the live hardware encoder or QUIC stream.
	if activeForTarget && entry != nil && now-entry.storedAt <= activeMaxAgeNano {
		s.frameCacheMetrics.hits.Add(1)
		w.Header()["X-Pebble-Frame-Throttled"] = frameThrottledActiveHeader
		writeDesktopFrameOutputWithLength(w, wantsJSON, entry.jpeg, entry.clHeader)
		return
	}

	// While another target has an active live V2 video stream, throttle background remote
	// thumbnail polling (10s fresh / 30s stale) to avoid saturating the local host-daemon or LAN.
	if !activeForTarget && anyActiveVideo && isRemote && entry != nil {
		age := now - entry.storedAt
		if age <= otherTargetActiveStreamFreshTTL.Nanoseconds() {
			s.frameCacheMetrics.hits.Add(1)
			w.Header()["X-Pebble-Frame-Throttled"] = frameThrottledOtherHeader
			writeDesktopFrameOutputWithLength(w, wantsJSON, entry.jpeg, entry.clHeader)
			return
		}
		if age <= otherTargetActiveStreamStaleTTL.Nanoseconds() {
			s.frameCacheMetrics.hits.Add(1)
			w.Header()["X-Pebble-Frame-Throttled"] = frameThrottledOtherHeader
			writeDesktopFrameOutputWithLength(w, wantsJSON, entry.jpeg, entry.clHeader)
			s.refreshFrameAsync(entry, key, target, windowID, maxWidth, quality, hasHop)
			return
		}
	}

	if entry != nil {
		if now < entry.freshUntil {
			s.frameCacheMetrics.hits.Add(1)
			writeDesktopFrameOutputWithLength(w, wantsJSON, entry.jpeg, entry.clHeader)
			return
		}
		if now < entry.staleUntil {
			s.frameCacheMetrics.hits.Add(1)
			writeDesktopFrameOutputWithLength(w, wantsJSON, entry.jpeg, entry.clHeader)
			s.refreshFrameAsync(entry, key, target, windowID, maxWidth, quality, hasHop)
			return
		}
	}

	flightKey := desktopFrameFlightKey(key, activeForTarget)
	imgBytes, err := s.frameFlight.Do(flightKey, func() ([]byte, error) {
		checkNow := time.Now().UnixNano()
		if last := s.lastFrame.Load(); last != nil {
			if last.key == key && checkNow < last.freshUntil {
				s.frameCacheMetrics.hits.Add(1)
				return last.jpeg, nil
			}
			if activeForTarget && last.key.target == normTarget && last.key.frameFnPtr == key.frameFnPtr &&
				checkNow-last.storedAt <= activeMaxAgeNano {
				s.frameCacheMetrics.hits.Add(1)
				return last.jpeg, nil
			}
		}
		s.frameCacheMu.RLock()
		cur := s.frameCache[key]
		if cur == nil && activeForTarget {
			cur = s.lookupAnyTargetFrameCacheLocked(normTarget, key.frameFnPtr, checkNow, activeStreamFrameMaxAge)
		}
		s.frameCacheMu.RUnlock()
		if cur != nil && len(cur.jpeg) > 0 && (checkNow < cur.freshUntil || (activeForTarget && checkNow-cur.storedAt <= activeMaxAgeNano)) {
			s.frameCacheMetrics.hits.Add(1)
			return cur.jpeg, nil
		}

		s.frameCacheMetrics.misses.Add(1)
		start := time.Now()
		parentCtx := s.closeCtx
		if parentCtx == nil {
			parentCtx = context.WithoutCancel(r.Context())
		}
		fetchCtx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		img, fetchErr := s.fetchDesktopFrameUncached(fetchCtx, target, windowID, maxWidth, quality, hasHop)
		if dur := time.Since(start); dur >= slowDesktopFrameThreshold {
			fields := map[string]string{
				"target": normTarget,
				"durMs":  strconv.FormatInt(dur.Milliseconds(), 10),
				"bytes":  strconv.Itoa(len(img)),
				"status": "ok",
			}
			if fetchErr != nil {
				fields["status"] = "error"
				fields["err"] = fetchErr.Error()
			}
			s.logDiag("warn", "desktop", fmt.Sprintf("desktop_frame_perf slow frame target=%s (%dms)", normTarget, dur.Milliseconds()), fields)
		}
		if fetchErr != nil {
			return nil, fetchErr
		}
		if len(img) > 0 {
			s.storeFrameCache(key, img)
		}
		return img, nil
	})
	if err != nil {
		unavailCode := displayUnavailableErrorCode(err)
		if unavailCode != "" {
			s.evictTargetFrameCache(normTarget)
		}
		// Instant cached fallback on transient upstream timeout/error (never mask auth, TCC denials, or locked/asleep displays).
		if unavailCode == "" && !isPermissionDeniedError(err) && !errors.Is(err, bridge.ErrPebbleDaemonUnauthorized) {
			fallback := entry
			if fallback == nil {
				s.frameCacheMu.RLock()
				fallback = s.lookupAnyTargetFrameCacheLocked(normTarget, key.frameFnPtr, now, frameErrorFallbackMaxAge)
				s.frameCacheMu.RUnlock()
			}
			if fallback != nil && len(fallback.jpeg) > 0 && now-fallback.storedAt <= frameErrorFallbackMaxAge.Nanoseconds() {
				w.Header()["X-Pebble-Frame-Stale"] = frameStaleFallbackHeader
				writeDesktopFrameOutputWithLength(w, wantsJSON, fallback.jpeg, fallback.clHeader)
				return
			}
		}
		resp := map[string]any{
			"error":              err.Error(),
			"permissionRequired": isPermissionDeniedError(err),
		}
		if unavailCode != "" {
			resp["code"] = unavailCode
		}
		writeJSON(w, http.StatusServiceUnavailable, resp)
		return
	}
	writeDesktopFrameOutput(w, wantsJSON, imgBytes)
}

type desktopPermissionsResponse struct {
	*desktop.PermissionsResponse
	Required bool `json:"required"`
}

type desktopPermissionRequestResponse struct {
	*desktop.PermissionRequestResult
	Platform    string `json:"platform,omitempty"`
	Required    bool   `json:"required"`
	NotRequired bool   `json:"notRequired,omitempty"`
}

func normalizePermissionsResponseOwned(cp *desktop.PermissionsResponse, target string) desktopPermissionsResponse {
	if cp == nil {
		cp = &desktop.PermissionsResponse{
			Platform: runtime.GOOS,
			Items:    []desktop.PermissionItem{},
		}
	}
	if trimASCIIWhitespace(cp.Platform) == "" {
		cp.Platform = runtime.GOOS
	} else {
		p := trimASCIIWhitespace(cp.Platform)
		if p != "darwin" && p != "linux" && p != "windows" {
			p = strings.ToLower(p)
		}
		cp.Platform = p
	}
	cp.Target = target
	required := isDarwinPlatform(cp.Platform)
	if !required {
		for i := range cp.Items {
			st := trimASCIIWhitespace(cp.Items[i].Status)
			if st == "" || strings.EqualFold(st, "unsupported") || strings.EqualFold(st, "not_determined") {
				cp.Items[i].Status = "not_required"
			}
			cp.Items[i].CanPrompt = false
			cp.Items[i].CanOpenSettings = false
			cp.Items[i].NeedsRestart = false
		}
		cp.NeedsRestart = false
	}
	return desktopPermissionsResponse{
		PermissionsResponse: cp,
		Required:            required,
	}
}

func normalizePermissionsResponse(resp *desktop.PermissionsResponse, target string) desktopPermissionsResponse {
	if resp == nil {
		return normalizePermissionsResponseOwned(nil, target)
	}
	return normalizePermissionsResponseOwned(cloneLocalPermissionsResponse(resp), target)
}

type cachedProxyPermsEntry struct {
	target    string
	jsonBytes []byte
	expiresAt int64
}

func (s *Server) loadProxyPermsJSON(target string) ([]byte, bool) {
	now := time.Now().UnixNano()
	if last := s.proxyPermsLast.Load(); last != nil && last.target == target && now < last.expiresAt {
		return last.jsonBytes, true
	}
	s.proxyPermsMu.RLock()
	entry := s.proxyPermsMap[target]
	s.proxyPermsMu.RUnlock()
	if entry != nil && now < entry.expiresAt {
		s.proxyPermsLast.Store(entry)
		return entry.jsonBytes, true
	}
	return nil, false
}

func (s *Server) storeProxyPermsJSON(target string, resp *desktop.PermissionsResponse) []byte {
	normalized := normalizePermissionsResponseOwned(resp, target)
	encoded := appendDesktopPermissionsResponseJSON(make([]byte, 0, 512), normalized)
	entry := &cachedProxyPermsEntry{
		target:    target,
		jsonBytes: encoded,
		expiresAt: time.Now().Add(localPermsCacheTTL).UnixNano(),
	}
	s.proxyPermsMu.Lock()
	if s.proxyPermsMap == nil {
		s.proxyPermsMap = make(map[string]*cachedProxyPermsEntry, 4)
	}
	s.proxyPermsMap[target] = entry
	s.proxyPermsMu.Unlock()
	s.proxyPermsLast.Store(entry)
	return encoded
}

func corePermissionsGrantedCount(resp *desktop.PermissionsResponse) int {
	if resp == nil {
		return 0
	}
	count := 0
	for i := range resp.Items {
		id := trimASCIIWhitespace(resp.Items[i].ID)
		if (id == "screen_recording" || id == "accessibility" ||
			strings.EqualFold(id, "screen_recording") || strings.EqualFold(id, "accessibility")) &&
			isPermissionStatusGranted(resp.Items[i].Status) {
			count++
		}
	}
	return count
}

func (s *Server) handleDesktopPermissions(w http.ResponseWriter, r *http.Request) {
	target := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "target"))
	if target == "" {
		target = "local"
	}

	if isRemoteDesktopTarget(target) {
		if s.pebbleClient == nil {
			writeError(w, http.StatusServiceUnavailable, "pebble host-daemon is not linked for remote target")
			return
		}
		if raw, ok := s.loadProxyPermsJSON(target); ok {
			writePreEncodedJSON(w, http.StatusOK, raw)
			return
		}
		resp, err := s.pebbleClient.FetchDesktopPermissions(r.Context(), target)
		if err != nil {
			writeError(w, pebbleDaemonErrorStatus(err), err.Error())
			return
		}
		if raw := s.storeProxyPermsJSON(target, resp); len(raw) > 0 {
			writePreEncodedJSON(w, http.StatusOK, raw)
			return
		}
		writeJSON(w, http.StatusOK, normalizePermissionsResponseOwned(resp, target))
		return
	}

	// Align with /api/info and local frame capture: inspect this host's own local TCC
	// permissions first, and only fall back to the linked Pebble host-daemon when the
	// linked daemon actually has more core permissions granted (e.g. unsigned CLI binary).
	snap, err := s.inspectLocalPermissionsCached(r.Context())
	var localResp *desktop.PermissionsResponse
	if err == nil && snap != nil {
		localResp = snap.resp
	}
	localGranted := corePermissionsGrantedCount(localResp)

	localNeedsFallback := localResp == nil || (snap != nil && snap.summary.Required && localGranted < 2)
	if s.pebbleClient != nil && localNeedsFallback {
		if raw, ok := s.loadProxyPermsJSON("local"); ok {
			writePreEncodedJSON(w, http.StatusOK, raw)
			return
		}
		if resp, pErr := s.pebbleClient.FetchDesktopPermissions(r.Context(), "local"); pErr == nil && resp != nil {
			if localResp == nil || corePermissionsGrantedCount(resp) > localGranted {
				if raw := s.storeProxyPermsJSON("local", resp); len(raw) > 0 {
					writePreEncodedJSON(w, http.StatusOK, raw)
					return
				}
				writeJSON(w, http.StatusOK, normalizePermissionsResponseOwned(resp, target))
				return
			}
		} else if pErr != nil {
			s.logPebblePermissionsFetchErr("desktop_permissions", pErr)
		}
	}

	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if snap != nil && len(snap.localJSON) > 0 && target == "local" {
		writePreEncodedJSON(w, http.StatusOK, snap.localJSON)
		return
	}
	writeJSON(w, http.StatusOK, normalizePermissionsResponse(localResp, target))
}

func (s *Server) handleDesktopPermissionRequest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target       string `json:"target"`
		Permission   string `json:"permission"`
		ID           string `json:"id"`
		OpenSettings bool   `json:"openSettings"`
		Reset        bool   `json:"reset"`
	}
	if err := decodeJSON(r, &body, false); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	permID := strings.TrimSpace(body.Permission)
	if permID == "" {
		permID = strings.TrimSpace(body.ID)
	}
	if permID == "" {
		writeError(w, http.StatusBadRequest, "permission is required")
		return
	}

	target := strings.TrimSpace(body.Target)
	if target == "" {
		target = strings.TrimSpace(r.URL.Query().Get("target"))
	}
	if target == "" {
		target = "local"
	}

	// Snapshot cached local platform before invalidating so we avoid an extra
	// inspectLocalPermissions call on macOS while still honoring mocked platforms in tests.
	var cachedLocalResp *desktop.PermissionsResponse
	if snap := s.localPermsCache.Load(); snap != nil && snap.resp != nil {
		cachedLocalResp = cloneLocalPermissionsResponse(snap.resp)
	}

	// Immediately invalidate cached permissions & /api/info snapshots on permission request.
	s.invalidatePermissionsCache()
	defer s.invalidatePermissionsCache()

	if isRemoteDesktopTarget(target) {
		if s.pebbleClient == nil {
			writeError(w, http.StatusServiceUnavailable, "pebble host-daemon is not linked for remote target")
			return
		}
		res, err := s.pebbleClient.RequestDesktopPermission(r.Context(), target, permID, body.OpenSettings, body.Reset)
		if err != nil {
			writeError(w, pebbleDaemonErrorStatus(err), err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}

	localResp := cachedLocalResp
	if localResp == nil && (!isDarwinPlatform(runtime.GOOS) || s.listPermissionsFn != nil) {
		localResp, _ = s.inspectLocalPermissions(r.Context())
	}
	localPlatform := runtime.GOOS
	if localResp != nil && strings.TrimSpace(localResp.Platform) != "" {
		localPlatform = strings.ToLower(strings.TrimSpace(localResp.Platform))
	}
	if !isDarwinPlatform(localPlatform) {
		norm := normalizePermissionsResponse(localResp, target)
		var matched desktop.PermissionItem
		found := strings.EqualFold(permID, "all")
		for _, it := range norm.Items {
			if strings.EqualFold(it.ID, permID) {
				matched = it
				found = true
				break
			}
		}
		if !found && len(norm.Items) > 0 {
			writeCodeError(w, http.StatusBadRequest, "unknown_permission", "unknown permission id "+strconv.Quote(permID))
			return
		}
		writeJSON(w, http.StatusOK, desktopPermissionRequestResponse{
			PermissionRequestResult: &desktop.PermissionRequestResult{
				OK:             true,
				Prompted:       false,
				OpenedSettings: false,
				Reset:          false,
				NeedsRestart:   false,
				Item:           matched,
				Items:          norm.Items,
			},
			Platform:    localPlatform,
			Required:    false,
			NotRequired: true,
		})
		return
	}

	if s.pebbleClient != nil && (localResp == nil || strings.TrimSpace(localResp.BundlePath) == "") {
		res, err := s.pebbleClient.RequestDesktopPermission(r.Context(), "local", permID, body.OpenSettings, body.Reset)
		if err == nil && res != nil {
			writeJSON(w, http.StatusOK, desktopPermissionRequestResponse{
				PermissionRequestResult: res,
				Platform:                localPlatform,
				Required:                true,
			})
			return
		}
		if !errors.Is(err, bridge.ErrPebbleDaemonUnreachable) && !errors.Is(err, bridge.ErrPebbleDaemonUnauthorized) {
			writeError(w, pebbleDaemonErrorStatus(err), err.Error())
			return
		}
	}

	res, err := s.requestLocalPermission(r.Context(), desktop.PermissionRequestOptions{
		ID:           permID,
		OpenSettings: body.OpenSettings,
		Reset:        body.Reset,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if res == nil {
		res = &desktop.PermissionRequestResult{
			OK:    false,
			Items: []desktop.PermissionItem{},
		}
	}
	if res.Items == nil {
		res.Items = []desktop.PermissionItem{}
	}
	writeJSON(w, http.StatusOK, desktopPermissionRequestResponse{
		PermissionRequestResult: res,
		Platform:                localPlatform,
		Required:                true,
	})
}

func (s *Server) proxyDesktopFilesIfNeeded(w http.ResponseWriter, r *http.Request) bool {
	target := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "target"))
	if isRemoteDesktopTarget(target) {
		if s.pebbleClient == nil || hasDesktopProxyHop(r) {
			writeError(w, http.StatusServiceUnavailable, "pebble host-daemon is not linked for remote target")
			return true
		}
		_ = s.pebbleClient.ProxyDesktopRequest(w, r, r.URL.Path)
		return true
	}
	if s.pebbleClient != nil && !hasDesktopProxyHop(r) {
		_ = s.pebbleClient.ProxyDesktopRequest(w, r, r.URL.Path)
		return true
	}
	return false
}

func (s *Server) handleDesktopV2Files(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if !s.requirePeerControlPolicy(w, r) {
			return
		}
	} else if !s.requirePeerViewPolicy(w, r) {
		return
	}
	if s.proxyDesktopFilesIfNeeded(w, r) {
		return
	}
	s.desktopV2.ServeFiles(w, r)
}

func decodeBase64FrameFast(raw string) ([]byte, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	src := unsafe.Slice(unsafe.StringData(raw), len(raw))
	dst := make([]byte, base64.StdEncoding.DecodedLen(len(src)))
	n, err := base64.StdEncoding.Decode(dst, src)
	if err != nil {
		return nil, err
	}
	return dst[:n], nil
}

func setQueryParamFast(rawQuery, key, val string) string {
	escaped := url.QueryEscape(val)
	if rawQuery == "" {
		return key + "=" + escaped
	}
	rem := rawQuery
	found := false
	hasPercentInKey := false
	for len(rem) > 0 {
		part := rem
		if amp := strings.IndexByte(rem, '&'); amp >= 0 {
			part = rem[:amp]
			rem = rem[amp+1:]
		} else {
			rem = ""
		}
		k := part
		if eq := strings.IndexByte(part, '='); eq >= 0 {
			k = part[:eq]
		}
		if strings.IndexByte(k, '%') >= 0 {
			hasPercentInKey = true
		}
		if k == key {
			found = true
			break
		}
	}
	if !found {
		return rawQuery + "&" + key + "=" + escaped
	}
	if hasPercentInKey {
		q, err := url.ParseQuery(rawQuery)
		if err != nil {
			return key + "=" + escaped
		}
		q.Set(key, val)
		return q.Encode()
	}
	// Replace matching key in-place without allocating url.Values or sorting.
	var sb strings.Builder
	sb.Grow(len(rawQuery) + len(escaped) + 1)
	rem = rawQuery
	replaced := false
	first := true
	for len(rem) > 0 {
		part := rem
		if amp := strings.IndexByte(rem, '&'); amp >= 0 {
			part = rem[:amp]
			rem = rem[amp+1:]
		} else {
			rem = ""
		}
		if part == "" {
			continue
		}
		k := part
		if eq := strings.IndexByte(part, '='); eq >= 0 {
			k = part[:eq]
		}
		if strings.IndexByte(k, '%') >= 0 {
			q, err := url.ParseQuery(rawQuery)
			if err != nil {
				return key + "=" + escaped
			}
			q.Set(key, val)
			return q.Encode()
		}
		if k == key {
			if replaced {
				continue
			}
			if !first {
				sb.WriteByte('&')
			}
			sb.WriteString(key)
			sb.WriteByte('=')
			sb.WriteString(escaped)
			replaced = true
			first = false
			continue
		}
		if !first {
			sb.WriteByte('&')
		}
		sb.WriteString(part)
		first = false
	}
	return sb.String()
}

// handleDesktopV2FilesPath bridges `/api/desktop/v2/files/{name}` to `pebble-kit/desktop/v2`'s
// ServeFiles router while also supporting direct `GET /api/desktop/v2/files/{name}` downloads.
func (s *Server) handleDesktopV2FilesPath(w http.ResponseWriter, r *http.Request) {
	name := trimASCIIWhitespace(r.PathValue("name"))
	if r.Method != http.MethodGet && r.Method != http.MethodHead || strings.EqualFold(name, "upload") {
		if !s.requirePeerControlPolicy(w, r) {
			return
		}
	} else if !s.requirePeerViewPolicy(w, r) {
		return
	}
	if s.proxyDesktopFilesIfNeeded(w, r) {
		return
	}
	if name == "" || strings.EqualFold(name, "upload") || strings.EqualFold(name, "download") || strings.EqualFold(name, "list") {
		s.desktopV2.ServeFiles(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	r2 := *r
	u2 := *r.URL
	u2.RawQuery = setQueryParamFast(u2.RawQuery, "name", name)
	r2.URL = &u2
	s.desktopV2.ServeFileDownload(w, &r2)
}
