# OmniCinema — доноры, открытый код и заимствованные практики

> Обновлено 2026-12-30. Документ фиксирует: (1) открытые компоненты, уже перечисленные в документации проекта и
> используемые как доноры; (2) разбор GitHub-аналогов видеокинотеатров и медиаприложений; (3) какие фичи, UX-паттерны и
> оформление перенесены в OmniCinema в волне 2026-12-30; (4) какие практики сознательно отклонены из-за инвариантов
> `AGENTS.md`.

## 1. Доноры из документации проекта

Эти компоненты и проекты уже зафиксированы в `docs/02_ARCHITECTURE.md`, `docs/03_SOURCES_AND_PARSERS.md`,
`docs/08_UPDATES_AND_VPN.md`, `docs/09_RU_LOCALIZATION.md`, `PROGRESS.md` и `docs/AGENTS-MEMORY.md`:

| Донор                                                             | Лицензия                | Что используется / перенесено                                                                                                                       |
| ----------------------------------------------------------------- | ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| **NahemVPN / RoadShield** (`D:\NahemVPN`)                         | личный проект владельца | `libbox.aar` (sing-box 1.15 + AmneziaWG/MASQUE/XHTTP), `OmniVpnService`/`VpnBridge`, генератор WARP/Worker/PAC, desktop sidecar, PAC-шаблон         |
| **opencode** + `.opencode`                                        | MIT                     | Агентская обвязка: агенты, команды, плагины `learning.ts`/`omni-tools.ts`/`keep-awake.ts`, навыки, `tools/oc-guard`                                 |
| **Bergamot / Marian** (`browsermt/bergamot-translator`)           | MPL-2.0                 | Офлайн-перевод субтитров en→ru через `KSpaceer/gobergamot` (Apache-2.0) и `wazero` (Apache-2.0), модель `enru` в `go:embed`                         |
| **Piper** (`OHF-Voice/piper1-gpl`, ранее `rhasspy/piper`)         | GPL-3.0-or-later        | Нейросетевой TTS: внешний рантайм 1.9.2 из релиза, голоса `ru_RU-*` с HuggingFace, cue-клипы и виртуальный WAV Range                                |
| **amitybell/piper**                                               | MIT                     | Go-обёртка/совместимость со старым CLI `ru-irinia-medium` (legacy-голос)                                                                            |
| **OpenSubtitles v3 Stremio addon** (`opensubtitles-v3.strem.io`)  | открытый аддон Stremio  | Поиск субтитров `movie/series` JSON, приоритет русских дорожек (адрес в манифесте)                                                                  |
| **TheIntroDB** (`api.theintrodb.org`)                             | открытый сервис         | Маркеры интро/титров через Hub-прокси с SQLite-кэшем и fallback по главам MKV                                                                       |
| **Stremio** (`Stremio/stremio-web`)                               | GPL-2.0                 | Источник идей: библиотека/Continue Watching, поисковая история, горячие клавиши, стили субтитров, PWA — см. §2                                      |
| **media_kit / libmpv**                                            | MIT / GPL               | Единый плеер Mobile/Desktop/TV, треки, HLS/MP4, главы MKV                                                                                           |
| **Drift / SQLite3**                                               | MIT / Apache-2.0        | Local-first БД: история, закладки, настройки, загрузки, кэш локализации; схема v4 (favorites/watchlist)                                             |
| **PocketBase**                                                    | MIT                     | Лёгкая авторизация и LWW-синхронизация `omnicinema_sync` (WebSocket/REST), отдельный контейнер                                                      |
| **iptv-org**, **YTS API**, **AniLibria**, **TMDB**, **Lampa key** | открытые списки/API     | Плейлисты IPTV/EPG, YTS-каталог и торрент-балансер, AniLibria HLS, TMDB-метаданные (публичный ключ Lampa в локальном `.env`), Lampa как ориентир UX |

## 2. GitHub-аналоги видео- и медиаприложений (анализ 2026-12-30)

Метаданные репозиториев проверены через `gh api repos/...`; функции — по README и исходному коду указанных проектов.
Копирование кода не требовалось: переносились идеи и UX-паттерны, реализация в OmniCinema написана с нуля на Go/Dart.
Лицензии указаны для атрибуции; GPL/AGPL-проекты не копировались в кодовую базу.

