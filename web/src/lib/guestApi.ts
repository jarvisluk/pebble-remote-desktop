import { ApiError, apiJson } from './api';
import { en as guestEn } from './i18n/en';
import { zhCN as guestZhCN } from './i18n/zh-CN';
import { detectInitialLocale } from '../i18n/messages';
import type { Locale } from '../types/api';

export type GuestPermissionMode = 'view_only' | 'full_control';

export type GuestSessionState =
  | 'idle'
  | 'waiting'
  | 'pending_approval'
  | 'active'
  | 'paused'
  | 'preempted'
  | 'ended';

export type GuestErrorCode =
  | 'GUEST_CODE_EXPIRED'
  | 'GUEST_CODE_INVALID'
  | 'GUEST_CONN_TIMEOUT'
  | 'GUEST_CONTROL_PREEMPTED'
  | 'GUEST_HOST_PAUSED'
  | 'GUEST_HOST_REJECTED'
  | 'GUEST_PERMISSION_DENIED'
  | 'GUEST_RATE_LIMITED'
  | 'GUEST_RELAY_FALLBACK'
  | 'GUEST_SESSION_FULL';

export type GuestRestrictionReason = 'view_only' | 'paused' | 'preempted';

export interface GuestJoinRequest {
  requestId: string;
  deviceName: string;
  os?: string;
  arch?: string;
  sasCode: string;
  requestedAt: string;
  expiresAt: string;
}

export interface GuestSession {
  sessionId: string;
  state: GuestSessionState;
  code: string;
  shareUrl: string;
  expiresAt: string;
  ttlSeconds: number;
  permissionMode: GuestPermissionMode;
  paused: boolean;
  blackout: boolean;
  preempted?: boolean;
  privacyApps?: string[];
  pendingRequest?: GuestJoinRequest | null;
}

export interface GuestCreateRequest {
  ttlSeconds: number;
  permissionMode: GuestPermissionMode;
}

export interface GuestJoinResult {
  sessionId: string;
  target: string;
  label: string;
  os?: string;
  permissionMode: GuestPermissionMode;
  sasCode?: string;
  relayFallback?: boolean;
}

const KNOWN_GUEST_ERROR_CODES = new Set<string>([
  'GUEST_CODE_EXPIRED',
  'GUEST_CODE_INVALID',
  'GUEST_CONN_TIMEOUT',
  'GUEST_CONTROL_PREEMPTED',
  'GUEST_HOST_PAUSED',
  'GUEST_HOST_REJECTED',
  'GUEST_PERMISSION_DENIED',
  'GUEST_RATE_LIMITED',
  'GUEST_RELAY_FALLBACK',
  'GUEST_SESSION_FULL',
]);

export function resolveGuestLocale(explicit?: Locale): Locale {
  if (explicit === 'en' || explicit === 'zh-CN') return explicit;
  return detectInitialLocale();
}

export function guestText(
  key: string,
  locale?: Locale,
  vars?: Record<string, string>,
): string {
  const active = resolveGuestLocale(locale);
  const dict = active === 'zh-CN' ? guestZhCN : guestEn;
  let value = dict[key] ?? guestEn[key] ?? key;
  if (vars) {
    for (const [k, v] of Object.entries(vars)) {
      value = value.replaceAll(`{${k}}`, v);
    }
  }
  return value;
}

export function formatGuestCode9(raw: string): string {
  const cleaned = (raw || '').replace(/[^A-Za-z0-9]/g, '').toUpperCase().slice(0, 9);
  if (cleaned.length <= 3) return cleaned;
  if (cleaned.length <= 6) return `${cleaned.slice(0, 3)} ${cleaned.slice(3)}`;
  return `${cleaned.slice(0, 3)} ${cleaned.slice(3, 6)} ${cleaned.slice(6)}`;
}

export function normalizeGuestCode9(raw: string): string {
  return (raw || '').replace(/[^A-Za-z0-9]/g, '').toUpperCase();
}

