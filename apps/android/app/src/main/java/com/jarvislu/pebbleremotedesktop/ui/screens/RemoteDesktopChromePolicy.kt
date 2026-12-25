package com.jarvislu.pebbleremotedesktop.ui.screens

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

internal fun shouldShowCompactTopPill(
    viewportWidthDp: Float,
    hasExitHandler: Boolean,
): Boolean = viewportWidthDp < COMPACT_TOP_PILL_MAX_WIDTH_DP && hasExitHandler

/**
 * Intentional exits (`isExiting == true`) suppress the empty/paused overlay immediately so
 * tapping Exit Session or Back never flashes "Ready to Stream" while returning to Computers.
 */
internal fun shouldShowRemoteDesktopEmptyOverlay(
    hasRenderedFrame: Boolean,
    isExiting: Boolean,
): Boolean = !isExiting && !hasRenderedFrame
