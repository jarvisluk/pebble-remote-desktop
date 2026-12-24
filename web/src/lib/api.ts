import type { AuthFailureDiagnostic, HostSettings, PermissionsSummary } from '../types/api';
import { extractPeerProxyTarget, parseAuthFailureDiagnostic } from './controlPlaneFailover';

const TOKEN_KEY = 'pebble.sessionToken';

let unauthorizedHandler: ((diag?: AuthFailureDiagnostic) => void) | null = null;
let peerUnauthorizedHandler: ((target: string, diag?: AuthFailureDiagnostic) => void) | null = null;
let apiErrorReporter: ((level: string, message: string, fields?: Record<string, string>) => void) | null = null;

export function setUnauthorizedHandler(fn: ((diag?: AuthFailureDiagnostic) => void) | null): void {
  unauthorizedHandler = fn;
}

export function setPeerUnauthorizedHandler(
  fn: ((target: string, diag?: AuthFailureDiagnostic) => void) | null
): void {
  peerUnauthorizedHandler = fn;
}

export function setApiErrorReporter(
  fn: ((level: string, message: string, fields?: Record<string, string>) => void) | null
): void {
  apiErrorReporter = fn;
}

let cachedSessionToken: string | null = null;
let storageListenerAttached = false;

function ensureSessionTokenStorageSync(): void {
  if (storageListenerAttached || typeof window === 'undefined' || typeof window.addEventListener !== 'function') {
    return;
  }
  storageListenerAttached = true;
  window.addEventListener('storage', (ev) => {
    if (ev.key === null || ev.key === TOKEN_KEY) {
      cachedSessionToken = (ev.newValue || '').trim();
    }
  });
}

export function getSessionToken(): string {
  if (cachedSessionToken !== null) {
    return cachedSessionToken;
  }
  ensureSessionTokenStorageSync();
  try {
    cachedSessionToken = (localStorage.getItem(TOKEN_KEY) || '').trim();
    return cachedSessionToken;
  } catch {
    return '';
  }
}

export function setSessionToken(token: string): void {
  const trimmed = token.trim();
  cachedSessionToken = trimmed;
  ensureSessionTokenStorageSync();
  try {
    if (trimmed) {
      localStorage.setItem(TOKEN_KEY, trimmed);
    } else {
      localStorage.removeItem(TOKEN_KEY);
    }
  } catch {
    // ignore storage errors
  }
}

export class ApiError extends Error {
  status: number;
  code?: string;
  data?: unknown;

  constructor(message: string, status: number, code?: string, data?: unknown) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.data = data;
  }
}

import { isLoopbackHostname } from './desktopV2WireCore';

let inFlightLoopbackCookieRefresh: Promise<boolean> | null = null;

export function isLoopbackWindowOrigin(): boolean {
  if (typeof window === 'undefined' || !window.location) {
    return false;
  }
  return isLoopbackHostname(window.location.hostname);
}

async function refreshLoopbackSessionCookie(): Promise<boolean> {
  if (!isLoopbackWindowOrigin()) {
    return false;
  }
  if (!inFlightLoopbackCookieRefresh) {
    inFlightLoopbackCookieRefresh = fetch('/', {
      method: 'GET',
      cache: 'no-store',
      credentials: 'same-origin',
    })
      .then((res) => res.ok)
      .catch(() => false)
      .finally(() => {
        inFlightLoopbackCookieRefresh = null;
      });
  }
  return inFlightLoopbackCookieRefresh;
}

let cachedOwnerAuthToken = '';

