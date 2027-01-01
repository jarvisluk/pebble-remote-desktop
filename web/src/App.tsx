import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { AuthGate } from './components/AuthGate';
import { buildVisibleHostPeers, HostsView } from './components/HostsView';
import {
  IconDevices,
  IconMonitor,
  IconPebbleMark,
  IconSettings,
  IconTerminal,
  IconVault,
} from './components/Icons';
import type { TerminalLaunchRequest } from './components/TerminalView';
import { WinWindowControls } from './components/WinWindowControls';

const PairingApprovalModal = lazy(() =>
  import('./components/PairingApprovalModal').then((m) => ({ default: m.PairingApprovalModal }))
);

const DesktopView = lazy(() =>
  import('./components/DesktopView').then((m) => ({ default: m.DesktopView }))
);
const TerminalView = lazy(() =>
  import('./components/TerminalView').then((m) => ({ default: m.TerminalView }))
);
const VaultView = lazy(() =>
  import('./components/VaultView').then((m) => ({ default: m.VaultView }))
);
const SettingsView = lazy(() =>
  import('./components/SettingsView').then((m) => ({ default: m.SettingsView }))
);
import {
  detectInitialLocalePreference,
  hasLocaleDictionary,
  loadLocaleDictionary,
  resolveLocale,
  translate,
  type MessageKey,
} from './i18n/messages';
import {
  ApiError,
  apiJson,
  buildEventSourceUrl,
  cleanPeerName,
  normalizeHostSettings,
  setPeerUnauthorizedHandler,
  setSessionToken,
  setUnauthorizedHandler,
  shouldShowMacOSPermissions,
} from './lib/api';
import { APP_BOOT_PERF_MS, diagLogger } from './lib/diagnosticsLogger';
import type {
  AuthFailureDiagnostic,
  BootstrapResponse,
  DisplayInfo,
  HostCapabilities,
  HostInfo,
  HostSettings,
  Locale,
  LocalePreference,
  MeshLeaveResponse,
  MeshPeer,
  NavRoute,
  PendingJoinRequest,
  PendingJoinRequestsResponse,
  PermissionsSummary,
  ThemeMode,
} from './types/api';

interface ToastItem {
  id: number;
  title: string;
  body?: string;
  variant: 'ok' | 'error' | 'info';
}

function routeFromPath(pathname: string): NavRoute {
  const clean = pathname.replace(/\/+$/, '') || '/';
  if (clean === '/desktop') return 'desktop';
  if (clean === '/terminal') return 'terminal';
  if (clean === '/vault') return 'vault';
  if (clean === '/settings') return 'settings';
  return 'hosts';
}

function detectInitialTheme(): ThemeMode {
  try {
    const params = new URLSearchParams(window.location.search);
    const qTheme = params.get('theme');
    if (qTheme === 'light' || qTheme === 'dark' || qTheme === 'system') return qTheme;
    const saved = localStorage.getItem('pebble.theme');
    if (saved === 'light' || saved === 'dark' || saved === 'system') return saved;
  } catch {
    // ignore
  }
  return 'system';
}

