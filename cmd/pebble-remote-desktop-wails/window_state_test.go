package main

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveWindowPlacementDefaultsAndMultiMonitorClamping(t *testing.T) {
	primary := screenWorkArea{
		Index:     0,
		WorkArea:  windowRect{X: 0, Y: 0, Width: 1920, Height: 1040},
		IsPrimary: true,
	}
	secondary := screenWorkArea{
		Index:     1,
		WorkArea:  windowRect{X: 1920, Y: 0, Width: 2560, Height: 1400},
		IsPrimary: false,
	}
	small := screenWorkArea{
		Index:     0,
		WorkArea:  windowRect{X: 0, Y: 0, Width: 1024, Height: 600},
		IsPrimary: true,
	}

	t.Run("default when no saved state", func(t *testing.T) {
		got := resolveWindowPlacement(nil, []screenWorkArea{primary, secondary})
		if got.Width != defaultWindowWidth || got.Height != defaultWindowHeight {
			t.Fatalf("size = %dx%d, want %dx%d", got.Width, got.Height, defaultWindowWidth, defaultWindowHeight)
		}
		if got.HasPosition {
			t.Fatal("expected HasPosition=false for default centered launch")
		}
		if got.Maximised {
			t.Fatal("expected Maximised=false by default")
		}
		if got.ScreenIndex != 0 {
			t.Fatalf("ScreenIndex = %d, want 0 (primary)", got.ScreenIndex)
		}
	})

	t.Run("restores saved frame on secondary monitor with relative coordinates", func(t *testing.T) {
		saved := &windowState{
			X:           2120,
			Y:           140,
			Width:       1360,
			Height:      880,
			HasPosition: true,
			Maximised:   false,
		}
		got := resolveWindowPlacement(saved, []screenWorkArea{primary, secondary})
		if got.ScreenIndex != 1 {
			t.Fatalf("ScreenIndex = %d, want 1 (secondary)", got.ScreenIndex)
		}
		if !got.HasPosition {
			t.Fatal("expected HasPosition=true")
		}
		if got.AbsX != 2120 || got.AbsY != 140 {
			t.Fatalf("abs pos = (%d,%d), want (2120,140)", got.AbsX, got.AbsY)
		}
		if got.X != 200 || got.Y != 140 {
			t.Fatalf("screen-relative pos = (%d,%d), want (200,140)", got.X, got.Y)
		}
		if got.Width != 1360 || got.Height != 880 {
			t.Fatalf("size = %dx%d, want 1360x880", got.Width, got.Height)
		}
	})

	t.Run("clamps disconnected monitor back onto primary display", func(t *testing.T) {
		saved := &windowState{
			X:           3200,
			Y:           250,
			Width:       1400,
			Height:      900,
			HasPosition: true,
			Maximised:   true,
		}
		got := resolveWindowPlacement(saved, []screenWorkArea{primary})
		if got.ScreenIndex != 0 {
			t.Fatalf("ScreenIndex = %d, want 0", got.ScreenIndex)
		}
		if got.AbsX < 0 || got.AbsX+got.Width > primary.WorkArea.Width {
			t.Fatalf("clamped X=%d Width=%d outside primary %+v", got.AbsX, got.Width, primary.WorkArea)
		}
		if got.AbsY < 0 || got.AbsY+got.Height > primary.WorkArea.Height {
			t.Fatalf("clamped Y=%d Height=%d outside primary %+v", got.AbsY, got.Height, primary.WorkArea)
		}
		if !got.Maximised {
			t.Fatal("expected Maximised=true preserved")
		}
	})

	t.Run("clamps oversized saved window to smaller screen", func(t *testing.T) {
		saved := &windowState{
			X:           100,
			Y:           100,
			Width:       1600,
			Height:      1000,
			HasPosition: true,
		}
		got := resolveWindowPlacement(saved, []screenWorkArea{small})
		if got.Width != small.WorkArea.Width || got.Height != small.WorkArea.Height {
			t.Fatalf("size = %dx%d, want %dx%d", got.Width, got.Height, small.WorkArea.Width, small.WorkArea.Height)
		}
		if got.AbsX != 0 || got.AbsY != 0 {
			t.Fatalf("pos = (%d,%d), want (0,0)", got.AbsX, got.AbsY)
		}
	})

	t.Run("enforces minimum size when screens unavailable", func(t *testing.T) {
		saved := &windowState{
			X:           120,
			Y:           80,
			Width:       400,
			Height:      300,
			HasPosition: true,
		}
		got := resolveWindowPlacement(saved, nil)
		if got.ScreenIndex != -1 {
			t.Fatalf("ScreenIndex = %d, want -1", got.ScreenIndex)
		}
		if got.Width != minWindowWidth || got.Height != minWindowHeight {
			t.Fatalf("size = %dx%d, want min %dx%d", got.Width, got.Height, minWindowWidth, minWindowHeight)
		}
		if got.X != 120 || got.Y != 80 {
			t.Fatalf("pos = (%d,%d), want (120,80)", got.X, got.Y)
		}
	})
}

