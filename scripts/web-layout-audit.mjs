#!/usr/bin/env node
/**
 * Zero-dependency Web & Windows WebView2 layout audit harness.
 *
 * Launches headless Chromium/Edge via Chrome DevTools Protocol (CDP) using
 * Node's built-in WebSocket, fetch, http, and child_process modules.
 *
 * Matrix:
 *   modes:     web, win-app
 *   viewports: 1160x760, 960x720, 821x640, 720x520, 390x844
 *   locales:   zh-CN, en, zh-TW, ja, ko, ru, es, fr, de, pseudo
 *   routes:    /, /desktop (+ autofill drawer), /vault, /settings
 */

import { spawn, execFileSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const REPO_ROOT = path.resolve(__dirname, '..');

function resolveDistDir() {
  const candidates = [
    path.join(REPO_ROOT, 'ui', 'dist'),
    path.join(REPO_ROOT, 'web', 'dist'),
  ].filter((dir) => fs.existsSync(path.join(dir, 'index.html')));

  if (candidates.length === 0) {
    throw new Error(
      `Built frontend not found in ui/dist or web/dist under ${REPO_ROOT}. Run "npm --prefix web run build" first.`
    );
  }
  candidates.sort(
    (a, b) =>
      fs.statSync(path.join(b, 'index.html')).mtimeMs -
      fs.statSync(path.join(a, 'index.html')).mtimeMs
  );
  return candidates[0];
}

const MODES = ['web', 'win-app'];
const VIEWPORTS = [
  { width: 1160, height: 760 },
  { width: 960, height: 720 },
  { width: 821, height: 640 },
  { width: 720, height: 520 },
  { width: 390, height: 844 },
];
const ALL_LOCALES = ['zh-CN', 'en', 'zh-TW', 'ja', 'ko', 'ru', 'es', 'fr', 'de', 'pseudo'];
const LOCALES = process.env.PEBBLE_AUDIT_LOCALES
  ? process.env.PEBBLE_AUDIT_LOCALES.split(',').map((s) => s.trim()).filter(Boolean)
  : ALL_LOCALES;
const ROUTES = ['/', '/desktop', '/vault', '/settings'];

const MIME_TYPES = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.mjs': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.ico': 'image/x-icon',
  '.woff2': 'font/woff2',
};

