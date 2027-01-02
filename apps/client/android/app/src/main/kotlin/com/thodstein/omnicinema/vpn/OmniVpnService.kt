package com.thodstein.omnicinema.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import androidx.core.app.NotificationCompat
import com.thodstein.omnicinema.MainActivity
import libbox.AutoRedirectHandler
import libbox.AutoRedirectSession
import libbox.BridgeOptions
import libbox.BridgeSession
import libbox.CommandServer
import libbox.CommandServerHandler
import libbox.ConnectionOwner
import libbox.InterfaceUpdateListener
import libbox.Libbox
import libbox.LocalDNSTransport
import libbox.NeighborUpdateListener
import libbox.NetworkInterfaceIterator
import libbox.OverrideOptions
import libbox.PlatformInterface
import libbox.PlatformUser
import libbox.RoutePrefixIterator
import libbox.SetupOptions
import libbox.ShellSession
import libbox.StringIterator
import libbox.SystemProxyStatus
import libbox.TunOptions
import libbox.WIFIState
import java.net.Inet4Address
import java.net.Inet6Address
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.net.NetworkInterface as JavaNetworkInterface
import libbox.NetworkInterface as LibboxNetworkInterface

/**
 * Built-in VPN engine of OmniCinema.
 *
 * The native core is the sing-box libbox AAR ported from the RoadShield (NahemVPN) project:
 * sing-box v1.15 + AmneziaWG + MASQUE + XHTTP (arm64-v8a). The engine is bundled inside the APK, so
 * it is updated together with the application via the explicit "Проверить обновления" button.
 *
 * The service owns the TUN interface (created in [openTun] from libbox TunOptions), runs the libbox
 * CommandServer for a sing-box JSON configuration passed by the Flutter UI and keeps state for
 * [VpnBridge].
 */
