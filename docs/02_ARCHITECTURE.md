# OmniCinema — Архитектура

> Источник: `02_ТЗ_Архитектура_Источники_и_План_OmniCinema.docx` (§2, §3), `docker-compose.yml`,
> `backend/api/openapi.yaml`, `backend/config/sources.manifest.json`, `01_AGENTS_Правила_и_Стартовый_Промпт.docx`.

## 1. Обзор и топология

OmniCinema — слабосвязанная (decoupled) система из четырёх слоёв: каталог/метаданные, мульти-источники (Go Hub),
торрент-стриминг (TorrServer) и offline-first клиентская БД с синхронизацией. Сервисный слой разворачивается через
Docker Compose (домашний ПК, мини-ПК, NAS или VPS). Python-сервисов нет.

```text
┌──────────────────────────── Клиенты (Flutter, единая кодовая база) ────────────────────────────┐
│  Mobile (Android без GMS / iOS / PWA)   Desktop (Windows/macOS/Linux)   TV (Android TV / PWA)  │
│  Drift (SQLite, offline-first)  ◄── WebSocket/SSE (LWW) ──►  PocketBase (профили, таймкоды)     │
└───────────────┬───────────────────────────────────────────────────────────────▲────────────────┘
                │ REST /api/v1 (Bearer HUB_API_TOKEN; Vault: X-Vault-Token)     │ прямой видеопоток
                ▼                                                               │ (без прокси)
┌──────────────────────────────── Go Hub (backend/, :8080) ─────────────────────┴────────────────┐
│  Каталог и метаданные: TMDB, Kinopoisk Unofficial, Trakt, Shikimori, AI RSS/JSON (кэш SQLite)   │
│  Мульти-источники: errgroup 4.5s, скоринг, HealthChecker + Circuit Breaker, Split-tunnel HTTP   │
│  Vault-контур: /api/v1/vault/* только с X-Vault-Token, изолированные источники                  │
└───┬───────────────────────┬──────────────────────────┬───────────────────────┬─────────────────┘
    │ Prowlarr API          │ JacRed API               │ TorrServer API        │ HTTP/HLS-балансеры (через прокси)
    ▼                       ▼                          ▼                       ▼
┌────────────┐        ┌────────────┐            ┌──────────────┐        Kodik, Rezka, Collaps, Alloha
│ Prowlarr   │        │  JacRed    │            │  TorrServer  │        (метаданные/парсинг через PARSER_PROXY_URL;
│ :9696      │◄──────►│  :9117     │            │  :8090       │         поток — напрямую клиенту)
│ (индексаторы)│      │ (RU/CIS)   │            │ RAM-стриминг │
└─────┬──────┘        └────────────┘            └──────────────┘
      │ FlareSolverr (обход Cloudflare для защищённых трекеров)
      ▼
┌────────────┐
│FlareSolverr│  (внутренняя сеть omnicinema_net, порт наружу не публикуется)
└────────────┘
```

### 1.1 Сервисы Docker Compose (`docker-compose.yml`)

| Сервис           | Образ / сборка                             | Порты (host:container) | Назначение                                                        | Ключевые env / volumes                                                                                                                                                                                                                                                                                                                                                                                                                  |
| ---------------- | ------------------------------------------ | ---------------------- | ----------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `omnicinema-hub` | build `./backend` (`Dockerfile`)           | 8080:8080              | Go Aggregator & API Gateway                                       | `HUB_PORT`, `HUB_API_TOKEN`, `TORRSERVER_URL=http://torrserver:8090`, `PROWLARR_URL`, `PROWLARR_API_KEY`, `JACRED_URL=http://jacred:9117`, `POCKETBASE_URL=http://pocketbase:8090`, `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID`, `PARSER_PROXY_URL`, `MANIFEST_PATH=/app/config/sources.manifest.json`, `MANIFEST_REMOTE_URL`, `CACHE_DB_PATH=/app/data/cache.db`; volumes `./backend/config:/app/config:ro`, `hub_cache:/app/data` |
| `torrserver`     | `ghcr.io/yourok/torrserver:latest`         | 8090:8090              | TorrServer (MatriX): последовательный торрент→HTTP стриминг в RAM | `TS_PORT=8090`, `TS_DONTKILL=1`, `TS_HTTPAUTH=0`, `TS_CONF_PATH=/opt/ts/config`, `TS_TORR_DIR=/opt/ts/torrents`; volume `torrserver_config`                                                                                                                                                                                                                                                                                             |
| `prowlarr`       | `lscr.io/linuxserver/prowlarr:latest`      | 9696:9696              | Менеджер индексаторов (торренты, в т.ч. 18+)                      | `PUID=1000`, `PGID=1000`, `TZ=UTC`; volume `prowlarr_config`                                                                                                                                                                                                                                                                                                                                                                            |
| `flaresolverr`   | `ghcr.io/flaresolverr/flaresolverr:latest` | нет публикации         | Обход Cloudflare для защищённых трекеров                          | `LOG_LEVEL=info`, `TZ=UTC`                                                                                                                                                                                                                                                                                                                                                                                                              |
| `jacred`         | `ghcr.io/immisterio/jacred:latest`         | 9117:9117              | Быстрый RU/CIS поиск по предындексированному кэшу                 | volume `jacred_data:/app/Data`                                                                                                                                                                                                                                                                                                                                                                                                          |
| `pocketbase`     | `ghcr.io/muchobien/pocketbase:latest`      | 8095:8090              | Профили, прогресс просмотра, избранное, синхронизация             | volume `pocketbase_data:/pb_data`                                                                                                                                                                                                                                                                                                                                                                                                       |

