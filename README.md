# OmniCinema

Персональный и семейный кроссплатформенный онлайн-кинотеатр без подписок и рекламы: **Mobile + Desktop + TV**.
Единое ядро: Go Hub (агрегация каталогов, мульти-источники, RAM-стриминг BitTorrent через TorrServer, IPTV, AI-контент,
изолированный 18+ Vault) + Flutter-клиент (Drift offline-first, синхронизация с PocketBase, `media_kit`/ExoPlayer).

## Стек

| Слой           | Технологии                                                                      |
| -------------- | ------------------------------------------------------------------------------- |
| Backend (Hub)  | Go 1.23+, Gin/Fiber, Zap, ModernC SQLite, `errgroup`, без CGO и без Python      |
| Клиент         | Flutter (Dart 3.x), Drift, PocketBase-синхронизация, `media_kit` / ExoPlayer    |
| Инфраструктура | Docker Compose: Hub, TorrServer, Prowlarr, FlareSolverr, JacRed, PocketBase     |
| Проверки       | `go vet`/`go test`, `flutter analyze`/`flutter test`, Rust CLI `tools/oc-guard` |

## Структура

- `docs/` — ТЗ и рабочие документы: `01_PRD.md`, `02_ARCHITECTURE.md`, `03_SOURCES_AND_PARSERS.md`,
  `04_UI_UX_AND_PROFILES.md`, `05_ROADMAP_TASKS.md`, `06_START_PROMPT.md`, `07_AGENT_TOOLING.md`, `AGENTS-MEMORY.md`.
- `AGENTS.md` — правила для AI-агентов; `PROGRESS.md` — статус этапов M0–M6.
- `backend/` — Go Hub (`api/openapi.yaml`, `config/sources.manifest.json`, далее `cmd/`, `internal/`, `Dockerfile`).
- `apps/client/` — Flutter-приложение (создаётся на этапе M0).
- `docker-compose.yml`, `.env.example` — сервисный контур.
- `scripts/`, `tools/oc-guard/` — guard-проверки репозитория (Rust + тонкий JS-лаунчер).
- `.opencode/` — агенты, команды, плагины и навыки OpenCode для разработки.
- `.github/workflows/build.yml` — CI/CD: кнопка **Run workflow** собирает Android Mobile/TV APK, Windows x64, Web/PWA,
  Docker-образ Hub и публикует релиз `auto-latest` (или стабильный релиз по тегу `vX.Y.Z`) с `omnicinema_update.json`.
- Автообновление в приложении («Настройки → Обновления → Проверить обновления») работает через зеркала даже без VPN;
  встроенный VPN заложен фундаментом (`docs/08_UPDATES_AND_VPN.md`).

## Быстрый старт

```powershell
# Guard-проверки репозитория (сборка Rust CLI по требованию)
node scripts/oc-guard.mjs all

# Backend (после появления Go-модуля на M0)
cd backend; go vet ./...; go test ./...

# Клиент (после появления Flutter-проекта на M0)
cd apps/client; flutter analyze --no-pub; flutter test --no-pub
```

Сервисный контур (нужен Docker):

```powershell
Copy-Item .env.example .env   # заполнить токены и ключи
docker compose up -d --build
```

Подробности — в `docs/` и `AGENTS.md`. Стартовый промпт для новой сессии разработки — `docs/06_START_PROMPT.md`.
