# Статус работ и внешние ограничения OmniCinema

> Обновлено 2026-12-29. План M0–M7 (включая M7.6), биометрия и P8b (RU-локализация) реализованы и покрыты тестами.
> Ниже — что закрыто и какие остались только внешние ограничения (BLOCKED), не зависящие от кода. Журнал проверок —
> в `PROGRESS.md`, накопленные факты — в `docs/AGENTS-MEMORY.md`.

## Закрыто (2026-12-29)

### M7 — VPN, обновления, биометрия

- [x] **M7.3 — Windows/Linux VPN:** sidecar `sing-box run` + системный прокси (Windows WinINET registry, Linux
      GNOME gsettings), безопасный temp-config, recovery, честный `unsupported` без движка; Web — `unsupported`.
- [x] **M7.4 — VPN до домашнего Hub:** проверка `/api/v1/health`, LAN-подсказка, анализ DNS-утечек (включая
      typed DNS sing-box 1.15 без ложных предупреждений для `dns-direct`/`dns-bootstrap`).
- [x] **M7.5 — каналы обновлений и подпись:** `beta/stable`, Ed25519-подпись манифеста (`key_id: omnicinema-1`,
      приватный ключ в GitHub Secret `UPDATE_SIGNING_PRIVATE_KEY` и бэкапе
      `C:\Users\thods\.config\omnicinema\update_signing_key.pem`), отказ от неподписанных/подделанных манифестов;
      установка APK поверх предыдущей сборки проверена на эмуляторе `lansync36` (build 27→28).
- [x] **M7.6 — генератор профилей NahemVPN:** WARP+AmneziaWG (X25519, Cloudflare `/reg`, ретраи 429/5xx/сеть,
      reserved, endpoint probe), Cloudflare VLESS Worker (WS/TLS, early-data 2048, ProxyIP, share-URI), актуальный
      sing-box 1.15 JSON (`endpoints`, typed DNS, `stack: system`, urltest WARP→Worker, селекторы
      Claude/Telegram/OpenAI/GoogleAI/YouTube с `ai-leak-guard-block`, YouTube никогда не Worker, smart/full), PAC
      (AI Geo-Leak Guard, Telegram/YouTube/кастомные домены, без `dnsResolve`), черновик в `flutter_secure_storage`,
      экран «Генератор профилей VPN» и кнопка в настройках; 59 unit/widget-тестов (`vpn_warp_test` 23,
      `vpn_singbox_generator_test` 13, `vpn_pac_test` 7, `vpn_generator_controller_test` 10, `vpn_generator_widget_test` 6).
- [x] **Биометрия (`local_auth 3.0.4`):** выход из Kids и разблокировка Vault с обязательным PIN-fallback,
      `MainActivity : FlutterFragmentActivity`, `USE_BIOMETRIC`, без хранения биометрии; Windows-сборка
      (`local_auth_windows 2.0.2`) с `_SILENCE_EXPERIMENTAL_COROUTINE_DEPRECATION_WARNINGS`.

### Источники и manifest (Q4 закрыт, guard `manifest` — 0 warning)

- [x] `ai_series_sources.feeds`: реальные Curious Refuge (YouTube Atom), AISTLabs playlist (YouTube Atom) и
      курируемый JSON независимого AI-кино (`backend/config/feeds/ai_independent.json` → raw.githubusercontent.com,
      реальные AI-фильмы/короткометражки Internet Archive с постерами). Парсер RSS/Atom/JSON расширен: `<img src>` из
      RSS description и стандартные JSON Feed 1.0/1.1 поля (`summary`, `date_published`, `image`, `attachments`).
- [x] `iptv_sources.playlists`: `iptv_backup_general` (`https://iptv-org.github.io/iptv/categories/general.m3u`,
      `enabled: true`); LIVE-проверка Hub `/iptv/channels` — 3871 канал (дедупликация с ru/movies сохраняет зеркала).
- [x] Манифест обновлён до `manifest_version 1.1.0`: `localization.translation.llm`, `tts.binaries`, direct
      `model_url`/`config_url` голоса, лимиты `tts_workers`, `tts_concurrency`, `max_clip_seconds`, `max_audio_bytes`;
      Go-валидация и Rust guard синхронизированы (inline-секреты LLM запрещены).
