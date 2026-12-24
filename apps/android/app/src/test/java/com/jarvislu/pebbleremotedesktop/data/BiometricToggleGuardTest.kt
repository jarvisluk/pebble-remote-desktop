package com.jarvislu.pebbleremotedesktop.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class BiometricToggleGuardTest {

    @Test
    fun enableRequiresAuthenticationAndCommitsOnSuccess() {
        val guard = BiometricToggleGuard()
        var stored = false
        var authCalls = 0
        var commitCalls = 0

        val started = guard.requestToggle(
            currentValue = stored,
            targetValue = true,
            authenticate = { onSuccess, _ ->
                authCalls += 1
                assertTrue(guard.isAuthenticating)
                assertFalse(stored)
                onSuccess()
            },
            onCommit = { confirmed ->
                commitCalls += 1
                stored = confirmed
            },
            onCancelled = { error("Should not cancel") },
        )

        assertTrue(started)
        assertTrue(stored)
        assertEquals(1, authCalls)
        assertEquals(1, commitCalls)
        assertFalse(guard.isAuthenticating)
    }

    @Test
    fun disableRevertsCleanlyWhenAuthenticationCancelled() {
        val guard = BiometricToggleGuard()
        var stored = true
        var commitCalls = 0
        var cancelMsg = ""

        val started = guard.requestToggle(
            currentValue = stored,
            targetValue = false,
            authenticate = { _, onError ->
                onError("Authentication cancelled")
            },
            onCommit = { confirmed ->
                commitCalls += 1
                stored = confirmed
            },
            onCancelled = { err ->
                cancelMsg = err
            },
        )

        assertTrue(started)
        assertTrue(stored)
        assertEquals(0, commitCalls)
        assertEquals("Authentication cancelled", cancelMsg)
        assertFalse(guard.isAuthenticating)
    }

    @Test
    fun noOpToggleIsIgnoredWithoutPrompting() {
        val guard = BiometricToggleGuard()
        var authCalls = 0

        val started = guard.requestToggle(
            currentValue = true,
            targetValue = true,
            authenticate = { onSuccess, _ ->
                authCalls += 1
                onSuccess()
            },
            onCommit = { error("Should not commit") },
            onCancelled = { error("Should not cancel") },
        )

        assertFalse(started)
        assertEquals(0, authCalls)
        assertFalse(guard.isAuthenticating)
    }

    @Test
    fun overlappingRequestIsIgnoredWhilePromptInFlight() {
        val guard = BiometricToggleGuard()
        var stored = false
        var authCalls = 0
        var commitCalls = 0
        var pendingSuccess: (() -> Unit)? = null

        val firstStarted = guard.requestToggle(
            currentValue = stored,
            targetValue = true,
            authenticate = { onSuccess, _ ->
                authCalls += 1
                pendingSuccess = onSuccess
            },
            onCommit = { confirmed ->
                commitCalls += 1
                stored = confirmed
            },
            onCancelled = { error("Should not cancel") },
        )

        assertTrue(firstStarted)
        assertTrue(guard.isAuthenticating)
        assertFalse(stored)

        val secondStarted = guard.requestToggle(
            currentValue = stored,
            targetValue = true,
            authenticate = { onSuccess, _ ->
                authCalls += 1
                onSuccess()
            },
            onCommit = { confirmed ->
                commitCalls += 1
                stored = confirmed
            },
            onCancelled = { error("Should not cancel") },
        )

        assertFalse(secondStarted)
        assertEquals(1, authCalls)

        pendingSuccess?.invoke()
        assertTrue(stored)
        assertEquals(1, commitCalls)
        assertFalse(guard.isAuthenticating)
    }

    @Test
    fun accessGateAutoPromptsOnceStaysLockedOnCancelAndRearmsAfterBackground() {
        val gate = VaultAccessGate(lockEnabled = true, isSessionUnlocked = false)
        assertFalse(gate.isUnlocked)
        assertFalse(gate.hasAutoPromptedCurrentLock)

        var prompts = 0
        var pendingError: ((String) -> Unit)? = null

        val firstStarted = gate.requestAutoUnlock(
            lockEnabled = true,
            isSessionUnlocked = false,
            authenticate = { _, onError ->
                prompts += 1
                pendingError = onError
            },
        )
        assertTrue(firstStarted)
        assertTrue(gate.isAuthenticating)
        assertTrue(gate.hasAutoPromptedCurrentLock)
        assertEquals(1, prompts)

        // Overlapping auto-prompt while system dialog is active is dropped.
        val overlapping = gate.requestAutoUnlock(
            lockEnabled = true,
            isSessionUnlocked = false,
            authenticate = { _, _ -> prompts += 1 },
        )
        assertFalse(overlapping)
        assertEquals(1, prompts)

        // User cancels -> stays locked on retry screen without looping.
        pendingError?.invoke("Authentication cancelled.")
        assertFalse(gate.isAuthenticating)
        assertFalse(gate.isUnlocked)
        assertTrue(gate.hasAttemptedVerification)
        assertTrue(gate.hasAutoPromptedCurrentLock)
        assertEquals("Authentication cancelled.", gate.authError)

        val repeatAfterCancel = gate.requestAutoUnlock(
            lockEnabled = true,
            isSessionUnlocked = false,
            authenticate = { onSuccess, _ ->
                prompts += 1
                onSuccess()
            },
        )
        assertFalse(repeatAfterCancel)
        assertEquals(1, prompts)

        // Manual retry succeeds and unlocks.
        val manualRetry = gate.requestManualUnlock(
            lockEnabled = true,
            isSessionUnlocked = false,
            authenticate = { onSuccess, _ ->
                prompts += 1
                onSuccess()
            },
        )
        assertTrue(manualRetry)
        assertTrue(gate.isUnlocked)
        assertFalse(gate.hasAutoPromptedCurrentLock)
        assertEquals(null, gate.authError)
        assertEquals(2, prompts)

        // App moves to background -> relocks and re-arms one-shot auto prompt.
        gate.handleAppBackgrounded()
        assertFalse(gate.isUnlocked)
        assertFalse(gate.hasAutoPromptedCurrentLock)
        assertFalse(gate.hasAttemptedVerification)

        val foregroundResume = gate.requestAutoUnlock(
            lockEnabled = true,
            isSessionUnlocked = false,
            authenticate = { onSuccess, _ ->
                prompts += 1
                onSuccess()
            },
        )
        assertTrue(foregroundResume)
        assertTrue(gate.isUnlocked)
        assertEquals(3, prompts)
    }
}
