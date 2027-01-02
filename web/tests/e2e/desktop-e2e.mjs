import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { performance } from 'node:perf_hooks';
import { startMockV2Server } from './mock-v2-server.mjs';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DIST_DIR = path.resolve(__dirname, '../../../ui/dist');

function findChrome() {
  const candidates = [
    process.env.CHROME_BIN,
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
  ].filter(Boolean);
  for (const c of candidates) {
    if (fs.existsSync(c)) return c;
  }
  throw new Error('No headless Chrome/Chromium binary found (set CHROME_BIN)');
}

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

async function waitFor(fn, timeoutMs = 8000, label = 'condition') {
  const deadline = performance.now() + timeoutMs;
  while (performance.now() < deadline) {
    const val = await fn();
    if (val) return val;
    await sleep(25);
  }
  throw new Error(`Timed out after ${timeoutMs}ms waiting for ${label}`);
}

class CDPClient {
  constructor(wsUrl) {
    this.ws = new WebSocket(wsUrl);
    this.nextId = 1;
    this.pending = new Map();
    this.ws.addEventListener('message', (ev) => {
      const msg = JSON.parse(String(ev.data));
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        if (msg.error) reject(new Error(msg.error.message || JSON.stringify(msg.error)));
        else resolve(msg.result);
      }
    });
  }
  async ready() {
    if (this.ws.readyState === WebSocket.OPEN) return;
    await new Promise((resolve, reject) => {
      this.ws.addEventListener('open', resolve, { once: true });
      this.ws.addEventListener('error', reject, { once: true });
    });
  }
  send(method, params = {}) {
    const id = this.nextId++;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }
  async eval(expression) {
    const res = await this.send('Runtime.evaluate', {
      expression,
      returnByValue: true,
      awaitPromise: true,
    });
    if (res.exceptionDetails) {
      throw new Error(`Eval exception: ${JSON.stringify(res.exceptionDetails)}`);
    }
    return res.result?.value;
  }
  close() {
    this.ws.close();
  }
}

function percentile(sorted, p) {
  if (sorted.length === 0) return 0;
  const idx = Math.min(sorted.length - 1, Math.floor((p / 100) * sorted.length));
  return sorted[idx];
}

