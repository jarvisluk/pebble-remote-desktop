export const DESKTOP_AUDIO_HEADER_SIZE = 16;
export const DESKTOP_AUDIO_VERSION = 2;
export const DESKTOP_AUDIO_CODEC_PCM16LE = 1;

const IS_LITTLE_ENDIAN = new Uint8Array(new Uint16Array([1]).buffer)[0] === 1;
const INV_32768 = 1 / 32768;

export interface DesktopAudioFrame {
  ver: number;
  codec: number;
  channels: number;
  sampleRate: number;
  ptsUs: number;
  samples: Int16Array;
  frameCount: number;
}

export function parseDesktopAudioFrame(input: ArrayBuffer | Uint8Array): DesktopAudioFrame | null {
  const bytes = input instanceof Uint8Array ? input : new Uint8Array(input);
  const byteLen = bytes.byteLength;
  if (byteLen < DESKTOP_AUDIO_HEADER_SIZE) return null;
  const ver = bytes[0];
  if (ver !== DESKTOP_AUDIO_VERSION) return null;
  const codec = bytes[1];
  if (codec !== DESKTOP_AUDIO_CODEC_PCM16LE) return null;
  const channels = bytes[2];
  if (channels < 1 || channels > 8) return null;
  const sampleRate = ((bytes[4] << 24) | (bytes[5] << 16) | (bytes[6] << 8) | bytes[7]) >>> 0;
  if (sampleRate < 8000 || sampleRate > 192000) return null;
  const ptsHi = ((bytes[8] << 24) | (bytes[9] << 16) | (bytes[10] << 8) | bytes[11]) >>> 0;
  const ptsLo = ((bytes[12] << 24) | (bytes[13] << 16) | (bytes[14] << 8) | bytes[15]) >>> 0;
  const payloadBytes = byteLen - DESKTOP_AUDIO_HEADER_SIZE;
  const totalInt16 = payloadBytes >> 1;
  const frameCount = Math.floor(totalInt16 / channels);
  const alignedSamples = frameCount * channels;
  const samples = new Int16Array(alignedSamples);
  if (alignedSamples > 0) {
    const alignedBytes = alignedSamples * 2;
    if (IS_LITTLE_ENDIAN) {
      new Uint8Array(samples.buffer).set(
        bytes.subarray(DESKTOP_AUDIO_HEADER_SIZE, DESKTOP_AUDIO_HEADER_SIZE + alignedBytes)
      );
    } else {
      for (let i = 0, off = DESKTOP_AUDIO_HEADER_SIZE; i < alignedSamples; i += 1, off += 2) {
        const u = bytes[off] | (bytes[off + 1] << 8);
        samples[i] = u >= 0x8000 ? u - 0x10000 : u;
      }
    }
  }
  return {
    ver,
    codec,
    channels,
    sampleRate,
    ptsUs: ptsHi * 4294967296 + ptsLo,
    samples,
    frameCount,
  };
}

export function encodeDesktopAudioFrame(opts: {
  channels: number;
  sampleRate: number;
  ptsUs?: number;
  samples: Int16Array;
}): Uint8Array {
  const sampleCount = opts.samples.length;
  const payloadBytes = sampleCount * 2;
  const out = new Uint8Array(DESKTOP_AUDIO_HEADER_SIZE + payloadBytes);
  out[0] = DESKTOP_AUDIO_VERSION;
  out[1] = DESKTOP_AUDIO_CODEC_PCM16LE;
  out[2] = opts.channels & 0xff;
  out[3] = 0;
  const sr = opts.sampleRate >>> 0;
  out[4] = (sr >>> 24) & 0xff;
  out[5] = (sr >>> 16) & 0xff;
  out[6] = (sr >>> 8) & 0xff;
  out[7] = sr & 0xff;
  const pts = Math.max(0, Math.trunc(opts.ptsUs ?? 0));
  const ptsHi = Math.floor(pts / 4294967296) >>> 0;
  const ptsLo = pts >>> 0;
  out[8] = (ptsHi >>> 24) & 0xff;
  out[9] = (ptsHi >>> 16) & 0xff;
  out[10] = (ptsHi >>> 8) & 0xff;
  out[11] = ptsHi & 0xff;
  out[12] = (ptsLo >>> 24) & 0xff;
  out[13] = (ptsLo >>> 16) & 0xff;
  out[14] = (ptsLo >>> 8) & 0xff;
  out[15] = ptsLo & 0xff;
  if (sampleCount > 0) {
    if (IS_LITTLE_ENDIAN) {
      out.set(
        new Uint8Array(opts.samples.buffer, opts.samples.byteOffset, payloadBytes),
        DESKTOP_AUDIO_HEADER_SIZE
      );
    } else {
      for (let i = 0, off = DESKTOP_AUDIO_HEADER_SIZE; i < sampleCount; i += 1, off += 2) {
        const v = opts.samples[i];
        out[off] = v & 0xff;
        out[off + 1] = (v >> 8) & 0xff;
      }
    }
  }
  return out;
}

