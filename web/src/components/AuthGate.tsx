import { useState, type FormEvent } from 'react';
import type { MessageKey } from '../i18n/messages';
import { apiJson, setSessionToken } from '../lib/api';
import type { AuthFailureDiagnostic, MeshBootstrap } from '../types/api';
import { IconPebbleMark } from './Icons';
import { PebbleButton, PebbleSegmented } from './PebblePrimitives';

interface AuthGateProps {
  t: (k: MessageKey) => string;
  diagnostic?: AuthFailureDiagnostic | null;
  onUnlocked: () => void;
  /** Optional initial retry backoff (ms) when a long-poll returns pending immediately. */
  pollBackoffMs?: number;
}

export function AuthGate({ t, diagnostic, onUnlocked, pollBackoffMs = 50 }: AuthGateProps) {
  const [mode, setMode] = useState<'token' | 'pair'>('token');
  const [tokenInput, setTokenInput] = useState('');
  const [pairUri, setPairUri] = useState('');
  const [deviceName, setDeviceName] = useState(() =>
    typeof navigator !== 'undefined' ? `${navigator.platform || 'Web'} Browser` : 'Web Browser'
  );
  const [error, setError] = useState('');
  const [pendingSAS, setPendingSAS] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    setPendingSAS('');
    setSubmitting(true);
    try {
      if (mode === 'token') {
        const cleaned = tokenInput.trim();
        if (!cleaned) {
          setError(t('authFailed'));
          return;
        }
        setSessionToken(cleaned);
        await apiJson('/api/info', { skipAuthTrigger: true });
        onUnlocked();
      } else {
        const raw = pairUri.trim();
        let inviteId = '';
        let enrollToken = '';
        try {
          const parsed = new URL(raw);
          const allowed = ['pebble:', 'pebble-remote:', 'pebble-mesh:', 'bothub:', 'http:', 'https:'];
          if (!allowed.includes(parsed.protocol)) {
            throw new Error('bad scheme');
          }
          if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
            const action = (parsed.hostname || '').toLowerCase();
            if (action !== 'pair' && action !== 'join') {
              throw new Error('bad action');
            }
          }
          enrollToken = (
            parsed.searchParams.get('token') ||
            parsed.searchParams.get('t') ||
            ''
          ).trim();
          inviteId = (parsed.searchParams.get('invite') || '').trim();
        } catch {
          setError(t('authInvalidPairUri'));
          return;
        }
        if (!enrollToken && !inviteId) {
          setError(t('authInvalidPairUri'));
          return;
        }
        const res = await apiJson<{
          status?: string;
          requestId?: string;
          sasCode?: string;
          pollNonce?: string;
          bootstrap?: MeshBootstrap;
        }>('/api/mesh/join', {
          method: 'POST',
          skipAuthTrigger: true,
          body: JSON.stringify({
            inviteId,
            token: enrollToken,
            enrollToken,
            deviceName: deviceName.trim() || 'Web Browser',
            name: deviceName.trim() || 'Web Browser',
            os: 'web',
          }),
        });
        let bootstrap = res.bootstrap;
        if (!bootstrap?.sessionToken && res.status === 'pending' && res.requestId && res.pollNonce) {
          const compactSAS = (res.sasCode || '').replace(/\s+/g, '');
          setPendingSAS(compactSAS.length === 6 ? `${compactSAS.slice(0, 3)} ${compactSAS.slice(3)}` : (res.sasCode || ''));
          const deadline = Date.now() + 95_000;
          let retryDelayMs = Math.max(0, pollBackoffMs);
          while (Date.now() < deadline) {
            const poll = await apiJson<{ status?: string; bootstrap?: MeshBootstrap }>(
              `/api/mesh/join-requests/${encodeURIComponent(res.requestId)}?wait=1`,
              {
                method: 'GET',
                skipAuthTrigger: true,
                headers: { 'X-Pebble-Join-Nonce': res.pollNonce },
              }
            );
            if (poll.status === 'approved' && poll.bootstrap?.sessionToken) {
              bootstrap = poll.bootstrap;
              break;
            }
            if (poll.status === 'rejected' || poll.status === 'expired') {
              setPendingSAS('');
              setError(t('authFailed'));
              return;
            }
            if (retryDelayMs > 0) {
              await new Promise((r) => setTimeout(r, retryDelayMs));
              retryDelayMs = Math.min(800, retryDelayMs * 2);
            }
          }
          setPendingSAS('');
        }
        if (!bootstrap?.sessionToken) {
          setError(t('authFailed'));
          return;
        }
        setSessionToken(bootstrap.sessionToken);
        onUnlocked();
      }
    } catch (err) {
      setSessionToken('');
      setError(err instanceof Error ? err.message : t('authFailed'));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="auth-screen">
      <form className="auth-card" onSubmit={handleSubmit}>
        <div className="auth-brand">
          <div className="sidebar-brand-mark">
            <IconPebbleMark size={28} />
          </div>
          <div>
            <h1 className="modal-title">{t('authTitle')}</h1>
            <p className="page-subtitle">{t('authSubtitle')}</p>
          </div>
        </div>

        <PebbleSegmented
          value={mode}
          ariaLabel="Authentication mode"
          options={[
            { value: 'token', label: t('authModeToken') },
            { value: 'pair', label: t('authModePair') },
          ]}
          onChange={(next) => {
            setMode(next);
            setError('');
          }}
        />

        {mode === 'token' ? (
          <label className="field">
            <span className="field-label">{t('authTokenLabel')}</span>
            <input
              type="password"
              className="input mono"
              value={tokenInput}
              onChange={(e) => setTokenInput(e.target.value)}
              placeholder={t('authTokenPlaceholder')}
              autoFocus
            />
          </label>
        ) : (
          <>
            <label className="field">
              <span className="field-label">{t('authPairLabel')}</span>
              <textarea
                className="textarea mono"
                value={pairUri}
                onChange={(e) => setPairUri(e.target.value)}
                placeholder={t('authPairPlaceholder')}
                rows={3}
                autoFocus
              />
            </label>
            <label className="field">
              <span className="field-label">{t('authDeviceNameLabel')}</span>
              <input
                type="text"
                className="input"
                value={deviceName}
                onChange={(e) => setDeviceName(e.target.value)}
                placeholder={t('authDeviceNamePlaceholder')}
              />
            </label>
          </>
        )}

        {diagnostic?.code === 'mesh_profile_switched' && (
          <div className="auth-error" role="status">
            {diagnostic.error}
          </div>
        )}
        {pendingSAS && (
          <div className="pairing-sas-code" role="status" aria-live="polite" style={{ textAlign: 'center', padding: '10px', fontWeight: 600, fontSize: '1.25rem', letterSpacing: '0.12em' }}>
            {pendingSAS}
          </div>
        )}
        {error && <div className="auth-error">{error}</div>}

        <PebbleButton type="submit" variant="primary" disabled={submitting}>
          {submitting ? t('loading') : mode === 'token' ? t('authUnlockBtn') : t('authJoinBtn')}
        </PebbleButton>
      </form>
    </div>
  );
}
