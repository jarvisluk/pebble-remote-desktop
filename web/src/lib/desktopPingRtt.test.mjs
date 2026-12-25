import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  DesktopPingRttTracker,
  computePongRttMs,
  parsePongFieldsFast,
} from './desktopVideoWorkerCore.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

test('DesktopPingRttTracker starts with null RTT and emits seq + clientTs pings', () => {
  const tracker = new DesktopPingRttTracker();
  assert.equal(tracker.rttMs, null);

  const ping = tracker.nextPing(1000, 1734500000000);
  assert.equal(ping.seq, 1);
  assert.equal(ping.clientTs, 1734500000000);
  assert.match(ping.payload, /"type":"ping"/);
  assert.match(ping.payload, /"seq":1/);
  assert.match(ping.payload, /"clientTs":1734500000000/);
});

test('DesktopPingRttTracker uses local seq / echoed clientTs and ignores host clock skew', () => {
  const tracker = new DesktopPingRttTracker();
  tracker.nextPing(5000, 1734500000100);

  // Host wall clock (`ts`) is 5s ahead; seq match computes exact local monotonic 24ms RTT.
  const rttSeq = tracker.handlePong(
    '{"type":"pong","ts":1734500005124,"seq":1,"clientTs":1734500000100}',
    5024,
    1734500000124
  );
  assert.equal(rttSeq, 24);
  assert.equal(tracker.rttMs, 24);

  // Echoed clientTs fallback (without matching seq) still ignores skewed host `ts`.
  const rttClientTs = tracker.handlePong(
    '{"type":"pong","ts":1734500099999,"clientTs":1734500000200}',
    5100,
    1734500000237
  );
  assert.equal(rttClientTs, 37);
  assert.equal(tracker.rttMs, 37);

  // Unmatched server-ts-only pong without pending ping never fabricates 0 ms.
  const fresh = new DesktopPingRttTracker();
  assert.equal(
    fresh.handlePong('{"type":"pong","ts":1734500005000}', 2000, 1734500000000),
    null
  );
  assert.equal(fresh.rttMs, null);

  const parsed = parsePongFieldsFast('{"type":"pong","ts":1734500005000}');
  assert.equal(computePongRttMs(parsed, 1734500000000), null);
});

test('DesktopView wires DesktopPingRttTracker and starts healthSnap.rttMs as null (never 0 ms)', () => {
  const viewSrc = fs.readFileSync(
    path.resolve(__dirname, '../components/DesktopView.tsx'),
    'utf8'
  );
  assert.match(viewSrc, /new DesktopPingRttTracker\(\)/);
  assert.match(viewSrc, /videoPingTrackerRef\.current\.nextPing\(\)\.payload/);
  assert.match(viewSrc, /videoPingTrackerRef\.current\.handlePong\(data\)/);
  assert.match(viewSrc, /rttMs:\s*null/);
});
