import assert from 'node:assert/strict';
import test from 'node:test';
import {
  DESKTOP_AUDIO_HEADER_SIZE,
  WebDesktopAudioPlayer,
  deinterleavePcm16Into,
  encodeDesktopAudioFrame,
  extractRemoteCursorShape,
  mapRemoteCursorToCss,
  parseDesktopAudioFrame,
} from './desktopAudio.ts';

test('desktopAudio round-trips V2 PCM16LE frame and deinterleaves stereo samples', () => {
  const samples = new Int16Array([16384, -16384, 32767, -32768]);
  const encoded = encodeDesktopAudioFrame({
    channels: 2,
    sampleRate: 48000,
    ptsUs: 1234567890123,
    samples,
  });

  const parsed = parseDesktopAudioFrame(encoded);
  assert.ok(parsed);
  assert.equal(parsed.ver, 2);
  assert.equal(parsed.codec, 1);
  assert.equal(parsed.channels, 2);
  assert.equal(parsed.sampleRate, 48000);
  assert.equal(parsed.ptsUs, 1234567890123);
  assert.equal(parsed.frameCount, 2);
  assert.deepEqual(Array.from(parsed.samples), [16384, -16384, 32767, -32768]);

  const left = new Float32Array(2);
  const right = new Float32Array(2);
  const frames = deinterleavePcm16Into(parsed.samples, 2, [left, right]);
  assert.equal(frames, 2);
  assert.ok(Math.abs(left[0] - 0.5) < 1e-4);
  assert.ok(Math.abs(right[0] + 0.5) < 1e-4);
  assert.ok(Math.abs(right[1] + 1.0) < 1e-4);
});

test('desktopAudio rejects malformed or unsupported headers and handles mono deinterleaving', () => {
  assert.equal(parseDesktopAudioFrame(new Uint8Array(DESKTOP_AUDIO_HEADER_SIZE - 1)), null);

  const valid = encodeDesktopAudioFrame({
    channels: 1,
    sampleRate: 24000,
    ptsUs: 42,
    samples: new Int16Array([8192, -8192]),
  });

  const badVer = new Uint8Array(valid);
  badVer[0] = 1;
  assert.equal(parseDesktopAudioFrame(badVer), null);

  const badCodec = new Uint8Array(valid);
  badCodec[1] = 2;
  assert.equal(parseDesktopAudioFrame(badCodec), null);

  const badCh = new Uint8Array(valid);
  badCh[2] = 0;
  assert.equal(parseDesktopAudioFrame(badCh), null);

  const badRate = new Uint8Array(valid);
  badRate[4] = 0;
  badRate[5] = 0;
  badRate[6] = 0;
  badRate[7] = 100;
  assert.equal(parseDesktopAudioFrame(badRate), null);

  const mono = parseDesktopAudioFrame(valid);
  assert.ok(mono);
  assert.equal(mono.channels, 1);
  assert.equal(mono.frameCount, 2);
  const ch0 = new Float32Array(2);
  assert.equal(deinterleavePcm16Into(mono.samples, 1, [ch0]), 2);
  assert.ok(Math.abs(ch0[0] - 0.25) < 1e-4);
  assert.ok(Math.abs(ch0[1] + 0.25) < 1e-4);
});

