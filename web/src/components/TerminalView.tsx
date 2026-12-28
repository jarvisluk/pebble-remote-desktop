import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { FitAddon } from '@xterm/addon-fit';
import { Terminal } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';
import type { MessageKey } from '../i18n/messages';
import { apiJson, getSessionToken } from '../lib/api';
import { decodeBase64Bytes, TerminalWriteBatcher } from '../lib/terminalWriteBatcher';
import { useSoftKeyboard } from '../hooks/useSoftKeyboard';
import { shouldShowTouchAccessoryBar } from '../lib/softKeyboard';
import type { TerminalSessionInfo, TerminalTarget } from '../types/api';
import { IconClose, IconCopy, IconPlus, IconRefresh, IconTerminal } from './Icons';

export interface TerminalLaunchRequest {
  seq: number;
  target: string;
  label?: string;
}

interface TerminalViewProps {
  t: (key: MessageKey) => string;
  active: boolean;
  launchRequest?: TerminalLaunchRequest | null;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
}

type ConnState = 'connecting' | 'connected' | 'exited' | 'error';

const PEBBLE_DARK_THEME = {
  background: '#171717',
  foreground: '#ECEAE5',
  cursor: '#ECEAE5',
  cursorAccent: '#171717',
  selectionBackground: 'rgba(236, 234, 229, 0.22)',
  black: '#1F1F1F',
  red: '#E06C75',
  green: '#8FBF7F',
  yellow: '#D9A760',
  blue: '#6EA8DC',
  magenta: '#B88AD6',
  cyan: '#6BC2C2',
  white: '#DFDCD6',
  brightBlack: '#66635E',
  brightRed: '#EE828A',
  brightGreen: '#A7D399',
  brightYellow: '#E8BD7C',
  brightBlue: '#8BBDF0',
  brightMagenta: '#CCA2E8',
  brightCyan: '#88D8D8',
  brightWhite: '#F7F5F0',
};

const PEBBLE_LIGHT_THEME = {
  background: '#F8F7F4',
  foreground: '#1C1B18',
  cursor: '#1C1B18',
  cursorAccent: '#F8F7F4',
  selectionBackground: 'rgba(28, 27, 24, 0.16)',
  black: '#1C1B18',
  red: '#B83C3C',
  green: '#2D7A47',
  yellow: '#9A6700',
  blue: '#2563A6',
  magenta: '#7A3E9D',
  cyan: '#1E7A7A',
  white: '#D8D4CC',
  brightBlack: '#6F6C66',
  brightRed: '#D14B4B',
  brightGreen: '#399156',
  brightYellow: '#B57B00',
  brightBlue: '#3278C4',
  brightMagenta: '#9050B5',
  brightCyan: '#289494',
  brightWhite: '#FFFFFF',
};

function resolveDarkMode(): boolean {
  if (typeof document === 'undefined') return true;
  const attr = document.documentElement.getAttribute('data-theme');
  if (attr === 'dark') return true;
  if (attr === 'light') return false;
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? true;
}

function buildTerminalWSUrl(termId: string): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const token = getSessionToken();
  const q = token ? `?token=${encodeURIComponent(token)}` : '';
  return `${proto}//${window.location.host}/api/terminals/${encodeURIComponent(termId)}/ws${q}`;
}

interface SessionPaneHandle {
  sendInput: (data: string) => void;
  clear: () => void;
  copySelection: () => Promise<boolean>;
  reconnect: () => void;
  focus: () => void;
  blur: () => void;
}

interface SessionPaneProps {
  session: TerminalSessionInfo;
  visible: boolean;
  ctrlArmed: boolean;
  onConsumeCtrl: () => void;
  onFocusChange: (id: string, focused: boolean) => void;
  onStatusChange: (id: string, state: ConnState, exitCode?: number) => void;
  registerHandle: (id: string, handle: SessionPaneHandle | null) => void;
}

