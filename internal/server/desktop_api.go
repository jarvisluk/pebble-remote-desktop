package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
)

func (s *Server) getDisplays(ctx context.Context) []DisplayInfo {
	fnPtr := s.displaysFnPtr()
	now := time.Now().UnixNano()
	if snap := s.displaysCache.Load(); snap != nil && snap.fnPtr == fnPtr && now < snap.expiresAt {
		return snap.displays
	}

	displays, _ := s.displaysFlight.Do("displays", func() ([]DisplayInfo, error) {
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
		encoded, _ := json.Marshal(struct {
			Displays []DisplayInfo `json:"displays"`
		}{Displays: out})
		encoded = append(encoded, '\n')
		s.displaysCache.Store(&cachedDisplays{
			displays:  out,
			jsonBytes: encoded,
			expiresAt: time.Now().Add(displaysCacheTTL).UnixNano(),
			fnPtr:     fnPtr,
		})
		return out, nil
	})
	if displays == nil {
		return []DisplayInfo{}
	}
	return displays
}

var (
	peerViewDisabledJSON    = []byte("{\"code\":\"peer_view_disabled\",\"error\":\"peer viewing is disabled by host policy\"}\n")
	peerControlDisabledJSON = []byte("{\"code\":\"peer_control_disabled\",\"error\":\"peer control is disabled by host policy\"}\n")
)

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

