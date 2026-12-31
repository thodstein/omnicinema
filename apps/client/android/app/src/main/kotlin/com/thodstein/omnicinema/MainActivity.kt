package com.thodstein.omnicinema

import android.app.PictureInPictureParams
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.util.Rational
import android.view.Display
import android.view.WindowManager
import androidx.core.content.FileProvider
import com.thodstein.omnicinema.hub.EmbeddedHubBridge
import com.thodstein.omnicinema.tv.TvBridge
import com.thodstein.omnicinema.vpn.VpnBridge
import io.flutter.embedding.android.FlutterFragmentActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.File

class MainActivity : FlutterFragmentActivity() {
    companion object {
        private const val UPDATER_CHANNEL = "com.thodstein.omnicinema/updater"
        private const val EMBEDDED_HUB_CHANNEL = "com.thodstein.omnicinema/embedded_hub"
    }

    private var embeddedHub: EmbeddedHubBridge? = null
    private var tvBridge: TvBridge? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        val messenger = flutterEngine.dartExecutor.binaryMessenger

        val hubBridge = EmbeddedHubBridge(applicationContext)
        embeddedHub = hubBridge
        MethodChannel(messenger, EMBEDDED_HUB_CHANNEL).setMethodCallHandler { call, result ->
            hubBridge.handle(call, result)
        }

        // Android TV: home-screen channels, voice/global search and deep links.
        val bridge = TvBridge(applicationContext)
        tvBridge = bridge
        bridge.attach(messenger)
        bridge.handleIntent(intent)

        VpnBridge.attach(this, messenger) { intent ->
            startActivityForResult(intent, VpnBridge.CONSENT_REQUEST_CODE)
        }

        MethodChannel(messenger, UPDATER_CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "installApk" -> {
                    val path = call.argument<String>("path")
                    if (path.isNullOrEmpty()) {
                        result.error("BAD_ARGS", "Не передан путь к APK", null)
                    } else {
                        installApk(path, result)
                    }
                }
                else -> result.notImplemented()
            }
        }

        MethodChannel(messenger, "com.thodstein.omnicinema/pip").setMethodCallHandler { call, result ->
            when (call.method) {
                "isSupported" -> {
                    val supported =
                        Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
                            packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE)
                    result.success(supported)
                }
                "enter" -> {
                    val supported =
                        Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
                            packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE)
                    if (!supported) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    val width = (call.argument<Int>("width") ?: 16).coerceAtLeast(1)
                    val height = (call.argument<Int>("height") ?: 9).coerceAtLeast(1)
                    try {
                        val params =
                            PictureInPictureParams
                                .Builder()
                                .setAspectRatio(Rational(width, height))
                                .build()
                        result.success(enterPictureInPictureMode(params))
                    } catch (error: Exception) {
                        result.error("PIP_FAILED", error.message ?: "PiP error", null)
                    }
                }
                else -> result.notImplemented()
            }
        }

        MethodChannel(messenger, "com.thodstein.omnicinema/display").setMethodCallHandler { call, result ->
            when (call.method) {
                "setBrightness" -> {
                    val value = call.argument<Double>("value")
                    if (value == null) {
                        result.error("BAD_ARGS", "value required", null)
                    } else {
                        val attributes = window.attributes
                        attributes.screenBrightness = value.coerceIn(0.0, 1.0).toFloat()
                        window.attributes = attributes
                        result.success(true)
                    }
                }
                "resetBrightness" -> {
                    val attributes = window.attributes
                    attributes.screenBrightness = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE
                    window.attributes = attributes
                    result.success(null)
                }
                "setPreferredDisplayMode" -> {
                    val refreshRate = call.argument<Double>("refreshRate")
                    if (refreshRate == null || refreshRate <= 0.0) {
                        result.error("BAD_ARGS", "refreshRate required", null)
                    } else {
                        result.success(applyPreferredDisplayMode(refreshRate))
                    }
                }
                "clearPreferredDisplayMode" -> {
                    clearPreferredDisplayMode()
                    result.success(null)
                }
                else -> result.notImplemented()
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun currentDisplay(): Display? =
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                display
            } else {
                windowManager.defaultDisplay
            }
        } catch (_: Exception) {
            null
        }

    private fun applyPreferredDisplayMode(refreshRate: Double): Boolean {
        return try {
            val display = currentDisplay() ?: return false
            val modes = display.supportedModes?.filter { it.refreshRate > 0f } ?: return false
            if (modes.isEmpty()) return false
            // Prefer modes whose refresh rate is close to the target, then keep
            // the current resolution (or the highest available resolution) so
            // AFR never downgrades a 4K panel to 720p just because several
            // modes share 60 Hz.
            val near =
                modes
                    .filter { kotlin.math.abs(it.refreshRate.toDouble() - refreshRate) <= 0.75 }
                    .ifEmpty { modes }
            val current = display.mode
            val sameResolution =
                near.filter {
                    it.physicalWidth == current.physicalWidth &&
                        it.physicalHeight == current.physicalHeight
                }
            val pool =
                sameResolution.ifEmpty {
                    val maxPixels = near.maxOf { it.physicalWidth.toLong() * it.physicalHeight }
                    near.filter { it.physicalWidth.toLong() * it.physicalHeight == maxPixels }
                }
            val chosen =
                pool.minByOrNull {
                    kotlin.math.abs(it.refreshRate.toDouble() - refreshRate)
                } ?: return false
            val attributes = window.attributes
            attributes.preferredDisplayModeId = chosen.modeId
            window.attributes = attributes
            true
        } catch (_: Exception) {
            false
        }
    }

    private fun clearPreferredDisplayMode() {
        try {
            val attributes = window.attributes
            attributes.preferredDisplayModeId = 0
            window.attributes = attributes
        } catch (_: Exception) {
            // Some TV devices reject mode resets — keep the system default.
        }
    }

    private fun installApk(
        path: String,
        result: MethodChannel.Result,
    ) {
        val file = File(path)
        if (!file.exists()) {
            result.error("NO_FILE", "Файл обновления не найден: $path", null)
            return
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
            !packageManager.canRequestPackageInstalls()
        ) {
            // Let the user allow installing updates from OmniCinema, then return to the app
            // and press the update button again.
            val settings =
                Intent(
                    Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                    Uri.parse("package:$packageName"),
                ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            startActivity(settings)
            result.error(
                "INSTALL_PERMISSION_REQUIRED",
                "Разрешите установку обновлений из OmniCinema в открывшихся настройках и повторите попытку.",
                null,
            )
            return
        }
        try {
            val uri = FileProvider.getUriForFile(this, "$packageName.fileprovider", file)
            val intent =
                Intent(Intent.ACTION_VIEW).apply {
                    setDataAndType(uri, "application/vnd.android.package-archive")
                    addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                }
            startActivity(intent)
            result.success(true)
        } catch (error: Exception) {
            result.error("INSTALL_FAILED", "Не удалось запустить установщик: ${error.message}", null)
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        tvBridge?.handleIntent(intent)
    }

    override fun onDestroy() {
        tvBridge?.close()
        tvBridge = null
        embeddedHub?.stop()
        super.onDestroy()
    }

    // FlutterActivity receives the VpnService consent dialog result here.
    override fun onActivityResult(
        requestCode: Int,
        resultCode: Int,
        data: Intent?,
    ) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == VpnBridge.CONSENT_REQUEST_CODE) {
            VpnBridge.onConsentResult(resultCode == RESULT_OK)
        }
    }
}
