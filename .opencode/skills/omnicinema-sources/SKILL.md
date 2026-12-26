---
name: "OmniCinema sources & failover"
description: "Манифест источников, скоринг потоков, HealthChecker и circuit breaker, split-tunnel HTTP-транспорт, парсер релиз-неймов, адаптеры метаданных и балансеров, каскадный failover — правила и тесты"
---

# Источники, скоринг и failover

Полная версия — `docs/03_SOURCES_AND_PARSERS.md`. Манифест — `backend/config/sources.manifest.json`.

## Манифест — единственный источник правды

- Секции: `failover_policy`, `metadata_providers` (movies_and_series, doramas, ai_series, kids), `torrent_providers`
  (`aggregators`: `jacred_local` p1, `prowlarr_local` p2; `preconfigured_indexers`: rutracker, rutor, kinozal,
  nnmclub, megapeer, nyaa, 1337x, yts, torrentgalaxy, pornolab, sukebei_nyaa), `http_balancers` (kodik p1,
  rezka_adapter p2, collaps_adapter p3, alloha_adapter p4), `ai_series_sources`, `iptv_sources`,
  `adult_vault_sources`.
- `failover_policy`: `healthcheck_interval_minutes: 15`, `timeout_ms: 4500`,
  `max_consecutive_failures_before_demote: 3`, `use_proxy_for_parsers_only: true`, `direct_stream_bypass_proxy: true`.
- Обновление: локальный файл (`MANIFEST_PATH=/app/config/sources.manifest.json`) + `MANIFEST_REMOTE_URL` (если задан) +
  `auto_update_interval_hours: 12`. Подмена атомарная, без рестарта.
- Заглушки `REPLACE_WITH_*`: записи с ними пропускать/помечать как неактивные; **не делать** по ним сетевых запросов и
  не ронять загрузчик (guard `manifest` даёт warning).
- Инварианты: уникальные `id`, корректные категории, `pornolab`/`sukebei_nyaa` помечены `isolated_vault: true` и
  используются только Vault-контуром; `adult_vault_sources` содержит `isolated: true`, `require_vault_token: true`,
  `disable_disk_thumbnail_cache: true`, `disable_global_history: true`.
- Клиент не хардкодит адреса источников: только Hub (`GET /api/v1/sources/manifest`).

## Скоринг потоков

```text
Score = (Seeds × 1.5) + Resolution_Weight + (Dub_Match × 50) − (Latency_MS / 100)
```

- `Resolution_Weight` (предложение Q5): `4K_DV`/`4K_HDR` = 40, `4K` = 35, `1080p` = 25, `720p` = 15, `SD` = 5, `Auto` = 0.
- `Dub_Match` = 1, если `voice_studio` совпадает с `preferred_studio` (или предпочтением профиля), иначе 0.
- `Latency_MS` — измеренная задержка провайдера/зеркала.
- Сортировка по Score ↓, затем приоритет провайдера из манифеста, затем `quality`.
- `seeders < 5` → торрент не основной, fallback на HTTP/HLS-балансеры.
- Провайдеры в `degraded`/`cooldown` исключаются из resolve.

## HealthChecker и Circuit Breaker

- Состояния: `ok` → `degraded` → `cooldown` → `ok` (half-open после истечения cooldown).
- **3 ошибки подряд** → `cooldown` на **30 минут**. Успех сбрасывает счётчик.
- Хранить/отдавать: `status`, `latency_ms`, `last_ok_at`, `last_error`, `consecutive_failures`, `cooldown_until`.
- Эндпоинты: `GET /api/v1/health` (матрица) и `GET /api/v1/sources/manifest` (статус/латентность). Без секретов и
  Vault-деталей.
- Период — из `failover_policy.healthcheck_interval_minutes` (Q1: ТЗ говорит 120 с — расхождение зафиксировано).

## Split-tunnel транспорт

- `proxied` транспорт (`PARSER_PROXY_URL`, SOCKS5/WireGuard): парсинг, метаданные, API заблокированных источников,
  поиск раздач, балансеры.
- `direct` транспорт: локальные сервисы (`torrserver`, `prowlarr`, `jacred`, `pocketbase`), healthcheck прямых
  источников, прямые потоки.
- Локальные адреса никогда не идут через прокси; видео не проксируется через Hub.
- `PARSER_PROXY_URL` пуст → прямой режим; прокси-зависимые источники помечаются деградировавшими.
- Тесты: подменный прокси проверяет, что парсеры идут через него, а локальные вызовы — минуя.

## Парсер релиз-неймов

- `quality`: `2160p`/`4K`/`UHD` + `DV`/`Dolby Vision` → `4K_DV`; `HDR10`/`HDR` → `4K_HDR`; `2160p` без HDR → `4K`;
  `1080p` → `1080p`; `720p` → `720p`; ниже → `SD`; неизвестно → `Auto`.
- Кодек: `HEVC`/`H.265`/`x265`, `AVC`/`H.264`/`x264`, `AV1`.
- `voice_studio`: `Дубляж`, `LostFilm`, `HDrezka`, `AniLibria`, `AniDUB`, `TVShows`, `Кубик в Кубе`, `Sony Sci-Fi` и др.
- `has_ru_subs`: `Rus Sub`, `Rus Eng Sub`, `RU Sub`, `Субтитры`.
- Сезон/эпизод: `S01E02`, `Сезон 1`, `Серии 1-12`.
- Обязательна таблица unit-тестов (RU/EN, паки, ремуксы, DV/HDR, скобки/точки/подчёркивания).

## Адаптеры

- Метаданные (M1): TMDB (`TMDB_API_KEY`, `language=ru-RU`), Kinopoisk Unofficial (`KP_API_KEY`), Trakt
  (`TRAKT_CLIENT_ID`), TMDB Asia, MyDramaList-адаптер, Shikimori, `tmdb_kids`, `curated_ai_catalog`. Кросс-таблица
  `imdb_id ↔ tmdb_id ↔ kp_id`, дедупликация поиска, TTL 1 ч / 5 мин.
- Торренты (M2): JacRed (`JACRED_URL`), Prowlarr (`PROWLARR_URL`, `PROWLARR_API_KEY`).
- Балансеры (M2): Kodik, Rezka, Collaps, Alloha — поиск, выбор озвучки/субтитров, авто-резолв зеркал, HLS/MP4. Ошибка
  одного адаптера не ломает общий resolve (частичный результат — норма).
- Внешние эндпоинты не выдумывать: сверяться с документацией (Context7/websearch) в момент реализации; секреты — только
  из env; отсутствие ключа = провайдер недоступен, без падения Hub.

## Чек-лист изменений

- [ ] Манифест валиден: `node scripts/oc-guard.mjs manifest`.
- [ ] Новые поля манифеста описаны в `docs/03_SOURCES_AND_PARSERS.md` и (если влияют на API) в `openapi.yaml`.
- [ ] Скоринг и circuit breaker покрыты unit-тестами (границы, 3 ошибки, cooldown, `seeders < 5`, `preferred_studio`).
- [ ] Split-tunnel: тест доказывает маршрутизацию парсеров через прокси и локальных сервисов напрямую.
- [ ] `go vet ./...`, `go test ./...`, `node scripts/oc-guard.mjs all` — зелёные.