- Сеть: `omnicinema_net` (bridge). Тома: `torrserver_config`, `prowlarr_config`, `jacred_data`, `pocketbase_data`, `hub_cache`.
- `omnicinema-hub` зависит от `torrserver`, `prowlarr`, `pocketbase`.
- `FLARESOLVERR` не передаётся в Hub напрямую — обход Cloudflare настраивается на стороне Prowlarr (индексаторы).
- Секреты задаются через `.env` (шаблон — `.env.example`, создать при M0); в репозиторий `.env` не коммитится.

### 1.2 Раскладка монорепозитория

Решение Q2 (см. `docs/01_PRD.md` §8): Go Hub живёт в `backend/`, потому что `docker-compose.yml` собирает `./backend` и
монтирует `./backend/config`, а структура из docx 01 содержит `backend/config/` и `backend/api/`.

```text
D:\OmniCinema
├─ AGENTS.md                     # операционные правила для AI-агентов
├─ PROGRESS.md                   # статус этапов M0–M6 и журнал проверок
├─ docker-compose.yml            # сервисный контур
├─ docs/                         # 01_PRD … 06_START_PROMPT, AGENTS-MEMORY, 07_AGENT_TOOLING
├─ backend/                      # Go Hub (модуль Go)
│  ├─ api/openapi.yaml           # контракт REST API (источник истины)
│  ├─ config/sources.manifest.json
│  ├─ cmd/… internal/…           # появляются на M0–M1
│  └─ Dockerfile
├─ apps/
│  └─ client/                    # Flutter-приложение (M0, M4–M6)
├─ deploy/                       # вспомогательные deploy-артефакты (docker override, CI-манифесты)
├─ scripts/                      # тонкие лаунчеры (oc-guard.mjs, keep-awake.ps1)
├─ tools/oc-guard/               # нативный Rust CLI проверок репозитория
└─ .opencode/                    # агенты, команды, плагины, навыки, конфиг OpenCode
```

### 1.3 Автономный режим: встроенный полный Go Hub в приложении

На Android и Windows приложение запускается **без ручной настройки и без отдельного сервера**: полный Go Hub
(`backend/cmd/hub`, все провайдеры, балансеры, IPTV, RU-локализация, Vault, healthcheck) встроен в поставку и
стартует автоматически при открытии клиента.

- **Android:** полный Hub собран под каждую ABI (`arm64-v8a`, `armeabi-v7a`, `x86_64`) как
  `libomnicinema_hub.so` (`CGO_ENABLED=1`, NDK clang API 29 — нужен libc-DNS Android) и упакован в `jniLibs`
  (`useLegacyPackaging=true`, `keepDebugSymbols`); `EmbeddedHubBridge.kt` запускает его из `nativeLibraryDir` на
  `127.0.0.1:<свободный порт>` со случайным `HUB_API_TOKEN`, извлечённым из APK манифестом и каталогами
  `filesDir/embedded_hub` (`LOCALIZATION_DIR`, `MANIFEST_PATH`). На Android из-за seccomp-ограничения ModernC SQLite
  (`SIGSYS` на legacy syscall) персистентный SQLite-кэш отключён флагом `OMNICINEMA_DISABLE_SQLITE=1`; работают
  in-memory TTL-кэши, все API и функции Hub доступны без сокращений.
- **Windows/Linux/macOS:** рядом с приложением поставляется `omnicinema-hub.exe` (Windows x64; полный бинарник,
  `-trimpath -ldflags "-s -w"`). Dart-лаунчер `core/embedded_hub_io.dart` выбирает свободный loopback-порт, генерирует
  токен, извлекает ассет `assets/hub/sources.manifest.json` в app-support, запускает sidecar с `HUB_BIND_HOST=127.0.0.1`
  и ждёт `/api/v1/health`.
- **Автоподключение:** `main.dart` при первом запуске (или если сохранён loopback-адрес прошлого запуска) стартует
  встроенный Hub и сохраняет `baseUrl`/`token` в `SharedPreferencesHubSettingsStore` + `flutter_secure_storage`;
  внешний Hub (LAN/VPS) сохраняется, если пользователь ранее указал не-loopback адрес. Манифест-ассет синхронизирован с
  `backend/config/sources.manifest.json` (проверка `cmp` в CI guards).