function findBrowserCandidates() {
  const found = [];
  const addIfExists = (p) => {
    if (p && fs.existsSync(p) && !found.includes(p)) {
      found.push(p);
    }
  };

  addIfExists(process.env.CHROME_BIN);
  addIfExists(process.env.BROWSER_BIN);

  const absoluteCandidates = [
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/MacOS/Chromium',
    '/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge',
    '/usr/bin/google-chrome',
    '/usr/bin/google-chrome-stable',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
    '/usr/bin/microsoft-edge',
    '/usr/bin/microsoft-edge-stable',
  ];

  for (const candidate of absoluteCandidates) {
    addIfExists(candidate);
  }

  const pathNames = [
    'microsoft-edge',
    'microsoft-edge-stable',
    'google-chrome',
    'google-chrome-stable',
    'chromium',
    'chromium-browser',
  ];
  for (const name of pathNames) {
    try {
      const resolved = execFileSync('which', [name], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim();
      addIfExists(resolved);
    } catch {
      // continue
    }
  }

  if (found.length === 0) {
    throw new Error(
      'No headless Chromium/Edge binary found. Install Microsoft Edge, Google Chrome, or Chromium, or set CHROME_BIN.'
    );
  }
  return found;
}

function createMockData() {
  const now = new Date().toISOString();
  const expires = new Date(Date.now() + 10 * 60 * 1000).toISOString();

  const bootstrap = {
    info: {
      hostname: 'Studio-Windows-Workstation',
      os: 'windows',
      arch: 'amd64',
      nodeId: 'node-win-01',
      permissions: { screenRecording: true, accessibility: true },
      displays: [
        { id: 'disp-1', name: 'Primary Display 4K', width: 3840, height: 2160, primary: true },
        { id: 'disp-2', name: 'Side Monitor 1440p', width: 2560, height: 1440, primary: false },
      ],
      pebbleLinked: true,
    },
    capabilities: {
      hevc: true,
      h264: true,
      audio: true,
      files: true,
      curtain: true,
      autofill: true,
      pebbleLinked: true,
    },
    permissions: { screenRecording: true, accessibility: true },
    peers: [
      {
        id: 'node-win-01',
        peerId: 'node-win-01',
        deviceName: 'Studio-Windows-Workstation',
        os: 'windows',
        arch: 'amd64',
        joinedAt: now,
        lastSeenAt: now,
        online: true,
        isSelf: true,
        desktopTarget: 'local',
      },
      {
        id: 'node-mac-02',
        peerId: 'node-mac-02',
        deviceName: 'MacBook Pro 16 Studio',
        os: 'darwin',
        arch: 'arm64',
        joinedAt: now,
        lastSeenAt: now,
        online: true,
        isSelf: false,
        desktopTarget: 'node-mac-02',
      },
      {
        id: 'node-linux-03',
        peerId: 'node-linux-03',
        deviceName: 'Ubuntu-Build-Runner-01',
        os: 'linux',
        arch: 'amd64',
        joinedAt: now,
        lastSeenAt: now,
        online: false,
        isSelf: false,
        desktopTarget: 'node-linux-03',
      },
    ],
    vaultStatus: { unlocked: true, totalItems: 3 },
    settings: {
      defaultPreset: 'high',
      defaultFps: 30,
      audioEnabled: true,
      curtainEnabled: false,
      allowPeerView: true,
      allowPeerControl: true,
      requireBiometricAutofill: true,
      clipboardClearSeconds: 45,
    },
  };

  const invites = [
    {
      id: 'inv-audit-01',
      uri: 'pebble://pair?host=192.168.1.42:8765&token=audit-sample-token-123456',
      hostUrl: 'http://192.168.1.42:8765',
      peerId: 'node-win-01',
      hostname: 'Studio-Windows-Workstation',
      createdAt: now,
      expiresAt: expires,
      ttlSeconds: 600,
      maxUses: 5,
      usedCount: 1,
    },
  ];

  const vaultItems = [
    {
      id: 'vault-01',
      kind: 'website_login',
      title: 'GitHub Enterprise Production',
      username: 'engineer@pebble-studio.example.com',
      url: 'https://github.pebble-studio.example.com/login',
      hosts: ['github.pebble-studio.example.com', 'git.internal'],
      targetNodeId: 'node-win-01',
      hasTotp: true,
      hasNote: true,
      note: 'Hardware key backup enabled.',
      updatedAt: now,
    },
    {
      id: 'vault-02',
      kind: 'ssh_key',
      title: 'Production Bastion SSH Key',
      username: 'deploy',
      url: 'ssh://bastion.prod.example.com:2222',
      hosts: ['bastion.prod.example.com'],
      targetNodeId: 'node-linux-03',
      hasTotp: false,
      updatedAt: now,
    },
    {
      id: 'vault-03',
      kind: 'system_key',
      title: 'Windows Workstation Admin',
      username: 'Administrator',
      url: '',
      hosts: ['Studio-Windows-Workstation'],
      targetNodeId: 'node-win-01',
      hasTotp: false,
      updatedAt: now,
    },
  ];

  const diagnostics = {
    app: 'pebble-remote-desktop',
    version: '1.1.1',
    hostname: 'Studio-Windows-Workstation',
    os: 'windows',
    arch: 'amd64',
    uptimeSeconds: 18420,
    pebbleLinked: true,
    pebbleDaemonReachable: true,
    pairedPeerCount: 3,
    activeInviteCount: 1,
    vaultItemCount: 3,
    auditEventCount: 12,
  };

  const autofillMatch = {
    focus: {
      targetNodeId: 'node-win-01',
      app: 'Microsoft Edge',
      windowTitle: 'Sign in to GitHub Enterprise Production',
      url: 'https://github.pebble-studio.example.com/login',
      fieldRole: 'password',
      isSecureField: true,
      probedAt: now,
    },
    isSecureField: true,
    match: {
      candidates: [
        {
          item: {
            id: 'vault-01',
            kind: 'website_login',
            title: 'GitHub Enterprise Production',
            username: 'engineer@pebble-studio.example.com',
            url: 'https://github.pebble-studio.example.com/login',
            hosts: ['github.pebble-studio.example.com', 'git.internal'],
            targetNodeId: 'node-win-01',
            hasTotp: true,
            hasNote: true,
            updatedAt: now,
          },
          score: 0.98,
          reason: 'Exact host match',
          lowConfidence: false,
        },
        {
          item: {
            id: 'vault-03',
            kind: 'system_key',
            title: 'Windows Workstation Admin',
            username: 'Administrator',
            url: '',
            hosts: ['Studio-Windows-Workstation'],
            targetNodeId: 'node-win-01',
            hasTotp: false,
            hasNote: false,
            updatedAt: now,
          },
          score: 0.62,
          reason: 'Host device match',
          lowConfidence: true,
        },
      ],
      ambiguous: false,
    },
  };

  const autofillAudit = {
    events: [
      {
        timestamp: now,
        action: 'execute',
        itemId: 'vault-01',
        itemTitle: 'GitHub Enterprise Production',
        targetNodeId: 'node-win-01',
        mode: 'user_pass',
        outcome: 'ok',
      },
    ],
  };

  return { bootstrap, invites, vaultItems, diagnostics, autofillMatch, autofillAudit };
}

function startStaticAndMockServer() {
  const distDir = resolveDistDir();
  const mock = createMockData();
  const sseSockets = new Set();

  const server = http.createServer((req, res) => {
    const reqUrl = new URL(req.url || '/', 'http://127.0.0.1');
    const pathname = reqUrl.pathname;

    const sendJson = (status, body) => {
      const payload = JSON.stringify(body);
      res.writeHead(status, {
        'Content-Type': 'application/json; charset=utf-8',
        'Cache-Control': 'no-store',
      });
      res.end(payload);
    };

    if (pathname === '/api/bootstrap') {
      return sendJson(200, mock.bootstrap);
    }
    if (pathname === '/api/mesh/join-requests') {
      return sendJson(200, { requests: [] });
    }
    if (pathname === '/api/mesh/invites') {
      return sendJson(200, { invites: mock.invites });
    }
    if (pathname === '/api/vault/items') {
      return sendJson(200, { items: mock.vaultItems });
    }
    if (pathname === '/api/vault/otp' || /^\/api\/vault\/items\/[^/]+\/totp$/.test(pathname)) {
      return sendJson(200, { code: '482913', remainingSec: 22, period: 30, otpType: 'totp' });
    }
    if (/^\/api\/vault\/items\/[^/]+\/reveal$/.test(pathname)) {
      return sendJson(200, { secret: { password: 'mock-secret-value', note: 'Hardware key backup enabled.' } });
    }
    if (pathname === '/api/diagnostics') {
      return sendJson(200, mock.diagnostics);
    }
    if (pathname === '/api/settings') {
      return sendJson(200, mock.bootstrap.settings);
    }
    if (pathname === '/api/autofill/match') {
      return sendJson(200, mock.autofillMatch);
    }
    if (pathname === '/api/autofill/audit') {
      return sendJson(200, mock.autofillAudit);
    }
    if (pathname === '/api/desktop/frame') {
      res.writeHead(204);
      res.end();
      return;
    }
    if (pathname === '/api/events') {
      res.writeHead(200, {
        'Content-Type': 'text/event-stream; charset=utf-8',
        'Cache-Control': 'no-cache',
        Connection: 'keep-alive',
      });
      res.write(': connected\n\n');
      sseSockets.add(res);
      req.on('close', () => {
        sseSockets.delete(res);
      });
      return;
    }
    if (pathname.startsWith('/api/')) {
      return sendJson(200, { ok: true });
    }

    // Static assets from built dist with SPA fallback
    const safePath = path.normalize(pathname).replace(/^(\.\.[/\\])+/, '');
    let filePath = path.join(distDir, safePath === '/' ? 'index.html' : safePath);
    if (!fs.existsSync(filePath) || fs.statSync(filePath).isDirectory()) {
      filePath = path.join(distDir, 'index.html');
    }

    const ext = path.extname(filePath).toLowerCase();
    res.writeHead(200, {
      'Content-Type': MIME_TYPES[ext] || 'application/octet-stream',
      'Cache-Control': 'no-store',
    });
    fs.createReadStream(filePath).pipe(res);
  });

  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const addr = server.address();
      resolve({
        baseUrl: `http://127.0.0.1:${addr.port}`,
        close: () =>
          new Promise((done) => {
            for (const s of sseSockets) {
              try {
                s.end();
              } catch {
                // ignore
              }
            }
            sseSockets.clear();
            server.close(() => done());
          }),
      });
    });
  });
}

