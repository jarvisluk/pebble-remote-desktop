import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { MessageKey } from '../i18n/messages';
import { apiJson, buildWsUrl, getSessionToken, isMacOSPlatform } from '../lib/api';
import { diagLogger } from '../lib/diagnosticsLogger';
import {
  DEFAULT_OFFLINE_PROBE_TIMEOUT_MS,
  DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS,
  createOfflineReconnectController,
  type OfflineReconnectDiagnostics,
} from '../lib/offlineReconnect';
import { guestText, type GuestRestrictionReason } from '../lib/guestApi';
import { DesktopHealthDock, type DesktopHealthDockLabels } from './DesktopHealthDock';
import {
  appendHealthSample,
  evaluateDesktopHealth,
  type DesktopHealthSample,
} from '../lib/desktopHealthCore';
import { useSoftKeyboard } from '../hooks/useSoftKeyboard';
import { shouldShowTouchAccessoryBar } from '../lib/softKeyboard';
import {
  CODEC_JPEG,
  classifyDesktopV2SocketClose,
  createV2FrameHeader,
  desktopV2ErrorMessageKey,
  DesktopVideoWorkerClient,
  encodeDisplaySwitchControl,
  encodeQoSFeedback,
  encodeShortcutControl,
  getCachedWebCodec,
  MSG_CODEC_CONFIG,
  MSG_STILL_JPEG,
  MSG_VIDEO_FRAME,
  parseDesktopV2ConnectStage,
  parseDesktopV2ServerTextError,
  parseV2FrameInto,
  parseVideoTextMessageFast,
  probeBestWebCodec,
  V2WebCodecsDecoder,
  type PreferredCodec,
  type V2FrameHeader,
} from '../lib/desktopV2';
import {
  classifyAndNormalizeWheel,
  classifyDesktopWheelEvent,
  createDesktopInputCoalescer,
  createDesktopPinchController,
  type DesktopInputCoalescer,
  type DesktopPinchController,
  type WheelEventLike,
} from '../lib/desktopInputCoalescer';
import {
  isImeComposingKeyEvent,
  resolveCompositionEndCommitText,
  resolveImeInputCommitText,
} from '../lib/desktopImeCore';
import {
  createJpegBlob,
  DesktopPingRttTracker,
  encodeKeyControl,
  encodeMouseButtonControl,
  encodeMouseMoveControl,
  encodeMouseWheelControl,
  encodePinchGestureControl,
  encodeSimpleControl,
  encodeTextControl,
  isRelevantVideoTextMessage,
  normalizeCanvasCoordsInto,
  parseInputAckIdFast,
  parsePongFieldsFast,
} from '../lib/desktopVideoWorkerCore';
import {
  extractRemoteCursorShape,
  mapRemoteCursorToCss,
  WebDesktopAudioPlayer,
} from '../lib/desktopAudio';
import type {
  AuditEvent,
  AutofillCandidate,
  AutofillChallenge,
  AutofillMatchResponse,
  DisplayInfo,
  HostCapabilities,
  HostSettings,
} from '../types/api';
import {
  IconClose,
  IconEye,
  IconFullscreen,
  IconKey,
  IconKeyboard,
  IconRefresh,
} from './Icons';

interface DesktopViewProps {
  t: (k: MessageKey) => string;
  target: string;
  targetLabel: string;
  targetOs?: string;
  displays: DisplayInfo[];
  capabilities: HostCapabilities | null;
  settings: HostSettings | null;
  onDisconnect: () => void;
  onToast: (title: string, body?: string, variant?: 'ok' | 'error' | 'info') => void;
  guestRestriction?: GuestRestrictionReason | null;
  guestPrivacyApps?: string[];
}

type StreamStatus = 'connecting' | 'live' | 'http' | 'disconnected' | 'error';
type ConnectPhase = 'handshake' | 'decoding' | 'ready';

const CONNECT_PHASE_ORDER: Record<ConnectPhase, number> = {
  handshake: 0,
  decoding: 1,
  ready: 2,
};

const CONNECT_PHASE_PCT: Record<ConnectPhase, string> = {
  handshake: '34%',
  decoding: '78%',
  ready: '100%',
};

function localizedServerStageLabel(stage: string, t: (k: MessageKey) => string): string | null {
  switch (stage.trim().toLowerCase()) {
    case 'mesh_resolving':
      return t('desktop_stage_mesh_resolving');
    case 'mesh_dialing':
      return t('desktop_stage_mesh_dialing');
    case 'mesh_stream_handshake':
      return t('desktop_stage_mesh_handshake');
    case 'mesh_fallback_datagram':
      return t('desktop_stage_mesh_fallback_datagram');
    case 'mesh_fallback_ws':
      return t('desktop_stage_mesh_fallback_ws');
    case 'capture_starting':
      return t('desktop_stage_capture_starting');
    case 'first_frame_proxied':
      return t('desktop_stage_first_frame_proxied');
    case 'stall_warning':
      return t('desktop_stage_stall_warning');
    default:
      return null;
  }
}

const LOCALIZED_DESKTOP_ERROR_KEYS: Readonly<Record<string, MessageKey>> = {
  desktop_err_ffmpeg_missing: 'desktop_err_ffmpeg_missing',
  desktop_err_display_asleep: 'desktop_err_display_asleep',
  desktop_err_screen_locked: 'desktop_err_screen_locked',
  desktop_err_screen_recording_denied: 'desktop_err_screen_recording_denied',
  desktop_err_permission_denied: 'desktop_err_permission_denied',
  desktop_err_unsupported_slot: 'desktop_err_unsupported_slot',
  desktop_err_unauthorized: 'desktop_err_unauthorized',
  desktop_err_forbidden: 'desktop_err_forbidden',
  desktop_err_target_offline: 'desktop_err_target_offline',
  desktop_err_too_many_viewers: 'desktop_err_too_many_viewers',
  desktop_err_peer_view_disabled: 'desktop_err_peer_view_disabled',
  desktop_err_self_control_blocked: 'desktop_err_self_control_blocked',
  desktop_err_fatal: 'desktop_err_fatal',
  desktop_err_policy_violation: 'desktop_err_policy_violation',
};

function localizedDesktopError(
  code: string | undefined,
  fallbackMessage: string,
  t: (k: MessageKey) => string
): string {
  const key = desktopV2ErrorMessageKey(code);
  const msgKey = LOCALIZED_DESKTOP_ERROR_KEYS[key];
  if (msgKey) return t(msgKey);
  return fallbackMessage;
}

function generateDesktopTraceId(): string {
  const bytes = new Uint8Array(4);
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < 4; i++) bytes[i] = Math.floor(Math.random() * 256);
  }
  let hex = '';
  for (let i = 0; i < 4; i++) hex += bytes[i].toString(16).padStart(2, '0');
  return `ds_${hex}`;
}