export function deinterleavePcm16Into(
  samples: Int16Array,
  channels: number,
  targets: readonly Float32Array[]
): number {
  const safeChannels = Math.max(1, Math.trunc(channels));
  let frames = Math.floor(samples.length / safeChannels);
  if (frames <= 0 || targets.length < safeChannels) return 0;
  for (let ch = 0; ch < safeChannels; ch += 1) {
    if (targets[ch].length < frames) frames = targets[ch].length;
  }
  if (frames <= 0) return 0;
  if (safeChannels === 2) {
    const ch0 = targets[0];
    const ch1 = targets[1];
    for (let f = 0, s = 0; f < frames; f += 1, s += 2) {
      ch0[f] = samples[s] * INV_32768;
      ch1[f] = samples[s + 1] * INV_32768;
    }
    return frames;
  }
  if (safeChannels === 1) {
    const ch0 = targets[0];
    for (let f = 0; f < frames; f += 1) {
      ch0[f] = samples[f] * INV_32768;
    }
    return frames;
  }
  for (let f = 0, base = 0; f < frames; f += 1, base += safeChannels) {
    for (let ch = 0; ch < safeChannels; ch += 1) {
      targets[ch][f] = samples[base + ch] * INV_32768;
    }
  }
  return frames;
}

/**
 * Maps canonical host cursor shape tokens from `pebble-kit/desktop` (`cursor_darwin.m` &
 * `DesktopCursorShape`) plus legacy underscore/alias names to standard CSS `cursor` values.
 */
const CURSOR_SHAPE_TO_CSS: Record<string, string> = {
  arrow: 'default',
  default: 'default',
  ibeam: 'text',
  text: 'text',
  pointer: 'pointer',
  pointinghand: 'pointer',
  hand: 'pointer',
  crosshair: 'crosshair',
  grab: 'grab',
  openhand: 'grab',
  grabbing: 'grabbing',
  closedhand: 'grabbing',
  'ew-resize': 'ew-resize',
  resize_ew: 'ew-resize',
  resizeleftright: 'ew-resize',
  'col-resize': 'col-resize',
  'ns-resize': 'ns-resize',
  resize_ns: 'ns-resize',
  resizeupdown: 'ns-resize',
  'row-resize': 'row-resize',
  'nwse-resize': 'nwse-resize',
  resize_nwse: 'nwse-resize',
  'nesw-resize': 'nesw-resize',
  resize_nesw: 'nesw-resize',
  'not-allowed': 'not-allowed',
  not_allowed: 'not-allowed',
  operationnotallowed: 'not-allowed',
  wait: 'wait',
  progress: 'progress',
  move: 'move',
  'all-scroll': 'all-scroll',
  'zoom-in': 'zoom-in',
  'zoom-out': 'zoom-out',
  hidden: 'none',
  none: 'none',
};

export function mapRemoteCursorToCss(shape: string | undefined | null): string {
  if (!shape) return 'default';
  const key = shape.trim().toLowerCase();
  return CURSOR_SHAPE_TO_CSS[key] ?? 'default';
}

export function extractRemoteCursorShape(msg: { shape?: unknown; cursor?: unknown }): string | null {
  if (typeof msg.shape === 'string' && msg.shape.trim().length > 0) {
    return msg.shape;
  }
  if (typeof msg.cursor === 'string' && msg.cursor.trim().length > 0) {
    return msg.cursor;
  }
  return null;
}

export interface AudioBufferLike {
  duration: number;
  getChannelData(channel: number): Float32Array;
}

export interface AudioBufferSourceNodeLike {
  buffer: AudioBufferLike | null;
  connect(destination: unknown): void;
  start(when?: number): void;
}

export interface GainNodeLike {
  gain: {
    value: number;
    setValueAtTime(value: number, startTime: number): void;
  };
  connect(destination: unknown): void;
}

export interface AudioContextLike {
  readonly state: string;
  readonly currentTime: number;
  readonly destination: unknown;
  createGain(): GainNodeLike;
  createBuffer(numberOfChannels: number, length: number, sampleRate: number): AudioBufferLike;
  createBufferSource(): AudioBufferSourceNodeLike;
  resume(): Promise<void>;
  close(): Promise<void>;
}

export type AudioContextFactory = (options?: AudioContextOptions) => AudioContextLike;

