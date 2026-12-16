package com.jarvislu.pebbleremotedesktop.data

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope

/**
 * Hosts [RemoteAppState] across configuration changes (screen rotation, dark-mode switches)
 * and cleans up active WebSockets, audio tracks, and LAN discovery in [onCleared].
 */
class PebbleAppViewModel(application: Application) : AndroidViewModel(application) {
    val secureStorage = SecureStorage(application)
    val lanDiscovery = LanDiscoveryManager(application)
    val client = RemoteClient(application, secureStorage)
    val appState = RemoteAppState(
        client = client,
        storage = secureStorage,
        lanDiscovery = lanDiscovery,
        scope = viewModelScope,
    )

    init {
        appState.start()
    }

    override fun onCleared() {
        appState.stop()
        lanDiscovery.stopScan()
        super.onCleared()
    }
}
