package com.thodstein.omnicinema.tv

import android.content.BroadcastReceiver
import android.content.ContentUris
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.net.Uri
import android.provider.BaseColumns
import android.util.Log
import androidx.tvprovider.media.tv.ChannelLogoUtils
import androidx.tvprovider.media.tv.PreviewChannel
import androidx.tvprovider.media.tv.TvContractCompat
import org.json.JSONArray
import org.json.JSONObject

/** Default app-link accent color (OmniCinema violet #7C5CFF). */
internal val DEFAULT_APP_LINK_COLOR: Int = 0xFF7C5CFF.toInt()

private const val TAG = "TvChannelsPublisher"
private const val PREFS_NAME = "omnicinema_tv_channels"
private const val KEY_CHANNEL_IDS = "published_channel_ids"
private const val KEY_CACHED_CHANNELS = "cached_channels_json"

/** A channel entry that can be published to the Android TV home screen. */
data class TvChannel(
    val id: String,
    val name: String,
    val number: Int,
    val description: String,
    val iconUrl: String,
    val deepLink: String,
    val color: Int?,
) {
    fun isValid(): Boolean = id.isNotBlank() && name.isNotBlank() && deepLink.isNotBlank()

    fun toJson(): JSONObject =
        JSONObject()
            .put("id", id)
            .put("name", name)
            .put("number", number)
            .put("description", description)
            .put("iconUrl", iconUrl)
            .put("deepLink", deepLink)
            .put("color", color ?: JSONObject.NULL)

    companion object {
        fun fromJson(json: JSONObject): TvChannel? {
            val id = json.optString("id").trim()
            val name = json.optString("name").trim()
            val deepLink = json.optString("deepLink").trim()
            if (id.isEmpty() || name.isEmpty() || deepLink.isEmpty()) return null
            return TvChannel(
                id = id,
                name = name,
                number = json.optInt("number", 0),
                description = json.optString("description"),
                iconUrl = json.optString("iconUrl"),
                deepLink = deepLink,
                color = if (json.isNull("color")) null else json.optInt("color", DEFAULT_APP_LINK_COLOR),
            )
        }
    }
}

/**
 * Publishes OmniCinema channels to the Android TV home screen (launcher rows) through the
 * system TvProvider (`androidx.tvprovider`), and keeps the last published set in
 * SharedPreferences so [TvInitializeReceiver] can republish it without Flutter.
 *
 * Every provider call is wrapped so non-TV devices (or devices where TvProvider rejects the
 * caller) fail gracefully: [publish] returns the number of created channels, `0` on failure.
 */
