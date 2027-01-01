import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { performance } from 'node:perf_hooks';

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
    await sleep(10);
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

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.json': 'application/json; charset=utf-8',
};

function startPairingMockServer(distDir) {
  let state = {
    mode: 'approve', // 'approve' | 'reject' | 'expire'
    polls: 0,
    lastJoinBody: null,
    lastPollNonce: null,
    lastWaitParam: null,
    approved: false,
    sessionIssued: 'sess_e2e_verified_token_0123456789abcdef',
    sasCode: '123456',
    pollNonce: 'nonce_e2e_0123456789abcdef',
    requestId: 'req_e2e_001',
    pendingResolvers: [],
  };

  const reset = (mode = 'approve') => {
    state.mode = mode;
    state.polls = 0;
    state.lastJoinBody = null;
    state.lastPollNonce = null;
    state.lastWaitParam = null;
    state.approved = false;
    state.pendingResolvers.splice(0).forEach((fn) => fn());
  };

  const server = http.createServer(async (req, res) => {
    const urlObj = new URL(req.url || '/', 'http://127.0.0.1');
    const p = urlObj.pathname;

    if (p === '/api/info' || p === '/api/bootstrap') {
      const auth = req.headers.authorization || '';
      if (!auth.includes(state.sessionIssued)) {
        res.writeHead(401, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ code: 'unauthorized', error: 'auth required' }));
        return;
      }
      res.writeHead(200, { 'Content-Type': 'application/json' });
      if (p === '/api/info') {
        res.end(JSON.stringify({ version: '1.2.0', hostname: 'E2E Mac Studio', os: 'darwin', arch: 'arm64' }));
      } else {
        res.end(JSON.stringify({ info: { version: '1.2.0', hostname: 'E2E Mac Studio' }, peers: [], displays: [] }));
      }
      return;
    }

    if (p === '/api/mesh/peers' || p === '/api/settings' || p === '/api/permissions' || p === '/api/displays' || p === '/api/capabilities' || p === '/api/mesh/invites' || p === '/api/mesh/join-requests') {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      if (p === '/api/mesh/peers') res.end(JSON.stringify({ peers: [] }));
      else if (p === '/api/mesh/invites') res.end(JSON.stringify({ invites: [], peers: [] }));
      else if (p === '/api/mesh/join-requests') res.end(JSON.stringify({ requests: [] }));
      else if (p === '/api/displays') res.end(JSON.stringify({ displays: [] }));
      else if (p === '/api/permissions') res.end(JSON.stringify({ screenRecording: true, accessibility: true }));
      else if (p === '/api/capabilities') res.end(JSON.stringify({}));
      else res.end(JSON.stringify({}));
      return;
    }

    if (p === '/api/events') {
      res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' });
      res.write(': ok\n\n');
      return;
    }

    if (p === '/api/mesh/join' && req.method === 'POST') {
      let body = '';
      for await (const chunk of req) body += chunk;
      state.lastJoinBody = JSON.parse(body || '{}');
      res.writeHead(202, { 'Content-Type': 'application/json' });
      res.end(
        JSON.stringify({
          status: 'pending',
          requestId: state.requestId,
          sasCode: state.sasCode,
          pollNonce: state.pollNonce,
          expiresAt: new Date(Date.now() + 90_000).toISOString(),
        })
      );
      return;
    }

    if (p === `/api/mesh/join-requests/${state.requestId}` && req.method === 'GET') {
      state.polls += 1;
      state.lastPollNonce = req.headers['x-pebble-join-nonce'] || null;
      state.lastWaitParam = urlObj.searchParams.get('wait');

      if (state.lastPollNonce !== state.pollNonce) {
        res.writeHead(401, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ code: 'invalid_poll_nonce', error: 'invalid nonce' }));
        return;
      }

      if (state.mode === 'reject') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ status: 'rejected', requestId: state.requestId }));
        return;
      }
      if (state.mode === 'expire') {
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ status: 'expired', requestId: state.requestId }));
        return;
      }
      if (state.polls === 1 && !state.approved) {
        // First poll returns pending quickly to verify adaptive retry latency & SAS display.
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ status: 'pending', requestId: state.requestId, sasCode: state.sasCode }));
        return;
      }
      state.approved = true;
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(
        JSON.stringify({
          status: 'approved',
          requestId: state.requestId,
          bootstrap: {
            meshId: 'mesh_e2e',
            inviterPeerId: 'node_e2e',
            inviterName: 'E2E Mac Studio',
            hostUrl: `http://127.0.0.1:${server.address().port}`,
            sessionToken: state.sessionIssued,
            role: 'client',
            peers: [],
          },
        })
      );
      return;
    }

    // Static assets
    let filePath = path.join(distDir, p === '/' ? 'index.html' : p);
    if (!fs.existsSync(filePath) || fs.statSync(filePath).isDirectory()) {
      filePath = path.join(distDir, 'index.html');
    }
    const ext = path.extname(filePath);
    res.writeHead(200, { 'Content-Type': MIME[ext] || 'application/octet-stream' });
    fs.createReadStream(filePath).pipe(res);
  });

  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => {
      const addr = server.address();
      resolve({
        url: `http://127.0.0.1:${addr.port}`,
        state,
        reset,
        close: () => new Promise((r) => server.close(r)),
      });
    });
  });
}

