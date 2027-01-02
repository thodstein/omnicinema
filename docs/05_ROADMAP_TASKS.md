# OmniCinema — Дорожная карта и инженерный план (M0–M6)

> Источник: `02_ТЗ_Архитектура_Источники_и_План_OmniCinema.docx` (§4), `01_AGENTS_Правила_и_Стартовый_Промпт.docx`.
> Правило: этапы выполняются строго по порядку; переход к следующему — только после закрытия предыдущего и отчёта по
> чек-листу. Фактический статус ведётся в `PROGRESS.md`.

Обозначения: `[ ]` — не начато/не закрыто, `[x]` — выполнено и подтверждено проверкой. Отметки о фактическом
выполнении дублируются в `PROGRESS.md` с датой, командами и результатами.

## M0 — Инициализация и DevOps-фундамент

**Цель:** монорепозиторий, Docker Compose, скелет Go Hub и проекта Flutter, готовый инструментарий качества.

| #    | Задача                                                                                                                | Артефакты                                                                                                  |
| ---- | --------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| M0.1 | Развернуть структуру монорепозитория: `backend/` (Go Hub), `apps/client/`, `deploy/`, `scripts/`, `tools/oc-guard/`   | каталоги, `.gitignore`, `.editorconfig`, `README.md`                                                       |
| M0.2 | Базовый `docker-compose.yml`: TorrServer (RAM-профиль), Prowlarr, FlareSolverr, JacRed, PocketBase, `omnicinema-hub`  | `docker-compose.yml` (есть), `.env.example`, проверка конфигурации (на машине без Docker — статическая/CI) |
| M0.3 | Скелет Go Hub: `go.mod`, роутер (Gin или Fiber — зафиксировать решение), логирование Zap, конфиг из env               | `backend/go.mod`, `backend/cmd/hub/…`, `backend/internal/…`, `backend/Dockerfile`                          |
| M0.4 | Инициализировать Flutter-проект с кроссплатформенными таргетами (android, windows, web; linux/macos — по возможности) | `apps/client/` (`pubspec.yaml`, платформенные каталоги)                                                    |
| M0.5 | Инструментарий AI-агента и качества: `.opencode/`, `AGENTS.md`, `docs/01–07`, guard CLI, `scripts/oc-guard.mjs`       | `.opencode/**`, `scripts/**`, `tools/oc-guard/**` (подготовлено на этапе env-prep)                         |
| M0.6 | CI-каркас (GitHub Actions): `go vet/test`, `flutter analyze/test`, guard-проверки                                     | `.github/workflows/ci.yml` (создать при необходимости; remote/CI — по решению владельца)                   |

**Критерии готовности M0:**

