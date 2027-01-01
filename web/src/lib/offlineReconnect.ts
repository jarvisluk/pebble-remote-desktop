export const DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS = 3500;
export const DEFAULT_OFFLINE_PROBE_TIMEOUT_MS = 2500;

export interface OfflineReconnectDiagnostics {
  attempts: number;
  consecutiveFailures: number;
  lastFailureReason: string | null;
  recoveries: number;
  lastRecoveryDurationMs: number | null;
}

export interface OfflineReconnectProbeResult {
  ok: boolean;
  reason?: string;
}

export interface OfflineReconnectControllerOptions {
  intervalMs?: number;
  probeTimeoutMs?: number;
  probe: (signal: AbortSignal) => Promise<boolean | OfflineReconnectProbeResult>;
  onRecovered: (diagnostics: OfflineReconnectDiagnostics) => void;
  onDiagnostics?: (diagnostics: OfflineReconnectDiagnostics) => void;
  isHidden?: () => boolean;
  isCancelled?: () => boolean;
  now?: () => number;
  setIntervalFn?: (cb: () => void, ms: number) => unknown;
  clearIntervalFn?: (handle: unknown) => void;
  setTimeoutFn?: (cb: () => void, ms: number) => unknown;
  clearTimeoutFn?: (handle: unknown) => void;
}

export interface OfflineReconnectController {
  start(): void;
  stop(): void;
  setPaused(paused: boolean): void;
  probeNow(): Promise<boolean>;
  getDiagnostics(): OfflineReconnectDiagnostics;
  resetDiagnostics(): void;
}

function emptyDiagnostics(): OfflineReconnectDiagnostics {
  return {
    attempts: 0,
    consecutiveFailures: 0,
    lastFailureReason: null,
    recoveries: 0,
    lastRecoveryDurationMs: null,
  };
}

function errorReason(err: unknown, timedOut: boolean): string {
  if (timedOut) return 'timeout';
  if (err instanceof Error && err.message) return err.message;
  if (typeof err === 'string' && err) return err;
  return 'probe_error';
}

export function createOfflineReconnectController(
  options: OfflineReconnectControllerOptions,
): OfflineReconnectController {
  const intervalMs = options.intervalMs ?? DEFAULT_OFFLINE_RECONNECT_INTERVAL_MS;
  const probeTimeoutMs = options.probeTimeoutMs ?? DEFAULT_OFFLINE_PROBE_TIMEOUT_MS;
  const now = options.now ?? (() => Date.now());
  const setIntervalFn =
    options.setIntervalFn ?? ((cb, ms) => globalThis.setInterval(cb, ms));
  const clearIntervalFn =
    options.clearIntervalFn ?? ((handle) => globalThis.clearInterval(handle as ReturnType<typeof setInterval>));
  const setTimeoutFn =
    options.setTimeoutFn ?? ((cb, ms) => globalThis.setTimeout(cb, ms));
  const clearTimeoutFn =
    options.clearTimeoutFn ?? ((handle) => globalThis.clearTimeout(handle as ReturnType<typeof setTimeout>));

  let diagnostics: OfflineReconnectDiagnostics = emptyDiagnostics();
  let intervalHandle: unknown = null;
  let activeAbortController: AbortController | null = null;
  let activeTimeoutHandle: unknown = null;
  let started = false;
  let paused = false;
  let recovered = false;
  let inFlight = false;
  let offlineStartedAtMs: number | null = null;

  const snapshot = (): OfflineReconnectDiagnostics => ({ ...diagnostics });

  const emitDiagnostics = () => {
    options.onDiagnostics?.(snapshot());
  };

  const clearIntervalTimer = () => {
    if (intervalHandle !== null) {
      clearIntervalFn(intervalHandle);
      intervalHandle = null;
    }
  };

  const abortInFlight = () => {
    if (activeTimeoutHandle !== null) {
      clearTimeoutFn(activeTimeoutHandle);
      activeTimeoutHandle = null;
    }
    if (activeAbortController !== null) {
      activeAbortController.abort();
      activeAbortController = null;
    }
  };

  const ensureIntervalTimer = () => {
    if (!started || paused || recovered || intervalHandle !== null) return;
    intervalHandle = setIntervalFn(() => {
      void probeNow();
    }, intervalMs);
  };

  const probeNow = async (): Promise<boolean> => {
    if (!started || paused || recovered || inFlight) return false;
    if (options.isCancelled?.() || options.isHidden?.()) return false;

    if (offlineStartedAtMs === null) {
      offlineStartedAtMs = now();
    }

    inFlight = true;
    diagnostics.attempts += 1;
    emitDiagnostics();

    const ctrl = new AbortController();
    activeAbortController = ctrl;
    let timedOut = false;
    activeTimeoutHandle = setTimeoutFn(() => {
      timedOut = true;
      ctrl.abort();
    }, probeTimeoutMs);

    try {
      const raw = await options.probe(ctrl.signal);
      const ok = typeof raw === 'boolean' ? raw : raw.ok;
      const reason = typeof raw === 'boolean' ? 'probe_failed' : raw.reason || 'probe_failed';

      if (!started || paused || options.isCancelled?.()) {
        return false;
      }

      if (ok) {
        const startedAt = offlineStartedAtMs ?? now();
        diagnostics.recoveries += 1;
        diagnostics.lastRecoveryDurationMs = Math.max(0, now() - startedAt);
        diagnostics.consecutiveFailures = 0;
        diagnostics.lastFailureReason = null;
        recovered = true;
        started = false;
        offlineStartedAtMs = null;
        clearIntervalTimer();
        const snap = snapshot();
        options.onDiagnostics?.(snap);
        options.onRecovered(snap);
        return true;
      }

      diagnostics.consecutiveFailures += 1;
      diagnostics.lastFailureReason = reason;
      emitDiagnostics();
      return false;
    } catch (err) {
      if (!started || paused || options.isCancelled?.()) {
        return false;
      }
      diagnostics.consecutiveFailures += 1;
      diagnostics.lastFailureReason = errorReason(err, timedOut);
      emitDiagnostics();
      return false;
    } finally {
      if (activeTimeoutHandle !== null) {
        clearTimeoutFn(activeTimeoutHandle);
        activeTimeoutHandle = null;
      }
      if (activeAbortController === ctrl) {
        activeAbortController = null;
      }
      inFlight = false;
    }
  };

  return {
    start() {
      if (started) return;
      started = true;
      recovered = false;
      if (offlineStartedAtMs === null) {
        offlineStartedAtMs = now();
      }
      ensureIntervalTimer();
    },
    stop() {
      started = false;
      offlineStartedAtMs = null;
      clearIntervalTimer();
      abortInFlight();
    },
    setPaused(nextPaused: boolean) {
      if (paused === nextPaused) return;
      paused = nextPaused;
      if (paused) {
        clearIntervalTimer();
        abortInFlight();
      } else {
        ensureIntervalTimer();
      }
    },
    probeNow,
    getDiagnostics: snapshot,
    resetDiagnostics() {
      diagnostics = emptyDiagnostics();
      offlineStartedAtMs = started ? now() : null;
      emitDiagnostics();
    },
  };
}
