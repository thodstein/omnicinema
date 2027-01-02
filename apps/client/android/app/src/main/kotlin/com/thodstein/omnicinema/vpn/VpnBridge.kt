package com.thodstein.omnicinema.vpn

import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import androidx.core.content.ContextCompat
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel

/**
 * Flutter <-> Android bridge of the built-in VPN engine (sing-box libbox ported from NahemVPN).
 *
 * Channel: `com.thodstein.omnicinema/vpn`.
 * Methods: capabilities, status, lastError, prepare, connect (sing-box JSON config), disconnect,
 * getKillSwitch, setKillSwitch (persisted in SharedPreferences `vpn_kill_switch`, default true;
 * forwarded to OmniVpnService as an Intent extra so a dropped tunnel keeps traffic blocked).
 */
object VpnBridge {
    const val CONSENT_REQUEST_CODE = 4107
    private const val CHANNEL = "com.thodstein.omnicinema/vpn"

    private var pendingConsent: MethodChannel.Result? = null

    // The bundled libgojni.so exists only for arm64-v8a and libbox requires API 29+.
    // On other devices (e.g. Android 9 armeabi-v7a TV) the engine must never be
    // touched: reporting "unsupported" keeps the app fully functional without VPN.
    private fun engineSupported(): Boolean =
        Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q &&
            Build.SUPPORTED_ABIS.any { it.equals("arm64-v8a", ignoreCase = true) }

    private fun unsupportedReason(): String =
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            "Встроенный VPN требует Android 10+ (API 29)"
        } else {
            "Встроенный VPN поддерживается только на arm64-v8a"
        }

    private fun boolArgument(arguments: Any?): Boolean? =
        when (arguments) {
            is Boolean -> arguments
            is Map<*, *> -> (arguments["enabled"] ?: arguments["value"]) as? Boolean
            else -> null
        }

    fun attach(
        context: Context,
        messenger: BinaryMessenger,
        requestConsent: (Intent) -> Unit,
    ) {
        val appContext = context.applicationContext
        val channel = MethodChannel(messenger, CHANNEL)
        channel.setMethodCallHandler { call, result ->
            val supported = engineSupported()
            // Kill-switch preference only touches SharedPreferences; it is exposed on all
            // devices so the UI toggle stays readable even where the engine is unsupported.
            if (call.method == "getKillSwitch") {
                result.success(OmniVpnService.isKillSwitchEnabled(appContext))
                return@setMethodCallHandler
            }
            if (call.method == "setKillSwitch") {
                val enabled = boolArgument(call.arguments)
                if (enabled == null) {
                    result.error("BAD_ARGS", "Не передан параметр enabled для kill-switch", null)
                } else {
                    OmniVpnService.setKillSwitchEnabled(appContext, enabled)
                    // Returns whether the platform can enforce the toggle (engine bundled).
                    result.success(supported)
                }
                return@setMethodCallHandler
            }
            if (!supported && call.method != "capabilities") {
                when (call.method) {
                    "status" -> result.success(OmniVpnService.STATE_DISCONNECTED)
                    "lastError" -> result.success(null)
                    "disconnect" -> result.success(null)
                    "prepare", "connect" -> result.error("UNSUPPORTED", unsupportedReason(), null)
                    else -> result.notImplemented()
                }
                return@setMethodCallHandler
            }
            when (call.method) {
                "capabilities" ->
                    result.success(
                        mapOf(
                            "supported" to supported,
                            "engineReady" to supported,
                            "platform" to "android",
                            "engine" to OmniVpnService.ENGINE_NAME,
                            "engineVersion" to OmniVpnService.ENGINE_VERSION,
                            "reason" to if (supported) "" else unsupportedReason(),
                        ),
                    )
                "status" -> result.success(OmniVpnService.state)
                "lastError" -> result.success(OmniVpnService.lastError)
                "prepare" -> {
                    val consentIntent = VpnService.prepare(context)
                    if (consentIntent == null) {
                        result.success(true)
                    } else {
                        pendingConsent = result
                        requestConsent(consentIntent)
                    }
                }
                "connect" -> {
                    val config = call.argument<String>("config")
                    if (config.isNullOrBlank()) {
                        result.error("BAD_CONFIG", "Пустая конфигурация sing-box", null)
                        return@setMethodCallHandler
                    }
                    try {
                        val intent =
                            Intent(appContext, OmniVpnService::class.java)
                                .setAction(OmniVpnService.ACTION_CONNECT)
                                .putExtra(OmniVpnService.EXTRA_CONFIG_JSON, config)
                                .putExtra(
                                    OmniVpnService.EXTRA_KILL_SWITCH,
                                    OmniVpnService.isKillSwitchEnabled(appContext),
                                )
                        ContextCompat.startForegroundService(appContext, intent)
                        OmniVpnService.setState(OmniVpnService.STATE_CONNECTING)
                        result.success(null)
                    } catch (error: Exception) {
                        result.error(
                            "CONNECT_FAILED",
                            "Не удалось запустить VPN-сервис: ${error.message}",
                            null,
                        )
                    }
                }
                "disconnect" -> {
                    try {
                        val intent =
                            Intent(appContext, OmniVpnService::class.java)
                                .setAction(OmniVpnService.ACTION_DISCONNECT)
                        appContext.startService(intent)
                        OmniVpnService.setState(OmniVpnService.STATE_DISCONNECTED)
                        result.success(null)
                    } catch (error: Exception) {
                        result.error(
                            "DISCONNECT_FAILED",
                            "Не удалось остановить VPN-сервис: ${error.message}",
                            null,
                        )
                    }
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