- **Lifecycle:** `OMNICINEMA_EMBEDDED=1` включает в Hub watchdog по stdin: при завершении/падении родителя pipe
  закрывается, Hub корректно завершает работу и закрывает ресурсы; `MainActivity.onDestroy`/`AppLifecycleListener`
  дополнительно останавливают процесс.
- **Секреты источников:** токены провайдеров (`TMDB_API_KEY`, `KODIK_TOKEN`, `COLLAPS_TOKEN`, `ALLOHA_TOKEN`,
  `VAULT_TOKEN`) передаются в сборку Android/Windows из GitHub Secrets через `--dart-define=OMNI_*` → env встроенного
  Hub; в репозиторий и `.env.example` значения не попадают. Без секретов работают key-free источники (YTS, AniLibria,
  Internet Archive, AniList, Kitsu, Shikimori, MyDramaList, TVMaze, Dailymotion, AI-фиды, IPTV, субтитры).
- **Web/PWA:** браузер не может запустить Go-процесс — для Web используется внешний Hub (как раньше); Android и
  Windows-релизы полностью автономны.
- **Устойчивый DNS (DoH):** встроенный Hub резолвит публичные домены через DNS-over-HTTPS (JSON, IP-литералы
  `1.1.1.1`/`8.8.8.8`) с системным fast-path и кэшем; Flutter-клиент ставит глобальный `HttpOverrides.global` с тем же
  DoH-резолвером для API, постеров и загрузок (см. §3 и `docs/03_SOURCES_AND_PARSERS.md` §4). Это обходит отравленный
  DNS провайдера (`api.themoviedb.org`/`image.tmdb.org → 127.0.0.1` в РФ) без ручной настройки.

## 2. Слой 1 — Каталог и метаданные

- **Агрегация:** Hub опрашивает TMDB и Kinopoisk Unofficial, объединяя ID контента в кросс-референсную таблицу
  (`IMDb ID`, `TMDB ID`, `KP ID`). Дополнительные провайдеры — Trakt.tv, Shikimori, MyDramaList-адаптер, TMDB Asia
  (дорамы), `tmdb_kids` (детский white-list), курируемая ИИ-витрина. Порядок и включённость провайдеров задаются в
  `metadata_providers` манифеста.
- **Автоматические витрины:** динамические списки генерируются по расписанию (Cron): «Тренды недели», «Новые релизы в
  4K HDR», «Онгоинги с новыми сериями» и др. TMDB-витрины запрашиваются параллельно в пределах общего дедлайна;
  `with_origin_country` передаётся через `|` (с запятой TMDB возвращает 0 результатов); добавлены полки «Популярные
  фильмы», «Популярные сериалы», «Лучшие фильмы», «Лучшие сериалы». Порядок карточек внутри полки сохраняется
  провайдерским (популярность/рейтинг), а не пересортировывается по алфавиту.
- **Поиск и дедупликация:** результаты всех провайдеров ранжируются по релевантности запросу (точное/слово-в-слово
  совпадение `title`/`original_title`, нормализация «ё» и английских артиклей `the/a/an`, приоритет фильмов/сериалов
  над клипами/концертами, бонусы за TMDB-метаданные, постер, описание и рейтинг). Дубликаты схлопываются по
  `id`/`tmdb_id`/`kp_id`/`imdb_id`, а также по нормализованному `title`/`original_title` + год + тип (например,
  локализованная TMDB-карточка «Матрица» и YTS «The Matrix» 1999 года → одна карточка). Это же устраняет дубли
  одинаковых `dailymotion:*` карточек из клипов и концертов (падение `Duplicate keys` в UI).
- **Кэширование:** ответы витрин кэшируются in-memory/Redis с TTL **1 час** для каталога и **5 минут** для
  динамических серий. Долговременный кэш/индексы/результаты healthcheck — в SQLite (`CACHE_DB_PATH=/app/data/cache.db`,
  драйвер ModernC, без CGO, `synchronous=NORMAL`); в автономном Android-режиме персистентный SQLite-кэш отключается
  (`OMNICINEMA_DISABLE_SQLITE=1`) и используются in-memory TTL-кэши (см. §1.3). Холодный `Home` коалесцируется
  `singleflight` (warm-up и первый запрос клиента не дублируют опрос провайдеров и запись xref в SQLite); загрузка
  отвязана от контекста первого вызывающего (`context.WithoutCancel` + собственный таймаут), а результат с нулём
  успешных провайдеров не кэшируется на час.
- **Контракт:** `/api/v1/catalog/home`, `/api/v1/catalog/search` (см. `backend/api/openapi.yaml`, схемы `MediaCard`).

