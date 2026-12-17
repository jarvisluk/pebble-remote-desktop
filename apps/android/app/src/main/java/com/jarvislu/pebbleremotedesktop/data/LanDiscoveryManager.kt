package com.jarvislu.pebbleremotedesktop.data

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Build
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.net.Inet4Address
import java.net.NetworkInterface
import java.nio.charset.StandardCharsets
import java.util.concurrent.Executors

@Serializable
data class DiscoveredLanHost(
    val serviceName: String,
    val hostAddress: String,
    val port: Int,
    val serviceType: String,
    val hostname: String = "",
    val alternateUrls: List<String> = emptyList(),
) {
    val url: String
        get() = "http://$hostAddress:$port"

    val displayName: String
        get() {
            val preferred = hostname.trim().ifBlank { serviceName.trim() }
            return if (preferred.isBlank()) hostAddress else cleanDeviceLabel(preferred)
        }

    val servicePriority: Int
        get() {
            val t = serviceType.lowercase()
            return when {
                t.contains("_pebble-desktop.") -> 0
                t.contains("_pebble-remote.") -> 1
                t.contains("_pebble.") -> 2
                else -> 3
            }
        }

    val candidateUrls: List<String>
        get() {
            val ordered = linkedSetOf<String>()
            // Always prefer :7890 desktop endpoint on same host if discovered via :3789 Pebble Bot
            if (port == 3789 && hostAddress.isNotBlank()) {
                ordered.add("http://$hostAddress:7890")
            }
            ordered.add(url)
            alternateUrls.forEach { alt ->
                val clean = normalizeMeshHostUrl(alt)
                if (clean.isNotBlank()) ordered.add(clean)
            }
            if (port != 7890 && hostAddress.isNotBlank()) {
                ordered.add("http://$hostAddress:7890")
            }
            return ordered.toList()
        }
}

/**
 * Fast, parallel LAN discovery for Pebble Remote Desktop & Pebble Bot nodes using Android's native [NsdManager].
 * - 0ms perceived launch via SharedPreferences cache of last-seen hosts (refreshed live in background).
 * - Parallel NsdManager browsing across `_pebble-desktop._tcp.`, `_pebble-remote._tcp.`, and `_pebble._tcp.`.
 * - Parallel resolution thread pool + immediate TXT record hostname extraction (`name` / `hostname` / `host`).
 * - Deduplicates hosts by cleaned hostname/IP, preferring desktop endpoints while preserving alternate URLs.
 */
class LanDiscoveryManager(context: Context) {
    companion object {
        private val SERVICE_TYPES = listOf(
            "_pebble-desktop._tcp.",
            "_pebble-remote._tcp.",
            "_pebble._tcp.",
        )
        private const val PREFS_NAME = "pebble_lan_discovery_cache"
        private const val KEY_CACHED_HOSTS = "cached_hosts_v1"
    }

