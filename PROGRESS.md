# PROGRESS — OmniCinema

Фактический статус этапов и журнал проверок. Обновлять после каждого закрытого этапа/существенной задачи: дата,
что сделано, команды проверок и результаты (PASS/FAIL/BLOCKED/SKIP). Правила и критерии готовности — в `AGENTS.md` и
`docs/05_ROADMAP_TASKS.md`.

> План M0–M7 (включая M7.6), биометрия и P8b закрыты. Актуальный статус и внешние ограничения (BLOCKED:
> физическое arm64-устройство, ключи владельца, локальный Docker и т.п.) — в [`docs/10_BACKLOG.md`](docs/10_BACKLOG.md).

## Сводка этапов

| Этап | Название                                              | Статус      | Дата       | Комментарий                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| ---- | ----------------------------------------------------- | ----------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Prep | Анализ ТЗ, документация, агентская обвязка, guard CLI | ✅ завершён | 2026-12-26 | `AGENTS.md`, `docs/01–07`, `.opencode/**`, `tools/oc-guard`, `scripts/oc-guard.mjs`, память проекта                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| M0   | Инициализация и DevOps-фундамент                      | ✅ завершён | 2026-12-26 | GitHub-репозиторий, CI `build.yml` (кнопка Run workflow + релизы), Go Hub скелет, Flutter-клиент (Android/Windows/Web/Linux), guard CLI. Сборки зелёные в CI (run 1: hub/android/windows/web/tests; guards исправлены в run 2)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| M1   | Ядро Go Hub и агрегация метаданных                    | ✅ завершён | 2026-12-28 | Готово: manifest loader (local+remote, hot reload + SQLite namespace), split-tunnel транспорт, HealthChecker+circuit breaker, scoring, release parser, каталог (TMDB, Kinopoisk, Trakt, Shikimori, TMDB Asia — дорамы, MyDramaList, TVMaze, Jikan, AniLibria, Kitsu, AniList, YTS, Dailymotion, TMDB kids, детские YTS/Kitsu, AI RSS/Atom/JSON-фиды + oEmbed, media_feeds concerts/clips, xref-таблица ID, strict Kids allowlist, TTL-кэш in-memory + персистентный SQLite, прогрев витрин), эндпоинты `/health`, `/sources/manifest`, `/catalog/home`, `/catalog/search`, `/streams/resolve` (валидация, изоляция Vault-трекеров), Vault 18+ (`/vault/adult/catalog`, Eporner tube-адаптер). Остаток: live-проверки источников, заблокированных локальной сетью (нужен VPN/PARSER_PROXY_URL)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| M2   | Мульти-источники и торрент-стриминг                   | ✅ завершён | 2026-12-28 | Готово: Prowlarr/JacRed, скоринг и release parser, `Resolver` (параллельный errgroup 4.5 с, TTL-кэш 5 мин + SQLite, fallback `healthy torrent → HTTP/HLS/DASH → low-seed`), TorrServer MatriX.153 (`POST /torrents` actions + legacy fallback, auto file_index, RAM-профили), адаптеры Kodik/Rezka/Collaps/Alloha (+ key-free `itunes_preview`) с токенами через env и адресами из манифеста; unit-тесты и живые интеграционные проверки (нативные TorrServer/Prowlarr/JacRed, live Kodik/Collaps/Alloha search). Ограничения: Rezka геоблокирован с машины разработки (нужен VPN), Alloha direct требует `ALLOHA_SECRET_TOKEN` владельца                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| M3   | IPTV, AI-субтитры, 18+ Vault                          | ✅ завершён | 2026-12-29 | Готово: `internal/iptv` (M3U/M3U Plus, слияние/дедупликация, пул зеркал, TTL-кэш, XMLTV EPG gzip + SQLite-кэш, catch-up/timeshift-метаданные, `/iptv/channels`, реальные AI-фиды и `iptv_backup_general` — Q4 закрыт), AI RSS/Atom/JSON-фиды + oEmbed, Vault API (`/vault/adult/catalog` + `X-Vault-Token`, Eporner tube, изоляция), **RU-локализация (P8b):** встроенный переводчик Bergamot (WASM/wazero, en→ru) + опциональный LLM с fallback, субтитры SRT/VTT/ASS + OpenSubtitles v3, Piper 1.9.2 external + голоса HuggingFace (4 голоса), cue-стриминг (`voice.cues.json` + клипы + виртуальный WAV Range), параллельные job'ы и TTS-воркеры, API `/subtitles/*` и `/localization/*`, Flutter-экран «RU-локализация» и cue-плеер (Drift v3), Internet Archive (142 тыс. фильмов, прямые MP4).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| M4   | Flutter-клиент: каркас и состояние                    | ✅ завершён | 2026-12-28 | Готово: LayoutDetector, адаптивная оболочка (Mobile/Desktop/TV), тема с focus/hover-токенами, настройки (обновления + VPN + RU-локализация + аккаунт + профили/PIN), **Hub API-клиент и каталог:** модели `MediaCard`/`StreamOption`/`TorrentStreamResult`/`SkipMarkers`, `OmniHubClient` (Bearer, ошибки, таймауты, `introMarkers`), `CatalogController` (профиль standard/kids, категории, витрины, поиск, сезон/серия, резолв потоков, TorrServer, признак отсутствия RU-локализации), `HomeScreen` с полками/поиском/шторкой карточки/потоками/онбордингом Hub, RU-локализация с предзаполнением из карточки; **Drift-БД** (`app_database.dart`, schema v2 + миграция v1→v2, `LibraryRepository`: история, закладки, настройки, загрузки, кэш локализации; тесты in-memory и миграции; Web-открытие через `sqlite3.wasm`+`drift_worker.js`); **синхронизация Drift↔PocketBase** (LWW-снимок зеркалится в Drift, прогресс из облака материализуется в историю); **D-Pad/клавиатура:** `FocusTraversalGroup`, видимый фокус, Ctrl+K → поиск, hotkeys плеера, тесты.                                                                                                                                                                                                                                        |
| M5   | Плеер, офлайн, IPTV-витрина                           | ✅ завершён | 2026-12-28 | Готово: **плеер** `features/player/*` — media_kit 1.2.6/libmpv (web: HTML video), `PlaybackBackend` + `MediaKitBackend`, `PlayerController` (failover источников с сохранением позиции, авто-возврат следующих серий за 15 с, пропуск интро/титров по `GET /intro/markers` TheIntroDB + главам MKV, HUD `cache_stats` TorrServer на паузе, выбор аудио/субтитров, скорость, громкость, сохранение прогресса/дорожек в Drift, восстановление позиции), **RU-локализация в плеере** (автозапуск для потоков без RU, WebVTT из SRT/ASS, WAV-озвучка вторым движком с ducking 35 %, синхронизация seek/pause/rate/дрейфа, кэш артефактов в Drift, деградация `both`→субтитры/ошибка в `voice`), `PlayerScreen` (тач-жесты яркость/громкость/±10 с, двойной тап, PiP-кнопки нет, оверлей с D-Pad/хоткеями Space/Esc/стрелки/M/F, шторки источников/дорожек/скорости/RU); **офлайн-загрузки** `features/downloads/*` (Drift-очередь, Range-докачка, HLS→`.ts`, пауза/продолжение после рестарта, выбор папки на Desktop через file_selector, sandbox на Mobile, честный отказ на TV/Web, экран загрузок); **IPTV** `features/iptv/*` (клиент `/iptv/channels`, группы/поиск, список каналов с текущей/следующей передачей, EPG-сетка 8 ч с маркером «сейчас», catch-up по шаблону, failover зеркал, виджет-тесты). |
| M6   | Профили, безопасность, релизная сборка                | ✅ завершён | 2026-12-28 | Готово: **профили** `ProfileController` (стандартный/детский, PIN 4–6 цифр — соль+SHA-256 в `flutter_secure_storage`, без PIN детский не включить; выход только по PIN или биометрии `local_auth` с PIN-fallback; Kids UI упрощён и скрывает RU/IPTV/Vault/настройки, серверный `profile_type=kids`); **Vault 18+** `features/vault/*` (скрытая активация 5 нажатий по заголовку в стандартном профиле, PIN/биометрия → `X-Vault-Token` в secure storage, RAM-only каталог и постеры без дискового кэша, очистка при сворачивании/закрытии/перед плеером, изоляция от Drift/SharedPreferences/PocketBase); **CI/CD** собирает Android Mobile/TV APK, Windows x64, Web/PWA и Docker Hub; релизный процесс и guard `all` 7/7; финальный аудит — `PROGRESS.md` (локально Windows-сборка BLOCKED: Developer Mode/symlink; Docker BLOCKED: не установлен).                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| M7   | Встроенный VPN (движок) и канал обновлений            | ✅ завершён | 2026-12-29 | M7.1 Android libbox (arm64-v8a) + `OmniVpnService`/`VpnBridge`; M7.2 профиль в `flutter_secure_storage`; M7.3 Windows/Linux sidecar `sing-box run` + loopback mixed + системный прокси (Windows WinINET registry, Linux gsettings), recovery после аварии, честный `unsupported` без движка, Web — `unsupported`; M7.4 проверка связности Hub (`/api/v1/health`), LAN-подсказка, анализ DNS-утечек; M7.5 каналы обновлений beta/stable, Ed25519-подпись манифеста (CI + клиент, живой build 28 проверен), установка APK поверх предыдущей сборки на эмуляторе `lansync36` (build 27→28, versionCode 27→28, запуск ОК); **M7.6 генератор профилей NahemVPN:** WARP+AmneziaWG, Cloudflare VLESS Worker, PAC, актуальный sing-box 1.15 JSON, экран и 59 тестов (живая WARP-регистрация и физическое arm64-устройство — BLOCKED внешней сетью/устройством). Биометрия (`local_auth`) для Kids/Vault с PIN-fallback реализована после M7 (финальный шаг, см. журнал).                                                                                                                                                                                                                                                                                                                                             |

## Журнал

### 2027-01-02 — волна 14: выполнен мастер-план `docs/12_MASTER_PLAN.md` (манифест 1.6.0, доноры D1–D10, фичи, платформы)

- **§1.1 Синхронизация realtime (PocketBase):** пакет `features/account/sync/` — `RealtimeSyncEngine` (SSE
  `GET /api/realtime?topic=omnicinema_sync`, Authorization, переподключение с экспоненциальным backoff 1→30 с),
  `SyncDelta`/`SyncDeltaOps` (дельты `updated > cursor`, LWW-слияние), `SyncOutbox` (офлайн-очередь в
  `SharedPreferences`, dedupe по `updated_at`, single-flight `drain`), `PocketBaseClient.watchState/fetchState/
pullChanges/upsertState`. `AccountController`: `setRealtimeEnabled`, `startRealtime/stopRealtime`, `schedulePush`
  (дебаунс 800 мс), `retryOutbox`, зеркалирование в Drift; `AccountCard` показывает статус
  «Синхронизация в реальном времени: …». Переключатель в настройках сразу применяется к контроллеру
  (`_PlaybackToggleCard.onChanged`). Тесты: `account_realtime_sync_test.dart` (16) + `account_sync_test.dart` (4).
- **§1.2 Vault отдельная БД + серверный Kids-scope:** клиент — `data/vault_database.dart` (Drift `VaultEntries`,
  `schemaVersion 1`), `EncryptedVaultStore` (файл `vault_separate.db`, AES-256-GCM `cryptography`, ключ 32 байта в
  `flutter_secure_storage`, AAD=id, fail-closed на неверном ключе, лимит 512 КБ на постер/200 записей, `wipe()` при
  блокировке/выходе/`dispose`), Web — `MemoryVaultStore`; `VaultController` кэширует каталог/постеры в зашифрованном
  store. Hub — пакет `internal/profiles` (`SessionManager`: HMAC-SHA256, TTL 12 ч, `Issue/Verify`, ошибки
  `ErrInvalidToken/ErrExpiredToken/ErrDisabled/ErrInvalidScope`), `POST /api/v1/profiles/session`, middleware
  `X-Omni-Profile`, `effectiveProfile` для catalog home/search/similar/seasons/videos/people/schedule и streams
  resolve (kids-scope → принудительный kids-фильтр, `profile_type=standard` → 403; без заголовка поведение прежнее;
  Vault-контракт не изменён). Клиент: `ProfileController.ensureHubScopeToken/clearHubScopeToken`,
  `OmniHubClient.setProfileToken/createProfileSession`, выдача/обновление токена в `main.dart` при смене профиля и
  настроек Hub. Тесты: `vault_separate_db_test` (5), `vault_isolation_test` (3), `profiles_scope_test` (6),
  Hub `profiles` (7) + `api/profile_scope_test` (10).
- **§1.3 AceStream:** `internal/iptv/acestream.go` (валидация content_id, `POST /ace/start|stop`, join с
  `hls_prefix`, SSRF — локальные адреса только при совпадении origin с endpoint, `ErrAceStreamUnavailable/
InvalidID`), `Channel.AceStreamID/HasAceStream`, M3U `acestream://`, маршрут `POST /api/v1/iptv/acestream/start`
  (+ тесты), клиент `IptvController.startAceStream`, фолбэк в IPTV/мультиэкране («AceStream недоступен…»). Живой
  движок — BLOCKED (нет сервиса), `enabled:false` в манифесте.
- **§1.4 Speed monitor (FR-TOR-03):** `NetworkSpeedMonitor` (порог/гистерезис/восстановление, тесты), в
  `PlayerController` сэмплы из реального `TorrentCacheStats.downloadSpeed` (каждые 5 с), баннер
  `slow-network-banner` «Сеть медленная (≈ N Кбит/с) — переключить на HLS 1080p?» (`slow-network-switch/dismiss`,
  D-Pad), настройки «Мониторинг скорости сети», порог 256..20000 Кбит/с, «Автопереключение на HLS» (один
  автопереход с сохранением позиции). Тесты `network_monitor_test.dart` (6), плюс в `player_controller_features_test`.
- **§1.5 VPN kill-switch:** Android `OmniVpnService` при `onRevoke`/ошибке sing-box/`serviceStop` поднимает
  black-hole TUN (`10.255.255.1/32`, `fd00:255:255::1/128`, маршруты `0.0.0.0/0` + `::/0`, без DNS), состояние
  `blocked` и текст «VPN отключён — сеть заблокирована до переподключения», foreground-уведомление; `VpnBridge`
  `getKillSwitch/setKillSwitch` (`vpn_kill_switch`, default true); Dart `VpnKillSwitchPlatform`, `VpnState.blocked`,
  `VpnController.loadKillSwitch/setKillSwitch/killSwitchSupported`, настройка «Kill-switch VPN» применяется сразу;
  Desktop — честный `unsupported` (системный прокси очищается). Тесты `vpn_kill_switch_test.dart` (17), VPN-набор
  40/40; полная Kotlin-компиляция `:app:compileDebugKotlin` — BUILD SUCCESSFUL. Ручной QA на телефоне не выполнялся.
- **§1.6 Windows installer + §1.7 платформы:** `apps/client/windows/installer/omnicinema.iss` (Inno Setup:
  `OmniCinemaSetup-<version>.exe`, ярлык Пуск, задачи рабочий стол/автозапуск, ассоциация `omnicinema://`,
  деинсталлятор), CI-шаг в job `windows`; генератор манифеста ищет `OmniCinemaSetup-*.exe` → ассет
  `windows_installer` (и `linux` tar.gz), апдейтер на Windows предпочитает установщик (silent-флаги
  `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /CLOSEAPPLICATIONS /SP-`), fallback на zip/`apply-update.ps1`.
  Новый job `linux` (Flutter Linux + Go Hub + TorrServer-linux-amd64 sha256 `4F05E0A7…` + pocketbase
  `0E1F6091…` → `OmniCinema-linux-x64.tar.gz`), Tizen `.wgt`/webOS `.ipk` в job `web` через
  `scripts/package_tv_pwa.sh` (bash -n OK), инструкция `docs/13_TV_PWA_TIZEN_WEBOS.md`; macOS/iOS исключены из
  поставки, PRD/README синхронизированы. Тесты апдейтера: `update_windows_installer_test.dart`,
  `update_manifest_script_test.dart`, существующий `update_service_test.dart` — 65 PASS.
- **§1.8/§1.9 Документация и решения:** обновлены `docs/01` (FR-статусы, платформы), `docs/02` (единый
  `media_kit`/libmpv; realtime/outbox; Vault отдельная БД + `X-Omni-Profile`), `docs/03` (§ «Манифест 1.6.0»),
  `docs/04` (Vault/Kids), `docs/05` (shelves → `warmShelves`, M4.4 путь), `docs/08` (installer/Linux/WebOS/
  kill-switch), `docs/09` (новые провайдеры субтитров), `docs/10` (закрыто/остатки), `docs/11` (§14 атрибуция),
  `docs/12` (статус), `docs/13`, `README.md`, `AGENTS.md`, `docs/AGENTS-MEMORY.md`.
- **§2 Доноры D1–D10:** D1 Filmix (`balancers/filmix.go`, декодер `#2`, mobile API + сессия сайта, `enabled:false`
  до аккаунта), D2 прямые RU-трекеры (`torrents/direct_*.go`: rutor, megapeer, selezen, aniliberty, anidub, anistar,
  anifilm; live 7/7 PASS с VPN), D3 AnimeGarden (`torrents/animegarden.go`), D4 bitmagnet
  (`torrents/bitmagnet.go` + сервисы `bitmagnet`/`bitmagnet_postgres` в `docker-compose.yml`, live BLOCKED без
  Docker), D5 Redheadsound (`balancers/rhs.go`, RU-IP BLOCKED, geo-заглушка обрабатывается), D6 AniSkip+SponsorBlock
  (`intro/{aniskip,sponsorblock,breaker}.go`, live AniSkip `mal=21 ep=1` op/ed и SponsorBlock `aqz-KE-bpKq` outro
  PASS), D7 субтитры (`subtitles/{subf2m,fansubs,subvault,bsplayer,ranking,convert,zip}.go`, live subf2m/Subvault/
  BSPlayer PASS; fansubs поиск PASS, скачивание — RAR v4 → выключен), D8 Anitomy-парсер (`release/release.go`:
  Resolution/Fansub/Group/CRC32/Source/Audio/Container/Batch/EpisodeRange*/Version/Uncensored/Complete/End, 60+
  кейсов + FuzzParse), D9 HDR/dual subs/audio device/MediaSession (`hdr_properties.dart`, `media_session.dart`,
  `MainActivity.kt`), D10 Xtream/Stalker/EPG-алиасы и поиск (`iptv/{xtream,stalker,epg_aliases}.go`).
- **§3 Источники — манифест 1.6.0:** `bt4g_public`, `eztv_public`, `animegarden_public`, `direct_*` (7),
  `animevost_adapter`+`animevost`, `wikimedia_adapter`+`wikimedia`, `nasa_adapter`+`nasa`, `vimeo_adapter`+`vimeo`,
  `anime365`, `filmix_adapter` (выкл.), `rhs_adapter`, `subf2m`/`subvault`/`bsplayer` (+`fansubs` выкл.),
  `intro_markers.aniskip/sponsorblock`, `epg_xmltv_urls` + epgshare01 (UK1/PL1/DE1), `iptv_lang_rus`,
  `acestream_engine` (выкл., `hls_prefix`, `timeout_ms`). Allowlist Go (`manifest.go`) и Rust (`oc-guard/manifest.rs`)
  расширены (типы провайдеров/агрегаторов/субтитров, `direct_*`, env `FILMIX_USER/FILMIX_PASS/XTREAM_*/STALKER_MAC`,
  AniSkip/SponsorBlock, Xtream/Stalker, AceStream). Копии манифеста синхронизированы (`cmp`). Live-проверки:
  BT4G/EZTV/AnimeGarden, AnimeVost (MP4 206), Wikimedia, NASA, Vimeo (HLS), Anime365, прямые трекеры 7/7, subf2m/
  Subvault/BSPlayer, AniSkip/SponsorBlock, Filmix mobile API (без аккаунта), geo-заглушка RHS.
- **§4 Фичи:** hero-трейлер на главной (`ui/hero_trailer.dart`, `/catalog/videos` → `youtube:<key>` resolve через
  Hub, muted loop; на ТВ/`lowPower` жёстко выключен; настройка «Фон-трейлер на главной»), фильтры потоков
  (4K/1080p/HDR-DV/сиды/RU-озвучка, D-Pad, счётчик, пустое состояние), `Preferences` (+10 полей: realtime sync,
  kill-switch, hero-трейлер, HDR/тонемаппинг, dual subs, аудио-устройство, speed monitor, порог скорости,
  автопереключение, категории SponsorBlock) с контролами в настройках, резервная копия настроек/профилей JSON
  (`backup_service.dart` + карточка экспорт/импорт), плеер: HDR/тонемаппинг (`tone-mapping bt.2390`,
  `target-colorspace-hint`, `deband`), вторые субтитры (`secondary-sid`), выбор аудио-устройства
  (`audio-device-list`), MediaSession (Android), авто-синхронизация субтитров (сдвиг по корреляции + растяжение
  VTT), авто-скип SponsorBlock-сегментов по категориям с метками «Пропущено: …», EPG-поиск в IPTV, fallback
  AceStream. Тесты: `hero_trailer_test` (17), `stream_filters_test` (8), `network_monitor_test` (6),
  `subtitle_sync_test` (15), `player_controller_features_test` (20), `hdr_properties_test` +
  `player_engine_features_test` (23), `backup_service_test` (10), `playback_preferences_new_fields_test` (10),
  `settings_wave_new_controls_test` (9), `iptv_program_search_test` (10), `iptv_ace_fallback_test` (9),
  `hub_client_intro_test` (10).
- **IPTV EPG-ускорение (найдено live-smoke):** `fetchEPG` теперь скачивает до 6 XMLTV-источников параллельно (20 с
  на источник, общий контекст), `Channels` стартует EPG параллельно с плейлистами, `/iptv/channels` ждёт до 30 с
  (клиент до 35 с), кэш EPG в SQLite сжат gzip (325k программ ≈ в 10 раз меньше) с обратной совместимостью
  (старый JSON и bare-map декодируются); EPG-индекс: 290 каналов с программами в live-прогоне вместо 0.
- **Live-smoke Hub (манифест 1.6.0, локальный процесс :18097, 2027-01-02):** `/health` 200 — 43 провайдера,
  зарегистрированы `bt4g_public`, `eztv_public`, `animegarden_public`, `direct_rutor/anifilm/...`,
  `balancer:animevost_adapter/wikimedia/nasa/vimeo/rhs`; `/sources/manifest` → 1.6.0; `/intro/markers` (AniSkip
  `mal=21 ep=1` + SponsorBlock) → `provider=aniskip`, intro/credits + `segments`; `/profiles/session` (kids) →
  токен 111 симв., `profile_type=standard` с `X-Omni-Profile` → **403**, kids-поиск 200 (0 карточек 18+);
  `/catalog/search?q=matrix&profile_type=standard` → 182 карточки за 4.8 с; `/subtitles/search` → 80 кандидатов
  (`opensubtitles_v3`, `subf2m`) за 3.5 с; `/iptv/acestream/start` → **503** «AceStream недоступен: движок не
  запущен или не отвечает»; `/iptv/channels` → 7996 каналов (включая `iptv_lang_rus`), EPG у 145–290 каналов;
  `/iptv/programs/search` (UTF-8: «Fix Price», «Женский взгляд») → по 5 результатов, 0.4–0.5 с.
- **Проверки волны 14:** Go — `gofmt -l .` пусто, `go vet ./...` PASS, `go test -count=1 ./...` **56 пакетов PASS**
  (0 FAIL), `-race` по новым/изменённым пакетам PASS (после увеличения happy-path таймаутов `internal/intro` в
  тестах до 5 с — под `-race` на загруженной машине 1 с был флейки); Flutter — `dart format` 273 файла (0
  изменений), `flutter analyze --no-pub` 0 issues, `flutter test --no-pub --concurrency=1` **856 тестов PASS**;
  `node scripts/oc-guard.mjs all` — 7/7 (исправлены тестовые фикстуры: `XXX` в `bitmagnet_test.go`, короткие
  тестовые токены/пароли в 4 тестах); `cargo test` oc-guard 8 PASS; `prettier --check` OK; `cmp` манифестов OK;
  `bash -n scripts/package_tv_pwa.sh` OK; YAML workflow/compose валиден (js-yaml); Kotlin
  `:app:compileDebugKotlin` BUILD SUCCESSFUL.

### 2027-01-02 — волна 13: QA на реальном ТВ, мастер-план, исследование доноров и источников (`docs/12_MASTER_PLAN.md`)

- **ТВ DEXP H32F8100Q снова онлайн (`192.168.0.2:5555`, Android 9, armeabi-v7a, 1280×720).** Собран и установлен
  обновлением поверх CI-сборки 1071 (та же release-подпись, versionCode 3000, `0.4.4-qa`): TV split APK 94 МБ с
  20 `OMNI_*`-дефайнами из `.env`; для сборки пересобраны `libomnicinema_hub.so` armeabi-v7a (NDK 28.2,
  `armv7a-linux-androideabi29-clang`, 84,6 МБ — новый код worker-Rezka/partial) и скачан `libtorrserver.so` arm7
  (SHA-256 `15f139fe…`). После установки: каталог 347 тайтлов / 18 витрин (embedded Hub+TorrServer работают),
  PSS в покое **66 018 КБ** против **85 764 КБ** у сборки 1071 (−23 %).
- **QA на устройстве (пульт/D-pad, скриншоты):** главная — фокус на «Смотреть», UP×6 → «Поиск…», OK → экран
  «Поиск» с обновлённой подсказкой; OK на поле открывает `TvKeyboardPanel` (АБВ-раскладка, фокус на «й», ряды и
  «Пробел/Стереть/Очистить/Найти/Закрыть» влезают в 720p без скролла); D-pad-навигация по клавишам и ввод
  символов работают (в поле появились «й», «мптоино», фокус-ринг переходит по клавишам); аппаратная клавиатура
  (`input text matrix`) дописывает символы → дебаунс-поиск: «Люди» + «Результаты поиска: 127»; поиск `inception`
  → «Начало (2010)» первым результатом, D-pad DOWN/OK открывает детальный экран (постер/метаданные/кнопки).
- **Найден и исправлен реальный ТВ-баг:** системный BACK сразу после закрытия ТВ-клавиатуры мог выйти с экрана
  поиска с заполненным полем (на ТВ нет IME-события, `PopScope.canPop` оставался вычисленным до post-frame
  восстановления фокуса). Фикс `search_screen.dart`: `_shouldInterceptSystemBack` сначала проверяет непустой
  текст (всегда очищает), `_closeTvKeyboard` делает `setState` после восстановления фокуса; регрессионный
  тест «BACK сразу после закрытия клавиатуры очищает запрос, не выходя с экрана» в `search_dpad_tv_test.dart`.
  Пересобранный APK с фиксом установлен (`versionName 0.4.4-qa` установлена).
- **Ограничение QA:** ТВ одновременно использовался другим процессом на машине (в logcat — adb-команды uid 2000:
  `D:/TV/audit` с HOME/MENU/uiautomator и запуском сторонних приложений HDRezka/TV Bro), из-за чего часть
  шагов (экран с группировкой потоков и Rezka-карточка на самом ТВ, воспроизведение, повторная проверка фикса
  BACK на устройстве) прерывалась. Не проверено на устройстве: группировка потоков/Rezka на экране ТВ (покрыто
  6 widget-тестами + live Hub-проверкой и телефоном), playback Rezka на ТВ (worker с ТВ отвечает 200, CDN — см.
  риски IP-привязки). Остаток зафиксирован для следующего окна доступа к ТВ.
- **Исследования (GitHub/интернет, 3 отчёта 2027-01-02):**
  - _Остатки плана:_ realtime-синхронизация PocketBase (сейчас REST-снимок) и «отдельная БД» Vault + серверный
    Kids-scope (PRD требует, код доверяет `profile_type`), AceStream (только поле в манифесте), мониторинг
    скорости сети Mobile (FR-TOR-03), VPN kill-switch (M7), Windows installer (M6.4), Linux/macOS/iOS/Tizen/WebOS
    вне фактической матрицы сборки, устаревшие места docs/03 (REZKA_COOKIE), docs/11 (TorrServer/PocketBase),
    docs/05 (`internal/shelves`). TODO/FIXME/заглушек в коде нет (кроме шаблонов Flutter-плагинов).
  - _Доноры (копирование разрешено):_ новые кандидаты — `n0madic/go-filmix` (MIT, декодер `#2`), `trinity-aml/jacred-go`
    (GPL-3.0, Go-парсеры ~25 RU-трекеров: rutracker/rutor/kinozal/nnmclub/megapeer/toloka/lostfilm/aniliberty…),
    `yjl9903/AnimeGarden` (API live 200), `bitmagnet-io/bitmagnet` (MIT, DHT), `lampac-nextgen` Redheadsound
    (AGPL-3.0, RU-IP), `aniskip/aniskip-api` (live 200) + `SponsorBlock` (live 200), `LavX/bazarr-provider-catalog`
    (fansubs/Subvault/BSPlayer), `asticode/go-astisub` (MIT), `erengy/anitomy`, `mpv-android`/`SmartTube` (HDR,
    MediaSession, dual subs), `4gray/iptvnator` (Xtream/Stalker), `anacrolix/torrent`, `bucky` (ASR) и др.
  - _Источники (live-пробы):_ рабочие кандидаты — `animevost` (JSON+MP4 206, RU-озвучка), `subf2m` (RU-субтитры ZIP),
    `epgshare01` (UK1/PL1 XMLTV gzip), `bt4g_public` (RSS magnet, кириллица), `wikimedia` (Commons HLS),
    `nasa` (MP4 public domain), `vimeo_staff_picks` (RSS+config HLS), `anime365` (metadata), `eztv_public` (JSON),
    `iptv_lang_rus` (+555 каналов); BLOCKED/FAIL — BitSearch/SolidTorrents/TorrentGalaxy/AniDex/Zooqle, Rutracker (CF),
    Sibnet/AnimeJoy (timeout с EU-выхода), Filmix API (нужен токен), Vibix (партнёрский API), SubDL/OpenSubtitles.com
    (нужны ключи), TVDB/Fanart/AnimeSchedule (401), Dzen (SSO) и др.
