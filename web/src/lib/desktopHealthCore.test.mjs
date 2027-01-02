import test from 'node:test';
import assert from 'node:assert/strict';
import {
  appendHealthSample,
  computePebbleHealthFrame,
  evaluateDesktopHealth,
  summarizeHealthSamples,
} from './desktopHealthCore.ts';

test('evaluateDesktopHealth classifies connection states and metric thresholds', () => {
  // Non-live states map to reconnecting; autoPop only when actively reconnecting.
  assert.deepEqual(evaluateDesktopHealth({ connectionState: 'reconnecting', fps: 60 }), {
    tier: 'reconnecting',
    bars: 0,
    mood: 'read',
    outline: true,
    waitDot: false,
    autoPop: true,
  });
  assert.equal(
    evaluateDesktopHealth({ connectionState: 'disconnected', fps: 0 }).autoPop,
    false
  );
  assert.equal(
    evaluateDesktopHealth({ connectionState: 'connecting', fps: 0 }).tier,
    'reconnecting'
  );

  // Healthy baseline.
  assert.deepEqual(
    evaluateDesktopHealth({ connectionState: 'live', fps: 60, rttMs: 25, deltaDrops: 0 }),
    {
      tier: 'healthy',
      bars: 3,
      mood: '',
      outline: false,
      waitDot: false,
      autoPop: false,
    }
  );

  // Jitter boundaries.
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', fps: 45 }).tier, 'healthy');
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', fps: 44 }).tier, 'jitter');
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', rttMs: 79 }).tier, 'healthy');
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', rttMs: 80 }).tier, 'jitter');
  assert.equal(evaluateDesktopHealth({ connectionState: 'http', deltaDrops: 1 }).tier, 'jitter');
  assert.equal(
    evaluateDesktopHealth({ connectionState: 'live', fps: 10, isIdleFrame: true }).tier,
    'healthy'
  );

  // Lag boundaries.
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', fps: 22 }).tier, 'jitter');
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', fps: 21 }).tier, 'lag');
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', rttMs: 179 }).tier, 'jitter');
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', rttMs: 180 }).tier, 'lag');
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', deltaDrops: 3 }).tier, 'lag');
  assert.equal(evaluateDesktopHealth({ connectionState: 'live', stallGapMs: 299 }).tier, 'healthy');
  assert.deepEqual(evaluateDesktopHealth({ connectionState: 'live', stallGapMs: 300 }), {
    tier: 'lag',
    bars: 1,
    mood: 'wait',
    outline: false,
    waitDot: true,
    autoPop: true,
  });
});

test('appendHealthSample appends immutably and caps length at maxLen (>= 1)', () => {
  const initial = [];
  const s1 = { ts: 1, fps: 60, rttMs: 10, droppedFrames: 0, bitrateKbps: 1000 };
  const s2 = { ts: 2, fps: 58, rttMs: 20, droppedFrames: 1, bitrateKbps: 900 };
  const s3 = { ts: 3, fps: 55, rttMs: 30, droppedFrames: 2, bitrateKbps: 800 };

  const a1 = appendHealthSample(initial, s1, 2);
  assert.equal(initial.length, 0);
  assert.deepEqual(a1, [s1]);

  const a2 = appendHealthSample(a1, s2, 2);
  assert.deepEqual(a2, [s1, s2]);

  const a3 = appendHealthSample(a2, s3, 2);
  assert.deepEqual(a3, [s2, s3]);
  assert.equal(a2.length, 2);

  // maxLen <= 0 clamps to 1.
  const clamped = appendHealthSample([s1, s2], s3, 0);
  assert.deepEqual(clamped, [s3]);
});

test('summarizeHealthSamples computes average FPS, peak RTT, and total drops', () => {
  assert.deepEqual(summarizeHealthSamples([]), {
    avgFps: 0,
    peakRttMs: 0,
    totalDrops: 0,
  });

  const summary = summarizeHealthSamples([
    { ts: 1, fps: 0, rttMs: 12.4, droppedFrames: 0, bitrateKbps: 0 },
    { ts: 2, fps: 60, rttMs: 42.6, droppedFrames: 2, bitrateKbps: 0 },
    { ts: 3, fps: 30, rttMs: 18.2, droppedFrames: -5, bitrateKbps: 0 },
    { ts: 4, fps: 45, rttMs: 10.0, droppedFrames: 1, bitrateKbps: 0 },
  ]);
  assert.deepEqual(summary, {
    avgFps: 45,
    peakRttMs: 43,
    totalDrops: 3,
  });
});

test('computePebbleHealthFrame produces valid SVG path and eyes for all moods', () => {
  for (const mood of ['', 'think', 'read', 'wait']) {
    const frame = computePebbleHealthFrame(1.2, mood, { k: 0.5, gx: 4, gy: -2, eye: 1 });
    assert.ok(frame.pathD.startsWith('M'));
    assert.ok(frame.pathD.endsWith('Z'));
    assert.equal(Number.isFinite(frame.bodyRotDeg), true);
    assert.equal(frame.eyes.length, 2);
    for (const eye of frame.eyes) {
      assert.ok(eye.width > 0 && eye.height > 0);
      assert.ok(eye.rx > 0);
      assert.equal(Number.isFinite(eye.cx), true);
      assert.equal(Number.isFinite(eye.cy), true);
    }
  }
});
