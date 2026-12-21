import { mountAllPebbles } from './pebble-avatar.js';
import { createReleaseManager } from './modules/releases.js';

const THEME_KEY = 'pebble-site-theme';
const LANG_KEY = 'pebble-site-lang';
const lang = document.documentElement.lang.toLowerCase().startsWith('zh') ? 'zh' : 'en';

const COPY = {
  en: {
    dark: 'Dark',
    light: 'Light',
    copied: 'Copied',
    copy: 'Copy',
    hudCollapse: 'Hide HUD',
    hudExpand: 'Controls',
    trackpad: 'Trackpad',
    touch: 'Direct Touch',
    filled: 'Filled ✓',
    fillNow: 'Autofill',
    steps: {
      handshake: 'Mutual TLS 1.3 + Ed25519 Handshake (34%)',
      decoding: 'WebCodecs Hardware Decoder Ready (78%)',
      ready: '120Hz Stream Locked · Zero-Clipboard Ready (100%)',
    },
  },
  zh: {
    dark: '深色',
    light: '浅色',
    copied: '已复制',
    copy: '复制',
    hudCollapse: '收起控制条',
    hudExpand: '控制条',
    trackpad: '触控板模式',
    touch: '直触模式',
    filled: '已注入 ✓',
    fillNow: '安全填充',
    steps: {
      handshake: 'Ed25519 + 后量子 mTLS 1.3 握手（34%）',
      decoding: 'WebCodecs 硬件解码就绪（78%）',
      ready: '120Hz 画面已锁定 · 零剪贴板就绪（100%）',
    },
  },
};

const T = COPY[lang];

const HOSTS = {
  studio: {
    name: 'Mac Studio · M4 Max',
    shortName: 'Mac Studio',
    transport: lang === 'zh' ? '局域网直连 · QUIC' : 'LAN Direct · QUIC',
    rtt: '1.2 ms',
    rttCompact: '1ms',
    fps: '120 fps',
    fpsCompact: '120 FPS',
    codec: 'HEVC 4K · ScreenCaptureKit',
    windowTitle: 'pebble-remote-desktop — zsh — 144×38',
    promptHost: 'mac-studio',
  },
  gpu: {
    name: 'Linux GPU · RTX 5090',
    shortName: 'Linux GPU',
    transport: lang === 'zh' ? 'P2P QUIC 网格' : 'QUIC P2P Mesh',
    rtt: '11.4 ms',
    rttCompact: '11ms',
    fps: '120 fps',
    fpsCompact: '120 FPS',
    codec: 'AV1 / NVENC · Datagrams',
    windowTitle: 'nvidia-smi · stream-v2 — ssh',
    promptHost: 'rtx-5090-node',
  },
  book: {
    name: 'MacBook Pro · Studio Display',
    shortName: 'MacBook Pro',
    transport: lang === 'zh' ? '局域网 mDNS 自动发现' : 'LAN mDNS Auto-Discovery',
    rtt: '2.1 ms',
    rttCompact: '2ms',
    fps: '60 fps',
    fpsCompact: '60 FPS',
    codec: 'HEVC Retina · Low Power',
    windowTitle: 'PebbleRemoteDesktop.app — SwiftUI',
    promptHost: 'macbook-pro',
  },
};

