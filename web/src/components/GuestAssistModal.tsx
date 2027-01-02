import { useEffect, useMemo, useState } from 'react';
import type { MessageKey } from '../i18n/messages';
import { cleanPeerName, formatOSLabel } from '../lib/api';
import {
  approveGuestRequest,
  computeGuestRemainingSeconds,
  createGuestSession,
  endGuestSession,
  formatCountdownMMSS,
  formatGuestCode9,
  formatGuestSAS,
  guestText,
  joinGuestSession,
  mapGuestError,
  normalizeGuestCode9,
  rejectGuestRequest,
  type GuestJoinResult,
  type GuestPermissionMode,
  type GuestSession,
  type MappedGuestError,
} from '../lib/guestApi';
import type { Locale } from '../types/api';
import { IconCheck, IconClose, IconCopy, IconShieldCheck } from './Icons';
import { PebbleButton, PebblePill, PebbleSegmented } from './PebblePrimitives';

type ModalTab = 'host' | 'join';

const TTL_OPTIONS = [
  { value: '900', label: '15m' },
  { value: '1800', label: '30m' },
  { value: '3600', label: '60m' },
] as const;

export interface GuestAssistModalProps {
  open: boolean;
  locale?: Locale;
  initialTab?: ModalTab;
  session: GuestSession | null;
  t: (key: MessageKey) => string;
  onClose: () => void;
  onSessionChange: (next: GuestSession | null) => void;
  onJoined: (result: GuestJoinResult) => void;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
}

