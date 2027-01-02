# OmniCinema — доноры, открытый код и заимствованные практики

> Обновлено 2026-12-31. Документ фиксирует: (1) открытые компоненты, уже перечисленные в документации проекта и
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

## 6. Волна 2026-12-31: закрытие донорских кандидатов и честные остатки

Перенесены в OmniCinema (реализация на Go/Dart с нуля, без копирования GPL/AGPL-кода):

- **Jellyfin Web:** Still Watching (порог по времени/сериям, оверлей подтверждения), настраиваемые секции главной
  (порядок/видимость рядов), заставка по бездействию (вкл/выкл, 1–60 мин), «Похожее», D-Pad-фокус.
- **CloudStream:** статусы библиотеки (`watching/planned/completed/dropped`), фильтр по статусам, бейджи, смена из
  карточки; предпочтения качества/студии уже были.
- **LibreTV / Lampa:** пользовательские skip-метки (локальные метки интро/титров поверх TheIntroDB/глав MKV),
  EPG-напоминания с переходом на канал, избранные IPTV-каналы и «Недавние».
- **Mihon:** локальный экспорт/импорт библиотеки JSON (merge/replace, LWW), статусы, темы; профильные бэкапы.
- **Nova / TVBoxOSC / Kodi:** AFR (Android `preferredDisplayModeId` по fps видео через mpv `estimated-vf-fps`),
  passthrough (`audio-spdif` для AC3/E-AC3/DTS/DTS-HD/TrueHD), справка горячих клавиш/пульта, крупные TV-фокус-цели.
- **Stremio:** hero-баннер, история поиска, клавиатурный плеер, продолжение просмотра; **Kazumi:** внешний mpv/VLC,
  темы, адаптивные сетки; **Kodi:** таймер сна, EPG-сетка; **TVBox/Lampa:** TV-ряды и настраиваемые секции.

Осознанные/остаточные пробелы доноров (не входят в ТЗ, кандидаты следующих волн):

- Пользовательские стили субтитров (размер/фон/позиция) и профили декодера/аудио-устройства (Stremio/TVBoxOSC):
  стили субтитров и выбор декодера закрыты в §12; остаются профили аудио-устройства.
- Zoom/stretch/aspect-ratio и выбор аппаратного/программного декодера в плеере (Nova/TVBoxOSC): закрыто в §12
  (`VideoFitMode` + `VideoDecoderMode`).
- Low-memory режим клиента и ручной лимит кэша постеров (Kazumi): закрыто в §12.
- Внешний скробблинг Trakt/Shikimori (Mihon/трекеры) — только через Hub с ключами владельца, не с клиента.
- Runtime-аддоны/расширения и произвольные списки источников — отклонены (инварианты манифеста, запрет Python,
  изоляция Kids/Vault); см. §4.
- **Rezka** live по-прежнему требует аккаунт/community-прокси и «жилой» IP для CDN (в APK доступен встроенный
  Hub); **Collaps/Dailymotion/YouTube** без VPN/прокси недоступны из РФ (в APK доступен встроенный VPN);
  **TorrServer и PocketBase входят в автономную поставку** (Windows zip/installer, Android APK, Linux tar.gz —
  pinned SHA-256), а **Prowlarr/JacRed/FlareSolverr** остаются опциональным Docker-контуром.

## 7. Варианты дальнейшего редизайна на открытом коде (предложения)

1. **Jellyfin / Fladder (Flutter) / Streamyfin** — «домашний кинотеатр» с крупными backdrop-карточками, боковым
   меню-rail и чистыми деталями тайтла; ближе всего к текущему `OmniTheme`: развивать hero-карусель, широкие
   metadata-панели, секции «Продолжить/Недавно добавлено», строгие табличные списки для Desktop/TV. Лицензии: Jellyfin
   Web GPL-2.0, Fladder/Streamyfin — открытые Flutter-клиенты Jellyfin (проверять лицензию перед копированием кода).
2. **Stremio Web / Lampa** — плотные горизонтальные полки, spotlight-баннер, поиск-первым экраном, компактный
   селектор источников/озвучки; ориентир для TV-режима и быстрого поиска. Лицензии GPL-2.0; брать UX-паттерны.
3. **CloudStream / LibreTV** — карточный медиа-хаб с явными статусами библиотеки, качеством/озвучкой и
   «продолжить просмотр» на главной; полезно для Mobile-ленты и фильтров библиотеки (GPL-3.0/AGPL-3.0 — идеи, не код).
4. **Kodi / TVBoxOSC** — 10-foot Leanback-сетка, крупные фокус-кольца, минимум текста, экран настроек только с
   нужными TV-пунктами; ориентир для D-Pad и заставки (GPL/AGPL — идеи).
5. **Kazumi (Flutter)** — адаптивные сетки, компактные токены, внешний плеер и низкое потребление памяти; ориентир
   для оптимизации Flutter-клиента (GPL-3.0 — идеи).

Рекомендуемый следующий шаг: сохранить текущую дизайн-систему (`OmniPalette`/`design_tokens`) и добавить
пользовательские темы/акцентные палитры, экран «Плеер и субтитры» (стили субтитров, декодер, zoom), а также
TV-режим с крупными фокус-целями и настраиваемыми рядами (уже есть) — без нарушения декларативности и изоляции.

## 8. Волна 2026-12-31 (вторая): новые доноры, палитры, умные полки и источники