## 3. Слой 2 — Мульти-источники (Go Hub)

- **Параллельный опрос:** `POST /api/v1/streams/resolve` запускает диспетчер с пулом горутин через
  `golang.org/x/sync/errgroup` и жёстким лимитом таймаута **4.5 с** (`failover_policy.timeout_ms = 4500`).
- **Матрица скоринга:**
  `Score = (Seeds × 1.5) + Resolution_Weight + (Dub_Match × 50) − (Latency_MS / 100)`.
  `Dub_Match ∈ {0,1}` (совпадение с `preferred_studio`), `Resolution_Weight` — см. `docs/03_SOURCES_AND_PARSERS.md`
  (предложение: 4K_DV/4K_HDR 40, 4K 35, 1080p 25, 720p 15, SD 5, Auto 0).
- **Healthcheck & Circuit Breaker:** фоновый воркер тестирует жизнеспособность парсеров и зеркал; при серии из
  **3 ошибок подряд** домен уходит в статус деградации (cooldown **30 минут**). Результаты и латентность видны в
  `GET /api/v1/health` и `GET /api/v1/sources/manifest`.
- **Сетевой контур (Split-Tunnel):** HTTP-клиент с двумя транспортами: парсеры/метаданные/API заблокированных
  источников — через `PARSER_PROXY_URL` (SOCKS5/WireGuard); прямые стримы — напрямую клиенту, без транзита через Hub
  или прокси. Флаги манифеста: `use_proxy_for_parsers_only: true`, `direct_stream_bypass_proxy: true`. Прямой
  транспорт резолвит публичные хосты через DoH (системный DNS — быстрый путь, при отравленном/приватном ответе —
  DoH JSON, кэш по TTL 30–600 с, singleflight на хост).
- **Параметры плеера и зеркала:** `StreamOption.headers` несёт HTTP-заголовки, обязательные CDN (например, Alloha
  CDN требует `Origin`/`Referer`/браузерный `User-Agent` на master/variant/segment); `StreamOption.fallback_urls`
  содержит равнозначные зеркала потока (формат Alloha `url1 or url2`) — клиент перебирает их до перехода на другой
  источник.
- **Резервный поток:** при деградации торрента или `seeders < 5` — fallback на HTTP/HLS-балансеры (Kodik, Rezka,
  Collaps, Alloha). Ответ «ничего не найдено» (`streams.ErrNoMatch`) — успешный пустой результат, не сбой health.
  Если группа балансеров уперлась в общий дедлайн 4.5 с, частичный результат кэшируется коротко (30 с), а не на
  полные 5 минут, чтобы повторный запрос мог добрать источник; успешные полные ответы Alloha дополнительно
  кэшируются адаптером (5 минут, ключ title/original/imdb/preferred/year/season/episode; неполные ответы не
  кэшируются). Частичный ответ помечается заголовком `X-Omni-Partial: 1` и помнит список таймаутнувших
  балансеров: повторный запрос после паузы 1.5 с переспрашивает только их (бюджет 2 с) и вливает полученные опции
  в кэшированный список, не блокируясь на остальных источниках; исчерпание общего дедлайна не считается сбоем
  health и не открывает circuit breaker. Клиент автоматически дозапрашивает частичный результат (до 4 попыток с
  шагом 2.5 с), пока открыт экран тайтла. Заголовки и зеркала от балансеров санитизируются Resolver'ом перед
  выдачей клиенту.

## 4. Слой 3 — Торрент-стриминг (TorrServer Engine)

- **Принцип RAM-буферизации:** последовательный запрос смежных чанков (Piece Picker Policy) непосредственно в
  кольцевой буфер оперативной памяти; исключить циклы перезаписи на SSD/eMMC.
- **Профили адаптивного распределения памяти (`device_class` в `POST /api/v1/torrents/stream`):**

| Профиль     | RAM-кэш   | Особенности                                                                                                                                                                                     |
| ----------- | --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **TV**      | 64–128 МБ | Агрессивный GC; сброс аллокаций сразу после `StopStream`; streaming в реальном времени, офлайн отключён.                                                                                        |
| **Mobile**  | 96–128 МБ | Мониторинг скорости сети; при падении сотовой скорости — автоматическое предложение переключиться на HLS-балансер (1080p/720p); фоновый воркер скачивания в изолированное хранилище приложения. |
| **Desktop** | 512 МБ    | Увеличенное окно упреждающего чтения (Read-ahead) для стабильного воспроизведения Remux-раздач с битрейтом до 120 Мбит/с.                                                                       |

