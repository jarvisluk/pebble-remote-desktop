import { useEffect, useRef, useState } from 'react';
import {
  endGuestSession,
  guestText,
  mapGuestError,
  updateGuestControls,
  type GuestSession,
} from '../lib/guestApi';
import type { Locale } from '../types/api';
import { IconClose, IconEye, IconShieldCheck } from './Icons';

export interface GuestSecurityBarProps {
  session: GuestSession | null;
  locale?: Locale;
  onSessionChange: (next: GuestSession | null) => void;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
}

const AUTO_COLLAPSE_MS = 5000;

export function GuestSecurityBar({
  session,
  locale,
  onSessionChange,
  onToast,
}: GuestSecurityBarProps) {
  const [collapsed, setCollapsed] = useState(false);
  const [busy, setBusy] = useState<'pause' | 'blackout' | 'end' | null>(null);
  const timerRef = useRef<number | null>(null);

  const gt = (key: string, vars?: Record<string, string>) => guestText(key, locale, vars);

  const isVisible =
    Boolean(session) &&
    (session?.state === 'active' || session?.state === 'paused' || session?.state === 'preempted');

  const clearCollapseTimer = () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  const scheduleCollapse = () => {
    clearCollapseTimer();
    timerRef.current = window.setTimeout(() => {
      setCollapsed(true);
    }, AUTO_COLLAPSE_MS);
  };

  useEffect(() => {
    if (!isVisible) {
      clearCollapseTimer();
      setCollapsed(false);
      return;
    }
    setCollapsed(false);
    scheduleCollapse();
    return clearCollapseTimer;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isVisible, session?.sessionId]);

  if (!isVisible || !session) return null;

  const isPaused = session.paused || session.state === 'paused';
  const isPreempted = Boolean(session.preempted) || session.state === 'preempted';
  const privacyApps = Array.isArray(session.privacyApps) ? session.privacyApps.filter(Boolean) : [];

  const handleTogglePause = async () => {
    if (busy) return;
    setBusy('pause');
    scheduleCollapse();
    try {
      const updated = await updateGuestControls(session.sessionId, { paused: !isPaused });
      onSessionChange(updated);
    } catch (err) {
      const mapped = mapGuestError(err, locale);
      onToast(gt('guest_control_bar_title'), mapped.message, 'error');
    } finally {
      setBusy(null);
    }
  };

  const handleToggleBlackout = async () => {
    if (busy) return;
    setBusy('blackout');
    scheduleCollapse();
    try {
      const updated = await updateGuestControls(session.sessionId, { blackout: !session.blackout });
      onSessionChange(updated);
    } catch (err) {
      const mapped = mapGuestError(err, locale);
      onToast(gt('guest_control_bar_title'), mapped.message, 'error');
    } finally {
      setBusy(null);
    }
  };

  const handleEnd = async () => {
    if (busy) return;
    setBusy('end');
    clearCollapseTimer();
    try {
      await endGuestSession(session.sessionId);
      onSessionChange(null);
    } catch (err) {
      const mapped = mapGuestError(err, locale);
      onToast(gt('guest_control_bar_title'), mapped.message, 'error');
    } finally {
      setBusy(null);
    }
  };

  if (collapsed) {
    return (
      <div className="guest-sec-anchor" aria-live="polite">
        <button
          type="button"
          className="guest-sec-pill"
          aria-expanded="false"
          aria-label={gt('guest_control_bar_title')}
          onClick={() => {
            setCollapsed(false);
            scheduleCollapse();
          }}
        >
          <span className={`guest-sec-dot${isPaused || isPreempted ? ' is-warn' : ' is-ok'}`} aria-hidden="true" />
          <span>{gt('guest_control_bar_title')}</span>
        </button>
      </div>
    );
  }

  return (
    <div
      className="guest-sec-anchor"
      role="region"
      aria-label={gt('guest_control_bar_title')}
      onMouseEnter={clearCollapseTimer}
      onMouseLeave={scheduleCollapse}
      onFocusCapture={clearCollapseTimer}
      onBlurCapture={scheduleCollapse}
    >
      <div className="guest-sec-bar">
        <div className="guest-sec-status">
          <span className={`guest-sec-dot${isPaused || isPreempted ? ' is-warn' : ' is-ok'}`} aria-hidden="true" />
          <IconShieldCheck size={15} />
          <span className="guest-sec-title">{gt('guest_control_bar_title')}</span>
        </div>

        <div className="guest-sec-actions">
          <button
            type="button"
            className={`guest-sec-btn${isPaused ? ' is-active' : ''}`}
            aria-pressed={isPaused}
            disabled={busy !== null}
            onClick={handleTogglePause}
          >
            {isPaused ? gt('guest_resume_input') : gt('guest_pause_input')}
          </button>

          <button
            type="button"
            className={`guest-sec-btn${session.blackout ? ' is-active' : ''}`}
            aria-pressed={session.blackout}
            disabled={busy !== null}
            onClick={handleToggleBlackout}
          >
            <IconEye size={13} />
            <span>{gt('guest_blackout_screen')}</span>
          </button>

          <button
            type="button"
            className="guest-sec-btn guest-sec-btn-danger"
            disabled={busy !== null}
            onClick={handleEnd}
          >
            {gt('guest_end_session')}
          </button>

          <button
            type="button"
            className="guest-sec-collapse"
            aria-label={gt('action_close')}
            onClick={() => setCollapsed(true)}
          >
            <IconClose size={13} />
          </button>
        </div>
      </div>

      {isPreempted && (
        <div className="guest-sec-note" role="status">
          {gt('guest_owner_preempted')}
        </div>
      )}

      {privacyApps.length > 0 && (
        <div className="guest-sec-note" role="status">
          {gt('guest_privacy_shutter_active', { apps: privacyApps.join(', ') })}
        </div>
      )}
    </div>
  );
}