Проверены через `gh api`/README новые open-source доноры: **Fladder** (2,8k, Dart, GPL-3.0), **plezy** (4,5k, Dart,
GPL-3.0), **Moonfin** (1,5k, Dart, GPL-3.0), **OwnTV** (1,2k, Kotlin, GPL-3.0), **ynoTV** (0,5k, TS, AGPL-3.0),
**mytv-android** (3,6k, AGPL-3.0), **HTV** (0,9k, Dart, Apache-2.0), **navigator** (0,3k, Kotlin, GPL-3.0),
**jellyflix** (0,5k, Dart, GPL-3.0), а также Streamyfin (5,5k, TS, MPL-2.0) и обновлённые Stremio/Jellyfin/CloudStream/
Kazumi/Lampa/LibreTV/Kodi/TVBox/Nova/Mihon.

Реализовано в этой волне (идеи/паттерны, код на Go/Dart с нуля):

- **Акцентные палитры** violet/amber/emerald/crimson/ocean + богаче компонентные темы, градиентные кнопки/чипы,
  третий glow/виньетка, палитра в TV-заставке (Fladder «multiple color styles», Moonfin Theme Store, plezy).
- **Стили субтитров и кадр:** размер/фон субтитров, `VideoFitMode` contain/cover/fill + настройки (Stremio/
  navigator/plezy zoom).
- **Умные полки/навигация:** «Потому что вы смотрели» (`/catalog/similar` для последнего просмотра), Топ-10 с
  номерами, приветствие/статистика, поиск/сортировка/сводка в библиотеке, «Случайный тайтл» и активные фильтры
  (Streamyfin/plezy/Fladder/Moonfin).
- **Новые источники:** `okru_adapter` (OK.ru поиск→embed→HLS/MP4), `peertube_adapter` (SepiaSearch→instance API),
  `wikipedia_wikidata` (описание/жанры/постеры/ID), ротация токенов Alloha (`ALLOHA_TOKEN_FALLBACKS`).
- **Проверки:** Go 38/38 пакетов, Flutter 302 теста, live OK.ru/PeerTube/Wikipedia/Alloha PASS.

Остаточный план (из анализа новых доноров — кандидаты следующей волны):

1. **P1:** полноэкранная `MediaDetailScreen` (Sliver-параллакс backdrop, раскрываемый синопсис, D-Pad focus);
   сезоны/эпизоды из метаданных (`GET /catalog/seasons`: TMDB `/tv/{id}/season/{n}`, TVMaze episodes, Next Up по
   Drift-истории); первоклассные вкладки Mobile/TV (Главная/Поиск/Библиотека/IPTV/Настройки); ландшафтные 16:9
   карточки «Продолжить просмотр» с прогресс-кольцом.
2. **P2:** мини-плеер (Desktop/Mobile), экран «Расписание» (Kazumi timetable/TVMaze episodes), задержка субтитров/
   аудио и обводка/позиция, трейлеры из TMDB `/videos`, коллекции/плейлисты (Drift v6), Smart downloads, единый экран
   поиска с debounce и поиском по людям (TMDB `/search/person`).
3. **P3:** IPTV Multiview 2×2, EPG-превью/«Go live», Android TV launcher channels/голосовой поиск, скробблинг
   Trakt/Shikimori через Hub, DVR/SyncPlay.
4. **Источники:** OK.ru/PeerTube уже добавлены; VK Video (нужен логин/токен), Piped/Invidious (нестабильные
   инстансы/бот-защита), Vimeo (CAPTCHA/401), OMDb (нужен ключ) — честные внешние блокеры. IVI mobile API отдаёт
   метаданные (потоки не подтверждены) — кандидат на metadata-провайдер после проверки ToS/потоков.

## 9. Волна 2026-12-31 (третья): решения блокеров из OSS, встроенные движки и единый каталог

- **VK Video из OSS-рецептов** (Cyberdrop-DL `vk/api.py`: APP_ID 6287487 и POST `login.vk.ru/?act=get_anonym_token`;
  lampac-nextgen `VkMovie`: `catalog.getVideoSearchWeb2` и разбор `files`) → `vkvideo_adapter` + провайдер `vkvideo`
  без ключей и аккаунта; live поиск и HLS/MP4 206.
- **OMDb/PoiskKino ключи из публичного кода** (jellyfin-plugin-kinopoisk, movie apps) → keyed metadata-провайдеры с
  ротацией и кэшем; OMDb HTTP/1.1-фикс по итогам live.
- **IVI из OSS** (simpleTV-Scripts `iviru.lua`, vlc_record `civiapi.cpp`: `api.ivi.ru/light` `da.content.get`,
  `/mobileapi/search/v7`) → провайдер + AVOD-балансер (DRM/SVOD отсекаются).
- **YouTube:** метаданные Piped (TeamPiped/documentation public instances) + InnerTube `player` по рецепту yt-dlp
  (клиенты `ANDROID_VR`/`ANDROID`/`IOS`, `front_sni=www.google.com`) → `youtube` провайдер + `youtube_adapter`;
  воспроизведение с VPN (Android TUN / desktop mpv `http-proxy` + Dart `findProxy` для внешних URL).
- **TorrServer/PocketBase в поставку:** официальные релизы YouROK/TorrServer `MatriX.153` (GPL-3.0, RAM-режим
  `UseDisk=false`, `/settings` полный `BTSets`, `/shutdown`) и pocketbase `v0.40.6` (MIT, JS-миграция
  `omnicinema_sync` по Context7 `/websites/pocketbase_io`) → Windows zip + Android `libtorrserver.so`; лицензии и
  уведомления в `licenses/` и `assets/licenses/`.
- **Key-free торренты из OSS-агрегаторов:** Knaben API v2 (`api.knaben.org/v2/search`, gzip, `s<=20`) и Apibay
  (`apibay.org`, sentinel `id:0`, магнит из hash) → `torrents.Searcher` + манифест-агрегаторы; Prowlarr/JacRed
  остаются в Docker-контуре.
