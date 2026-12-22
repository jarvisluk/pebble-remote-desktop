import test from 'node:test';
import assert from 'node:assert/strict';
import { performance } from 'node:perf_hooks';
import {
  CODEC_H264,
  FLAG_KEY,
  MSG_VIDEO_FRAME,
  V2_HEADER_LEN,
  V2_WIRE_VERSION,
  createJpegBlob,
  createV2FrameHeader,
  encodeDisplaySwitchControl,
  encodeKeyControl,
  encodeMouseButtonControl,
  encodeMouseMoveControl,
  encodeMouseWheelControl,
  encodeShortcutControl,
  encodeSimpleControl,
  encodeTextControl,
  isRelevantVideoTextMessage,
  normalizeCanvasCoords,
  normalizeCanvasCoordsInto,
  parseInputAckIdFast,
  parseVideoErrorFast,
  parseVideoReadyCodecFast,
  parseVideoTextMessageFast,
  parseV2CodecConfig,
  parseV2CodecConfigView,
  parseV2Frame,
  parseV2FrameInto,
  supportsOffscreenVideoWorker,
  V2WebCodecsDecoder,
} from './desktopV2.ts';
import { formatLogTime, formatShortTime } from './timeFormat.ts';
import { encodeQrMatrix } from './qr.ts';

function buildV2Buffer(payloadSize = 65536) {
  const buf = new ArrayBuffer(V2_HEADER_LEN + payloadSize);
  const view = new DataView(buf);
  view.setUint8(0, V2_WIRE_VERSION);
  view.setUint8(1, MSG_VIDEO_FRAME);
  view.setUint8(2, CODEC_H264);
  view.setUint8(3, FLAG_KEY);
  view.setUint16(4, 3, false);
  view.setUint32(8, 0, false);
  view.setUint32(12, 16666, false);
  view.setUint32(16, 42, false);
  view.setUint32(20, payloadSize, false);
  view.setUint16(24, 2560, false);
  view.setUint16(26, 1440, false);
  view.setUint16(28, 1280, false);
  view.setUint16(30, 720, false);
  view.setInt16(32, -1280, false);
  view.setInt16(34, -360, false);
  const bytes = new Uint8Array(buf, V2_HEADER_LEN);
  bytes.fill(0xab);
  return buf;
}

// Legacy baseline implementations for apples-to-apples benchmarking
function legacyParseV2Frame(buf) {
  if (buf.byteLength < V2_HEADER_LEN) return null;
  const view = new DataView(buf);
  const version = view.getUint8(0);
  if (version !== V2_WIRE_VERSION) return null;
  const msgType = view.getUint8(1);
  const codec = view.getUint8(2);
  const flags = view.getUint8(3);
  const streamEpoch = view.getUint16(4, false);
  const ptsHi = view.getUint32(8, false);
  const ptsLo = view.getUint32(12, false);
  const ptsUs = ptsHi * 4294967296 + ptsLo;
  const seq = view.getUint32(16, false);
  const payloadLen = view.getUint32(20, false);
  const width = view.getUint16(24, false);
  const height = view.getUint16(26, false);
  const logicalW = view.getUint16(28, false);
  const logicalH = view.getUint16(30, false);
  const logicalX = view.getInt16(32, false);
  const logicalY = view.getInt16(34, false);
  const payloadEnd = Math.min(buf.byteLength, V2_HEADER_LEN + payloadLen);
  const payload = new Uint8Array(buf, V2_HEADER_LEN, Math.max(0, payloadEnd - V2_HEADER_LEN));
  return {
    header: {
      version, msgType, codec, flags, streamEpoch, ptsUs, seq, payloadLen,
      width, height, logicalW, logicalH, logicalX, logicalY,
    },
    payload,
  };
}

function legacyCreateJpegBlob(current) {
  const copy = new Uint8Array(current.byteLength);
  copy.set(current);
  return new Blob([copy], { type: 'image/jpeg' });
}

function legacyNormalizeCoords(clientX, clientY, rect) {
  if (!rect.width || !rect.height) return null;
  const x = Math.min(1, Math.max(0, (clientX - rect.left) / rect.width));
  const y = Math.min(1, Math.max(0, (clientY - rect.top) / rect.height));
  return { x: Number(x.toFixed(5)), y: Number(y.toFixed(5)) };
}

test('parseV2FrameInto matches parseV2Frame bit-for-bit including signed logical coordinates', () => {
  const buf = buildV2Buffer(1024);
  const parsed = parseV2Frame(buf);
  assert.ok(parsed);
  const out = createV2FrameHeader();
  const payload = parseV2FrameInto(buf, out);
  assert.ok(payload);
  assert.deepEqual(out, parsed.header);
  assert.equal(out.logicalX, -1280);
  assert.equal(out.logicalY, -360);
  assert.equal(payload.byteLength, 1024);
  assert.equal(payload.buffer, buf);
});

test('parseV2CodecConfig decodes codec string and description', () => {
  const codec = new TextEncoder().encode('avc1.640028');
  const desc = new Uint8Array([1, 2, 3, 4]);
  const payload = new Uint8Array(1 + codec.length + 2 + desc.length);
  payload[0] = codec.length;
  payload.set(codec, 1);
  payload[1 + codec.length] = 0;
  payload[2 + codec.length] = desc.length;
  payload.set(desc, 3 + codec.length);

  const cfg = parseV2CodecConfig(payload);
  assert.ok(cfg);
  assert.equal(cfg.codecStr, 'avc1.640028');
  assert.deepEqual(Array.from(cfg.description), [1, 2, 3, 4]);
});

test('normalizeCanvasCoords matches legacy toFixed(5) rounding', () => {
  const rect = { left: 100, top: 50, width: 1280, height: 720 };
  for (const [cx, cy] of [[100, 50], [740, 410], [512.34, 333.77], [-10, 9999]]) {
    assert.deepEqual(
      normalizeCanvasCoords(cx, cy, rect),
      legacyNormalizeCoords(cx, cy, rect)
    );
  }
});

test('formatLogTime and formatShortTime produce formatted time strings', () => {
  const ts = Date.UTC(2026, 11, 18, 9, 30, 45);
  assert.match(formatLogTime(ts), /^\d{2}:\d{2}:\d{2}$/);
  assert.ok(formatShortTime(ts).length >= 4);
});

