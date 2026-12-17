package com.jarvislu.pebbleremotedesktop.data

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.net.wifi.WifiManager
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
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit

private val BONJOUR_CONFLICT_SUFFIX_REGEX = Regex("\\s+\\(\\d+\\)$")

internal fun stripBonjourConflictSuffix(raw: String): String {
    var s = raw.trim()
    while (true) {
        val stripped = BONJOUR_CONFLICT_SUFFIX_REGEX.replace(s, "").trim()
        if (stripped == s || stripped.isEmpty()) break
        s = stripped
    }
    return s
}

@Serializable
data class DiscoveredLanHost(
    val serviceName: String,
    val hostAddress: String,
    val port: Int,
    val serviceType: String,
    val hostname: String = "",
    val peerId: String = "",
    val alternateUrls: List<String> = emptyList(),
) {
    val url: String
        get() = "http://$hostAddress:$port"

    val displayName: String
        get() {
            val preferred = hostname.trim().ifBlank { serviceName.trim() }
            return if (preferred.isBlank()) hostAddress else cleanDeviceLabel(stripBonjourConflictSuffix(preferred))
        }

    val isRemoteDesktopService: Boolean
        get() {
            val t = serviceType.lowercase()
            return t.contains("_pebble-remote.") || t.contains("_pebble-desktop.")
        }

    val servicePriority: Int
        get() {
            val t = serviceType.lowercase()
            return when {
                t.contains("_pebble-remote.") -> 0
                t.contains("_pebble-desktop.") -> 1
                else -> 2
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
 * Fast, parallel LAN discovery for Pebble Remote Desktop nodes using Android's native [NsdManager].
 * - 0ms perceived launch via SharedPreferences cache of last-seen hosts (refreshed live in background).
 * - Parallel NsdManager browsing across canonical `_pebble-remote._tcp.` and legacy `_pebble-desktop._tcp.`
 *   (strictly excluding `_pebble._tcp.` bot-hub nodes).
 * - Parallel resolution thread pool + immediate TXT record extraction (`name` / `hostname` / `peer` / `service`).
 * - Deduplicates hosts by peerId, host:port, IP, or cleaned hostname (stripping Bonjour `(2)` suffixes).
 */
class LanDiscoveryManager(context: Context) {
    companion object {
        private val SERVICE_TYPES = listOf(
            "_pebble-remote._tcp.",
            "_pebble-desktop._tcp.",
        )
        private const val PREFS_NAME = "pebble_lan_discovery_cache"
        private const val KEY_CACHED_HOSTS = "cached_hosts_v1"
        private const val CACHE_SETTLE_DELAY_MS = 2500L

        internal fun deduplicateHosts(hosts: List<DiscoveredLanHost>): List<DiscoveredLanHost> {
            val eligible = hosts.filter { it.isRemoteDesktopService }
            val sorted = eligible.sortedWith(
                compareBy<DiscoveredLanHost> { it.servicePriority }
                    .thenBy { it.displayName.lowercase() }
                    .thenBy { it.port },
            )
            val result = mutableListOf<DiscoveredLanHost>()
            val indexByPeerId = HashMap<String, Int>()
            val indexByHostPort = HashMap<String, Int>()
            val indexByHost = HashMap<String, Int>()
            val indexByName = HashMap<String, Int>()

            for (host in sorted) {
                val peerKey = host.peerId.trim().lowercase()
                val hostKey = host.hostAddress.trim().lowercase()
                val hostPortKey = if (hostKey.isNotEmpty() && host.port > 0) "$hostKey:${host.port}" else ""
                val nameKey = host.displayName.trim().lowercase()

                val existingIdx = when {
                    peerKey.isNotEmpty() && indexByPeerId.containsKey(peerKey) -> indexByPeerId[peerKey]
                    hostPortKey.isNotEmpty() && indexByHostPort.containsKey(hostPortKey) -> indexByHostPort[hostPortKey]
                    hostKey.isNotEmpty() && indexByHost.containsKey(hostKey) -> indexByHost[hostKey]
                    nameKey.isNotEmpty() && indexByName.containsKey(nameKey) -> indexByName[nameKey]
                    else -> null
                }

                if (existingIdx != null) {
                    val existing = result[existingIdx]
                    val mergedAlts = (existing.alternateUrls + host.url + host.alternateUrls)
                        .map { normalizeMeshHostUrl(it) }
                        .filter { it.isNotBlank() && !it.equals(existing.url, ignoreCase = true) }
                        .distinct()
                    val mergedPeerId = existing.peerId.ifBlank { host.peerId }
                    result[existingIdx] = existing.copy(
                        peerId = mergedPeerId,
                        alternateUrls = mergedAlts,
                    )
                    if (peerKey.isNotEmpty()) indexByPeerId[peerKey] = existingIdx
                    if (hostPortKey.isNotEmpty()) indexByHostPort[hostPortKey] = existingIdx
                    if (hostKey.isNotEmpty()) indexByHost[hostKey] = existingIdx
                    if (nameKey.isNotEmpty()) indexByName[nameKey] = existingIdx
                } else {
                    val idx = result.size
                    result.add(host)
                    if (peerKey.isNotEmpty()) indexByPeerId[peerKey] = idx
                    if (hostPortKey.isNotEmpty()) indexByHostPort[hostPortKey] = idx
                    if (hostKey.isNotEmpty()) indexByHost[hostKey] = idx
                    if (nameKey.isNotEmpty()) indexByName[nameKey] = idx
                }
            }
            return result.sortedBy { it.displayName.lowercase() }
        }
    }

    private val appContext = context.applicationContext
    private val nsdManager = appContext.getSystemService(Context.NSD_SERVICE) as? NsdManager
    private val prefs = appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    private val executor = Executors.newFixedThreadPool(4)
    private val evictionScheduler = Executors.newSingleThreadScheduledExecutor()
    private val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        encodeDefaults = false
        explicitNulls = false
    }

    private var cachedHosts: List<DiscoveredLanHost> = loadCachedHosts()
    private val _discoveredHosts = MutableStateFlow<List<DiscoveredLanHost>>(cachedHosts)
    val discoveredHosts: StateFlow<List<DiscoveredLanHost>> = _discoveredHosts.asStateFlow()

    private val _isScanning = MutableStateFlow(false)
    val isScanning: StateFlow<Boolean> = _isScanning.asStateFlow()

    private val _error = MutableStateFlow<String?>(null)
    val error: StateFlow<String?> = _error.asStateFlow()

    private val activeListeners = mutableListOf<NsdManager.DiscoveryListener>()
    private val activeCallbacks = mutableListOf<NsdManager.ServiceInfoCallback>()
    private val liveByKey = LinkedHashMap<String, DiscoveredLanHost>()
    private var cacheEvictionFuture: ScheduledFuture<*>? = null
    private var multicastLock: WifiManager.MulticastLock? = null
    private val wifiManager: WifiManager? =
        context.applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
    private val lock = Any()

    fun rescan() {
        startScan(clearCache = true)
    }

    fun startScan(clearCache: Boolean = false) {
        val manager = nsdManager ?: run {
            _error.value = "Network Service Discovery is unavailable on this device."
            return
        }
        stopScan()
        synchronized(lock) {
            liveByKey.clear()
            if (clearCache) {
                cachedHosts = emptyList()
                saveCachedHosts(emptyList())
                _discoveredHosts.value = emptyList()
            } else {
                publishLocked(persist = false)
            }
        }
        _error.value = null
        _isScanning.value = true
        runCatching {
            val existing = multicastLock
            if (existing == null || !existing.isHeld) {
                val created = wifiManager?.createMulticastLock("pebble-lan-discovery")
                created?.setReferenceCounted(false)
                created?.acquire()
                multicastLock = created
            }
        }

        SERVICE_TYPES.forEach { serviceType ->
            val listener = object : NsdManager.DiscoveryListener {
                override fun onDiscoveryStarted(regType: String) = Unit

                override fun onServiceFound(serviceInfo: NsdServiceInfo) {
                    val typeLower = serviceInfo.serviceType.orEmpty().lowercase()
                    val isRemoteDesktop = typeLower.contains("_pebble-remote.") || typeLower.contains("_pebble-desktop.")
                    if (!isRemoteDesktop) return
                    resolveService(manager, serviceInfo)
                }

                override fun onServiceLost(serviceInfo: NsdServiceInfo) {
                    val lostName = serviceInfo.serviceName.orEmpty()
                    synchronized(lock) {
                        val iter = liveByKey.entries.iterator()
                        while (iter.hasNext()) {
                            if (iter.next().value.serviceName == lostName) {
                                iter.remove()
                            }
                        }
                        cachedHosts = cachedHosts.filterNot { it.serviceName == lostName }
                        val settled = cachedHosts.isEmpty()
                        publishLocked(persist = settled, allowEmptyPersist = settled)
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

        scheduleCacheEviction()
    }

    private fun scheduleCacheEviction() {
        synchronized(lock) {
            cacheEvictionFuture?.cancel(false)
            cacheEvictionFuture = evictionScheduler.schedule(
                {
                    synchronized(lock) {
                        if (!_isScanning.value) return@schedule
                        cachedHosts = emptyList()
                        publishLocked(persist = true, allowEmptyPersist = true)
                    }
                },
                CACHE_SETTLE_DELAY_MS,
                TimeUnit.MILLISECONDS,
            )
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

    private fun extractTxtAttr(serviceInfo: NsdServiceInfo, vararg keys: String): String {
        val attrs = runCatching { serviceInfo.attributes }.getOrNull() ?: return ""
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

        val serviceType = serviceInfo.serviceType.orEmpty()
        val typeLower = serviceType.lowercase()
        if (!typeLower.contains("_pebble-remote.") && !typeLower.contains("_pebble-desktop.")) return

        val txtService = extractTxtAttr(serviceInfo, "service")
        if (txtService.isNotBlank() && !txtService.equals("pebble-remote-desktop", ignoreCase = true)) {
            return
        }

        val address = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            val addrs = serviceInfo.hostAddresses
            (addrs.firstOrNull { it is Inet4Address && !it.isLoopbackAddress }
                ?: addrs.firstOrNull { !it.isLoopbackAddress })?.hostAddress
        } else {
            @Suppress("DEPRECATION")
            serviceInfo.host?.hostAddress
        }?.trim().orEmpty()

        if (address.isEmpty() || isLocalSelfAddress(address)) return

        val txtHost = extractTxtAttr(serviceInfo, "name", "hostname", "host", "device", "device_name", "label")
        val txtPeerId = extractTxtAttr(serviceInfo, "peer")
        val host = DiscoveredLanHost(
            serviceName = serviceInfo.serviceName.orEmpty(),
            hostAddress = address,
            port = port,
            serviceType = serviceType,
            hostname = txtHost,
            peerId = txtPeerId,
        )
        val entryKey = "${serviceType.lowercase()}|${host.serviceName}|${host.url.lowercase()}"
        synchronized(lock) {
            liveByKey[entryKey] = host
            publishLocked(persist = true)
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

    private fun publishLocked(persist: Boolean = true, allowEmptyPersist: Boolean = false) {
        val localIPs = localInterfaceIPs()
        val liveFiltered = liveByKey.values.filterNot { isLocalSelfAddress(it.hostAddress, localIPs) }
        val cachedFiltered = cachedHosts.filterNot { isLocalSelfAddress(it.hostAddress, localIPs) }
        val deduped = deduplicateHosts(liveFiltered + cachedFiltered)
        _discoveredHosts.value = deduped
        if (persist && (liveByKey.isNotEmpty() || allowEmptyPersist)) {
            saveCachedHosts(deduplicateHosts(liveFiltered))
        }
    }

    private fun loadCachedHosts(): List<DiscoveredLanHost> {
        val raw = prefs.getString(KEY_CACHED_HOSTS, null) ?: return emptyList()
        val localIPs = localInterfaceIPs()
        return runCatching {
            deduplicateHosts(
                json.decodeFromString<List<DiscoveredLanHost>>(raw)
                    .filterNot { isLocalSelfAddress(it.hostAddress, localIPs) },
            )
        }.getOrDefault(emptyList())
    }

    private fun saveCachedHosts(hosts: List<DiscoveredLanHost>) {
        runCatching {
            if (hosts.isEmpty()) {
                prefs.edit().remove(KEY_CACHED_HOSTS).apply()
            } else {
                prefs.edit().putString(KEY_CACHED_HOSTS, json.encodeToString(hosts)).apply()
            }
        }
    }

    fun stopScan() {
        val manager = nsdManager
        val listeners = synchronized(lock) {
            cacheEvictionFuture?.cancel(false)
            cacheEvictionFuture = null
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
        runCatching {
            if (multicastLock?.isHeld == true) {
                multicastLock?.release()
            }
        }
        multicastLock = null
        _isScanning.value = false
    }
}
