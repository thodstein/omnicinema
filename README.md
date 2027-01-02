# OmniCinema

Персональный и семейный кроссплатформенный онлайн-кинотеатр без подписок и рекламы: **Mobile + Desktop + TV**.
Единое ядро: Go Hub (агрегация каталогов, мульти-источники, RAM-стриминг BitTorrent через TorrServer, IPTV, AI-контент,
RU-локализация субтитров/озвучки, изолированный 18+ Vault) + Flutter-клиент (Drift offline-first, синхронизация с
PocketBase, `media_kit`, встроенный VPN и генератор профилей).

## Стек

| Слой           | Технологии                                                                                          |
| -------------- | --------------------------------------------------------------------------------------------------- |
| Backend (Hub)  | Go 1.23+, Gin, Zap, ModernC SQLite, `errgroup`, Bergamot WASM, Piper 1.9.2, без CGO и без Python    |
| Клиент         | Flutter (Dart 3.x), Drift, PocketBase-синхронизация, `media_kit`, `local_auth`, sing-box/libbox VPN |
| Инфраструктура | Docker Compose: Hub (`ubuntu:24.04`), TorrServer, Prowlarr, FlareSolverr, JacRed, PocketBase        |
| Проверки       | `go vet`/`go test`, `flutter analyze`/`flutter test`, Rust CLI `tools/oc-guard`                     |

## Структура

- `docs/` — ТЗ и рабочие документы: `01_PRD.md`, `02_ARCHITECTURE.md`, `03_SOURCES_AND_PARSERS.md`,
  `04_UI_UX_AND_PROFILES.md`, `05_ROADMAP_TASKS.md`, `06_START_PROMPT.md`, `07_AGENT_TOOLING.md`,
  `08_UPDATES_AND_VPN.md`, `09_RU_LOCALIZATION.md`, `10_BACKLOG.md`, `11_OPEN_SOURCE_DONORS.md`, `AGENTS-MEMORY.md`.
- `AGENTS.md` — правила для AI-агентов; `PROGRESS.md` — статус этапов M0–M7/P8b и журнал проверок.
- `backend/` — Go Hub (`api/openapi.yaml`, `config/sources.manifest.json`, `cmd/`, `internal/`, `Dockerfile`).
- `apps/client/` — Flutter-приложение (Mobile / Desktop / TV).
- `docker-compose.yml`, `.env.example` — сервисный контур.
- `scripts/`, `tools/oc-guard/` — guard-проверки репозитория (Rust + тонкий JS-лаунчер).
- `.opencode/` — агенты, команды, плагины и навыки OpenCode для разработки.
- `.github/workflows/build.yml` — CI/CD: кнопка **Run workflow** собирает Android Mobile/TV APK, Windows x64 (zip +
  установщик Inno Setup `OmniCinemaSetup-<version>.exe`), Linux x64 tar.gz, Web/PWA (zip + Tizen `.wgt` + webOS
  `.ipk`), Docker-образ Hub и публикует новый релиз сборки `build-<N>` (Latest) + rolling-алиас `auto-latest` (или
  стабильный релиз по тегу `vX.Y.Z`) с `omnicinema_update.json`.
- Автообновление в приложении («Настройки → Обновления → Проверить обновления») работает через зеркала даже без VPN;
  встроенный VPN (Android libbox / desktop sidecar) и генератор профилей WARP/Worker/PAC — в «Настройках».
- **Работает сразу после установки:** в Android APK, Windows zip/installer и Linux tar.gz встроен полный Go Hub (все
  источники, балансеры, IPTV, RU-локализация, Vault) — приложение само запускает его локально на `127.0.0.1`,
  поэтому не нужно вручную поднимать сервер и вводить URL/токен. Внешний Hub из Docker Compose остаётся опцией для
  Web/PWA, PWA-оболочек Tizen/webOS и общей медиасерверной конфигурации (Prowlarr/JacRed/FlareSolverr).

## Возможности клиента

- **Редизайн «OmniCinema Aurora»:** 5 вкладок «Главная / Поиск / Библиотека / IPTV / Настройки», spotlight-баннер с
  автосменой, 16:9-карточки «Продолжить просмотр», полноэкранный детальный экран (параллакс, сезоны и серии, трейлеры,
  потоки, «Похожее»), экран поиска с дебаунсом и поиском людей, экран «Расписание» (TVMaze + TMDB), коллекции,
  стеклянные панели и 5 акцентных палитр; Mobile / Desktop / TV (D-Pad, крупные карточки), тёмная/светлая темы.
- Каталог из Hub (TMDB, Kinopoisk, Trakt, Shikimori, MyDramaList, TVMaze, Jikan, AniLibria, Kitsu, AniList, YTS,
  Internet Archive, Dailymotion, AI-фиды, VK Video, OK.ru, RuTube, IVI, YouTube, PeerTube, **Wikimedia Commons, NASA,
  Vimeo Staff Picks, AnimeVost, Anime365**) с описаниями, жанрами, трейлерами, сезонами/сериями и подборкой «Похожее».