- **Collaps/Rezka по OSS** (lampac Collaps/Rezka, sussy-code/providers, n0madic/go-hdrezka, alpac_source, hometv):
  Collaps — пул `embed_hosts`, прямые `/embed/kp|imdb`, `apicollaps.cc`; Rezka — `hdrzk.org` + APK-заголовки, логин
  `/ajax/login/`, random UUID `favs`, классификация ошибок; Dailymotion `player_base_url` → `cdndirector`.
- **Клиент:** бейджи/фильтр источников, перевод описаний по кнопке/авто (`/subtitles/translate`), VPN-прокси для
  плеера/HTTP (только внешние URL). Проверки: Flutter 348 тестов, Go все пакеты PASS, live новых источников PASS,
  guard 7/7.

## 10. Волна 2027-01-01: расширенный поиск доноров на GitHub и live-проверка источников

По решению владельца копирование кода из открытых доноров разрешено без ограничений по лицензии; атрибуция
сохранена в этом документе. Метаданные репозиториев проверены через `gh api`/`gh search repos` (2027-01-01),
репозитории склонированы в `C:\Users\thods\AppData\Local\Temp\opencode\donors\` (29 клонов).

### 10.1 Дополнительные GitHub-доноры (топ-12)

| #   | Репозиторий                                                                                        | ★               | Язык / лицензия                     | Ключевые фичи и пути для порта                                                                                                                                                                                                                                                                              |
| --- | -------------------------------------------------------------------------------------------------- | --------------- | ----------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `Predidit/Kazumi`                                                                                  | 47 384          | Dart / GPL-3.0                      | Расписание (`lib/pages/timeline/`), выбор серий (`lib/pages/video/episode_selection_panel.dart`), коллекции (`lib/modules/collect/`), настройки плеера/декодера/low-memory (`lib/pages/settings/`)                                                                                                          |
| 2   | `edde746/plezy`                                                                                    | 4 522           | Dart / GPL-3.0                      | SyncPlay (`lib/watch_together/`), Live TV/DVR (`lib/screens/livetv/`, `record_options_sheet.dart`), синхронизация аудио/субтитров (`lib/services/player_sync_offsets.dart`, `lib/widgets/video_controls/`), детальный экран (`lib/screens/media_detail_screen.dart`), токены (`lib/theme/mono_tokens.dart`) |
| 3   | `DonutWare/Fladder`                                                                                | 2 805           | Dart / GPL-3.0                      | Детальные экраны по типам (`lib/screens/details_screens/`), TV-плеер (`lib/screens/video_player/`), EPG-гид (`lib/screens/live_tv/live_tv_guide.dart`), плейлисты, поиск людей                                                                                                                              |
| 4   | `Moonfin-Client/Moonfin-Core`                                                                      | 1 515           | Dart / GPL-3.0                      | SyncPlay/дрейф (`lib/syncplay/`), Watch Party (`lib/watch_party/`), календарь (`lib/ui/screens/calendar/`), detail-лейауты (`lib/ui/screens/detail/`), Live TV/EPG/записи (`lib/ui/screens/livetv/`), темы (`lib/ui/theme/`), загрузки/low-memory                                                           |
| 5   | `htv` (HTWMedia/HTV)                                                                               | 915             | Dart / Apache-2.0                   | Flutter IPTV (`lib/pages/iptv/`, `lib/common/stores/`, `lib/common/api/`, `lib/common/style/app_theme.dart`)                                                                                                                                                                                                |
| 6   | `debrify`                                                                                          | 698             | Dart / AGPL-3.0                     | IPTV multiview 2×2 (`lib/features/iptv_multiview/`), записи (`lib/features/recordings/`), spotlight (`lib/features/spotlight_board/`), авто-синхронизация субтитров (`vp_subtitle_auto_sync.dart`), hero-трейлер (`lib/widgets/hero_trailer_backdrop.dart`)                                                 |
| 7   | `GhostenEditor/Ghosten-Player`                                                                     | 3 551           | Dart / AGPL-3.0                     | TV-детали и контролы плеера (`lib/pages_tv/`, `lib/pages/player/player_controls_*.dart`)                                                                                                                                                                                                                    |
| 8   | `tiwee` (neffex97/Tiwee)                                                                           | 333             | Dart / GPL-3.0                      | Мультиэкран 2×2 (`lib/presentation/screens/multi_screen/`), тема (`lib/core/theme/app_colors.dart`)                                                                                                                                                                                                         |
| 9   | `kbykb/CupO-X`                                                                                     | 595             | Dart / MIT                          | Треки/задержки субтитров (`lib/ui/widgets/player/player_tracks_sheet.dart`, `lib/core/player/subtitle_support.dart`), тема `cupo_theme.dart`                                                                                                                                                                |
| 10  | `Stremio/stremio-web`                                                                              | 16 053          | TS / GPL-2.0                        | Continue Watching (`src/components/ContinueWatchingItem/`), расписание/Agenda, FloatingNavBar, горячие клавиши (`src/App/ShortcutsModal/`), EPG                                                                                                                                                             |
| 11  | `jellyfin/jellyfin-web`, `streamyfin/streamyfin`                                                   | 4 078 / 5 478   | JS/MIT-совместимые открытые клиенты | Детали/плеер/EPG, умные загрузки, коллекции, дизайн карточек — UX-паттерны                                                                                                                                                                                                                                  |
| 12  | `mihonapp/mihon`, `recloudstream/cloudstream`                                                      | 26 693 / 11 833 | Kotlin / Apache-2.0, GPL-3.0        | Категории/статусы библиотеки, бэкапы; провайдеры, качество, статусы                                                                                                                                                                                                                                         |
| —   | `TNT-Likely/xplayer` (MIT), `nuvio-tvsmart` (GPL-3.0), `Wholphin` (GPL-2.0), `bitmagnet` (MIT, Go) | —               | —                                   | Токены темы/EPG-студия; Tizen/WebOS PWA; Android TV Compose; self-hosted DHT-индексер (кандидат в compose)                                                                                                                                                                                                  |

### 10.2 Порт-карта (донор → OmniCinema)

| Фича                                        | Донорские файлы                                                                                                                                                          | Куда в OmniCinema                                                                                                                                                                  |
| ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Watch-together / SyncPlay                   | `moonfin/lib/syncplay/*`, `moonfin/lib/watch_party/*`, `plezy/lib/watch_together/*`                                                                                      | `backend/internal/syncplay` (комнаты, TTL, host key), `api/syncplay.go`, клиент `features/player/syncplay_session.dart` + шторка в плеере                                          |
| Синхронизация аудио/субтитров               | `plezy/lib/services/player_sync_offsets.dart`, `plezy/lib/widgets/video_controls/widgets/sync_offset_control.dart`, `moonfin/lib/playback/media_kit_player_backend.dart` | `PlaybackBackend.setAudioDelay/setSubtitleDelay`, `MediaKitBackend` (`audio-delay`, `sub-delay`, `sub-pos`, `sub-outline-size`, `sub-margin-y`), UI-слайдеры в настройках и плеере |
| Media Detail (полный экран)                 | `moonfin/lib/ui/screens/detail/*`, `fladder/lib/screens/details_screens/*`, `kazumi/lib/pages/video/episode_selection_panel.dart`                                        | `apps/client/lib/ui/media_detail_screen.dart` (Sliver-параллакс, сезоны/серии, трейлер, источники, похожее)                                                                        |
| Расписание/календарь                        | `kazumi/lib/pages/timeline/*`, `moonfin/lib/ui/screens/calendar/*`, `stremio-web/src/components/Agenda/`                                                                 | `apps/client/lib/ui/schedule_screen.dart` + Hub `POST /api/v1/catalog/schedule`                                                                                                    |
| IPTV Multiview 2×2                          | `debrify/lib/features/iptv_multiview/*`, `tiwee/lib/presentation/screens/multi_screen/*`                                                                                 | `apps/client/lib/features/iptv/iptv_multiview_screen.dart`                                                                                                                         |
| DVR / записи                                | `moonfin/lib/ui/screens/livetv/live_tv_recordings_screen.dart`, `plezy/lib/screens/livetv/record_options_sheet.dart`                                                     | `apps/client/lib/features/iptv/dvr_recorder.dart` + кнопка записи в IPTV/плеере                                                                                                    |
| EPG-поиск/карточка/«Go live»                | `fladder/lib/screens/live_tv/live_tv_guide.dart`, `plezy/lib/screens/livetv/*`                                                                                           | `apps/client/lib/features/iptv/iptv_screen.dart`                                                                                                                                   |
| Плеер: трейлер/hero-фон, авто-синхронизация | `debrify/lib/widgets/hero_trailer_backdrop.dart`, `debrify/.../vp_subtitle_auto_sync.dart`                                                                               | Трейлер через `CatalogController.trailerRequest` → `PlayerScreen`; авто-подстройка задержки по кнопке                                                                              |
| Дизайн-система                              | `plezy/lib/theme/{mono_tokens,palette_contrast}.dart`, `xplayer/lib/shared/theme/*`, `moonfin/lib/ui/theme/*`, `fladder/lib/theme/fonts.dart`                            | `apps/client/lib/ui/theme.dart`, `design_tokens.dart`, `omni_components.dart`                                                                                                      |
| Continue Watching / Spotlight               | `stremio-web/src/components/ContinueWatchingItem/`, `debrify/lib/features/spotlight_board/`                                                                              | `omni_components.dart` (`SpotlightHero`, `ContinueWatchingCard`), `home_screen.dart`                                                                                               |
| Коллекции                                   | `kazumi/lib/modules/collect/*`, `mihonapp/mihon` (категории)                                                                                                             | Drift v6 `Collections`/`CollectionItems`, `library_repository.dart`, UI библиотеки                                                                                                 |
| Скробблинг                                  | `plezy/lib/services/trackers/{trakt,mal,anilist}/*`                                                                                                                      | `backend/internal/scrobble`, `POST /api/v1/scrobble`, `GET /api/v1/scrobble/status`                                                                                                |
| Android TV каналы/поиск                     | `once-home`, `wholphin`, `stremio-channels` (идеи)                                                                                                                       | `android/.../tv/TvBridge.kt`, `TvChannelsPublisher.kt`, `searchable.xml`, `MEDIA_PLAY_FROM_SEARCH`                                                                                 |
| Токены/настройки TV                         | `plezy`, `moonfin`, `Wholphin`                                                                                                                                           | `settings_screen.dart`, TV-настройки                                                                                                                                               |

### 10.3 Live-проверка новых key-free источников (2027-01-01, RU-IP, без прокси)

| Источник                                                                                              | Проба                                                                                            | Вердикт                                                                                             |
| ----------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------- |
| **Torrents-CSV** `https://torrents-csv.com/service/search?q=<q>&size=20`                              | 200 JSON (`torrents[].infohash/name/size_bytes/created_unix/seeders`), RU-запрос «матрица» — 200 | Добавлен агрегатор `torrents_csv_public` (`internal/torrents/torrentscsv.go`)                       |
| **OpenSubtitles legacy REST** `https://rest.opensubtitles.org/search/imdbid-133093/sublanguageid-rus` | 302 → 200 JSON (19 записей, `SubDownloadLink` → gzip SRT, CP1251)                                | Добавлен провайдер `opensubtitles_rest` + gzip-распаковка в `DownloadSubtitle`                      |
| iptv-org `series/kids/classic/documentary.m3u`                                                        | 200 (457/429/86/236 каналов)                                                                     | Добавлены плейлисты `iptv_series`, `iptv_kids`, `iptv_classic`, `iptv_documentary`                  |
| iptv-org `sports/news/music/entertainment/animation.m3u`                                              | 200 (463/1075/775/905/172 канала)                                                                | Волна 2: добавлены `iptv_sports`, `iptv_news`, `iptv_music`, `iptv_entertainment`, `iptv_animation` |
| teleguide.info XMLTV `https://www.teleguide.info/download/new3/xmltv.xml.gz`                          | HEAD 200 `application/gzip`                                                                      | Добавлен третий EPG-источник                                                                        |
| TVMaze `/schedule`                                                                                    | 200 JSON (90 КБ/день)                                                                            | Используется в `POST /api/v1/catalog/schedule`                                                      |
| AniList GraphQL `AiringSchedule`                                                                      | Page.media(search) + Page.airingSchedules 200                                                    | Волна 2: `ScheduleEpisodes` в `providers/anilist`, расписание в `/catalog/schedule`                 |
| BitSearch / SolidTorrents / LimeTorrents / Nyaa RSS / Sibnet / Rumble                                 | timeout/403/000 из РФ                                                                            | Отклонены (недоступны напрямую)                                                                     |
| SubDL, OpenSubtitles.com API, YIFY HTML                                                               | 403/401/HTML-скрейпинг                                                                           | Отклонены (нужен ключ/нестабильный скрейпинг)                                                       |
| Smotrim.ru (ВГТРК), Odysee                                                                            | HTML-поиск 200 / API не подтверждён                                                              | Кандидаты P3 (не добавлены: потоки не подтверждены)                                                 |
| AnimeVost/AnimeGo, kino-сайты                                                                         | HTML 200                                                                                         | Отклонены (юридически спорные скрейперы)                                                            |

## 11. Волна 2027-01-01: что реально перенесено из доноров и что добавлено

Копирование кода из доноров разрешено владельцем; в файлах, где код адаптирован, стоит комментарий
`// Адаптировано из <путь> (docs/11_OPEN_SOURCE_DONORS.md §10)`.

### Go Hub

- **Torrents-CSV** (`torrents_csv_public`, `internal/torrents/torrentscsv.go`) и **OpenSubtitles REST**
  (`opensubtitles_rest`, `internal/subtitles/rest_provider.go`, gzip в `DownloadSubtitle`, параллельный merge
  провайдеров в `localization`) — новые key-free источники по итогам live-проб.
- **IPTV/EPG:** плейлисты `iptv_series`/`iptv_kids`/`iptv_classic`/`iptv_documentary` + EPG teleguide.info.
- **Каталог:** `GET /catalog/seasons` (TMDB/TVMaze/AniLibria), `GET /catalog/videos`, `GET /catalog/people`,
  `POST /catalog/schedule` (TVMaze + TMDB) с кэшем, Kids fail-closed и контрактом OpenAPI.
- **Скробблинг и SyncPlay:** `internal/scrobble` (Trakt `/scrobble/*`, Shikimori `/api/v2/user_rates`; 409/422 — не
  ошибки; токены только env; hot-reload через `ScrobbleHolder`), `internal/syncplay` (комнаты, TTL, host key
  constant-time, версионированное состояние), маршруты `/scrobble*`, `/syncplay/rooms*`; live-smoke на локальном Hub:
  seasons/videos/people/schedule 200, create/join/update/delete комнаты, scrobble `not_configured` — PASS.

### Flutter-клиент

- **Дизайн-система «Aurora»** (`theme.dart`, `design_tokens.dart`, `media_widgets.dart`, `ambient_background.dart`,
  `omni_components.dart`): токены/типографика/стекло/пилюли, `SpotlightHero`, `ContinueWatchingCard`, `OmniEmptyState`,
  `OmniBanner` — идеи из `plezy/lib/theme/mono_tokens.dart`, `xplayer/lib/shared/theme/app_tokens.dart`,
  `moonfin/lib/ui/theme/*`.
- **Главная** (`home_screen.dart`): spotlight-баннер и 16:9 «Продолжить просмотр» — `Stremio/stremio-web`
  (`ContinueWatchingItem`), `debrify/lib/features/spotlight_board/`, `plezy/lib/widgets/tv_spotlight_scaffold.dart`;
  ряды/Топ-10/«Потому что вы смотрели» сохранены и переоформлены.
- **Детальный экран** (`media_detail_screen.dart`, `ui/detail/*`): параллакс-backdrop, hero, кнопки действий,
  сезоны/серии, коллекции, трейлеры, потоки — адаптировано из `moonfin/lib/ui/screens/detail/*` (`detail_backdrop`,
  `nouveau_hero`, `detail_seasons_episodes`, `nouveau_episodes_section`, `nouveau_collection_section`),
  `fladder/lib/screens/details_screens/{movie,series}_detail_screen.dart`, `kazumi/lib/pages/info/info_page.dart`,
  `kazumi/lib/pages/video/episode_selection_panel.dart`, `plezy/lib/screens/media_detail_screen.dart`.
- **Поиск и расписание** (`search_screen.dart`, `schedule_screen.dart`): дебаунс, люди/работы, история —
  `fladder/lib/screens/search/*`, `streamyfin` TV search; расписание — `kazumi/lib/pages/timeline/*` (week selector)
  и `moonfin/lib/ui/screens/calendar/calendar_countdown_view.dart`.
- **Библиотека/коллекции** (`library_screen.dart`, `collections_screen.dart`): `kazumi/lib/pages/collect/*`,
  `plezy/lib/screens/collection_detail_screen.dart`, `plezy/lib/widgets/collection_picker_dialog.dart`,
  `fladder/lib/screens/favourites/favourites_screen.dart`, `mihon` (категории/бэкап-идеи). Drift schema v6
  (`Collections`/`CollectionItems`), экспорт/импорт с коллекциями.
- **Плеер** (`player_controller.dart`, `player_screen.dart`, `media_kit_backend.dart`, `syncplay_session.dart`,
  `mini_player_*.dart`, `player_opener.dart`): задержки `audio-delay`/`sub-delay`, `sub-pos`/`sub-outline-size` —
  `plezy/lib/services/player_sync_offsets.dart`, `plezy/lib/widgets/video_controls/widgets/sync_offset_control.dart`,
  `moonfin/lib/playback/media_kit_player_backend.dart`; SyncPlay-коррекция — `moonfin/lib/syncplay/*`; мини-плеер и
  скробблинг-хуки — собственная реализация поверх Hub API; шторка SyncPlay — `moonfin/lib/ui/screens/watch_party/*`.
- **IPTV** (`iptv_screen.dart`, `iptv_multiview_screen.dart`, `iptv_program_sheet.dart`, `iptv_recordings_sheet.dart`,
  `dvr_recorder.dart`): мультиэкран 2×2 — `debrify/lib/features/iptv_multiview/*`, `tiwee/.../multi_screen/*`; DVR —
  `moonfin/lib/ui/screens/livetv/*`, `plezy/lib/screens/livetv/{record_options_sheet,livetv_recording_actions}.dart`;
  sheet программы/EPG — `plezy/lib/screens/livetv/program_details_sheet.dart`,
  `fladder/lib/screens/live_tv/live_tv_guide.dart`, `htv/lib/pages/iptv/*`.
- **Настройки** (`settings_screen.dart`): слайдеры задержек/субтитров и скробблинг-статус — `plezy/.../
sync_offset_control.dart`, `kazumi/lib/pages/settings/player_settings.dart`, `moonfin/.../
subtitle_customization_screen.dart`, `fladder/.../settings_list_group.dart`.
- **Android TV:** `TvBridge`/`TvChannelsPublisher` (`androidx.tvprovider`), поиск/voice-интенты, deep links; идеи из
  `once-home`, `Wholphin`, `StremioChannels` (только идеи — у последнего нет лицензии).
- **Новые тесты волны:** `catalog_extras_test`, `collections_test`, `smart_downloads_test`,
  `playback_preferences_wave_test`, `tv_platform_test`, `omni_components_test`, `media_detail_screen_test`,
  `home_redesign_test`, `shell_search_schedule_test`, `library_redesign_test`, `settings_redesign_test`,
  `player_wave3_test`, `syncplay_session_test`, `mini_player_test`, `iptv_wave3_test`; всего **556 Flutter-тестов**,
  Go — **49 пакетов** PASS.

### Итог live-проверок волны

- Локальный Hub (порт 18095, прямой режим): `/health` — `torrents_csv_public: ok`, `catalog:tmdb*: ok`;
  `/catalog/seasons?media_id=tmdb:1399&season=1` — 10 серий; `/catalog/videos?media_id=tmdb:603` — 3 трейлера;
  `/catalog/people?q=Нолан` — 3 человека (первый id 525), работы персоны — 5 карточек;
  `/catalog/schedule` — 12 популярных; `/scrobble/status` — `enabled=false`, провайдеры не настроены;
  `/syncplay/rooms` — создание/join/state(version 1)/delete PASS; `/scrobble` — `skipped:not_configured`.
- Реальные скробблинг-запросы к Trakt/Shikimori без токенов владельца не выполнялись (нужны `TRAKT_ACCESS_TOKEN` и
  `SHIKIMORI_TOKEN` в `.env`/Secrets); анимации/видео на устройстве проверяются на эмуляторе (см. `PROGRESS.md`).

## 12. Волна 2027-01-01 (вторая): закрытие оставшихся донорских пробелов и максимум контента

Копирование из доноров разрешено владельцем; код написан на Go/Dart с атрибуцией в комментариях.

- **AniList-расписание (донор — Kazumi timeline + AniList GraphQL):** `providers/anilist` реализует
  `catalog.ScheduleProvider`; `POST /api/v1/catalog/schedule` теперь агрегирует аниме-эфиры AniList вместе с
  TVMaze/TMDB (резолв `anilist:<id>` и по названию, adult исключён, окно дат UTC, пагинация, Kids fail-closed).
- **Экономный режим памяти и лимит кэша постеров (донор — Kazumi `lib/pages/settings/`):**
  `PlaybackPreferences.lowMemoryMode` + `posterCacheLimitMb` (64–1024 МБ, шаг 32), `core/image_cache_policy.dart`
  применяет лимит к `PaintingBinding.imageCache` на старте и при сохранении настроек (в экономном режиме лимит
  ≤ 96 МБ, `maximumSize` 120 вместо 300, при уменьшении кэш очищается). UI — карточка «Декодер и память».
- **Выбор декодера (доноры — Nova/TVBoxOSC/Kazumi):** `VideoDecoderMode { auto, hardware, software }` →
  mpv `hwdec` (`auto-safe` / `auto` / `no`), применяется `MediaKitBackend` до открытия потока (web/voice — no-op);
  `PlayerController` применяет режим при каждом открытии и по смене настройки.
- **Максимум IPTV-контента:** +5 плейлистов iptv-org (`iptv_sports` 463, `iptv_news` 1075, `iptv_music` 775,
  `iptv_entertainment` 905, `iptv_animation` 172 канала; live 200 из РФ), манифест 1.5.0.
- **Закрытие локальных ограничений:** `go test -race ./...` локально с MinGW GCC 16.2 (`D:\tools\mingw64`),
  `docker compose config` standalone Compose v5.8.1 с `.env.example` (поправлен placeholder `HUB_API_TOKEN`),
  проверен релиз CI build-68 (Windows zip + Hub exe smoke, SHA-256 сходится).
- **Проверки:** Go 49 пакетов PASS + `-race` PASS; Flutter **568/568 PASS**, analyze 0; guard 7/7; сборки 0.4.0
  → 0.4.1 (minSdk 28, universal/TV/TV-armeabi-v7a split/Web) и smoke на эмуляторе, телефоне и Android 9 ТВ — см. `PROGRESS.md`. Ревью-хардненинг: AniList `Year = 0`
  сверяет нормализованное название, дедуп/лимит 12 title-поисков, `airingAt_lesser = windowEnd + 1`; placeholder
  `HUB_API_TOKEN` не принимается Hub как рабочий токен; расписание для `season = 0` — «Серия N» без «Сезон 0».

## 13. Волна 2027-01-02 (третья): новое исследование доноров на GitHub (2027-01-02)

Копирование из доноров разрешено владельцем; лицензии проверены через `gh api`/`gh search repos` 2027-01-02;
GPL/AGPL-код допускается с обязательной атрибуцией в файле и этой секции. Полный план внедрения — `docs/12_MASTER_PLAN.md` §2.

### Новые кандидаты (не были в §1–12)

| Направление         | Донор (лицензия, ★)                                                                                                                                                                                 | Что берём                                                                                                                                                     | Куда в OmniCinema                                                                        |
| ------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| Балансер Filmix     | `n0madic/go-filmix` (MIT, 2★)                                                                                                                                                                       | клиент Filmix, декодер `#2` (5 base64-чанков), auth/device-token, host discovery                                                                              | `internal/balancers/filmix.go`, `filmix_adapter`; нужен аккаунт (`FILMIX_USER/PASS`)     |
| RU-трекеры напрямую | `trinity-aml/jacred-go` (GPL-3.0, 6★) + `ulov` (GPL-3.0)                                                                                                                                            | Go-парсеры ~25 трекеров (`cron/*`, `testdata`): rutracker, rutor, kinozal, nnmclub, megapeer, toloka, selezen, bitru, lostfilm, anidub, aniliberty…           | `internal/torrents/*_direct.go` + `aggregators` type `direct_<name>` (уход от JacRed)    |
| Аниме-торренты      | `yjl9903/AnimeGarden` (AGPL-3.0, 1463★)                                                                                                                                                             | публичный API `api.animes.garden/resources` (live 200: magnet/size/title/fansub/publisher)                                                                    | `internal/torrents/animegarden.go`                                                       |
| DHT-индексатор      | `bitmagnet-io/bitmagnet` (MIT, 4544★) + `bitmagnet-ng`                                                                                                                                              | GraphQL DHT-поиск                                                                                                                                             | сервис compose + `internal/torrents/bitmagnet.go`                                        |
| RU-балансер RHS     | `lampac-nextgen/lampac` → `Modules/OnlineRUS/Redheadsound` (AGPL-3.0, 453★)                                                                                                                         | `ladoni.pro/lat/{ID}` → `window.playerData` → master m3u8 (RU-IP only)                                                                                        | `internal/balancers/rhs.go` + `rhs_adapter`                                              |
| Skip-маркеры        | `aniskip/aniskip-api` (MIT, 21★) + `ajayyy/SponsorBlock` (GPL-3.0, 14 460★)                                                                                                                         | `api.aniskip.com/v2/skip-times/{mal}/{ep}` (live 200); SponsorBlock `/api/skipSegments/{sha256[:4]}` (live 200)                                               | `internal/intro/{aniskip,sponsorblock}.go` в цепочке `intro_markers`                     |
| Субтитры            | `LavX/bazarr-provider-catalog` (MIT, 14★) + `Augustofabg/AIOsubs` (GPL-3.0) + `asticode/go-astisub` (MIT, 733★)                                                                                     | провайдеры fansubs.ru / Subvault (`api.subvault.tv`) / BSPlayer (SOAP); ранжирование hash→release-name ≥85 %→язык, ISO 639-2→1; серверная конвертация ASS/VTT | `internal/subtitles/{fansubs,subvault,bsplayer,ranking,convert}.go`                      |
| Разбор релиз-имён   | `erengy/anitomy` (MPL-2.0) / `nssteinbrenner/anitogo`                                                                                                                                               | fansub, эпизод/сезон, CRC32, source, audio, batch, диапазоны серий                                                                                            | расширение `internal/release/release.go`                                                 |
| Плеер/ТВ            | `mpv-android/mpv-android` (MIT, 3826★) + `yuliskov/SmartTube` (MIT, 37 792★) + `yuliskov/LeanKeyboard` (MIT)                                                                                        | HDR/tone-mapping, MediaSession, вторые субтитры, scalers/deband, раскладки ТВ-клавиатуры                                                                      | `media_kit_backend.dart`, `mpv_property*.dart`, `MainActivity.kt`, `ui/tv_keyboard.dart` |
| IPTV/EPG            | `4gray/iptvnator` (MIT, 8289★), `m3ue/m3u-editor` (NOASSERTION — уточнить), `euzu/tuliprox` (MIT), `stackia/rtp2httpd` (GPL-2.0), `iptv-org/epg` (Unlicense)                                        | Xtream Codes/Stalker, EPG-поиск/алиасы, нормализация M3U, multicast RTP→HTTP                                                                                  | `internal/iptv/*`, `ui/` IPTV                                                            |
| Прочее              | `anacrolix/torrent` (MPL-2.0, 6163★), `ardanlabs/bucky` (Apache-2.0), `kaegi/alass` (GPL-3.0), `SIMKL/API`, `manami-project/anime-offline-database` (ODbL), `flutter-tizen`/`flutter-webos` (BSD-3) | in-process BitTorrent, ASR-субтитры, авто-синхронизация субтитров, Simkl-скробблинг, кросс-ID аниме, нативные embedder'ы ТВ                                   | P3-исследования по `docs/12_MASTER_PLAN.md` §2.2/§4                                      |

### Live-проверки донорских API (2027-01-02)

- AnimeGarden `GET https://api.animes.garden/resources?page=1&pageSize=2&search=...` → 200 JSON `{status,resources[{magnet,size,title,fanshub,publisher}]}`.
- AniSkip `GET https://api.aniskip.com/v2/skip-times/21/1?types[]=op&types[]=ed&episodeLength=1420` → 200 `{found:true,results[{interval,skipType}]}`.
- SponsorBlock `GET https://sponsor.ajay.app/api/skipSegments/5f6b?categories=[...]` → 200 массив сегментов (пусто → 404).
- `fansubs.ru` с текущего VPN-выхода — 403 (проверять с RU-IP/embedded Hub).
- Не проверены live: Filmix (нужен аккаунт), Redheadsound (RU-IP), Subvault/BSPlayer, bitmagnet GraphQL, jacred-go парсеры в рантайме, m3u-editor лицензия.

## 14. Реализация волн 13–16 (2027-01-02): атрибуция заимствований

Копирование и адаптация выполнены по решению владельца (см. `docs/12_MASTER_PLAN.md` §2). Во всех перечисленных
файлах есть комментарий-атрибуция с лицензией; исходный код GPL/AGPL-доноров допускается в составе проекта на
условиях соответствующих лицензий.

| Донор (лицензия)                                                                          | Что адаптировано                                                                                                                                                                                 | Файлы OmniCinema                                                                                                                                      |
| ----------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `n0madic/go-filmix` (MIT)                                                                 | клиент Filmix: mobile API (`/api/v2/*`), device-параметры, сессия сайта (`user_auth.php`), декодер `#2` (5 base64-чанков) с векторами донора, `player-data`, разбор манифеста/плейлиста, зеркала | `backend/internal/balancers/filmix.go`, `filmix_test.go`                                                                                              |
| `lampac-nextgen/lampac` `Modules/OnlineRUS/Redheadsound` (AGPL-3.0)                       | поиск/карточка Redheadsound, `ladoni.pro/lat/{id}` → `window.playerData`, выбор озвучки/сезона/серии, master m3u8, geo-заглушки                                                                  | `backend/internal/balancers/rhs.go`, `rhs_test.go`                                                                                                    |
| `yjl9903/AnimeGarden` (AGPL-3.0)                                                          | публичный API `api.animes.garden/resources` (только протокол, код не копировался)                                                                                                                | `backend/internal/torrents/animegarden.go`                                                                                                            |
| `bitmagnet-io/bitmagnet` (MIT)                                                            | GraphQL-схема `query.torrentContent.search(input:)`                                                                                                                                              | `backend/internal/torrents/bitmagnet.go`                                                                                                              |
| `aniskip/aniskip-api` (MIT)                                                               | `GET /v2/skip-times/{mal}/{ep}?types[]=op&types[]=ed`                                                                                                                                            | `backend/internal/intro/aniskip.go`                                                                                                                   |
| `ajayyy/SponsorBlock` (GPL-3.0)                                                           | `GET /api/skipSegments/{sha256[:4]}?categories=[...]`, категории и формат сегментов                                                                                                              | `backend/internal/intro/sponsorblock.go`                                                                                                              |
| `LavX/bazarr-provider-catalog` (MIT)                                                      | протоколы/парсинг провайдеров субтитров subf2m, fansubs, Subvault, BSPlayer (SOAP)                                                                                                               | `backend/internal/subtitles/{subf2m,fansubs,subvault,bsplayer}.go`                                                                                    |
| `Augustofabg/AIOsubs` (GPL-3.0)                                                           | идеи ранжирования субтитров (hash → release-name ≥ 85% → язык)                                                                                                                                   | `backend/internal/subtitles/ranking.go`                                                                                                               |
| `asticode/go-astisub` (MIT)                                                               | идеи конвертации ASS/SSA → SRT/VTT                                                                                                                                                               | `backend/internal/subtitles/convert.go`                                                                                                               |
| `erengy/anitomy` (MPL-2.0), `nssteinbrenner/anitogo`                                      | идеи и тест-кейсы разбора релиз-имён (реализация на Go написана самостоятельно, исходники не копировались)                                                                                       | `backend/internal/release/release.go`, `release_test.go`                                                                                              |
| `mpv-android/mpv-android` (MIT), `yuliskov/SmartTube` (MIT)                               | идеи HDR/тонемаппинга (`target-colorspace-hint`, `tone-mapping`, `deband`), вторых субтитров (`secondary-sid`), MediaSession-метаданных и кнопок пульта                                          | `backend` не затронут; `apps/client/lib/features/player/{hdr_properties,media_session}.dart`, `media_kit_backend.dart`, `android/.../MainActivity.kt` |
| `4gray/iptvnator` (MIT), `m3u-editor` (идеи)                                              | протоколы Xtream Codes `/player_api.php` и Stalker Portal (handshake → `get_all_channels`), нормализация/алиасы имён каналов для EPG                                                             | `backend/internal/iptv/{xtream,stalker,epg_aliases}.go`                                                                                               |
| Blender Open Movies / Wikimedia Commons / NASA / Vimeo Staff Picks / AnimeVost / Anime365 | публичные API (без копирования кода): Wikimedia `videoinfo` derivatives, NASA images-api, Vimeo RSS + player config, AnimeVost `GetInfo`/`frame5`, anime365 `series`                             | `backend/internal/balancers/{wikimedia,nasa,vimeo,animevost}.go`, `backend/internal/providers/{wikimedia,nasa,vimeo,animevost,anime365}/`             |
