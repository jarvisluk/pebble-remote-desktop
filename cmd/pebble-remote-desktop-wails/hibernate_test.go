package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeManagedWindow struct {
	id         uint
	mu         sync.Mutex
	shown      int
	hidden     int
	focused    int
	closed     int
	closeHook  func(id uint) bool // mirrors Wails WindowClosing hook returning true when cancelled
	closedCh   chan uint
	destroyed  bool
}

func (w *fakeManagedWindow) ID() uint { return w.id }

func (w *fakeManagedWindow) Show() {
	w.mu.Lock()
	w.shown++
	w.mu.Unlock()
}

func (w *fakeManagedWindow) Hide() {
	w.mu.Lock()
	w.hidden++
	w.mu.Unlock()
}

func (w *fakeManagedWindow) Focus() {
	w.mu.Lock()
	w.focused++
	w.mu.Unlock()
}

// SimulateUserClose triggers the WindowClosing hook as if the user clicked X.
func (w *fakeManagedWindow) SimulateUserClose() {
	w.Close()
}

func (w *fakeManagedWindow) Close() {
	if w.closeHook != nil && w.closeHook(w.id) {
		w.Hide()
		return
	}
	w.mu.Lock()
	w.closed++
	w.destroyed = true
	ch := w.closedCh
	w.mu.Unlock()
	if ch != nil {
		ch <- w.id
	}
}

func (w *fakeManagedWindow) stats() (shown, hidden, focused, closed int, destroyed bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.shown, w.hidden, w.focused, w.closed, w.destroyed
}