func TestWindowStateStorePersistenceAndGuards(t *testing.T) {
	dir := t.TempDir()
	store := newWindowStateStore(dir)
	if store.Snapshot() != nil {
		t.Fatal("expected nil snapshot on fresh directory")
	}

	// Normal move & resize saved and persisted.
	store.RecordSnapshot(windowRect{X: 240, Y: 160, Width: 1320, Height: 840}, false, false, false)
	if err := store.Flush(); err != nil {
		t.Fatalf("Flush failed: %v", err)
	}

	// Maximizing preserves normal bounds while setting Maximised=true.
	store.RecordSnapshot(windowRect{X: 0, Y: 0, Width: 1920, Height: 1040}, true, false, false)
	snap := store.Snapshot()
	if snap == nil || !snap.Maximised {
		t.Fatalf("expected Maximised=true, got %+v", snap)
	}
	if snap.X != 240 || snap.Y != 160 || snap.Width != 1320 || snap.Height != 840 {
		t.Fatalf("maximizing overwrote normal bounds: %+v", snap)
	}

	// Minimized (-32000,-32000) and fullscreen snapshots must be completely ignored.
	store.RecordSnapshot(windowRect{X: -32000, Y: -32000, Width: 160, Height: 28}, false, true, false)
	store.RecordSnapshot(windowRect{X: 0, Y: 0, Width: 2560, Height: 1440}, false, false, true)
	snap = store.Snapshot()
	if !snap.Maximised || snap.X != 240 || snap.Y != 160 || snap.Width != 1320 || snap.Height != 840 {
		t.Fatalf("minimized/fullscreen snapshot corrupted state: %+v", snap)
	}
	if err := store.Flush(); err != nil {
		t.Fatalf("Flush after maximize failed: %v", err)
	}

	// Reload in a brand-new store (simulating full app restart).
	reloaded := newWindowStateStore(dir)
	got := reloaded.Snapshot()
	if got == nil {
		t.Fatal("expected persisted state after restart")
	}
	if !got.HasPosition || !got.Maximised || got.X != 240 || got.Y != 160 || got.Width != 1320 || got.Height != 840 {
		t.Fatalf("reloaded state mismatch: %+v", got)
	}

	// Unmaximizing updates Maximised=false and captures new normal bounds.
	reloaded.RecordSnapshot(windowRect{X: 300, Y: 180, Width: 1280, Height: 800}, false, false, false)
	reloaded.Stop()

	reloaded2 := newWindowStateStore(dir)
	got2 := reloaded2.Snapshot()
	if got2 == nil || got2.Maximised || got2.X != 300 || got2.Y != 180 || got2.Width != 1280 || got2.Height != 800 {
		t.Fatalf("reloaded2 state mismatch: %+v", got2)
	}
}

func TestWindowStateStoreCorruptFileGracefulFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, windowStateFilename), []byte("{corrupt json"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	store := newWindowStateStore(dir)
	if store.Snapshot() != nil {
		t.Fatalf("expected nil snapshot on corrupt file, got %+v", store.Snapshot())
	}
}

