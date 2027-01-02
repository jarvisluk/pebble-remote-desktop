import test from 'node:test';
import assert from 'node:assert/strict';
import {
  UPDATE_ACTIVE_POLL_STATES,
  UPDATE_APPLYING_STATES,
  UPDATE_POLL_INTERVAL_MS,
  isApplyingUpdateState,
  shouldPollUpdateStatus,
} from './updatePolling.ts';

test('updatePolling exports expected interval and state sets', () => {
  assert.equal(UPDATE_POLL_INTERVAL_MS, 1000);
  assert.deepEqual(
    [...UPDATE_APPLYING_STATES],
    ['downloading', 'staging', 'ready_to_install', 'applying']
  );
  assert.deepEqual(
    [...UPDATE_ACTIVE_POLL_STATES],
    ['checking', 'downloading', 'staging', 'ready_to_install', 'applying']
  );
});

test('isApplyingUpdateState returns true only for in-flight apply states', () => {
  for (const state of ['downloading', 'staging', 'ready_to_install', 'applying']) {
    assert.equal(isApplyingUpdateState(state), true, `expected applying for ${state}`);
  }
  for (const state of [
    'checking',
    'idle',
    'up_to_date',
    'available',
    'error',
    'pending_restart',
    '',
    null,
    undefined,
  ]) {
    assert.equal(isApplyingUpdateState(state), false, `expected non-applying for ${String(state)}`);
  }
});

test('shouldPollUpdateStatus polls active states and stops on idle/terminal/empty states', () => {
  for (const state of ['checking', 'downloading', 'staging', 'ready_to_install', 'applying']) {
    assert.equal(shouldPollUpdateStatus({ state }), true, `expected poll for ${state}`);
  }
  for (const status of [
    null,
    undefined,
    {},
    { state: null },
    { state: undefined },
    { state: '' },
    { state: 'idle' },
    { state: 'up_to_date' },
    { state: 'available' },
    { state: 'error' },
    { state: 'pending_restart' },
    { state: 'DOWNLOADING' },
  ]) {
    assert.equal(
      shouldPollUpdateStatus(status),
      false,
      `expected no poll for ${JSON.stringify(status)}`
    );
  }
});
