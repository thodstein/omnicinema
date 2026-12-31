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
- `.github/workflows/build.yml` — CI/CD: кнопка **Run workflow** собирает Android Mobile/TV APK, Windows x64, Web/PWA,
  Docker-образ Hub и публикует новый релиз сборки `build-<N>` (Latest) + rolling-алиас `auto-latest` (или стабильный
  релиз по тегу `vX.Y.Z`) с `omnicinema_update.json`.
- Автообновление в приложении («Настройки → Обновления → Проверить обновления») работает через зеркала даже без VPN;
  встроенный VPN (Android libbox / desktop sidecar) и генератор профилей WARP/Worker/PAC — в «Настройках».
- **Работает сразу после установки:** в Android APK и Windows zip встроен полный Go Hub (все источники, балансеры,
  IPTV, RU-локализация, Vault) — приложение само запускает его локально на `127.0.0.1`, поэтому не нужно вручную
  поднимать сервер и вводить URL/токен. Внешний Hub из Docker Compose остаётся опцией для Web/PWA и общей
  медиасерверной конфигурации (TorrServer/Prowlarr/JacRed/PocketBase).

## Возможности клиента

- Адаптивный UI Mobile / Desktop / TV (D-Pad, крупные карточки, hero-баннер по backdrop, полки и сетка-каталог с
  фильтром жанров/сортировкой), темы «Системная / Тёмная / Светлая», весь интерфейс на русском.
- Каталог из Hub (TMDB, Kinopoisk, Trakt, Shikimori, MyDramaList, TVMaze, Jikan, AniLibria, Kitsu, AniList, YTS,
  Internet Archive, Dailymotion, AI-фиды) с описаниями, жанрами и подборкой «Похожее».
- Библиотека offline-first (Drift): «Продолжить просмотр», история, избранное, «Смотреть позже», поисковая история,
  синхронизация с PocketBase (LWW); Kids-профиль с PIN/биометрией и изолированный RAM-only Vault 18+.
- Плеер media_kit: failover источников, селектор аудио/субтитров, скорость, HUD TorrServer, авто-переход серий,
  пропуск интро/титров (TheIntroDB + главы MKV, авто-скип по настройке), RU-локализация (Bergamot + Piper cue),
  таймер сна, блокировка экрана, внешний mpv/VLC на Desktop.
- Источники потоков: Prowlarr/JacRed → TorrServer RAM (остановка и освобождение RAM по `/torrents/stop`), HTTP/HLS
  балансеры Kodik/Rezka/Collaps/Alloha + YTS/AniLibria/Internet Archive/Dailymotion/iTunes preview, IPTV с EPG,
  catch-up, избранными каналами и «Недавними».
- Настройки воспроизведения: любимая студия озвучки (`preferred_studio`), предпочитаемое качество, авто-скип интро.
- Офлайн-загрузки (Range-докачка, HLS), встроенный VPN (sing-box libbox / desktop sidecar, генератор WARP/Worker/PAC),
  обновления по кнопке с Ed25519-подписью манифеста (потоковая загрузка без RAM-буфера, Windows self-update,
  подпись APK V1+V2+V3 для Android и HarmonyOS).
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

Android APK и Windows x64 из релиза уже содержат встроенный Go Hub и работают автономно. Сервисный контур (нужен
Docker) — опционально для TorrServer (торрент-стриминг), Prowlarr/JacRed, PocketBase-синхронизации и внешнего Hub
для Web/PWA:

```powershell
Copy-Item .env.example .env   # заполнить токены и ключи
docker compose up -d --build
```

Подробности — в `docs/` и `AGENTS.md`. Стартовый промпт для новой сессии разработки — `docs/06_START_PROMPT.md`.