function initTheme() {
  const btns = document.querySelectorAll('#theme-toggle, [data-theme-toggle]');
  if (!btns.length) return;

  const SUN_SVG =
    '<svg width="15" height="15" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="10" cy="10" r="3.6"/><path d="M10 2.2v1.9M10 15.9v1.9M2.2 10h1.9M15.9 10h1.9M4.5 4.5l1.35 1.35M14.15 14.15l1.35 1.35M15.5 4.5l-1.35 1.35M5.85 14.15L4.5 15.5"/></svg>';
  const MOON_SVG =
    '<svg width="15" height="15" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M16.4 12.6A6.8 6.8 0 0 1 7.4 3.6a7 7 0 1 0 9 9z"/></svg>';

  function applyTheme(next, { persist = false } = {}) {
    document.documentElement.setAttribute('data-theme', next);
    if (persist) {
      try {
        localStorage.setItem(THEME_KEY, next);
      } catch {
        // Ignore storage error
      }
    }
    syncUI();
    window.dispatchEvent(new CustomEvent('pebble-theme-change', { detail: { theme: next } }));
  }

  function syncUI() {
    const isDark = document.documentElement.getAttribute('data-theme') === 'dark';
    const label = isDark ? T.light : T.dark;
    const aria =
      lang === 'zh'
        ? isDark
          ? '切换为浅色模式'
          : '切换为深色模式'
        : isDark
          ? 'Switch to light mode'
          : 'Switch to dark mode';
    btns.forEach((b) => {
      b.innerHTML = `${isDark ? SUN_SVG : MOON_SVG}<span>${label}</span>`;
      b.setAttribute('aria-pressed', String(isDark));
      b.setAttribute('aria-label', aria);
    });
  }

  syncUI();

  btns.forEach((b) => {
    b.addEventListener('click', (e) => {
      if (e.shiftKey) {
        try {
          localStorage.removeItem(THEME_KEY);
        } catch {}
        const sysDark =
          window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
        applyTheme(sysDark ? 'dark' : 'light', { persist: false });
        return;
      }
      const isDark = document.documentElement.getAttribute('data-theme') === 'dark';
      applyTheme(isDark ? 'light' : 'dark', { persist: true });
    });
  });

  if (window.matchMedia) {
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    const onSysChange = (ev) => {
      let saved = null;
      try {
        saved = localStorage.getItem(THEME_KEY);
      } catch {}
      if (saved !== 'dark' && saved !== 'light') {
        applyTheme(ev.matches ? 'dark' : 'light', { persist: false });
      }
    };
    if (typeof mq.addEventListener === 'function') {
      mq.addEventListener('change', onSysChange);
    }
  }
}

function initMobileMenu() {
  const btn = document.getElementById('mobile-menu-toggle');
  const drawer = document.getElementById('mobile-nav-drawer');
  if (!btn || !drawer) return;

  const iconOpen = btn.querySelector('.mobile-menu-icon-open');
  const iconClose = btn.querySelector('.mobile-menu-icon-close');

  function setOpen(open) {
    btn.setAttribute('aria-expanded', String(open));
    drawer.hidden = !open;
    drawer.classList.toggle('is-open', open);
    if (iconOpen) iconOpen.style.display = open ? 'none' : 'block';
    if (iconClose) iconClose.style.display = open ? 'block' : 'none';
  }

  btn.addEventListener('click', () => {
    setOpen(drawer.hidden);
  });

  drawer.querySelectorAll('a').forEach((link) => {
    link.addEventListener('click', () => setOpen(false));
  });

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && !drawer.hidden) setOpen(false);
  });
}

function initNavScroll() {
  const nav = document.querySelector('.nav-wrap');
  if (!nav) return;
  const onScroll = () => {
    nav.classList.toggle('is-scrolled', window.scrollY > 10);
  };
  window.addEventListener('scroll', onScroll, { passive: true });
  onScroll();
}

function initCopyButtons() {
  document.querySelectorAll('[data-copy-target]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const targetId = btn.getAttribute('data-copy-target');
      const target = targetId ? document.getElementById(targetId) : null;
      if (!target) return;
      const text = target.textContent.trim();
      try {
        if (navigator.clipboard && navigator.clipboard.writeText) {
          await navigator.clipboard.writeText(text);
        }
      } catch {
        // Fallback silently
      }
      const prev = btn.textContent;
      btn.textContent = T.copied;
      btn.classList.add('is-copied', 'pebble-copy-pop');
      window.setTimeout(() => {
        btn.textContent = prev || T.copy;
        btn.classList.remove('is-copied', 'pebble-copy-pop');
      }, 1500);
    });
  });
}

