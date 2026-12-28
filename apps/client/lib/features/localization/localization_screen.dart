import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'localization_api.dart';
import 'localization_controller.dart';
import 'localization_models.dart';

/// Screen for Russian localization of foreign content: finds subtitles via
/// Hub (OpenSubtitles v3), translates them offline with embedded Bergamot and
/// optionally synthesizes a Russian voice-over with Piper.
class LocalizationScreen extends StatefulWidget {
  const LocalizationScreen({
    super.key,
    required this.controller,
    this.initialImdbId = '',
    this.initialTitle = '',
    this.initialYear = '',
    this.initialSeason = '',
    this.initialEpisode = '',
  });

  final LocalizationController controller;
  final String initialImdbId;
  final String initialTitle;
  final String initialYear;
  final String initialSeason;
  final String initialEpisode;

  @override
  State<LocalizationScreen> createState() => _LocalizationScreenState();
}

class _LocalizationScreenState extends State<LocalizationScreen> {
  final _baseUrlController = TextEditingController();
  final _tokenController = TextEditingController();
  final _imdbController = TextEditingController();
  final _titleController = TextEditingController();
  final _yearController = TextEditingController();
  final _seasonController = TextEditingController();
  final _episodeController = TextEditingController();
  final _voiceController = TextEditingController();

  double _speed = 1.0;
  bool _settingsLoaded = false;

  @override
  void initState() {
    super.initState();
    _imdbController.text = widget.initialImdbId;
    _titleController.text = widget.initialTitle;
    _yearController.text = widget.initialYear;
    _seasonController.text = widget.initialSeason;
    _episodeController.text = widget.initialEpisode;
    widget.controller.addListener(_syncFromController);
    _syncFromController();
  }

  void _syncFromController() {
    final c = widget.controller;
    if (!_settingsLoaded && c.initialized) {
      _settingsLoaded = true;
      _baseUrlController.text = c.settings.baseUrl;
      _tokenController.text = c.settings.token;
      _voiceController.text = c.settings.voice;
      _speed = c.settings.speed;
    } else if (_settingsLoaded && _voiceController.text != c.settings.voice) {
      _voiceController.text = c.settings.voice;
      _speed = c.settings.speed;
    }
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    widget.controller.removeListener(_syncFromController);
    _baseUrlController.dispose();
    _tokenController.dispose();
    _imdbController.dispose();
    _titleController.dispose();
    _yearController.dispose();
    _seasonController.dispose();
    _episodeController.dispose();
    _voiceController.dispose();
    super.dispose();
  }

  String _absoluteUrl(String path) {
    if (path.startsWith('http://') || path.startsWith('https://')) return path;
    final base = normalizeHubBaseUrl(widget.controller.settings.baseUrl);
    return path.startsWith('/') ? '$base$path' : '$base/$path';
  }

  Future<void> _saveSettings() async {
    await widget.controller.saveSettings(
      widget.controller.settings.copyWith(
        baseUrl: _baseUrlController.text,
        token: _tokenController.text,
        voice: _voiceController.text,
        speed: _speed,
      ),
    );
  }

  Future<void> _search() async {
    await widget.controller.searchSubtitles(
      imdbId: _imdbController.text,
      title: _titleController.text,
      year: _yearController.text,
      season: _seasonController.text,
      episode: _episodeController.text,
    );
  }

  Future<void> _start() async {
    await widget.controller.startJob(
      imdbId: _imdbController.text,
      title: _titleController.text,
      year: _yearController.text,
      season: _seasonController.text,
      episode: _episodeController.text,
      voice: _voiceController.text,
      speed: _speed,
    );
  }

