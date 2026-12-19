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
import com.jarvislu.pebbleremotedesktop.ui.screens.MainScreen
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleTheme
import com.jarvislu.pebbleremotedesktop.ui.theme.resolveDarkTheme

class MainActivity : ComponentActivity() {
    private var incomingPairingUri by mutableStateOf<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableHighRefreshRate()
        ClientDiagnosticsLogger.init(applicationContext)
        extractPairingUri(intent)?.let { incomingPairingUri = it }

        val viewModel = ViewModelProvider(this)[PebbleAppViewModel::class.java]
        val appState = viewModel.appState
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

    private fun extractPairingUri(intent: Intent?): String? {
        val data = intent?.data ?: return null
        val scheme = data.scheme?.lowercase().orEmpty()
        val host = data.host?.lowercase().orEmpty()
        if ((scheme == "pebble" || scheme == "pebble-remote") && (host == "pair" || host == "mesh" || host == "join")) {
            return data.toString()
        }
        if (scheme == "mesh" || scheme == "tailcat") {
            return data.toString()
        }
        return null
    }
}