export function formatGuestSAS(raw: string): string {
  const digits = (raw || '').replace(/\s+/g, '');
  if (digits.length === 6) {
    return `${digits.slice(0, 3)} ${digits.slice(3)}`;
  }
  return digits || '------';
}

export function computeGuestRemainingSeconds(expiresAt?: string): number {
  if (!expiresAt) return 0;
  const ts = Date.parse(expiresAt);
  if (!Number.isFinite(ts)) return 0;
  return Math.max(0, Math.ceil((ts - Date.now()) / 1000));
}

export function formatCountdownMMSS(totalSec: number): string {
  const s = Math.max(0, Math.floor(totalSec));
  const mins = Math.floor(s / 60);
  const secs = s % 60;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

export interface MappedGuestError {
  code: GuestErrorCode | string | null;
  message: string;
  unavailable: boolean;
  status?: number;
}

export function mapGuestError(err: unknown, locale?: Locale): MappedGuestError {
  if (err instanceof ApiError) {
    const code = (err.code || '').trim().toUpperCase();
    if (code && KNOWN_GUEST_ERROR_CODES.has(code)) {
      return {
        code: code as GuestErrorCode,
        message: guestText(code, locale),
        unavailable: false,
        status: err.status,
      };
    }
    if (err.status === 404 || err.status === 501 || err.status === 502 || err.status === 503) {
      return {
        code: code || `HTTP_${err.status}`,
        message: `${guestText('error_network', locale)} (HTTP ${err.status})`,
        unavailable: true,
        status: err.status,
      };
    }
    return {
      code: code || `HTTP_${err.status}`,
      message: err.message || guestText('error_unknown', locale),
      unavailable: false,
      status: err.status,
    };
  }
  if (err instanceof TypeError) {
    return {
      code: 'NETWORK_ERROR',
      message: guestText('error_network', locale),
      unavailable: true,
    };
  }
  const message = err instanceof Error && err.message ? err.message : guestText('error_unknown', locale);
  return {
    code: null,
    message,
    unavailable: false,
  };
}

interface RawGuestCapabilities {
  view?: boolean;
  allow_input?: boolean;
  allow_clipboard?: boolean;
  allow_audio?: boolean;
  relay_only?: boolean;
  mask?: number;
}

interface RawGuestSessionResponse {
  session_id?: string;
  state?: string;
  assist_code?: string;
  formatted_code?: string;
  invite_url?: string;
  sas_code?: string;
  formatted_sas?: string;
  capabilities?: RawGuestCapabilities;
  expires_at?: string;
  ttl_sec?: number;
  remaining_sec?: number;
  paused_input?: boolean;
  screen_blackout?: boolean;
  owner_priority_preempted?: boolean;
  killed?: boolean;
}

function mapRawGuestState(raw: RawGuestSessionResponse): GuestSessionState {
  switch ((raw.state || '').toLowerCase()) {
    case 'waiting':
      return 'waiting';
    case 'handshaking':
    case 'pending_approval':
      return 'pending_approval';
    case 'paused_input':
      return 'paused';
    case 'blackout':
      return raw.paused_input ? 'paused' : 'active';
    case 'active':
      return raw.owner_priority_preempted ? 'preempted' : 'active';
    case 'closed':
      return 'ended';
    default:
      return 'idle';
  }
}

function normalizeGuestSession(raw: RawGuestSessionResponse | null | undefined): GuestSession {
  const state = mapRawGuestState(raw ?? {});
  const sessionId = raw?.session_id || '';
  const permissionMode: GuestPermissionMode = raw?.capabilities?.allow_input
    ? 'full_control'
    : 'view_only';
  const sasCode = raw?.sas_code || raw?.formatted_sas || '';
  const pendingRequest: GuestJoinRequest | null =
    state === 'pending_approval'
      ? {
          requestId: sessionId || 'pending',
          deviceName: 'Guest Helper',
          sasCode,
          requestedAt: new Date().toISOString(),
          expiresAt: raw?.expires_at || '',
        }
      : null;

  return {
    sessionId,
    state,
    code: raw?.assist_code || raw?.formatted_code || '',
    shareUrl: raw?.invite_url || '',
    expiresAt: raw?.expires_at || '',
    ttlSeconds: raw?.ttl_sec ?? raw?.remaining_sec ?? 0,
    permissionMode,
    paused: Boolean(raw?.paused_input) || raw?.state === 'paused_input',
    blackout: Boolean(raw?.screen_blackout) || raw?.state === 'blackout',
    preempted: Boolean(raw?.owner_priority_preempted),
    pendingRequest,
  };
}

export async function createGuestSession(req: GuestCreateRequest): Promise<GuestSession> {
  const raw = await apiJson<RawGuestSessionResponse>('/api/guest/session', {
    method: 'POST',
    body: JSON.stringify({
      ttl_sec: req.ttlSeconds,
      allow_input: req.permissionMode === 'full_control',
      mode: 'web',
    }),
  });
  return normalizeGuestSession(raw);
}

export async function getGuestSession(): Promise<GuestSession | null> {
  const res = await apiJson<RawGuestSessionResponse | { session?: RawGuestSessionResponse | null }>(
    '/api/guest/session',
    {
      method: 'GET',
      cache: 'no-store',
    },
  );
  if (!res || typeof res !== 'object') return null;
  const raw = 'session' in res ? res.session : (res as RawGuestSessionResponse);
  if (!raw || !raw.session_id) return null;
  const normalized = normalizeGuestSession(raw);
  if (normalized.state === 'idle' || normalized.state === 'ended') return null;
  return normalized;
}

export async function approveGuestRequest(
  _sessionId: string,
  _requestId: string,
  permissionMode: GuestPermissionMode,
): Promise<GuestSession> {
  const raw = await apiJson<RawGuestSessionResponse>('/api/guest/session/approve', {
    method: 'POST',
    body: JSON.stringify({ allow_input: permissionMode === 'full_control' }),
  });
  return normalizeGuestSession(raw);
}

export async function rejectGuestRequest(
  _sessionId: string,
  _requestId: string,
): Promise<GuestSession> {
  const raw = await apiJson<RawGuestSessionResponse>('/api/guest/session/reject', {
    method: 'POST',
    body: JSON.stringify({}),
  });
  return normalizeGuestSession(raw);
}

export async function updateGuestControls(
  _sessionId: string,
  patch: { paused?: boolean; blackout?: boolean },
): Promise<GuestSession> {
  let latest: RawGuestSessionResponse | null = null;
  if (patch.paused !== undefined) {
    latest = await apiJson<RawGuestSessionResponse>('/api/guest/session/pause', {
      method: 'POST',
      body: JSON.stringify({ paused: patch.paused }),
    });
  }
  if (patch.blackout !== undefined) {
    latest = await apiJson<RawGuestSessionResponse>('/api/guest/session/blackout', {
      method: 'POST',
      body: JSON.stringify({ blackout: patch.blackout }),
    });
  }
  if (!latest) {
    const current = await getGuestSession();
    if (current) return current;
  }
  return normalizeGuestSession(latest);
}

export async function endGuestSession(_sessionId?: string): Promise<void> {
  await apiJson('/api/guest/session', { method: 'DELETE' });
}

export async function joinGuestSession(code: string): Promise<GuestJoinResult> {
  const normalizedCode = normalizeGuestCode9(code);
  const raw = await apiJson<RawGuestSessionResponse>('/api/guest/session/join', {
    method: 'POST',
    body: JSON.stringify({ assist_code: normalizedCode }),
  });
  return {
    sessionId: raw.session_id || '',
    target: raw.session_id || '',
    label: raw.formatted_code || formatGuestCode9(normalizedCode),
    permissionMode: raw.capabilities?.allow_input ? 'full_control' : 'view_only',
    sasCode: raw.sas_code || raw.formatted_sas,
    relayFallback: Boolean(raw.capabilities?.relay_only),
  };
}