export async function apiJson<T>(
  path: string,
  options: RequestInit & { skipAuthTrigger?: boolean } = {}
): Promise<T> {
  const { skipAuthTrigger, headers: customHeaders, ...rest } = options;
  const headers = new Headers(customHeaders || {});
  if (!headers.has('Content-Type') && rest.body !== undefined) {
    headers.set('Content-Type', 'application/json');
  }
  if (!headers.has('X-Pebble-App')) {
    headers.set('X-Pebble-App', 'pebble-desktop');
  }
  if (!headers.has('X-Pebble-Protocol')) {
    headers.set('X-Pebble-Protocol', '2');
  }
  const token = getSessionToken();
  const hasExplicitAuth = headers.has('Authorization');
  if (token && !hasExplicitAuth) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  if (cachedOwnerAuthToken && path.startsWith('/api/vault/') && !headers.has('X-Pebble-Owner-Auth-Token')) {
    headers.set('X-Pebble-Owner-Auth-Token', cachedOwnerAuthToken);
  }

  let res = await fetch(path, {
    ...rest,
    headers,
  });

  // On loopback, if the local daemon restarted and rotated its HttpOnly session
  // cookie while no manual Bearer token is configured, re-fetch `/` once to
  // mint a fresh loopback cookie before treating 401 as session expiration.
  if (res.status === 401 && !token && !hasExplicitAuth && isLoopbackWindowOrigin()) {
    const refreshed = await refreshLoopbackSessionCookie();
    if (refreshed) {
      res = await fetch(path, {
        ...rest,
        headers,
      });
    }
  }

  const nextOwnerToken = res.headers.get('X-Pebble-Owner-Auth-Token');
  if (nextOwnerToken) {
    cachedOwnerAuthToken = nextOwnerToken.trim();
  } else if (res.status === 403 && path.startsWith('/api/vault/')) {
    cachedOwnerAuthToken = '';
  }

  const text = await res.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = { error: text };
    }
  }

  if (res.status === 401 && !skipAuthTrigger) {
    const diag = parseAuthFailureDiagnostic(parsed) ?? undefined;
    const proxyTarget = extractPeerProxyTarget(path);
    if (proxyTarget) {
      peerUnauthorizedHandler?.(proxyTarget, diag);
    } else if (unauthorizedHandler) {
      unauthorizedHandler(diag);
    }
  }

  if (!res.ok) {
    const obj = (parsed && typeof parsed === 'object' ? parsed : {}) as Record<string, unknown>;
    const msg =
      (typeof obj.error === 'string' && obj.error) ||
      (typeof obj.message === 'string' && obj.message) ||
      `HTTP ${res.status}`;
    const code = typeof obj.code === 'string' ? obj.code : undefined;
    if (apiErrorReporter && !path.startsWith('/api/debug/logs')) {
      apiErrorReporter(res.status >= 500 ? 'error' : 'warn', `api_error ${rest.method || 'GET'} ${path}`, {
        status: String(res.status),
        error: msg,
        ...(code ? { code } : {}),
      });
    }
    throw new ApiError(msg, res.status, code, parsed);
  }

  return parsed as T;
}

export function buildWsUrl(path: string, params: Record<string, string | number | undefined> = {}): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const url = new URL(`${proto}//${window.location.host}${path}`);
  const token = getSessionToken();
  if (token) {
    url.searchParams.set('token', token);
  }
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') {
      url.searchParams.set(k, String(v));
    }
  }
  return url.toString();
}

export function buildEventSourceUrl(): string {
  const url = new URL('/api/events', window.location.origin);
  const token = getSessionToken();
  if (token) {
    url.searchParams.set('token', token);
  }
  return url.toString();
}

export function formatOSLabel(osRaw?: string): string {
  const os = (osRaw || '').trim().toLowerCase();
  if (!os) return 'Device';
  if (os === 'darwin' || os === 'macos' || os === 'osx') return 'macOS';
  if (os === 'windows' || os === 'win32' || os === 'win') return 'Windows';
  if (os === 'linux') return 'Linux';
  if (os === 'ios') return 'iOS';
  if (os === 'android') return 'Android';
  return os.charAt(0).toUpperCase() + os.slice(1);
}

export function isMacOSPlatform(osRaw?: string): boolean {
  const os = (osRaw || '').trim().toLowerCase();
  return os === 'darwin' || os === 'macos' || os === 'osx';
}

function isPermissionItemNotRequired(status?: string): boolean {
  const s = (status || '').trim().toLowerCase();
  return s === 'unsupported' || s === 'not_required' || s === 'not-required';
}

/**
 * Returns true only when the host is macOS and requires macOS TCC permissions
 * (Screen Recording / Accessibility). Non-macOS hosts (Windows, Linux) never
 * require or display macOS TCC permission cards or prompts.
 */
export function shouldShowMacOSPermissions(
  hostOS?: string,
  permissions?: PermissionsSummary | null
): boolean {
  const effectiveOS = hostOS || permissions?.platform;
  if (!isMacOSPlatform(effectiveOS)) return false;
  if (permissions?.required === false) return false;
  if (Array.isArray(permissions?.items) && permissions.items.length > 0) {
    const anyActionable = permissions.items.some((item) => !isPermissionItemNotRequired(item.status));
    if (!anyActionable) return false;
  }
  return true;
}

export function hasMissingMacOSPermissions(
  hostOS?: string,
  permissions?: PermissionsSummary | null
): boolean {
  if (!shouldShowMacOSPermissions(hostOS, permissions)) return false;
  if (!permissions) return false;
  return !permissions.screenRecording || !permissions.accessibility;
}

export function normalizeHostSettings(raw: HostSettings): HostSettings {
  const fps =
    raw.defaultFps === 15 || raw.defaultFps === 30 || raw.defaultFps === 60 || raw.defaultFps === 120
      ? raw.defaultFps
      : 60;
  return {
    ...raw,
    defaultPreset: raw.defaultPreset || 'auto',
    defaultFps: fps,
    audioEnabled: typeof raw.audioEnabled === 'boolean' ? raw.audioEnabled : true,
  };
}

/** Strips internal peer prefixes like "host:" or "peer:" for clean peer-to-peer display. */
export function cleanPeerName(raw?: string, fallback = 'Peer Device'): string {
  const trimmed = (raw || '').trim();
  if (!trimmed) return fallback;
  return trimmed.replace(/^(host|peer|node):/i, '').trim() || fallback;
}