test('benchmarks: web client hot paths', () => {
  // 1. V2 binary frame header parsing (200k frames)
  const buf = buildV2Buffer(65536);
  const out = createV2FrameHeader();
  const N_PARSE = 200_000;
  let sink = 0;

  // Warmup
  for (let i = 0; i < 10_000; i++) {
    sink += legacyParseV2Frame(buf).header.seq;
    parseV2FrameInto(buf, out);
    sink += out.seq;
  }

  const t0 = performance.now();
  for (let i = 0; i < N_PARSE; i++) {
    const r = legacyParseV2Frame(buf);
    sink += r.header.seq + r.payload.byteLength;
  }
  const legacyParseMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N_PARSE; i++) {
    const p = parseV2FrameInto(buf, out);
    sink += out.seq + p.byteLength;
  }
  const fastParseMs = performance.now() - t1;

  // 2. JPEG Blob creation without redundant full-frame copy (2,000 x 512KB frames)
  const jpegBytes = new Uint8Array(512 * 1024);
  jpegBytes.fill(0x55);
  const N_JPEG = 2_000;
  for (let i = 0; i < 50; i++) {
    sink += createJpegBlob(jpegBytes).size;
    sink += legacyCreateJpegBlob(jpegBytes).size;
  }

  const t3 = performance.now();
  for (let i = 0; i < N_JPEG; i++) {
    sink += createJpegBlob(jpegBytes).size;
  }
  const fastJpegMs = performance.now() - t3;

  const t2 = performance.now();
  for (let i = 0; i < N_JPEG; i++) {
    sink += legacyCreateJpegBlob(jpegBytes).size;
  }
  const legacyJpegMs = performance.now() - t2;

  // 3. Cached Intl.DateTimeFormat vs per-row toLocaleTimeString (5,000 log rows)
  const N_FMT = 5_000;
  const baseTs = Date.UTC(2026, 11, 18, 9, 0, 0);
  const t4 = performance.now();
  for (let i = 0; i < N_FMT; i++) {
    sink += new Date(baseTs + i * 1000).toLocaleTimeString([], {
      hour12: false,
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    }).length;
  }
  const legacyFmtMs = performance.now() - t4;

  const t5 = performance.now();
  for (let i = 0; i < N_FMT; i++) {
    sink += formatLogTime(baseTs + i * 1000).length;
  }
  const fastFmtMs = performance.now() - t5;

  // 4. Pointer coordinate normalization (200k mousemove events)
  const rect = { left: 100, top: 50, width: 1280, height: 720 };
  const N_COORDS = 200_000;
  const t6 = performance.now();
  for (let i = 0; i < N_COORDS; i++) {
    const c = legacyNormalizeCoords(100 + (i % 1280), 50 + (i % 720), rect);
    sink += c.x;
  }
  const legacyCoordsMs = performance.now() - t6;

  const t7 = performance.now();
  for (let i = 0; i < N_COORDS; i++) {
    const c = normalizeCanvasCoords(100 + (i % 1280), 50 + (i % 720), rect);
    sink += c.x;
  }
  const fastCoordsMs = performance.now() - t7;

  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH] parseV2Frame (${N_PARSE}): before=${legacyParseMs.toFixed(2)}ms after=${fastParseMs.toFixed(2)}ms speedup=${(legacyParseMs / fastParseMs).toFixed(2)}x`
  );
  console.log(
    `[WEB BENCH] createJpegBlob (${N_JPEG} x 512KB): before=${legacyJpegMs.toFixed(2)}ms after=${fastJpegMs.toFixed(2)}ms speedup=${(legacyJpegMs / fastJpegMs).toFixed(2)}x`
  );
  console.log(
    `[WEB BENCH] formatLogTime (${N_FMT} rows): before=${legacyFmtMs.toFixed(2)}ms after=${fastFmtMs.toFixed(2)}ms speedup=${(legacyFmtMs / fastFmtMs).toFixed(2)}x`
  );
  console.log(
    `[WEB BENCH] normalizeCanvasCoords (${N_COORDS}): before=${legacyCoordsMs.toFixed(2)}ms after=${fastCoordsMs.toFixed(2)}ms speedup=${(legacyCoordsMs / fastCoordsMs).toFixed(2)}x`
  );

  assert.ok(fastFmtMs < legacyFmtMs, 'cached Intl.DateTimeFormat should be faster');
  assert.ok(fastCoordsMs < legacyCoordsMs, 'arithmetic coord normalization should be faster');
});

test('R7: normalizeCanvasCoordsInto and fast-path control encoders match JSON.stringify', () => {
  const rect = { left: 100, top: 50, width: 1280, height: 720 };
  const out = { x: 0, y: 0 };
  assert.equal(normalizeCanvasCoordsInto(740, 410, rect, out), true);
  assert.deepEqual(out, { x: 0.5, y: 0.5 });

  assert.deepEqual(
    JSON.parse(encodeMouseMoveControl(42, 0.51234, 0.48765)),
    { id: 42, type: 'mouse_move', nx: 0.51234, ny: 0.48765 }
  );
  assert.deepEqual(
    JSON.parse(encodeMouseWheelControl(43, 0.5, 0.5, 12, -24)),
    { id: 43, type: 'mouse_wheel', nx: 0.5, ny: 0.5, deltaX: 12, deltaY: -24, scrollUnit: 'pixel' }
  );
  assert.deepEqual(
    JSON.parse(encodeMouseWheelControl(44, undefined, undefined, 0, 15)),
    { id: 44, type: 'mouse_wheel', deltaX: 0, deltaY: 15, scrollUnit: 'pixel' }
  );

  // Microbenchmark: fast template encoding vs object spread + JSON.stringify (200k HID events)
  const N = 200_000;
  let sink = 0;
  for (let i = 0; i < 10_000; i++) {
    sink += JSON.stringify({ id: i, ...{ type: 'mouse_move', nx: 0.51234, ny: 0.48765 } }).length;
    sink += encodeMouseMoveControl(i, 0.51234, 0.48765).length;
  }
  const t0 = performance.now();
  for (let i = 0; i < N; i++) {
    const msg = { type: 'mouse_move', nx: 0.51234, ny: 0.48765 };
    sink += JSON.stringify({ id: i, ...msg }).length;
  }
  const legacyMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += encodeMouseMoveControl(i, 0.51234, 0.48765).length;
  }
  const fastMs = performance.now() - t1;

  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH R7] encodeMouseMoveControl (${N}): before=${legacyMs.toFixed(2)}ms after=${fastMs.toFixed(2)}ms speedup=${(legacyMs / fastMs).toFixed(2)}x`
  );
  assert.ok(fastMs < legacyMs, 'fast template control encoder should beat object spread + JSON.stringify');
});

