import test from 'node:test';
import assert from 'node:assert/strict';
import {
  DEFAULT_DRAG_INTERVAL_MS,
  DEFAULT_HOVER_INTERVAL_MS,
  DEFAULT_PINCH_END_DELAY_MS,
  classifyAndNormalizeWheel,
  classifyDesktopWheelEvent,
  computePinchScaleFromWheelDelta,
  createDesktopInputCoalescer,
  createDesktopPinchController,
} from './desktopInputCoalescer.ts';

function createFakeTimers() {
  let nextId = 1;
  const scheduled = new Map();
  return {
    schedule(fn, delayMs) {
      const id = nextId++;
      scheduled.set(id, { id, fn, delayMs });
      return id;
    },
    cancel(id) {
      scheduled.delete(id);
    },
    get size() {
      return scheduled.size;
    },
    peekNext() {
      return scheduled.values().next().value ?? null;
    },
    fireAll() {
      const entries = [...scheduled.values()];
      scheduled.clear();
      for (const entry of entries) {
        entry.fn();
      }
    },
  };
}

test('createDesktopInputCoalescer emits immediately on leading edge and coalesces rapid hover moves', () => {
  let now = 100;
  const emitted = [];
  const timers = createFakeTimers();
  const c = createDesktopInputCoalescer({
    onEmit: (s) => emitted.push(s),
    now: () => now,
    schedule: timers.schedule,
    cancel: timers.cancel,
  });

  // First move emits synchronously (leading edge).
  assert.equal(c.enqueue({ nx: 0.1, ny: 0.2, buttons: 0 }), true);
  assert.equal(emitted.length, 1);
  assert.equal(c.hasPending(), false);
  assert.equal(timers.size, 0);

  // Subsequent rapid moves within hover interval (16ms) coalesce to latest coordinate.
  now = 104;
  assert.equal(c.enqueue({ nx: 0.3, ny: 0.4, buttons: 0 }), false);
  assert.equal(c.hasPending(), true);
  assert.equal(timers.size, 1);
  assert.equal(timers.peekNext().delayMs, DEFAULT_HOVER_INTERVAL_MS - 4);

  now = 108;
  assert.equal(c.enqueue({ nx: 0.5, ny: 0.6, buttons: 0 }), false);
  assert.equal(emitted.length, 1);
  assert.equal(timers.size, 1);

  // Trailing timer fires with the latest coalesced coordinate.
  now = 116;
  timers.fireAll();
  assert.equal(emitted.length, 2);
  assert.equal(emitted[1].nx, 0.5);
  assert.equal(emitted[1].ny, 0.6);
  assert.equal(emitted[1].buttons, 0);
  assert.equal(emitted[1].relative, undefined);
  assert.equal(c.hasPending(), false);
});

test('createDesktopInputCoalescer uses faster drag cadence and sums relative deltas', () => {
  let now = 0;
  const emitted = [];
  const timers = createFakeTimers();
  const c = createDesktopInputCoalescer({
    onEmit: (s) => emitted.push(s),
    now: () => now,
    schedule: timers.schedule,
    cancel: timers.cancel,
  });

  // Leading drag relative move.
  assert.equal(c.enqueue({ relative: true, dx: 5, dy: -2, buttons: 1 }), true);
  assert.equal(emitted.length, 1);

  // Coalesced relative moves sum dx/dy and schedule with drag interval (8ms).
  now = 2;
  assert.equal(c.enqueue({ relative: true, dx: 3, dy: 4, buttons: 1 }), false);
  assert.equal(timers.peekNext().delayMs, DEFAULT_DRAG_INTERVAL_MS - 2);

  now = 5;
  assert.equal(c.enqueue({ relative: true, dx: -1, dy: 6, buttons: 1 }), false);

  now = 8;
  timers.fireAll();
  assert.equal(emitted.length, 2);
  assert.deepEqual(emitted[1], {
    relative: true,
    dx: 2,
    dy: 10,
    buttons: 1,
    isStylus: undefined,
  });
});

