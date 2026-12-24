package com.jarvislu.pebbleremotedesktop.data

import android.app.Activity
import android.app.KeyguardManager
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.content.ContextWrapper
import android.hardware.biometrics.BiometricManager
import android.hardware.biometrics.BiometricPrompt
import android.os.Build
import android.os.CancellationSignal
import android.os.PersistableBundle
import android.view.WindowManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.platform.LocalContext
import com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Session-level biometric unlock cache with a 5-minute validity window.
 * Automatically invalidated when the app moves to background (`Lifecycle.Event.ON_STOP`).
 */
object BiometricSessionCache {
    const val DEFAULT_TTL_MS: Long = 5L * 60L * 1000L

    @Volatile
    private var unlockedUntilMs: Long = 0L

    internal var clockMs: () -> Long = { System.currentTimeMillis() }

    fun isUnlocked(nowMs: Long = clockMs()): Boolean = unlockedUntilMs > nowMs

    fun markUnlocked(ttlMs: Long = DEFAULT_TTL_MS, nowMs: Long = clockMs()) {
        unlockedUntilMs = nowMs + ttlMs.coerceAtLeast(0L)
    }

    fun invalidate() {
        unlockedUntilMs = 0L
    }

    fun remainingMs(nowMs: Long = clockMs()): Long =
        (unlockedUntilMs - nowMs).coerceAtLeast(0L)
}

/**
 * Serializes biometric / device-credential confirmation before persisting a security toggle.
 * Never mutates state until authentication succeeds, ignores no-op writes, and drops overlapping
 * requests while a system prompt is already active.
 */
class BiometricToggleGuard {
    var isAuthenticating: Boolean = false
        private set

    fun requestToggle(
        currentValue: Boolean,
        targetValue: Boolean,
        authenticate: (onSuccess: () -> Unit, onError: (String) -> Unit) -> Unit,
        onCommit: (Boolean) -> Unit,
        onCancelled: (String) -> Unit,
    ): Boolean {
        if (targetValue == currentValue || isAuthenticating) {
            return false
        }
        isAuthenticating = true
        authenticate(
            {
                isAuthenticating = false
                onCommit(targetValue)
            },
            { err ->
                isAuthenticating = false
                onCancelled(err)
            },
        )
        return true
    }
}

/**
 * Serializes entry & foreground Vault biometric unlock prompts.
 * - Automatically prompts at most once per lock cycle so cancel/failure never loops.
 * - Drops overlapping requests while a system BiometricPrompt is already active.
 * - Re-arms automatically when the app moves to background (`handleAppBackgrounded` / `lock`).
 */
class VaultAccessGate(
    lockEnabled: Boolean = true,
    isSessionUnlocked: Boolean = false,
) {
    var isUnlocked: Boolean = !lockEnabled || isSessionUnlocked
        private set
    var isAuthenticating: Boolean = false
        private set
    var hasAttemptedVerification: Boolean = false
        private set
    var hasAutoPromptedCurrentLock: Boolean = false
        private set
    var authError: String? = null
        private set

    fun syncLockState(lockEnabled: Boolean, isSessionUnlocked: Boolean) {
        if (!lockEnabled || isSessionUnlocked) {
            isUnlocked = true
            authError = null
            hasAutoPromptedCurrentLock = false
        } else if (!isAuthenticating) {
            isUnlocked = false
        }
    }

    fun handleAppBackgrounded() {
        if (isAuthenticating) return
        lock()
    }

    fun lock() {
        isUnlocked = false
        hasAutoPromptedCurrentLock = false
        hasAttemptedVerification = false
        authError = null
    }

    fun requestAutoUnlock(
        lockEnabled: Boolean,
        isSessionUnlocked: Boolean,
        authenticate: (onSuccess: () -> Unit, onError: (String) -> Unit) -> Unit,
        onStateChanged: () -> Unit = {},
    ): Boolean {
        if (!lockEnabled || isSessionUnlocked) {
            isUnlocked = true
            authError = null
            hasAutoPromptedCurrentLock = false
            onStateChanged()
            return false
        }
        if (isUnlocked || isAuthenticating || hasAutoPromptedCurrentLock) {
            return false
        }
        hasAutoPromptedCurrentLock = true
        return startUnlock(authenticate, onStateChanged)
    }

    fun requestManualUnlock(
        lockEnabled: Boolean,
        isSessionUnlocked: Boolean,
        authenticate: (onSuccess: () -> Unit, onError: (String) -> Unit) -> Unit,
        onStateChanged: () -> Unit = {},
    ): Boolean {
        if (!lockEnabled || isSessionUnlocked) {
            isUnlocked = true
            authError = null
            hasAutoPromptedCurrentLock = false
            onStateChanged()
            return false
        }
        if (isAuthenticating) {
            return false
        }
        hasAutoPromptedCurrentLock = true
        return startUnlock(authenticate, onStateChanged)
    }

    private fun startUnlock(
        authenticate: (onSuccess: () -> Unit, onError: (String) -> Unit) -> Unit,
        onStateChanged: () -> Unit,
    ): Boolean {
        isAuthenticating = true
        authError = null
        onStateChanged()
        authenticate(
            {
                isAuthenticating = false
                hasAttemptedVerification = true
                isUnlocked = true
                hasAutoPromptedCurrentLock = false
                authError = null
                onStateChanged()
            },
            { err ->
                isAuthenticating = false
                hasAttemptedVerification = true
                isUnlocked = false
                authError = err
                onStateChanged()
            },
        )
        return true
    }
}

/**
 * Native Android BiometricPrompt helper (API 28+) with zero extra Gradle dependencies.
 */