    private val appContext = context.applicationContext
    private val nsdManager = appContext.getSystemService(Context.NSD_SERVICE) as? NsdManager
    private val prefs = appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    private val executor = Executors.newFixedThreadPool(4)
    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        encodeDefaults = false
        explicitNulls = false
    }

    private val _discoveredHosts = MutableStateFlow<List<DiscoveredLanHost>>(loadCachedHosts())
    val discoveredHosts: StateFlow<List<DiscoveredLanHost>> = _discoveredHosts.asStateFlow()

    private val _isScanning = MutableStateFlow(false)
    val isScanning: StateFlow<Boolean> = _isScanning.asStateFlow()

    private val _error = MutableStateFlow<String?>(null)
    val error: StateFlow<String?> = _error.asStateFlow()

    private val activeListeners = mutableListOf<NsdManager.DiscoveryListener>()
    private val activeCallbacks = mutableListOf<NsdManager.ServiceInfoCallback>()
    private val resolvedByUrl = LinkedHashMap<String, DiscoveredLanHost>()
    private val lock = Any()

    init {
        val cached = _discoveredHosts.value
        synchronized(lock) {
            cached.forEach { host ->
                resolvedByUrl[host.url.lowercase()] = host
            }
        }
    }

    fun startScan() {
        val manager = nsdManager ?: run {
            _error.value = "Network Service Discovery is unavailable on this device."
            return
        }
        stopScan()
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
                        publishLocked()
                    }
                }

                override fun onDiscoveryStopped(serviceType: String) = Unit

                override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                    runCatching { manager.stopServiceDiscovery(this) }
                    if (_discoveredHosts.value.isEmpty()) {
                        _error.value = "mDNS discovery failed (code $errorCode)"
                    }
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
                if (_discoveredHosts.value.isEmpty()) {
                    _error.value = err.message ?: "Unable to start LAN discovery"
                }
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
                        synchronized(lock) { activeCallbacks.remove(this) }
                    }
                    override fun onServiceLost() = Unit
                    override fun onServiceInfoCallbackUnregistered() = Unit
                }
                synchronized(lock) { activeCallbacks.add(cb) }
                manager.registerServiceInfoCallback(info, executor, cb)
            }
        } else {
            @Suppress("DEPRECATION")
            executor.execute {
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
    }

    private fun extractTxtHostname(serviceInfo: NsdServiceInfo): String {
        val attrs = runCatching { serviceInfo.attributes }.getOrNull() ?: return ""
        val keys = listOf("name", "hostname", "host", "device", "device_name", "label")
        for (k in keys) {
            val raw = attrs[k] ?: attrs.entries.firstOrNull { it.key.equals(k, ignoreCase = true) }?.value
            if (raw != null && raw.isNotEmpty()) {
                val decoded = String(raw, StandardCharsets.UTF_8).trim()
                if (decoded.isNotBlank()) return decoded
            }
        }
        return ""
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

        if (address.isEmpty() || isLocalSelfAddress(address)) return

        val txtHost = extractTxtHostname(serviceInfo)
        val host = DiscoveredLanHost(
            serviceName = serviceInfo.serviceName.orEmpty(),
            hostAddress = address,
            port = port,
            serviceType = serviceInfo.serviceType.orEmpty(),
            hostname = txtHost,
        )
        synchronized(lock) {
            resolvedByUrl[host.url.lowercase()] = host
            publishLocked()
        }
    }

    private fun localInterfaceIPs(): Set<String> {
        val ips = hashSetOf("127.0.0.1", "::1", "localhost")
        runCatching {
            val ifaces = NetworkInterface.getNetworkInterfaces() ?: return@runCatching
            while (ifaces.hasMoreElements()) {
                val iface = ifaces.nextElement()
                val addrs = iface.inetAddresses
                while (addrs.hasMoreElements()) {
                    val addr = addrs.nextElement()
                    if (addr.isAnyLocalAddress || addr.isMulticastAddress) continue
                    val raw = addr.hostAddress?.substringBefore('%')?.trim()?.lowercase().orEmpty()
                    if (raw.isNotEmpty() && raw != "0.0.0.0" && raw != "::") {
                        ips.add(raw)
                    }
                }
            }
        }
        return ips
    }

    private fun isLocalSelfAddress(rawAddress: String, localIPs: Set<String> = localInterfaceIPs()): Boolean {
        val normalized = rawAddress.substringBefore('%').trim().trimStart('[').trimEnd(']').lowercase()
        if (normalized.isEmpty()) return false
        return normalized in localIPs || normalized.startsWith("127.") || normalized == "::1" || normalized == "localhost"
    }

    private fun publishLocked() {
        val localIPs = localInterfaceIPs()
        val deduped = deduplicate(resolvedByUrl.values.filterNot { isLocalSelfAddress(it.hostAddress, localIPs) })
        _discoveredHosts.value = deduped
        saveCachedHosts(deduped)
    }

    private fun deduplicate(hosts: List<DiscoveredLanHost>): List<DiscoveredLanHost> {
        val sorted = hosts.sortedWith(
            compareBy<DiscoveredLanHost> { it.servicePriority }
                .thenBy { it.displayName.lowercase() }
                .thenBy { it.port },
        )
        val byKey = LinkedHashMap<String, DiscoveredLanHost>()
        for (host in sorted) {
            val key = host.displayName.lowercase().ifBlank { host.hostAddress.lowercase() }
            val existing = byKey[key]
            if (existing == null) {
                byKey[key] = host
            } else {
                val mergedAlts = (existing.alternateUrls + host.url + host.alternateUrls)
                    .map { normalizeMeshHostUrl(it) }
                    .filter { it.isNotBlank() && !it.equals(existing.url, ignoreCase = true) }
                    .distinct()
                byKey[key] = existing.copy(alternateUrls = mergedAlts)
            }
        }
        return byKey.values.toList()
    }

    private fun loadCachedHosts(): List<DiscoveredLanHost> {
        val raw = prefs.getString(KEY_CACHED_HOSTS, null) ?: return emptyList()
        val localIPs = localInterfaceIPs()
        return runCatching {
            json.decodeFromString<List<DiscoveredLanHost>>(raw)
                .filterNot { isLocalSelfAddress(it.hostAddress, localIPs) }
        }.getOrDefault(emptyList())
    }

    private fun saveCachedHosts(hosts: List<DiscoveredLanHost>) {
        runCatching {
            prefs.edit().putString(KEY_CACHED_HOSTS, json.encodeToString(hosts)).apply()
        }
    }

    fun stopScan() {
        val manager = nsdManager
        val listeners = synchronized(lock) {
            val copy = activeListeners.toList()
            activeListeners.clear()
            copy
        }
        val callbacks = synchronized(lock) {
            val copy = activeCallbacks.toList()
            activeCallbacks.clear()
            copy
        }
        if (manager != null) {
            listeners.forEach { listener ->
                runCatching { manager.stopServiceDiscovery(listener) }
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                callbacks.forEach { cb ->
                    runCatching { manager.unregisterServiceInfoCallback(cb) }
                }
            }
        }
        _isScanning.value = false
    }
}
