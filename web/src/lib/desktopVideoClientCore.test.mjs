import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  DesktopWorkerPacketScratch,
  encodeQoSFeedback,
  encodeShortcutControl,
  getCachedWebCodec,
  parseVideoErrorFast,
  probeBestWebCodec,
  supportsOffscreenVideoWorker,
} from './desktopVideoClientCore.ts';
import { encodeMouseWheelControl } from './desktopV2.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const desktopViewPath = path.join(__dirname, '..', 'components', 'DesktopView.tsx');

test('encodeQoSFeedback rounds metrics and clamps invalid/negative values to zero', () => {
  assert.equal(
    encodeQoSFeedback(12.34, 4.56, 59.94, 2.9, 1.7),
    '{"type":"qos_feedback","rttMs":12.3,"decodeMs":4.6,"decodedFps":59.9,"droppedFrames":2,"queueDepth":1}'
  );
  assert.equal(
    encodeQoSFeedback(-10, Number.NaN, Number.POSITIVE_INFINITY, -3, -1),
    '{"type":"qos_feedback","rttMs":0,"decodeMs":0,"decodedFps":0,"droppedFrames":0,"queueDepth":0}'
  );
});

test('parseVideoErrorFast extracts plain errors and returns null for non-error or escaped payloads', () => {
  assert.equal(parseVideoErrorFast('{"type":"error","error":"screen_locked"}'), 'screen_locked');
  assert.equal(parseVideoErrorFast('{"type":"error","error": \t "display_asleep"}'), 'display_asleep');
  assert.equal(parseVideoErrorFast('{"type":"pong","seq":1}'), null);
  assert.equal(parseVideoErrorFast('{"type":"error","error":""}'), null);
  assert.equal(parseVideoErrorFast('{"type":"error","error":"bad\\nline"}'), null);
  assert.equal(parseVideoErrorFast('{"type":"error","error":"unterminated'), null);
});

test('encodeShortcutControl encodes modifiers and escapes special keys', () => {
  assert.equal(
    encodeShortcutControl(7, 'c', true, false, false, false),
    '{"id":7,"type":"shortcut","key":"c","meta":true}'
  );
  assert.equal(
    encodeShortcutControl(8, 'a"b', false, true, true, true),
    '{"id":8,"type":"shortcut","key":"a\\"b","ctrl":true,"alt":true,"shift":true}'
  );
  assert.deepEqual(JSON.parse(encodeShortcutControl(9, 'Tab', false, true, false, true)), {
    id: 9,
    type: 'shortcut',
    key: 'Tab',
    ctrl: true,
    shift: true,
  });
});

test('probeBestWebCodec and supportsOffscreenVideoWorker fall back cleanly in headless Node', async () => {
  assert.equal(supportsOffscreenVideoWorker(), false);
  const codec = await probeBestWebCodec(true);
  assert.equal(codec, 'jpeg');
  assert.equal(getCachedWebCodec(true), 'jpeg');
});

test('DesktopWorkerPacketScratch transfers buffers and clears references even on throw', () => {
  const scratch = new DesktopWorkerPacketScratch();
  const seen = [];
  const target = {
    post(msg, transfer) {
      seen.push({ type: msg.type, id: msg.sessionId ?? msg.reqId, len: transfer?.length });
    },
  };

  scratch.postV2Packet(target, 1, new ArrayBuffer(8));
  scratch.postV1Packet(target, 2, new ArrayBuffer(12));
  scratch.postDrawJpeg(target, 3, new ArrayBuffer(16));
  assert.deepEqual(seen, [
    { type: 'v2_packet', id: 1, len: 1 },
    { type: 'v1_packet', id: 2, len: 1 },
    { type: 'draw_jpeg', id: 3, len: 1 },
  ]);

  let capturedMsg = null;
  let capturedTransfer = null;
  const throwingTarget = {
    post(msg, transfer) {
      capturedMsg = msg;
      capturedTransfer = transfer;
      throw new Error('post failed');
    },
  };
  assert.throws(
    () => scratch.postV2Packet(throwingTarget, 9, new ArrayBuffer(4)),
    /post failed/
  );
  assert.equal(capturedMsg.buf, null);
  assert.equal(capturedTransfer[0], null);
});

test('sub-pixel trackpad scroll rounding preserves micro-deltas and resets stale active flag', () => {
  const flushSim = (state) => {
    if (!state.active) return null;
    const dxRaw = Math.round(state.deltaX * 100) / 100;
    const dyRaw = Math.round(state.deltaY * 100) / 100;
    const dx = dxRaw === 0 ? 0 : dxRaw;
    const dy = dyRaw === 0 ? 0 : dyRaw;
    if (Math.abs(dx) < 1e-4 && Math.abs(dy) < 1e-4) {
      state.active = false;
      state.deltaX = 0;
      state.deltaY = 0;
      return null;
    }
    state.deltaX -= dx;
    state.deltaY -= dy;
    state.active = Math.abs(state.deltaX) > 1e-4 || Math.abs(state.deltaY) > 1e-4;
    return JSON.parse(encodeMouseWheelControl(1, 0.5, 0.5, dx, dy, 'pixel'));
  };

  // Slow two-finger trackpad scroll delta (< 1px) must NOT be truncated to 0.
  const slow = { active: true, deltaX: -0.35, deltaY: 0.42 };
  const emitted = flushSim(slow);
  assert.ok(emitted);
  assert.equal(emitted.dx, -0.35);
  assert.equal(emitted.dy, 0.42);
  assert.equal(slow.active, false);

  // Residual sub-0.01 delta below threshold clears active flag without emitting.
  const tiny = { active: true, deltaX: 0.00001, deltaY: -0.00002 };
  assert.equal(flushSim(tiny), null);
  assert.equal(tiny.active, false);
  assert.equal(tiny.deltaX, 0);
  assert.equal(tiny.deltaY, 0);

  // Verify DesktopView.tsx no longer uses Math.trunc in flushPendingWheel.
  const src = fs.readFileSync(desktopViewPath, 'utf8');
  const idx = src.indexOf('const flushPendingWheel = useCallback');
  assert.ok(idx > -1);
  const block = src.slice(idx, idx + 800);
  assert.doesNotMatch(block, /Math\.trunc\(/);
  assert.match(block, /Math\.round\(w\.deltaX \* 100\) \/ 100/);
  assert.match(block, /w\.active = false;/);
});