test('createDesktopInputCoalescer bypasses coalescing on stylus and button transitions', () => {
  let now = 50;
  const emitted = [];
  const timers = createFakeTimers();
  const c = createDesktopInputCoalescer({
    onEmit: (s) => emitted.push(s),
    now: () => now,
    schedule: timers.schedule,
    cancel: timers.cancel,
  });

  assert.equal(c.enqueue({ nx: 0.1, ny: 0.1, buttons: 0 }), true);
  now = 52;
  assert.equal(c.enqueue({ nx: 0.2, ny: 0.2, buttons: 0 }), false);
  assert.equal(c.hasPending(), true);

  // Stylus bypass flushes immediately and cancels pending timer.
  now = 53;
  assert.equal(c.enqueue({ nx: 0.25, ny: 0.25, buttons: 0, isStylus: true }), true);
  assert.equal(emitted.length, 2);
  assert.equal(c.hasPending(), false);
  assert.equal(timers.size, 0);

  // Button transition flushes immediately.
  now = 54;
  assert.equal(c.enqueue({ nx: 0.3, ny: 0.3, buttons: 1 }), true);
  assert.equal(emitted.length, 3);

  // Queue another drag move, then onButtonTransition flushes it and updates mask.
  now = 55;
  assert.equal(c.enqueue({ nx: 0.4, ny: 0.4, buttons: 1 }), false);
  assert.equal(c.onButtonTransition(0), true);
  assert.equal(emitted.length, 4);
  assert.deepEqual(emitted[3], { nx: 0.4, ny: 0.4, buttons: 1 });
  assert.equal(c.onButtonTransition(0), false);
});

test('createDesktopInputCoalescer flush, reset, and dispose clear pending state and timers', () => {
  let now = 0;
  const emitted = [];
  const timers = createFakeTimers();
  const c = createDesktopInputCoalescer({
    dragIntervalMs: 0, // clamped to >= 1ms
    hoverIntervalMs: 0,
    onEmit: (s) => emitted.push(s),
    now: () => now,
    schedule: timers.schedule,
    cancel: timers.cancel,
  });

  // Empty flush is a no-op.
  assert.equal(c.flush(), false);

  assert.equal(c.enqueue({ nx: 0.1, ny: 0.1, buttons: 0 }), true);
  assert.equal(c.enqueue({ nx: 0.2, ny: 0.2, buttons: 0 }), false);
  assert.equal(timers.size, 1);

  // Explicit flush emits pending and cancels timer.
  assert.equal(c.flush(), true);
  assert.equal(emitted.length, 2);
  assert.equal(timers.size, 0);

  // Reset drops pending sample and cancels timer without emitting.
  assert.equal(c.enqueue({ nx: 0.3, ny: 0.3, buttons: 0 }), false);
  assert.equal(c.hasPending(), true);
  c.reset();
  assert.equal(c.hasPending(), false);
  assert.equal(timers.size, 0);
  assert.equal(emitted.length, 2);

  // After reset, next enqueue is treated as a fresh leading edge.
  assert.equal(c.enqueue({ nx: 0.4, ny: 0.4, buttons: 0 }), true);
  assert.equal(c.enqueue({ nx: 0.5, ny: 0.5, buttons: 0 }), false);
  c.dispose();
  assert.equal(c.hasPending(), false);
  assert.equal(timers.size, 0);
  assert.equal(emitted.length, 3);
});

test('classifyDesktopWheelEvent and computePinchScaleFromWheelDelta handle routing and bounds', () => {
  assert.equal(classifyDesktopWheelEvent({ ctrlKey: true }), 'remote_pinch');
  assert.equal(classifyDesktopWheelEvent({ ctrlKey: true, isTouchDevice: true }), 'viewport_zoom');
  assert.equal(
    classifyDesktopWheelEvent({ ctrlKey: true, gestureMode: 'local_zoom' }),
    'viewport_zoom'
  );
  assert.equal(
    classifyDesktopWheelEvent({ ctrlKey: true, physicalCtrlHeld: true }),
    'remote_scroll'
  );
  assert.equal(classifyDesktopWheelEvent({ ctrlKey: true, altKey: true }), 'remote_scroll');
  assert.equal(classifyDesktopWheelEvent({ ctrlKey: true, deltaMode: 1 }), 'remote_scroll');
  assert.equal(classifyDesktopWheelEvent({ ctrlKey: false }), 'remote_scroll');

  assert.equal(computePinchScaleFromWheelDelta(0), 1);
  assert.equal(computePinchScaleFromWheelDelta(Number.NaN), 1);
  assert.ok(computePinchScaleFromWheelDelta(-20) > 1);
  assert.ok(computePinchScaleFromWheelDelta(20) < 1);
  assert.equal(
    computePinchScaleFromWheelDelta(-10000),
    computePinchScaleFromWheelDelta(-120)
  );
  assert.equal(
    computePinchScaleFromWheelDelta(10000),
    computePinchScaleFromWheelDelta(120)
  );
});

