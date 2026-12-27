import 'dart:async';

import 'package:flutter/foundation.dart';

import 'hub_settings_store.dart';
import 'localization_api.dart';
import 'localization_models.dart';

/// State controller for the RU-localization screen: Hub settings, subtitle
/// search, async job polling and translated subtitle preview.
class LocalizationController extends ChangeNotifier {
  LocalizationController({required this.api, required this.store});

  final LocalizationApi api;
  final HubSettingsStore store;

  HubSettings settings = const HubSettings();
  LocalizationInfo? info;
  bool initialized = false;
  bool savingSettings = false;
  bool searching = false;
  bool jobBusy = false;
  String? error;
  String? message;
  List<SubtitleCandidate> candidates = const [];
  SubtitleCandidate? selectedCandidate;
  LocalizationJob? job;
  String? subtitlePreview;
  bool loadingPreview = false;

  Timer? _pollTimer;
  int _pollGeneration = 0;
  bool _pollInFlight = false;
  DateTime? _pollStartedAt;

  Future<void> init() async {
    try {
      settings = await store.load();
      if (settings.hasConnection) {
        await _refreshInfo(notify: false);
      }
    } catch (_) {
      // Keep defaults on storage errors.
    }
    initialized = true;
    notifyListeners();
  }

  Future<void> _refreshInfo({bool notify = true}) async {
    try {
      info = await api.fetchInfo(settings);
      if (info != null &&
          info!.defaultVoice.isNotEmpty &&
          settings.voice.isEmpty) {
        settings = settings.copyWith(voice: info!.defaultVoice);
      }
    } catch (_) {
      // Info is best-effort; keep last known capabilities.
    }
    if (notify) notifyListeners();
  }

  Future<bool> saveSettings(HubSettings next) async {
    final baseUrl = normalizeHubBaseUrl(next.baseUrl);
    if (baseUrl.isEmpty) {
      _setError('Укажите корректный URL Hub (http:// или https://)');
      return false;
    }
    if (next.token.trim().isEmpty) {
      _setError('Укажите токен Hub (HUB_API_TOKEN)');
      return false;
    }
    savingSettings = true;
    error = null;
    message = null;
    notifyListeners();
    try {
      settings = next.copyWith(
        baseUrl: baseUrl,
        token: next.token.trim(),
        voice: next.voice.trim().isEmpty
            ? HubSettings.defaultVoice
            : next.voice.trim(),
        speed: next.speed.clamp(0.5, 2.0),
      );
      await store.save(settings);
      await _refreshInfo(notify: false);
      message = 'Настройки Hub сохранены';
      return true;
    } catch (e) {
      error = 'Не удалось сохранить настройки: $e';
      return false;
    } finally {
      savingSettings = false;
      notifyListeners();
    }
  }

  Future<void> updateMode(LocalizationMode mode) async {
    settings = settings.copyWith(mode: mode);
    notifyListeners();
    try {
      await store.save(settings);
    } catch (_) {
      // ignore preference persistence errors
    }
  }

  Future<void> updateVoice(String voice) async {
    settings = settings.copyWith(
      voice: voice.trim().isEmpty ? HubSettings.defaultVoice : voice.trim(),
    );
    notifyListeners();
    try {
      await store.save(settings);
    } catch (_) {}
  }

  Future<void> updateSpeed(double speed) async {
    settings = settings.copyWith(speed: speed.clamp(0.5, 2.0));
    notifyListeners();
    try {
      await store.save(settings);
    } catch (_) {}
  }

  void _setError(String text) {
    error = text;
    notifyListeners();
  }

  Future<void> searchSubtitles({
    required String imdbId,
    required String title,
    String year = '',
    String season = '',
    String episode = '',
  }) async {
    if (!settings.hasConnection) {
      _setError('Сначала укажите URL и токен Hub');
      return;
    }
    final imdb = imdbId.trim();
    final name = title.trim();
    if (imdb.isEmpty && name.isEmpty) {
      _setError('Укажите IMDb ID или название фильма');
      return;
    }
    final yearValue = int.tryParse(year.trim());
    final seasonValue = int.tryParse(season.trim());
    final episodeValue = int.tryParse(episode.trim());
    searching = true;
    error = null;
    message = null;
    candidates = const [];
    selectedCandidate = null;
    notifyListeners();
    try {
      final result = await api.searchSubtitles(
        settings,
        imdbId: imdb.isEmpty ? null : imdb,
        title: name.isEmpty ? null : name,
        year: yearValue,
        season: seasonValue,
        episode: episodeValue,
      );
      candidates = result;
      if (result.isNotEmpty) {
        selectedCandidate = result.first;
        message = 'Найдено субтитров: ${result.length}';
      } else {
        message =
            'Субтитры не найдены — попробуйте другое название или IMDb ID';
      }
    } on LocalizationApiException catch (e) {
      error = e.message;
    } catch (e) {
      error = 'Не удалось выполнить поиск субтитров: $e';
    } finally {
      searching = false;
      notifyListeners();
    }
  }