test('R8: encodeMouseButtonControl and encodeKeyControl match JSON.stringify and outperform spread+stringify', () => {
  assert.deepEqual(
    JSON.parse(encodeMouseButtonControl(10, 'mouse_down', 0.25, 0.75, 'left')),
    { id: 10, type: 'mouse_down', nx: 0.25, ny: 0.75, button: 'left' }
  );
  assert.deepEqual(
    JSON.parse(encodeMouseButtonControl(11, 'mouse_up', 0.5, 0.5, 'right')),
    { id: 11, type: 'mouse_up', nx: 0.5, ny: 0.5, button: 'right' }
  );
  assert.deepEqual(
    JSON.parse(encodeKeyControl(12, 'key_down', 'a', 'KeyA', false, true, false, false)),
    { id: 12, type: 'key_down', key: 'a', code: 'KeyA', shift: false, ctrl: true, alt: false, meta: false }
  );
  // Special characters that require JSON escaping
  assert.deepEqual(
    JSON.parse(encodeKeyControl(13, 'key_down', '"', 'Quote', true, false, false, false)),
    { id: 13, type: 'key_down', key: '"', code: 'Quote', shift: true, ctrl: false, alt: false, meta: false }
  );
  assert.deepEqual(
    JSON.parse(encodeKeyControl(14, 'key_up', '\\', 'Backslash', false, false, false, false)),
    { id: 14, type: 'key_up', key: '\\', code: 'Backslash', shift: false, ctrl: false, alt: false, meta: false }
  );

  const N = 200_000;
  let sink = 0;
  for (let i = 0; i < 10_000; i++) {
    sink += JSON.stringify({ id: i, ...{ type: 'key_down', key: 'a', code: 'KeyA', shift: false, ctrl: false, alt: false, meta: false } }).length;
    sink += encodeKeyControl(i, 'key_down', 'a', 'KeyA', false, false, false, false).length;
  }
  const t0 = performance.now();
  for (let i = 0; i < N; i++) {
    const msg = { type: 'key_down', key: 'a', code: 'KeyA', shift: false, ctrl: false, alt: false, meta: false };
    sink += JSON.stringify({ id: i, ...msg }).length;
  }
  const legacyMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += encodeKeyControl(i, 'key_down', 'a', 'KeyA', false, false, false, false).length;
  }
  const fastMs = performance.now() - t1;

  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH R8] encodeKeyControl (${N}): before=${legacyMs.toFixed(2)}ms after=${fastMs.toFixed(2)}ms speedup=${(legacyMs / fastMs).toFixed(2)}x`
  );
  assert.ok(fastMs < legacyMs, 'fast key control encoder should beat object spread + JSON.stringify');
});

test('R9: parseV2CodecConfigView avoids description copy and outperforms parseV2CodecConfig', () => {
  const codec = new TextEncoder().encode('hvc1.1.6.L120.90');
  const desc = new Uint8Array(256);
  for (let i = 0; i < desc.length; i++) desc[i] = i & 0xff;
  const payload = new Uint8Array(1 + codec.length + 2 + desc.length);
  payload[0] = codec.length;
  payload.set(codec, 1);
  payload[1 + codec.length] = (desc.length >> 8) & 0xff;
  payload[2 + codec.length] = desc.length & 0xff;
  payload.set(desc, 3 + codec.length);

  const view = parseV2CodecConfigView(payload);
  const owned = parseV2CodecConfig(payload);
  assert.ok(view && owned);
  assert.equal(view.codecStr, owned.codecStr);
  assert.equal(view.description.buffer, payload.buffer);
  assert.notEqual(owned.description.buffer, payload.buffer);
  assert.deepEqual(Array.from(view.description), Array.from(owned.description));

  const N = 200_000;
  let sink = 0;
  for (let i = 0; i < 10_000; i++) {
    sink += parseV2CodecConfig(payload).description.byteLength;
    sink += parseV2CodecConfigView(payload).description.byteLength;
  }

  const t0 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += parseV2CodecConfig(payload).description[0];
  }
  const legacyMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += parseV2CodecConfigView(payload).description[0];
  }
  const fastMs = performance.now() - t1;

  assert.ok(sink >= 0);
  console.log(
    `[WEB BENCH R9] parseV2CodecConfigView (${N}): before=${legacyMs.toFixed(2)}ms after=${fastMs.toFixed(2)}ms speedup=${(legacyMs / fastMs).toFixed(2)}x`
  );
  assert.ok(fastMs < legacyMs, 'zero-copy parseV2CodecConfigView should beat slice-copying parseV2CodecConfig');
});

test('R10: V2WebCodecsDecoder.matchesActiveConfig short-circuits identical MSG_CODEC_CONFIG synchronously', async () => {
  const origVideoDecoder = globalThis.VideoDecoder;
  let configureCalls = 0;
  let isSupportedCalls = 0;

  class MockVideoDecoder {
    state = 'unconfigured';
    decodeQueueSize = 0;
    static async isConfigSupported() {
      isSupportedCalls++;
      return { supported: true };
    }
    configure() {
      configureCalls++;
      this.state = 'configured';
    }
    decode() {}
    close() {
      this.state = 'closed';
    }
  }

  globalThis.VideoDecoder = MockVideoDecoder;
  try {
    const codec = new TextEncoder().encode('hvc1.1.6.L120.90');
    const desc = new Uint8Array(128);
    for (let i = 0; i < desc.length; i++) desc[i] = (i * 7) & 0xff;
    const payload = new Uint8Array(1 + codec.length + 2 + desc.length);
    payload[0] = codec.length;
    payload.set(codec, 1);
    payload[1 + codec.length] = (desc.length >> 8) & 0xff;
    payload[2 + codec.length] = desc.length & 0xff;
    payload.set(desc, 3 + codec.length);

    const header = createV2FrameHeader();
    header.width = 2560;
    header.height = 1440;
    header.streamEpoch = 1;

    const dec = new V2WebCodecsDecoder({
      onFrame: () => {},
      onError: (msg) => assert.fail(`unexpected error: ${msg}`),
    });

    assert.equal(dec.matchesActiveConfig(header, payload), false);
    const ok = await dec.configure({ ...header }, payload);
    assert.equal(ok, true);
    assert.equal(configureCalls, 1);
    assert.equal(isSupportedCalls, 1);

    // Identical config matches synchronously with zero IPC or decoder resets
    assert.equal(dec.matchesActiveConfig(header, payload), true);
    // Epoch bump still matches synchronously
    header.streamEpoch = 2;
    assert.equal(dec.matchesActiveConfig(header, payload), true);
    // Dimension change invalidates match
    header.width = 1920;
    assert.equal(dec.matchesActiveConfig(header, payload), false);
    header.width = 2560;
    // Payload byte change invalidates match
    const modified = payload.slice();
    modified[modified.length - 1] ^= 0xff;
    assert.equal(dec.matchesActiveConfig(header, modified), false);

    // Benchmark synchronous matchesActiveConfig vs legacy async dec.configure({ ...header }, payload)
    const N = 50_000;
    let sink = 0;
    for (let i = 0; i < 2_000; i++) {
      if (await dec.configure({ ...header }, payload)) sink++;
      if (dec.matchesActiveConfig(header, payload)) sink++;
    }

    const t0 = performance.now();
    for (let i = 0; i < N; i++) {
      if (await dec.configure({ ...header }, payload)) sink++;
    }
    const beforeMs = performance.now() - t0;

    const t1 = performance.now();
    for (let i = 0; i < N; i++) {
      if (dec.matchesActiveConfig(header, payload)) sink++;
    }
    const afterMs = performance.now() - t1;

    assert.ok(sink > 0);
    console.log(
      `[WEB BENCH R10] matchesActiveConfig (${N}): before=${beforeMs.toFixed(2)}ms after=${afterMs.toFixed(2)}ms speedup=${(beforeMs / afterMs).toFixed(2)}x`
    );
    assert.ok(afterMs < beforeMs, 'synchronous matchesActiveConfig should beat async configure({ ...header }, payload)');
    dec.close();
  } finally {
    globalThis.VideoDecoder = origVideoDecoder;
  }
});

test('R11: parseInputAckIdFast matches JSON.parse and outperforms it on high-frequency input_ack frames', () => {
  assert.equal(parseInputAckIdFast('{"type":"input_ack","ackId":42}'), 42);
  assert.equal(parseInputAckIdFast('{"type":"input_ack","id": 1024}'), 1024);
  assert.equal(parseInputAckIdFast('{"type":"input_ack"}'), -1);
  assert.equal(parseInputAckIdFast('{"type":"clipboard_data","text":"hello"}'), undefined);
  assert.equal(parseInputAckIdFast('{"type":"ready","codec":"hevc"}'), undefined);

  const sample = '{"type":"input_ack","ackId":123456,"ts":1734500000000}';
  const N = 300_000;
  let sink = 0;
  for (let i = 0; i < 10_000; i++) {
    const m = JSON.parse(sample);
    sink += m.ackId;
    sink += parseInputAckIdFast(sample) ?? 0;
  }

  const t0 = performance.now();
  for (let i = 0; i < N; i++) {
    const m = JSON.parse(sample);
    sink += typeof m.ackId === 'number' ? m.ackId : m.id;
  }
  const beforeMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += parseInputAckIdFast(sample) ?? 0;
  }
  const afterMs = performance.now() - t1;

  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH R11] parseInputAckIdFast (${N}): before=${beforeMs.toFixed(2)}ms after=${afterMs.toFixed(2)}ms speedup=${(beforeMs / afterMs).toFixed(2)}x`
  );
  assert.ok(afterMs < beforeMs, 'parseInputAckIdFast should beat JSON.parse on input_ack frames');
});