- **Жизненный цикл потока (проектный контракт, уточняется в M2):**
  1. `POST /api/v1/streams/resolve` → ранжированный список `StreamOption` (торрент + HTTP/HLS).
  2. `POST /api/v1/torrents/stream` (`magnet_uri`, `file_index`, `device_class`) → Hub регистрирует торрент в
     TorrServer, выбирает файл, применяет RAM-профиль и возвращает прямой последовательный HTTP-URL, список файлов и
     статистику кэша.
  3. Клиент играет поток напрямую из TorrServer; Hub не проксирует видео.
  4. `StopStream` / истечение сессии → сброс буфера и RAM-аллокаций.
- **Автопереход и субтитры** относятся к клиентскому плееру (`docs/04_UI_UX_AND_PROFILES.md`).

## 5. Слой 4 — Offline-First БД и синхронизация

- **Клиент:** локальное реактивное хранилище SQLite (Drift ORM) — история, закладки, таймкоды, настройки — доступно
  без сети.
- **Синхронизация:** инкрементальный обмен дельтами с PocketBase через WebSocket/SSE-события; разрешение конфликтов —
  **LWW (Last-Write-Wins)**.
- **Изоляция:** данные Vault 18+ не попадают в общую БД и не синхронизируются; для Vault — отдельная зашифрованная
  БД `vault_separate.db` (ключ в `flutter_secure_storage`, на Web — только RAM) с очисткой при блокировке/выходе.
  Детский профиль использует стандартную локальную БД, но с серверной и клиентской фильтрацией white-list: Hub
  выдаёт HMAC-подписанный токен области профиля (`POST /api/v1/profiles/session` → `X-Omni-Profile`), при активной
  детской области сервер сам применяет kids-фильтр и отклоняет `profile_type=standard` (403).
- **PocketBase** доступен из Hub как `http://pocketbase:8090`, с хоста — `http://localhost:8095`.

## 6. API-контракт

Источник истины — `backend/api/openapi.yaml` (OpenAPI 3.1.0). Сервер: `http://localhost:8080/api/v1`.
Глобальная безопасность: `BearerAuth` (`Authorization: Bearer <HUB_API_TOKEN>`); Vault-маршруты дополнительно требуют
`VaultToken` (`X-Vault-Token`).

| Метод и путь (относительно `/api/v1`) | Назначение                                                              | Примечания                                                                                                                  |
| ------------------------------------- | ----------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| `GET /health`                         | Health-матрица: TorrServer, Prowlarr, JacRed, балансеры, IPTV-плейлисты | Без Vault-данных                                                                                                            |
| `GET /catalog/home`                   | Адаптивные полки главного экрана                                        | `profile_type=standard\|kids` (обяз.), `category`                                                                           |
| `GET /catalog/search`                 | Единый поиск и дедупликация                                             | `q` (обяз.), `category`, `profile_type`                                                                                     |
| `GET /catalog/similar`                | Рекомендации «Похожее» по типу/жанрам/году                              | `profile_type` (обяз.), `category`, `exclude_id`, `media_type`, `genre`, `limit` 1–30 (default 12); Kids fail-closed        |
| `POST /streams/resolve`               | Параллельный поиск потоков                                              | Тело: `media_id`, `title` (обяз.), `imdb_id`, `original_title`, `year`, `category`, `season`, `episode`, `preferred_studio` |
| `POST /torrents/stream`               | Регистрация magnet в TorrServer с RAM-профилем                          | Тело: `magnet_uri`, `device_class` (`mobile\|desktop\|tv`), `file_index` (default 0)                                        |
| `GET /torrents/stats`                 | Живой HUD TorrServer (`cache_stats`) для активного hash                 | `hash`; 400/404/502/503                                                                                                     |
| `POST /torrents/stop`                 | Остановка торрента и освобождение RAM TorrServer                        | Тело: `hash`; идемпотентно; 200 `{stopped, hash}`, 400/502/503                                                              |
| `GET /iptv/channels`                  | Дедуплицированные каналы с зеркалами, EPG и catch-up                    | `group`                                                                                                                     |
| `GET /subtitles/search`               | Поиск субтитров (OpenSubtitles v3/Stremio-аддоны)                       | `imdb_id` или `title`, `season`, `episode`                                                                                  |
| `POST /subtitles/translate`           | Перевод SRT/VTT/ASS en→ru                                               | Bergamot WASM или опциональный OpenAI-совместимый LLM + fallback                                                            |
| `GET /localization/config`            | Доступные движки, голоса, лимиты и формат cue-стриминга                 | `translation_engine`, `translation_fallback`, `voice_streaming`                                                             |
| `POST /localization/jobs`             | Асинхронная RU-локализация (`subtitles\|voice\|both`)                   | `voice`, `speed`, `duration_seconds`, субтитры/`imdb_id`/`title`; параллельно до `limits.max_jobs`                          |
| `GET /localization/jobs/{id}`         | Статус, прогресс, результат job'а                                       | `result.voice_manifest_url`, `voice_cues`, `audio_url`                                                                      |
| `GET /localization/files/{id}/{name}` | Выдача артефактов job'а                                                 | Allowlist; `voice.cues.json`, `voice.cue.NNNNN.wav`, виртуальный `voice.ru.wav` с Range/206                                 |
| `GET /intro/markers`                  | Маркеры пропуска интро/титров TheIntroDB                                | `imdb_id`/`tmdb_id`, `season`, `episode`; кэш SQLite                                                                        |
| `GET /vault/adult/catalog`            | Изолированный 18+ каталог                                               | Только с `X-Vault-Token`; `q`, `page`                                                                                       |
| `GET /sources/manifest`               | Активный манифест и статус/латентность провайдеров                      | Без секретов                                                                                                                |

