package com.thodstein.omnicinema.hub

import android.content.Context
import android.os.Build
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.net.InetAddress
import java.net.ServerSocket
import java.util.concurrent.TimeUnit

/**
 * Runs the full OmniCinema Go Hub as an app-private child process on
 * 127.0.0.1:<random port>. The binary ships in jniLibs as
 * libomnicinema_hub.so for every Android ABI and is extracted to
 * nativeLibraryDir by the legacy packaging setting.
 */
class EmbeddedHubBridge(
    private val context: Context,
) {
    private var process: Process? = null

    @Synchronized
    fun handle(
        call: MethodCall,
        result: MethodChannel.Result,
    ) {
        when (call.method) {
            "start" -> start(call, result)
            "stop" -> {
                stopInternal()
                result.success(null)
            }
            "status" -> result.success(process?.isAlive == true)
            else -> result.notImplemented()
        }
    }

    @Synchronized
    fun stop() {
        stopInternal()
    }

    @Synchronized
    fun isRunning(): Boolean = process?.isAlive == true

    private fun stopInternal() {
        val current = process
        process = null
        if (current == null) return
        // Closing stdin triggers the Hub watchdog (graceful shutdown + SQLite close).
        try {
            current.outputStream.close()
        } catch (_: Exception) {
        }
        try {
            if (!current.waitFor(1500, TimeUnit.MILLISECONDS)) {
                current.destroy()
                if (!current.waitFor(1000, TimeUnit.MILLISECONDS)) {
                    current.destroyForcibly()
                }
            }
        } catch (_: Exception) {
            current.destroyForcibly()
        }
    }

    private fun start(
        call: MethodCall,
        result: MethodChannel.Result,
    ) {
        val token = call.argument<String>("token")?.trim().orEmpty()
        val manifestPath = call.argument<String>("manifestPath")?.trim().orEmpty()
        val cachePath = call.argument<String>("cachePath")?.trim().orEmpty()
        val localizationDir = call.argument<String>("localizationDir")?.trim().orEmpty()
        val extraEnv = call.argument<Map<String, String>>("env") ?: emptyMap()
        if (token.isEmpty() || manifestPath.isEmpty() || cachePath.isEmpty() || localizationDir.isEmpty()) {
            result.error("BAD_ARGS", "Не переданы параметры встроенного Hub", null)
            return
        }
        stopInternal()
        val binary = File(context.applicationInfo.nativeLibraryDir, "libomnicinema_hub.so")
        if (!binary.isFile) {
            result.error(
                "HUB_BINARY_MISSING",
                "Встроенный движок OmniCinema не найден для этой архитектуры (${Build.SUPPORTED_ABIS.joinToString()})",
                null,
            )
            return
        }
        val workDir = File(context.filesDir, "embedded_hub").apply { mkdirs() }
        val logDir = File(context.cacheDir, "embedded_hub").apply { mkdirs() }
        val logFile = File(logDir, "hub.log")
        val port =
            try {
                ServerSocket(0, 0, InetAddress.getByName("127.0.0.1")).use { it.localPort }
            } catch (error: Exception) {
                result.error(
                    "HUB_PORT",
                    "Не удалось выделить локальный порт: ${error.message}",
                    null,
                )
                return
            }
        val builder = ProcessBuilder(binary.absolutePath)
        builder.directory(workDir)
        builder.redirectErrorStream(true)
        builder.redirectOutput(ProcessBuilder.Redirect.appendTo(logFile))
        try {
            val env = builder.environment()
            env["HUB_PORT"] = port.toString()
            env["HUB_BIND_HOST"] = "127.0.0.1"
            env["HUB_API_TOKEN"] = token
            env["MANIFEST_PATH"] = manifestPath
            env["CACHE_DB_PATH"] = cachePath
            env["OMNICINEMA_DISABLE_SQLITE"] = "1"
            env["LOCALIZATION_DIR"] = localizationDir
            env["OMNICINEMA_EMBEDDED"] = "1"
            env["HOME"] = context.filesDir.absolutePath
            env["TMPDIR"] = context.cacheDir.absolutePath
            val reserved =
                setOf(
                    "HUB_PORT",
                    "HUB_BIND_HOST",
                    "HUB_API_TOKEN",
                    "MANIFEST_PATH",
                    "CACHE_DB_PATH",
                    "OMNICINEMA_DISABLE_SQLITE",
                    "LOCALIZATION_DIR",
                    "OMNICINEMA_EMBEDDED",
                    "HOME",
                    "TMPDIR",
                )
            for ((key, value) in extraEnv) {
                if (key.isBlank() || value.isBlank() || key in reserved) continue
                env[key] = value
            }
            val started = builder.start()
            process = started
            result.success(mapOf("port" to port))
        } catch (error: Exception) {
            stopInternal()
            result.error(
                "HUB_START_FAILED",
                "Не удалось запустить встроенный Hub: ${error.message}",
                null,
            )
        }
    }
}
