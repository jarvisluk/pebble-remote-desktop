import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { shouldApplyTotpResponse, stepTotpCountdown } from './totpPolling.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const vaultViewPath = path.join(__dirname, '..', 'components', 'VaultView.tsx');

test('stepTotpCountdown decrements remaining seconds without refetch', () => {
  const cur = {
    itemId: 'item-1',
    code: '123456',
    remainingSec: 12,
    period: 30,
    otpType: 'totp',
  };
  const step = stepTotpCountdown(cur, 'item-1');
  assert.equal(step.shouldRefetch, false);
  assert.deepEqual(step.next, {
    itemId: 'item-1',
    code: '123456',
    remainingSec: 11,
    period: 30,
    otpType: 'totp',
  });
});

test('stepTotpCountdown resets to period and requests refetch when remainingSec <= 1', () => {
  const atOne = {
    itemId: 'item-1',
    code: '123456',
    remainingSec: 1,
    period: 30,
    otpType: 'totp',
  };
  const stepAtOne = stepTotpCountdown(atOne, 'item-1');
  assert.equal(stepAtOne.shouldRefetch, true);
  assert.deepEqual(stepAtOne.next, {
    itemId: 'item-1',
    code: '123456',
    remainingSec: 30,
    period: 30,
    otpType: 'totp',
  });

  const atZero = { ...atOne, remainingSec: 0, period: 60 };
  const stepAtZero = stepTotpCountdown(atZero, 'item-1');
  assert.equal(stepAtZero.shouldRefetch, true);
  assert.equal(stepAtZero.next?.remainingSec, 60);

  const negative = { ...atOne, remainingSec: -5, period: 0 };
  const stepNegative = stepTotpCountdown(negative, 'item-1');
  assert.equal(stepNegative.shouldRefetch, true);
  assert.equal(stepNegative.next?.period, 30);
  assert.equal(stepNegative.next?.remainingSec, 30);
});

test('stepTotpCountdown skips null, mismatched item, empty activeId, and HOTP', () => {
  assert.deepEqual(stepTotpCountdown(null, 'item-1'), { next: null, shouldRefetch: false });

  const cur = {
    itemId: 'item-1',
    code: '654321',
    remainingSec: 5,
    period: 30,
    otpType: 'totp',
  };
  assert.deepEqual(stepTotpCountdown(cur, 'item-2'), { next: cur, shouldRefetch: false });
  assert.deepEqual(stepTotpCountdown(cur, ''), { next: cur, shouldRefetch: false });

  const hotp = { ...cur, otpType: 'hotp', remainingSec: 1 };
  assert.deepEqual(stepTotpCountdown(hotp, 'item-1'), { next: hotp, shouldRefetch: false });
});

test('shouldApplyTotpResponse prevents stale generation, cancelled, and cross-item overwrites', () => {
  assert.equal(shouldApplyTotpResponse(3, 3, 'item-a', 'item-a', false), true);
  assert.equal(shouldApplyTotpResponse(2, 3, 'item-a', 'item-a', false), false);
  assert.equal(shouldApplyTotpResponse(3, 3, 'item-a', 'item-b', false), false);
  assert.equal(shouldApplyTotpResponse(3, 3, 'item-a', 'item-a', true), false);
  assert.equal(shouldApplyTotpResponse(3, 3, '', 'item-a', false), false);
  assert.equal(shouldApplyTotpResponse(3, 3, 'item-a', '', false), false);
});

test('VaultView drives fetchTotp from effect with stepTotpCountdown and no updater side effects', () => {
  const src = fs.readFileSync(vaultViewPath, 'utf8');
  assert.match(src, /from '\.\.\/lib\/totpPolling'/);
  assert.match(src, /stepTotpCountdown\(/);
  assert.match(src, /shouldApplyTotpResponse\(/);
  assert.doesNotMatch(src, /setTotp\(\(cur\)\s*=>[\s\S]{0,300}fetchTotp\(/);
  assert.match(src, /let cancelled = false;/);
  assert.match(src, /cancelled = true;/);
  assert.match(src, /totpReqGenRef\.current \+= 1;/);
});
