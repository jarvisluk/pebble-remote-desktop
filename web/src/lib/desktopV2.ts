/**
 * Desktop V2 Binary Wire Protocol Parser & WebCodecs Hardware Decoder (H.264 / HEVC)
 * Wire constants, parsers, and encoders are synced from pebble-kit/sdk/web/desktopV2WireCore.ts.
 */

import {
  FLAG_DISCONTINUITY,
  FLAG_KEY,
  parseV2CodecConfigView,
  type PreferredCodec,
  type V2FrameHeader,
} from './desktopV2WireCore.ts';

export * from './desktopV2WireCore.ts';

/**
 * Wraps JPEG bytes into a Blob without an extra intermediate full-frame Uint8Array copy.
 */
export function createJpegBlob(bytes: Uint8Array): Blob {
  const part: BlobPart =
    bytes.buffer instanceof ArrayBuffer
      ? (bytes as Uint8Array<ArrayBuffer>)
      : new Uint8Array(bytes);
  return new Blob([part], { type: 'image/jpeg' });
}

/**
 * Normalizes pointer coordinates against a canvas rect to [0, 1] rounded to 5 decimals
 * into a reusable output object (zero heap allocations on 120Hz mouse_move/wheel hot paths).
 */
export function normalizeCanvasCoordsInto(
  clientX: number,
  clientY: number,
  rect: { left: number; top: number; width: number; height: number },
  out: { x: number; y: number }
): boolean {
  if (!rect.width || !rect.height) return false;
  let x = (clientX - rect.left) / rect.width;
  let y = (clientY - rect.top) / rect.height;
  if (x < 0) x = 0;
  else if (x > 1) x = 1;
  if (y < 0) y = 0;
  else if (y > 1) y = 1;
  out.x = Math.round(x * 100000) / 100000;
  out.y = Math.round(y * 100000) / 100000;
  return true;
}

/**
 * Normalizes pointer coordinates against a canvas rect to [0, 1] rounded to 5 decimals
 * using pure arithmetic (zero string allocations).
 */
export function normalizeCanvasCoords(
  clientX: number,
  clientY: number,
  rect: { left: number; top: number; width: number; height: number }
): { x: number; y: number } | null {
  const out = { x: 0, y: 0 };
  return normalizeCanvasCoordsInto(clientX, clientY, rect, out) ? out : null;
}

/**
 * Fast-path JSON encoder for high-frequency mouse_move control messages without
 * intermediate object spread or JSON.stringify reflection.
 */
export function encodeMouseMoveControl(id: number, nx: number, ny: number): string {
  return `{"id":${id},"type":"mouse_move","nx":${nx},"ny":${ny}}`;
}

/**
 * Fast-path JSON encoder for high-frequency mouse_wheel control messages without
 * intermediate object spread or JSON.stringify reflection.
 */
export function encodeMouseWheelControl(
  id: number,
  nx: number | undefined,
  ny: number | undefined,
  deltaX: number,
  deltaY: number
): string {
  if (nx !== undefined && ny !== undefined) {
    return `{"id":${id},"type":"mouse_wheel","nx":${nx},"ny":${ny},"deltaX":${deltaX},"deltaY":${deltaY},"scrollUnit":"pixel"}`;
  }
  return `{"id":${id},"type":"mouse_wheel","deltaX":${deltaX},"deltaY":${deltaY},"scrollUnit":"pixel"}`;
}

/**
 * Fast-path JSON encoder for mouse_down / mouse_up control messages without
 * intermediate object spread or JSON.stringify reflection.
 */
export function encodeMouseButtonControl(
  id: number,
  type: 'mouse_down' | 'mouse_up',
  nx: number,
  ny: number,
  button: 'left' | 'middle' | 'right'
): string {
  return `{"id":${id},"type":"${type}","nx":${nx},"ny":${ny},"button":"${button}"}`;
}

function escapeJsonStringFast(s: string): string {
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c === 34 || c === 92 || c < 32) {
      return JSON.stringify(s);
    }
  }
  return `"${s}"`;
}

/**
 * Fast-path JSON encoder for key_down / key_up control messages without
 * intermediate object spread or JSON.stringify reflection on common keys.
 */
export function encodeKeyControl(
  id: number,
  type: 'key_down' | 'key_up',
  key: string,
  code: string,
  shift: boolean,
  ctrl: boolean,
  alt: boolean,
  meta: boolean
): string {
  return `{"id":${id},"type":"${type}","key":${escapeJsonStringFast(key)},"code":${escapeJsonStringFast(code)},"shift":${shift},"ctrl":${ctrl},"alt":${alt},"meta":${meta}}`;
}

