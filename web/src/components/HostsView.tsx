import { useEffect, useState } from 'react';
import type { MessageKey } from '../i18n/messages';
import { apiJson, cleanPeerName, formatOSLabel, hasMissingMacOSPermissions, isLoopbackWindowOrigin } from '../lib/api';
import { findRecoverableMeshBackup } from '../lib/controlPlaneFailover';
import { formatShortTime } from '../lib/timeFormat';
import type {
  AuthFailureDiagnostic,
  HostInfo,
  MeshInvite,
  MeshPeer,
  MeshProfileMetadata,
  MeshProfilesListResponse,
  PermissionsSummary,
} from '../types/api';
import {
  IconClose,
  IconCopy,
  IconDevices,
  IconMonitor,
  IconMore,
  IconQr,
  IconRefresh,
  IconShieldCheck,
  IconTerminal,
  IconTrash,
} from './Icons';
import { QrCodeSvg } from './QrCodeSvg';
import { GuestAssistModal } from './GuestAssistModal';
import { GuestSecurityBar } from './GuestSecurityBar';
import { getGuestSession, guestText, type GuestSession } from '../lib/guestApi';

interface HostsViewProps {
  t: (k: MessageKey) => string;
  info: HostInfo | null;
  permissions: PermissionsSummary;
  peers: MeshPeer[];
  unauthorizedTargets?: Record<string, AuthFailureDiagnostic>;
  onRefresh: () => void;
  onConnectPeer: (target: string, label: string, os?: string) => void;
  onOpenTerminal: (target: string, label: string) => void;
  onRequestPermissions: () => void;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
}

export function buildVisibleHostPeers(
  peers: MeshPeer[],
  info: HostInfo | null,
  currentDeviceFallback: string,
): MeshPeer[] {
  const isLocalHostLoopback = (() => {
    if (typeof window === 'undefined') return false;
    const host = (window.location.hostname || '').trim().toLowerCase();
    return (
      host === 'localhost' ||
      host === '127.0.0.1' ||
      host === '::1' ||
      host === '[::1]' ||
      host === '0.0.0.0' ||
      host.endsWith('.localhost')
    );
  })();

  const selfNodeId = (info?.nodeId || '').trim().toLowerCase();
  const isSelfPeer = (p: MeshPeer): boolean => {
    if (p.isSelf) return true;
    if ((p.desktopTarget || '').trim().toLowerCase() === 'local') return true;
    if (selfNodeId) {
      const id = (p.id || '').trim().toLowerCase();
      const peerId = (p.peerId || '').trim().toLowerCase();
      if (id === selfNodeId || peerId === selfNodeId) return true;
    }
    return false;
  };

  // When opened on the local machine (Wails desktop shell or loopback browser),
  // exclude the local computer itself from the connectable Computers list.
  // When opened from a remote browser, the served host is a remote computer and stays connectable.
  if (isLocalHostLoopback) {
    return peers.filter((p) => !isSelfPeer(p));
  }
  const hasSelfInPeers = peers.some((p) => p.isSelf);
  const localPeer: MeshPeer | null =
    !hasSelfInPeers && info
      ? {
          id: info.nodeId || 'local',
          peerId: info.nodeId || 'local',
          deviceName: cleanPeerName(info.hostname, currentDeviceFallback),
          os: info.os,
          arch: info.arch,
          joinedAt: '',
          lastSeenAt: '',
          online: true,
          isSelf: true,
          desktopTarget: 'local',
        }
      : null;
  return localPeer ? [localPeer, ...peers] : peers;
}

