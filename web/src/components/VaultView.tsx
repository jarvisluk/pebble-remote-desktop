import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import type { MessageKey } from '../i18n/messages';
import { apiJson } from '../lib/api';
import type { TOTPResponse, VaultItemDTO, VaultRevealedResponse } from '../types/api';
import {
  IconCheck,
  IconClose,
  IconCopy,
  IconEye,
  IconMore,
  IconPlus,
  IconSearch,
  IconTrash,
  IconVault,
} from './Icons';

interface VaultViewProps {
  t: (k: MessageKey) => string;
  refreshSignal: number;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
}

interface EditorState {
  id?: string;
  kind: string;
  title: string;
  username: string;
  password: string;
  url: string;
  hosts: string;
  totpSecret: string;
  note: string;
}

const emptyEditor = (): EditorState => ({
  kind: 'website_login',
  title: '',
  username: '',
  password: '',
  url: '',
  hosts: '',
  totpSecret: '',
  note: '',
});

export function VaultView({ t, refreshSignal, onToast }: VaultViewProps) {
  const [items, setItems] = useState<VaultItemDTO[]>([]);
  const [query, setQuery] = useState('');
  const [kindFilter, setKindFilter] = useState('');
  const [selectedId, setSelectedId] = useState<string>('');
  const [revealed, setRevealed] = useState<{ itemId: string; password?: string; note?: string } | null>(null);
  const [totp, setTotp] = useState<{ itemId: string; code: string; remainingSec: number; period: number } | null>(null);
  const [openMenu, setOpenMenu] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<VaultItemDTO | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [editor, setEditor] = useState<EditorState | null>(null);
  const [saving, setSaving] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const copyTimerRef = useRef<number | null>(null);
  const clipClearTimerRef = useRef<number | null>(null);
  const clipboardClearSecRef = useRef<number>(60);

  const loadItems = useCallback(async () => {
    try {
      const params = new URLSearchParams();
      if (kindFilter) params.set('kind', kindFilter);
      if (query.trim()) params.set('q', query.trim());
      const qs = params.toString() ? `?${params.toString()}` : '';
      const res = await apiJson<{ items?: VaultItemDTO[] }>(`/api/vault/items${qs}`);
      const list = Array.isArray(res.items) ? res.items : [];
      setItems(list);
      setSelectedId((cur) => {
        if (cur && list.some((it) => it.id === cur)) return cur;
        return list[0]?.id || '';
      });
    } catch {
      // keep existing items on transient error
    }
  }, [kindFilter, query]);

  useEffect(() => {
    loadItems();
  }, [loadItems, refreshSignal]);

  useEffect(() => {
    const close = () => setOpenMenu(false);
    window.addEventListener('click', close);
    return () => window.removeEventListener('click', close);
  }, []);

  const selectedItem = items.find((it) => it.id === selectedId) || null;

  // Reset revealed state when selection changes
  useEffect(() => {
    setRevealed(null);
    setTotp(null);
    setCopiedKey(null);
  }, [selectedId]);

  useEffect(() => {
    let active = true;
    apiJson<{ clipboardClearSeconds?: number }>('/api/settings')
      .then((s) => {
        if (active && typeof s.clipboardClearSeconds === 'number' && s.clipboardClearSeconds >= 0) {
          clipboardClearSecRef.current = s.clipboardClearSeconds;
        }
      })
      .catch(() => {});
    return () => {
      active = false;
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
      if (clipClearTimerRef.current !== null) {
        window.clearTimeout(clipClearTimerRef.current);
      }
    };
  }, []);

  // Fetch & tick TOTP for selected item
  const fetchTotp = useCallback(async (itemId: string) => {
    try {
      const res = await apiJson<TOTPResponse>(`/api/vault/items/${encodeURIComponent(itemId)}/totp`);
      setTotp({
        itemId,
        code: res.code,
        remainingSec: res.remainingSec,
        period: res.period || 30,
      });
    } catch {
      setTotp(null);
    }
  }, []);

  useEffect(() => {
    if (!selectedItem?.hasTotp) {
      setTotp(null);
      return;
    }
    fetchTotp(selectedItem.id);
    const timer = window.setInterval(() => {
      if (document.hidden) return;
      setTotp((cur) => {
        if (!cur || cur.itemId !== selectedItem.id) return cur;
        if (cur.remainingSec <= 1) {
          fetchTotp(selectedItem.id);
          return { ...cur, remainingSec: cur.period };
        }
        return { ...cur, remainingSec: cur.remainingSec - 1 };
      });
    }, 1000);
    const onVisChange = () => {
      if (!document.hidden) {
        fetchTotp(selectedItem.id);
      }
    };
    document.addEventListener('visibilitychange', onVisChange);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisChange);
    };
  }, [fetchTotp, selectedItem?.hasTotp, selectedItem?.id]);

  const handleReveal = async (item: VaultItemDTO) => {
    if (revealed?.itemId === item.id) {
      setRevealed(null);
      return;
    }
    try {
      const res = await apiJson<VaultRevealedResponse>(
        `/api/vault/items/${encodeURIComponent(item.id)}/reveal`,
        { method: 'POST' }
      );
      setRevealed({
        itemId: item.id,
        password: res.secret?.password ?? res.password ?? '',
        note: res.secret?.note ?? res.note ?? '',
      });
    } catch (err) {
      onToast(t('vaultReveal'), err instanceof Error ? err.message : 'Failed', 'error');
    }
  };

  const handleCopy = async (text: string, label: string, key: string) => {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      setCopiedKey(key);
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
      copyTimerRef.current = window.setTimeout(() => {
        setCopiedKey((cur) => (cur === key ? null : cur));
        copyTimerRef.current = null;
      }, 1600);
      // Auto-clear clipboard after clipboardClearSeconds for sensitive credential fields.
      if (key === 'password' || key === 'totp') {
        const clearSec = clipboardClearSecRef.current;
        if (clipClearTimerRef.current !== null) {
          window.clearTimeout(clipClearTimerRef.current);
          clipClearTimerRef.current = null;
        }
        if (clearSec > 0) {
          const copiedSnapshot = text;
          clipClearTimerRef.current = window.setTimeout(async () => {
            clipClearTimerRef.current = null;
            try {
              const current = await navigator.clipboard.readText().catch(() => copiedSnapshot);
              if (current === copiedSnapshot) {
                await navigator.clipboard.writeText('');
              }
            } catch {
              // ignore clipboard permission errors when tab is backgrounded
            }
          }, clearSec * 1000);
        }
      }
      onToast(t('copied'), label, 'ok');
    } catch {
      onToast(t('copy'), 'Clipboard unavailable', 'error');
    }
  };

  const handleSaveEditor = async (e: FormEvent) => {
    e.preventDefault();
    if (!editor || !editor.title.trim()) return;
    setSaving(true);
    try {
      const payload: Record<string, unknown> = {
        kind: editor.kind,
        title: editor.title.trim(),
        username: editor.username.trim(),
        url: editor.url.trim(),
        hosts: editor.hosts
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
      };
      if (editor.password) payload.password = editor.password;
      if (editor.totpSecret.trim()) payload.totpSecret = editor.totpSecret.trim();
      if (editor.note.trim()) payload.note = editor.note.trim();

      if (editor.id) {
        await apiJson(`/api/vault/items/${encodeURIComponent(editor.id)}`, {
          method: 'PUT',
          body: JSON.stringify(payload),
        });
      } else {
        const created = await apiJson<VaultItemDTO>('/api/vault/items', {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        if (created?.id) setSelectedId(created.id);
      }
      setEditor(null);
      onToast(t('save'), editor.title.trim(), 'ok');
      await loadItems();
    } catch (err) {
      onToast(t('save'), err instanceof Error ? err.message : 'Failed', 'error');
    } finally {
      setSaving(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!pendingDelete) return;
    setDeleting(true);
    try {
      await apiJson(`/api/vault/items/${encodeURIComponent(pendingDelete.id)}`, {
        method: 'DELETE',
      });
      onToast(t('delete'), pendingDelete.title, 'ok');
      setPendingDelete(null);
      await loadItems();
    } catch (err) {
      onToast(t('delete'), err instanceof Error ? err.message : 'Failed', 'error');
    } finally {
      setDeleting(false);
    }
  };

  const kindBadgeLabel = (kind: string) => {
    if (kind === 'website_login') return t('vaultFilterWebsite');
    if (kind === 'ssh_key') return t('vaultFilterSsh');
    if (kind === 'system_key') return t('vaultFilterSystem');
    return kind;
  };

  return (
    <div className="workspace-scroll">
      <div className="workspace-container">
        <div className="page-header">
          <div className="page-title-group">
            <h1 className="page-title">{t('vaultTitle')}</h1>
            <p className="page-subtitle">{t('vaultSubtitle')}</p>
          </div>
          <div className="page-actions">
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => setEditor(emptyEditor())}
            >
              <IconPlus size={15} />
              <span>{t('vaultAdd')}</span>
            </button>
          </div>
        </div>

        <div className="vault-toolbar">
          <div className="vault-search-wrap">
            <IconSearch size={15} />
            <input
              type="search"
              className="input vault-search-input"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('vaultSearchPlaceholder')}
            />
          </div>

          <div className="vault-filters" role="group" aria-label="Vault category">
            {[
              { id: '', label: t('vaultFilterAll') },
              { id: 'website_login', label: t('vaultFilterWebsite') },
              { id: 'ssh_key', label: t('vaultFilterSsh') },
              { id: 'system_key', label: t('vaultFilterSystem') },
            ].map((f) => (
              <button
                key={f.id || 'all'}
                type="button"
                className="filter-pill"
                aria-pressed={kindFilter === f.id}
                onClick={() => setKindFilter(f.id)}
              >
                {f.label}
              </button>
            ))}
          </div>
        </div>

        {items.length === 0 ? (
          <div className="card empty-state">
            <IconVault size={28} />
            <div className="empty-state-title">{t('vaultEmptyTitle')}</div>
            <div className="empty-state-desc">{t('vaultEmptyDesc')}</div>
          </div>
        ) : (
          <div className="vault-layout">
            {/* Master list */}
            <div className="vault-list" role="listbox" aria-label={t('vaultTitle')}>
              {items.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  role="option"
                  aria-selected={selectedId === item.id}
                  className="vault-row"
                  onClick={() => setSelectedId(item.id)}
                >
                  <div className="vault-row-main">
                    <span className="vault-row-title">{item.title}</span>
                    <span className="vault-row-sub">
                      {item.username || item.url || kindBadgeLabel(item.kind)}
                    </span>
                  </div>
                  <span className="badge">{kindBadgeLabel(item.kind)}</span>
                </button>
              ))}
            </div>

            {/* Detail panel */}
            {selectedItem ? (
              <div className="vault-detail">
                <div className="vault-detail-header">
                  <div>
                    <h2 className="modal-title">{selectedItem.title}</h2>
                    <span className="badge" style={{ marginTop: 6 }}>
                      {kindBadgeLabel(selectedItem.kind)}
                    </span>
                  </div>

                  {/* Secondary actions menu (...) — destructive Delete lives strictly here */}
                  <div className="menu-wrap" onClick={(e) => e.stopPropagation()}>
                    <button
                      type="button"
                      className="btn btn-ghost btn-icon btn-sm"
                      aria-label={t('moreActions')}
                      aria-expanded={openMenu}
                      onClick={() => setOpenMenu((v) => !v)}
                    >
                      <IconMore size={16} />
                    </button>
                    {openMenu && (
                      <div className="menu-popover" role="menu">
                        <button
                          type="button"
                          className="menu-item"
                          role="menuitem"
                          onClick={() => {
                            setOpenMenu(false);
                            setEditor({
                              id: selectedItem.id,
                              kind: selectedItem.kind,
                              title: selectedItem.title,
                              username: selectedItem.username || '',
                              password: '',
                              url: selectedItem.url || '',
                              hosts: (selectedItem.hosts || []).join(', '),
                              totpSecret: '',
                              note: selectedItem.note || '',
                            });
                          }}
                        >
                          <span>{t('edit')}</span>
                        </button>
                        <button
                          type="button"
                          className="menu-item menu-item-danger"
                          role="menuitem"
                          onClick={() => {
                            setOpenMenu(false);
                            setPendingDelete(selectedItem);
                          }}
                        >
                          <IconTrash size={14} />
                          <span>{t('delete')}</span>
                        </button>
                      </div>
                    )}
                  </div>
                </div>

                <div className="vault-kv-list">
                  {selectedItem.username && (
                    <div className="vault-kv-row">
                      <div className="vault-kv-info">
                        <span className="vault-kv-label">{t('vaultUsername')}</span>
                        <span className="vault-kv-value mono">{selectedItem.username}</span>
                      </div>
                      <button
                        type="button"
                        className={copiedKey === 'username' ? 'btn btn-sm btn-copied' : 'btn btn-sm'}
                        onClick={() => handleCopy(selectedItem.username, t('vaultUsername'), 'username')}
                      >
                        {copiedKey === 'username' ? <IconCheck size={14} /> : <IconCopy size={14} />}
                        <span>{copiedKey === 'username' ? t('copied') : t('copy')}</span>
                      </button>
                    </div>
                  )}

                  <div className="vault-kv-row">
                    <div className="vault-kv-info">
                      <span className="vault-kv-label">{t('vaultPassword')}</span>
                      <span className="vault-kv-value mono">
                        {revealed?.itemId === selectedItem.id
                          ? revealed.password || '—'
                          : '••••••••••••'}
                      </span>
                    </div>
                    <div className="page-actions">
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() => handleReveal(selectedItem)}
                      >
                        <IconEye size={14} />
                        <span>{revealed?.itemId === selectedItem.id ? t('vaultHide') : t('vaultReveal')}</span>
                      </button>
                      {revealed?.itemId === selectedItem.id && revealed.password && (
                        <button
                          type="button"
                          className={copiedKey === 'password' ? 'btn btn-sm btn-copied' : 'btn btn-sm'}
                          aria-label={copiedKey === 'password' ? t('copied') : t('copy')}
                          onClick={() => handleCopy(revealed.password || '', t('vaultPassword'), 'password')}
                        >
                          {copiedKey === 'password' ? <IconCheck size={14} /> : <IconCopy size={14} />}
                        </button>
                      )}
                    </div>
                  </div>

                  {selectedItem.hasTotp && totp && totp.itemId === selectedItem.id && (
                    <div className="vault-kv-row" style={{ flexDirection: 'column', alignItems: 'stretch' }}>
                      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
                        <div className="vault-kv-info">
                          <span className="vault-kv-label">
                            {t('vaultTotp')} · {totp.remainingSec}s
                          </span>
                          <span className="totp-code mono">
                            {totp.code.length === 6
                              ? `${totp.code.slice(0, 3)} ${totp.code.slice(3)}`
                              : totp.code}
                          </span>
                        </div>
                        <button
                          type="button"
                          className={copiedKey === 'totp' ? 'btn btn-sm btn-copied' : 'btn btn-sm'}
                          onClick={() => handleCopy(totp.code, t('vaultTotp'), 'totp')}
                        >
                          {copiedKey === 'totp' ? <IconCheck size={14} /> : <IconCopy size={14} />}
                          <span>{copiedKey === 'totp' ? t('copied') : t('copy')}</span>
                        </button>
                      </div>
                      <div className="totp-bar-track">
                        <div
                          className="totp-bar-fill"
                          style={{ width: `${Math.max(0, Math.min(100, (totp.remainingSec / totp.period) * 100))}%` }}
                        />
                      </div>
                    </div>
                  )}

                  {selectedItem.url && (
                    <div className="vault-kv-row">
                      <div className="vault-kv-info">
                        <span className="vault-kv-label">{t('vaultUrl')}</span>
                        <span className="vault-kv-value mono">{selectedItem.url}</span>
                      </div>
                      <button
                        type="button"
                        className={copiedKey === 'url' ? 'btn btn-sm btn-copied' : 'btn btn-sm'}
                        aria-label={copiedKey === 'url' ? t('copied') : t('copy')}
                        onClick={() => handleCopy(selectedItem.url, t('vaultUrl'), 'url')}
                      >
                        {copiedKey === 'url' ? <IconCheck size={14} /> : <IconCopy size={14} />}
                      </button>
                    </div>
                  )}

                  {selectedItem.hosts?.length > 0 && (
                    <div className="vault-kv-row">
                      <div className="vault-kv-info">
                        <span className="vault-kv-label">{t('vaultHosts')}</span>
                        <span className="vault-kv-value mono">{selectedItem.hosts.join(', ')}</span>
                      </div>
                    </div>
                  )}

                  {revealed?.itemId === selectedItem.id && revealed.note && (
                    <div className="vault-kv-row">
                      <div className="vault-kv-info">
                        <span className="vault-kv-label">{t('vaultNote')}</span>
                        <span className="vault-kv-value">{revealed.note}</span>
                      </div>
                    </div>
                  )}
                </div>
              </div>
            ) : (
              <div className="card empty-state">
                <p className="empty-state-desc">{t('vaultSelectHint')}</p>
              </div>
            )}
          </div>
        )}
      </div>

      {/* Add / Edit Modal */}
      {editor && (
        <div className="modal-backdrop" onClick={() => setEditor(null)}>
          <form
            className="modal-panel"
            onClick={(e) => e.stopPropagation()}
            onSubmit={handleSaveEditor}
            role="dialog"
            aria-modal="true"
            aria-label={editor.id ? t('vaultEditTitle') : t('vaultCreateTitle')}
          >
            <div className="modal-header">
              <h2 className="modal-title">{editor.id ? t('vaultEditTitle') : t('vaultCreateTitle')}</h2>
              <button
                type="button"
                className="btn btn-ghost btn-icon btn-sm"
                aria-label={t('close')}
                onClick={() => setEditor(null)}
              >
                <IconClose size={16} />
              </button>
            </div>

            <label className="field">
              <span className="field-label">{t('vaultFieldKind')}</span>
              <select
                className="select"
                value={editor.kind}
                onChange={(e) => setEditor({ ...editor, kind: e.target.value })}
              >
                <option value="website_login">{t('vaultFilterWebsite')}</option>
                <option value="ssh_key">{t('vaultFilterSsh')}</option>
                <option value="system_key">{t('vaultFilterSystem')}</option>
              </select>
            </label>

            <label className="field">
              <span className="field-label">{t('vaultFieldTitle')}</span>
              <input
                type="text"
                className="input"
                required
                value={editor.title}
                onChange={(e) => setEditor({ ...editor, title: e.target.value })}
              />
            </label>

            <label className="field">
              <span className="field-label">{t('vaultFieldUsername')}</span>
              <input
                type="text"
                className="input"
                value={editor.username}
                onChange={(e) => setEditor({ ...editor, username: e.target.value })}
              />
            </label>

            <label className="field">
              <span className="field-label">{t('vaultFieldPassword')}</span>
              <input
                type="password"
                className="input mono"
                value={editor.password}
                onChange={(e) => setEditor({ ...editor, password: e.target.value })}
              />
            </label>

            <label className="field">
              <span className="field-label">{t('vaultFieldUrl')}</span>
              <input
                type="text"
                className="input mono"
                value={editor.url}
                onChange={(e) => setEditor({ ...editor, url: e.target.value })}
              />
            </label>

            <label className="field">
              <span className="field-label">{t('vaultFieldHosts')}</span>
              <input
                type="text"
                className="input mono"
                value={editor.hosts}
                onChange={(e) => setEditor({ ...editor, hosts: e.target.value })}
              />
            </label>

            <label className="field">
              <span className="field-label">{t('vaultFieldTotp')}</span>
              <input
                type="text"
                className="input mono"
                value={editor.totpSecret}
                onChange={(e) => setEditor({ ...editor, totpSecret: e.target.value })}
              />
            </label>

            <label className="field">
              <span className="field-label">{t('vaultFieldNote')}</span>
              <textarea
                className="textarea"
                rows={2}
                value={editor.note}
                onChange={(e) => setEditor({ ...editor, note: e.target.value })}
              />
            </label>

            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setEditor(null)}>
                {t('cancel')}
              </button>
              <button type="submit" className="btn btn-primary" disabled={saving}>
                {t('save')}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Two-step Delete Confirmation Modal */}
      {pendingDelete && (
        <div className="modal-backdrop" onClick={() => setPendingDelete(null)}>
          <div
            className="modal-panel"
            onClick={(e) => e.stopPropagation()}
            role="dialog"
            aria-modal="true"
            aria-label={t('vaultDeleteTitle')}
          >
            <div className="modal-header">
              <h2 className="modal-title">{t('vaultDeleteTitle')}</h2>
              <button
                type="button"
                className="btn btn-ghost btn-icon btn-sm"
                aria-label={t('close')}
                onClick={() => setPendingDelete(null)}
              >
                <IconClose size={16} />
              </button>
            </div>
            <p className="page-subtitle">
              <strong>{pendingDelete.title}</strong>
            </p>
            <p className="page-subtitle">{t('vaultDeleteDesc')}</p>
            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setPendingDelete(null)}>
                {t('cancel')}
              </button>
              <button
                type="button"
                className="btn btn-danger"
                onClick={handleConfirmDelete}
                disabled={deleting}
              >
                {t('delete')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