  Future<void> _copy(String label, String value) async {
    if (value.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: value));
    if (!mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text('$label скопирована')));
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final c = widget.controller;
    final enabledInfo = c.info?.enabled ?? true;
    final voices = <String>{
      ...(c.info?.voices ?? const <String>[]),
      if (c.settings.voice.trim().isNotEmpty) c.settings.voice.trim(),
      HubSettings.defaultVoice,
    }.toList(growable: false);

    return Scaffold(
      appBar: AppBar(title: const Text('RU-локализация')),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
        children: [
          Card(
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    'Субтитры и голос на русском',
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Text(
                    'Для фильмов и сериалов без русской локализации: поиск субтитров, офлайн-перевод '
                    'встроенным Bergamot и синтез голоса Piper. Режим выбирается ниже.',
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                    ),
                  ),
                  if (c.info != null && !enabledInfo) ...[
                    const SizedBox(height: 12),
                    Text(
                      'Локализация отключена в манифесте Hub (localization.enabled=false).',
                      style: theme.textTheme.bodyMedium?.copyWith(
                        color: theme.colorScheme.error,
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
          const SizedBox(height: 12),
          _sectionCard(
            context,
            title: 'Подключение к Go Hub',
            icon: Icons.hub_outlined,
            children: [
              TextField(
                controller: _baseUrlController,
                decoration: const InputDecoration(
                  labelText: 'URL Hub',
                  hintText: 'http://192.168.1.10:8080',
                  border: OutlineInputBorder(),
                ),
                keyboardType: TextInputType.url,
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _tokenController,
                obscureText: true,
                decoration: const InputDecoration(
                  labelText: 'Токен Hub (HUB_API_TOKEN)',
                  border: OutlineInputBorder(),
                ),
              ),
              const SizedBox(height: 12),
              FilledButton.icon(
                onPressed: c.savingSettings ? null : _saveSettings,
                icon: c.savingSettings
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.save_outlined),
                label: const Text('Сохранить настройки'),
              ),
            ],
          ),
          if (c.error != null) ...[
            const SizedBox(height: 12),
            _messageBanner(context, c.error!, isError: true),
          ],
          if (c.message != null) ...[
            const SizedBox(height: 12),
            _messageBanner(context, c.message!, isError: false),
          ],
          const SizedBox(height: 12),
          _sectionCard(
            context,
            title: 'Поиск субтитров',
            icon: Icons.subtitles_outlined,
            children: [
              TextField(
                controller: _imdbController,
                decoration: const InputDecoration(
                  labelText: 'IMDb ID (необязательно)',
                  hintText: 'tt0133093',
                  border: OutlineInputBorder(),
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _titleController,
                decoration: const InputDecoration(
                  labelText: 'Название фильма/сериала',
                  hintText: 'The Matrix',
                  border: OutlineInputBorder(),
                ),
              ),
              const SizedBox(height: 12),
              Row(
                children: [
                  Expanded(
                    child: TextField(
                      controller: _yearController,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(
                        labelText: 'Год',
                        border: OutlineInputBorder(),
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextField(
                      controller: _seasonController,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(
                        labelText: 'Сезон',
                        border: OutlineInputBorder(),
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextField(
                      controller: _episodeController,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(
                        labelText: 'Серия',
                        border: OutlineInputBorder(),
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              OutlinedButton.icon(
                onPressed: c.searching ? null : _search,
                icon: c.searching
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.search),
                label: const Text('Найти субтитры'),
              ),
              if (c.candidates.isNotEmpty) ...[
                const SizedBox(height: 12),
                Text(
                  'Выберите субтитр (русские — первыми, иначе будет перевод):',
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
                const SizedBox(height: 4),
                for (final candidate in c.candidates.take(20))
                  ListTile(
                    dense: true,
                    contentPadding: EdgeInsets.zero,
                    leading: Icon(
                      c.selectedCandidate?.id == candidate.id
                          ? Icons.radio_button_checked
                          : Icons.radio_button_unchecked,
                      color: c.selectedCandidate?.id == candidate.id
                          ? theme.colorScheme.primary
                          : null,
                    ),
                    title: Text(
                      '${candidate.languageLabel} • ${candidate.releaseName.isNotEmpty ? candidate.releaseName : candidate.fileName}',
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                    subtitle: Text(
                      [
                        if (candidate.fileName.isNotEmpty) candidate.fileName,
                        if (candidate.encoding.isNotEmpty) candidate.encoding,
                        candidate.source,
                      ].join(' • '),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                    ),
                    onTap: () => c.selectCandidate(candidate),
                  ),
              ],
            ],
          ),
          const SizedBox(height: 12),
          _sectionCard(
            context,
            title: 'Режим локализации',
            icon: Icons.translate,
            children: [
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  for (final mode in LocalizationMode.values)
                    ChoiceChip(
                      label: Text(mode.label),
                      selected: c.settings.mode == mode,
                      onSelected: (_) => c.updateMode(mode),
                    ),
                ],
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _voiceController,
                readOnly: voices.length > 1,
                onChanged: (value) => c.updateVoice(value),
                decoration: InputDecoration(
                  labelText: 'Голос Piper (для режима с голосом)',
                  hintText: HubSettings.defaultVoice,
                  border: const OutlineInputBorder(),
                  suffixIcon: voices.length > 1
                      ? PopupMenuButton<String>(
                          icon: const Icon(Icons.arrow_drop_down),
                          onSelected: (value) {
                            _voiceController.text = value;
                            c.updateVoice(value);
                          },
                          itemBuilder: (context) => [
                            for (final voice in voices)
                              PopupMenuItem(value: voice, child: Text(voice)),
                          ],
                        )
                      : null,
                ),
              ),
              const SizedBox(height: 8),
              Text(
                'Скорость голоса: ${_speed.toStringAsFixed(2)}× '
                '(меньше — быстрее речь, подстраивается под тайминги)',
                style: theme.textTheme.bodySmall,
              ),
              Slider(
                value: _speed.clamp(0.5, 2.0),
                min: 0.5,
                max: 2.0,
                divisions: 15,
                label: '${_speed.toStringAsFixed(2)}×',
                onChanged: (value) => setState(() => _speed = value),
                onChangeEnd: (value) => c.updateSpeed(value),
              ),
              const SizedBox(height: 4),
              FilledButton.icon(
                onPressed: c.jobBusy ? null : _start,
                icon: c.jobBusy
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.play_arrow_rounded),
                label: const Text('Запустить RU-локализацию'),
              ),
              if (c.job != null) ...[
                const SizedBox(height: 16),
                LinearProgressIndicator(
                  value: (c.job!.progress.clamp(0, 100)) / 100,
                ),
                const SizedBox(height: 6),
                Text(
                  '${c.job!.stage} • ${c.job!.progress}%',
                  style: theme.textTheme.bodyMedium?.copyWith(
                    fontWeight: FontWeight.w600,
                  ),
                ),
                if (c.job!.isError && c.job!.error.isNotEmpty) ...[
                  const SizedBox(height: 6),
                  Text(
                    c.job!.error,
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: theme.colorScheme.error,
                    ),
                  ),
                ],
                if (c.job!.isDone && c.job!.result != null) ...[
                  const SizedBox(height: 12),
                  _resultView(context, c.job!.result!),
                ],
              ],
            ],
          ),
        ],
      ),
    );
  }

  Widget _resultView(BuildContext context, LocalizationResult result) {
    final theme = Theme.of(context);
    final c = widget.controller;
    final subtitleUrl = result.hasSubtitle
        ? _absoluteUrl(result.subtitleUrl)
        : '';
    final audioUrl = result.hasAudio ? _absoluteUrl(result.audioUrl) : '';
    final voiceManifestUrl = result.hasVoiceManifest
        ? _absoluteUrl(result.voiceManifestUrl)
        : '';
    final voiceClips = result.voiceCues > 0 ? result.voiceCues : result.cues;
    final translationEngine =
        widget.controller.info?.translationEngine.trim() ?? '';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          'Результат',
          style: theme.textTheme.titleSmall?.copyWith(
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 4),
        Text(
          'Режим: ${result.mode} • реплик: ${result.cues} • '
          'переведено: ${result.translated ? 'да' : 'нет (оригинал)'}'
          '${result.durationSeconds > 0 ? ' • ${result.durationSeconds.toStringAsFixed(1)} с' : ''}',
          style: theme.textTheme.bodySmall,
        ),
        if (translationEngine.isNotEmpty) ...[
          const SizedBox(height: 4),
          Text(
            'Переводчик: $translationEngine',
            style: theme.textTheme.bodySmall,
          ),
        ],
        if (result.degraded) ...[
          const SizedBox(height: 6),
          Text(
            'Ограничения: ${result.degradedReason.isNotEmpty ? result.degradedReason : 'часть возможностей недоступна'}',
            style: theme.textTheme.bodySmall?.copyWith(
              color: theme.colorScheme.error,
            ),
          ),
        ],
        if (subtitleUrl.isNotEmpty) ...[
          const SizedBox(height: 10),
          SelectableText(
            'Субтитры: $subtitleUrl',
            style: theme.textTheme.bodySmall,
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              OutlinedButton.icon(
                onPressed: () => _copy('Ссылка на субтитры', subtitleUrl),
                icon: const Icon(Icons.copy_outlined, size: 18),
                label: const Text('Копировать ссылку субтитров'),
              ),
              OutlinedButton.icon(
                onPressed: () async {
                  await c.startJob(
                    imdbId: _imdbController.text,
                    title: _titleController.text,
                    year: _yearController.text,
                    season: _seasonController.text,
                    episode: _episodeController.text,
                    voice: _voiceController.text,
                    speed: _speed,
                  );
                },
                icon: const Icon(Icons.refresh, size: 18),
                label: const Text('Повторить'),
              ),
            ],
          ),
          const SizedBox(height: 8),
          if (c.loadingPreview)
            const Padding(
              padding: EdgeInsets.all(8),
              child: LinearProgressIndicator(),
            )
          else if (c.subtitlePreview != null)
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(
                color: theme.colorScheme.surfaceContainerHighest,
                borderRadius: BorderRadius.circular(8),
              ),
              child: SelectableText(
                c.subtitlePreview!,
                style: theme.textTheme.bodySmall,
              ),
            ),
        ],
        if (voiceManifestUrl.isNotEmpty) ...[
          const SizedBox(height: 10),
          Text(
            'Озвучка: по репликам ($voiceClips клипов)',
            style: theme.textTheme.bodySmall?.copyWith(
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 4),
          SelectableText(
            'Манифест озвучки: $voiceManifestUrl',
            style: theme.textTheme.bodySmall,
          ),
          const SizedBox(height: 6),
          OutlinedButton.icon(
            onPressed: () =>
                _copy('Ссылка на манифест озвучки', voiceManifestUrl),
            icon: const Icon(Icons.copy_outlined, size: 18),
            label: const Text('Копировать ссылку манифеста'),
          ),
        ],
        if (audioUrl.isNotEmpty) ...[
          const SizedBox(height: 10),
          SelectableText(
            'Голос: WAV (совместимость) — $audioUrl',
            style: theme.textTheme.bodySmall,
          ),
          const SizedBox(height: 6),
          OutlinedButton.icon(
            onPressed: () => _copy('Ссылка на аудио', audioUrl),
            icon: const Icon(Icons.copy_outlined, size: 18),
            label: const Text('Копировать ссылку аудио'),
          ),
          const SizedBox(height: 4),
          Text(
            voiceManifestUrl.isNotEmpty
                ? 'WAV-дорожка остаётся для совместимости; плеер использует озвучку по репликам.'
                : 'Голосовая дорожка WAV готова для плеера.',
            style: theme.textTheme.bodySmall?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
        ],
      ],
    );
  }

  Widget _sectionCard(
    BuildContext context, {
    required String title,
    required IconData icon,
    required List<Widget> children,
  }) {
    final theme = Theme.of(context);
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(icon, color: theme.colorScheme.primary),
                const SizedBox(width: 10),
                Expanded(
                  child: Text(
                    title,
                    style: theme.textTheme.titleMedium?.copyWith(
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 12),
            ...children,
          ],
        ),
      ),
    );
  }

  Widget _messageBanner(
    BuildContext context,
    String text, {
    required bool isError,
  }) {
    final theme = Theme.of(context);
    final bg = isError
        ? theme.colorScheme.errorContainer
        : theme.colorScheme.secondaryContainer;
    final fg = isError
        ? theme.colorScheme.onErrorContainer
        : theme.colorScheme.onSecondaryContainer;
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(10),
      ),
      child: Text(text, style: theme.textTheme.bodyMedium?.copyWith(color: fg)),
    );
  }
}
