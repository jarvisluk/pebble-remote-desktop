import { useCallback, useEffect, useState } from 'react';
import type { MessageKey } from '../i18n/messages';
import {
  ApiError,
  apiJson,
  formatOSLabel,
  getSessionToken,
  setSessionToken,
  shouldShowMacOSPermissions,
} from '../lib/api';
import {
  clearDebugLogs,
  diagLogger,
  fetchDebugLogs,
  type DiagLogEntry,
} from '../lib/diagnosticsLogger';
import {
  runSpeedtestProbe,
  type SpeedtestResult,
} from '../lib/speedtest';
import { formatLogTime } from '../lib/timeFormat';
import type {
  DiagnosticsResponse,
  HostCapabilities,
  HostSettings,
  Locale,
  PermissionsSummary,
  ThemeMode,
} from '../types/api';
import { IconRefresh } from './Icons';
import { UpdateSection } from './UpdateSection';

interface SettingsViewProps {
  t: (k: MessageKey) => string;
  theme: ThemeMode;
  locale: Locale;
  hostOS?: string;
  capabilities: HostCapabilities | null;
  settings: HostSettings | null;
  permissions: PermissionsSummary;
  onChangeTheme: (next: ThemeMode) => void;
  onChangeLocale: (next: Locale) => void;
  onSettingsUpdated: (next: HostSettings) => void;
  onRequestPermissions: () => void;
  onLeaveNetwork: () => Promise<void>;
  onRefreshAll: () => void;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
}

function formatUptime(sec: number): string {
  if (sec < 60) return `${sec}s`;
  const mins = Math.floor(sec / 60);
  if (mins < 60) return `${mins}m`;
  const hrs = Math.floor(mins / 60);
  const remM = mins % 60;
  return `${hrs}h ${remM}m`;
}

