package com.jarvislu.pebbleremotedesktop

import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.RemoteClient
import com.jarvislu.pebbleremotedesktop.ui.screens.MainScreen
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleTheme

class MainActivity : ComponentActivity() {
    private var incomingPairingUri by mutableStateOf<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        extractPairingUri(intent)?.let { incomingPairingUri = it }

        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
        )
        setContent {
            PebbleTheme {
                val context = LocalContext.current
                val scope = rememberCoroutineScope()
                val appState = remember {
                    RemoteAppState(
                        client = RemoteClient(context),
                        scope = scope,
                    )
                }
                DisposableEffect(appState) {
                    appState.start()
                    onDispose { appState.stop() }
                }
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

    private fun extractPairingUri(intent: Intent?): String? {
        val data = intent?.data ?: return null
        if (!"pebble".equals(data.scheme, ignoreCase = true)) return null
        if (!"pair".equals(data.host, ignoreCase = true)) return null
        return data.toString()
    }
}