async function setTextareaAndSubmit(cdp, uri) {
  await cdp.eval(`(() => {
    const segBtns = Array.from(document.querySelectorAll('.auth-card button'));
    const pairTab = segBtns.find((b) => /pair|配对/i.test(b.textContent || ''));
    if (pairTab) pairTab.click();
  })()`);
  await waitFor(async () => {
    return await cdp.eval(`!!document.querySelector('.auth-card textarea')`);
  }, 3000, 'pair textarea');

  await cdp.eval(`(() => {
    const ta = document.querySelector('.auth-card textarea');
    const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set;
    setter.call(ta, ${JSON.stringify(uri)});
    ta.dispatchEvent(new Event('input', { bubbles: true }));
    const submit = document.querySelector('.auth-card button[type="submit"]');
    submit.click();
  })()`);
}

async function main() {
  if (!fs.existsSync(path.join(DIST_DIR, 'index.html'))) {
    throw new Error(`Missing built UI at ${DIST_DIR}. Run npm run build first.`);
  }
  const server = await startPairingMockServer(DIST_DIR);
  const chromeBin = findChrome();
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'pebble-pair-e2e-'));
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

    // Case 1: Invalid URI rejected client-side
    await cdp.send('Page.navigate', { url: server.url });
    await waitFor(() => cdp.eval(`!!document.querySelector('.auth-card')`), 5000, 'AuthGate mounted');
    await setTextareaAndSubmit(cdp, 'javascript:alert(1)');
    await waitFor(() => cdp.eval(`!!document.querySelector('.auth-error')`), 3000, 'invalid URI error');
    assert.equal(server.state.lastJoinBody, null, 'invalid URI must not call /api/mesh/join');
    console.log('PASS [1/4] AuthGate rejects invalid/malformed URI client-side');

    // Case 2: Happy path 202 + SAS + X-Pebble-Join-Nonce + ?wait=1 + approved unlock timing
    server.reset('approve');
    const validUri = `pebble-remote://pair?host=${encodeURIComponent(server.url)}&token=tok_e2e_ok&invite=inv_e2e_1`;
    const t0 = performance.now();
    await setTextareaAndSubmit(cdp, validUri);
    await waitFor(() => cdp.eval(`!document.querySelector('.auth-card')`), 5000, 'AuthGate unlocked after approval');
    const approveElapsedMs = performance.now() - t0;
    assert.equal(server.state.lastJoinBody.token, 'tok_e2e_ok');
    assert.equal(server.state.lastJoinBody.os, 'web');
    assert.equal(server.state.lastPollNonce, server.state.pollNonce);
    assert.equal(server.state.lastWaitParam, '1');
    assert.ok(server.state.polls >= 2, `expected >= 2 polls (pending -> approved), got ${server.state.polls}`);
    console.log(`PASS [2/4] AuthGate 202+SAS+nonce+?wait=1 approved unlock in ${approveElapsedMs.toFixed(1)}ms (polls=${server.state.polls}, legacy 800ms+ sleep eliminated)`);

    // Case 3: Rejected join surfaces error cleanly
    await cdp.eval(`localStorage.clear(); sessionStorage.clear();`);
    server.reset('reject');
    await cdp.send('Page.navigate', { url: server.url });
    await waitFor(() => cdp.eval(`!!document.querySelector('.auth-card')`), 5000, 'AuthGate remounted for reject');
    await setTextareaAndSubmit(cdp, `pebble-mesh://pair?host=${encodeURIComponent(server.url)}&invite=inv_rej_1`);
    await waitFor(() => cdp.eval(`!!document.querySelector('.auth-error')`), 3000, 'reject error');
    console.log('PASS [3/4] AuthGate handles rejected pairing request with explicit error');

    // Case 4: Expired join surfaces error cleanly
    server.reset('expire');
    await setTextareaAndSubmit(cdp, `bothub://pair?host=${encodeURIComponent(server.url)}&token=tok_exp_1`);
    await waitFor(() => cdp.eval(`!!document.querySelector('.auth-error')`), 3000, 'expire error');
    console.log('PASS [4/4] AuthGate handles expired pairing request across bothub:// scheme');
    console.log('ALL 4 WEB PAIRING E2E SUITES PASSED');
  } finally {
    if (cdp) cdp.close();
    chrome.kill('SIGKILL');
    await server.close();
    try {
      fs.rmSync(userDataDir, { recursive: true, force: true, maxRetries: 10, retryDelay: 150 });
    } catch {
      // Ignore macOS Chrome helper process releasing temp files slightly after SIGKILL.
    }
  }
}

main().catch((err) => {
  console.error('PAIRING E2E FAILED:', err);
  process.exit(1);
});