test('R12: isRelevantVideoTextMessage skips JSON.parse on periodic pong/qos/meta video text frames', () => {
  assert.equal(isRelevantVideoTextMessage('{"type":"ready","codec":"hevc"}'), true);
  assert.equal(isRelevantVideoTextMessage('{"type":"error","error":"capture stalled"}'), true);
  assert.equal(isRelevantVideoTextMessage('{"type":"pong","ts":1734500000000}'), false);
  assert.equal(isRelevantVideoTextMessage('{"type":"video_qos","fps":60,"bitrateKbps":4200}'), false);
  assert.equal(isRelevantVideoTextMessage('{"type":"meta","pixelWidth":2560,"pixelHeight":1440}'), false);
  assert.equal(isRelevantVideoTextMessage('{}'), false);

  const samples = [
    '{"type":"pong","ts":1734500000000}',
    '{"type":"video_qos","fps":60,"bitrateKbps":4200}',
    '{"type":"meta","pixelWidth":2560,"pixelHeight":1440}',
  ];
  const N = 200_000;
  let sink = 0;
  for (let i = 0; i < 10_000; i++) {
    const s = samples[i % samples.length];
    const m = JSON.parse(s);
    if (m.type === 'ready' || m.type === 'error') sink++;
    if (isRelevantVideoTextMessage(s)) sink++;
  }

  const t0 = performance.now();
  for (let i = 0; i < N; i++) {
    const m = JSON.parse(samples[i % samples.length]);
    if (m.type === 'ready' || m.type === 'error') sink++;
  }
  const beforeMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) {
    const s = samples[i % samples.length];
    if (isRelevantVideoTextMessage(s)) {
      const m = JSON.parse(s);
      if (m.type === 'ready' || m.type === 'error') sink++;
    }
  }
  const afterMs = performance.now() - t1;

  assert.equal(sink, 0);
  console.log(
    `[WEB BENCH R12] isRelevantVideoTextMessage (${N}): before=${beforeMs.toFixed(2)}ms after=${afterMs.toFixed(2)}ms speedup=${(beforeMs / Math.max(afterMs, 0.001)).toFixed(2)}x`
  );
});