- **Создан полный план `docs/12_MASTER_PLAN.md`** (345 строк): §1 остатки плана проекта с DoD, §2 интеграция доноров
  (ТОП-10 + резерв, лицензии/атрибуция), §3 расширение источников (P1–P2, P3, BLOCKED), §4 фичи, §5 качество/CI,
  §6 дорожная карта волн 13–16, §7 матрица трассировки, §8 решения владельца. Добавлен §13 в
  `docs/11_OPEN_SOURCE_DONORS.md` (новые доноры, лицензии, live-проверки API), ссылки в `AGENTS.md` и
  `docs/10_BACKLOG.md`.
- **Проверки:** `flutter analyze --no-pub` — 0 issues; `dart format` — 0 изменений; `flutter test --no-pub
--concurrency=1` — 636 тестов PASS (включая новый регрессионный тест BACK); `prettier --check` — OK;
  `node scripts/oc-guard.mjs all` — 7/7; Go-код не менялся (50/50 пакетов из волны 12).

### 2027-01-02 — волна 12: Rezka через community-прокси, компактная выдача потоков, ТВ-клавиатура, ТВ-рендер-экономия (манифест 1.5.3)

- **Rezka — бесплатный путь без Premium (манифест 1.5.3):** прямой сайт требует HDrezka Premium (бесплатный аккаунт
  получает превью ~60 с / редирект на `/premium/`); по GitHub/интернет-поиску найден community-прокси AhueRezka
  (`https://rezka.metrpiva.com` по Kinopoisk id + `https://kp.metrpiva.com/search?q=`, обязателен
  `Referer: https://metrpiva.com/`). Манифест (обе копии, SHA-256 `a9e2ee9e0c932993`): `rezka_adapter` получил
  `worker_base_url`, `worker_kp_base_url`, `worker_referer` (+ опциональные `worker_mirrors`/`worker_kp_mirrors`);
  `manifest.HTTPBalancer`/валидация расширены и покрыты тестами. Адаптер (`balancers/rezka.go`): worker-путь первым
  (фильм `/movie-stream`, сериал `/episodes`+`/episode-stream`), из `stream` берутся реальные 360p–1080p
  (premium-метки `1080p Ultra`/`2K`/`4K` отбрасываются), `play_url` — HLS-вариант (прогрессивный MP4 на CDN прокси
  отвечает 404), остальные URL в `fallback_urls`; KP id из `kp_id` запроса или поиском по названию/году; озвучки
  перебираются последовательно до 4 (upstream периодически отдаёт `STREAM_FETCH_FAIL` на отдельную дорожку и не
  терпит параллельных запросов по одному тайтлу), приоритет: `preferred_studio` → `defaultTranslator` → остальные;
  при ошибке прокси (не таймауте) — прямой путь сайта с прежним `ErrNoMatch` про Premium. Кэш адаптера:
  `/info`,`/episodes`,`/search` — 30 мин, стримы — 5 мин, готовые опции — 10 мин; цепочка идёт в фоне
  (`context.Background` + 40 с, singleflight) и переживает дедлайн резолвера 4.5 с.
- **Resolver и клиент — дозагрузка частичных результатов:** `Resolver.ResolveDetailed` помечает таймаутнувшие
  балансеры, кэширует частичный результат (30 с) с их списком и не считает общий дедлайн сбоем health (circuit
  breaker не открывается); повторный запрос после паузы 1.5 с переспрашивает только pending-балансеры (бюджет 2 с)
  и вливает их опции в кэш (общий список реранжируется/дедуплицируется, лимит 60). API отдаёт заголовок
  `X-Omni-Partial: 1` (задокументирован в `openapi.yaml`). Flutter: `OmniHubClient.resolveStreamsResult` читает
  заголовок, `CatalogController` хранит `streamsPartial`, автоматически делает до 3 тихих top-up запросов с шагом
  2.5 с (только пока открыт экран тайтла, без `resolving`-спиннера и без перестройки списка при неизменных опциях,
  отмена при `closeCard`/смене Hub/начале воспроизведения); секция потоков показывает подсказку
  `detail-streams-topup` «Догружаем медленные источники…».
- **Компактная выдача потоков (R9):** `MediaDetailStreamsSection` группирует опции по
  `provider+voiceStudio+title`, внутри группы — чипы качества (`stream-quality-<g>-<quality>`, сортировка
  4K→1440p→1080p→720p→SD, дубли сворачиваются) и D-Pad ←/→ с сохранением фокуса; ключи
  `stream-play/download/copy-<idx>` указывают на выбранный вариант в исходном списке; одно-вариантная группа
  выглядит как раньше; фильтры/состояния/`detail-streams-*` сохранены. Новые тесты `streams_section_test.dart` (6).
- **ТВ-клавиатура поиска (R7):** новый `ui/tv_keyboard.dart` (`TvKeyboardPanel`: раскладки АБВ/ABC/123, «Стереть»,
  «Очистить», «Найти», «Закрыть», стартовый фокус, видимый focus-ring, клавиши ≥44 px, без скролла на 1280×720);
  `SearchScreen` в ТВ-режиме (`tvHints ?? AppConfig.isTvVariant`) держит поле `readOnly` (IME не вызывается), OK/тап
  открывает панель, Back/Escape закрывает с сохранением текста, аппаратная клавиатура (печатные символы,
  Backspace, Enter) продолжает работать, подсказка обновлена (`OK — клавиатура · Вниз — к результатам · Назад —
очистить/к поиску`). Тесты `tv_keyboard_test.dart` (новый) + `search_dpad_tv_test.dart` (обновлён).
- **ТВ-рендер-экономия:** `OmniTheme.lowPower` (`AppConfig.isTvVariant`, override для тестов): `OmniAmbientBackground`
  рисует только базовый градиент; `OmniGlassPanel` — плоский Container без sheen/CustomPaint/теней;
  `glassDecoration`/`focusGlow`/кнопочные градиенты без `BoxShadow`; `PosterArtwork`/`CardSourceBadge`/`_RankBadge`/
  `MediaPosterCard` без теней и focus-glow, `MediaPosterCard` на экономии — мгновенный `Transform.scale` +
  `RepaintBoundary` вместо `AnimatedScale`, `AnimatedOpacity` постера и `AnimatedContainer` (ring, карточки
  библиотеки/коллекций) — `Duration.zero`; статичный фон/скелетоны и ТВ-hero из волны 5 сохранены. 4 новых теста в
  `tv_performance_test.dart`.
- **Проверки:** `go test -p 1 -count=1 ./...` — 50 пакетов PASS; `go test -race` по `internal/{balancers,streams,api,manifest}`
  PASS; `go vet`/`gofmt` чисто; `flutter analyze --no-pub` — 0 issues; `flutter test --no-pub --concurrency=1` —
  635 тестов PASS; `node scripts/oc-guard.mjs all` — 7/7 PASS; `prettier --check` PASS; `cmp` манифестов OK.
  Живые проверки: `TestLiveRezkaWorker` — «Начало» (4 опции, 1080p HLS) и «Игра престолов» S01E01 (4 опции);
  локальный Hub (порт 18096) `POST /streams/resolve` («Начало»): первый ответ 4.50 с, `X-Omni-Partial: 1`,
  33 опции, 4 Rezka (1080p/720p/SD×2 HLS, `has_ru_subs=true`); повторные запросы 2.0 с с тем же набором (Rezka из
  кэша). Ограничения: CDN-токены привязаны к IP запросившего (встроенный Hub — тот же IP; датацентр-VPN на ПК
  получает 404 от CDN); upstream прокси периодически (rate limit/тайтл) отдаёт `STREAM_FETCH_FAIL` — «Матрица»
  KP 301 в момент проверки не отдавалась, «Начало»/«Игра престолов» работали; ТВ DEXP офлайн (re-profile невозможен).
  `.env` и GitHub Secret `REZKA_LOGIN` переключены на свежий аккаунт `michaelg.eburt.u.z@gmail.com` (пароль без
  изменений; вход `{"success":true}`).
- **Остаточные внешние ограничения:** без изменений (Docker локально, физическое arm64-устройство, ключи
  владельца, ТВ офлайн, волатильность community-прокси Rezka).

### 2027-01-02 — Rezka с аккаунтом (Premium-лок сайта) и YouTube через VISIONOS/InnerTube (манифест 1.5.2)

- **Rezka — аккаунт зарегистрирован:** форма `/registration/` (шаг 1 email+пароль+правила, шаг 2 письмо с
  6-значным кодом через emailnator Gmail, шаг 3 `verify_code` + `rules=1`) → аккаунт
  (uid 3364612; логин/пароль — только `.env`/GitHub Secrets), `POST /ajax/login/` с этим аккаунтом работает (`success:true`),
  cookie-jar держит `dle_user_id`/`dle_password`. Креды: `.env` (`REZKA_LOGIN`/`REZKA_PASSWORD`), GitHub Secrets
  `REZKA_LOGIN`/`REZKA_PASSWORD`; в `.env` очищен мёртвый `PARSER_PROXY_URL` (VPN TUN включён).
- **Ограничение сайта — HDrezka Premium:** бесплатный аккаунт видит на премиум-тайтле оверлей `#b-post__prem_holder`
  («Перейти на Premium и смотреть»), сериалы редиректят на `/premium/` (`<title>HDrezka Premium…`), а
  `POST /ajax/get_cdn_series/` (`get_movie`/`get_stream`) отвечает `success:true` с одинаковым ~60-секундным
  фрагментом (7 949 309 байт, HLS ≈ 11 сегментов; проверено на «Матрице», «Игре престолов» и 10 тайтлах каталога).
  `/payments/`: 25 €/6 мес., 45 €/год, пробного периода нет.
- **Rezka adapter:** `base_url` манифеста → `https://rezka.fi`, `mirrors = [rezka.ag, rezka-ua.tv, hdrezka.me]`;
  `isRezkaPremiumLocked` (заголовок «HDrezka Premium» или видимый `#b-post__prem_holder`) → `ErrNoMatch` с причиной
  «контент доступен только с подпиской HDrezka Premium» (health не падает); `parseRezkaLinks` сворачивает
  одинаковые URL под разными метками качества в одну опцию с лучшей меткой (ранг метки: разрешение, `2K`→1440,
  `4K`→2160, `Ultra` +100); флаги озвучек `data-camrip/data-ads/data-director` уходят в форму `get_movie`
  (`is_camrip/is_ads/is_director`); `normalizeQuality("2K")` → `1080p`. Тесты: `TestRezkaRepeatedFileKeepsBestQualityLabel`,
  `TestRezkaTranslatorFlagsEchoedInForm`, `TestRezkaPremiumLockDetectionAndNoMatch`, обновлён `TestLiveRezka`
  (movie+series, `NewRezkaWithOptions` с логином; при Premium-локе логирует причину и PASS).
- **Live (VPN, 2027-01-02):** `TestLiveRezka` → «account works, title is Premium-locked» для фильма и сериала;
  локальный Hub (`:18098`) `POST /api/v1/streams/resolve`: «Матрица» (1999) → 16 опций (YTS, VK Video, RuTube,
  YouTube, OK.ru, Internet Archive, Collaps), «Игра престолов» s1e1 → 19 опций (YouTube, Alloha, Collaps, VK Video);
  Rezka-опций нет (Premium-лок), лог: `rezka_adapter` зарегистрирован.
