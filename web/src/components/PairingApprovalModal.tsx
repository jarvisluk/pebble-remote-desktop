import { useEffect, useState } from 'react';
import type { MessageKey } from '../i18n/messages';
import { ApiError, apiJson, cleanPeerName, formatOSLabel } from '../lib/api';
import type { PendingJoinRequest } from '../types/api';
import { IconShieldCheck } from './Icons';
import { PebbleButton, PebblePill } from './PebblePrimitives';

interface PairingApprovalModalProps {
  requests: PendingJoinRequest[];
  t: (key: MessageKey) => string;
  onResolved: (requestId: string, outcome: 'approved' | 'rejected' | 'expired') => void;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
}

function formatSASCode(raw: string): string {
  const digits = (raw || '').replace(/\s+/g, '');
  if (digits.length === 6) {
    return `${digits.slice(0, 3)} ${digits.slice(3)}`;
  }
  return digits || '------';
}

function computeRemainingSeconds(expiresAt: string): number {
  const ts = Date.parse(expiresAt);
  if (!Number.isFinite(ts)) return 90;
  return Math.max(0, Math.ceil((ts - Date.now()) / 1000));
}

export function PairingApprovalModal({
  requests,
  t,
  onResolved,
  onToast,
}: PairingApprovalModalProps) {
  const active = requests[0] ?? null;
  const [busyAction, setBusyAction] = useState<'approve' | 'reject' | null>(null);
  const [errorMsg, setErrorMsg] = useState<string>('');
  const [remainingSec, setRemainingSec] = useState<number>(() =>
    active ? computeRemainingSeconds(active.expiresAt) : 0
  );

  // Reset local error/busy state when switching to a new request in the queue.
  useEffect(() => {
    setBusyAction(null);
    setErrorMsg('');
    if (active) {
      setRemainingSec(computeRemainingSeconds(active.expiresAt));
    }
  }, [active?.requestId, active?.expiresAt]);

  // Countdown timer and automatic expiration dismissal.
  useEffect(() => {
    const requestId = active?.requestId;
    const expiresAt = active?.expiresAt;
    if (!requestId || !expiresAt) return;
    let timer: number | null = null;
    const stopTimer = () => {
      if (timer !== null) {
        window.clearInterval(timer);
        timer = null;
      }
    };
    const tick = () => {
      const rem = computeRemainingSeconds(expiresAt);
      setRemainingSec(rem);
      if (rem <= 0) {
        stopTimer();
        onResolved(requestId, 'expired');
      }
    };
    const startTimer = () => {
      if (timer !== null || document.hidden) return;
      timer = window.setInterval(tick, 1000);
    };
    const onVisibilityChange = () => {
      if (document.hidden) {
        stopTimer();
      } else {
        tick();
        startTimer();
      }
    };
    tick();
    startTimer();
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      stopTimer();
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, [active?.requestId, active?.expiresAt, onResolved]);

  if (!active) return null;

  const deviceName = cleanPeerName(active.deviceName, 'Peer Device');
  const osLabel = formatOSLabel(active.os);
  const platformText = active.arch ? `${osLabel} · ${active.arch}` : osLabel;
  const formattedCode = formatSASCode(active.sasCode);
  const extraCount = Math.max(0, requests.length - 1);

  const mapErrorMessage = (err: unknown): { message: string; dismiss?: 'expired' } => {
    if (err instanceof ApiError) {
      switch (err.code) {
        case 'owner_auth_cancelled':
          return { message: t('pairErrOwnerAuthCancelled') };
        case 'owner_auth_failed':
          return { message: t('pairErrOwnerAuthFailed') };
        case 'owner_auth_unavailable':
          return { message: t('pairErrOwnerAuthUnavailable') };
        case 'join_request_expired':
        case 'join_request_not_found':
        case 'join_request_approved':
        case 'join_request_rejected':
          return { message: t('pairErrExpired'), dismiss: 'expired' };
        default:
          return { message: err.message || t('pairErrGeneric') };
      }
    }
    return { message: err instanceof Error ? err.message : t('pairErrGeneric') };
  };

  const handleApprove = async () => {
    if (busyAction) return;
    setBusyAction('approve');
    setErrorMsg('');
    try {
      await apiJson(`/api/mesh/join-requests/${encodeURIComponent(active.requestId)}/approve`, {
        method: 'POST',
      });
      onToast(t('pairApprovedToast'), deviceName, 'ok');
      onResolved(active.requestId, 'approved');
    } catch (err) {
      const mapped = mapErrorMessage(err);
      if (mapped.dismiss) {
        onResolved(active.requestId, mapped.dismiss);
      } else {
        setErrorMsg(mapped.message);
      }
    } finally {
      setBusyAction(null);
    }
  };

  const handleReject = async () => {
    if (busyAction) return;
    setBusyAction('reject');
    setErrorMsg('');
    try {
      await apiJson(`/api/mesh/join-requests/${encodeURIComponent(active.requestId)}/reject`, {
        method: 'POST',
      });
      onToast(t('pairRejectedToast'), deviceName, 'info');
      onResolved(active.requestId, 'rejected');
    } catch (err) {
      const mapped = mapErrorMessage(err);
      if (mapped.dismiss) {
        onResolved(active.requestId, mapped.dismiss);
      } else {
        setErrorMsg(mapped.message);
      }
    } finally {
      setBusyAction(null);
    }
  };

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="pairing-approval-title"
      aria-describedby="pairing-approval-desc"
    >
      <div className="modal-panel pairing-approval-panel">
        <div className="modal-header">
          <div className="pairing-approval-header-id">
            <div className="pairing-approval-icon">
              <IconShieldCheck size={18} />
            </div>
            <div>
              <h2 id="pairing-approval-title" className="modal-title">
                {t('pairApproveTitle')}
              </h2>
            </div>
          </div>
          <div className="pairing-approval-badges">
            {extraCount > 0 && (
              <PebblePill tone="lilac">
                +{extraCount} {t('pairQueueMore')}
              </PebblePill>
            )}
            <PebblePill className="pb-mono">
              <span aria-label={t('pairExpiresIn')}>{remainingSec}s</span>
            </PebblePill>
          </div>
        </div>

        <p id="pairing-approval-desc" className="pairing-approval-subtitle">
          {t('pairApproveSubtitle')}
        </p>

        <div className="pairing-approval-device">
          <div className="pairing-approval-device-row">
            <span className="pairing-approval-meta-label">{t('pairApproveDeviceLabel')}</span>
            <span className="pairing-approval-meta-value" title={deviceName}>
              {deviceName}
            </span>
          </div>
          <div className="pairing-approval-device-row">
            <span className="pairing-approval-meta-label">{t('pairApprovePlatformLabel')}</span>
            <span className="pairing-approval-meta-value">{platformText}</span>
          </div>
        </div>

        <div className="pairing-approval-sas-box" aria-live="polite">
          <span className="pairing-approval-sas-label">{t('pairApproveCodeLabel')}</span>
          <div
            key={active.requestId}
            className="pairing-approval-sas-code mono"
            data-testid="pairing-sas-code"
          >
            {formattedCode.split('').map((ch, idx) =>
              ch === ' ' ? (
                <span key={idx} className="pairing-sas-gap">
                  {' '}
                </span>
              ) : (
                <span key={idx} className="pairing-sas-digit">
                  {ch}
                </span>
              )
            )}
          </div>
        </div>

        <p className="pairing-approval-auth-note">{t('pairApproveAuthNote')}</p>

        {errorMsg && (
          <div className="pairing-approval-error" role="alert">
            {errorMsg}
          </div>
        )}

        <div className="modal-footer pairing-approval-actions">
          <PebbleButton
            disabled={busyAction !== null}
            onClick={handleReject}
          >
            {busyAction === 'reject' ? t('pairRejectingBtn') : t('pairRejectBtn')}
          </PebbleButton>
          <PebbleButton
            variant="primary"
            disabled={busyAction !== null}
            onClick={handleApprove}
          >
            {busyAction === 'approve' ? t('pairApprovingBtn') : t('pairApproveBtn')}
          </PebbleButton>
        </div>
      </div>
    </div>
  );
}
