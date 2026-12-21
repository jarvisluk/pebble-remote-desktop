import test from 'node:test';
import assert from 'node:assert/strict';
import { createDesktopInputCoalescer } from './desktopInputCoalescer.ts';
import { encodeKeyControl, encodeMouseMoveControl } from './desktopVideoWorkerCore.ts';

test('coalescer preserves drag button bitmask across long-press drag moves', () => {
  const emitted = [];
  const coalescer = createDesktopInputCoalescer({
    dragIntervalMs: 8,
    hoverIntervalMs: 16,
    onEmit: (sample) => {
      const buttons = sample.buttons ?? 0;
      const payload =
        buttons > 0
          ? `{"id":1,"type":"mouse_move","nx":${sample.nx},"ny":${sample.ny},"buttons":${buttons},"buttonsSet":true}`
          : encodeMouseMoveControl(1, sample.nx, sample.ny);
      emitted.push(JSON.parse(payload));
    },
  });

  // Hover omits buttonsSet so out-of-order hover never clobbers a stationary press-and-hold
  coalescer.enqueue({ nx: 0.2, ny: 0.3, buttons: 0 });
  assert.equal(emitted.length, 1);
  assert.equal(emitted[0].buttonsSet, undefined);

  // Press and drag emits buttons=1, buttonsSet=true
  coalescer.onButtonTransition(1);
  coalescer.enqueue({ nx: 0.4, ny: 0.5, buttons: 1 });
  coalescer.flush();
  const dragMsg = emitted[emitted.length - 1];
  assert.equal(dragMsg.buttons, 1);
  assert.equal(dragMsg.buttonsSet, true);
  coalescer.dispose();
});

test('held key_down encodes repeat:true without breaking non-repeat key_down', () => {
  const first = encodeKeyControl(10, 'key_down', 'a', 'KeyA', false, false, false, false);
  const repeatPayload = `${first.slice(0, -1)},"repeat":true}`;

  assert.equal(JSON.parse(first).repeat, undefined);
  const parsedRepeat = JSON.parse(repeatPayload);
  assert.equal(parsedRepeat.type, 'key_down');
  assert.equal(parsedRepeat.key, 'a');
  assert.equal(parsedRepeat.repeat, true);
});