async function launchSingleBrowser(browserBin, timeoutMs = 45000) {
  const userDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'pebble-layout-audit-'));
  const args = [
    '--headless=new',
    '--remote-debugging-port=0',
    '--disable-features=OverlayScrollbar',
    '--no-sandbox',
    '--disable-gpu',
    '--disable-dev-shm-usage',
    '--disable-crash-reporter',
    '--disable-background-networking',
    '--disable-sync',
    '--disable-extensions',
    '--disable-component-update',
    '--mute-audio',
    '--use-mock-keychain',
    '--password-store=basic',
    '--no-first-run',
    '--no-default-browser-check',
    `--user-data-dir=${userDataDir}`,
    'about:blank',
  ];

  const browserEnv = { ...process.env };
  delete browserEnv.DBUS_SESSION_BUS_ADDRESS;
  const proc = spawn(browserBin, args, {
    stdio: ['ignore', 'pipe', 'pipe'],
    env: browserEnv,
  });

  const cleanup = async () => {
    try {
      proc.kill('SIGTERM');
    } catch {
      // ignore
    }
    await new Promise((done) => {
      const t = setTimeout(() => {
        try {
          proc.kill('SIGKILL');
        } catch {
          // ignore
        }
        done();
      }, 2500);
      proc.once('exit', () => {
        clearTimeout(t);
        done();
      });
    });
    try {
      fs.rmSync(userDataDir, { recursive: true, force: true, maxRetries: 10, retryDelay: 150 });
    } catch {
      // ignore
    }
  };

  let wsUrl;
  try {
    wsUrl = await new Promise((resolve, reject) => {
      let stderrBuf = '';
      let settled = false;
      const done = (fn, val) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        clearInterval(portPoller);
        fn(val);
      };

      const timer = setTimeout(() => {
        done(reject, new Error(`Timed out waiting for DevTools WebSocket URL from ${browserBin}.\nStderr:\n${stderrBuf}`));
      }, timeoutMs);

      const portFile = path.join(userDataDir, 'DevToolsActivePort');
      const portPoller = setInterval(() => {
        if (fs.existsSync(portFile)) {
          try {
            const lines = fs.readFileSync(portFile, 'utf8').trim().split(/\r?\n/);
            const port = lines[0]?.trim();
            const wsPath = lines[1]?.trim() || '/devtools/browser';
            if (port && /^\d+$/.test(port)) {
              done(resolve, `ws://127.0.0.1:${port}${wsPath}`);
            }
          } catch {
            // keep polling
          }
        }
      }, 150);

      const onData = (chunk) => {
        stderrBuf += chunk.toString('utf8');
        const match = stderrBuf.match(/DevTools listening on (ws:\/\/[^\s]+)/);
        if (match) {
          done(resolve, match[1]);
        }
      };

      proc.stderr.on('data', onData);
      proc.stdout.on('data', onData);
      proc.once('exit', (code) => {
        done(reject, new Error(`Browser (${browserBin}) exited prematurely with code ${code}.\nStderr:\n${stderrBuf}`));
      });
    });
  } catch (err) {
    await cleanup();
    throw err;
  }

  const debugOrigin = wsUrl.replace(/^ws:\/\//, 'http://').replace(/\/devtools\/.*$/, '');
  let pageTarget = null;
  for (let attempt = 0; attempt < 10 && !pageTarget; attempt++) {
    try {
      const listRes = await fetch(`${debugOrigin}/json/list`, {
        signal: AbortSignal.timeout(5000),
      });
      if (listRes.ok) {
        const targets = await listRes.json();
        pageTarget = targets.find((t) => t.type === 'page' && t.webSocketDebuggerUrl);
        if (!pageTarget) {
          const newRes = await fetch(`${debugOrigin}/json/new?about:blank`, {
            method: 'PUT',
            signal: AbortSignal.timeout(5000),
          });
          if (newRes.ok) {
            pageTarget = await newRes.json();
          }
        }
      }
    } catch {
      // retry
    }
    if (!pageTarget) {
      await new Promise((r) => setTimeout(r, 300));
    }
  }
  if (!pageTarget?.webSocketDebuggerUrl) {
    await cleanup();
    throw new Error(`Could not obtain DevTools page target from ${debugOrigin}`);
  }

  return {
    browserBin,
    proc,
    userDataDir,
    pageWsUrl: pageTarget.webSocketDebuggerUrl,
    close: cleanup,
  };
}