function TerminalSessionPane({
  session,
  visible,
  ctrlArmed,
  onConsumeCtrl,
  onFocusChange,
  onStatusChange,
  registerHandle,
}: SessionPaneProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const ctrlArmedRef = useRef(ctrlArmed);
  const onConsumeCtrlRef = useRef(onConsumeCtrl);
  const onFocusChangeRef = useRef(onFocusChange);
  const onStatusChangeRef = useRef(onStatusChange);
  const reconnectEpochRef = useRef(0);
  const [reconnectSeq, setReconnectSeq] = useState(0);

  ctrlArmedRef.current = ctrlArmed;
  onConsumeCtrlRef.current = onConsumeCtrl;
  onFocusChangeRef.current = onFocusChange;
  onStatusChangeRef.current = onStatusChange;

  const sendJSON = useCallback((payload: Record<string, unknown>) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(payload));
    }
  }, []);

  // Mount xterm.js instance once per session ID.
  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const term = new Terminal({
      cursorBlink: true,
      fontSize: 13,
      lineHeight: 1.25,
      fontFamily: '"JetBrains Mono", "SF Mono", Menlo, Monaco, Consolas, monospace',
      scrollback: 5000,
      theme: resolveDarkMode() ? PEBBLE_DARK_THEME : PEBBLE_LIGHT_THEME,
      allowProposedApi: false,
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    termRef.current = term;
    fitRef.current = fit;

    const applyTheme = () => {
      term.options.theme = resolveDarkMode() ? PEBBLE_DARK_THEME : PEBBLE_LIGHT_THEME;
    };
    const mo = new MutationObserver(applyTheme);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });

    const dataSub = term.onData((raw) => {
      let data = raw;
      if (ctrlArmedRef.current && raw.length === 1) {
        const ch = raw.toUpperCase().charCodeAt(0);
        if (ch >= 64 && ch <= 95) {
          data = String.fromCharCode(ch - 64);
          onConsumeCtrlRef.current();
        }
      }
      sendJSON({ type: 'input', data });
    });

    const resizeSub = term.onResize(({ cols, rows }) => {
      sendJSON({ type: 'resize', cols, rows });
    });

    const ro = new ResizeObserver(() => {
      try {
        fit.fit();
      } catch {
        // ignore when hidden
      }
    });
    ro.observe(el);

    const onTermFocus = () => onFocusChangeRef.current(session.id, true);
    const onTermBlur = () => onFocusChangeRef.current(session.id, false);
    const termTextarea = term.textarea ?? el.querySelector('textarea');
    termTextarea?.addEventListener('focus', onTermFocus);
    termTextarea?.addEventListener('blur', onTermBlur);

    registerHandle(session.id, {
      sendInput: (data: string) => {
        sendJSON({ type: 'input', data });
        term.focus();
      },
      clear: () => {
        term.clear();
        sendJSON({ type: 'clear' });
        term.focus();
      },
      copySelection: async () => {
        const sel = term.getSelection();
        if (!sel) return false;
        await navigator.clipboard.writeText(sel);
        return true;
      },
      reconnect: () => {
        reconnectEpochRef.current += 1;
        setReconnectSeq(reconnectEpochRef.current);
      },
      focus: () => {
        try {
          fit.fit();
        } catch {
          // ignore
        }
        term.focus();
      },
      blur: () => {
        term.blur();
      },
    });

    return () => {
      termTextarea?.removeEventListener('focus', onTermFocus);
      termTextarea?.removeEventListener('blur', onTermBlur);
      onFocusChangeRef.current(session.id, false);
      registerHandle(session.id, null);
      mo.disconnect();
      ro.disconnect();
      dataSub.dispose();
      resizeSub.dispose();
      term.dispose();
      termRef.current = null;
      fitRef.current = null;
    };
  }, [registerHandle, sendJSON, session.id]);

  // Connect WebSocket stream for this session.
  useEffect(() => {
    const term = termRef.current;
    if (!term) return;

    const batcher = new TerminalWriteBatcher((chunk) => {
      term.write(chunk);
    });

    onStatusChangeRef.current(session.id, 'connecting');
    const ws = new WebSocket(buildTerminalWSUrl(session.id));
    wsRef.current = ws;
    let closedByCleanup = false;
    let sawExit = false;

    ws.onopen = () => {
      onStatusChangeRef.current(session.id, 'connected');
      try {
        fitRef.current?.fit();
      } catch {
        // ignore
      }
      if (term.cols > 0 && term.rows > 0) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    };

    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(String(ev.data)) as { type?: string; data?: string; exitCode?: number };
        if (msg.type === 'output' && msg.data) {
          batcher.enqueue(decodeBase64Bytes(msg.data));
        } else if (msg.type === 'exit') {
          sawExit = true;
          onStatusChangeRef.current(session.id, 'exited', msg.exitCode);
        }
      } catch {
        // ignore malformed frames
      }
    };

    ws.onerror = () => {
      if (!closedByCleanup && !sawExit) {
        onStatusChangeRef.current(session.id, 'error');
      }
    };

    ws.onclose = () => {
      if (!closedByCleanup && !sawExit) {
        onStatusChangeRef.current(session.id, 'error');
      }
    };

    return () => {
      closedByCleanup = true;
      batcher.dispose();
      wsRef.current = null;
      if (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING) {
        ws.close();
      }
    };
  }, [session.id, reconnectSeq]);

  // Fit & focus whenever this tab becomes visible.
  useEffect(() => {
    if (!visible) return;
    const id = window.requestAnimationFrame(() => {
      try {
        fitRef.current?.fit();
        const term = termRef.current;
        if (term && term.cols > 0 && term.rows > 0) {
          sendJSON({ type: 'resize', cols: term.cols, rows: term.rows });
        }
        term?.focus();
      } catch {
        // ignore
      }
    });
    return () => window.cancelAnimationFrame(id);
  }, [visible, sendJSON]);

  return (
    <div
      ref={containerRef}
      className="terminal-canvas-host"
      style={{ display: visible ? 'block' : 'none' }}
    />
  );
}