Базовая схема `MediaCard`: `id`, `tmdb_id`, `kp_id`, `imdb_id`, `media_type`
(`movie|series|dorama|ai_series|kids|adult|tv_channel`), `category`, `title`, `original_title`, `year`, `rating_tmdb`,
`rating_kp`, `poster_url`, `backdrop_url`, `overview`, `genres`, `age_rating`, `ai_engine_tags`.
`StreamOption`: `source_id`, `provider_name`, `source_type` (`torrent|hls|mp4|dash|iptv|acestream`), `title`, `quality`
(`4K_DV|4K_HDR|4K|1080p|720p|SD|Auto`), `size_bytes`, `seeders`, `voice_studio`, `has_ru_subs`, `magnet_uri`,
`play_url`, `headers` (доп. HTTP-заголовки для CDN), `fallback_urls` (зеркала того же потока), `health_score`.

> Любое расширение API (сезоны/эпизоды, профили, синхронизация, IPTV EPG, Vault unlock и т.д.) сначала фиксируется в
> `openapi.yaml`, затем реализуется и покрывается тестами. Существующие пути и имена полей не переименовывать без
> необходимости.

## 7. Клиентская архитектура (Flutter)

| Аспект                   | Требование ТЗ                                                                                                                             | Проектное решение                                                                                                                                                                                    |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Определение форм-фактора | Адаптивные лейауты Mobile / Desktop / TV                                                                                                  | `LayoutDetector` → `DeviceType {mobile, desktop, tv}` по размеру экрана, типу ввода, наличию ТВ-признаков (leanback)                                                                                 |
| Ввод                     | Тач-жесты; мышь/клавиатура (Ctrl+K, Пробел, F); D-Pad                                                                                     | Адаптеры ввода на уровне оболочки и плеера; фокус-граф для ТВ                                                                                                                                        |
| Плеер                    | Desktop/Mobile — `media_kit` (libmpv); Android TV — `ExoPlayer`/`media_kit` с AFR, аппаратным декодированием, Passthrough DTS/Dolby Atmos | **Решение (2026-01-02): единый движок `media_kit`/libmpv на всех платформах**, включая Android TV (AFR, passthrough, HDR/тонемаппинг, вторые субтитры); отдельный ExoPlayer-бэкенд не поддерживается |
| Локальная БД             | Drift (SQLite), offline-first                                                                                                             | Версионированные миграции Drift, генерация `build_runner`; таймкоды, история, закладки, настройки                                                                                                    |
| Синхронизация            | PocketBase через WebSocket/SSE, LWW                                                                                                       | `AccountController` + `features/account/sync/` (SSE `/api/realtime`, дельты `updated > cursor`, offline-outbox, переподключение с backoff); Vault исключён                                           |
| Офлайн-загрузки          | Mobile — фоновая загрузка в изолированный sandbox; Desktop — выбор директории; TV — отключено                                             | `DownloadManager` с платформенными реализациями (M5)                                                                                                                                                 |
| Язык интерфейса          | Русский язык всех строк                                                                                                                   | Все UI-строки на русском; единый слой строк                                                                                                                                                          |
| RU-локализация контента  | Автоперевод субтитров и voice-over для потоков без RU                                                                                     | `features/localization/*` + плеер: Bergamot/LLM, Piper 1.9.2/cue-клипы, `VoiceCueScheduler`, ducking 35 %, Drift v3                                                                                  |
| Встроенный VPN           | Android libbox (arm64), Desktop sidecar sing-box + системный прокси, генератор профилей (M7.6)                                            | `features/vpn/*`: `VpnController`, `vpn_warp`, `vpn_worker`, `vpn_singbox_generator` (sing-box 1.15), PAC                                                                                            |

Стек-решения, не зафиксированные ТЗ (state management, DI, структура модулей `apps/client/lib/`), принимаются на M4 и
фиксируются в этом документе и в `docs/AGENTS-MEMORY.md`.

