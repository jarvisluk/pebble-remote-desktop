import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const tsSource = fs.readFileSync(path.join(__dirname, 'controlPlaneFailover.ts'), 'utf8');

// Load TS pure-logic module directly under node --test by stripping TS type syntax.
const jsSource = tsSource
  .replace(/^import\s+type\s+.*$/gm, '')
  .replace(/:\s*AuthFailureDiagnostic\s*\|\s*null/g, '')
  .replace(/:\s*MeshProfileMetadata\[\]\s*\|\s*null\s*\|\s*undefined/g, '')
  .replace(/:\s*MeshProfileMetadata\s*\|\s*null/g, '')
  .replace(/:\s*string\s*\|\s*null\s*\|\s*undefined/g, '')
  .replace(/:\s*string\s*\|\s*null/g, '')
  .replace(/:\s*(unknown|string|number|boolean)\b/g, '')
  .replace(/\s+as\s+Record<string,\s*unknown>/g, '');

const mod = await import(`data:text/javascript;base64,${Buffer.from(jsSource).toString('base64')}`);

test('extractPeerProxyTarget distinguishes single-peer proxy 401 from control-plane 401', () => {
  assert.equal(mod.extractPeerProxyTarget('/api/bootstrap'), null);
  assert.equal(mod.extractPeerProxyTarget('/api/desktop/frame?target=local'), null);
  assert.equal(mod.extractPeerProxyTarget('/api/desktop/frame?target=peer-luz'), 'peer-luz');
  assert.equal(mod.extractPeerProxyTarget('/api/desktop/permissions?target=host%3Aluz'), 'host:luz');
  assert.equal(mod.isControlPlane401('/api/bootstrap', 401), true);
  assert.equal(mod.isControlPlane401('/api/desktop/frame?target=peer-luz', 401), false);
});

test('parseAuthFailureDiagnostic preserves mesh_profile_switched metadata', () => {
  const diag = mod.parseAuthFailureDiagnostic({
    code: 'mesh_profile_switched',
    error: 'host switched mesh profile',
    previousMeshId: 'mesh_old',
    currentMeshId: 'mesh_new',
    canRestoreBackup: true,
    graceRemainingMs: 118000,
  });
  assert.equal(diag.code, 'mesh_profile_switched');
  assert.equal(diag.previousMeshId, 'mesh_old');
  assert.equal(diag.currentMeshId, 'mesh_new');
  assert.equal(diag.canRestoreBackup, true);
});

test('shouldOverrideControlPlane keeps existing control plane anchored', () => {
  assert.equal(mod.shouldOverrideControlPlane('http://127.0.0.1:7890', 'http://192.168.1.55:7890'), false);
  assert.equal(mod.shouldOverrideControlPlane('', 'http://192.168.1.55:7890'), true);
  assert.equal(mod.shouldOverrideControlPlane('http://127.0.0.1:7890', 'http://192.168.1.55:7890', true), true);
});

test('findRecoverableMeshBackup selects newest non-empty backup when active host has 0 peers', () => {
  const profiles = [
    { meshId: 'mesh_empty', meshName: 'Empty', savedAt: '2026-12-24T23:00:00Z', peerCount: 0 },
    { meshId: 'mesh_old_home', meshName: 'Home Mesh', savedAt: '2026-12-24T22:45:00Z', peerCount: 3 },
    { meshId: 'mesh_older', meshName: 'Older', savedAt: '2026-12-24T20:00:00Z', peerCount: 2 },
  ];
  const found = mod.findRecoverableMeshBackup(profiles, 'mesh_cur', 0);
  assert.equal(found?.meshId, 'mesh_old_home');
  assert.equal(found?.peerCount, 3);
  assert.equal(mod.findRecoverableMeshBackup(profiles, 'mesh_cur', 2), null);
});