| Проект (репозиторий)                                  | ★ / язык / лицензия      | Ключевые функции (подтверждено README/кодом)                                                                                                            | Что взято / учтено в OmniCinema                                                                                                       |
| ----------------------------------------------------- | ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| **Stremio Web** (`Stremio/stremio-web`)               | 16 029 / TS / GPL-2.0    | Addon-каталоги, Sync everywhere, Continue Watching, поисковая история (`useSearchHistory`), Spotlight-баннеры, стили субтитров, клавиатурный плеер, PWA | Hero-баннер по backdrop, история/подсказки поиска, фильтры потоков, pref-студия/качество, resume-позиция в карточке                   |
| **Jellyfin Web** (`jellyfin/jellyfin-web`)            | 4 074 / JS / GPL-2.0     | Still Watching, Media Segments (Skip/Ask/None), Up Next, TV-фокус, заставки, настраиваемые секции главной, родительский контроль                        | Авто-скип интро по настройке, «Похожее» (`/catalog/similar`), D-Pad-совместимые сетки/карточки, профиль Kids без баннеров             |
| **CloudStream** (`recloudstream/cloudstream`)         | 11 805 / Kotlin / GPL-3  | Библиотека/закладки, статусы `WatchType`, профили качества источника, загрузки, субтитры, Phone+TV, без трекинга                                        | Библиотека «Продолжить / История / Избранное / Смотреть позже», фильтры потоков, офлайн-загрузки уже были; без трекинга и рекламы     |
| **Kazumi** (`Predidit/Kazumi`)                        | 47 260 / Dart / GPL-3    | Flutter + media_kit, каталог/поиск/расписание, мульти-источник, коллекция, история, темы, кросс-девайс синк, внешний плеер, low-memory mode             | Внешний плеер (mpv/VLC) на Desktop, темы system/dark/light, pref-качество, адаптивные сетки, компактные токены темы                   |
| **Nova Video Player** (`nova-video-player/aos-AVP`)   | 4 924 / HTML / Apache-2  | AFR/passthrough, resume points, скип intro/outro/recap через TheIntroDB, smart-ряды, player lock, zoom/stretch, private mode                            | Блокировка экрана плеера, таймер сна, авто-скип интро, учёт resume-позиции; AFR/passthrough остаются платформенной задачей Android TV |
| **LibreTV** (`LibreSpark/LibreTV`)                    | 28 453 / TS / AGPL-3     | Агрегация источников, HLS-плеер, пользовательские метки пропуска, IPTV M3U/EPG + избранные каналы, история/прогресс, health-лестница, темы              | Избранные IPTV-каналы и «Недавние», автопропуск интро, учёт health/cooldown уже в Hub; клиентские списки источников отклонены         |
| **Lampa** (`yumata/lampa`, `lampa-source`)            | 655 / JS / GPL-2.0       | Web/TV UI, профили и история поиска, закладки/избранное, TorrServer add/list/drop, скип-оверлей, внешние плееры, IPTV, темы                             | Hero/полки для TV, библиотека и списки позже, остановка торрента (`/torrents/stop`) для освобождения RAM, поисковая история           |
| **Kodi** (`xbmc/xbmc`)                                | 21 703 / C++ / GPL-2.0   | PVR/EPG, профили, избранное, скины, таймеры сна, 10-foot D-Pad UI                                                                                       | Таймер сна в плеере, D-Pad-фокус в новых экранах, EPG-сетка уже была; аддоны/скрипты не переносятся                                   |
| **TVBoxOSC** (`j4Uq/TVBoxOSC` + `q215613905/TVBoxOS`) | 18 932 / Java / AGPL-3   | JSON-конфиг источников, TV-настройки (история на главной, выбор плеера/декодера, поиск постерами)                                                       | TV-ориентированные крупные карточки/сетки, адаптивные rail-макеты; Python-сборки и Spider/JAR-расширения отклонены                    |
| **Mihon** (`mihonapp/mihon`)                          | 26 627 / Kotlin / Apache | Категории библиотеки, трекеры, светлая/тёмная темы, расписание, локальные бэкапы                                                                        | Раздельные списки избранного и «Смотреть позже», темы, профильные настройки; категории/бэкап — кандидаты следующих волн               |

## 3. Что реализовано в волне 2026-12-30

### Go Hub

- **`MediaCard.overview` и `MediaCard.genres`** (`internal/catalog/types.go`, провайдеры `tmdb`, `yts`, `tvmaze`,
  `anilist`, `kitsu`, `anilibria`, `internetarchive`): описания и жанры для детальной карточки; очистка HTML,
  дедупликация, русские названия жанров TMDB. Контракт `backend/api/openapi.yaml` обновлён.
- **`GET /api/v1/catalog/similar`** (`catalog.Service.Similar`): рекомендации по сходству типа, категории, общих жанров и
  близости года; учитывает `profile_type=standard|kids` (fail-closed), исключает `exclude_id`, лимит 1–30. Тесты
  `similar_test.go` (catalog, api).
