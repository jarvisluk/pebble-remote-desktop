package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	windowStateFilename  = "window-state.json"
	minValidWindowWidth  = 320
	minValidWindowHeight = 240
	minValidWindowCoord  = -10000
)

// windowRect describes a window or screen work-area rectangle in DIP coordinates.
type windowRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// windowState is the persisted desktop shell window geometry and state.
// Normal (unmaximized) bounds are always retained alongside Maximised so
// restoring from maximized returns to the user's preferred normal window frame.
type windowState struct {
	X           int  `json:"x"`
	Y           int  `json:"y"`
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	HasPosition bool `json:"hasPosition"`
	Maximised   bool `json:"maximised"`
}

// screenWorkArea is a platform-independent view of a connected display's work area.
type screenWorkArea struct {
	Index     int
	WorkArea  windowRect
	IsPrimary bool
}

// resolvedWindowPlacement holds clamped window placement ready to apply to Wails options.
type resolvedWindowPlacement struct {
	Width       int
	Height      int
	X           int // relative to ScreenIndex WorkArea when ScreenIndex >= 0, else absolute
	Y           int // relative to ScreenIndex WorkArea when ScreenIndex >= 0, else absolute
	AbsX        int
	AbsY        int
	HasPosition bool
	Maximised   bool
	ScreenIndex int // -1 when no screen geometry is available yet
}

func isValidWindowBounds(r windowRect) bool {
	return r.Width >= minValidWindowWidth &&
		r.Height >= minValidWindowHeight &&
		r.X > minValidWindowCoord &&
		r.Y > minValidWindowCoord
}

func rectIntersectionArea(a, b windowRect) int64 {
	left := max(a.X, b.X)
	top := max(a.Y, b.Y)
	right := min(a.X+a.Width, b.X+b.Width)
	bottom := min(a.Y+a.Height, b.Y+b.Height)
	if right <= left || bottom <= top {
		return 0
	}
	return int64(right-left) * int64(bottom-top)
}

func pickTargetScreen(candidate windowRect, hasPosition bool, screens []screenWorkArea) (screenWorkArea, bool) {
	var valid []screenWorkArea
	for _, s := range screens {
		if s.WorkArea.Width > 0 && s.WorkArea.Height > 0 {
			valid = append(valid, s)
		}
	}
	if len(valid) == 0 {
		return screenWorkArea{}, false
	}
	if hasPosition {
		var best screenWorkArea
		var bestArea int64
		for _, s := range valid {
			if area := rectIntersectionArea(candidate, s.WorkArea); area > bestArea {
				bestArea = area
				best = s
			}
		}
		if bestArea > 0 {
			return best, true
		}
	}
	for _, s := range valid {
		if s.IsPrimary {
			return s, true
		}
	}
	return valid[0], true
}

// resolveWindowPlacement resolves a saved windowState into safe, multi-monitor-clamped
// placement coordinates and dimensions.
func resolveWindowPlacement(saved *windowState, screens []screenWorkArea) resolvedWindowPlacement {
	w := defaultWindowWidth
	h := defaultWindowHeight
	x := 0
	y := 0
	hasPos := false
	maximised := false

	if saved != nil {
		if saved.Width > 0 && saved.Height > 0 {
			w = max(minWindowWidth, saved.Width)
			h = max(minWindowHeight, saved.Height)
		}
		if saved.HasPosition && saved.X > minValidWindowCoord && saved.Y > minValidWindowCoord {
			hasPos = true
			x = saved.X
			y = saved.Y
		}
		maximised = saved.Maximised
	}

	target, hasScreen := pickTargetScreen(windowRect{X: x, Y: y, Width: w, Height: h}, hasPos, screens)
	if !hasScreen {
		return resolvedWindowPlacement{
			Width:       w,
			Height:      h,
			X:           x,
			Y:           y,
			AbsX:        x,
			AbsY:        y,
			HasPosition: hasPos,
			Maximised:   maximised,
			ScreenIndex: -1,
		}
	}

	wa := target.WorkArea
	effMinW := min(minWindowWidth, wa.Width)
	effMinH := min(minWindowHeight, wa.Height)
	if w > wa.Width {
		w = wa.Width
	}
	if h > wa.Height {
		h = wa.Height
	}
	if w < effMinW {
		w = effMinW
	}
	if h < effMinH {
		h = effMinH
	}

	if !hasPos {
		return resolvedWindowPlacement{
			Width:       w,
			Height:      h,
			HasPosition: false,
			Maximised:   maximised,
			ScreenIndex: target.Index,
		}
	}

	maxX := wa.X + max(0, wa.Width-w)
	maxY := wa.Y + max(0, wa.Height-h)
	absX := min(max(x, wa.X), maxX)
	absY := min(max(y, wa.Y), maxY)
	return resolvedWindowPlacement{
		Width:       w,
		Height:      h,
		X:           absX - wa.X,
		Y:           absY - wa.Y,
		AbsX:        absX,
		AbsY:        absY,
		HasPosition: true,
		Maximised:   maximised,
		ScreenIndex: target.Index,
	}
}