function initRemoteStage() {
  const stage = document.getElementById('rd-stage');
  if (!stage) return;

  const fill = document.getElementById('connect-fill');
  const statusSub = document.getElementById('connect-sub');
  const connectTitle = document.getElementById('connect-title');
  const nodes = stage.querySelectorAll('[data-connect-node]');
  const backBtn = document.getElementById('stage-back-btn');
  const zoomBtn = document.getElementById('stage-zoom-btn');
  const modeBtn = document.getElementById('hud-mode-btn');
  const kbBtn = document.getElementById('hud-kb-btn');
  const keybar = document.getElementById('stage-keybar');
  const audioBtn = document.getElementById('hud-audio-btn');
  const moreBtn = document.getElementById('hud-more-btn');
  const moreMenu = document.getElementById('stage-more-menu');
  const curtainBtn = document.getElementById('stage-menu-curtain');
  const curtainState = document.getElementById('stage-curtain-state');
  const viewOnlyBtn = document.getElementById('stage-menu-viewonly');
  const viewOnlyState = document.getElementById('stage-viewonly-state');
  const refreshBtn = document.getElementById('stage-menu-refresh');
  const autofillBtn = document.getElementById('hud-autofill-btn');
  const autofillCard = document.getElementById('stage-autofill-card');
  const autofillClose = document.getElementById('stage-autofill-close');
  const autofillExec = document.getElementById('stage-autofill-exec');
  const totpCopyBtn = document.getElementById('stage-totp-copy');
  const totpCodeEl = document.getElementById('stage-totp-code');
  const totpTimerEl = document.getElementById('stage-totp-timer');
  const replayBtn = document.getElementById('stage-replay-btn');
  const hostTabs = document.querySelectorAll('[data-host-id]');

  const hostLabel = document.getElementById('stage-host-name');
  const transportLabel = document.getElementById('stage-transport');
  const rttLabel = document.getElementById('stage-rtt');
  const fpsLabel = document.getElementById('stage-fps');
  const codecLabel = document.getElementById('stage-codec');
  const winTitleLabel = document.getElementById('stage-win-title');
  const hudTelemetry = document.getElementById('hud-telemetry');

  let currentHost = 'studio';
  let timers = [];
  let isTrackpad = true;
  let audioEnabled = false;
  let curtainEnabled = false;
  let viewOnlyEnabled = false;
  const ZOOM_LEVELS = ['1.0', '1.5', '2.0'];
  let zoomIdx = 0;

  function clearTimers() {
    timers.forEach((id) => window.clearTimeout(id));
    timers = [];
  }

  function closePopovers(except) {
    if (except !== 'autofill' && autofillCard && autofillBtn) {
      autofillCard.hidden = true;
      autofillBtn.classList.remove('is-active');
      autofillBtn.setAttribute('aria-expanded', 'false');
    }
    if (except !== 'kb' && keybar && kbBtn) {
      keybar.hidden = true;
      kbBtn.classList.remove('is-active');
      kbBtn.setAttribute('aria-expanded', 'false');
    }
    if (except !== 'more' && moreMenu && moreBtn) {
      moreMenu.hidden = true;
      moreBtn.classList.remove('is-active');
      moreBtn.setAttribute('aria-expanded', 'false');
    }
  }

  function applyHostMeta(hostKey) {
    const h = HOSTS[hostKey] || HOSTS.studio;
    currentHost = hostKey;
    stage.setAttribute('data-host', hostKey);
    if (hostLabel) hostLabel.textContent = h.shortName || h.name;
    if (connectTitle) connectTitle.textContent = h.name;
    if (transportLabel) transportLabel.textContent = h.transport;
    if (rttLabel) rttLabel.textContent = h.rtt;
    if (fpsLabel) fpsLabel.textContent = h.fps;
    if (codecLabel) codecLabel.textContent = h.codec;
    if (winTitleLabel) winTitleLabel.textContent = h.windowTitle;
    if (hudTelemetry) hudTelemetry.textContent = `${h.fpsCompact || h.fps} · ${h.rttCompact || h.rtt}`;
    const drawerTel = document.getElementById('stage-drawer-telemetry');
    if (drawerTel) drawerTel.textContent = `${h.codec.split(' ')[0]} · ${h.fpsCompact || h.fps} · ${h.rtt}`;

    hostTabs.forEach((tab) => {
      const active = tab.getAttribute('data-host-id') === hostKey;
      tab.classList.toggle('is-active', active);
      tab.setAttribute('aria-selected', String(active));
    });
  }

  function setProgressStep(step) {
    stage.setAttribute('data-step', step);
    const pct = step === 'handshake' ? '34%' : step === 'decoding' ? '78%' : '100%';
    if (fill) fill.style.width = pct;
    if (statusSub) statusSub.textContent = T.steps[step] || '';

    const order = ['handshake', 'decoding', 'ready'];
    const idx = order.indexOf(step);
    nodes.forEach((node) => {
      const key = node.getAttribute('data-connect-node');
      const nIdx = order.indexOf(key);
      node.classList.toggle('is-active', nIdx === idx);
      node.classList.toggle('is-done', nIdx < idx || (step === 'ready' && nIdx === 2));
    });
  }

  function runConnectSequence(hostKey) {
    clearTimers();
    applyHostMeta(hostKey);
    closePopovers(null);

    const reduced =
      window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    if (reduced) {
      setProgressStep('ready');
      stage.setAttribute('data-state', 'ready');
      return;
    }

    stage.setAttribute('data-state', 'connecting');
    setProgressStep('handshake');

    timers.push(
      window.setTimeout(() => {
        setProgressStep('decoding');
      }, 620),
    );
    timers.push(
      window.setTimeout(() => {
        setProgressStep('ready');
      }, 1220),
    );
    timers.push(
      window.setTimeout(() => {
        stage.setAttribute('data-state', 'ready');
      }, 1520),
    );
  }

  hostTabs.forEach((tab) => {
    tab.addEventListener('click', () => {
      const id = tab.getAttribute('data-host-id');
      if (id) runConnectSequence(id);
    });
  });

  if (replayBtn) {
    replayBtn.addEventListener('click', () => runConnectSequence(currentHost));
  }

  if (backBtn) {
    backBtn.addEventListener('click', () => {
      const hostsTab = document.querySelector('[data-app-view="hosts"]');
      if (hostsTab) hostsTab.click();
    });
  }

  if (zoomBtn) {
    zoomBtn.addEventListener('click', () => {
      zoomIdx = (zoomIdx + 1) % ZOOM_LEVELS.length;
      const z = ZOOM_LEVELS[zoomIdx];
      stage.setAttribute('data-zoom', z);
      const zVal = document.getElementById('stage-zoom-val');
      if (zVal) zVal.textContent = `${z}×`;
      else zoomBtn.textContent = `${z}×`;
      zoomBtn.classList.toggle('is-zoomed', z !== '1.0');
    });
  }

  if (modeBtn) {
    modeBtn.addEventListener('click', () => {
      isTrackpad = !isTrackpad;
      stage.setAttribute('data-trackpad', String(isTrackpad));
      modeBtn.classList.toggle('is-active', isTrackpad);
      modeBtn.setAttribute('aria-pressed', String(isTrackpad));
    });
  }

  if (kbBtn && keybar) {
    kbBtn.addEventListener('click', () => {
      const willOpen = keybar.hidden;
      closePopovers('kb');
      keybar.hidden = !willOpen;
      kbBtn.classList.toggle('is-active', willOpen);
      kbBtn.setAttribute('aria-expanded', String(willOpen));
    });
  }

  if (audioBtn) {
    audioBtn.addEventListener('click', () => {
      audioEnabled = !audioEnabled;
      audioBtn.classList.toggle('is-active', audioEnabled);
      audioBtn.setAttribute('aria-pressed', String(audioEnabled));
    });
  }

  if (moreBtn && moreMenu) {
    moreBtn.addEventListener('click', () => {
      const willOpen = moreMenu.hidden;
      closePopovers('more');
      moreMenu.hidden = !willOpen;
      moreBtn.classList.toggle('is-active', willOpen);
      moreBtn.setAttribute('aria-expanded', String(willOpen));
    });
  }

  if (curtainBtn && curtainState) {
    curtainBtn.addEventListener('click', () => {
      curtainEnabled = !curtainEnabled;
      curtainState.textContent = curtainEnabled ? (lang === 'zh' ? '开启' : 'On') : (lang === 'zh' ? '关闭' : 'Off');
      stage.classList.toggle('is-curtain', curtainEnabled);
    });
  }

  if (viewOnlyBtn && viewOnlyState) {
    viewOnlyBtn.addEventListener('click', () => {
      viewOnlyEnabled = !viewOnlyEnabled;
      viewOnlyState.textContent = viewOnlyEnabled ? (lang === 'zh' ? '开启' : 'On') : (lang === 'zh' ? '关闭' : 'Off');
      stage.classList.toggle('is-viewonly', viewOnlyEnabled);
    });
  }

  if (refreshBtn) {
    refreshBtn.addEventListener('click', () => {
      closePopovers(null);
      runConnectSequence(currentHost);
    });
  }

  if (autofillBtn && autofillCard) {
    autofillBtn.addEventListener('click', () => {
      const willOpen = autofillCard.hidden;
      closePopovers('autofill');
      autofillCard.hidden = !willOpen;
      autofillBtn.classList.toggle('is-active', willOpen);
      autofillBtn.setAttribute('aria-expanded', String(willOpen));
    });
  }

  if (autofillClose && autofillCard && autofillBtn) {
    autofillClose.addEventListener('click', () => {
      autofillCard.hidden = true;
      autofillBtn.classList.remove('is-active');
      autofillBtn.setAttribute('aria-expanded', 'false');
    });
  }

  if (autofillExec) {
    autofillExec.addEventListener('click', () => {
      autofillExec.textContent = T.filled;
      autofillExec.classList.add('is-ok', 'pebble-copy-pop');
      window.setTimeout(() => {
        autofillExec.textContent = T.fillNow;
        autofillExec.classList.remove('is-ok', 'pebble-copy-pop');
      }, 1600);
    });
  }

  if (totpCopyBtn && totpCodeEl) {
    totpCopyBtn.addEventListener('click', async () => {
      try {
        if (navigator.clipboard && navigator.clipboard.writeText) {
          await navigator.clipboard.writeText(totpCodeEl.textContent.replace(/\s+/g, ''));
        }
      } catch {
        // Ignore clipboard errors
      }
      totpCopyBtn.textContent = T.copied;
      totpCopyBtn.classList.add('is-ok', 'pebble-copy-pop');
      window.setTimeout(() => {
        totpCopyBtn.textContent = T.copy;
        totpCopyBtn.classList.remove('is-ok', 'pebble-copy-pop');
      }, 1400);
    });
  }

  // Subtle live TOTP countdown (pauses when tab is hidden)
  function updateTotpTick() {
    if (document.hidden) return;
    const sec = 30 - (Math.floor(Date.now() / 1000) % 30);
    if (totpTimerEl) totpTimerEl.textContent = `${sec}s`;
    const vaultTimerEl = document.getElementById('prd-v-timer');
    if (vaultTimerEl) vaultTimerEl.textContent = `${sec}s`;
  }
  updateTotpTick();
  window.setInterval(updateTotpTick, 1000);


  // Scheme B1 Edge Sliver + Control Center Drawer
  const edgeTrigger = document.getElementById('stage-edge-trigger');
  const drawer = document.getElementById('stage-control-drawer');
  const drawerBackdrop = document.getElementById('stage-drawer-backdrop');
  const drawerClose = document.getElementById('stage-drawer-close');
  const edgeSideBtn = document.getElementById('stage-edge-side-btn');
  const edgeSideVal = document.getElementById('stage-edge-side-val');
  let edgeSide = 'right';

  function setDrawerOpen(open) {
    if (!drawer || !edgeTrigger) return;
    drawer.classList.toggle('is-open', open);
    drawer.setAttribute('aria-hidden', String(!open));
    edgeTrigger.setAttribute('aria-expanded', String(open));
    if (drawerBackdrop) drawerBackdrop.hidden = !open;
  }

  if (edgeTrigger) edgeTrigger.addEventListener('click', () => setDrawerOpen(true));
  if (drawerClose) drawerClose.addEventListener('click', () => setDrawerOpen(false));
  if (drawerBackdrop) drawerBackdrop.addEventListener('click', () => setDrawerOpen(false));
  if (edgeSideBtn && drawer && edgeTrigger) {
    edgeSideBtn.addEventListener('click', () => {
      edgeSide = edgeSide === 'right' ? 'left' : 'right';
      drawer.classList.toggle('edge-left', edgeSide === 'left');
      drawer.classList.toggle('edge-right', edgeSide === 'right');
      edgeTrigger.classList.toggle('edge-left', edgeSide === 'left');
      edgeTrigger.classList.toggle('edge-right', edgeSide === 'right');
      if (edgeSideVal) {
        edgeSideVal.textContent = edgeSide === 'left'
          ? (lang === 'zh' ? '左侧' : 'Left')
          : (lang === 'zh' ? '右侧' : 'Right');
      }
    });
  }

  // Start initial connect animation cleanly
  runConnectSequence('studio');

  return { runConnectSequence };
}