async function main() {
  if (!fs.existsSync(path.join(DIST_DIR, 'index.html'))) {
    throw new Error(`Missing built UI at ${DIST_DIR}. Run npm run build first.`);
  }

  const server = await startMockV2Server(DIST_DIR);
  const chromeBin = findChrome();
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'pebble-e2e-'));
  const chrome = spawn(
    chromeBin,
    [
      '--headless=new',
      '--no-sandbox',
      '--disable-gpu',
      '--disable-dev-shm-usage',
      '--remote-debugging-port=0',
      `--user-data-dir=${userDataDir}`,
      '--window-size=1280,800',
      'about:blank',
    ],
    { stdio: 'ignore' }
  );

  let cdp;
  try {
    const portFile = path.join(userDataDir, 'DevToolsActivePort');
    const debugPort = await waitFor(async () => {
      try {
        const line = fs.readFileSync(portFile, 'utf8').split(/\r?\n/)[0]?.trim();
        const port = Number(line);
        return Number.isInteger(port) && port > 0 ? port : null;
      } catch {
        return null;
      }
    }, 10000, 'Chrome DevToolsActivePort');
    const target = await waitFor(async () => {
      try {
        const resp = await fetch(`http://127.0.0.1:${debugPort}/json/list`);
        const list = await resp.json();
        return list.find((t) => t.type === 'page' && t.webSocketDebuggerUrl);
      } catch {
        return null;
      }
    }, 10000, 'Chrome CDP target');

    cdp = new CDPClient(target.webSocketDebuggerUrl);
    await cdp.ready();
    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');
    await cdp.send('Page.navigate', { url: `${server.url}/desktop?target=node-mac-02` });

    // Wait for canvas mount + control WebSocket connected
    await waitFor(async () => {
      if (!server.isControlConnected()) return false;
      const rect = await cdp.eval(`(() => {
        const c = document.querySelector('canvas.desktop-canvas');
        if (!c) return null;
        const r = c.getBoundingClientRect();
        return r.width > 100 && r.height > 100 ? { left: r.left, top: r.top, width: r.width, height: r.height } : null;
      })()`);
      return rect;
    }, 10000, 'desktop canvas and control WS');

    // Give initial handshake/layout settle 100ms
    await sleep(100);

    // ------------------------------------------------------------------
    // Case 1: DOMRect 0px Staleness Regression across blur/shift/resize/focus
    // ------------------------------------------------------------------
    server.resetEvents();
    const initialSample = await cdp.eval(`(() => {
      const c = document.querySelector('canvas.desktop-canvas');
      const r = c.getBoundingClientRect();
      const clientX = Math.round(r.left + r.width * 0.5);
      const clientY = Math.round(r.top + r.height * 0.5);
      c.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX, clientY, buttons: 0 }));
      return {
        left: r.left, top: r.top, width: r.width, height: r.height,
        expectedNx: (clientX - r.left) / r.width,
        expectedNy: (clientY - r.top) / r.height,
      };
    })()`);

    const move1 = await waitFor(
      () => server.getEvents().find((e) => e.parsed?.type === 'mouse_move'),
      3000,
      'initial mouse_move'
    );
    assert.ok(
      Math.abs(move1.parsed.nx - initialSample.expectedNx) * initialSample.width < 0.5,
      `initial nx=${move1.parsed.nx} expected=${initialSample.expectedNx}`
    );
    assert.ok(
      Math.abs(move1.parsed.ny - initialSample.expectedNy) * initialSample.height < 0.5,
      `initial ny=${move1.parsed.ny} expected=${initialSample.expectedNy}`
    );

    // Simulate window switch (blur) + layout shift (120px X, 60px Y) + resize + focus
    server.resetEvents();
    const shiftedSample = await cdp.eval(`(() => {
      window.dispatchEvent(new Event('blur'));
      const stage = document.querySelector('.desktop-stage');
      stage.style.paddingLeft = '120px';
      stage.style.paddingTop = '60px';
      window.dispatchEvent(new Event('resize'));
      window.dispatchEvent(new Event('focus'));
      const c = document.querySelector('canvas.desktop-canvas');
      const r = c.getBoundingClientRect();
      const clientX = Math.round(r.left + r.width * 0.25);
      const clientY = Math.round(r.top + r.height * 0.75);
      c.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX, clientY, buttons: 0 }));
      return {
        left: r.left, top: r.top, width: r.width, height: r.height,
        expectedNx: (clientX - r.left) / r.width,
        expectedNy: (clientY - r.top) / r.height,
      };
    })()`);

    assert.ok(
      Math.abs(shiftedSample.left - initialSample.left) >= 50 || Math.abs(shiftedSample.top - initialSample.top) >= 30,
      `expected layout shift, got initial=${JSON.stringify(initialSample)} shifted=${JSON.stringify(shiftedSample)}`
    );

    const moveAfterShift = await waitFor(
      () => server.getEvents().find((e) => e.parsed?.type === 'mouse_move'),
      3000,
      'post-shift mouse_move'
    );
    const errPxX = Math.abs(moveAfterShift.parsed.nx - shiftedSample.expectedNx) * shiftedSample.width;
    const errPxY = Math.abs(moveAfterShift.parsed.ny - shiftedSample.expectedNy) * shiftedSample.height;
    assert.ok(errPxX < 0.5 && errPxY < 0.5, `DOMRect staleness detected: errPx=(${errPxX.toFixed(2)}, ${errPxY.toFixed(2)})`);
    console.log(`PASS [1/5] DOMRect 0px staleness after blur/shift/focus (errPx=${errPxX.toFixed(2)}px, ${errPxY.toFixed(2)}px)`);

    // Restore stage padding
    await cdp.eval(`(() => { const s = document.querySelector('.desktop-stage'); s.style.paddingLeft = ''; s.style.paddingTop = ''; window.dispatchEvent(new Event('resize')); })()`);
    await sleep(50);

    // ------------------------------------------------------------------
    // Case 2: 5-Button Mouse Click Parity (left, middle, right, back, forward)
    // ------------------------------------------------------------------
    server.resetEvents();
    await cdp.eval(`(() => {
      const c = document.querySelector('canvas.desktop-canvas');
      const r = c.getBoundingClientRect();
      const cx = r.left + r.width * 0.5;
      const cy = r.top + r.height * 0.5;
      for (const btn of [0, 1, 2, 3, 4]) {
        c.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: btn, buttons: 1 << btn, clientX: cx, clientY: cy }));
        c.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, button: btn, buttons: 0, clientX: cx, clientY: cy }));
      }
    })()`);

    await waitFor(
      () => server.getEvents().filter((e) => e.parsed?.type === 'mouse_up').length >= 5,
      3000,
      '5 mouse_up events'
    );
    const downs = server.getEvents().filter((e) => e.parsed?.type === 'mouse_down').map((e) => e.parsed.button);
    const ups = server.getEvents().filter((e) => e.parsed?.type === 'mouse_up').map((e) => e.parsed.button);
    assert.deepEqual(downs, ['left', 'middle', 'right', 'back', 'forward']);
    assert.deepEqual(ups, ['left', 'middle', 'right', 'back', 'forward']);
    console.log('PASS [2/5] 5-button parity (left, middle, right, back, forward)');

    // ------------------------------------------------------------------
    // Case 3: Drag-Outside-Canvas Release Guarantee
    // ------------------------------------------------------------------
    server.resetEvents();
    await cdp.eval(`(() => {
      const c = document.querySelector('canvas.desktop-canvas');
      const r = c.getBoundingClientRect();
      c.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0, buttons: 1, clientX: r.left + 40, clientY: r.top + 40 }));
      c.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, buttons: 1, clientX: r.left + 120, clientY: r.top + 120 }));
      window.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, button: 0, buttons: 0, clientX: -50, clientY: -50 }));
    })()`);

    const outsideUp = await waitFor(
      () => server.getEvents().find((e) => e.parsed?.type === 'mouse_up' && e.parsed?.button === 'left'),
      3000,
      'drag-outside window mouse_up'
    );
    assert.ok(outsideUp.parsed.nx >= 0 && outsideUp.parsed.nx <= 1);
    assert.ok(outsideUp.parsed.ny >= 0 && outsideUp.parsed.ny <= 1);
    console.log(`PASS [3/5] Drag-outside-canvas release captured (clamped nx=${outsideUp.parsed.nx}, ny=${outsideUp.parsed.ny})`);

    // ------------------------------------------------------------------
    // Case 4: Wheel deltaMode Normalization & Residual Reset on mouseleave
    // ------------------------------------------------------------------
    server.resetEvents();
    await cdp.eval(`(() => {
      const c = document.querySelector('canvas.desktop-canvas');
      const r = c.getBoundingClientRect();
      const cx = r.left + r.width * 0.5;
      const cy = r.top + r.height * 0.5;
      c.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaMode: 1, deltaY: 3, clientX: cx, clientY: cy }));
    })()`);
    const lineWheel = await waitFor(
      () => server.getEvents().find((e) => e.parsed?.type === 'mouse_wheel'),
      3000,
      'DOM_DELTA_LINE wheel'
    );
    assert.equal(lineWheel.parsed.dy, 3, `DOM_DELTA_LINE 3 should forward 3 lines, got ${lineWheel.parsed.dy}`);
    assert.equal(lineWheel.parsed.scrollUnit, 'line', `DOM_DELTA_LINE should use scrollUnit=line, got ${lineWheel.parsed.scrollUnit}`);

    server.resetEvents();
    await cdp.eval(`(() => {
      const c = document.querySelector('canvas.desktop-canvas');
      const r = c.getBoundingClientRect();
      const cx = r.left + r.width * 0.5;
      const cy = r.top + r.height * 0.5;
      c.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaMode: 2, deltaY: 1, clientX: cx, clientY: cy }));
    })()`);
    const pageWheel = await waitFor(
      () => server.getEvents().find((e) => e.parsed?.type === 'mouse_wheel'),
      3000,
      'DOM_DELTA_PAGE wheel'
    );
    assert.equal(pageWheel.parsed.dy, 24, `DOM_DELTA_PAGE 1 should normalize to 24 lines, got ${pageWheel.parsed.dy}`);
    assert.equal(pageWheel.parsed.scrollUnit, 'line', `DOM_DELTA_PAGE should use scrollUnit=line, got ${pageWheel.parsed.scrollUnit}`);

    // Pending wheel reset on mouseleave + sub-pixel preservation
    server.resetEvents();
    await cdp.eval(`(() => {
      const c = document.querySelector('canvas.desktop-canvas');
      const r = c.getBoundingClientRect();
      const cx = r.left + r.width * 0.5;
      const cy = r.top + r.height * 0.5;
      c.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaMode: 0, deltaY: 0.4, clientX: cx, clientY: cy }));
      c.dispatchEvent(new MouseEvent('mouseout', { bubbles: true, relatedTarget: document.body }));
      c.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaMode: 0, deltaY: 0.7, clientX: cx, clientY: cy }));
    })()`);
    const postLeaveWheel = await waitFor(
      () => server.getEvents().find((e) => e.parsed?.type === 'mouse_wheel'),
      3000,
      'post-mouseleave sub-pixel wheel'
    );
    await sleep(60);
    const postLeaveWheels = server.getEvents().filter((e) => e.parsed?.type === 'mouse_wheel');
    assert.equal(postLeaveWheels.length, 1, `Expected 1 wheel event after mouseleave reset, got ${postLeaveWheels.length}`);
    assert.equal(
      postLeaveWheel.parsed.dy,
      0.7,
      `Expected mouseleave to discard 0.4 and forward only 0.7, got ${postLeaveWheel.parsed.dy}`
    );
    assert.equal(
      postLeaveWheel.parsed.scrollUnit,
      'pixel',
      `DOM_DELTA_PIXEL should use scrollUnit=pixel, got ${postLeaveWheel.parsed.scrollUnit}`
    );
    console.log('PASS [4/5] Wheel deltaMode (line=discrete, page=24 lines) & mouseleave pending reset');

    // ------------------------------------------------------------------
    // Case 5: Burst Coalescer Efficiency, Latency & Blur release_all
    // ------------------------------------------------------------------
    server.resetEvents();
    const t0 = performance.now();
    await cdp.eval(`(async () => {
      const c = document.querySelector('canvas.desktop-canvas');
      const r = c.getBoundingClientRect();
      for (let i = 0; i < 60; i++) {
        const frac = 0.1 + (i / 60) * 0.8;
        c.dispatchEvent(new MouseEvent('mousemove', {
          bubbles: true,
          buttons: 0,
          clientX: r.left + r.width * frac,
          clientY: r.top + r.height * 0.5,
        }));
        await new Promise((res) => setTimeout(res, 2));
      }
      window.dispatchEvent(new Event('blur'));
    })()`);

    await waitFor(
      () => server.getEvents().some((e) => e.parsed?.type === 'release_all'),
      3000,
      'blur release_all'
    );
    await sleep(50);
    const allPostEvents = server.getEvents();
    const releaseIdx = allPostEvents.findIndex((e) => e.parsed?.type === 'release_all');
    const strayMovesAfterBlur = allPostEvents
      .slice(releaseIdx + 1)
      .filter((e) => e.parsed?.type === 'mouse_move');
    assert.equal(strayMovesAfterBlur.length, 0, `Expected 0 stray mouse_move after blur, got ${strayMovesAfterBlur.length}`);

    const burstMoves = allPostEvents.slice(0, releaseIdx).filter((e) => e.parsed?.type === 'mouse_move');
    assert.ok(burstMoves.length >= 2 && burstMoves.length < 40, `Expected coalesced burst (2..39 frames), got ${burstMoves.length}`);
    const interArrival = [];
    for (let i = 1; i < burstMoves.length; i += 1) {
      interArrival.push(burstMoves[i].ts - burstMoves[i - 1].ts);
    }
    interArrival.sort((a, b) => a - b);
    const reductionPct = ((1 - burstMoves.length / 60) * 100).toFixed(1);
    const elapsedMs = (performance.now() - t0).toFixed(1);
    console.log(
      `PASS [5/5] Coalescer efficiency=${burstMoves.length}/60 (-${reductionPct}% wire frames), ` +
        `cadence p50=${percentile(interArrival, 50).toFixed(1)}ms p95=${percentile(interArrival, 95).toFixed(1)}ms, ` +
        `blur release_all clean (0 stray moves, total=${elapsedMs}ms)`
    );
    console.log('ALL 5 E2E INTERACTION SUITES PASSED');
  } finally {
    if (cdp) cdp.close();
    chrome.kill('SIGKILL');
    await server.close();
    try {
      fs.rmSync(userDataDir, { recursive: true, force: true, maxRetries: 10, retryDelay: 150 });
    } catch {
      // Best-effort cleanup: Chromium may briefly hold profile files during teardown.
    }
  }
}

main().catch((err) => {
  console.error('E2E FAILED:', err);
  process.exit(1);
});
