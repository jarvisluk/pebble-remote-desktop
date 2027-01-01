import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  UPDATE_ACTIVE_POLL_STATES,
  UPDATE_APPLYING_STATES,
  UPDATE_POLL_INTERVAL_MS,
  isApplyingUpdateState,
  shouldPollUpdateStatus,
} from './updatePolling.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const componentsDir = path.join(__dirname, '..', 'components');

function readComponent(name) {
  return fs.readFileSync(path.join(componentsDir, name), 'utf8');
}

test('DesktopView wires remote Spaces / Mission Control actions behind !viewOnly', () => {
  const src = readComponent('DesktopView.tsx');
  assert.match(src, /\{!viewOnly && \(\s*<fieldset className="stage-drawer-section stage-drawer-fieldset">/);
  assert.match(src, /t\('desktop_remote_spaces'\)/);
  assert.match(src, /sendControl\(\{\s*type:\s*'gesture',\s*gesture:\s*'space_left'\s*\}\)/);
  assert.match(src, /sendControl\(\{\s*type:\s*'gesture',\s*gesture:\s*'mission_control'\s*\}\)/);
  assert.match(src, /sendControl\(\{\s*type:\s*'gesture',\s*gesture:\s*'space_right'\s*\}\)/);
  assert.match(src, /desktop_mission_control[\s\S]{0,200}setDrawerOpen\(false\)/);
});

test('HostsView guest polling pauses on hidden tab, avoids overlap, and cleans up listeners', () => {
  const src = readComponent('HostsView.tsx');
  assert.match(src, /let cancelled = false;\s*let inFlight = false;/);
  assert.match(src, /if \(cancelled \|\| inFlight\) return;/);
  assert.match(src, /typeof document !== 'undefined' && document\.hidden/);
  assert.match(src, /finally\s*\{\s*inFlight = false;\s*\}/);
  assert.match(src, /document\.addEventListener\('visibilitychange', onVisChange\)/);
  assert.match(src, /window\.clearInterval\(timer\)/);
  assert.match(src, /document\.removeEventListener\('visibilitychange', onVisChange\)/);
});

test('updatePolling only polls during active update transition states', () => {
  assert.equal(UPDATE_POLL_INTERVAL_MS, 1000);
  assert.deepEqual(
    [...UPDATE_APPLYING_STATES].sort(),
    ['applying', 'downloading', 'ready_to_install', 'staging'],
  );
  assert.deepEqual(
    [...UPDATE_ACTIVE_POLL_STATES].sort(),
    ['applying', 'checking', 'downloading', 'ready_to_install', 'staging'],
  );

  for (const activeState of ['checking', 'downloading', 'staging', 'ready_to_install', 'applying']) {
    assert.equal(shouldPollUpdateStatus({ state: activeState }), true, `expected poll for ${activeState}`);
  }
  for (const applyingState of ['downloading', 'staging', 'ready_to_install', 'applying']) {
    assert.equal(isApplyingUpdateState(applyingState), true, `expected applying for ${applyingState}`);
  }
  assert.equal(isApplyingUpdateState('checking'), false);

  for (const idleState of ['idle', 'up_to_date', 'available', 'error', 'pending_restart', 'unknown']) {
    assert.equal(shouldPollUpdateStatus({ state: idleState }), false, `expected no poll for ${idleState}`);
    assert.equal(isApplyingUpdateState(idleState), false, `expected not applying for ${idleState}`);
  }
  assert.equal(shouldPollUpdateStatus(null), false);
  assert.equal(shouldPollUpdateStatus(undefined), false);
  assert.equal(shouldPollUpdateStatus({}), false);
  assert.equal(shouldPollUpdateStatus({ state: null }), false);
});

test('UpdateSection polling pauses on hidden tab, avoids overlap, uses stable deps, and cleans up listeners', () => {
  const src = readComponent('UpdateSection.tsx');
  assert.match(src, /const shouldPoll = shouldPollUpdateStatus\(status\);/);
  assert.match(src, /if \(!shouldPoll\) return;/);
  assert.match(src, /let cancelled = false;\s*let inFlight = false;/);
  assert.match(src, /if \(cancelled \|\| inFlight\) return;/);
  assert.match(src, /typeof document !== 'undefined' && document\.hidden/);
  assert.match(src, /finally\s*\{\s*inFlight = false;\s*\}/);
  assert.match(src, /window\.setInterval\([\s\S]*?UPDATE_POLL_INTERVAL_MS\);/);
  assert.match(src, /document\.addEventListener\('visibilitychange', onVisChange\)/);
  assert.match(src, /window\.clearInterval\(id\)/);
  assert.match(src, /document\.removeEventListener\('visibilitychange', onVisChange\)/);
  assert.match(src, /\}, \[shouldPoll, loadStatus\]\);/);
});

test('VaultView TOTP polling pauses on hidden tab and cleans up listeners', () => {
  const src = readComponent('VaultView.tsx');
  assert.match(src, /typeof document !== 'undefined' && document\.hidden/);
  assert.match(src, /typeof document !== 'undefined' && !document\.hidden/);
  assert.match(src, /document\.addEventListener\('visibilitychange', onVisChange\)/);
  assert.match(src, /window\.clearInterval\(timer\)/);
  assert.match(src, /document\.removeEventListener\('visibilitychange', onVisChange\)/);
});