func isRemoteMeshTarget(target string) bool {
	return isRemoteDesktopTarget(target)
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
	if isRemoteMeshTarget(target) {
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
	streamID := s.registerActiveStreamForTarget(normTarget, mode, cancel)
	unreg := s.peerSessions.register(requestPeerID(r), cancel)
	proxied := s.shouldProxyDesktopToPebble(r, target, requireAccessibility)
	transport := "ws"
	if proxied {
		transport = "proxy"
	}

	start := time.Now()
	sessionStatus := "closed"
	sessionErr := ""

	s.logDiag("info", "desktop", fmt.Sprintf("desktop_session_open mode=%s target=%s transport=%s", mode, normTarget, transport), map[string]string{
		"target":    normTarget,
		"mode":      mode,
		"transport": transport,
		"status":    "open",
	})

	defer func() {
		unreg()
		s.unregisterActiveStream(streamID)
		cancel()
		durMs := strconv.FormatInt(time.Since(start).Milliseconds(), 10)
		fields := map[string]string{
			"target":     normTarget,
			"mode":       mode,
			"transport":  transport,
			"sessionMs":  durMs,
			"durationMs": durMs,
			"status":     sessionStatus,
		}
		level := "info"
		if sessionErr != "" {
			fields["err"] = sessionErr
			level = "warn"
		}
		s.logDiag(level, "desktop", fmt.Sprintf("desktop_session_close mode=%s target=%s dur=%sms status=%s", mode, normTarget, durMs, sessionStatus), fields)
	}()
	r = r.WithContext(ctx)

	if proxied {
		if err := s.pebbleClient.ProxyDesktopRequest(w, r, upstreamPath); err != nil {
			sessionStatus = "error"
			sessionErr = err.Error()
		}
		return
	}
	if isRemoteMeshTarget(target) {
		sessionStatus = "error"
		sessionErr = "pebble host-daemon is not linked for remote target"
		writeError(w, http.StatusServiceUnavailable, sessionErr)
		return
	}
	localHandler(w, r)
}

var (
	desktopOKJSON              = []byte("{\"ok\":true}\n")
	frameThrottledActiveHeader = []string{"active-stream"}
	frameThrottledOtherHeader  = []string{"other-active-stream"}
)

func readSmallRequestBody(body io.ReadCloser, maxBytes int64, stackBuf []byte) ([]byte, error) {
	if body == nil || body == http.NoBody {
		return nil, nil
	}
	defer body.Close()
	lr := io.LimitedReader{R: body, N: maxBytes}
	n, err := io.ReadFull(&lr, stackBuf)
	if err == io.EOF {
		return nil, nil
	}
	if err == io.ErrUnexpectedEOF {
		return stackBuf[:n], nil
	}
	if err != nil {
		return nil, err
	}
	rest, readErr := io.ReadAll(&lr)
	if readErr != nil {
		return nil, readErr
	}
	combined := make([]byte, n+len(rest))
	copy(combined, stackBuf[:n])
	copy(combined[n:], rest)
	return combined, nil
}

func (s *Server) handleDesktopInput(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerControlPolicy(w, r) {
		return
	}

	target := trimASCIIWhitespace(queryParamFast(r.URL.RawQuery, "target"))
	start := time.Now()

	// Fast path: when target is already specified in query params (or local desktop engine is absent)
	// and we should proxy to Pebble daemon, forward r.Body directly without wasting JSON unmarshaling.
	if (target != "" || (s.desktop == nil && s.sendInputFn == nil)) && s.shouldProxyDesktopToPebble(r, target, true) {
		normTarget := target
		if normTarget == "" {
			normTarget = "local"
		}
		err := s.pebbleClient.ProxyDesktopRequest(w, r, "/api/desktop/input")
		if dur := time.Since(start); dur >= slowDesktopInputThreshold {
			fields := map[string]string{
				"target":    normTarget,
				"transport": "proxy",
				"durMs":     strconv.FormatInt(dur.Milliseconds(), 10),
				"status":    "ok",
			}
			if err != nil {
				fields["status"] = "error"
				fields["err"] = err.Error()
			}
			s.logDiag("warn", "desktop", fmt.Sprintf("desktop_input_rtt slow proxied input (%dms)", dur.Milliseconds()), fields)
		}
		return
	}

	var stackBuf [512]byte
	bodyBytes, err := readSmallRequestBody(r.Body, 2<<20, stackBuf[:])
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	var inputReq struct {
		desktop.UnifiedInput
		Target string `json:"target"`
	}
	var unmarshalErr error
	if len(bodyBytes) > 0 {
		unmarshalErr = json.Unmarshal(bodyBytes, &inputReq)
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
		if len(bodyBytes) > 0 {
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			r.ContentLength = int64(len(bodyBytes))
		}
		err := s.pebbleClient.ProxyDesktopRequest(w, r, "/api/desktop/input")
		if dur := time.Since(start); dur >= slowDesktopInputThreshold {
			fields := map[string]string{
				"target":    normTarget,
				"transport": "proxy",
				"durMs":     strconv.FormatInt(dur.Milliseconds(), 10),
				"status":    "ok",
			}
			if err != nil {
				fields["status"] = "error"
				fields["err"] = err.Error()
			}
			s.logDiag("warn", "desktop", fmt.Sprintf("desktop_input_rtt slow proxied input (%dms)", dur.Milliseconds()), fields)
		}
		return
	}
	if isRemoteMeshTarget(target) {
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

func pebbleDaemonErrorStatus(err error) int {
	if errors.Is(err, bridge.ErrPebbleDaemonUnreachable) {
		return http.StatusServiceUnavailable
	}
	var httpErr *bridge.PebbleDaemonHTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode >= 400 && httpErr.StatusCode < 600 {
		return httpErr.StatusCode
	}
	return http.StatusBadGateway
}

func writeJPEGFrame(w http.ResponseWriter, imgBytes []byte) {
	h := w.Header()
	h["Content-Type"] = jpegContentTypeHeader
	h["Cache-Control"] = noStoreCacheControlHeader
	h["Content-Length"] = contentLengthHeader(len(imgBytes))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(imgBytes)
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

	return s.localPermsFlight.Do("local", func() (*cachedLocalPerms, error) {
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
		var localJSON []byte
		if encoded, mErr := json.Marshal(normalized); mErr == nil {
			localJSON = append(encoded, '\n')
		}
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

type lastFrameCacheEntry struct {
	key   frameCacheKey
	entry *cachedFrameEntry
}

func (s *Server) storeFrameCache(key frameCacheKey, imgBytes []byte) {
	now := time.Now()
	nowNano := now.UnixNano()
	entry := &cachedFrameEntry{
		jpeg:       imgBytes,
		storedAt:   nowNano,
		freshUntil: now.Add(frameFreshTTL).UnixNano(),
		staleUntil: now.Add(frameStaleTTL).UnixNano(),
	}
	s.frameCacheMu.Lock()
	if s.frameCache == nil {
		s.frameCache = make(map[frameCacheKey]*cachedFrameEntry, 8)
	} else if len(s.frameCache) >= maxFrameCacheItems {
		for k, v := range s.frameCache {
			if nowNano >= v.staleUntil && !s.hasActiveVideoStreamForTarget(k.target) {
				delete(s.frameCache, k)
			}
		}
		if len(s.frameCache) >= maxFrameCacheItems {
			clear(s.frameCache)
		}
	}
	s.frameCache[key] = entry
	s.frameCacheMu.Unlock()
	s.lastFrame.Store(&lastFrameCacheEntry{key: key, entry: entry})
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

	// Automatic fallback to linked local Pebble host-daemon when local capture fails
	// (e.g., unsigned CLI binary lacks macOS Screen Recording TCC grant) or is unavailable.
	// Skip fallback if X-Pebble-Desktop-Hop is already present to prevent proxy loops.
	if s.pebbleClient != nil && !hasHop {
		if imgBytes, proxyErr := s.pebbleClient.FetchDesktopFrameJPEG(ctx, "local", maxWidth, quality); proxyErr == nil && len(imgBytes) > 0 {
			return imgBytes, nil
		}
	}

	return nil, localErr
}

type frameQueryParams struct {
	target   string
	maxWidth int
	quality  int
	display  string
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
		if strings.IndexAny(k, "%+") >= 0 {
			if unesc, err := url.QueryUnescape(k); err == nil {
				k = unesc
			}
		}
		switch k {
		case "target":
			if !hasTarget {
				hasTarget = true
				if strings.IndexAny(v, "%+") >= 0 {
					if unesc, err := url.QueryUnescape(v); err == nil {
						v = unesc
					}
				}
				out.target = trimASCIIWhitespace(v)
			}
		case "maxWidth":
			if !hasMaxWidth {
				hasMaxWidth = true
				if strings.IndexAny(v, "%+") >= 0 {
					if unesc, err := url.QueryUnescape(v); err == nil {
						v = unesc
					}
				}
				if raw := trimASCIIWhitespace(v); raw != "" {
					if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
						if parsed < 320 {
							parsed = 320
						} else if parsed > 3840 {
							parsed = 3840
						}
						out.maxWidth = parsed
					}
				}
			}
		case "maxDim":
			if !hasMaxDim {
				hasMaxDim = true
				if strings.IndexAny(v, "%+") >= 0 {
					if unesc, err := url.QueryUnescape(v); err == nil {
						v = unesc
					}
				}
				maxDimRaw = trimASCIIWhitespace(v)
			}
		case "quality":
			if !hasQuality {
				hasQuality = true
				if strings.IndexAny(v, "%+") >= 0 {
					if unesc, err := url.QueryUnescape(v); err == nil {
						v = unesc
					}
				}
				out.quality = parseQualityParam(v, defaultQuality)
			}
		case "display":
			if !hasDisplay {
				hasDisplay = true
				if strings.IndexAny(v, "%+") >= 0 {
					if unesc, err := url.QueryUnescape(v); err == nil {
						v = unesc
					}
				}
				out.display = trimASCIIWhitespace(v)
			}
		}
	}
	if !hasMaxWidth && maxDimRaw != "" {
		if parsed, err := strconv.Atoi(maxDimRaw); err == nil && parsed > 0 {
			if parsed < 320 {
				parsed = 320
			} else if parsed > 3840 {
				parsed = 3840
			}
			out.maxWidth = parsed
		}
	}
	return out
}

func (s *Server) handleDesktopFrame(w http.ResponseWriter, r *http.Request) {
	if !s.requirePeerViewPolicy(w, r) {
		return
	}
	params := parseFrameQueryParams(r.URL.RawQuery, 1440, 75)
	target := params.target
	maxWidth := params.maxWidth
	quality := params.quality
	hasHop := hasDesktopProxyHop(r)

	normTarget := target
	if normTarget == "" {
		normTarget = "local"
	}
	windowID := ""
	if !isRemoteDesktopTarget(target) {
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
	activeForTarget := s.hasActiveVideoStreamForTarget(normTarget)
	anyActiveVideo := activeForTarget || s.hasAnyActiveVideoStream()

	var entry *cachedFrameEntry
	if last := s.lastFrame.Load(); last != nil && last.key == key {
		entry = last.entry
	} else {
		s.frameCacheMu.RLock()
		entry = s.frameCache[key]
		if entry == nil && activeForTarget {
			entry = s.lookupAnyTargetFrameCacheLocked(normTarget, key.frameFnPtr, now, activeStreamFrameMaxAge)
		}
		s.frameCacheMu.RUnlock()
	}

	// Pause background /api/desktop/frame polling for any target with an active live V2 video
	// stream so thumbnail captures never contend with the live hardware encoder or QUIC stream.
	if activeForTarget && entry != nil && now-entry.storedAt <= activeStreamFrameMaxAge.Nanoseconds() {
		w.Header()["X-Pebble-Frame-Throttled"] = frameThrottledActiveHeader
		writeJPEGFrame(w, entry.jpeg)
		return
	}

	// While another target has an active live V2 video stream, throttle background remote
	// thumbnail polling (10s fresh / 30s stale) to avoid saturating the local host-daemon or LAN.
	if !activeForTarget && anyActiveVideo && isRemoteDesktopTarget(target) && entry != nil {
		age := now - entry.storedAt
		if age <= otherTargetActiveStreamFreshTTL.Nanoseconds() {
			w.Header()["X-Pebble-Frame-Throttled"] = frameThrottledOtherHeader
			writeJPEGFrame(w, entry.jpeg)
			return
		}
		if age <= otherTargetActiveStreamStaleTTL.Nanoseconds() {
			w.Header()["X-Pebble-Frame-Throttled"] = frameThrottledOtherHeader
			writeJPEGFrame(w, entry.jpeg)
			if entry.refreshing.CompareAndSwap(false, true) {
				if s.trackBG() {
					go func(e *cachedFrameEntry, k frameCacheKey) {
						defer s.bgWG.Done()
						defer e.refreshing.Store(false)
						parentCtx := s.closeCtx
						if parentCtx == nil {
							parentCtx = context.Background()
						}
						bgCtx, cancel := context.WithTimeout(parentCtx, 2*time.Second)
						defer cancel()
						if imgBytes, err := s.fetchDesktopFrameUncached(bgCtx, target, windowID, maxWidth, quality, hasHop); err == nil && len(imgBytes) > 0 {
							s.storeFrameCache(k, imgBytes)
						}
					}(entry, key)
				} else {
					entry.refreshing.Store(false)
				}
			}
			return
		}
	}

	if entry != nil {
		if now < entry.freshUntil {
			writeJPEGFrame(w, entry.jpeg)
			return
		}
		if now < entry.staleUntil {
			writeJPEGFrame(w, entry.jpeg)
			if entry.refreshing.CompareAndSwap(false, true) {
				if s.trackBG() {
					go func(e *cachedFrameEntry, k frameCacheKey) {
						defer s.bgWG.Done()
						defer e.refreshing.Store(false)
						parentCtx := s.closeCtx
						if parentCtx == nil {
							parentCtx = context.Background()
						}
						bgCtx, cancel := context.WithTimeout(parentCtx, 2*time.Second)
						defer cancel()
						if imgBytes, err := s.fetchDesktopFrameUncached(bgCtx, target, windowID, maxWidth, quality, hasHop); err == nil && len(imgBytes) > 0 {
							s.storeFrameCache(k, imgBytes)
						}
					}(entry, key)
				} else {
					entry.refreshing.Store(false)
				}
			}
			return
		}
	}

	imgBytes, err := s.frameFlight.Do(key.flightKey(), func() ([]byte, error) {
		start := time.Now()
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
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
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":              err.Error(),
			"permissionRequired": isPermissionDeniedError(err),
		})
		return
	}
	writeJPEGFrame(w, imgBytes)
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
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return nil
	}
	encoded = append(encoded, '\n')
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

	if s.pebbleClient != nil {
		if raw, ok := s.loadProxyPermsJSON("local"); ok {
			writePreEncodedJSON(w, http.StatusOK, raw)
			return
		}
		if resp, err := s.pebbleClient.FetchDesktopPermissions(r.Context(), "local"); err == nil && resp != nil {
			if raw := s.storeProxyPermsJSON("local", resp); len(raw) > 0 {
				writePreEncodedJSON(w, http.StatusOK, raw)
				return
			}
			writeJSON(w, http.StatusOK, normalizePermissionsResponseOwned(resp, target))
			return
		}
	}

	snap, err := s.inspectLocalPermissionsCached(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if snap != nil && len(snap.localJSON) > 0 && target == "local" {
		writePreEncodedJSON(w, http.StatusOK, snap.localJSON)
		return
	}
	var resp *desktop.PermissionsResponse
	if snap != nil {
		resp = snap.resp
	}
	writeJSON(w, http.StatusOK, normalizePermissionsResponse(resp, target))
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
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "unknown permission id " + strconv.Quote(permID),
				"code":  "unknown_permission",
			})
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

	if s.pebbleClient != nil {
		res, err := s.pebbleClient.RequestDesktopPermission(r.Context(), "local", permID, body.OpenSettings, body.Reset)
		if err == nil && res != nil {
			writeJSON(w, http.StatusOK, desktopPermissionRequestResponse{
				PermissionRequestResult: res,
				Platform:                localPlatform,
				Required:                true,
			})
			return
		}
		if !errors.Is(err, bridge.ErrPebbleDaemonUnreachable) {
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
		if k == key {
			found = true
			break
		}
	}
	if !found {
		return rawQuery + "&" + key + "=" + escaped
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return key + "=" + escaped
	}
	q.Set(key, val)
	return q.Encode()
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
