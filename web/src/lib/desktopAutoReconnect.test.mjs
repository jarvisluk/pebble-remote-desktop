import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS,
  createOfflineReconnectController,
} from './offlineReconnect.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

function createFakeTimers() {
  let nowMs = 1_000;
  let nextId = 1;
  const intervals = new Map();
  const timeouts = new Map();

  return {
    now: () => nowMs,
    advanceBy(ms) {
      nowMs += ms;
    },
    setIntervalFn(cb, ms) {
      const id = nextId++;
      intervals.set(id, { cb, ms });
      return id;
    },
    clearIntervalFn(handle) {
      intervals.delete(handle);
    },
    setTimeoutFn(cb, ms) {
      const id = nextId++;
      timeouts.set(id, { cb, ms });
      return id;
    },
    clearTimeoutFn(handle) {
      timeouts.delete(handle);
    },
    activeIntervalCount() {
      return intervals.size;
    },
    activeTimeoutCount() {
      return timeouts.size;
    },
    tickIntervals() {
      for (const entry of Array.from(intervals.values())) {
        entry.cb();
      }
    },
    fireTimeouts() {
      for (const [id, entry] of Array.from(timeouts.entries())) {
        timeouts.delete(id);
        entry.cb();
      }
    },
  };
}

test('schedules offline probe at 3.5s interval and tracks failures then recovery duration', async () => {
  const timers = createFakeTimers();
  const snapshots = [];
  const recoveredCalls = [];
  let probeCall = 0;

  const controller = createOfflineReconnectController({
    now: timers.now,
    setIntervalFn: timers.setIntervalFn,
    clearIntervalFn: timers.clearIntervalFn,
    setTimeoutFn: timers.setTimeoutFn,
    clearTimeoutFn: timers.clearTimeoutFn,
    probe: async () => {
      probeCall += 1;
      if (probeCall === 1) return { ok: false, reason: 'http_503' };
      if (probeCall === 2) throw new Error('network_down');
      return { ok: true };
    },
    onDiagnostics: (snap) => snapshots.push(snap),
    onRecovered: (snap) => recoveredCalls.push(snap),
  });

  assert.equal(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS, 3500);
  controller.start();
  assert.equal(timers.activeIntervalCount(), 1);
  assert.equal(probeCall, 0);

  // First failure (http_503) at +3500ms
  timers.advanceBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS);
  assert.equal(await controller.probeNow(), false);
  assert.deepEqual(controller.getDiagnostics(), {
    attempts: 1,
    consecutiveFailures: 1,
    lastFailureReason: 'http_503',
    recoveries: 0,
    lastRecoveryDurationMs: null,
  });

  // Second failure (thrown error) at +7000ms
  timers.advanceBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS);
  assert.equal(await controller.probeNow(), false);
  assert.deepEqual(controller.getDiagnostics(), {
    attempts: 2,
    consecutiveFailures: 2,
    lastFailureReason: 'network_down',
    recoveries: 0,
    lastRecoveryDurationMs: null,
  });

  // Recovery at +10500ms
  timers.advanceBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS);
  assert.equal(await controller.probeNow(), true);
  assert.equal(timers.activeIntervalCount(), 0);
  assert.equal(timers.activeTimeoutCount(), 0);
  assert.equal(recoveredCalls.length, 1);
  assert.deepEqual(controller.getDiagnostics(), {
    attempts: 3,
    consecutiveFailures: 0,
    lastFailureReason: null,
    recoveries: 1,
    lastRecoveryDurationMs: 10_500,
  });
  assert.ok(snapshots.length >= 6);
});

