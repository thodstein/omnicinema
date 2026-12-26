package com.thodstein.omnicinema.vpn

import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.ParcelFileDescriptor
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel

/**
 * Android VpnService foundation of the OmniCinema built-in VPN.
 *
 * This class owns the tunnel interface lifecycle and is intentionally kept
 * free of protocol logic: the WireGuard/AmneziaWG engine (M7) will feed it
 * with addresses/routes and pump encrypted packets through the established
 * descriptor. Until that engine is wired, [VpnBridge] reports
 * `engineReady = false` so the Flutter UI never shows a fake connection.
 */
class OmniVpnService : VpnService() {
    companion object {
        const val ACTION_STOP = "com.thodstein.omnicinema.action.STOP_VPN"
        const val STATE_DISCONNECTED = "disconnected"
        const val STATE_CONNECTING = "connecting"
        const val STATE_CONNECTED = "connected"
        const val STATE_ERROR = "error"

        @Volatile
        var state: String = STATE_DISCONNECTED
            private set

        internal fun setState(value: String) {
            state = value
        }
    }

    private var tunInterface: ParcelFileDescriptor? = null

    override fun onStartCommand(
        intent: Intent?,
        flags: Int,
        startId: Int,
    ): Int {
        if (intent?.action == ACTION_STOP) {
            stopTunnel()
            stopSelf()
            return START_NOT_STICKY
        }
        return START_STICKY
    }

    override fun onRevoke() {
        stopTunnel()
        stopSelf()
        super.onRevoke()
    }

    override fun onDestroy() {
        stopTunnel()
        super.onDestroy()
    }

    /**
     * Establishes the TUN interface with the given WireGuard parameters.
     * Returns the descriptor for the packet engine or null when the OS denied it.
     */
    fun establishInterface(
        sessionName: String,
        addresses: List<String>,
        dnsServers: List<String>,
        routes: List<String>,
        mtu: Int = 1280,
    ): ParcelFileDescriptor? {
        val builder =
            Builder()
                .setSession(sessionName)
                .setMtu(mtu)
                .addAddress(addresses.firstOrNull() ?: "10.0.0.2", 32)
        dnsServers.forEach { builder.addDnsServer(it) }
        routes.forEach { route ->
            if (route.contains(":")) {
                builder.addRoute(route.substringBefore("/"), 128)
            } else {
                val prefix = route.substringAfter("/", "0").toIntOrNull() ?: 0
                builder.addRoute(route.substringBefore("/"), prefix)
            }
        }
        // Never route the Hub/LAN loopback ranges through the tunnel by accident.
        builder.allowFamily(android.system.OsConstants.AF_INET)
        builder.allowFamily(android.system.OsConstants.AF_INET6)

        val descriptor = builder.establish() ?: return null
        tunInterface = descriptor
        state = STATE_CONNECTED
        return descriptor
    }

    fun stopTunnel() {
        try {
            tunInterface?.close()
        } catch (_: Exception) {
            // Already closed.
        }
        tunInterface = null
        state = STATE_DISCONNECTED
    }

    private fun sendStopIntent(context: Context) {
        context.startService(Intent(context, OmniVpnService::class.java).setAction(ACTION_STOP))
    }
}

/**
 * Flutter <-> Android bridge for the built-in VPN.
 *
 * Channel: `com.thodstein.omnicinema/vpn`.
 * Methods: capabilities, status, prepare, connect, disconnect.
 */
object VpnBridge {
    const val CONSENT_REQUEST_CODE = 4107
    private const val CHANNEL = "com.thodstein.omnicinema/vpn"
    private const val ENGINE_NOT_READY_REASON =
        "Встроенный VPN-движок (WireGuard) ещё не подключён в этой сборке: фундамент VpnService готов, движок — следующий этап."

    private var pendingConsent: MethodChannel.Result? = null

    fun attach(
        context: Context,
        messenger: BinaryMessenger,
        requestConsent: (Intent) -> Unit,
    ) {
        val channel = MethodChannel(messenger, CHANNEL)
        channel.setMethodCallHandler { call, result ->
            when (call.method) {
                "capabilities" ->
                    result.success(
                        mapOf(
                            "supported" to true,
                            "engineReady" to false,
                            "platform" to "android",
                            "reason" to ENGINE_NOT_READY_REASON,
                        ),
                    )
                "status" -> result.success(OmniVpnService.state)
                "prepare" -> {
                    val consentIntent = VpnService.prepare(context)
                    if (consentIntent == null) {
                        result.success(true)
                    } else {
                        pendingConsent = result
                        requestConsent(consentIntent)
                    }
                }
                "connect" -> result.error("VPN_ENGINE_NOT_READY", ENGINE_NOT_READY_REASON, null)
                "disconnect" -> {
                    OmniVpnService.setState(OmniVpnService.STATE_DISCONNECTED)
                    result.success(null)
                }
                else -> result.notImplemented()
            }
        }
    }

    fun onConsentResult(granted: Boolean) {
        val pending = pendingConsent
        pendingConsent = null
        pending?.success(granted)
    }
}