test('createDesktopPinchController manages wheel pinch, safari gesture, end, and reset', () => {
  const emitted = [];
  const timers = createFakeTimers();
  const pinch = createDesktopPinchController({
    onEmit: (s) => emitted.push(s),
    schedule: timers.schedule,
    cancel: timers.cancel,
  });

  // Zero delta is ignored.
  assert.equal(pinch.handleWheelPinch(0), false);
  assert.equal(pinch.isActive(), false);

  // First wheel pinch emits began and arms end timer.
  assert.equal(pinch.handleWheelPinch(-10, { nx: 1.5, ny: -0.2 }), true);
  assert.equal(pinch.isActive(), true);
  assert.equal(emitted[0].phase, 'began');
  assert.equal(emitted[0].nx, 1);
  assert.equal(emitted[0].ny, 0);
  assert.equal(timers.peekNext().delayMs, DEFAULT_PINCH_END_DELAY_MS);

  // Second wheel pinch emits changed and re-arms timer.
  assert.equal(pinch.handleWheelPinch(10), true);
  assert.equal(emitted[1].phase, 'changed');
  assert.equal(timers.size, 1);

  // Idle timeout ends gesture.
  timers.fireAll();
  assert.equal(pinch.isActive(), false);
  assert.deepEqual(emitted[2], { scale: 1, phase: 'ended', nx: 1, ny: 0 });
  assert.equal(pinch.end(), false);

  // Safari cumulative gesture converts to incremental scale factors.
  assert.equal(pinch.handleSafariGesture('began', 1.0, { nx: 0.5, ny: 0.5 }), true);
  assert.equal(pinch.handleSafariGesture('changed', 1.5), true);
  assert.equal(emitted[4].phase, 'changed');
  assert.ok(Math.abs(emitted[4].scale - 1.5) < 1e-9);
  assert.equal(pinch.end('cancelled'), true);
  assert.equal(emitted[5].phase, 'cancelled');

  // Reset clears state and timer without emitting.
  assert.equal(pinch.handleWheelPinch(-10), true);
  const countBeforeReset = emitted.length;
  pinch.reset();
  assert.equal(pinch.isActive(), false);
  assert.equal(timers.size, 0);
  assert.equal(emitted.length, countBeforeReset);
});

test('classifyAndNormalizeWheel handles pixel, line, page, and discrete mouse ticks', () => {
  assert.equal(classifyAndNormalizeWheel({ deltaX: 0, deltaY: 0 }), null);

  // Fine-grained trackpad scroll preserved as pixel.
  assert.deepEqual(classifyAndNormalizeWheel({ deltaX: 0, deltaY: 12, deltaMode: 0 }), {
    dx: 0,
    dy: 12,
    scrollUnit: 'pixel',
    immediate: false,
    shift: false,
    ctrl: false,
    alt: false,
    meta: false,
  });

  // Discrete notch (100px) converted to 3-line immediate tick.
  assert.deepEqual(
    classifyAndNormalizeWheel({ deltaX: 0, deltaY: 100, deltaMode: 0, wheelDeltaY: -120 }),
    {
      dx: 0,
      dy: 3,
      scrollUnit: 'line',
      immediate: true,
      shift: false,
      ctrl: false,
      alt: false,
      meta: false,
    }
  );

  // Pure horizontal discrete scroll strips shiftKey.
  assert.equal(
    classifyAndNormalizeWheel({ deltaX: 120, deltaY: 0, deltaMode: 0, shiftKey: true })?.shift,
    false
  );

  // Page mode converts to 24 lines per page.
  assert.equal(
    classifyAndNormalizeWheel({ deltaX: 0, deltaY: 1, deltaMode: 2 })?.dy,
    24
  );
});
