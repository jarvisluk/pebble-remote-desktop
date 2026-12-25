package com.jarvislu.pebbleremotedesktop

import android.content.Intent
import android.graphics.Color
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.jarvislu.pebbleremotedesktop.data.ClientDiagnosticsLogger
import com.jarvislu.pebbleremotedesktop.data.PebbleAppViewModel
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.ui.screens.MainScreen
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleTheme
import com.jarvislu.pebbleremotedesktop.ui.theme.resolveDarkTheme

class MainActivity : ComponentActivity() {
    private var incomingPairingUri by mutableStateOf<String?>(null)
    private var appStateRef: RemoteAppState? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableHighRefreshRate()
        ClientDiagnosticsLogger.init(applicationContext)
        extractPairingUri(intent)?.let { incomingPairingUri = it }

        val viewModel = ViewModelProvider(this)[PebbleAppViewModel::class.java]
        val appState = viewModel.appState
        appStateRef = appState
        com.jarvislu.pebbleremotedesktop.i18n.PebbleI18n.setLanguagePreference(appState.languagePreference)
        ClientDiagnosticsLogger.recordColdStartIfNeeded("main_activity_create")

        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.auto(Color.TRANSPARENT, Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.auto(Color.TRANSPARENT, Color.TRANSPARENT),
        )

        setContent {
            val isDark = resolveDarkTheme(appState.themeMode)
            LaunchedEffect(isDark) {
                val style = if (isDark) {
                    SystemBarStyle.dark(Color.TRANSPARENT)
                } else {
                    SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
                }
                enableEdgeToEdge(statusBarStyle = style, navigationBarStyle = style)
            }

            val lifecycleOwner = LocalLifecycleOwner.current
            DisposableEffect(lifecycleOwner, appState) {
                val observer = LifecycleEventObserver { _, event ->
                    when (event) {
                        Lifecycle.Event.ON_START -> appState.onAppForeground()
                        Lifecycle.Event.ON_STOP -> appState.onAppBackground()
                        else -> Unit
                    }
                }
                lifecycleOwner.lifecycle.addObserver(observer)
                onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
            }

            PebbleTheme(
                themeMode = appState.themeMode,
                dynamicColor = appState.dynamicColorEnabled,
            ) {
                LaunchedEffect(incomingPairingUri) {
                    val uri = incomingPairingUri ?: return@LaunchedEffect
                    incomingPairingUri = null
                    appState.openPairingModal(uri)
                }
                MainScreen(state = appState)
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        extractPairingUri(intent)?.let { incomingPairingUri = it }
    }

    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        appStateRef?.onTrimMemory(level)
    }

    private fun enableHighRefreshRate() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) return
        val currentDisplay = display ?: return
        val activeMode = currentDisplay.mode
        val bestRate = currentDisplay.supportedModes
            .filter { it.physicalWidth == activeMode.physicalWidth && it.physicalHeight == activeMode.physicalHeight }
            .maxOfOrNull { it.refreshRate } ?: return
        if (bestRate > 60f) {
            val lp = window.attributes
            if (lp.preferredRefreshRate != bestRate) {
                lp.preferredRefreshRate = bestRate
                window.attributes = lp
            }
        }
    }

    private fun extractPairingUri(intent: Intent?): String? =
        extractPairingUriFromString(intent?.data?.toString())

    companion object {
        internal fun extractPairingUriFromString(raw: String?): String? {
            val trimmed = raw?.trim().orEmpty()
            if (trimmed.isEmpty()) return null
            val schemeSep = trimmed.indexOf("://")
            if (schemeSep <= 0) return null
            val scheme = trimmed.substring(0, schemeSep).lowercase()
            if (scheme == "mesh" || scheme == "tailcat") {
                return trimmed
            }
            val rest = trimmed.substring(schemeSep + 3)
            val hostEnd = rest.indexOfFirst { it == '/' || it == '?' || it == '#' }.let {
                if (it < 0) rest.length else it
            }
            val host = rest.substring(0, hostEnd).lowercase()
            return when (scheme) {
                "pebble", "pebble-remote", "pebble-mesh" ->
                    if (host == "pair" || host == "mesh" || host == "join") trimmed else null
                "bothub" ->
                    if (host == "join") trimmed else null
                else -> null
            }
        }
    }
}