- [x] Локально `.env`: заполнен `PROWLARR_API_KEY` из локального Prowlarr; `.env.example` дополнен
      `LOCALIZATION_DIR`, `LLM_TRANSLATION_BASE_URL`, `LLM_TRANSLATION_API_KEY`.

### P8b — RU-локализация

- [x] **Piper 1.9.2 + новые голоса:** внешний CLI из GitHub Release `piper-engine-1.9.2` (Windows zip / Linux
      tar.gz, HTTPS+SHA-256, безопасная распаковка, кэш `LOCALIZATION_DIR/piper-bin/external/<os>-<version>/`,
      `LD_LIBRARY_PATH` на Linux; исходники GPL-3.0-or-later + COPYING в релизе). `ParseWAV` читает PCM16/8 и IEEE
      float32. Голоса: `ru-irinia-medium` (legacy архив) + `ru_RU-denis-medium`, `ru_RU-dmitri-medium`,
      `ru_RU-natasha-medium` (HuggingFace direct `model_url`/`config_url`, pinned-ревизия и SHA-256). Docker-рантайм Hub
      переведён на `ubuntu:24.04` (`libstdc++6`, `libgomp1`). LIVE: Hub job `mode=both` с `ru_RU-denis-medium` — `done`
      за 63.5 с (скачивание бинарника/голоса + синтез), `voice.cues.json` + 2 клипа, без `voice.ru.wav` на диске.
- [x] **Cue-стриминг вместо полного WAV:** `tts.BuildCueClips` (parallel workers, обрезка перекрытий + fade 10 мс,
      gain 0.8, лимиты), `voice.cues.json` (`oc-voice-cues-v1`), `voice.cue.NNNNN.wav`, виртуальный `voice.ru.wav`
      (`io.ReadSeeker` + `http.ServeContent`: 200/206/HEAD/416; LIVE Range `bytes=44-99` → 206, `Content-Range:
bytes 44-99/308744`), backward-compatible `audio_url`; allowlist артефактов только из результата/манифеста.
- [x] **Flutter cue-плеер:** `VoiceCueScheduler`, `VoiceClipLoader`/locator (IO файлы / Web Blob), Drift schema v3
      (`LocalizationClips`, миграции v1/v2→v3), `PlayerController` cue/legacy режимы с ducking 35 %, синхронизацией
      seek/pause/rate/дрейфа, предзагрузкой клипа и деградацией `both`→субтитры; `HomeScreen` получил production
      `MediaKitBackend(video:true/false)`; UI результата показывает число клипов и ссылку на манифест.
- [x] **Параллельная озвучка:** job'ы параллельно до `limits.max_jobs`; `Close` ждёт завершения job-горутин;
      `limits.tts_workers` внутри job; глобальный семафор процессов Piper `limits.tts_concurrency`; singleflight
      установки голосов/бинарников (один HTTP-запрос при конкурентных вызовах); тесты конкурентности.
- [x] **Опциональный LLM-переводчик:** OpenAI-совместимый `/chat/completions` (`engine=llm|openai_compatible`,
      `llm.enabled=true` + env-ключ), батчинг/кэш/ретраи 429/5xx, `FallbackTranslator` на Bergamot, split-tunnel
      (`split.Direct()` для localhost/private IP), ключи только env, inline-секреты запрещены Go+guard; `/localization/config`
      отдаёт `translation_engine`/`translation_fallback`; тесты `subtitles/llm` и `fallback`.