class TvChannelsPublisher(
    context: Context,
) {
    private val appContext: Context = context.applicationContext
    private var cachedLogo: Bitmap? = null

    /** Home-screen channels are a Leanback (Android TV) capability. */
    fun isSupported(): Boolean = appContext.packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK)

    /**
     * Replaces all channels previously published by this app with [channels].
     *
     * The first inserted channel becomes the app's default channel (auto-visible on the home
     * screen); the remaining ones ask the system for user approval. Returns the number of
     * channels actually created.
     */
    fun publish(channels: List<TvChannel>): Int {
        val validChannels = channels.filter { it.isValid() }
        if (validChannels.isEmpty()) {
            clearChannels()
            return 0
        }
        if (!isSupported()) return 0

        val publishedIds = mutableListOf<Long>()
        try {
            cleanupExisting()
            val resolver = appContext.contentResolver
            val logo = channelLogoBitmap()
            for (channel in validChannels) {
                val channelId =
                    try {
                        val values = buildValues(channel)
                        val uri = resolver.insert(TvContractCompat.Channels.CONTENT_URI, values)
                        if (uri == null) {
                            Log.w(TAG, "Провайдер ТВ-каналов не вернул URI для ${channel.id}")
                            continue
                        }
                        ContentUris.parseId(uri)
                    } catch (error: SecurityException) {
                        Log.w(TAG, "Нет разрешения WRITE_EPG_DATA: ${error.message}")
                        break
                    } catch (error: UnsupportedOperationException) {
                        Log.w(TAG, "Провайдер ТВ-каналов недоступен: ${error.message}")
                        break
                    } catch (error: IllegalArgumentException) {
                        Log.w(TAG, "Провайдер отклонил канал ${channel.id}: ${error.message}")
                        continue
                    } catch (error: Exception) {
                        Log.w(TAG, "Не удалось добавить ТВ-канал ${channel.id}: ${error.message}")
                        continue
                    }

                // The launcher requires an opaque 80dp channel logo.
                val logoStored =
                    try {
                        logo != null && ChannelLogoUtils.storeChannelLogo(appContext, channelId, logo)
                    } catch (error: Exception) {
                        Log.w(TAG, "Не удалось сохранить логотип канала ${channel.id}: ${error.message}")
                        false
                    }
                if (!logoStored) {
                    runCatching {
                        resolver.delete(TvContractCompat.buildChannelUri(channelId), null, null)
                    }
                    continue
                }
                publishedIds.add(channelId)

                // Default channel (first) becomes visible right away; additional channels
                // trigger the system approval flow. Any rejection is ignored gracefully.
                try {
                    TvContractCompat.requestChannelBrowsable(appContext, channelId)
                } catch (error: Exception) {
                    Log.i(TAG, "Запрос показа канала ${channel.id} отклонён: ${error.message}")
                }
            }
        } catch (error: SecurityException) {
            Log.w(TAG, "Нет доступа к провайдеру ТВ-каналов: ${error.message}")
        } catch (error: UnsupportedOperationException) {
            Log.w(TAG, "ТВ-каналы не поддерживаются устройством: ${error.message}")
        } catch (error: Exception) {
            Log.w(TAG, "Ошибка публикации ТВ-каналов: ${error.message}")
        } finally {
            saveIds(publishedIds)
            if (publishedIds.isNotEmpty()) {
                saveCachedChannels(validChannels)
            }
        }
        return publishedIds.size
    }

    /** Deletes every channel published by this app and clears the cached copy. */
    fun clearChannels() {
        try {
            cleanupExisting()
        } catch (error: Exception) {
            Log.w(TAG, "Не удалось очистить ТВ-каналы: ${error.message}")
        }
        clearCachedChannels()
    }

    /** Channels persisted by the last successful publish (used by the INSTALL receiver). */
    fun loadCachedChannels(): List<TvChannel> {
        val raw = prefs.getString(KEY_CACHED_CHANNELS, null) ?: return emptyList()
        return try {
            val array = JSONArray(raw)
            val result = ArrayList<TvChannel>(array.length())
            for (index in 0 until array.length()) {
                val item = array.optJSONObject(index) ?: continue
                TvChannel.fromJson(item)?.let { result.add(it) }
            }
            result
        } catch (error: Exception) {
            Log.w(TAG, "Не удалось прочитать кэш ТВ-каналов: ${error.message}")
            emptyList()
        }
    }

    private fun buildValues(channel: TvChannel): ContentValues {
        val intent =
            Intent(Intent.ACTION_VIEW, Uri.parse(channel.deepLink)).apply {
                setPackage(appContext.packageName)
            }
        val builder =
            PreviewChannel
                .Builder()
                .setDisplayName(channel.name)
                .setAppLinkIntent(intent)
                .setInternalProviderId(channel.id)
        if (channel.description.isNotBlank()) builder.setDescription(channel.description)
        val values = builder.build().toContentValues()
        values.put(TvContractCompat.Channels.COLUMN_DISPLAY_NUMBER, channel.number.toString())
        values.put(
            TvContractCompat.Channels.COLUMN_APP_LINK_COLOR,
            channel.color ?: DEFAULT_APP_LINK_COLOR,
        )
        values.put(TvContractCompat.Channels.COLUMN_SEARCHABLE, 1)
        if (channel.iconUrl.isNotBlank()) {
            values.put(TvContractCompat.Channels.COLUMN_APP_LINK_POSTER_ART_URI, channel.iconUrl)
            values.put(TvContractCompat.Channels.COLUMN_APP_LINK_ICON_URI, channel.iconUrl)
        }
        return values
    }

    /**
     * Removes previously published channels one by one through their content URIs (the
     * TvProvider Channels table does not support SQL selection for delete/update). Stored IDs
     * cover the normal path; a package-filtered query catches rows left after app data was
     * cleared while the provider still owned them.
     */
    private fun cleanupExisting() {
        val resolver = appContext.contentResolver
        val ids = loadIds().toMutableSet()
        try {
            resolver
                .query(
                    TvContractCompat.Channels.CONTENT_URI,
                    arrayOf(BaseColumns._ID, COLUMN_PACKAGE_NAME),
                    null,
                    null,
                    null,
                )?.use { cursor ->
                    val idIndex = cursor.getColumnIndex(BaseColumns._ID)
                    val packageIndex = cursor.getColumnIndex(COLUMN_PACKAGE_NAME)
                    if (idIndex >= 0 && packageIndex >= 0) {
                        while (cursor.moveToNext()) {
                            if (cursor.getString(packageIndex) == appContext.packageName) {
                                ids.add(cursor.getLong(idIndex))
                            }
                        }
                    }
                }
        } catch (error: Exception) {
            Log.i(TAG, "Не удалось прочитать список ТВ-каналов: ${error.message}")
        }
        for (id in ids) {
            if (id <= 0L) continue
            try {
                resolver.delete(TvContractCompat.buildChannelUri(id), null, null)
            } catch (error: Exception) {
                Log.i(TAG, "Не удалось удалить ТВ-канал $id: ${error.message}")
            }
        }
        clearStoredIds()
    }

    /** Opaque 80dp channel logo composed from the app icon over the accent background. */
    private fun channelLogoBitmap(): Bitmap? {
        cachedLogo?.let { return it }
        return try {
            val density = appContext.resources.displayMetrics.density
            val size = (80f * density).toInt().coerceAtLeast(48)
            val bitmap = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888)
            val canvas = Canvas(bitmap)
            canvas.drawColor(DEFAULT_APP_LINK_COLOR)
            val icon = appContext.applicationInfo.loadIcon(appContext.packageManager)
            val inset = size / 8
            icon.setBounds(inset, inset, size - inset, size - inset)
            icon.draw(canvas)
            cachedLogo = bitmap
            bitmap
        } catch (error: Exception) {
            Log.w(TAG, "Не удалось подготовить логотип ТВ-канала: ${error.message}")
            null
        }
    }

    private val prefs: SharedPreferences
        get() = appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    private fun loadIds(): Set<Long> =
        prefs
            .getStringSet(KEY_CHANNEL_IDS, emptySet())
            .orEmpty()
            .mapNotNull { it.toLongOrNull() }
            .toSet()

    private fun saveIds(ids: List<Long>) {
        prefs.edit().putStringSet(KEY_CHANNEL_IDS, ids.map { it.toString() }.toSet()).apply()
    }

    private fun clearStoredIds() {
        prefs.edit().remove(KEY_CHANNEL_IDS).apply()
    }

    private fun saveCachedChannels(channels: List<TvChannel>) {
        val array = JSONArray()
        channels.forEach { array.put(it.toJson()) }
        prefs.edit().putString(KEY_CACHED_CHANNELS, array.toString()).apply()
    }

    private fun clearCachedChannels() {
        prefs.edit().remove(KEY_CACHED_CHANNELS).apply()
    }

    private companion object {
        const val COLUMN_PACKAGE_NAME = "package_name"
    }
}