async function launchBrowser(candidates) {
  const errors = [];
  for (const bin of candidates) {
    try {
      return await launchSingleBrowser(bin, 45000);
    } catch (err) {
      errors.push(`${bin}: ${err.message}`);
    }
  }
  throw new Error(`All browser candidates failed to launch headless CDP:\n${errors.join('\n---\n')}`);
}

class CDPClient {
  constructor(wsUrl) {
    this.wsUrl = wsUrl;
    this.nextId = 1;
    this.pending = new Map();
    this.listeners = new Map();
    this.ws = null;
  }

  async connect() {
    this.ws = new WebSocket(this.wsUrl);
    await new Promise((resolve, reject) => {
      const onOpen = () => {
        cleanup();
        resolve();
      };
      const onErr = (err) => {
        cleanup();
        reject(new Error(`CDP WebSocket error: ${err?.message || String(err)}`));
      };
      const cleanup = () => {
        this.ws.removeEventListener('open', onOpen);
        this.ws.removeEventListener('error', onErr);
      };
      this.ws.addEventListener('open', onOpen);
      this.ws.addEventListener('error', onErr);
    });

    this.ws.addEventListener('message', (event) => {
      const msg = JSON.parse(typeof event.data === 'string' ? event.data : event.data.toString());
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        if (msg.error) {
          reject(new Error(`CDP ${msg.error.code}: ${msg.error.message}`));
        } else {
          resolve(msg.result);
        }
      } else if (msg.method) {
        const handlers = this.listeners.get(msg.method);
        if (handlers) {
          for (const fn of [...handlers]) {
            fn(msg.params);
          }
        }
      }
    });
  }

  send(method, params = {}, timeoutMs = 15000) {
    const id = this.nextId++;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        if (this.pending.has(id)) {
          this.pending.delete(id);
          reject(new Error(`CDP timeout (${timeoutMs}ms) on ${method}`));
        }
      }, timeoutMs);
      this.pending.set(id, {
        resolve: (v) => {
          clearTimeout(timer);
          resolve(v);
        },
        reject: (e) => {
          clearTimeout(timer);
          reject(e);
        },
      });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }

  on(method, handler) {
    if (!this.listeners.has(method)) {
      this.listeners.set(method, new Set());
    }
    this.listeners.get(method).add(handler);
    return () => {
      const set = this.listeners.get(method);
      if (set) set.delete(handler);
    };
  }

  waitForEvent(method, timeoutMs = 35000) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        remove();
        reject(new Error(`Timed out waiting for CDP event ${method}`));
      }, timeoutMs);

      const handler = (params) => {
        clearTimeout(timer);
        remove();
        resolve(params);
      };

      const remove = () => {
        const set = this.listeners.get(method);
        if (set) {
          set.delete(handler);
        }
      };

      if (!this.listeners.has(method)) {
        this.listeners.set(method, new Set());
      }
      this.listeners.get(method).add(handler);
    });
  }

  async evaluate(expression, label = 'eval') {
    const res = await this.send(
      'Runtime.evaluate',
      {
        expression,
        awaitPromise: true,
        returnByValue: true,
      },
      35000
    ).catch((err) => {
      throw new Error(`${err.message} [${label}]`);
    });
    if (res.exceptionDetails) {
      const text =
        res.exceptionDetails.exception?.description ||
        res.exceptionDetails.text ||
        'Unknown evaluation exception';
      throw new Error(`Page evaluation error [${label}]: ${text}`);
    }
    return res.result?.value;
  }

  close() {
    try {
      this.ws?.close();
    } catch {
      // ignore
    }
  }
}