Дополнительно для клиента (2026-12-30): `main.dart` устанавливает `HttpOverrides.global` с DoH-резолвером
(`core/doh_http_io.dart`) — API Hub, постеры/изображения и загрузки обходят отравленный системный DNS (LAN-имена и
IP-литералы идут системным резолвером; системный lookup — быстрый путь, DoH — при отравленном ответе;
`SecurityContext` передаётся в TLS); плеер `PlayerController` передаёт `StreamOption.headers` в `media_kit`
(`Media.httpHeaders`), перебирает `fallback_urls` (зеркала) с сохранением позиции и при исчерпании зеркал
переключается сначала на источник другого провайдера, а затем на оставшиеся; при недоступном TorrServer
(`GET /api/v1/health` → `torrserver` не `ok`) онлайн-источники поднимаются выше торрентов; для Mobile/TV по умолчанию
приоритет качества `1080p` (4K остаётся в списке ниже), на Desktop — исходный порядок. Те же приоритеты применяются
к авто-переходу на следующую серию; `canPlay` учитывает `fallbackUrls`.

## 8. Безопасность и приватность

1. **Аутентификация:** все `/api/v1/*` (кроме, при необходимости, `/health` — решается на M0) требуют
   `Authorization: Bearer <HUB_API_TOKEN>`; Vault-маршруты — дополнительно `X-Vault-Token` (не логируется).
2. **Изоляция Vault:** отдельные источники (индексеры `pornolab`, `sukebei_nyaa` + tube-адаптеры), отдельная БД на
   клиенте, RAM-only кэш изображений (запрет записи на диск, очистка при паузе/сворачивании), отсутствие в общей
   истории и синхронизации.
3. **Kids:** white-list рейтингов на сервере (по `profile_type=kids`) и на клиенте; выход из профиля по PIN/биометрии;
   нельзя обойти через поиск, смену категории или API.
4. **Split-tunnel:** прокси только для парсеров; прямые потоки — напрямую. Не допускать утечки видеочерез прокси и
   прокси-трафика в обход правил.
5. **Валидация входа:** Hub не принимает произвольные URL (magnet, `play_url`) от клиента без валидации схемы и
   источника; защита от SSRF к внутренним сервисам (TorrServer/PocketBase) и path traversal.
6. **Секреты:** только через env/`.env`; `.env*` в `.gitignore`; guard `secrets` и `no-python` в `tools/oc-guard`;
   ключ LLM-переводчика (`LLM_TRANSLATION_API_KEY`) запрещено хранить inline в манифесте (проверяют Go и Rust guard).
7. **Логи:** не логировать токены, `X-Vault-Token`, magnet-ссылки Vault, содержимое Vault-запросов.
8. **Внешние бинарники/голоса:** Piper 1.9.2, голоса и модели скачиваются только по HTTPS с проверкой SHA-256 и
   безопасной распаковкой в `LOCALIZATION_DIR`; артефакты job'ов отдаются по allowlist, виртуальный `voice.ru.wav`
   поддерживает Range без записи полного файла на диск. LLM-запросы идут через split-tunnel (локальные endpoint'ы —
   напрямую), голосовой/видео-трафик — напрямую клиенту.

## 9. Качество, тестируемость и наблюдаемость

- Go Hub: пакеты с чистыми интерфейсами (провайдеры, парсеры, скоринг, healthcheck), unit-тесты на каждый адаптер и
  обработчик, `go test ./...`, `go vet ./...`, `gofmt`.
- Flutter: `flutter analyze --no-pub` (0 issues), `flutter test --no-pub`, `dart format`.
- Контрактные проверки: `node scripts/oc-guard.mjs all` (структура, манифест, openapi, запрет Python, заглушки,
  секреты, навыки).
- Наблюдаемость: структурированные логи Zap; health-матрица и метрики провайдеров; телеметрия наружу не отправляется.

## 10. Диаграмма последовательности: resolve → play → failover

```text
Клиент                Hub (/api/v1)                    Prowlarr/JacRed   TorrServer   HTTP-балансеры
  │ POST /streams/resolve │                                │               │               │
  │──────────────────────►│ errgroup (timeout 4.5s)        │               │               │
  │                       │───────────────────────────────►│ поиск раздач  │               │
  │                       │───────────────────────────────────────────────────────────────►│ поиск озвучек/HLS (через прокси)
  │                       │ парсинг релиз-неймов, скоринг, отсечение деградировавших (circuit breaker)
  │◄──────────────────────│ StreamOption[] (torrent + hls/mp4, health_score)               │
  │ POST /torrents/stream │                                │               │               │
  │──────────────────────►│───────────────────────────────────────────────►│ add + профиль RAM (tv/mobile/desktop)
  │◄──────────────────────│ прямой URL потока + файлы + статистика кэша    │               │
  │═══════════════════════│═══════════════ прямой видеопоток (без прокси) ═══════════════►│
  │  (деградация/сиды<5)  │                                                │               │
  │ переключение на StreamOption.source_type ∈ {hls, mp4} из уже полученного списка или повторный resolve
```

## 11. Обновление 2026-12-31: ключи в embedded Hub, плеер и клиентские данные

