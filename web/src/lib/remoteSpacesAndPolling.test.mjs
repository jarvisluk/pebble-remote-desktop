import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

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

test('UpdateSection polling pauses on hidden tab, avoids overlap, and cleans up listeners', () => {
  const src = readComponent('UpdateSection.tsx');
  assert.match(src, /APPLYING_STATES\.has\(status\.state\)/);
  assert.match(src, /let cancelled = false;\s*let inFlight = false;/);
  assert.match(src, /if \(cancelled \|\| inFlight\) return;/);
  assert.match(src, /typeof document !== 'undefined' && document\.hidden/);
  assert.match(src, /finally\s*\{\s*inFlight = false;\s*\}/);
  assert.match(src, /document\.addEventListener\('visibilitychange', onVisChange\)/);
  assert.match(src, /window\.clearInterval\(id\)/);
  assert.match(src, /document\.removeEventListener\('visibilitychange', onVisChange\)/);
});

test('VaultView TOTP polling pauses on hidden tab and cleans up listeners', () => {
  const src = readComponent('VaultView.tsx');
  assert.match(src, /typeof document !== 'undefined' && document\.hidden/);
  assert.match(src, /typeof document !== 'undefined' && !document\.hidden/);
  assert.match(src, /document\.addEventListener\('visibilitychange', onVisChange\)/);
  assert.match(src, /window\.clearInterval\(timer\)/);
  assert.match(src, /document\.removeEventListener\('visibilitychange', onVisChange\)/);
});
