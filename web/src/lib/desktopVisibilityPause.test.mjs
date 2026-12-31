import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  DesktopV2ErrorCode,
  desktopV2ErrorMessageKey,
  parseDesktopV2ServerTextError,
} from './desktopV2WireCore.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

test('desktopV2WireCore maps display_asleep and screen_locked to canonical i18n keys', () => {
  assert.equal(DesktopV2ErrorCode.DisplayAsleep, 'display_asleep');
  assert.equal(DesktopV2ErrorCode.ScreenLocked, 'screen_locked');
  assert.equal(desktopV2ErrorMessageKey('display_asleep'), 'desktop_err_display_asleep');
  assert.equal(desktopV2ErrorMessageKey('screen_locked'), 'desktop_err_screen_locked');

  const asleep = parseDesktopV2ServerTextError('{"type":"error","code":"display_asleep","error":"Host display is asleep.","retryable":false}');
  assert.ok(asleep);
  assert.equal(asleep.code, 'display_asleep');
  assert.equal(asleep.isFatal, true);

  const locked = parseDesktopV2ServerTextError('{"type":"error","code":"screen_locked","error":"Host screen is locked.","retryable":false}');
  assert.ok(locked);
  assert.equal(locked.code, 'screen_locked');
  assert.equal(locked.isFatal, true);
});

test('DesktopView pauses livestream on hidden tab without disposing canvas worker and localizes asleep/locked errors', () => {
  const src = fs.readFileSync(
    path.join(__dirname, '..', 'components', 'DesktopView.tsx'),
    'utf8'
  );
  assert.match(src, /pausedForHidden/);
  assert.match(src, /document\.hidden/);
  assert.match(src, /desktop_stream_paused/);
  assert.match(src, /desktop_err_display_asleep:\s*'desktop_err_display_asleep'/);
  assert.match(src, /desktop_err_screen_locked:\s*'desktop_err_screen_locked'/);
  assert.match(src, /errCode === 'display_asleep' \|\| errCode === 'screen_locked'/);
});
