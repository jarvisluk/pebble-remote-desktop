package com.jarvislu.pebbleremotedesktop.ui.screens

/**
 * Legacy compact-width breakpoint retained for cross-platform contract parity.
 * Android phones, foldables, and tablets all unify with iPadOS on the floating top pill.
 */
internal const val COMPACT_TOP_PILL_MAX_WIDTH_DP = 540f

/**
 * Deterministic action priority for Android system Back during remote desktop sessions:
 * showKeyboardBar -> isDrawerOpen -> showDiagnostics -> exitDesktopSession -> NONE.
 */
internal enum class RemoteDesktopBackAction {
    DISMISS_KEYBOARD,
    CLOSE_DRAWER,
    CLOSE_DIAGNOSTICS,
    EXIT_SESSION,
    NONE,
}

internal fun resolveRemoteDesktopBackAction(
    showKeyboardBar: Boolean,
    isDrawerOpen: Boolean,
    showDiagnostics: Boolean,
    isSessionOpen: Boolean,
): RemoteDesktopBackAction = when {
    showKeyboardBar -> RemoteDesktopBackAction.DISMISS_KEYBOARD
    isDrawerOpen -> RemoteDesktopBackAction.CLOSE_DRAWER
    showDiagnostics -> RemoteDesktopBackAction.CLOSE_DIAGNOSTICS
    isSessionOpen -> RemoteDesktopBackAction.EXIT_SESSION
    else -> RemoteDesktopBackAction.NONE
}

internal fun resolveCompactTopPillFpsText(
    isConnected: Boolean,
    measuredFps: Int,
): String? = if (isConnected && measuredFps > 0) {
    "$measuredFps FPS"
} else {
    null
}

/**
 * All Android touch viewports (phones, foldables, and tablets such as 1024dp × 768dp or
 * 1280dp × 800dp) unify with iPadOS on the floating mobile top control pill whenever an exit
 * handler is available, matching `resolvePebbleStageChromePresentation` in `PebbleStageChromeLayout`.
 */
internal fun shouldShowCompactTopPill(
    @Suppress("UNUSED_PARAMETER") viewportWidthDp: Float,
    hasExitHandler: Boolean,
): Boolean = hasExitHandler

/**
 * Intentional exits (`isExiting == true`) suppress the empty/paused overlay immediately so
 * tapping Exit Session or Back never flashes "Ready to Stream" while returning to Computers.
 */
internal fun shouldShowRemoteDesktopEmptyOverlay(
    hasRenderedFrame: Boolean,
    isExiting: Boolean,
): Boolean = !isExiting && !hasRenderedFrame

/**
 * Strict visibility gate for soft-keyboard accessory bars (Remote Desktop IME mode and Terminal):
 * visible only when editable, window-focused, IME is genuinely open, and this view owns focus
 * (or when explicit virtual PC Keyboard mode is active on Remote Desktop).
 */
internal fun shouldShowSoftKeyboardAccessoryBar(
    isReadOnly: Boolean,
    isWindowFocused: Boolean,
    isImeVisible: Boolean,
    isInputOwned: Boolean,
    isVirtualPcKeyboardMode: Boolean = false,
): Boolean {
    if (isReadOnly || !isWindowFocused) return false
    if (isVirtualPcKeyboardMode) return isInputOwned
    return isImeVisible && isInputOwned
}

internal fun shouldAutoDismissImeKeyboardRequest(
    isRequested: Boolean,
    isVirtualPcKeyboardMode: Boolean,
    wasImeVisible: Boolean,
    isImeVisible: Boolean,
): Boolean = isRequested && !isVirtualPcKeyboardMode && wasImeVisible && !isImeVisible