function defaultAudioContextFactory(options?: AudioContextOptions): AudioContextLike | null {
  if (typeof window === 'undefined') return null;
  const AudioCtx =
    window.AudioContext ||
    (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
  if (!AudioCtx) return null;
  return new AudioCtx(options) as unknown as AudioContextLike;
}

function deinterleavePcm16BytesInto(
  bytes: Uint8Array,
  headerSize: number,
  channels: number,
  frameCount: number,
  targets: readonly Float32Array[]
): void {
  if (IS_LITTLE_ENDIAN && ((bytes.byteOffset + headerSize) & 1) === 0) {
    const view = new Int16Array(bytes.buffer, bytes.byteOffset + headerSize, frameCount * channels);
    deinterleavePcm16Into(view, channels, targets);
    return;
  }
  if (channels === 2) {
    const ch0 = targets[0];
    const ch1 = targets[1];
    for (let f = 0, off = headerSize; f < frameCount; f += 1, off += 4) {
      ch0[f] = (((bytes[off] | (bytes[off + 1] << 8)) << 16) >> 16) * INV_32768;
      ch1[f] = (((bytes[off + 2] | (bytes[off + 3] << 8)) << 16) >> 16) * INV_32768;
    }
    return;
  }
  if (channels === 1) {
    const ch0 = targets[0];
    for (let f = 0, off = headerSize; f < frameCount; f += 1, off += 2) {
      ch0[f] = (((bytes[off] | (bytes[off + 1] << 8)) << 16) >> 16) * INV_32768;
    }
    return;
  }
  for (let f = 0, off = headerSize; f < frameCount; f += 1) {
    for (let ch = 0; ch < channels; ch += 1, off += 2) {
      targets[ch][f] = (((bytes[off] | (bytes[off + 1] << 8)) << 16) >> 16) * INV_32768;
    }
  }
}

export class WebDesktopAudioPlayer {
  private readonly createAudioContext: (options?: AudioContextOptions) => AudioContextLike | null;
  private ctx: AudioContextLike | null = null;
  private gain: GainNodeLike | null = null;
  private channelTargets: Float32Array[] = [];
  private nextPlayTime = 0;
  private muted = false;
  private closed = false;

  constructor(audioContextFactory?: AudioContextFactory) {
    this.createAudioContext = audioContextFactory ?? defaultAudioContextFactory;
  }

  isMuted(): boolean {
    return this.muted;
  }

  setMuted(muted: boolean): void {
    this.muted = muted;
    if (this.gain && this.ctx) {
      this.gain.gain.setValueAtTime(muted ? 0 : 1, this.ctx.currentTime);
    }
    if (!muted) {
      this.nextPlayTime = 0;
    }
  }

  resume(): void {
    if (this.closed) return;
    if (this.ctx && this.ctx.state === 'suspended') {
      void this.ctx.resume().catch(() => {});
    }
  }

  private ensureContext(sampleRate: number): AudioContextLike | null {
    if (this.ctx) return this.ctx;
    let created: AudioContextLike | null = null;
    try {
      created = this.createAudioContext({ sampleRate, latencyHint: 'interactive' });
    } catch {
      try {
        // Fallback to platform default sample rate; AudioContext resamples AudioBuffers automatically.
        created = this.createAudioContext({ latencyHint: 'interactive' });
      } catch {
        return null;
      }
    }
    if (!created) return null;
    try {
      const gain = created.createGain();
      gain.gain.value = this.muted ? 0 : 1;
      gain.connect(created.destination);
      this.ctx = created;
      this.gain = gain;
      this.nextPlayTime = created.currentTime + 0.04;
      return created;
    } catch {
      void created.close().catch(() => {});
      return null;
    }
  }

  enqueuePacket(raw: ArrayBuffer | Uint8Array): boolean {
    if (this.closed || this.muted) return false;
    const bytes = raw instanceof Uint8Array ? raw : new Uint8Array(raw);
    const byteLen = bytes.byteLength;
    if (byteLen < DESKTOP_AUDIO_HEADER_SIZE) return false;
    if (bytes[0] !== DESKTOP_AUDIO_VERSION || bytes[1] !== DESKTOP_AUDIO_CODEC_PCM16LE) return false;
    const channels = bytes[2];
    if (channels < 1 || channels > 8) return false;
    const sampleRate = ((bytes[4] << 24) | (bytes[5] << 16) | (bytes[6] << 8) | bytes[7]) >>> 0;
    if (sampleRate < 8000 || sampleRate > 192000) return false;
    const frameCount = Math.floor(((byteLen - DESKTOP_AUDIO_HEADER_SIZE) >> 1) / channels);
    if (frameCount <= 0) return false;

    const ctx = this.ensureContext(sampleRate);
    if (!ctx) return false;

    if (ctx.state === 'suspended') {
      void ctx.resume().catch(() => {});
    }

    const buf = ctx.createBuffer(channels, frameCount, sampleRate);
    const targets = this.channelTargets;
    if (targets.length !== channels) targets.length = channels;
    for (let ch = 0; ch < channels; ch += 1) {
      targets[ch] = buf.getChannelData(ch);
    }
    deinterleavePcm16BytesInto(bytes, DESKTOP_AUDIO_HEADER_SIZE, channels, frameCount, targets);

    const now = ctx.currentTime;
    // Keep playback latency bounded: snap forward on underrun or excess >250ms backlog
    if (this.nextPlayTime < now + 0.01 || this.nextPlayTime > now + 0.25) {
      this.nextPlayTime = now + 0.04;
    }
    const src = ctx.createBufferSource();
    src.buffer = buf;
    src.connect(this.gain ?? ctx.destination);
    src.start(this.nextPlayTime);
    this.nextPlayTime += buf.duration;
    return true;
  }

  close(): void {
    this.closed = true;
    this.nextPlayTime = 0;
    this.channelTargets.length = 0;
    const ctx = this.ctx;
    this.ctx = null;
    this.gain = null;
    if (ctx) {
      void ctx.close().catch(() => {});
    }
  }
}