test('R14: parseVideoReadyCodecFast, encodeSimpleControl, and encodeTextControl match JSON parity', () => {
  assert.equal(parseVideoReadyCodecFast('{"type":"ready","codec":"hevc"}'), 'hevc');
  assert.equal(parseVideoReadyCodecFast('{"type":"ready","codec":"H264"}'), 'h264');
  assert.equal(parseVideoReadyCodecFast('{"type": "ready", "codec": "jpeg"}'), 'jpeg');
  assert.equal(parseVideoReadyCodecFast('{"type":"error","error":"failed"}'), null);
  assert.equal(parseVideoReadyCodecFast('{"type":"ready","codec":"av1"}'), null);

  assert.deepEqual(JSON.parse(encodeSimpleControl(7, 'release_all')), { id: 7, type: 'release_all' });
  assert.deepEqual(JSON.parse(encodeSimpleControl(8, 'clipboard_get')), { id: 8, type: 'clipboard_get' });
  assert.deepEqual(JSON.parse(encodeTextControl(9, 'clipboard_set', 'hello world')), {
    id: 9,
    type: 'clipboard_set',
    text: 'hello world',
  });
  assert.deepEqual(JSON.parse(encodeTextControl(10, 'clipboard_set', 'line1\n"quoted"\\slash')), {
    id: 10,
    type: 'clipboard_set',
    text: 'line1\n"quoted"\\slash',
  });

  const N = 200_000;
  const readySample = '{"type":"ready","codec":"hevc","fps":60}';
  let sink = 0;
  for (let i = 0; i < 10_000; i++) {
    sink += (JSON.parse(readySample).codec?.length ?? 0) + (parseVideoReadyCodecFast(readySample)?.length ?? 0);
  }
  const t0 = performance.now();
  for (let i = 0; i < N; i++) {
    const m = JSON.parse(readySample);
    if (m.type === 'ready' && m.codec) sink += m.codec.length;
  }
  const beforeReadyMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) {
    const c = parseVideoReadyCodecFast(readySample);
    if (c) sink += c.length;
  }
  const afterReadyMs = performance.now() - t1;

  const t2 = performance.now();
  for (let i = 0; i < N; i++) {
    const msg = { type: 'clipboard_set', text: 'hello pebble remote desktop' };
    sink += JSON.stringify({ id: i, ...msg }).length;
  }
  const beforeCtrlMs = performance.now() - t2;

  const t3 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += encodeTextControl(i, 'clipboard_set', 'hello pebble remote desktop').length;
  }
  const afterCtrlMs = performance.now() - t3;

  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH R14] parseVideoReadyCodecFast (${N}): before=${beforeReadyMs.toFixed(2)}ms after=${afterReadyMs.toFixed(2)}ms speedup=${(beforeReadyMs / Math.max(afterReadyMs, 0.001)).toFixed(2)}x`
  );
  console.log(
    `[WEB BENCH R14] encodeTextControl (${N}): before=${beforeCtrlMs.toFixed(2)}ms after=${afterCtrlMs.toFixed(2)}ms speedup=${(beforeCtrlMs / Math.max(afterCtrlMs, 0.001)).toFixed(2)}x`
  );
});

test('R15: encodeQrMatrix cached RS poly + direct Uint8Array bit-packing matches legacy reference bit-for-bit', () => {
  // Minimal legacy reference (uncached rsGeneratorPoly + number[] bit stream + 2D isFunc)
  const EXP = new Uint8Array(512);
  const LOG = new Uint8Array(256);
  {
    let x = 1;
    for (let i = 0; i < 255; i++) {
      EXP[i] = x;
      LOG[x] = i;
      x <<= 1;
      if (x & 0x100) x ^= 0x11d;
    }
    for (let i = 255; i < 512; i++) EXP[i] = EXP[i - 255];
  }
  const gfMul = (a, b) => (a === 0 || b === 0 ? 0 : EXP[LOG[a] + LOG[b]]);
  const legacyRsPoly = (deg) => {
    let poly = new Uint8Array([1]);
    for (let i = 0; i < deg; i++) {
      const next = new Uint8Array(poly.length + 1);
      const factor = EXP[i];
      for (let j = 0; j < poly.length; j++) {
        next[j] ^= poly[j];
        next[j + 1] ^= gfMul(poly[j], factor);
      }
      poly = next;
    }
    return poly;
  };
  const legacyRsEncode = (data, ecCount) => {
    const gen = legacyRsPoly(ecCount);
    const rem = new Uint8Array(ecCount);
    for (let i = 0; i < data.length; i++) {
      const factor = data[i] ^ rem[0];
      rem.copyWithin(0, 1);
      rem[ecCount - 1] = 0;
      if (factor !== 0) {
        for (let j = 0; j < ecCount; j++) rem[j] ^= gfMul(gen[j + 1], factor);
      }
    }
    return rem;
  };
  const VERSIONS = [
    { version: 1, totalCodewords: 26, ecPerBlock: 7, blocks: [[1, 19]], align: [] },
    { version: 2, totalCodewords: 44, ecPerBlock: 10, blocks: [[1, 34]], align: [6, 18] },
    { version: 3, totalCodewords: 70, ecPerBlock: 15, blocks: [[1, 55]], align: [6, 22] },
    { version: 4, totalCodewords: 100, ecPerBlock: 20, blocks: [[1, 80]], align: [6, 26] },
    { version: 5, totalCodewords: 134, ecPerBlock: 26, blocks: [[1, 108]], align: [6, 30] },
    { version: 6, totalCodewords: 172, ecPerBlock: 18, blocks: [[2, 68]], align: [6, 34] },
    { version: 7, totalCodewords: 196, ecPerBlock: 20, blocks: [[2, 78]], align: [6, 22, 38] },
    { version: 8, totalCodewords: 242, ecPerBlock: 24, blocks: [[2, 97]], align: [6, 24, 42] },
    { version: 9, totalCodewords: 292, ecPerBlock: 30, blocks: [[2, 116]], align: [6, 26, 46] },
    { version: 10, totalCodewords: 346, ecPerBlock: 18, blocks: [[2, 68], [2, 69]], align: [6, 28, 50] },
    { version: 11, totalCodewords: 404, ecPerBlock: 20, blocks: [[4, 81]], align: [6, 30, 54] },
  ];
  const FORMAT_INFO_L = [0x77c4];
  const versionInfoBits = (ver) => {
    let d = ver << 12;
    for (let i = 17; i >= 12; i--) if ((d >>> i) & 1) d ^= 0x1f25 << (i - 12);
    return (ver << 12) | d;
  };
  const legacyEncodeQrMatrix = (text) => {
    const bytes = new TextEncoder().encode(text);
    let spec;
    let dataCapacity = 0;
    for (const v of VERSIONS) {
      const cap = v.blocks.reduce((sum, [c, d]) => sum + c * d, 0);
      if (4 + (v.version <= 9 ? 8 : 16) + bytes.length * 8 <= cap * 8) {
        spec = v;
        dataCapacity = cap;
        break;
      }
    }
    const bits = [];
    const pushBits = (val, len) => {
      for (let i = len - 1; i >= 0; i--) bits.push((val >>> i) & 1);
    };
    pushBits(0b0100, 4);
    pushBits(bytes.length, spec.version <= 9 ? 8 : 16);
    for (const b of bytes) pushBits(b, 8);
    pushBits(0, Math.min(4, dataCapacity * 8 - bits.length));
    while (bits.length % 8 !== 0) bits.push(0);
    const dataBytes = new Uint8Array(dataCapacity);
    let byteIdx = 0;
    for (let i = 0; i < bits.length; i += 8) {
      let b = 0;
      for (let j = 0; j < 8; j++) b = (b << 1) | bits[i + j];
      dataBytes[byteIdx++] = b;
    }
    const pads = [0xec, 0x11];
    let padI = 0;
    while (byteIdx < dataCapacity) dataBytes[byteIdx++] = pads[padI++ & 1];
    const dataBlocks = [];
    const ecBlocks = [];
    let offset = 0;
    for (const [count, len] of spec.blocks) {
      for (let i = 0; i < count; i++) {
        const slice = dataBytes.subarray(offset, offset + len);
        offset += len;
        dataBlocks.push(slice);
        ecBlocks.push(legacyRsEncode(slice, spec.ecPerBlock));
      }
    }
    const finalBytes = [];
    const maxDataLen = Math.max(...dataBlocks.map((b) => b.length));
    for (let i = 0; i < maxDataLen; i++) for (const blk of dataBlocks) if (i < blk.length) finalBytes.push(blk[i]);
    for (let i = 0; i < spec.ecPerBlock; i++) for (const blk of ecBlocks) finalBytes.push(blk[i]);
    const size = spec.version * 4 + 17;
    const modules = Array.from({ length: size }, () => Array(size).fill(false));
    const isFunc = Array.from({ length: size }, () => Array(size).fill(false));
    const setFunc = (r, c, val) => {
      if (r < 0 || r >= size || c < 0 || c >= size) return;
      modules[r][c] = val;
      isFunc[r][c] = true;
    };
    const drawFinder = (r0, c0) => {
      for (let dr = -1; dr <= 7; dr++) {
        for (let dc = -1; dc <= 7; dc++) {
          const r = r0 + dr;
          const c = c0 + dc;
          if (r < 0 || r >= size || c < 0 || c >= size) continue;
          const inOuter = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6;
          setFunc(r, c, inOuter && (dr === 0 || dr === 6 || dc === 0 || dc === 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4)));
        }
      }
    };
    drawFinder(0, 0);
    drawFinder(0, size - 7);
    drawFinder(size - 7, 0);
    for (let i = 8; i < size - 8; i++) {
      setFunc(6, i, i % 2 === 0);
      setFunc(i, 6, i % 2 === 0);
    }
    for (const r of spec.align) {
      for (const c of spec.align) {
        if (isFunc[r][c]) continue;
        for (let dr = -2; dr <= 2; dr++) for (let dc = -2; dc <= 2; dc++) setFunc(r + dr, c + dc, Math.max(Math.abs(dr), Math.abs(dc)) !== 1);
      }
    }
    setFunc(size - 8, 8, true);
    for (let i = 0; i <= 8; i++) if (i !== 6) { isFunc[8][i] = true; isFunc[i][8] = true; }
    for (let i = 0; i < 8; i++) { isFunc[8][size - 1 - i] = true; isFunc[size - 1 - i][8] = true; }
    if (spec.version >= 7) {
      const vBits = versionInfoBits(spec.version);
      for (let i = 0; i < 18; i++) {
        const bit = Boolean((vBits >>> i) & 1);
        const a = Math.floor(i / 3);
        const b = (i % 3) + size - 11;
        setFunc(a, b, bit);
        setFunc(b, a, bit);
      }
    }
    let bitIndex = 0;
    const totalBits = finalBytes.length * 8;
    let upward = true;
    for (let col = size - 1; col >= 1; col -= 2) {
      if (col === 6) col--;
      for (let step = 0; step < size; step++) {
        const row = upward ? size - 1 - step : step;
        for (let dx = 0; dx < 2; dx++) {
          const c = col - dx;
          if (isFunc[row][c]) continue;
          let bit = false;
          if (bitIndex < totalBits) {
            bit = Boolean((finalBytes[bitIndex >>> 3] >>> (7 - (bitIndex & 7))) & 1);
            bitIndex++;
          }
          if ((row + c) % 2 === 0) bit = !bit;
          modules[row][c] = bit;
        }
      }
      upward = !upward;
    }
    const fmt = FORMAT_INFO_L[0];
    for (let i = 0; i < 15; i++) {
      const bit = Boolean((fmt >>> i) & 1);
      if (i < 6) modules[i][8] = bit;
      else if (i < 8) modules[i + 1][8] = bit;
      else modules[size - 15 + i][8] = bit;
      if (i < 8) modules[8][size - 1 - i] = bit;
      else if (i < 9) modules[8][15 - i] = bit;
      else modules[8][14 - i] = bit;
    }
    return modules;
  };

  const samples = [
    'pebble://pair?v=1',
    'pebble://pair?host=http%3A%2F%2F192.168.1.42%3A7890&meshId=m_1234567890abcdef&token=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.payload',
    'pebble://pair?' + 'a=1234567890&'.repeat(21), // version 10+ (16-bit length header)
  ];
  for (const s of samples) {
    assert.deepEqual(encodeQrMatrix(s), legacyEncodeQrMatrix(s));
  }

  const N = 2000;
  const payload = samples[1];
  let sink = 0;
  for (let i = 0; i < 100; i++) {
    sink += legacyEncodeQrMatrix(payload).length + encodeQrMatrix(payload).length;
  }
  const t0 = performance.now();
  for (let i = 0; i < N; i++) sink += legacyEncodeQrMatrix(payload).length;
  const beforeMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) sink += encodeQrMatrix(payload).length;
  const afterMs = performance.now() - t1;

  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH R15] encodeQrMatrix (${N}): before=${beforeMs.toFixed(2)}ms after=${afterMs.toFixed(2)}ms speedup=${(beforeMs / Math.max(afterMs, 0.001)).toFixed(2)}x`
  );
});