/**
 * Browser-side audit expression injected via Runtime.evaluate.
 * Applies Windows classic scrollbar & font-metric stress, optional html.win-app,
 * optional pseudo-l10n expansion, and runs deterministic DOM geometry assertions.
 */
function buildAuditScript({ mode, locale, route, openAutofill }) {
  return `(async () => {
    const mode = ${JSON.stringify(mode)};
    const locale = ${JSON.stringify(locale)};
    const route = ${JSON.stringify(route)};
    const openAutofill = ${JSON.stringify(Boolean(openAutofill))};

    const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
    const flushLayout = async () => {
      void document.documentElement.offsetHeight;
      await sleep(30);
      void document.documentElement.offsetHeight;
    };

    // 1. Inject Windows 17px classic scrollbar emulation + font-metric stress
    let styleEl = document.getElementById('__pebble_layout_audit_style');
    if (!styleEl) {
      styleEl = document.createElement('style');
      styleEl.id = '__pebble_layout_audit_style';
      styleEl.textContent = \`
        @font-face {
          font-family: "PebbleWinStress";
          src: local("Microsoft YaHei"), local("Segoe UI"), local("PingFang SC"), local("Arial"), local("Helvetica Neue"), local("DejaVu Sans"), local("Liberation Sans"), local("Noto Sans");
          size-adjust: 108%;
          ascent-override: 105%;
          descent-override: 28%;
        }
        :root {
          --font: "PebbleWinStress", -apple-system, BlinkMacSystemFont, "Segoe UI", "Microsoft YaHei", sans-serif !important;
        }
        ::-webkit-scrollbar {
          width: 17px;
          height: 17px;
        }
        ::-webkit-scrollbar-track {
          background: rgba(128, 128, 128, 0.12);
        }
        ::-webkit-scrollbar-thumb {
          background: rgba(128, 128, 128, 0.45);
        }
      \`;
      document.head.appendChild(styleEl);
    }

    // 2. Apply win-app mode and ensure 138x32px .win-caption-controls exists
    if (mode === 'win-app') {
      document.documentElement.classList.add('win-app');
      let cap = document.querySelector('.win-caption-controls');
      if (!cap) {
        cap = document.createElement('div');
        cap.className = 'win-caption-controls';
        cap.style.width = '138px';
        cap.style.height = '32px';
        document.body.appendChild(cap);
      }
    } else {
      document.documentElement.classList.remove('win-app');
    }

    // 3. Navigate SPA route cleanly without full page reload
    if (window.location.pathname !== route) {
      window.history.pushState(null, '', route);
      window.dispatchEvent(new PopStateEvent('popstate'));
    }

    // Wait for React data hydration
    let hydrated = false;
    for (let i = 0; i < 40; i++) {
      const hasContent =
        (route === '/' && document.querySelector('.host-card')) ||
        (route === '/desktop' && (document.querySelector('.stage-edge-zone') || document.querySelector('.stage-drawer'))) ||
        (route === '/vault' && document.querySelector('.vault-layout')) ||
        (route === '/settings' && document.querySelector('.settings-grid'));
      if (hasContent) {
        hydrated = true;
        break;
      }
      await sleep(30);
    }

    // 4. Open or close Autofill Drawer on /desktop
    let autofillMissing = false;
    if (route === '/desktop') {
      const existingDrawer = document.querySelector('.autofill-drawer');
      if (openAutofill && !existingDrawer) {
        const edgeBtn = document.querySelector('.stage-edge-zone');
        if (edgeBtn && !document.querySelector('.stage-drawer.is-open')) {
          edgeBtn.click();
          await sleep(40);
          const openDrawerLink = document.querySelector('.phd-diag-foot-link');
          if (openDrawerLink && !document.querySelector('.stage-drawer.is-open')) {
            openDrawerLink.click();
            await sleep(40);
          }
        }
        const btns = [...document.querySelectorAll('.stage-drawer-tiles .stage-tile')];
        const afBtn = btns[1]; // Keys, Autofill, Fullscreen, Refresh
        if (afBtn) {
          afBtn.click();
          for (let i = 0; i < 30; i++) {
            if (document.querySelector('.autofill-drawer')) break;
            await sleep(30);
          }
        }
        if (!document.querySelector('.autofill-drawer')) {
          autofillMissing = true;
        }
      } else if (!openAutofill && existingDrawer) {
        const closeBtn = existingDrawer.querySelector('.autofill-drawer-header .btn-icon');
        if (closeBtn) {
          closeBtn.click();
          await sleep(30);
        }
      }
    }

    // 4. Optional pseudo-l10n expansion (~30% longer strings with accented glyphs)
    if (locale === 'pseudo') {
      const map = { a: 'ä', e: 'ë', i: 'ï', o: 'ö', u: 'ü', A: 'Ä', E: 'Ë', I: 'Ï', O: 'Ö', U: 'Ü' };
      const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      const nodes = [];
      let n;
      while ((n = walker.nextNode())) {
        const parent = n.parentElement;
        if (!parent) continue;
        if (parent.closest('script, style, svg, .win-caption-controls')) continue;
        const raw = n.nodeValue || '';
        const trimmed = raw.trim();
        if (!trimmed || /^[\\d\\s.:/\\-·×•]+$/.test(trimmed)) continue;
        if (trimmed.startsWith('[')) continue;
        nodes.push(n);
      }
      for (const node of nodes) {
        const raw = node.nodeValue || '';
        const trimmed = raw.trim();
        const accented = trimmed.replace(/[aeiouAEIOU]/g, (c) => map[c] || c);
        const padLen = Math.max(2, Math.min(8, Math.ceil(trimmed.length * 0.25)));
        const pad = 'x'.repeat(padLen);
        node.nodeValue = '[' + accented + ' ' + pad + ']';
      }
    }

    await Promise.race([document.fonts.ready, sleep(500)]);
    await flushLayout();

    const violations = [];
    if (!hydrated) {
      violations.push('route-hydration-failed: expected root content for route ' + route + ' did not render');
    }
    if (autofillMissing) {
      violations.push('autofill-drawer-missing: .autofill-drawer failed to open on /desktop');
    }

    const isVisible = (el) => {
      if (!el || !(el instanceof Element)) return false;
      const cs = getComputedStyle(el);
      if (cs.display === 'none' || cs.visibility === 'hidden' || Number(cs.opacity) === 0) return false;
      const rect = el.getBoundingClientRect();
      return rect.width > 0.5 && rect.height > 0.5;
    };

    const describe = (el) => {
      const tag = el.tagName.toLowerCase();
      const cls = typeof el.className === 'string'
        ? el.className.trim().split(/\\s+/).filter(Boolean).slice(0, 3).join('.')
        : '';
      const txt = (el.textContent || '').trim().replace(/\\s+/g, ' ').slice(0, 36);
      return tag + (cls ? '.' + cls : '') + (txt ? '("' + txt + '")' : '');
    };

    const intersects = (a, b, tol = 1) => {
      return (
        a.right > b.left + tol &&
        a.left < b.right - tol &&
        a.bottom > b.top + tol &&
        a.top < b.bottom - tol
      );
    };

    // Assertion A: Document horizontal overflow
    const docScrollW = document.documentElement.scrollWidth;
    const winInnerW = window.innerWidth;
    if (docScrollW > winInnerW + 1) {
      violations.push(
        'doc-horizontal-overflow: scrollWidth=' + docScrollW + ' > innerWidth=' + winInnerW
      );
    }

    const wsScroll = document.querySelector('.workspace-scroll');
    if (wsScroll && isVisible(wsScroll) && wsScroll.scrollWidth > wsScroll.clientWidth + 2) {
      violations.push(
        'workspace-horizontal-overflow: scrollWidth=' + wsScroll.scrollWidth + ' > clientWidth=' + wsScroll.clientWidth
      );
    }

    // Assertion B: Text clipping & vertical overflow on buttons/pills/badges/nav-items/headings
    const targetSelector = [
      'button:not(.win-caption-btn):not(.switch)',
      '.filter-pill',
      '.badge',
      '.nav-item',
      '.mobile-nav-btn',
      '.segmented-btn',
      '.stage-btn',
      'h1',
      'h2',
      'h3',
      '.page-title',
      '.section-title',
    ].join(', ');

    const checkedEls = new Set(document.querySelectorAll(targetSelector));
    for (const el of checkedEls) {
      if (!isVisible(el)) continue;
      if (el.closest('.win-caption-controls')) continue;

      const cs = getComputedStyle(el);
      const box = el.getBoundingClientRect();

      // Check vertical scrollHeight vs clientHeight
      if (el.scrollHeight > el.clientHeight + 1.5) {
        violations.push(
          'vertical-clip: ' + describe(el) + ' scrollHeight=' + el.scrollHeight + ' > clientHeight=' + el.clientHeight
        );
      }

      // Check open control drawer controls remain inside viewport
      if (el.closest('.stage-drawer.is-open')) {
        if (box.left < -1 || box.right > winInnerW + 1) {
          violations.push(
            'stage-drawer-offscreen: ' + describe(el) + ' rect=[' + Math.round(box.left) + ',' + Math.round(box.right) + '] viewport=' + winInnerW
          );
        }
      }

      // Check text Range.getClientRects() containment inside element box (2px tolerance)
      const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      let tn;
      while ((tn = walker.nextNode())) {
        if (!tn.nodeValue || !tn.nodeValue.trim()) continue;
        const textParent = tn.parentElement;
        if (!textParent || !isVisible(textParent)) continue;
        const tpStyle = getComputedStyle(textParent);
        const isEllipsized =
          (tpStyle.textOverflow === 'ellipsis' && tpStyle.overflowX === 'hidden') ||
          (cs.textOverflow === 'ellipsis' && cs.overflowX === 'hidden');

        const range = document.createRange();
        range.selectNodeContents(tn);
        const rects = [...range.getClientRects()].filter((r) => r.width > 0.5 && r.height > 0.5);
        for (const r of rects) {
          if (r.top < box.top - 2 || r.bottom > box.bottom + 2) {
            violations.push(
              'text-vertical-overflow: ' + describe(el) +
              ' textY=[' + r.top.toFixed(1) + ',' + r.bottom.toFixed(1) + ']' +
              ' boxY=[' + box.top.toFixed(1) + ',' + box.bottom.toFixed(1) + ']'
            );
            break;
          }
          if (!isEllipsized && (r.left < box.left - 2 || r.right > box.right + 2)) {
            violations.push(
              'text-horizontal-overflow: ' + describe(el) +
              ' textX=[' + r.left.toFixed(1) + ',' + r.right.toFixed(1) + ']' +
              ' boxX=[' + box.left.toFixed(1) + ',' + box.right.toFixed(1) + ']'
            );
            break;
          }
        }
      }
    }

    // Assertion C: Under html.win-app, .win-caption-controls has ZERO intersection with interactive elements or text inside headers/drawers/desktop-bar
    if (mode === 'win-app') {
      const cap = document.querySelector('.win-caption-controls');
      if (!cap || !isVisible(cap)) {
        violations.push('win-caption-missing: .win-caption-controls not visible under html.win-app');
      } else {
        const capRect = cap.getBoundingClientRect();
        const regions = document.querySelectorAll('.page-header, .mobile-header, .autofill-drawer, .stage-drawer.is-open');
        for (const region of regions) {
          if (!isVisible(region)) continue;

          // Interactive descendants
          const interactives = region.querySelectorAll('button, a, input, select, textarea, [role="button"]');
          for (const inter of interactives) {
            if (!isVisible(inter)) continue;
            const ir = inter.getBoundingClientRect();
            if (intersects(capRect, ir, 1)) {
              violations.push(
                'win-caption-collision-interactive: ' + describe(inter) +
                ' rect=[' + Math.round(ir.left) + ',' + Math.round(ir.top) + ',' + Math.round(ir.right) + ',' + Math.round(ir.bottom) + ']' +
                ' vs caption=[' + Math.round(capRect.left) + ',' + Math.round(capRect.top) + ',' + Math.round(capRect.right) + ',' + Math.round(capRect.bottom) + ']'
              );
            }
          }

          // Text nodes (clamped to overflow-hidden ancestor clips so ellipsized tails don't false-positive)
          const getVisibleClip = (el) => {
            let cur = el;
            let left = -Infinity;
            let top = -Infinity;
            let right = Infinity;
            let bottom = Infinity;
            while (cur && cur !== document.documentElement) {
              const st = getComputedStyle(cur);
              if (st.overflowX === 'hidden' || st.overflowX === 'clip') {
                const cr = cur.getBoundingClientRect();
                left = Math.max(left, cr.left);
                right = Math.min(right, cr.right);
              }
              if (st.overflowY === 'hidden' || st.overflowY === 'clip') {
                const cr = cur.getBoundingClientRect();
                top = Math.max(top, cr.top);
                bottom = Math.min(bottom, cr.bottom);
              }
              cur = cur.parentElement;
            }
            return { left, top, right, bottom };
          };

          const tw = document.createTreeWalker(region, NodeFilter.SHOW_TEXT);
          let tn;
          while ((tn = tw.nextNode())) {
            if (!tn.nodeValue || !tn.nodeValue.trim()) continue;
            const tp = tn.parentElement;
            if (!tp || !isVisible(tp)) continue;
            const clip = getVisibleClip(tp);
            const range = document.createRange();
            range.selectNodeContents(tn);
            for (const rawR of range.getClientRects()) {
              if (rawR.width <= 0.5 || rawR.height <= 0.5) continue;
              const r = {
                left: Math.max(rawR.left, clip.left),
                top: Math.max(rawR.top, clip.top),
                right: Math.min(rawR.right, clip.right),
                bottom: Math.min(rawR.bottom, clip.bottom),
              };
              if (r.right - r.left <= 0.5 || r.bottom - r.top <= 0.5) continue;
              if (intersects(capRect, r, 1)) {
                violations.push(
                  'win-caption-collision-text: ' + describe(tp) +
                  ' textRect=[' + Math.round(r.left) + ',' + Math.round(r.top) + ',' + Math.round(r.right) + ',' + Math.round(r.bottom) + ']' +
                  ' vs caption=[' + Math.round(capRect.left) + ',' + Math.round(capRect.top) + ',' + Math.round(capRect.right) + ',' + Math.round(capRect.bottom) + ']'
                );
                break;
              }
            }
          }
        }
      }
    }

    // Assertion D: Adjacent flex siblings in headers / setting rows / card footers / drawers do not overlap
    const flexContainers = document.querySelectorAll([
      '.page-header',
      '.mobile-header',
      '.setting-row',
      '.host-card-top',
      '.host-card-footer',
      '.autofill-drawer-header',
      '.vault-kv-row',
      '.stage-drawer-head',
      '.segmented',
      '.vault-filters',
    ].join(', '));

    for (const container of flexContainers) {
      if (!isVisible(container)) continue;
      const children = [...container.children].filter((child) => {
        if (!isVisible(child)) return false;
        const cs = getComputedStyle(child);
        return cs.position !== 'absolute' && cs.position !== 'fixed';
      });
      const rects = children.map((c) => ({ el: c, rect: c.getBoundingClientRect() }));
      for (let i = 0; i < rects.length; i++) {
        for (let j = i + 1; j < rects.length; j++) {
          const a = rects[i];
          const b = rects[j];
          if (intersects(a.rect, b.rect, 1.5)) {
            violations.push(
              'flex-sibling-overlap in ' + describe(container) + ': ' +
              describe(a.el) + ' overlaps ' + describe(b.el)
            );
          }
        }
      }
    }

    return {
      ok: violations.length === 0,
      violations,
    };
  })()`;
}

