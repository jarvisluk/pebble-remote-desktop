import type { AuthFailureDiagnostic, MeshProfileMetadata } from '../types/api';

const KNOWN_AUTH_CODES = new Set([
  'mesh_profile_switched',
  'token_rotated',
  'token_expired',
  'invalid_token',
  'standalone_pull_unsupported',
  'unauthorized',
]);

/**
 * Extracts a structured 401 diagnostic payload returned by Go server's GraceTokenRing
 * (`mesh_profile_switched`) or pairing preflight (`standalone_pull_unsupported`).
 */
export function parseAuthFailureDiagnostic(parsed: unknown): AuthFailureDiagnostic | null {
  if (!parsed || typeof parsed !== 'object') {
    return null;
  }
  const obj = parsed as Record<string, unknown>;
  const rawCode = typeof obj.code === 'string' ? obj.code.trim().toLowerCase() : '';
  const code = rawCode && KNOWN_AUTH_CODES.has(rawCode) ? rawCode : rawCode || 'unauthorized';
  const error =
    (typeof obj.error === 'string' && obj.error.trim()) ||
    (typeof obj.message === 'string' && obj.message.trim()) ||
    'unauthorized';
  return {
    code,
    error,
    previousMeshId: typeof obj.previousMeshId === 'string' ? obj.previousMeshId.trim() : undefined,
    currentMeshId: typeof obj.currentMeshId === 'string' ? obj.currentMeshId.trim() : undefined,
    canRestoreBackup: obj.canRestoreBackup === true,
    switchedAt: typeof obj.switchedAt === 'string' ? obj.switchedAt.trim() : undefined,
    graceRemainingMs: typeof obj.graceRemainingMs === 'number' ? obj.graceRemainingMs : undefined,
  };
}

/**
 * Identifies whether an API request targets a single remote peer proxy rather than the
 * control-plane host itself. A 401 on a single remote peer proxy must isolate ONLY that
 * peer as `auth_expired` and must NEVER trigger global `AuthGate` or blank other online peers.
 */
export function extractPeerProxyTarget(path: string): string | null {
  const trimmed = (path || '').trim();
  if (!trimmed) return null;
  try {
    const u = new URL(trimmed, 'http://pebble.local');
    const targetParam = (u.searchParams.get('target') || '').trim();
    if (targetParam && targetParam.toLowerCase() !== 'local') {
      return targetParam;
    }
    const peerProxyMatch = u.pathname.match(/^\/api\/mesh\/peers\/([^/]+)\//i);
    if (peerProxyMatch && peerProxyMatch[1]) {
      return decodeURIComponent(peerProxyMatch[1]);
    }
  } catch {
    return null;
  }
  return null;
}

export function isControlPlane401(path: string, status: number): boolean {
  return status === 401 && extractPeerProxyTarget(path) === null;
}

/**
 * Keeps control plane anchored on loopback/existing control-plane URL when viewing a remote
 * desktop stream target.
 */
export function shouldOverrideControlPlane(
  currentControlPlaneUrl: string,
  tappedTargetUrl: string,
  isExplicitSwitch = false
): boolean {
  if (isExplicitSwitch) return true;
  const cur = (currentControlPlaneUrl || '').trim().replace(/\/+$/, '').toLowerCase();
  const next = (tappedTargetUrl || '').trim().replace(/\/+$/, '').toLowerCase();
  if (!next) return false;
  if (!cur) return true;
  return false;
}

/**
 * Finds the most recent non-empty backed-up Mesh profile when the active host has 0 remote peers,
 * enabling one-click recovery in the local Host Web console.
 */
export function findRecoverableMeshBackup(
  profiles: MeshProfileMetadata[] | null | undefined,
  currentMeshId: string | null | undefined,
  currentRemotePeerCount: number
): MeshProfileMetadata | null {
  if (currentRemotePeerCount > 0 || !Array.isArray(profiles) || profiles.length === 0) {
    return null;
  }
  const cur = (currentMeshId || '').trim().toLowerCase();
  const candidates = profiles.filter((p) => {
    if (!p || !p.meshId || (p.peerCount ?? 0) <= 0) return false;
    return !cur || p.meshId.trim().toLowerCase() !== cur;
  });
  if (candidates.length === 0) return null;
  candidates.sort((a, b) => (b.savedAt || '').localeCompare(a.savedAt || ''));
  return candidates[0];
}
