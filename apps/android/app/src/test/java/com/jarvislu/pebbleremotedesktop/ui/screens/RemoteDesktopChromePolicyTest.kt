package com.jarvislu.pebbleremotedesktop.ui.screens

import com.jarvislu.pebbleremotedesktop.ui.components.PebbleStageCompactTopPillConfig
import com.jarvislu.pebbleremotedesktop.ui.components.resolvePebbleStageChromePresentation
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteDesktopChromePolicyTest {

    @Test
    fun backHandlerPriorityKeyboardBeatsEverything() {
        assertEquals(
            RemoteDesktopBackAction.DISMISS_KEYBOARD,
            resolveRemoteDesktopBackAction(
                showKeyboardBar = true,
                isDrawerOpen = true,
                showDiagnostics = true,
                isSessionOpen = true,
            ),
        )
        assertEquals(
            RemoteDesktopBackAction.DISMISS_KEYBOARD,
            resolveRemoteDesktopBackAction(
                showKeyboardBar = true,
                isDrawerOpen = false,
                showDiagnostics = false,
                isSessionOpen = false,
            ),
        )
    }

    @Test
    fun backHandlerPriorityDrawerBeatsDiagnosticsAndExit() {
        assertEquals(
            RemoteDesktopBackAction.CLOSE_DRAWER,
            resolveRemoteDesktopBackAction(
                showKeyboardBar = false,
                isDrawerOpen = true,
                showDiagnostics = true,
                isSessionOpen = true,
            ),
        )
    }

    @Test
    fun backHandlerPriorityDiagnosticsBeatsExit() {
        assertEquals(
            RemoteDesktopBackAction.CLOSE_DIAGNOSTICS,
            resolveRemoteDesktopBackAction(
                showKeyboardBar = false,
                isDrawerOpen = false,
                showDiagnostics = true,
                isSessionOpen = true,
            ),
        )
    }

    @Test
    fun backHandlerPriorityExitsSessionOnlyWhenOverlaysClosed() {
        assertEquals(
            RemoteDesktopBackAction.EXIT_SESSION,
            resolveRemoteDesktopBackAction(
                showKeyboardBar = false,
                isDrawerOpen = false,
                showDiagnostics = false,
                isSessionOpen = true,
            ),
        )
        assertEquals(
            RemoteDesktopBackAction.NONE,
            resolveRemoteDesktopBackAction(
                showKeyboardBar = false,
                isDrawerOpen = false,
                showDiagnostics = false,
                isSessionOpen = false,
            ),
        )
    }

    @Test
    fun compactTopPillFpsTextBoundaries() {
        assertEquals("60 FPS", resolveCompactTopPillFpsText(isConnected = true, measuredFps = 60))
        assertEquals("1 FPS", resolveCompactTopPillFpsText(isConnected = true, measuredFps = 1))
        assertNull(resolveCompactTopPillFpsText(isConnected = true, measuredFps = 0))
        assertNull(resolveCompactTopPillFpsText(isConnected = true, measuredFps = -5))
        assertNull(resolveCompactTopPillFpsText(isConnected = false, measuredFps = 60))
    }

    @Test
    fun compactTopPillViewportAndConfigBoundaries() {
        // Android phones, foldables, and tablets all unify with iPadOS on the floating top pill.
        assertTrue(shouldShowCompactTopPill(viewportWidthDp = 390f, hasExitHandler = true))
        assertTrue(shouldShowCompactTopPill(viewportWidthDp = 539.9f, hasExitHandler = true))
        assertTrue(shouldShowCompactTopPill(viewportWidthDp = 540f, hasExitHandler = true))
        assertTrue(shouldShowCompactTopPill(viewportWidthDp = 820f, hasExitHandler = true))
        assertTrue(shouldShowCompactTopPill(viewportWidthDp = 1024f, hasExitHandler = true))
        assertTrue(shouldShowCompactTopPill(viewportWidthDp = 1280f, hasExitHandler = true))
        assertFalse(shouldShowCompactTopPill(viewportWidthDp = 390f, hasExitHandler = false))
        assertFalse(shouldShowCompactTopPill(viewportWidthDp = 1024f, hasExitHandler = false))

        var backCount = 0
        var kbCount = 0
        var menuCount = 0
        val cfg = PebbleStageCompactTopPillConfig(
            fpsText = resolveCompactTopPillFpsText(isConnected = true, measuredFps = 58),
            isKeyboardActive = true,
            backLabel = "Exit Session",
            keyboardLabel = "Keyboard",
            menuLabel = "Open Controls",
            onBack = { backCount++ },
            onToggleKeyboard = { kbCount++ },
            onOpenMenu = { menuCount++ },
        )
        assertEquals("58 FPS", cfg.fpsText)
        assertTrue(cfg.isKeyboardActive)
        assertEquals(3_500L, cfg.autoFadeDelayMs)
        cfg.onBack()
        cfg.onToggleKeyboard()
        cfg.onOpenMenu?.invoke()
        assertEquals(1, backCount)
        assertEquals(1, kbCount)
        assertEquals(1, menuCount)
    }

    @Test
    fun androidTabletChromeMatchesIPadTopPillAndBottomSheet() {
        val tabletPortrait = resolvePebbleStageChromePresentation(
            viewportWidthDp = 768f,
            viewportHeightDp = 1024f,
            hasCompactTopPill = true,
        )
        assertTrue(tabletPortrait.showCompactPill)
        assertTrue(tabletPortrait.useNativeCompactSheet)
        assertFalse(tabletPortrait.showEdgeAnchor)

        val tabletLandscape = resolvePebbleStageChromePresentation(
            viewportWidthDp = 1280f,
            viewportHeightDp = 800f,
            hasCompactTopPill = true,
        )
        assertTrue(tabletLandscape.showCompactPill)
        assertTrue(tabletLandscape.useNativeCompactSheet)
        assertFalse(tabletLandscape.showEdgeAnchor)

        val fallbackNoPill = resolvePebbleStageChromePresentation(
            viewportWidthDp = 1024f,
            viewportHeightDp = 768f,
            hasCompactTopPill = false,
        )
        assertFalse(fallbackNoPill.showCompactPill)
        assertTrue(fallbackNoPill.useNativeCompactSheet)
        assertTrue(fallbackNoPill.showEdgeAnchor)
    }

    @Test
    fun emptyOverlaySuppressedDuringIntentionalExitAndShownOnPassiveDisconnect() {
        assertFalse(
            shouldShowRemoteDesktopEmptyOverlay(
                hasRenderedFrame = false,
                isExiting = true,
            ),
        )
        assertFalse(
            shouldShowRemoteDesktopEmptyOverlay(
                hasRenderedFrame = true,
                isExiting = true,
            ),
        )
        assertTrue(
            shouldShowRemoteDesktopEmptyOverlay(
                hasRenderedFrame = false,
                isExiting = false,
            ),
        )
        assertFalse(
            shouldShowRemoteDesktopEmptyOverlay(
                hasRenderedFrame = true,
                isExiting = false,
            ),
        )
    }

    @Test
    fun softKeyboardAccessoryBarRequiresVisibleImeInImeModeAndAllowsVirtualPcMode() {
        assertTrue(
            shouldShowSoftKeyboardAccessoryBar(
                isReadOnly = false,
                isWindowFocused = true,
                isImeVisible = true,
                isInputOwned = true,
                isVirtualPcKeyboardMode = false,
            ),
        )
        assertFalse(
            shouldShowSoftKeyboardAccessoryBar(
                isReadOnly = false,
                isWindowFocused = true,
                isImeVisible = false,
                isInputOwned = true,
                isVirtualPcKeyboardMode = false,
            ),
        )
        assertFalse(
            shouldShowSoftKeyboardAccessoryBar(
                isReadOnly = false,
                isWindowFocused = false,
                isImeVisible = true,
                isInputOwned = true,
                isVirtualPcKeyboardMode = false,
            ),
        )
        assertTrue(
            shouldShowSoftKeyboardAccessoryBar(
                isReadOnly = false,
                isWindowFocused = true,
                isImeVisible = false,
                isInputOwned = true,
                isVirtualPcKeyboardMode = true,
            ),
        )
        assertTrue(
            shouldAutoDismissImeKeyboardRequest(
                isRequested = true,
                isVirtualPcKeyboardMode = false,
                wasImeVisible = true,
                isImeVisible = false,
            ),
        )
        assertFalse(
            shouldAutoDismissImeKeyboardRequest(
                isRequested = true,
                isVirtualPcKeyboardMode = true,
                wasImeVisible = true,
                isImeVisible = false,
            ),
        )
    }
}
