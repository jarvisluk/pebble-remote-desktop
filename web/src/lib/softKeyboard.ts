export const MIN_SOFT_KEYBOARD_HEIGHT_PX = 120;
export const DISMISS_SOFT_KEYBOARD_HEIGHT_PX = 80;

export interface SoftKeyboardSample {
  isCoarsePointer: boolean;
  pageVisible: boolean;
  windowFocused: boolean;
  layoutHeight: number;
  baselineHeight: number;
  visualHeight: number;
  visualOffsetTop: number;
  virtualKeyboardHeight?: number;
  wasOpen: boolean;
}

export interface SoftKeyboardEvalResult {
  open: boolean;
  offsetBottom: number;
}

export function evaluateSoftKeyboardMetrics(sample: SoftKeyboardSample): SoftKeyboardEvalResult {
  if (!sample.isCoarsePointer || !sample.pageVisible || !sample.windowFocused) {
    return { open: false, offsetBottom: 0 };
  }

  const vkHeight = Math.max(0, sample.virtualKeyboardHeight ?? 0);
  const layoutDeficit = Math.max(0, sample.layoutHeight - (sample.visualHeight + sample.visualOffsetTop));
  const baselineDeficit = Math.max(0, sample.baselineHeight - (sample.visualHeight + sample.visualOffsetTop));
  const effectiveKeyboardHeight = Math.max(vkHeight, layoutDeficit, baselineDeficit);

  const threshold = sample.wasOpen ? DISMISS_SOFT_KEYBOARD_HEIGHT_PX : MIN_SOFT_KEYBOARD_HEIGHT_PX;
  if (effectiveKeyboardHeight < threshold) {
    return { open: false, offsetBottom: 0 };
  }

  const offsetBottom = Math.round(Math.max(vkHeight, layoutDeficit));
  return { open: true, offsetBottom };
}

export interface TouchAccessoryBarVisibilityInput {
  isCoarsePointer: boolean;
  isActive: boolean;
  isReadOnly?: boolean;
  isPageVisible: boolean;
  isSoftKeyboardOpen: boolean;
  isInputFocused: boolean;
}

export function shouldShowTouchAccessoryBar(input: TouchAccessoryBarVisibilityInput): boolean {
  if (!input.isCoarsePointer) return false;
  if (!input.isActive || input.isReadOnly) return false;
  if (!input.isPageVisible) return false;
  return input.isSoftKeyboardOpen && input.isInputFocused;
}
