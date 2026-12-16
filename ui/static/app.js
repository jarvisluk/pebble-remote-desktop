(() => {
  'use strict';

  // ---------------------------------------------------------------------------
  // State
  // ---------------------------------------------------------------------------
  const state = {
    view: 'computers', // 'computers' | 'desktop'
    info: null,
    displays: [],
    selectedDisplay: '',
    fps: 30,

    // Pebble Mesh Computers
    peers: [],
    activePeer: null,
    activeTarget: 'local',
    activeDesktopTarget: 'local',
    previewTimer: null,

    // macOS Permissions (GET /api/desktop/permissions)
    permissionsPlatform: '',
    permissionsItems: {
      screen_recording: 'unknown',
      accessibility: 'unknown',
    },

    // Transport (Desktop V2 Video, Control, Audio WebSockets + HTTP Fallback)
    ws: null,
    controlWs: null,
    audioWs: null,
    controlInputSeq: 0,
    transportMode: 'connecting', // 'ws' | 'http' | 'connecting' | 'offline'
    reconnectTimer: null,
    reconnectAttempts: 0,
    pollTimer: null,
    pollInFlight: false,
    frameCountWindow: 0,
    lastFpsTick: performance.now(),
    hasReceivedFrame: false,
    screenPermissionBlocked: false,

    // Mouse move throttling
    pendingMouseMove: null,
    mouseMoveRaf: 0,

    // Drawer & Tabs (collapsed by default for canvas-first remote desktop)
    drawerOpen: false,
    activeTab: 'autofill',

    // Autofill
    focusContext: null,
    isSecureField: false,
    focusHash: '',
    matchResult: { candidates: [], ambiguous: false },

    // Confirmation Modal (Autofill)
    activeChallenge: null,
    activeCandidate: null,
    challengeTimer: null,
    challengeTotalMs: 30000,

    // Vault & TOTP & Two-Step Delete
    vaultItems: [],
    totpCache: new Map(), // itemId -> { code, remainingSec, period, fetchedAt }
    totpTickTimer: null,
    openOverflowItemId: null,
    pendingDeleteItem: null,

    // Audit
    auditEvents: [],
  };

  // ---------------------------------------------------------------------------
  // DOM References
  // ---------------------------------------------------------------------------
  const el = {
    btnNavComputers: document.getElementById('btn-nav-computers'),
    navBreadcrumbSep: document.getElementById('nav-breadcrumb-sep'),
    btnBackComputers: document.getElementById('btn-back-computers'),
    hostBadge: document.getElementById('host-badge'),
    sessionControls: document.getElementById('session-controls'),
    displaySelect: document.getElementById('display-select'),
    fpsSelect: document.getElementById('fps-select'),
    connPill: document.getElementById('conn-pill'),
    permScreenPill: document.getElementById('perm-screen-pill'),
    permAxPill: document.getElementById('perm-ax-pill'),
    autofillKbd: document.getElementById('autofill-kbd'),

    btnSmartAutofill: document.getElementById('btn-smart-autofill'),
    btnToggleDrawer: document.getElementById('btn-toggle-drawer'),
    btnCloseDrawer: document.getElementById('btn-close-drawer'),
    btnFullscreen: document.getElementById('btn-fullscreen'),
    btnOverlayBack: document.getElementById('btn-overlay-back'),
    btnOverlayRetry: document.getElementById('btn-overlay-retry'),

    // Permissions Banner
    permissionsBanner: document.getElementById('permissions-banner'),
    permBannerTitle: document.getElementById('perm-banner-title'),
    permBannerDesc: document.getElementById('perm-banner-desc'),
    permChipScreen: document.getElementById('perm-chip-screen'),
    permChipAx: document.getElementById('perm-chip-ax'),
    btnPermRequest: document.getElementById('btn-perm-request'),
    btnPermRefresh: document.getElementById('btn-perm-refresh'),

    // Computers Home
    computersHome: document.getElementById('computers-home'),
    computersSubtitle: document.getElementById('computers-subtitle'),
    btnRefreshPeers: document.getElementById('btn-refresh-peers'),
    computersGrid: document.getElementById('computers-grid'),

    // Remote Desktop Viewport
    viewportPane: document.getElementById('viewport-pane'),
    canvas: document.getElementById('desktop-canvas'),
    overlay: document.getElementById('viewport-overlay'),
    overlayPebbleStage: document.getElementById('overlay-pebble-stage'),
    overlayTitle: document.getElementById('overlay-title'),
    overlayDesc: document.getElementById('overlay-desc'),
    hudResolution: document.getElementById('hud-resolution'),
    hudFps: document.getElementById('hud-fps'),
    hudInput: document.getElementById('hud-input'),

    drawer: document.getElementById('side-drawer'),
    tabButtons: Array.from(document.querySelectorAll('.tab-btn')),
    tabPanels: {
      autofill: document.getElementById('tab-autofill'),
      vault: document.getElementById('tab-vault'),
      audit: document.getElementById('tab-audit'),
    },

    // Autofill tab
    btnProbeFocus: document.getElementById('btn-probe-focus'),
    focusSecurityBadge: document.getElementById('focus-security-badge'),
    focusApp: document.getElementById('focus-app'),
    focusWindow: document.getElementById('focus-window'),
    focusUrl: document.getElementById('focus-url'),
    focusRole: document.getElementById('focus-role'),
    fillModeSelect: document.getElementById('fill-mode-select'),
    autoSubmitToggle: document.getElementById('auto-submit-toggle'),
    ambiguousBanner: document.getElementById('ambiguous-banner'),
    candidateCount: document.getElementById('candidate-count'),
    candidateList: document.getElementById('candidate-list'),

    // Vault tab
    vaultSearch: document.getElementById('vault-search'),
    btnToggleAddForm: document.getElementById('btn-toggle-add-form'),
    btnCancelAdd: document.getElementById('btn-cancel-add'),
    addForm: document.getElementById('add-credential-form'),
    credKind: document.getElementById('cred-kind'),
    credSubtypeWrap: document.getElementById('cred-subtype-wrap'),
    credSubtype: document.getElementById('cred-subtype'),
    credTitle: document.getElementById('cred-title'),
    credUsername: document.getElementById('cred-username'),
    credPassword: document.getElementById('cred-password'),
    credUrl: document.getElementById('cred-url'),
    credHosts: document.getElementById('cred-hosts'),
    credNodeId: document.getElementById('cred-node-id'),
    credTotp: document.getElementById('cred-totp'),
    btnSaveCredential: document.getElementById('btn-save-credential'),
    vaultCount: document.getElementById('vault-count'),
    vaultList: document.getElementById('vault-list'),

    // Audit tab
    btnRefreshAudit: document.getElementById('btn-refresh-audit'),
    auditList: document.getElementById('audit-list'),

    // Autofill Confirmation modal
    confirmModal: document.getElementById('confirm-modal'),
    confirmNonSecureWarning: document.getElementById('confirm-nonsecure-warning'),
    confirmItemTitle: document.getElementById('confirm-item-title'),
    confirmItemUser: document.getElementById('confirm-item-user'),
    confirmTargetNode: document.getElementById('confirm-target-node'),
    confirmMode: document.getElementById('confirm-mode'),
    confirmSubmit: document.getElementById('confirm-submit'),
    confirmFocusHash: document.getElementById('confirm-focus-hash'),
    confirmTtlText: document.getElementById('confirm-ttl-text'),
    confirmTtlBar: document.getElementById('confirm-ttl-bar'),
    btnConfirmCancel: document.getElementById('btn-confirm-cancel'),
    btnConfirmReissue: document.getElementById('btn-confirm-reissue'),
    btnConfirmExecute: document.getElementById('btn-confirm-execute'),

    // Vault Two-Step Delete Confirmation modal
    deleteConfirmModal: document.getElementById('delete-confirm-modal'),
    deleteModalItemTitle: document.getElementById('delete-modal-item-title'),
    deleteModalItemSub: document.getElementById('delete-modal-item-sub'),
    btnDeleteCancel: document.getElementById('btn-delete-cancel'),
    btnDeleteConfirm: document.getElementById('btn-delete-confirm'),

    toastContainer: document.getElementById('toast-container'),
  };

  const ctx = el.canvas.getContext('2d');

  // ---------------------------------------------------------------------------
  // Utilities
  // ---------------------------------------------------------------------------
  const isMac = /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);

  function escapeHtml(value) {
    return String(value ?? '')
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
      .replaceAll('"', '&quot;')
      .replaceAll("'", '&#39;');
  }

  async function apiJson(url, options = {}) {
    const res = await fetch(url, {
      headers: {
        'Content-Type': 'application/json',
        ...(options.headers || {}),
      },
      ...options,
    });
    const text = await res.text();
    let data = null;
    try {
      data = text ? JSON.parse(text) : null;
    } catch {
      data = { error: text };
    }
    if (!res.ok) {
      const msg = (data && (data.error || data.errorMessage || data.message)) || `HTTP ${res.status}`;
      const err = new Error(msg);
      err.status = res.status;
      err.data = data;
      throw err;
    }
    return data;
  }

  function showToast(title, body, variant = 'info', durationMs = 4500) {
    const toast = document.createElement('div');
    toast.className = `toast toast-${variant}`;
    toast.innerHTML = `
      <div class="toast-title">${escapeHtml(title)}</div>
      ${body ? `<div class="toast-body">${escapeHtml(body)}</div>` : ''}
    `;
    el.toastContainer.appendChild(toast);
    setTimeout(() => {
      toast.style.opacity = '0';
      toast.style.transform = 'translateY(6px)';
      toast.style.transition = 'opacity 180ms ease, transform 180ms ease';
      setTimeout(() => toast.remove(), 200);
    }, durationMs);
  }

  function setStatusPill(pillEl, tone, text) {
    pillEl.classList.remove('status-ok', 'status-warn', 'status-err', 'status-muted');
    pillEl.classList.add(`status-${tone}`);
    const span = pillEl.querySelector('.status-text');
    if (span) span.textContent = text;
  }

  function formatTimestamp(ts) {
    if (!ts) return '—';
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) return String(ts);
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }

  function formatOSLabel(osRaw) {
    const os = String(osRaw || '').trim().toLowerCase();
    if (!os) return 'Computer';
    if (os === 'darwin' || os === 'macos' || os === 'osx') return 'macOS';
    if (os === 'windows' || os === 'win32' || os === 'win') return 'Windows';
    if (os === 'linux') return 'Linux';
    if (os === 'ios') return 'iOS';
    if (os === 'android') return 'Android';
    return os.charAt(0).toUpperCase() + os.slice(1);
  }

  function formatFillMode(mode) {
    const map = {
      password_only: 'Password Only',
      user_pass: 'Username + Password',
      user_pass_totp: 'Username + Password + TOTP',
      totp_only: 'TOTP Only',
    };
    return map[mode] || mode || '—';
  }

  function getKindBadge(kind, subtype) {
    if (kind === 'website_login') return { label: 'Website', cls: 'badge-blue' };
    if (kind === 'ssh_key') return { label: 'SSH', cls: 'badge-purple' };
    if (kind === 'system_key') {
      if (subtype === 'os_password') return { label: 'OS Password', cls: 'badge-amber' };
      if (subtype === 'api_env') return { label: 'API Env', cls: 'badge-teal' };
      return { label: 'System Key', cls: 'badge-amber' };
    }
    return { label: kind || 'Secret', cls: 'badge-muted' };
  }

  function isAutofillModalOpen() {
    return !el.confirmModal.classList.contains('hidden');
  }

  function isDeleteModalOpen() {
    return !el.deleteConfirmModal.classList.contains('hidden');
  }

  function isAnyModalOpen() {
    return isAutofillModalOpen() || isDeleteModalOpen();
  }

  function isEditableElement(target) {
    if (!target || target === document.body) return false;
    const tag = target.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
    return Boolean(target.isContentEditable);
  }

  // ---------------------------------------------------------------------------
  // Canonical Multi-Pebble Stage (Warm Obsidian + 2–3 Larger Hopping Pebbles)
  // ---------------------------------------------------------------------------
  const PEBBLE_PALETTES = [
    { body: '#7AAA98', hi: '#92BFAD', stroke: 'rgba(255,255,255,0.16)', eye: '#141413' },
    { body: '#C6BBB0', hi: '#D8CFC6', stroke: 'rgba(255,255,255,0.18)', eye: '#141413' },
    { body: '#D4B494', hi: '#E4C8AB', stroke: 'rgba(255,255,255,0.18)', eye: '#141413' },
  ];

  function createCanonicalPebbleSvg(palette, uid) {
    // Canonical Pebble: rounded-square body rotated -8deg, two -14deg capsule eyes, NO mouth.
    return `
      <svg class="pebble-svg" viewBox="0 0 64 64" fill="none" aria-hidden="true">
        <defs>
          <linearGradient id="pg-${uid}" x1="12" y1="8" x2="54" y2="56" gradientUnits="userSpaceOnUse">
            <stop offset="0%" stop-color="${palette.hi}" />
            <stop offset="100%" stop-color="${palette.body}" />
          </linearGradient>
        </defs>
        <g transform="rotate(-8 32 32)">
          <rect x="8" y="8" width="48" height="48" rx="15" fill="url(#pg-${uid})" stroke="${palette.stroke}" stroke-width="1.5" />
          <g transform="rotate(-14 32 31)">
            <rect x="21.5" y="24.5" width="5.6" height="11.4" rx="2.8" fill="${palette.eye}" />
            <rect x="36.5" y="24.5" width="5.6" height="11.4" rx="2.8" fill="${palette.eye}" />
          </g>
        </g>
      </svg>
    `;
  }

  function populateMultiPebbleStage(stageEl, options = {}) {
    if (!stageEl) return;
    stageEl.innerHTML = '';

    // Always 2 to 3 noticeably larger Pebbles (48-60px), never just 1 tiny bot.
    const count = options.count || (Math.random() < 0.55 ? 3 : 2);
    const laneCenters = count === 3 ? [26, 51, 76] : [35, 66];
    const shuffledPalettes = [...PEBBLE_PALETTES].sort(() => Math.random() - 0.5);

    for (let i = 0; i < count; i += 1) {
      const palette = shuffledPalettes[i % shuffledPalettes.length];
      const size = Math.round(48 + Math.random() * 12); // 48px to 60px
      const jitterX = (Math.random() - 0.5) * 10;
      const xPct = Math.max(16, Math.min(84, laneCenters[i] + jitterX));
      const floorPct = Math.round(14 + Math.random() * 12); // 14% to 26%
      const dur = (1.95 + Math.random() * 1.25).toFixed(2); // 1.95s to 3.20s
      const delay = (-Math.random() * 2.8).toFixed(2); // immediately mid-motion, out of phase
      const hopY = -Math.round(22 + Math.random() * 18); // -22px to -40px
      const hopX = Math.round((Math.random() < 0.5 ? -1 : 1) * (6 + Math.random() * 12));
      const tiltA = `${(Math.random() < 0.5 ? -1 : 1) * (2 + Math.random() * 3).toFixed(1)}deg`;
      const tiltB = `${(Math.random() < 0.5 ? 1 : -1) * (3 + Math.random() * 4).toFixed(1)}deg`;
      const uid = `${Date.now().toString(36)}-${i}-${Math.floor(Math.random() * 10000)}`;

      const actor = document.createElement('div');
      actor.className = 'pebble-actor';
      actor.style.setProperty('--x', `${xPct.toFixed(1)}%`);
      actor.style.setProperty('--floor', `${floorPct}%`);
      actor.style.setProperty('--size', `${size}px`);
      actor.style.setProperty('--dur', `${dur}s`);
      actor.style.setProperty('--delay', `${delay}s`);
      actor.style.setProperty('--hop-y', `${hopY}px`);
      actor.style.setProperty('--hop-x', `${hopX}px`);
      actor.style.setProperty('--tilt-a', tiltA);
      actor.style.setProperty('--tilt-b', tiltB);

      actor.innerHTML = `
        <div class="pebble-shadow"></div>
        <div class="pebble-body-wrap">
          ${createCanonicalPebbleSvg(palette, uid)}
        </div>
      `;
      stageEl.appendChild(actor);
    }
  }

  // ---------------------------------------------------------------------------
  // View Navigation (Computers Home <-> Remote Desktop Viewport)
  // ---------------------------------------------------------------------------
  function setView(nextView) {
    state.view = nextView === 'desktop' ? 'desktop' : 'computers';
    const isDesktop = state.view === 'desktop';

    el.computersHome.classList.toggle('hidden', isDesktop);
    el.viewportPane.classList.toggle('hidden', !isDesktop);
    el.navBreadcrumbSep.classList.toggle('hidden', !isDesktop);
    el.btnBackComputers.classList.toggle('hidden', !isDesktop);
    el.hostBadge.classList.toggle('hidden', !isDesktop);
    el.sessionControls.classList.toggle('hidden', !isDesktop);
    el.btnSmartAutofill.classList.toggle('hidden', !isDesktop);
    el.btnFullscreen.classList.toggle('hidden', !isDesktop);

    if (isDesktop) {
      stopPreviewPolling();
    } else {
      disconnectStream();
      startPreviewPolling();
    }
  }

  function getActiveDesktopTarget() {
    const raw = String(state.activeDesktopTarget || state.activeTarget || '').trim();
    return raw || 'local';
  }

  function setActiveDesktopTarget(target) {
    const resolved = String(target || '').trim() || 'local';
    state.activeDesktopTarget = resolved;
    state.activeTarget = resolved;
    return resolved;
  }

  function buildDesktopWsUrl(path, extraParams = {}) {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const params = new URLSearchParams();
    params.set('target', getActiveDesktopTarget());
    if (state.selectedDisplay) params.set('display', state.selectedDisplay);
    Object.entries(extraParams).forEach(([key, value]) => {
      if (value !== undefined && value !== null && value !== '') {
        params.set(key, String(value));
      }
    });
    return `${proto}//${location.host}${path}?${params.toString()}`;
  }

  function buildDesktopFrameUrl(target, extraParams = {}) {
    const resolvedTarget = String(target || getActiveDesktopTarget()).trim() || 'local';
    const params = new URLSearchParams();
    params.set('target', resolvedTarget);
    Object.entries(extraParams).forEach(([key, value]) => {
      if (value !== undefined && value !== null && value !== '') {
        params.set(key, String(value));
      }
    });
    return `/api/desktop/frame?${params.toString()}`;
  }

  function showComputersHome() {
    state.activePeer = null;
    setActiveDesktopTarget('local');
    setView('computers');
    loadMeshPeers();
  }

  function openComputerSession(peer) {
    const target = getPeerTarget(peer);
    const name = getCleanPeerName(peer);
    const targetChanged = target !== getActiveDesktopTarget();
    state.activePeer = peer;
    setActiveDesktopTarget(target);
    if (targetChanged) {
      state.selectedDisplay = '';
    }
    state.hasReceivedFrame = false;

    el.hostBadge.textContent = name;
    el.hostBadge.title = name;

    setView('desktop');
    showOverlay(`Connecting to ${name}…`, 'Establishing live display stream.');
    connectStream();
  }

  // ---------------------------------------------------------------------------
  // Synced Pebble Mesh Computers & Live Previews
  // ---------------------------------------------------------------------------
  function getPeerTarget(peer) {
    if (!peer || peer.isSelf) return 'local';
    const dt = String(peer.desktopTarget || '').trim();
    if (dt) return dt;
    const pid = String(peer.peerId || peer.id || '').trim();
    if (!pid) return 'local';
    return pid.startsWith('host:') ? pid : `host:${pid}`;
  }

  function getCleanPeerName(peer) {
    const raw = String(peer?.deviceName || peer?.hostname || peer?.name || '').trim();
    if (raw && !raw.toLowerCase().startsWith('host:') && raw.toLowerCase() !== 'this host') {
      return raw;
    }
    if (peer?.isSelf && state.info?.hostname) {
      return state.info.hostname;
    }
    return raw.replace(/^host:/i, '') || 'Computer';
  }

  function isPeerOnline(peer) {
    if (typeof peer?.online === 'boolean') return peer.online;
    return Boolean(peer?.isSelf);
  }

  function isComputerPeer(peer) {
    if (!peer) return false;
    const os = String(peer.os || '').trim().toLowerCase();
    // Keep all Pebble Mesh hosts and desktop devices; skip paired mobile client-only records without desktopTarget
    if (peer.source === 'pebble-mesh' || peer.isSelf || peer.desktopTarget) return true;
    return os !== 'ios' && os !== 'android';
  }

  async function loadMeshPeers() {
    try {
      const data = await apiJson('/api/mesh/peers');
      const rawPeers = Array.isArray(data?.peers) ? data.peers : [];
      const computers = rawPeers.filter(isComputerPeer);

      if (computers.length > 0) {
        // Put online computers first, keeping self near the front cleanly without jargon
        computers.sort((a, b) => {
          const ao = isPeerOnline(a) ? 1 : 0;
          const bo = isPeerOnline(b) ? 1 : 0;
          if (ao !== bo) return bo - ao;
          if (Boolean(a.isSelf) !== Boolean(b.isSelf)) return a.isSelf ? -1 : 1;
          return getCleanPeerName(a).localeCompare(getCleanPeerName(b));
        });
        state.peers = computers;
      } else if (state.info) {
        state.peers = [{
          id: state.info.nodeId || 'local',
          peerId: state.info.nodeId || 'local',
          deviceName: state.info.hostname || 'Mac',
          os: state.info.os || '',
          arch: state.info.arch || '',
          online: true,
          isSelf: true,
          desktopTarget: 'local',
        }];
      } else {
        state.peers = [];
      }

      renderComputersGrid();
      refreshComputerPreviews();
    } catch (err) {
      if (state.info && state.peers.length === 0) {
        state.peers = [{
          id: state.info.nodeId || 'local',
          peerId: state.info.nodeId || 'local',
          deviceName: state.info.hostname || 'Mac',
          os: state.info.os || '',
          arch: state.info.arch || '',
          online: true,
          isSelf: true,
          desktopTarget: 'local',
        }];
        renderComputersGrid();
        refreshComputerPreviews();
      } else {
        el.computersSubtitle.textContent = err.message || 'Unable to load synced computers.';
      }
    }
  }

  function renderComputersGrid() {
    const peers = state.peers;
    const onlineCount = peers.filter(isPeerOnline).length;
    el.computersSubtitle.textContent = peers.length === 0
      ? 'No synced computers found in your Pebble Mesh.'
      : `${peers.length} ${peers.length === 1 ? 'computer' : 'computers'} · ${onlineCount} online`;

    el.computersGrid.innerHTML = '';

    if (peers.length === 0) {
      const emptyCard = document.createElement('div');
      emptyCard.className = 'computer-card is-offline';
      emptyCard.style.cursor = 'default';
      emptyCard.innerHTML = `
        <div class="computer-stage">
          <div class="pebble-stage"></div>
        </div>
        <div class="computer-meta">
          <div class="computer-identity">
            <div class="computer-name">Waiting for Pebble Mesh</div>
            <div class="computer-os">No synced computers yet</div>
          </div>
          <span class="computer-status">
            <span class="computer-status-dot"></span>
            <span>Offline</span>
          </span>
        </div>
      `;
      populateMultiPebbleStage(emptyCard.querySelector('.pebble-stage'));
      el.computersGrid.appendChild(emptyCard);
      return;
    }

    peers.forEach((peer) => {
      const online = isPeerOnline(peer);
      const name = getCleanPeerName(peer);
      const osLabel = formatOSLabel(peer.os);
      const target = getPeerTarget(peer);

      const card = document.createElement('button');
      card.type = 'button';
      card.className = `computer-card ${online ? 'is-online' : 'is-offline'}`;
      card.dataset.target = target;
      card.dataset.online = String(online);

      card.innerHTML = `
        <div class="computer-stage">
          <div class="pebble-stage"></div>
          ${online ? '<img class="computer-preview" alt="" decoding="async" />' : ''}
        </div>
        <div class="computer-meta">
          <div class="computer-identity">
            <div class="computer-name">${escapeHtml(name)}</div>
            <div class="computer-os">${escapeHtml(osLabel)}</div>
          </div>
          <span class="computer-status ${online ? 'is-online' : ''}">
            <span class="computer-status-dot"></span>
            <span>${online ? 'Online' : 'Offline'}</span>
          </span>
        </div>
      `;

      populateMultiPebbleStage(card.querySelector('.pebble-stage'));

      card.addEventListener('click', () => {
        if (!online) {
          showToast(name, 'This computer is currently offline.', 'info', 3000);
          return;
        }
        openComputerSession(peer);
      });

      el.computersGrid.appendChild(card);
    });
  }

  function refreshComputerPreviews() {
    if (state.view !== 'computers' || document.hidden) return;
    const cards = el.computersGrid.querySelectorAll('.computer-card[data-online="true"]');
    const ts = Date.now();

    cards.forEach((card) => {
      const target = card.dataset.target || 'local';
      const imgEl = card.querySelector('.computer-preview');
      if (!imgEl) return;

      const url = buildDesktopFrameUrl(target, { quality: 65, t: ts });
      const loader = new Image();
      loader.onload = () => {
        if (!card.isConnected) return;
        imgEl.src = url;
        imgEl.classList.add('is-loaded');
      };
      loader.onerror = () => {
        if (!card.isConnected) return;
        // Fall back cleanly to the warm obsidian multi-Pebble stage
        imgEl.classList.remove('is-loaded');
      };
      loader.src = url;
    });
  }

  function startPreviewPolling() {
    stopPreviewPolling();
    state.previewTimer = setInterval(() => {
      if (state.view === 'computers' && !document.hidden) {
        refreshComputerPreviews();
      }
    }, 7000);
  }

  function stopPreviewPolling() {
    if (state.previewTimer) {
      clearInterval(state.previewTimer);
      state.previewTimer = null;
    }
  }

  // ---------------------------------------------------------------------------
  // Host Info, Displays & Unified macOS Permissions Banner
  // ---------------------------------------------------------------------------
  async function loadHostInfo() {
    try {
      const info = await apiJson('/api/info');
      state.info = info;

      if (info.nodeId && !el.credNodeId.value) {
        el.credNodeId.placeholder = info.nodeId;
      }

      if (info.os) {
        state.permissionsPlatform = String(info.os).toLowerCase();
      }
      if (info.permissions) {
        updatePermissionsUI(info.permissions);
      }

      if (Array.isArray(info.displays) && info.displays.length > 0) {
        applyDisplays(info.displays);
      } else {
        await loadDisplays();
      }
    } catch (err) {
      setStatusPill(el.connPill, 'err', 'Offline');
      if (state.view === 'desktop') {
        showOverlay('Host Unreachable', err.message || 'Unable to query /api/info.');
      }
    }
  }

  async function loadDisplays() {
    try {
      const data = await apiJson('/api/desktop/displays');
      if (data && Array.isArray(data.displays)) {
        applyDisplays(data.displays);
      }
    } catch {
      // Keep default display option
    }
  }

  function applyDisplays(displays) {
    state.displays = displays;
    const prev = state.selectedDisplay;
    el.displaySelect.innerHTML = '';

    displays.forEach((d, idx) => {
      const opt = document.createElement('option');
      const id = String(d.id ?? idx);
      opt.value = id;
      const dims = d.width && d.height ? ` (${d.width}×${d.height})` : '';
      const primary = d.primary ? ' ★' : '';
      opt.textContent = `${d.name || `Display ${idx + 1}`}${dims}${primary}`;
      el.displaySelect.appendChild(opt);
    });

    if (displays.length === 0) {
      const opt = document.createElement('option');
      opt.value = '';
      opt.textContent = 'Primary';
      el.displaySelect.appendChild(opt);
      state.selectedDisplay = '';
      return;
    }

    const stillExists = displays.some((d) => String(d.id) === prev);
    if (stillExists) {
      state.selectedDisplay = prev;
    } else {
      const primary = displays.find((d) => d.primary) || displays[0];
      state.selectedDisplay = String(primary.id ?? '');
    }
    el.displaySelect.value = state.selectedDisplay;
  }

  async function loadDesktopPermissions() {
    try {
      const data = await apiJson('/api/desktop/permissions');
      applyDesktopPermissionsPayload(data);
    } catch {
      // Gracefully fall back to /api/info permissions if endpoint is unavailable
      renderPermissionsBanner();
    }
  }

  function applyDesktopPermissionsPayload(data) {
    if (!data || typeof data !== 'object') return;

    const platform = String(data.platform || data.os || state.info?.os || '').trim().toLowerCase();
    if (platform) {
      state.permissionsPlatform = platform;
    }

    if (Array.isArray(data.items)) {
      data.items.forEach((item) => {
        const id = String(item?.id || '').trim().toLowerCase();
        const status = String(item?.status || '').trim().toLowerCase();
        if (id === 'screen_recording' || id === 'accessibility') {
          state.permissionsItems[id] = status || 'denied';
        }
      });
    } else {
      if (typeof data.screen_recording === 'string') {
        state.permissionsItems.screen_recording = data.screen_recording.toLowerCase();
      } else if (typeof data.screenRecording === 'boolean') {
        state.permissionsItems.screen_recording = data.screenRecording ? 'granted' : 'denied';
      }
      if (typeof data.accessibility === 'string') {
        state.permissionsItems.accessibility = data.accessibility.toLowerCase();
      } else if (typeof data.accessibility === 'boolean') {
        state.permissionsItems.accessibility = data.accessibility ? 'granted' : 'denied';
      }
    }

    const screenGranted = state.permissionsItems.screen_recording === 'granted';
    const axGranted = state.permissionsItems.accessibility === 'granted';
    updatePermissionsUI({
      screenRecording: screenGranted,
      accessibility: axGranted,
    });
    renderPermissionsBanner();
  }

  function normalizePermissionFlag(val) {
    if (typeof val === 'boolean') return val;
    if (typeof val === 'string') {
      const lower = val.trim().toLowerCase();
      if (lower === 'granted') return true;
      if (lower === 'denied' || lower === 'restricted') return false;
    }
    return undefined;
  }

  function updatePermissionsUI(perms) {
    if (!perms || typeof perms !== 'object') return;
    const screenVal = normalizePermissionFlag(perms.screenRecording ?? perms.screen_recording);
    if (typeof screenVal === 'boolean') {
      state.permissionsItems.screen_recording = screenVal ? 'granted' : 'denied';
      setStatusPill(
        el.permScreenPill,
        screenVal ? 'ok' : 'err',
        screenVal ? 'Screen OK' : 'Screen Denied'
      );
      if (!screenVal && state.view === 'desktop' && getActiveDesktopTarget() === 'local') {
        state.screenPermissionBlocked = true;
        showOverlay(
          'Screen Recording Permission Required',
          'Grant Screen Recording access in macOS System Settings → Privacy & Security → Screen Recording, then reconnect.'
        );
      }
    }
    const axVal = normalizePermissionFlag(perms.accessibility);
    if (typeof axVal === 'boolean') {
      state.permissionsItems.accessibility = axVal ? 'granted' : 'denied';
      setStatusPill(
        el.permAxPill,
        axVal ? 'ok' : 'warn',
        axVal ? 'AX OK' : 'AX Denied'
      );
    }
    renderPermissionsBanner();
  }

  function getMissingDarwinPermissions() {
    const platform = (state.permissionsPlatform || state.info?.os || '').toLowerCase();
    if (platform !== 'darwin') return [];
    const missing = [];
    if (state.permissionsItems.screen_recording && state.permissionsItems.screen_recording !== 'granted' && state.permissionsItems.screen_recording !== 'unknown') {
      missing.push('screen_recording');
    }
    if (state.permissionsItems.accessibility && state.permissionsItems.accessibility !== 'granted' && state.permissionsItems.accessibility !== 'unknown') {
      missing.push('accessibility');
    }
    return missing;
  }

  function renderPermissionsBanner() {
    const missing = getMissingDarwinPermissions();
    if (missing.length === 0) {
      el.permissionsBanner.classList.add('hidden');
      return;
    }

    const missingScreen = missing.includes('screen_recording');
    const missingAx = missing.includes('accessibility');

    el.permChipScreen.classList.toggle('hidden', !missingScreen);
    el.permChipAx.classList.toggle('hidden', !missingAx);

    if (missingScreen && missingAx) {
      el.permBannerTitle.textContent = 'macOS Permissions Needed';
      el.permBannerDesc.textContent = 'Allow Screen Recording and Accessibility in System Settings for live previews and remote control.';
      el.btnPermRequest.textContent = 'Request Permissions';
    } else if (missingScreen) {
      el.permBannerTitle.textContent = 'Screen Recording Permission Needed';
      el.permBannerDesc.textContent = 'Allow Screen Recording in macOS System Settings to capture live desktop previews and streams.';
      el.btnPermRequest.textContent = 'Request Screen Recording';
    } else {
      el.permBannerTitle.textContent = 'Accessibility Permission Needed';
      el.permBannerDesc.textContent = 'Allow Accessibility in macOS System Settings to enable remote mouse, keyboard, and HID autofill.';
      el.btnPermRequest.textContent = 'Request Accessibility';
    }

    el.permissionsBanner.classList.remove('hidden');
  }

  async function requestMissingPermissions() {
    const missing = getMissingDarwinPermissions();
    if (missing.length === 0) {
      await loadDesktopPermissions();
      return;
    }

    el.btnPermRequest.disabled = true;
    try {
      for (const permId of missing) {
        const res = await apiJson('/api/desktop/permissions/request', {
          method: 'POST',
          body: JSON.stringify({ id: permId, permission: permId }),
        });
        if (res && (Array.isArray(res.items) || typeof res.screen_recording === 'string' || typeof res.accessibility === 'string')) {
          applyDesktopPermissionsPayload(res);
        }
      }
      showToast(
        'Permission Prompt Opened',
        'Complete approval in macOS System Settings, then click Refresh.',
        'info',
        5000
      );
      setTimeout(() => {
        loadDesktopPermissions();
        if (state.view === 'computers') refreshComputerPreviews();
      }, 1500);
    } catch (err) {
      showToast('Permission Request Failed', err.message || 'Unable to request macOS permissions.', 'error');
    } finally {
      el.btnPermRequest.disabled = false;
    }
  }

  // ---------------------------------------------------------------------------
  // Remote Desktop Stream (WebSocket + HTTP Fallback)
  // ---------------------------------------------------------------------------
  function showOverlay(title, desc) {
    el.overlayTitle.textContent = title;
    el.overlayDesc.textContent = desc;
    if (el.overlayPebbleStage && el.overlayPebbleStage.childElementCount === 0) {
      populateMultiPebbleStage(el.overlayPebbleStage, { count: 3 });
    }
    el.overlay.classList.remove('hidden');
  }

  function hideOverlay() {
    el.overlay.classList.add('hidden');
  }

  async function renderFrameBlob(blob) {
    if (!blob || blob.size === 0) return;
    try {
      if (typeof createImageBitmap === 'function') {
        const bitmap = await createImageBitmap(blob);
        drawImageToCanvas(bitmap, bitmap.width, bitmap.height);
        bitmap.close();
      } else {
        const url = URL.createObjectURL(blob);
        try {
          const img = await loadImage(url);
          drawImageToCanvas(img, img.naturalWidth, img.naturalHeight);
        } finally {
          URL.revokeObjectURL(url);
        }
      }
    } catch {
      // Drop corrupt/partial frame silently
    }
  }

  function loadImage(url) {
    return new Promise((resolve, reject) => {
      const img = new Image();
      img.onload = () => resolve(img);
      img.onerror = reject;
      img.src = url;
    });
  }

  function drawImageToCanvas(source, width, height) {
    if (!width || !height) return;
    if (el.canvas.width !== width || el.canvas.height !== height) {
      el.canvas.width = width;
      el.canvas.height = height;
      el.hudResolution.textContent = `${width}×${height}`;
    }
    ctx.drawImage(source, 0, 0, width, height);

    if (!state.hasReceivedFrame || !el.overlay.classList.contains('hidden')) {
      state.hasReceivedFrame = true;
      state.screenPermissionBlocked = false;
      hideOverlay();
    }

    state.frameCountWindow += 1;
    const now = performance.now();
    const elapsed = now - state.lastFpsTick;
    if (elapsed >= 1000) {
      const measuredFps = Math.round((state.frameCountWindow * 1000) / elapsed);
      el.hudFps.textContent = `${measuredFps} fps`;
      state.frameCountWindow = 0;
      state.lastFpsTick = now;
    }
  }

  function stopHttpFallback() {
    if (state.pollTimer) {
      clearInterval(state.pollTimer);
      state.pollTimer = null;
    }
    state.pollInFlight = false;
  }

  function startHttpFallback() {
    if (state.pollTimer || state.view !== 'desktop') return;
    state.transportMode = 'http';
    setStatusPill(el.connPill, 'warn', 'HTTP Fallback');

    const intervalMs = Math.max(120, Math.round(1000 / Math.min(state.fps, 10)));
    const fetchOnce = async () => {
      if (state.pollInFlight || state.transportMode === 'ws' || state.view !== 'desktop') return;
      state.pollInFlight = true;
      try {
        const frameUrl = buildDesktopFrameUrl(getActiveDesktopTarget(), {
          display: state.selectedDisplay,
          t: Date.now(),
        });
        const res = await fetch(frameUrl, { cache: 'no-store' });
        if (res.status === 503) {
          let payload = {};
          try { payload = await res.json(); } catch {}
          if (payload.permissionRequired) {
            state.screenPermissionBlocked = true;
            setStatusPill(el.permScreenPill, 'err', 'Screen Denied');
            showOverlay(
              'Screen Recording Permission Required',
              payload.error || 'Enable Screen Recording permission for Pebble Remote Desktop in macOS System Settings.'
            );
          } else {
            showOverlay('Display Stream Unavailable', payload.error || 'Capture service returned 503.');
          }
          return;
        }
        if (res.ok) {
          const blob = await res.blob();
          await renderFrameBlob(blob);
        }
      } catch {
        // Keep waiting for reconnect
      } finally {
        state.pollInFlight = false;
      }
    };

    fetchOnce();
    state.pollTimer = setInterval(fetchOnce, intervalMs);
  }

  function closeSocketSafely(socket) {
    if (!socket) return;
    socket.onopen = null;
    socket.onmessage = null;
    socket.onerror = null;
    socket.onclose = null;
    try { socket.close(); } catch {}
  }

  function disconnectStream() {
    if (state.reconnectTimer) {
      clearTimeout(state.reconnectTimer);
      state.reconnectTimer = null;
    }
    stopHttpFallback();
    if (state.ws) {
      const old = state.ws;
      state.ws = null;
      closeSocketSafely(old);
    }
    if (state.controlWs) {
      const old = state.controlWs;
      state.controlWs = null;
      closeSocketSafely(old);
    }
    if (state.audioWs) {
      const old = state.audioWs;
      state.audioWs = null;
      closeSocketSafely(old);
    }
  }

  async function handleVideoBinaryMessage(data) {
    let buf = data;
    if (data instanceof Blob) {
      buf = await data.arrayBuffer();
    }
    if (!(buf instanceof ArrayBuffer) || buf.byteLength === 0) return;

    const bytes = new Uint8Array(buf);
    // Desktop V2 36-byte big-endian FrameHeader:
    // [0] version (0x02), [1] msgType (0x03=StillJPEG), [2] codec (0x03=JPEG), [20..23] payloadLen
    if (bytes.byteLength >= 36 && bytes[0] === 0x02) {
      const msgType = bytes[1];
      const codec = bytes[2];
      const view = new DataView(buf);
      const payloadLen = view.getUint32(20, false);
      const payloadEnd = Math.min(bytes.byteLength, 36 + payloadLen);
      if ((msgType === 0x03 || codec === 0x03) && payloadEnd > 36) {
        const jpegPayload = bytes.subarray(36, payloadEnd);
        await renderFrameBlob(new Blob([jpegPayload], { type: 'image/jpeg' }));
      }
      return;
    }

    // Raw JPEG fallback (SOI marker 0xFF 0xD8)
    if (bytes.byteLength >= 2 && bytes[0] === 0xff && bytes[1] === 0xd8) {
      await renderFrameBlob(new Blob([bytes], { type: 'image/jpeg' }));
    }
  }

  function connectControlChannel() {
    const controlWsUrl = buildDesktopWsUrl('/ws/desktop/control');
    let controlWs;
    try {
      controlWs = new WebSocket(controlWsUrl);
    } catch {
      return;
    }

    state.controlWs = controlWs;

    controlWs.onmessage = (event) => {
      if (state.controlWs !== controlWs) return;
      if (typeof event.data === 'string') {
        handleWsStatusMessage(event.data);
      }
    };

    controlWs.onerror = () => {
      // Keep video stream running even if control socket encounters an error
    };

    controlWs.onclose = () => {
      if (state.controlWs === controlWs) {
        state.controlWs = null;
      }
    };
  }

  function connectAudioChannel() {
    const audioWsUrl = buildDesktopWsUrl('/ws/desktop/audio');
    let audioWs;
    try {
      audioWs = new WebSocket(audioWsUrl);
    } catch {
      return;
    }

    audioWs.binaryType = 'arraybuffer';
    state.audioWs = audioWs;

    audioWs.onmessage = (event) => {
      if (state.audioWs !== audioWs) return;
      if (typeof event.data === 'string') {
        // Optional JSON audio status/pong messages
        try { JSON.parse(event.data); } catch {}
      }
    };

    audioWs.onerror = () => {
      // Audio is optional; never disrupt video/control on audio errors
    };

    audioWs.onclose = () => {
      if (state.audioWs === audioWs) {
        state.audioWs = null;
      }
    };
  }

  function connectStream() {
    if (state.view !== 'desktop') return;
    disconnectStream();
    state.transportMode = 'connecting';
    setStatusPill(el.connPill, 'warn', 'Connecting');

    const videoWsUrl = buildDesktopWsUrl('/ws/desktop/v2', {
      codec: 'jpeg',
      fps: state.fps,
    });

    // Open V2 control and audio WebSockets in parallel with video, all carrying ?target=<activeDesktopTarget>
    connectControlChannel();
    connectAudioChannel();

    let ws;
    try {
      ws = new WebSocket(videoWsUrl);
    } catch {
      startHttpFallback();
      scheduleReconnect();
      return;
    }

    ws.binaryType = 'arraybuffer';
    state.ws = ws;

    ws.onopen = () => {
      if (state.ws !== ws) return;
      state.reconnectAttempts = 0;
      state.transportMode = 'ws';
      stopHttpFallback();
      setStatusPill(el.connPill, 'ok', 'WS Live');
    };

    ws.onmessage = (event) => {
      if (state.ws !== ws) return;
      if (event.data instanceof ArrayBuffer || event.data instanceof Blob) {
        handleVideoBinaryMessage(event.data);
      } else if (typeof event.data === 'string') {
        handleWsStatusMessage(event.data);
      }
    };

    ws.onerror = () => {
      if (state.ws !== ws) return;
      startHttpFallback();
    };

    ws.onclose = () => {
      if (state.ws !== ws) return;
      state.ws = null;
      startHttpFallback();
      scheduleReconnect();
    };
  }

  function handleWsStatusMessage(raw) {
    let msg;
    try {
      msg = JSON.parse(raw);
    } catch {
      return;
    }
    if (msg.permissions) {
      updatePermissionsUI(msg.permissions);
    }
    const errText = msg.message || msg.error || '';
    if (msg.permissionRequired || msg.code === 'screen_recording_denied') {
      state.screenPermissionBlocked = true;
      setStatusPill(el.permScreenPill, 'err', 'Screen Denied');
      showOverlay(
        'Screen Recording Permission Required',
        errText || 'Enable Screen Recording permission in macOS System Settings and click Reconnect.'
      );
    } else if ((msg.type === 'error' || msg.error) && errText && !state.hasReceivedFrame) {
      showOverlay('Stream Status', errText);
    }
  }

  function scheduleReconnect() {
    if (state.reconnectTimer || state.view !== 'desktop') return;
    const delay = Math.min(10000, 1200 * Math.pow(1.6, state.reconnectAttempts));
    state.reconnectAttempts += 1;
    state.reconnectTimer = setTimeout(() => {
      state.reconnectTimer = null;
      if (state.view === 'desktop') {
        connectStream();
      }
    }, delay);
  }

  // ---------------------------------------------------------------------------
  // HID Input Forwarding (Mouse & Keyboard over /ws/desktop/control)
  // ---------------------------------------------------------------------------
  function sendHid(payload) {
    if (!state.controlWs || state.controlWs.readyState !== WebSocket.OPEN) return;
    try {
      state.controlInputSeq += 1;
      const msg = payload.id !== undefined ? payload : { id: state.controlInputSeq, ...payload };
      state.controlWs.send(JSON.stringify(msg));
    } catch {
      // Ignore send errors on closing socket
    }
  }

  function getNormalizedCoords(mouseEvent) {
    const rect = el.canvas.getBoundingClientRect();
    if (!rect.width || !rect.height) return null;
    const x = Math.min(1, Math.max(0, (mouseEvent.clientX - rect.left) / rect.width));
    const y = Math.min(1, Math.max(0, (mouseEvent.clientY - rect.top) / rect.height));
    return {
      x: Number(x.toFixed(5)),
      y: Number(y.toFixed(5)),
    };
  }

  function mapMouseButton(btn) {
    if (btn === 2) return 'right';
    if (btn === 1) return 'middle';
    return 'left';
  }

  function getEventModifiers(e) {
    const mods = [];
    if (e.metaKey) mods.push('meta');
    if (e.ctrlKey) mods.push('ctrl');
    if (e.altKey) mods.push('alt');
    if (e.shiftKey) mods.push('shift');
    return mods;
  }

  function setupCanvasInput() {
    el.canvas.addEventListener('focus', () => {
      el.hudInput.textContent = 'Input Captured';
      el.hudInput.classList.remove('hud-chip-muted');
      el.hudInput.classList.add('hud-chip-active');
    });

    el.canvas.addEventListener('blur', () => {
      el.hudInput.textContent = 'Click canvas to capture input';
      el.hudInput.classList.remove('hud-chip-active');
      el.hudInput.classList.add('hud-chip-muted');
    });

    el.canvas.addEventListener('contextmenu', (e) => {
      e.preventDefault();
    });

    el.canvas.addEventListener('mousemove', (e) => {
      const coords = getNormalizedCoords(e);
      if (!coords) return;
      state.pendingMouseMove = coords;
      if (!state.mouseMoveRaf) {
        state.mouseMoveRaf = requestAnimationFrame(() => {
          state.mouseMoveRaf = 0;
          if (state.pendingMouseMove) {
            sendHid({ type: 'mouse_move', nx: state.pendingMouseMove.x, ny: state.pendingMouseMove.y });
            state.pendingMouseMove = null;
          }
        });
      }
    });

    el.canvas.addEventListener('mousedown', (e) => {
      e.preventDefault();
      el.canvas.focus();
      const coords = getNormalizedCoords(e);
      if (!coords) return;
      sendHid({
        type: 'mouse_down',
        nx: coords.x,
        ny: coords.y,
        button: mapMouseButton(e.button),
      });
    });

    el.canvas.addEventListener('mouseup', (e) => {
      const coords = getNormalizedCoords(e);
      if (!coords) return;
      sendHid({
        type: 'mouse_up',
        nx: coords.x,
        ny: coords.y,
        button: mapMouseButton(e.button),
      });
    });

    el.canvas.addEventListener('wheel', (e) => {
      e.preventDefault();
      const coords = getNormalizedCoords(e);
      if (!coords) return;
      sendHid({
        type: 'mouse_wheel',
        nx: coords.x,
        ny: coords.y,
        deltaX: Math.round(e.deltaX),
        deltaY: Math.round(e.deltaY),
      });
    }, { passive: false });

    window.addEventListener('keydown', (e) => {
      // Global Smart Autofill shortcut: Cmd+Shift+L (macOS) or Ctrl+Shift+L
      if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.key.toLowerCase() === 'l') {
        e.preventDefault();
        triggerSmartAutofill();
        return;
      }

      // Escape closes open modals or overflow menu
      if (e.key === 'Escape') {
        if (isDeleteModalOpen()) {
          e.preventDefault();
          closeDeleteModal();
          return;
        }
        if (isAutofillModalOpen()) {
          e.preventDefault();
          closeConfirmModal();
          return;
        }
        if (state.openOverflowItemId) {
          closeAllOverflowMenus();
          return;
        }
      }

      // Strictly forward keyboard ONLY when canvas is focused and no modal/input is open
      if (state.view !== 'desktop' || document.activeElement !== el.canvas) return;
      if (isAnyModalOpen() || isEditableElement(e.target)) return;

      e.preventDefault();
      sendHid({
        type: 'key_down',
        key: e.key,
        code: e.code,
        shift: e.shiftKey,
        ctrl: e.ctrlKey,
        alt: e.altKey,
        meta: e.metaKey,
        modifiers: getEventModifiers(e),
      });
    });

    window.addEventListener('keyup', (e) => {
      if (state.view !== 'desktop' || document.activeElement !== el.canvas) return;
      if (isAnyModalOpen() || isEditableElement(e.target)) return;

      e.preventDefault();
      sendHid({
        type: 'key_up',
        key: e.key,
        code: e.code,
        shift: e.shiftKey,
        ctrl: e.ctrlKey,
        alt: e.altKey,
        meta: e.metaKey,
        modifiers: getEventModifiers(e),
      });
    });
  }

  // ---------------------------------------------------------------------------
  // Drawer & Tabs
  // ---------------------------------------------------------------------------
  function setDrawerOpen(open) {
    state.drawerOpen = Boolean(open);
    el.drawer.classList.toggle('collapsed', !state.drawerOpen);
    el.btnToggleDrawer.setAttribute('aria-expanded', String(state.drawerOpen));
    if (!state.drawerOpen) {
      closeAllOverflowMenus();
    }
  }

  function switchTab(tabName) {
    if (!el.tabPanels[tabName]) return;
    state.activeTab = tabName;

    el.tabButtons.forEach((btn) => {
      const active = btn.dataset.tab === tabName;
      btn.classList.toggle('active', active);
      btn.setAttribute('aria-selected', String(active));
    });

    Object.entries(el.tabPanels).forEach(([name, panel]) => {
      panel.classList.toggle('active', name === tabName);
    });

    if (tabName === 'vault') {
      loadVaultItems();
    } else if (tabName === 'audit') {
      loadAuditEvents();
    }
  }

  // ---------------------------------------------------------------------------
  // Smart Autofill (Probe, Match, Challenge, Confirm, Execute)
  // ---------------------------------------------------------------------------
  async function triggerSmartAutofill() {
    setDrawerOpen(true);
    switchTab('autofill');
    await probeAndMatch();
  }

  async function probeAndMatch() {
    el.btnProbeFocus.disabled = true;
    el.candidateList.innerHTML = '<div class="empty-state">Probing active remote focus and matching vault credentials…</div>';

    try {
      const [probeRes, matchRes] = await Promise.all([
        apiJson('/api/autofill/probe', { method: 'POST', body: '{}' }).catch(() => null),
        apiJson('/api/autofill/match', { method: 'POST', body: '{}' }),
      ]);

      const focus = (matchRes && matchRes.focus) || (probeRes && probeRes.focus) || null;
      const isSecure = Boolean(
        matchRes?.isSecureField ?? probeRes?.isSecureField ?? focus?.isSecureField ?? false
      );
      const focusHash = (probeRes && probeRes.focusHash) || '';
      const match = (matchRes && matchRes.match) || { candidates: [], ambiguous: false };

      state.focusContext = focus;
      state.isSecureField = isSecure;
      state.focusHash = focusHash;
      state.matchResult = {
        candidates: Array.isArray(match.candidates) ? match.candidates : [],
        ambiguous: Boolean(match.ambiguous),
      };

      renderFocusContext();
      renderCandidates();

      if (!state.matchResult.ambiguous && state.matchResult.candidates.length > 0) {
        const rec = state.matchResult.candidates[0].recommendedMode;
        if (rec && el.fillModeSelect.querySelector(`option[value="${rec}"]`)) {
          el.fillModeSelect.value = rec;
        }
      }
    } catch (err) {
      el.candidateList.innerHTML = `<div class="empty-state">${escapeHtml(err.message || 'Focus probe failed.')}</div>`;
      showToast('Autofill Probe Failed', err.message || 'Could not inspect remote focus.', 'error');
    } finally {
      el.btnProbeFocus.disabled = false;
    }
  }

  function renderFocusContext() {
    const fc = state.focusContext;
    if (!fc) {
      el.focusApp.textContent = '—';
      el.focusWindow.textContent = '—';
      el.focusUrl.textContent = '—';
      el.focusRole.textContent = '—';
      el.focusSecurityBadge.className = 'badge badge-muted';
      el.focusSecurityBadge.textContent = 'Not Probed';
      return;
    }

    el.focusApp.textContent = fc.app || fc.bundleId || 'Unknown App';
    el.focusWindow.textContent = fc.windowTitle || '—';
    el.focusUrl.textContent = fc.url || '—';
    el.focusUrl.title = fc.url || '';

    const roleParts = [fc.focusedRole, fc.focusedSubrole].filter(Boolean);
    el.focusRole.textContent = roleParts.length ? roleParts.join(' / ') : '—';

    if (state.isSecureField) {
      el.focusSecurityBadge.className = 'badge badge-green';
      el.focusSecurityBadge.textContent = 'Secure Password Field';
    } else {
      el.focusSecurityBadge.className = 'badge badge-amber';
      el.focusSecurityBadge.textContent = 'Non-Secure Field';
    }
  }

  function renderCandidates() {
    const { candidates, ambiguous } = state.matchResult;
    el.ambiguousBanner.classList.toggle('hidden', !ambiguous);
    el.candidateCount.textContent = String(candidates.length);

    if (candidates.length === 0) {
      el.candidateList.innerHTML =
        '<div class="empty-state">No matching credentials found for this focus context. Add one in the <strong>Vault</strong> tab.</div>';
      return;
    }

    el.candidateList.innerHTML = '';
    candidates.forEach((cand) => {
      const item = cand.item || cand;
      const subkind = item.subkind || item.subtype || '';
      const kindBadge = getKindBadge(item.kind, subkind);
      const subText = item.subtitle || item.username || item.url || '—';

      const card = document.createElement('div');
      card.className = 'item-card';
      card.innerHTML = `
        <div class="item-top">
          <div style="min-width:0">
            <div class="item-title">${escapeHtml(item.title || 'Untitled Credential')}</div>
            <div class="item-sub mono">${escapeHtml(subText)}</div>
          </div>
          <span class="badge badge-blue">Score ${escapeHtml(cand.score ?? 0)}</span>
        </div>
        <div class="item-meta">
          <span class="badge ${kindBadge.cls}">${escapeHtml(kindBadge.label)}</span>
          ${item.hasTotp ? '<span class="badge badge-teal">TOTP</span>' : ''}
          ${cand.recommendedMode ? `<span class="badge badge-muted">${escapeHtml(formatFillMode(cand.recommendedMode))}</span>` : ''}
        </div>
        <div class="item-footer">
          <span class="item-reason">${escapeHtml(cand.reason || 'Matched active context')}</span>
          <button class="btn btn-primary btn-xs btn-fill-candidate" type="button">Fill</button>
        </div>
      `;

      card.querySelector('.btn-fill-candidate').addEventListener('click', () => {
        requestChallengeForCandidate(cand);
      });

      el.candidateList.appendChild(card);
    });
  }

  async function requestChallengeForCandidate(cand) {
    const item = cand.item || cand;
    const mode = el.fillModeSelect.value || cand.recommendedMode || 'user_pass';
    const targetNodeId =
      item.targetNodeId ||
      (state.focusContext && state.focusContext.targetNodeId) ||
      (state.info && state.info.nodeId) ||
      'local';

    try {
      const data = await apiJson('/api/autofill/challenge', {
        method: 'POST',
        body: JSON.stringify({
          itemId: item.id,
          mode,
          focus: state.focusContext || {},
          targetNodeId,
        }),
      });

      const challenge = (data && data.challenge) || data;
      if (!challenge || !challenge.challengeId) {
        throw new Error('Server returned an invalid autofill challenge.');
      }

      openConfirmModal(cand, challenge);
    } catch (err) {
      showToast('Challenge Failed', err.message || 'Unable to issue autofill challenge.', 'error');
    }
  }

  function openConfirmModal(cand, challenge) {
    stopChallengeTimer();
    state.activeCandidate = cand;
    state.activeChallenge = challenge;

    const item = cand.item || cand;
    el.confirmItemTitle.textContent = item.title || item.id || 'Credential';
    el.confirmItemUser.textContent = item.username || item.subtitle || '—';
    el.confirmTargetNode.textContent = challenge.targetNodeId || item.targetNodeId || state.info?.nodeId || 'local';
    el.confirmMode.textContent = formatFillMode(challenge.mode || el.fillModeSelect.value);
    el.confirmSubmit.textContent = el.autoSubmitToggle.checked ? 'Yes (Press Enter)' : 'No';

    const hash = challenge.focusHash || state.focusHash || '';
    el.confirmFocusHash.textContent = hash ? `${hash.slice(0, 16)}…` : '—';
    el.confirmFocusHash.title = hash;

    el.confirmNonSecureWarning.classList.toggle('hidden', state.isSecureField);

    el.btnConfirmExecute.disabled = false;
    el.btnConfirmReissue.classList.add('hidden');
    el.confirmModal.classList.remove('hidden');

    const expiresMs = challenge.expiresAt ? new Date(challenge.expiresAt).getTime() : Date.now() + 30000;
    const now = Date.now();
    state.challengeTotalMs = Math.max(1000, expiresMs - now);

    const updateTtl = () => {
      const remainingMs = Math.max(0, expiresMs - Date.now());
      const pct = Math.max(0, Math.min(100, (remainingMs / state.challengeTotalMs) * 100));
      const secs = (remainingMs / 1000).toFixed(1);

      el.confirmTtlBar.style.width = `${pct}%`;
      el.confirmTtlBar.classList.toggle('is-low', remainingMs < 7000);
      el.confirmTtlText.textContent = remainingMs > 0 ? `${secs}s remaining` : 'Expired';

      if (remainingMs <= 0) {
        stopChallengeTimer();
        el.btnConfirmExecute.disabled = true;
        el.btnConfirmReissue.classList.remove('hidden');
      }
    };

    updateTtl();
    state.challengeTimer = setInterval(updateTtl, 100);
  }

  function stopChallengeTimer() {
    if (state.challengeTimer) {
      clearInterval(state.challengeTimer);
      state.challengeTimer = null;
    }
  }

  function closeConfirmModal() {
    stopChallengeTimer();
    state.activeChallenge = null;
    state.activeCandidate = null;
    el.confirmModal.classList.add('hidden');
  }

  async function executeActiveChallenge() {
    const ch = state.activeChallenge;
    if (!ch) return;

    el.btnConfirmExecute.disabled = true;
    try {
      const payload = {
        challengeId: ch.challengeId,
        nonce: ch.nonce,
        itemId: ch.itemId,
        targetNodeId: ch.targetNodeId,
        mode: ch.mode || el.fillModeSelect.value,
        confirmedBy: 'local-operator',
        submit: Boolean(el.autoSubmitToggle.checked),
      };

      const data = await apiJson('/api/autofill/execute', {
        method: 'POST',
        body: JSON.stringify(payload),
      });

      const result = (data && data.result) || data || {};
      const ok = Boolean(result.ok ?? result.success ?? false);
      if (!ok) {
        throw new Error(result.errorMessage || result.error || 'Autofill execution was rejected.');
      }

      const receipt = result.receipt || {};
      const auditId = receipt.auditId || receipt.receiptId || ch.challengeId;
      const clipboardLabel = receipt.clipboardTouched === false || receipt.clipboardTouched === undefined
        ? 'Clipboard: Untouched'
        : 'Clipboard: Touched';
      const fieldsText = Array.isArray(receipt.injectedFields) && receipt.injectedFields.length
        ? `Fields: ${receipt.injectedFields.join(', ')}`
        : (typeof receipt.stepsExecuted === 'number' ? `Steps: ${receipt.stepsExecuted}` : 'HID injection complete');

      closeConfirmModal();
      showToast(
        'Autofill Executed',
        `Receipt ${String(auditId).slice(0, 12)} · ${fieldsText} · ${clipboardLabel}`,
        'success',
        6000
      );
      loadAuditEvents();
    } catch (err) {
      el.btnConfirmExecute.disabled = false;
      showToast('Autofill Rejected', err.message || 'Execution failed.', 'error', 5500);
      loadAuditEvents();
    }
  }

  // ---------------------------------------------------------------------------
  // Vault Management, Subtle Overflow Menu, Two-Step Delete & Live TOTP
  // ---------------------------------------------------------------------------
  function closeAllOverflowMenus() {
    state.openOverflowItemId = null;
    el.vaultList.querySelectorAll('.overflow-menu').forEach((menu) => menu.classList.add('hidden'));
    el.vaultList.querySelectorAll('.btn-overflow').forEach((btn) => btn.setAttribute('aria-expanded', 'false'));
  }

  function openDeleteModal(item) {
    closeAllOverflowMenus();
    state.pendingDeleteItem = item;
    el.deleteModalItemTitle.textContent = item.title || item.id || 'Untitled Credential';
    const subParts = [item.subtitle, item.username].filter((v, idx, arr) => v && arr.indexOf(v) === idx);
    el.deleteModalItemSub.textContent = subParts.join(' · ');
    el.deleteModalItemSub.classList.toggle('hidden', subParts.length === 0);
    el.btnDeleteConfirm.disabled = false;
    el.btnDeleteConfirm.textContent = 'Delete';
    el.deleteConfirmModal.classList.remove('hidden');
    el.btnDeleteCancel.focus();
  }

  function closeDeleteModal() {
    state.pendingDeleteItem = null;
    el.deleteConfirmModal.classList.add('hidden');
  }

  async function confirmDeleteVaultItem() {
    const item = state.pendingDeleteItem;
    if (!item) return;

    el.btnDeleteConfirm.disabled = true;
    el.btnDeleteConfirm.textContent = 'Deleting…';
    try {
      await apiJson(`/api/vault/items/${encodeURIComponent(item.id)}`, { method: 'DELETE' });
      state.totpCache.delete(item.id);
      closeDeleteModal();
      showToast('Credential Deleted', `${item.title || item.id} removed from vault.`, 'info');
      await loadVaultItems();
    } catch (err) {
      el.btnDeleteConfirm.disabled = false;
      el.btnDeleteConfirm.textContent = 'Delete';
      showToast('Delete Failed', err.message || 'Unable to delete credential.', 'error');
    }
  }

  async function loadVaultItems() {
    try {
      const data = await apiJson('/api/vault/items');
      state.vaultItems = Array.isArray(data?.items) ? data.items : [];
      renderVaultList();
      refreshAllTotps();
    } catch (err) {
      el.vaultList.innerHTML = `<div class="empty-state">${escapeHtml(err.message || 'Failed to load vault items.')}</div>`;
    }
  }

  function renderVaultList() {
    closeAllOverflowMenus();
    const query = (el.vaultSearch.value || '').trim().toLowerCase();
    const filtered = state.vaultItems.filter((item) => {
      if (!query) return true;
      const haystack = [
        item.title,
        item.subtitle,
        item.username,
        item.url,
        item.kind,
        item.subkind,
        item.subtype,
        ...(Array.isArray(item.hosts) ? item.hosts : []),
        ...(Array.isArray(item.envKeys) ? item.envKeys : []),
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase();
      return haystack.includes(query);
    });

    el.vaultCount.textContent = String(filtered.length);

    if (filtered.length === 0) {
      el.vaultList.innerHTML = query
        ? '<div class="empty-state">No vault items match your search.</div>'
        : '<div class="empty-state">Your credential vault is empty. Click <strong>+ Add</strong> to store one.</div>';
      return;
    }

    el.vaultList.innerHTML = '';
    filtered.forEach((item) => {
      const subkind = item.subkind || item.subtype || '';
      const kindBadge = getKindBadge(item.kind, subkind);
      const hostsText = Array.isArray(item.hosts) && item.hosts.length ? item.hosts.join(', ') : (item.url || '');
      const envKeys = Array.isArray(item.envKeys) ? item.envKeys.filter(Boolean) : [];
      const totpEntry = state.totpCache.get(item.id);

      const primarySub = item.subtitle || item.username || (envKeys.length ? `${envKeys.length} environment ${envKeys.length === 1 ? 'key' : 'keys'}` : '—');
      const secondaryUser = item.subtitle && item.username && item.subtitle !== item.username ? item.username : '';

      const card = document.createElement('div');
      card.className = 'item-card';
      card.dataset.itemId = item.id;

      let totpHtml = '';
      if (item.hasTotp) {
        const codeText = totpEntry ? formatTotpCode(totpEntry.code) : '••• •••';
        const rem = totpEntry ? Math.max(0, Math.ceil(totpEntry.remainingSec)) : '—';
        const expiringCls = totpEntry && totpEntry.remainingSec <= 5 ? 'expiring' : '';
        totpHtml = `
          <button class="totp-chip" type="button" data-totp-id="${escapeHtml(item.id)}" title="Live TOTP code (click to refresh)">
            <span class="totp-code">${escapeHtml(codeText)}</span>
            <span class="totp-timer ${expiringCls}">${escapeHtml(rem)}s</span>
          </button>
        `;
      }

      let envKeysHtml = '';
      if (envKeys.length > 0) {
        const visibleKeys = envKeys.slice(0, 4);
        const overflowCount = envKeys.length - visibleKeys.length;
        envKeysHtml = `
          <div class="env-keys-row">
            ${visibleKeys.map((k) => `<span class="env-key-chip" title="${escapeHtml(k)}">${escapeHtml(k)}</span>`).join('')}
            ${overflowCount > 0 ? `<span class="env-key-chip">+${overflowCount}</span>` : ''}
          </div>
        `;
      }

      card.innerHTML = `
        <div class="item-top">
          <div style="min-width:0">
            <div class="item-title">${escapeHtml(item.title || 'Untitled')}</div>
            <div class="item-sub mono">${escapeHtml(primarySub)}</div>
            ${secondaryUser ? `<div class="item-sub mono">${escapeHtml(secondaryUser)}</div>` : ''}
          </div>
          <div class="item-top-actions">
            <span class="badge ${kindBadge.cls}">${escapeHtml(kindBadge.label)}</span>
            <div class="card-overflow-wrap">
              <button class="btn-overflow" type="button" aria-label="More actions for ${escapeHtml(item.title || 'credential')}" aria-haspopup="menu" aria-expanded="false" title="More actions">
                <svg viewBox="0 0 24 24" width="15" height="15" fill="currentColor" aria-hidden="true">
                  <circle cx="5" cy="12" r="1.8"></circle>
                  <circle cx="12" cy="12" r="1.8"></circle>
                  <circle cx="19" cy="12" r="1.8"></circle>
                </svg>
              </button>
              <div class="overflow-menu hidden" role="menu">
                <button class="overflow-menu-item is-danger btn-menu-delete" type="button" role="menuitem">
                  <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <polyline points="3 6 5 6 21 6"></polyline>
                    <path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"></path>
                    <path d="M10 11v6"></path>
                    <path d="M14 11v6"></path>
                  </svg>
                  <span>Delete Credential…</span>
                </button>
              </div>
            </div>
          </div>
        </div>
        ${hostsText ? `<div class="item-sub truncate" style="margin-top:5px" title="${escapeHtml(hostsText)}">${escapeHtml(hostsText)}</div>` : ''}
        ${envKeysHtml}
        ${totpHtml || item.targetNodeId ? `
          <div class="item-footer">
            <div style="display:flex;align-items:center;gap:6px;min-width:0">
              ${totpHtml || `<span class="item-reason">Node: ${escapeHtml(item.targetNodeId)}</span>`}
            </div>
          </div>
        ` : ''}
      `;

      const totpBtn = card.querySelector('.totp-chip');
      if (totpBtn) {
        totpBtn.addEventListener('click', () => fetchTotpForItem(item.id));
      }

      const overflowBtn = card.querySelector('.btn-overflow');
      const overflowMenu = card.querySelector('.overflow-menu');
      overflowBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        const isOpen = !overflowMenu.classList.contains('hidden');
        closeAllOverflowMenus();
        if (!isOpen) {
          overflowMenu.classList.remove('hidden');
          overflowBtn.setAttribute('aria-expanded', 'true');
          state.openOverflowItemId = item.id;
        }
      });

      card.querySelector('.btn-menu-delete').addEventListener('click', (e) => {
        e.stopPropagation();
        openDeleteModal(item);
      });

      el.vaultList.appendChild(card);
    });
  }

  function formatTotpCode(code) {
    const str = String(code || '').replace(/\s+/g, '');
    if (str.length === 6) return `${str.slice(0, 3)} ${str.slice(3)}`;
    return str || '—';
  }

  async function fetchTotpForItem(itemId) {
    try {
      const data = await apiJson(`/api/vault/items/${encodeURIComponent(itemId)}/totp`);
      if (data && data.code) {
        state.totpCache.set(itemId, {
          code: data.code,
          remainingSec: Number(data.remainingSec ?? 30),
          period: Number(data.period ?? 30),
          fetchedAt: Date.now(),
        });
        updateTotpChipDom(itemId);
      }
    } catch {
      // Silently ignore transient TOTP errors
    }
  }

  function refreshAllTotps() {
    state.vaultItems.forEach((item) => {
      if (item.hasTotp) {
        fetchTotpForItem(item.id);
      }
    });
  }

  function updateTotpChipDom(itemId) {
    const chip = el.vaultList.querySelector(`.totp-chip[data-totp-id="${CSS.escape(itemId)}"]`);
    if (!chip) return;
    const entry = state.totpCache.get(itemId);
    if (!entry) return;
    const codeEl = chip.querySelector('.totp-code');
    const timerEl = chip.querySelector('.totp-timer');
    if (codeEl) codeEl.textContent = formatTotpCode(entry.code);
    if (timerEl) {
      const rem = Math.max(0, Math.ceil(entry.remainingSec));
      timerEl.textContent = `${rem}s`;
      timerEl.classList.toggle('expiring', rem <= 5);
    }
  }

  function startTotpTicker() {
    if (state.totpTickTimer) return;
    state.totpTickTimer = setInterval(() => {
      if (state.totpCache.size === 0) return;
      for (const [itemId, entry] of state.totpCache.entries()) {
        entry.remainingSec = Math.max(0, entry.remainingSec - 1);
        updateTotpChipDom(itemId);
        if (entry.remainingSec <= 0) {
          fetchTotpForItem(itemId);
        }
      }
    }, 1000);
  }

  async function handleCreateCredential(e) {
    e.preventDefault();
    el.btnSaveCredential.disabled = true;

    const hostsRaw = el.credHosts.value.trim();
    const hosts = hostsRaw
      ? hostsRaw.split(',').map((h) => h.trim()).filter(Boolean)
      : [];

    const subkind = el.credKind.value === 'system_key' ? el.credSubtype.value : '';
    const payload = {
      kind: el.credKind.value,
      subtype: subkind,
      subkind,
      title: el.credTitle.value.trim(),
      username: el.credUsername.value.trim(),
      password: el.credPassword.value,
      url: el.credUrl.value.trim(),
      hosts,
      targetNodeId: el.credNodeId.value.trim(),
      totpSecret: el.credTotp.value.trim(),
    };

    try {
      await apiJson('/api/vault/items', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      el.addForm.reset();
      toggleAddForm(false);
      showToast('Credential Saved', `${payload.title} added to Pebble Vault.`, 'success');
      await loadVaultItems();
    } catch (err) {
      showToast('Save Failed', err.message || 'Unable to store credential.', 'error');
    } finally {
      el.btnSaveCredential.disabled = false;
    }
  }

  function toggleAddForm(forceState) {
    const nextOpen = typeof forceState === 'boolean'
      ? forceState
      : el.addForm.classList.contains('hidden');
    el.addForm.classList.toggle('hidden', !nextOpen);
    el.btnToggleAddForm.setAttribute('aria-expanded', String(nextOpen));
    syncSubtypeVisibility();
    if (nextOpen) {
      el.credTitle.focus();
    }
  }

  function syncSubtypeVisibility() {
    const isSystem = el.credKind.value === 'system_key';
    el.credSubtypeWrap.style.opacity = isSystem ? '1' : '0.45';
    el.credSubtype.disabled = !isSystem;
    if (!isSystem) {
      el.credSubtype.value = '';
    }
  }

  // ---------------------------------------------------------------------------
  // Audit Feed
  // ---------------------------------------------------------------------------
  async function loadAuditEvents() {
    try {
      const data = await apiJson('/api/autofill/audit');
      state.auditEvents = Array.isArray(data?.events) ? data.events : [];
      renderAuditList();
    } catch (err) {
      el.auditList.innerHTML = `<div class="empty-state">${escapeHtml(err.message || 'Failed to load audit log.')}</div>`;
    }
  }

  function renderAuditList() {
    if (state.auditEvents.length === 0) {
      el.auditList.innerHTML = '<div class="empty-state">No autofill audit events recorded yet.</div>';
      return;
    }

    el.auditList.innerHTML = '';
    const sorted = [...state.auditEvents].sort((a, b) => {
      const ta = new Date(a.occurredAt || a.executedAt || a.timestamp || 0).getTime();
      const tb = new Date(b.occurredAt || b.executedAt || b.timestamp || 0).getTime();
      return tb - ta;
    });

    sorted.forEach((ev) => {
      const outcome = String(ev.outcome || ev.action || 'recorded').toLowerCase();
      let outcomeCls = 'badge-muted';
      if (outcome.includes('success') || outcome.includes('ok') || outcome.includes('completed')) {
        outcomeCls = 'badge-green';
      } else if (outcome.includes('deny') || outcome.includes('abort') || outcome.includes('fail') || outcome.includes('reject')) {
        outcomeCls = 'badge-red';
      } else if (outcome.includes('challenge') || outcome.includes('issue')) {
        outcomeCls = 'badge-blue';
      }

      const ts = formatTimestamp(ev.occurredAt || ev.executedAt || ev.timestamp);
      const fields = Array.isArray(ev.injectedFields) && ev.injectedFields.length
        ? ev.injectedFields.join(', ')
        : (ev.reason || (ev.action ? `Action: ${ev.action}` : '—'));
      const clipboardUntouched = ev.clipboardTouched !== true;

      const card = document.createElement('div');
      card.className = 'item-card';
      card.innerHTML = `
        <div class="item-top">
          <div style="min-width:0">
            <div class="item-title">${escapeHtml(formatFillMode(ev.mode) || ev.action || 'Autofill Event')}</div>
            <div class="item-sub mono">${escapeHtml(ts)}${ev.itemId ? ` · ${escapeHtml(String(ev.itemId).slice(0, 12))}` : ''}</div>
          </div>
          <span class="badge ${outcomeCls}">${escapeHtml(ev.outcome || ev.action || 'event')}</span>
        </div>
        <div class="item-meta">
          <span class="badge ${clipboardUntouched ? 'badge-green' : 'badge-red'}">
            ${clipboardUntouched ? 'Clipboard: Untouched' : 'Clipboard: Touched'}
          </span>
          ${ev.mode ? `<span class="badge badge-muted">${escapeHtml(ev.mode)}</span>` : ''}
        </div>
        <div class="item-sub" style="margin-top:6px">${escapeHtml(fields)}</div>
      `;
      el.auditList.appendChild(card);
    });
  }

  // ---------------------------------------------------------------------------
  // Fullscreen & UI Wiring
  // ---------------------------------------------------------------------------
  function toggleFullscreen() {
    if (!document.fullscreenElement) {
      el.viewportPane.requestFullscreen?.().catch(() => {});
    } else {
      document.exitFullscreen?.().catch(() => {});
    }
  }

  function bindEvents() {
    el.autofillKbd.textContent = isMac ? '⌘⇧L' : 'Ctrl+Shift+L';

    // View Navigation
    el.btnNavComputers.addEventListener('click', () => {
      if (state.view !== 'computers') showComputersHome();
    });
    el.btnBackComputers.addEventListener('click', () => showComputersHome());
    el.btnOverlayBack.addEventListener('click', () => showComputersHome());
    el.btnRefreshPeers.addEventListener('click', () => loadMeshPeers());

    // macOS Permissions Banner
    el.btnPermRequest.addEventListener('click', () => requestMissingPermissions());
    el.btnPermRefresh.addEventListener('click', async () => {
      await loadDesktopPermissions();
      if (state.view === 'computers') refreshComputerPreviews();
    });

    el.displaySelect.addEventListener('change', () => {
      state.selectedDisplay = el.displaySelect.value;
      connectStream();
    });

    el.fpsSelect.addEventListener('change', () => {
      state.fps = Number(el.fpsSelect.value) || 30;
      connectStream();
    });

    el.btnSmartAutofill.addEventListener('click', () => triggerSmartAutofill());
    el.btnToggleDrawer.addEventListener('click', () => {
      const next = !state.drawerOpen;
      setDrawerOpen(next);
      if (next && state.view === 'computers') {
        switchTab('vault');
      }
    });
    el.btnCloseDrawer.addEventListener('click', () => setDrawerOpen(false));
    el.btnFullscreen.addEventListener('click', () => toggleFullscreen());
    el.btnOverlayRetry.addEventListener('click', async () => {
      await loadHostInfo();
      await loadDesktopPermissions();
      connectStream();
    });

    el.tabButtons.forEach((btn) => {
      btn.addEventListener('click', () => switchTab(btn.dataset.tab));
    });

    el.btnProbeFocus.addEventListener('click', () => probeAndMatch());

    // Vault
    el.vaultSearch.addEventListener('input', () => renderVaultList());
    el.btnToggleAddForm.addEventListener('click', () => toggleAddForm());
    el.btnCancelAdd.addEventListener('click', () => toggleAddForm(false));
    el.credKind.addEventListener('change', () => syncSubtypeVisibility());
    el.addForm.addEventListener('submit', handleCreateCredential);

    // Close overflow menu on outside click
    document.addEventListener('click', () => {
      if (state.openOverflowItemId) {
        closeAllOverflowMenus();
      }
    });

    // Audit
    el.btnRefreshAudit.addEventListener('click', () => loadAuditEvents());

    // Autofill Confirmation modal
    el.btnConfirmCancel.addEventListener('click', () => closeConfirmModal());
    el.confirmModal.addEventListener('click', (e) => {
      if (e.target === el.confirmModal) closeConfirmModal();
    });
    el.btnConfirmExecute.addEventListener('click', () => executeActiveChallenge());
    el.btnConfirmReissue.addEventListener('click', () => {
      if (state.activeCandidate) {
        requestChallengeForCandidate(state.activeCandidate);
      }
    });

    // Two-Step Vault Delete Confirmation modal
    el.btnDeleteCancel.addEventListener('click', () => closeDeleteModal());
    el.deleteConfirmModal.addEventListener('click', (e) => {
      if (e.target === el.deleteConfirmModal) closeDeleteModal();
    });
    el.btnDeleteConfirm.addEventListener('click', () => confirmDeleteVaultItem());

    // Refresh previews when tab regains visibility
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden && state.view === 'computers') {
        refreshComputerPreviews();
      }
    });
  }

  // ---------------------------------------------------------------------------
  // Bootstrap
  // ---------------------------------------------------------------------------
  async function init() {
    bindEvents();
    setupCanvasInput();
    startTotpTicker();

    setView('computers');
    await loadHostInfo();
    await Promise.all([
      loadDesktopPermissions(),
      loadMeshPeers(),
    ]);
    loadVaultItems();
    loadAuditEvents();
  }

  init();
})();
