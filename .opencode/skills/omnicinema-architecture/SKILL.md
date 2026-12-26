---
name: "OmniCinema architecture"
description: "Четырёхслойная архитектура OmniCinema: каталог, мульти-источники (Go Hub), TorrServer RAM-стриминг, offline-first Drift+PocketBase; контракты API, топология сервисов, поток данных и правила изменений"
---

# Архитектура OmniCinema

Полная версия — `docs/02_ARCHITECTURE.md`. Этот навык — рабочая выжимка для проектирования и ревью.

## Четыре слоя

| Слой                                | Что делает                                                                                                                                                 | Где в коде (план)                                                                 |
| ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| 1. Каталог и метаданные             | TMDB, Kinopoisk Unofficial, Trakt, дорамы (TMDB Asia, MyDramaList, Shikimori), ИИ-витрины, `tmdb_kids`; кросс-таблица ID; витрины по Cron; TTL 1 ч / 5 мин | `backend/internal/{metadata,catalog,cache,shelves,ai}`                            |
| 2. Мульти-источники (Go Hub)        | `/streams/resolve` через `errgroup` + таймаут 4.5 с; скоринг; HealthChecker + circuit breaker (3 ошибки → 30 мин); split-tunnel HTTP-транспорт             | `backend/internal/{manifest,resolve,health,transport,release,torrents,balancers}` |
| 3. Торрент-стриминг (TorrServer)    | RAM-буфер, последовательные чанки (Piece Picker Policy), RAM-профили tv/mobile/desktop, прямой HTTP-поток клиенту                                          | `backend/internal/torrserver`, `backend/internal/api`                             |
| 4. Offline-first БД и синхронизация | Drift (SQLite) на клиенте; PocketBase через WebSocket/SSE; инкрементальные дельты; LWW                                                                     | `apps/client/lib/data`, `apps/client/lib/sync`                                    |

## Топология (docker-compose.yml)

- `omnicinema-hub` (build `./backend`, :8080): env `HUB_PORT`, `HUB_API_TOKEN`, `TORRSERVER_URL=http://torrserver:8090`,
  `PROWLARR_URL=http://prowlarr:9696`, `PROWLARR_API_KEY`, `JACRED_URL=http://jacred:9117`,
  `POCKETBASE_URL=http://pocketbase:8090`, `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID`, `PARSER_PROXY_URL`,
  `MANIFEST_PATH=/app/config/sources.manifest.json`, `MANIFEST_REMOTE_URL`, `CACHE_DB_PATH=/app/data/cache.db`.
  Volume: `./backend/config:/app/config:ro`, `hub_cache:/app/data`.
- `torrserver` (`ghcr.io/yourok/torrserver:latest`, :8090): `TS_PORT=8090`, `TS_DONTKILL=1`, `TS_HTTPAUTH=0`.
- `prowlarr` (`lscr.io/linuxserver/prowlarr:latest`, :9696): индексаторы, FlareSolverr подключается со стороны Prowlarr.
- `flaresolverr` (без публикации портов): обход Cloudflare.
- `jacred` (`ghcr.io/immisterio/jacred:latest`, :9117): RU/CIS кэш раздач.
- `pocketbase` (`ghcr.io/muchobien/pocketbase:latest`, host 8095 → 8090): профили, таймкоды, настройки.

Сеть `omnicinema_net` (bridge). `omnicinema-hub` зависит от `torrserver`, `prowlarr`, `pocketbase`.

## API-контракт (`backend/api/openapi.yaml`, server `http://localhost:8080/api/v1`)

- Auth: `BearerAuth` (`Authorization: Bearer <HUB_API_TOKEN>`), Vault — дополнительно `X-Vault-Token`.
- `GET /health` — матрица состояния TorrServer, Prowlarr, JacRed, балансеров, IPTV.
- `GET /catalog/home?profile_type=standard|kids&category=...` — полки `MediaCard`.
- `GET /catalog/search?q=...&category=...&profile_type=...` — объединённый поиск.
- `POST /streams/resolve` — тело `{media_id, title, imdb_id?, original_title?, year?, category?, season?, episode?, preferred_studio?}` → `StreamOption[]`.
- `POST /torrents/stream` — тело `{magnet_uri, device_class: mobile|desktop|tv, file_index?}` → прямой URL + файлы + кэш.
- `GET /iptv/channels?group=...` — каналы с зеркалами и EPG.
- `GET /vault/adult/catalog?q=&page=` — только с `X-Vault-Token`.
- `GET /sources/manifest` — активный манифест + статус/латентность провайдеров.

Схемы: `MediaCard` (`id`, `tmdb_id`, `kp_id`, `imdb_id`, `media_type` ∈ movie/series/dorama/ai_series/kids/adult/tv_channel,
`category`, `title`, `original_title`, `year`, `rating_tmdb`, `rating_kp`, `poster_url`, `backdrop_url`, `age_rating`,
`ai_engine_tags`) и `StreamOption` (`source_id`, `provider_name`, `source_type` ∈ torrent/hls/mp4/iptv/acestream, `title`,
`quality` ∈ 4K_DV/4K_HDR/4K/1080p/720p/SD/Auto, `size_bytes`, `seeders`, `voice_studio`, `has_ru_subs`, `magnet_uri`,
`play_url`, `health_score`).

Правило: новые поля/маршруты сначала появляются в `openapi.yaml`, затем в коде и тестах. Существующие имена не ломать
без необходимости.

## Поток resolve → play → failover

1. Клиент: `POST /streams/resolve`.
2. Hub: параллельно опрашивает метаданные/трекатели/балансеры (через прокси-транспорт), парсит релиз-неймы, скорит,
   отсекает `degraded/cooldown` провайдеров, возвращает `StreamOption[]`.
3. Клиент: `POST /torrents/stream` для торрента (`device_class`), получает прямой URL TorrServer и играет его напрямую.
4. При деградации/низких сидах плеер переключается на другой `StreamOption` (HLS/MP4/другой торрент), сохраняя позицию.

## Правила изменений

- Внешние вызовы — только через интерфейсы с httptest-моками; реальные ключи в тестах не нужны.
- Никаких секретов в коде/логах; `X-Vault-Token` не логируется.
- Vault-источники и данные не попадают в общие ответы, историю, синхронизацию и `/health` (только факт статуса).
- Локальные адреса сервисов никогда не идут через прокси; видео не проксируется через Hub.
- При выборе библиотек/API (Gin/Fiber, Zap, SQLite-драйвер, media_kit, Drift, PocketBase) — сверяйся с Context7 и
  фиксируй решение в `docs/AGENTS-MEMORY.md`.
- Любое изменение поведения — с тестом; после изменений — `project.verify` / `/verify`.

## Открытые архитектурные вопросы

- Q1 healthcheck (120 с vs 15 мин из манифеста) — берём манифест.
- Q6 роутер Gin/Fiber, state-management/DI клиента — решить на M0/M4.
- Точные API TorrServer/Prowlarr/JacRed/балансеров — проверять по документации в момент реализации.
