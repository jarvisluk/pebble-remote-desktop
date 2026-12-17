const TOKEN_KEY = 'pebble.sessionToken';

let unauthorizedHandler: (() => void) | null = null;

export function setUnauthorizedHandler(fn: (() => void) | null): void {
  unauthorizedHandler = fn;
}

export function getSessionToken(): string {
  try {
    return (localStorage.getItem(TOKEN_KEY) || '').trim();
  } catch {
    return '';
  }
}

export function setSessionToken(token: string): void {
  try {
    const trimmed = token.trim();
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

export async function apiJson<T>(
  path: string,
  options: RequestInit & { skipAuthTrigger?: boolean } = {}
): Promise<T> {
  const { skipAuthTrigger, headers: customHeaders, ...rest } = options;
  const headers = new Headers(customHeaders || {});
  if (!headers.has('Content-Type') && rest.body !== undefined) {
    headers.set('Content-Type', 'application/json');
  }
  const token = getSessionToken();
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  const res = await fetch(path, {
    ...rest,
    headers,
  });

  const text = await res.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = { error: text };
    }
  }

  if (res.status === 401 && !skipAuthTrigger && unauthorizedHandler) {
    unauthorizedHandler();
  }

  if (!res.ok) {
    const obj = (parsed && typeof parsed === 'object' ? parsed : {}) as Record<string, unknown>;
    const msg =
      (typeof obj.error === 'string' && obj.error) ||
      (typeof obj.message === 'string' && obj.message) ||
      `HTTP ${res.status}`;
    const code = typeof obj.code === 'string' ? obj.code : undefined;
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

/** Strips internal peer prefixes like "host:" or "peer:" for clean peer-to-peer display. */
export function cleanPeerName(raw?: string, fallback = 'Peer Device'): string {
  const trimmed = (raw || '').trim();
  if (!trimmed) return fallback;
  return trimmed.replace(/^(host|peer|node):/i, '').trim() || fallback;
}