- [x] **ASS-стили/теги** сохраняются при переводе (`TestParseRenderASSKeepsStylesAndEvents`).
- [x] **Hardening по ревью/аудиту P8b:** LLM env-allowlist (`LLM_TRANSLATION_API_KEY`/`LLM_TRANSLATION_BASE_URL`) и
      публичный HTTPS для `base_url` (Go+guard), глобальный скан inline-секретов в манифесте; voice id по строгому
      regex + `pathInside`, обязательные SHA-256 архива/модели/конфига и проверка редиректов при загрузке голосов;
      виртуальный WAV открывает клип на чтение без удержания всех FD; `HEAD /localization/files/{id}/{name}` реально
      зарегистрирован; `BuildCueClips` клампит `end_ms` по границе клипа/`duration_seconds` (перекрывающиеся SRT/ASS
      валидны для клиента); клиент инвалидирует устаревший кэш и один раз повторяет job, чистит старые клипы при новом
      job, ограничивает/prunes кэш клипов (IO+Web), режет WAV/LLM-батчи без потери переводов при вытеснении кэша.

### Клиентские улучшения и QA

- [x] PiP Android, системная яркость Android, HLS AES-128 загрузки, live `cache_stats` HUD TorrServer.
- [x] Полный Flutter прогон: **177/177** тестов, `flutter analyze --no-pub` — 0 issues.
- [x] Полный backend прогон: `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./...` PASS (включая live-тесты
      Prowlarr/JacRed/TorrServer API, Kodik/Collaps/Alloha search, Piper 1.2 legacy + 1.9.2 external live).
- [x] Guard `all` — 7/7 PASS (без warning'ов manifest), prettier/plugin syntax — PASS.
- [x] Эмулятор `lansync36` (Android 16 x86_64): debug APK установлен и запущен (cold start 11.2s, без FATAL/errors);
      подключён локальный Hub через `10.0.2.2:18093`, загружены живые витрины (Фильмы/Сериалы/Аниме и дорамы/
      Мультфильмы/Клипы YTS), открыты экран генератора VPN (WARP+AmneziaWG/Cloudflare Worker) и RU-локализация
      (голос `ru-irinia-medium` из `/localization/config`).

## Внешние ограничения (BLOCKED, не требуют кода)

- [ ] **Физическое Android arm64-устройство:** проверка реального VPN-туннеля через `libbox.aar` (arm64-v8a;
      на x86_64-эмуляторе `lansync36` нативной библиотеки libbox нет). Генератор/JSON/парсер покрыты тестами, desktop
      `sing-box` v1.45 (with_awg) присутствует, но физического arm64-устройства нет.
- [ ] **Живая регистрация Cloudflare WARP с машины разработки:** `api.cloudflareclient.com` недоступен из локальной
      сети (таймаут TCP/HTTPS); протокол проверен unit-тестами (X25519 RFC 7748, ретраи, разбор ответа, reserved).
      Аналогично YouTube Atom фиды (Curious Refuge, AISTLabs) недоступны напрямую без `PARSER_PROXY_URL`/VPN; их
      содержимое подтверждено архивным снапшотом/конвертером, парсер — тестами.
- [ ] **Ключи владельца в `.env`:** `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID`, `REZKA_COOKIE`,
      `ALLOHA_SECRET_TOKEN`, `PARSER_PROXY_URL` — фабриковать нельзя. Без них live-проверки TMDB/Kinopoisk/Trakt,
      Rezka, Alloha direct (нужен secret token) и заблокированных локальной сетью источников (YTS, Kitsu, AniList,
      TVMaze, Jikan, Eporner) остаются BLOCKED; провайдеры без ключей (Internet Archive, OpenSubtitles, Kodik, Collaps,
      Alloha search, MyDramaList, Dailymotion, IPTV, RSS/JSON) проверены LIVE.
- [ ] **Локальный Docker/Compose:** Docker CLI/Desktop отсутствует на машине; `docker compose` не запустить.
      Docker-образ Hub (`ubuntu:24.04`) собирается в CI-джобе Go Hub; внешний Linux Piper 1.9.2 рассчитан на glibc ≥ 2.38.
- [ ] **Локальная Windows desktop-сборка:** блокируется Developer Mode/symlink в окружении; Windows x64 job в CI
      собирает релизный zip (зелёный). Физическая проверка воспроизведения `media_kit` на Windows/Android TV —
      требуется устройство (на эмуляторе `lansync36` запуск/загрузка `libmpv.so` проверяются отдельно).
- [ ] **`go test -race`:** локально BLOCKED — нет gcc/CGO (`-race requires cgo`); на CI/машине с gcc доступно.
