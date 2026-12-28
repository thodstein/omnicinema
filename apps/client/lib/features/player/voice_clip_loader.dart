import '../localization/localization_api.dart';
import '../localization/localization_clip_cache.dart';
import '../localization/localization_models.dart';
import 'voice_clip_locator.dart';

/// Loads cue voice-over clips through the Hub (Bearer auth), caches them in
/// [LocalizationClipCache] and returns a backend-playable locator.
class VoiceClipLoader {
  VoiceClipLoader({
    required this.cacheKey,
    required this.jobId,
    required this.api,
    required this.settingsProvider,
    required this.clipCache,
    VoiceClipLocator? locator,
    // Covers a 120s clip at 96 kHz mono 16-bit (~23 MB) with headroom.
    this.maxClipBytes = 32 * 1024 * 1024,
  }) : _locator = locator ?? createDefaultVoiceClipLocator();

  static final RegExp _clipPattern = VoiceCueManifest.clipPattern;

  final String cacheKey;
  final String jobId;
  final int maxClipBytes;
  final LocalizationApi api;
  final HubSettings Function() settingsProvider;
  final LocalizationClipCache clipCache;
  final VoiceClipLocator _locator;

  final Map<String, String> _loaded = {};
  final Map<String, Future<String>> _inflight = {};
  bool _disposed = false;

  bool get isDisposed => _disposed;

  bool isLoaded(String clipName) => _loaded.containsKey(clipName);

  Future<String> load(String clipName) {
    if (_disposed) {
      return Future<String>.error(StateError('Загрузчик озвучки остановлен'));
    }
    if (!_clipPattern.hasMatch(clipName)) {
      return Future<String>.error(
        ArgumentError('Недопустимое имя клипа озвучки'),
      );
    }
    final loaded = _loaded[clipName];
    if (loaded != null) return Future<String>.value(loaded);
    final pending = _inflight[clipName];
    if (pending != null) return pending;
    final future = _loadInternal(clipName);
    _inflight[clipName] = future;
    return future.whenComplete(() {
      if (identical(_inflight[clipName], future)) {
        _inflight.remove(clipName);
      }
    });
  }

  /// Best-effort preload: never throws.
  Future<void> prefetch(String clipName) async {
    try {
      await load(clipName);
    } catch (_) {
      // Prefetch failures are non-fatal; the scheduler will retry on cue.
    }
  }

  Future<String> _loadInternal(String clipName) async {
    CachedClip? cached;
    try {
      cached = await clipCache.get(cacheKey, clipName);
    } catch (_) {
      cached = null;
    }
    if (cached != null && (cached.hasFilePath || cached.hasBytes)) {
      try {
        final locator = await _locator.locate(
          clipName,
          bytes: cached.bytes,
          cachedFilePath: cached.filePath,
        );
        if (_disposed) {
          await _locator.dispose();
          throw StateError('Загрузчик озвучки остановлен');
        }
        _loaded[clipName] = locator;
        return locator;
      } catch (_) {
        // Cached file may have been evicted; fall back to the network.
      }
    }
    if (_disposed) throw StateError('Загрузчик озвучки остановлен');
    final settings = settingsProvider();
    if (!settings.hasConnection) {
      throw LocalizationApiException('Hub не настроен — озвучка недоступна');
    }
    final path = VoiceCueManifest.clipPathFor(jobId, clipName);
    final bytes = await api.fetchArtifactBytes(
      settings,
      path,
      maxBytes: maxClipBytes,
    );
    if (_disposed) throw StateError('Загрузчик озвучки остановлен');
    if (bytes.isEmpty) {
      throw LocalizationApiException('Получен пустой файл клипа озвучки');
    }
    CachedClip stored = CachedClip(bytes: bytes, sizeBytes: bytes.length);
    try {
      stored = await clipCache.put(cacheKey, clipName, bytes);
    } catch (_) {
      // Caching is best-effort; playback still gets the bytes.
    }
    final locator = await _locator.locate(
      clipName,
      bytes: stored.hasBytes ? stored.bytes : bytes,
      cachedFilePath: stored.filePath,
    );
    if (_disposed) {
      await _locator.dispose();
      throw StateError('Загрузчик озвучки остановлен');
    }
    _loaded[clipName] = locator;
    return locator;
  }

  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    _loaded.clear();
    _inflight.clear();
    try {
      await _locator.dispose();
    } catch (_) {
      // Revoking object URLs / temp files is best-effort.
    }
  }
}