func TestResolveHibernateDelay(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want time.Duration
	}{
		{
			name: "default when unset",
			env:  map[string]string{},
			want: defaultHibernateDelay,
		},
		{
			name: "primary duration string",
			env:  map[string]string{hibernateDelayEnvVar: "1500ms"},
			want: 1500 * time.Millisecond,
		},
		{
			name: "primary numeric seconds",
			env:  map[string]string{hibernateDelayEnvVar: "2.5"},
			want: 2500 * time.Millisecond,
		},
		{
			name: "legacy env fallback",
			env:  map[string]string{hibernateDelayLegacyEnvVar: "3s"},
			want: 3 * time.Second,
		},
		{
			name: "primary overrides legacy",
			env: map[string]string{
				hibernateDelayEnvVar:       "750ms",
				hibernateDelayLegacyEnvVar: "9s",
			},
			want: 750 * time.Millisecond,
		},
		{
			name: "invalid falls back to default",
			env:  map[string]string{hibernateDelayEnvVar: "not-a-duration"},
			want: defaultHibernateDelay,
		},
		{
			name: "non-positive falls back to default",
			env:  map[string]string{hibernateDelayEnvVar: "-5s"},
			want: defaultHibernateDelay,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveHibernateDelay(func(k string) string { return tc.env[k] })
			if got != tc.want {
				t.Fatalf("resolveHibernateDelay() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWindowHibernateControllerStartHiddenCreatesZeroWindowsUntilShow(t *testing.T) {
	var created atomic.Int32
	var nextID atomic.Uint64
	var ctrl *windowHibernateController

	ctrl = newWindowHibernateController(
		true,
		20*time.Millisecond,
		func() managedWindow {
			created.Add(1)
			return &fakeManagedWindow{
				id:        uint(nextID.Add(1)),
				closeHook: ctrl.ShouldInterceptClose,
			}
		},
		nil,
	)
	defer ctrl.Stop()

	if !ctrl.IsHibernated() {
		t.Fatal("expected startHidden controller to begin hibernated")
	}
	if ctrl.HasWindow() || ctrl.CurrentWindow() != nil {
		t.Fatal("expected zero windows created on hidden startup")
	}
	if got := created.Load(); got != 0 {
		t.Fatalf("createWindow called %d times on hidden startup, want 0", got)
	}

	ctrl.ShowWindow()
	if ctrl.IsHibernated() {
		t.Fatal("expected controller to leave hibernated state after ShowWindow")
	}
	if !ctrl.HasWindow() {
		t.Fatal("expected live window after ShowWindow")
	}
	if got := created.Load(); got != 1 {
		t.Fatalf("createWindow called %d times, want 1", got)
	}
	w := ctrl.CurrentWindow().(*fakeManagedWindow)
	shown, _, focused, closed, destroyed := w.stats()
	if shown != 1 || focused != 1 || closed != 0 || destroyed {
		t.Fatalf("unexpected window stats after first ShowWindow: shown=%d focused=%d closed=%d destroyed=%v", shown, focused, closed, destroyed)
	}
}

func TestWindowHibernateControllerCloseGraceDestroyAndMultiCycleReopen(t *testing.T) {
	destroyedCh := make(chan uint, 8)
	trimCh := make(chan struct{}, 8)
	var nextID atomic.Uint64
	var ctrl *windowHibernateController

	ctrl = newWindowHibernateController(
		false,
		30*time.Millisecond,
		func() managedWindow {
			return &fakeManagedWindow{
				id:        uint(nextID.Add(1)),
				closeHook: ctrl.ShouldInterceptClose,
				closedCh:  destroyedCh,
			}
		},
		func() { trimCh <- struct{}{} },
	)
	defer ctrl.Stop()

	// Initial foreground launch creates window #1.
	ctrl.ShowWindow()
	w1 := ctrl.CurrentWindow().(*fakeManagedWindow)
	if w1.ID() != 1 {
		t.Fatalf("initial window ID = %d, want 1", w1.ID())
	}

	// Quick close + reopen before grace period expires must reuse window #1 and NOT destroy it.
	w1.SimulateUserClose()
	ctrl.ShowWindow()
	if ctrl.IsHibernated() {
		t.Fatal("expected quick reopen to cancel hibernation")
	}
	if cur := ctrl.CurrentWindow(); cur != w1 {
		t.Fatalf("expected quick reopen to reuse window #1, got %v", cur)
	}
	select {
	case id := <-destroyedCh:
		t.Fatalf("window %d was unexpectedly destroyed after quick reopen", id)
	case <-time.After(60 * time.Millisecond):
	}

	// Repeated full cycles: user close -> hide -> grace period -> destroy + trim -> reopen fresh window.
	prevWin := w1
	for cycle := uint(1); cycle <= 3; cycle++ {
		prevID := prevWin.ID()
		prevWin.SimulateUserClose()

		_, hidden, _, _, destroyed := prevWin.stats()
		if hidden == 0 || destroyed {
			t.Fatalf("cycle %d: expected user close to hide without immediate destroy (hidden=%d destroyed=%v)", cycle, hidden, destroyed)
		}

		select {
		case gotID := <-destroyedCh:
			if gotID != prevID {
				t.Fatalf("cycle %d: destroyed window ID = %d, want %d", cycle, gotID, prevID)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("cycle %d: timed out waiting for window destroy", cycle)
		}

		select {
		case <-trimCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("cycle %d: timed out waiting for memory trim callback", cycle)
		}

		if !ctrl.IsHibernated() || ctrl.HasWindow() {
			t.Fatalf("cycle %d: expected hibernated=true and HasWindow=false after destroy", cycle)
		}

		// Reopen (e.g. tray click or incoming pairing request) must create a brand-new window.
		ctrl.ShowWindow()
		nextWin := ctrl.CurrentWindow().(*fakeManagedWindow)
		if nextWin == nil || nextWin.ID() == prevID {
			t.Fatalf("cycle %d: expected brand-new window ID != %d, got %v", cycle, prevID, nextWin)
		}
		if ctrl.IsHibernated() || !ctrl.HasWindow() {
			t.Fatalf("cycle %d: expected active window after reopen", cycle)
		}
		prevWin = nextWin
	}
}

func TestWindowHibernateControllerConcurrentShowSingleflight(t *testing.T) {
	var created atomic.Int32
	createStarted := make(chan struct{}, 1)
	releaseCreate := make(chan struct{})
	var nextID atomic.Uint64
	var ctrl *windowHibernateController

	ctrl = newWindowHibernateController(
		true,
		25*time.Millisecond,
		func() managedWindow {
			created.Add(1)
			select {
			case createStarted <- struct{}{}:
			default:
			}
			<-releaseCreate
			return &fakeManagedWindow{
				id:        uint(nextID.Add(1)),
				closeHook: ctrl.ShouldInterceptClose,
			}
		},
		nil,
	)
	defer ctrl.Stop()

	const callers = 8
	var wg sync.WaitGroup
	wg.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer wg.Done()
			ctrl.ShowWindow()
		}()
	}

	select {
	case <-createStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for createWindow to start")
	}
	close(releaseCreate)
	wg.Wait()

	if got := created.Load(); got != 1 {
		t.Fatalf("concurrent ShowWindow created %d windows, want 1", got)
	}
	if !ctrl.HasWindow() || ctrl.IsHibernated() {
		t.Fatal("expected single active window after concurrent ShowWindow calls")
	}
}

func TestWindowHibernateControllerStopAllowsCloseWithoutInterception(t *testing.T) {
	destroyedCh := make(chan uint, 2)
	var ctrl *windowHibernateController

	ctrl = newWindowHibernateController(
		false,
		5*time.Second,
		func() managedWindow {
			return &fakeManagedWindow{
				id:        1,
				closeHook: ctrl.ShouldInterceptClose,
				closedCh:  destroyedCh,
			}
		},
		nil,
	)
	ctrl.ShowWindow()
	w := ctrl.CurrentWindow().(*fakeManagedWindow)

	// Simulate app.Quit() -> OnShutdown -> ctrl.Stop() -> Wails closes open windows.
	ctrl.Stop()
	w.Close()

	select {
	case gotID := <-destroyedCh:
		if gotID != 1 {
			t.Fatalf("destroyed ID = %d, want 1", gotID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected Stop() to allow window close without cancellation")
	}
}

func TestWindowHibernateControllerRaceStress(t *testing.T) {
	var nextID atomic.Uint64
	var ctrl *windowHibernateController

	ctrl = newWindowHibernateController(
		true,
		5*time.Millisecond,
		func() managedWindow {
			return &fakeManagedWindow{
				id:        uint(nextID.Add(1)),
				closeHook: ctrl.ShouldInterceptClose,
			}
		},
		func() {},
	)

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				ctrl.ShowWindow()
				if cur := ctrl.CurrentWindow(); cur != nil {
					if fw, ok := cur.(*fakeManagedWindow); ok {
						fw.SimulateUserClose()
					}
				}
				runtime.Gosched()
			}
		}()
	}
	wg.Wait()
	ctrl.Stop()
}