export function DesktopView({
  t,
  target,
  targetLabel,
  targetOs,
  displays,
  capabilities,
  settings,
  onDisconnect,
  onToast,
  guestRestriction = null,
  guestPrivacyApps,
}: DesktopViewProps) {
  const stageRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const canvasCtxRef = useRef<CanvasRenderingContext2D | null>(null);
  const fpsStatRef = useRef<HTMLSpanElement | null>(null);
  const resStatRef = useRef<HTMLSpanElement | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const controlWsRef = useRef<WebSocket | null>(null);
  const audioWsRef = useRef<WebSocket | null>(null);
  const audioPlayerRef = useRef<WebDesktopAudioPlayer | null>(null);
  const decoderRef = useRef<V2WebCodecsDecoder | null>(null);
  const workerClientRef = useRef<DesktopVideoWorkerClient | null>(null);
  const qosTimerRef = useRef<number | null>(null);
  const pingTimerRef = useRef<number | null>(null);
  const lastReportedDropsRef = useRef(0);
  const videoPingTrackerRef = useRef<DesktopPingRttTracker>(new DesktopPingRttTracker());
  const lastVideoRttMsRef = useRef<number | null>(null);
  const lastInputRttMsRef = useRef<number | null>(null);
  const sessionTraceIdRef = useRef('');
  const lastRenderedResRef = useRef({ w: 0, h: 0 });
  const lastMeasuredFpsRef = useRef(0);
  const inputSeqRef = useRef(0);
  const mouseCoalescerRef = useRef<DesktopInputCoalescer | null>(null);
  const pinchControllerRef = useRef<DesktopPinchController | null>(null);
  const physicalCtrlHeldRef = useRef(false);
  const lastSentMoveRef = useRef({ valid: false, nx: 0, ny: 0, buttons: 0 });
  const touchGestureRef = useRef<{
    active: boolean;
    multiTouch: boolean;
    longPressArmed: boolean;
    dragging: boolean;
    startClientX: number;
    startClientY: number;
    lastClientX: number;
    lastClientY: number;
    startAt: number;
    timerId: number | null;
  }>({
    active: false,
    multiTouch: false,
    longPressArmed: false,
    dragging: false,
    startClientX: 0,
    startClientY: 0,
    lastClientX: 0,
    lastClientY: 0,
    startAt: 0,
    timerId: null,
  });
  const wheelRafRef = useRef(0);
  const composingRef = useRef(false);
  const imeInputRef = useRef<HTMLTextAreaElement | null>(null);
  const pendingWheelRef = useRef({
    active: false,
    clientX: 0,
    clientY: 0,
    deltaX: 0,
    deltaY: 0,
    ctrl: false,
    alt: false,
    meta: false,
    shift: false,
  });
  const activeButtonsRef = useRef<Set<number>>(new Set());
  const normCoordScratchRef = useRef({ x: 0, y: 0 });
  const canvasRectRef = useRef<{ rect: DOMRect; at: number } | null>(null);
  const v2HeaderRef = useRef<V2FrameHeader>(createV2FrameHeader());
  const frameCounterRef = useRef({ count: 0, lastTick: performance.now() });
  const httpPollRef = useRef<number | null>(null);
  const httpPollActiveRef = useRef(false);
  const httpVisListenerRef = useRef<(() => void) | null>(null);
  const httpAbortRef = useRef<AbortController | null>(null);
  const httpInFlightRef = useRef(false);
  const hasFrameRef = useRef(false);
  const disconnectedRef = useRef(false);
  const offlineReconnectDiagRef = useRef<OfflineReconnectDiagnostics | null>(null);
  const jpegDecodingRef = useRef(false);
  const pendingJpegRef = useRef<Uint8Array | null>(null);
  const tRef = useRef(t);
  const onToastRef = useRef(onToast);
  tRef.current = t;
  onToastRef.current = onToast;
  const sessionStartRef = useRef(0);
  const lastFrameAtRef = useRef(0);
  const lastStallLogRef = useRef(0);
  const totalFramesRef = useRef(0);
  const stallCountRef = useRef(0);
  const activeTransportRef = useRef<'ws' | 'http'>('ws');
  const activeCodecRef = useRef<PreferredCodec>('h264');
  const pendingInputSentRef = useRef<Map<number, { ts: number; type: string }>>(new Map());
  const lastInputRttLogRef = useRef(0);

  const [selectedDisplay, setSelectedDisplay] = useState<string>(() => {
    const primary = displays.find((d) => d.primary) || displays[0];
    return primary?.id || '';
  });
  const [fps, setFps] = useState<number>(settings?.defaultFps || 60);
  const [preset, setPreset] = useState<string>(settings?.defaultPreset || 'auto');
  const userOverrodeFpsRef = useRef(false);
  const userOverrodePresetRef = useRef(false);
  const [activeCodec, setActiveCodec] = useState<PreferredCodec>('h264');
  const [forcedJpeg, setForcedJpeg] = useState(false);
  const [healthSamples, setHealthSamples] = useState<DesktopHealthSample[]>([]);
  const healthSamplesRef = useRef<DesktopHealthSample[]>([]);
  const healthDiagOpenRef = useRef(false);
  const [healthSnap, setHealthSnap] = useState<{
    fps: number;
    rttMs: number | null;
    deltaDrops: number;
    stallGapMs: number;
    resolution: string;
  }>({
    fps: 0,
    rttMs: null,
    deltaDrops: 0,
    stallGapMs: 0,
    resolution: '',
  });
  const healthSnapRef = useRef<{
    fps: number;
    rttMs: number | null;
    deltaDrops: number;
    stallGapMs: number;
    resolution: string;
  }>({
    fps: 0,
    rttMs: null,
    deltaDrops: 0,
    stallGapMs: 0,
    resolution: '',
  });
  const [status, setStatus] = useState<StreamStatus>('connecting');
  const statusRef = useRef<StreamStatus>('connecting');
  statusRef.current = status;
  const [connectPhase, setConnectPhase] = useState<ConnectPhase>('handshake');
  const [serverStage, setServerStage] = useState<string>('');
  const [frameRevealed, setFrameRevealed] = useState(false);
  const [errorText, setErrorText] = useState('');
  const [errorCode, setErrorCode] = useState('');
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [remoteCursorCss, setRemoteCursorCss] = useState('default');
  const [reconnectNonce, setReconnectNonce] = useState(0);
  const [pausedForHidden, setPausedForHidden] = useState<boolean>(
    () => typeof document !== 'undefined' && document.hidden
  );
  const pausedForHiddenRef = useRef<boolean>(pausedForHidden);
  const wasAudioEnabledRef = useRef<boolean>(false);
  const [viewOnly, setViewOnly] = useState(false);
  const [controlTakenOver, setControlTakenOver] = useState(false);
  const viewOnlyRef = useRef(false);
  viewOnlyRef.current = viewOnly;

  // Popovers & Drawers (Scheme B1 Edge Sliver + Control Center Drawer)
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [edgeSide, setEdgeSide] = useState<'right' | 'left'>(() => {
    try {
      return window.localStorage.getItem('pebble.desktop.edgeSide') === 'left' ? 'left' : 'right';
    } catch {
      return 'right';
    }
  });
  const [showKeysPopover, setShowKeysPopover] = useState(false);
  const [imeFocused, setImeFocused] = useState(false);
  const softKeyboard = useSoftKeyboard();
  const wasSoftKeyboardOpenForKeysRef = useRef(false);
  const [clipboardText, setClipboardText] = useState('');

  const dismissDesktopKeysBar = useCallback(() => {
    setShowKeysPopover(false);
    setImeFocused(false);
    wasSoftKeyboardOpenForKeysRef.current = false;
    if (document.activeElement === imeInputRef.current) {
      imeInputRef.current?.blur();
    }
  }, []);

  useEffect(() => {
    if (viewOnly && showKeysPopover) {
      dismissDesktopKeysBar();
    }
  }, [viewOnly, showKeysPopover, dismissDesktopKeysBar]);

  useEffect(() => {
    if (!softKeyboard.isCoarsePointer) {
      wasSoftKeyboardOpenForKeysRef.current = false;
      return;
    }
    if (!softKeyboard.pageVisible || !softKeyboard.windowFocused) {
      if (showKeysPopover || imeFocused) {
        dismissDesktopKeysBar();
      }
      return;
    }
    if (softKeyboard.open) {
      if (showKeysPopover || imeFocused) {
        wasSoftKeyboardOpenForKeysRef.current = true;
      }
    } else if (wasSoftKeyboardOpenForKeysRef.current) {
      dismissDesktopKeysBar();
    }
  }, [
    softKeyboard.isCoarsePointer,
    softKeyboard.open,
    softKeyboard.pageVisible,
    softKeyboard.windowFocused,
    showKeysPopover,
    imeFocused,
    dismissDesktopKeysBar,
  ]);

  const showKeysBarVisibly = softKeyboard.isCoarsePointer
    ? shouldShowTouchAccessoryBar({
        isCoarsePointer: true,
        isActive: !viewOnly,
        isReadOnly: viewOnly,
        isPageVisible: softKeyboard.pageVisible,
        isSoftKeyboardOpen: softKeyboard.open,
        isInputFocused: showKeysPopover || imeFocused,
      })
    : showKeysPopover;
  const softKbdStyle = useMemo(
    () => ({ '--soft-kbd-offset': `${softKeyboard.offsetBottom}px` }) as React.CSSProperties,
    [softKeyboard.offsetBottom]
  );
  const [showAutofill, setShowAutofill] = useState(false);
  const [showInlineDiag, setShowInlineDiag] = useState(false);
  const drawerOpenRef = useRef(drawerOpen);
  drawerOpenRef.current = drawerOpen;
  const showInlineDiagRef = useRef(showInlineDiag);
  showInlineDiagRef.current = showInlineDiag;
  const [disconnectArmed, setDisconnectArmed] = useState(false);

  // Sync latest health snapshot when the inline diagnostics section opens.
  useEffect(() => {
    if (!drawerOpen || !showInlineDiag) return;
    const latest = healthSnapRef.current;
    setHealthSnap((prev) =>
      prev.fps === latest.fps &&
      prev.rttMs === latest.rttMs &&
      prev.deltaDrops === latest.deltaDrops &&
      prev.stallGapMs === latest.stallGapMs &&
      prev.resolution === latest.resolution
        ? prev
        : latest
    );
  }, [drawerOpen, showInlineDiag]);

  // Observe DesktopHealthDock's diagnostics popover (.phd-diag-pop) without
  // modifying the generated DesktopHealthDock component: only push 1Hz history
  // updates into React state while the popover is open, and immediately sync
  // the buffered history + latest snapshot when it opens.
  useEffect(() => {
    const root = stageRef.current;
    if (!root || typeof MutationObserver === 'undefined') return;
    const syncDiagOpen = () => {
      const open = root.querySelector('.phd-diag-pop') !== null;
      if (open && !healthDiagOpenRef.current) {
        healthDiagOpenRef.current = true;
        setHealthSamples(healthSamplesRef.current);
        const latest = healthSnapRef.current;
        setHealthSnap((prev) =>
          prev.fps === latest.fps &&
          prev.rttMs === latest.rttMs &&
          prev.deltaDrops === latest.deltaDrops &&
          prev.stallGapMs === latest.stallGapMs &&
          prev.resolution === latest.resolution
            ? prev
            : latest
        );
      } else if (!open && healthDiagOpenRef.current) {
        healthDiagOpenRef.current = false;
      }
    };
    syncDiagOpen();
    const observer = new MutationObserver(syncDiagOpen);
    observer.observe(root, { childList: true });
    return () => {
      observer.disconnect();
      healthDiagOpenRef.current = false;
    };
  }, []);

  useEffect(() => {
    if (!disconnectArmed) return;
    const timer = window.setTimeout(() => setDisconnectArmed(false), 3000);
    return () => window.clearTimeout(timer);
  }, [disconnectArmed]);

  useEffect(() => {
    if (!drawerOpen) setDisconnectArmed(false);
  }, [drawerOpen]);

  const setEdgeSidePersisted = useCallback((next: 'left' | 'right') => {
    setEdgeSide(next);
    try {
      window.localStorage.setItem('pebble.desktop.edgeSide', next);
    } catch {
      // ignore storage errors
    }
  }, []);

  // Autofill state
  const [probing, setProbing] = useState(false);
  const [matchData, setMatchData] = useState<AutofillMatchResponse | null>(null);
  const [fillMode, setFillMode] = useState('user_pass');
  const [autoSubmit, setAutoSubmit] = useState(false);
  const [auditEvents, setAuditEvents] = useState<AuditEvent[]>([]);
  const [pendingChallenge, setPendingChallenge] = useState<{
    challenge: AutofillChallenge;
    candidate: AutofillCandidate;
  } | null>(null);
  const [executingFill, setExecutingFill] = useState(false);

  useEffect(() => {
    if (displays.length > 0 && !displays.some((d) => d.id === selectedDisplay)) {
      const primary = displays.find((d) => d.primary) || displays[0];
      setSelectedDisplay(primary.id);
    }
  }, [displays, selectedDisplay]);

  useEffect(() => {
    if (!settings) return;
    if (!userOverrodeFpsRef.current && settings.defaultFps) {
      setFps(settings.defaultFps);
    }
    if (!userOverrodePresetRef.current && settings.defaultPreset) {
      setPreset(settings.defaultPreset);
    }
  }, [settings]);

  const recordRenderedFrame = useCallback(
    (width: number, height: number, queueSizeOverride?: number, fpsOverride?: number, isIdle = false) => {
      if (disconnectedRef.current) return;
      if (width > 0 && height > 0) {
        const prev = lastRenderedResRef.current;
        if (prev.w !== width || prev.h !== height) {
          prev.w = width;
          prev.h = height;
          canvasRectRef.current = null;
          if (resStatRef.current) {
            resStatRef.current.textContent = ` · ${width}×${height}`;
          }
        }
      }

      const now = performance.now();
      if (!isIdle) {
        totalFramesRef.current += 1;
      }

      if (!hasFrameRef.current) {
        hasFrameRef.current = true;
        setConnectPhase('ready');
        setServerStage('');
        setFrameRevealed(true);
        setStatus('live');
        setErrorText('');
        const firstFrameMs = Math.max(0, Math.round(now - sessionStartRef.current));
        diagLogger.log(
          firstFrameMs >= 1500 ? 'warn' : 'info',
          'desktop',
          `video_first_frame target=${target} codec=${activeCodecRef.current} (${firstFrameMs}ms)`,
          {
            target,
            traceId: sessionTraceIdRef.current,
            codec: activeCodecRef.current,
            transport: activeTransportRef.current,
            durMs: String(firstFrameMs),
            width: String(width),
            height: String(height),
          }
        );
      } else if (!isIdle && lastFrameAtRef.current > 0) {
        const gapMs = now - lastFrameAtRef.current;
        if (gapMs > 250) {
          stallCountRef.current += 1;
          if (now - lastStallLogRef.current >= 3000) {
            lastStallLogRef.current = now;
            diagLogger.log(
              'warn',
              'desktop',
              `desktop_decode_stall target=${target} gap=${Math.round(gapMs)}ms`,
              {
                target,
                traceId: sessionTraceIdRef.current,
                codec: activeCodecRef.current,
                transport: activeTransportRef.current,
                gapMs: String(Math.round(gapMs)),
                queueSize: String(queueSizeOverride ?? decoderRef.current?.getQueueSize() ?? 0),
              }
            );
          }
        }
      }
      if (!isIdle || lastFrameAtRef.current === 0) {
        lastFrameAtRef.current = now;
      }

      const fc = frameCounterRef.current;
      if (!isIdle) {
        fc.count += 1;
      }
      if (now - fc.lastTick >= 1000) {
        const nextFps =
          typeof fpsOverride === 'number'
            ? Math.round(fpsOverride)
            : Math.round((fc.count * 1000) / (now - fc.lastTick));
        lastMeasuredFpsRef.current = nextFps;
        if (fpsStatRef.current) {
          fpsStatRef.current.textContent = nextFps > 0 ? ` · ${nextFps}fps` : '';
        }
        fc.count = 0;
        fc.lastTick = now;
      }
    },
    [target]
  );

  const drawSourceToCanvas = useCallback(
    (source: CanvasImageSource, width: number, height: number, isIdle = false) => {
      if (disconnectedRef.current) return;
      const canvas = canvasRef.current;
      if (!canvas || !width || !height) return;
      if (canvas.width !== width || canvas.height !== height) {
        canvas.width = width;
        canvas.height = height;
        canvasCtxRef.current = null;
        canvasRectRef.current = null;
      }
      let ctx = canvasCtxRef.current;
      if (!ctx) {
        ctx =
          canvas.getContext('2d', { alpha: false, desynchronized: true }) ||
          canvas.getContext('2d', { alpha: false }) ||
          canvas.getContext('2d');
        canvasCtxRef.current = ctx;
      }
      if (!ctx) return;
      ctx.drawImage(source, 0, 0, width, height);
      recordRenderedFrame(width, height, undefined, undefined, isIdle);
    },
    [recordRenderedFrame]
  );

  const renderJpegBytes = useCallback(
    async (bytes: Uint8Array) => {
      if (disconnectedRef.current || bytes.byteLength === 0) return;
      // Coalesce incoming JPEG frames so decode backlog never starves UI click handlers
      if (jpegDecodingRef.current) {
        pendingJpegRef.current = bytes;
        return;
      }
      jpegDecodingRef.current = true;
      let current: Uint8Array | null = bytes;
      try {
        while (current && !disconnectedRef.current) {
          const blob = createJpegBlob(current);
          if (typeof createImageBitmap === 'function') {
            const bmp = await createImageBitmap(blob);
            if (!disconnectedRef.current) {
              drawSourceToCanvas(bmp, bmp.width, bmp.height);
            }
            bmp.close();
          } else {
            const url = URL.createObjectURL(blob);
            try {
              const img = await new Promise<HTMLImageElement>((resolve, reject) => {
                const el = new Image();
                el.onload = () => resolve(el);
                el.onerror = reject;
                el.src = url;
              });
              if (!disconnectedRef.current) {
                drawSourceToCanvas(img, img.naturalWidth, img.naturalHeight);
              }
            } finally {
              URL.revokeObjectURL(url);
            }
          }
          current = pendingJpegRef.current;
          pendingJpegRef.current = null;
        }
      } catch {
        // Ignore corrupt frame
      } finally {
        jpegDecodingRef.current = false;
        pendingJpegRef.current = null;
      }
    },
    [drawSourceToCanvas]
  );

  const stopHttpFallback = useCallback(() => {
    httpPollActiveRef.current = false;
    if (httpPollRef.current !== null) {
      window.clearTimeout(httpPollRef.current);
      httpPollRef.current = null;
    }
    if (httpVisListenerRef.current) {
      document.removeEventListener('visibilitychange', httpVisListenerRef.current);
      httpVisListenerRef.current = null;
    }
    if (httpAbortRef.current) {
      httpAbortRef.current.abort();
      httpAbortRef.current = null;
    }
    httpInFlightRef.current = false;
  }, []);

  const detachAndCloseStreams = useCallback(() => {
    if (qosTimerRef.current !== null) {
      window.clearInterval(qosTimerRef.current);
      qosTimerRef.current = null;
    }
    if (pingTimerRef.current !== null) {
      window.clearInterval(pingTimerRef.current);
      pingTimerRef.current = null;
    }
    videoPingTrackerRef.current.reset();
    lastVideoRttMsRef.current = null;
    lastInputRttMsRef.current = null;
    mouseCoalescerRef.current?.reset();
    pinchControllerRef.current?.reset();
    physicalCtrlHeldRef.current = false;
    if (wheelRafRef.current) {
      cancelAnimationFrame(wheelRafRef.current);
      wheelRafRef.current = 0;
    }
    lastSentMoveRef.current.valid = false;
    pendingWheelRef.current.active = false;
    pendingWheelRef.current.deltaX = 0;
    pendingWheelRef.current.deltaY = 0;
    pendingWheelRef.current.ctrl = false;
    pendingWheelRef.current.alt = false;
    pendingWheelRef.current.meta = false;
    pendingWheelRef.current.shift = false;
    pendingJpegRef.current = null;
    stopHttpFallback();
    workerClientRef.current?.stopSession();

    const ws = wsRef.current;
    const cws = controlWsRef.current;
    const aws = audioWsRef.current;
    const audioPlayer = audioPlayerRef.current;
    const dec = decoderRef.current;
    wsRef.current = null;
    controlWsRef.current = null;
    audioWsRef.current = null;
    audioPlayerRef.current = null;
    decoderRef.current = null;

    if (ws) {
      ws.onopen = null;
      ws.onmessage = null;
      ws.onerror = null;
      ws.onclose = null;
    }
    if (cws) {
      cws.onopen = null;
      cws.onmessage = null;
      cws.onerror = null;
      cws.onclose = null;
    }
    if (aws) {
      aws.onopen = null;
      aws.onmessage = null;
      aws.onerror = null;
      aws.onclose = null;
    }
    if (audioPlayer) {
      audioPlayer.close();
    }
    if (dec) {
      dec.close();
    }
    setRemoteCursorCss('default');

    if (ws || cws || aws) {
      queueMicrotask(() => {
        try {
          ws?.close();
        } catch {
          // ignore
        }
        try {
          cws?.close();
        } catch {
          // ignore
        }
        try {
          aws?.close();
        } catch {
          // ignore
        }
      });
    }
  }, [stopHttpFallback]);

  const handleDisconnect = useCallback(() => {
    disconnectedRef.current = true;
    detachAndCloseStreams();
    workerClientRef.current?.dispose();
    workerClientRef.current = null;
    queueMicrotask(() => {
      if (document.fullscreenElement) {
        document.exitFullscreen?.().catch(() => {});
      }
      if (document.pointerLockElement) {
        document.exitPointerLock?.();
      }
    });
    onDisconnect();
  }, [detachAndCloseStreams, onDisconnect]);

  const startHttpFallback = useCallback(() => {
    if (disconnectedRef.current || httpPollActiveRef.current) return;
    httpPollActiveRef.current = true;
    activeTransportRef.current = 'http';
    setConnectPhase((cur) => (cur === 'handshake' ? 'decoding' : cur));
    setStatus('http');
    const intervalMs = Math.max(160, Math.round(1000 / Math.min(fps, 8)));

    const baseParams = new URLSearchParams();
    if (target && target !== 'local') baseParams.set('target', target);
    if (selectedDisplay) baseParams.set('display', selectedDisplay);
    const baseQuery = baseParams.toString();
    const urlPrefix = baseQuery ? `/api/desktop/frame?${baseQuery}&t=` : '/api/desktop/frame?t=';
    let cachedToken = '';
    let cachedHeaders: HeadersInit | undefined;

    const scheduleNext = () => {
      if (disconnectedRef.current || !httpPollActiveRef.current || document.hidden) return;
      if (httpPollRef.current !== null) {
        window.clearTimeout(httpPollRef.current);
      }
      httpPollRef.current = window.setTimeout(() => {
        httpPollRef.current = null;
        void pollOnce();
      }, intervalMs);
    };

    const pollOnce = async () => {
      if (disconnectedRef.current || !httpPollActiveRef.current || httpInFlightRef.current || document.hidden) {
        return;
      }
      httpInFlightRef.current = true;
      const controller = new AbortController();
      httpAbortRef.current = controller;
      try {
        const token = getSessionToken();
        if (token !== cachedToken) {
          cachedToken = token;
          cachedHeaders = token ? { Authorization: `Bearer ${token}` } : undefined;
        }
        const res = await fetch(`${urlPrefix}${Date.now()}`, {
          cache: 'no-store',
          headers: cachedHeaders,
          signal: controller.signal,
        });
        if (disconnectedRef.current) return;
        if (res.ok) {
          const buf = await res.arrayBuffer();
          if (!disconnectedRef.current) {
            if (workerClientRef.current?.isAttached()) {
              workerClientRef.current.drawJpeg(buf);
            } else {
              await renderJpegBytes(new Uint8Array(buf));
            }
          }
        } else if (res.status === 503) {
          const payload = (await res.json().catch(() => ({}))) as { error?: string; code?: string };
          const errCode = (payload.code || '').trim().toLowerCase();
          if (
            !disconnectedRef.current &&
            (!hasFrameRef.current || errCode === 'display_asleep' || errCode === 'screen_locked')
          ) {
            setStatus('error');
            setErrorCode(errCode);
            setErrorText(localizedDesktopError(errCode, payload.error || 'Capture unavailable', tRef.current));
          }
        }
      } catch {
        // keep polling unless aborted/disconnected
      } finally {
        if (httpAbortRef.current === controller) {
          httpAbortRef.current = null;
        }
        httpInFlightRef.current = false;
        scheduleNext();
      }
    };

    void pollOnce();
    const onVisChange = () => {
      if (!document.hidden && httpPollActiveRef.current) {
        if (httpPollRef.current !== null) {
          window.clearTimeout(httpPollRef.current);
          httpPollRef.current = null;
        }
        void pollOnce();
      }
    };
    httpVisListenerRef.current = onVisChange;
    document.addEventListener('visibilitychange', onVisChange);
  }, [fps, renderJpegBytes, selectedDisplay, target]);

  // Auto-pause livestream when the browser tab becomes hidden so the host immediately
  // stops capture/encoding and extinguishes the macOS screen-recording indicator, then
  // smoothly reconnect when returning to foreground without destroying canvas ownership.
  useEffect(() => {
    const onVisibilityChange = () => {
      if (disconnectedRef.current) return;
      if (document.hidden) {
        if (!pausedForHiddenRef.current) {
          wasAudioEnabledRef.current = Boolean(
            audioWsRef.current ||
              audioPlayerRef.current ||
              (capabilities?.audio && (settings?.audioEnabled ?? true))
          );
          pausedForHiddenRef.current = true;
          try {
            if (wsRef.current?.readyState === WebSocket.OPEN) {
              wsRef.current.send('{"type":"pause"}');
            }
          } catch {
            // ignore best-effort pause signal before socket teardown
          }
          try {
            if (audioWsRef.current?.readyState === WebSocket.OPEN) {
              audioWsRef.current.send('{"type":"pause"}');
            }
          } catch {
            // ignore best-effort pause signal before socket teardown
          }
          detachAndCloseStreams();
          setPausedForHidden(true);
        }
      } else if (pausedForHiddenRef.current) {
        pausedForHiddenRef.current = false;
        setPausedForHidden(false);
      }
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, [capabilities?.audio, detachAndCloseStreams, settings?.audioEnabled]);

  // Connect Video + Control WebSockets with WebCodecs -> JPEG automatic downgrade
  useEffect(() => {
    if (pausedForHidden) {
      detachAndCloseStreams();
      setStatus('disconnected');
      setErrorText(tRef.current('desktop_stream_paused'));
      return;
    }

    let cancelled = false;
    disconnectedRef.current = false;
    hasFrameRef.current = false;
    sessionStartRef.current = performance.now();
    lastFrameAtRef.current = 0;
    lastStallLogRef.current = 0;
    totalFramesRef.current = 0;
    stallCountRef.current = 0;
    lastReportedDropsRef.current = 0;
    videoPingTrackerRef.current.reset();
    lastVideoRttMsRef.current = null;
    lastInputRttMsRef.current = null;
    healthSnapRef.current = { ...healthSnapRef.current, rttMs: null };
    setHealthSnap((prev) => (prev.rttMs === null ? prev : { ...prev, rttMs: null }));
    lastMeasuredFpsRef.current = 0;
    lastRenderedResRef.current = { w: 0, h: 0 };
    const traceId = generateDesktopTraceId();
    sessionTraceIdRef.current = traceId;
    activeTransportRef.current = 'ws';
    pendingInputSentRef.current.clear();
    setStatus('connecting');
    setConnectPhase('handshake');
    setServerStage('');
    setFrameRevealed(false);
    setErrorText('');
    if (fpsStatRef.current) {
      fpsStatRef.current.textContent = '';
    }

    const downgradeToJpeg = (reason: string) => {
      if (cancelled || disconnectedRef.current) return;
      if (!forcedJpeg) {
        onToastRef.current(tRef.current('deskCodecDowngraded'), reason, 'info');
        setForcedJpeg(true);
      }
    };

    const startSockets = (chosenCodec: PreferredCodec) => {
      if (cancelled || disconnectedRef.current) return;
      activeCodecRef.current = chosenCodec;
      setActiveCodec(chosenCodec);

      diagLogger.log('info', 'desktop', `desktop_session_open target=${target} codec=${chosenCodec}`, {
        side: 'client',
        traceId,
        target,
        codec: chosenCodec,
        fps: String(fps),
        preset,
        transport: 'ws',
      });

      const audioSupported = Boolean(capabilities?.audio);
      const audioEnabled = (settings?.audioEnabled ?? true) || wasAudioEnabledRef.current;
      wasAudioEnabledRef.current = false;
      diagLogger.log('info', 'desktop', `desktop_audio_perf target=${target} supported=${audioSupported} enabled=${audioEnabled}`, {
        target,
        supported: String(audioSupported),
        enabled: String(audioEnabled),
        status: audioSupported && audioEnabled ? 'ready' : 'inactive',
      });

      // Audio WebSocket (V2 PCM16LE streaming via Web Audio API when host supports audio)
      if (audioSupported && audioEnabled) {
        try {
          const audioUrl = buildWsUrl('/ws/desktop/audio', {
            display: selectedDisplay || undefined,
            target: target !== 'local' ? target : undefined,
            trace_id: traceId,
          });
          const player = new WebDesktopAudioPlayer();
          audioPlayerRef.current = player;
          const aws = new WebSocket(audioUrl);
          aws.binaryType = 'arraybuffer';
          audioWsRef.current = aws;
          aws.onmessage = (ev) => {
            if (cancelled || disconnectedRef.current || audioWsRef.current !== aws) return;
            if (ev.data instanceof ArrayBuffer) {
              player.enqueuePacket(ev.data);
            } else if (ev.data instanceof Blob) {
              void ev.data.arrayBuffer().then((buf) => {
                if (cancelled || disconnectedRef.current || audioWsRef.current !== aws) return;
                player.enqueuePacket(buf);
              });
            }
          };
          aws.onerror = () => {
            // Audio stream is optional; video & control continue uninterrupted
          };
        } catch {
          // Audio stream optional if unavailable
        }
      }

      // Control WebSocket
      try {
        const ctrlUrl = buildWsUrl('/ws/desktop/control', {
          target: target !== 'local' ? target : undefined,
          trace_id: traceId,
        });
        const cws = new WebSocket(ctrlUrl);
        controlWsRef.current = cws;
        setViewOnly(false);
        setControlTakenOver(false);
        const recordAckRtt = (ackId: number) => {
          const sent = pendingInputSentRef.current.get(ackId);
          if (!sent) return;
          pendingInputSentRef.current.delete(ackId);
          const now = performance.now();
          const rttMs = Math.round(now - sent.ts);
          lastInputRttMsRef.current = rttMs;
          const isSlow = rttMs >= 120;
          const minInterval = isSlow ? 500 : 2500;
          if (now - lastInputRttLogRef.current >= minInterval) {
            lastInputRttLogRef.current = now;
            diagLogger.log(
              isSlow ? 'warn' : 'info',
              'desktop',
              `desktop_input_rtt target=${target} type=${sent.type} (${rttMs}ms)`,
              {
                target,
                type: sent.type,
                rttMs: String(rttMs),
                transport: 'ws',
              }
            );
          }
        };
        cws.onmessage = (ev) => {
          if (cancelled || disconnectedRef.current || typeof ev.data !== 'string') return;
          // Zero-alloc fast path: handle high-frequency input_ack frames without JSON.parse.
          const fastAckId = parseInputAckIdFast(ev.data);
          if (fastAckId !== undefined) {
            if (fastAckId >= 0 && pendingInputSentRef.current.size > 0) {
              recordAckRtt(fastAckId);
            }
            return;
          }
          try {
            const msg = JSON.parse(ev.data) as {
              type?: string;
              text?: string;
              shape?: string;
              cursor?: string;
              error?: string;
              id?: number;
              ackId?: number;
              role?: string;
              viewOnly?: boolean;
              reason?: string;
            };
            const ackId = typeof msg.ackId === 'number' ? msg.ackId : typeof msg.id === 'number' ? msg.id : undefined;
            if (ackId !== undefined) {
              recordAckRtt(ackId);
            }
            if (msg.type === 'clipboard_data' && typeof msg.text === 'string') {
              setClipboardText(msg.text);
            } else if (msg.type === 'cursor_shape') {
              const rawShape = extractRemoteCursorShape(msg);
              if (rawShape !== null) {
                const nextCss = mapRemoteCursorToCss(rawShape);
                setRemoteCursorCss((prev) => (prev === nextCss ? prev : nextCss));
              }
            } else if (msg.type === 'hello') {
              const isViewOnly = msg.viewOnly === true || msg.role === 'view_only';
              viewOnlyRef.current = isViewOnly;
              setViewOnly(isViewOnly);
              if (!isViewOnly) {
                setControlTakenOver(false);
              }
            } else if (msg.type === 'control_role') {
              const isViewOnly = msg.viewOnly === true || msg.role === 'view_only';
              const takenOver = isViewOnly && msg.reason === 'taken_over';
              viewOnlyRef.current = isViewOnly;
              setViewOnly(isViewOnly);
              setControlTakenOver(takenOver);
              if (takenOver) {
                onToastRef.current(tRef.current('deskViewOnlyTakenOver'));
              }
            }
          } catch {
            // ignore
          }
        };
      } catch {
        // control channel optional if unavailable
      }

      // Prefer off-main-thread OffscreenCanvas Web Worker when supported,
      // with automatic fallback to main-thread V2WebCodecsDecoder.
      let activeWorker = workerClientRef.current?.isAttached() ? workerClientRef.current : null;
      if (!activeWorker && canvasRef.current && !canvasCtxRef.current) {
        const candidate = new DesktopVideoWorkerClient();
        if (candidate.attachCanvas(canvasRef.current)) {
          workerClientRef.current = candidate;
          activeWorker = candidate;
        }
      }

      if (activeWorker) {
        activeWorker.startSession(chosenCodec, {
          onMetrics: (metrics) => {
            if (cancelled || disconnectedRef.current) return;
            if (metrics.width > 0 && metrics.height > 0) {
              const prev = lastRenderedResRef.current;
              if (prev.w !== metrics.width || prev.h !== metrics.height) {
                prev.w = metrics.width;
                prev.h = metrics.height;
                canvasRectRef.current = null;
                if (resStatRef.current) {
                  resStatRef.current.textContent = ` · ${metrics.width}×${metrics.height}`;
                }
              }
            }
          },
          onFrameRendered: (info) => {
            if (cancelled || disconnectedRef.current) return;
            recordRenderedFrame(info.width, info.height, info.queueDepth, info.decodedFps, info.isIdle);
          },
          onDrawJpegDone: (info) => {
            if (cancelled || disconnectedRef.current || !info.ok) return;
            recordRenderedFrame(info.width ?? 0, info.height ?? 0, 0);
          },
          onKeyframeNeeded: () => {
            const curWs = wsRef.current;
            if (curWs && curWs.readyState === WebSocket.OPEN) {
              try {
                curWs.send('{"type":"keyframe"}');
              } catch {
                // ignore
              }
            }
          },
          onDecoderFailed: (reason) => {
            if (chosenCodec !== 'jpeg') {
              downgradeToJpeg(reason);
            }
          },
        });
      } else if (chosenCodec !== 'jpeg') {
        // Main-thread WebCodecs hardware decoder fallback (only when not JPEG)
        decoderRef.current = new V2WebCodecsDecoder({
          onFrame: (frame, meta) => {
            if (!cancelled && !disconnectedRef.current) {
              drawSourceToCanvas(frame, frame.displayWidth || frame.codedWidth, frame.displayHeight || frame.codedHeight, meta?.isIdle ?? false);
            }
            frame.close();
          },
          onError: (reason) => {
            downgradeToJpeg(reason);
          },
          onDecodeStall: (gapMs, queueSize) => {
            const now = performance.now();
            if (now - lastStallLogRef.current >= 3000) {
              lastStallLogRef.current = now;
              diagLogger.log('warn', 'desktop', `desktop_decode_stall target=${target} gap=${gapMs}ms`, {
                target,
                traceId,
                codec: activeCodecRef.current,
                transport: activeTransportRef.current,
                gapMs: String(gapMs),
                queueSize: String(queueSize),
              });
            }
          },
          onKeyframeNeeded: () => {
            const now = performance.now();
            if (now - lastStallLogRef.current >= 1500) {
              lastStallLogRef.current = now;
              const curWs = wsRef.current;
              if (curWs && curWs.readyState === WebSocket.OPEN) {
                try {
                  curWs.send('{"type":"keyframe"}');
                } catch {
                  // ignore
                }
              }
            }
          },
        });
      }

      // Send closed-loop 1 Hz qos_feedback on the video WebSocket while open
      if (qosTimerRef.current !== null) {
        window.clearInterval(qosTimerRef.current);
      }
      qosTimerRef.current = window.setInterval(() => {
        if (cancelled || disconnectedRef.current) return;
        const curWs = wsRef.current;
        if (!curWs || curWs.readyState !== WebSocket.OPEN || !hasFrameRef.current) return;
        const stats = workerClientRef.current?.isAttached()
          ? workerClientRef.current.getStats()
          : decoderRef.current
          ? decoderRef.current.getStats()
          : {
              decodedFps: lastMeasuredFpsRef.current,
              droppedFrames: 0,
              queueDepth: 0,
              decodeMs: 0,
            };
        const deltaDrops =
          stats.droppedFrames >= lastReportedDropsRef.current
            ? stats.droppedFrames - lastReportedDropsRef.current
            : 0;
        lastReportedDropsRef.current = stats.droppedFrames;
        const nowPerf = performance.now();
        let measuredStallGap = 0;
        if (
          !document.hidden &&
          lastFrameAtRef.current > 0 &&
          (stats.queueDepth > 0 || deltaDrops > 0)
        ) {
          const idleGapMs = nowPerf - lastFrameAtRef.current;
          measuredStallGap = Math.round(idleGapMs);
          if (idleGapMs > 250 && nowPerf - lastStallLogRef.current >= 3000) {
            lastStallLogRef.current = nowPerf;
            stallCountRef.current += 1;
            diagLogger.log(
              'warn',
              'desktop',
              `desktop_decode_stall target=${target} gap=${Math.round(idleGapMs)}ms`,
              {
                target,
                traceId,
                codec: activeCodecRef.current,
                transport: activeTransportRef.current,
                gapMs: String(Math.round(idleGapMs)),
                queueSize: String(stats.queueDepth),
              }
            );
          }
        }
        const liveFps = Math.round(stats.decodedFps || lastMeasuredFpsRef.current || 0);
        const rawRtt = lastVideoRttMsRef.current ?? lastInputRttMsRef.current;
        const liveRtt = rawRtt !== null ? Math.round(rawRtt) : null;
        const res = lastRenderedResRef.current;
        if (!document.hidden) {
          const nextResolution = res.w > 0 && res.h > 0 ? `${res.w}×${res.h}` : '';
          const nextSnap = {
            fps: liveFps,
            rttMs: liveRtt,
            deltaDrops,
            stallGapMs: measuredStallGap,
            resolution: nextResolution,
          };
          healthSnapRef.current = nextSnap;
          const nextSamples = appendHealthSample(healthSamplesRef.current, {
            ts: Date.now(),
            fps: liveFps,
            rttMs: liveRtt ?? 0,
            droppedFrames: deltaDrops,
            bitrateKbps: 0,
          });
          healthSamplesRef.current = nextSamples;

          const diagPopoverOpen = healthDiagOpenRef.current;
          const inlineDiagVisible = drawerOpenRef.current && showInlineDiagRef.current;
          if (diagPopoverOpen) {
            setHealthSamples(nextSamples);
            setHealthSnap((prev) =>
              prev.fps === nextSnap.fps &&
              prev.rttMs === nextSnap.rttMs &&
              prev.deltaDrops === nextSnap.deltaDrops &&
              prev.stallGapMs === nextSnap.stallGapMs &&
              prev.resolution === nextSnap.resolution
                ? prev
                : nextSnap
            );
          } else {
            const connState = statusRef.current;
            setHealthSnap((prev) => {
              if (inlineDiagVisible) {
                return prev.fps === nextSnap.fps && prev.rttMs === nextSnap.rttMs
                  ? prev
                  : nextSnap;
              }
              const prevRttDisplay =
                prev.rttMs != null && Number.isFinite(prev.rttMs) && prev.rttMs > 0
                  ? prev.rttMs
                  : null;
              const nextRttDisplay =
                nextSnap.rttMs != null && Number.isFinite(nextSnap.rttMs) && nextSnap.rttMs > 0
                  ? nextSnap.rttMs
                  : null;
              if (prev.fps === nextSnap.fps && prevRttDisplay === nextRttDisplay) {
                const prevEval = evaluateDesktopHealth({
                  connectionState: connState,
                  fps: prev.fps,
                  rttMs: prev.rttMs,
                  deltaDrops: prev.deltaDrops,
                  stallGapMs: prev.stallGapMs,
                });
                const nextEval = evaluateDesktopHealth({
                  connectionState: connState,
                  fps: nextSnap.fps,
                  rttMs: nextSnap.rttMs,
                  deltaDrops: nextSnap.deltaDrops,
                  stallGapMs: nextSnap.stallGapMs,
                });
                if (
                  prevEval.tier === nextEval.tier &&
                  prevEval.bars === nextEval.bars &&
                  prevEval.mood === nextEval.mood &&
                  prevEval.outline === nextEval.outline &&
                  prevEval.waitDot === nextEval.waitDot &&
                  prevEval.autoPop === nextEval.autoPop
                ) {
                  return prev;
                }
              }
              return nextSnap;
            });
          }
        }
        try {
          curWs.send(
            encodeQoSFeedback(
              lastVideoRttMsRef.current ?? 0,
              stats.decodeMs,
              stats.decodedFps,
              deltaDrops,
              stats.queueDepth
            )
          );
        } catch {
          // ignore transient send error
        }
      }, 1000);

      const videoUrl = buildWsUrl('/ws/desktop/v2', {
        codec: chosenCodec,
        fps,
        preset,
        display: selectedDisplay || undefined,
        target: target !== 'local' ? target : undefined,
        trace_id: traceId,
      });

      let ws: WebSocket;
      try {
        ws = new WebSocket(videoUrl);
      } catch {
        startHttpFallback();
        return;
      }
      ws.binaryType = 'arraybuffer';
      wsRef.current = ws;

      ws.onopen = () => {
        if (cancelled || disconnectedRef.current || wsRef.current !== ws) return;
        stopHttpFallback();
        setConnectPhase((cur) => (cur === 'handshake' ? 'decoding' : cur));
        videoPingTrackerRef.current.reset();
        try {
          ws.send(videoPingTrackerRef.current.nextPing().payload);
        } catch {
        }
        if (pingTimerRef.current !== null) {
          window.clearInterval(pingTimerRef.current);
        }
        pingTimerRef.current = window.setInterval(() => {
          if (cancelled || disconnectedRef.current || wsRef.current !== ws) return;
          if (ws.readyState !== WebSocket.OPEN) return;
          try {
            ws.send(videoPingTrackerRef.current.nextPing().payload);
          } catch {
          }
        }, 2000);
      };

      const handleBinaryFrame = (buf: ArrayBuffer) => {
        if (cancelled || disconnectedRef.current || wsRef.current !== ws || buf.byteLength === 0) return;
        const worker = workerClientRef.current;
        if (worker?.isAttached()) {
          // Zero-alloc zero-copy transfer to worker; worker handles raw JPEG SOI fallback.
          worker.feedV2Packet(buf);
          return;
        }
        const header = v2HeaderRef.current;
        const payload = parseV2FrameInto(buf, header);
        if (payload) {
          if (header.msgType === MSG_VIDEO_FRAME) {
            decoderRef.current?.decode(header, payload);
          } else if (header.msgType === MSG_STILL_JPEG || header.codec === CODEC_JPEG) {
            void renderJpegBytes(payload);
          } else if (header.msgType === MSG_CODEC_CONFIG) {
            const dec = decoderRef.current;
            if (dec && !dec.matchesActiveConfig(header, payload)) {
              // Snapshot header dimensions/epoch since configure() is async
              const cfgHeader: V2FrameHeader = { ...header };
              void dec.configure(cfgHeader, payload).then((ok) => {
                if (!ok && !cancelled && !disconnectedRef.current) {
                  downgradeToJpeg('Codec configuration unsupported');
                }
              });
            }
          }
          return;
        }

        // Raw JPEG SOI fallback
        const bytes = new Uint8Array(buf);
        if (bytes.byteLength >= 2 && bytes[0] === 0xff && bytes[1] === 0xd8) {
          void renderJpegBytes(bytes);
        }
      };

      let fatalStreamError = false;
      let lastFatalErrorMsg = '';
      const failStreamFast = (message: string, code = '') => {
        fatalStreamError = true;
        lastFatalErrorMsg = message;
        stopHttpFallback();
        if (qosTimerRef.current !== null) {
          window.clearInterval(qosTimerRef.current);
          qosTimerRef.current = null;
        }
        if (pingTimerRef.current !== null) {
          window.clearInterval(pingTimerRef.current);
          pingTimerRef.current = null;
        }
        setStatus('error');
        setErrorCode(code);
        setErrorText(message);
        try {
          ws.close();
        } catch {
          // ignore
        }
      };

      ws.onmessage = (ev) => {
        if (cancelled || disconnectedRef.current || wsRef.current !== ws) return;
        const data = ev.data;
        if (data instanceof ArrayBuffer) {
          handleBinaryFrame(data);
          return;
        }
        if (typeof data === 'string') {
          if (parsePongFieldsFast(data) !== null) {
            const measured = videoPingTrackerRef.current.handlePong(data);
            if (measured !== null) {
              lastVideoRttMsRef.current = measured;
            }
            return;
          }
          if (data.includes('"connect_stage"')) {
            const stageEv = parseDesktopV2ConnectStage(data);
            if (stageEv && !stageEv.isFatal) {
              setServerStage(stageEv.stage);
              if (stageEv.isDecodingPhase) {
                setConnectPhase((cur) => (cur === 'handshake' ? 'decoding' : cur));
              }
            }
          }
          const parsedErr = parseDesktopV2ServerTextError(data);
          if (parsedErr) {
            const localizedMsg = localizedDesktopError(parsedErr.code, parsedErr.message, tRef.current);
            if (parsedErr.isFatal) {
              failStreamFast(localizedMsg, parsedErr.code || '');
            } else if (!hasFrameRef.current) {
              setStatus('error');
              setErrorCode(parsedErr.code || '');
              setErrorText(localizedMsg);
            }
            return;
          }
          if (!isRelevantVideoTextMessage(data)) return;
          const fastMsg = parseVideoTextMessageFast(data);
          if (fastMsg) {
            if (fastMsg.kind === 'ready') {
              activeCodecRef.current = fastMsg.codec;
              setActiveCodec(fastMsg.codec);
            } else if (!hasFrameRef.current) {
              setStatus('error');
              setErrorText(fastMsg.error);
            }
            return;
          }
          try {
            const msg = JSON.parse(data) as {
              type?: string;
              codec?: string;
              error?: string;
              code?: string;
            };
            if (msg.type === 'ready' && msg.codec) {
              const c = msg.codec.toLowerCase();
              if (c === 'hevc' || c === 'h264' || c === 'jpeg') {
                activeCodecRef.current = c;
                setActiveCodec(c);
              }
            } else if (msg.type === 'error' && msg.error) {
              if (!hasFrameRef.current) {
                setStatus('error');
                setErrorText(msg.error);
              }
            }
          } catch {
            // ignore
          }
          return;
        }
        if (data instanceof Blob) {
          void data.arrayBuffer().then(handleBinaryFrame);
        }
      };

      ws.onerror = () => {
        if (cancelled || disconnectedRef.current || wsRef.current !== ws || fatalStreamError) return;
        if (chosenCodec !== 'jpeg' && !hasFrameRef.current) {
          downgradeToJpeg('WebSocket hardware stream error');
        } else {
          startHttpFallback();
        }
      };

      ws.onclose = (ev) => {
        if (cancelled || disconnectedRef.current || wsRef.current !== ws) return;
        wsRef.current = null;
        if (fatalStreamError) return;
        const classifiedClose = classifyDesktopV2SocketClose(ev.code, ev.reason, lastFatalErrorMsg);
        if (classifiedClose) {
          failStreamFast(localizedDesktopError(classifiedClose.code, classifiedClose.message, tRef.current), classifiedClose.code || '');
          return;
        }
        startHttpFallback();
      };
    };

    const hostHevc = Boolean(capabilities?.hevc);
    if (forcedJpeg) {
      startSockets('jpeg');
    } else {
      const cached = getCachedWebCodec(hostHevc);
      if (cached) {
        startSockets(cached);
      } else {
        void probeBestWebCodec(hostHevc).then((chosenCodec) => {
          startSockets(chosenCodec);
        });
      }
    }

    return () => {
      cancelled = true;
      const sessionMs = Math.max(0, Math.round(performance.now() - sessionStartRef.current));
      diagLogger.log('info', 'desktop', `desktop_session_close target=${target} dur=${sessionMs}ms frames=${totalFramesRef.current}`, {
        side: 'client',
        traceId: sessionTraceIdRef.current,
        target,
        codec: activeCodecRef.current,
        transport: activeTransportRef.current,
        sessionMs: String(sessionMs),
        durationMs: String(sessionMs),
        frames: String(totalFramesRef.current),
        stalls: String(stallCountRef.current),
      });
      detachAndCloseStreams();
    };
  }, [
    capabilities?.audio,
    capabilities?.hevc,
    detachAndCloseStreams,
    drawSourceToCanvas,
    forcedJpeg,
    fps,
    pausedForHidden,
    preset,
    reconnectNonce,
    recordRenderedFrame,
    renderJpegBytes,
    selectedDisplay,
    settings?.audioEnabled,
    startHttpFallback,
    stopHttpFallback,
    target,
  ]);

  // Auto-reconnect when controlled host recovers from target_offline.
  useEffect(() => {
    if (status !== 'error' || errorCode !== 'target_offline' || pausedForHidden) return;
    let cancelled = false;
    const controller = createOfflineReconnectController({
      intervalMs: DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS,
      probeTimeoutMs: DEFAULT_OFFLINE_PROBE_TIMEOUT_MS,
      isHidden: () => document.hidden,
      isCancelled: () => cancelled || disconnectedRef.current,
      setIntervalFn: (cb, ms) => window.setInterval(cb, ms),
      clearIntervalFn: (handle) => window.clearInterval(handle as number),
      setTimeoutFn: (cb, ms) => window.setTimeout(cb, ms),
      clearTimeoutFn: (handle) => window.clearTimeout(handle as number),
      probe: async (signal) => {
        const params = new URLSearchParams();
        if (target && target !== 'local') params.set('target', target);
        params.set('maxDim', '320');
        params.set('quality', '40');
        const tok = getSessionToken();
        const headers: Record<string, string> = tok ? { Authorization: `Bearer ${tok}` } : {};
        const res = await fetch(`/api/desktop/frame?${params.toString()}`, {
          cache: 'no-store',
          headers,
          signal,
        });
        return {
          ok: res.ok,
          reason: res.ok ? undefined : `http_${res.status}`,
        };
      },
      onDiagnostics: (diag) => {
        offlineReconnectDiagRef.current = diag;
      },
      onRecovered: (diag) => {
        offlineReconnectDiagRef.current = diag;
        setErrorCode('');
        setErrorText('');
        setReconnectNonce((n) => n + 1);
      },
    });
    controller.start();
    return () => {
      cancelled = true;
      controller.stop();
    };
  }, [status, errorCode, target, pausedForHidden]);

  // Terminate worker cleanly on real unmount (preserving OffscreenCanvas ownership on StrictMode double-invoke)
  useEffect(() => {
    const canvasEl = canvasRef.current;
    return () => {
      if (!canvasEl || !canvasEl.isConnected) {
        workerClientRef.current?.dispose();
        workerClientRef.current = null;
      }
    };
  }, []);

  // Fullscreen & canvas bounding rect cache invalidation
  useEffect(() => {
    const invalidateRect = () => {
      canvasRectRef.current = null;
    };
    const onFs = () => {
      canvasRectRef.current = null;
      setIsFullscreen(Boolean(document.fullscreenElement));
    };
    document.addEventListener('fullscreenchange', onFs);
    document.addEventListener('visibilitychange', invalidateRect);
    const onWindowBlur = () => {
      canvasRectRef.current = null;
      activeButtonsRef.current.clear();
      physicalCtrlHeldRef.current = false;
      pinchControllerRef.current?.end('cancelled');
      mouseCoalescerRef.current?.reset();
      lastSentMoveRef.current.valid = false;
      if (wheelRafRef.current) {
        cancelAnimationFrame(wheelRafRef.current);
        wheelRafRef.current = 0;
      }
      pendingWheelRef.current.active = false;
      pendingWheelRef.current.deltaX = 0;
      pendingWheelRef.current.deltaY = 0;
      pendingWheelRef.current.ctrl = false;
      pendingWheelRef.current.alt = false;
      pendingWheelRef.current.meta = false;
      pendingWheelRef.current.shift = false;
      const ws = controlWsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN) {
        inputSeqRef.current += 1;
        ws.send(encodeSimpleControl(inputSeqRef.current, 'release_all'));
      }
    };
    const onWindowKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Control' || e.code === 'ControlLeft' || e.code === 'ControlRight') {
        physicalCtrlHeldRef.current = true;
      }
    };
    const onWindowKeyUp = (e: KeyboardEvent) => {
      if (e.key === 'Control' || e.code === 'ControlLeft' || e.code === 'ControlRight') {
        physicalCtrlHeldRef.current = false;
      }
    };
    window.addEventListener('resize', invalidateRect, { passive: true });
    window.addEventListener('scroll', invalidateRect, { passive: true, capture: true });
    window.addEventListener('blur', onWindowBlur);
    window.addEventListener('keydown', onWindowKeyDown, { capture: true });
    window.addEventListener('keyup', onWindowKeyUp, { capture: true });
    window.addEventListener('focus', invalidateRect, { passive: true });
    window.addEventListener('pageshow', invalidateRect, { passive: true });
    const canvasEl = canvasRef.current;
    const stageEl = stageRef.current;
    canvasEl?.addEventListener('transitionend', invalidateRect);
    canvasEl?.addEventListener('animationend', invalidateRect);
    let ro: ResizeObserver | null = null;
    if (typeof ResizeObserver !== 'undefined') {
      ro = new ResizeObserver(invalidateRect);
      if (canvasEl) ro.observe(canvasEl);
      if (stageEl) ro.observe(stageEl);
    }
    return () => {
      document.removeEventListener('fullscreenchange', onFs);
      document.removeEventListener('visibilitychange', invalidateRect);
      window.removeEventListener('resize', invalidateRect);
      window.removeEventListener('scroll', invalidateRect, true);
      window.removeEventListener('blur', onWindowBlur);
      window.removeEventListener('keydown', onWindowKeyDown, true);
      window.removeEventListener('keyup', onWindowKeyUp, true);
      window.removeEventListener('focus', invalidateRect);
      window.removeEventListener('pageshow', invalidateRect);
      canvasEl?.removeEventListener('transitionend', invalidateRect);
      canvasEl?.removeEventListener('animationend', invalidateRect);
      ro?.disconnect();
    };
  }, []);

  useEffect(() => {
    canvasRectRef.current = null;
  }, [frameRevealed, showAutofill, viewOnly, status, isFullscreen]);

  const sendControlRaw = useCallback((msgType: string, payload: string, seqId: number) => {
    const ws = controlWsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    if (
      viewOnlyRef.current &&
      msgType !== 'take_over_control' &&
      msgType !== 'takeover_control' &&
      msgType !== 'claim_control' &&
      msgType !== 'view_only' &&
      msgType !== 'set_view_only' &&
      msgType !== 'ping' &&
      msgType !== 'refresh_stream' &&
      msgType !== 'keyframe' &&
      msgType !== 'release_all'
    ) {
      return;
    }
    // Skip per-frame RTT map churn on high-frequency mouse_move when inside the
    // 2.5s RTT logging cooldown window.
    let now = 0;
    const trackRtt =
      msgType !== 'mouse_move'
        ? ((now = performance.now()), true)
        : pendingInputSentRef.current.size === 0 &&
          ((now = performance.now()), now - lastInputRttLogRef.current >= 2000);
    if (trackRtt) {
      if (pendingInputSentRef.current.size > 64) {
        pendingInputSentRef.current.clear();
      }
      pendingInputSentRef.current.set(seqId, { ts: now, type: msgType });
    }
    try {
      ws.send(payload);
    } catch {
      if (trackRtt) {
        pendingInputSentRef.current.delete(seqId);
      }
    }
  }, []);

  const sendControl = useCallback((msg: Record<string, unknown>) => {
    const ws = controlWsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    inputSeqRef.current += 1;
    const seqId = inputSeqRef.current;
    const msgType = typeof msg.type === 'string' ? msg.type : 'input';
    if (typeof msg.type === 'string') {
      let keyCount = 0;
      for (const _ in msg) {
        keyCount++;
        if (keyCount > 2) break;
      }
      if (keyCount === 1) {
        sendControlRaw(msgType, encodeSimpleControl(seqId, msgType), seqId);
        return;
      }
      if (keyCount === 2) {
        if (typeof msg.text === 'string') {
          sendControlRaw(msgType, encodeTextControl(seqId, msgType, msg.text), seqId);
          return;
        }
        if (msgType === 'switch_display' && (typeof msg.displayId === 'string' || typeof msg.displayId === 'number')) {
          sendControlRaw(msgType, encodeDisplaySwitchControl(seqId, msg.displayId), seqId);
          return;
        }
      }
    }
    sendControlRaw(msgType, JSON.stringify({ id: seqId, ...msg }), seqId);
  }, [sendControlRaw]);

  const handleTakeOverControl = useCallback(() => {
    sendControl({ type: 'take_over_control' });
  }, [sendControl]);

  const fillNormCoords = useCallback((clientX: number, clientY: number): { x: number; y: number } | null => {
    const canvas = canvasRef.current;
    if (!canvas) return null;
    const now = performance.now();
    const cached = canvasRectRef.current;
    let rect = cached && now - cached.at < 100 ? cached.rect : null;
    if (!rect) {
      rect = canvas.getBoundingClientRect();
      if (rect.width > 0 && rect.height > 0) {
        canvasRectRef.current = { rect, at: now };
      } else {
        canvasRectRef.current = null;
        return null;
      }
    }
    const out = normCoordScratchRef.current;
    return normalizeCanvasCoordsInto(clientX, clientY, rect, out) ? out : null;
  }, []);

  const mapButton = (b: number): 'left' | 'middle' | 'right' | 'back' | 'forward' =>
    b === 2 ? 'right' : b === 1 ? 'middle' : b === 3 ? 'back' : b === 4 ? 'forward' : 'left';

  const emitMouseMoveSample = useCallback(
    (nx: number, ny: number, buttons = 0) => {
      const prev = lastSentMoveRef.current;
      if (!prev.valid || prev.nx !== nx || prev.ny !== ny || prev.buttons !== buttons) {
        prev.valid = true;
        prev.nx = nx;
        prev.ny = ny;
        prev.buttons = buttons;
        const ws = controlWsRef.current;
        if (ws && ws.readyState === WebSocket.OPEN) {
          inputSeqRef.current += 1;
          const seqId = inputSeqRef.current;
          const payload =
            buttons > 0
              ? `{"id":${seqId},"type":"mouse_move","nx":${nx},"ny":${ny},"buttons":${buttons},"buttonsSet":true}`
              : encodeMouseMoveControl(seqId, nx, ny);
          sendControlRaw('mouse_move', payload, seqId);
        }
      }
    },
    [sendControlRaw]
  );

  useEffect(() => {
    const coalescer = createDesktopInputCoalescer({
      dragIntervalMs: 8,
      hoverIntervalMs: 16,
      onEmit: (sample) => {
        if (typeof sample.nx === 'number' && typeof sample.ny === 'number') {
          emitMouseMoveSample(sample.nx, sample.ny, sample.buttons ?? 0);
        }
      },
    });
    mouseCoalescerRef.current = coalescer;
    return () => {
      coalescer.dispose();
      if (mouseCoalescerRef.current === coalescer) {
        mouseCoalescerRef.current = null;
      }
    };
  }, [emitMouseMoveSample]);

  const handleMouseMove = (e: React.MouseEvent<HTMLCanvasElement>) => {
    const coords = fillNormCoords(e.clientX, e.clientY);
    if (!coords) return;
    const coalescer = mouseCoalescerRef.current;
    if (coalescer) {
      coalescer.enqueue({ nx: coords.x, ny: coords.y, buttons: e.buttons });
    } else {
      emitMouseMoveSample(coords.x, coords.y, e.buttons);
    }
  };

  const focusDesktopInput = useCallback(() => {
    const ime = imeInputRef.current;
    if (ime && !viewOnly) {
      ime.focus({ preventScroll: true });
      return;
    }
    canvasRef.current?.focus({ preventScroll: true });
  }, [viewOnly]);

  const handleMouseDown = (e: React.MouseEvent<HTMLCanvasElement>) => {
    e.preventDefault();
    canvasRectRef.current = null;
    pinchControllerRef.current?.end('ended');
    focusDesktopInput();
    activeButtonsRef.current.add(e.button);
    mouseCoalescerRef.current?.onButtonTransition(e.buttons);
    const coords = fillNormCoords(e.clientX, e.clientY);
    if (!coords) return;
    const ws = controlWsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    inputSeqRef.current += 1;
    const seqId = inputSeqRef.current;
    sendControlRaw(
      'mouse_down',
      encodeMouseButtonControl(seqId, 'mouse_down', coords.x, coords.y, mapButton(e.button)),
      seqId
    );
  };

  const handleMouseUp = (e: React.MouseEvent<HTMLCanvasElement>) => {
    activeButtonsRef.current.delete(e.button);
    mouseCoalescerRef.current?.onButtonTransition(e.buttons);
    const coords = fillNormCoords(e.clientX, e.clientY);
    if (!coords) return;
    const ws = controlWsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    inputSeqRef.current += 1;
    const seqId = inputSeqRef.current;
    sendControlRaw(
      'mouse_up',
      encodeMouseButtonControl(seqId, 'mouse_up', coords.x, coords.y, mapButton(e.button)),
      seqId
    );
  };

  useEffect(() => {
    const onWindowMouseUp = (e: MouseEvent) => {
      if (!activeButtonsRef.current.has(e.button)) return;
      activeButtonsRef.current.delete(e.button);
      mouseCoalescerRef.current?.onButtonTransition(e.buttons);
      const coords = fillNormCoords(e.clientX, e.clientY);
      if (!coords) return;
      const ws = controlWsRef.current;
      if (!ws || ws.readyState !== WebSocket.OPEN) return;
      inputSeqRef.current += 1;
      const seqId = inputSeqRef.current;
      sendControlRaw(
        'mouse_up',
        encodeMouseButtonControl(seqId, 'mouse_up', coords.x, coords.y, mapButton(e.button)),
        seqId
      );
    };
    window.addEventListener('mouseup', onWindowMouseUp);
    return () => {
      window.removeEventListener('mouseup', onWindowMouseUp);
    };
  }, [fillNormCoords, sendControlRaw]);

  const resetPendingWheel = useCallback(() => {
    if (wheelRafRef.current) {
      cancelAnimationFrame(wheelRafRef.current);
      wheelRafRef.current = 0;
    }
    const w = pendingWheelRef.current;
    w.active = false;
    w.deltaX = 0;
    w.deltaY = 0;
    w.ctrl = false;
    w.alt = false;
    w.meta = false;
    w.shift = false;
  }, []);

  const flushPendingWheel = useCallback(() => {
    wheelRafRef.current = 0;
    const w = pendingWheelRef.current;
    if (!w.active) return;
    const dxRaw = Math.round(w.deltaX * 100) / 100;
    const dyRaw = Math.round(w.deltaY * 100) / 100;
    const dx = dxRaw === 0 ? 0 : dxRaw;
    const dy = dyRaw === 0 ? 0 : dyRaw;
    if (Math.abs(dx) < 1e-4 && Math.abs(dy) < 1e-4) {
      w.active = false;
      w.deltaX = 0;
      w.deltaY = 0;
      return;
    }
    w.deltaX -= dx;
    w.deltaY -= dy;
    w.active = Math.abs(w.deltaX) > 1e-4 || Math.abs(w.deltaY) > 1e-4;
    const coords = fillNormCoords(w.clientX, w.clientY);
    const ws = controlWsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      inputSeqRef.current += 1;
      const seqId = inputSeqRef.current;
      let payload = encodeMouseWheelControl(seqId, coords?.x, coords?.y, dx, dy, 'pixel');
      if (w.ctrl || w.alt || w.meta || w.shift) {
        let modSuffix = '';
        if (w.ctrl) modSuffix += ',"ctrl":true';
        if (w.alt) modSuffix += ',"alt":true';
        if (w.meta) modSuffix += ',"meta":true';
        if (w.shift) modSuffix += ',"shift":true';
        payload = `${payload.slice(0, -1)}${modSuffix}}`;
      }
      sendControlRaw('mouse_wheel', payload, seqId);
    }
  }, [fillNormCoords, sendControlRaw]);

  useEffect(() => {
    const pinchController = createDesktopPinchController({
      onEmit: (sample) => {
        if (viewOnlyRef.current) return;
        const ws = controlWsRef.current;
        if (!ws || ws.readyState !== WebSocket.OPEN) return;
        inputSeqRef.current += 1;
        const seqId = inputSeqRef.current;
        sendControlRaw(
          'gesture',
          encodePinchGestureControl(seqId, sample.nx, sample.ny, sample.scale, sample.phase),
          seqId
        );
      },
    });
    pinchControllerRef.current = pinchController;
    return () => {
      pinchController.dispose();
      if (pinchControllerRef.current === pinchController) {
        pinchControllerRef.current = null;
      }
    };
  }, [sendControlRaw]);

  // Non-passive wheel & Safari gesture listeners: prevent browser/WebView2 page zoom
  // and forward desktop trackpad pinch directly to the remote host.
  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;

    type SafariGestureEvent = Event & {
      scale?: number;
      clientX?: number;
      clientY?: number;
    };

    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      if (viewOnlyRef.current) return;
      const action = classifyDesktopWheelEvent({
        ctrlKey: e.ctrlKey,
        physicalCtrlHeld: physicalCtrlHeldRef.current,
        altKey: e.altKey,
        metaKey: e.metaKey,
        deltaMode: e.deltaMode,
        gestureMode: 'remote_gestures',
      });
      if (action === 'remote_pinch') {
        resetPendingWheel();
        const coords = fillNormCoords(e.clientX, e.clientY);
        pinchControllerRef.current?.handleWheelPinch(
          e.deltaY,
          coords ? { nx: coords.x, ny: coords.y } : undefined
        );
        return;
      }
      pinchControllerRef.current?.end('ended');
      const normalized = classifyAndNormalizeWheel(e as WheelEvent & WheelEventLike);
      if (!normalized) return;
      if (normalized.immediate) {
        if (wheelRafRef.current) {
          cancelAnimationFrame(wheelRafRef.current);
          wheelRafRef.current = 0;
        }
        if (pendingWheelRef.current.active) {
          flushPendingWheel();
        }
        const coords = fillNormCoords(e.clientX, e.clientY);
        const ws = controlWsRef.current;
        if (ws && ws.readyState === WebSocket.OPEN) {
          inputSeqRef.current += 1;
          const seqId = inputSeqRef.current;
          let payload = encodeMouseWheelControl(
            seqId,
            coords?.x,
            coords?.y,
            normalized.dx,
            normalized.dy,
            normalized.scrollUnit
          );
          if (normalized.ctrl || normalized.alt || normalized.meta || normalized.shift) {
            let modSuffix = '';
            if (normalized.ctrl) modSuffix += ',"ctrl":true';
            if (normalized.alt) modSuffix += ',"alt":true';
            if (normalized.meta) modSuffix += ',"meta":true';
            if (normalized.shift) modSuffix += ',"shift":true';
            payload = `${payload.slice(0, -1)}${modSuffix}}`;
          }
          sendControlRaw('mouse_wheel', payload, seqId);
        }
        return;
      }
      const cur = pendingWheelRef.current;
      if (cur.active) {
        cur.clientX = e.clientX;
        cur.clientY = e.clientY;
        cur.deltaX += normalized.dx;
        cur.deltaY += normalized.dy;
        cur.ctrl = normalized.ctrl;
        cur.alt = normalized.alt;
        cur.meta = normalized.meta;
        cur.shift = normalized.shift;
      } else {
        cur.active = true;
        cur.clientX = e.clientX;
        cur.clientY = e.clientY;
        cur.deltaX = normalized.dx;
        cur.deltaY = normalized.dy;
        cur.ctrl = normalized.ctrl;
        cur.alt = normalized.alt;
        cur.meta = normalized.meta;
        cur.shift = normalized.shift;
      }
      if (!wheelRafRef.current) {
        wheelRafRef.current = requestAnimationFrame(flushPendingWheel);
      }
    };

    const makeSafariGestureHandler =
      (phase: 'began' | 'changed' | 'ended') => (raw: Event) => {
        raw.preventDefault();
        if (viewOnlyRef.current) return;
        const e = raw as SafariGestureEvent;
        const scale = typeof e.scale === 'number' && Number.isFinite(e.scale) ? e.scale : 1;
        const coords =
          typeof e.clientX === 'number' && typeof e.clientY === 'number'
            ? fillNormCoords(e.clientX, e.clientY)
            : null;
        resetPendingWheel();
        pinchControllerRef.current?.handleSafariGesture(
          phase,
          scale,
          coords ? { nx: coords.x, ny: coords.y } : undefined
        );
      };

    const onGestureStart = makeSafariGestureHandler('began');
    const onGestureChange = makeSafariGestureHandler('changed');
    const onGestureEnd = makeSafariGestureHandler('ended');

    canvas.addEventListener('wheel', onWheel, { passive: false });
    canvas.addEventListener('gesturestart', onGestureStart, { passive: false });
    canvas.addEventListener('gesturechange', onGestureChange, { passive: false });
    canvas.addEventListener('gestureend', onGestureEnd, { passive: false });
    return () => {
      canvas.removeEventListener('wheel', onWheel);
      canvas.removeEventListener('gesturestart', onGestureStart);
      canvas.removeEventListener('gesturechange', onGestureChange);
      canvas.removeEventListener('gestureend', onGestureEnd);
    };
  }, [fillNormCoords, flushPendingWheel, resetPendingWheel]);

  const handleCompositionStart = () => {
    if (viewOnly) return;
    composingRef.current = true;
  };

  const handleCompositionEnd = (e: React.CompositionEvent<HTMLTextAreaElement>) => {
    composingRef.current = false;
    const text = resolveCompositionEndCommitText({ readOnly: viewOnly, data: e.data });
    e.currentTarget.value = '';
    if (text) {
      sendControl({ type: 'type_text', text });
    }
  };

  const handleImeInput = (e: React.FormEvent<HTMLTextAreaElement>) => {
    const el = e.currentTarget;
    const val = el.value;
    if (!val || viewOnly || composingRef.current) return;
    el.value = '';
    const native = e.nativeEvent as InputEvent;
    const text = resolveImeInputCommitText({
      readOnly: viewOnly,
      composing: composingRef.current,
      value: val,
      inputType: native?.inputType,
    });
    if (text) {
      sendControl({ type: 'type_text', text });
    }
  };

  const clearTouchLongPressTimer = useCallback(() => {
    const tg = touchGestureRef.current;
    if (tg.timerId !== null) {
      window.clearTimeout(tg.timerId);
      tg.timerId = null;
    }
  }, []);

  const handleTouchStart = (e: React.TouchEvent<HTMLCanvasElement>) => {
    if (viewOnly) return;
    canvasRectRef.current = null;
    const tg = touchGestureRef.current;
    if (e.touches.length >= 2) {
      clearTouchLongPressTimer();
      if (tg.dragging) {
        const coords = fillNormCoords(tg.lastClientX, tg.lastClientY);
        const ws = controlWsRef.current;
        if (coords && ws && ws.readyState === WebSocket.OPEN) {
          mouseCoalescerRef.current?.onButtonTransition(0);
          inputSeqRef.current += 1;
          const seqId = inputSeqRef.current;
          sendControlRaw(
            'mouse_up',
            encodeMouseButtonControl(seqId, 'mouse_up', coords.x, coords.y, 'left'),
            seqId
          );
        }
        tg.dragging = false;
      }
      tg.multiTouch = true;
      tg.longPressArmed = false;
      return;
    }
    if (e.touches.length === 1) {
      const t0 = e.touches[0];
      clearTouchLongPressTimer();
      tg.active = true;
      tg.multiTouch = false;
      tg.longPressArmed = false;
      tg.dragging = false;
      tg.startClientX = t0.clientX;
      tg.startClientY = t0.clientY;
      tg.lastClientX = t0.clientX;
      tg.lastClientY = t0.clientY;
      tg.startAt = performance.now();
      tg.timerId = window.setTimeout(() => {
        tg.timerId = null;
        if (tg.active && !tg.multiTouch && !tg.dragging) {
          tg.longPressArmed = true;
        }
      }, 400);
    }
  };

  const handleTouchMove = (e: React.TouchEvent<HTMLCanvasElement>) => {
    if (viewOnly) return;
    const tg = touchGestureRef.current;
    if (!tg.active || tg.multiTouch || e.touches.length !== 1) return;
    const t0 = e.touches[0];
    tg.lastClientX = t0.clientX;
    tg.lastClientY = t0.clientY;
    const dist = Math.hypot(t0.clientX - tg.startClientX, t0.clientY - tg.startClientY);
    if (!tg.dragging && dist >= 10) {
      e.preventDefault();
      clearTouchLongPressTimer();
      tg.longPressArmed = false;
      tg.dragging = true;
      const startCoords = fillNormCoords(tg.startClientX, tg.startClientY);
      const ws = controlWsRef.current;
      if (startCoords && ws && ws.readyState === WebSocket.OPEN) {
        mouseCoalescerRef.current?.onButtonTransition(1);
        inputSeqRef.current += 1;
        const seqId = inputSeqRef.current;
        sendControlRaw(
          'mouse_down',
          encodeMouseButtonControl(seqId, 'mouse_down', startCoords.x, startCoords.y, 'left'),
          seqId
        );
      }
    }
    if (tg.dragging) {
      e.preventDefault();
      const coords = fillNormCoords(t0.clientX, t0.clientY);
      if (!coords) return;
      const coalescer = mouseCoalescerRef.current;
      if (coalescer) {
        coalescer.enqueue({ nx: coords.x, ny: coords.y, buttons: 1 });
      } else {
        emitMouseMoveSample(coords.x, coords.y, 1);
      }
    }
  };

  const handleTouchEnd = (e: React.TouchEvent<HTMLCanvasElement>) => {
    const tg = touchGestureRef.current;
    if (e.touches.length > 0) return;
    clearTouchLongPressTimer();
    if (!tg.active || viewOnly) {
      tg.active = false;
      return;
    }
    const ws = controlWsRef.current;
    if (!tg.multiTouch && ws && ws.readyState === WebSocket.OPEN) {
      if (tg.dragging) {
        e.preventDefault();
        mouseCoalescerRef.current?.onButtonTransition(0);
        const coords = fillNormCoords(tg.lastClientX, tg.lastClientY);
        if (coords) {
          inputSeqRef.current += 1;
          const seqId = inputSeqRef.current;
          sendControlRaw(
            'mouse_up',
            encodeMouseButtonControl(seqId, 'mouse_up', coords.x, coords.y, 'left'),
            seqId
          );
        }
      } else if (tg.longPressArmed || performance.now() - tg.startAt >= 400) {
        e.preventDefault();
        const coords = fillNormCoords(tg.startClientX, tg.startClientY);
        if (coords) {
          inputSeqRef.current += 1;
          const seqId = inputSeqRef.current;
          sendControlRaw(
            'right_click',
            `{"id":${seqId},"type":"right_click","nx":${coords.x},"ny":${coords.y},"button":"right","clickCount":1}`,
            seqId
          );
        }
      }
    }
    tg.active = false;
    tg.multiTouch = false;
    tg.longPressArmed = false;
    tg.dragging = false;
  };

  const handleTouchCancel = () => {
    const tg = touchGestureRef.current;
    clearTouchLongPressTimer();
    if (tg.dragging && !viewOnly) {
      mouseCoalescerRef.current?.onButtonTransition(0);
      const coords = fillNormCoords(tg.lastClientX, tg.lastClientY);
      const ws = controlWsRef.current;
      if (coords && ws && ws.readyState === WebSocket.OPEN) {
        inputSeqRef.current += 1;
        const seqId = inputSeqRef.current;
        sendControlRaw(
          'mouse_up',
          encodeMouseButtonControl(seqId, 'mouse_up', coords.x, coords.y, 'left'),
          seqId
        );
      }
    }
    tg.active = false;
    tg.multiTouch = false;
    tg.longPressArmed = false;
    tg.dragging = false;
  };

  const releaseAllDesktopInputs = useCallback(() => {
    clearTouchLongPressTimer();
    touchGestureRef.current.active = false;
    touchGestureRef.current.dragging = false;
    touchGestureRef.current.longPressArmed = false;
    canvasRectRef.current = null;
    activeButtonsRef.current.clear();
    physicalCtrlHeldRef.current = false;
    pinchControllerRef.current?.end('cancelled');
    mouseCoalescerRef.current?.reset();
    lastSentMoveRef.current.valid = false;
    resetPendingWheel();
    sendControl({ type: 'release_all' });
  }, [clearTouchLongPressTimer, resetPendingWheel, sendControl]);

  const handleKeyDown = (e: React.KeyboardEvent<HTMLElement>) => {
    if (e.key === 'Control' || e.code === 'ControlLeft' || e.code === 'ControlRight') {
      physicalCtrlHeldRef.current = true;
    }
    if (
      isImeComposingKeyEvent(composingRef.current, {
        isComposing: e.nativeEvent.isComposing,
        key: e.key,
        keyCode: e.keyCode,
      })
    ) {
      return;
    }
    e.preventDefault();
    const ws = controlWsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    inputSeqRef.current += 1;
    const seqId = inputSeqRef.current;
    const basePayload = encodeKeyControl(
      seqId,
      'key_down',
      e.key,
      e.code,
      e.shiftKey,
      e.ctrlKey,
      e.altKey,
      e.metaKey
    );
    const payload = e.repeat ? `${basePayload.slice(0, -1)},"repeat":true}` : basePayload;
    sendControlRaw('key_down', payload, seqId);
  };

  const handleKeyUp = (e: React.KeyboardEvent<HTMLElement>) => {
    if (e.key === 'Control' || e.code === 'ControlLeft' || e.code === 'ControlRight') {
      physicalCtrlHeldRef.current = false;
    }
    if (
      isImeComposingKeyEvent(composingRef.current, {
        isComposing: e.nativeEvent.isComposing,
        key: e.key,
        keyCode: e.keyCode,
      })
    ) {
      return;
    }
    e.preventDefault();
    const ws = controlWsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    inputSeqRef.current += 1;
    const seqId = inputSeqRef.current;
    sendControlRaw(
      'key_up',
      encodeKeyControl(seqId, 'key_up', e.key, e.code, e.shiftKey, e.ctrlKey, e.altKey, e.metaKey),
      seqId
    );
  };

  const sendShortcut = (key: string, mods: { meta?: boolean; ctrl?: boolean; alt?: boolean; shift?: boolean } = {}) => {
    const ws = controlWsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      inputSeqRef.current += 1;
      const seqId = inputSeqRef.current;
      sendControlRaw(
        'shortcut',
        encodeShortcutControl(seqId, key, Boolean(mods.meta), Boolean(mods.ctrl), Boolean(mods.alt), Boolean(mods.shift)),
        seqId
      );
    }
    setShowKeysPopover(false);
  };

  const toggleFullscreen = () => {
    if (document.fullscreenElement) {
      setIsFullscreen(false);
      document.exitFullscreen?.().catch(() => {
        setIsFullscreen(Boolean(document.fullscreenElement));
      });
    } else if (stageRef.current?.requestFullscreen) {
      setIsFullscreen(true);
      stageRef.current.requestFullscreen().catch(() => {
        setIsFullscreen(Boolean(document.fullscreenElement));
      });
    }
  };

  // Autofill helpers
  const loadAutofillAudit = useCallback(async () => {
    try {
      const q = target && target !== 'local' ? `?target=${encodeURIComponent(target)}` : '';
      const res = await apiJson<{ events?: AuditEvent[] }>(`/api/autofill/audit${q}`);
      if (!disconnectedRef.current) {
        setAuditEvents(Array.isArray(res.events) ? res.events.slice(0, 6) : []);
      }
    } catch {
      // ignore
    }
  }, [target]);

  const handleProbeAutofill = async () => {
    setProbing(true);
    void loadAutofillAudit();
    try {
      const q = target && target !== 'local' ? `?target=${encodeURIComponent(target)}` : '';
      const res = await apiJson<AutofillMatchResponse>(`/api/autofill/match${q}`, {
        method: 'POST',
        body: JSON.stringify({}),
      });
      if (!disconnectedRef.current) {
        setMatchData(res);
      }
    } catch (err) {
      if (!disconnectedRef.current) {
        onToast(t('afTitle'), err instanceof Error ? err.message : 'Probe failed', 'error');
      }
    } finally {
      if (!disconnectedRef.current) {
        setProbing(false);
      }
    }
  };

  const handleIssueChallenge = async (candidate: AutofillCandidate) => {
    if (!matchData?.focus) return;
    try {
      const q = target && target !== 'local' ? `?target=${encodeURIComponent(target)}` : '';
      const res = await apiJson<{ challenge: AutofillChallenge }>(`/api/autofill/challenge${q}`, {
        method: 'POST',
        body: JSON.stringify({
          itemId: candidate.item.id,
          mode: fillMode,
          focus: matchData.focus,
        }),
      });
      if (!disconnectedRef.current && res.challenge) {
        setPendingChallenge({ challenge: res.challenge, candidate });
      }
    } catch (err) {
      if (!disconnectedRef.current) {
        onToast(t('afTitle'), err instanceof Error ? err.message : 'Challenge failed', 'error');
      }
    }
  };

  const handleExecuteFill = async () => {
    if (!pendingChallenge) return;
    setExecutingFill(true);
    try {
      const q = target && target !== 'local' ? `?target=${encodeURIComponent(target)}` : '';
      const res = await apiJson<{ result?: { success?: boolean; errorCode?: string; errorMessage?: string } }>(
        `/api/autofill/execute${q}`,
        {
          method: 'POST',
          body: JSON.stringify({
            challengeId: pendingChallenge.challenge.challengeId,
            nonce: pendingChallenge.challenge.nonce,
            itemId: pendingChallenge.candidate.item.id,
            mode: fillMode,
            confirmedBy: 'web-user',
            submit: autoSubmit,
          }),
        }
      );
      if (disconnectedRef.current) return;
      if (res.result?.success === false) {
        onToast(t('afTitle'), res.result.errorMessage || res.result.errorCode || 'Autofill rejected', 'error');
      } else {
        onToast(t('afTitle'), t('afFilledOk'), 'ok');
      }
      setPendingChallenge(null);
      void loadAutofillAudit();
    } catch (err) {
      if (!disconnectedRef.current) {
        onToast(t('afTitle'), err instanceof Error ? err.message : 'Execute failed', 'error');
      }
    } finally {
      if (!disconnectedRef.current) {
        setExecutingFill(false);
      }
    }
  };

  const codecLabel =
    status === 'http'
      ? 'HTTP'
      : activeCodec === 'hevc'
      ? 'HEVC'
      : activeCodec === 'h264'
      ? 'H.264'
      : 'JPEG';

  const healthDockLabels = useMemo<DesktopHealthDockLabels>(
    () => ({
      smoothTitle: t('deskHealthSmoothTitle'),
      jitterTitle: t('deskHealthJitterTitle'),
      lagTitle: t('deskHealthLagTitle'),
      reconnectingTitle: t('deskHealthReconnectingTitle'),
      smoothCause: t('deskHealthSmoothCause'),
      jitterCause: t('deskHealthJitterCause'),
      lagCause: t('deskHealthLagCause'),
      reconnectingCause: t('deskHealthReconnectingCause'),
      reconnectingShort: t('deskHealthReconnectingShort'),
      idleShort: t('deskHealthIdleShort'),
      liveStreamFallback: t('deskHealthLiveFallback'),
      waitingKeyframe: t('deskHealthWaitingKeyframe'),
      peakLabel: t('deskHealthPeak'),
      dropsLabel: t('deskHealthDrops'),
      noDropsLabel: t('deskHealthNoDrops'),
      controlsBtn: t('deskHealthControlsBtn'),
      retryBtn: t('deskHealthRetryBtn'),
      inspectBtn: t('deskHealthInspectBtn'),
      dismissLabel: t('deskHealthDismissLabel'),
      diagAriaLabel: t('deskHealthDiagAriaLabel'),
      closeLabel: t('close'),
      fpsLabel: t('deskFps'),
      latencyLabel: t('deskHealthLatency'),
      bitrateLabel: t('deskHealthBitrate'),
      drops30sLabel: t('deskHealthDrops30s'),
      trend30sLabel: t('deskHealthTrend30s'),
      smoothModeOnBtn: t('deskHealthSmoothModeOnBtn'),
      lowerQualityBtn: t('deskHealthLowerQualityBtn'),
      reconnectNowBtn: t('deskHealthReconnectNowBtn'),
      refreshBtn: t('refresh'),
      openControlsLabel: t('deskOpenControls'),
      openControlsSub: t('deskHealthOpenControlsSub'),
    }),
    [t]
  );

  return (
    <div className="desktop-workspace" ref={stageRef}>
      {/* Pebble Native Connection Health Dock (A + C + Soft-Jade Pebble above 3-bar sliver) */}
      <DesktopHealthDock
        brand="prd"
        edgeSide={edgeSide}
        connectionState={status}
        fps={healthSnap.fps}
        rttMs={healthSnap.rttMs}
        droppedFramesDelta={healthSnap.deltaDrops}
        stallGapMs={healthSnap.stallGapMs}
        resolution={healthSnap.resolution}
        transportLabel={codecLabel}
        viewOnly={viewOnly}
        hasAlert={status === 'error' || status === 'disconnected'}
        drawerOpen={drawerOpen}
        keyboardOpen={showKeysBarVisibly}
        samples={healthSamples}
        lowQualityActive={preset === 'low' || fps <= 30}
        anchorClassName={`stage-edge-zone stage-edge-${edgeSide}`}
        ariaLabel={t('deskOpenControls')}
        title={t('deskControlCenter')}
        labels={healthDockLabels}
        onOpenDrawer={() => setDrawerOpen(true)}
        onEdgeSideChange={setEdgeSidePersisted}
        onLongPressPill={() => {
          if (viewOnly) return;
          setShowKeysPopover(true);
          if (softKeyboard.isCoarsePointer) {
            imeInputRef.current?.focus({ preventScroll: true });
          }
        }}
        onLowerQuality={() => {
          userOverrodePresetRef.current = true;
          userOverrodeFpsRef.current = true;
          setPreset('low');
          setFps(30);
          onToast?.('30 fps · Low');
        }}
        onRefreshStream={() => setReconnectNonce((n) => n + 1)}
      />

      {/* Scheme B1 Control Center Drawer Backdrop */}
      {drawerOpen && (
        <div
          className="stage-drawer-backdrop"
          aria-hidden="true"
          onClick={() => setDrawerOpen(false)}
        />
      )}

      {/* Scheme B1 Control Center Drawer (kept mounted so ref-driven telemetry never drops) */}
      <aside
        className={`stage-drawer stage-drawer-${edgeSide}${drawerOpen ? ' is-open' : ''}`}
        role="dialog"
        aria-label={t('deskControlCenter')}
        aria-hidden={!drawerOpen}
      >
        <div className="stage-drawer-grabber" aria-hidden="true" />
        <div className="stage-drawer-head">
          <button
            type="button"
            className="stage-drawer-title-wrap stage-drawer-title-btn"
            aria-expanded={showInlineDiag}
            onClick={() => setShowInlineDiag((v) => !v)}
          >
            <span
              className={`stage-drawer-dot${status === 'live' || status === 'http' ? (viewOnly ? ' is-warn' : ' is-ok') : status === 'connecting' ? ' is-warn' : ' is-err'}`}
              aria-hidden="true"
            />
            <div className="stage-drawer-meta">
              <span className="stage-drawer-host">{targetLabel}</span>
              <span className="stage-drawer-telemetry mono">
                {codecLabel}
                <span ref={fpsStatRef} />
                <span ref={resStatRef} />
                <span>{showInlineDiag ? ' ▴' : ' ▾'}</span>
              </span>
            </div>
          </button>
          <div className="stage-drawer-head-actions">
            <button
              type="button"
              className="stage-drawer-close"
              aria-label={t('deskRefreshKeyframe')}
              title={t('deskRefreshKeyframe')}
              onClick={() => {
                sendControl({ type: 'refresh_keyframe' });
                setDrawerOpen(false);
              }}
            >
              <IconRefresh size={14} />
            </button>
            <button
              type="button"
              className="stage-drawer-close"
              aria-label={t('close')}
              onClick={() => setDrawerOpen(false)}
            >
              <IconClose size={15} />
            </button>
          </div>
        </div>

        <div className="stage-drawer-body">
          {guestRestriction && (
            <div className="guest-status-strip" role="status" aria-live="polite" data-testid="guest-status-strip">
              <span className="guest-sec-dot is-warn" aria-hidden="true" />
              <span className="guest-status-strip-text">
                {guestRestriction === 'paused'
                  ? guestText('GUEST_HOST_PAUSED')
                  : guestRestriction === 'preempted'
                  ? guestText('GUEST_CONTROL_PREEMPTED')
                  : t('deskViewOnlyMode')}
              </span>
              {Array.isArray(guestPrivacyApps) && guestPrivacyApps.length > 0 && (
                <span className="guest-status-strip-sub">
                  {guestText('guest_privacy_shutter_active', undefined, { apps: guestPrivacyApps.join(', ') })}
                </span>
              )}
            </div>
          )}

          {showInlineDiag && (
            <div className="stage-drawer-section stage-drawer-diag-grid">
              <div>
                <div className="stage-drawer-label">FPS</div>
                <div className="mono">{Math.round(healthSnap.fps)}</div>
              </div>
              <div>
                <div className="stage-drawer-label">RTT</div>
                <div className="mono">
                  {healthSnap.rttMs !== null
                    ? healthSnap.rttMs === 0
                      ? '<1ms'
                      : `${Math.round(healthSnap.rttMs)}ms`
                    : '—'}
                </div>
              </div>
              <div>
                <div className="stage-drawer-label">Codec</div>
                <div className="mono">{codecLabel || 'Auto'}</div>
              </div>
            </div>
          )}

          <div className="stage-drawer-tiles">
            <button
              type="button"
              className={`stage-tile${showKeysBarVisibly ? ' is-active' : ''}`}
              aria-pressed={showKeysBarVisibly}
              onClick={() => {
                setShowAutofill(false);
                setDrawerOpen(false);
                if (showKeysBarVisibly || showKeysPopover) {
                  dismissDesktopKeysBar();
                } else if (!viewOnly) {
                  setShowKeysPopover(true);
                  if (softKeyboard.isCoarsePointer) {
                    imeInputRef.current?.focus({ preventScroll: true });
                  }
                }
              }}
            >
              <IconKeyboard size={16} />
              <span className="stage-tile-label">{t('deskKeys')}</span>
            </button>

            <button
              type="button"
              className={`stage-tile${showAutofill ? ' is-active' : ''}`}
              aria-pressed={showAutofill}
              onClick={() => {
                const next = !showAutofill;
                setShowAutofill(next);
                setShowKeysPopover(false);
                setDrawerOpen(false);
                if (next) {
                  handleProbeAutofill();
                }
              }}
            >
              <IconKey size={16} />
              <span className="stage-tile-label">{t('deskAutofill')}</span>
            </button>

            <button
              type="button"
              className={`stage-tile${isFullscreen ? ' is-active' : ''}`}
              aria-pressed={isFullscreen}
              onClick={() => {
                toggleFullscreen();
                setDrawerOpen(false);
              }}
            >
              <IconFullscreen size={16} />
              <span className="stage-tile-label">
                {isFullscreen ? t('deskExitFullscreen') : t('deskFullscreen')}
              </span>
            </button>

            <button
              type="button"
              className={`stage-tile${viewOnly ? ' is-active' : ''}`}
              aria-pressed={viewOnly}
              onClick={() => setViewOnly((v) => !v)}
            >
              <IconEye size={16} />
              <span className="stage-tile-label">{viewOnly ? 'View-Only' : 'Control'}</span>
            </button>
          </div>

          {!viewOnly && (
            <fieldset className="stage-drawer-section stage-drawer-fieldset">
              <legend className="stage-drawer-label">{t('desktop_remote_spaces')}</legend>
              <div className="stage-chip-group" role="group" aria-label={t('desktop_remote_spaces')}>
                <button
                  type="button"
                  className="stage-chip"
                  title={t('desktop_space_left')}
                  onClick={() => sendControl({ type: 'gesture', gesture: 'space_left' })}
                >
                  {t('desktop_space_left')}
                </button>
                <button
                  type="button"
                  className="stage-chip"
                  title={t('desktop_mission_control')}
                  onClick={() => {
                    sendControl({ type: 'gesture', gesture: 'mission_control' });
                    setDrawerOpen(false);
                  }}
                >
                  {t('desktop_mission_control')}
                </button>
                <button
                  type="button"
                  className="stage-chip"
                  title={t('desktop_space_right')}
                  onClick={() => sendControl({ type: 'gesture', gesture: 'space_right' })}
                >
                  {t('desktop_space_right')}
                </button>
              </div>
            </fieldset>
          )}

          {displays.length > 1 && (
            <fieldset className="stage-drawer-section stage-drawer-fieldset">
              <legend className="stage-drawer-label">{t('deskDisplay')}</legend>
              <div className="stage-chip-group" role="radiogroup" aria-label={t('deskDisplay')}>
                {displays.map((d, idx) => (
                  <button
                    key={d.id}
                    type="button"
                    role="radio"
                    className={`stage-chip${selectedDisplay === d.id ? ' is-active' : ''}`}
                    aria-checked={selectedDisplay === d.id}
                    onClick={() => {
                      setSelectedDisplay(d.id);
                      sendControl({ type: 'switch_display', displayId: d.id });
                    }}
                  >
                    {idx + 1}
                  </button>
                ))}
              </div>
            </fieldset>
          )}

          <fieldset className="stage-drawer-section stage-drawer-fieldset">
            <legend className="stage-drawer-label">{t('deskQuality')}</legend>
            <div className="stage-chip-group" role="radiogroup" aria-label={t('deskQuality')}>
              {(['auto', 'low', 'medium', 'high'] as const).map((q) => (
                <button
                  key={q}
                  type="button"
                  role="radio"
                  className={`stage-chip${preset === q ? ' is-active' : ''}`}
                  aria-checked={preset === q}
                  onClick={() => {
                    userOverrodePresetRef.current = true;
                    setPreset(q);
                  }}
                >
                  {q.charAt(0).toUpperCase() + q.slice(1)}
                </button>
              ))}
            </div>
          </fieldset>

          <fieldset className="stage-drawer-section stage-drawer-fieldset">
            <legend className="stage-drawer-label">{t('deskFps')}</legend>
            <div className="stage-chip-group" role="radiogroup" aria-label={t('deskFps')}>
              {[15, 30, 60, 120].map((v) => (
                <button
                  key={v}
                  type="button"
                  role="radio"
                  className={`stage-chip${fps === v ? ' is-active' : ''}`}
                  aria-checked={fps === v}
                  onClick={() => {
                    userOverrodeFpsRef.current = true;
                    setFps(v);
                  }}
                >
                  {v}
                </button>
              ))}
            </div>
          </fieldset>
        </div>

        <div className="stage-drawer-foot">
          <button
            type="button"
            className="stage-drawer-danger"
            onClick={() => {
              if (disconnectArmed) {
                setDisconnectArmed(false);
                setDrawerOpen(false);
                handleDisconnect();
              } else {
                setDisconnectArmed(true);
              }
            }}
          >
            {disconnectArmed ? `${t('disconnect')}?` : t('disconnect')}
          </button>
        </div>
      </aside>

      {/* Quick Keys & Clipboard Popover (on touch devices, strictly follows actual soft keyboard) */}
      {showKeysBarVisibly && (
        <div
          className={`stage-popover${softKeyboard.isCoarsePointer ? ' is-touch-kbd' : ''}`}
          role="dialog"
          aria-label={t('deskKeys')}
          style={softKeyboard.isCoarsePointer ? softKbdStyle : undefined}
        >
          <div className="modal-header">
            <span className="section-title">{t('deskQuickKeysTitle')}</span>
            <button
              type="button"
              className="btn btn-ghost btn-icon btn-sm"
              aria-label={t('close')}
              onClick={dismissDesktopKeysBar}
            >
              <IconClose size={15} />
            </button>
          </div>
          <div className="quick-keys-grid" onMouseDown={(e) => e.preventDefault()}>
            <button type="button" className="btn btn-sm" onClick={() => sendShortcut('Escape')}>
              Esc
            </button>
            <button type="button" className="btn btn-sm" onClick={() => sendShortcut('Tab')}>
              Tab
            </button>
            {isMacOSPlatform(targetOs) ? (
              <>
                <button type="button" className="btn btn-sm" onClick={() => sendShortcut('c', { meta: true })}>
                  Cmd+C
                </button>
                <button type="button" className="btn btn-sm" onClick={() => sendShortcut('v', { meta: true })}>
                  Cmd+V
                </button>
                <button type="button" className="btn btn-sm" onClick={() => sendShortcut('Space', { meta: true })}>
                  Spotlight
                </button>
              </>
            ) : (
              <>
                <button type="button" className="btn btn-sm" onClick={() => sendShortcut('c', { ctrl: true })}>
                  Ctrl+C
                </button>
                <button type="button" className="btn btn-sm" onClick={() => sendShortcut('v', { ctrl: true })}>
                  Ctrl+V
                </button>
                <button type="button" className="btn btn-sm" onClick={() => sendShortcut('Tab', { alt: true })}>
                  Alt+Tab
                </button>
              </>
            )}
            <button type="button" className="btn btn-sm" onClick={() => sendControl({ type: 'lock_screen' })}>
              Lock
            </button>
          </div>

          <div className="field">
            <span className="field-label">{t('deskClipboardTitle')}</span>
            <textarea
              className="textarea"
              rows={3}
              value={clipboardText}
              onChange={(e) => setClipboardText(e.target.value)}
              placeholder={t('deskClipboardPlaceholder')}
            />
            <div className="page-actions">
              <button
                type="button"
                className="btn btn-sm btn-primary"
                onClick={() => {
                  sendControl({ type: 'clipboard_set', text: clipboardText });
                  onToast(t('deskClipboardTitle'), t('deskClipboardSend'), 'ok');
                }}
              >
                {t('deskClipboardSend')}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => sendControl({ type: 'clipboard_get' })}
              >
                {t('deskClipboardPull')}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Autofill Drawer */}
      {showAutofill && (
        <aside className="autofill-drawer" aria-label={t('afTitle')}>
          <div className="autofill-drawer-header">
            <span className="section-title">{t('afTitle')}</span>
            <div className="page-actions">
              <button
                type="button"
                className="btn btn-sm"
                onClick={handleProbeAutofill}
                disabled={probing}
              >
                <IconRefresh size={14} />
                <span>{t('afProbe')}</span>
              </button>
              <button
                type="button"
                className="btn btn-ghost btn-icon btn-sm"
                aria-label={t('close')}
                onClick={() => setShowAutofill(false)}
              >
                <IconClose size={15} />
              </button>
            </div>
          </div>

          <div className="autofill-drawer-body">
            {matchData?.focus ? (
              <div className="card">
                <div className="section-header autofill-card-head">
                  <span className="setting-label">{matchData.focus.app || 'Active Window'}</span>
                  <span className={`badge ${matchData.isSecureField ? 'badge-ok' : 'badge-warn'}`}>
                    {matchData.isSecureField ? t('afSecureField') : t('afNonSecureField')}
                  </span>
                </div>
                <div className="setting-desc">
                  {matchData.focus.windowTitle || matchData.focus.url || '—'}
                </div>
              </div>
            ) : (
              <p className="page-subtitle">{t('afNoFocus')}</p>
            )}

            <label className="field">
              <span className="field-label">{t('afModeLabel')}</span>
              <select
                className="select select-sm"
                value={fillMode}
                onChange={(e) => setFillMode(e.target.value)}
              >
                <option value="password_only">{t('afModePasswordOnly')}</option>
                <option value="user_pass">{t('afModeUserPass')}</option>
                <option value="user_pass_totp">{t('afModeUserPassTotp')}</option>
                <option value="totp_only">{t('afModeTotpOnly')}</option>
              </select>
            </label>

            <label className="setting-row autofill-autosubmit-row">
              <span className="setting-label">{t('afAutoSubmit')}</span>
              <input
                type="checkbox"
                role="switch"
                className="stage-native-switch"
                checked={autoSubmit}
                onChange={(e) => setAutoSubmit(e.target.checked)}
              />
            </label>

            <div>
              <div className="section-header">
                <span className="section-title">{t('afCandidates')}</span>
              </div>
              {matchData?.match?.candidates?.length ? (
                <div className="vault-list">
                  {matchData.match.candidates
                    .filter((cand) => Boolean(cand?.item?.id))
                    .map((cand) => (
                    <div key={cand.item.id} className="vault-kv-row">
                      <div className="vault-kv-info">
                        <span className="vault-row-title">{cand.item.title || cand.item.id}</span>
                        <span className="vault-row-sub">
                          {cand.item.username || cand.reason || '—'}
                          {cand.lowConfidence ? ' · low confidence' : ''}
                        </span>
                      </div>
                      <button
                        type="button"
                        className="btn btn-sm btn-primary"
                        onClick={() => handleIssueChallenge(cand)}
                      >
                        {t('afFillBtn')}
                      </button>
                    </div>
                  ))}
                </div>
              ) : (
                <p className="page-subtitle">{t('afNoCandidates')}</p>
              )}
            </div>

            <div>
              <div className="section-header">
                <span className="section-title">{t('afAuditTitle')}</span>
              </div>
              {auditEvents.length === 0 ? (
                <p className="page-subtitle">{t('afNoAudit')}</p>
              ) : (
                <div className="vault-list">
                  {auditEvents.map((ev, idx) => (
                    <div key={idx} className="vault-kv-row">
                      <div className="vault-kv-info">
                        <span className="vault-row-title">{ev.itemTitle || ev.action || 'Autofill'}</span>
                        <span className="vault-row-sub">
                          {ev.outcome || '—'} · {ev.mode || '—'}
                        </span>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </aside>
      )}

      {/* Remote Desktop Canvas Stage */}
      <div className="desktop-stage">
        {!viewOnly && (
          <textarea
            ref={imeInputRef}
            id="deskImeProxy"
            className="desk-ime-proxy"
            aria-label={t('deskImeInput')}
            autoComplete="off"
            autoCorrect="off"
            autoCapitalize="off"
            spellCheck={false}
            tabIndex={-1}
            onCompositionStart={handleCompositionStart}
            onCompositionEnd={handleCompositionEnd}
            onInput={handleImeInput}
            onKeyDown={handleKeyDown}
            onKeyUp={handleKeyUp}
            onFocus={() => setImeFocused(true)}
            onBlur={(e) => {
              setImeFocused(false);
              composingRef.current = false;
              e.currentTarget.value = '';
              releaseAllDesktopInputs();
              if (softKeyboard.isCoarsePointer && !softKeyboard.open) {
                setShowKeysPopover(false);
              }
            }}
          />
        )}
        <canvas
          ref={canvasRef}
          className={frameRevealed ? 'desktop-canvas desktop-canvas-revealed' : 'desktop-canvas'}
          style={{ cursor: remoteCursorCss }}
          tabIndex={0}
          onContextMenu={(e) => e.preventDefault()}
          onMouseEnter={() => {
            canvasRectRef.current = null;
          }}
          onMouseLeave={() => {
            resetPendingWheel();
            pinchControllerRef.current?.end('ended');
          }}
          onMouseMove={handleMouseMove}
          onMouseDown={(e) => {
            audioPlayerRef.current?.resume();
            handleMouseDown(e);
          }}
          onMouseUp={handleMouseUp}
          onTouchStart={(e) => {
            audioPlayerRef.current?.resume();
            handleTouchStart(e);
          }}
          onTouchMove={handleTouchMove}
          onTouchEnd={handleTouchEnd}
          onTouchCancel={handleTouchCancel}
          onKeyDown={(e) => {
            audioPlayerRef.current?.resume();
            handleKeyDown(e);
          }}
          onKeyUp={handleKeyUp}
          onBlur={releaseAllDesktopInputs}
        />

        {viewOnly && (status === 'live' || status === 'http') && (
          <div className="desktop-view-only-banner" role="status" aria-live="polite">
            <span className="desktop-view-only-text">
              {controlTakenOver ? t('deskViewOnlyTakenOver') : t('deskViewOnlyMode')}
            </span>
            <button
              type="button"
              className="btn btn-primary btn-xs desktop-takeover-btn"
              onClick={handleTakeOverControl}
            >
              {t('deskTakeOverControl')}
            </button>
          </div>
        )}

        {status !== 'live' && status !== 'http' && (
          <div className="desktop-overlay">
            {status === 'connecting' ? (
              <div
                className={`connect-progress connect-phase-${connectPhase}`}
                role="progressbar"
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={connectPhase === 'ready' ? 100 : connectPhase === 'decoding' ? 78 : 34}
                aria-label={t('deskConnecting')}
              >
                <div className="connect-progress-track-wrap">
                  <div className="connect-progress-track">
                    <div className="connect-progress-fill" />
                  </div>
                  <div className="connect-progress-nodes" aria-hidden="true">
                    {[0, 1, 2].map((idx) => {
                      const phaseIdx = CONNECT_PHASE_ORDER[connectPhase];
                      const isDone = idx < phaseIdx || connectPhase === 'ready';
                      const isActive = idx === phaseIdx && connectPhase !== 'ready';
                      const cls = isDone
                        ? 'connect-node connect-node-done'
                        : isActive
                        ? 'connect-node connect-node-active'
                        : 'connect-node';
                      return <span key={idx} className={cls} />;
                    })}
                  </div>
                </div>
                <div className="connect-progress-meta">
                  <span className="connect-progress-label">
                    {localizedServerStageLabel(serverStage, t) ??
                      (connectPhase === 'decoding' ? t('deskWaitingFrame') : t('deskConnecting'))}
                  </span>
                  <span className="connect-progress-pct mono">{CONNECT_PHASE_PCT[connectPhase]}</span>
                </div>
              </div>
            ) : (
              <>
                <div className="desktop-overlay-title">
                  {pausedForHidden
                    ? t('desktop_stream_paused')
                    : status === 'error'
                    ? errorText || t('deskDisconnected')
                    : t('deskWaitingFrame')}
                </div>
                <div className="desktop-overlay-desc">{targetLabel}</div>
              </>
            )}
            <div className="page-actions">
              <button
                type="button"
                className="btn btn-primary btn-sm"
                onClick={() => {
                  setStatus('connecting');
                  setConnectPhase('handshake');
                  setServerStage('');
                  setFrameRevealed(false);
                  setErrorText('');
                  setForcedJpeg(false);
                  setReconnectNonce((n) => n + 1);
                }}
              >
                <IconRefresh size={14} />
                <span>{t('deskReconnect')}</span>
              </button>
              <button type="button" className="btn btn-sm" onClick={handleDisconnect}>
                {t('disconnect')}
              </button>
            </div>
          </div>
        )}
      </div>

      {/* Autofill Challenge Confirmation Modal */}
      {pendingChallenge && (
        <div className="modal-backdrop" onClick={() => setPendingChallenge(null)}>
          <div
            className="modal-panel"
            onClick={(e) => e.stopPropagation()}
            role="dialog"
            aria-modal="true"
            aria-label={t('afConfirmTitle')}
          >
            <div className="modal-header">
              <h2 className="modal-title">{t('afConfirmTitle')}</h2>
              <button
                type="button"
                className="btn btn-ghost btn-icon btn-sm"
                aria-label={t('close')}
                onClick={() => setPendingChallenge(null)}
              >
                <IconClose size={16} />
              </button>
            </div>
            <p className="page-subtitle">{t('afConfirmDesc')}</p>
            <div className="vault-kv-list">
              <div className="vault-kv-row">
                <div className="vault-kv-info">
                  <span className="vault-kv-label">{t('vaultFieldTitle')}</span>
                  <span className="vault-kv-value">{pendingChallenge.candidate.item.title}</span>
                </div>
              </div>
              <div className="vault-kv-row">
                <div className="vault-kv-info">
                  <span className="vault-kv-label">{t('afModeLabel')}</span>
                  <span className="vault-kv-value mono">{fillMode}</span>
                </div>
              </div>
            </div>
            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setPendingChallenge(null)}>
                {t('cancel')}
              </button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={handleExecuteFill}
                disabled={executingFill}
              >
                {t('afConfirmExecute')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