// windowStateStore tracks and persists the desktop window's normal bounds and maximized
// state across tray hibernation destroy/recreate cycles and full application restarts.
type windowStateStore struct {
	mu         sync.Mutex
	path       string
	state      *windowState
	dirty      bool
	flushTimer *time.Timer
	stopped    bool
}

func newWindowStateStore(stateDir string) *windowStateStore {
	s := &windowStateStore{}
	if stateDir != "" {
		s.path = filepath.Join(stateDir, windowStateFilename)
		s.loadLocked()
	}
	return s
}

func (s *windowStateStore) loadLocked() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var loaded windowState
	if err := json.Unmarshal(data, &loaded); err != nil {
		return
	}
	if loaded.Width < minValidWindowWidth || loaded.Height < minValidWindowHeight {
		loaded.Width = defaultWindowWidth
		loaded.Height = defaultWindowHeight
	}
	if loaded.HasPosition && (loaded.X <= minValidWindowCoord || loaded.Y <= minValidWindowCoord) {
		loaded.HasPosition = false
		loaded.X = 0
		loaded.Y = 0
	}
	s.state = &loaded
}

func (s *windowStateStore) Snapshot() *windowState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return nil
	}
	cp := *s.state
	return &cp
}

func (s *windowStateStore) ensureStateLocked() *windowState {
	if s.state == nil {
		s.state = &windowState{
			Width:  defaultWindowWidth,
			Height: defaultWindowHeight,
		}
	}
	return s.state
}

// RecordSnapshot captures the live window's bounds and state.
// Minimized and fullscreen snapshots are ignored so Win32 (-32000,-32000) or
// transient fullscreen sizes never overwrite the user's normal bounds.
// Maximized snapshots update Maximised=true while preserving the last normal bounds.
func (s *windowStateStore) RecordSnapshot(bounds windowRect, maximised, minimised, fullscreen bool) {
	if minimised || fullscreen {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.ensureStateLocked()
	if maximised {
		if !st.Maximised {
			st.Maximised = true
			s.dirty = true
		}
		return
	}
	changed := false
	if st.Maximised {
		st.Maximised = false
		changed = true
	}
	if isValidWindowBounds(bounds) {
		if !st.HasPosition || st.X != bounds.X || st.Y != bounds.Y || st.Width != bounds.Width || st.Height != bounds.Height {
			st.X = bounds.X
			st.Y = bounds.Y
			st.Width = bounds.Width
			st.Height = bounds.Height
			st.HasPosition = true
			changed = true
		}
	}
	if changed {
		s.dirty = true
	}
}

// RecordMaximised updates only the maximized flag while retaining normal bounds.
func (s *windowStateStore) RecordMaximised(maximised bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.ensureStateLocked()
	if st.Maximised != maximised {
		st.Maximised = maximised
		s.dirty = true
	}
}

// ScheduleFlush schedules a debounced write to disk for high-frequency move/resize events.
func (s *windowStateStore) ScheduleFlush(delay time.Duration) {
	if delay <= 0 {
		_ = s.Flush()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || !s.dirty || s.path == "" {
		return
	}
	if s.flushTimer != nil {
		s.flushTimer.Reset(delay)
		return
	}
	s.flushTimer = time.AfterFunc(delay, func() {
		_ = s.Flush()
	})
}

// Flush immediately persists any pending window state atomically to disk.
func (s *windowStateStore) Flush() error {
	s.mu.Lock()
	if s.flushTimer != nil {
		s.flushTimer.Stop()
		s.flushTimer = nil
	}
	if !s.dirty || s.state == nil || s.path == "" {
		s.mu.Unlock()
		return nil
	}
	snapshot := *s.state
	path := s.path
	s.dirty = false
	s.mu.Unlock()

	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".window-state-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// Stop cancels any pending debounced flush timer and flushes final state to disk.
func (s *windowStateStore) Stop() {
	s.mu.Lock()
	s.stopped = true
	if s.flushTimer != nil {
		s.flushTimer.Stop()
		s.flushTimer = nil
	}
	s.mu.Unlock()
	_ = s.Flush()
}