export function GuestAssistModal({
  open,
  locale,
  initialTab = 'host',
  session,
  t,
  onClose,
  onSessionChange,
  onJoined,
  onToast,
}: GuestAssistModalProps) {
  const [tab, setTab] = useState<ModalTab>(initialTab);
  const [ttlValue, setTtlValue] = useState<'900' | '1800' | '3600'>('1800');
  const [defaultMode, setDefaultMode] = useState<GuestPermissionMode>('view_only');
  const [approvalMode, setApprovalMode] = useState<GuestPermissionMode>('view_only');
  const [codeInput, setCodeInput] = useState('');
  const [busy, setBusy] = useState<string | null>(null);
  const [errorInfo, setErrorInfo] = useState<MappedGuestError | null>(null);
  const [copiedKey, setCopiedKey] = useState<'code' | 'link' | null>(null);
  const [remainingSec, setRemainingSec] = useState(0);

  const gt = (key: string, vars?: Record<string, string>) => guestText(key, locale, vars);

  useEffect(() => {
    if (!open) return;
    setTab(initialTab);
    setErrorInfo(null);
    setCopiedKey(null);
  }, [open, initialTab]);

  useEffect(() => {
    if (session?.pendingRequest) {
      setApprovalMode(session.permissionMode || 'view_only');
    }
  }, [session?.pendingRequest?.requestId, session?.permissionMode]);

  useEffect(() => {
    if (!open || !session?.expiresAt) {
      setRemainingSec(0);
      return;
    }
    const expiresAt = session.expiresAt;
    let timer: number | null = null;
    const stopTimer = () => {
      if (timer !== null) {
        window.clearInterval(timer);
        timer = null;
      }
    };
    const tick = () => {
      setRemainingSec(computeGuestRemainingSeconds(expiresAt));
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
  }, [open, session?.expiresAt]);

  useEffect(() => {
    if (!copiedKey) return;
    const timer = window.setTimeout(() => setCopiedKey(null), 1600);
    return () => window.clearTimeout(timer);
  }, [copiedKey]);

  const tabOptions = useMemo(
    () =>
      [
        { value: 'host' as const, label: gt('guest_tab_host') },
        { value: 'join' as const, label: gt('guest_tab_join') },
      ] as const,
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [locale, t],
  );

  const permOptions = useMemo(
    () =>
      [
        { value: 'view_only' as const, label: gt('guest_perm_view_only') },
        { value: 'full_control' as const, label: gt('guest_perm_full_control') },
      ] as const,
    [t],
  );

  if (!open) return null;

  const handleCopy = async (value: string, kind: 'code' | 'link') => {
    try {
      await navigator.clipboard.writeText(value);
      setCopiedKey(kind);
      onToast(t('copied'), undefined, 'ok');
    } catch {
      onToast(t('copy'), gt('error_unknown'), 'error');
    }
  };

  const handleCreateSession = async () => {
    if (busy) return;
    setBusy('create');
    setErrorInfo(null);
    try {
      const created = await createGuestSession({
        ttlSeconds: Number(ttlValue) || 1800,
        permissionMode: defaultMode,
      });
      onSessionChange(created);
    } catch (err) {
      setErrorInfo(mapGuestError(err, locale));
    } finally {
      setBusy(null);
    }
  };

  const handleEndSession = async () => {
    if (busy) return;
    setBusy('end');
    setErrorInfo(null);
    try {
      await endGuestSession(session?.sessionId);
      onSessionChange(null);
    } catch (err) {
      setErrorInfo(mapGuestError(err, locale));
    } finally {
      setBusy(null);
    }
  };

  const handleApprove = async () => {
    if (!session?.pendingRequest || busy) return;
    setBusy('approve');
    setErrorInfo(null);
    try {
      const updated = await approveGuestRequest(
        session.sessionId,
        session.pendingRequest.requestId,
        approvalMode,
      );
      onSessionChange(updated);
      onToast(gt('guest_control_bar_title'), cleanPeerName(session.pendingRequest.deviceName), 'ok');
    } catch (err) {
      setErrorInfo(mapGuestError(err, locale));
    } finally {
      setBusy(null);
    }
  };

  const handleReject = async () => {
    if (!session?.pendingRequest || busy) return;
    setBusy('reject');
    setErrorInfo(null);
    try {
      const updated = await rejectGuestRequest(session.sessionId, session.pendingRequest.requestId);
      onSessionChange(updated);
      onToast(gt('GUEST_HOST_REJECTED'), undefined, 'info');
    } catch (err) {
      setErrorInfo(mapGuestError(err, locale));
    } finally {
      setBusy(null);
    }
  };

  const handleJoinSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy) return;
    const normalized = normalizeGuestCode9(codeInput);
    if (normalized.length !== 9) {
      setErrorInfo({
        code: 'GUEST_CODE_INVALID',
        message: gt('GUEST_CODE_INVALID'),
        unavailable: false,
      });
      return;
    }
    setBusy('join');
    setErrorInfo(null);
    try {
      const res = await joinGuestSession(normalized);
      if (res.relayFallback) {
        onToast(gt('guest_title'), gt('GUEST_RELAY_FALLBACK'), 'info');
      }
      onJoined(res);
      onClose();
    } catch (err) {
      // Preserve user input on error so they can inspect and fix the code.
      setErrorInfo(mapGuestError(err, locale));
    } finally {
      setBusy(null);
    }
  };

  const pendingReq = session?.pendingRequest ?? null;
  const formattedCode = session?.code ? formatGuestCode9(session.code) : '';
  const shareUrl =
    session?.shareUrl ||
    (session?.code ? `${window.location.origin}/?guest=${encodeURIComponent(session.code)}` : '');
  const sasFormatted = pendingReq ? formatGuestSAS(pendingReq.sasCode) : '';

  return (
    <div
      className="modal-backdrop"
      onClick={onClose}
    >
      <div
        className="modal-panel guest-modal-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby="guest-assist-modal-title"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="modal-header">
          <div className="pairing-approval-header-id">
            <div className="pairing-approval-icon">
              <IconShieldCheck size={18} />
            </div>
            <div>
              <h2 id="guest-assist-modal-title" className="modal-title">
                {gt('guest_title')}
              </h2>
            </div>
          </div>
          <button
            type="button"
            className="btn btn-ghost btn-icon btn-sm"
            aria-label={t('close')}
            onClick={onClose}
          >
            <IconClose size={16} />
          </button>
        </div>

        <div className="guest-modal-tabs">
          <PebbleSegmented
            value={tab}
            options={tabOptions}
            ariaLabel={gt('guest_mode_label')}
            onChange={(next) => {
              setTab(next);
              setErrorInfo(null);
            }}
          />
        </div>

        {tab === 'host' && (
          <div className="guest-modal-body">
            {pendingReq ? (
              <>
                <p className="pairing-approval-subtitle">{t('pairApproveSubtitle')}</p>
                <div className="pairing-approval-device">
                  <div className="pairing-approval-device-row">
                    <span className="pairing-approval-meta-label">{t('pairApproveDeviceLabel')}</span>
                    <span className="pairing-approval-meta-value" title={cleanPeerName(pendingReq.deviceName)}>
                      {cleanPeerName(pendingReq.deviceName)}
                    </span>
                  </div>
                  <div className="pairing-approval-device-row">
                    <span className="pairing-approval-meta-label">{t('pairApprovePlatformLabel')}</span>
                    <span className="pairing-approval-meta-value">
                      {[formatOSLabel(pendingReq.os), pendingReq.arch].filter(Boolean).join(' · ') || '—'}
                    </span>
                  </div>
                </div>

                <div className="pairing-approval-sas-box" aria-live="polite">
                  <span className="pairing-approval-sas-label">{t('pairApproveCodeLabel')}</span>
                  <div className="pairing-approval-sas-code mono" data-testid="guest-sas-code">
                    {sasFormatted.split('').map((ch, idx) =>
                      ch === ' ' ? (
                        <span key={idx} className="pairing-sas-gap">
                          {' '}
                        </span>
                      ) : (
                        <span key={idx} className="pairing-sas-digit">
                          {ch}
                        </span>
                      ),
                    )}
                  </div>
                </div>

                <div className="guest-perm-row">
                  <PebbleSegmented
                    value={approvalMode}
                    options={permOptions}
                    ariaLabel={gt('guest_permission_label')}
                    onChange={setApprovalMode}
                  />
                </div>

                <p className="guest-hint-line">{gt('guest_clipboard_guest_to_host')}</p>

                {errorInfo && (
                  <div className="pairing-approval-error" role="alert" data-testid="guest-error-banner">
                    {errorInfo.code && <span className="guest-error-code mono">{errorInfo.code}</span>}
                    <span>{errorInfo.message}</span>
                  </div>
                )}

                <div className="modal-footer pairing-approval-actions">
                  <PebbleButton disabled={busy !== null} onClick={handleReject}>
                    {busy === 'reject' ? t('pairRejectingBtn') : t('pairRejectBtn')}
                  </PebbleButton>
                  <PebbleButton variant="primary" disabled={busy !== null} onClick={handleApprove}>
                    {busy === 'approve' ? t('pairApprovingBtn') : t('pairApproveBtn')}
                  </PebbleButton>
                </div>
              </>
            ) : session && session.state !== 'ended' && session.state !== 'idle' ? (
              <>
                <div className="guest-code-box" aria-live="polite">
                  <div className="guest-code-head">
                    <span className="pairing-approval-sas-label">{gt('guest_share_code_title')}</span>
                    <PebblePill className="pb-mono">
                      {formatCountdownMMSS(remainingSec)}
                    </PebblePill>
                  </div>
                  <div className="guest-code-value mono" data-testid="guest-share-code">
                    {formattedCode}
                  </div>
                </div>

                <div className="uri-box mono guest-share-url">{shareUrl}</div>

                <div className="guest-copy-row">
                  <PebbleButton
                    variant="primary"
                    size="sm"
                    onClick={() => handleCopy(formattedCode, 'code')}
                  >
                    {copiedKey === 'code' ? <IconCheck size={14} /> : <IconCopy size={14} />}
                    <span>{copiedKey === 'code' ? t('copied') : t('copy')}</span>
                  </PebbleButton>
                  <PebbleButton
                    size="sm"
                    onClick={() => handleCopy(shareUrl, 'link')}
                  >
                    {copiedKey === 'link' ? <IconCheck size={14} /> : <IconCopy size={14} />}
                    <span>{copiedKey === 'link' ? t('copied') : t('hostsCopyUri')}</span>
                  </PebbleButton>
                </div>

                <p className="guest-hint-line">{gt('guest_share_code_hint')}</p>
                <p className="guest-hint-line">{gt('guest_clipboard_guest_to_host')}</p>

                {errorInfo && (
                  <div className="pairing-approval-error" role="alert" data-testid="guest-error-banner">
                    {errorInfo.code && <span className="guest-error-code mono">{errorInfo.code}</span>}
                    <span>{errorInfo.message}</span>
                  </div>
                )}

                <div className="modal-footer pairing-approval-actions">
                  <PebbleButton variant="ghost-danger" disabled={busy !== null} onClick={handleEndSession}>
                    {gt('guest_end_session')}
                  </PebbleButton>
                </div>
              </>
            ) : (
              <>
                <div className="guest-preset-block">
                  <span className="pb-field-label">{t('hostsInviteExpires')}</span>
                  <PebbleSegmented
                    value={ttlValue}
                    options={TTL_OPTIONS}
                    ariaLabel={t('hostsInviteExpires')}
                    onChange={setTtlValue}
                  />
                </div>

                <div className="guest-preset-block">
                  <span className="pb-field-label">{gt('guest_permission_label')}</span>
                  <PebbleSegmented
                    value={defaultMode}
                    options={permOptions}
                    ariaLabel={gt('guest_permission_label')}
                    onChange={setDefaultMode}
                  />
                </div>

                <p className="guest-hint-line">{gt('guest_share_code_hint')}</p>
                <p className="guest-hint-line">{gt('guest_clipboard_guest_to_host')}</p>

                {errorInfo && (
                  <div className="pairing-approval-error" role="alert" data-testid="guest-error-banner">
                    {errorInfo.code && <span className="guest-error-code mono">{errorInfo.code}</span>}
                    <span>{errorInfo.message}</span>
                  </div>
                )}

                <div className="modal-footer pairing-approval-actions">
                  <PebbleButton onClick={onClose}>{t('cancel')}</PebbleButton>
                  <PebbleButton variant="primary" disabled={busy !== null} onClick={handleCreateSession}>
                    {busy === 'create' ? t('loading') : gt('guest_create_code')}
                  </PebbleButton>
                </div>
              </>
            )}
          </div>
        )}

        {tab === 'join' && (
          <form className="guest-modal-body" onSubmit={handleJoinSubmit}>
            <label className="pb-field">
              <span className="pb-field-label">{gt('guest_share_code_title')}</span>
              <input
                type="text"
                inputMode="text"
                autoComplete="off"
                spellCheck={false}
                className={`pb-input mono guest-join-input${errorInfo ? ' is-error' : ''}`}
                value={codeInput}
                onChange={(e) => setCodeInput(e.target.value)}
                placeholder="XXX XXX XXX"
                aria-invalid={errorInfo ? 'true' : undefined}
              />
            </label>

            <p className="guest-hint-line">{gt('guest_clipboard_guest_to_host')}</p>

            {errorInfo && (
              <div className="pairing-approval-error" role="alert" data-testid="guest-error-banner">
                {errorInfo.code && <span className="guest-error-code mono">{errorInfo.code}</span>}
                <span>{errorInfo.message}</span>
              </div>
            )}

            <div className="modal-footer pairing-approval-actions">
              <PebbleButton onClick={onClose}>{t('cancel')}</PebbleButton>
              <PebbleButton type="submit" variant="primary" disabled={busy !== null}>
                {busy === 'join' ? t('loading') : t('connect')}
              </PebbleButton>
            </div>
          </form>
        )}
      </div>
    </div>
  );
}