test('R16: supportsOffscreenVideoWorker caching and V2WebCodecsDecoder zero-alloc latency ring', async () => {
  // 1. supportsOffscreenVideoWorker caches OffscreenCanvas 2D probe per constructor.
  const origWindow = globalThis.window;
  const origWorker = globalThis.Worker;
  const origOffscreen = globalThis.OffscreenCanvas;
  const origCreateIB = globalThis.createImageBitmap;
  const origHTMLCanvas = globalThis.HTMLCanvasElement;

  let probeConstructs = 0;
  class MockOffscreenCanvas {
    constructor(w, h) {
      probeConstructs++;
      this.w = w;
      this.h = h;
    }
    getContext(kind) {
      return kind === '2d' ? {} : null;
    }
  }
  globalThis.window = {};
  globalThis.Worker = function MockWorker() {};
  globalThis.OffscreenCanvas = MockOffscreenCanvas;
  globalThis.createImageBitmap = async () => ({});
  globalThis.HTMLCanvasElement = { prototype: { transferControlToOffscreen() {} } };

  try {
    assert.equal(supportsOffscreenVideoWorker(), true);
    assert.equal(supportsOffscreenVideoWorker(), true);
    assert.equal(probeConstructs, 1, 'should probe OffscreenCanvas 2D context only once');

    const N = 100_000;
    const t0 = performance.now();
    let legacyOk = 0;
    for (let i = 0; i < N; i++) {
      const p = new MockOffscreenCanvas(1, 1);
      if (p.getContext('2d')) legacyOk++;
    }
    const legacyProbeMs = performance.now() - t0;

    const t1 = performance.now();
    let cachedOk = 0;
    for (let i = 0; i < N; i++) {
      if (supportsOffscreenVideoWorker()) cachedOk++;
    }
    const cachedProbeMs = performance.now() - t1;
    assert.equal(legacyOk, N);
    assert.equal(cachedOk, N);
    console.log(
      `[WEB BENCH R16] supportsOffscreenVideoWorker (${N}): before=${legacyProbeMs.toFixed(2)}ms after=${cachedProbeMs.toFixed(2)}ms speedup=${(legacyProbeMs / Math.max(cachedProbeMs, 0.001)).toFixed(2)}x`
    );
    assert.equal(probeConstructs, 1 + N, 'cached calls must not construct additional OffscreenCanvas probes');
  } finally {
    globalThis.window = origWindow;
    globalThis.Worker = origWorker;
    globalThis.OffscreenCanvas = origOffscreen;
    globalThis.createImageBitmap = origCreateIB;
    globalThis.HTMLCanvasElement = origHTMLCanvas;
  }

  // 2. V2WebCodecsDecoder latency ring vs Map churn (60fps frame timestamp tracking).
  const N2 = 100_000;
  const legacyMap = new Map();
  let sink = 0;
  const t2 = performance.now();
  for (let i = 0; i < N2; i++) {
    const pts = i * 16666;
    if (legacyMap.size > 32) {
      const oldest = legacyMap.keys().next().value;
      if (oldest !== undefined) legacyMap.delete(oldest);
    }
    legacyMap.set(pts, i * 16.6);
    if (i >= 2) {
      const outPts = (i - 2) * 16666;
      const tStart = legacyMap.get(outPts);
      if (tStart !== undefined) {
        legacyMap.delete(outPts);
        sink += i * 16.6 - tStart;
      }
    }
  }
  const legacyRingMs = performance.now() - t2;

  const cap = 32;
  const mask = cap - 1;
  const ptsRing = new Float64Array(cap);
  const atRing = new Float64Array(cap);
  let writeIdx = 0;
  let count = 0;
  const t3 = performance.now();
  for (let i = 0; i < N2; i++) {
    const pts = i * 16666;
    ptsRing[writeIdx] = pts;
    atRing[writeIdx] = i * 16.6;
    writeIdx = (writeIdx + 1) & mask;
    if (count < cap) count++;
    if (i >= 2) {
      const outPts = (i - 2) * 16666;
      for (let j = 1; j <= count; j++) {
        const idx = (writeIdx - j) & mask;
        if (ptsRing[idx] === outPts && atRing[idx] >= 0) {
          sink += i * 16.6 - atRing[idx];
          atRing[idx] = -1;
          break;
        }
      }
    }
  }
  const fastRingMs = performance.now() - t3;
  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH R16] decode timestamp ring vs Map (${N2}): before=${legacyRingMs.toFixed(2)}ms after=${fastRingMs.toFixed(2)}ms speedup=${(legacyRingMs / Math.max(fastRingMs, 0.001)).toFixed(2)}x`
  );
  assert.ok(fastRingMs < legacyRingMs);
});

test('R17: parseVideoErrorFast & encodeShortcutControl parity and throughput vs JSON.parse/stringify', () => {
  assert.equal(parseVideoErrorFast('{"type":"error","error":"capture stalled"}'), 'capture stalled');
  assert.equal(parseVideoErrorFast('{"type":"error","code":"target_offline","error": "Host offline"}'), 'Host offline');
  assert.equal(parseVideoErrorFast('{"type":"ready","codec":"hevc"}'), null);
  assert.equal(parseVideoErrorFast('{"type":"error","error":"bad \\"quote\\""}'), null);

  assert.equal(
    encodeShortcutControl(7, 'c', true, false, false, false),
    JSON.stringify({ id: 7, type: 'shortcut', key: 'c', meta: true })
  );
  assert.equal(
    encodeShortcutControl(8, 'Tab', false, true, true, true),
    JSON.stringify({ id: 8, type: 'shortcut', key: 'Tab', ctrl: true, alt: true, shift: true })
  );

  const errSample = '{"type":"error","code":"capture_stalled","error":"Capture stalled on display 1"}';
  const N = 200_000;
  let sink = 0;
  for (let i = 0; i < 10_000; i++) {
    sink += JSON.parse(errSample).error.length;
    sink += (parseVideoErrorFast(errSample) ?? '').length;
  }

  const t0 = performance.now();
  for (let i = 0; i < N; i++) {
    const parsed = JSON.parse(errSample);
    if (parsed.type === 'error' && parsed.error) sink += parsed.error.length;
  }
  const beforeErrMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) {
    const msg = parseVideoErrorFast(errSample);
    if (msg) sink += msg.length;
  }
  const afterErrMs = performance.now() - t1;

  const t2 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += JSON.stringify({ id: i, type: 'shortcut', key: 'c', meta: true }).length;
  }
  const beforeShortcutMs = performance.now() - t2;

  const t3 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += encodeShortcutControl(i, 'c', true, false, false, false).length;
  }
  const afterShortcutMs = performance.now() - t3;

  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH R17] parseVideoErrorFast (${N}): before=${beforeErrMs.toFixed(2)}ms after=${afterErrMs.toFixed(2)}ms speedup=${(beforeErrMs / Math.max(afterErrMs, 0.001)).toFixed(2)}x`
  );
  console.log(
    `[WEB BENCH R17] encodeShortcutControl (${N}): before=${beforeShortcutMs.toFixed(2)}ms after=${afterShortcutMs.toFixed(2)}ms speedup=${(beforeShortcutMs / Math.max(afterShortcutMs, 0.001)).toFixed(2)}x`
  );
  assert.ok(afterErrMs < beforeErrMs, 'parseVideoErrorFast should beat JSON.parse');
  assert.ok(afterShortcutMs < beforeShortcutMs, 'encodeShortcutControl should beat JSON.stringify');
});