test('pauses probing when hidden or paused and resumes without losing offline start time', async () => {
  const timers = createFakeTimers();
  let hidden = true;
  let probes = 0;

  const controller = createOfflineReconnectController({
    now: timers.now,
    setIntervalFn: timers.setIntervalFn,
    clearIntervalFn: timers.clearIntervalFn,
    setTimeoutFn: timers.setTimeoutFn,
    clearTimeoutFn: timers.clearTimeoutFn,
    isHidden: () => hidden,
    probe: async () => {
      probes += 1;
      return { ok: true };
    },
    onRecovered: () => {},
  });

  controller.start();
  assert.equal(timers.activeIntervalCount(), 1);

  // While document is hidden, probeNow is skipped and attempts stay 0.
  timers.advanceBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS);
  assert.equal(await controller.probeNow(), false);
  assert.equal(probes, 0);
  assert.equal(controller.getDiagnostics().attempts, 0);

  // Explicit pause clears the interval timer.
  controller.setPaused(true);
  assert.equal(timers.activeIntervalCount(), 0);

  // Resuming restores the interval timer and preserves offline duration.
  hidden = false;
  controller.setPaused(false);
  assert.equal(timers.activeIntervalCount(), 1);
  timers.advanceBy(DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS);
  assert.equal(await controller.probeNow(), true);
  assert.equal(probes, 1);
  assert.equal(controller.getDiagnostics().lastRecoveryDurationMs, 7_000);
});

test('stop cancels interval timer and aborts in-flight probe cleanly (host switch / unmount)', async () => {
  const timers = createFakeTimers();
  let aborted = false;
  let rejectProbe;

  const controller = createOfflineReconnectController({
    now: timers.now,
    setIntervalFn: timers.setIntervalFn,
    clearIntervalFn: timers.clearIntervalFn,
    setTimeoutFn: timers.setTimeoutFn,
    clearTimeoutFn: timers.clearTimeoutFn,
    probe: (signal) =>
      new Promise((_, reject) => {
        rejectProbe = reject;
        signal.addEventListener('abort', () => {
          aborted = true;
          reject(new Error('aborted'));
        });
      }),
    onRecovered: () => {
      throw new Error('should not recover after stop');
    },
  });

  controller.start();
  assert.equal(timers.activeIntervalCount(), 1);
  const pending = controller.probeNow();
  assert.equal(timers.activeTimeoutCount(), 1);

  controller.stop();
  assert.equal(aborted, true);
  assert.equal(timers.activeIntervalCount(), 0);
  assert.equal(timers.activeTimeoutCount(), 0);
  assert.equal(await pending, false);
  // Failure from aborted teardown must not pollute consecutiveFailures.
  assert.equal(controller.getDiagnostics().consecutiveFailures, 0);
  assert.equal(controller.getDiagnostics().lastFailureReason, null);
  assert.equal(typeof rejectProbe, 'function');
});

test('records timeout reason when probe exceeds probeTimeoutMs', async () => {
  const timers = createFakeTimers();

  const controller = createOfflineReconnectController({
    probeTimeoutMs: 2500,
    now: timers.now,
    setIntervalFn: timers.setIntervalFn,
    clearIntervalFn: timers.clearIntervalFn,
    setTimeoutFn: timers.setTimeoutFn,
    clearTimeoutFn: timers.clearTimeoutFn,
    probe: (signal) =>
      new Promise((_, reject) => {
        signal.addEventListener('abort', () => reject(new Error('aborted')));
      }),
    onRecovered: () => {},
  });

  controller.start();
  const pending = controller.probeNow();
  timers.fireTimeouts();
  assert.equal(await pending, false);
  assert.equal(controller.getDiagnostics().consecutiveFailures, 1);
  assert.equal(controller.getDiagnostics().lastFailureReason, 'timeout');
  controller.stop();
});

test('DesktopView wires createOfflineReconnectController with cleanup and diagnostics ref', () => {
  const src = fs.readFileSync(
    path.join(__dirname, '..', 'components', 'DesktopView.tsx'),
    'utf8',
  );
  assert.match(src, /createOfflineReconnectController/);
  assert.match(src, /offlineReconnectDiagRef/);
  assert.match(src, /controller\.stop\(\)/);
});
