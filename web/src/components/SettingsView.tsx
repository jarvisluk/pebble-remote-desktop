import { useCallback, useEffect, useState } from 'react';
import type { MessageKey } from '../i18n/messages';
import {
  apiJson,
  formatOSLabel,
  getSessionToken,
  setSessionToken,
  shouldShowMacOSPermissions,
} from '../lib/api';
import type {
  DiagnosticsResponse,
  HostCapabilities,
  HostSettings,
  Locale,
  PermissionsSummary,
  ThemeMode,
} from '../types/api';
import { IconRefresh } from './Icons';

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

  const loadDiagnostics = useCallback(async () => {
    try {
      const res = await apiJson<DiagnosticsResponse>('/api/diagnostics');
      setDiag(res);
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    loadDiagnostics();
  }, [loadDiagnostics]);

  const patchSetting = async (patch: Partial<HostSettings>) => {
    setPatching(true);
    try {
      const updated = await apiJson<HostSettings>('/api/settings', {
        method: 'PATCH',
        body: JSON.stringify(patch),
      });
      onSettingsUpdated(updated);
    } catch (err) {
      onToast(t('settingsHostPrefs'), err instanceof Error ? err.message : 'Update failed', 'error');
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

          {/* System Permissions (macOS TCC only) */}
          {showPermissionsCard && (
            <section className="card">
              <div className="section-header">
                <h2 className="section-title">{t('settingsPermissions')}</h2>
                <button type="button" className="btn btn-sm" onClick={onRequestPermissions}>
                  {t('permRequest')}
                </button>
              </div>

              <div className="setting-row">
                <div className="setting-info">
                  <span className="setting-label">{t('permScreenLabel')}</span>
                </div>
                <span className={`badge ${permissions.screenRecording ? 'badge-ok' : 'badge-danger'}`}>
                  <span className={`status-dot ${permissions.screenRecording ? 'ok' : 'danger'}`} />
                  <span>{permissions.screenRecording ? t('permGranted') : t('permDenied')}</span>
                </span>
              </div>

              <div className="setting-row">
                <div className="setting-info">
                  <span className="setting-label">{t('permAxLabel')}</span>
                </div>
                <span className={`badge ${permissions.accessibility ? 'badge-ok' : 'badge-warn'}`}>
                  <span className={`status-dot ${permissions.accessibility ? 'ok' : 'warn'}`} />
                  <span>{permissions.accessibility ? t('permGranted') : t('permDenied')}</span>
                </span>
              </div>
            </section>
          )}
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
