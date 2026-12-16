package com.jarvislu.pebbleremotedesktop

import android.graphics.Color
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import com.jarvislu.pebbleremotedesktop.data.RemoteAppState
import com.jarvislu.pebbleremotedesktop.data.RemoteClient
import com.jarvislu.pebbleremotedesktop.ui.screens.MainScreen
import com.jarvislu.pebbleremotedesktop.ui.theme.PebbleTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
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
                MainScreen(state = appState)
            }
        }
    }
}
