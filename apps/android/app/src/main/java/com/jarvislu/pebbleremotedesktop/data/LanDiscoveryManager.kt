package com.jarvislu.pebbleremotedesktop.data

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Build
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import java.net.Inet4Address
import java.util.concurrent.Executors

data class DiscoveredLanHost(
    val serviceName: String,
    val hostAddress: String,
    val port: Int,
    val serviceType: String,
) {
    val url: String
        get() = "http://$hostAddress:$port"

    val displayName: String
        get() = serviceName.trim().ifBlank { hostAddress }
}

/**
 * Discovers Pebble Remote Desktop hosts on the local network using Android's native [NsdManager].
 * Scans `_pebble-desktop._tcp.` and `_http._tcp.` (filtered to Pebble services) with zero external deps.
 */
class LanDiscoveryManager(context: Context) {
    companion object {
        private val SERVICE_TYPES = listOf(
            "_pebble-desktop._tcp.",
            "_http._tcp.",
        )
    }

    private val nsdManager = context.applicationContext.getSystemService(Context.NSD_SERVICE) as? NsdManager
    private val executor = Executors.newSingleThreadExecutor()

    private val _discoveredHosts = MutableStateFlow<List<DiscoveredLanHost>>(emptyList())
    val discoveredHosts: StateFlow<List<DiscoveredLanHost>> = _discoveredHosts.asStateFlow()

    private val _isScanning = MutableStateFlow(false)
    val isScanning: StateFlow<Boolean> = _isScanning.asStateFlow()

    private val _error = MutableStateFlow<String?>(null)
    val error: StateFlow<String?> = _error.asStateFlow()

    private val activeListeners = mutableListOf<NsdManager.DiscoveryListener>()
    private val resolvedByUrl = LinkedHashMap<String, DiscoveredLanHost>()
    private val lock = Any()

    fun startScan() {
        val manager = nsdManager ?: run {
            _error.value = "Network Service Discovery is unavailable on this device."
            return
        }
        stopScan()
        synchronized(lock) {
            resolvedByUrl.clear()
        }
        _discoveredHosts.value = emptyList()
        _error.value = null
        _isScanning.value = true

        SERVICE_TYPES.forEach { serviceType ->
            val listener = object : NsdManager.DiscoveryListener {
                override fun onDiscoveryStarted(regType: String) = Unit

                override fun onServiceFound(serviceInfo: NsdServiceInfo) {
                    val nameLower = serviceInfo.serviceName.orEmpty().lowercase()
                    val typeLower = serviceInfo.serviceType.orEmpty().lowercase()
                    val isPebble = typeLower.contains("pebble") || nameLower.contains("pebble")
                    if (!isPebble) return
                    resolveService(manager, serviceInfo)
                }

                override fun onServiceLost(serviceInfo: NsdServiceInfo) {
                    val lostName = serviceInfo.serviceName.orEmpty()
                    synchronized(lock) {
                        val iter = resolvedByUrl.entries.iterator()
                        while (iter.hasNext()) {
                            if (iter.next().value.serviceName == lostName) {
                                iter.remove()
                            }
                        }
                        _discoveredHosts.value = resolvedByUrl.values.toList()
                    }
                }

                override fun onDiscoveryStopped(serviceType: String) = Unit

                override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                    runCatching { manager.stopServiceDiscovery(this) }
                    _error.value = "mDNS discovery failed (code $errorCode)"
                }

                override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {
                    runCatching { manager.stopServiceDiscovery(this) }
                }
            }

            runCatching {
                manager.discoverServices(serviceType, NsdManager.PROTOCOL_DNS_SD, listener)
                synchronized(lock) {
                    activeListeners.add(listener)
                }
            }.onFailure { err ->
                _error.value = err.message ?: "Unable to start LAN discovery"
            }
        }
    }

    private fun resolveService(manager: NsdManager, info: NsdServiceInfo) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            runCatching {
                val cb = object : NsdManager.ServiceInfoCallback {
                    override fun onServiceInfoCallbackRegistrationFailed(errorCode: Int) = Unit
                    override fun onServiceUpdated(serviceInfo: NsdServiceInfo) {
                        recordResolved(serviceInfo)
                        runCatching { manager.unregisterServiceInfoCallback(this) }
                    }
                    override fun onServiceLost() = Unit
                    override fun onServiceInfoCallbackUnregistered() = Unit
                }
                manager.registerServiceInfoCallback(info, executor, cb)
            }
        } else {
            @Suppress("DEPRECATION")
            runCatching {
                manager.resolveService(
                    info,
                    object : NsdManager.ResolveListener {
                        override fun onResolveFailed(serviceInfo: NsdServiceInfo, errorCode: Int) = Unit
                        override fun onServiceResolved(serviceInfo: NsdServiceInfo) {
                            recordResolved(serviceInfo)
                        }
                    },
                )
            }
        }
    }

    private fun recordResolved(serviceInfo: NsdServiceInfo) {
        val port = serviceInfo.port
        if (port <= 0) return

        val address = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            val addrs = serviceInfo.hostAddresses
            (addrs.firstOrNull { it is Inet4Address && !it.isLoopbackAddress }
                ?: addrs.firstOrNull { !it.isLoopbackAddress })?.hostAddress
        } else {
            @Suppress("DEPRECATION")
            serviceInfo.host?.hostAddress
        }?.trim().orEmpty()

        if (address.isEmpty()) return

        val host = DiscoveredLanHost(
            serviceName = serviceInfo.serviceName.orEmpty(),
            hostAddress = address,
            port = port,
            serviceType = serviceInfo.serviceType.orEmpty(),
        )
        synchronized(lock) {
            resolvedByUrl[host.url.lowercase()] = host
            _discoveredHosts.value = resolvedByUrl.values.toList()
        }
    }

    fun stopScan() {
        val manager = nsdManager
        val listeners = synchronized(lock) {
            val copy = activeListeners.toList()
            activeListeners.clear()
            copy
        }
        if (manager != null) {
            listeners.forEach { listener ->
                runCatching { manager.stopServiceDiscovery(listener) }
            }
        }
        _isScanning.value = false
    }
}
