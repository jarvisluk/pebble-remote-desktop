export interface TotpState {
  itemId: string;
  code: string;
  remainingSec: number;
  period: number;
  otpType: string;
}

export interface TotpStepResult {
  next: TotpState | null;
  shouldRefetch: boolean;
}

const DEFAULT_TOTP_PERIOD_SEC = 30;

/**
 * Pure countdown step for TOTP/Steam OTP entries.
 * Never triggers network I/O; callers inspect `shouldRefetch` to schedule refreshes.
 */
export function stepTotpCountdown(
  cur: TotpState | null,
  activeItemId: string,
): TotpStepResult {
  if (!cur || !activeItemId || cur.itemId !== activeItemId || cur.otpType === 'hotp') {
    return { next: cur, shouldRefetch: false };
  }
  const period = Number.isFinite(cur.period) && cur.period > 0 ? Math.floor(cur.period) : DEFAULT_TOTP_PERIOD_SEC;
  if (!Number.isFinite(cur.remainingSec) || cur.remainingSec <= 1) {
    return {
      next: { ...cur, period, remainingSec: period },
      shouldRefetch: true,
    };
  }
  return {
    next: { ...cur, period, remainingSec: Math.floor(cur.remainingSec) - 1 },
    shouldRefetch: false,
  };
}

/**
 * Guards async OTP responses against StrictMode double-mounts, item switches,
 * and out-of-order network completions.
 */
export function shouldApplyTotpResponse(
  requestGen: number,
  latestGen: number,
  requestedItemId: string,
  activeItemId: string | null | undefined,
  cancelled = false,
): boolean {
  if (cancelled) return false;
  if (requestGen !== latestGen) return false;
  if (!requestedItemId || !activeItemId) return false;
  return requestedItemId === activeItemId;
}