function parseJsonUintFieldFast(raw: string, needle: string): number | undefined {
  const idx = raw.indexOf(needle);
  if (idx < 0) return undefined;
  let pos = idx + needle.length;
  const len = raw.length;
  while (pos < len) {
    const c = raw.charCodeAt(pos);
    if (c === 32 || c === 9 || c === 10 || c === 13) {
      pos++;
      continue;
    }
    break;
  }
  if (pos >= len) return undefined;
  const first = raw.charCodeAt(pos);
  if (first < 48 || first > 57) return undefined;
  let val = first - 48;
  pos++;
  while (pos < len) {
    const c = raw.charCodeAt(pos);
    if (c < 48 || c > 57) break;
    val = val * 10 + (c - 48);
    pos++;
  }
  return val;
}

/**
 * Zero-allocation fast-path parser for high-frequency control WS "input_ack" frames.
 * Returns the numeric ackId/id (or -1 if input_ack has no numeric id) when the payload
 * is a pure input_ack, or undefined when callers should fall back to JSON.parse.
 */
export function parseInputAckIdFast(raw: string): number | undefined {
  if (!raw.includes('"input_ack"') || raw.includes('"clipboard_data"')) {
    return undefined;
  }
  const ackId = parseJsonUintFieldFast(raw, '"ackId":');
  if (ackId !== undefined) return ackId;
  const id = parseJsonUintFieldFast(raw, '"id":');
  if (id !== undefined) return id;
  return -1;
}

const webCodecProbeCache = new Map<boolean, Promise<PreferredCodec>>();
const webCodecProbeResolved = new Map<boolean, PreferredCodec>();

/**
 * Returns the cached WebCodecs probe result synchronously if already resolved,
 * avoiding any async microtask or VideoDecoder.isConfigSupported IPC delay on reconnect.
 */
export function getCachedWebCodec(hostSupportsHevc: boolean): PreferredCodec | null {
  return webCodecProbeResolved.get(hostSupportsHevc) ?? null;
}

/**
 * Probes browser WebCodecs VideoDecoder support and chooses the best codec
 * given host capabilities (hevc -> h264 -> jpeg). Results are cached per session.
 */
export async function probeBestWebCodec(hostSupportsHevc: boolean): Promise<PreferredCodec> {
  const resolved = webCodecProbeResolved.get(hostSupportsHevc);
  if (resolved) return resolved;

  const inflight = webCodecProbeCache.get(hostSupportsHevc);
  if (inflight) return inflight;

  const promise = (async (): Promise<PreferredCodec> => {
    if (typeof window === 'undefined' || typeof VideoDecoder === 'undefined') {
      return 'jpeg';
    }

    const check = async (codec: string): Promise<boolean> => {
      try {
        const support = await VideoDecoder.isConfigSupported({
          codec,
          optimizeForLatency: true,
          hardwareAcceleration: 'prefer-hardware',
        });
        if (support.supported) return true;
        const fallback = await VideoDecoder.isConfigSupported({
          codec,
          optimizeForLatency: true,
        });
        return Boolean(fallback.supported);
      } catch {
        return false;
      }
    };

    if (hostSupportsHevc) {
      if (await check('hvc1.1.6.L120.90')) return 'hevc';
    }
    if (await check('avc1.640028')) return 'h264';
    if (await check('avc1.42E01F')) return 'h264';
    return 'jpeg';
  })().then((codec) => {
    webCodecProbeResolved.set(hostSupportsHevc, codec);
    return codec;
  });

  webCodecProbeCache.set(hostSupportsHevc, promise);
  return promise;
}