export function TerminalView({ t, active, launchRequest, onToast }: TerminalViewProps) {
  const [targets, setTargets] = useState<TerminalTarget[]>([]);
  const [selectedTarget, setSelectedTarget] = useState<string>('local');
  const [sessions, setSessions] = useState<TerminalSessionInfo[]>([]);
  const [activeId, setActiveId] = useState<string>('');
  const [statusMap, setStatusMap] = useState<Record<string, { state: ConnState; exitCode?: number }>>({});
  const [creating, setCreating] = useState(false);
  const [ctrlArmed, setCtrlArmed] = useState(false);
  const [focusedSessionId, setFocusedSessionId] = useState<string>('');
  const softKeyboard = useSoftKeyboard();

  const handlesRef = useRef<Map<string, SessionPaneHandle>>(new Map());
  const handledLaunchSeqRef = useRef<number>(0);

  const handleFocusChange = useCallback((id: string, focused: boolean) => {
    setFocusedSessionId((prev) => {
      if (focused) return id;
      return prev === id ? '' : prev;
    });
  }, []);

  const registerHandle = useCallback((id: string, handle: SessionPaneHandle | null) => {
    if (handle) {
      handlesRef.current.set(id, handle);
    } else {
      handlesRef.current.delete(id);
    }
  }, []);

  const handleStatusChange = useCallback((id: string, state: ConnState, exitCode?: number) => {
    setStatusMap((prev) => ({ ...prev, [id]: { state, exitCode } }));
  }, []);

  const loadTargetsAndSessions = useCallback(async () => {
    try {
      const [tRes, sRes] = await Promise.all([
        apiJson<{ targets?: TerminalTarget[] }>('/api/terminal/targets'),
        apiJson<{ terminals?: TerminalSessionInfo[] }>('/api/terminals'),
      ]);
      const nextTargets = tRes.targets || [];
      setTargets(nextTargets);
      setSelectedTarget((prev) => {
        if (prev && nextTargets.some((item) => item.id === prev)) return prev;
        return nextTargets[0]?.id || 'local';
      });
      const nextSessions = sRes.terminals || [];
      setSessions(nextSessions);
      setActiveId((prev) => {
        if (prev && nextSessions.some((item) => item.id === prev)) return prev;
        return nextSessions[0]?.id || '';
      });
    } catch {
      // handled gracefully by UI state
    }
  }, []);

  useEffect(() => {
    if (active) {
      void loadTargetsAndSessions();
    } else {
      setCtrlArmed(false);
      setFocusedSessionId('');
      handlesRef.current.forEach((handle) => handle.blur());
    }
  }, [active, loadTargetsAndSessions]);

  useEffect(() => {
    if (!softKeyboard.pageVisible || !softKeyboard.windowFocused || !softKeyboard.open) {
      setCtrlArmed(false);
    }
    if (!softKeyboard.pageVisible || !softKeyboard.windowFocused) {
      setFocusedSessionId('');
      handlesRef.current.forEach((handle) => handle.blur());
    }
  }, [softKeyboard.pageVisible, softKeyboard.windowFocused, softKeyboard.open]);

  const showAccessoryKeybar = shouldShowTouchAccessoryBar({
    isCoarsePointer: softKeyboard.isCoarsePointer,
    isActive: active && sessions.length > 0,
    isPageVisible: softKeyboard.pageVisible,
    isSoftKeyboardOpen: softKeyboard.open,
    isInputFocused: focusedSessionId !== '' && focusedSessionId === activeId,
  });
  const softKbdStyle = useMemo(
    () => ({ '--soft-kbd-offset': `${softKeyboard.offsetBottom}px` }) as React.CSSProperties,
    [softKeyboard.offsetBottom]
  );

  const openNewTerminal = useCallback(
    async (targetOverride?: string, targetLabelOverride?: string) => {
      const targetId = (targetOverride || selectedTarget || 'local').trim();
      const matched = targets.find((item) => item.id === targetId);
      const targetName = targetLabelOverride || matched?.name || targetId;
      setCreating(true);
      try {
        const created = await apiJson<TerminalSessionInfo>('/api/terminals', {
          method: 'POST',
          body: JSON.stringify({
            target: targetId,
            targetName,
            cols: 120,
            rows: 36,
          }),
        });
        setSessions((prev) => {
          if (prev.some((s) => s.id === created.id)) return prev;
          return [...prev, created];
        });
        setActiveId(created.id);
        setSelectedTarget(targetId);
      } catch (err) {
        onToast(
          t('terminalOpenFailed'),
          err instanceof Error ? err.message : undefined,
          'error'
        );
      } finally {
        setCreating(false);
      }
    },
    [onToast, selectedTarget, t, targets]
  );

  // Auto-open a terminal tab when launched from a specific host card.
  useEffect(() => {
    if (!active || !launchRequest || launchRequest.seq <= handledLaunchSeqRef.current) {
      return;
    }
    handledLaunchSeqRef.current = launchRequest.seq;
    void openNewTerminal(launchRequest.target, launchRequest.label);
  }, [active, launchRequest, openNewTerminal]);

  const closeTerminalTab = useCallback(
    async (termId: string) => {
      setSessions((prev) => {
        const next = prev.filter((item) => item.id !== termId);
        setActiveId((cur) => (cur === termId ? next[next.length - 1]?.id || '' : cur));
        return next;
      });
      try {
        await apiJson(`/api/terminals/${encodeURIComponent(termId)}`, { method: 'DELETE' });
      } catch {
        // ignore if already exited/closed
      }
    },
    []
  );

  const activeHandle = activeId ? handlesRef.current.get(activeId) : undefined;
  const activeSession = sessions.find((s) => s.id === activeId) || null;
  const activeConn = activeId ? statusMap[activeId] : undefined;

  const sendKey = (seq: string) => {
    activeHandle?.sendInput(seq);
  };

  const handlePaste = async () => {
    try {
      const text = await navigator.clipboard.readText();
      if (text) activeHandle?.sendInput(text);
    } catch {
      onToast(t('terminalPaste'), undefined, 'error');
    }
  };

  const handleCopy = async () => {
    try {
      const copied = await activeHandle?.copySelection();
      if (copied) onToast(t('copied'), undefined, 'ok');
    } catch {
      onToast(t('copy'), undefined, 'error');
    }
  };

  return (
    <div className="terminal-workspace" style={{ display: active ? 'flex' : 'none' }}>
      {/* Top toolbar: target machine selector + new tab + actions */}
      <div className="terminal-header">
        <div className="terminal-header-left">
          <div className="terminal-target-picker">
            <IconTerminal size={15} />
            <select
              aria-label={t('terminalSelectMachine')}
              className="input terminal-target-select"
              value={selectedTarget}
              onChange={(e) => setSelectedTarget(e.target.value)}
            >
              {targets.length === 0 ? (
                <option value="local">{t('currentDevice')}</option>
              ) : (
                targets.map((item) => (
                  <option key={item.id} value={item.id} disabled={!item.online}>
                    {item.name}
                    {!item.online ? ` (${t('offline')})` : ''}
                  </option>
                ))
              )}
            </select>
          </div>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={creating}
            onClick={() => void openNewTerminal()}
          >
            <IconPlus size={14} />
            <span>{t('terminalNewTab')}</span>
          </button>
        </div>

        <div className="terminal-header-actions">
          {activeSession && (
            <>
              <span className={`badge ${activeConn?.state === 'connected' ? 'badge-ok' : ''}`}>
                <span className={`status-dot ${activeConn?.state === 'connected' ? 'ok' : ''}`} />
                <span>
                  {activeConn?.state === 'connected'
                    ? t('terminalConnected')
                    : activeConn?.state === 'exited'
                    ? `${t('terminalExited')}${activeConn.exitCode !== undefined ? ` (${activeConn.exitCode})` : ''}`
                    : t('terminalConnecting')}
                </span>
              </span>
              <button type="button" className="btn btn-sm" onClick={() => void handleCopy()}>
                <IconCopy size={14} />
                <span>{t('terminalCopy')}</span>
              </button>
              <button type="button" className="btn btn-sm" onClick={() => void handlePaste()}>
                <span>{t('terminalPaste')}</span>
              </button>
              <button type="button" className="btn btn-sm" onClick={() => activeHandle?.clear()}>
                <span>{t('terminalClear')}</span>
              </button>
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                aria-label={t('terminalReconnect')}
                title={t('terminalReconnect')}
                onClick={() => activeHandle?.reconnect()}
              >
                <IconRefresh size={14} />
              </button>
            </>
          )}
        </div>
      </div>

      {/* Multi-tab strip */}
      {sessions.length > 0 && (
        <div className="terminal-tabs" role="tablist">
          {sessions.map((sess, idx) => {
            const isSelected = sess.id === activeId;
            const st = statusMap[sess.id];
            const hostLabel = sess.targetName || sess.target || t('currentDevice');
            return (
              <div
                key={sess.id}
                role="tab"
                aria-selected={isSelected}
                className={`terminal-tab ${isSelected ? 'active' : ''}`}
                onClick={() => setActiveId(sess.id)}
              >
                <span className={`status-dot ${st?.state === 'connected' ? 'ok' : ''}`} />
                <span className="terminal-tab-host">{hostLabel}</span>
                <span className="terminal-tab-index">#{idx + 1}</span>
                <button
                  type="button"
                  className="terminal-tab-close"
                  aria-label={t('terminalCloseTab')}
                  onClick={(e) => {
                    e.stopPropagation();
                    void closeTerminalTab(sess.id);
                  }}
                >
                  <IconClose size={12} />
                </button>
              </div>
            );
          })}
        </div>
      )}

      {/* Terminal viewport */}
      <div className="terminal-stage">
        {sessions.length === 0 ? (
          <div className="terminal-empty">
            <IconTerminal size={32} />
            <div className="empty-state-title">{t('terminalEmptyTitle')}</div>
            <div className="empty-state-desc">{t('terminalEmptySubtitle')}</div>
            <button
              type="button"
              className="btn btn-primary"
              disabled={creating}
              onClick={() => void openNewTerminal()}
            >
              <IconPlus size={15} />
              <span>{t('terminalOpenFirst')}</span>
            </button>
          </div>
        ) : (
          sessions.map((sess) => (
            <TerminalSessionPane
              key={sess.id}
              session={sess}
              visible={sess.id === activeId}
              ctrlArmed={ctrlArmed}
              onConsumeCtrl={() => setCtrlArmed(false)}
              onFocusChange={handleFocusChange}
              onStatusChange={handleStatusChange}
              registerHandle={registerHandle}
            />
          ))
        )}
      </div>

      {/* Accessory keybar: strictly follows actual mobile soft keyboard */}
      {showAccessoryKeybar && (
        <div
          className="terminal-keybar"
          style={softKbdStyle}
          onMouseDown={(e) => e.preventDefault()}
        >
          <button type="button" className="terminal-key" onClick={() => sendKey('\x1b')}>Esc</button>
          <button type="button" className="terminal-key" onClick={() => sendKey('\t')}>Tab</button>
          <button
            type="button"
            className={`terminal-key ${ctrlArmed ? 'armed' : ''}`}
            onClick={() => setCtrlArmed((v) => !v)}
          >
            Ctrl
          </button>
          <button type="button" className="terminal-key" onClick={() => sendKey('\x03')}>^C</button>
          <button type="button" className="terminal-key" onClick={() => sendKey('\x04')}>^D</button>
          <button type="button" className="terminal-key" onClick={() => sendKey('\x0c')}>^L</button>
          <button type="button" className="terminal-key" onClick={() => sendKey('\x1b[A')}>↑</button>
          <button type="button" className="terminal-key" onClick={() => sendKey('\x1b[B')}>↓</button>
          <button type="button" className="terminal-key" onClick={() => sendKey('\x1b[D')}>←</button>
          <button type="button" className="terminal-key" onClick={() => sendKey('\x1b[C')}>→</button>
        </div>
      )}
    </div>
  );
}
