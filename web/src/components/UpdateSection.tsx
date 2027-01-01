import { useCallback, useEffect, useState } from 'react';
import type { MessageKey } from '../i18n/messages';
import { apiJson } from '../lib/api';
import {
  UPDATE_POLL_INTERVAL_MS,
  isApplyingUpdateState,
  shouldPollUpdateStatus,
} from '../lib/updatePolling';
import type { UpdateConfig, UpdateStatus } from '../types/api';

interface UpdateSectionProps {
  t: (k: MessageKey) => string;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
}

export function UpdateSection({ t, onToast }: UpdateSectionProps) {
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const [busy, setBusy] = useState(false);

  const loadStatus = useCallback(async () => {
    try {
      const res = await apiJson<UpdateStatus>('/api/update/status');
      setStatus(res);
    } catch {
      // ignore if host does not support update endpoints
    }
  }, []);

  useEffect(() => {
    loadStatus();
  }, [loadStatus]);

  const shouldPoll = shouldPollUpdateStatus(status);

  useEffect(() => {
    if (!shouldPoll) return;
    let cancelled = false;
    let inFlight = false;
    const poll = async () => {
      if (cancelled || inFlight) return;
      if (typeof document !== 'undefined' && document.hidden) return;
      inFlight = true;
      try {
        await loadStatus();
      } finally {
        inFlight = false;
      }
    };
    const onVisChange = () => {
      if (!document.hidden) {
        void poll();
      }
    };
    const id = window.setInterval(() => {
      void poll();
    }, UPDATE_POLL_INTERVAL_MS);
    document.addEventListener('visibilitychange', onVisChange);
    return () => {
      cancelled = true;
      window.clearInterval(id);
      document.removeEventListener('visibilitychange', onVisChange);
    };
  }, [shouldPoll, loadStatus]);

  const handleCheck = async () => {
    setBusy(true);
    try {
      const res = await apiJson<UpdateStatus>('/api/update/check', {
        method: 'POST',
        body: JSON.stringify({}),
      });
      setStatus(res);
    } catch (err) {
      onToast(t('updateTitle'), err instanceof Error ? err.message : 'Check failed', 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleApply = async () => {
    setBusy(true);
    try {
      const res = await apiJson<UpdateStatus>('/api/update/apply', {
        method: 'POST',
        body: JSON.stringify({}),
      });
      setStatus(res);
    } catch (err) {
      onToast(t('updateTitle'), err instanceof Error ? err.message : 'Apply failed', 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleCancel = async () => {
    setBusy(true);
    try {
      const res = await apiJson<UpdateStatus>('/api/update/cancel', {
        method: 'POST',
        body: JSON.stringify({}),
      });
      setStatus(res);
    } catch (err) {
      onToast(t('updateTitle'), err instanceof Error ? err.message : 'Cancel failed', 'error');
    } finally {
      setBusy(false);
    }
  };

  const patchConfig = async (patch: Partial<UpdateConfig>) => {
    setBusy(true);
    try {
      const res = await apiJson<UpdateStatus>('/api/update/config', {
        method: 'PATCH',
        body: JSON.stringify(patch),
      });
      setStatus(res);
    } catch (err) {
      onToast(t('updateTitle'), err instanceof Error ? err.message : 'Update failed', 'error');
    } finally {
      setBusy(false);
    }
  };

  if (!status) return null;

  const isApplying = isApplyingUpdateState(status.state);
  const progress = Math.max(0, Math.min(100, status.progress ?? 0));

  let stateLabel = t('updateUpToDate');
  if (status.state === 'checking') stateLabel = t('updateChecking');
  else if (status.state === 'available') stateLabel = `${t('updateAvailable')}: v${status.latest?.version ?? ''}`;
  else if (status.state === 'downloading') stateLabel = `${t('updateDownloading')} ${progress}%`;
  else if (status.state === 'staging') stateLabel = t('updateStaging');
  else if (status.state === 'ready_to_install') {
    stateLabel = status.drain?.deferred ? t('updateDeferred') : t('updateReady');
  } else if (status.state === 'error' && status.error) {
    stateLabel = status.error;
  }

  return (
    <section className="card">
      <div className="section-header">
        <h2 className="section-title">{t('updateTitle')}</h2>
        <div className="row-actions">
          {isApplying ? (
            <button type="button" className="btn btn-sm" disabled={busy} onClick={handleCancel}>
              {t('updateCancel')}
            </button>
          ) : (
            <>
              <button
                type="button"
                className="btn btn-sm"
                disabled={busy || status.state === 'checking'}
                onClick={handleCheck}
              >
                {status.state === 'checking' ? t('updateChecking') : t('updateCheckNow')}
              </button>
              {status.hasUpdate && status.selfUpdateSupported && (
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  disabled={busy}
                  onClick={handleApply}
                >
                  {t('updateDownloadRestart')}
                </button>
              )}
            </>
          )}
        </div>
      </div>

      <div className="setting-row">
        <div className="setting-info">
          <span className="setting-label">{t('updateCurrentVersion')}</span>
          <span className="setting-desc mono">
            v{status.currentVersion}
            {status.currentBuild ? ` (${status.currentBuild})` : ''} — {stateLabel}
          </span>
        </div>
      </div>

      {isApplying && (
        <div className="setting-row" aria-live="polite">
          <div style={{ width: '100%', height: 6, borderRadius: 3, background: 'rgba(128, 128, 128, 0.22)', overflow: 'hidden' }}>
            <div style={{ width: `${progress}%`, height: '100%', background: 'var(--accent)', transition: 'width 180ms ease' }} />
          </div>
        </div>
      )}

      {!status.selfUpdateSupported && (
        <div className="setting-row">
          <span className="setting-desc">{status.selfUpdateReason || t('updateUnsupported')}</span>
        </div>
      )}

      <div className="setting-row">
        <div className="setting-info">
          <span className="setting-label">{t('updateChannel')}</span>
        </div>
        <select
          className="input"
          style={{ maxWidth: 160 }}
          value={status.config?.channel ?? 'stable'}
          disabled={busy || isApplying}
          onChange={(e) => patchConfig({ channel: e.target.value as 'stable' | 'prerelease' })}
        >
          <option value="stable">{t('updateChannelStable')}</option>
          <option value="prerelease">{t('updateChannelPrerelease')}</option>
        </select>
      </div>

      <div className="setting-row">
        <div className="setting-info">
          <span className="setting-label">{t('updateAutoCheck')}</span>
          <span className="setting-desc">{t('updateAutoCheckDesc')}</span>
        </div>
        <input
          type="checkbox"
          checked={status.config?.autoCheck ?? true}
          disabled={busy}
          onChange={(e) => patchConfig({ autoCheck: e.target.checked })}
        />
      </div>

      <div className="setting-row">
        <div className="setting-info">
          <span className="setting-label">{t('updateAutoApply')}</span>
          <span className="setting-desc">{t('updateAutoApplyDesc')}</span>
        </div>
        <input
          type="checkbox"
          checked={status.config?.autoApply ?? false}
          disabled={busy}
          onChange={(e) => patchConfig({ autoApply: e.target.checked })}
        />
      </div>

      {status.hasUpdate && status.latest?.notes && (
        <div className="setting-row">
          <div className="setting-info" style={{ width: '100%' }}>
            <span className="setting-label">{t('updateNotes')}</span>
            <pre className="setting-desc mono" style={{ whiteSpace: 'pre-wrap', maxHeight: 160, overflow: 'auto', margin: 0 }}>
              {status.latest.notes}
            </pre>
          </div>
        </div>
      )}
    </section>
  );
}
