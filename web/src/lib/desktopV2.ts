/**
 * Desktop V2 Binary Wire Protocol Parser & WebCodecs Hardware Decoder (H.264 / HEVC)
 * Byte-for-byte compatible with pebble-kit/desktop/v2/wire.go.
 */

export const V2_WIRE_VERSION = 0x02;
export const V2_HEADER_LEN = 36;

export const MSG_CODEC_CONFIG = 0x01;
export const MSG_VIDEO_FRAME = 0x02;
export const MSG_STILL_JPEG = 0x03;

export const CODEC_H264 = 0x01;
export const CODEC_HEVC = 0x02;
export const CODEC_JPEG = 0x03;

export const FLAG_KEY = 0x01;
export const FLAG_CONFIG_CHANGED = 0x02;
export const FLAG_DISCONTINUITY = 0x04;
export const FLAG_REMOTE_FALLBACK = 0x08;
export const FLAG_IDLE_HEARTBEAT = 0x10;

export type PreferredCodec = 'hevc' | 'h264' | 'jpeg';

export interface V2FrameHeader {
  version: number;
  msgType: number;
  codec: number;
  flags: number;
  streamEpoch: number;
  ptsUs: number;
  seq: number;
  payloadLen: number;
  width: number;
  height: number;
  logicalW: number;
  logicalH: number;
  logicalX: number;
  logicalY: number;
}

export interface V2CodecConfig {
  codecStr: string;
  description: Uint8Array;
}

const utf8Decoder = new TextDecoder();

export function createV2FrameHeader(): V2FrameHeader {
  return {
    version: 0,
    msgType: 0,
    codec: 0,
    flags: 0,
    streamEpoch: 0,
    ptsUs: 0,
    seq: 0,
    payloadLen: 0,
    width: 0,
    height: 0,
    logicalW: 0,
    logicalH: 0,
    logicalX: 0,
    logicalY: 0,
  };
}

/**
 * Zero-allocation hot-path parser for 36-byte big-endian Desktop V2 binary frames.
 * Populates `out` in place and returns a zero-copy Uint8Array subarray for the payload,
 * avoiding per-frame DataView, header object, and wrapper object allocations.
 */
export function parseV2FrameInto(buf: ArrayBuffer, out: V2FrameHeader): Uint8Array | null {
  const byteLength = buf.byteLength;
  if (byteLength < V2_HEADER_LEN) return null;
  const bytes = new Uint8Array(buf);
  const version = bytes[0];
  if (version !== V2_WIRE_VERSION) return null;

  out.version = version;
  out.msgType = bytes[1];
  out.codec = bytes[2];
  out.flags = bytes[3];
  out.streamEpoch = (bytes[4] << 8) | bytes[5];
  // [6..7] reserved
  const ptsHi = ((bytes[8] << 24) | (bytes[9] << 16) | (bytes[10] << 8) | bytes[11]) >>> 0;
  const ptsLo = ((bytes[12] << 24) | (bytes[13] << 16) | (bytes[14] << 8) | bytes[15]) >>> 0;
  out.ptsUs = ptsHi * 4294967296 + ptsLo;
  out.seq = ((bytes[16] << 24) | (bytes[17] << 16) | (bytes[18] << 8) | bytes[19]) >>> 0;
  const payloadLen = ((bytes[20] << 24) | (bytes[21] << 16) | (bytes[22] << 8) | bytes[23]) >>> 0;
  out.payloadLen = payloadLen;
  out.width = (bytes[24] << 8) | bytes[25];
  out.height = (bytes[26] << 8) | bytes[27];
  out.logicalW = (bytes[28] << 8) | bytes[29];
  out.logicalH = (bytes[30] << 8) | bytes[31];
  out.logicalX = (((bytes[32] << 8) | bytes[33]) << 16) >> 16;
  out.logicalY = (((bytes[34] << 8) | bytes[35]) << 16) >> 16;

  const payloadEnd = byteLength < V2_HEADER_LEN + payloadLen ? byteLength : V2_HEADER_LEN + payloadLen;
  return bytes.subarray(V2_HEADER_LEN, payloadEnd);
}

export function parseV2Frame(buf: ArrayBuffer): { header: V2FrameHeader; payload: Uint8Array } | null {
  const header = createV2FrameHeader();
  const payload = parseV2FrameInto(buf, header);
  if (!payload) return null;
  return { header, payload };
}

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

export function parseV2CodecConfigView(payload: Uint8Array): V2CodecConfig | null {
  if (payload.byteLength < 4) return null;
  let off = 0;
  const codecStrLen = payload[off++];
  if (codecStrLen === 0 || off + codecStrLen + 2 > payload.byteLength) return null;

  const codecStr = utf8Decoder.decode(payload.subarray(off, off + codecStrLen));
  off += codecStrLen;

  const descLen = (payload[off] << 8) | payload[off + 1];
  off += 2;
  if (off + descLen > payload.byteLength) return null;

  const description = payload.subarray(off, off + descLen);
  return { codecStr, description };
}

export function parseV2CodecConfig(payload: Uint8Array): V2CodecConfig | null {
  const view = parseV2CodecConfigView(payload);
  if (!view) return null;
  return {
    codecStr: view.codecStr,
    description: view.description.slice(),
  };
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