test('WebDesktopAudioPlayer schedules frames, handles fallback sampleRate, mute, resume, and close', () => {
  const createdWith = [];
  const startedAt = [];
  const gainEvents = [];
  let resumeCalls = 0;
  let closeCalls = 0;
  let ctxState = 'suspended';
  let fakeNow = 1.0;

  const mockFactory = (opts) => {
    createdWith.push(opts);
    // Simulate a browser rejecting custom 24kHz AudioContext sampleRate on first attempt
    if (opts && opts.sampleRate === 24000) {
      throw new Error('Unsupported sampleRate');
    }
    return {
      get state() {
        return ctxState;
      },
      get currentTime() {
        return fakeNow;
      },
      destination: { kind: 'dest' },
      createGain() {
        return {
          gain: {
            value: 1,
            setValueAtTime(val, when) {
              gainEvents.push({ val, when });
            },
          },
          connect() {},
        };
      },
      createBuffer(channels, length, sampleRate) {
        const data = Array.from({ length: channels }, () => new Float32Array(length));
        return {
          duration: length / sampleRate,
          getChannelData(ch) {
            return data[ch];
          },
        };
      },
      createBufferSource() {
        return {
          buffer: null,
          connect() {},
          start(when) {
            startedAt.push(when);
          },
        };
      },
      async resume() {
        resumeCalls += 1;
        ctxState = 'running';
      },
      async close() {
        closeCalls += 1;
      },
    };
  };

  const player = new WebDesktopAudioPlayer(mockFactory);
  const pkt = encodeDesktopAudioFrame({
    channels: 2,
    sampleRate: 24000,
    ptsUs: 1000,
    samples: new Int16Array(240 * 2), // 10ms @ 24kHz
  });

  assert.equal(player.enqueuePacket(pkt), true);
  assert.equal(createdWith.length, 2); // First with sampleRate: 24000, then fallback without sampleRate
  assert.equal(resumeCalls, 1);
  assert.equal(startedAt.length, 1);
  assert.ok(Math.abs(startedAt[0] - 1.04) < 1e-6);

  // Second packet schedules contiguously
  assert.equal(player.enqueuePacket(pkt), true);
  assert.equal(startedAt.length, 2);
  assert.ok(Math.abs(startedAt[1] - 1.05) < 1e-6);

  // Muting skips scheduling and updates gain
  player.setMuted(true);
  assert.equal(player.isMuted(), true);
  assert.equal(gainEvents.at(-1)?.val, 0);
  assert.equal(player.enqueuePacket(pkt), false);
  assert.equal(startedAt.length, 2);

  // Unmuting resets backlog and resumes scheduling
  player.setMuted(false);
  assert.equal(gainEvents.at(-1)?.val, 1);
  fakeNow = 2.0;
  assert.equal(player.enqueuePacket(pkt), true);
  assert.ok(Math.abs(startedAt[2] - 2.04) < 1e-6);

  // Close prevents further playback and closes AudioContext
  player.close();
  assert.equal(closeCalls, 1);
  assert.equal(player.enqueuePacket(pkt), false);
});

test('mapRemoteCursorToCss maps canonical pebble-kit and alias cursor shapes cleanly', () => {
  // Canonical pebble-kit/desktop/cursor_darwin.m & DesktopCursorShape values
  assert.equal(mapRemoteCursorToCss('default'), 'default');
  assert.equal(mapRemoteCursorToCss('arrow'), 'default');
  assert.equal(mapRemoteCursorToCss('text'), 'text');
  assert.equal(mapRemoteCursorToCss('ibeam'), 'text');
  assert.equal(mapRemoteCursorToCss('pointer'), 'pointer');
  assert.equal(mapRemoteCursorToCss('pointingHand'), 'pointer');
  assert.equal(mapRemoteCursorToCss('grab'), 'grab');
  assert.equal(mapRemoteCursorToCss('grabbing'), 'grabbing');
  assert.equal(mapRemoteCursorToCss('ew-resize'), 'ew-resize');
  assert.equal(mapRemoteCursorToCss('ns-resize'), 'ns-resize');
  assert.equal(mapRemoteCursorToCss('nwse-resize'), 'nwse-resize');
  assert.equal(mapRemoteCursorToCss('nesw-resize'), 'nesw-resize');
  assert.equal(mapRemoteCursorToCss('not-allowed'), 'not-allowed');
  assert.equal(mapRemoteCursorToCss('crosshair'), 'crosshair');
  assert.equal(mapRemoteCursorToCss('hidden'), 'none');
  assert.equal(mapRemoteCursorToCss('none'), 'none');

  // Legacy underscore aliases
  assert.equal(mapRemoteCursorToCss('resize_ew'), 'ew-resize');
  assert.equal(mapRemoteCursorToCss('resize_ns'), 'ns-resize');
  assert.equal(mapRemoteCursorToCss('resize_nwse'), 'nwse-resize');
  assert.equal(mapRemoteCursorToCss('resize_nesw'), 'nesw-resize');
  assert.equal(mapRemoteCursorToCss('not_allowed'), 'not-allowed');

  // Unknown & empty fallback
  assert.equal(mapRemoteCursorToCss('unknown_shape'), 'default');
  assert.equal(mapRemoteCursorToCss(undefined), 'default');
  assert.equal(mapRemoteCursorToCss(null), 'default');

  // Wire field extractor (supports both `shape` and `cursor`)
  assert.equal(extractRemoteCursorShape({ shape: 'ew-resize' }), 'ew-resize');
  assert.equal(extractRemoteCursorShape({ cursor: 'pointer' }), 'pointer');
  assert.equal(extractRemoteCursorShape({ shape: '   ', cursor: 'text' }), 'text');
  assert.equal(extractRemoteCursorShape({}), null);
});