func TestWindowHibernatePreservesGeometryAcrossDestroyAndReopen(t *testing.T) {
	dir := t.TempDir()
	store := newWindowStateStore(dir)
	destroyedCh := make(chan uint, 4)
	var nextID atomic.Uint64
	var ctrl *windowHibernateController

	type statefulWindow struct {
		*fakeManagedWindow
		placement resolvedWindowPlacement
		bounds    windowRect
		maximised bool
	}

	screens := []screenWorkArea{
		{Index: 0, WorkArea: windowRect{X: 0, Y: 0, Width: 1920, Height: 1040}, IsPrimary: true},
	}

	var mu sync.Mutex
	var created []*statefulWindow

	ctrl = newWindowHibernateController(
		false,
		25*time.Millisecond,
		func() managedWindow {
			placement := resolveWindowPlacement(store.Snapshot(), screens)
			id := uint(nextID.Add(1))
			sw := &statefulWindow{
				placement: placement,
				bounds: windowRect{
					X:      placement.AbsX,
					Y:      placement.AbsY,
					Width:  placement.Width,
					Height: placement.Height,
				},
				maximised: placement.Maximised,
			}
			sw.fakeManagedWindow = &fakeManagedWindow{
				id:       id,
				closedCh: destroyedCh,
				closeHook: func(wid uint) bool {
					if !ctrl.IsDestroying(wid) && !ctrl.IsHidden() {
						store.RecordSnapshot(sw.bounds, sw.maximised, false, false)
						_ = store.Flush()
					}
					return ctrl.ShouldInterceptClose(wid)
				},
			}
			mu.Lock()
			created = append(created, sw)
			mu.Unlock()
			return sw
		},
		nil,
	)
	defer func() {
		ctrl.Stop()
		store.Stop()
	}()

	// 1. First launch uses default size, centered.
	ctrl.ShowWindow()
	w1 := ctrl.CurrentWindow().(*statefulWindow)
	if w1.placement.Width != defaultWindowWidth || w1.placement.Height != defaultWindowHeight || w1.placement.HasPosition {
		t.Fatalf("first launch placement = %+v, want default centered", w1.placement)
	}

	// 2. User resizes & moves window, then closes to tray -> grace delay destroys window.
	w1.bounds = windowRect{X: 260, Y: 140, Width: 1420, Height: 860}
	w1.SimulateUserClose()
	select {
	case <-destroyedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for w1 destroy")
	}

	// 3. Reopen from tray creates w2 with exact saved size & position.
	ctrl.ShowWindow()
	w2 := ctrl.CurrentWindow().(*statefulWindow)
	if w2.ID() == w1.ID() {
		t.Fatal("expected new window after hibernation")
	}
	if !w2.placement.HasPosition || w2.placement.AbsX != 260 || w2.placement.AbsY != 140 ||
		w2.placement.Width != 1420 || w2.placement.Height != 860 || w2.placement.Maximised {
		t.Fatalf("w2 placement = %+v, want restored (260,140,1420x860,maximised=false)", w2.placement)
	}

	// 4. User maximizes w2, closes to tray -> grace delay destroys w2.
	w2.maximised = true
	w2.bounds = windowRect{X: 0, Y: 0, Width: 1920, Height: 1040}
	w2.SimulateUserClose()
	select {
	case <-destroyedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for w2 destroy")
	}

	// 5. Reopen creates w3 maximized while preserving normal bounds (260,140,1420x860).
	ctrl.ShowWindow()
	w3 := ctrl.CurrentWindow().(*statefulWindow)
	if !w3.placement.Maximised || !w3.placement.HasPosition ||
		w3.placement.AbsX != 260 || w3.placement.AbsY != 140 ||
		w3.placement.Width != 1420 || w3.placement.Height != 860 {
		t.Fatalf("w3 placement = %+v, want maximised=true with normal bounds (260,140,1420x860)", w3.placement)
	}
}

func TestWindowStateStoreConcurrentRace(t *testing.T) {
	dir := t.TempDir()
	store := newWindowStateStore(dir)
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				store.RecordSnapshot(
					windowRect{X: 100 + id*10 + i, Y: 80 + i, Width: 1100 + i, Height: 700 + i},
					i%5 == 0,
					false,
					false,
				)
				store.ScheduleFlush(5 * time.Millisecond)
				_ = store.Snapshot()
			}
		}(g)
	}
	wg.Wait()
	store.Stop()
}
