# RU-локализация: автоперевод субтитров и озвучка (план и архитектура)

Статус: **реализовано (2026-12-28)** — см. раздел «Результаты реализации» и чек-лист ниже. Этот документ —
сохранённый план и источник истины по фиче «русская локализация для фильмов/сериалов/клипов из источников без
ру-локализации». Если сессия обрывается, продолжать по чек-листу в конце документа.

## 1. Цель и пользовательский сценарий

Пользователь запускает фильм/сериал/клип из внешнего источника (YTS, Internet Archive, Dailymotion,
торрент-индексер, YouTube-фид и т.п.), у которого нет русской озвучки/субтитров. Приложение предлагает
**локализацию на русский язык** в одном из режимов (выбор пользователя, настраивается):

| Режим           | Что получает пользователь                                                             |
| --------------- | ------------------------------------------------------------------------------------- |
| `subtitles`     | Русские субтитры (VTT/SRT/ASS) с сохранением таймингов/стилей, готовые к плееру       |
| `voice`         | Синтезированная русская голосовая дорожка (Piper), выровненная по таймингам субтитров |
| `both`          | И субтитры, и голосовая дорожка (плеер может приглушать оригинал и играть перевод)    |
| `off` (default) | Ничего не запускается; оригинал воспроизводится как раньше                            |

Настройки: голос (`ru-irinia-medium` и др.), скорость/подстройка длительности, режим по умолчанию,
автозапуск при отсутствии ру-локализации. Всё — на русском языке интерфейса.

## 2. Открытые компоненты (лицензии не ограничены, код вшивается в приложение)

### 2.1 Переводчик: Bergamot / Marian NMT через `gobergamot` + `wazero`