- **Встроенный Hub и CI:** `embeddedProviderEnvironment()` прокидывает `TMDB_API_KEY`, `KODIK_TOKEN`, `COLLAPS_TOKEN`,
  `ALLOHA_TOKEN`, `ALLOHA_SECRET_TOKEN`, `ALLOHA_PUBLIC_IP`, `KP_API_KEY`, `TRAKT_CLIENT_ID`, `REZKA_COOKIE`,
  `HDVB_TOKEN`, `VAULT_TOKEN`, `PARSER_PROXY_URL` через `--dart-define=OMNI_*` → env дочернего процесса Hub; workflow
  `.github/workflows/build.yml` передаёт соответствующие GitHub Secrets в Android и Windows сборки.
- **Источники:** к `kodik`, `rezka_adapter`, `collaps_adapter`, `alloha_adapter` добавлены `hdvb_adapter` (apivb.com)
  и `rutube_adapter` (rutube.ru) в `http_balancers` манифеста; оба с SSRF-валидацией, `ErrNoMatch`, категориями и
  тестами; см. `docs/03_SOURCES_AND_PARSERS.md` §16.
- **Клиент:** Drift schema v5 (`Bookmarks.status`), TV-заставка/ряды (`TvPreferencesScope` в `AppShell`), EPG-напоминания
  в `IptvPrefsStore`, плеер (Still Watching, локальные skip-метки, watchdog, AFR/passthrough), обновлённая дизайн-система
  (`theme.dart`, `media_widgets.dart`, `catalog_browse_screen.dart`).

## 12. Обновление 2027-01-01: каталог-детали, расписание, скробблинг, SyncPlay и источники

- **Новые маршруты Hub (`backend/api/openapi.yaml`, 29 путей):**
  - `GET /catalog/seasons?media_id=&season=&profile_type=` — сезоны и эпизоды (TMDB `/tv/{id}/season/{n}` с ru→en
    добором, TVMaze `/shows/{id}?embed=episodes`, AniLibria episodes); опциональные capability-интерфейсы
    `SeasonsProvider` в `catalog/types.go`;
  - `GET /catalog/videos` — трейлеры (TMDB `/videos`, YouTube, сортировка Trailer→official→ru; kids — только official
    Trailer/Teaser);
  - `GET /catalog/people` (`q` — поиск TMDB `/search/person`; `id` — работы через `/combined_credits`; kids fail-closed);
  - `POST /catalog/schedule` — расписание эпизодов TVMaze (`?embed=episodes`, окно `[from−1д, from+days−1]`) + популярные
    онгоинги TMDB; kids fail-closed;
  - `GET /scrobble/status`, `POST /scrobble` — Trakt (`/scrobble/{action}`, 409 duplicate/422 ignored-progress — не
    ошибки) и Shikimori (`/api/v2/user_rates`, numeric status=1, обязательный `user_id` из запроса или `/api/users/whoami`);
    токены `TRAKT_ACCESS_TOKEN`, `SHIKIMORI_TOKEN` + refresh-пара (`SHIKIMORI_REFRESH_TOKEN`, `SHIKIMORI_CLIENT_ID`,
    `SHIKIMORI_CLIENT_SECRET`, файл `SHIKIMORI_TOKEN_FILE` рядом с `CACHE_DB_PATH`) из env/секретов; автопродление
    access-токена через `POST /oauth/token` с сохранением ротированной пары;
    не настроенный провайдер → `skipped:not_configured` без сети; `ScrobbleHolder` пересоздаёт сервис на hot reload;
  - `POST/GET /syncplay/rooms`, `POST /syncplay/rooms/{id}/state|join|leave`, `DELETE /syncplay/rooms/{id}` —
    in-memory комнаты (TTL 2 ч, host key 32 hex только в ответе создания, constant-time сравнение, versioned state,
    до 16 участников/200 комнат).
- **Кэш и изоляция:** новые методы `catalog.Service` (Seasons/Videos/SearchPeople/PersonWorks/Schedule) кэшируют ответы
  в in-memory + SQLite (`catalog:` namespace + версия), соблюдают `AllowedForKids` и `providerFitsProfile`, ошибка
  отсутствующей capability → `ErrCapabilityUnavailable` (503).
- **Клиент (следующая волна):** API-слой `OmniHubClient`/`CatalogController` (loadSeasons/loadVideos/searchPeople/
  loadPersonWorks/loadSchedule/trailerRequest через `youtube:<key>` resolve), Drift schema v6 (коллекции),
  `PlaybackPreferences` (задержки, позиция/обводка субтитров, скробблинг, умные загрузки, мини-плеер),
  `SmartDownloadService` + completion-listener `DownloadManager`, `PlayerOpener`/`MiniPlayerController`, Android TV
  каналы/поиск (`TvBridge`, `TvChannelsPublisher`, `TvPlatform`).
