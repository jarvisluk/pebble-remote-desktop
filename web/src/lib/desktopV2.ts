/**
 * Desktop V2 Binary Wire Protocol Parser, OffscreenCanvas Web Worker Client,
 * and Main-Thread WebCodecs Hardware Decoder Fallback (H.264 / HEVC).
 *
 * Wire constants/parsers, worker core/fast input encoders, OffscreenCanvas
 * worker client, and main-thread WebCodecs decoder are synced from pebble-kit
 * (`desktopV2WireCore.ts`, `desktopVideoWorkerCore.ts`, `desktopVideoClientCore.ts`).
 */

export * from './desktopV2WireCore.ts';
export * from './desktopVideoWorkerCore.ts';
export * from './desktopVideoClientCore.ts';

import type { PreferredCodec } from './desktopV2WireCore.ts';

/**
 * Single-pass zero-JSON.parse fast extractor for V2 video WebSocket text frames
 * (`ready` and `error`), replacing separate `parseVideoReadyCodecFast` + `parseVideoErrorFast` scans.
 */
export function parseVideoTextMessageFast(
  raw: string
): { kind: 'ready'; codec: PreferredCodec } | { kind: 'error'; error: string } | null {
  const typeIdx = raw.indexOf('"type"');
  if (typeIdx === -1) return null;
  let p = typeIdx + 6;
  const n = raw.length;
  while (p < n && (raw.charCodeAt(p) === 32 || raw.charCodeAt(p) === 9 || raw.charCodeAt(p) === 58)) p++;
  if (p >= n || raw.charCodeAt(p) !== 34) return null;
  p++;
  const typeStart = p;
  while (p < n && raw.charCodeAt(p) !== 34) {
    if (raw.charCodeAt(p) === 92) return null;
    p++;
  }
  if (p >= n) return null;
  const typeLen = p - typeStart;

  // "ready" (len 5)
  if (
    typeLen === 5 &&
    raw.charCodeAt(typeStart) === 114 &&
    raw.charCodeAt(typeStart + 1) === 101 &&
    raw.charCodeAt(typeStart + 2) === 97 &&
    raw.charCodeAt(typeStart + 3) === 100 &&
    raw.charCodeAt(typeStart + 4) === 121
  ) {
    const codecIdx = raw.indexOf('"codec"');
    if (codecIdx === -1) return null;
    let c = codecIdx + 7;
    while (c < n && (raw.charCodeAt(c) === 32 || raw.charCodeAt(c) === 9 || raw.charCodeAt(c) === 58)) c++;
    if (c >= n || raw.charCodeAt(c) !== 34) return null;
    c++;
    const cs = c;
    while (c < n && raw.charCodeAt(c) !== 34) {
      if (raw.charCodeAt(c) === 92) return null;
      c++;
    }
    if (c >= n || c - cs !== 4) return null;
    const c0 = raw.charCodeAt(cs) | 32;
    const c1 = raw.charCodeAt(cs + 1) | 32;
    const c2 = raw.charCodeAt(cs + 2) | 32;
    const c3 = raw.charCodeAt(cs + 3) | 32;
    if (c0 === 104 && c1 === 101 && c2 === 118 && c3 === 99) return { kind: 'ready', codec: 'hevc' };
    if (c0 === 104 && c1 === 50 && c2 === 54 && c3 === 52) return { kind: 'ready', codec: 'h264' };
    if (c0 === 106 && c1 === 112 && c2 === 101 && c3 === 103) return { kind: 'ready', codec: 'jpeg' };
    return null;
  }

  // "error" (len 5)
  if (
    typeLen === 5 &&
    raw.charCodeAt(typeStart) === 101 &&
    raw.charCodeAt(typeStart + 1) === 114 &&
    raw.charCodeAt(typeStart + 2) === 114 &&
    raw.charCodeAt(typeStart + 3) === 111 &&
    raw.charCodeAt(typeStart + 4) === 114
  ) {
    const errIdx = raw.indexOf('"error":');
    if (errIdx === -1) return null;
    let e = errIdx + 8;
    while (e < n && (raw.charCodeAt(e) === 32 || raw.charCodeAt(e) === 9)) e++;
    if (e >= n || raw.charCodeAt(e) !== 34) return null;
    e++;
    const es = e;
    while (e < n) {
      const ch = raw.charCodeAt(e);
      if (ch === 34) {
        return e > es ? { kind: 'error', error: raw.slice(es, e) } : null;
      }
      if (ch === 92 || ch < 32) return null;
      e++;
    }
    return null;
  }

  return null;
}

/**
 * Zero-JSON.parse fast extractor for `{"type":"error","error":"..."}` messages
 * on the V2 video WebSocket. Returns null for non-error or escaped payloads so
 * callers can fall back to JSON.parse.
 */
export function parseVideoErrorFast(raw: string): string | null {
  if (raw.indexOf('"type":"error"') === -1) return null;
  const keyIdx = raw.indexOf('"error":');
  if (keyIdx === -1) return null;
  let p = keyIdx + 8;
  const n = raw.length;
  while (p < n && (raw.charCodeAt(p) === 32 || raw.charCodeAt(p) === 9)) p++;
  if (p >= n || raw.charCodeAt(p) !== 34) return null; // '"'
  p++;
  const start = p;
  while (p < n) {
    const ch = raw.charCodeAt(p);
    if (ch === 34) {
      return p > start ? raw.slice(start, p) : null;
    }
    if (ch === 92 || ch < 32) return null; // backslash or control char -> fallback
    p++;
  }
  return null;
}

/**
 * Zero-object-spread fast encoder for display switch control messages,
 * avoiding `Object.keys(msg)` + `{ id: seqId, ...msg }` + `JSON.stringify`.
 */
export function encodeDisplaySwitchControl(seqId: number, displayId: string | number): string {
  if (typeof displayId === 'number') {
    return `{"id":${seqId},"type":"switch_display","displayId":${displayId}}`;
  }
  let cleanId = displayId;
  for (let i = 0; i < displayId.length; i++) {
    const c = displayId.charCodeAt(i);
    if (c < 0x20 || c === 34 || c === 92) {
      cleanId = JSON.stringify(displayId).slice(1, -1);
      break;
    }
  }
  return `{"id":${seqId},"type":"switch_display","displayId":"${cleanId}"}`;
}

/**
 * Zero-object-spread fast encoder for keyboard shortcut control messages,
 * avoiding `Object.keys(msg)` + `{ id: seqId, ...msg }` + `JSON.stringify`.
 */
