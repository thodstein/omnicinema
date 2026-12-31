package com.thodstein.omnicinema.hub

import android.content.Context
import android.os.Build
import android.os.Handler
import android.os.Looper
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import org.json.JSONObject
import java.io.File
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.ServerSocket
import java.net.URL
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Runs the full OmniCinema Go Hub as an app-private child process on
 * 127.0.0.1:<random port>. The binary ships in jniLibs as
 * libomnicinema_hub.so for every Android ABI and is extracted to
 * nativeLibraryDir by the legacy packaging setting.
 *
 * Also runs the TorrServer sidecar (libtorrserver.so from jniLibs) on its own
 * loopback port and passes TORRSERVER_URL to the Hub so RAM torrent streaming
 * works without an external server.
 */
class EmbeddedHubBridge(
    private val context: Context,
) {
    // All start/stop work (sidecar launch, HTTP /shutdown, waitFor) runs on a
    // single background executor so the main thread/MethodChannel handler is
    // never blocked (ANR-free) and operations stay strictly ordered.
    private val executor: ExecutorService = Executors.newSingleThreadExecutor()
    private val mainHandler = Handler(Looper.getMainLooper())

    @Volatile
    private var process: Process? = null

    @Volatile
    private var torrServerProcess: Process? = null
    private var torrServerPort: Int? = null

    private fun postSuccess(
        result: MethodChannel.Result,
        value: Any?,
    ) {
        mainHandler.post { result.success(value) }
    }

    private fun postError(
        result: MethodChannel.Result,
        code: String,
        message: String?,
        details: Any?,
    ) {
        mainHandler.post { result.error(code, message, details) }
    }

    fun handle(
        call: MethodCall,
        result: MethodChannel.Result,
    ) {
        when (call.method) {
            "start" -> {
                val token = call.argument<String>("token")?.trim().orEmpty()
                val manifestPath = call.argument<String>("manifestPath")?.trim().orEmpty()
                val cachePath = call.argument<String>("cachePath")?.trim().orEmpty()
                val localizationDir = call.argument<String>("localizationDir")?.trim().orEmpty()
                val extraEnv = call.argument<Map<String, String>>("env") ?: emptyMap()
                executor.execute {
                    startInternal(
                        token,
                        manifestPath,
                        cachePath,
                        localizationDir,
                        extraEnv,
                        result,
                    )
                }
            }
            "stop" ->
                executor.execute {
                    stopInternal()
                    postSuccess(result, null)
                }
            "status" -> result.success(process?.isAlive == true)
            else -> result.notImplemented()
        }
    }

    fun stop() {
        executor.execute { stopInternal() }
    }

    fun isRunning(): Boolean = process?.isAlive == true

    @Synchronized
    private fun stopInternal() {
        stopHubProcess()
        stopTorrServerSidecar()
    }

    private fun stopHubProcess() {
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

    private fun torrServerShutdown(
        port: Int,
        connectTimeoutMs: Int,
        readTimeoutMs: Int,
    ) {
        try {
            val connection =
                (URL("http://127.0.0.1:$port/shutdown").openConnection() as HttpURLConnection).apply {
                    requestMethod = "GET"
                    connectTimeout = connectTimeoutMs
                    readTimeout = readTimeoutMs
                    instanceFollowRedirects = false
                }
            try {
                connection.responseCode
            } finally {
                connection.disconnect()
            }
        } catch (_: Exception) {
        }
    }

    private fun torrServerPortFile(): File = File(File(context.filesDir, "embedded_torrserver"), "sidecar_port.txt")

    private fun stopTorrServerSidecar() {
        val current = torrServerProcess
        val port = torrServerPort
        torrServerProcess = null
        torrServerPort = null
        val portFile =
            try {
                torrServerPortFile()
            } catch (_: Exception) {
                null
            }
        if (current != null) {
            if (port != null) {
                torrServerShutdown(port, 700, 700)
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
        } else if (portFile != null && portFile.isFile) {
            // Orphaned sidecar from a previous app process: stop it by its saved port.
            val orphanPort =
                try {
                    portFile.readText().trim().toIntOrNull()
                } catch (_: Exception) {
                    null
                }
            if (orphanPort != null && orphanPort > 0) {
                torrServerShutdown(orphanPort, 500, 500)
            }
        }
        try {
            if (portFile != null && portFile.exists()) portFile.delete()
        } catch (_: Exception) {
        }
    }

    private fun startTorrServerSidecar(workDir: File): String? {
        val binary = File(context.applicationInfo.nativeLibraryDir, "libtorrserver.so")
        if (!binary.isFile) return null
        val dataDir = File(context.filesDir, "embedded_torrserver").apply { mkdirs() }
        val logDir = File(context.cacheDir, "embedded_torrserver").apply { mkdirs() }
        val logFile = File(logDir, "torrserver.log")
        val portFile = File(dataDir, "sidecar_port.txt")
        var started: Process? = null
        try {
            if (portFile.isFile) {
                val previousPort = portFile.readText().trim().toIntOrNull()
                if (previousPort != null && previousPort > 0) {
                    torrServerShutdown(previousPort, 500, 500)
                }
                portFile.delete()
            }
            val port = ServerSocket(0, 0, InetAddress.getByName("127.0.0.1")).use { it.localPort }
            val builder =
                ProcessBuilder(
                    binary.absolutePath,
                    "--ip",
                    "127.0.0.1",
                    "--port",
                    port.toString(),
                    "--path",
                    dataDir.absolutePath,
                )
            builder.directory(workDir)
            builder.redirectErrorStream(true)
            builder.redirectOutput(ProcessBuilder.Redirect.appendTo(logFile))
            val env = builder.environment()
            env["HOME"] = context.filesDir.absolutePath
            env["TMPDIR"] = context.cacheDir.absolutePath
            val startedProcess = builder.start()
            started = startedProcess
            torrServerProcess = startedProcess
            torrServerPort = port
            portFile.writeText(port.toString())
            // Mirror the desktop TorrServer hardening (`_awaitTorrServerReady` /
            // `_hardenTorrServerSettings` in embedded_hub_io.dart): wait for /echo,
            // then disable disk cache and LAN discovery via /settings. Runs on a
            // background thread so start()/UI are never blocked.
            startTorrServerHardening(startedProcess, port, logFile)
            return "http://127.0.0.1:$port"
        } catch (error: Exception) {
            torrServerProcess = null
            torrServerPort = null
            val processToKill = started
            if (processToKill != null) {
                try {
                    processToKill.destroy()
                } catch (_: Exception) {
                }
                try {
                    if (processToKill.isAlive) processToKill.destroyForcibly()
                } catch (_: Exception) {
                }
            }
            try {
                logFile.appendText("TorrServer sidecar start failed: ${error.message}\n")
            } catch (_: Exception) {
            }
            try {
                if (portFile.exists()) portFile.delete()
            } catch (_: Exception) {
            }
            return null
        }
    }

    private fun isCurrentTorrServer(process: Process): Boolean {
        if (torrServerProcess !== process) return false
        return try {
            process.isAlive
        } catch (_: Exception) {
            false
        }
    }

    private fun appendTorrServerLog(
        logFile: File,
        message: String,
    ) {
        try {
            logFile.appendText("$message\n")
        } catch (_: Exception) {
        }
    }

    private data class TorrServerHttpResult(
        val code: Int,
        val body: String,
    )

    private fun torrServerRequest(
        url: String,
        method: String,
        body: String?,
        connectTimeoutMs: Int,
        readTimeoutMs: Int,
    ): TorrServerHttpResult {
        val connection =
            (URL(url).openConnection() as HttpURLConnection).apply {
                requestMethod = method
                connectTimeout = connectTimeoutMs
                readTimeout = readTimeoutMs
                instanceFollowRedirects = false
                if (body != null) {
                    doOutput = true
                    setRequestProperty("Content-Type", "application/json")
                    setRequestProperty("Accept", "application/json")
                }
            }
        try {
            if (body != null) {
                connection.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            }
            val code = connection.responseCode
            val stream = if (code in 200..299) connection.inputStream else connection.errorStream
            val text = stream?.bufferedReader(Charsets.UTF_8)?.use { it.readText() }.orEmpty()
            return TorrServerHttpResult(code, text)
        } finally {
            connection.disconnect()
        }
    }

    private fun torrServerSettingsRequest(
        action: String,
        sets: JSONObject? = null,
    ): String {
        val payload = JSONObject()
        payload.put("action", action)
        if (sets != null) payload.put("sets", sets)
        return payload.toString()
    }

    private fun isHardenedTorrServerSettings(settings: JSONObject): Boolean {
        val bonjour = settings.has("EnableBonjour") && settings.optBoolean("EnableBonjour", true) == false
        val lpd = settings.has("EnableLPD") && settings.optBoolean("EnableLPD", true) == false
        val useDisk = settings.has("UseDisk") && settings.optBoolean("UseDisk", true) == false
        val savePath = if (settings.isNull("TorrentsSavePath")) "" else settings.optString("TorrentsSavePath", "")
        return bonjour && lpd && useDisk && savePath.isEmpty()
    }

    private fun startTorrServerHardening(
        process: Process,
        port: Int,
        logFile: File,
    ) {
        val runnable =
            Runnable {
                try {
                    awaitTorrServerAndHarden(process, port, logFile)
                } catch (error: Exception) {
                    // Never crash the app from the background hardener.
                    if (isCurrentTorrServer(process)) {
                        appendTorrServerLog(
                            logFile,
                            "TorrServer: ошибка фоновой настройки — ${error.message}",
                        )
                    }
                }
            }
        val thread = Thread(runnable, "omni-torrserver-harden")
        thread.isDaemon = true
        thread.start()
    }

    private fun awaitTorrServerAndHarden(
        process: Process,
        port: Int,
        logFile: File,
    ) {
        if (!isCurrentTorrServer(process)) return
        val baseUrl = "http://127.0.0.1:$port"
        var ready = false
        val deadline = System.currentTimeMillis() + 20_000L
        while (System.currentTimeMillis() < deadline) {
            if (!isCurrentTorrServer(process)) return
            try {
                val result = torrServerRequest("$baseUrl/echo", "GET", null, 1000, 1000)
                if (result.code == 200 && result.body.trim().isNotEmpty()) {
                    ready = true
                    break
                }
            } catch (_: Exception) {
                // TorrServer is still starting.
            }
            if (!isCurrentTorrServer(process)) return
            try {
                Thread.sleep(250)
            } catch (_: InterruptedException) {
                return
            }
        }
        if (!ready) {
            if (isCurrentTorrServer(process)) {
                appendTorrServerLog(logFile, "TorrServer: не ответил на /echo за 20 с")
            }
            return
        }
        if (!isCurrentTorrServer(process)) return
        hardenTorrServerSettings(process, baseUrl, logFile)
    }

    private fun hardenTorrServerSettings(
        process: Process,
        baseUrl: String,
        logFile: File,
    ) {
        val settingsUrl = "$baseUrl/settings"
        try {
            val getResult = torrServerRequest(settingsUrl, "POST", torrServerSettingsRequest("get"), 3000, 3000)
            if (getResult.code != 200) {
                if (isCurrentTorrServer(process)) {
                    appendTorrServerLog(logFile, "TorrServer: /settings get вернул HTTP ${getResult.code}")
                }
                return
            }
            val settings = JSONObject(getResult.body)
            if (isHardenedTorrServerSettings(settings)) {
                if (isCurrentTorrServer(process)) {
                    appendTorrServerLog(logFile, "TorrServer: RAM-настройки уже применены")
                }
                return
            }
            if (!isCurrentTorrServer(process)) return
            // Replace only the hardening fields; all other keys (including numeric
            // values) stay in the same parsed JSONObject, so their types survive.
            settings.put("EnableBonjour", false)
            settings.put("EnableLPD", false)
            settings.put("UseDisk", false)
            settings.put("TorrentsSavePath", "")
            val setResult =
                torrServerRequest(
                    settingsUrl,
                    "POST",
                    torrServerSettingsRequest("set", settings),
                    15000,
                    15000,
                )
            if (setResult.code != 200) {
                if (isCurrentTorrServer(process)) {
                    appendTorrServerLog(logFile, "TorrServer: /settings set вернул HTTP ${setResult.code}")
                }
                return
            }
            val verifyResult = torrServerRequest(settingsUrl, "POST", torrServerSettingsRequest("get"), 3000, 3000)
            if (verifyResult.code == 200) {
                val verified = JSONObject(verifyResult.body)
                if (isHardenedTorrServerSettings(verified)) {
                    if (isCurrentTorrServer(process)) {
                        appendTorrServerLog(
                            logFile,
                            "TorrServer: RAM-режим подтверждён (UseDisk=false, TorrentsSavePath=\"\", Bonjour/LPD выключены)",
                        )
                    }
                    return
                }
            }
            if (isCurrentTorrServer(process)) {
                appendTorrServerLog(logFile, "TorrServer: настройки RAM-режима не подтверждены")
            }
        } catch (error: Exception) {
            if (isCurrentTorrServer(process)) {
                appendTorrServerLog(logFile, "TorrServer: не удалось применить настройки — ${error.message}")
            }
        }
    }

    private fun startInternal(
        token: String,
        manifestPath: String,
        cachePath: String,
        localizationDir: String,
        extraEnv: Map<String, String>,
        result: MethodChannel.Result,
    ) {
        if (token.isEmpty() || manifestPath.isEmpty() || cachePath.isEmpty() || localizationDir.isEmpty()) {
            postError(result, "BAD_ARGS", "Не переданы параметры встроенного Hub", null)
            return
        }
        stopInternal()
        val binary = File(context.applicationInfo.nativeLibraryDir, "libomnicinema_hub.so")
        if (!binary.isFile) {
            postError(
                result,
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
                postError(
                    result,
                    "HUB_PORT",
                    "Не удалось выделить локальный порт: ${error.message}",
                    null,
                )
                return
            }
        val torrServerUrl = startTorrServerSidecar(workDir)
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
            if (torrServerUrl != null) {
                env["TORRSERVER_URL"] = torrServerUrl
            }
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
                    "TORRSERVER_URL",
                )
            for ((key, value) in extraEnv) {
                if (key.isBlank() || value.isBlank() || key in reserved) continue
                env[key] = value
            }
            val started = builder.start()
            process = started
            postSuccess(result, mapOf("port" to port))
        } catch (error: Exception) {
            stopInternal()
            postError(
                result,
                "HUB_START_FAILED",
                "Не удалось запустить встроенный Hub: ${error.message}",
                null,
            )
        }
    }
}