/**
 * Handles `android.media.tv.action.INITIALIZE_PROGRAMS`: republishes the channels cached in
 * SharedPreferences so the default channel appears on the TV home screen right after install.
 */
class TvInitializeReceiver : BroadcastReceiver() {
    override fun onReceive(
        context: Context,
        intent: Intent?,
    ) {
        if (intent?.action != TvContractCompat.ACTION_INITIALIZE_PROGRAMS) return
        val pendingResult = goAsync()
        val appContext = context.applicationContext
        Thread {
            try {
                val publisher = TvChannelsPublisher(appContext)
                val channels = publisher.loadCachedChannels()
                if (channels.isNotEmpty()) publisher.publish(channels)
            } catch (error: Exception) {
                Log.w(TAG, "Не удалось инициализировать ТВ-каналы: ${error.message}")
            } finally {
                pendingResult.finish()
            }
        }.start()
    }
}

/**
 * Receives the system broadcasts sent when the user disables a preview / watch-next program.
 * OmniCinema never re-adds a removed program automatically.
 */
class TvProgramBrowsableDisabledReceiver : BroadcastReceiver() {
    override fun onReceive(
        context: Context,
        intent: Intent?,
    ) {
        when (intent?.action) {
            TvContractCompat.ACTION_PREVIEW_PROGRAM_BROWSABLE_DISABLED,
            TvContractCompat.ACTION_WATCH_NEXT_PROGRAM_BROWSABLE_DISABLED,
            -> {
                Log.i(TAG, "Программа скрыта пользователем: ${intent.action}")
            }
        }
    }
}