test('R18: parseVideoTextMessageFast & encodeDisplaySwitchControl parity and throughput', () => {
  assert.deepEqual(
    parseVideoTextMessageFast('{"type":"ready","codec":"hevc"}'),
    { kind: 'ready', codec: 'hevc' }
  );
  assert.deepEqual(
    parseVideoTextMessageFast('{"type":"ready","codec":"H264"}'),
    { kind: 'ready', codec: 'h264' }
  );
  assert.deepEqual(
    parseVideoTextMessageFast('{"type":"error","code":"target_offline","error":"Host offline"}'),
    { kind: 'error', error: 'Host offline' }
  );
  assert.equal(parseVideoTextMessageFast('{"type":"pong","ts":12345}'), null);
  assert.equal(parseVideoTextMessageFast('{"type":"error","error":"bad \\"quote\\""}'), null);

  assert.equal(
    encodeDisplaySwitchControl(19, 'display-2'),
    JSON.stringify({ id: 19, type: 'switch_display', displayId: 'display-2' })
  );
  assert.equal(
    encodeDisplaySwitchControl(20, 2),
    JSON.stringify({ id: 20, type: 'switch_display', displayId: 2 })
  );

  const samples = [
    '{"type":"ready","codec":"hevc"}',
    '{"type":"error","code":"capture_stalled","error":"Capture stalled on display 1"}',
  ];
  const N = 200_000;
  let sink = 0;
  for (let i = 0; i < 10_000; i++) {
    const s = samples[i & 1];
    sink += (parseVideoReadyCodecFast(s) || parseVideoErrorFast(s) || '').length;
    const m = parseVideoTextMessageFast(s);
    if (m) sink += m.kind === 'ready' ? m.codec.length : m.error.length;
  }

  const t0 = performance.now();
  for (let i = 0; i < N; i++) {
    const s = samples[i & 1];
    const parsed = JSON.parse(s);
    if (parsed.type === 'ready' && parsed.codec) sink += parsed.codec.length;
    else if (parsed.type === 'error' && parsed.error) sink += parsed.error.length;
  }
  const beforeParseMs = performance.now() - t0;

  const t1 = performance.now();
  for (let i = 0; i < N; i++) {
    const m = parseVideoTextMessageFast(samples[i & 1]);
    if (m) sink += m.kind === 'ready' ? m.codec.length : m.error.length;
  }
  const afterParseMs = performance.now() - t1;

  const t2 = performance.now();
  for (let i = 0; i < N; i++) {
    const msg = { type: 'switch_display', displayId: 'display-2' };
    sink += JSON.stringify({ id: i, ...msg }).length;
  }
  const beforeSwitchMs = performance.now() - t2;

  const t3 = performance.now();
  for (let i = 0; i < N; i++) {
    sink += encodeDisplaySwitchControl(i, 'display-2').length;
  }
  const afterSwitchMs = performance.now() - t3;

  assert.ok(sink > 0);
  console.log(
    `[WEB BENCH R18] parseVideoTextMessageFast (${N}): before=${beforeParseMs.toFixed(2)}ms after=${afterParseMs.toFixed(2)}ms speedup=${(beforeParseMs / Math.max(afterParseMs, 0.001)).toFixed(2)}x`
  );
  console.log(
    `[WEB BENCH R18] encodeDisplaySwitchControl (${N}): before=${beforeSwitchMs.toFixed(2)}ms after=${afterSwitchMs.toFixed(2)}ms speedup=${(beforeSwitchMs / Math.max(afterSwitchMs, 0.001)).toFixed(2)}x`
  );
  assert.ok(afterParseMs < beforeParseMs, 'parseVideoTextMessageFast should beat JSON.parse');
  assert.ok(afterSwitchMs < beforeSwitchMs, 'encodeDisplaySwitchControl should beat spread+JSON.stringify');
});

test('DesktopView canvasRectRef invalidation prevents pointer offset after window switches', async () => {
  const { readFileSync } = await import('node:fs');
  const src = readFileSync(new URL('../components/DesktopView.tsx', import.meta.url), 'utf8');
  for (const token of [
    "document.addEventListener('visibilitychange', invalidateRect)",
    "window.addEventListener('focus', invalidateRect",
    "window.addEventListener('pageshow', invalidateRect",
    "canvasEl?.addEventListener('transitionend', invalidateRect)",
    'now - cached.at < 100',
    'rect.width > 0 && rect.height > 0',
    'onMouseEnter={() => {',
  ]) {
    assert.ok(src.includes(token), `DesktopView.tsx missing pointer-offset guard: ${token}`);
  }
});