- **Движок:** [browsermt/bergamot-translator](https://github.com/browsermt/bergamot-translator)
  (C++, MPL-2.0, проект Mozilla Bergamot на базе Marian NMT), скомпилированный в WebAssembly.
- **Go-обёртка:** [KSpaceer/gobergamot](https://github.com/KSpaceer/gobergamot) (Apache-2.0) — запускает
  WASM-модуль Bergamot через чистый Go-рантайм [wazero](https://github.com/tetratelabs/wazero)
  (Apache-2.0). **Без CGO, без Python, без внешних сервисов.**
- **Модели:** файлы `model.*.intgemm.alphas.bin` + `lex.50.50.*.s2t.bin` + `vocab.*.spm`
  (Mozilla Firefox Translations / `firefox-translations-models`). Для en→ru используется модель из
  testdata `gobergamot` (проверено live 2026-12-28):
  `"Hello, world!" → "Здравствуйте, мир!"`, `"Where is the nearest hospital?" → "Где находится ближайшая больница?"`.
  Инициализация ~1.2 с, перевод короткой фразы 40–550 мс на CPU.
- **Проверенная модель en→ru** (файлы копируются в репозиторий/кэш, SHA-256 фиксируется):
  - `model.enru.intgemm.alphas.bin` — 17 140 836 байт
  - `lex.50.50.enru.s2t.bin` — 3 049 096 байт
  - `vocab.enru.spm` — 937 157 байт
  - источник: `https://raw.githubusercontent.com/KSpaceer/gobergamot/main/testdata/...`
  - альтернативный реестр моделей: `https://storage.googleapis.com/bergamot-models-sandbox/0.3.3/registry.json`
    (в нём есть `enru`, `ruen`, `deen`, `fren`, `esen` и др.) — использовать как источник для других пар.
- **Почему не Argos/LibreTranslate:** они требуют Python (запрещён правилами проекта для сервисов);
  Bergamot — нативный WASM, встраивается в Go Hub и работает офлайн.
- **Почему не LLM:** для субтитров нужна скорость, детерминизм, работа без ключей/интернета и
  предсказуемая стоимость; Bergamot уже даёт перевод приемлемого качества для субтитров. LLM-режим
  можно оставить опциональным провайдером (`localization.provider=openai_compatible`), но не обязательным.

### 2.2 Голос: Piper TTS

- **Движок:** [OHF-Voice/piper1-gpl](https://github.com/OHF-Voice/piper1-gpl) (преемник
  [rhasspy/piper](https://github.com/rhasspy/piper)) — нейросетевой TTS (VITS/ONNX), полностью
  офлайн. Актуальный CLI **Piper 1.9.2** (GPL-3.0-or-later, libpiper) публикуется в GitHub Release
  `piper-engine-1.9.2` (Windows zip / Linux tar.gz + исходники и COPYING), скачивается Hub'ом с
  HTTPS+SHA-256 и кэшируется в `LOCALIZATION_DIR/piper-bin/external/<os>-<version>/`.
- **Go-интеграция:** `backend/internal/tts` — внешний CLI 1.9.2 (`Synthesize(text)` / cue-клипы),
  безопасная распаковка архивов, `LD_LIBRARY_PATH` на Linux, `ParseWAV` читает PCM16/8 и IEEE float32
  (Piper 1.9+ пишет 32-bit float WAV). Встроенный legacy-бинарник 1.2.0 (адаптированная MIT-обёртка
  [amitybell/piper](https://github.com/amitybell/piper)) сохранён только для офлайн-совместимости со старым
  голосом `ru-irinia-medium`.
- **Русские голоса:** `ru-irinia-medium` из релиза `rhasspy/piper` `v0.0.2` (`voice-ru-irinia-medium.tar.gz`,
  58 МБ) — проверен live на Windows (2026-12-28); **HuggingFace `ru_RU-denis-medium`, `ru_RU-dmitri-medium`,
  `ru_RU-natasha-medium`** (pinned-ревизия + direct `model_url`/`config_url` + SHA-256, требуют Piper 1.9.2) —
  `ru_RU-denis-medium` проверен live на Windows (2026-12-29): Hub job `mode=both` завершился за 63.5 с,
  cue-клипы и субтитры сформированы. Список голосов, URL и SHA-256 задаются в
  `localization.tts.voices` манифеста; голоса скачиваются в `LOCALIZATION_DIR/voices/<id>`.
- **Дополнительные голоса:** `ruslan` и другие совместимые с Piper 1.9+ добавляются записью в манифест
  (URL/SHA-256) без изменения кода.

### 2.3 Субтитры: OpenSubtitles через Stremio-аддон + универсальный Stremio-клиент

- **OpenSubtitles v3 (Stremio addon):** `GET https://opensubtitles-v3.strem.io/subtitles/movie/{imdb_id}.json`
  и `/subtitles/series/{imdb_id}:{season}:{episode}.json`. Проверено live 2026-12-28:
  - `tt0133093` (Матрица) → 240 субтитров (rus: 4, eng: 17, ещё ~30 языков);
  - `tt0944947:1:1` (Игра престолов S01E01) → 464 субтитра;
  - скачивание по `url` из ответа (`https://subs5.strem.io/en/download/.../file/{id}`) работает
    (SRT, UTF-8/CP1251/CP1252); ссылки отдаются через тот же addon.
  - Это огромная база OpenSubtitles (миллионы субтитров), ключ не требуется.
  - Ответ может быть большим/медленным (240 записей ≈ 78 КБ, иногда 15–30 с на скачивание файла) —
    запросы идут через `split.Proxied()`, таймаут, лимит тела, ретраи/деградация.
- **Универсальные Stremio-субтитры:** любой совместимый addon (например, AIOSubs/SubSource/SubDL,
  собранные как Stremio addon) подключается в манифесте как `type: "stremio_addons"` с `base_url`;
  нормализация языка в ISO 639-2 (`rus`, `eng`, …), дедупликация, приоритет русских, fallback на
  английские/другие для перевода.
- **Кэш субтитров:** скачанные/переведённые файлы кэшируются на диске (`LOCALIZATION_CACHE_DIR`) по
  SHA-256 исходника/текста; повторные запросы не бьют источники.

### 2.4 Источники контента с большим объёмом без ру-локализации

| Источник                | Объём/факты                                                                                                                                                                                                                   | Интеграция                                                                                       |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| **YTS**                 | ~30k+ фильмов (англ., `mpa_rating`, торренты) — уже подключён (M1)                                                                                                                                                            | Метаданные `movies`/`kids` + торрент-балансер `yts`                                              |
| **Internet Archive**    | `collection:(feature_films OR moviesandfilms)` + animation/cartoons — тысячи полнометражных/классических фильмов и мультфильмов, многие без ру-локализации; API `advancedsearch.php` + `metadata/{id}` отдаёт прямые MP4/WebM | Новый провайдер `internetarchive` (`movies`) + HLS/MP4-балансер `internetarchive` (прямые файлы) |
| **Dailymotion**         | Data API, огромный видеокаталог (клипы/концерты/полные фильмы) — уже подключён (M1)                                                                                                                                           | Провайдер + балансер `dailymotion`                                                               |
| **YouTube media feeds** | RSS-каналы (концерты/клипы/ИИ) — уже подключены (M1)                                                                                                                                                                          | Провайдер `media_feeds`                                                                          |
| **Торрент-индексеры**   | `1337x`, `yts`, `torrentgalaxy`, `nyaa` уже перечислены в `preconfigured_indexers` (Prowlarr)                                                                                                                                 | Через `Resolver` → TorrServer                                                                    |
| **OpenSubtitles v3**    | Миллионы субтитров на ~30+ языках (см. 2.3)                                                                                                                                                                                   | Провайдер субтитров `opensubtitles_stremio`                                                      |

Дополнительно можно расширять список: `Subdl`/`SubSource` (через API-ключи или Stremio-addon),
Internet Archive коллекции `classic_tv`, `animationandcartoons`, `silent_films`; внешние торрент-трекеры
через Prowlarr. Все внешние адреса — только в `backend/config/sources.manifest.json`.

## 3. Архитектура

### 3.1 Go Hub (`backend/`)

- `internal/subtitles` — парсеры/сериализаторы SRT/VTT/ASS (тайминги, HTML/ASS-теги, переносы строк,
  нумерация, кодировки CP1251/UTF-8), нормализация языка, модель «cue».
- `internal/subtitles/bergamot` — обёртка над `gobergamot`: менеджер моделей (локальные файлы из
  репозитория/кэша, при отсутствии — загрузка по URL из манифеста с SHA-256, атомарная установка),
  пул переводчиков (wazero WASM), батч-перевод cue с сохранением тегов/разметки и ограничением длины,
  кэш переводов.
- `internal/subtitles/providers` — `OpenSubtitlesV3` (Stremio addon), универсальный `StremioAddons`,
  нормализация/фильтрация/ранжирование кандидатов (русские сначала, затем eng/und).
- `internal/tts` — интерфейс `Synthesizer`; `Piper` (amitybell/piper `NewExtracted`, менеджер
  голосов: локальный `voiceDir`/загрузка tar.gz по URL+SHA-256), WAV-парсер/ресемплер,
  выравнивание длительности (`length_scale`/обрезка/таймлайн), сборка дорожки `BuildTimeline(cues,
voiceClips, duration)` в WAV PCM (моно/стерео 22.05–48 кГц), опционально `ffmpeg` для mux (не
  обязателен).
- `internal/localization` — оркестратор: `Service` с очередью job'ов (in-memory + статус/результаты в
  кэше на диске), стадии `search → download → translate → synthesize → ready`, прогресс, отмена,
  дедупликация, ошибки/деградация (если нет голоса — выдать субтитры; если нет перевода — оригинал),
  TTL/лимиты, без Vault-контента.
- **API (openapi.yaml):**
  - `GET /api/v1/subtitles/search?imdb_id=&query=&season=&episode=&languages=` — поиск субтитров у
    подключённых провайдеров; возвращает кандидатов с `id`, `language`, `language_label`, `source`,
    `release_name`, `file_name`, `encoding`, `download_url` (или внутренний id).
  - `POST /api/v1/localization/jobs` — тело: `{title?, imdb_id?, season?, episode?, subtitle_url?,
subtitle_id?, source_language?, target_language:"ru", mode:"subtitles"|"voice"|"both",
voice?:"ru-irinia-medium", text? (для ручного субтитра), duration_seconds?}` → `202 {job}`.
  - `GET /api/v1/localization/jobs/{id}` — статус/прогресс/результат: `subtitle_url`, `audio_url`,
    `subtitle_format`, `voice`, `mode`, `cues`, `error`, `degraded`.
  - `GET /api/v1/localization/files/{id}/{name}` — выдача `.vtt`/`.srt`/`.ass`/`.wav` из кэша (Bearer).
  - `POST /api/v1/subtitles/translate` — синхронный перевод небольшого текста/субтитра (лимит,
    например 64 КиБ; для быстрых сценариев и тестов).
- **Конфиг/манифест:**
  - `subtitle_sources`: `opensubtitles_stremio` (`base_url: https://opensubtitles-v3.strem.io`),
    опционально другие Stremio-addon URL.
  - `localization`:
    - `enabled: true`, `target_language: "ru"`,
    - `translation`: `engine: "bergamot"`, `models`: массив `{from, to, model_url, lex_url, vocab_url,
sha256:{...}}` (или `files_dir`), `auto_download: true`, `cache_dir: ""`;
    - `tts`: `engine: "piper"`, `voices`: `[{id:"ru-irinia-medium", language:"ru", archive_url,
sha256, format:"tar.gz"}]`, `default_voice: "ru-irinia-medium"`, `auto_download: true`,
      `max_chars_per_cue`, `speed`;
    - `limits`: max subtitle size, max cues, job concurrency, TTL.
  - Переменные окружения: `LOCALIZATION_DIR` (кэш/модели/голоса, по умолчанию `data/localization`),
    `LOCALIZATION_PROXY` (опционально), ключи провайдеров — только env.
- **Безопасность:** URL субтитров/моделей/голосов проходят SSRF-валидацию (http(s), без userinfo,
  private/loopback отклоняются, redirects проверяются); загрузка файлов с лимитами размера; Bearer на
  всех маршрутах; аудио/субтитры не попадают в Vault; лог без URL с токенами/поисковыми запросами.

### 3.2 Flutter-клиент (`apps/client/`)

- `features/localization/`:
  - `localization_models.dart` — `LocalizationMode`, `SubtitleCandidate`, `LocalizationJobRequest`,
    `LocalizationJob`, `LocalizationResult`.
  - `localization_api.dart` — HTTP-клиент Hub (Bearer, таймауты, ошибки) для `/subtitles/search`,
    `/localization/jobs`, `/localization/files/...`.
  - `localization_controller.dart` — состояние (idle/searching/candidates/creating/polling/done/error),
    опрос job c таймаутом, сохранение настроек (режим/голос/автозапуск) в `SharedPreferences`.
  - `localization_screen.dart` — экран «RU-локализация»: поля названия/IMDB/сезон-серия (или выбор из
    карточки), выбор режима (Субтитры / Голос / Субтитры + голос / Выкл), выбор голоса, кнопка
    «Найти субтитры», список кандидатов (язык, релиз, источник), «Перевести», прогресс, результат
    (ссылки/кнопки открыть субтитры и аудио).
- Настройки Hub URL/токена: добавить поля/раздел в настройках (или отдельный экран), хранить токен в
  `flutter_secure_storage` (уже подключён), URL — в `SharedPreferences`.
- Интеграция с плеером (M5.7 — выполнено): `PlayerController` при старте потока без `has_ru_subs`/`voice_studio`
  автоматически запускает RU-локализацию в выбранном режиме (если он не `off`), кэширует готовые артефакты в
  Drift (`LocalizationCache`), подключает субтитры как WebVTT (SRT/ASS конвертируются в `ensureWebVtt`) и
  озвучку WAV вторым движком media_kit с ducking оригинала до 35 % и синхронизацией позиции/скорости.
  Шторка «RU-локализация» в плеере позволяет перезапустить/сменить режим и отключить голос; при сбое озвучки
  в режиме `both` остаются субтитры (degraded), в режиме `voice` — ошибка.

## 4. Ограничения и честная деградация

- Полноценный дубляж с сохранением оригинального микса (музыка/эффекты) требует извлечения/микширования
  аудио и ffmpeg-муксинга — в текущей итерации делаем **voice-over дорожку** (голос переводчика поверх
  приглушённого оригинала на клиенте/плеере) с таймингами по субтитрам. Качество голоса — нейросетевой
  TTS Piper, не клон актёров.
- Модели и голоса большие (21 МБ и 63 МБ): en→ru модель вшивается в репозиторий/кэш; русский голос
  скачивается при первом включении голосового режима (или кладётся в `data/localization/voices`
  заранее). Без сети и без файлов голоса режим `voice` честно деградирует до субтитров/ошибки с
  понятным сообщением.
- OpenSubtitles v3 может отвечать медленно/недоступно (прокси/геоблок); при отказе — другие
  Stremio-аддоны из манифеста или ручная загрузка субтитров.
- Python не используется; CGO в Go Hub не используется (wazero + внешний CLI Piper 1.9.2 / legacy-бинарник).
- Vault 18+ не участвует в локализации (никаких запросов/кэша).

## 5. План работ (чек-лист; обновлять по мере выполнения)

- [x] **P0. Исследование и план:** проверить gobergamot (en→ru live), Piper+русский голос (live),
      OpenSubtitles v3 (live), Internet Archive (live), сохранить план в `docs/09_RU_LOCALIZATION.md`.
- [x] **P1. Ядро субтитров:** `internal/subtitles` (SRT/VTT/ASS parse/format, метки/теги, кодировки CP1251/CP1252,
      разметка), тесты; `internal/subtitles/bergamot` (модель en→ru встроена в бинарник через `go:embed`, пул WASM,
      батч, кэш, SHA-256 для внешних моделей, graceful degradation), live-тест перевода.
- [x] **P2. Провайдеры субтитров:** OpenSubtitles v3 Stremio (`StremioProvider`) + универсальный Stremio-аддон,
      нормализация языков/ранжирование (ru → en → другие, UTF-8 приоритет), скачивание с лимитами/SSRF; live-тест.
- [x] **P3. Источник Internet Archive:** провайдер метаданных `movies` (`internetarchive`) + балансер прямых MP4
      (`archive.org/metadata/{id}` → `/download/...`), полка «Классика и архив», тесты и live-проверка.
- [x] **P4. TTS + сборка дорожки:** `internal/tts` (копия/адаптация MIT-обёртки `amitybell/piper` с встроенными
      бинарниками Windows/Linux, менеджер русского голоса `ru-irinia-medium` с SHA-256, WAV парсер/ресемплер,
      `BuildVoiceTimeline` с подгонкой `length_scale`, микс таймлайна), unit + live WAV-тест.
- [x] **P5. Оркестратор и API:** `internal/localization` (jobs, прогресс, персистентность job.json, кэш файлов,
      деградация, SSRF-валидация), маршруты `/localization/config`, `/subtitles/search`, `/subtitles/translate`,
      `/localization/jobs`, `/localization/jobs/{id}`, `/localization/files/{id}/{name}`, манифест/конфиг/hot reload,
      openapi, Rust guard, тесты.
- [x] **P6. Flutter:** `features/localization/*` (модели, API, `SharedPreferencesHubSettingsStore` + secure storage токена,
      контроллер с опросом job и превью субтитров, экран «RU-локализация», карточка в настройках, режимы
      subtitles/voice/both/off, выбор голоса/скорости), тесты.
- [x] **P7. Финализация:** полный набор проверок (`go vet/test`, guard, openapi, flutter analyze/test, prettier),
      live-smoke Hub (en→ru субтитры + WAV-дорожка + OpenSubtitles + Internet Archive), PROGRESS/AGENTS-MEMORY,
      commit/push, CI.
- [x] **P8a. Плеер (M5.7):** подключение WebVTT/аудиодорожки в media_kit (v1.2.6), ducking оригинала (35 %),
      синхронизация голоса с видео (seek/pause/rate/дрейф), автозапуск локализации, кэш артефактов в Drift,
      деградация `both` → субтитры; тесты `player_controller_test.dart`, `player_screen_test.dart`.
- [x] **P8b (2026-12-29):**
  - **Piper 1.9.2 + новые голоса:** внешний CLI из релиза `piper-engine-1.9.2` (Windows zip / Linux tar.gz,
    HTTPS+SHA-256, безопасная распаковка, `LD_LIBRARY_PATH` на Linux, `ParseWAV` поддерживает IEEE float32);
    в манифесте `ru-irinia-medium` + HuggingFace `ru_RU-denis-medium`, `ru_RU-dmitri-medium`, `ru_RU-natasha-medium`
    (direct `model_url`/`config_url` с SHA-256, pinned-ревизия); исходники/COPYING (GPL-3.0-or-later) в релизе;
    Docker-рантайм Hub переведён на `ubuntu:24.04` (`libstdc++6`, `libgomp1`).
  - **Cue-стриминг вместо полного WAV:** `BuildCueClips` пишет `voice.cue.NNNNN.wav` и `voice.cues.json`
    (`oc-voice-cues-v1`, лимиты `max_clip_seconds`/`max_audio_bytes`, обрезка перекрытий с fade 10 мс, gain 0.8,
    worker pool); `voice.ru.wav` на диске не создаётся — отдаётся виртуальный `io.ReadSeeker` WAV из клипов через
    `http.ServeContent` (200/206/HEAD/416); `audio_url` сохранён backward-compatible, `voice_manifest_url` — новый
    контракт; клиент `VoiceCueScheduler` + `VoiceClipLoader` + Drift v3 (`LocalizationClips`) проигрывает клипы по
    расписанию с предзагрузкой, seek/rate/volume и деградацией; legacy WAV/кэш работают.
  - **Параллельная озвучка:** job'ы идут параллельно до `limits.max_jobs` (Close ждёт завершения горутин);
    внутри job — `limits.tts_workers` (2), глобальный семафор процессов Piper `limits.tts_concurrency` (2) и
    singleflight установки голосов/бинарников (один HTTP-запрос при конкурентных вызовах); тесты
    `concurrency_test.go`, `piper_binary_test.go`, `tts_test.go`.
  - **Опциональный LLM-переводчик:** `localization.translation.engine=llm|openai_compatible`, `llm.*` (только env
    для ключа/URL, inline-секреты запрещены Go+guard), OpenAI-совместимый `/chat/completions` с батчингом/кэшем/
    ретраями 429/5xx, `FallbackTranslator` на Bergamot, split-tunnel (локальный endpoint — `split.Direct()`);
    `/localization/config` отдаёт `translation_engine`/`translation_fallback`; тесты `subtitles/llm`, `fallback`.
  - **ASS-стили:** сохранение стилей/тегов/`Comment` подтверждено `TestParseRenderASSKeepsStylesAndEvents`.
  - **Hardening (ревью+аудит):** voice id `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` + `pathInside`; загрузка голосов только
    HTTPS/public с проверкой редиректов и обязательными SHA-256 (архив, модель, конфиг); LLM env-allowlist и
    публичный HTTPS (локальный endpoint — только через env), split-tunnel для имён `LocalHosts`/private IP; виртуальный
    WAV открывает файл клипа на каждый `Read` (без удержания дескрипторов); `HEAD` зарегистрирован в Gin; `end_ms`
    клампится к фактическому окну клипа/`duration_seconds`; клиент валидирует перекрытие по фактическому клипу,
    инвалидирует устаревший кэш с однократным повтором job, чистит клипы старого job, прунит IO/Web кэш, читает
    артефакты потоково с лимитом; `TranslateBatch` не теряет переводы при вытеснении кэша.

## 6. Критерии готовности текущей итерации

1. Hub без сети/ключей переводит en→ru субтитры (SRT/VTT, тайминги и разметка сохранены) через
   встроенный Bergamot WASM; тесты и live-проверка.
2. Hub находит субтитры в OpenSubtitles v3 по IMDb/сезону, выбирает язык, скачивает и переводит.
3. Hub синтезирует русскую голосовую дорожку Piper по переведённым cue и отдаёт WAV, выровненный по
   времени (с тестами на таймлайн и live-синтезом).
4. Internet Archive подключён как крупный источник фильмов с прямыми MP4 (поиск/полка/резолв).
5. Flutter-экран «RU-локализация» позволяет искать субтитры, выбрать режим (субтитры/голос/оба) и
   голос, запустить job и увидеть результат; настройки Hub URL/токена сохраняются; тесты.
6. Все проверки зелёные, изменения закоммичены и запушены, CI зелёный.

## 7. Результаты реализации (2026-12-28; P8b — 2026-12-29)

**Файлы (backend, базовый объём 2026-12-28; P8b-дополнения — в чек-листе §5):**

- `backend/internal/subtitles/subtitles.go` — SRT/VTT/ASS парсинг/рендер (ASS сохраняет `[Script Info]`,
  `[V4+ Styles]`, `Comment`-события и префиксы полей), `DecodeCharset` (UTF-8/CP1251/CP1252/ISO-8859-1),
  `TranslateDocument` (батчи до 24 сегментов/1800 рун, сохранение HTML/ASS-тегов, `\N`, перевод только
  текстовых сегментов), `StripMarkup` для TTS.
- `backend/internal/subtitles/providers.go` — `StremioProvider` (OpenSubtitles v3 и совместимые Stremio-аддоны:
  `/subtitles/movie/{imdb}.json`, `/subtitles/series/{imdb}:{season}:{episode}.json`), нормализация языков
  ISO 639-2/1 (`rus→ru`, `eng→en`, …), ранжирование (ru +1000, en +500, UTF-8 +30), `PickBest`,
  `DownloadSubtitle` с лимитом 5 МБ и SSRF-проверкой.
- `backend/internal/subtitles/bergamot/bergamot.go` — движок Bergamot/Marian через `KSpaceer/gobergamot`
  v0.1.2 + `wazero` (чистый Go, без CGO/Python), пул 2 воркеров, in-memory кэш 4000 строк; встроенная модель
  `en→ru` в `models/enru/` (`go:embed`: model 17.1 МБ, lex 3.0 МБ, vocab 0.9 МБ, SHA-256 в тесте); внешние
  модели — по URL+SHA-256 из манифеста.
- `backend/internal/tts/` — `Piper` (адаптированная MIT-обёртка `amitybell/piper`: встроенные бинарники
  Windows/Linux из модулей `piper-bin-*`, `installArc`; `--length_scale`, `exec.CommandContext`), WAV
  parse/encode/resample, `BuildVoiceTimeline` (подгонка длительности реплик через `length_scale` без сдвига
  тона, пропуск музыки/титров, микс в таймлайн, обрезка по лимиту, прогресс), менеджер голосов
  (`DataDir/voices/<id>`, загрузка tar.gz с SHA-256 и безопасной распаковкой; поддерживается предустановленный
  каталог голоса).
- `backend/internal/localization/` — `Service` (компоненты из манифеста, hot reload, очередь max_jobs,
  персистентные job.json и артефакты, `OpenArtifact` с allowlist имён, SSRF-валидация, лимиты, деградация),
  IMDB lookup через YTS при поиске по названию, `GET /localization/config`.
- `backend/internal/providers/internetarchive/` — поиск/полка через `advancedsearch.php`
  (`mediatype:movies AND collection:(feature_films OR moviesandfilms OR animationandcartoons)` — 30 775 /
  114 709 / 16 698 объектов), `/metadata/{id}` → выбор MP4/M4V/WebM, `/services/img/{id}`, `/details/{id}`.
- `backend/internal/balancers/internetarchive.go` — `AppliesTo` (только фильмы), резолв по `media_id=ia:...`,
  `source_url=/details/...` или поиску по названию; прямые MP4-опции (`source_type=mp4`, quality по height).

**Контракт/конфиг:** `POST /api/v1/subtitles/translate`, `GET /api/v1/subtitles/search`,
`GET /api/v1/localization/config`, `POST /api/v1/localization/jobs`, `GET /api/v1/localization/jobs/{id}`,
`GET /api/v1/localization/files/{id}/{name}`; манифест `subtitle_sources` + `localization` + провайдер
`internetarchive`; `LOCALIZATION_DIR` (по умолчанию `data/localization`); openapi-схемы `SubtitleCandidate`,
`LocalizationJobRequest`, `LocalizationJob`, `LocalizationResult`; Rust guard проверяет новые секции.

**Flutter:** `features/localization/{localization_models,localization_api,hub_settings_store,localization_controller,localization_screen}.dart`;
настройки Hub URL + токен (`flutter_secure_storage` для токена, SharedPreferences для остального), режимы
`off/subtitles/voice/both`, голос и скорость, поиск субтитров, запуск job, опрос статуса, превью переведённых
субтитров, ссылки на артефакты и копирование в буфер; карточка «RU-локализация» в настройках.

**Live-проверки (2026-12-28, локально, Windows):**

- `go test ./internal/subtitles/bergamot` — встроенная en→ru модель переводит (`"Hello, world!"` → русский),
  `"Where is the nearest hospital?"` → «Где находится ближайшая больница?»; инициализация ~1.2 с.
- Hub smoke (порт 18093): `GET /localization/config` — enabled, голос `ru-irinia-medium`; `GET /subtitles/search?
imdb_id=tt0133093` — 80 кандидатов (4 русских первыми, далее английские, ~0.9 с); `POST /subtitles/translate`
  — перевод за 2.5 с (первый вызов с инициализацией WASM); `POST /localization/jobs` (SRT en, mode both,
  voice ru-irinia-medium, duration 7 с) — `done` за 2.7 с, `subs.ru.srt` (перевод с сохранением таймингов) и
  `voice.ru.wav` 308 744 байт (ровно 7 с, 22050 Гц моно 16 бит), `Range: bytes=0-99` → 206; без Bearer → 401;
  `catalog/search?q=dracula` — карточки Internet Archive; `/streams/resolve` с `media_id=ia:ninja-connection`
  → прямой MP4 `https://archive.org/download/ninja-connection/Ninja-Connection.mp4` (quality SD, mp4).
- `TestLivePiperSynthesis` (opt-in): нормальный и ускоренный (`length_scale=0.7`) синтез голосом
  `ru-irinia-medium`, WAV 22050 Гц; live-тест прошёл.

**Ограничения (честно):**

- Голосовой режим — voice-over: клипы/WAV содержат только синтезированную речь по таймингам субтитров; в плеере
  оригинальная дорожка приглушается до 35 % (ducking) и играет синхронно с голосовой (второй экземпляр
  media_kit). Полноценный дубляж с пересборкой микса (ffmpeg) архитектурно не входит в voice-over.
- Русский голос `ru-irinia-medium` (58 МБ архив) скачивается при первом использовании и кэшируется в
  `LOCALIZATION_DIR/voices/ru-irinia-medium`; без сети/файла голосовой режим деградирует (в `both` — субтитры,
  в `voice` — ошибка). В текущем рабочем окружении голос предустановлен в `data/localization/voices`.
- Piper 1.9.2 (libpiper, GPL-3.0-or-later) скачивается из GitHub Release `piper-engine-1.9.2` (Windows zip /
  Linux tar.gz) при первом синтезе внешнего голоса и кэшируется в `LOCALIZATION_DIR/piper-bin/external/`;
  Windows требует MSVC 14 runtime (VC++ Redistributable), Linux-сборка — glibc ≥ 2.38 (Docker Hub — `ubuntu:24.04`).
  Старый встроенный бинарник 1.2.0 остаётся только как legacy-совместимость для `ru-irinia-medium` в коде пакета, но
  голоса манифеста помечены `binary: "external"`. Live-синтез Piper 1.9.2 + `ru_RU-denis-medium` проверен.
- Модели перевода, кроме встроенной en→ru, требуют URL+SHA-256 в манифесте; перевод с других языков без модели
  деградирует до оригинальных субтитров (режим `both`/`subtitles`) или ошибки (`voice`).
- OpenSubtitles v3 может отвечать медленно (секунды–десятки секунд на субтитр); используются таймауты,
  split-tunnel прокси и деградация при недоступности.

## 8. Дополнение волны 14 (2027-01-02): новые провайдеры субтитров и ранжирование

- `subtitle_sources` (манифест 1.6.0): добавлены `subf2m` (HTML-поиск → `/russian` → ZIP с Referer), `subvault`
  (JSON API), `bsplayer` (SOAP; работает при переданных `video_hash`+`file_size`) и `fansubs` (RU-IP; поиск
  работает, скачивание отдаёт RAR v4 solid → в манифесте выключен до появления внешнего распаковщика).
- `/api/v1/subtitles/search` принимает опциональные `video_hash`, `file_size`, `language`, `release_name`,
  `original_title`, `tvdb_id`; кандидаты ранжируются `RankCandidates` (hash → совпадение релиз-имени ≥ 85 % →
  приоритет языка ru/en; дедуп по URL/ID/hash) и скачиваются через `DownloadCandidate` (ZIP с лимитами
  `max_subtitle_bytes`, защита от traversal/zip-bomb, CP1251→UTF-8).
- `internal/subtitles/convert.go` содержит готовые конвертеры `ASS/SSA → SRT/VTT` и `SRT → VTT` (BOM/CRLF,
  override-теги, `\N`, drawing-режим) — для серверной выдачи и тестов; HTTP-маршрут конвертации не добавлялся.