- Библиотека offline-first (Drift v6): «Продолжить просмотр», история, избранное, «Смотреть позже», статусы
  просмотра, коллекции, экспорт/импорт JSON, поисковая история, синхронизация с PocketBase (LWW + **realtime SSE,
  дельты и offline-outbox**); Kids-профиль с PIN/биометрией и **серверным kids-scope (`X-Omni-Profile`)**;
  изолированный Vault 18+ с **отдельной зашифрованной БД** (AES-256-GCM, wipe при блокировке; Web — RAM-only).
- Плеер media_kit: failover источников, селектор аудио/субтитров, скорость, HUD TorrServer, авто-переход серий,
  пропуск интро/титров (**TheIntroDB → AniSkip → SponsorBlock с категориями**), RU-локализация (Bergamot + Piper
  cue), таймер сна, блокировка экрана, внешний mpv/VLC на Desktop, **задержки звука/субтитров**, **стили/позиция/
  обводка субтитров**, **HDR/тонемаппинг (tone-mapping/target-colorspace-hint/deband)**, **вторые субтитры
  (dual subs)**, **авто-синхронизация субтитров**, **выбор аудио-устройства**, **MediaSession (Android)**, **HUD
  скорости сети с подсказкой перехода на HLS**, **мини-плеер**, **SyncPlay**, **скробблинг Trakt/Shikimori через
  Hub**, **умные загрузки следующей серии** (автопереход, «Скачать следующую»).
- Источники потоков: Prowlarr/JacRed → TorrServer RAM, HTTP/HLS балансеры Kodik/Rezka/Collaps/Alloha/HDVB/Rutube/
  OK.ru/VK/IVI/YouTube/PeerTube/Dailymotion/Wikimedia/NASA/Vimeo/AnimeVost (+Filmix/RHS при наличии кредов/RU-IP) +
  YTS/AniLibria/Internet Archive/iTunes preview, key-free торренты Knaben/Apibay/Torrents-CSV/BT4G/EZTV/AnimeGarden
  и **прямые RU-трекеры** (rutor, megapeer, selezen, aniliberty, anidub, anistar, anifilm); субтитры OpenSubtitles
  v3 + legacy REST + **subf2m/Subvault/BSPlayer с ранжированием**; IPTV с EPG (iptv-org: ru/… + `iptv_lang_rus`,
  epgshare01), **поиск по программам**, **AceStream-адаптер**, Xtream/Stalker (манифест), **мультиэкран 2×2**,
  **DVR-запись эфира**, catch-up, избранные каналы и «Недавние»; **Android TV каналы и голосовой поиск**.
- Настройки воспроизведения: любимая студия озвучки (`preferred_studio`), предпочитаемое качество, авто-скип интро,
  HDR/тонемаппинг, dual subs, аудио-устройство, мониторинг скорости и автопереключение HLS, категории SponsorBlock,
  фон-трейлер на главной, realtime-синхронизация, VPN kill-switch, **резервная копия настроек и профилей (JSON)**.
- Офлайн-загрузки (Range-докачка, HLS), встроенный VPN (sing-box libbox / desktop sidecar, **kill-switch на
  Android**, генератор WARP/Worker/PAC), обновления по кнопке с Ed25519-подписью манифеста (потоковая загрузка без
  RAM-буфера, **Windows installer `windows_installer` с fallback на zip**, подпись APK V1+V2+V3).
- Кино-брендинг: иконка-хлопушка (Android adaptive/legacy/monochrome, TV-баннер, Windows ICO, Web/PWA, favicon),
  тёмный splash и векторная марка `OmniBrandMark` в шапке, рейле, TV-заставке и «О приложении».
- Разбор open-source доноров и аналогов — `docs/11_OPEN_SOURCE_DONORS.md`.

## Быстрый старт

```powershell
# Guard-проверки репозитория (сборка Rust CLI по требованию)
node scripts/oc-guard.mjs all

# Backend
cd backend; go vet ./...; go test ./...

# Клиент
cd apps/client; flutter analyze --no-pub; flutter test --no-pub
```

Android APK, Windows x64 и Linux x64 из релиза уже содержат встроенный Go Hub (TorrServer/PocketBase включены) и
работают автономно. Сервисный контур (нужен Docker) — опционально для Prowlarr/JacRed/FlareSolverr и внешнего Hub
для Web/PWA и PWA-оболочек Tizen/webOS (`docs/13_TV_PWA_TIZEN_WEBOS.md`):

```powershell
Copy-Item .env.example .env   # заполнить токены и ключи
docker compose up -d --build
```

Подробности — в `docs/` и `AGENTS.md`. Стартовый промпт для новой сессии разработки — `docs/06_START_PROMPT.md`.