async function main() {
  const candidates = findBrowserCandidates();
  const server = await startStaticAndMockServer();
  const browser = await launchBrowser(candidates);
  console.log(`Using headless browser: ${browser.browserBin}`);
  const cdp = new CDPClient(browser.pageWsUrl);

  let totalChecks = 0;
  const failures = [];

  try {
    await cdp.connect();
    cdp.on('Runtime.exceptionThrown', (params) => {
      const d = params?.exceptionDetails;
      const msg = d?.exception?.description || d?.text || JSON.stringify(d);
      console.error(`[BROWSER EXCEPTION] ${msg}`);
    });
    cdp.on('Runtime.consoleAPICalled', (params) => {
      if (params?.type === 'error') {
        const text = (params.args || [])
          .map((a) => a.description ?? a.value ?? a.type)
          .join(' ');
        console.error(`[BROWSER CONSOLE ERROR] ${text}`);
      }
    });
    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');

    // Prime origin once so localStorage can be configured cleanly
    const loadOnce = cdp.waitForEvent('Page.loadEventFired');
    await cdp.send('Page.navigate', { url: `${server.baseUrl}/` });
    await loadOnce;

    for (const locale of LOCALES) {
      console.log(`Auditing locale=${locale}...`);
      const storageLocale = locale === 'pseudo' ? 'en' : locale;
      await cdp.evaluate(`localStorage.setItem('pebble.locale', ${JSON.stringify(storageLocale)}); localStorage.setItem('pebble.theme', 'light');`);
      const loadLocale = cdp.waitForEvent('Page.loadEventFired');
      await cdp.send('Page.navigate', { url: `${server.baseUrl}/` });
      await loadLocale;

      for (const viewport of VIEWPORTS) {
        await cdp.send('Emulation.setDeviceMetricsOverride', {
          width: viewport.width,
          height: viewport.height,
          deviceScaleFactor: 1,
          mobile: viewport.width <= 480,
        });

        for (const mode of MODES) {
          for (const route of ROUTES) {
            const subCases = route === '/desktop' ? [false, true] : [false];

            for (const openAutofill of subCases) {
              const label = `${mode} | ${viewport.width}x${viewport.height} | ${locale} | ${route}${openAutofill ? ' (+autofill)' : ''}`;
              const result = await cdp.evaluate(
                buildAuditScript({ mode, locale, route, openAutofill }),
                label
              );
              totalChecks++;

              if (!result.ok) {
                failures.push({ label, violations: result.violations });
              }
            }
          }
        }
      }
    }
  } finally {
    cdp.close();
    await browser.close();
    await server.close();
  }

  console.log(`Web layout audit completed: ${totalChecks} checks (${failures.length} failed)`);
  if (failures.length > 0) {
    for (const f of failures) {
      console.error(`\n[FAIL] ${f.label}`);
      for (const v of f.violations) {
        console.error(`  - ${v}`);
      }
    }
    process.exit(1);
  }
  console.log('ALL LAYOUT AUDIT CHECKS PASSED (0 violations).');
}

main().catch((err) => {
  console.error('Layout audit crashed:', err);
  process.exit(1);
});