- **YouTube (по мотивам BloodyTube, https://github.com/harshabuddala/bloodytube):** в `youtubeClients` первым —
  `VISIONOS` (guest, Safari-UA, `clientVersion 0.1`), для него `guestVisitorData` (`POST /youtubei/v1/visitor_id`,
  WEB-контекст, кэш 6 ч, сброс и один повтор при HTTP 400); `hlsManifestUrl` даёт master-плейлист до 4K с отдельной
  аудиодорожкой, качество опции — по max `height` adaptive-форматов (`2160` → `4K`); `ANDROID_VR`/`ANDROID`/`IOS`
  остались фолбэками (muxed MP4). Поиск: Piped-инстансы → при отказе всех InnerTube `POST /youtubei/v1/search`
  (WEB, `hl=ru`, `gl=RU`) в `youtube_adapter` и в `providers/youtube` (`parseYouTubeSearchResults`/
  `parseInnerTubeSearch`: videoRenderer → items, shorts по `reelWatchEndpoint` отсеиваются, `lengthText` → секунды).
  Тесты: `TestYouTubeVisionOSGuestHLSAndVisitorCache`, `TestYouTubeVisionOSRetriesFreshVisitorOnRejectedToken`,
  `TestYouTubeInnerTubeSearchFallback` (балансер и провайдер); live `TestLiveYouTube` расширен InnerTube-поиском и
  пробой HLS; живой прогон: Piped 20 id, InnerTube 14 id, `youtube:dQw4w9WgXcQ` → `4K hls`, HLS-цепочка (master →
  вариант 2160p → видеосегмент; audio-плейлист → аудиосегмент) — `200`.
- **Правки по ревью:** `isRezkaPremiumLocked` анализирует весь открывающий тег (порядок атрибутов/кавычки, скрытые
  `display:none`/`visibility:hidden`/`hidden`, `<script>`/комментарии игнорируются); фолбэк на page-config только
  при явно распознанной озвучке по умолчанию; `source_id` `4K` без дубля slug; `VISIONOS`-ретрай только на HTTP
  400, `invalidateVisitorData` compare-and-clear, `guestVisitorData` — single-flight с учётом `ctx` (мьютекс не на
  время сети); InnerTube-поиск вынесен в общий `backend/internal/innertube` (валидный пустой ответ — не ошибка,
  ошибки Piped+InnerTube объединяются `errors.Join`), провайдер `youtube` получает SNI-фронтированный клиент из
  `front_sni` записи `youtube_adapter`; `.gitignore` — `shikimori_token.json`; доки/память уточнены.
- **Проверки:** см. итоговый блок ниже (Go/Flutter/guard/prettier) — прогон после всех правок.

### 2027-01-02 — Shikimori OAuth: скробблинг заработал, автообновление токена, манифест 1.5.1

- **Токены Shikimori:** OAuth-приложение (`client_id f6f9ff07…`, redirect `urn:ietf:wg:oauth:2.0:oob`) авторизовано
  в Chrome; код обменян на `access_token` + `refresh_token` (scope `user_rates comments topics friends`,
  `expires_in` 86400 с), владелец — whoami id 1923246. Токены сохранены в локальный `.env` и GitHub Secrets:
  `SHIKIMORI_TOKEN`, `SHIKIMORI_REFRESH_TOKEN`, `SHIKIMORI_CLIENT_ID`, `SHIKIMORI_CLIENT_SECRET`.
- **Hub (`internal/scrobble/shikimori_auth.go`):** refresh через `POST /oauth/token` (`grant_type=refresh_token`,
  client_secret) — проактивно по `expires_at` и один раз после 401/403; single-flight; ротированная пара атомарно
  пишется в `SHIKIMORI_TOKEN_FILE` (по умолчанию `shikimori_token.json` рядом с `CACHE_DB_PATH`, gitignored), файл
  имеет приоритет над env и переживает рестарт; токены не логируются и не попадают в ошибки. `POST /api/v2/user_rates`
  требует `user_id` (live: 422 без него) — при отсутствии в запросе Hub резолвит его через `GET /api/users/whoami`
  и кэширует. `config.Config` + `main.go` пробрасывают `SHIKIMORI_REFRESH_TOKEN/CLIENT_ID/CLIENT_SECRET/TOKEN_FILE`;
  `docker-compose.yml`, `.env.example`, workflow (android/windows `OMNI_SHIKIMORI_*`) обновлены.
- **Манифест 1.5.1:** `shikimori.one` → `shikimori.io` (308-редирект); `shikimori_base_url` и `base_url` провайдера;
  обе копии манифеста синхронны; `providers/shikimori` default URL; openapi — описания `shikimori_id`/`shikimori_user_id`.
- **Клиент:** `_scrobbleEligible` пропускает карточки `shikimori:<id>` (dorama, без IMDb/TMDB) —
  `_shikimoriIdFromCard > 0`; embedded Hub прокидывает `SHIKIMORI_REFRESH_TOKEN/CLIENT_ID/CLIENT_SECRET`
  из `--dart-define=OMNI_*`.
- **Тесты:** Go `internal/scrobble` — 8 новых тестов (refresh по 401 + запись файла + перезапуск, проактивный
  refresh по `expires_at`, refresh-only конфиг, whoami-резолв и кэш, 401 whoami без refresh, отклонённый refresh
  без утечки секретов, конкурентный refresh single-flight, битый token-файл); `config` — `ShikimoriTokenPath`;
  манифест-тест 1.5.1. Flutter — проба `shikimori:16498` в eligibility-тесте; `flutter analyze` 0;
  `flutter test --no-pub --concurrency=1` — 613/613 PASS.
- **Live (2027-01-02, локальный Hub + shikimori.io):** `/scrobble/status` → `shikimori.configured=true`;
  `POST /scrobble` (stop, episode 3, `shikimori_id 16498`, без `shikimori_user_id`) →
  `{"provider":"shikimori","sent":true}`; в `user_rates` запись `watching/episodes=3` (удалена после проверки);
  сценарий «невалидный access + валидный refresh» → 401 → `POST /oauth/token` 200 → повтор 200 → token-файл
  (64+64 симв., `expires_at` +86400 с), `whoami` новым токеном 200; `.env`/Secrets обновлены ротированной парой.
- **Rezka (2027-01-02, порт `hdrezka-api` в Go + сетевые находки):** разобрана причина 404 CDN: `stream.voidboost.one`
  принимает только «жилые» IP — с RU-IP (92.37.142.8) токены, выданные через `hdrezka.me` AJAX (SNI-фронтинг с decoy
  `www.google.com`, `POST /ajax/get_cdn_series/`, `get_movie` id 981 translator 56), дают `302` →
  `tornado.stream.voidboost.one` → `206 video/mp4` (Range) и `200 #EXTM3U`, т.е. потоки реально играются; с
  датацентр-выходов (DE/NL/PL/Берлин) CDN отдаёт `404` даже на токен, выданный тому же IP (Chrome-плеер —
  `SRC_NOT_SUPPORTED`); все домены Rezka DPI-блокируются с RU-IP (TLS timeout), кроме `hdrezka.sb`; страницы тайтлов
  на всех зеркалах для RU-IP → `301 hdrezka.sb` (login-портал), `rezka.ag` после Anubis — тоже; `hdrzk.org` с
  APK-заголовками — главная/списки/поиск `200`, страницы `403`. В `rezka_adapter` портирована логика hdrezka-api:
  plain `streams` (`[label]url or url`, премиум `<span class="pjs-prem-quality">1080p Ultra…`), `initCDN*Events` с
  `is_fullmode` (JSON по балансу скобок, переводчик по умолчанию из арг. №2, сезон/серия из арг. №3–4),
  `play_url` = прогрессивный `.mp4`, `fallback_urls` = HLS/зеркала, фолбэк на `streams`/`url` страницы при
  сбое/пустом AJAX (только для озвучки по умолчанию), анонимный `favs` = UUID. Манифест: `base_url` rezka_adapter →
  `https://hdrezka.me`, `mirrors = [rezka.ag, rezka-ua.tv]`. Тесты: `TestRezkaHdrezkaMePageConfigFallbackAndPlainStreams`,
  `TestRezkaPageConfigFallbackOnlyForDefaultTranslator`, `TestRezkaSeriesInitArgsEpisodeAndPlainAjaxStreams`,
  `TestRezkaParseInitCallAndPlainLinkParsing` (+ существующие). Проверки: `go test ./internal/balancers/ ./internal/manifest/`
  PASS; `oc-guard all` 7/7. Живые пробы — временные Go-бинарники для Android arm64 на телефоне OPPO (adb), в
  репозиторий не входят. **Итог по Rezka:** без аккаунта Rezka на RU-IP страницы недоступны (портал), а на
  датацентр-VPN — CDN 404; рабочие варианты — аккаунт Rezka или прокси с жилым не-RU выходом для страницы + прямой
  RU-IP для AJAX/CDN (см. `docs/10_BACKLOG.md`).

### 2027-01-01 — Волна 5: производительность на слабом ТВ и удобное D-Pad-управление

- **Диагностика слабого ТВ (DEXP H32F8100Q, Android 9/API 28, armeabi-v7a, 1280×720, 991 МБ RAM, 4 ядра):**
  baseline на 0.4.1 (CI TV split): в покое на главной процесс занимал **54–57 % CPU** (поток `1.ui` 57 %, `1.raster`
  21 %), при прокрутке 8×DOWN — **76 %**, на экране настроек — 26 %; `TOTAL PSS` 61,8 МБ, `swap PSS` 40 МБ; запуск
  `Displayed +3s93ms`. Причины: авто-смена слайдов `SpotlightHero` + Ken Burns 5 с + `ImageFiltered(blur 24)`,
  бесконечные shimmer-анимации (`AnimationController.repeat` + `ShaderMask`) на карточках с незавершённой загрузкой,
  декодирование постеров/backdrop в полном размере (1 `cacheWidth` на весь проект), кэш изображений 256 МБ на 991 МБ
  RAM, смонтированные, но скрытые вкладки (`IndexedStack`) продолжали тикать, фокус на невидимом корневом `Focus`
  главной, DOWN из поля поиска не переводил фокус на результаты.
- **TV-профиль без урезания функций/контента/оформления:** на TV-варианте отключены только дорогие эффекты —
  `ImageFiltered`/blur в hero и детальном backdrop, Ken Burns (статичный масштаб 1.07), авто-смена слайдов hero
  (ручные `←/→` сохранены), shimmer-анимация (статичный скелетон без тикера, `OmniShimmer.animated=false`);
  `cacheWidth` добавлен для всех `Image.network` (hero backdrop/постер, ContinueWatching, детальный backdrop, кадры
  серий, библиотека, расписание, логотипы IPTV, мини-плеер, заставка, аватары поиска; clamp 64..1280 по размеру
  виджета × DPR); TV-дефолты кэша изображений — `lowMemoryMode=true`, `posterCacheLimitMb=128` (эффективно 96 МБ /
  120 записей; сохранённые пользователем значения уважаются); вкладки `AppShell` монтируются лениво при первом визите
  и получают `TickerMode(enabled:false)` в фоне; главная автоматически повторяет `loadHome()` до 2 раз с паузой 3 с,
  если холодный встроенный Hub вернул пустые витрины.
- **D-Pad-управление на ТВ:** главная — первичный фокус на кнопке «Смотреть» hero (в т.ч. при поздней загрузке
  каталога; фокус не перехватывается, если пользователь уже на другом элементе), `←/→` переключают слайды и
  сохраняют фокус на «Смотреть» нового слайда, `↓` уводит на витрины, карточки `←/→/↑/↓`, `←` с края ряда — на
  боковую панель; пустое состояние — фокус на «Обновить». На 720p шапка главной на TV стала компактной («Недавние
  запросы» скрыты — они во вкладке «Поиск», профили и категории — один ряд компактных чипов, уменьшены отступы),
  а первичный фокус на hero при необходимости прокручивает экран к «Смотреть» (`Scrollable.ensureVisible`).
  Поиск — `↓` из поля переводит фокус на первый результат / «Люди» / чипы, `Back` с результата возвращает на поле,
  `Back` на поле с текстом очищает запрос, подсказка «Вниз — к результатам · OK — открыть · Назад — очистить/к
  поиску», восстановление фокуса при смене категории/запроса. На Android TV экранная клавиатура перехватывает D-Pad,
  пока открыта: после `Enter`/поиска клавиатура скрывается (`TextInput.hide`), системный `Back` (через `PopScope`)
  закрывает IME, затем `↓` уходит на результаты, `Back` с результата — на поле, `Back` с текстом — очищает. Детальный
  экран — `autofocus` на «Смотреть». Плеер — `OK` ставит фокус на «Пауза» из состояния «фокус на корне/скоупе»
  (`_focusOnControls`), стрелки на корне — перемотка ±10 с / громкость ±5 %, `Back` (системный, `PopScope`) при
  видимых контролах скрывает оверлей и возвращает фокус на корень плеера, при скрытых — выходит из плеера; корневой
  фокус захватывается post-frame (autofocus проигрывал гонку маршруту); `OK`/кнопка замка разблокируют экран.
  `Ctrl+K` повешен на `HardwareKeyboard` (работает без autofocus на корне).
- **Проверка на ТВ (0.4.3, локальная TV split 6002):** CPU в покое на главной — **0.0 %** (потоки `1.ui`/`1.raster`
  0.0 %), при прокрутке 8×DOWN приложение отсутствует в `top` (<2,7 %) — против 54–57 % и 76 % до оптимизаций;
  `TOTAL PSS` 48,9 МБ (было 61,8 МБ). Навигация (реальные нажатия пульта через adb): фокус на «Смотреть» hero
  [390,229][565,293] сразу после запуска (hero прокручен в экран), `→`/`←` переключают слайды 1/5 ↔ 2/5 с
  сохранением фокуса, `↓` → карточка «Мстители: Доктор Дум», `→` → «Гарри Поттер», `←` с края ряда → панель
  вкладок; поиск по deep link «матрица»: фокус на поле, 107 результатов, `Back` закрывает IME (mInputShown=false),
  `↓` → «Матрица, 1999», `OK` → детальный экран с фокусом на «Смотреть» [335,671][511,720]; в плеере `OK` → фокус на
  «Пауза» [601,292][679,369], `←/→` — перемотка/навигация, `Back` скрывает оверлей (остаёмся в плеере), второй
  `Back` выходит из плеера.
- **Тесты:** новые `tv_performance_test.dart` (20: shimmer без тикеров, TV-hero без blur/Ken Burns/таймера, фокус
  «Смотреть» и его сохранение, позднее появление hero и отсутствие перехвата чужого фокуса, `OmniPillButton`/
  `OmniGlassButton`/`OmniEmptyState` autofocus, TV-дефолты кэша 96 МБ, cacheWidth) и `search_dpad_tv_test.dart`
  (10: ArrowDown из поля к результатам/людям/чипам, Escape и системный `Back` на поле/результате, восстановление
  фокуса, подсказка, cacheWidth); `player_screen_test.dart` (+1: OK → «Пауза», стрелки с корня, системный `Back`),
  `shell_search_schedule_test.dart` (+1: ленивое монтирование вкладок и `TickerMode`); всего **613 тестов PASS**,
  `flutter analyze --no-pub` 0 issues, `dart format` 0 изменений.
- **CI/релиз волны 5:** коммит `83e3bc2` → CI run `53159026693` success → релиз **build-71**
  (`0.4.3`, `build=5071`, `build_number=71`, канал beta); манифест содержит `android_tv_armv7`
  (`OmniCinema-android-tv-armeabi-v7a.apk`, 97 360 711 байт, SHA-256 `67f2a61c…79b1bd5c`), universal SHA-256
  `a919b05f…`. **Проверка автообновления на ТВ через приложение:** на CI 0.4.2 (1070) «Проверить обновления» →
  «Доступно обновление 0.4.3 (сборка 71)», «Файл: OmniCinema-android-tv-armeabi-v7a.apk · 92.9 МБ» (выбор
  компактного split-ассета вместо universal 286 МБ), «Скачать и установить» → скачивание 92,9 МБ (99 с) →
  системный установщик (после выдачи разрешения «Установка неизвестных приложений → OmniCinema») →
  «УСТАНОВИТЬ» → `versionCode=1071`, `versionName=0.4.3`; после запуска hero с фокусом «Смотреть» [390,229][565,293],
  CPU в покое 0 %, «Проверить обновления» → «Установлена версия 0.4.3 (сборка 71) · Android TV … Установлена
  последняя версия».
- **CI/релиз волны 4 (для протокола):** коммит `973f5be` → CI run `53140928575` success → релиз **build-70**
  (`0.4.2`, `build=5070`, `build_number=70`, канал beta), манифест содержит `android_tv_armv7`
  (`OmniCinema-android-tv-armeabi-v7a.apk`, 97 350 869 байт, SHA-256 `21deb043…f65f01d`); CI universal 0.4.2
  (5070) установлен на телефон, CI TV split (1070) — на ТВ; на 0.4.2 ТВ «Проверить обновления» показывает
  «Установлена версия 0.4.2 (сборка 70) · Android TV … Установлена последняя версия» (нормализация 1070 ≡ 5070).
  Проверка выбора компактного TV split-ассета автообновлением выполняется на 0.4.3/build-71 (в 0.4.1 код выбора
  ассета ещё отсутствовал).

### 2027-01-01 — Волна 4: автообновление на ТВ (TV split), VPN end-to-end на телефоне, воспроизведение на ТВ, бэкап настроек плеера

- **Автообновление Android TV split:** `scripts/generate_update_manifest.mjs` публикует ассет `android_tv_armv7`
  (`OmniCinema-android-tv-armeabi-v7a.apk`, ~93 МБ); `UpdateService.resolveAssetKey(manifest)` выбирает ассет под
  установленную сборку без `INSTALL_FAILED_VERSION_DOWNGRADE`: TV split (`1000…1999`) → `android_tv_armv7`, mobile
  split (`1000…1999`/`2000…4999`) → `android_armv7`/`android_arm64`, universal → `android_tv`/`android` (fallback на
  базовый ключ, если split-ассета нет); `UpdateManifest.comparableBuild` + `isNewerThan` сравнивают нормализованные
  номера сборок (`1069 ≡ 2069 ≡ 5069`, legacy-манифесты без `build_number` — через `AppVersion.displayBuild`), поэтому
  установленный split больше не показывает ложное обновление; `_UpdatesCard` показывает выбранный файл и размер.
  Тесты `update_service_test.dart` (+7: `comparableBuild`, `resolveAssetKey`, выбор split-ассета при загрузке).
  `apps/client/pubspec.yaml` → `0.4.2+1`.
- **VPN end-to-end на физическом телефоне (OPPO CPH2725, Android 16, arm64-v8a, сборка 0.4.1/5069):** импорт
  конфигурации через UI → согласие VPN → «Подключить» → «Статус: Подключён», `tun0` `172.19.0.1/30`, маршрут
  `default dev tun0 table 1040`, правило `uidrange 0-10118 lookup 1040`. Профиль `tun + direct`: браузер открыл
  страницу, счётчики `tun0` выросли (rx 1984 → 5620, tx 148668 → 235299). Реальный VLESS-профиль (`node-0`, TLS
  REALITY + gRPC, DNS UDP 77.88.8.8, правило `reject` для IPv6 — без него curl уходил на IPv6-адреса и получал
  сброс): `https://www.gstatic.com/generate_204` → 204, `api.ipify.org`/`ifconfig.me` → `144.31.217.4` (до
  подключения и после отключения — `92.37.142.8`), «Отключить» снимает `tun0`, сервис остановлен, статус
  «Отключён». Профиль остался сохранён в приложении (отключён).
- **Воспроизведение на ТВ (DEXP H32F8100Q, Android 9/API 28, armeabi-v7a, 1280×720):** deep link
  `omnicinema://search?q=…` открывает поиск; поиск «матрица» → 86 результатов, карточка «Матрица, 1999» → детальный
  экран → «Смотреть» → плеер запустил поток `vkvideo` с каскадным failover зеркал («зеркало 2/9 недоступно —
  пробую следующее»), прогресс пошёл, `dumpsys media.metrics`: аппаратный `OMX.hisi.video.decoder.avc` 1280×720
  (кадры идут) + `OMX.google.aac.decoder`. AFR на этом ТВ физически не проверить: дисплей сообщает единственный
  режим `1280×720 60 Гц` (`supportedModes [{id=1, fps=60}]`), логика AFR покрыта тестами; passthrough требует
  HDMI-ресивера.
- **Настройки воспроизведения в бэкапе библиотеки:** `LibraryRepository.exportLibrary(playbackPreferences:)` пишет
  секцию `playback_preferences` (21 ключ `PlaybackPreferences.toJson`), `importLibrary` валидирует её (объект,
  ≤ 32 КБ, иначе `FormatException`) и возвращает в `LibraryImportResult.playbackPreferences`; `LibraryScreen`
  экспортирует настройки из стора и применяет импортированные (`store.save`) с сообщением «Настройки воспроизведения
  применены»; стор проброшен из `app_shell.dart`/`home_screen.dart`. Тесты `library_playback_prefs_test.dart` (6).
- **Проверки:** Flutter `dart format` 0 изменений, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub`
  **581/581 PASS**; Go `gofmt` пусто, `go vet` PASS, `go test -p 2 ./...` PASS; `oc-guard all` 7/7; prettier и
  plugin-syntax PASS; манифест-ассет синхронен. Сборки 0.4.2 (universal, TV split, Web) — см. `docs/10_BACKLOG.md`
  («Закрыто, волна 4»).

### 2027-01-01 — Волна 3: Android 9 TV (minSdk 28), проверка на телефоне и телевизоре, CI TV split

- **Android 9 / TV-совместимость:** `minSdk` приложения понижен 29 → 28 (`apps/client/android/app/build.gradle.kts`),
  `libbox.aar` (minSdk 29) подключается через `<uses-sdk tools:overrideLibrary="go.libbox.gojni"/>` в
  `AndroidManifest.xml`; `VpnBridge.kt`: `capabilities` возвращает `supported=true` только на API 29+ с `arm64-v8a`,
  иначе `supported=false` + причина, а `status`/`lastError`/`prepare`/`connect`/`disconnect` не трогают
  `OmniVpnService`/libbox (на Android 9 TV VPN честно `unsupported`, приложение работает полностью).
  `apps/client/pubspec.yaml` → `0.4.1+1`.
- **Проверка на физическом телефоне (OPPO CPH2725, Android 16 / API 36, arm64-v8a, 720×1604):** установлен
  universal APK 0.4.0 → обновлён до 0.4.1 (`Success`, minSdk 28); встроенные `libtorrserver.so` +
  `libomnicinema_hub.so` поднялись; Главная — живой каталог (Топ-10 «Мстители: Доктор Дум», «Гарри Поттер»,
  «Дюна: Часть третья», «Новые релизы в 4K HDR», «Онгоинги»); Поиск `matrix` → «Матрица» (1999, TMDB 8.3) + «Люди»;
  MediaDetailScreen «Матрица» (`The Matrix`, жанры, описание, «Смотреть», «Трейлеры (3)», «Скачать», статусы);
  **воспроизведение:** плеер запустил «Матрицу» с `okru • 1080p • mp4` после каскадного failover с `rutube`
  («поток не начал воспроизводиться за 12 с»), аппаратный декодер `c2.qti.avc.decoder` 1920×1088 ~25 fps, тайм-бар
  2:09:47, «Пропустить интро», «Источники/Дорожки/RU»; Настройки — «Декодер и память» (декодер, «Лимит кэша постеров:
  256 МБ», экономный режим 96 МБ); «VPN и сеть» — движок доступен (arm64/API 36). Скриншоты/UI-дампы сняты.
- **Проверка на телевизоре (DEXP H32F8100Q, Android 9 / API 28, armeabi-v7a, 1280×720):** universal TV APK
  (286 МБ) не установился — `INSTALL_FAILED_INSUFFICIENT_STORAGE` (на `/data` свободно 758 МБ); собран TV split
  `OmniCinema-0.4.1-android-tv-armeabi-v7a.apk` (92,8 МБ; `flutter build apk --split-per-abi --dart-define=OMNI_VARIANT=tv`,
  versionCode 6001) — установился `Success` (43 с); запуск: `libtorrserver.so` + `libomnicinema_hub.so` работают на
  armeabi-v7a, Leanback-интерфейс (левая панель 5 вкладок), живой каталог «В каталоге: 322 тайтла · 18 витрин»,
  D-Pad (DOWN/RIGHT/CENTER) открыл подборку «Новые релизы в 4K HDR» (20 тайтлов, чипы жанров, сортировка); крашей
  и ошибок линковки нет.
- **CI:** в job `android` добавлена сборка TV split armeabi-v7a (`OmniCinema-android-tv-armeabi-v7a.apk`,
  `--split-per-abi --dart-define=OMNI_VARIANT=tv`, build number = APP_BUILD) для Android 9 ТВ с малым хранилищем;
  ассет публикуется с релизом, SHA256SUMS включает его.
- **Сборки 0.4.1 (локально, ключ из бэкапа; `key.properties` удалён):** `OmniCinema-0.4.1-android-universal.apk`
  286,4 МБ (versionCode 5001), `OmniCinema-0.4.1-android-tv.apk` 286,2 МБ, `OmniCinema-0.4.1-android-tv-armeabi-v7a.apk`
  92,8 МБ (6001), `OmniCinema-0.4.1-web-pwa.zip` 15,3 МБ (50 файлов, `/`); `apksigner --min-sdk-version 23` —
  v1/v2/v3 `true`, сертификат `6f9cc7d8…4b2859`; `oc-guard apk-signing` OK; `aapt2`: `minSdkVersion:'28'`.
- **Проверки:** Go `gofmt` пусто, `go vet` PASS, `go test -p 2 ./...` PASS (49 пакетов); Flutter `dart format`
  0 изменений, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **568/568 PASS**; `oc-guard all` 7/7;
  prettier/plugin-syntax PASS; ассет синхронен.

### 2027-01-01 — Волна 2: максимум контента и закрытие донорских пробелов

- **AniList-расписание в Hub (`providers/anilist`, `catalog.ScheduleProvider`):** `POST /api/v1/catalog/schedule`
  теперь агрегирует аниме-эфиры AniList вместе с TVMaze/TMDB. Резолв `anilist:<id>` напрямую или по названию
  (`Page.media(search, type: ANIME, isAdult: false)`, выбор по году), эфиры — `Page.airingSchedules(mediaId_in,
airingAt_greater/lesser, sort: TIME)` батчами по 50 id с пагинацией до 10 страниц; окно UTC `[from 00:00 − 1 с,
to 23:59:59]`, adult исключён, дедупликация/сортировка, `SafeNetworkError` для сетевых ошибок, Kids fail-closed.
  Тесты `anilist_test.go`, `catalog/extras_test.go` (агрегация с TVMaze, partial, kids), `live_test.go`
  `TestLiveAniListSchedule` (live PASS, 200); описание в `openapi.yaml` обновлено.
- **Манифест 1.5.0 — максимум IPTV:** +5 плейлистов iptv-org (`iptv_sports` 463, `iptv_news` 1075, `iptv_music` 775,
  `iptv_entertainment` 905, `iptv_animation` 172 канала; live 200 из РФ), приоритеты 8–12; ассет синхронен,
  `manifest_test.go`/`manifest_wave_test.go` обновлены; guard `manifest` PASS.
- **Клиент — донорские пробелы (`docs/11` §12):** `VideoDecoderMode {auto, hardware, software}` → mpv `hwdec`
  (`auto-safe`/`auto`/`no`) через `PlaybackBackend.setVideoDecoderMode`/`MediaKitBackend` до открытия потока
  (`PlayerController.setDecoderMode`); `PlaybackPreferences.lowMemoryMode` + `posterCacheLimitMb` (64–1024 МБ) +
  `core/image_cache_policy.dart` (применение на старте `main.dart` и при сохранении настроек, экономный режим ≤96 МБ,
  `maximumSize` 120/300, очистка при уменьшении); UI-карточка «Декодер и память» в настройках. Новый
  `test/donor_gaps_test.dart` (9 тестов) + расширены `settings_redesign_test.dart`, `playback_preferences_wave_test.dart`,
  `support/player_fakes.dart`; всего **568/568 Flutter-тестов**.
- **Hardening по ревью волны 2:** AniList `Year = 0` требует совпадения нормализованного названия (fuzzy-хит чужого
  аниме пропускается), одинаковые title-запросы дедуплицируются, не более 12 поисков на запрос расписания;
  `airingAt_lesser = windowEnd + 1` (граница включительная, эпизод в 23:59:59 не теряется); placeholder
  `HUB_API_TOKEN` из `.env.example` трактуется Hub как незаданный (fail-closed 503); клиентское расписание для
  `season = 0` показывает «Серия N» без «Сезон 0» и без дубля «Эпизод N» (+widget-тест).
- **Окружение / без блокеров:** `.env.example` — учебный placeholder `HUB_API_TOKEN` (compose требует непустое
  значение); `docker compose config` standalone Compose v5.8.1: `.env.example` exit 0 (6 сервисов), `.env` exit 0.
  Локальный `go test -race ./...` с MinGW GCC 16.2 (`D:\tools\mingw64`) — PASS. CI-релиз **build-68** (коммит `885eecf`,
  run 53040412306) зелёный: 8 ассетов, SHA-256 `OmniCinema-windows-x64.zip` сверен с `SHA256SUMS.txt`, внутри
  `omnicinema-hub.exe`/`omnicinema.exe`/`TorrServer-windows-amd64.exe`/`pocketbase.exe`; CI-бинарник Hub запущен —
  `/health` ok, `/syncplay/rooms` создаёт комнату; `omnicinema_update.json` — `build: 5068`, `channel: beta`.
- **Проверки:** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS (49 пакетов),
  `go test -race ./...` PASS; Flutter `dart format` 0 изменений, `flutter analyze --no-pub` 0 issues,
  `flutter test --no-pub` **568/568 PASS**; `node scripts/oc-guard.mjs all` 7/7; prettier, plugin-syntax, ассет
  синхронен.
- **Сборки 0.4.0 (локально, ключ из бэкапа, dart-define из `.env`; временный `key.properties` удалён после сборки):**
  `apps/client/dist/OmniCinema-0.4.0-android-universal.apk` 286,3 МБ (versionCode 5001, versionName 0.4.0, minSdk 29,
  targetSdk 36, leanback; внутри `libomnicinema_hub.so` 78,6/79,7/81,0 МБ, `libtorrserver.so` 63,3/62,8/65,6 МБ,
  `libmpv.so`), `OmniCinema-0.4.0-android-tv.apk` 286,2 МБ, `OmniCinema-0.4.0-web-pwa.zip` 15,3 МБ (50 файлов с POSIX-путями `/`:
  `index.html`, `flutter_bootstrap.js`/`flutter.js`, `main.dart.js`, `assets/hub/sources.manifest.json`); `apksigner --min-sdk-version 23` — v1/v2/v3 `true`, сертификат
  SHA-256 `6f9cc7d8…4b2859`; `oc-guard apk-signing` 2/2 OK; SHA-256 universal `26ABEC8390EF9F1F…`. Встроенный Hub
  `.so` пересобран под 3 ABI после ревью-фиксов (`go build -p 2 -trimpath -ldflags "-s -w"`, NDK API 29 clang).
- **Smoke на эмуляторе `lansync36` (API 36, x86_64, `-gpu host -feature -Vulkan -memory 1536 -cores 2`):**
  установка 0.4.0 — Success (10 с), запуск — `libtorrserver.so` + `libomnicinema_hub.so` поднялись, Главная —
  «В каталоге: 330 тайтлов · 18 витрин»; Настройки → «Воспроизведение и субтитры» → карточка «Декодер и память»
  («Декодер видео», «Лимит кэша постеров: 256 МБ», описание экономного режима 96 МБ) отрисована; UI-дампы и
  скриншоты сняты. Финальный APK (после ревью-фиксов) переустановлен и проверен повторно (pid жив, sidecars живы).
- **Live-проверки:** `go test` live AniList schedule PASS (200); CI-бинарник Hub (`omnicinema-hub.exe` из build-68)
  с манифестом 1.5.0: `GET /api/v1/iptv/channels` — **8036 уникальных каналов** (General 2811, News 991,
  Entertainment 831, Music 720, Movies 627, Sports 436); CI-релиз build-68 — `OmniCinema-windows-x64.zip` SHA-256
  сходится с `SHA256SUMS.txt`, внутри `omnicinema-hub.exe`/`omnicinema.exe`/`TorrServer-windows-amd64.exe`/
  `pocketbase.exe`, запуск hub exe: `/health` ok, SyncPlay-комната создаётся.

### 2027-01-01 — Волна «Aurora»: остаточный план P1–P3, доноры, редизайн, источники

- **Go Hub (новые маршруты + контракт `openapi.yaml`, 29 путей):**
  - `GET /catalog/seasons` (TMDB `/tv/{id}/season/{n}` с ru→en добором, TVMaze `?embed=episodes`, AniLibria episodes),
    `GET /catalog/videos` (TMDB `/videos`, YouTube; kids — только official Trailer/Teaser), `GET /catalog/people`
    (`/search/person`, `/person/{id}/combined_credits`; kids fail-closed), `POST /catalog/schedule` (TVMaze окно
    `[from−1д, from+days−1]` + TMDB `airing_today`/`on_the_air`; kids fail-closed) — `catalog/extras.go`,
    `providers/{tmdb,tvmaze,anilibria}/details.go`, `api/catalog_extra.go`; кэш in-memory+SQLite (namespace/version),
    TTL 5 мин, `ErrCapabilityUnavailable` → 503, 400/413/502.
  - `internal/scrobble` (Trakt `/scrobble/{start|pause|stop}`, 409 duplicate/422 ignored_progress — не ошибки;
    Shikimori `/api/v2/user_rates` status=1; токены `TRAKT_ACCESS_TOKEN`/`SHIKIMORI_TOKEN` из env, `ScrobbleHolder`
    hot-reload) и `internal/syncplay` (комнаты 6 симв., host key 32 hex constant-time, TTL 2 ч, до 16 участников/200
    комнат, versioned state); `api/scrobble.go`, `api/syncplay.go`, маршруты `/scrobble/status`, `/scrobble`,
    `/syncplay/rooms*`; манифест `scrobbling` + конфиг/`embedded_hub.dart`/workflow/compose.
  - Новые источники: `torrents_csv_public` (`internal/torrents/torrentscsv.go`), `opensubtitles_rest`
    (`internal/subtitles/rest_provider.go`, gzip в `DownloadSubtitle`, merge провайдеров в `localization/jobs.go`),
    IPTV `iptv_series/iptv_kids/iptv_classic/iptv_documentary` + EPG teleguide.info; манифест 1.4.0 (+`scrobbling`),
    guard Go+Rust, ассет синхронен.
- **Flutter-клиент:**
  - Дизайн-система «OmniCinema Aurora»: `theme.dart` (новые нейтрали/акценты/радиусы/типографика/компоненты,
    AA-контраст ужесточён тестом), `design_tokens.dart`, `ambient_background.dart` (AuroraBeamsPainter),
    `media_widgets.dart`, `omni_components.dart` (`SpotlightHero`, `ContinueWatchingCard`, `OmniEmptyState`,
    `OmniBanner`/`OmniErrorBanner`, `OmniEyebrow`, `OmniPillButton`, `OmniGlassButton`).
  - Экраны: `home_screen.dart` (spotlight, 16:9 continue watchers, быстрые действия, ряды/Топ-10, скрытый Vault),
    `media_detail_screen.dart` + `ui/detail/*` (параллакс, сезоны/серии, трейлеры, потоки/фильтры, коллекции,
    перевод, RU-локализация, похожее, скачивание серий), `search_screen.dart` (дебаунс 360 мс, история, люди и их
    работы, категории), `schedule_screen.dart` (7 дней, эпизоды, популярные), `library_screen.dart` (редизайн,
    коллекции), `collections_screen.dart` (CRUD коллекций и тайтлов), `catalog_browse_screen.dart`,
    `settings_screen.dart` (секции, новые контролы: позиция/обводка субтитров, задержки ±2000 мс, скробблинг +
    статус, умные загрузки, мини-плеер), `app_shell.dart` (5 вкладок, Kids скрывает IPTV, мини-плеер поверх вкладок,
    TV-интеграция), `iptv_screen.dart` + `iptv_multiview_screen.dart` + `iptv_program_sheet.dart` +
    `iptv_recordings_sheet.dart` + `dvr_recorder.dart` (мультиэкран 2×2, Go live/catch-up, DVR, публикация TV-каналов).
  - Данные/API: `OmniHubClient`/`CatalogController` (seasons/videos/people/schedule/scrobble/syncplay, `trailerRequest`),
    Drift schema **v6** (`Collections`/`CollectionItems` + миграция + экспорт/импорт), `PlaybackPreferences`
    (subtitlePosition/Outline, audio/subtitleDelay, scrobblingEnabled, smartDownloadsEnabled, miniPlayerEnabled),
    `SmartDownloadService` + completion-listener в `DownloadManager` + проводка в `main.dart`.
  - Плеер: `PlaybackBackend`/`MediaKitBackend` (mpv `audio-delay`/`sub-delay`/`sub-pos`/`sub-outline-size`, Web
    fallback), `PlayerController` (задержки, презентация субтитров, скробблинг-хуки Trakt/Shikimori, `safeVideoBackend`),
    `PlayerScreen` (шторки «Задержка…» и «Совместный просмотр», кнопка мини-плеера, трейлер-режим), `MiniPlayerController`
    /`MiniPlayerOverlay`, `SyncPlaySession`, `PlayerOpener`.
  - Android TV: `TvBridge.kt`/`TvChannelsPublisher.kt` (`androidx.tvprovider:tvprovider:1.1.0`), `searchable.xml`,
    интенты `SEARCH`/`MEDIA_PLAY_FROM_SEARCH`/`VIDEO_PLAY_FROM_SEARCH`/`VIEW omnicinema://`, ресиверы
    `INITIALIZE_PROGRAMS`/`BROWSABLE_DISABLED`, `TvPlatform` (канал `com.thodstein.omnicinema/tv`) + 8 тестов.
  - Доноры: 29 репозиториев проанализированы и склонированы локально; адаптированы компоненты/паттерны Moonfin,
    plezy, Fladder, Kazumi, Stremio Web, debrify, Tiwee, Streamyfin, HTV, xplayer; см. `docs/11_OPEN_SOURCE_DONORS.md`
    §10–11.
- **Проверки (локально, финальный прогон после hardening):** Go `gofmt -l .` пусто, `go vet ./...` PASS,
  `go test ./... -count=1` PASS (49 пакетов); Flutter `dart format --output=none --set-exit-if-changed lib test` —
  0 изменений, `flutter analyze --no-pub` — 0 issues, `flutter test --no-pub` — **557/557 PASS**;
  `node scripts/oc-guard.mjs all` — 7/7; live-smoke локального Hub (порт 18095): `/health` (`torrents_csv_public ok`,
  `catalog:tmdb* ok`), `/catalog/seasons?media_id=tmdb:1399&season=1` (10 серий), `/catalog/videos?media_id=tmdb:603`
  (3 трейлера), `/catalog/people?q=Нолан` (3, id 525 + 5 работ), `/catalog/schedule` (12 популярных),
  `/scrobble/status` (не настроены), `/syncplay/rooms` create/join/state/delete — PASS. `docker compose config` —
  BLOCKED (Docker не установлен).
- **Финальная сборка (ключ из локального бэкапа `android-release.jks`, dart-define из `.env`):**
  - `apps/client/dist/OmniCinema-0.3.0-android-universal.apk` — 286,3 МБ, versionName `0.3.0`, versionCode `5001`,
    minSdk 29, targetSdk 36, leanback-activity; внутри `lib/{arm64-v8a,armeabi-v7a,x86_64}/libomnicinema_hub.so`
    (80,9/79,7/78,6 МБ), `libtorrserver.so` (63,3/62,8/65,6 МБ), `libmpv.so`, `libgojni.so` (arm64, 38,2 МБ).
  - `apps/client/dist/OmniCinema-0.3.0-android-tv.apk` — 286,1 МБ (`--dart-define=OMNI_VARIANT=tv`).
  - `apps/client/dist/OmniCinema-0.3.0-web-pwa.zip` — 15,3 МБ (`flutter build web --release --no-pub
--no-web-resources-cdn`).
  - Подпись: `apksigner verify --verbose --print-certs --min-sdk-version 23` — v1(JAR)/v2/v3 = `true`, сертификат
    SHA-256 `6f9cc7d8…4b2859` (CN=OmniCinema); `node scripts/oc-guard.mjs apk-signing` — 2/2 OK.
- **Smoke на эмуляторе `lansync36` (x86_64, Android 16 / API 36, release universal APK):**
  - `adb install -r` — Success (25 с), `versionCode=5001 versionName=0.3.0`, `minSdk=29 targetSdk=36`.
  - Запуск `am start -n com.thodstein.omnicinema/.MainActivity`: splash с новой иконкой-хлопушкой; поднимаются
    sidecar-процессы `libtorrserver.so` и `libomnicinema_hub.so` (встроенные TorrServer и Go Hub).
  - Экраны с живыми данными встроенного Hub: **Главная** — Aurora-дизайн, «Доброе утро!», «В каталоге: 275 тайтлов
    · 17 витрин», spotlight «Дюна: Часть третья» (2026, 7.4, описание), «Смотреть»/«Подробнее», профили/категории,
    5 вкладок; **MediaDetailScreen** — «Диггер» (`Digger`), «Фильм · 2026 · ★ TMDB 7.4 · Комедия · Драма», описание,
    «Смотреть»/«Трейлер»/«Скачать», статусы библиотеки, коллекция, «RU-локализация (субтитры / голос)», «Потоки»;
    **Поиск** — категории и подсказки, запрос `matrix` → 150 результатов, блок «Люди» (Aurora Matrix, Tyler Matrix,
    John Matrix…), «Матрица» (1999, 8.3); **Настройки** — «Профиль и доступ» (PIN, детский профиль), «Установлена
    версия 0.3.0 (сборка 1) · Android», каналы Бета/Стабильные релизы; **IPTV** — «IPTV и EPG», «Мультиэкран 2×2»,
    «Записи эфира», поиск канала/передачи, загрузка списка каналов.
  - Примечание окружения: headless-эмулятор с `-gpu swiftshader_indirect`/`swiftshader` падает
    (`qemu-system-x86_64-headless`, 0xc0000005) при рендере Flutter; рабочий запуск — `-gpu host -feature -Vulkan
-memory 1536 -cores 2 -no-window -no-snapshot -no-audio -no-boot-anim` (host GPU NVIDIA RTX 3060). Воспроизведение
    видео и VPN на эмуляторе не проверялись (libbox только arm64-v8a), физическое arm64/TV-устройство — BLOCKED.

### 2026-12-26 — Prep: подготовка репозитория и агентской среды

- Проанализированы `01_AGENTS_…docx`, `02_ТЗ_…docx`, `docker-compose.yml`, `sources.manifest.json`, `openapi.yaml`.
- ТЗ канонизировано в `docs/01_PRD.md`, `docs/02_ARCHITECTURE.md`, `docs/03_SOURCES_AND_PARSERS.md`,
  `docs/04_UI_UX_AND_PROFILES.md`, `docs/05_ROADMAP_TASKS.md`, `docs/06_START_PROMPT.md`.
- `sources.manifest.json` → `backend/config/sources.manifest.json`; `openapi.yaml` → `backend/api/openapi.yaml`
  (в соответствии со структурой из ТЗ и `docker-compose.yml`).
- Инвентаризированы глобальный конфиг OpenCode и `.opencode` соседних проектов (`doctracker`, `NahemShare`,
  `NahemVPN`, `BodyBuildHealth`); перенесены и адаптированы агенты, команды, плагины (`learning`, `omni-tools`,
  `keep-awake`), навыки; происхождение — в `docs/07_AGENT_TOOLING.md`.
- Создан нативный guard CLI `tools/oc-guard` (Rust) + лаунчер `scripts/oc-guard.mjs`; проверки: `structure`,
  `manifest`, `openapi`, `no-python`, `stubs`, `secrets`, `skills` (и `all`).
- Добавлены `.env.example`, `.editorconfig`, `.gitignore`, `.prettierignore`, `package.json` (только скрипты
  инструментария), `README.md`, `docs/07_AGENT_TOOLING.md`.
- Инициализирован git-репозиторий (`main`), локальная git-идентичность `thodstein`; коммит не создавался.
- Проверки: см. раздел «Проверки Prep» ниже.

### 2026-12-26 — M0, автообновление, фундамент VPN, M1 (часть)

- **GitHub:** создан публичный репозиторий `https://github.com/thodstein/omnicinema` (`origin`, `main`), первичный
  коммит отправлен; секреты подписи Android (`ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`,
  `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`) заданы в настройках репозитория; локальный бэкап ключа —
  `C:\Users\thods\.config\omnicinema\` (вне репозитория).
- **CI/CD (`.github/workflows/build.yml`):** `meta`, `guards` (Rust guard CLI, синтаксис плагинов, prettier), `hub`
  (gofmt, go vet, go test, `docker build backend`), `client-test` (dart format, flutter analyze, flutter test),
  `android` (split APK arm64/armv7 + universal + Android TV), `windows` (zip), `web` (PWA zip, локальный CanvasKit),
  `publish` (Releases: rolling `auto-latest` + стабильные `v*`; `omnicinema_update.json` + `SHA256SUMS.txt`; ветка
  `updates` как зеркало манифеста; purge jsDelivr). Ручной запуск — кнопка **Run workflow**.
- **Go Hub (M0 + M1 часть):** `backend/go.mod` (Go 1.27.5, Gin v1.12, Zap, x/sync, x/net), `cmd/hub/main.go`,
  `internal/config`, `internal/manifest` (local + `MANIFEST_REMOTE_URL`, валидация, атомарная подмена, заглушки Q3/Q4),
  `internal/transport` (split-tunnel SOCKS5/HTTP), `internal/health` (3 ошибки → cooldown 30 мин, фоновый checker),
  `internal/scoring` (формула Q5), `internal/release` (парсер релиз-неймов), `internal/catalog` (агрегация, TTL-кэш 1 ч/5 мин,
  дедупликация, kids white-list), `internal/providers/{tmdb,kinopoisk}`, `internal/ai` (RSS/Atom/JSON-фиды + движки Sora/
  Runway/Kling/Veo), `internal/api` (Bearer-auth, `/api/v1/health`, `/sources/manifest`, `/catalog/home`,
  `/catalog/search`), `Dockerfile`, unit-тесты на все пакеты.
- **Flutter-клиент (`apps/client/`, M0 + M4-каркас):** `flutter create` (android/windows/web/linux), тема «домашний
  кинотеатр», `LayoutDetector`/`AppShell` (BottomNavigationBar / NavigationRail / Leanback-rail), главная-основа,
  настройки; **автообновление по кнопке** (`features/updates/*`: манифест, цепочка зеркал jsDelivr → raw → Releases,
  зеркала файлов, SHA-256, прогресс, Android FileProvider-установщик через MethodChannel, Windows/Web-сценарии);
  **фундамент VPN** (`features/vpn/*`, Android `OmniVpnService` + `VpnBridge` + consent, `FileProvider`, TV-манифест
  Leanback, `REQUEST_INSTALL_PACKAGES`, `kotlin.incremental=false` для Windows); `test/` — 16 тестов (обновления, VPN,
  widget, адаптивность).
- **Документация:** `docs/08_UPDATES_AND_VPN.md`, дополнение M7 в `docs/05_ROADMAP_TASKS.md`, обновлены `AGENTS.md`,
  `README.md`, `PROGRESS.md`.
- **Проверки (локально):** `go vet ./...` → PASS; `go test ./...` → PASS (11 пакетов); `dart format` → без изменений;
  `flutter analyze --no-pub` → 0 issues; `flutter test --no-pub` → PASS (16/16); `node scripts/oc-guard.mjs all` → PASS
  (7/7, warning'и Q3/Q4); `flutter build apk --debug --no-pub --build-number=1` → PASS (APK собран, Kotlin/манифест
  компилируются); `docker compose config` → BLOCKED (Docker не установлен локально).
- **Проверки (CI), запуск 1 (push `c171ea6`):** `Version metadata` ✅, `Flutter analyze & tests` ✅, `Go Hub (vet,
tests, Docker image)` ✅ (включая `docker build backend`), `Android APK (Mobile + TV)` ✅ (подпись из секретов,
  split + universal + TV APK), `Windows x64` ✅, `Web / PWA` ✅; `Guards & harness checks` ❌ — на раннере Node без
  type-stripping (`node --check *.ts`), исправлено: `actions/setup-node@v7` (Node 24) + fallback
  `--experimental-strip-types` в `plugin-syntax-check.cjs`; `Publish` пропущен из-за упавших guards.
- **Дополнено после запуска 1:** провайдеры `trakt`, `shikimori`, `tmdb_asia` (дорамы), прогрев витрин по расписанию
  (`warmShelves`), порядок зеркал `gh-proxy.com → ghproxy.net → ghfast.top` (ghfast.top не резолвится с машины
  разработки, остальные доступны), обновлены навыки `omnicinema-release`/`omnicinema-flutter-client`.

## Проверки Prep (2026-12-26)

| Проверка                             | Команда                                                                          | Результат | Примечание                                                                                                                                                                                  |
| ------------------------------------ | -------------------------------------------------------------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Синтаксис плагинов `.opencode`       | `node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts`                  | PASS      | 3/3: `keep-awake.ts`, `learning.ts`, `omni-tools.ts`                                                                                                                                        |
| Сборка и прогон guard CLI            | `node scripts/oc-guard.mjs all`                                                  | PASS      | 7/7; `manifest` — 5 ожидаемых warning'ов (Q3/Q4: `REPLACE_WITH_*`, tube-адаптеры)                                                                                                           |
| Форматирование `.opencode/**` и docs | `prettier --check ".opencode/**" "docs/**/*.md" AGENTS.md PROGRESS.md README.md` | PASS      | Prettier code style                                                                                                                                                                         |
| Агенты и конфиг OpenCode             | `opencode debug agents`, `opencode debug config`                                 | PASS      | 8 проектных субагентов (`architect`, `flutter-dev`, `go-dev`, `implementer`, `researcher`, `reviewer`, `security-reviewer`, `verifier`); конфиг проекта подхвачен, MCP `context7` подключён |
| Инструменты плагина `omni-tools`     | Code Mode: `project.status`, `project.route`, `project.verify`                   | PASS      | статус тулчейна, маршрутизация по доменам, verify по путям                                                                                                                                  |
| Go / Flutter / Rust / Node / JDK     | `go version`, `flutter doctor -v`, `cargo --version`, `node --version`           | PASS      | Go 1.27.5, Flutter 3.50.3 / Dart 3.14.3, cargo/rustc 1.100.1, Node 24.16 (shell), JDK 21, Android SDK 37 + emulator, VS Build Tools 2022                                                    |
| Docker Compose локально              | `docker compose config`                                                          | BLOCKED   | Docker не установлен на машине разработки (`Test-Path 'C:\Program Files\Docker'` = False)                                                                                                   |
| Go/Flutter проверки кода             | `go vet ./...`, `go test ./...`, `flutter analyze --no-pub`                      | SKIP      | `backend/go.mod` и `apps/client/pubspec.yaml` появятся на M0                                                                                                                                |

## Проверки M0 (CI, 2026-12-26)

| Проверка (job) | Команда/действие                                                 | Результат | Примечание                                                                                                                                                                                                                                                                         |
| -------------- | ---------------------------------------------------------------- | --------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `guards`       | guard CLI, синтаксис плагинов, prettier                          | PASS      | Run 3 (`44a886d`): 7/7 guard, 3/3 плагина; правки после run 1–2: `actions/setup-node@v7` (Node 24) + `stripTypeScriptTypes` перед `node --check`                                                                                                                                   |
| `hub`          | gofmt, go vet, go test, `docker build backend`                   | PASS      | Run 1–3 зелёные (Docker-образ Hub собирается в CI)                                                                                                                                                                                                                                 |
| `client-test`  | dart format, flutter analyze, flutter test                       | PASS      | Run 1–3 зелёные; локально 16/16 тестов, analyze 0 issues                                                                                                                                                                                                                           |
| `android`      | split APK + universal + TV APK (release, signing)                | PASS      | Run 3: `arm64-v8a` 17.8 МБ, `armeabi-v7a` 15.5 МБ, `universal` 50.7 МБ, `tv` 50.7 МБ; подпись release-ключом CN=OmniCinema (`apksigner verify` пройден), Leanback features в манифесте                                                                                             |
| `windows`      | `flutter build windows --release` + zip                          | PASS      | Run 3: `OmniCinema-windows-x64.zip` 12.2 МБ                                                                                                                                                                                                                                        |
| `web`          | `flutter build web --release --no-web-resources-cdn`             | PASS      | Run 3: `OmniCinema-web-pwa.zip` 14.2 МБ (CanvasKit локально)                                                                                                                                                                                                                       |
| `publish`      | Release `auto-latest`, `omnicinema_update.json`, ветка `updates` | PASS      | Run 3 (`44a886d`, build 3): Release `auto-latest` (prerelease) — 8 ассетов; манифест в ветке `updates` (version 0.1.0, build 3, 6 платформ, по 3 зеркала); jsDelivr/raw/gh-proxy отдают манифест и APK (HTTP 200); зеркало gh-proxy: Content-Length = 15 464 124 (совпадает с APK) |

**Ручной запуск (кнопка Run workflow):** run 4 (`workflow_dispatch`, `2dc47b3`, input `publish=true`) — все 8 job'ов
`success`, `auto-latest` обновлён до build 4, манифест в ветке `updates` — build 4. Кнопка проверена.

**Найдено и исправлено после run 4:** jsDelivr после purge всё ещё отдавал закэшированный манифест build 3, пока в
ветке `updates` и в релизе уже лежал build 4. Клиент переведён на **параллельный опрос всех источников манифеста с
выбором самого свежего** (плюс приоритет semver над build — split APK получают ABI-смещение `versionCode`, например
1003 для build 3). Добавлен тест «stale CDN mirror»; локально 17/17 тестов, `flutter analyze --no-pub` — 0 issues.
**Run 5** (push `7ec3d36`): все 8 job'ов `success`, `auto-latest` и ветка `updates` — build 5; raw-манифест и
манифест-ассет релиза отдают build 5; все 6 платформ + `omnicinema_update.json` + `SHA256SUMS.txt` в релизе.

**Run 6** (push `e5411dd`, VPN-движок sing-box libbox из NahemVPN): все 8 job'ов `success`; `auto-latest` и ветка
`updates` — build 6 (raw-манифест — build 6). APK: `arm64-v8a` 21.9 МБ (внутри `lib/arm64-v8a/libgojni.so`), universal
36.2 МБ, `armeabi-v7a` 8.2 МБ, TV 36.2 МБ; движок обновляется вместе с приложением кнопкой «Проверить обновления».
**Остаток ТЗ (честно):** MyDramaList/oEmbed/SQLite-кэш/kids-сертификации M1; M2 (JacRed/Prowlarr/TorrServer/балансеры/
`/streams/resolve`, `/torrents/stream`); M3 (IPTV/EPG, перевод субтитров, Vault API); M4 (Drift, PocketBase, каталог в
UI); M5 (плеер, офлайн, EPG-сетка); M6 (профили/Vault на клиенте, полный релизный цикл); M7.2–M7.6 (secure storage,
Windows/Linux движок, генератор конфигов NahemVPN).

### 2026-12-27 — VPN-движок из NahemVPN (sing-box libbox) в приложении

- **Взято из `D:\NahemVPN` (RoadShield):** `app/libs/libbox.aar` (sing-box v1.15.0-alpha.13 + AmneziaWG + MASQUE +
  XHTTP, `libgojni.so` arm64-v8a) → `apps/client/android/app/libs/libbox.aar`; модель `VpnService` +
  `libbox.PlatformInterface` из `RoadShieldVpnService.kt` → `apps/client/android/.../vpn/OmniVpnService.kt`
  (`Libbox.setup`, `newCommandServer`, `startOrReloadService`, `openTun(TunOptions)`, `protect(fd)`, мониторинг
  default-интерфейса, foreground-уведомление с «Отключить»); `VpnBridge.kt` — канал
  `com.thodstein.omnicinema/vpn` (`capabilities` с `engineReady=true`, `engine`, `engineVersion`; `status`, `lastError`,
  `prepare`, `connect` (sing-box JSON), `disconnect`).
- **Flutter:** `features/vpn/` переведён на sing-box JSON профили (`SingBoxConfigParser`, `VpnConfig`), `VpnController`
  (опрос статуса после `connect`, `refreshStatus`, ошибки движка из `lastError`), экран настроек показывает движок и
  версию, импорт/замену/удаление JSON, «Подключить»/«Обновить статус»/«Отключить».
- **Обновление вместе с приложением:** `libbox.aar` входит в APK → кнопка «Проверить обновления» обновляет и движок;
  в карточке VPN отображаются имя/версия движка.
- **Сборка/платформа:** `minSdk = 29` (Android 10+, требование libbox), `packaging.jniLibs.useLegacyPackaging = true`,
  зависимость `implementation(files("libs/libbox.aar"))`; нативный libbox только arm64-v8a (armeabi-v7a/x86_64 —
  без VPN-движка); Windows/Linux/Web — `unsupported`.
- **Проверки:** `flutter analyze --no-pub` — 0 issues; `flutter test --no-pub` — 18/18; локальная сборка
  `flutter build apk --debug --no-pub --build-number=1` — PASS (в APK `lib/arm64-v8a/libgojni.so`, 117.7 МБ debug);
  guard `all` — 7/7. CI/релиз — см. следующий запуск `Build & Release`.
- **Не переносилось (осталось на будущее):** генератор конфигов RoadShield (WARP-регистрация, VLESS Cloudflare Worker,
  `SingboxConfigGenerator`, PAC, failover/health-движок), Windows Tauri-клиент; `flutter_secure_storage` для ключей
  профиля ещё не подключён (сейчас `SharedPreferences`).

### 2026-12-27 — M2 (часть): агрегаторы, TorrServer, `/streams/resolve` и `/torrents/stream`

- **`internal/torrents`:** `ProwlarrClient` (GET `/api/v1/search?query=&limit=50&type=search`, заголовок `X-Api-Key`,
  маппинг magnet/infoHash/seeders/indexer/categories), `JacRedClient` (GET `/api/v1.0/torrents?search=`, поля
  `name/title`, `magnet/link`, `sid`, `tracker`), интерфейс `Searcher`; тесты на httptest-фикстурах.
- **`internal/streams`:** `Resolver` (errgroup + жёсткий таймаут `failover_policy.timeout_ms`, скоринг
  `(Seeds×1.5)+Resolution_Weight+(Dub_Match×50)−Latency/100`, дедупликация по magnet, demote торрентов с `seeders < 5`,
  пропуск провайдеров в cooldown, частичные отказы допустимы), `TorrServerClient` (`/torrent/add` с `save_to_db=false`,
  `/torrents`, `/stream?link=<hash>&index=<n>&play`, `/torrent/remove`), `TorrentInfoHash` (строгая валидация magnet),
  `RAMProfileFor` (`tv` 64–128 МБ, `mobile` 96–128 МБ, `desktop` 512 МБ), `Streamer` (регистрация + ожидание торрента +
  статистика кэша), тесты (ранжирование, таймаут, низкие сиды, fake TorrServer).
- **API:** `POST /api/v1/streams/resolve` (тело `ResolveRequest`, ответ — массив `StreamOption`), `POST
/api/v1/torrents/stream` (тело `magnet_uri/file_index/device_class`, 400 на невалидный magnet/device_class, 200 —
  `stream_url`, `hash`, `cache_profile`, `cache_stats`); Bearer-auth; подключено в `cmd/hub/main.go`
  (`prowlarr_local`/`jacred_local` добавлены в health-матрицу).
- **Проверки:** `gofmt` чисто, `go vet ./...` PASS, `go test ./...` PASS (14 пакетов, включая новые `torrents` и
  `streams`), guard `all` — 7/7 (openapi-контракт не менялся — оба пути уже были в контракте).
- **Остаток M2:** адаптеры HTTP/HLS-балансеров (Kodik, Rezka, Collaps, Alloha) и fallback на них при `seeders < 5`,
  проверка на живых сервисах, персистентный SQLite-кэш. Остальные этапы (M3–M7-хвосты) — см. сводку выше.

**Run 7** (push `2c87834`, M2-часть: агрегаторы/TorrServer/resolve): все 8 job'ов `success`; `auto-latest` и ветка
`updates` — build 7 (raw-манифест — build 7, `released_at 2026-12-27T02:42:05Z`).

### 2026-12-27 — M3 (часть): IPTV M3U-слияние каналов и `/iptv/channels`

- **`internal/iptv`:** `ParseM3U` (атрибуты `tvg-id`/`tvg-logo`/`group-title`, BOM, `#EXTVLCOPT`/`#KODIPROP` игнорируются,
  неподдерживаемые схемы (rtmp) отбрасываются, `udp://`/`rtp://` сохраняются), `Service` (параллельная загрузка активных
  плейлистов, частичные отказы допустимы, слияние по `epg:<tvg-id>` или `name:<нормализованное имя>`, уникальные зеркала,
  сортировка зеркал по приоритету плейлиста и каналов по группе/имени, TTL-кэш `auto_refresh_hours`, заглушки
  `REPLACE_WITH_*` не запрашиваются).
- **API:** `GET /api/v1/iptv/channels?group=` → `{"channels":[…],"total":N}` (Bearer-auth; 503 если IPTV не настроен,
  502 при отказе всех плейлистов), подключено в `cmd/hub/main.go` через split-tunnel клиент по URL.
- **Проверки:** `gofmt` чисто, `go vet ./...` PASS, `go test ./...` PASS (15 пакетов), guard `all` — 7/7.
- **Важно про ключи:** TMDB/KP/Trakt API-ключи нельзя «сгенерировать» — это учётные записи провайдеров; они задаются в
  `.env`/GitHub secrets владельцем (без ключей Hub работает: IPTV, TorrServer-потоки, VPN, обновления; метаданные —
  только ИИ-фиды/Shikimori). Хардкод ключей запрещён guard'ом `secrets`.

**Run 8** (push `db9ddf6`, IPTV M3U + `/iptv/channels`): все job'ы `success`, `auto-latest` и ветка `updates` — build 8
(`released_at 2026-12-27T03:11:08Z`).

### 2026-12-27 — Provisioning: PocketBase, коллекция omnicinema_sync, `.env` и секреты

- **PocketBase v0.40.6 (Windows binary)** установлен в `C:\Users\thods\.config\omnicinema\pocketbase\`, запущен локально на
  `http://127.0.0.1:8095` (данные `pb_data/`, суперпользователь `admin@omnicinema.local` — пароль в
  `C:\Users\thods\.config\omnicinema\pocketbase-admin.txt`, вне репозитория).