object BiometricAuthHelper {

    fun isAvailable(context: Context): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) return false
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            val bm = context.getSystemService(BiometricManager::class.java) ?: return false
            val res = bm.canAuthenticate(
                BiometricManager.Authenticators.BIOMETRIC_STRONG or
                    BiometricManager.Authenticators.DEVICE_CREDENTIAL,
            )
            return res == BiometricManager.BIOMETRIC_SUCCESS
        }
        // API 28-29: require a configured device lock screen (PIN/pattern/password/biometric).
        val km = context.getSystemService(KeyguardManager::class.java) ?: return false
        return km.isDeviceSecure
    }

    fun authenticateIfNeeded(
        context: Context,
        requireLock: Boolean,
        title: String,
        subtitle: String,
        onSuccess: () -> Unit,
        onError: (String) -> Unit,
    ) {
        if (!requireLock || BiometricSessionCache.isUnlocked()) {
            onSuccess()
            return
        }
        authenticate(
            context = context,
            title = title,
            subtitle = subtitle,
            onSuccess = onSuccess,
            onError = onError,
        )
    }

    fun authenticate(
        context: Context,
        title: String,
        subtitle: String,
        onSuccess: () -> Unit,
        onError: (String) -> Unit,
    ) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.P) {
            onError(
                PebbleI18n.t(
                    "android_biometric_unavailable_version",
                    "Device owner authentication is unavailable on this Android version.",
                ),
            )
            return
        }
        if (!isAvailable(context)) {
            onError(
                PebbleI18n.t(
                    "android_biometric_not_configured",
                    "Device lock screen or biometric authentication is not configured.",
                ),
            )
            return
        }
        val executor = context.mainExecutor
        val cancellationSignal = CancellationSignal()
        val builder = BiometricPrompt.Builder(context)
            .setTitle(title)
            .setSubtitle(subtitle)

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            builder.setAllowedAuthenticators(
                BiometricManager.Authenticators.BIOMETRIC_STRONG or
                    BiometricManager.Authenticators.DEVICE_CREDENTIAL,
            )
        } else if (Build.VERSION.SDK_INT == Build.VERSION_CODES.Q) {
            @Suppress("DEPRECATION")
            builder.setDeviceCredentialAllowed(true)
        } else {
            builder.setNegativeButton(
                PebbleI18n.t("android_biometric_cancel_btn", "Cancel"),
                executor,
            ) { _, _ ->
                onError(PebbleI18n.t("android_biometric_cancelled", "Authentication cancelled."))
            }
        }

        val prompt = builder.build()
        runCatching {
            prompt.authenticate(
                cancellationSignal,
                executor,
                object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                        BiometricSessionCache.markUnlocked()
                        onSuccess()
                    }

                    override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                        onError(
                            errString.toString().ifBlank {
                                PebbleI18n.t("android_biometric_failed", "Biometric authentication failed.")
                            },
                        )
                    }

                    override fun onAuthenticationFailed() {
                        // System prompt remains visible and lets the user retry.
                    }
                },
            )
        }.onFailure { err ->
            // If device has no enrolled credentials/biometrics on API 28-29, report error clearly
            onError(
                err.message?.takeIf { it.isNotBlank() }
                    ?: PebbleI18n.t("android_biometric_unavailable", "Biometric authentication unavailable."),
            )
        }
    }
}

/**
 * Clipboard helper that marks sensitive secrets with `EXTRA_IS_SENSITIVE` (API 33+)
 * and optionally auto-clears the clipboard after [clearAfterSeconds].
 */
object SafeClipboard {
    private var clearJob: Job? = null

    fun copy(
        context: Context,
        label: String,
        value: String,
        sensitive: Boolean,
        clearAfterSeconds: Int,
        scope: CoroutineScope,
    ) {
        if (value.isEmpty()) return
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return
        val clip = ClipData.newPlainText(label, value)
        if (sensitive && Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            clip.description.extras = PersistableBundle().apply {
                putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
            }
        }
        cm.setPrimaryClip(clip)

        clearJob?.cancel()
        if (sensitive && clearAfterSeconds > 0) {
            clearJob = scope.launch {
                delay(clearAfterSeconds * 1000L)
                val currentText = runCatching {
                    cm.primaryClip?.getItemAt(0)?.text?.toString()
                }.getOrNull()
                if (currentText == value) {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                        runCatching { cm.clearPrimaryClip() }
                    } else {
                        runCatching { cm.setPrimaryClip(ClipData.newPlainText("", "")) }
                    }
                }
            }
        }
    }
}

tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

/**
 * Dynamically applies [WindowManager.LayoutParams.FLAG_SECURE] while [enabled] is true
 * and restores the previous flag state on dispose.
 */
@Composable
fun SecureScreenEffect(enabled: Boolean) {
    val context = LocalContext.current
    DisposableEffect(context, enabled) {
        val window = context.findActivity()?.window
        val hadFlag = window != null && (window.attributes.flags and WindowManager.LayoutParams.FLAG_SECURE) != 0
        if (enabled && window != null) {
            window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        }
        onDispose {
            if (enabled && window != null && !hadFlag) {
                window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            }
        }
    }
}

/**
 * Dynamically applies [WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON] while active.
 */
@Composable
fun KeepScreenOnEffect(enabled: Boolean = true) {
    val context = LocalContext.current
    DisposableEffect(context, enabled) {
        val window = context.findActivity()?.window
        if (enabled && window != null) {
            window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        }
        onDispose {
            if (enabled && window != null) {
                window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            }
        }
    }
}