function initLangToggle() {
  const toggle = document.getElementById('lang-toggle');
  if (!toggle) return;
  toggle.addEventListener('click', () => {
    const nextLang = lang === 'zh' ? 'en' : 'zh';
    try {
      localStorage.setItem(LANG_KEY, nextLang);
    } catch {
      // Ignore storage error
    }
  });
}

function initAppShell(stageApi) {
  const frame = document.getElementById('prd-app-frame');
  if (!frame) return;

  const navItems = frame.querySelectorAll('[data-app-view]');
  const panels = frame.querySelectorAll('[data-view-panel]');

  function setView(viewName) {
    navItems.forEach((btn) => {
      const active = btn.getAttribute('data-app-view') === viewName;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-selected', String(active));
    });
    panels.forEach((panel) => {
      const active = panel.getAttribute('data-view-panel') === viewName;
      panel.hidden = !active;
      panel.classList.toggle('is-active', active);
    });
  }

  navItems.forEach((btn) => {
    btn.addEventListener('click', () => {
      const target = btn.getAttribute('data-app-view');
      if (target) setView(target);
    });
  });

  // Connect buttons on Computers view jump into Remote Desktop Stage and connect that host
  frame.querySelectorAll('[data-connect-host]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const hostId = btn.getAttribute('data-connect-host') || 'studio';
      setView('desktop');
      if (stageApi && typeof stageApi.runConnectSequence === 'function') {
        stageApi.runConnectSequence(hostId);
      }
    });
  });

  // Unified QR Pairing toggle on Computers view
  const qrBtn = document.getElementById('prd-qr-toggle');
  const qrCard = document.getElementById('prd-qr-card');
  if (qrBtn && qrCard) {
    qrBtn.addEventListener('click', () => {
      qrCard.hidden = !qrCard.hidden;
    });
  }

  // Post-Quantum Vault master-detail switcher & reveal toggle
  const VAULT_ITEMS = {
    admin: {
      title: lang === 'zh' ? 'macOS 系统解锁' : 'macOS Admin Unlock',
      kind: 'system_key · os_password',
      user: 'mac-studio.local',
      secret: 'pb-os-unlock-demo-9f2a',
      totp: '482 917',
    },
    github: {
      title: 'GitHub · jarvisluk',
      kind: 'website_login · totp',
      user: 'jarvisluk',
      secret: 'gh-demo-pass-k8m2x9',
      totp: '913 405',
    },
    ssh: {
      title: 'rtx-5090-node · Ed25519',
      kind: 'ssh_key · mlkem768x25519',
      user: 'ssh-ed25519 AAAAC3NzaC1lZDI1...',
      secret: 'ephemeral-agent-sock-only',
      totp: '—',
    },
    apple: {
      title: 'Apple Developer',
      kind: 'website_login · passkey',
      user: 'dev@jarvisluk.dev',
      secret: 'apple-dev-demo-7p3q1w',
      totp: '604 281',
    },
  };

  let activeVaultId = 'admin';
  let secretRevealed = false;
  const vTitle = document.getElementById('prd-v-title');
  const vKind = document.getElementById('prd-v-kind');
  const vUser = document.getElementById('prd-v-user');
  const vSecret = document.getElementById('prd-v-secret');
  const vTotp = document.getElementById('prd-v-totp');
  const vReveal = document.getElementById('prd-v-reveal');
  const vRows = frame.querySelectorAll('[data-vault-id]');

  function renderVaultDetail() {
    const item = VAULT_ITEMS[activeVaultId] || VAULT_ITEMS.admin;
    if (vTitle) vTitle.textContent = item.title;
    if (vKind) vKind.textContent = item.kind;
    if (vUser) vUser.textContent = item.user;
    if (vSecret) vSecret.textContent = secretRevealed ? item.secret : '••••••••••••••••';
    if (vTotp) vTotp.textContent = item.totp;
    if (vReveal) vReveal.textContent = secretRevealed ? (lang === 'zh' ? '隐藏' : 'Hide') : (lang === 'zh' ? '显示' : 'Reveal');
    vRows.forEach((row) => {
      row.classList.toggle('is-active', row.getAttribute('data-vault-id') === activeVaultId);
    });
  }

  vRows.forEach((row) => {
    row.addEventListener('click', () => {
      activeVaultId = row.getAttribute('data-vault-id') || 'admin';
      secretRevealed = false;
      renderVaultDetail();
    });
  });

  if (vReveal) {
    vReveal.addEventListener('click', () => {
      secretRevealed = !secretRevealed;
      renderVaultDetail();
    });
  }


  // Interactive Terminal mock view
  const termOut = document.getElementById('prd-term-output');
  const termTabs = frame.querySelectorAll('[data-term-host]');
  const termCmds = frame.querySelectorAll('[data-term-cmd]');
  let activeTermHost = 'studio';
  const TERM_PROMPTS = {
    studio: 'zippy@mac-studio ~ %',
    gpu: 'zippy@rtx-5090-node ~ $',
    book: 'zippy@macbook-pro ~ %',
  };
  function renderTermOutput(cmdKey) {
    if (!termOut) return;
    const h = HOSTS[activeTermHost] || HOSTS.studio;
    const prompt = TERM_PROMPTS[activeTermHost] || TERM_PROMPTS.studio;
    if (cmdKey === 'peers') {
      termOut.innerHTML = `<span class="c-dim">${prompt}</span> pebble mesh peers\n` +
        `<span class="c-green">●</span> mac-studio       LAN Direct   1.2 ms   mTLS 1.3\n` +
        `<span class="c-blue">●</span> rtx-5090-node    QUIC P2P    11.4 ms   mTLS 1.3\n` +
        `<span class="c-green">●</span> macbook-pro      LAN mDNS     2.1 ms   Linked Pebble`;
    } else if (cmdKey === 'uname') {
      const osLine = activeTermHost === 'gpu'
        ? 'Linux rtx-5090-node 6.8.0-generic x86_64 GNU/Linux'
        : 'Darwin Kernel Version 25.0.0 arm64';
      termOut.innerHTML = `<span class="c-dim">${prompt}</span> uname -a\n${osLine}`;
    } else {
      termOut.innerHTML = `<span class="c-dim">${prompt}</span> pebble-remote-desktop status\n` +
        `<span class="c-green">●</span> transport   <span class="c-blue">${h.transport} (${h.rtt})</span>\n` +
        `<span class="c-green">●</span> video       ${h.codec}\n` +
        `<span class="c-green">●</span> peers       3 ${lang === 'zh' ? '在线' : 'online'} (mTLS 1.3 + Ed25519)`;
    }
  }
  termTabs.forEach((btn) => {
    btn.addEventListener('click', () => {
      activeTermHost = btn.getAttribute('data-term-host') || 'studio';
      termTabs.forEach((t) => t.classList.toggle('is-active', t === btn));
      renderTermOutput('status');
    });
  });
  termCmds.forEach((btn) => {
    btn.addEventListener('click', () => {
      renderTermOutput(btn.getAttribute('data-term-cmd') || 'status');
    });
  });

  // Interactive switches in Settings view
  frame.querySelectorAll('.prd-switch').forEach((sw) => {
    sw.addEventListener('click', () => {
      const next = !sw.classList.contains('is-on');
      sw.classList.toggle('is-on', next);
      sw.setAttribute('aria-checked', String(next));
    });
  });
}