- **Коллекции (idempotent-скрипт `deploy/pocketbase/provision.mjs`):** правила `users` — публичная регистрация, чтение и
  изменение только владельцем; создана `omnicinema_sync` (`user` relation → `users` cascade delete, `state` text,
  `updated_at` number; API-rules `user = @request.auth.id`).
- **e2e-проверка REST:** регистрация двух пользователей → вход → пользователь A создаёт запись синхронизации → A читает
  своё состояние (1 запись) → B видит 0 записей, чтение записи A по id → 404, создание записи с `user=A` от имени B →
  400; тестовые пользователи удалены (каскадом удалены их записи, в коллекции 0 записей).
- **Секреты:** создан локальный `.env` (gitignored) со случайными `HUB_API_TOKEN` и `VAULT_TOKEN` (значения также в
  `C:\Users\thods\.config\omnicinema\env-values.txt`); те же `HUB_API_TOKEN` и `VAULT_TOKEN` заданы секретами GitHub
  репозитория `thodstein/omnicinema`.
- **Ключи TMDB / Kinopoisk / Trakt:** не заданы — их нельзя сгенерировать, это учётные записи провайдеров с подтверждением
  e-mail и регистрацией приложения; поля `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID` в `.env` оставлены пустыми и
  заполняются владельцем (при отсутствии ключей Hub работает без этих провайдеров: IPTV+EPG, TorrServer-потоки, Vault,
  ИИ-фиды, Shikimori, обновления, VPN, синхронизация аккаунта).

### 2026-12-27 — Готовность к работе: адрес PocketBase из UI + `VAULT_TOKEN` в compose

- **Flutter:** в карточке «Аккаунт и синхронизация» добавлено поле «Адрес PocketBase» (`account-server-field`) и кнопка
  «Сохранить адрес» (`account-server-save-button`): валидация схемы http/https, нормализация слэшей, сохранение в
  `SharedPreferences` (`account.pocketbase_url`) и в `PocketBaseClient` — сервер синхронизации можно указать без
  пересборки APK; widget-тест дополнен проверкой смены адреса.
- **Инфраструктура:** в `docker-compose.yml` для `omnicinema-hub` добавлен проброс `VAULT_TOKEN=${VAULT_TOKEN:-}` рядом с
  `HUB_API_TOKEN`.
- **Проверки:** `flutter analyze --no-pub` — 0 issues, `flutter test --no-pub` — 22/22, guard `all` — 7/7.

### 2026-12-27 — M7.2: защищённое хранение VPN-профиля (`flutter_secure_storage`)

- **Flutter:** добавлена зависимость `flutter_secure_storage ^11.2.0`; `VpnController` хранит sing-box JSON (ключи/UUID)
  не в `SharedPreferences`, а через `VpnConfigStore` → `SecureVpnConfigStore` (ОС-хранилище: Android Keystore /
  Windows DPAPI), ключ `vpn.singbox_config`; в тестах — `MemoryVpnConfigStore`. `main.dart` создаёт контроллер с
  безопасным хранилищем по умолчанию.
- **Проверки:** `dart format` — 2 файла; `flutter analyze --no-pub` — 0 issues; `flutter test --no-pub` — 22/22; guard
  `all` — 7/7.
- **Остаток M7:** Windows/Linux VPN-движок, генератор конфигов NahemVPN (WARP/VLESS Worker), проверка на arm64-устройстве.

### 2026-12-27 — M3 (часть 3): изолированный Vault API (`/vault/adult/catalog`)

- **`internal/vault`:** `Service` — поиск только по изолированным индексерам из
  `adult_vault_sources.torrent_indexers` (`pornolab`, `sukebei_nyaa`; сравнение без учёта регистра), жёсткое отсечение
  результатов с других трекеров и дублей magnet, `ErrEmptyQuery`, таймаут из манифеста; `Item` (`media_type=adult`,
  `category=adult`, `magnet_uri`, `tracker`, `seeders`, `size_bytes`) — никогда не попадает в общие `/catalog/*`.
- **API:** `GET /api/v1/vault/adult/catalog?q=&page=` — группа `/api/v1/vault` под `requireVaultToken`
  (`X-Vault-Token` сравнивается constant-time; пустой `VAULT_TOKEN` → 403, неверный/отсутствующий → 403, Bearer вместо
  Vault-токена не принимается; токен не логируется); 400 на пустой `q`/неверный `page`, 503 если Vault не настроен,
  200 → `{"items":[…],"page":N,"total":N}`. Конфиг: `VAULT_TOKEN` (env, `.env.example`), подключено в `cmd/hub/main.go`.
- **Тесты:** `internal/vault/vault_test.go` (изоляция индексеров, дубли, ошибки, пустой список индексеров),
  `internal/api/vault_test.go` (403 без/с неверным/несконфигурированным токеном, Bearer не открывает Vault, 200 с
  изолированным item, 400 на q/page).
- **Проверки:** `go vet ./...` PASS, `go test ./...` PASS (16 пакетов), guard `all` — 7/7.
- **Осталось по M3:** SQLite-кэш EPG, catch-up/timeshift, перевод субтитров, tube-адаптеры Vault (Q3).

### 2026-12-27 — M3 (часть 2): XMLTV EPG (gzip) в `/iptv/channels`

- **`internal/iptv/epg.go`:** `ParseXMLTV` (auto-gzip по magic-байтам, XMLTV `start/stop` с таймзонами `+0300/-0700`,
  пропуск битых записей, сортировка по времени), `Service.WithEPGURLs` + `fetchEPG` (частичные отказы допустимы,
  заглушки `REPLACE_WITH_*` пропускаются, лимит 48 МБ на файл), `applyEPG` — заполняет `current_program` и
  `next_program` у каналов по `tvg-id`; EPG-запросы идут через тот же split-tunnel клиент.
- **`cmd/hub/main.go`:** `iptv.NewService(...).WithEPGURLs(snap.Manifest.IPTVSources.EPGXMLTVURLs)`.
- **Тесты:** `epg_test.go` (gzip и plain XMLTV, таймзоны, битый XML, обогащение каналов current/next, канал без EPG).
- **Проверки:** `go vet ./...` PASS, `go test ./...` PASS (15 пакетов), guard `all` — 7/7.
- **Осталось по M3:** кэш EPG в SQLite (сейчас in-memory в TTL-кэше каналов), catch-up/timeshift, перевод субтитров,
  Vault API (`/vault/adult/catalog` + `X-Vault-Token`).

### 2026-12-27 — Лёгкая авторизация и синхронизация между устройствами (M4-часть)

- **Flutter:** `features/account/` — `PocketBaseClient`, `SyncSnapshot` (LWW, tombstone-удаления), `AccountController`
  (`SharedPreferences` + сессия, регистрация/вход/выход, `syncNow` pull→merge→push, `saveProgress`, `toggleFavorite`,
  `toggleWatchlist`, `setSetting`), карточка «Аккаунт и синхронизация» в настройках; `AppShell`/`OmniCinemaApp`/`main`
  прокидывают контроллер; `deploy/pocketbase/README.md` (коллекция `omnicinema_sync`), `docs/08_UPDATES_AND_VPN.md` §3.
- **Тесты:** `test/account_sync_test.dart` (LWW-слияние, логин/регистрация/ошибки, pull→merge→push, персистентность),
  widget-тест «account card logs in and syncs library across devices»; локально `flutter analyze --no-pub` — 0 issues,
  `flutter test --no-pub` — 22/22.
- **Ограничения:** запись прогресса/избранного из UI каталога/плеера появится вместе с M4/M5-экранами; сейчас API
  контроллера готов для них; коллекцию `omnicinema_sync` нужно создать в PocketBase (инструкция в deploy/pocketbase).

**Run 9** (push `e348e05`, лёгкая авторизация PocketBase + синхронизация): все 8 job'ов `success`; `auto-latest` и
ветка `updates` — build 9 (`released_at 2026-12-27T11:03:08Z`, raw-манифест — build 9).

**Run 10** (push `d821df1`, XMLTV EPG в `/iptv/channels`): все job'ы `success`, `auto-latest` и ветка `updates` — build 10
(`released_at 2026-12-27T11:15:53Z`).

**Run 11** (push `9347fd9`, Vault API): все job'ы `success`, `auto-latest` и ветка `updates` — build 11
(`released_at 2026-12-27T11:38:56Z`).

**Run 12** (push `32fe6b4`, VPN-профиль в `flutter_secure_storage`): все job'ы `success`, `auto-latest` и ветка
`updates` — build 12.

**Run 13** (push `1782bf7`, адрес PocketBase из UI + `VAULT_TOKEN` в compose): все job'ы `success`, `auto-latest` и ветка
`updates` — build 13.

### 2026-12-27 — Key-free fallback-провайдер метаданных `itunes_fallback`

- **`internal/providers/itunes`:** публичный iTunes Search API без ключей (`/search?term=&media=movie|tvShow&country=RU`,
  параллельные запросы) — фильмы (`itunes:movie:<trackId>`) и сериалы (`itunes:series:<collectionId>`), постеры
  апскейлятся `100x100bb → 600x600bb`, год из `releaseDate`, дедупликация, частичные отказы допустимы; тесты.
- **Манифест/провайдеры:** в `metadata_providers.movies_and_series` добавлен `itunes_fallback` (priority 4, enabled),
  зарегистрирован в `cmd/hub/main.go` (через split-tunnel клиент) — поиск `/catalog/search` отдаёт реальные фильмы и
  сериалы **без API-ключей** TMDB/KP/Trakt; при появлении ключей провайдеры работают вместе (приоритеты 1–4).
- **Проверки:** `go vet ./...` PASS, `go test ./...` PASS (17 пакетов), guard `all` — 7/7.

**Run 14** (push `1f63ad5`, key-free `itunes_fallback` провайдер): все job'ы `success`, `auto-latest` и ветка `updates` —
build 14.

### 2026-12-27 — M2: TTL-кэш динамических результатов `Resolver` (5 минут)

- **`internal/streams`:** `Resolver` получил потокобезопасный in-memory TTL-кэш (5 минут, TZ §2.1 «5 минут для
  динамических серий»): ключ — нормализованный запрос + `preferred_studio`; попадание в кэш не вызывает агрегаторы;
  возвращаемые срезы копируются (мутация результата не портит кэш); истёкшие записи перезапрашиваются; при
  `ttl <= 0` кэш отключается. Тест `cache_test.go` (кэш-хит, TTL 4/6 минут, мутация, отдельный ключ по озвучке).
- **Проверки:** `gofmt` чисто, `go vet ./...` PASS, `go test ./...` PASS (17 пакетов), guard `all` — 7/7.
- **Остаток M2:** HTTP/HLS-адаптеры Kodik/Rezka/Collaps/Alloha и реальный fallback-поток при `seeders < 5` (сейчас
  торренты с малым числом сидов корректно демотируются, но HTTP-кандидатов пока нет), живые интеграционные проверки.

**Run 15** (push `cf2e84b`, TTL-кэш `Resolver` 5 минут): все job'ы `success`, `auto-latest` и ветка `updates` — build 15.

### 2026-12-27 — M2: матрица fallback `healthy torrent → HTTP/HLS → low-seed torrent`

- **`internal/streams`:** интерфейс `Balancer` (`ID`, `Search → []StreamOption`) и `Resolver.WithBalancers(...)`:
  балансеры опрашиваются параллельно с торрент-агрегаторами в том же жёстком таймауте, с health-трекингом и
  circuit breaker; у HLS/HTTP-опций валидируется `play_url` (только `http(s)://`), нормализуются `provider_name`,
  `source_id`, `source_type` (по умолчанию `hls`), `LowSeeders=false`, `health_score` по `Resolution_Weight` и латентности;
  работает режим «только балансеры» (без торрент-агрегаторов). Сортировка по матрице ТЗ: здоровые торренты (≥5 сидов) →
  HTTP/HLS-балансеры → торренты с `seeders < 5`; кэш 5 минут покрывает и результаты балансеров.
- **Тесты:** `balancers_test.go` — порядок healthy torrent → HLS → low-seed torrent, фильтрация невалидных URL,
  балл HLS, кэш, только-балансеры, изоляция отказа (circuit breaker) и ошибка при отказе всех источников.
- **Проверки:** `go vet ./...` PASS, `go test ./...` PASS (17 пакетов), guard `all` — 7/7.
- **Остаток M2:** конкретные сетевые адаптеры Kodik/Rezka/Collaps/Alloha (парсеры внешних API после сверки актуальных
  эндпоинтов; требуют `base_url` в манифесте) — подключаются через `WithBalancers` без изменения ядра; SQLite-кэш.

**Run 16** (push `70999a0`, матрица fallback с `Balancer`): все job'ы `success`, `auto-latest` и ветка `updates` — build 16.

### 2026-12-27 — M2: рабочий key-free MP4-балансер `itunes_preview`

- **`internal/balancers`:** `ITunesPreview` реализует `streams.Balancer` поверх публичного iTunes Search API
  (`/search?term=&media=movie&entity=movie&country=RU`, endpoint из манифеста `itunes_fallback`, без ключей): возвращает
  официальные трейлеры/превью-потоки `mp4` (`play_url` только http(s), `Quality=SD`, `provider_name=itunes_preview`,
  `source_id=itunes_preview:<trackId>`), пустой запрос и HTTP-ошибки — с понятными ошибками; тесты.
- **Интеграция:** в `cmd/hub/main.go` балансер подключён к `Resolver.WithBalancers(...)` при включённом
  `itunes_fallback` — `POST /api/v1/streams/resolve` теперь реально отдаёт HTTP/MP4-кандидатов без ключей и ставит их
  между здоровыми торрентами и торрентами с `seeders < 5` по матрице fallback.
- **Проверки:** `gofmt` чисто, `go vet ./...` PASS, `go test ./...` PASS (18 пакетов), guard `all` — 7/7.
- **Остаток M2:** адаптеры Kodik/Rezka/Collaps/Alloha (нужна сверка актуальных API источников + `base_url` в манифесте),
  SQLite-кэш.

**Run 17** (push `5ae6423`, key-free MP4-балансер `itunes_preview`): все job'ы `success`, `auto-latest` и ветка `updates` —
build 17 (`released_at 2026-12-27T13:41:24Z`).

### 2026-12-27 — M2: персистентный SQLite-кэш (ModernC, без CGO)

- **`internal/cache`:** `Store` на `modernc.org/sqlite` (v1.64, чистый Go, CGO_ENABLED=0 совместим): таблица
  `kv_cache(key TEXT PK, value BLOB, expires_at INTEGER)`, WAL + `busy_timeout(5000)`, `Open/Get/Set/DeleteExpired/Close`,
  ленивое удаление истёкших записей, `ttl <= 0` удаляет ключ, автосоздание каталога, `ErrEmptyPath`; тесты (upsert,
  истечение по часам, персистентность после reopen, очистка, валидация).
- **`internal/streams`:** `Resolver.WithCacheStore(*cache.Store)` — write-through/read-through второго уровня поверх
  5-минутного in-memory TTL: результаты `/streams/resolve` переживают перезапуск Hub (JSON-сериализация `StreamOption`,
  ключ `resolve:<запрос>|<озвучка>`); тест `sqlite_cache_test.go` (новый экземпляр `Resolver` с тем же файлом БД
  отдаёт кэш без вызова провайдеров, все поля `StreamOption` сохраняются).
- **`cmd/hub/main.go`:** при старте открывается `CACHE_DB_PATH` (`cache.Open`), передаётся в `Resolver.WithCacheStore`,
  фоновая очистка `DeleteExpired` раз в час, закрытие по сигналу; при ошибке открытия — предупреждение и работа на
  in-memory кэше (без падения Hub).
- **Проверки:** `gofmt` чисто, `go vet ./...` PASS, `go test ./...` PASS (19 пакетов), guard `all` — 7/7.
- **Остаток M2:** сетевые адаптеры Kodik/Rezka/Collaps/Alloha (нужна сверка актуальных API источников и `base_url` в
  манифесте; key-free `itunes_preview` уже подключён), живые интеграционные проверки Prowlarr/JacRed/TorrServer
  (Docker на машине отсутствует — BLOCKED локально, контракты покрыты httptest-тестами).

