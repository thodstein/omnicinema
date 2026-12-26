package com.thodstein.omnicinema.vpn

import android.content.Context
import android.content.Intent
import android.net.VpnService
import androidx.core.content.ContextCompat
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodChannel

/**
 * Flutter <-> Android bridge of the built-in VPN engine (sing-box libbox ported from NahemVPN).
 *
 * Channel: `com.thodstein.omnicinema/vpn`.
 * Methods: capabilities, status, lastError, prepare, connect (sing-box JSON config), disconnect.
 */
object VpnBridge {
    const val CONSENT_REQUEST_CODE = 4107
    private const val CHANNEL = "com.thodstein.omnicinema/vpn"

    private var pendingConsent: MethodChannel.Result? = null

    fun attach(
        context: Context,
        messenger: BinaryMessenger,
        requestConsent: (Intent) -> Unit,
    ) {
        val appContext = context.applicationContext
        val channel = MethodChannel(messenger, CHANNEL)
        channel.setMethodCallHandler { call, result ->
            when (call.method) {
                "capabilities" ->
                    result.success(
                        mapOf(
                            "supported" to true,
                            "engineReady" to true,
                            "platform" to "android",
                            "engine" to OmniVpnService.ENGINE_NAME,
                            "engineVersion" to OmniVpnService.ENGINE_VERSION,
                            "reason" to "",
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