function initSasDemo() {
  const container = document.getElementById('sas-digits');
  const btn = document.getElementById('sas-regen-btn');
  if (!container || !btn) return;

  function renderCode(digits) {
    container.innerHTML = '';
    digits.split('').forEach((d, idx) => {
      const span = document.createElement('span');
      span.className = 'sas-digit pebble-sas-digit';
      span.style.setProperty('--sas-i', String(idx));
      span.textContent = d;
      container.append(span);
    });
  }

  btn.addEventListener('click', () => {
    const num = String(Math.floor(100000 + Math.random() * 900000));
    renderCode(num);
  });
}

function initShowcaseGallery() {
  const gallery = document.getElementById('showcase-gallery');
  if (!gallery) return;

  const tabs = Array.from(gallery.querySelectorAll('[data-showcase-tab]'));
  const panels = Array.from(gallery.querySelectorAll('[data-showcase-panel]'));
  const lightbox = document.getElementById('showcase-lightbox');
  const lbImg = document.getElementById('showcase-lb-img');
  const lbCaption = document.getElementById('showcase-lb-caption');
  const lbPrev = document.getElementById('showcase-lb-prev');
  const lbNext = document.getElementById('showcase-lb-next');
  const lbClose = document.getElementById('showcase-lb-close');

  let activeTab = 'combo';
  let activeItems = [];
  let activeIdx = 0;

  function currentThemeKey() {
    return document.documentElement.getAttribute('data-theme') === 'dark' ? 'dark' : 'light';
  }

  function resolveCardSrc(card) {
    const theme = currentThemeKey();
    return card.getAttribute(theme === 'dark' ? 'data-dark-src' : 'data-light-src') || '';
  }

  function setTab(key) {
    activeTab = key;
    tabs.forEach((t) => {
      const on = t.getAttribute('data-showcase-tab') === key;
      t.classList.toggle('is-active', on);
      t.setAttribute('aria-selected', String(on));
    });
    panels.forEach((p) => {
      const on = p.getAttribute('data-showcase-panel') === key;
      p.hidden = !on;
      p.classList.toggle('is-active', on);
    });
  }

  tabs.forEach((t) => {
    t.addEventListener('click', () => {
      const key = t.getAttribute('data-showcase-tab');
      if (key) setTab(key);
    });
  });

  function renderLightbox() {
    if (!lightbox || !lbImg || !activeItems.length) return;
    const card = activeItems[activeIdx];
    const src = resolveCardSrc(card);
    const title = card.getAttribute('data-caption') || '';
    lbImg.src = src;
    lbImg.alt = title;
    if (lbCaption) {
      lbCaption.textContent = `[${activeIdx + 1} / ${activeItems.length}] ${title}`;
    }
  }

  function openLightbox(panelEl, idx) {
    if (!lightbox) return;
    activeItems = Array.from(panelEl.querySelectorAll('.showcase-card'));
    if (!activeItems.length) return;
    activeIdx = Math.max(0, Math.min(idx, activeItems.length - 1));
    renderLightbox();
    lightbox.hidden = false;
    document.body.style.overflow = 'hidden';
  }

  function closeLightbox() {
    if (!lightbox || lightbox.hidden) return;
    lightbox.hidden = true;
    document.body.style.overflow = '';
  }

  function stepLightbox(delta) {
    if (!activeItems.length) return;
    activeIdx = (activeIdx + delta + activeItems.length) % activeItems.length;
    renderLightbox();
  }

  panels.forEach((panel) => {
    const cards = Array.from(panel.querySelectorAll('.showcase-card'));
    cards.forEach((card, idx) => {
      card.addEventListener('click', () => openLightbox(panel, idx));
      card.addEventListener('keydown', (e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          openLightbox(panel, idx);
        }
      });
    });
  });

  lbPrev?.addEventListener('click', (e) => {
    e.stopPropagation();
    stepLightbox(-1);
  });
  lbNext?.addEventListener('click', (e) => {
    e.stopPropagation();
    stepLightbox(1);
  });
  lbClose?.addEventListener('click', closeLightbox);
  lightbox?.addEventListener('click', (e) => {
    if (e.target === lightbox) closeLightbox();
  });

  document.addEventListener('keydown', (e) => {
    if (!lightbox || lightbox.hidden) return;
    if (e.key === 'Escape') closeLightbox();
    if (e.key === 'ArrowLeft') stepLightbox(-1);
    if (e.key === 'ArrowRight') stepLightbox(1);
  });

  window.addEventListener('pebble-theme-change', () => {
    if (lightbox && !lightbox.hidden) renderLightbox();
  });

  setTab(activeTab);
}

async function boot() {
  mountAllPebbles(document);
  initLangToggle();
  initTheme();
  initMobileMenu();
  initNavScroll();
  initCopyButtons();
  const stageApi = initRemoteStage();
  initAppShell(stageApi);
  initSasDemo();
  initShowcaseGallery();

  const releases = createReleaseManager({ lang });
  await releases.detectDevicePlatform();
  releases.renderDownloadTargets();
  releases.fetchLatestRelease();
}

boot();
