import { useState, type FormEvent } from 'react';
import type { MessageKey } from '../i18n/messages';
import { apiJson, setSessionToken } from '../lib/api';
import type { MeshBootstrap } from '../types/api';
import { IconPebbleMark } from './Icons';

interface AuthGateProps {
  t: (k: MessageKey) => string;
  onUnlocked: () => void;
}

export function AuthGate({ t, onUnlocked }: AuthGateProps) {
  const [mode, setMode] = useState<'token' | 'pair'>('token');
  const [tokenInput, setTokenInput] = useState('');
  const [pairUri, setPairUri] = useState('');
  const [deviceName, setDeviceName] = useState(() =>
    typeof navigator !== 'undefined' ? `${navigator.platform || 'Web'} Browser` : 'Web Browser'
  );
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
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
          if (parsed.protocol !== 'pebble:' && parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
            throw new Error('bad scheme');
          }
          enrollToken = (parsed.searchParams.get('token') || '').trim();
          inviteId = (parsed.searchParams.get('invite') || '').trim();
        } catch {
          setError(t('authInvalidPairUri'));
          return;
        }
        if (!enrollToken) {
          setError(t('authInvalidPairUri'));
          return;
        }
        const res = await apiJson<{ bootstrap: MeshBootstrap }>('/api/mesh/join', {
          method: 'POST',
          skipAuthTrigger: true,
          body: JSON.stringify({
            inviteId,
            token: enrollToken,
            deviceName: deviceName.trim() || 'Web Browser',
            os: 'web',
          }),
        });
        if (!res.bootstrap?.sessionToken) {
          setError(t('authFailed'));
          return;
        }
        setSessionToken(res.bootstrap.sessionToken);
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

        <div className="segmented" role="group" aria-label="Authentication mode">
          <button
            type="button"
            className="segmented-btn"
            aria-pressed={mode === 'token'}
            onClick={() => {
              setMode('token');
              setError('');
            }}
          >
            {t('authModeToken')}
          </button>
          <button
            type="button"
            className="segmented-btn"
            aria-pressed={mode === 'pair'}
            onClick={() => {
              setMode('pair');
              setError('');
            }}
          >
            {t('authModePair')}
          </button>
        </div>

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

        {error && <div className="auth-error">{error}</div>}

        <button type="submit" className="btn btn-primary" disabled={submitting}>
          {submitting ? t('loading') : mode === 'token' ? t('authUnlockBtn') : t('authJoinBtn')}
        </button>
      </form>
    </div>
  );
}