export function App() {
  const [route, setRoute] = useState<NavRoute>(() => routeFromPath(window.location.pathname));
  const [theme, setTheme] = useState<ThemeMode>(detectInitialTheme);
  const [localePref, setLocalePref] = useState<LocalePreference>(detectInitialLocalePreference);
  const [, setSystemLangTick] = useState(0);
  const [dictTick, setDictTick] = useState(0);
  const locale: Locale = resolveLocale(localePref);
  const [authRequired, setAuthRequired] = useState(false);
  const [authDiagnostic, setAuthDiagnostic] = useState<AuthFailureDiagnostic | null>(null);
  const [unauthorizedTargets, setUnauthorizedTargets] = useState<Record<string, AuthFailureDiagnostic>>({});

  const [info, setInfo] = useState<HostInfo | null>(null);
  const [capabilities, setCapabilities] = useState<HostCapabilities | null>(null);
  const [permissions, setPermissions] = useState<PermissionsSummary>({
    screenRecording: true,
    accessibility: true,
  });
  const [displays, setDisplays] = useState<DisplayInfo[]>([]);
  const [peers, setPeers] = useState<MeshPeer[]>([]);
  const [pendingJoins, setPendingJoins] = useState<PendingJoinRequest[]>([]);
  const [settings, setSettings] = useState<HostSettings | null>(null);
  const [vaultItemCount, setVaultItemCount] = useState<number>(0);
  const [vaultRefreshSignal, setVaultRefreshSignal] = useState(0);

  const [desktopTarget, setDesktopTarget] = useState('local');
  const [desktopLabel, setDesktopLabel] = useState('Local Device');
  const [desktopTargetOs, setDesktopTargetOs] = useState<string | undefined>(undefined);
  const [terminalMounted, setTerminalMounted] = useState(() => routeFromPath(window.location.pathname) === 'terminal');
  const [terminalLaunchReq, setTerminalLaunchReq] = useState<TerminalLaunchRequest | null>(null);
  const terminalLaunchSeqRef = useRef(0);

  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const toastSeqRef = useRef(0);
  const coldStartLoggedRef = useRef(false);
  const bootstrapInFlightRef = useRef(false);
  const bootstrapQueuedRef = useRef(false);
  const bootstrapLastRunRef = useRef(0);
  const bootstrapTimerRef = useRef<number | null>(null);
  const hiddenBootstrapPendingRef = useRef(false);

  // Record cold start telemetry once on initial app mount
  useEffect(() => {
    if (coldStartLoggedRef.current) return;
    coldStartLoggedRef.current = true;
    const durMs = Math.max(0, Math.round(performance.now() - APP_BOOT_PERF_MS));
    diagLogger.log('info', 'perf', `app_cold_start (${durMs}ms)`, {
      durMs: String(durMs),
      route: routeFromPath(window.location.pathname),
    });
  }, []);

  const localeReady = hasLocaleDictionary(locale);
  const t = useCallback(
    (key: MessageKey): string => translate(locale, key),
    [locale, localeReady, dictTick]
  );

  const pushToast = useCallback(
    (title: string, body?: string, variant: 'ok' | 'error' | 'info' = 'info') => {
      const id = ++toastSeqRef.current;
      setToasts((prev) => [...prev.slice(-3), { id, title, body, variant }]);
      window.setTimeout(() => {
        setToasts((prev) => prev.filter((item) => item.id !== id));
      }, 3600);
    },
    []
  );

  const navigate = useCallback((next: NavRoute) => {
    setRoute(next);
    const targetPath = next === 'hosts' ? '/' : `/${next}`;
    if (window.location.pathname !== targetPath) {
      window.history.pushState(null, '', targetPath + window.location.search);
    }
  }, []);

  useEffect(() => {
    const onPop = () => setRoute(routeFromPath(window.location.pathname));
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  // Apply theme attribute
  useEffect(() => {
    const root = document.documentElement;
    if (theme === 'system') {
      root.removeAttribute('data-theme');
    } else {
      root.setAttribute('data-theme', theme);
    }
    try {
      localStorage.setItem('pebble.theme', theme);
    } catch {
      // ignore
    }
  }, [theme]);

  // Persist locale preference, lazy-load locale chunk, & track system language changes
  useEffect(() => {
    document.documentElement.lang = locale;
    try {
      localStorage.setItem('pebble.locale', localePref);
    } catch {
      // ignore
    }
    if (hasLocaleDictionary(locale)) return;
    let cancelled = false;
    loadLocaleDictionary(locale)
      .then(() => {
        if (!cancelled) setDictTick((n) => n + 1);
      })
      .catch(() => {
        // Fallback to English dictionary remains active
      });
    return () => {
      cancelled = true;
    };
  }, [locale, localePref]);

  useEffect(() => {
    const onLangChange = () => setSystemLangTick((n) => n + 1);
    window.addEventListener('languagechange', onLangChange);
    return () => window.removeEventListener('languagechange', onLangChange);
  }, []);

  // Register 401 handler (distinguishing control-plane 401 vs single-peer proxy 401)
  useEffect(() => {
    setUnauthorizedHandler((diag) => {
      diagLogger.setUploadEnabled(false);
      setAuthDiagnostic(diag ?? null);
      setAuthRequired(true);
    });
    setPeerUnauthorizedHandler((target, diag) => {
      const key = target.trim().toLowerCase();
      if (!key) return;
      setUnauthorizedTargets((prev) => ({
        ...prev,
        [key]: diag ?? { code: 'invalid_token', error: 'Peer authentication expired' },
      }));
    });
    return () => {
      setUnauthorizedHandler(null);
      setPeerUnauthorizedHandler(null);
    };
  }, []);

  const loadBootstrap = useCallback(async () => {
    if (bootstrapInFlightRef.current) {
      bootstrapQueuedRef.current = true;
      return;
    }
    bootstrapInFlightRef.current = true;
    try {
      do {
        bootstrapQueuedRef.current = false;
        const start = performance.now();
        try {
          const data = await apiJson<BootstrapResponse>('/api/bootstrap', { cache: 'no-store' });
          const durMs = Math.round(performance.now() - start);
          setAuthRequired(false);
          setAuthDiagnostic(null);
          diagLogger.setUploadEnabled(true);
          if (data.info) {
            setInfo(data.info);
            if (Array.isArray(data.info.displays)) {
              setDisplays(data.info.displays);
            }
            setDesktopLabel((cur) =>
              cur === 'Local Device' ? cleanPeerName(data.info.hostname, 'Local Device') : cur
            );
          }
          if (data.capabilities) setCapabilities(data.capabilities);
          if (data.permissions) setPermissions(data.permissions);
          if (Array.isArray(data.peers)) setPeers(data.peers);
          if (data.settings) setSettings(normalizeHostSettings(data.settings));
          if (typeof data.vaultStatus?.totalItems === 'number') {
            setVaultItemCount(data.vaultStatus.totalItems);
          }
          diagLogger.log(
            durMs >= 1000 ? 'warn' : 'info',
            'perf',
            `host_connect_perf bootstrap ok (${durMs}ms)`,
            {
              durMs: String(durMs),
              status: 'ok',
              peers: String(Array.isArray(data.peers) ? data.peers.length : 0),
              host: data.info?.hostname || 'local',
            }
          );
        } catch (err) {
          const durMs = Math.round(performance.now() - start);
          if (err instanceof ApiError && err.status === 401) {
            diagLogger.setUploadEnabled(false);
            setAuthRequired(true);
            bootstrapQueuedRef.current = false;
          } else {
            diagLogger.log('warn', 'perf', `host_connect_perf bootstrap failed (${durMs}ms)`, {
              durMs: String(durMs),
              status: 'error',
              err: err instanceof Error ? err.message : 'bootstrap failed',
            });
          }
        }
      } while (bootstrapQueuedRef.current);
    } finally {
      bootstrapInFlightRef.current = false;
      bootstrapLastRunRef.current = performance.now();
    }
  }, []);

  // Leading-edge 0ms dispatch with trailing-edge burst coalescing (80ms window)
  // so SSE event bursts trigger one immediate refresh and at most one trailing refresh.
  // When the tab/window is hidden, defer background refreshes until visibility returns.
  const scheduleBootstrap = useCallback(() => {
    if (typeof document !== 'undefined' && document.hidden) {
      hiddenBootstrapPendingRef.current = true;
      return;
    }
    if (bootstrapInFlightRef.current) {
      bootstrapQueuedRef.current = true;
      return;
    }
    const elapsed = performance.now() - bootstrapLastRunRef.current;
    if (elapsed >= 80 || bootstrapLastRunRef.current === 0) {
      if (bootstrapTimerRef.current !== null) {
        window.clearTimeout(bootstrapTimerRef.current);
        bootstrapTimerRef.current = null;
      }
      void loadBootstrap();
      return;
    }
    if (bootstrapTimerRef.current !== null) return;
    bootstrapTimerRef.current = window.setTimeout(() => {
      bootstrapTimerRef.current = null;
      void loadBootstrap();
    }, Math.max(0, 80 - elapsed));
  }, [loadBootstrap]);

  useEffect(() => {
    const onVisChange = () => {
      if (!document.hidden && hiddenBootstrapPendingRef.current) {
        hiddenBootstrapPendingRef.current = false;
        void loadBootstrap();
      }
    };
    document.addEventListener('visibilitychange', onVisChange);
    return () => {
      document.removeEventListener('visibilitychange', onVisChange);
      if (bootstrapTimerRef.current !== null) {
        window.clearTimeout(bootstrapTimerRef.current);
        bootstrapTimerRef.current = null;
      }
    };
  }, [loadBootstrap]);

  const loadPendingJoins = useCallback(async () => {
    try {
      const data = await apiJson<PendingJoinRequestsResponse>('/api/mesh/join-requests', {
        skipAuthTrigger: true,
      });
      if (Array.isArray(data.requests)) {
        setPendingJoins(data.requests.filter((item) => item.status === 'pending'));
      }
    } catch {
      // Non-host paired browsers receive 403 host_only; ignore silently.
    }
  }, []);

  useEffect(() => {
    loadBootstrap();
    loadPendingJoins();
  }, [loadBootstrap, loadPendingJoins]);

  // Subscribe to SSE events for live peer / vault / settings / pairing approval sync
  useEffect(() => {
    if (authRequired) return;
    let es: EventSource | null = null;
    try {
      es = new EventSource(buildEventSourceUrl());
      es.addEventListener('peers_updated', () => {
        scheduleBootstrap();
      });
      es.addEventListener('resync_required', () => {
        scheduleBootstrap();
        loadPendingJoins();
      });
      es.addEventListener('pairing_request', (ev) => {
        try {
          const incoming = JSON.parse((ev as MessageEvent).data) as PendingJoinRequest;
          if (!incoming?.requestId) return;
          setPendingJoins((prev) => {
            const filtered = prev.filter((item) => item.requestId !== incoming.requestId);
            return [...filtered, incoming];
          });
        } catch {
          loadPendingJoins();
        }
      });
      es.addEventListener('pairing_request_resolved', (ev) => {
        try {
          const resolved = JSON.parse((ev as MessageEvent).data) as {
            requestId?: string;
            status?: string;
          };
          if (resolved?.requestId) {
            setPendingJoins((prev) => prev.filter((item) => item.requestId !== resolved.requestId));
          }
          if (resolved?.status === 'approved') {
            scheduleBootstrap();
          }
        } catch {
          loadPendingJoins();
        }
      });
      es.addEventListener('mesh_left', () => {
        setSessionToken('');
        setPeers([]);
        setPendingJoins([]);
        setDesktopTarget('local');
        navigate('hosts');
        scheduleBootstrap();
      });
      es.addEventListener('vault_changed', () => {
        setVaultRefreshSignal((n) => n + 1);
        scheduleBootstrap();
      });
      es.addEventListener('settings_changed', (ev) => {
        try {
          const parsed = JSON.parse((ev as MessageEvent).data) as HostSettings;
          setSettings(normalizeHostSettings(parsed));
        } catch {
          scheduleBootstrap();
        }
      });
    } catch {
      // SSE optional
    }
    return () => {
      es?.close();
    };
  }, [authRequired, loadPendingJoins, navigate, scheduleBootstrap]);

  const handleRequestPermissions = useCallback(async () => {
    if (!shouldShowMacOSPermissions(info?.os, permissions)) {
      await loadBootstrap();
      return;
    }
    const missing: string[] = [];
    if (!permissions.screenRecording) missing.push('screen_recording');
    if (!permissions.accessibility) missing.push('accessibility');
    if (missing.length === 0) {
      await loadBootstrap();
      return;
    }
    try {
      await Promise.all(
        missing.map((permId) =>
          apiJson('/api/desktop/permissions/request', {
            method: 'POST',
            body: JSON.stringify({ id: permId, permission: permId, openSettings: true }),
          })
        )
      );
      pushToast(t('permBannerTitle'), t('permRequestedToast'), 'info');
      window.setTimeout(() => loadBootstrap(), 1500);
    } catch (err) {
      pushToast(t('permBannerTitle'), err instanceof Error ? err.message : 'Failed', 'error');
    }
  }, [info?.os, loadBootstrap, permissions, pushToast, t]);

  const handleConnectPeer = useCallback(
    (target: string, label: string, os?: string) => {
      setDesktopTarget(target);
      setDesktopLabel(label);
      setDesktopTargetOs(os);
      navigate('desktop');
    },
    [navigate]
  );

  const handleDisconnectDesktop = useCallback(() => {
    navigate('hosts');
  }, [navigate]);

  const handleLeaveNetwork = useCallback(async () => {
    await apiJson<MeshLeaveResponse>('/api/mesh/leave', {
      method: 'POST',
      body: JSON.stringify({}),
    });
    setSessionToken('');
    setPeers([]);
    setDesktopTarget('local');
    setDesktopLabel('Local Device');
    setDesktopTargetOs(undefined);
    navigate('hosts');
    await loadBootstrap();
  }, [loadBootstrap, navigate]);

  if (authRequired) {
    return (
      <>
        <WinWindowControls />
        <AuthGate
          t={t}
          diagnostic={authDiagnostic}
          onUnlocked={() => {
            setAuthRequired(false);
            setAuthDiagnostic(null);
            loadBootstrap();
          }}
        />
      </>
    );
  }

  const handleOpenTerminal = (target: string, label: string) => {
    terminalLaunchSeqRef.current += 1;
    setTerminalMounted(true);
    setTerminalLaunchReq({ seq: terminalLaunchSeqRef.current, target, label });
    navigate('terminal');
  };

  const visibleHostCount = buildVisibleHostPeers(peers, info, t('currentDevice')).length;
  const navItems: { id: NavRoute; label: string; icon: React.ReactNode; badge?: number }[] = [
    { id: 'hosts', label: t('navHosts'), icon: <IconDevices size={17} />, badge: visibleHostCount || undefined },
    { id: 'desktop', label: t('navDesktop'), icon: <IconMonitor size={17} /> },
    { id: 'terminal', label: t('navTerminal'), icon: <IconTerminal size={17} /> },
    { id: 'vault', label: t('navVault'), icon: <IconVault size={17} />, badge: vaultItemCount || undefined },
    { id: 'settings', label: t('navSettings'), icon: <IconSettings size={17} /> },
  ];

  const hostDisplayName = cleanPeerName(info?.hostname, t('currentDevice'));

  return (
    <div className="app-shell">
      <WinWindowControls onDarkStage={route === 'desktop'} />
      {/* Wide-screen left sidebar */}
      <aside className="sidebar" aria-label="Primary navigation">
        <div className="sidebar-brand">
          <div className="sidebar-brand-mark">
            <IconPebbleMark size={28} />
          </div>
          <div className="sidebar-brand-text">
            <span className="sidebar-brand-title">{t('appTitle')}</span>
            <span className="sidebar-brand-sub">{t('appSubtitle')}</span>
          </div>
        </div>

        <nav className="sidebar-nav">
          {navItems.map((item) => (
            <button
              key={item.id}
              type="button"
              className="nav-item"
              aria-current={route === item.id ? 'page' : undefined}
              onClick={() => navigate(item.id)}
            >
              {item.icon}
              <span>{item.label}</span>
              {item.badge !== undefined && <span className="nav-item-badge">{item.badge}</span>}
            </button>
          ))}
        </nav>

        <div className="sidebar-footer">
          <div className="sidebar-host-status">
            <span className="sidebar-host-name" title={hostDisplayName}>
              {hostDisplayName}
            </span>
            <span className="status-dot ok" title={t('online')} />
          </div>
        </div>
      </aside>

      {/* Main workspace */}
      <main className="workspace">
        {/* Narrow-screen top bar */}
        <header className="mobile-header">
          <div className="mobile-header-title">
            <div className="sidebar-brand-mark" style={{ width: 24, height: 24 }}>
              <IconPebbleMark size={24} />
            </div>
            <span>{t('appTitle')}</span>
          </div>
          <span className="badge badge-ok">
            <span className="status-dot ok" />
            <span>{hostDisplayName}</span>
          </span>
        </header>

        {info && (!info.protocolVersion || info.protocolVersion < 2) && (
          <div
            className="card"
            role="status"
            style={{
              margin: '12px 16px 0',
              padding: '10px 14px',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: '12px',
              borderLeft: '3px solid var(--busy)',
            }}
          >
            <div style={{ fontSize: 13 }}>
              <strong>{t('compatBannerTitle')}</strong>
              {info.version ? ` (v${info.version} · proto ${info.protocolVersion || 1})` : ''}
              {' — '}
              {info.protocolVersion ? t('compatBannerVersionDiff') : t('compatBannerLegacyHost')}
              {capabilities && (() => {
                const missing: string[] = [];
                if (!capabilities.audio) missing.push('Audio');
                if (!capabilities.files) missing.push('Files');
                if (!capabilities.curtain) missing.push('Curtain');
                if (!capabilities.autofill) missing.push('Autofill');
                return missing.length > 0 ? ` (${t('compatBannerMissingFeatures')}: ${missing.join(', ')})` : '';
              })()}
            </div>
          </div>
        )}

        {route === 'hosts' && (
          <HostsView
            t={t}
            info={info}
            permissions={permissions}
            peers={peers}
            unauthorizedTargets={unauthorizedTargets}
            onRefresh={loadBootstrap}
            onConnectPeer={handleConnectPeer}
            onOpenTerminal={handleOpenTerminal}
            onRequestPermissions={handleRequestPermissions}
            onToast={pushToast}
          />
        )}

        <Suspense fallback={null}>
          {route === 'desktop' && (
            <DesktopView
              t={t}
              target={desktopTarget}
              targetLabel={desktopLabel}
              targetOs={desktopTarget === 'local' ? info?.os : desktopTargetOs}
              displays={displays}
              capabilities={capabilities}
              settings={settings}
              onDisconnect={handleDisconnectDesktop}
              onToast={pushToast}
            />
          )}

          {(terminalMounted || route === 'terminal') && (
            <TerminalView
              t={t}
              active={route === 'terminal'}
              launchRequest={terminalLaunchReq}
              onToast={pushToast}
            />
          )}

          {route === 'vault' && (
            <VaultView
              t={t}
              refreshSignal={vaultRefreshSignal}
              onToast={pushToast}
            />
          )}

          {route === 'settings' && (
            <SettingsView
              t={t}
              theme={theme}
              locale={localePref}
              hostOS={info?.os}
              capabilities={capabilities}
              settings={settings}
              permissions={permissions}
              onChangeTheme={setTheme}
              onChangeLocale={setLocalePref}
              onSettingsUpdated={(next) => setSettings(normalizeHostSettings(next))}
              onRequestPermissions={handleRequestPermissions}
              onLeaveNetwork={handleLeaveNetwork}
              onRefreshAll={loadBootstrap}
              onToast={pushToast}
            />
          )}
        </Suspense>
      </main>

      {/* Narrow-screen bottom navigation */}
      <nav className="mobile-nav" aria-label="Mobile navigation">
        {navItems.map((item) => (
          <button
            key={item.id}
            type="button"
            className="mobile-nav-btn"
            aria-current={route === item.id ? 'page' : undefined}
            onClick={() => navigate(item.id)}
          >
            {item.icon}
            <span>{item.label}</span>
          </button>
        ))}
      </nav>

      {/* Host Pairing Approval Modal */}
      {pendingJoins.length > 0 && (
        <Suspense fallback={null}>
          <PairingApprovalModal
            requests={pendingJoins}
            t={t}
            onResolved={(requestId, outcome) => {
              setPendingJoins((prev) => prev.filter((item) => item.requestId !== requestId));
              if (outcome === 'approved') {
                loadBootstrap();
              }
            }}
            onToast={pushToast}
          />
        </Suspense>
      )}

      {/* Toasts */}
      {toasts.length > 0 && (
        <div className="toast-stack" role="status" aria-live="polite">
          {toasts.map((item) => (
            <div key={item.id} className={`toast toast-${item.variant}`}>
              <div className="toast-title">{item.title}</div>
              {item.body && <div className="toast-body">{item.body}</div>}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
