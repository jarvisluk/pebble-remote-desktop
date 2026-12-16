(() => {
  'use strict';

  // ---------------------------------------------------------------------------
  // State
  // ---------------------------------------------------------------------------
  const state = {
    info: null,
    displays: [],
    selectedDisplay: '',
    fps: 30,

    // Transport
    ws: null,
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

    // Confirmation Modal
    activeChallenge: null,
    activeCandidate: null,
    challengeTimer: null,
    challengeTotalMs: 30000,

    // Vault & TOTP
    vaultItems: [],
    totpCache: new Map(), // itemId -> { code, remainingSec, period, fetchedAt }
    totpTickTimer: null,

    // Audit
    auditEvents: [],
  };

  // ---------------------------------------------------------------------------
  // DOM References
  // ---------------------------------------------------------------------------
  const el = {
    hostBadge: document.getElementById('host-badge'),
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
    btnOverlayRetry: document.getElementById('btn-overlay-retry'),

    viewportPane: document.getElementById('viewport-pane'),
    canvas: document.getElementById('desktop-canvas'),
    overlay: document.getElementById('viewport-overlay'),
    overlayIcon: document.getElementById('overlay-icon'),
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

    // Confirmation modal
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

  function isModalOpen() {
    return !el.confirmModal.classList.contains('hidden');
  }

  function isEditableElement(target) {
    if (!target || target === document.body) return false;
    const tag = target.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
    return Boolean(target.isContentEditable);
  }

  // ---------------------------------------------------------------------------
  // Host Info & Displays
  // ---------------------------------------------------------------------------
  async function loadHostInfo() {
    try {
      const info = await apiJson('/api/info');
      state.info = info;

      const hostParts = [info.hostname || 'local', [info.os, info.arch].filter(Boolean).join('/')].filter(Boolean);
      el.hostBadge.textContent = hostParts.join(' · ');

      if (info.nodeId && !el.credNodeId.value) {
        el.credNodeId.placeholder = info.nodeId;
      }

      updatePermissionsUI(info.permissions || {});

      if (Array.isArray(info.displays) && info.displays.length > 0) {
        applyDisplays(info.displays);
      } else {
        await loadDisplays();
      }
    } catch (err) {
      el.hostBadge.textContent = 'Host unreachable';
      setStatusPill(el.connPill, 'err', 'Offline');
      showOverlay('Host Unreachable', err.message || 'Unable to query /api/info.', true);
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

  function updatePermissionsUI(perms) {
    if (typeof perms.screenRecording === 'boolean') {
      setStatusPill(
        el.permScreenPill,
        perms.screenRecording ? 'ok' : 'err',
        perms.screenRecording ? 'Screen OK' : 'Screen Denied'
      );
      if (!perms.screenRecording) {
        state.screenPermissionBlocked = true;
        showOverlay(
          'Screen Recording Permission Required',
          'Grant Screen Recording access to Pebble Remote Desktop in System Settings → Privacy & Security → Screen Recording, then reconnect.',
          true
        );
      }
    }
    if (typeof perms.accessibility === 'boolean') {
      setStatusPill(
        el.permAxPill,
        perms.accessibility ? 'ok' : 'warn',
        perms.accessibility ? 'AX OK' : 'AX Denied'
      );
    }
  }

  // ---------------------------------------------------------------------------
  // Remote Desktop Stream (WebSocket + HTTP Fallback)
  // ---------------------------------------------------------------------------
  function showOverlay(title, desc, isWarn = false) {
    el.overlayTitle.textContent = title;
    el.overlayDesc.textContent = desc;
    el.overlayIcon.classList.toggle('is-warn', Boolean(isWarn));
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
    if (state.pollTimer) return;
    state.transportMode = 'http';
    setStatusPill(el.connPill, 'warn', 'HTTP Fallback');

    const intervalMs = Math.max(120, Math.round(1000 / Math.min(state.fps, 10)));
    const fetchOnce = async () => {
      if (state.pollInFlight || state.transportMode === 'ws') return;
      state.pollInFlight = true;
      try {
        const params = new URLSearchParams();
        if (state.selectedDisplay) params.set('display', state.selectedDisplay);
        params.set('_t', String(Date.now()));
        const res = await fetch(`/api/desktop/frame?${params.toString()}`, { cache: 'no-store' });
        if (res.status === 503) {
          let payload = {};
          try { payload = await res.json(); } catch {}
          if (payload.permissionRequired) {
            state.screenPermissionBlocked = true;
            setStatusPill(el.permScreenPill, 'err', 'Screen Denied');
            showOverlay(
              'Screen Recording Permission Required',
              payload.error || 'Enable Screen Recording permission for Pebble Remote Desktop in macOS System Settings.',
              true
            );
          } else {
            showOverlay('Display Stream Unavailable', payload.error || 'Capture service returned 503.', true);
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

  function disconnectStream() {
    if (state.reconnectTimer) {
      clearTimeout(state.reconnectTimer);
      state.reconnectTimer = null;
    }
    stopHttpFallback();
    if (state.ws) {
      const old = state.ws;
      state.ws = null;
      old.onopen = null;
      old.onmessage = null;
      old.onerror = null;
      old.onclose = null;
      try { old.close(); } catch {}
    }
  }

  function connectStream() {
    disconnectStream();
    state.transportMode = 'connecting';
    setStatusPill(el.connPill, 'warn', 'Connecting');

    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const params = new URLSearchParams();
    if (state.selectedDisplay) params.set('display', state.selectedDisplay);
    params.set('fps', String(state.fps));
    const wsUrl = `${proto}//${location.host}/ws/desktop?${params.toString()}`;

    let ws;
    try {
      ws = new WebSocket(wsUrl);
    } catch {
      startHttpFallback();
      scheduleReconnect();
      return;
    }

    ws.binaryType = 'blob';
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
      if (event.data instanceof Blob) {
        renderFrameBlob(event.data);
      } else if (event.data instanceof ArrayBuffer) {
        renderFrameBlob(new Blob([event.data], { type: 'image/jpeg' }));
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
    if (msg.permissionRequired) {
      state.screenPermissionBlocked = true;
      setStatusPill(el.permScreenPill, 'err', 'Screen Denied');
      showOverlay(
        'Screen Recording Permission Required',
        msg.error || 'Enable Screen Recording permission in macOS System Settings and click Reconnect.',
        true
      );
    } else if (msg.error && !state.hasReceivedFrame) {
      showOverlay('Stream Status', msg.error, true);
    }
  }

  function scheduleReconnect() {
    if (state.reconnectTimer) return;
    const delay = Math.min(10000, 1200 * Math.pow(1.6, state.reconnectAttempts));
    state.reconnectAttempts += 1;
    state.reconnectTimer = setTimeout(() => {
      state.reconnectTimer = null;
      connectStream();
    }, delay);
  }

  // ---------------------------------------------------------------------------
  // HID Input Forwarding (Mouse & Keyboard)
  // ---------------------------------------------------------------------------
  function sendHid(payload) {
    if (!state.ws || state.ws.readyState !== WebSocket.OPEN) return;
    try {
      state.ws.send(JSON.stringify(payload));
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
            sendHid({ type: 'mouse_move', x: state.pendingMouseMove.x, y: state.pendingMouseMove.y });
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
        x: coords.x,
        y: coords.y,
        button: mapMouseButton(e.button),
      });
    });

    el.canvas.addEventListener('mouseup', (e) => {
      const coords = getNormalizedCoords(e);
      if (!coords) return;
      sendHid({
        type: 'mouse_up',
        x: coords.x,
        y: coords.y,
        button: mapMouseButton(e.button),
      });
    });

    el.canvas.addEventListener('wheel', (e) => {
      e.preventDefault();
      const coords = getNormalizedCoords(e);
      if (!coords) return;
      sendHid({
        type: 'mouse_wheel',
        x: coords.x,
        y: coords.y,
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

      // Escape closes confirmation modal
      if (e.key === 'Escape' && isModalOpen()) {
        e.preventDefault();
        closeConfirmModal();
        return;
      }

      // Strictly forward keyboard ONLY when canvas is focused and no modal/input is open
      if (document.activeElement !== el.canvas) return;
      if (isModalOpen() || isEditableElement(e.target)) return;

      e.preventDefault();
      sendHid({
        type: 'key_down',
        key: e.key,
        code: e.code,
        modifiers: getEventModifiers(e),
      });
    });

    window.addEventListener('keyup', (e) => {
      if (document.activeElement !== el.canvas) return;
      if (isModalOpen() || isEditableElement(e.target)) return;

      e.preventDefault();
      sendHid({
        type: 'key_up',
        key: e.key,
        code: e.code,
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
      // Probe focus first (also obtains focusHash) and match candidates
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

      // Auto-select recommended mode from top candidate if unambiguous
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
      const subtype = item.subtype || item.subkind || '';
      const kindBadge = getKindBadge(item.kind, subtype);

      const card = document.createElement('div');
      card.className = 'item-card';
      card.innerHTML = `
        <div class="item-top">
          <div style="min-width:0">
            <div class="item-title">${escapeHtml(item.title || 'Untitled Credential')}</div>
            <div class="item-sub mono">${escapeHtml(item.username || item.url || '—')}</div>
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
    el.confirmItemUser.textContent = item.username || '—';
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
  // Vault Management & Live TOTP
  // ---------------------------------------------------------------------------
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
    const query = (el.vaultSearch.value || '').trim().toLowerCase();
    const filtered = state.vaultItems.filter((item) => {
      if (!query) return true;
      const haystack = [
        item.title,
        item.username,
        item.url,
        item.kind,
        item.subtype || item.subkind,
        ...(Array.isArray(item.hosts) ? item.hosts : []),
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
        : '<div class="empty-state">Your credential vault is empty. Click <strong>+ Add Credential</strong> to store one.</div>';
      return;
    }

    el.vaultList.innerHTML = '';
    filtered.forEach((item) => {
      const subtype = item.subtype || item.subkind || '';
      const kindBadge = getKindBadge(item.kind, subtype);
      const hostsText = Array.isArray(item.hosts) && item.hosts.length ? item.hosts.join(', ') : (item.url || '');
      const totpEntry = state.totpCache.get(item.id);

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

      card.innerHTML = `
        <div class="item-top">
          <div style="min-width:0">
            <div class="item-title">${escapeHtml(item.title || 'Untitled')}</div>
            <div class="item-sub mono">${escapeHtml(item.username || '—')}</div>
          </div>
          <span class="badge ${kindBadge.cls}">${escapeHtml(kindBadge.label)}</span>
        </div>
        ${hostsText ? `<div class="item-sub truncate" style="margin-top:5px" title="${escapeHtml(hostsText)}">${escapeHtml(hostsText)}</div>` : ''}
        <div class="item-footer">
          <div style="display:flex;align-items:center;gap:6px;min-width:0">
            ${totpHtml || `<span class="item-reason">${item.targetNodeId ? `Node: ${escapeHtml(item.targetNodeId)}` : 'Ready for HID fill'}</span>`}
          </div>
          <button class="btn btn-danger-subtle btn-xs btn-delete-item" type="button">Delete</button>
        </div>
      `;

      const totpBtn = card.querySelector('.totp-chip');
      if (totpBtn) {
        totpBtn.addEventListener('click', () => fetchTotpForItem(item.id));
      }

      card.querySelector('.btn-delete-item').addEventListener('click', () => deleteVaultItem(item));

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

    const payload = {
      kind: el.credKind.value,
      subtype: el.credKind.value === 'system_key' ? el.credSubtype.value : '',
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

  async function deleteVaultItem(item) {
    try {
      await apiJson(`/api/vault/items/${encodeURIComponent(item.id)}`, { method: 'DELETE' });
      state.totpCache.delete(item.id);
      showToast('Credential Deleted', `${item.title || item.id} removed from vault.`, 'info');
      await loadVaultItems();
    } catch (err) {
      showToast('Delete Failed', err.message || 'Unable to delete credential.', 'error');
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
    // Show newest first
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

    el.displaySelect.addEventListener('change', () => {
      state.selectedDisplay = el.displaySelect.value;
      connectStream();
    });

    el.fpsSelect.addEventListener('change', () => {
      state.fps = Number(el.fpsSelect.value) || 30;
      connectStream();
    });

    el.btnSmartAutofill.addEventListener('click', () => triggerSmartAutofill());
    el.btnToggleDrawer.addEventListener('click', () => setDrawerOpen(!state.drawerOpen));
    el.btnCloseDrawer.addEventListener('click', () => setDrawerOpen(false));
    el.btnFullscreen.addEventListener('click', () => toggleFullscreen());
    el.btnOverlayRetry.addEventListener('click', async () => {
      await loadHostInfo();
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

    // Audit
    el.btnRefreshAudit.addEventListener('click', () => loadAuditEvents());

    // Confirmation modal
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
  }

  // ---------------------------------------------------------------------------
  // Bootstrap
  // ---------------------------------------------------------------------------
  async function init() {
    bindEvents();
    setupCanvasInput();
    startTotpTicker();

    await loadHostInfo();
    connectStream();
    loadVaultItems();
    loadAuditEvents();
  }

  init();
})();
