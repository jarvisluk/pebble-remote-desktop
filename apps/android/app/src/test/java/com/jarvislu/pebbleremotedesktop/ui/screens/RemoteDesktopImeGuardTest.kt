package com.jarvislu.pebbleremotedesktop.ui.screens

import androidx.compose.ui.input.key.Key
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class RemoteDesktopImeGuardTest {

    @Test
    fun activeCompositionPreventsInterceptionOfEnterTabAndBackspace() {
        assertNull(resolveDirectImePreviewKey(Key.Enter, hasComposition = true, textEqualsSentinel = true))
        assertNull(resolveDirectImePreviewKey(Key.NumPadEnter, hasComposition = true, textEqualsSentinel = true))
        assertNull(resolveDirectImePreviewKey(Key.Tab, hasComposition = true, textEqualsSentinel = true))
        assertNull(resolveDirectImePreviewKey(Key.Backspace, hasComposition = true, textEqualsSentinel = true))
        assertNull(resolveDirectImePreviewKey(Key.Enter, hasComposition = true, textEqualsSentinel = false))
        assertNull(resolveDirectImePreviewKey(Key.Tab, hasComposition = true, textEqualsSentinel = false))
    }

    @Test
    fun noCompositionForwardsEnterTabAndSentinelBackspace() {
        assertEquals("Enter", resolveDirectImePreviewKey(Key.Enter, hasComposition = false, textEqualsSentinel = true))
        assertEquals("Enter", resolveDirectImePreviewKey(Key.NumPadEnter, hasComposition = false, textEqualsSentinel = false))
        assertEquals("Tab", resolveDirectImePreviewKey(Key.Tab, hasComposition = false, textEqualsSentinel = true))
        assertEquals("Tab", resolveDirectImePreviewKey(Key.Tab, hasComposition = false, textEqualsSentinel = false))
        assertEquals("Backspace", resolveDirectImePreviewKey(Key.Backspace, hasComposition = false, textEqualsSentinel = true))
        assertNull(resolveDirectImePreviewKey(Key.Backspace, hasComposition = false, textEqualsSentinel = false))
        assertNull(resolveDirectImePreviewKey(Key.A, hasComposition = false, textEqualsSentinel = true))
    }
}