  void selectCandidate(SubtitleCandidate candidate) {
    selectedCandidate = candidate;
    notifyListeners();
  }

  Future<void> startJob({
    required String imdbId,
    required String title,
    String year = '',
    String season = '',
    String episode = '',
    String subtitleText = '',
    LocalizationMode? mode,
    String? voice,
    double? speed,
    double? durationSeconds,
  }) async {
    if (!settings.hasConnection) {
      _setError('Сначала укажите URL и токен Hub');
      return;
    }
    final chosenMode = mode ?? settings.mode;
    if (chosenMode == LocalizationMode.off) {
      _setError('Выберите режим: субтитры, голос или оба');
      return;
    }
    final candidate = selectedCandidate;
    if (subtitleText.trim().isEmpty &&
        candidate == null &&
        imdbId.trim().isEmpty &&
        title.trim().isEmpty) {
      _setError('Укажите IMDb ID/название или выберите субтитр');
      return;
    }
    _cancelPollingInternal();
    final generation = _pollGeneration;
    error = null;
    message = null;
    subtitlePreview = null;
    jobBusy = true;
    notifyListeners();
    final request = LocalizationJobRequest(
      imdbId: imdbId.trim(),
      title: title.trim(),
      year: int.tryParse(year.trim()),
      season: int.tryParse(season.trim()),
      episode: int.tryParse(episode.trim()),
      subtitleUrl: subtitleText.trim().isEmpty
          ? (candidate?.downloadUrl ?? '')
          : '',
      subtitleText: subtitleText,
      sourceLanguage: candidate?.language ?? '',
      targetLanguage: (info?.targetLanguage ?? 'ru'),
      mode: chosenMode,
      voice: (voice ?? settings.voice).trim(),
      speed: (speed ?? settings.speed).clamp(0.5, 2.0),
      durationSeconds: durationSeconds,
    );
    try {
      final created = await api.createJob(settings, request);
      job = created;
      notifyListeners();
      _startPolling(created.id, generation);
    } on LocalizationApiException catch (e) {
      jobBusy = false;
      error = e.message;
      notifyListeners();
    } catch (e) {
      jobBusy = false;
      error = 'Не удалось запустить локализацию: $e';
      notifyListeners();
    }
  }

  void _startPolling(String jobId, int generation) {
    _pollStartedAt = DateTime.now();
    _pollTimer?.cancel();
    _pollTimer = Timer.periodic(const Duration(milliseconds: 600), (_) {
      if (generation != _pollGeneration) return;
      _pollOnce(jobId, generation);
    });
  }

  Future<void> _pollOnce(String jobId, int generation) async {
    if (_pollInFlight || generation != _pollGeneration) return;
    if (_pollStartedAt != null &&
        DateTime.now().difference(_pollStartedAt!) >
            const Duration(minutes: 15)) {
      _pollTimer?.cancel();
      jobBusy = false;
      error = 'Задание выполняется слишком долго; проверьте статус позже';
      notifyListeners();
      return;
    }
    _pollInFlight = true;
    try {
      final updated = await api.getJob(settings, jobId);
      if (generation != _pollGeneration) return;
      job = updated;
      if (updated.isFinished) {
        _pollTimer?.cancel();
        jobBusy = false;
        if (updated.isError) {
          error = updated.error.isEmpty
              ? 'Задание завершилось с ошибкой'
              : updated.error;
        } else {
          message = updated.result?.degraded == true
              ? 'Готово с ограничениями: ${updated.result!.degradedReason}'
              : 'Локализация готова';
          final result = updated.result;
          if (result != null && result.hasSubtitle) {
            _loadPreview(result.subtitleUrl, generation);
          }
        }
      }
      notifyListeners();
    } catch (_) {
      // transient poll error: retry on next tick
    } finally {
      _pollInFlight = false;
    }
  }

  Future<void> _loadPreview(String path, int generation) async {
    loadingPreview = true;
    notifyListeners();
    try {
      final text = await api.fetchArtifactText(
        settings,
        path,
        maxBytes: 32 * 1024,
      );
      if (generation == _pollGeneration) {
        subtitlePreview = text.length > 8000
            ? '${text.substring(0, 8000)}\n…'
            : text;
      }
    } catch (_) {
      // preview is optional
    } finally {
      if (generation == _pollGeneration) {
        loadingPreview = false;
        notifyListeners();
      }
    }
  }

  Future<void> refreshJob() async {
    final current = job;
    if (current == null || !settings.hasConnection) return;
    try {
      final updated = await api.getJob(settings, current.id);
      job = updated;
      notifyListeners();
    } catch (e) {
      error = 'Не удалось обновить статус: $e';
      notifyListeners();
    }
  }

  void _cancelPollingInternal() {
    _pollGeneration++;
    _pollTimer?.cancel();
    _pollTimer = null;
    _pollInFlight = false;
    _pollStartedAt = null;
  }

  void cancelPolling() {
    _cancelPollingInternal();
    jobBusy = false;
    notifyListeners();
  }

  @override
  void dispose() {
    _cancelPollingInternal();
    super.dispose();
  }
}