function bytesEqual(a: Uint8Array | null, b: Uint8Array | null): boolean {
  if (a === b) return true;
  if (!a || !b || a.byteLength !== b.byteLength) return false;
  for (let i = 0; i < a.byteLength; i++) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

export interface WebCodecsCallbacks {
  onFrame: (frame: VideoFrame) => void;
  onError: (reason: string) => void;
  onDecodeStall?: (gapMs: number, queueSize: number) => void;
  onKeyframeNeeded?: () => void;
}

/**
 * Manages a WebCodecs VideoDecoder lifecycle for Desktop V2 H.264/HEVC streams.
 * Automatically awaits a keyframe after configure() or discontinuity and reports
 * any decode/configuration failure so the caller can smoothly downgrade to JPEG.
 */
export class V2WebCodecsDecoder {
  private decoder: VideoDecoder | null = null;
  private configured = false;
  private activeCodecStr = '';
  private activeWidth = 0;
  private activeHeight = 0;
  private activeDescription: Uint8Array | null = null;
  private lastRawConfigPayload: Uint8Array | null = null;
  private waitingForKey = true;
  private lastEpoch = -1;
  private closed = false;
  private lastOutputMs = 0;
  private lastStallReportMs = 0;
  private callbacks: WebCodecsCallbacks;

  constructor(callbacks: WebCodecsCallbacks) {
    this.callbacks = callbacks;
  }

  private ensureDecoder(): VideoDecoder | null {
    if (this.closed || typeof VideoDecoder === 'undefined') return null;
    if (this.decoder && this.decoder.state !== 'closed') {
      return this.decoder;
    }
    try {
      this.decoder = new VideoDecoder({
        output: (frame: VideoFrame) => {
          if (this.closed) {
            frame.close();
            return;
          }
          const now = performance.now();
          if (this.lastOutputMs > 0) {
            const gapMs = now - this.lastOutputMs;
            if (gapMs >= 250 && now - this.lastStallReportMs >= 3000) {
              this.lastStallReportMs = now;
              this.callbacks.onDecodeStall?.(Math.round(gapMs), this.decoder?.decodeQueueSize ?? 0);
            }
          }
          this.lastOutputMs = now;
          this.callbacks.onFrame(frame);
        },
        error: (err: DOMException) => {
          if (!this.closed) {
            this.callbacks.onError(err?.message || 'VideoDecoder runtime error');
          }
        },
      });
      return this.decoder;
    } catch (err) {
      this.callbacks.onError(err instanceof Error ? err.message : 'Failed to initialize VideoDecoder');
      return null;
    }
  }

  /**
   * Synchronous zero-allocation fast path for periodic identical MSG_CODEC_CONFIG
   * packets: returns true when the incoming raw payload and header dimensions match
   * the already-configured decoder, updating streamEpoch in place without allocating
   * a Promise, header snapshot, or TextDecoder string.
   */
  matchesActiveConfig(header: V2FrameHeader, payload: Uint8Array): boolean {
    if (
      this.closed ||
      !this.configured ||
      !this.decoder ||
      this.decoder.state !== 'configured' ||
      this.activeWidth !== header.width ||
      this.activeHeight !== header.height ||
      !bytesEqual(this.lastRawConfigPayload, payload)
    ) {
      return false;
    }
    if (header.streamEpoch !== this.lastEpoch) {
      this.lastEpoch = header.streamEpoch;
      this.waitingForKey = true;
    }
    return true;
  }

  async configure(header: V2FrameHeader, payload: Uint8Array): Promise<boolean> {
    if (this.closed) return false;
    const cfg = parseV2CodecConfigView(payload);
    if (!cfg) {
      this.callbacks.onError('Malformed V2 codec config payload');
      return false;
    }

    const decoder = this.ensureDecoder();
    if (!decoder) return false;

    // Fast path: skip redundant description copy, isConfigSupported() IPC, and hardware
    // decoder reset when the incoming codec config matches the already-active configuration.
    if (
      this.configured &&
      decoder.state === 'configured' &&
      this.activeCodecStr === cfg.codecStr &&
      this.activeWidth === header.width &&
      this.activeHeight === header.height &&
      bytesEqual(this.activeDescription, cfg.description)
    ) {
      if (header.streamEpoch !== this.lastEpoch) {
        this.lastEpoch = header.streamEpoch;
        this.waitingForKey = true;
      }
      return true;
    }

    const ownedDescription = cfg.description.slice();
    const baseConfig: VideoDecoderConfig = {
      codec: cfg.codecStr,
      codedWidth: header.width,
      codedHeight: header.height,
      optimizeForLatency: true,
      hardwareAcceleration: 'prefer-hardware',
    };
    if (ownedDescription.byteLength > 0) {
      baseConfig.description = ownedDescription;
    }

    try {
      let chosenConfig = baseConfig;
      const hwCheck = await VideoDecoder.isConfigSupported(baseConfig);
      if (!hwCheck.supported) {
        const swConfig: VideoDecoderConfig = {
          ...baseConfig,
          hardwareAcceleration: 'no-preference',
        };
        const swCheck = await VideoDecoder.isConfigSupported(swConfig);
        if (!swCheck.supported) {
          this.callbacks.onError(`Unsupported WebCodecs config: ${cfg.codecStr}`);
          return false;
        }
        chosenConfig = swConfig;
      }

      if (this.closed) return false;
      decoder.configure(chosenConfig);
      this.configured = true;
      this.activeCodecStr = cfg.codecStr;
      this.activeWidth = header.width;
      this.activeHeight = header.height;
      this.activeDescription = ownedDescription;
      this.lastRawConfigPayload = payload.slice();
      this.waitingForKey = true;
      this.lastEpoch = header.streamEpoch;
      return true;
    } catch (err) {
      this.callbacks.onError(err instanceof Error ? err.message : 'VideoDecoder configure failed');
      return false;
    }
  }

  decode(header: V2FrameHeader, payload: Uint8Array): void {
    if (this.closed || !this.configured || !this.decoder || this.decoder.state !== 'configured') {
      return;
    }
    if (payload.byteLength === 0) return;

    const isKey = (header.flags & FLAG_KEY) !== 0;
    const isDiscontinuity = (header.flags & FLAG_DISCONTINUITY) !== 0;

    if (header.streamEpoch !== this.lastEpoch || isDiscontinuity) {
      this.lastEpoch = header.streamEpoch;
      this.waitingForKey = true;
    }

    if (this.waitingForKey) {
      if (!isKey) return;
      this.waitingForKey = false;
    }

    // Drop delta frames if decode queue backs up to keep interactive latency minimal.
    // Once a delta frame is dropped, mark waitingForKey so subsequent orphan P-frames
    // don't corrupt decode or stall until the next IDR, and signal for a keyframe.
    if (!isKey && this.decoder.decodeQueueSize > 3) {
      this.waitingForKey = true;
      this.callbacks.onKeyframeNeeded?.();
      return;
    }

    try {
      const chunk = new EncodedVideoChunk({
        type: isKey ? 'key' : 'delta',
        timestamp: header.ptsUs,
        data: payload,
      });
      this.decoder.decode(chunk);
    } catch (err) {
      this.callbacks.onError(err instanceof Error ? err.message : 'VideoDecoder decode failed');
    }
  }

  getQueueSize(): number {
    return this.decoder?.decodeQueueSize ?? 0;
  }

  close(): void {
    this.closed = true;
    this.configured = false;
    this.activeCodecStr = '';
    this.activeWidth = 0;
    this.activeHeight = 0;
    this.activeDescription = null;
    this.lastRawConfigPayload = null;
    const dec = this.decoder;
    this.decoder = null;
    if (dec) {
      queueMicrotask(() => {
        try {
          if (dec.state !== 'closed') {
            dec.close();
          }
        } catch {
          // ignore close errors
        }
      });
    }
  }
}

/**
 * Zero-alloc fast check for string messages arriving on the video WebSocket.
 * DesktopView only handles `"ready"` and `"error"` text messages on the video socket;
 * high-frequency periodic `"pong"`, `"video_qos"`, and `"meta"` messages can be skipped
 * without calling `JSON.parse`.
 */
export function isRelevantVideoTextMessage(raw: string): boolean {
  if (raw.length < 10) return false;
  return raw.indexOf('"ready"') !== -1 || raw.indexOf('"error"') !== -1;
}

/**
 * Zero-allocation fast parser for `{"type":"ready","codec":"hevc"|"h264"|"jpeg"}`
 * text messages on the video WebSocket, avoiding `JSON.parse`.
 */
export function parseVideoReadyCodecFast(raw: string): PreferredCodec | null {
  if (raw.indexOf('"ready"') === -1) return null;
  const codecKeyIdx = raw.indexOf('"codec"');
  if (codecKeyIdx < 0) return null;
  let pos = codecKeyIdx + 7;
  const len = raw.length;
  while (pos < len) {
    const c = raw.charCodeAt(pos);
    if (c === 32 || c === 9 || c === 10 || c === 13 || c === 58) {
      pos++;
      continue;
    }
    break;
  }
  if (pos >= len || raw.charCodeAt(pos) !== 34) return null;
  const start = pos + 1;
  const end = raw.indexOf('"', start);
  if (end < 0) return null;
  const valLen = end - start;
  if (valLen !== 4) return null;
  const rawCodec = raw.slice(start, end);
  if (rawCodec === 'hevc' || rawCodec === 'HEVC') return 'hevc';
  if (rawCodec === 'h264' || rawCodec === 'H264') return 'h264';
  if (rawCodec === 'jpeg' || rawCodec === 'JPEG') return 'jpeg';
  const lower = rawCodec.toLowerCase();
  if (lower === 'hevc' || lower === 'h264' || lower === 'jpeg') return lower;
  return null;
}

/**
 * Fast-path JSON encoder for zero-argument control messages (`release_all`, `clipboard_get`, `lock_screen`)
 * without intermediate object spread or `JSON.stringify`.
 */
export function encodeSimpleControl(id: number, type: string): string {
  return `{"id":${id},"type":${escapeJsonStringFast(type)}}`;
}

/**
 * Fast-path JSON encoder for single-text-payload control messages (`clipboard_set`, `type_text`)
 * without intermediate object spread or `JSON.stringify` reflection on common ASCII strings.
 */
export function encodeTextControl(id: number, type: string, text: string): string {
  return `{"id":${id},"type":${escapeJsonStringFast(type)},"text":${escapeJsonStringFast(text)}}`;
}