- **`POST /api/v1/torrents/stop`** (`streams.NormalizeTorrentHash`, `Streamer.Stop`): валидация/нормализация hash,
  освобождение RAM TorrServer (MatriX `action=drop` с legacy fallback), идемпотентный ответ `{stopped, hash}`; 400/502/503.
  Тесты `torrents_stop_test.go`, `stats_test.go`.

### Flutter-клиент

- **Оформление:** обновлённые токены `ui/theme.dart` (обсидиан + фиолетовый акцент + тёплый янтарный/бирюзовый,
  типографика, карточки, чипы, инпуты, снекбары, навигация); переключатель темы «Системная / Тёмная / Светлая»
  (`ui/theme_controller.dart`, карточка «Оформление» в настройках, persisted в SharedPreferences).
- **Главная:** hero-баннер по `backdrop_url` (только стандартный профиль; Kids — без баннеров) с кнопками
  «Смотреть»/«В избранное» и индикаторами; полки с обложками-рейтингами, кнопкой «Все» → адаптивная
  `CatalogBrowseScreen` (сетка, локальный поиск, фильтр жанров, сортировка по рейтингу/году/названию).
- **Библиотека:** новый экран `LibraryScreen` («Продолжить / История / Избранное / Позже»), удаление записей,
  очистка истории, возобновление серии с разбором `sN eM`. Drift схема **v4**: `Bookmarks.listType`
  (`favorite`/`watchlist`) + миграция v1/v2/v3→v4; поисковая история в `AppSettings` (per-profile), дедупликация,
  чипы «Недавние запросы» и подсказки по каталогу.
- **Карточка тайтла:** backdrop, overview, жанры, «Вы остановились на …», кнопки избранного и «Смотреть позже»,
  фильтры потоков (Все / С RU / Торренты / Онлайн), «Похожее» из `/catalog/similar`.
- **Настройки воспроизведения:** любимая студия озвучки (`preferred_studio` → Dub_Match +50 в Hub), предпочитаемое
  качество (приоритет в списке без скрытия остальных), авто-скип интро; хранилище `SharedPlaybackPreferencesStore`
  инжектируется из `main.dart` (в тестах — memory-хранилище).
- **Плеер:** таймер сна (15/30/45/60/90 мин или до конца серии), блокировка экрана от случайных нажатий, запуск
  текущего потока во внешнем **mpv/VLC** на Desktop (`external_player*.dart`), справка горячих клавиш по `H`/кнопке
  «Клавиши» (Stremio-паттерн), авто-пропуск интро по настройке, освобождение TorrServer RAM (`POST /torrents/stop`) при
  смене источника/закрытии плеера, `activePlaybackUrl`.
- **IPTV:** избранные каналы (звёздочка, фильтр «Избранные (N)») и строка «Недавние» с persist в
  `IptvPrefsStore`; русские подписи и пустые состояния сохранены.

## 4. Отклонённые практики (инварианты важнее копирования)

- Редакторы XPath/правил и **произвольные URL источников** (Kazumi), клиентские списки источников/TVBox-подписки
  (LibreTV) — нарушают декларативность `sources.manifest.json` и SSRF-границы Hub.
- Исполняемые addon/extension-runtime (Stremio/CloudStream/Kodi) и Python/JAR/JS-«пауки» TVBox — нарушают запрет
  Python, произвольного кода и изоляцию Kids/Vault.
- Прямой скробблинг Trakt/Shikimori с клиента — только через Hub с ключами владельца в env и split-tunnel.

## 5. Проверки волны

- Backend: `gofmt -l .` — пусто; `go vet ./...` — PASS; `go test ./... -count=1` — PASS (37 пакетов, включая новые
  `catalog/similar_test.go`, `api/similar_test.go`, `api/torrents_stop_test.go`, `streams/stats_test.go`).
- Flutter: `dart format lib test` — 0 изменений; `flutter analyze --no-pub` — 0 issues; `flutter test --no-pub` —
  **189/189 PASS** (добавлены `donor_features_test.dart` и `donor_ui_test.dart`; обновлены тесты миграции Drift v4,
  фикстуры HomeScreen/IPTV/плеера).
- Guard/доки: `node scripts/oc-guard.mjs all` — 7/7 PASS; prettier и синтаксис плагинов — PASS; контракт
  `openapi.yaml` дополнен `/catalog/similar`, `/torrents/stop`, полями `overview`/`genres`.
- LIVE Hub (порт 18093, TorrServer 18090, parser-proxy 10882): `/catalog/home` — 8 витрин, 268 карточек, 109 с
  `overview`/`genres`; `/catalog/similar` для `tmdb:791523` — 6 рекомендаций; `/torrents/stop` — 400 на невалидный
  hash и 200 `{stopped:true}` на dummy-hash; `/health` — 13/15 `ok` (Prowlarr/JacRed не запущены).
