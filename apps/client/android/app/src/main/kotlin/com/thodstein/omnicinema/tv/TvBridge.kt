package com.thodstein.omnicinema.tv

import android.app.SearchManager
import android.app.UiModeManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.os.Handler
import android.os.Looper
import android.util.Log
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors

/**
 * Flutter <-> Android bridge for Android TV integration.
 *
 * Channel: `com.thodstein.omnicinema/tv`.
 * Flutter -> native methods:
 *  - `isTvSupported` -> Boolean (Leanback feature or television UI mode)
 *  - `publishChannels` (List<Map> or `{channels: List<Map>}`) -> Int (published count)
 *  - `clearChannels` -> null
 *  - `getPendingSearchQuery` -> String? (consumed once)
 *  - `getPendingDeepLink` / `consumeLauncherIntent` -> String? (consumed once)
 * Native -> Flutter callbacks: `onSearchQuery {query}`, `onDeepLink {deepLink}`.
 */
class TvBridge(
    private val context: Context,
) {
    companion object {
        const val CHANNEL = "com.thodstein.omnicinema/tv"
        const val EXTRA_OMNICINEMA_DEEP_LINK = "omnicinema_deep_link"
        const val ACTION_MEDIA_PLAY_FROM_SEARCH = "android.media.action.MEDIA_PLAY_FROM_SEARCH"
        const val ACTION_VIDEO_PLAY_FROM_SEARCH = "android.media.action.VIDEO_PLAY_FROM_SEARCH"
        const val DEEP_LINK_SCHEME = "omnicinema"
        private const val TAG = "TvBridge"
        private const val MAX_QUERY_LENGTH = 200
        private const val MAX_DEEP_LINK_LENGTH = 512
        private const val MAX_CHANNELS = 50
        private const val MAX_CHANNEL_ID_LENGTH = 128
        private const val MAX_CHANNEL_NAME_LENGTH = 120
        private const val MAX_CHANNEL_DESCRIPTION_LENGTH = 300
        private const val MAX_ICON_URL_LENGTH = 1024
    }

    private val publisher = TvChannelsPublisher(context)
    private val mainHandler = Handler(Looper.getMainLooper())
    private val executor = Executors.newSingleThreadExecutor()
    private var channel: MethodChannel? = null
    private var pendingSearchQuery: String? = null
    private var pendingDeepLink: String? = null
    private var closed = false

    /** Registers the method channel handler. Safe to call once per Flutter engine. */
    fun attach(messenger: BinaryMessenger) {
        val methodChannel = MethodChannel(messenger, CHANNEL)
        channel = methodChannel
        methodChannel.setMethodCallHandler { call, result -> handleCall(call, result) }
    }

    private fun handleCall(
        call: MethodCall,
        result: MethodChannel.Result,
    ) {
        when (call.method) {
            "isTvSupported" -> result.success(isTvSupported())
            "publishChannels" -> {
                val channels = parseChannels(call.arguments)
                executor.execute {
                    val published =
                        try {
                            publisher.publish(channels)
                        } catch (error: Exception) {
                            Log.w(TAG, "publishChannels failed: ${error.message}")
                            0
                        }
                    mainHandler.post { if (!closed) result.success(published) }
                }
            }
            "clearChannels" -> {
                executor.execute {
                    try {
                        publisher.clearChannels()
                    } catch (error: Exception) {
                        Log.w(TAG, "clearChannels failed: ${error.message}")
                    }
                    mainHandler.post { if (!closed) result.success(null) }
                }
            }
            "getPendingSearchQuery" -> result.success(consumePendingSearchQuery())
            "getPendingDeepLink", "consumeLauncherIntent" -> result.success(consumePendingDeepLink())
            else -> result.notImplemented()
        }
    }

    /** Leanback feature or television UI mode. */
    private fun isTvSupported(): Boolean {
        if (context.packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK)) return true
        val uiModeManager = context.getSystemService(Context.UI_MODE_SERVICE) as? UiModeManager
        return uiModeManager?.currentModeType == Configuration.UI_MODE_TYPE_TELEVISION
    }

    /**
     * Extracts the voice/global search query and `omnicinema://` deep link from a launch or
     * `onNewIntent` intent. Values are kept pending until Flutter consumes them through
     * `getPendingSearchQuery` / `getPendingDeepLink` (cold start), or delivered immediately with
     * `onSearchQuery` / `onDeepLink` when the Dart handler is already attached.
     */
    fun handleIntent(intent: Intent?) {
        if (intent == null) return
        extractSearchQuery(intent)?.let { query ->
            pendingSearchQuery = query
            dispatchToFlutter("onSearchQuery", mapOf("query" to query)) {
                if (pendingSearchQuery == query) pendingSearchQuery = null
            }
        }
        extractDeepLink(intent)?.let { deepLink ->
            pendingDeepLink = deepLink
            dispatchToFlutter("onDeepLink", mapOf("deepLink" to deepLink)) {
                if (pendingDeepLink == deepLink) pendingDeepLink = null
            }
        }
    }

    private fun extractSearchQuery(intent: Intent): String? {
        val action = intent.action
        val isSearchAction =
            action == Intent.ACTION_SEARCH ||
                action == ACTION_MEDIA_PLAY_FROM_SEARCH ||
                action == ACTION_VIDEO_PLAY_FROM_SEARCH
        if (!isSearchAction) return null
        val query =
            intent.getStringExtra(SearchManager.QUERY)?.trim().orEmpty().ifEmpty {
                intent.getStringExtra("query")?.trim().orEmpty()
            }
        return sanitizeQuery(query)
    }

    private fun extractDeepLink(intent: Intent): String? {
        if (intent.action == Intent.ACTION_VIEW) {
            val data = intent.data
            if (data != null && DEEP_LINK_SCHEME.equals(data.scheme, ignoreCase = true)) {
                val value = sanitizeDeepLink(data.toString().trim())
                if (value != null) return value
            }
        }
        val extra =
            sanitizeDeepLink(intent.getStringExtra(EXTRA_OMNICINEMA_DEEP_LINK)?.trim().orEmpty())
        return extra
    }

    /** Caps externally supplied search queries (other apps may send this intent). */
    private fun sanitizeQuery(raw: String): String? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return null
        return if (trimmed.length > MAX_QUERY_LENGTH) trimmed.take(MAX_QUERY_LENGTH) else trimmed
    }

    /** Only our own scheme and bounded length are accepted from external intents. */
    private fun sanitizeDeepLink(raw: String): String? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.length > MAX_DEEP_LINK_LENGTH) return null
        if (!trimmed.startsWith("$DEEP_LINK_SCHEME://", ignoreCase = true)) return null
        return trimmed
    }

    private fun dispatchToFlutter(
        method: String,
        arguments: Map<String, Any>,
        onDelivered: () -> Unit,
    ) {
        val currentChannel = channel ?: return
        try {
            currentChannel.invokeMethod(
                method,
                arguments,
                object : MethodChannel.Result {
                    override fun success(result: Any?) {
                        if (!closed) onDelivered()
                    }

                    override fun error(
                        errorCode: String,
                        errorMessage: String?,
                        errorDetails: Any?,
                    ) {
                        // Dart side is not ready yet — keep the pending value for getPending*().
                    }

                    override fun notImplemented() {
                        // Dart side is not ready yet — keep the pending value for getPending*().
                    }
                },
            )
        } catch (error: Exception) {
            Log.i(TAG, "Не удалось передать событие $method во Flutter: ${error.message}")
        }
    }

    private fun consumePendingSearchQuery(): String? {
        val value = pendingSearchQuery
        pendingSearchQuery = null
        return value
    }

    private fun consumePendingDeepLink(): String? {
        val value = pendingDeepLink
        pendingDeepLink = null
        return value
    }

    private fun parseChannels(arguments: Any?): List<TvChannel> {
        val rawList =
            when (arguments) {
                is List<*> -> arguments
                is Map<*, *> -> arguments["channels"] as? List<*>
                else -> null
            } ?: return emptyList()
        return rawList.take(MAX_CHANNELS).mapNotNull { item ->
            val map = item as? Map<*, *> ?: return@mapNotNull null
            val id = sanitizeText(map["id"] as? String, MAX_CHANNEL_ID_LENGTH)
            val name = sanitizeText(map["name"] as? String, MAX_CHANNEL_NAME_LENGTH)
            val deepLink = sanitizeDeepLink((map["deepLink"] as? String).orEmpty())
            if (id.isEmpty() || name.isEmpty() || deepLink == null) return@mapNotNull null
            TvChannel(
                id = id,
                name = name,
                number = (map["number"] as? Number)?.toInt()?.coerceIn(0, 99999) ?: 0,
                description = sanitizeText(map["description"] as? String, MAX_CHANNEL_DESCRIPTION_LENGTH),
                iconUrl = sanitizeIconUrl(map["iconUrl"] as? String),
                deepLink = deepLink,
                color = parseColor(map),
            )
        }
    }

    private fun sanitizeText(
        raw: String?,
        maxLength: Int,
    ): String {
        val trimmed = raw?.trim().orEmpty()
        return if (trimmed.length > maxLength) trimmed.take(maxLength) else trimmed
    }

    /**
     * Channel logos come from untrusted M3U `tvg-logo` values: only public
     * http(s) URLs are forwarded to the TV provider, everything else is dropped.
     */
    private fun sanitizeIconUrl(raw: String?): String {
        val trimmed = raw?.trim().orEmpty()
        if (trimmed.isEmpty() || trimmed.length > MAX_ICON_URL_LENGTH) return ""
        val lower = trimmed.lowercase()
        if (!lower.startsWith("https://") && !lower.startsWith("http://")) return ""
        return trimmed
    }

    private fun parseColor(map: Map<*, *>): Int? {
        (map["color"] as? Number)?.let { return it.toInt() }
        val hex = (map["colorHex"] as? String)?.trim().orEmpty()
        if (hex.isEmpty()) return null
        val normalized =
            hex.removePrefix("#").removePrefix("0x").removePrefix("0X")
        val raw = normalized.toLongOrNull(16) ?: return null
        return if (normalized.length <= 6) (0xFF000000L or raw).toInt() else raw.toInt()
    }

    /** Releases the method channel handler and the background worker. */
    fun close() {
        closed = true
        channel?.setMethodCallHandler(null)
        channel = null
        mainHandler.removeCallbacksAndMessages(null)
        executor.shutdownNow()
    }
}