### 2026-12-28 — M2: адаптеры Kodik / Rezka / Collaps / Alloha + параллельный resolve + MatriX.153

- **`internal/balancers`:** добавлены 4 сетевых адаптера с реальными схемами ответов (сверены с живыми API и текущими
  `lampac-nextgen`/`alpac_source`):
  - `kodik.go`: `GET /search` (токен из `KODIK_TOKEN`, поиск по title/imdb, фильтр точных совпадений) → iframe →
    `app.player_single.<hash>.js` / `app.player.<hash>.js` → `POST {player_host}/ftor`, декодирование rot18+base64
    (поддержаны старый и новый `{"links":{...}}` формат), выбор фильма/сезона/серии/озвучки, HLS-опции.
  - `rezka.go`: HTML-поиск `/search/`, карточка `/{id}-slug.html`, `POST /ajax/get_cdn_series/`
    (`get_movie`/`get_stream`), base64-декодер с мусорными маркерами и APK-алгоритмом (21 символ), выбор озвучки,
    субтитры `.vtt`, авто-перебор `mirrors` при сетевых ошибках/403/429/5xx (`mirror_auto_resolve`), `REZKA_COOKIE`.
  - `collaps.go`: `/list?token=&name=`, `iframe_url` (fallback `embed_host/embed/movie/{id}`), разбор
    `makePlayer({...})` (source/hls/dash/audio/cc) и `seasons: [...]` (серии, озвучки, cc), HLS/DASH-опции.
  - `alloha.go`: v2 `/movies/name/list` и `/movies/search?imdb=` с Bearer (`ALLOHA_TOKEN`), `/movies/token/{token}`,
    `/direct?secret_token=&token_movie=&translation=&season=&episode=` (`ALLOHA_SECRET_TOKEN`, `ALLOHA_PUBLIC_IP`),
    выбор default `hlsSource`, качества/озвучки/дорожки субтитров.
- **Контракты/манифест/конфиг:** `HTTPBalancer` расширен `base_url`, `mirrors`, `player_host`, `link_host`,
  `embed_host`, `origin`, `token_env`, `secret_token_env`, `cookie_env`; валидация endpoint'ов в `Validate`; в
  `sources.manifest.json` прописаны фактические адреса и env-имена; `config.Config` читает `KODIK_TOKEN`,
  `COLLAPS_TOKEN`, `ALLOHA_TOKEN`, `ALLOHA_SECRET_TOKEN`, `ALLOHA_PUBLIC_IP`, `REZKA_COOKIE`; `.env.example` и
  `docker-compose.yml` пробрасывают эти переменные; `openapi.yaml` расширен `source_type: dash`.
- **Ядро `internal/streams`:** `RequestBalancer` (полный `ResolveRequest`), исправлен `Resolver.Resolve` — торрент-
  агрегаторы и балансеры теперь запускаются **в одном errgroup параллельно** (раньше балансеры ждали searchers и могли
  не уложиться в 4.5 с); ключ кэша включает `imdb_id/year/season/episode/category`.
- **TorrServer MatriX.153:** клиент переведён на актуальный протокол `POST /torrents` (`action: list/add/drop`), поля
  нового ответа (`stat` числом, `connected_seeders`, `total_peers`, `file_stats`, float-скорости), при
  `file_index=0` автоматически выбирается самый крупный видеофайл (id из `file_stats`), полный fallback на старые
  `/torrent/add`, `GET /torrents`, `/torrent/remove`; `TorrentStream.Files` отдаёт список файлов.
- **Тесты:** unit-тесты для всех 4 адаптеров (httptest-фикстуры: Kodik movie/series + rot18, Rezka movie/series + сломанное
  первое зеркало + cookie, Collaps movie/series + fallback embed host, Alloha movie/series + imdb + direct params,
  ошибки отсутствующих токенов/пустые результаты), тест MatriX API и авто-выбора файла; live-тесты под env-флагами
  (`internal/torrents/live_test.go`, `internal/streams/live_test.go`, `internal/balancers/live_test.go`).
- **Живые интеграционные проверки (нативные бинарники вместо Docker):**
  - TorrServer `MatriX.153` (Windows exe, порт 18090): `add` легального Big Buck Bunny магнита → `list` → авто
    `file_index=2` (`Big Buck Bunny.mp4`, 3 файла) → `GET /stream?...&index=2&play` HTTP 200 → `drop` (список пуст) —
    PASS.
  - Prowlarr `3.2.1.5871` (Windows core, порт 9696): `/ping` OK, API v1 `/api/v1/search?query=matrix` с `X-Api-Key` —
    HTTP 200, `ProwlarrClient.Search` — PASS (0 результатов, т.к. индексаторы не настроены).
  - JacRed `3.21.1` (Windows x64, порт 9117): `GET /api/v1.0/torrents?search=matrix` — HTTP 200, клиент — PASS
    (0 результатов без трекеров).
  - Live Kodik: `KODIK_TOKEN` из локального `.env` (публичный токен, не в репозитории) → 9 HLS-опций по запросу
    «Мастер и Маргарита», PASS. Live Collaps: 1 HLS-опция по «Дюна» (2021), PASS. Live Alloha: поиск по «Дюна»
    (2021) возвращает карточку (8 озвучек), PASS; direct-поток требует `ALLOHA_SECRET_TOKEN` владельца.
  - Hub e2e (`go build ./cmd/hub`, порт 18080, реальные TorrServer/Prowlarr/JacRed/PocketBase + live-адаптеры):
    `POST /api/v1/streams/resolve` по «Мастер и Маргарита» вернул 10 опций (`kodik: 9`, `collaps_adapter: 1`) за
    ~4.5 с (частичный результат при недоступных Rezka/Alloha direct) — PASS; `/api/v1/health` — 11 провайдеров,
    включая все 5 балансеров.
  - **Ограничения:** Rezka.ag/hdrezka.ag недоступны с машины разработки по сети (TCP timeout, геоблок; для живой
    проверки нужен Xray/VPN — формат сверен с актуальным `lampac-nextgen`, покрыт unit-тестами и фикстурами);
    Alloha direct требует недоступный нам `ALLOHA_SECRET_TOKEN`; Docker локально отсутствует — вместо него
    использованы нативные Windows-бинарники.
- **Локальные секреты:** токены `KODIK_TOKEN`, `COLLAPS_TOKEN`, `ALLOHA_TOKEN`, `ALLOHA_PUBLIC_IP` добавлены только в
  локальный `.env` (gitignored), в репозиторий не попадают; значения — публичные токены из открытых адаптеров.
- **Проверки:** `gofmt -l .` чисто, `go vet ./...` PASS, `go test ./...` PASS, `flutter analyze --no-pub` 0 issues,
  `flutter test --no-pub` 22/22, `node scripts/oc-guard.mjs all` — 7/7, `prettier --check` — PASS.

### 2026-12-28 — M1 завершён + расширение ключевых источников (MyDramaList, TMDB kids, oEmbed, xref, hot reload, TVMaze/Jikan/Dailymotion/YouTube/Eporner/YTS/AniLibria/Kitsu/AniList)

- **M1.2 метаданные:**
  - `internal/providers/mydramalist`: HTML-адаптер `mydramalist_adapter` (`GET {base_url}/search?adv=titles&q=`,
    фильтрация людей/статей по `id="mdl-N"`, разбор постеров/года/типа/оценки, best-effort детали top-2: Native Title +
    Content Rating, таймаут деталей 1.5 с, лимит 2 МиБ); `base_url` в манифесте `https://mydramalist.com`; 11 тестов.
    LIVE curl: поиск/детали HTTP 200 (периодически сервер медленно отдаёт тело — деградация в ошибку без падения Hub).
  - `internal/providers/tmdb`: `NewKids` (`tmdb_kids`, категория `kids`): поиск `/search/multi` + конкурентное
    обогащение `/movie/{id}/release_dates` и `/tv/{id}/content_ratings` (до 12 кандидатов, лимит 4), полка «Детям» из
    `/discover/movie` (certification.lte=PG, region=US) и `/discover/tv` (без недокументированных TV-cert-параметров,
    финальная проверка per-item). Fail-closed: только US/RU, медиа-специфичные наборы (`G/PG` для фильмов,
    `TV-Y/TV-Y7/TV-G` для ТВ, `0+/6+` для РФ; чужие страны и plain G/PG для ТВ отклоняются). `tmdb_kids` добавлен в
    манифест с `base_url`/`language` и зарегистрирован в `buildProviders` при наличии `TMDB_API_KEY`. LIVE TMDB
    BLOCKED локально (DNS `api.themoviedb.org` → 127.0.0.1, ключа нет) — контракт сверен с OpenAPI TMDB.
  - `internal/providers/tvmaze` (`tvmaze`, сериалы, `https://api.tvmaze.com/search/shows?q=`, IMDB id/постер/год) и
    `internal/providers/jikan` (`jikan`, дорамы/аниме, `https://api.jikan.moe/v4/anime?q=&limit=&sfw=true`, русские
    названия из `titles`, fallback постеров) — key-free, тесты httptest; LIVE с машины BLOCKED (timeout/transport).
    Оба зарегистрированы в манифесте и `buildProviders`.
- **M1.3 кросс-ссылки ID:** `cache.Store` таблица `xref_links` + `UpsertXRef` (транзитивное слияние
  imdb ↔ tmdb ↔ kp, один канонический ряд), `LookupXRef`, `CountXRefs`, персистентность после reopen; `catalog.finalize`
  обогащает карточки ID из xref (2 прохода) и дедуплицирует по ним, затем `title+year+media_type`; тесты cache/catalog
  (3 провайдера → одна карточка с TMDB/KP/IMDB, свежий Service читает xref из SQLite).
- **M1.4 oEmbed:** `internal/ai/oembed.go` — шаблон `oembed_url` с `{url}` (QueryEscape) и generic discovery
  `<link rel="alternate" type="application/json+oembed">`/`text/xml+oembed`, JSON/XML ответы, лимит 1 МиБ,
  параллельность 8, ошибки/таймауты не ломают фид, существующие Title/ThumbnailURL не перезаписываются; `Entry`
  расширен `AuthorName/AuthorURL/ProviderName/OEmbedURL`; `Provider.WithOEmbed/WithOEmbedDiscovery`; тесты httptest.
  В манифест добавлено поле `AIFeed.oembed_url` с валидацией; `main.go` передаёт шаблоны из манифеста.
- **Горячая смена манифеста:** `manifest.Loader.Subscribe/notify` (callback только после успешного RefreshRemote/Refresh,
  ошибка не уведомляет, unsubscribe), `catalog.Service.SetProviders` (снимок провайдеров под RWMutex, версия кэша,
  сброс in-memory кэша), `streams.Resolver.SetBalancers` (RW-снимок балансеров, сброс кэша, версия ключа); в
  `cmd/hub/main.go` подписка пересобирает метаданные-провайдеры и балансеры без рестарта; тесты loader/catalog/streams/
  `cmd/hub/main_test.go`.
- **Расширение источников (сверх M1):**
  - `internal/providers/dailymotion` (`dailymotion_concerts`, `dailymotion_clips`): key-free Data API
    `https://api.dailymotion.com/videos?search=&fields=...` (LIVE 200, поиск «live concert»/«music video» работает;
    карточки `dailymotion:<id>` с `source_url`, постером, годом); `metadata_providers.concerts/clips` в манифесте.
  - `internal/balancers/dailymotion` (`dailymotion`): `RequestBalancer`, резолвит HLS/MP4 из
    `{player_base_url}/player/metadata/video/{id}` по `media_id`/`source_url` (зарегистрирован в `buildBalancers` при
    наличии Dailymotion-провайдера); `ResolveRequest.SourceURL`, `MediaCard.SourceURL` в контракте/openapi.
  - `internal/providers/mediafeeds` + `media_feeds` в манифесте: категории `concerts` (YouTube RSS: NPR Music, KEXP,
    Audiotree, Cercle, COLORS, Boiler Room, ARTE Concert, Domino Recording Co.) и `clips` (Postmodern Jukebox,
    Pomplamoose, Vevo) с `oembed_url` YouTube; нормализация в `MediaCard` (`media_type: concert|clip`, `category`,
    `source_url`), per-feed таймаут 3 с, placeholder skip; тесты. LIVE YouTube BLOCKED локально (нужен VPN), RSS-URL/
    каналы сверены с открытыми списками.
  - **Дополнительные key-free источники (LIVE-проверены 2026-12-28):**
    - `internal/providers/yts` + `internal/balancers/yts`: YTS API `https://movies-api.accel.li/api/v2` (новая база
      после миграции с `yts.gg`), карточки `yts:<id>` с `imdb_code`/`mpa_rating`/`rating` (`rating_source=yts`),
      fail-closed фильтр `certifications_allowlist` для `kids` (`yts_kids`, `genre: animation`), торрент-балансер
      строит magnet из `torrents[].hash` и резолвит `seeds/quality/size_bytes` (торрент-опции от балансеров теперь
      принимаются `Resolver` с проверкой magnet); `movies_and_series`.
    - `internal/providers/anilibria` + `internal/balancers/anilibria`: `https://anilibria.top/api/v1/app/search/releases`
      и `/api/v1/anime/releases/{id|alias}`, `age_rating.label` fail-closed, `is_adult` → `18+`, geo-block исключается,
      HLS-балансер отдаёт `episodes[].hls_480/720/1080` по `episode` (LIVE resolve: 2 потока 720p/SD для релиза 3401).
    - `internal/providers/kitsu` (`https://kitsu.io/api/edge`, `filter[categories]=kids` для детей, `ageRating`
      fail-closed, `averageRating/10` → `rating`) и `internal/providers/anilist` (GraphQL `https://graphql.anilist.co`,
      `isAdult: false`, `averageScore/10` → `rating`, `siteUrl` → `source_url`); `kitsu_kids` в манифесте.
    - В `MediaCard`/openapi добавлены нейтральные `rating`/`rating_source` (не искажают `rating_tmdb`/`rating_kp`);
      TVMaze/Jikan также маппят рейтинг и проверяют постер (http(s)); Kitsu `include=categories` убран (не используется
      и сильно замедлял ответ); `providers/yts` и `providers/anilibria`/`kitsu`/`anilist` без захардкоженных доменов.
  - **Безопасность/инварианты (по итогам security-review):**
    - `/streams/resolve`: лимиты/валидация `title/original_title/media_id/imdb_id/source_url/preferred_studio`,
      `source_url` только `http(s)` без userinfo, `category` из `KnownCategories` с запретом `adult`, проверка
      `year/season/episode/profile_type` (openapi синхронизирован); Dailymotion/AniLibria/EPorner/YTS извлекают только
      строгие id; URL-поля карточек и Vault-элементов проверяются на `http(s)`.
    - Vault-изоляция: `Resolver.SetExcludedTrackers` (isolated_vault + adult_vault_sources.torrent_indexers) исключает
      adult-трекеры из общего resolve и кэша; `vault.Service.SetAdapters/SetIsolatedIndexers` для hot reload, адаптеры
      регистрируются только по allowlist `http_adapters`; ошибки Vault санитизируются (без upstream URL/query);
      openapi Vault security = Bearer AND VaultToken.
    - Hot reload пересобирает провайдеры, балансеры, Vault-адаптеры, Kids allowlist (`SetKidsAllowlist` с пересечением
      с белым списком ТЗ) и namespace персистентного SQLite-кэша (`manifest_version + sha256(raw)[:8]` для catalog и
      resolver) — устаревшие записи не отдаются после рестарта/перечитывания; `manifest.Validate` требует строгий
      `http(s)` URL с хостом, allowlist детей только из ТЗ, `base_url`/`player_base_url` для типизированных провайдеров,
      allowlist `tube_adapters`.
    - oEmbed SSRF-защита: `ValidateOEmbedTarget` (loopback/private/link-local/локальные имена/DNS-в-приватный IP,
      проверка каждого redirect, запрет userinfo), `AllowPrivateHosts` только для httptest; `ai.toCard` и `mediafeeds`
      фильтруют не-http(s) URL.
    - Тесты: stream isolation/namespace/torrent-балансер, vault hot-swap/санитизация, manifest strict URLs/kids/adapters,
      API resolve validation, oEmbed SSRF, Dailymotion traversal; live AniList/Kitsu/YTS/AniLibria проверены.
    - **Дополнительно по ревью (follow-up):** балансеры получили `AppliesTo` (YTS — только фильмы, AniLibria/Dailymotion —
      только по id/URL), «ничего не найдено» возвращается пустым успехом без удара по circuit breaker; health-ключи
      разведены (`catalog:*`, `balancer:*`), `/health` показывает динамические состояния; YTS фильтрует по `year`/`imdb_id`;
      `tmdb_kids` Home проверяет жанры локально и смотрит до 20 кандидатов на тип; сеттеры `catalog.Service` и
      `streams.Resolver` публикуют конфиг/версию/сброс кэша атомарно, `SetExcludedTrackers` меняет генерацию
      persistent-кэша; hot reload применяет runtime-настройки до новых провайдеров/балансеров, IPTV обновляется
      (`iptv.Service.SetSources`), `warmShelves` стартует после cache/runtime; `manifest.Loader` не уведомляет при
      неизменившемся манифесте (remote и local); лимит JSON-тела 64 КиБ (413); oEmbed в `media_feeds` вызывается только
      для записей с пустым title/thumbnail; fallback-id для записей фида без id; openapi описывает `VaultItem` и
      `all` в категориях resolve; Rust guard синхронизирован (concerts/clips, media_feeds, tube_adapters, kids
      allowlist, типизированные провайдеры).
  - `catalog.KnownCategories` и openapi: `concerts`, `clips`; MediaCard enum `concert`/`clip`; guard Rust `CATEGORIES`
    расширен.
  - **Vault 18+:** `internal/vault` — интерфейс `Adapter` + `WithAdapters`, параллельный merge изолированных
    Prowlarr-индекеров и tube-адаптеров (partial failure tolerant, строгая фильтрация не-isolated трекеров),
    `Item` расширен `EmbedURL/PosterURL/Provider/Duration`; `Eporner` adapter (`eporner_tube`,
    `https://www.eporner.com/api/v2/video/search/?query=&page=1&per_page=30&format=json`, метаданные + embed, только
    Vault-сервис/`/api/v1/vault/*`, регистрируется из `adult_vault_sources.tube_adapters`); Q3-заглушки
    `tube_adapter_1/2` заменены реальным адаптером. LIVE Eporner BLOCKED локально (сеть), контракт сверен с реальными
    фикстурами открытых реализаций; unit-тесты adapter/vault (изоляция, merge, partial failure).
- **Проверки (локально, финальный прогон):** `gofmt -l .` — пусто; `go vet ./...` PASS; `go test ./...` PASS (все
  пакеты backend, включая cache/catalog/manifest/streams/vault/providers/{yts,anilibria,kitsu,anilist,dailymotion,
  mediafeeds,mydramalist,tvmaze,jikan}/balancers/cmd-hub); Flutter `dart format --output=none --set-exit-if-changed
lib test` — 0 changed, `flutter analyze --no-pub` — 0 issues, `flutter test --no-pub` — 22/22; `node scripts/oc-guard.mjs
all` — 7/7 (manifest warnings: только 3 ожидаемых `REPLACE_WITH_*` в AI-фидах; Q3 warning снят); prettier check PASS;
  plugin syntax 3/3. Hub e2e smoke (собранный `cmd/hub`, порт 18092): `/health` 200, `category=movies`/kids-поиск и
  kids-home отдают реальные карточки (AniList rating, Kitsu kids PG, YTS animation shelf), `/streams/resolve` с
  `media_id=anilibria:3401` вернул 2 HLS-потока (720p/SD), `category=adult` → 400, Vault без `X-Vault-Token` → 403;
  `media_feeds` при заблокированном YouTube деградирует по таймауту 3 с, не ломая остальные источники.
- **Ограничения/BLOCKED (честно):** локальная сеть блокирует/периодически рвёт YouTube/TVMaze/Jikan/Eporner/TMDB
  (DNS-hijack) и часть запросов к Cloudflare-edge (YTS/Kitsu/AniList/Dailymotion — intermittent `wsarecv`/timeout);
  для стабильной live-работы нужен VPN/Xray или `PARSER_PROXY_URL` (прокси-контур split-tunnel уже поддержан);
  Dailymotion Data API проверялся LIVE 200, player metadata endpoint локально недоступен; Docker локально отсутствует
  (BLOCKED, вместо него нативные бинарники M2 и smoke Hub).
- **Секреты:** новых секретов в репозитории нет; `.env` gitignored; `guard secrets` OK (+1 предупреждение о локальном
  `.env`).

### 2026-12-28 — RU-локализация (субтитры + голос), OpenSubtitles v3, Internet Archive

- **Цель:** для фильмов/сериалов/клипов из источников без русской локализации — автоматический перевод на
  русский: субтитры и/или озвучка (voice-over) на выбор пользователя (`subtitles` / `voice` / `both` / `off`),
  с настраиваемым голосом и скоростью. План сохранён в `docs/09_RU_LOCALIZATION.md` (включая будущие шаги P8).
- **Открытый код переводчика (вшит в Hub):** `internal/subtitles/bergamot` — Bergamot/Marian NMT (MPL-2.0,
  WebAssembly) через `github.com/KSpaceer/gobergamot` (Apache-2.0) + `wazero`; чистый Go, без CGO/Python.
  Встроенная en→ru модель в `models/enru/` (`go:embed`, 17.1+3.0+0.9 МБ, SHA-256 в тесте); внешние пары — по
  URL+SHA-256 из манифеста; in-memory кэш 4000 строк; пул 2 воркера.
- **Субтитры:** `internal/subtitles` — SRT/VTT/ASS parse/render (ASS сохраняет стили/события/префиксы),
  кодировки CP1251/CP1252/UTF-8, перевод только текстовых сегментов с сохранением HTML/ASS-тегов, `\N`, таймингов;
  `StremioProvider` для `subtitle_sources` (OpenSubtitles v3 `https://opensubtitles-v3.strem.io`: movie/series
  JSON, LIVE 240 субтитров на «Матрицу» (4 rus), 464 на S01E01 «Игры престолов»; ранжирование ru→en→другие,
  дедупликация, лимит 5 МБ, SSRF-валидация, таймауты 25–35 с).
- **Голос:** `internal/tts` — Piper TTS (адаптированная MIT-обёртка `amitybell/piper`: встроенные бинарники
  Windows/Linux через Go-модули `piper-bin-*`, `installArc`; `exec.CommandContext`, `--length_scale`), WAV
  parse/encode/resample, `BuildVoiceTimeline` (подгонка скорости реплик под окно cue, пропуск музыки/титров,
  микс в общий WAV, прогресс, лимит длительности), менеджер голосов (архив tar.gz + SHA-256, безопасная
  распаковка, предустановленный каталог). Русский голос `ru-irinia-medium` (LIVE: 22 050 Гц, 308 744 байт = 7 с;
  `length_scale=0.7` ускоряет; новые HF-голоса несовместимы со старым бинарником — P8).
- **Оркестратор/API:** `internal/localization` — очередь job'ов (max_jobs), персистентные `job.json` и артефакты
  в `LOCALIZATION_DIR`, `OpenArtifact` с allowlist/`http.ServeContent` (Range 206), деградация (без переводчика —
  оригинальные субтитры в `subtitles/both`; без TTS — субтитры в `both`, ошибка в `voice`), IMDB lookup через YTS
  при поиске по названию. Маршруты: `GET /localization/config`, `GET /subtitles/search`,
  `POST /subtitles/translate`, `POST /localization/jobs`, `GET /localization/jobs/{id}`,
  `GET /localization/files/{id}/{name}`; Bearer-auth; лимит JSON 2 МБ; openapi-схемы и пути добавлены.
- **Internet Archive (крупный источник без ру-локализации):** `providers/internetarchive` +
  `balancers/internetarchive` — `advancedsearch.php` по коллекциям `feature_films` (30 775),
  `moviesandfilms` (114 709), `animationandcartoons` (16 698); карточки `ia:<id>`; `/metadata/{id}` → прямые MP4
  (`source_type=mp4`, качество по height); `AppliesTo` только фильмы; добавлен в манифест/guard. LIVE:
  поиск `dracula` → 40 карточек, resolve `ia:ninja-connection` → `https://archive.org/download/ninja-connection/Ninja-Connection.mp4`.
- **Манифест/конфиг/hot reload:** `subtitle_sources` + `localization` (target ru, translation engine bergamot,
  tts piper, голос `ru-irinia-medium` с SHA-256, лимиты max_cues 3000 / 1 МиБ / max_jobs 2 / TTL 24 ч);
  `LOCALIZATION_DIR` (env, по умолчанию `data/localization`); Go-валидация и Rust guard; hot reload пересобирает
  провайдеры субтитров/переводчик/TTS; открытый `/localization/config`.
- **Flutter:** `features/localization/*` — модели, API-клиент, `SharedPreferencesHubSettingsStore`
  (`flutter_secure_storage` для токена), `LocalizationController` (настройки, поиск, запуск job, опрос,
  превью субтитров), экран «RU-локализация» (Hub URL/токен, IMDb/название/сезон/серия, выбор субтитра, режимы
  `Выкл/Субтитры/Голос/Субтитры+голос`, голос, скорость, прогресс, ссылки/копирование), карточка в настройках;
  тесты 26/26.