- `go build ./...` и `go vet ./...` в `backend/` проходят; `go test ./...` — зелёный (минимум smoke-тест `/health`).
- `flutter analyze --no-pub` в `apps/client/` — 0 issues; `flutter test --no-pub` — зелёный.
- `node scripts/oc-guard.mjs all` — PASS (warning'и `REPLACE_WITH_*` допустимы).
- `docker compose config` валиден (выполняется на машине с Docker; локально — отметить как BLOCKED, если Docker нет).
- В коде нет `TODO`/заглушек в критических путях; все строки UI — на русском.

## M1 — Ядро Go Hub и агрегация метаданных

**Цель:** динамический манифест, адаптеры метаданных, ИИ-витрины, healthcheck, split-tunnel, контракт API + тесты.

| #    | Задача                                                                                                            | Артефакты                                                              |
| ---- | ----------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| M1.1 | Динамический загрузчик `sources.manifest.json` (локальный + `MANIFEST_REMOTE_URL`, валидация, атомарная подмена)  | `backend/internal/manifest` + тесты                                    |
| M1.2 | Адаптеры метаданных: TMDB, Kinopoisk Unofficial API, Trakt.tv; дорамы (TMDB Asia, MyDramaList-адаптер, Shikimori) | `backend/internal/metadata/...` + тесты (httptest)                     |
| M1.3 | Кросс-референсная таблица ID (`imdb ↔ tmdb ↔ kp`), дедупликация поиска, TTL-кэш (1 ч / 5 мин), SQLite (ModernC)   | `backend/internal/catalog`, `backend/internal/cache` + тесты           |
| M1.4 | Парсер внешних RSS/JSON/oEmbed-витрин для секции «ИИ-кино» (метки моделей; пропуск `REPLACE_WITH_*`)              | `backend/internal/ai` + тесты на фикстурах                             |
| M1.5 | HealthChecker: периодический пинг зеркал/провайдеров, статусы, латентность, blacklist/cooldown                    | `backend/internal/health` + тесты (3 ошибки → cooldown 30 мин)         |
| M1.6 | Split-tunnel HTTP-транспорт: SOCKS5-прокси для парсеров, direct для локальных сервисов                            | `backend/internal/transport` + тесты с подменным прокси                |
| M1.7 | Роуты по `openapi.yaml`: `/health`, `/catalog/home`, `/catalog/search`, `/sources/manifest` + auth middleware     | `backend/internal/api/...` + unit-тесты; `openapi.yaml` актуализирован |
| M1.8 | Автоматические витрины по Cron («Тренды недели», «Новые релизы в 4K HDR», «Онгоинги с новыми сериями»)            | `warmShelves` в `backend/cmd/hub/main.go` + тесты каталога             |

**Критерии готовности M1:**

- `go test ./...` и `go vet ./...` зелёные; покрытие критичных пакетов (manifest, health, transport, catalog) тестами.
- `GET /api/v1/health`, `/catalog/home`, `/catalog/search`, `/sources/manifest` соответствуют `openapi.yaml`
  (контрактные тесты/валидация guard'ом `openapi`).
- `profile_type=kids` фильтрует white-list; недоступные/пустые источники не роняют ответ.
- Заглушки `REPLACE_WITH_*` не приводят к сетевым запросам.
- Нет Python-файлов и заглушек; guard `all` зелёный.

## M2 — Мульти-источники и интеграция торрент-стриминга

**Цель:** JacRed/Prowlarr, парсер релиз-неймов, TorrServer, HTTP-балансеры, `/streams/resolve`, тесты деградации.

| #    | Задача                                                                                                                           | Артефакты                                                        |
| ---- | -------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| M2.1 | Клиенты JacRed (`JACRED_URL`) и Prowlarr (`PROWLARR_URL`, `PROWLARR_API_KEY`) с категориями/приоритетами из манифеста            | `backend/internal/torrents/{jacred,prowlarr}` + тесты (httptest) |
| M2.2 | Парсер релиз-неймов: качество (4K DV/HDR/1080p/…), кодек, HDR/DV, студия озвучки, русские субтитры, сезон/эпизод                 | `backend/internal/release` + таблица тест-кейсов                 |
| M2.3 | Интеграция TorrServer API: добавление хеша/magnet, список файлов, выбор файла, прямой URL, статистика, `StopStream`, RAM-профили | `backend/internal/torrserver` + тесты (fake TorrServer)          |
| M2.4 | HTTP-адаптеры балансеров: Kodik, Rezka (`rezka_adapter`), Collaps, Alloha (поиск, озвучка/субтитры, авто-резолв зеркал, HLS/MP4) | `backend/internal/balancers/...` + тесты                         |
| M2.5 | `POST /streams/resolve`: конкурентный поиск через `errgroup`, таймаут 4.5 с, скоринг `Score`, отсечение circuit breaker'ом       | `backend/internal/resolve` + тесты                               |
| M2.6 | `POST /torrents/stream`: регистрация в TorrServer с `device_class`, выдача прямого URL + статистики кэша                         | `backend/internal/api/...` + `openapi.yaml`                      |
| M2.7 | Сценарии деградации: сиды < 5 → HTTP/HLS; падение торрента; таймауты; частичные отказы провайдеров                               | тесты деградации (`go test ./...`), фикстуры                     |

**Критерии готовности M2:**

- `/streams/resolve` укладывается в 4.5 с (тест с «медленным» провайдером), возвращает ранжированные `StreamOption`.
- Все внешние вызовы идут через интерфейсы с httptest-моками; реальные ключи в тестах не нужны.
- `seeders < 5` понижает торрент; `preferred_studio` влияет на `Score` (+50).
- `/torrents/stream` применяет профиль памяти по `device_class` и отдаёт статистику.
- `go test ./...`, `go vet ./...`, guard `all` — зелёные.

## M3 — Специфичные модули (IPTV, AI, 18+ Vault)

**Цель:** движок IPTV + EPG, хук перевода субтитров, защищённый Vault API и парсеры взрослых источников.

| #    | Задача                                                                                                                                   | Артефакты                                                        |
| ---- | ---------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| M3.1 | Движок слияния M3U8/M3U Plus плейлистов: дедупликация каналов по названию и EPG ID, пул зеркал                                           | `backend/internal/iptv/playlist` + тесты                         |
| M3.2 | Парсер и сопоставитель XMLTV EPG (gzip) с кэшированием в SQLite; `GET /iptv/channels` с программами и зеркалами                          | `backend/internal/iptv/epg`, `backend/internal/iptv` + тесты     |
| M3.3 | Хук автоперевода субтитров для ИИ-сериалов (LLM API или локальный endpoint; целевой язык `ru`; кэш; деградация без ключа)                | `backend/internal/subtitles` + тесты (fake-переводчик)           |
| M3.4 | Защищённый сегмент `/api/v1/vault/*`: обязательная валидация `X-Vault-Token`, отдельный роутер/контекст, запрет попадания в общие ответы | `backend/internal/vault`, middleware + тесты (401/403, изоляция) |
| M3.5 | Парсеры взрослых источников: `pornolab`, `sukebei_nyaa` (Prowlarr, `isolated_vault`) + контракт tube-адаптеров (Q3)                      | `backend/internal/vault/...` + тесты                             |
| M3.6 | IPTV UI/данные: catch-up/timeshift-метаданные, группы, иконки (подготовка к EPG Grid в M5)                                               | контракт `openapi.yaml` + тесты                                  |

**Критерии готовности M3:**

- Без `X-Vault-Token` (или с неверным) Vault-маршруты возвращают 401/403; контент Vault не появляется в
  `/catalog/home`, `/catalog/search`, `/streams/resolve` и `/health`.
- M3U8 с дублями каналов схлопывается в один канал с несколькими зеркалами; EPG сопоставлен по `tvg-id`.
- Перевод субтитров покрыт тестами на успех/ошибку/отсутствие ключа.
- `go test ./...`, `go vet ./...`, guard `all` — зелёные.

## M4 — Flutter-клиент: каркас и состояние

**Цель:** `LayoutDetector`, главные экраны, каталог, детальная карточка, поиск, Drift, синхронизация PocketBase, D-Pad.

| #    | Задача                                                                                                                                | Артефакты                                                                 |
| ---- | ------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| M4.1 | `LayoutDetector` (Mobile/Desktop/TV), адаптивный каркас (BottomNavigationBar / NavigationRail / Leanback-карусели), тема, локализация | `apps/client/lib/.../layout`, `ui/theme.dart`, `l10n`                     |
| M4.2 | Экраны: главная, каталог категории, детальная карточка, поиск, настройки, состояния loading/empty/error/retry                         | `apps/client/lib/features/...` + widget-тесты                             |
| M4.3 | Локальная БД Drift: история, закладки, таймкоды, настройки; версионированные миграции; `build_runner`                                 | `apps/client/lib/data/...` + тесты (in-memory)                            |
| M4.4 | Двусторонняя синхронизация Drift ↔ PocketBase через WebSocket/SSE, разрешение конфликтов LWW                                          | `apps/client/lib/features/account/sync/...` + тесты (fake PocketBase SSE) |
| M4.5 | Навигационный стек под Android TV: фокус-граф, D-Pad-перемещение, `OK`/`Back`, восстановление фокуса после диалогов                   | виджеты + widget-тесты (D-Pad)                                            |
| M4.6 | API-клиент Hub (Bearer, обработка ошибок/таймаутов, ретраи), модели `MediaCard`/`StreamOption`                                        | `apps/client/lib/api/...` + тесты (mock HTTP)                             |

**Критерии готовности M4:**

- `flutter analyze --no-pub` — 0 issues; `flutter test --no-pub` — зелёный; `dart format` без диффа.
- Переключение форм-фактора меняет каркас; проверено на широком/узком экране (widget-тесты/ручной QA).
- История/закладки/таймкоды сохраняются без сети; после появления сети синхронизируются (LWW на тестах).
- Все экраны имеют состояния загрузки/пусто/ошибки; навигация полностью работает с D-Pad (тесты).
- Строки UI — на русском.

## M5 — Плеер, офлайн и IPTV-витрина

**Цель:** `media_kit`/ExoPlayer, адаптивные контроллеры, трек-селектор, офлайн-загрузки, EPG Grid.

| #    | Задача                                                                                                                             | Артефакты                                              |
| ---- | ---------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------ |
| M5.1 | Внедрить `media_kit` (libmpv) как единый движок; на Android TV — ExoPlayer/media_kit с AFR, аппаратным декодированием, Passthrough | `apps/client/lib/player/...` + платформенные настройки |
| M5.2 | Адаптивные контроллеры: тач-жесты (яркость/громкость/±10 с/PiP), мышь/хоткеи, D-Pad-оверлей; внешний mpv/VLC на Desktop            | плеер + widget-тесты                                   |
| M5.3 | Трек-селектор: аудиодорожки, ASS-субтитры, источники/зеркала; горячая смена источника без выхода из плеера                         | плеер + тесты логики переключения                      |
| M5.4 | Умные функции: автопереход за 15 с, скип интро/аутро (TheIntroDB + MKV-главы), HUD буфера TorrServer на паузе                      | плеер + тесты                                          |
| M5.5 | Фоновый менеджер офлайн-загрузок (Mobile — sandbox приложения, Desktop — выбор директории; TV — отключено)                         | `apps/client/lib/downloads/...` + тесты                |
| M5.6 | UI сетки EPG и списка каналов IPTV (failover-зеркала, catch-up метки)                                                              | `apps/client/lib/features/iptv/...` + widget-тесты     |
| M5.7 | Хук автоперевода субтитров на клиенте (запрос к Hub/провайдеру, кэш, деградация)                                                   | плеер/субтитры + тесты                                 |

**Критерии готовности M5:**

- Воспроизведение HLS/MP4/торрент-потока работает на Desktop/Windows и Android (эмулятор/устройство), где доступно
  локально; иначе — явный BLOCKED с указанием, что не проверено.
- Смена источника сохраняет позицию; при отказе источника плеер переходит к следующему кандидату.
- HUD буфера показывает реальные данные TorrServer (или честно скрывает недоступные поля).
- Офлайн-загрузка на Mobile работает в фоне и переживает перезапуск (тесты/ручная проверка).
- `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` зелёный, guard `all` зелёный.

## M6 — Профили, безопасность и релизная сборка

**Цель:** профили и PIN, Vault с биометрией и RAM-only, CI/CD и артефакты, production Docker-образ Hub.

| #    | Задача                                                                                                                                                                                                           | Артефакты                                                  |
| ---- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------- |
| M6.1 | Переключение профилей; Детский режим: white-list, упрощённый UI, выход только по PIN/биометрии — **✅ сделано** (PIN-хеш в secure storage + `local_auth` биометрия с PIN-fallback, скрытый Vault/IPTV/RU в Kids) | клиент + серверная проверка (`profile_type=kids`), тесты   |
| M6.2 | Vault 18+: активация жестом, `local_auth` (биометрия/PIN), выдача/хранение `X-Vault-Token`, отдельная БД — **✅ сделано** (5 нажатий, `local_auth` + PIN, RAM-only каталог/постеры)                              | клиент + Hub, тесты                                        |
| M6.3 | RAM-only режим изображений Vault: запрет записи на диск, очистка при паузе/сворачивании, отсутствие следов в истории/поиске/синхронизации                                                                        | клиент, тесты                                              |
| M6.4 | CI/CD GitHub Actions: Android Mobile APK (`armeabi-v7a`, `arm64-v8a`, split), Android TV APK (Leanback compliant), Desktop Windows x64 (portable/installer), Web/PWA, Docker-образ Go Hub                        | `.github/workflows/*.yml`, `backend/Dockerfile`, `deploy/` |
| M6.5 | Release-процесс: версия, changelog, теги, артефакты; проверка подписанных/воспроизводимых сборок                                                                                                                 | `docs/`, `.github/workflows`, skill `omnicinema-release`   |
| M6.6 | Финальный аудит безопасности и качества (security-reviewer, verifier, guard `all`, отчёт по DoD)                                                                                                                 | отчёт в `PROGRESS.md`, `docs/AGENTS-MEMORY.md`             |

**Критерии готовности M6 (релиз):**

- Все артефакты собираются в CI и доступны в релизе; Android TV APK соответствует требованиям Leanback (баннер,
  `android.software.leanback`, D-Pad-навигация).
- Kids и Vault изолированы на уровне БД/API (тесты на обход через API/поиск/историю).
- RAM-only политика Vault подтверждена тестами (нет файлов на диске, очистка кэша).
- `go test ./...`, `go vet ./...`, `flutter analyze --no-pub`, `flutter test --no-pub`, `node scripts/oc-guard.mjs all`
  — зелёные.
- Нет `TODO`/заглушек в критических путях; все строки — на русском.

## M7 — Встроенный VPN (движок) и канал обновлений

> Дополнение по запросу владельца (2026-12-26): фундамент обновлений и VPN заложен на M0 (см.
> `docs/08_UPDATES_AND_VPN.md`). M7 — подключение реального VPN-движка поверх готового фундамента.

| #    | Задача                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Артефакты                                                                                      |
| ---- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| M7.1 | Android: движок sing-box libbox (AmneziaWG/WireGuard/VLESS/MASQUE/XHTTP) из NahemVPN в `OmniVpnService` (TUN, `VpnService.protect()`, маршруты/DNS из конфига, `onRevoke`, foreground-уведомление) — **✅ сделано (arm64-v8a, `engineReady=true`, `libbox.aar` в APK, обновляется с приложением кнопкой «Проверить обновления»)**                                                                                                                                                               | `apps/client/android/app/libs/libbox.aar`, `android/.../vpn/OmniVpnService.kt`, `VpnBridge.kt` |
| M7.2 | Безопасное хранение приватных ключей WireGuard (`flutter_secure_storage`) вместо `SharedPreferences` — **✅ сделано** (`SecureVpnConfigStore`, Android Keystore / DPAPI)                                                                                                                                                                                                                                                                                                                        | `vpn_controller.dart` + тесты                                                                  |
| M7.3 | Windows/Linux: туннель через WireGuard-сервис/sidecar или системный прокси; честный `unsupported` на Web/PWA — **✅ сделано:** sidecar `sing-box run` + loopback mixed + системный прокси (Windows registry/WinINET, Linux GNOME gsettings), recovery, честный `unsupported` без `sing-box`/`gsettings`; Web — `unsupported`                                                                                                                                                                    | `vpn_desktop_core.dart`, `vpn_desktop_io.dart`, `test/vpn_desktop_test.dart`                   |
| M7.4 | Сценарий «VPN до домашнего Hub»: адрес Hub в туннельной сети, проверка связности, предупреждения при утечках DNS — **✅ сделано:** кнопка проверки `/api/v1/health`, LAN-подсказка, DNS-анализ профиля (`vpn_analysis.dart`)                                                                                                                                                                                                                                                                    | `vpn_hub_probe.dart`, `vpn_analysis.dart`, UI + тесты                                          |
| M7.5 | Канал обновлений (beta/stable) и подпись манифеста обновлений; проверка установки APK поверх предыдущей сборки на эмуляторе — **✅ сделано:** каналы, Ed25519-подпись в CI/клиенте, UI-переключатель, тесты; эмулятор `lansync36`: build 27 → поверх build 28 (versionCode 27→28), запуск ОК                                                                                                                                                                                                    | `update_signature.dart`, `generate_update_manifest.mjs`, CI, тесты                             |
| M7.6 | Генератор профилей NahemVPN: WARP+AmneziaWG (X25519, Cloudflare `/reg`, ретраи, probe endpoint), Cloudflare VLESS Worker (WS/TLS/early-data/ProxyIP), PAC-прокси, актуальный sing-box 1.15 JSON (`endpoints`, typed DNS, `stack:system`, urltest/selectors) — **✅ сделано:** `vpn_warp.dart`, `vpn_worker.dart`, `vpn_singbox_generator.dart`, `vpn_pac_generator.dart`, `vpn_generator_*`, экран и тесты; live-проверка WARP/физического arm64-устройства — BLOCKED внешней сетью/устройством | `apps/client/lib/features/vpn/vpn_generator_*`, `test/vpn_*_test.dart`                         |

**Критерии готовности M7:** подключение к тестовому WireGuard-серверу на Android-эмуляторе/устройстве, отсутствие
трафика вне туннеля при kill-switch, ключи только в защищённом хранилище, `flutter analyze/test` и guard `all` зелёные.