export function SettingsView({
  t,
  theme,
  locale,
  hostOS,
  capabilities,
  settings,
  permissions,
  onChangeTheme,
  onChangeLocale,
  onSettingsUpdated,
  onRequestPermissions,
  onLeaveNetwork,
  onRefreshAll,
  onToast,
}: SettingsViewProps) {
  const [diag, setDiag] = useState<DiagnosticsResponse | null>(null);
  const [patching, setPatching] = useState(false);
  const [showLeaveConfirm, setShowLeaveConfirm] = useState(false);
  const [leaving, setLeaving] = useState(false);
  const [speedtestResult, setSpeedtestResult] = useState<SpeedtestResult | null>(null);
  const [runningSpeedtest, setRunningSpeedtest] = useState(false);
  const [logFilter, setLogFilter] = useState<'all' | 'perf' | 'desktop'>('all');
  const [debugLogs, setDebugLogs] = useState<DiagLogEntry[]>([]);
  const [loadingLogs, setLoadingLogs] = useState(false);

  const loadDiagnostics = useCallback(async () => {
    try {
      const res = await apiJson<DiagnosticsResponse>('/api/diagnostics');
      setDiag(res);
    } catch {
      // ignore
    }
  }, []);

  const loadDebugLogs = useCallback(async (category: 'all' | 'perf' | 'desktop' = logFilter) => {
    setLoadingLogs(true);
    try {
      await diagLogger.flushNow(false);
      const res = await fetchDebugLogs({ category, limit: 120 });
      setDebugLogs(Array.isArray(res.entries) ? [...res.entries].reverse() : []);
    } catch {
      // ignore
    } finally {
      setLoadingLogs(false);
    }
  }, [logFilter]);

  useEffect(() => {
    loadDiagnostics();
  }, [loadDiagnostics]);

  useEffect(() => {
    loadDebugLogs(logFilter);
  }, [loadDebugLogs, logFilter]);

  const handleRunSpeedtest = async () => {
    if (runningSpeedtest) return;
    setRunningSpeedtest(true);
    try {
      const res = await runSpeedtestProbe('local');
      setSpeedtestResult(res);
      if (res.status === 'error') {
        onToast(t('diagSpeedtestTitle'), res.err || 'Speedtest failed', 'error');
      }
      await loadDebugLogs(logFilter);
    } finally {
      setRunningSpeedtest(false);
    }
  };

  const handleClearLogs = async () => {
    try {
      await clearDebugLogs();
      setDebugLogs([]);
    } catch (err) {
      onToast(t('diagLogsTitle'), err instanceof Error ? err.message : 'Clear failed', 'error');
    }
  };

  const handleCopyLogs = async () => {
    if (debugLogs.length === 0) return;
    const text = debugLogs
      .map((entry) => {
        const ts = new Date(entry.ts).toISOString();
        const fields = entry.fields
          ? ' ' + Object.entries(entry.fields).map(([k, v]) => `${k}=${v}`).join(' ')
          : '';
        return `[${ts}] [${entry.level}] [${entry.source}/${entry.category}] ${entry.message}${fields}`;
      })
      .join('\n');
    try {
      await navigator.clipboard.writeText(text);
      onToast(t('diagLogsTitle'), t('copied'), 'ok');
    } catch {
      onToast(t('diagLogsTitle'), 'Copy failed', 'error');
    }
  };

  const patchSetting = async (patch: Partial<HostSettings>) => {
    setPatching(true);
    try {
      const updated = await apiJson<HostSettings>('/api/settings', {
        method: 'PATCH',
        body: JSON.stringify(patch),
      });
      onSettingsUpdated(updated);
    } catch (err) {
      let msg = err instanceof Error ? err.message : 'Update failed';
      if (err instanceof ApiError) {
        switch (err.code) {
          case 'owner_auth_cancelled':
            msg = t('pairErrOwnerAuthCancelled');
            break;
          case 'owner_auth_failed':
          case 'owner_auth_locked':
            msg = t('pairErrOwnerAuthFailed');
            break;
          case 'owner_auth_unavailable':
            msg = t('pairErrOwnerAuthUnavailable');
            break;
        }
      }
      onToast(t('settingsHostPrefs'), msg, 'error');
    } finally {
      setPatching(false);
    }
  };

  const handleConfirmLeave = async () => {
    setLeaving(true);
    try {
      await onLeaveNetwork();
      setShowLeaveConfirm(false);
      onToast(t('meshLeaveSuccess'), undefined, 'info');
      loadDiagnostics();
    } catch (err) {
      onToast(
        t('meshLeaveFailed'),
        err instanceof Error ? err.message : t('meshLeaveFailed'),
        'error'
      );
    } finally {
      setLeaving(false);
    }
  };

  const hasSavedToken = Boolean(getSessionToken());
  const effectiveOS = hostOS || diag?.os;
  const showPermissionsCard = shouldShowMacOSPermissions(effectiveOS, permissions);
  const showCurtainSetting = capabilities ? capabilities.curtain : true;

  return (
    <div className="workspace-scroll">
      <div className="workspace-container">
        <div className="page-header">
          <div className="page-title-group">
            <h1 className="page-title">{t('settingsTitle')}</h1>
            <p className="page-subtitle">{t('settingsSubtitle')}</p>
          </div>
          <div className="page-actions">
            <button
              type="button"
              className="btn"
              onClick={() => {
                onRefreshAll();
                loadDiagnostics();
              }}
            >
              <IconRefresh size={15} />
              <span>{t('refresh')}</span>
            </button>
          </div>
        </div>

        <div className="settings-grid">
          {/* Appearance & Language */}
          <section className="card">
            <div className="section-header">
              <h2 className="section-title">{t('settingsAppearance')}</h2>
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('settingsTheme')}</span>
                <span className="setting-desc">{t('settingsThemeDesc')}</span>
              </div>
              <div className="segmented" role="group" aria-label={t('settingsTheme')}>
                {(['system', 'light', 'dark'] as ThemeMode[]).map((mode) => (
                  <button
                    key={mode}
                    type="button"
                    className="segmented-btn"
                    aria-pressed={theme === mode}
                    onClick={() => onChangeTheme(mode)}
                  >
                    {mode === 'system'
                      ? t('settingsThemeSystem')
                      : mode === 'light'
                      ? t('settingsThemeLight')
                      : t('settingsThemeDark')}
                  </button>
                ))}
              </div>
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('settingsLanguage')}</span>
                <span className="setting-desc">{t('settingsLanguageDesc')}</span>
              </div>
              <div className="segmented" role="group" aria-label={t('settingsLanguage')}>
                <button
                  type="button"
                  className="segmented-btn"
                  aria-pressed={locale === 'en'}
                  onClick={() => onChangeLocale('en')}
                >
                  English
                </button>
                <button
                  type="button"
                  className="segmented-btn"
                  aria-pressed={locale === 'zh-CN'}
                  onClick={() => onChangeLocale('zh-CN')}
                >
                  简体中文
                </button>
              </div>
            </div>

            {hasSavedToken && (
              <div className="setting-row">
                <div className="setting-info">
                  <span className="setting-label">{t('authSignOut')}</span>
                  <span className="setting-desc">{t('authSignOutDesc')}</span>
                </div>
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => {
                    setSessionToken('');
                    onToast(t('authSignOut'), undefined, 'info');
                    onRefreshAll();
                  }}
                >
                  {t('authSignOut')}
                </button>
              </div>
            )}
          </section>

          {/* System Permissions */}
          <section className="card">
            <div className="section-header">
              <h2 className="section-title">{t('settingsPermissions')}</h2>
              {showPermissionsCard && (
                <button type="button" className="btn btn-sm" onClick={onRequestPermissions}>
                  {t('permRequest')}
                </button>
              )}
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('permScreenLabel')}</span>
              </div>
              {showPermissionsCard ? (
                <span className={`badge ${permissions.screenRecording ? 'badge-ok' : 'badge-danger'}`}>
                  <span className={`status-dot ${permissions.screenRecording ? 'ok' : 'danger'}`} />
                  <span>{permissions.screenRecording ? t('permGranted') : t('permDenied')}</span>
                </span>
              ) : (
                <span className="badge">
                  <span className="status-dot" />
                  <span>{t('permNotRequired')}</span>
                </span>
              )}
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('permAxLabel')}</span>
              </div>
              {showPermissionsCard ? (
                <span className={`badge ${permissions.accessibility ? 'badge-ok' : 'badge-warn'}`}>
                  <span className={`status-dot ${permissions.accessibility ? 'ok' : 'warn'}`} />
                  <span>{permissions.accessibility ? t('permGranted') : t('permDenied')}</span>
                </span>
              ) : (
                <span className="badge">
                  <span className="status-dot" />
                  <span>{t('permNotRequired')}</span>
                </span>
              )}
            </div>
          </section>
        </div>

        {/* Host Stream & Security Preferences */}
        {settings && (
          <section className="card">
            <div className="section-header">
              <h2 className="section-title">{t('settingsHostPrefs')}</h2>
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('settingsDefaultPreset')}</span>
              </div>
              <select
                className="select select-sm"
                style={{ width: 140 }}
                disabled={patching}
                value={settings.defaultPreset}
                onChange={(e) =>
                  patchSetting({ defaultPreset: e.target.value as HostSettings['defaultPreset'] })
                }
              >
                <option value="auto">Auto</option>
                <option value="low">Low</option>
                <option value="medium">Medium</option>
                <option value="high">High</option>
                <option value="ultra">Ultra</option>
              </select>
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('settingsDefaultFps')}</span>
              </div>
              <select
                className="select select-sm"
                style={{ width: 140 }}
                disabled={patching}
                value={settings.defaultFps || 60}
                onChange={(e) =>
                  patchSetting({ defaultFps: Number(e.target.value) as HostSettings['defaultFps'] })
                }
              >
                <option value={15}>15 fps</option>
                <option value={30}>30 fps</option>
                <option value={60}>60 fps</option>
                <option value={120}>120 fps</option>
              </select>
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('settingsAllowView')}</span>
                <span className="setting-desc">{t('settingsAllowViewDesc')}</span>
              </div>
              <button
                type="button"
                role="switch"
                className="switch"
                disabled={patching}
                aria-checked={settings.allowPeerView}
                onClick={() => patchSetting({ allowPeerView: !settings.allowPeerView })}
              >
                <span className="switch-thumb" />
              </button>
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('settingsAllowControl')}</span>
                <span className="setting-desc">{t('settingsAllowControlDesc')}</span>
              </div>
              <button
                type="button"
                role="switch"
                className="switch"
                disabled={patching}
                aria-checked={settings.allowPeerControl}
                onClick={() => patchSetting({ allowPeerControl: !settings.allowPeerControl })}
              >
                <span className="switch-thumb" />
              </button>
            </div>

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('settingsAudio')}</span>
                <span className="setting-desc">{t('settingsAudioDesc')}</span>
              </div>
              <button
                type="button"
                role="switch"
                className="switch"
                disabled={patching}
                aria-checked={settings.audioEnabled ?? true}
                onClick={() => patchSetting({ audioEnabled: !(settings.audioEnabled ?? true) })}
              >
                <span className="switch-thumb" />
              </button>
            </div>

            {showCurtainSetting && (
              <div className="setting-row">
                <div className="setting-info">
                  <span className="setting-label">{t('settingsCurtain')}</span>
                  <span className="setting-desc">{t('settingsCurtainDesc')}</span>
                </div>
                <button
                  type="button"
                  role="switch"
                  className="switch"
                  disabled={patching}
                  aria-checked={settings.curtainEnabled}
                  onClick={() => patchSetting({ curtainEnabled: !settings.curtainEnabled })}
                >
                  <span className="switch-thumb" />
                </button>
              </div>
            )}

            <div className="setting-row">
              <div className="setting-info">
                <span className="setting-label">{t('settingsBiometricAutofill')}</span>
                <span className="setting-desc">{t('settingsBiometricAutofillDesc')}</span>
              </div>
              <button
                type="button"
                role="switch"
                className="switch"
                disabled={patching}
                aria-checked={settings.requireBiometricAutofill}
                onClick={() =>
                  patchSetting({ requireBiometricAutofill: !settings.requireBiometricAutofill })
                }
              >
                <span className="switch-thumb" />
              </button>
            </div>
          </section>
        )}

        {/* Diagnostics */}
        {diag && (
          <section className="card">
            <div className="section-header">
              <h2 className="section-title">{t('settingsDiagnostics')}</h2>
            </div>

            <div className="diag-metrics">
              <div className="diag-tile">
                <span className="diag-tile-label">{t('diagVersion')}</span>
                <span className="diag-tile-value mono">v{diag.version}</span>
              </div>
              <div className="diag-tile">
                <span className="diag-tile-label">{t('diagPlatform')}</span>
                <span className="diag-tile-value">
                  {formatOSLabel(diag.os)} · {diag.arch}
                </span>
              </div>
              <div className="diag-tile">
                <span className="diag-tile-label">{t('diagUptime')}</span>
                <span className="diag-tile-value mono">{formatUptime(diag.uptimeSeconds)}</span>
              </div>
              <div className="diag-tile">
                <span className="diag-tile-label">{t('diagPebbleLink')}</span>
                <span className="diag-tile-value">
                  {diag.pebbleLinked && diag.pebbleDaemonReachable
                    ? t('diagLinked')
                    : t('diagStandalone')}
                </span>
              </div>
              <div className="diag-tile">
                <span className="diag-tile-label">{t('diagPeers')}</span>
                <span className="diag-tile-value mono">{diag.pairedPeerCount}</span>
              </div>
              <div className="diag-tile">
                <span className="diag-tile-label">{t('diagInvites')}</span>
                <span className="diag-tile-value mono">{diag.activeInviteCount}</span>
              </div>
              <div className="diag-tile">
                <span className="diag-tile-label">{t('diagVaultItems')}</span>
                <span className="diag-tile-value mono">{diag.vaultItemCount}</span>
              </div>
              <div className="diag-tile">
                <span className="diag-tile-label">{t('diagAuditEvents')}</span>
                <span className="diag-tile-value mono">{diag.auditEventCount}</span>
              </div>
            </div>
          </section>
        )}

        {/* Speedtest & Debug Telemetry */}
        <section className="card">
          <div className="section-header">
            <h2 className="section-title">{t('diagSpeedtestTitle')}</h2>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={runningSpeedtest}
              onClick={handleRunSpeedtest}
            >
              {runningSpeedtest ? t('diagSpeedtestRunning') : t('diagSpeedtestRun')}
            </button>
          </div>

          <div className="diag-metrics">
            <div className="diag-tile">
              <span className="diag-tile-label">{t('diagSpeedtestRtt')}</span>
              <span className="diag-tile-value mono">
                {speedtestResult && speedtestResult.status === 'ok'
                  ? `${speedtestResult.rttAvgMs.toFixed(1)} ms`
                  : '—'}
              </span>
              {speedtestResult && speedtestResult.status === 'ok' && (
                <span className="diag-tile-sub mono">
                  min {speedtestResult.rttMinMs.toFixed(1)} · p95 {speedtestResult.rttP95Ms.toFixed(1)}
                </span>
              )}
            </div>
            <div className="diag-tile">
              <span className="diag-tile-label">{t('diagSpeedtestJitter')}</span>
              <span className="diag-tile-value mono">
                {speedtestResult && speedtestResult.status === 'ok'
                  ? `${speedtestResult.jitterMs.toFixed(1)} ms`
                  : '—'}
              </span>
            </div>
            <div className="diag-tile">
              <span className="diag-tile-label">{t('diagSpeedtestDownlink')}</span>
              <span className="diag-tile-value mono">
                {speedtestResult && speedtestResult.status === 'ok'
                  ? `${speedtestResult.downlinkMbps.toFixed(1)} Mbps`
                  : '—'}
              </span>
            </div>
            <div className="diag-tile">
              <span className="diag-tile-label">{t('diagSpeedtestUplink')}</span>
              <span className="diag-tile-value mono">
                {speedtestResult && speedtestResult.status === 'ok'
                  ? `${speedtestResult.uplinkMbps.toFixed(1)} Mbps`
                  : '—'}
              </span>
            </div>
          </div>
        </section>

        <section className="card">
          <div className="section-header diag-logs-header">
            <h2 className="section-title">{t('diagLogsTitle')}</h2>
            <div className="diag-logs-toolbar">
              <div className="segmented" role="group" aria-label={t('diagLogsTitle')}>
                {(['all', 'perf', 'desktop'] as const).map((cat) => (
                  <button
                    key={cat}
                    type="button"
                    className="segmented-btn"
                    aria-pressed={logFilter === cat}
                    onClick={() => setLogFilter(cat)}
                  >
                    {cat === 'all'
                      ? t('diagLogsFilterAll')
                      : cat === 'perf'
                      ? t('diagLogsFilterPerf')
                      : t('diagLogsFilterDesktop')}
                  </button>
                ))}
              </div>
              <button
                type="button"
                className="btn btn-sm"
                disabled={loadingLogs}
                onClick={() => loadDebugLogs(logFilter)}
              >
                {t('diagLogsRefresh')}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={debugLogs.length === 0}
                onClick={handleCopyLogs}
              >
                {t('copy')}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={debugLogs.length === 0}
                onClick={handleClearLogs}
              >
                {t('diagLogsClear')}
              </button>
            </div>
          </div>

          {debugLogs.length === 0 ? (
            <div className="diag-logs-empty">{t('diagLogsEmpty')}</div>
          ) : (
            <div className="diag-logs-list mono">
              {debugLogs.map((entry) => {
                const timeStr = formatLogTime(entry.ts);
                const fieldEntries = entry.fields ? Object.entries(entry.fields) : [];
                return (
                  <div key={`${entry.seq}-${entry.ts}`} className={`diag-log-row diag-log-${entry.level}`}>
                    <span className="diag-log-ts">{timeStr}</span>
                    <span className="diag-log-tag">{entry.level}</span>
                    <span className="diag-log-cat">
                      {entry.source}/{entry.category}
                    </span>
                    <span className="diag-log-msg">
                      {entry.message}
                      {fieldEntries.length > 0 && (
                        <span className="diag-log-fields">
                          {' '}
                          {fieldEntries.map(([k, v]) => `${k}=${v}`).join(' ')}
                        </span>
                      )}
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        {/* Software Updates */}
        <UpdateSection t={t} onToast={onToast} />

        {/* Network & Membership */}
        <section className="card">
          <div className="section-header">
            <h2 className="section-title">{t('settingsNetwork')}</h2>
          </div>

          <div className="setting-row">
            <div className="setting-info">
              <span className="setting-label">{t('meshLeaveTitle')}</span>
              <span className="setting-desc">{t('meshLeaveDesc')}</span>
            </div>
            <button
              type="button"
              className="btn btn-sm btn-danger"
              disabled={leaving}
              onClick={() => setShowLeaveConfirm(true)}
            >
              {leaving ? t('meshLeaveLeaving') : t('meshLeaveAction')}
            </button>
          </div>
        </section>

        {showLeaveConfirm && (
          <div
            className="modal-backdrop"
            onClick={() => {
              if (!leaving) setShowLeaveConfirm(false);
            }}
          >
            <div
              className="modal-panel"
              role="dialog"
              aria-modal="true"
              aria-labelledby="leave-network-modal-title"
              onClick={(e) => e.stopPropagation()}
            >
              <div className="modal-header">
                <h2 id="leave-network-modal-title" className="modal-title">
                  {t('meshLeaveConfirmTitle')}
                </h2>
              </div>
              <p className="setting-desc">{t('meshLeaveConfirmDesc')}</p>
              <div className="modal-footer">
                <button
                  type="button"
                  className="btn"
                  disabled={leaving}
                  onClick={() => setShowLeaveConfirm(false)}
                >
                  {t('cancel')}
                </button>
                <button
                  type="button"
                  className="btn btn-danger"
                  disabled={leaving}
                  onClick={handleConfirmLeave}
                >
                  {leaving ? t('meshLeaveLeaving') : t('meshLeaveConfirmAction')}
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