export function HostsView({
  t,
  info,
  permissions,
  peers,
  unauthorizedTargets = {},
  onRefresh,
  onConnectPeer,
  onOpenTerminal,
  onRequestPermissions,
  onToast,
}: HostsViewProps) {
  const [invites, setInvites] = useState<MeshInvite[]>([]);
  const [showQrModal, setShowQrModal] = useState(false);
  const [showGuestModal, setShowGuestModal] = useState(false);
  const [guestSession, setGuestSession] = useState<GuestSession | null>(null);
  const [creatingInvite, setCreatingInvite] = useState(false);
  const [openMenuId, setOpenMenuId] = useState<string | null>(null);
  const [pendingRemove, setPendingRemove] = useState<MeshPeer | null>(null);
  const [removing, setRemoving] = useState(false);
  const [recoverableBackup, setRecoverableBackup] = useState<MeshProfileMetadata | null>(null);
  const [restoringBackup, setRestoringBackup] = useState(false);

  const loadInvites = async () => {
    try {
      const res = await apiJson<{ invites?: MeshInvite[] }>('/api/mesh/invites');
      setInvites(Array.isArray(res.invites) ? res.invites : []);
    } catch {
      // ignore if unreachable
    }
  };

  useEffect(() => {
    loadInvites();
  }, []);

  useEffect(() => {
    const remoteCount = peers.filter((p) => !p.isSelf).length;
    if (!isLoopbackWindowOrigin() || remoteCount > 0) {
      setRecoverableBackup(null);
      return;
    }
    let cancelled = false;
    apiJson<MeshProfilesListResponse>('/api/mesh/profiles', { skipAuthTrigger: true })
      .then((res) => {
        if (cancelled) return;
        const found = findRecoverableMeshBackup(res.profiles, res.currentMeshId || info?.meshId, remoteCount);
        setRecoverableBackup(found);
      })
      .catch(() => {
        if (!cancelled) setRecoverableBackup(null);
      });
    return () => {
      cancelled = true;
    };
  }, [peers, info?.meshId]);

  const handleRestoreMeshBackup = async () => {
    if (!recoverableBackup || restoringBackup) return;
    setRestoringBackup(true);
    try {
      await apiJson(`/api/mesh/profiles/${encodeURIComponent(recoverableBackup.meshId)}/switch`, {
        method: 'POST',
        body: JSON.stringify({ meshName: recoverableBackup.meshName || '' }),
      });
      setRecoverableBackup(null);
      onToast(recoverableBackup.meshName || recoverableBackup.meshId, 'Mesh backup restored', 'ok');
      onRefresh();
    } catch (err) {
      onToast('Restore failed', err instanceof Error ? err.message : 'Unable to restore backup', 'error');
    } finally {
      setRestoringBackup(false);
    }
  };

  useEffect(() => {
    if (!openMenuId) return;
    const closeMenu = () => setOpenMenuId(null);
    window.addEventListener('click', closeMenu);
    return () => window.removeEventListener('click', closeMenu);
  }, [openMenuId]);

  useEffect(() => {
    if (!showGuestModal && (!guestSession || guestSession.state === 'ended' || guestSession.state === 'idle')) {
      return;
    }
    let cancelled = false;
    let inFlight = false;
    const poll = async () => {
      if (cancelled || inFlight) return;
      if (typeof document !== 'undefined' && document.hidden) {
        return;
      }
      inFlight = true;
      try {
        const next = await getGuestSession();
        if (!cancelled) setGuestSession(next);
      } catch {
        // Errors are surfaced explicitly inside GuestAssistModal on user actions.
      } finally {
        inFlight = false;
      }
    };
    const onVisChange = () => {
      if (!document.hidden) {
        void poll();
      }
    };
    const timer = window.setInterval(poll, 3000);
    document.addEventListener('visibilitychange', onVisChange);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisChange);
    };
  }, [showGuestModal, guestSession?.state]);

  const handleCreateInvite = async () => {
    setCreatingInvite(true);
    try {
      const res = await apiJson<{ invite: MeshInvite }>('/api/mesh/invites', {
        method: 'POST',
        body: JSON.stringify({ ttlSeconds: 600, maxUses: 5 }),
      });
      if (res.invite) {
        setInvites((prev) => [res.invite, ...prev]);
        setShowQrModal(true);
      }
    } catch (err) {
      onToast(t('hostsNewInvite'), err instanceof Error ? err.message : 'Failed', 'error');
    } finally {
      setCreatingInvite(false);
    }
  };

  const handleRevokeInvite = async (id: string) => {
    const previous = invites;
    setInvites((prev) => prev.filter((inv) => inv.id !== id));
    try {
      await apiJson(`/api/mesh/invites/${encodeURIComponent(id)}`, { method: 'DELETE' });
    } catch (err) {
      setInvites(previous);
      onToast(t('hostsRevokeInvite'), err instanceof Error ? err.message : 'Failed', 'error');
    }
  };

  const handleConfirmRemovePeer = async () => {
    if (!pendingRemove) return;
    setRemoving(true);
    try {
      await apiJson(`/api/mesh/peers/${encodeURIComponent(pendingRemove.id)}`, {
        method: 'DELETE',
      });
      onToast(t('hostsRemovePeer'), cleanPeerName(pendingRemove.deviceName), 'ok');
      setPendingRemove(null);
      onRefresh();
    } catch (err) {
      onToast(t('hostsRemovePeer'), err instanceof Error ? err.message : 'Failed', 'error');
    } finally {
      setRemoving(false);
    }
  };

  const handleCopy = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      onToast(t('copied'), undefined, 'ok');
    } catch {
      onToast(t('copy'), 'Clipboard unavailable', 'error');
    }
  };

  const missingPerm = hasMissingMacOSPermissions(info?.os, permissions);

  const allPeers = buildVisibleHostPeers(peers, info, t('currentDevice'));
  const activeInvite = invites[0] || null;

  return (
    <div className="workspace-scroll">
      <div className="workspace-container">
        <div className="page-header">
          <div className="page-title-group">
            <h1 className="page-title">{t('hostsTitle')}</h1>
            <p className="page-subtitle">{t('hostsSubtitle')}</p>
          </div>
          <div className="page-actions">
            <button type="button" className="btn" onClick={() => setShowGuestModal(true)}>
              <IconShieldCheck size={15} />
              <span>{guestText('guest_title')}</span>
            </button>
            <button type="button" className="btn" onClick={() => { onRefresh(); loadInvites(); }}>
              <IconRefresh size={15} />
              <span>{t('refresh')}</span>
            </button>
            <button
              type="button"
              className="btn btn-primary"
              onClick={activeInvite ? () => setShowQrModal(true) : handleCreateInvite}
              disabled={creatingInvite}
            >
              <IconQr size={15} />
              <span>{t('hostsNewInvite')}</span>
            </button>
          </div>
        </div>

        {info?.localPebbleDetected && !info?.pebbleLinked && isLoopbackWindowOrigin() && (
          <div className="perm-banner" role="status">
            <div className="perm-banner-info">
              <div className="perm-banner-title">Local Pebble Detected</div>
              <div className="perm-banner-desc">
                Restart with --link-pebble to share Pebble Mesh identity and Vault with your local Pebble daemon.
              </div>
            </div>
          </div>
        )}

        {recoverableBackup && (
          <div className="perm-banner" role="status">
            <div className="perm-banner-info">
              <div className="perm-banner-title">
                Previous Mesh Backup Available ({recoverableBackup.peerCount})
              </div>
              <div className="perm-banner-desc">
                {recoverableBackup.meshName || recoverableBackup.meshId}
              </div>
            </div>
            <div className="page-actions">
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={restoringBackup}
                onClick={handleRestoreMeshBackup}
              >
                {restoringBackup ? t('loading') : 'Restore'}
              </button>
            </div>
          </div>
        )}

        {missingPerm && (
          <div className="perm-banner" role="status">
            <div className="perm-banner-info">
              <div className="perm-banner-title">{t('permBannerTitle')}</div>
              <div className="perm-banner-desc">{t('permBannerDesc')}</div>
            </div>
            <div className="page-actions">
              <span className={`badge ${permissions.screenRecording ? 'badge-ok' : 'badge-danger'}`}>
                {t('permScreenLabel')}: {permissions.screenRecording ? t('permGranted') : t('permDenied')}
              </span>
              <span className={`badge ${permissions.accessibility ? 'badge-ok' : 'badge-warn'}`}>
                {t('permAxLabel')}: {permissions.accessibility ? t('permGranted') : t('permDenied')}
              </span>
              <button type="button" className="btn btn-sm btn-primary" onClick={onRequestPermissions}>
                {t('permRequest')}
              </button>
            </div>
          </div>
        )}

        {allPeers.length === 0 ? (
          <div className="card empty-state">
            <IconDevices size={28} />
            <div className="empty-state-title">{t('hostsEmptyTitle')}</div>
            <div className="empty-state-desc">{t('hostsEmptyDesc')}</div>
          </div>
        ) : (
          <div className="hosts-grid">
            {allPeers.map((peer) => {
              const displayName = cleanPeerName(peer.deviceName, peer.peerId);
              const target = peer.isSelf ? 'local' : peer.desktopTarget || peer.peerId || 'local';
              const isAuthExpired =
                Boolean(unauthorizedTargets[(target || '').toLowerCase()]) ||
                Boolean(unauthorizedTargets[(peer.peerId || '').toLowerCase()]) ||
                Boolean(unauthorizedTargets[(peer.id || '').toLowerCase()]);
              const isOnline = !isAuthExpired && peer.online === true;
              const osText = [formatOSLabel(peer.os), peer.arch].filter(Boolean).join(' · ');

              return (
                <div key={peer.id || peer.peerId} className="host-card">
                  <div className="host-card-top">
                    <div className="host-card-identity">
                      <div className="host-icon-box">
                        <IconMonitor size={18} />
                      </div>
                      <div className="host-name-wrap">
                        <div className="host-name" title={displayName}>
                          {displayName}
                        </div>
                        <div className="host-meta">
                          {isAuthExpired ? `${osText ? `${osText} · ` : ''}Auth Expired` : osText}
                        </div>
                      </div>
                    </div>

                    <div className="page-actions">
                      {peer.isSelf ? (
                        <span className="badge">{t('currentDevice')}</span>
                      ) : (
                        <div className="menu-wrap" onClick={(e) => e.stopPropagation()}>
                          <button
                            type="button"
                            className="btn btn-ghost btn-icon btn-sm"
                            aria-label={t('moreActions')}
                            aria-expanded={openMenuId === peer.id}
                            onClick={() => setOpenMenuId((cur) => (cur === peer.id ? null : peer.id))}
                          >
                            <IconMore size={16} />
                          </button>
                          {openMenuId === peer.id && (
                            <div className="menu-popover" role="menu">
                              <button
                                type="button"
                                className="menu-item menu-item-danger"
                                role="menuitem"
                                onClick={() => {
                                  setOpenMenuId(null);
                                  setPendingRemove(peer);
                                }}
                              >
                                <IconTrash size={14} />
                                <span>{t('hostsRemovePeer')}</span>
                              </button>
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  </div>

                  <div className="host-card-footer">
                    <span className={`badge ${isOnline ? 'badge-ok' : ''}`}>
                      <span className={`status-dot ${isOnline ? 'ok' : ''}`} />
                      <span>{isOnline ? t('online') : t('offline')}</span>
                    </span>

                    <div className="page-actions">
                      <button
                        type="button"
                        className="btn btn-sm"
                        disabled={!isOnline}
                        onClick={() => onOpenTerminal(target, displayName)}
                      >
                        <IconTerminal size={14} />
                        <span>{t('hostsOpenTerminal')}</span>
                      </button>
                      <button
                        type="button"
                        className="btn btn-sm btn-primary"
                        disabled={!isOnline}
                        onClick={() => onConnectPeer(target, displayName, peer.os)}
                      >
                        {t('connect')}
                      </button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Pairing QR Modal */}
      {showQrModal && (
        <div className="modal-backdrop" onClick={() => setShowQrModal(false)}>
          <div
            className="modal-panel"
            style={{ maxWidth: 540 }}
            onClick={(e) => e.stopPropagation()}
            role="dialog"
            aria-modal="true"
            aria-label={t('hostsActiveInvites')}
          >
            <div className="modal-header">
              <h2 className="modal-title">{t('hostsActiveInvites')}</h2>
              <button
                type="button"
                className="btn btn-ghost btn-icon btn-sm"
                aria-label={t('close')}
                onClick={() => setShowQrModal(false)}
              >
                <IconClose size={16} />
              </button>
            </div>

            {activeInvite ? (
              <div className="pairing-panel">
                <div className="qr-frame">
                  <QrCodeSvg value={activeInvite.uri} />
                </div>
                <div className="pairing-details">
                  <p className="page-subtitle">{t('hostsInviteHint')}</p>
                  <div className="uri-box mono">{activeInvite.uri}</div>
                  <div className="page-actions">
                    <span className="badge mono">
                      {t('hostsInviteUses')}: {activeInvite.usedCount}/{activeInvite.maxUses}
                    </span>
                    <span className="badge mono">
                      {t('hostsInviteExpires')}: {formatShortTime(activeInvite.expiresAt)}
                    </span>
                  </div>
                  <div className="page-actions">
                    <button
                      type="button"
                      className="btn btn-primary btn-sm"
                      onClick={() => handleCopy(activeInvite.uri)}
                    >
                      <IconCopy size={14} />
                      <span>{t('hostsCopyUri')}</span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={handleCreateInvite}
                      disabled={creatingInvite}
                    >
                      <IconRefresh size={14} />
                      <span>{t('hostsNewInvite')}</span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-ghost btn-sm"
                      onClick={() => handleRevokeInvite(activeInvite.id)}
                    >
                      {t('hostsRevokeInvite')}
                    </button>
                  </div>
                </div>
              </div>
            ) : (
              <div className="empty-state">
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={handleCreateInvite}
                  disabled={creatingInvite}
                >
                  <IconQr size={15} />
                  <span>{t('hostsNewInvite')}</span>
                </button>
              </div>
            )}
          </div>
        </div>
      )}

      {/* Two-step Confirmation Modal for Removing Paired Device */}
      {pendingRemove && (
        <div className="modal-backdrop" onClick={() => setPendingRemove(null)}>
          <div
            className="modal-panel"
            onClick={(e) => e.stopPropagation()}
            role="dialog"
            aria-modal="true"
            aria-label={t('hostsRemoveConfirmTitle')}
          >
            <div className="modal-header">
              <h2 className="modal-title">{t('hostsRemoveConfirmTitle')}</h2>
              <button
                type="button"
                className="btn btn-ghost btn-icon btn-sm"
                aria-label={t('close')}
                onClick={() => setPendingRemove(null)}
              >
                <IconClose size={16} />
              </button>
            </div>
            <p className="page-subtitle">
              <strong>{cleanPeerName(pendingRemove.deviceName, pendingRemove.peerId)}</strong>
            </p>
            <p className="page-subtitle">{t('hostsRemoveConfirmDesc')}</p>
            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setPendingRemove(null)}>
                {t('cancel')}
              </button>
              <button
                type="button"
                className="btn btn-danger"
                onClick={handleConfirmRemovePeer}
                disabled={removing}
              >
                {t('hostsRemovePeer')}
              </button>
            </div>
          </div>
        </div>
      )}
      <GuestSecurityBar
        session={guestSession}
        onSessionChange={setGuestSession}
        onToast={onToast}
      />

      <GuestAssistModal
        open={showGuestModal}
        session={guestSession}
        t={t}
        onClose={() => setShowGuestModal(false)}
        onSessionChange={setGuestSession}
        onJoined={(res) => onConnectPeer(res.target, res.label, res.os)}
        onToast={onToast}
      />
    </div>
  );
}