- **Проверки:** backend `gofmt -l .` чисто, `go vet ./...` PASS, `go test ./...` PASS (все пакеты, включая
  `subtitles`, `subtitles/bergamot` с реальным WASM-переводом, `tts`, `localization`, `providers/internetarchive`,
  `balancers`); Linux cross-build `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...` PASS; Flutter
  `dart format` 0 changed, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` 26/26; `oc-guard all` 7/7
  (13 путей openapi), plugin syntax 3/3, prettier PASS.
- **Live-smoke Hub (порт 18093):** `/localization/config` → enabled, голос `ru-irinia-medium`;
  `/subtitles/search?imdb_id=tt0133093` → 80 кандидатов за 0.9 с (русские первыми); `/subtitles/translate`
  → русский текст за 2.5 с; job `mode=both` (SRT en → голос, 7 с) → `done` за 2.7 с, `subs.ru.srt` с сохранёнными
  таймингами и `voice.ru.wav` 308 744 байт (RIFF, 206 на Range); Internet Archive search/resolve LIVE.
- **Ограничения/BLOCKED:** голосовой режим — voice-over (без микса с оригиналом и без интеграции в плеер до M5);
  голос 58 МБ скачивается при первом использовании (в рабочем окружении предустановлен в
  `data/localization/voices/ru-irinia-medium`, каталог gitignored); OpenSubtitles v3 иногда отвечает медленно
  (входит в таймауты/деградацию); Docker локально отсутствует (compose — BLOCKED; CI docker build проверит).
- **CI:** run `52186509852` (push `0422b42`): все job'ы `success` (guards, hub/Docker, client-test, Android APK, Windows,
  Web/PWA, publish), `auto-latest`/`updates` — build 24 (`released_at 2026-12-27T23:20:32Z`).
- **Секреты/лицензии:** новых секретов нет; вендоренные/скопированные компоненты с открытыми лицензиями:
  gobergamot (Apache-2.0), Bergamot (MPL-2.0), wazero (Apache-2.0), Piper/amitybell/piper (MIT,
  `internal/tts/LICENSE-piper-mit.txt`), модель en→ru (Mozilla/Marian), Piper voice `ru-irinia-medium` (rhasspy
  piper release). Модель en→ru лежит в репозитории (~21 МБ), голос — скачивается/кэшируется.

### 2026-12-28 — M3 завершён (EPG SQLite, catch-up) + M4.6 каталог в Flutter (Hub API-клиент, витрины, поиск, потоки)

- **M3.2 завершение — SQLite-кэш EPG:** `iptv.Service.WithCacheStore(*cache.Store)`, `fetchEPG` читает/пишет
  каждый XMLTV-источник в `kv_cache` под ключом `iptv:epg:v1:<sha256(url)>` с TTL каналов; при рестарте Hub
  программы применяются из SQLite без сетевого запроса (тест `TestServiceEPGPersistentSQLiteCacheAcrossRestarts`).
  `cmd/hub/main.go` подключает общий `cacheStore` к IPTV.
- **M3.6 catch-up/timeshift-метаданные:** M3U-атрибуты `catchup`, `catchup-days`, `catchup-source`, `timeshift`
  парсятся в `Channel.Catchup{Enabled,Type,Days,Source,TimeshiftHours}`, `catchup=disabled` отключает архив,
  поля объединяются при слиянии дублей каналов и отдаются в `GET /iptv/channels` (тест `TestParseM3UCatchupMetadata`).
- **M4.6 Hub API-клиент (Flutter):** `apps/client/lib/api/hub_models.dart` (`MediaCard`, `CatalogShelf`,
  `ResolveRequest`, `StreamOption`, `TorrentStreamResult`) и `omni_hub_client.dart` (`catalogHome`, `catalogSearch`,
  `resolveStreams`, `torrentStream`, Bearer-auth, таймауты, русские ошибки из JSON `error`).
- **M4 каталог в UI:** `features/catalog/catalog_controller.dart` — профиль `standard/kids`, категории, витрины,
  поиск, последовательности запросов (защита от гонок), резолв потоков карточки, признак необходимости
  RU-локализации (`has_ru_subs`/`voice_studio` отсутствуют), открытие прямого HTTP-потока и торрента через TorrServer
  (`device_class` mobile/desktop/tv), авто-перезагрузка при смене настроек Hub. `ui/home_screen.dart` заменяет
  заглушку адаптивным каталогом: поиск, чипы профиля/категорий, горизонтальные полки, шторка карточки со списком
  потоков (качество, сиды, RU-субтитры/озвучка), запуск торрента/прямого потока, копирование URL, кнопка
  «RU-локализация» с предзаполнением IMDb/названия/года в `LocalizationScreen`; при отсутствии подключения —
  онбординг «Подключите Go Hub». `main.dart`/`app.dart`/`app_shell.dart` создают и прокидывают `CatalogController`.
- **Проверки:** backend `gofmt` чисто, `go vet ./...` PASS, `go test ./...` PASS, Linux cross-build PASS;
  Flutter `dart format` 0 changed, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **30/30**
  (новые тесты `catalog_test.dart`: API-клиент, контроллер, HomeScreen/шторка/онбординг); `oc-guard all` 7/7,
  prettier PASS.
- **Ограничение:** встроенный плеер ещё не реализован (M5.1–M5.3): после запуска торрента/прямого потока URL
  показывается и копируется (можно открыть во внешнем плеере), подключение media_kit/ExoPlayer и RU-дорожек —
  следующая задача M5.

### 2026-12-28 — M4.3–M4.5, M5 (плеер, загрузки, IPTV, RU-дорожки), M6.1–M6.3 (профили, Vault), маркеры интро

- **M4.3 Drift:** `apps/client/lib/data/app_database.dart` (WatchProgress, Bookmarks, AppSettings, DownloadTasks,
  LocalizationCache; `schemaVersion=2` с миграцией v1→v2, `PRAGMA foreign_keys=ON`), `library_repository.dart`
  (история/закладки/настройки/загрузки/кэш локализации; профиль `vault` отклоняется), `app_database_opener*.dart`
  (Mobile/Desktop `NativeDatabase`; Web `WasmDatabase.open` + `web/sqlite3.wasm` + `web/drift_worker.js` из drift
  2.36.0). Тесты: `library_repository_test.dart` (5 тестов, включая миграцию v1-файла). `AccountController` получил
  опциональный `LibraryRepository`: LWW-снимок зеркалируется в Drift, прогресс из облака материализуется в
  историю (тест в `account_sync_test.dart`).
- **M4.5 D-Pad/клавиатура:** тема с focus/hover-токенами, `FocusTraversalGroup` в HomeScreen, Ctrl+K → поиск,
  `PlayerScreen` обрабатывает Space/Esc/стрелки/M/F и Back; тесты в `catalog_test.dart` и `player_screen_test.dart`.
- **M5.1–M5.4 плеер:** `features/player/{playback_backend,media_kit_backend,mpv_chapters*,subtitle_format,voice_track*,
player_controller,player_screen}.dart` — media_kit 1.2.6 + media_kit_video 2.0.1 + libs_video 1.0.7; failover
  источников с сохранением позиции; авто-возврат серии за 15 с; выбор аудио/субтитров с запоминанием языка озвучки;
  скорость/громкость/mute/ducking; HUD `cache_stats` TorrServer на паузе; пропуск интро/титров по маркерам Hub
  (TheIntroDB) и главам MKV (mpv `chapter-list`, JSON и classic node-парсер); тач-жесты, оверлеи, шторки,
  полноэкранный режим. Тесты: `player_controller_test.dart` (17 тестов: failover, RU-дорожки, ducking, авто-серия,
  кэш, маркеры/главы, WebVTT) и `player_screen_test.dart` (6 виджет-тестов).
- **M5.5 офлайн-загрузки:** `features/downloads/*` — `DownloadStorage` (IO sandbox/Downloads; Web unsupported),
  `DownloadManager` (Drift-очередь, Range-докачка с `If-Range`, пауза/ошибка/возобновление после рестарта,
  HLS m3u8→`.ts` без шифрованных AES-128, лимит 1 воркер, TV/Web отказ), `DownloadsScreen` (прогресс, пауза/продолжить,
  удаление, выбор папки на Desktop через `file_selector`, «Смотреть» локальный файл в плеере). Тесты:
  `download_manager_test.dart` (6 тестов).
- **M5.6 IPTV:** backend `Channel.programs` (окно 2 ч назад … 12 ч вперёд, до 64 передач) + тест; клиент
  `features/iptv/{iptv_models,iptv_api,iptv_controller,iptv_screen}.dart` — список каналов по группам, поиск, прогресс
  текущей передачи, метки зеркал/архива, EPG-сетка с маркером «сейчас», catch-up URL по шаблону
  (`{start}/{end}/{utc}/${start}/${end}`), failover зеркал в `PlaybackRequest`. Тесты: `iptv_test.dart` (5 тестов).
- **M5.7 RU-локализация в плеере:** автозапуск для потоков без `has_ru_subs`/`voice_studio`, WebVTT-конвертация
  SRT/ASS, подключение `SubtitleTrack.data`, WAV-озвучка вторым `MediaKitBackend` (Authorization-заголовки на
  native, blob URL на Web), ducking оригинала до 35 %, синхронизация позиции/скорости/паузы, кэш готовых артефактов
  в Drift, деградация `both` → субтитры / ошибка в `voice`, шторка RU в плеере.
- **Intro/credits маркеры:** backend `internal/intro` (TheIntroDB `/v2/media`, SQLite-кэш `intro:v1:*`, sanitize,
  hot reload через `applyManifestRuntime`), `GET /api/v1/intro/markers` (Bearer), секция `intro_markers` в манифесте,
  валидация Go + Rust guard, openapi (15 путей), тесты `intro_test.go`; клиент `SkipMarkers`, кнопки
  «Пропустить интро/титры» и fallback по главам MKV.
- **M6.1–M6.3 профили и Vault:** `ProfileController` (PIN-хеш с солью в secure storage, Kids нельзя включить без PIN
  и выйти без PIN; Kids UI скрывает RU/IPTV/Vault/настройки, `profile_type=kids`), `pin_dialogs.dart`,
  `VaultController`/`VaultApi`/`VaultScreen` (скрытые 5 нажатий по заголовку, PIN → `X-Vault-Token` в secure
  storage, RAM-only каталог/постеры `Image.memory`, очистка RAM и ImageCache при сворачивании/закрытии/перед
  воспроизведением, отсутствие записей в Drift/SharedPreferences/PocketBase). Тесты: `profiles_vault_test.dart`
  (4 теста, включая пиксель-проверку RAM-only и lifecycle pause).
- **Проверки (2026-12-28, локально):** backend `gofmt -l .` чисто, `go vet ./...` PASS, `go test ./...` PASS
  (включая `internal/intro`, `internal/iptv`, `internal/api`), Linux cross-build `CGO_ENABLED=0 GOOS=linux
go build ./...` PASS; Flutter `dart format` 0 изменений, `flutter analyze --no-pub` 0 issues,
  `flutter test --no-pub` **69/69**, `flutter build web --no-pub` PASS (Wasm dry-run PASS, `sqlite3.wasm` и
  `drift_worker.js` в сборке); `oc-guard all` **7/7** (15 путей openapi, 235 исходников, секретов нет);
  prettier PASS; синтаксис плагинов 3/3.
- **BLOCKED локально:** `flutter build windows` — включение Developer Mode/symlink для плагинов недоступно на
  машине (сборка Windows x64 и Android APK/TV выполняются в CI); `docker compose` — Docker не установлен;
  проверка media_kit на реальном Android-устройстве/эмуляторе — за пределами локального окружения.
- **Ограничения (честно):** PiP-кнопка и системная яркость отсутствуют (жест яркости затемняет оверлеем; PiP — на
  будущее); биометрия не подключена (используется PIN); Web-главы MKV недоступны (только маркеры Hub); HLS-загрузки
  с AES-128 отклоняются с сообщением; голосовая дорожка грузится целиком (WAV), стриминг по cue — P8b; Windows/Linux
  VPN-туннель и генератор конфигов NahemVPN остаются в M7.

### 2026-12-28 — M7: desktop VPN (sidecar + системный прокси), VPN→Hub, каналы и подпись обновлений, бэклог

- **Источники и перевод:** проверено — движок Bergamot переводит en→ru (тест `TestEmbeddedEnglishRussianTranslation`
  PASS, 2.76 с), субтитры/озвучка/локализация тесты PASS; в манифесте включены 7 видеопровайдеров, 7 дорам,
  3 детских, 4 балансера, 2 IPTV-плейлиста, OpenSubtitles v3, Internet Archive, TheIntroDB. **Не заполнены**
  `.env`: `PROWLARR_API_KEY`, `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID`, `PARSER_PROXY_URL`, `REZKA_COOKIE`,
  `ALLOHA_SECRET_TOKEN`; остаются 3 URL-заглушки AI-фидов (`REPLACE_WITH_CURATED_RSS_1/2`, `CUSTOM_JSON_FEED`);
  резервный IPTV-плейлист отключён. Всё вынесено в `docs/10_BACKLOG.md`.
- **M7.3 Desktop VPN:** `features/vpn/vpn_desktop_core.dart` (чистая логика: `SingBoxDesktopConfig` — удаление
  `tun`-inbound, loopback `mixed` 127.0.0.1, `route.final`; `DesktopSingBoxVpnPlatform` — state machine, запуск
  `sing-box run -c`, системный прокси, recovery по state-файлу, откат при ошибках) и `vpn_desktop_io.dart`
  (Windows registry WinINET + `InternetSetOption`, Linux GNOME `gsettings`, порт, PID, temp-config в app support
  с chmod 600, удаление). `vpn_platform_factory.dart` выбирает desktop/Android/Web; без `sing-box`/`gsettings` —
  честный `unsupported`. Тесты `vpn_desktop_test.dart` (7 тестов: конфиг, DNS-анализ, connect/disconnect, сбои,
  recovery, Hub probe, предупреждения).
- **M7.4 VPN → домашний Hub:** `vpn_hub_probe.dart` (`GET /api/v1/health` с Bearer, определение приватных хостов),
  `VpnController.checkHubConnectivity()`, LAN-предупреждение при подключённом VPN, статический анализ DNS-утечек
  (`vpn_analysis.dart`) и предупреждение о системном прокси; UI-кнопка «Проверить связность с Hub» и блок
  предупреждений в карточке VPN.
- **M7.5 каналы и подпись обновлений:** `update_canonical.dart` (канонический JSON, сверен с Node-вектором),
  `update_signature.dart` (Ed25519 через `cryptography 2.9.0`), поля `channel`/`signature` в манифесте,
  фильтрация stable/beta в `UpdateService`, выбор канала в `UpdateController` + `SharedPreferences` и чипы в
  настройках, отклонение неподписанных/подделанных манифестов. `scripts/generate_update_manifest.mjs` пишет
  `channel` и Ed25519-подпись (`UPDATE_SIGNING_PRIVATE_KEY`, ключ `omnicinema-1`), CI publish падает без секрета;
  приватный ключ сохранён в GitHub Secret и вне репозитория в
  `C:\Users\thods\.config\omnicinema\update_signing_key.pem`, публичный зашит в `app_config.dart`. Скрипт проверен
  локально: подпись валидна публичным ключом, без ключа exit 3. Тесты `update_service_test.dart` (+4 теста:
  вектор, подпись/подмена, каналы, контроллер).
- **Бэклог:** создан `docs/10_BACKLOG.md` (VPN-остаток, биометрия — в самом конце, источники/env/заглушки,
  device-проверки, P8b, PiP/яркость/HLS AES); ссылка добавлена в `PROGRESS.md`. Обновлены `docs/05` (M7) и
  `docs/08` (VPN/обновления).
- **Проверки:** Flutter `dart format` 0, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **80/80**;
  backend/guard/prettier — см. финальный прогон ниже; CI и подписанный манифест — после push.

### 2026-12-28 — M7.5 эмулятор, HLS AES-128, live cache_stats HUD, PiP и системная яркость Android

- **M7.5 APK upgrade на эмуляторе:** AVD `lansync36` (x86_64, Android 16, AEHD) запущен headless; установлен
  universal APK build 27 (versionCode 27), затем поверх `adb install -r` build 28 (versionCode 28) — `Success`,
  приложение запустилось (`topResumedActivity=MainActivity`), загрузились `libmpv.so` и
  `libmediakitandroidhelper.so`, FATAL нет. Живой манифест build 28 из ветки `updates` — `channel=beta`,
  `key=omnicinema-1`, Ed25519 подпись валидна публичным ключом. Эмулятор остановлен, APK-артефакты удалены.
- **HLS AES-128:** `downloads/hls_playlist.dart` (парсер `EXT-X-KEY`/`EXT-X-MAP`/IV, `EXT-X-MEDIA-SEQUENCE`,
  отказ для SAMPLE-AES и `EXT-X-BYTERANGE`), `DownloadManager._downloadHls` расшифровывает AES-128-CBC/PKCS7
  (`cryptography`), кэширует ключ, поддерживает явный IV и производный от media sequence; тесты с фикстурами
  Node (`download_manager_test.dart`: 8 тестов).
- **Live cache_stats HUD:** Hub `GET /api/v1/torrents/stats?hash=` (`Streamer.Stats`, валидация hash, 400/404/502/503,
  `torrentStatsFromHash`), openapi (16 путей), тесты `streams/stats_test.go` и `api/torrents_stats_test.go`;
  клиент `OmniHubClient.torrentStats`, `PlayerController` опрашивает статистику активного торрента каждые 3 с,
  при 404 скрывает HUD и останавливает опрос (тест в `player_controller_test.dart`).
- **PiP Android:** `pip_platform.dart` (MethodChannel `com.thodstein.omnicinema/pip`), `MainActivity`
  (`isSupported`/`enter` с PictureInPictureParams, `supportsPictureInPicture=true` в манифесте), кнопка «В окне»
  в плеере при поддержке; тесты на fake-платформе.
- **Системная яркость Android:** `system_brightness.dart` (канал `com.thodstein.omnicinema/display`,
  `screenBrightness`/сброс), жест яркости в плеере использует системную яркость, иначе fallback на оверлей; тесты.
- **P8b ASS:** подтверждено тестом `TestParseRenderASSKeepsStylesAndEvents`, что стили/теги/комментарии
  сохраняются при переводе; пункт уточнён в `docs/10_BACKLOG.md`.
- **Проверки:** см. финальный прогон (backend `go test ./...`, Flutter analyze/test, guard `all`, prettier, CI).

### 2026-12-28 — Биометрия (финальный шаг по просьбе владельца): local_auth для Kids и Vault

- **Зависимость:** `local_auth 3.0.4` (Android BiometricPrompt, Windows Hello, Darwin), `MainActivity` переведён
  на `FlutterFragmentActivity`, добавлен `USE_BIOMETRIC` в манифест.
- **Абстракция:** `core/biometric_verifier.dart` (`LocalAuthBiometricVerifier` / `UnsupportedBiometricVerifier`,
  без хранения биометрии; при отсутствии плагина/железа честно `false`).
- **ProfileController:** `isBiometricsAvailable()` (только при настроенном PIN), `authenticateWithBiometrics()`,
  `exitKidsWithBiometric()`; PIN остаётся обязательным fallback. Диалог выхода из Kids показывает кнопку
  «Выйти по биометрии» (`kids-exit-biometric-button`).
- **VaultController/VaultScreen:** `unlockWithBiometrics()` — биометрия → `pinVerified` → сохранённый/новый
  `X-Vault-Token`; кнопка «Открыть по биометрии» (`vault-biometric-button`) в экране блокировки.
- **Тесты:** `profiles_vault_test.dart` расширены (биометрия Kids/Vault, отказ без PIN, PIN-fallback, виджет-тесты
  кнопок) — 8 тестов в файле.
- **Исправления после первого CI-прогона (`b8fc159`):** Android — восстановлен импорт
  `io.flutter.embedding.android.FlutterFragmentActivity` в `MainActivity.kt` (без него Kotlin не компилировался);
  Windows — `local_auth_windows 2.0.2` использует C++/WinRT с `/await` и `<experimental/coroutine>`, и MSVC 14.52
  (VS 18) выдаёт C2338; в `apps/client/windows/CMakeLists.txt` добавлен
  `add_compile_definitions(_SILENCE_EXPERIMENTAL_COROUTINE_DEPRECATION_WARNINGS)` до подключения плагинов.
- **Проверки (2026-12-28):** `dart format --output=none --set-exit-if-changed` PASS, `flutter analyze --no-pub`
  0 issues, `flutter test --no-pub` **89/89** PASS; backend `gofmt -l .` чисто, `go vet ./...` PASS,
  `go test ./...` PASS; `node scripts/oc-guard.mjs all` 7/7 PASS; prettier PASS; `git diff --check` PASS.
- **CI (`d6a6b12`):** run 52297816776 — все job'ы `success` (guards, hub, flutter, Android Mobile/TV APK,
  Windows x64, Web/PWA, publish); build 32 в ветке `updates` / `auto-latest` — `channel=beta`,
  `key=omnicinema-1`, `released_at=2026-12-28T12:51:43Z`.

### 2026-12-29 — P8b (RU-локализация), M7.6 (генератор VPN), Q4 (реальные источники), hardening и live/QA

- **P8b — Piper 1.9.2:** внешний CLI `libpiper` (GPL-3.0-or-later) из GitHub Release `piper-engine-1.9.2`
  (`piper-1.9.2-windows-amd64.zip`, `piper-1.9.2-linux-amd64.tar.gz`, исходники+COPYING), HTTPS+SHA-256,
  безопасная распаковка, кэш `LOCALIZATION_DIR/piper-bin/external/<os>-1.9.2`, `LD_LIBRARY_PATH` на Linux;
  `ParseWAV` читает PCM16/8 и IEEE float32 (Piper 1.9 пишет float32), проверка разрядности до расчёта буфера;
  Docker-рантайм Hub — `ubuntu:24.04` (`libstdc++6`, `libgomp1`). Голоса манифеста: `ru-irinia-medium` +
  HuggingFace `ru_RU-denis-medium`, `ru_RU-dmitri-medium`, `ru_RU-natasha-medium` (pinned commit, direct
  `model_url`/`config_url`, SHA-256), `binary: external`. LIVE: Hub job `mode=both` с `ru_RU-denis-medium` — `done`
  за 63.5 с, субтитры + 2 cue-клипа + `voice.cues.json`, без физического `voice.ru.wav`.
- **Cue-стриминг и API:** `BuildCueClips` (worker pool, обрезка перекрытий + fade 10 мс, gain 0.8, клампинг
  `end_ms` к окну клипа/`duration_seconds`), `voice.cue.NNNNN.wav` + `voice.cues.json` (`oc-voice-cues-v1`);
  виртуальный `voice.ru.wav` (`io.ReadSeeker` открывает клип на чтение без удержания FD, `http.ServeContent`:
  Range/206/HEAD/416; LIVE `Range: bytes=44-99` → 206 `bytes 44-99/308744`); зарегистрирован
  `HEAD /localization/files/{id}/{name}`; `OpenArtifact` allowlist. Параллельные job'ы до `limits.max_jobs`
  (Close ждёт горутины), `tts_workers=2`, глобальный семафор Piper `tts_concurrency=2`, singleflight установки
  голосов/бинарников с контекстом, не зависящим от отмены первого вызывающего.
- **LLM-переводчик:** OpenAI-совместимый `/chat/completions` (`engine=llm|openai_compatible`, `llm.enabled=true`,
  ключ/URL только через env `LLM_TRANSLATION_API_KEY`/`LLM_TRANSLATION_BASE_URL`, allowlist), батчинг/кэш/
  ретраи 429/5xx, `FallbackTranslator` на Bergamot, split-tunnel (`ClientForURL` + private/local Direct),
  исправлена потеря переводов при вытеснении кэша (`TranslateBatch`).
- **Flutter cue-плеер/кэш:** `VoiceCueScheduler` + `VoiceClipLoader` + Drift schema v3 `LocalizationClips`;
  `PlayerController` — ducking 35 %, seek/pause/rate/дрейф, предзагрузка, деградация `both`→субтитры, ошибка
  голосового backend в cue-режиме, откат при сбое attach, инвалидация устаревшего кэша + однократный retry job,
  очистка клипов старого job, потоковое чтение артефактов с лимитом; IO-кэш прунит по счётчику байт без сканирования
  на каждой записи, Web-кэш прунит Drift-строки; лимит клипа 32 МБ (покрывает 120 с при 96 кГц); валидация
  перекрытия по фактическому клипу (`duration_ms`), а не по исходному `end_ms`.
- **M7.6 — генератор профилей NahemVPN:** `vpn_warp.dart` (X25519, Cloudflare `/reg`, ретраи, `reserved`,
  endpoint probe), `vpn_worker.dart` (VLESS Worker, WS/TLS, early-data, ProxyIP, share-URI),
  `vpn_singbox_generator.dart` (sing-box 1.15: `endpoints`, typed DNS, `stack:system`, urltest WARP→Worker,
  селекторы Claude/Telegram/OpenAI/GoogleAI/YouTube, `ai-leak-guard-block`, smart/full), `vpn_pac_generator.dart`
  (AI Geo-Leak Guard, без `dnsResolve`), защищённое хранение черновика, экран «Генератор профилей VPN» и кнопка в
  настройках; DNS-анализ понимает typed DNS и не подавляет предупреждения для чужих UDP-резолверов;
  `vpn_warp_probe_io` ограничивает DNS-lookup таймаутом; 59 unit/widget-тестов (всего Flutter 177/177).
- **Источники (Q4 закрыт, guard `manifest` — 0 warning):** `ai_cinema_rss_1` — YouTube Atom Curious Refuge,
  `ai_series_playlist_1` — AISTLabs playlist, `ai_independent_json` — курируемый JSON
  `backend/config/feeds/ai_independent.json` (реальные Internet Archive AI-фильмы), `iptv_backup_general` —
  `https://iptv-org.github.io/iptv/categories/general.m3u` (`enabled: true`). Парсер RSS/Atom/JSON расширен
  (`<img src>`, JSON Feed 1.0/1.1, фильтрация не-HTTP URL). Манифест `1.1.0` + синхронная Go/Rust-валидация.
- **Hardening (ревью + security-reviewer):** запрет произвольных env-имён для LLM (устранена эксфильтрация
  `VAULT_TOKEN`/`HUB_API_TOKEN`), запрет приватных/HTTP LLM `base_url` в манифесте, HTTPS/public и SHA-256 для
  голосов/бинарников с проверкой редиректов, строгий voice id + `pathInside`, глобальный скан inline-секретов
  Go+guard (JSON-aware regex в `hygiene.rs`), границы `VoiceManifest` против overflow, валидация clip name в
  Web-кэше/локаторах, DNS-политика split-tunnel распространена на private IP и `LocalHosts`.
- **LIVE-проверки (2026-12-29):** Hub `/localization/config` (4 голоса, `bergamot`, `voice_streaming=true`), job
  `mode=both` с внешним Piper 1.9.2 + `ru_RU-denis-medium`, `/iptv/channels` — 3871 канал, `/catalog/home` — полка
  YTS (48); Prowlarr/JacRed/TorrServer API, Kodik (9 options), Collaps (1 option), Alloha search, MyDramaList и
  Dailymotion live — PASS; Alloha direct — SKIP (`ALLOHA_SECRET_TOKEN` не задан владельцем).
- **Проверки (локально):** backend `gofmt -l .` пусто, `go vet ./...` PASS, `go test -count=1 ./...` PASS (все
  пакеты); Flutter `dart format --output=none --set-exit-if-changed lib test` PASS, `flutter analyze --no-pub`
  0 issues, `flutter test --no-pub` **177/177** PASS; `node scripts/oc-guard.mjs all` 7/7 PASS;
  `node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts` PASS; prettier PASS; `git diff --check` PASS.
- **Сборка/эмулятор:** `flutter build apk --debug --no-pub --build-number=1` PASS (первичная 7m56s, повторная
  инкрементальная 84.9s), установлен на `emulator-5554` (AVD `lansync36`, Android 16 x86_64) после замены
  предыдущей release-сборки; cold start 11.2s, logcat `AndroidRuntime:E`/`flutter:E` пуст. В приложении вручную
  настроено подключение к локальному Hub (`http://10.0.2.2:18093` + `HUB_API_TOKEN`) → «Настройки Hub сохранены»;
  главная загрузила живые витрины (Фильмы 23, Сериалы 22, Аниме и дорамы 24, Мультфильмы 44, Клипы YTS 25);
  «Настройки → Генератор профиля (WARP / Worker)» открыл экран с секциями WARP+AmneziaWG и Cloudflare Worker;
  «RU-локализация» показала сохранённые настройки, голос `ru-irinia-medium` и режимы. VPN-туннель на x86_64
  эмуляторе на тот момент не проверялся (в APK только arm64-v8a `libbox`); закрыто в записи ниже локальной
  x86_64-сборкой движка.
- **CI (`3f33ca0`, run 52335031929):** все 8 job'ов `success` (Guards & harness checks, Flutter analyze & tests —
  177 тестов, Go Hub vet/tests/Docker image — образ `ubuntu:24.04` собран, Version metadata, Web/PWA, Windows x64,
  Android Mobile+TV APK, Publish Release & update manifest). Опубликован build **35** (`auto-latest` + ветка
  `updates`): `version=0.1.0`, `channel=beta`, `released_at=2026-12-28T16:26:34Z`, Ed25519-подпись
  `key_id=omnicinema-1`, 8 ассетов (4 APK, Windows zip, Web/PWA zip, манифест, SHA256SUMS).
- **Live после push:** `raw.githubusercontent.com/thodstein/omnicinema/main/backend/config/feeds/ai_independent.json`
  → HTTP 200, 8 записей; Hub `/catalog/search?q=Theseus&category=ai_series` → 1 карточка
  `Theseus 2077 — AI short film (Luma Dream Machine)` (`ai:ai_independent_json:ia:youtube-DHVNX-u0wMY`).

### 2026-12-29 — вторая волна: `go test -race`, VPN x86_64 на эмуляторе, Windows runtime, compose config

- **`go test -race` (найден и исправлен DATA RACE):** портативный Mingw-w64 GCC 16.2.0 (распакован в
  `D:\tools\tmp\winlibs`, `CGO_ENABLED=1`, `CC=gcc`, отдельный `GOCACHE`), `go test -race -count=1 ./...`. Первый
  прогон выявил гонку в `backend/internal/localization/jobs.go`: `CreateJob` возвращал `cloneJob(job)` уже после
  запуска горутины `executeJob`, которая мутирует тот же `*Job` под `s.jobsMu`. Исправлено: снимок
  `created := cloneJob(job)` формируется до `go func`. Повторный полный прогон — PASS по всем пакетам (бергамотный
  тест под race-detector идёт ~2,3 минуты, поэтому его контекстный дедлайн увеличен до 8 минут, а CI-прогон идёт с
  `-timeout 15m`). CI-джоба Go Hub переведена на `go test -race -count=1 -timeout 15m ./...`. Первый CI-прогон
  с race (`52397667670`, `fbbd416`) поймал тестовую гонку в `balancers.TestAllohaMovieAndSerial` (конкурентные
  `/direct`-запросы errgroup писали в общий `directRequests`); исправлено мьютексом и снимком, превентивно
  защищены `postedForm` в `kodik_test.go` и `placeholderRequested` в `ai/feeds_test.go` (`atomic.Bool`).
  Усиленные прогоны `-race -count=10 ./internal/balancers/...` и `-race -count=3` по providers/ai/streams/
  iptv/tts/catalog/localization — PASS.
- **VPN end-to-end на эмуляторе (x86_64 QA-движок):** по скрипту `D:\NahemVPN\scripts\build-libbox.ps1` из
  `SagerNet/sing-box@v1.15.0-alpha.13` + патчей `hb5588973/sing-box-ext-build` (`amneziawg`, `masque-outbound`,
  `xhttp-client`) и `wireguard-go-awg` собран `gomobile bind -target=android/amd64` (теги
  `with_wireguard,with_utls,with_clash_api,with_awg`, NDK 30.0.16248370) → `libbox-amd64.aar` 15.64 МБ.
  Временно подменён AAR для debug APK (`--target-platform android-x64`), после сборки оригинальный arm64
  `libbox.aar` восстановлен (SHA-256 совпал). На `emulator-5554` (`lansync36`, Android 16 x86_64): импорт
  sing-box JSON (`tun` + `direct`), системное согласие VPN → `Статус: Подключён`, `tun0` с `172.19.0.1/30` и
  `fdfe:dcba:9876::1/126`, `default dev tun0`; WebView Shell открыл `http://10.0.2.2:18095/probe` — запрос
  реально пришёл на хост через TUN (счётчики `tun0` выросли); «Отключить» → `tun0` исчез, сервис остановлен,
  UI «Отключён». Поставляемый APK остаётся arm64-v8a only.
- **Windows desktop runtime:** обновлены сгенерированные `windows/flutter/generated_plugin_registrant.cc` и
  `generated_plugins.cmake` (добавлен `local_auth_windows`). Скачанный CI-артефакт `auto-latest`
  `OmniCinema-windows-x64.zip` (build 35) распакован и запущен: окно `omnicinema` создано и отвечает, создана
  Drift-БД `%APPDATA%\com.thodstein\omnicinema\omnicinema.sqlite`, русский UI отрисован.
- **Локальная Windows-сборка:** блокировка symlink обойдена junctions в `windows/flutter/ephemeral/.plugin_symlinks`
  и `linux/flutter/ephemeral/.plugin_symlinks` + нормализацией двойных `\\` в `.flutter-plugins-dependencies`;
  сборка доходит до C++-плагинов и упирается в отсутствие ATL (`atlstr.h`) в `D:\BuildTools` (нужен компонент
  `Microsoft.VisualStudio.Component.VC.ATL`, права администратора) — зафиксировано в `docs/10_BACKLOG.md` как
  внешнее ограничение; CI Windows x64 зелёный.
- **Docker Compose config:** standalone Compose v5.8.1 (`docker compose config --quiet` → exit 0, 6 сервисов),
  из `docker-compose.yml` удалён устаревший `version: "3.9"`; запуск engine (`up`) по-прежнему BLOCKED (нет Docker/WSL).
- **Внешние ограничения перепроверены:** `api.cloudflareclient.com` и YouTube Atom — TCP/HTTPS timeout ~12 с;
  ключи владельца в `.env` отсутствуют; Docker engine/WSL нет; физического arm64-устройства нет.
- **CI (`88ee238`, run 52400940693):** все 8 job'ов `success` (Guards, Flutter analyze & tests, Go Hub с
  `go test -race -count=1 -timeout 15m ./...` и Docker-образом `ubuntu:24.04`, Version metadata, Web/PWA,
  Windows x64, Android Mobile+TV APK, Publish Release & update manifest). Опубликован build **38**
  (`auto-latest` + ветка `updates`): `version=0.1.0`, `channel=beta`, Ed25519 `key_id=omnicinema-1`,
  `released_at=2026-12-28T22:48:10Z`. Предыдущий прогон с race (`fbbd416`, run 52397667670) падал только на
  тестовой гонке `TestAllohaMovieAndSerial`, исправленной в `88ee238`.

### 2026-12-29 — третья волна: Rezka (Anubis/live-search/SNI-фронтинг), TMDB, локальный parser-proxy и live-источники

- **Rezka (`rezka_adapter`):** добавлены live-search `/engine/ajax/search.php?q=` (fallback HTML `/search/`), решение
  Anubis v1.27.0 (`fast`: `sha256(randomData+nonce)` → `pass-challenge`, cookie-jar, браузерные заголовки), `ctrl_favs`
  из страницы в AJAX-форме, авто-перебор `mirrors` (в манифест добавлено зеркало `https://hdrezka-home.tv`), live-тест
  `TestLiveRezka` (`REZKA_SNI_FRONTING`/прокси/напрямую) и unit-тест `TestRezkaSolvesAnubisChallenge`. LIVE через
  прокси с разрешённой geo: `TestLiveRezka` → 5 потоков (SD, SD, 720p, 1080p, 1080p). Выяснено: `ctrl_token_id` несёт
  `geo`; DE-выход получает `url:false` (7 запросов/озвучек); RU-IP после Anubis получает `301` на login-портал
  `hdrezka.sb` (ТОО DNX-ART). Для SNI-блокировки у провайдера добавлен опциональный `REZKA_SNI_FRONTING`
  (`transport.NewSNIFrontedClient`: decoy-SNI + Host исходного домена + проверка сертификата по реальному хосту; unit +
  live: Anubis проходит, но RU-IP редиректится на `hdrezka.sb`). Публичные VLESS-ноды (7045, живых 7: SE/DE/PL/FR/BR/JP)
  и публичные CIS-прокси (≈370 geo-списков + 6292 общих → 11 живых RU SOCKS5) для Rezka непригодны.
- **TMDB:** локальный `.env` — `TMDB_API_KEY` (публичный ключ Lampa, live 200 через parser-proxy); `catalog:tmdb`,
  `catalog:tmdb_asia`, `catalog:tmdb_kids` — `ok`.
- **Локальный parser-proxy:** sing-box mixed `127.0.0.1:10882` (split: direct + urltest VLESS для Rezka, TMDB, YouTube,
  TVMaze, Jikan, Shikimori, YTS, MyDramaList, strem.io); `.env`: `PARSER_PROXY_URL=socks5://127.0.0.1:10882`.
  LIVE Hub (`18093`, TorrServer `18090`, Prowlarr `9696`, JacRed `9117`): `/health` 26/30 `ok` (pocketbase не запущен;
  anilist/kitsu/anilibria — таймауты health-пробы), `/catalog/home` (standard 9 витрин, kids 2/33), `/catalog/search`
  («Матрица» 47, «Дюна» 61), `/streams/resolve`: «Интерстеллар» — 14 опций (YTS 3, Kodik 9, Collaps 1, Internet Archive
  1), «Дюна» — YTS 7; `/iptv/channels` — 3880 каналов, `/subtitles/search` — 80 субтитров, `/intro/markers` —
  credits/intro, `/localization/config` — 200. Live-тесты через parser-proxy: `TestLiveKodik` (9 опций, 720p hls),
  `TestLiveCollaps` (1 опция, SD hls), `TestLiveAllohaSearch` (Дюна 2021, 8 переводов) — PASS; Prowlarr/JacRed/TorrServer
  live — PASS.
- **Проверки:** `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./...` PASS (добавлены `fronting_test.go`,
  `TestRezkaSolvesAnubisChallenge`, `liveClient` для live-тестов); `dart format` 0 изменений, `flutter analyze --no-pub`
  0 issues, `flutter test --no-pub` 177/177 PASS; `node scripts/oc-guard.mjs all` 7/7 PASS; prettier и plugin syntax —
  PASS; `git diff --check` чист.
- **Внешние ограничения:** без изменений (физического arm64-устройства, Docker engine/WSL и WARP нет; ключи
  `KP_API_KEY`, `TRAKT_CLIENT_ID`, `ALLOHA_SECRET_TOKEN`, `REZKA_COOKIE` — у владельца; Rezka live с локального IP требует
  RU/CIS-прокси без VPN-флага или cookie `hdrezka.sb`).
- **CI (`40bca0f`, run 52432365662):** все 8 job'ов `success` (Guards, Flutter analyze & tests, Go Hub с
  `go test -race -count=1 -timeout 15m ./...`, Docker build, Version metadata, Web/PWA, Windows x64, Android Mobile+TV
  APK, Publish Release & update manifest). Опубликован build **41** (`auto-latest` + ветка `updates`): `version=0.1.0`,
  `channel=beta`, `released_at=2026-12-29T02:28:50Z`, Ed25519 `key_id=omnicinema-1`.

### 2026-12-30 — четвёртая волна: доноры из open source, метаданные/рекомендации, библиотека, плеер и IPTV

- **Доноры и анализ:** создан `docs/11_OPEN_SOURCE_DONORS.md` — доноры из документации проекта + разбор 10
  GitHub-аналогов (Stremio Web, Jellyfin Web, CloudStream, Kazumi, Nova, LibreTV, Lampa, Kodi, TVBoxOSC, Mihon) с
  матрицей заимствованных UX-паттернов и отклонённых практик (произвольные XPath/URL, addon-runtime, Python/JAR).
- **Hub:** `MediaCard` расширен `overview`/`genres` (TMDB с русскими жанрами, YTS, TVMaze, AniList, Kitsu,
  AniLibria, Internet Archive); новый `GET /api/v1/catalog/similar` (`catalog.Service.Similar`: взвешенный скоринг
  тип/категория/жанры/год, kids fail-closed, `exclude_id`, `limit` 1–30) и `POST /api/v1/torrents/stop`
  (`streams.NormalizeTorrentHash` + `Streamer.Stop`, MatriX drop / legacy remove, 200 `{stopped,hash}`); контракт
  `backend/api/openapi.yaml` дополнен. Тесты: `catalog/similar_test.go`, `api/similar_test.go`,
  `api/torrents_stop_test.go`, `streams/stats_test.go`, обновлены тесты провайдеров.
- **Клиент — оформление и каталог:** новые токены `ui/theme.dart` (обсидиан + фиолетовый/янтарный/бирюзовый,
  типографика, темы компонентов), `ThemeController` (system/dark/light) + карточка «Оформление»; hero-баннер по
  backdrop (standard, Kids без баннеров); адаптивная `CatalogBrowseScreen` (сетка, локальный поиск, жанры,
  сортировка); `MediaPosterCard`/`PosterArtwork`/`MetaBadge`/`ShelfSkeleton`; поисковая история per-profile
  («Недавние запросы», подсказки), карточка тайтла с backdrop/overview/жанрами/resume-подсказкой, избранным,
  «Смотреть позже», фильтрами потоков (RU/торренты/онлайн) и «Похожее».
- **Клиент — библиотека:** `LibraryScreen` («Продолжить/История/Избранное/Позже», удаление, очистка истории,
  возобновление серии `sN eM`); Drift schema **v4**: `Bookmarks.listType` (`favorite`/`watchlist`), миграции
  v1/v2/v3→v4; поисковая история в `AppSettings`; 3 новых хранилища (`PlaybackPreferencesStore`,
  `IptvPrefsStore`, `ThemeController`) инжектируются из `main.dart`, по умолчанию memory-варианты (защита тестов от
  зависания SharedPreferences).
- **Клиент — плеер и IPTV:** таймер сна (пресеты/до конца серии), блокировка экрана, внешний mpv/VLC на Desktop
  (`external_player*.dart`), авто-скип интро по настройке, освобождение TorrServer RAM (`/torrents/stop`) при смене
  источника/закрытии, `activePlaybackUrl`; настройки воспроизведения (студия → `preferred_studio`, качество-
  приоритет, авто-скип); IPTV: избранные каналы (звёздочка + фильтр) и «Недавние».
- **Проверки (локально):** `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS (37 пакетов);
  `dart format lib test` 0 изменений, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **189/189 PASS**
  (новые `donor_features_test.dart`, `donor_ui_test.dart`); `node scripts/oc-guard.mjs all` 7/7 PASS; prettier и
  plugin syntax PASS; `git diff --check` чист.
- **LIVE Hub (собранный `cmd/hub`, порт 18093; TorrServer 18090 и parser-proxy 10882 запущены):** `/health` — 13/15
  `ok` (Prowlarr/JacRed не запущены в этой проверке), manifest 1.1.0; `/catalog/home?profile_type=standard` — 8 витрин,
  268 карточек, у 109 заполнены `overview`/`genres`; пример `tmdb:791523` «Ведьмин лес» (жанры «Мультфильм, Фэнтези,
  Приключения, Семейный», overview 699 символов); `/catalog/similar?profile_type=standard&exclude_id=tmdb:791523&...&limit=6`
  — 6 рекомендаций («Кот в шляпе», «Одиссея», «Рамаяна. Возрождение легенды», «Джуманджи: Великий побег» и др.);
  `/torrents/stop` с `bad!` — HTTP 400, с dummy-hash `0123…4567` — 200 `{stopped: true, hash}` (TorrServer MatriX).
- **CI (`4b70211`, run `52599331402`):** все 8 job'ов `success` (Version metadata, Guards & harness checks, Go Hub с
  `go test -race`, Docker build, Flutter analyze & tests, Web/PWA, Windows x64, Android Mobile+TV APK, Publish Release
  & update manifest). Опубликован build **45** (`auto-latest` + ветка `updates`): `version=0.1.0`, `channel=beta`,
  `released_at=2026-12-29T19:52:52Z`, Ed25519 `key_id=omnicinema-1`.
- **Внешние ограничения:** без изменений (физическое arm64-устройство, Docker engine/WSL, WARP, ключи владельца
  `KP_API_KEY`/`TRAKT_CLIENT_ID`/`ALLOHA_SECRET_TOKEN`/`REZKA_COOKIE`, Rezka live с локального IP).

### 2026-12-30 — исправление публикации релизов: новый релиз `build-<N>` на каждую сборку

- **Причина жалобы:** workflow публиковал main/workflow_dispatch сборки в существующий prerelease `auto-latest`
  (`gh release edit` + `upload --clobber`), поэтому `created_at/published_at` оставались от 2026-12-26, нового релиза во
  вкладке Releases не появлялось, а метка Latest оставалась у релиза `piper-engine-1.9.2`.
- **Исправление (`.github/workflows/build.yml`):**
  - для main и кнопки Run workflow `RELEASE_TAG=build-<APP_BUILD>`; манифест генерируется с `--tag build-<N>`
    (`release_tag` и URL ассетов указывают на неизменяемый релиз сборки);
  - создаётся/обновляется отдельный GitHub Release `build-<N>` с заголовком «OmniCinema 0.1.0 (сборка N)», notes с
    коммитом/запуском и ссылками, `--latest` (обычный релиз, не prerelease) — он появляется первым во вкладке Releases
    и получает метку Latest;
  - rolling-алиас `auto-latest` остаётся prerelease и обновляется тем же набором артефактов (совместимость постоянных
    ссылок и `releases/download/auto-latest/omnicinema_update.json`); `releases/latest/download/omnicinema_update.json`
    теперь отдаёт манифест свежего `build-<N>`;
  - стабильные теги `vX.Y.Z` публикуются как раньше (`--latest`); добавлен шаг очистки старых `build-*` (остаются 8
    последних, `auto-latest` и stable-теги не затрагиваются);
  - документация и UI-подписи обновлены (`AGENTS.md`, `README.md`, `docs/08_UPDATES_AND_VPN.md`, skill
    `omnicinema-release`, `update_manifest.dart`, настройки обновлений).
- **Проверки (локально):** `prettier --check .github/workflows/build.yml` PASS, синтаксис bash-шагов workflow проверен
  `bash -n` (кроме PowerShell-шага Windows), `dart format`/`flutter analyze --no-pub`/`flutter test --no-pub` PASS,
  `node scripts/oc-guard.mjs all` PASS, `prettier --check` docs/skills PASS.
- **CI (`50b19f4`, run `52658158942`):** все 8 job'ов `success`, включая шаги `Publish GitHub Release`, `Prune old
build releases`. Создан **новый релиз `build-49`** «OmniCinema 0.1.0 (сборка 49)» (`prerelease=false`,
  `created_at=2026-12-30T01:52:48Z`, `published_at=2026-12-30T02:02:35Z`, 8 ассетов); `releases/latest` → `build-49`.
  `auto-latest` остался prerelease-алиасом (тело «сборка 49», 8 ассетов). Манифест в ветке `updates`: `build=49`,
  `release_tag=build-49`, `channel=beta`, `key_id=omnicinema-1`, URL ассетов →
  `.../releases/download/build-49/...`; `releases/latest/download/omnicinema_update.json` (HTTP 200) и
  `releases/download/auto-latest/omnicinema_update.json` отдают тот же манифест, APK `HEAD` → HTTP 200.

### 2026-12-30 — автономный режим: встроенный полный Go Hub (Android + Windows), без ручной настройки

- **Проблема:** первый запуск APK/Windows открывал онбординг «Подключите Go Hub» и оставался пустым без отдельного
  сервера; донорское оформление/каталог/функции не были видны без ручного URL/токена.
- **Backend:** `HUB_BIND_HOST` (loopback-привязка для sidecar, `Config.Addr` через `net.JoinHostPort`),
  `OMNICINEMA_DISABLE_SQLITE=1` (на Android ModernC SQLite вызывает заблокированный seccomp syscall `lstat` → SIGSYS;
  отключается только персистентный SQLite, все API/провайдеры/функции работают на in-memory TTL-кэшах),
  `OMNICINEMA_EMBEDDED=1` — stdin-watchdog: EOF stdin (родитель закрыт/упал) инициирует graceful shutdown.
- **Flutter:** `core/embedded_hub.dart` + `embedded_hub_io.dart`/`stub`; `assets/hub/sources.manifest.json`;
  `main.dart` при первом запуске/loopback-адресе сам стартует встроенный Hub, сохраняет `baseUrl`/`token` в
  `SharedPreferencesHubSettingsStore` + secure storage, ждёт `/api/v1/health`; `AppLifecycleListener`/`dispose`
  останавливают sidecar. Токены провайдеров передаются `--dart-define=OMNI_TMDB_API_KEY/OMNI_KODIK_TOKEN/
OMNI_COLLAPS_TOKEN/OMNI_ALLOHA_TOKEN/OMNI_VAULT_TOKEN` (GitHub Secrets; значения `TMDB_API_KEY`, `KODIK_TOKEN`,
  `COLLAPS_TOKEN`, `ALLOHA_TOKEN`, `VAULT_TOKEN` заданы в secrets репозитория), затем в env дочернего Hub.
- **Android:** `EmbeddedHubBridge.kt` в `MainActivity` (MethodChannel `.../embedded_hub`): свободный loopback-порт,
  запуск `nativeLibraryDir/libomnicinema_hub.so` с `HUB_BIND_HOST=127.0.0.1`, `OMNICINEMA_DISABLE_SQLITE=1`,
  `OMNICINEMA_EMBEDDED=1`; `onDestroy`/stop закрывают stdin и ждут процесс. `build.gradle.kts`:
  `keepDebugSymbols` для `libomnicinema_hub.so`. CI Android-джоба ставит Go + NDK и собирает полный Hub под
  `arm64-v8a`, `armeabi-v7a`, `x86_64` с `CGO_ENABLED=1` NDK clang API 29 (нужен libc DNS); `jniLibs/` в `.gitignore`.
- **Windows:** CI Windows-джоба ставит Go и кладёт `omnicinema-hub.exe` (полный `cmd/hub`, `-trimpath -ldflags "-s -w"`)
  в `Release/` рядом с `OmniCinema.exe`; Dart запускает его с loopback-портом/токеном/манифестом и закрывает по EOF
  stdin. Web/PWA, как и раньше, использует внешний Hub (браузер не может запустить Go-процесс).
- **Документация/обвязка:** `docs/02_ARCHITECTURE.md` §1.3, `README.md`, `AGENTS.md`, `docs/10_BACKLOG.md`,
  `docs/04_UI_UX_AND_PROFILES.md`, skill `omnicinema-release`, `embedded_hub_test.dart`; CI guards проверяет
  `cmp backend/config/sources.manifest.json apps/client/assets/hub/sources.manifest.json`.
- **Проверки (локально):** Go `gofmt`/`go vet`/`go test ./... -count=1` PASS (37 пакетов); Flutter `dart format` 0,
  `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **191/191 PASS** (новый `embedded_hub_test.dart`);
  `node scripts/oc-guard.mjs all` 7/7; prettier/plugin syntax PASS.
- **LIVE QA Android (эмулятор `lansync36`, x86_64 debug APK с `libomnicinema_hub.so` x86_64):** после `pm clear`
  приложение без настройки запускает встроенный Hub (лог: manifest 1.1.0, 20 провайдеров, Kodik/Collaps/Alloha/Rezka
  балансеры зарегистрированы, TMDB-ключ подхвачен), UI сразу показывает витрины: ИИ-сериалы 8, Концерты 38, Клипы 38,
  Фильмы YTS 48, Аниме 64, Детям 25 (всего 221 карточка), без онбординга; `am force-stop` завершает и дочерний
  `libomnicinema_hub.so` (watchdog stdin). На локальном эмуляторе TMDB не резолвится из-за отравленного DNS хоста
  (`api.themoviedb.org → ::1`), поэтому витрины собраны key-free провайдерами.
- **LIVE QA Windows sidecar:** `omnicinema-hub.exe` с env встроенного режима (`127.0.0.1:18096`, SQLite включён):
  `/health` — 15/18 `ok`, `/localization/config` — enabled, 4 голоса; `/catalog/home` — 6 витрин / 204 карточки;
  закрытие stdin → процесс завершился (graceful).
- **CI/релиз (`b7705e9`, run `52673943170`):** все 8 job'ов `success`, включая новые шаги `Build embedded Go Hub
(Android ABIs)`, `Build embedded Go Hub sidecar`, `Embedded manifest asset is in sync`. Опубликован **build-51**
  (`auto-latest` + ветка `updates`, `release_tag=build-51`): размеры ассетов — universal APK 210.6 МБ, TV APK 210.5 МБ,
  arm64-v8a APK 79.7 МБ, armeabi-v7a APK 66.5 МБ, Windows x64 zip 81.5 МБ, Web/PWA 14.5 МБ. Проверка скачанных
  артефактов: внутри universal APK — `lib/arm64-v8a/libomnicinema_hub.so` (77.5 МБ),
  `lib/armeabi-v7a/libomnicinema_hub.so` (78.5 МБ), `lib/x86_64/libomnicinema_hub.so` (79.7 МБ) и
  `assets/flutter_assets/assets/hub/sources.manifest.json`; внутри Windows zip — `omnicinema-hub.exe` (76.7 МБ) и
  манифест-ассет. **Release APK установлен на эмулятор `lansync36` после удаления старой сборки:** чистый запуск без
  настройки поднял `libomnicinema_hub.so` и показал витрины: ИИ-сериалы 23, Концерты 53, Клипы 52, Фильмы YTS 48,
  Аниме 64, Детям 25 (265 карточек), без онбординга. **Windows zip распакован и запущен локально:** `OmniCinema.exe`
  (PID 18532) породил `omnicinema-hub.exe` (PID 17900), лог `%APPDATA%\com.thodstein\omnicinema\embedded_hub\hub.log`:
  manifest 1.1.0, 20 провайдеров, зарегистрированы Kodik/Rezka/Collaps/Alloha/YTS/Internet Archive/AniLibria/
  Dailymotion; после закрытия приложения процесс `omnicinema-hub.exe` завершился (0 процессов).
- **UI:** hero-баннер теперь использует и постер (с blur-фоном), если у карточек нет `backdrop_url` (на эмуляторе без
  TMDB hero также отображается).

### 2026-12-30 — пятая волна: DoH, живые TMDB/Alloha/Rezka-источники, ранжирование поиска, заголовки/зеркала и failover

- **Проблемы:** после установки APK с встроенным Hub каталог оставался «скудным» (TMDB-витрины и постеры не
  работали из-за отравленного DNS `api.themoviedb.org`/`image.tmdb.org → 127.0.0.1`); Alloha не воспроизводила
  тайтлы (старый `/direct` без секрета и без `Origin`-заголовков); Kodik отдавал чужие тайтлы; результаты поиска не
  показывали карточки из-за `Duplicate keys` (дубли `dailymotion:*` из клипов/концертов) и сортировались по
  алфавиту, а не по релевантности; в автономном режиме первыми шли торренты, требующие TorrServer, и 4K-потоки.
- **Go Hub:**
  - `internal/transport/doh.go` (+ `doh_test.go`): `DoHDialer` — системный DNS как fast-path, проверка публичности
    A-записей, DoH JSON `1.1.1.1`/`8.8.8.8` по IP-литералам, кэш по TTL 30–600 с, singleflight; подключён в
    `SplitTunnel.New` и `NewSNIFrontedClient`.
  - `internal/providers/tmdb/tmdb.go`: `with_origin_country` через `|`, параллельные витрины, новые полки
    Popular/Top rated; тесты обновлены.
  - `internal/balancers/alloha.go` + новый `alloha_borth.go` (+ `alloha_borth_test.go`): embed-flow `iframe →
viewporti/Borth (gE/gg/gz) → POST /bnsi/movies/{id}` с браузерными заголовками, выбор перевода (дубляж/МГО),
    rich-ответ со всеми озвучками, 2 качества на дорожку (лимит 40), `StreamOption.Headers`
    (`Origin`/`Referer`/UA/Accept/Accept-Language), `StreamOption.FallbackURLs` из зеркал `url1 or url2`, кэш
    ответов 5 минут; LIVE-проверка «Матрицы» — 34 опции (14 озвучек × 4K/1080p).
  - `internal/balancers/kodik.go`: строгая фильтрация по совпадению названия/оригинального названия.
  - `internal/balancers/collaps.go`: браузерные заголовки, приоритет manifest embed-хоста, stream headers, отбор
    кандидатов; `helpers.go`/`rezka.go`/`live_test.go`: `AppliesTo` для видео-категорий, санитизация.
  - `internal/streams/streams.go`: `StreamOption.Headers`, `FallbackURLs`, дедупликация `play_url`, короткий TTL
    (30 с) частичного кэша при таймауте балансера (тест `TestResolverCachesPartialResultBrieflyAfterBalancerTimeout`).
  - `internal/catalog/service.go`: `singleflight` для `Home`, ранжирование поиска `rankSearchResults` (совпадение
    title/original с нормализацией `ё→е` и артиклей, вес типа контента, бонусы TMDB/IMDB/постер/описание/рейтинг),
    дедупликация по ID и по `title/original_title + год + тип` (TMDB «Матрица» ↔ YTS «The Matrix» 1999, дубли
    `dailymotion:*`), сохранение провайдерского порядка полок; тесты `service_test.go`; `internal/cache/sqlite.go` —
    `synchronous=NORMAL`.
  - `backend/api/openapi.yaml`: `StreamOption.headers` и `StreamOption.fallback_urls`.
- **Flutter-клиент:**
  - `core/doh_http.dart`, `doh_http_io.dart`, `doh_http_stub.dart` (+ `test/doh_http_test.dart`):
    `HttpOverrides.global` с DoH-резолвером; вызов из `main.dart`.
  - `api/hub_models.dart`: `StreamOption.headers` и `fallbackUrls` (+ `test/stream_headers_test.dart`).
  - `features/catalog/catalog_controller.dart`: ранний приоритет 1080p на Mobile/TV (`defaultPreferredQuality`),
    `prioritizeOnlineStreams` при недоступном TorrServer, проверка `GET /api/v1/health`
    (`OmniHubClient.isTorrentServerAvailable`).
  - `features/player/player_controller.dart`: передача `headers` в `media_kit`, перебор `fallbackUrls` (зеркал) с
    сохранением позиции (`_sourceAttempts`), затем failover на «свежий» провайдер и только потом на оставшиеся
    опции (`_pickFailoverCandidate`), сброс попыток в `retry`/`switchSource`; тесты
    `mirror fallback_urls are retried before switching to next source`.
  - `ui/home_screen.dart`: результаты поиска — `SliverGrid` с ключами `search-<id>-<index>`, устранён
    `Duplicate keys`/пустой экран; каталог и поиск в `CustomScrollView`.
  - `test/donor_features_test.dart`: тесты дедупликации TorrServer-гейтинга и дефолтного качества;
    `test/player_controller_test.dart` — зеркала и failover.
- **Проверки (локально):** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS (37 пакетов);
  Flutter `dart format --set-exit-if-changed lib test` 0 изменений, `flutter analyze --no-pub` 0 issues,
  `flutter test --no-pub` **199/199 PASS**; `node scripts/oc-guard.mjs all` **7/7 OK**; plugin-syntax 3/3 OK; manifest
  asset `fc /b` синхронен.
- **LIVE QA (эмулятор `lansync36`, x86_64, debug APK с пересобранным x86_64 Hub):**
  - после `pm clear` встроенный Hub поднялся на `127.0.0.1`, TMDB-витрины через DoH: **12 полок** (вкл. Тренды,
    Новые релизы, Онгоинги, Дорамы, Детям, Фильмы YTS, Аниме, ИИ-сериалы, Клипы, Концерты); в логе — YouTube-фиды
    503 (без VPN), Jikan timeout, при этом каталог полный.
  - поиск «Matrix»: первым идёт локализованный «Матрица» (1999, TMDB ID, 8.3, «Боевик/Фантастика», русское
    описание), дубли `dailymotion:*` устранены (95 результатов, сетка карточек отрисована, ошибок нет).
  - карточка «Матрица»: онлайн-источники впереди торрентов (TorrServer нет), `1080p` первым; resolve «Матрицы» в
    Hub — 44 опции (yts 3, rezka 5, internetarchive 2, alloha 34) с `fallback_urls` у Alloha; холодный старт:
    попытка 1 — 4.51 с / 10 опций (Alloha не успела в 4.5 с), повтор через 30 с (частичный TTL) — 3.33 с / 44
    опции, Alloha ok (latency 3622 мс).
  - воспроизведение: Alloha 1080p/4K открывалась в `media_kit`, таймкод шёл (00:12–00:13/6:18; заголовки `Origin`
    доходят до HLS-субресурсов); после серии тестовых запросов CDN `userplay.live` и зеркало `play-revers.live`
    стали отвечать 403 с этого IP — плеер перебрал зеркала (`зеркало 2/2 недоступно`), затем по приоритету
    провайдеров переключился на Internet Archive и воспроизвёл поток (00:12/02:30, кадры отрисованы).
- **Ограничения/наблюдения:** Alloha CDN ограничил тестовый IP после десятков запросов (внешний rate-limit; в
  коде — `fallback_urls` + failover на другого провайдера); Collaps из РФ отдаёт 422 (нужен прокси/VPN);
  YouTube-фиды и Dailymotion CDN без VPN недоступны; TorrServer/Prowlarr/JacRed/PocketBase в автономную поставку не
  входят.
- **CI/релиз `abf0534`:** run `52698539459` — все job'ы `success`; опубликован **build-53** (Latest, `release_tag`
  `build-53`, `auto-latest` обновлён).
- **Доработка по ревью `abf0534`:** `ErrNoMatch` (несовпадения не считаются сбоем health и не отправляют балансер в
  cooldown); `Alloha` не кэширует неполный результат, глубоко копирует опции и ограничивает кэш 128 записями;
  `findItem` продолжает перебор названий при ошибке и валидирует IMDB-ответ по названию/году; SSRF-валидация
  embed-ссылок (`validateEmbedURL`, только http(s) без userinfo, запрет localhost/private/link-local при публичном
  `base_url`), `Referer` Alloha из `base_url`; категории `AppliesTo` из манифеста (`SetCategories` в `cmd/hub`);
  Kodik отбрасывает несовпадающий год (±1) и не-совпадения; `rankSearchResults` — вес совпадения ×3 (совпадение
  доминирует над метабонусами); Resolver санитизирует `headers` (без CRLF/секретных/невалидных имён) и
  `fallback_urls` (http(s), дедуп, ≤8); частичный TTL 30 с применяется при любом дедлайне группы балансеров; `Home`
  singleflight отвязан от контекста первого вызывающего и не кэширует пустой результат при отказе всех провайдеров;
  Go DoH — singleflight с отвязкой контекста, кэш ≤128, CGNAT/TEST-NET/reserved; Dart DoH — LAN/локальные имена и
  системный fast-path, CGNAT/reserved, передача `SecurityContext` в TLS; авто-next применяет
  приоритеты 1080p/онлайн (`_orderResolvedStreams`), `canPlay` учитывает `fallbackUrls`; openapi описывает
  `HealthResponse`/`ProviderHealth`. Новые/обновлённые тесты: `TestResolverNoMatchIsHealthySuccess`,
  `TestResolverSanitizesHeadersAndFallbackURLs`, `TestHomeSingleflightSurvivesCallerCancelAndSkipsEmptyFailureCache`,
  `resilience_test.go` (SSRF, partial cache Alloha, категории, Kodik год), `TestDoHResolverSharedLookupSurvivesFirstCallerCancel`,
  Dart DoH LAN/parse, `canPlay`/fallback-заголовки, авто-next 1080p.
- **Проверки доработки `abf0534` (локально):** `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS
  (37 пакетов); Flutter `dart format` 0 изменений, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub`
  **201/201 PASS**; `node scripts/oc-guard.mjs all` 7/7 OK; prettier/plugin-syntax PASS.
- **CI/релиз `de55ca9` (доработка по ревью):** run `52701880989` — все job'ы `success`; опубликован **build-54**
  (Latest, `release_tag=build-54`, `auto-latest` обновлён; manifest `build: 54`, `release_tag: build-54`, подпись
  `omnicinema-1`). Размеры ассетов: universal APK 221 060 331 Б, arm64 APK 83 649 759 Б, armeabi-v7a APK
  69 848 856 Б, TV APK 220 904 351 Б, Windows x64 zip 85 553 383 Б, Web/PWA 15 203 474 Б.

### 2026-12-31 — шестая волна: закрытие всех остатков ТЗ и кандидатов, ключи, новые источники, редизайн

- **Плеер:** Still Watching (время/серии, пауза, «Продолжить»/«Остановить»), локальные skip-метки (шторка «Метки
  пропуска»), watchdog запуска потока 12 с → failover, AFR (`estimated-vf-fps` → Android `preferredDisplayModeId`) и
  passthrough (`audio-spdif`), настройки в UI; тесты `player_wave_test.dart` + обновлённые player-тесты.
- **Библиотека/TV/IPTV:** Drift schema v5 (`Bookmarks.status`), вкладка статусов, экспорт/импорт JSON (merge/replace,
  LWW, лимиты, vault reject), `TvPreferences` (заставка 1–60 мин, порядок/видимость рядов), `TvScreensaverOverlay` +
  `TvScreensaverController`, `TvSettingsCard` (встроен в `settings_screen.dart`), EPG-напоминания с колокольчиками,
  чипом, периодической проверкой и SnackBar «Через N минут/Сейчас в эфире» с «Смотреть».
- **Дизайн:** `OmniPalette` ThemeExtension + `design_tokens.dart` + `ambient_background.dart`; переработаны
  `PosterArtwork`/`MediaPosterCard`/`SectionHeader`/скелетоны; адаптивная `CatalogBrowseScreen` 2–7 колонок с
  hero-счётчиком, фильтрами/сортировкой/сбросом, пустыми состояниями, D-Pad; контраст AA проверен тестами.
- **Backend/источники/ключи:** рабочие ключи `KP_API_KEY`, `TRAKT_CLIENT_ID`, обновлён `ALLOHA_TOKEN`, добавлены
  `HDVB_TOKEN`/`ALLOHA_PUBLIC_IP` (`.env`, GitHub Secrets, `--dart-define=OMNI_*` в embedded Hub и workflow); адаптеры
  `hdvb_adapter` (apivb.com) и `rutube_adapter` (rutube.ru) с unit/live-тестами, манифест и ассет синхронизированы;
  live-проба `probeLiveStream` не шлёт `Range` для `.m3u8` и проверяет `#EXTM3U`; Rutube принимает числовой `id` в
  play options и разрешает 12+/16+/18+ для standard (kids отклонён).
- **LIVE Hub (собранный `cmd/hub`, parser-proxy 10882, 2026-12-31):** `/catalog/home?profile_type=standard` — 12
  витрин / 389 карточек; `/catalog/search?q=Матрица` — 28 результатов, первый `tmdb:603` «Матрица» (1999);
  `/streams/resolve` «Матрица» — 44 опции (yts 3, alloha 34, rutube 3, internetarchive 2, hdvb 1, collaps 1),
  «Дюна» — 25; пробы потоков: Alloha 206 `application/vnd.apple.mpegurl`, Rutube 200 HLS, HDVB валидный `#EXTM3U`,
  Kodik live 4 опции 200, Alloha live 14 опций 200, Rutube live фильм/сериал PASS.
- **Проверки (локально):**
  - `cd backend; gofmt -l .` — пусто; `go vet ./...` — PASS; `go test ./... -count=1` — PASS (37 пакетов).
  - `cd apps/client; dart format --output=none --set-exit-if-changed lib test` — 0 изменений; `flutter analyze --no-pub`
    — 0 issues; `flutter test --no-pub --concurrency=2` — **264/264 PASS**.
  - `node scripts/oc-guard.mjs all` — 7/7 OK; prettier/plugin-syntax — PASS; `cmp` манифеста backend/asset — OK.
- **Харденинг по ревью (`f1568bc`):** watchdog запуска считается только по реальному прогрессу `position > 0`
  (`playing=true` от media_kit не снимает таймер), Still Watching игнорирует паузы таймера > 10 мин (сон/фон), оверлей
  модален (`ExcludeFocus`/`IgnorePointer` под ним, автoфокус на «Продолжить»), `dispose` инвалидирует
  `_openGeneration`; AFR игнорирует транзиентный 0 fps; TV-заставка подавляется на pushed-маршрутах
  (`RouteObserver` + `omniRouteObserver`) и блокирует фокус подложки; Kids: импорт библиотеки отклоняется
  (`ArgumentError`), кнопки экспорта/импорта скрыты, stale-ряды очищаются при смене профиля; `replace`-импорт
  сохраняет device-scopes `sync`/`downloads`; SSRF-защита новых адаптеров валидирует каждый redirect-hop и
  trailing-dot хосты (`localhost.`), проверяет финальный URL до чтения тела; `docker-compose.yml` получил
  `HDVB_TOKEN`; Android AFR выбирает режим с сохранением разрешения; экспорт библиотеки показывает превью (4k
  символов) и ловит ошибки буфера; медиа-постеры используют `cacheWidth`; `settings_screen` не зависает в
  `_saving` при ошибке; IPTV-сохранения сериализованы, `init()` ждёт загрузку prefs, напоминания не показываются
  поверх других маршрутов и не теряются без messenger. Новые тесты: watchdog при `playing=true` без прогресса,
  фоновая пауза Still Watching, Kids import reject, replace+sync/downloads, SSRF redirect/trailing dot.
- **Сборки и CI:** локально `flutter build web --release --no-web-resources-cdn --no-pub` — PASS; `flutter build apk
--debug --no-pub --target-platform android-x64` — PASS. CI run `52854696084` (`ec77ec5`) выявил ошибки Web
  (`NativePlayer.setProperty` на web) и Android (`Display` import) — исправлено в `e5e7ab3`; run `52857489464`
  (`e5e7ab3`) собрал все артефакты, но publish упал на HTTP 500 GitHub API при обновлении `auto-latest`; в workflow
  добавлены retry и очистка старых ассетов перед загрузкой.
- **CI/релиз `bccc67d`:** run `52865167722` — все job'ы `success` (guards, client-test, Go Hub, Android APK
  Mobile/TV, Windows x64, Web/PWA, Publish); опубликован **build-59** (Latest, `release_tag=build-59`), `auto-latest`
  обновлён (8 ассетов: universal/arm64/armeabi-v7a/TV APK, Windows zip, Web/PWA zip, `omnicinema_update.json`,
  `SHA256SUMS.txt`), подписанный манифест на ветке `updates` — `build: 59`, `release_tag: build-59`. Предыдущий run
  `52857489464` (`e5e7ab3`) собрал все артефакты, но publish упал на HTTP 500 GitHub API при обновлении `auto-latest`;
  в `bccc67d` добавлены retry и очистка старых ассетов перед загрузкой — повторный прогон прошёл полностью.
- **Остаточные внешние ограничения:** Rezka (`REZKA_COOKIE`/CIS-выход), Collaps/Dailymotion/YouTube без VPN/прокси,
  локальный Docker/arm64-устройство/ATL Windows — без изменений (см. `docs/10_BACKLOG.md`).

### 2026-12-31 — седьмая волна: акцентные палитры, субтитры/кадр, умные полки и новые источники

- **Темы/дизайн:** 5 акцентных палитр (`violet/amber/emerald/crimson/ocean`) с русскими подписями в
  `ThemeController` + persist `ui.accent_palette`, `OmniTheme.dark/light({accent})`; обогащены компонентные темы
  (Card/Button/Chip/Input/SegmentedButton/Switch/Slider/Progress/Tooltip/Scrollbar/PopupMenu/SnackBar/Dialog/
  BottomSheet/Navigation/Divider/ListTile), градиентные кнопки, `buttonGradient`/`surfaceTintGradient`, третий glow
  и виньетка в `OmniAmbientBackground`, палитра в TV-заставке; выбор в «Оформление → Акцентная палитра»
  (`appearance-accent-<name>`). Тесты `theme_accent_test.dart` (WCAG AA всех 5 палитр dark/light).
- **Плеер:** `PlaybackPreferences` (`subtitleFontSize` 16–48, `subtitleBackgroundOpacity` 0–0.9, `VideoFitMode`
  contain/cover/fill), `PlaybackBackend.setSubtitleStyle`/`setVideoFit`, `MediaKitBackend` (SubtitleViewConfiguration/
  Video.fit), `PlayerController` применяет при создании backend и открытии потока/файла (плюс публичные сеттеры
  `setSubtitleStyle`/`setVideoFit` для рантайм-вызовов; настройки из UI вступают в силу при следующем открытии
  плеера/потока); UI «Субтитры и кадр» в настройках. Тесты `player_settings_rich_test.dart` (7).
- **Главная/каталог/библиотека:** `CatalogController.similarFor` + полка «Потому что вы смотрели» (skeleton,
  кэш/инвалидция, Kids не показывает), `MediaPosterCard.rank`/Топ-10, приветствие по времени суток/статистика,
  поиск/сортировка/сводка/обогащённые карточки в библиотеке, «Случайный тайтл» и чипы активных фильтров в каталоге;
  исправлен 1px overflow рейла «Похожее». Тесты `home_rich_test.dart` (16).
- **Источники (Go):** `okru_adapter` (cookie-jar + VK ID autologin stub → `data-options` → HLS/MP4, 20 опций live,
  HLS 200), `peertube_adapter` (SepiaSearch → instance API → HLS/MP4, live HLS 200), `wikipedia_wikidata`
  (Wikipedia API + Wikidata SPARQL → описание/жанры/постеры/ID, retry на busy, live PASS), ротация токенов Alloha
  (`ALLOHA_TOKEN_FALLBACKS`, проброс в .env/GitHub Secrets/workflow/embedded Hub/docker-compose, live fallback PASS);
  манифест `1.2.0`, asset синхронен. Внешние блокеры: VK Video (логин), Piped/Invidious (бот-защита/нестабильны),
  Vimeo (CAPTCHA), OMDb (ключ).
- **Ревью-фиксы (в этой же волне):** `Resolver.cacheKey` включает `profile_type` — standard-кэш больше не отдаёт
  Kids-выдачу OK.ru/PeerTube/Rutube/HDVB (тест `TestResolverCacheKeySeparatesKidsProfile`); `seriesTitleMatches`
  понимает `S01E01`/`S1E1`/`1x01` и ведущие нули в русских шаблонах (тест
  `TestSeriesTitleMatchesCompactSeasonEpisodeFormats`); `okruFlexInt` принимает дробные числа (`1080.0`); исправлены
  формулировки в доках про применение настроек субтитров/кадра (вступают в силу при следующем открытии плеера/потока,
  публичные сеттеры — для рантайм-вызовов).
- **Проверки (локально):** `cd backend; gofmt -l .` пусто; `go vet ./...` PASS; `go test ./... -count=1` PASS
  (38 пакетов); live `TestLiveOKRu`/`TestLivePeerTube`/`TestLiveWikipediaMetadata`/`TestLiveAlloha`/`TestLiveAllohaFallbackToken`
  — PASS. Flutter: `dart format` 0 изменений; `flutter analyze --no-pub` 0 issues; `flutter test --no-pub` **302/302
  PASS**. Root: `node scripts/oc-guard.mjs all` 7/7; prettier/plugin-syntax PASS; `cmp` манифеста OK.
- **CI/релиз `f89e97d`:** run `52906346727` — все job'ы `success` (guards, client-test, Go Hub, Android APK
  Mobile/TV, Windows x64, Web/PWA, Publish); опубликован **build-61** (Latest, `release_tag=build-61`),
  `auto-latest` обновлён (8 ассетов: universal/arm64/armeabi-v7a/TV APK, Windows zip, Web/PWA zip,
  `omnicinema_update.json`, `SHA256SUMS.txt`), подписанный манифест на ветке `updates` — `build: 61`,
  `release_tag: build-61`.
- **Остаточные риски ревью:** DNS-rebinding через публичные домены (валидация `validateEmbedURL` синтаксическая;
  нужен dial-guard на уровне транспорта — существующие адаптеры тоже затронуты); ошибка detail-страницы одного
  кандидата OK.ru/PeerTube может учитываться health-трекером как сбой балансера; лимит опций PeerTube HLS и
  base-path инстанса; Wikipedia: лимиты длины полей/Retry-After/PosterURL-валидация; UI-настройки субтитров/кадра
  применяются к плееру при следующем открытии (не горячо).

### 2026-12-31 — восьмая волна: единый каталог источников, YouTube/VK/IVI, key-free торренты, TorrServer/PocketBase в поставке и перевод

- **Единый поиск и галерея из всех источников:** metadata-провайдеры `vkvideo`/`okru`/`peertube`/`rutube`/`youtube`
  (поиск + своя полка + вклад в общую полку `all_sources` «Все источники»), точный resolve по `media_id`/
  `source_url` в адаптерах (VK `video.get`, OK.ru embed, PeerTube instance API, RuTube play options, IVI `light`);
  клиент — бейджи источника на карточках (`CardSourceBadge`), фильтр источников в `CatalogBrowseScreen`, строка
  «Источник» в шторке. Live: Search «матрица» — 66 карточек новых источников, Home — `all_sources` 81 карточка,
  Kids — 0 карточек новых источников.
- **Новые источники:** `vkvideo_adapter`+провайдер (анонимный токен `login.vk.ru/?act=get_anonym_token`,
  `catalog.getVideoSearchWeb2`/`video.get`; live 4K/1080p MP4 206; ссылки IP-bound ~3 сут, без кэша потоков);
  `ivi`+`ivi_adapter` (ТОЛЬКО AVOD: `drm_only=false` + `content_paid_types` содержит AVOD; `POST api.ivi.ru/light`;
  4500/4506 → `ErrNoMatch`; live фильм и серия 720p MP4 206); `omdb` и `poiskkino` (публичные ключи OSS, ротация +
  sticky + кэш 24 ч; OMDb HTTP/1.1-клон; live OMDb 4/4, PoiskKino «Матрица (1999)» kp=301/tmdb=603);
  `youtube`+`youtube_adapter` (Piped search 2 инстанса + cooldown, InnerTube `player` через
  `transport.NewSNIFrontedChainClient` `front_sni=www.google.com`, клиенты ANDROID_VR/ANDROID/IOS, muxed MP4 + HLS,
  SABR/LOGIN_REQUIRED → `ErrNoMatch`; live Piped 20 id, `youtube:dQw4w9WgXcQ` → MP4-опция; воспроизведение с VPN:
  Android TUN, desktop mpv `http-proxy`/Dart `findProxy` только для внешних URL).
- **Key-free торренты:** `knaben_public` (`api.knaben.org/v2/search`, `s=20`, gzip, `{hits}`) и `apibay_public`
  (`apibay.org/q.php?cat=200`, sentinel `id:0`, магнит из hash); `buildSearchers` из манифеста (Prowlarr без ключа
  и JacRed без URL пропускаются), `Resolver.SetSearchers` (атомарно, hot reload); live Resolver без Prowlarr/JacRed —
  60 опций за 1.75 с; E2E Hub `/health` — `knaben_public`/`apibay_public` ok. Ограничение: Knaben не индексирует
  кириллицу.
- **Collaps/Rezka/Dailymotion:** Collaps — пул list-доменов (`apicollaps.cc`) и 6 `embed_hosts`, прямые
  `/embed/imdb|kp` (`kp_id` в `POST /streams/resolve` + openapi + клиент), ретраи 422/406/403/5xx как ошибка хоста,
  единые UA/Origin/Referer embed↔поток, качество из HLS master; live из РФ без прокси PASS (1 опция HLS 200).
  Rezka — зеркала `hdrzk.org`/`rezka-ua.tv`, APK-заголовки/куки для `app_headers_hosts`, логин
  `REZKA_LOGIN`/`REZKA_PASSWORD` (`/ajax/login/`), random UUID `favs`, классификация login-портала/403-105/
  session-expired/405; live поиск `hdrzk.org` PASS (5 элементов); потоки требуют аккаунт. Dailymotion
  `player_base_url` → `cdndirector.dailymotion.com` (metadata 200 из РФ; playback 403 E005 без VPN).
- **Автономная поставка:** Windows zip — `TorrServer-windows-amd64.exe` (MatriX.153, GPL-3.0) и `pocketbase.exe`
  (v0.40.6, MIT) с pinned SHA-256, `pb_migrations` (`omnicinema_sync`, owner-only), `licenses/`; Android APK —
  `libtorrserver.so` в `jniLibs` (3 ABI, pinned SHA-256, `keepDebugSymbols`). Desktop launcher: TorrServer на
  loopback (RAM-настройки через `/settings` get→set→get, `/shutdown`), `TORRSERVER_URL` в Hub; PocketBase на
  `127.0.0.1:8095` (свободен → запуск, здоровый → переиспользование, занят → пропуск); Android
  `EmbeddedHubBridge` — запуск/остановка sidecar, port-файл, осиротевшие процессы. Live smoke: `/echo`,
  `/settings` set→get, `/shutdown`, PocketBase health/signup/sync/изоляция PASS.
- **Перевод:** кнопка `detail-translate-button`/переключатель `detail-translation-toggle` в шторке (через
  `POST /api/v1/subtitles/translate` `format=text`), настройка `settings-auto-translate-overview` «Автоматически
  переводить описания иностранных источников» (`catalog.auto_translate`, по умолчанию выкл.); RU-локализация плеера
  остаётся отдельной.
- **VPN→клиент:** `VpnProxyProvider.proxyUrl`, `MediaKitBackend` mpv `http-proxy` только для внешних URL
  (`effectiveMpvHttpProxy`/`MpvHttpProxyTracker`, локальный TorrServer — direct), `setRuntimeHttpProxy` +
  `findProxy` в DoH-HTTP-клиенте (loopback/LAN — DIRECT), проброс в активные `PlayerController` из `AppShell`.
- **Проверки (локально):** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS (47 пакетов);
  live VK/IVI/YouTube/OK.ru/PeerTube/RuTube/Knaben/Apibay/Collaps/Rezka/Dailymotion — PASS; Flutter `dart format` 0,
  `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **354/354 PASS**; `node scripts/oc-guard.mjs all` 7/7;
  prettier/plugin-syntax PASS; SHA-256 манифестов совпадает; `node --check` миграции PocketBase OK.
- **Hardening по независимому ревью и аудиту безопасности:**
  - безопасность: `transport.SafeNetworkError` — OMDb-ключи и поисковые query больше не попадают в ошибки/логи/health
    (OMDb/PoiskKino/все новые провайдеры); DoH-dialer больше не откатывается к сырому системному dial при
    DNS-rebinding/сбое DoH (только публичные IP или ошибка); SNI-фронт YouTube в chain-режиме проверяет hostname
    decoy-сертификата (`www.google.com`, live PASS); allowlist env-имён манифеста + проверка в `envValue`, guard
    синхронизирован; `transport.NewRedirectGuardedClient` подключён ко всем внешним провайдерам, балансерам (включая
    Rezka/Collaps/YouTube) и searcher'ам (Knaben/Apibay), плюс SSRF-валидация потоков Collaps и ссылок Rezka; Kids
    больше не опрашивает не-kids/UGC-провайдеров (`providerFitsProfile`); лимит 16 КиБ для текстового перевода;
    токен Collaps только доверенным embed-хостам; `updateRule` PocketBase фиксирует `user`; `docker-compose.yml`
    публикует TorrServer/Prowlarr/JacRed/PocketBase только на loopback и требует `HUB_API_TOKEN`; Android-sidecar
    применяет RAM-настройки TorrServer; клиентский DoH трактует IPv4-mapped IPv6 как локальные.
  - корректность/производительность: `Home(category)` фильтрует items (провайдеры + `loadHome`); категории
    RuTube/PeerTube в манифесте синхронизированы с адаптерами (`concerts/clips/series`); embedded Hub не регистрирует
    JacRed на docker-имя; Anubis Rezka ограничен по difficulty и отменяется по ctx, regexp вынесены; ранний выход
    `resolveCandidates` с отменой медленных кандидатов; `client_id` VK только из манифеста; hot reload обновляет
    список health-провайдеров; VPN-краш sing-box синхронизирует `VpnController` (сброс прокси у HTTP/плееров);
    Android-мост останавливает sidecar-ы в фоне (без блокировки main thread); desktop-сайдкары сохраняют/чистят
    осиротевшие pid/port (`sidecars.json`); экран «Лицензии» в настройках.
- **CI/релиз `2b6b319`:** run `52934082670` — все job'ы `success` (guards, client-test, Go Hub с `-race`, Android APK
  Mobile/TV с `libtorrserver.so`, Windows x64 с TorrServer/PocketBase/pb_migrations/licenses, Web/PWA, Publish);
  опубликован **build-64** (Latest, `release_tag=build-64`), `auto-latest` обновлён (8 ассетов; universal 283.6 МБ,
  TV 283.4 МБ, arm64 103.5 МБ, armeabi-v7a 91 МБ, Windows zip 119.1 МБ, Web/PWA 14.6 МБ, манифест, SHA256SUMS),
  подписанный манифест на ветке `updates` — `build: 64`, `release_tag: build-64`. Артефакты проверены распаковкой:
  в Windows zip — `TorrServer-windows-amd64.exe`, `pocketbase.exe`, `pb_migrations/1700000000_omnicinema_sync.js`,
  `licenses/*`, `omnicinema-hub.exe`; в arm64 APK — `lib/arm64-v8a/libtorrserver.so` + `libomnicinema_hub.so` +
  `assets/licenses/*`. Промежуточный run `52932547600` (`36e7890`) был красным: флейк тестов раннего выхода под
  `-race` (исправлен синхронизацией каналов, 100 прогонов PASS) и транзиентный HTTP 429 Maven Central в Android-job.

### 2026-12-31 — девятая волна: подпись APK V1+V2+V3, ремонт обновлений, иконка-хлопушка и кино-брендинг

- **Подпись APK V1+V2+V3:** `apps/client/android/app/build.gradle.kts` — `enableV1Signing/enableV2Signing/
enableV3Signing = true` в release и debug signingConfig (HarmonyOS/Huawei читает сертификат из JAR `META-INF/*.SF`,
  Android 7+ — V2/V3). Причина дефекта: build-65 подписан только V2 (`apksigner verify --min-sdk-29` без
  `--min-sdk-version 23` не проверяет V1), поэтому HarmonyOS отклонял пакеты.
- **Rust-гейт `oc-guard apk-signing`:** новый модуль `tools/oc-guard/src/apk.rs` (парсинг EOCD, central directory,
  APK Signing Block: v2 `0x7109871a`, v3 `0xf05368c0`/v3.1 `0x1b93ad61`; V1 = `META-INF/MANIFEST.MF` + `.SF` +
  `.RSA/.DSA/.EC`), подкоманда в `main.rs`/`scripts/oc-guard.mjs`, 8 unit-тестов. На реальном build-65 APK:
  `FAIL ... (v1(JAR)=false v2=true v3=false)`.
- **Обновления — причина и починка:** `versionCode` universal/TV/Windows/Web = `APP_BUILD + 5000` (`UPDATE_BUILD`),
  split APK = `APP_BUILD`; манифест `build` = versionCode (`5066`) + новое `build_number` = последовательность CI
  (`66`), `--build-seq` в `scripts/generate_update_manifest.mjs` (входит в подписываемый canonical JSON).
  `UpdateManifest.buildNumber/displayBuild`, `AppVersion.displayBuild` (нормализация +1000/+2000/+5000), UI
  «Доступно обновление 0.2.0 (сборка 66)»; старые клиенты (2065) видят `5066` и ставят universal поверх себя.
  Потоковое скачивание в `.part` + инкрементальный SHA-256 (без буфера в RAM), `streamIdleTimeout` 30 с, таймаут
  манифеста 4 с; Android-ошибки без браузерного fallback; Windows self-update `apply-update.ps1`
  (WaitForExit → Expand-Archive → копирование → перезапуск, лог, самоудаление); Web — `installLink`.
  Новый API `UpdateInstaller` и `update_file_writer_{io,stub}.dart`; тесты `update_service_test.dart` — 33.
- **Иконка-хлопушка и брендинг:** Android adaptive (v26/v33 + monochrome), legacy mipmap 48–192, `roundIcon`, TV
  баннер 320×180/640×360 (`@drawable/tv_banner`), Windows ICO 16–256, Web icons/maskable/favicon, splash
  `launch_background` + `values(-night)-v31` SplashScreen API, `OmniBrandMark` (`CustomPainter`) в шапке главной,
  desktop-рейле, mobile AppBar, TV-заставке и «О приложении»; окно Windows `OmniCinema`, `Runner.rc`, `web/index.html`
  (`lang=ru`, theme-color #08090E, title), `web/manifest.json` (русский, #08090E). Версия `0.2.0+1`.
  Документация: `docs/04` §15, `docs/08` §1.2–1.4, `docs/10_BACKLOG.md`.
- **Проверки (локально):** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./...` PASS (47 пакетов); Flutter
  `dart format` 0 (180 файлов), `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **375/375 PASS**;
  Rust `cargo test` 8/8; `node scripts/oc-guard.mjs all` 7/7; prettier, plugin-syntax, `cmp` манифеста PASS;
  смоук `generate_update_manifest.mjs` (`--build 5066 --build-seq 66`) + проверка Ed25519-подписи — PASS; локальная
  release-сборка APK (android-arm64, `--build-name=0.2.0 --build-number=5066`, ключ из бэкапа через временный
  `key.properties`, удалён после проверки): `apksigner verify --verbose --print-certs --min-sdk-version 23` —
  `Verifies`, `v1=true`, `v2=true`, `v3=true`, `Signer #1 DN: CN=OmniCinema, OU=Personal, O=OmniCinema, C=RU`;
  `node scripts/oc-guard.mjs apk-signing` — `OK (v1(JAR)=true v2=true v3=true)`; `aapt2 dump badging` —
  `versionCode='5066' versionName='0.2.0'`, `label='OmniCinema'`, `banner=res/O5.png`; в ресурсах APK —
  `ic_launcher_{foreground,background,monochrome}`, `splash_logo`, `tv_banner`, `color/splash_background`.
- **CI/релиз `5defbbd`:** run `52950071668` — все job'ы `success` (Version metadata, Guards & harness, Go Hub с `-race`,
  Flutter 375 тестов, Android Mobile/TV с проверкой подписей `apksigner --min-sdk-version 23` + `oc-guard apk-signing`,
  Windows x64, Web/PWA, Publish); опубликован **build-66** «OmniCinema 0.2.0 (сборка 66)» (Latest,
  `release_tag=build-66`), `auto-latest` обновлён (8 ассетов: universal 298.8 МБ, TV 298.7 МБ, arm64 109.9 МБ,
  armeabi-v7a 96.8 МБ, Windows zip 125.0 МБ, Web/PWA 16.0 МБ, манифест, SHA256SUMS). Манифест на ветке `updates`:
  `version=0.2.0`, `build=5066`, `build_number=66`, подпись `ed25519/omnicinema-1` проверена (`verify=true`, payload
  содержит `build_number`). Скачанные артефакты: arm64 APK (`versionCode=2066`, SHA-256 = манифест,
  `META-INF/{MANIFEST.MF,CERT.SF,CERT.RSA}`, `libomnicinema_hub.so` + `libtorrserver.so` + `libgojni.so`) и universal APK
  (`versionCode=5066`, SHA-256 = манифест, `icon=res/IG.xml`, `banner=res/O5.png`) — `apksigner --min-sdk-version 23`:
  v1=true v2=true v3=true; `oc-guard apk-signing`: OK (2/2).

## Шаблон записи о закрытии этапа

**Run 18** (`7e0e0d8`, персистентный SQLite-кэш `Resolver`): все job'ы `success`, `auto-latest` и ветка `updates` — build 18.
**Run 19** (`f2f89a7`, SQLite-кэш каталога): все job'ы `success`, `auto-latest` и ветка `updates` — build 19.
**Run 20** (`be594c3`, адаптеры Kodik/Rezka/Collaps/Alloha + параллельный resolve + TorrServer MatriX.153 + live-тесты):
все job'ы `success` (guards, hub, client-test, android, windows, web, publish), `auto-latest` и ветка `updates` — build 20
(`released_at 2026-12-27T14:48:06Z`).
**Run 21** (`33c80a8`, M1 завершён + YTS/AniLibria/Kitsu/AniList/Dailymotion/YouTube/Eporner + hot reload + security):
все job'ы `success`, `auto-latest`/`updates` — build 21.
**Run 22** (`c01a4f8`, hardening по ревью: балансеры/circuit breaker, YTS year/imdb, атомарный hot reload, TMDB kids,
guard Rust, лимит тела, IPTV reload): все job'ы `success`, `auto-latest`/`updates` — build 22
(`released_at 2026-12-27T16:48:04Z`).

### 2026-12-27 — M2/M1: SQLite-кэш каталога (поиск и витрины переживают перезапуск)

- **`internal/catalog`:** `Service.WithCacheStore(*cache.Store)` — второй (persistent) уровень поверх in-memory TTL-кэша:
  результаты `Search` (ключ `catalog:search:<profile>:<category>:<query>`, TTL 5 мин) и `Home`
  (`catalog:home:<profile>:<category>`, TTL 1 ч) пишутся/читаются через ModernC SQLite; при попадании согревается и
  in-memory слой, возвращаются клоны карточек (мутации не портят кэш). `cmd/hub/main.go` подключает тот же
  `cache.Store`, что и `Resolver`, с фоновой очисткой истёкших записей раз в час; при недоступности файла Hub работает на
  in-memory кэше.
- **Тест:** `persistent_test.go` — новый экземпляр `Service` с тем же файлом БД отдаёт search и home без вызовов
  провайдеров, поля карточек (`tmdb_id`, рейтинг) и полки сохраняются.
- **Проверки:** `gofmt` чисто, `go vet ./...` PASS, `go test ./...` PASS (19 пакетов), guard `all` — 7/7.

```markdown
### YYYY-MM-DD — M<N>: <краткое название>

- Что сделано: …
- Изменённые/созданные файлы: …
- Проверки:
  - `go vet ./...` → …
  - `go test ./...` → …
  - `flutter analyze --no-pub` → …
  - `flutter test --no-pub` → …
  - `node scripts/oc-guard.mjs all` → …
- Открытые вопросы/ограничения: …
```