class OmniVpnService :
    VpnService(),
    PlatformInterface {
    companion object {
        const val ENGINE_NAME = "sing-box libbox (NahemVPN / RoadShield build)"
        const val ENGINE_VERSION = "sing-box 1.15.0-alpha.13 + AmneziaWG"

        const val ACTION_CONNECT = "com.thodstein.omnicinema.vpn.action.CONNECT"
        const val ACTION_DISCONNECT = "com.thodstein.omnicinema.vpn.action.DISCONNECT"
        const val EXTRA_CONFIG_JSON = "config_json"
        const val EXTRA_KILL_SWITCH = "kill_switch"

        const val STATE_DISCONNECTED = "disconnected"
        const val STATE_CONNECTING = "connecting"
        const val STATE_CONNECTED = "connected"

        /** Kill-switch is active: traffic is routed into a black-hole TUN until reconnect. */
        const val STATE_BLOCKED = "blocked"
        const val STATE_ERROR = "error"

        const val PREFS_NAME = "omnicinema_vpn"
        const val PREF_KILL_SWITCH = "vpn_kill_switch"
        const val KILL_SWITCH_MESSAGE = "VPN отключён — сеть заблокирована до переподключения"
        const val BLOCKED_SESSION_NAME = "OmniCinema: сеть заблокирована"
        const val BLOCKED_NOTIFICATION_TITLE = "Сеть заблокирована"

        private const val CHANNEL_ID = "omnicinema_vpn"
        private const val NOTIFICATION_ID = 4108

        @Volatile
        var state: String = STATE_DISCONNECTED
            private set

        @Volatile
        var lastError: String? = null
            private set

        internal fun setState(
            value: String,
            error: String? = null,
        ) {
            state = value
            lastError = error
        }

        /** Kill-switch toggle persisted in SharedPreferences; enabled by default. */
        fun isKillSwitchEnabled(context: Context): Boolean =
            runCatching {
                context.applicationContext
                    .getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
                    .getBoolean(PREF_KILL_SWITCH, true)
            }.getOrDefault(true)

        fun setKillSwitchEnabled(
            context: Context,
            enabled: Boolean,
        ) {
            runCatching {
                context.applicationContext
                    .getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
                    .edit()
                    .putBoolean(PREF_KILL_SWITCH, enabled)
                    .apply()
            }
        }
    }

    private val worker = Executors.newSingleThreadExecutor()
    private val libboxInitialized = AtomicBoolean(false)

    @Volatile
    private var tunInterface: ParcelFileDescriptor? = null

    /**
     * Black-hole interface kept open while the kill-switch is active. Nothing reads from or
     * writes to this fd, so all routed packets are dropped by the kernel.
     */
    @Volatile
    private var blockingInterface: ParcelFileDescriptor? = null

    /** Incremented on every lifecycle transition so queued work from a previous one is ignored. */
    private val lifecycleToken = AtomicInteger(0)

    /** Incremented whenever an engine instance is replaced so stale callbacks are ignored. */
    private val serverGeneration = AtomicInteger(0)

    @Volatile
    private var commandServer: CommandServer? = null

    @Volatile
    private var interfaceListener: InterfaceUpdateListener? = null

    @Volatile
    private var defaultNetworkCallback: ConnectivityManager.NetworkCallback? = null

    @Volatile
    private var lastConfigJson: String? = null

    override fun onCreate() {
        super.onCreate()
        ensureNotificationChannel()
    }

    override fun onStartCommand(
        intent: Intent?,
        flags: Int,
        startId: Int,
    ): Int {
        when (intent?.action) {
            ACTION_CONNECT -> {
                // The connect intent carries the persisted kill-switch value; keep prefs in sync
                // so a service restart (START_STICKY) uses the same setting.
                if (intent.hasExtra(EXTRA_KILL_SWITCH)) {
                    setKillSwitchEnabled(this, intent.getBooleanExtra(EXTRA_KILL_SWITCH, true))
                }
                handleConnect(intent.getStringExtra(EXTRA_CONFIG_JSON))
            }
            ACTION_DISCONNECT -> handleDisconnect()
        }
        return START_STICKY
    }

    private fun handleConnect(configJson: String?) {
        val token = lifecycleToken.incrementAndGet()
        if (configJson.isNullOrBlank()) {
            setState(STATE_ERROR, "Не передана конфигурация sing-box")
            stopSelf()
            return
        }
        startForegroundCompat(buildNotification("Подключение…", "Запуск sing-box"))
        // Explicitly let the tunnel follow the system default network.
        runCatching { setUnderlyingNetworks(null) }
        val blockedNow = blockingInterface != null
        if (commandServer != null && configJson == lastConfigJson && !blockedNow) {
            updateNotification("VPN подключён", ENGINE_NAME)
            return
        }
        setState(STATE_CONNECTING)
        postLifecycle {
            if (token != lifecycleToken.get()) return@postLifecycle
            stopEngine()
            try {
                startLibbox(configJson)
                if (token != lifecycleToken.get()) {
                    // Disconnect/revoke won the race while the engine was starting.
                    stopEngine()
                    closeTunInterface()
                    return@postLifecycle
                }
                lastConfigJson = configJson
                // Safety net: the real tunnel has replaced any blocking interface.
                closeBlockingInterface()
                setState(STATE_CONNECTED)
                updateNotification("VPN подключён", ENGINE_NAME)
            } catch (err: Throwable) {
                lastConfigJson = null
                stopEngine()
                closeTunInterface()
                if (token != lifecycleToken.get()) return@postLifecycle
                val detail = "Ошибка запуска sing-box: ${err.message ?: err.javaClass.simpleName}"
                if (isKillSwitchEnabled(this)) {
                    // Kill-switch: never let traffic leak when the tunnel failed to start.
                    // The previous blocking interface (if any) is still valid — keep it.
                    enterBlockedState(force = false)
                } else {
                    setState(STATE_ERROR, detail)
                    stopForeground(STOP_FOREGROUND_REMOVE)
                    stopSelf()
                }
            }
        }
    }

    private fun startLibbox(configJson: String) {
        val generation = serverGeneration.incrementAndGet()
        val versionName =
            runCatching {
                packageManager.getPackageInfo(packageName, 0).versionName
            }.getOrNull() ?: "0.1.0"
        if (libboxInitialized.compareAndSet(false, true)) {
            val setup =
                SetupOptions().apply {
                    basePath = filesDir.absolutePath
                    workingPath = filesDir.absolutePath
                    tempPath = cacheDir.absolutePath
                    fixAndroidStack = true
                    logMaxLines = 500
                    debug = false
                    appVersion = versionName
                    appMarketingVersion = versionName
                    crashReportSource = "omnicinema"
                }
            try {
                Libbox.setup(setup)
            } catch (err: Throwable) {
                libboxInitialized.set(false)
                throw err
            }
        }
        val handler =
            object : CommandServerHandler {
                override fun connectSSHAgent(): Int = 0

                override fun getSystemProxyStatus(): SystemProxyStatus = SystemProxyStatus()

                override fun serviceReload() {}

                override fun serviceStop() {
                    // Stale handlers (engine replaced on purpose) must not touch the state.
                    if (generation != serverGeneration.get()) return
                    // The core stopped the service on its own: treat as an unexpected tunnel drop.
                    postLifecycle { onTunnelLost() }
                }

                override fun setSystemProxyEnabled(enabled: Boolean) {}

                override fun triggerNativeCrash() {}

                override fun writeDebugMessage(message: String) {}
            }
        val server = Libbox.newCommandServer(handler, this)
        try {
            server.start()
            val overrideOptions =
                OverrideOptions().apply {
                    autoRedirect = false
                    excludePackage = StringListIterator(emptyList())
                }
            server.startOrReloadService(configJson, overrideOptions)
            commandServer = server
        } catch (err: Throwable) {
            runCatching { server.closeService() }
            runCatching { server.close() }
            throw err
        }
    }

    private fun postLifecycle(action: () -> Unit) {
        if (worker.isShutdown) return
        runCatching { worker.execute(action) }
    }

    /** Closes the libbox engine and invalidates its callback generation. */
    private fun stopEngine() {
        serverGeneration.incrementAndGet()
        val server = commandServer
        commandServer = null
        if (server != null) {
            runCatching { server.closeService() }
            runCatching { server.close() }
        }
        closeDefaultInterfaceMonitor(null)
    }

    private fun closeTunInterface() {
        val fd = tunInterface
        tunInterface = null
        if (fd != null) runCatching { fd.close() }
    }

    private fun closeBlockingInterface() {
        val fd = blockingInterface
        blockingInterface = null
        if (fd != null) runCatching { fd.close() }
    }

    /** Unexpected tunnel drop (revoke, engine stop, connect failure) with kill-switch handling. */
    private fun onTunnelLost() {
        if (isKillSwitchEnabled(this)) {
            enterBlockedState(force = true)
        } else {
            handleDisconnectInternal()
        }
    }

    /**
     * Kill-switch: replaces the tunnel with a black-hole VPN interface so every packet (IPv4 and
     * IPv6, including this app's own traffic) is routed into a fd nobody reads from. The state is
     * reported as [STATE_BLOCKED] with [KILL_SWITCH_MESSAGE]; when Android refuses to establish
     * the interface (consent revoked or another VPN is active) a persistent notification explains
     * that network protection is lost and the service stops.
     */
    private fun enterBlockedState(force: Boolean) {
        lifecycleToken.incrementAndGet()
        stopEngine()
        closeTunInterface()
        lastConfigJson = null
        setState(STATE_BLOCKED, KILL_SWITCH_MESSAGE)
        val keepExistingBlock = !force && blockingInterface != null
        if (keepExistingBlock || establishBlockingInterface()) {
            updateNotification(BLOCKED_NOTIFICATION_TITLE, KILL_SWITCH_MESSAGE)
        } else {
            // establish() returned null / threw (permission revoked or another VPN is active).
            showBlockedFallbackNotification()
            stopForeground(STOP_FOREGROUND_DETACH)
            stopSelf()
        }
    }

    private fun establishBlockingInterface(): Boolean {
        closeBlockingInterface()
        return try {
            val builder =
                Builder()
                    .setSession(BLOCKED_SESSION_NAME)
                    .setMtu(1280)
                    .setBlocking(false)
            // Black-hole: route all traffic here and never read the fd, so packets are dropped.
            // No DNS servers are configured on purpose, and no app is excluded from the block.
            builder.addAddress("10.255.255.1", 32)
            builder.addRoute("0.0.0.0", 0)
            // IPv6 is blocked too when the device supports it (avoids IPv6 leaks).
            runCatching { builder.addAddress("fd00:255:255::1", 128) }
            runCatching { builder.addRoute("::", 0) }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                runCatching { builder.setMetered(false) }
            }
            val pfd = builder.establish()
            if (pfd == null) {
                false
            } else {
                blockingInterface = pfd
                true
            }
        } catch (_: Throwable) {
            false
        }
    }

    private fun handleDisconnect() {
        lifecycleToken.incrementAndGet()
        postLifecycle { handleDisconnectInternal() }
    }

    private fun handleDisconnectInternal() {
        releaseTunnelResources()
        setState(STATE_DISCONNECTED)
        cancelNotification()
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun releaseTunnelResources() {
        lastConfigJson = null
        stopEngine()
        closeTunInterface()
        closeBlockingInterface()
    }

    override fun onRevoke() {
        // System revoked the tunnel (user/system settings or another VPN took over).
        lifecycleToken.incrementAndGet()
        postLifecycle {
            if (isKillSwitchEnabled(this)) {
                enterBlockedState(force = true)
            } else {
                handleDisconnectInternal()
            }
        }
        super.onRevoke()
    }

    override fun onDestroy() {
        lifecycleToken.incrementAndGet()
        worker.shutdownNow()
        releaseTunnelResources()
        // Keep ERROR/BLOCKED: lastError and the blocked warning must survive stopSelf().
        if (state == STATE_CONNECTED || state == STATE_CONNECTING) {
            setState(STATE_DISCONNECTED)
        }
        super.onDestroy()
    }

    // --- libbox.PlatformInterface: TUN creation and platform hooks -------------------------------

    override fun openTun(options: TunOptions): Int {
        val builder =
            Builder()
                .setSession("OmniCinema VPN")
                .setMtu(if (options.mtu > 0) options.mtu else 1280)
                .setBlocking(false)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            runCatching { builder.setMetered(false) }
        }
        var hasV4 = false
        var hasV6 = false
        forEachRoute(options.inet4Address) { prefix ->
            if (runCatching { builder.addAddress(prefix.address(), prefix.prefix()) }.isSuccess) hasV4 = true
        }
        forEachRoute(options.inet6Address) { prefix ->
            if (runCatching { builder.addAddress(prefix.address(), prefix.prefix()) }.isSuccess) hasV6 = true
        }
        if (!hasV4) builder.addAddress("172.19.0.1", 30)
        if (!hasV6) runCatching { builder.addAddress("fdfe:dcba:9876::1", 126) }
        var hasV4Route = false
        var hasV6Route = false
        forEachRoute(options.inet4RouteAddress) { prefix ->
            if (runCatching { builder.addRoute(prefix.address(), prefix.prefix()) }.isSuccess) hasV4Route = true
        }
        forEachRoute(options.inet4RouteRange) { prefix ->
            if (runCatching { builder.addRoute(prefix.address(), prefix.prefix()) }.isSuccess) hasV4Route = true
        }
        forEachRoute(options.inet6RouteAddress) { prefix ->
            if (runCatching { builder.addRoute(prefix.address(), prefix.prefix()) }.isSuccess) hasV6Route = true
        }
        forEachRoute(options.inet6RouteRange) { prefix ->
            if (runCatching { builder.addRoute(prefix.address(), prefix.prefix()) }.isSuccess) hasV6Route = true
        }
        if (options.autoRoute && !hasV4Route) runCatching { builder.addRoute("0.0.0.0", 0) }
        if (options.autoRoute && !hasV6Route) runCatching { builder.addRoute("::", 0) }
        var dnsCount = 0
        forEachString(options.dnsServerAddress) { dns ->
            dnsCount++
            runCatching { builder.addDnsServer(dns) }
        }
        if (dnsCount == 0) builder.addDnsServer("1.1.1.1")
        var allowedCount = 0
        forEachString(options.includePackage) { pkg ->
            if (runCatching { builder.addAllowedApplication(pkg) }.isSuccess) allowedCount++
        }
        if (allowedCount > 0) {
            runCatching { builder.allowBypass() }
        } else {
            val disallowed = LinkedHashSet<String>()
            forEachString(options.excludePackage) { disallowed += it }
            // Never route OmniCinema itself through TUN: update checks and Hub API stay direct.
            disallowed += packageName
            disallowed.forEach { pkg -> runCatching { builder.addDisallowedApplication(pkg) } }
        }
        // Only one VPN interface can exist per app: release the previous tunnel and any
        // blocking (kill-switch) interface right before establishing the new TUN.
        closeTunInterface()
        closeBlockingInterface()
        val pfd =
            builder.establish() ?: throw IllegalStateException("VpnService.Builder.establish() returned null")
        tunInterface = pfd
        runCatching { setUnderlyingNetworks(null) }
        return pfd.fd
    }

    private fun forEachRoute(
        iterator: RoutePrefixIterator?,
        action: (libbox.RoutePrefix) -> Unit,
    ) {
        if (iterator == null) return
        while (iterator.hasNext()) {
            action(iterator.next())
        }
    }

    private fun forEachString(
        iterator: StringIterator?,
        action: (String) -> Unit,
    ) {
        if (iterator == null) return
        while (iterator.hasNext()) {
            iterator.next()?.let(action)
        }
    }

    override fun autoDetectInterfaceControl(fd: Int) {
        runCatching { protect(fd) }
    }

    override fun cancelNotification(
        key: String?,
        userId: Int,
    ) {}

    override fun checkPlatformShell() {}

    override fun clearDNSCache() {}

    override fun closeDefaultInterfaceMonitor(listener: InterfaceUpdateListener?) {
        interfaceListener = null
        val callback = defaultNetworkCallback
        defaultNetworkCallback = null
        if (callback != null) {
            val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            if (cm != null) runCatching { cm.unregisterNetworkCallback(callback) }
        }
    }

    override fun closeNeighborMonitor(listener: NeighborUpdateListener?) {}

    override fun createAutoRedirect(
        token: ByteArray?,
        handler: AutoRedirectHandler?,
    ): AutoRedirectSession? = null

    override fun createBridge(options: BridgeOptions?): BridgeSession? = null

    override fun findConnectionOwner(
        ipProtocol: Int,
        sourceAddress: String?,
        sourcePort: Int,
        destinationAddress: String?,
        destinationPort: Int,
    ): ConnectionOwner = ConnectionOwner()

    override fun getInterfaces(): NetworkInterfaceIterator? {
        val result = mutableListOf<LibboxNetworkInterface>()
        try {
            val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
            val activeNetwork = cm?.let { resolveDefaultNetwork(it) }
            val activeProperties =
                if (cm != null && activeNetwork != null) {
                    runCatching { cm.getLinkProperties(activeNetwork) }.getOrNull()
                } else {
                    null
                }
            val interfaces = JavaNetworkInterface.getNetworkInterfaces()
            if (interfaces != null) {
                while (interfaces.hasMoreElements()) {
                    val nif = interfaces.nextElement()
                    val up = runCatching { nif.isUp }.getOrDefault(false)
                    if (!up) continue
                    val name = nif.name.orEmpty()
                    if (name.isBlank()) continue
                    val addresses = mutableListOf<String>()
                    runCatching {
                        nif.interfaceAddresses.forEach { ifaceAddress ->
                            val addr = ifaceAddress.address ?: return@forEach
                            val host = addr.hostAddress?.substringBefore('%') ?: return@forEach
                            if (host.isBlank()) return@forEach
                            val maxBits = if (addr is Inet6Address) 128 else 32
                            val prefix = ifaceAddress.networkPrefixLength.toInt()
                            if (prefix in 0..maxBits) addresses += "$host/$prefix"
                        }
                    }
                    if (addresses.isEmpty()) {
                        runCatching {
                            val iterator = nif.inetAddresses
                            while (iterator.hasMoreElements()) {
                                val address = iterator.nextElement()
                                val host = address.hostAddress?.substringBefore('%') ?: continue
                                if (host.isBlank()) continue
                                val prefix = if (address is Inet4Address) 32 else 128
                                addresses += "$host/$prefix"
                            }
                        }
                    }
                    if (addresses.isEmpty()) continue
                    val isActive = activeProperties?.interfaceName == name
                    val entry = LibboxNetworkInterface()
                    entry.setIndex(runCatching { nif.index }.getOrDefault(0))
                    entry.setMTU(runCatching { nif.mtu }.getOrDefault(1500))
                    entry.setName(name)
                    entry.setAddresses(StringListIterator(addresses))
                    var flags = 0
                    if (up) flags = flags or 1
                    if (runCatching { nif.isLoopback }.getOrDefault(false)) flags = flags or 4
                    if (runCatching { nif.isPointToPoint }.getOrDefault(false)) flags = flags or 8
                    if (runCatching { nif.supportsMulticast() }.getOrDefault(false)) flags = flags or 16
                    entry.setFlags(flags)
                    entry.setType(classifyInterfaceType(name))
                    val dnsServers =
                        if (isActive) {
                            activeProperties?.dnsServers?.mapNotNull { it.hostAddress?.substringBefore('%') }.orEmpty()
                        } else {
                            emptyList()
                        }
                    entry.setDNSServer(StringListIterator(dnsServers))
                    entry.setDNSSearchDomain(StringListIterator(emptyList()))
                    val gateways =
                        if (isActive) {
                            activeProperties
                                ?.routes
                                ?.filter { it.isDefaultRoute }
                                ?.mapNotNull { it.gateway?.hostAddress?.substringBefore('%') }
                                .orEmpty()
                        } else {
                            emptyList()
                        }
                    entry.setGateway(StringListIterator(gateways))
                    val metered =
                        if (isActive && cm != null && activeNetwork != null) {
                            runCatching { cm.isActiveNetworkMetered }.getOrDefault(false)
                        } else {
                            false
                        }
                    entry.setMetered(metered)
                    result += entry
                }
            }
        } catch (_: Throwable) {
            // Interface enumeration is best-effort; the core falls back to direct dialing.
        }
        return LibboxNetworkInterfaceIterator(result)
    }

    override fun includeAllNetworks(): Boolean = false

    override fun localDNSTransport(): LocalDNSTransport? = null

    override fun lookupSFTPServer(): String = ""

    override fun lookupUser(name: String?): PlatformUser =
        PlatformUser().apply {
            username = name.orEmpty()
        }

    override fun openShellSession(
        user: PlatformUser?,
        command: String?,
        args: StringIterator?,
        env: String?,
        rows: Int,
        cols: Int,
    ): ShellSession? = null

    override fun readSystemSSHHostKey(): String = ""

    override fun readWIFIState(): WIFIState? = null

    override fun registerMyInterface(name: String?) {}

    override fun sendNotification(notification: libbox.Notification?) {}

    override fun startDefaultInterfaceMonitor(listener: InterfaceUpdateListener?) {
        interfaceListener = listener
        val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
        if (cm == null) {
            runCatching { listener?.updateDefaultInterface("", -1, false, false) }
            return
        }
        defaultNetworkCallback?.let { previous -> runCatching { cm.unregisterNetworkCallback(previous) } }
        val callback =
            object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    publishDefaultInterface(cm)
                }

                override fun onCapabilitiesChanged(
                    network: Network,
                    networkCapabilities: NetworkCapabilities,
                ) {
                    publishDefaultInterface(cm)
                }

                override fun onLinkPropertiesChanged(
                    network: Network,
                    linkProperties: LinkProperties,
                ) {
                    publishDefaultInterface(cm)
                }

                override fun onLost(network: Network) {
                    publishDefaultInterface(cm)
                }
            }
        defaultNetworkCallback = callback
        val request =
            NetworkRequest
                .Builder()
                .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                .build()
        runCatching { cm.registerNetworkCallback(request, callback) }
        publishDefaultInterface(cm)
    }

    private fun resolveDefaultNetwork(cm: ConnectivityManager): Network? {
        val active = runCatching { cm.activeNetwork }.getOrNull()
        val activeCaps = active?.let { runCatching { cm.getNetworkCapabilities(it) }.getOrNull() }
        if (active != null && activeCaps?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) != true) {
            return active
        }
        val candidates = runCatching { cm.allNetworks }.getOrNull().orEmpty()
        var fallback: Network? = null
        for (network in candidates) {
            val caps = runCatching { cm.getNetworkCapabilities(network) }.getOrNull() ?: continue
            if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) continue
            if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) continue
            val lp = runCatching { cm.getLinkProperties(network) }.getOrNull()
            val iface = lp?.interfaceName.orEmpty()
            if (iface.isNotBlank() && !iface.startsWith("tun")) {
                return network
            }
            if (fallback == null) fallback = network
        }
        return fallback ?: active
    }

    private fun publishDefaultInterface(cm: ConnectivityManager) {
        try {
            val listener = interfaceListener ?: return
            val network = resolveDefaultNetwork(cm)
            if (network == null) {
                runCatching { listener.updateDefaultInterface("", -1, false, false) }
                return
            }
            val properties = runCatching { cm.getLinkProperties(network) }.getOrNull()
            val name = properties?.interfaceName.orEmpty()
            val index =
                if (name.isBlank()) {
                    -1
                } else {
                    runCatching { JavaNetworkInterface.getByName(name)?.index }.getOrNull() ?: -1
                }
            val caps = runCatching { cm.getNetworkCapabilities(network) }.getOrNull()
            val metered = caps?.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) == false
            val path =
                when {
                    caps?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true -> "wifi"
                    caps?.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) == true -> "cellular"
                    caps?.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) == true -> "ethernet"
                    else -> "other"
                }
            runCatching { listener.updateDefaultInterface(name, index, metered, false) }
            runCatching { listener.updateNetworkPath(path) }
        } catch (_: Throwable) {
            // ConnectivityManager callbacks must never crash the VPN service on OEM quirks.
        }
    }

    private fun classifyInterfaceType(name: String): Int {
        val lower = name.lowercase()
        return when {
            lower.startsWith("wlan") || lower.startsWith("swlan") || lower.contains("wifi") -> Libbox.InterfaceTypeWIFI
            lower.startsWith("rmnet") || lower.startsWith("ccmni") || lower.contains("cellular") -> Libbox.InterfaceTypeCellular
            lower.startsWith("eth") || lower.startsWith("en") -> Libbox.InterfaceTypeEthernet
            else -> Libbox.InterfaceTypeOther
        }
    }

    private class StringListIterator(
        private val values: List<String>,
    ) : StringIterator {
        private var index = 0

        override fun hasNext(): Boolean = index < values.size

        override fun len(): Int = values.size

        override fun next(): String = if (index < values.size) values[index++] else ""
    }

    private class LibboxNetworkInterfaceIterator(
        private val values: List<LibboxNetworkInterface>,
    ) : NetworkInterfaceIterator {
        private var index = 0

        override fun hasNext(): Boolean = index < values.size

        override fun next(): LibboxNetworkInterface = if (index < values.size) values[index++] else LibboxNetworkInterface()
    }

    override fun startNeighborMonitor(listener: NeighborUpdateListener?) {}

    override fun tailscaleHostname(): String = ""

    override fun underNetworkExtension(): Boolean = false

    override fun usePlatformAutoDetectInterfaceControl(): Boolean = true

    override fun usePlatformAutoRedirect(): Boolean = false

    override fun usePlatformBridge(): Boolean = false

    override fun usePlatformShell(): Boolean = false

    // --- foreground notification --------------------------------------------------------------

    private fun ensureNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val channel =
                NotificationChannel(
                    CHANNEL_ID,
                    "OmniCinema VPN",
                    NotificationManager.IMPORTANCE_LOW,
                ).apply {
                    description = "Статус встроенного VPN OmniCinema"
                    setShowBadge(false)
                }
            getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
        }
    }

    private fun buildNotification(
        title: String,
        text: String,
    ): Notification {
        val openApp =
            PendingIntent.getActivity(
                this,
                0,
                Intent(this, MainActivity::class.java),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
        val disconnect =
            PendingIntent.getService(
                this,
                1,
                Intent(this, OmniVpnService::class.java).setAction(ACTION_DISCONNECT),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
        return NotificationCompat
            .Builder(this, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.ic_lock_lock)
            .setContentTitle("OmniCinema VPN • $title")
            .setContentText(text)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(openApp)
            .addAction(0, "Отключить", disconnect)
            .build()
    }

    private fun startForegroundCompat(notification: Notification) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun updateNotification(
        title: String,
        text: String,
    ) {
        val manager = getSystemService(NotificationManager::class.java)
        runCatching { manager?.notify(NOTIFICATION_ID, buildNotification(title, text)) }
    }

    private fun showBlockedFallbackNotification() {
        val manager = getSystemService(NotificationManager::class.java)
        runCatching {
            manager?.notify(
                NOTIFICATION_ID,
                buildNotification(BLOCKED_NOTIFICATION_TITLE, KILL_SWITCH_MESSAGE),
            )
        }
    }

    private fun cancelNotification() {
        val manager = getSystemService(NotificationManager::class.java)
        runCatching { manager?.cancel(NOTIFICATION_ID) }
    }
}
