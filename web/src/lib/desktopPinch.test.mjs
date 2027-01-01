import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  classifyAndNormalizeWheel,
  classifyDesktopWheelEvent,
  createDesktopPinchController,
} from './desktopInputCoalescer.ts';
import {
  encodeMouseWheelControl,
  encodePinchGestureControl,
} from './desktopVideoWorkerCore.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

test('desktop trackpad pinch defaults to remote_pinch while physical Ctrl+wheel stays remote_scroll', () => {
  assert.equal(
    classifyDesktopWheelEvent({ ctrlKey: true, physicalCtrlHeld: false, deltaMode: 0 }),
    'remote_pinch'
  );
  assert.equal(
    classifyDesktopWheelEvent({ ctrlKey: true, physicalCtrlHeld: true, deltaMode: 0 }),
    'remote_scroll'
  );
  assert.equal(
    classifyDesktopWheelEvent({ ctrlKey: false, physicalCtrlHeld: false, deltaMode: 0 }),
    'remote_scroll'
  );
  assert.equal(
    classifyDesktopWheelEvent({ ctrlKey: true, physicalCtrlHeld: false, deltaMode: 0, isTouchDevice: true }),
    'viewport_zoom'
  );
  assert.equal(
    classifyDesktopWheelEvent({ ctrlKey: true, physicalCtrlHeld: false, deltaMode: 0, gestureMode: 'local_zoom' }),
    'viewport_zoom'
  );
});

test('desktop pinch controller emits began/changed/ended phases and encodes V2 control JSON', () => {
  let scheduledFn = null;
  const emitted = [];
  const controller = createDesktopPinchController({
    endDelayMs: 140,
    schedule: (fn) => {
      scheduledFn = fn;
      return 1;
    },
    cancel: () => {
      scheduledFn = null;
    },
    onEmit: (sample) => emitted.push(sample),
  });

  assert.equal(controller.handleWheelPinch(-12, { nx: 0.4, ny: 0.6 }), true);
  assert.equal(controller.handleWheelPinch(-8, { nx: 0.41, ny: 0.61 }), true);
  assert.ok(typeof scheduledFn === 'function');
  scheduledFn();

  assert.equal(emitted.length, 3);
  assert.equal(emitted[0].phase, 'began');
  assert.ok(emitted[0].scale > 1);
  assert.equal(emitted[1].phase, 'changed');
  assert.equal(emitted[2].phase, 'ended');
  assert.equal(emitted[2].scale, 1);

  const wire = encodePinchGestureControl(77, emitted[0].nx, emitted[0].ny, emitted[0].scale, emitted[0].phase);
  assert.deepEqual(JSON.parse(wire), {
    id: 77,
    type: 'gesture',
    gesture: 'pinch',
    nx: 0.4,
    ny: 0.6,
    scale: emitted[0].scale,
    phase: 'began',
  });

  controller.dispose();
});

test('DesktopView uses non-passive wheel and Safari gesture listeners without passive JSX onWheel', () => {
  const desktopViewPath = path.join(__dirname, '..', 'components', 'DesktopView.tsx');
  const src = fs.readFileSync(desktopViewPath, 'utf8');
  assert.equal(src.includes('onWheel={'), false, 'DesktopView must not bind passive React onWheel');
  assert.equal(
    src.includes("canvas.addEventListener('wheel', onWheel, { passive: false })"),
    true,
    'DesktopView must attach non-passive native wheel listener'
  );
  assert.equal(
    src.includes("canvas.addEventListener('gesturestart', onGestureStart, { passive: false })"),
    true,
    'DesktopView must attach Safari gesturestart listener'
  );
  assert.equal(
    src.includes('encodePinchGestureControl('),
    true,
    'DesktopView must encode remote pinch gestures via pebble-kit Web SDK'
  );
  assert.equal(
    src.includes('classifyAndNormalizeWheel('),
    true,
    'DesktopView must classify discrete line vs continuous pixel wheel events'
  );
});

test('discrete line vs continuous pixel wheel classification and encoder parity', () => {
  const lineV = classifyAndNormalizeWheel({ deltaX: 0, deltaY: 3, deltaMode: 1 });
  assert.deepEqual(lineV, {
    dx: 0,
    dy: 3,
    scrollUnit: 'line',
    immediate: true,
    shift: false,
    ctrl: false,
    alt: false,
    meta: false,
  });

  const lineHShift = classifyAndNormalizeWheel({ deltaX: 120, deltaY: 0, deltaMode: 0, shiftKey: true });
  assert.deepEqual(lineHShift, {
    dx: 3,
    dy: 0,
    scrollUnit: 'line',
    immediate: true,
    shift: false,
    ctrl: false,
    alt: false,
    meta: false,
  });

  const wireLine = JSON.parse(encodeMouseWheelControl(88, 0.5, 0.5, 3, 0, 'line'));
  assert.deepEqual(wireLine, {
    id: 88,
    type: 'mouse_wheel',
    nx: 0.5,
    ny: 0.5,
    dx: 3,
    dy: 0,
    scrollUnit: 'line',
  });
});
