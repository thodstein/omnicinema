# OmniCinema — Источники, парсеры и матрица переключения

> Источник: `02_ТЗ_Архитектура_Источники_и_План_OmniCinema.docx` (§1, §2.2–2.3, M1–M3),
> `backend/config/sources.manifest.json`, `docker-compose.yml`, `backend/api/openapi.yaml`.

## 1. Манифест источников — единственный источник правды

- Файл: `backend/config/sources.manifest.json` (`manifest_version: "1.0.0"`).
- В контейнере: `MANIFEST_PATH=/app/config/sources.manifest.json` (volume `./backend/config:/app/config:ro`).
- Удалённое обновление: `MANIFEST_REMOTE_URL` (если задан) + `auto_update_interval_hours: 12`.
- Клиент **не содержит** жёстко закодированных адресов и списков источников — всё приходит с Hub
  (`GET /api/v1/sources/manifest`).
- Загрузчик манифеста (M1) обязан:
  1. читать локальный файл и (при наличии) обновлять его с `MANIFEST_REMOTE_URL` с проверкой схемы и версии;
  2. атомарно подменять активную конфигурацию (без рестарта);
  3. пропускать/помечать записи с заглушками `REPLACE_WITH_*` (не считать их рабочими источниками);
  4. сохранять статус/латентность каждого провайдера для `/health` и `/sources/manifest`;
  5. отклонять неизвестные категории и дубли ID (см. guard `manifest` в `tools/oc-guard`).

### 1.1 `failover_policy`

| Поле                                     | Значение | Смысл                                                        |
| ---------------------------------------- | -------- | ------------------------------------------------------------ |
| `healthcheck_interval_minutes`           | 15       | Периодичность фонового healthcheck (см. расхождение Q1 ниже) |
| `timeout_ms`                             | 4500     | Жёсткий таймаут параллельного resolve-запроса                |
| `max_consecutive_failures_before_demote` | 3        | Серия ошибок подряд → cooldown                               |
| `use_proxy_for_parsers_only`             | true     | Прокси только для парсеров/метаданных                        |
| `direct_stream_bypass_proxy`             | true     | Видеопотоки идут клиенту напрямую                            |

### 1.2 `metadata_providers`

| Секция              | Провайдер (приоритет)                                       | Параметры                                                                                                                        |
| ------------------- | ----------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `movies_and_series` | `tmdb` (1), `kinopoisk_unofficial` (2), `trakt` (3)         | `base_url`: `https://api.themoviedb.org/3`, `https://kinopoiskapiunofficial.tech/api`, `https://api.trakt.tv`; язык TMDB `ru-RU` |
| `doramas`           | `tmdb_asia` (1), `mydramalist_adapter` (2), `shikimori` (3) | `origin_countries`: `KR`, `JP`, `CN`, `TW`, `TH`; Shikimori `base_url`: `https://shikimori.io/api`                               |
| `ai_series`         | `curated_ai_catalog` (1)                                    | `mode: rss_and_json_feeds`                                                                                                       |
| `kids`              | `tmdb_kids` (1)                                             | `certifications_allowlist`: `0+`, `6+`, `G`, `PG`, `TV-Y`, `TV-Y7`, `TV-G`; `genres_include`: `16`, `10751` (анимация, семейное) |

Ключи API — только из env: `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID`. Если ключ не задан, адаптер работает в
режиме «недоступен» (healthcheck фиксирует деградацию), без падения Hub.

### 1.3 `torrent_providers`

**Агрегаторы:**

| ID               | Тип        | Приоритет | Категории                            | Env                                                     |
| ---------------- | ---------- | --------- | ------------------------------------ | ------------------------------------------------------- |
| `jacred_local`   | `jacred`   | 1         | movies, series, doramas, kids        | `JACRED_URL=http://jacred:9117`                         |
| `prowlarr_local` | `prowlarr` | 2         | movies, series, doramas, kids, adult | `PROWLARR_URL=http://prowlarr:9696`, `PROWLARR_API_KEY` |

**Предконфигурированные индексеры (Prowlarr):**

| ID              | Категории                     | Язык  | Приоритет | Особенности                                         |
| --------------- | ----------------------------- | ----- | --------- | --------------------------------------------------- |
| `rutracker`     | movies, series, doramas, kids | ru    | 1         | `needs_auth: false`, `mirror_strategy: auto`        |
| `rutor`         | movies, series, kids          | ru    | 1         | `needs_auth: false`, auto-зеркала                   |
| `kinozal`       | movies, series, doramas, kids | ru    | 2         | `needs_auth: true`, auto-зеркала                    |
| `nnmclub`       | movies, series, kids          | ru    | 2         | `needs_auth: false`, auto-зеркала                   |
| `megapeer`      | movies, series                | ru    | 3         | `needs_auth: false`, auto-зеркала                   |
| `nyaa`          | doramas, anime                | multi | 1         | `needs_auth: false`, `mirror_strategy: direct`      |
| `1337x`         | movies, series                | en    | 3         | `needs_auth: false`, auto-зеркала                   |
| `yts`           | movies                        | en    | 4         | `needs_auth: false`, auto-зеркала                   |
| `torrentgalaxy` | movies, series                | en    | 4         | `needs_auth: false`, auto-зеркала                   |
| `pornolab`      | adult                         | ru    | 1         | `isolated_vault: true`, `needs_auth: true`          |
| `sukebei_nyaa`  | adult                         | multi | 2         | `isolated_vault: true`, `needs_auth: false`, direct |

Правило: индексеры с `isolated_vault: true` используются **только** Vault-контуром и никогда — в общем поиске.

### 1.4 `http_balancers`

| ID                | Приоритет | Категории                     | Возможности                                     | base_url (манифест)                     | env                                                                    |
| ----------------- | --------- | ----------------------------- | ----------------------------------------------- | --------------------------------------- | ---------------------------------------------------------------------- |
| `kodik`           | 1         | doramas, series, movies, kids | `supports_dub_selection`, `supports_subtitles`  | `https://kodik-api.com`                 | `KODIK_TOKEN`                                                          |
| `rezka_adapter`   | 2         | movies, series, doramas, kids | `supports_dub_selection`, `mirror_auto_resolve` | `https://rezka.fi` + `mirrors`          | `REZKA_LOGIN`/`REZKA_PASSWORD` (+`REZKA_COOKIE`), `REZKA_SNI_FRONTING` |
| `collaps_adapter` | 3         | movies, series, kids          | `supports_hls`                                  | `https://api.bhcesh.me` + `embed_host`  | `COLLAPS_TOKEN`                                                        |
| `alloha_adapter`  | 4         | movies, series                | `supports_hls`                                  | `https://apbugall.org/v2` + `link_host` | `ALLOHA_TOKEN`, `ALLOHA_SECRET_TOKEN`                                  |

Все внешние адреса (`base_url`, `mirrors`, `player_host`, `link_host`, `embed_host`, `origin`) задаются в манифесте;
токены/секреты — только через env (имена переменных указаны в манифесте как `token_env`, `secret_token_env`, `cookie_env`).
Без токена адаптер не регистрируется (в лог пишется предупреждение), остальные источники продолжают работать.

### 1.5 `ai_series_sources`

- `adapter: native_rss_and_oembed_extractor` — собственный Go-парсер RSS/JSON/oEmbed (без Python).
- `ai_subtitle_translation`: `enabled: true`, `target_language: ru`,
  `provider_mode: configurable_llm_or_local_endpoint`.
- `feeds` (Q4 закрыт 2026-12-29, заглушек нет):
  - `ai_cinema_rss_1` — Atom/RSS канала **Curious Refuge**
    (`https://www.youtube.com/feeds/videos.xml?channel_id=UClnFtyUEaxQOCd1s5NKYGFA`, AI short films/конкурсы);
  - `ai_series_playlist_1` — RSS плейлиста **AI Short Films | AISTLabs**
    (`https://www.youtube.com/feeds/videos.xml?playlist_id=PLeoqn3D1xO4M`, AI-сериалы и короткометражки);
  - `ai_independent_json` — курируемый JSON-фид независимого AI-кино
    (`https://raw.githubusercontent.com/thodstein/omnicinema/main/backend/config/feeds/ai_independent.json`,
    исходник `backend/config/feeds/ai_independent.json`: реальные AI-фильмы/короткометражки Internet Archive с постерами).
    Теги моделей (`Sora`, `Runway`, `Kling`, `Veo`) извлекаются из заголовков/описаний (`DetectEngineTags`); в манифесте
    теги фидов — тематические (`AI Film`, `AI-Series`, `Independent`), без ложного присвоения всех моделей сразу.
- Парсер принимает RSS 2.0 (включая `<img src>` из `description` как постер), YouTube Atom и JSON Feed 1.0/1.1
  (`summary`/`content_text`/`content_html`, `date_published`/`date_modified`, `image`/`banner_image`/`attachments`) и
  собственный формат `{items:[...]}`. Записи с `REPLACE_WITH_*` по-прежнему пропускаются защитно (сетевых запросов нет).

### 1.6 `iptv_sources`

- `auto_refresh_hours: 6`, `failover_by_channel_name: true`.
- EPG: `https://iptvx.one/epg/epg.xml.gz`, `https://epg.it999.ru/edem.xml.gz` (gzip XMLTV).
- Плейлисты: `iptv_primary_ru` (`https://iptv-org.github.io/iptv/countries/ru.m3u`, приоритет 1), `iptv_world_movies_sport`
  (`https://iptv-org.github.io/iptv/categories/movies.m3u`, приоритет 2), `iptv_backup_general`
  (`https://iptv-org.github.io/iptv/categories/general.m3u`, приоритет 3, `enabled: true`; LIVE: 2891 `#EXTINF`,
  дедупликация с основными плейлистами сохраняет зеркала).
- `acestream_engine`: `enabled: false`, `endpoint: http://acestream:6878`.

### 1.7 `adult_vault_sources`

- `isolated: true`, `require_vault_token: true`, `disable_disk_thumbnail_cache: true`, `disable_global_history: true`.
- `torrent_indexers`: `pornolab`, `sukebei_nyaa`.
- `http_adapters`: `eporner_tube` (Q3 закрыт: адаптер описан в `tube_adapters`).
- `tube_adapters`: `eporner_tube` (`type: eporner`, `base_url: https://www.eporner.com/api/v2`) — публичный Eporner API v2
  (`/video/search/?query=&page=1&per_page=30&format=json`), возвращает метаданные + `embed_url` + постер; используется
  **только** Vault-сервисом и `/api/v1/vault/*` с `X-Vault-Token`, не участвует в общем каталоге/поиске/health.

## 2. Матрица скоринга и ранжирования

Формула из ТЗ:

```text
Score = (Seeds × 1.5) + Resolution_Weight + (Dub_Match × 50) − (Latency_MS / 100)
```

| Компонент           | Значение                                                                                               |
| ------------------- | ------------------------------------------------------------------------------------------------------ |
| `Seeds`             | Число сидов раздачи (`seeders`); для HTTP-потоков — 0                                                  |
| `Resolution_Weight` | Предложение (Q5): `4K_DV`/`4K_HDR` = 40, `4K` = 35, `1080p` = 25, `720p` = 15, `SD` = 5, `Auto` = 0    |
| `Dub_Match`         | `1`, если `voice_studio` совпадает с `preferred_studio` запроса (или предпочтением профиля), иначе `0` |
| `Latency_MS`        | Измеренная задержка ответа провайдера/зеркала (healthcheck), мс                                        |

Правила:

- Сортировка по `Score` по убыванию; при равенстве — по приоритету провайдера из манифеста, затем по `quality`.
- `seeders < 5` → торрент-вариант не считается основным; в ответе остаётся, но ниже HTTP/HLS-вариантов
  (fallback на CDN-балансеры).
- Провайдеры в статусе `degraded`/`cooldown` исключаются из resolve до истечения cooldown.
- `health_score` в `StreamOption` — нормализованная оценка (документировать формулу при реализации; не противоречить
  матрице).

## 3. Healthcheck и Circuit Breaker

Состояния провайдера/зеркала: `ok` → `degraded` → `cooldown` → `ok`.

- Фоновый воркер проверяет провайдеров/зеркала периодически (интервал из манифеста).
- **3 последовательные ошибки** → `cooldown` на **30 минут** (`cooldown_until = now + 30m`).
- Успешный ответ сбрасывает счётчик ошибок; по истечении cooldown — пробный запрос (half-open).
- Замеры: `latency_ms`, `last_ok_at`, `last_error`, `consecutive_failures`, `status` — доступны в
  `GET /api/v1/health` и `GET /api/v1/sources/manifest`.
- Health-матрица не должна раскрывать секреты и Vault-источники в общем ответе.

> **Q1 (расхождение):** ТЗ §2.2 говорит «каждые 120 секунд», манифест — `healthcheck_interval_minutes: 15`.
> Реализация: интервал берётся из манифеста (конфигурируемый). Если потребуется 120 с — изменить манифест или
> добавить отдельный «горячий» интервал после согласования.

## 4. Split-Tunnel HTTP-транспорт

- Два HTTP-клиента (или маршрутизация по политике):
  - **proxied** — SOCKS5/WireGuard через `PARSER_PROXY_URL`: запросы к API/metadata/парсерам заблокированных
    источников, поиск раздач, разбор страниц, запросы к балансерам за метаданными.
  - **direct** — прямое соединение: healthcheck прямых источников, отдача прямых потоков, обращения к локальным
    сервисам (`torrserver`, `prowlarr`, `jacred`, `pocketbase`).
- Локальные адреса сервисов (`http://torrserver:8090` и т.д.) никогда не идут через прокси.
- Видеопотоки не проксируются через Hub/прокси: клиент получает прямой URL (TorrServer или CDN/HLS балансера).
- `PARSER_PROXY_URL` пуст → прокси не используется (прямой режим), healthcheck помечает прокси-зависимые источники как
  недоступные.
- **DoH-резолвинг публичных хостов:** прямой транспорт использует `transport.DoHDialer`
  (`backend/internal/transport/doh.go`): системный DNS — быстрый путь, но только если он вернул публичные IPv4-адреса
  (loopback/private/link-local/multicast/unspecified отбрасываются, поэтому отравленный `127.0.0.1` не проходит);
  иначе выполняется DNS-over-HTTPS JSON-запрос к IP-литералам `https://1.1.1.1/dns-query` и `https://8.8.8.8/resolve`
  параллельно (таймаут 3 с, ответ валидируется на публичные A-записи: отклоняются loopback/private/link-local, CGNAT
  `100.64/10`, TEST-NET и reserved-диапазоны; кэш по TTL 30–600 с, не более 128 хостов, singleflight на хост с
  контекстом, отвязанным от первого вызывающего). Локальные имена (`torrserver`, `prowlarr`, `localhost`, `*.local`,
  `*.lan`, `*.internal`, `*.home.arpa`, single-label) и IP-литералы идут системным резолвером. Тот же транспорт
  используется SNI-фронтингом (`fronting.go`). Тесты — `transport/doh_test.go`.
- Flutter-клиент устанавливает глобальный `HttpOverrides.global` (`core/doh_http_io.dart`, точки входа
  `doh_http.dart`/`doh_http_stub.dart`): `HttpClient` с DoH-резолвом для API Hub, постеров/изображений и загрузок.
  Локальные имена (`*.local`/`*.lan`/`*.internal`/`*.home.arpa`/single-label/`host.docker.internal`) и IP-литералы
  резолвятся системно без фильтрации приватных адресов (LAN-Hub продолжает работать); для публичных имён системный
  lookup — быстрый путь, при отравленном/пустом ответе используется DoH JSON `1.1.1.1`/`8.8.8.8`, при недоступности
  DoH — системный fallback. Кэш/DNS-запросы ограничены, singleflight; `SecurityContext` исходного `HttpClient`
  передаётся в `SecureSocket` (ограничение Dart SDK: `badCertificateCallback` не имеет getter и не читается из
  `connectionFactory`). Тесты — `apps/client/test/doh_http_test.dart`.
- Тесты: подменный прокси в unit-тестах фиксирует, что запросы парсеров идут через него, а локальные сервисы и
  «direct» — минуя.

## 5. Адаптеры метаданных (M1)

| Адаптер                              | Возможности                                                                                                                                                                                                                                                                                                                                                                                                           | Кэш/ключи                                                                               |
| ------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| TMDB                                 | Поиск/детали фильмов и сериалов, тренды, релизы, сертификации, жанры; `language=ru-RU`                                                                                                                                                                                                                                                                                                                                | `TMDB_API_KEY`; TTL каталога 1 ч, серии 5 мин                                           |
| Kinopoisk Unofficial                 | Поиск/детали, рейтинг KP, связка с IMDb/TMDB ID                                                                                                                                                                                                                                                                                                                                                                       | `KP_API_KEY`                                                                            |
| Trakt.tv                             | Тренды/рекомендации/история (при наличии `TRAKT_CLIENT_ID`)                                                                                                                                                                                                                                                                                                                                                           | `TRAKT_CLIENT_ID`                                                                       |
| TMDB Asia (`tmdb_asia`)              | Дорамы по странам KR/JP/CN/TW/TH                                                                                                                                                                                                                                                                                                                                                                                      | TMDB                                                                                    |
| MyDramaList-адаптер                  | Поиск по HTML `mydramalist.com/search?adv=titles&q=` + best-effort детали (Native Title, Content Rating для top-2); `base_url` из манифеста, без ключа; работает через `split.Proxied()`                                                                                                                                                                                                                              | TTL каталога; ключ не нужен                                                             |
| Shikimori                            | Аниме/дорамы (API `https://shikimori.io/api`)                                                                                                                                                                                                                                                                                                                                                                         | —                                                                                       |
| Jikan (MyAnimeList v4)               | Key-free аниме/дорамы: `GET https://api.jikan.moe/v4/anime?q=&limit=&sfw=true`; русское название из `titles`                                                                                                                                                                                                                                                                                                          | без ключа; HTTP 429 возвращается ошибкой                                                |
| TVMaze                               | Key-free сериалы: `GET https://api.tvmaze.com/search/shows?q=` (название, год, постер, IMDB id)                                                                                                                                                                                                                                                                                                                       | без ключа; сеть с машины разработки блокируется без VPN/прокси                          |
| iTunes fallback                      | Публичный iTunes Search API (фильмы/сериалы), без ключа                                                                                                                                                                                                                                                                                                                                                               | fallback, если API доступен                                                             |
| `tmdb_kids`                          | Отдельный провайдер категории `kids`: поиск `/search/multi` + сертификации `/movie/{id}/release_dates` и `/tv/{id}/content_ratings`; полка «Детям» из discover movie/tv; fail-closed только US/RU и медиа-специфичные рейтинги (`G/PG` для фильмов, `TV-Y/TV-Y7/TV-G` для ТВ, `0+/6+` для РФ), жанры из `genres_include`                                                                                              | TMDB; allowlist из манифеста                                                            |
| `curated_ai_catalog`                 | RSS/Atom/JSON-фиды + oEmbed-обогащение (шаблон `oembed_url` из манифеста или generic discovery `<link rel="alternate" type="application/json+oembed">`), теги моделей                                                                                                                                                                                                                                                 | фиды манифеста                                                                          |
| `media_feeds`                        | RSS/Atom/JSON-фиды для категорий `concerts`/`clips` (`media_feeds.concerts/clips`), oEmbed, нормализация в `MediaCard` с `source_url`                                                                                                                                                                                                                                                                                 | фиды манифеста                                                                          |
| Dailymotion (concerts/clips)         | Key-free Data API `https://api.dailymotion.com/videos?search=&fields=...` (`metadata_providers.concerts/clips`, `type: dailymotion`, `player_base_url: https://www.dailymotion.com`); карточки `dailymotion:<id>` с `source_url`; балансер `dailymotion` резолвит HLS/MP4 через `{player_base_url}/player/metadata/video/{id}` по `media_id`/`source_url`                                                             | без ключа; поиск проверен живьём (LIVE), metadata плеера с машины разработки недоступен |
| YTS                                  | Key-free фильмы и детская анимация: `GET https://movies-api.accel.li/api/v2/list_movies.json?query_term=&limit=&page=` (`movies_and_series.yts`, `kids.yts_kids` с `genre: animation`), `mpa_rating` → `AgeRating` (fail-closed по `certifications_allowlist`), `imdb_code` → `IMDBID`, `rating` → `rating/rating_source=yts`; торрент-балансер `yts` строит magnet из `torrents[].hash` (`seeds/quality/size_bytes`) | без ключа; API проверен LIVE; домены только из манифеста                                |
| AniLibria                            | Key-free аниме: `https://anilibria.top/api/v1/app/search/releases?query=`, каталог `/api/v1/anime/catalog/releases`, детали `/api/v1/anime/releases/{id-or-alias}`; `age_rating.label` → `AgeRating` (fail-closed), `is_adult` → `18+`, `is_blocked_by_geo` исключается; HLS-балансер `anilibria` выбирает `episodes[].hls_480/720/1080` по `episode` или top-level HLS фильма                                        | без ключа; API/HLS проверены LIVE; `hls_1080` может быть `null`                         |
| Kitsu                                | Key-free аниме/дорамы и детский каталог: `https://kitsu.io/api/edge/anime?filter[text]=&page[limit]=`; для `kids`/`kitsu_kids` — `filter[categories]=kids` (`include=categories` убран), `ageRating` fail-closed по allowlist, `averageRating/10` → `rating/rating_source=kitsu`                                                                                                                                      | без ключа; API проверен LIVE                                                            |
| AniList                              | Key-free аниме fallback: GraphQL `POST https://graphql.anilist.co` (`Page.media(type: ANIME, isAdult: false, search: ...)`), `averageScore/10` → `rating/rating_source=anilist`, `siteUrl` → `source_url`; карточки `isAdult` отбрасываются                                                                                                                                                                           | без ключа; GraphQL проверен LIVE                                                        |
| Internet Archive (`internetarchive`) | Крупный источник классики/public domain: `advancedsearch.php` по коллекциям `feature_films` (30 775), `moviesandfilms` (114 709), `animationandcartoons` (16 698); карточки `ia:<identifier>` (`poster=/services/img/...`, `source_url=/details/...`); балансер `internetarchive` берёт `/metadata/{id}` и отдаёт прямые MP4 `/download/{id}/{file}` (`source_type=mp4`)                                              | без ключа; API проверен LIVE                                                            |

Требования:

- Кросс-референсная таблица `imdb_id ↔ tmdb_id ↔ kp_id` в SQLite-кэше хаба (`xref_links`, транзитивное слияние при
  `UpsertXRef`, сохраняется между перезапусками); в `finalize` карточки обогащаются ID из таблицы (2 прохода) и
  дедуплицируются по ним, затем по `title + year + media_type`.
- Дедупликация результатов поиска по кросс-идентификаторам (затем по `title + year`).
- Ответы провайдеров нормализуются в `MediaCard` (см. `openapi.yaml`; добавлено опциональное `source_url` для фидов).
- Внешние API-эндпоинты не выдумывать: конкретные пути сверять с официальной документацией (Context7 / websearch) в
  момент реализации и фиксировать в коде/тестах.
- **Горячая смена манифеста:** `manifest.Loader.Subscribe` уведомляет после успешного `RefreshRemote`/`Refresh` (ошибка
  не вызывает callback); `cmd/hub/main.go` пересобирает метаданные-провайдеры (`catalog.Service.SetProviders`), балансеры
  (`streams.Resolver.SetBalancers`), Vault tube-адаптеры (`vault.Service.SetAdapters`, только id из
  `adult_vault_sources.http_adapters`) и строгие allowlist'ы (`SetKidsAllowlist`, `SetIsolatedIndexers`,
  `SetExcludedTrackers`) без рестарта Hub; namespace персистентного SQLite-кэша (`manifest_version + hash`) меняется при
  каждом обновлении манифеста, поэтому устаревшие записи не отдаются после рестарта/перечитывания.
- **Vault-изоляция:** общий `streams.Resolver` исключает трекеры с `isolated_vault: true` и `adult_vault_sources.
torrent_indexers` из выдачи и кэша; `category=adult` в `/streams/resolve` запрещена; Vault-ошибки санитизируются без
  URL/поисковой строки; `/api/v1/vault/*` требует одновременно `Bearer` и `X-Vault-Token` (AND в openapi).
- **Валидация входа:** `/streams/resolve` ограничивает длины `title/original_title/imdb_id/media_id/source_url`,
  проверяет `source_url` только как `http(s)` без userinfo, `category` из `KnownCategories` (без `adult`), `year`,
  `season/episode`, `profile_type`; JSON-тело запросов `/streams/resolve` и `/torrents/stream` ограничено 64 КиБ (413);
  Dailymotion/AniLibria/YTS извлекают только строгие id (`[A-Za-z0-9_-]{1,32}`/числа);
  URL-поля карточек (`poster_url`, `source_url`, `embed_url`) проходят проверку схемы `http(s)`; домены новых
  провайдеров берутся только из `base_url`/`player_base_url` манифеста; `manifest.Validate` требует абсолютный `http(s)`
  URL, `certifications_allowlist` для всех включённых kids-провайдеров и запрещает сертификации детей вне белого списка
  ТЗ.
- **Балансеры и circuit breaker:** `streams.ApplicableBalancer` (`AppliesTo`) пропускает неприменимые запросы (YTS —
  только фильмы; AniLibria/Dailymotion — только при наличии id/URL); пустая выдача не считается ошибкой источника; YTS
  фильтрует по `year` и `imdb_id`; ключи health-трекера разведены (`catalog:*` для метаданных, `balancer:*` для
  балансеров, id поисковиков без изменений), поэтому сбой балансера не отключает одноимённый metadata-провайдер.
- **Кэш и hot reload:** сеттеры `catalog.Service` и `streams.Resolver` меняют конфиг, версию и in-memory кэш под одной
  блокировкой; `SetExcludedTrackers` инкрементит генерацию ключа (persistent SQLite больше не отдаёт старые adult-записи);
  hot reload применяет runtime-настройки раньше публикации провайдеров/балансеров, обновляет IPTV
  (`iptv.Service.SetSources`), Vault-адаптеры и Kids allowlist; `warmShelves` запускается после инициализации cache/runtime;
  `manifest.Loader` не уведомляет подписчиков при неизменившемся манифесте (remote/local).
- **TMDB kids:** Home дополнительно проверяет `genres_include` локально и рассматривает до 20 кандидатов на медиа-тип
  (fail-closed по сертификатам).
- **oEmbed (M1.4):** `internal/ai/oembed.go` — шаблон с `{url}` (URL-escape) или generic discovery; лимит ответа 1 МиБ,
  параллельность 8, ошибки/таймауты не ломают фид; существующие `Title`/`ThumbnailURL` не перезаписываются. SSRF-защита:
  `ValidateOEmbedTarget` отклоняет loopback/private/link-local/локальные имена и DNS-ответы в приватные IP, проверяет
  каждый redirect (до 5); `AllowPrivateHosts` включается только в httptest.

## 6. Парсер релиз-неймов (M2)

Вход: название раздачи/файла (RU/EN), метаданные раздачи (размер, сиды, magnet). Выход: структурированные поля
`StreamOption` + сезон/эпизод.

| Поле           | Что извлекается                                        | Примеры маркеров                                                                                 |
| -------------- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------ |
| `quality`      | `4K_DV`, `4K_HDR`, `4K`, `1080p`, `720p`, `SD`, `Auto` | `2160p`, `4K`, `UHD`, `Dolby Vision`, `DV`, `HDR10`, `HDR`, `1080p`, `720p`, `WEB-DL`, `BDRemux` |
| Кодек          | (внутреннее поле/тег)                                  | `HEVC`, `H.265`, `AVC`, `H.264`, `AV1`, `x265`, `x264`                                           |
| `voice_studio` | Студия озвучки/дубляжа/фандаба                         | `Дубляж`, `LostFilm`, `HDrezka`, `AniLibria`, `AniDUB`, `TVShows`, `Кубик в Кубе`, `Sony Sci-Fi` |
| `has_ru_subs`  | Наличие русских субтитров                              | `Rus Sub`, `Rus Eng Sub`, `RU Sub`, `Субтитры`                                                   |
| Сезон/эпизод   | `S01E02`, `Сезон 1`, `Серии 1-12`, `Ep. 5`             | —                                                                                                |
| `size_bytes`   | Размер раздачи/файла                                   | —                                                                                                |
| `magnet_uri`   | Magnet-ссылка                                          | —                                                                                                |

Требования: таблица регулярных выражений с unit-тестами на реальных примерах (RU/EN, сезоны/паки, 4K DV/HDR, ремуксы);
не путать `DV` с частью слова; устойчивость к `[ ]`, `( )`, точкам и подчёркиваниям.

## 7. Интеграция с TorrServer (M2)

- `TORRSERVER_URL=http://torrserver:8090` (внутренняя сеть Docker; `TS_HTTPAUTH=0` — без авторизации в локальном
  контуре, порт 8090 не публиковать наружу без необходимости).
- Hub вызывает API TorrServer для: добавления magnet/торрента, получения списка файлов, выбора файла (`file_index`),
  получения прямого HTTP-URL последовательного потока, статистики (скорость, сиды, буфер) и остановки/очистки
  (`StopStream`).
- Актуальный TorrServer (MatriX.153, образ `ghcr.io/yourok/torrserver:latest`) использует **POST `/torrents`** с JSON-действиями:
  `{"action":"list"}`, `{"action":"add","link":...,"title":...,"save_to_db":false}`, `{"action":"drop","hash":...}`;
  список содержит `stat` (число), `stat_string`, `connected_seeders`, `total_peers`, `download_speed`, `upload_speed`,
  `file_stats[{id,path,length}]` (id файлов с 1). Поток — `/stream?link=<hash>&index=<file_id>&play`; `preload` — тот же URL
  без `play`. Hub поддерживает оба протокола: сначала MatriX (`POST /torrents`), при 404/405 — старые
  `/torrent/add`, `GET /torrents`, `/torrent/remove`. При `file_index = 0` Hub автоматически выбирает самый крупный
  видеофайл из `file_stats` (например, id 2 для mp4 вместо субтитров/постера).
- Остановка (`StopStream`) удаляет торрент из TorrServer (`action=drop` / `/torrent/remove`), освобождая RAM-буфер.
- Проверено живой интеграцией с нативным `TorrServer-windows-amd64.exe` MatriX.153 (Docker на машине разработки
  отсутствует; см. `PROGRESS.md`): add → list → stream URL HTTP 200 → drop.
- Профили RAM (`tv` 64–128 МБ, `mobile` 96–128 МБ, `desktop` 512 МБ) применяются Hub'ом при регистрации потока;
  клиент передаёт `device_class`.

## 8. HTTP-адаптеры балансеров (M2)

Актуальные эндпоинты и форматы (сверено с живыми ответами и текущими `lampac-nextgen`/`alpac_source`):

| Адаптер           | Приоритет | Что делает и какие запросы использует                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| ----------------- | --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `kodik`           | 1         | `GET {base_url}/search?token=&with_episodes=true&title=/imdb_id=` → iframe плеера → `app.player_single.<hash>.js` → `POST {player_host}/ftor`; декодирование rot18+base64, выбор серии/озвучки; строгая фильтрация результатов по точному совпадению `title`/`original_title`/`title_orig` (чужие тайтлы не воспроизводятся — при отсутствии совпадения ошибка); живьём проверено                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `rezka_adapter`   | 2         | `GET /engine/ajax/search.php?q=` (live-search, без Anubis/HTML-лимитов; fallback `GET /search/`) → карточка `/{id}-slug.html` → `POST /ajax/get_cdn_series/` (`action=get_movie`/`get_stream`), base64-декодирование с мусорными маркерами (`#` + APK-алгоритм 21 символов), авто-перебор `mirrors` при 403/429/5xx/сетевой ошибке. Anubis v1.27.0: решение PoW `fast` (`sha256(randomData+nonce)`, ведущие нули) + `pass-challenge` с cookie-jar. Гео/антибот Rezka: `ctrl_token_id` содержит `geo`; при не-CIS geo `get_cdn_series` отдаёт `url:false`, а RU-IP после Anubis получает `301` на login-портал `hdrezka.sb` (нужен RU/CIS-прокси без VPN-флага либо cookie аккаунта). Для SNI-блокировки у провайдера — опциональный `REZKA_SNI_FRONTING` (decoy-SNI, Host исходного домена, проверка сертификата по реальному хосту). На автономном Android-Hub (2026-12-30) live-проверка через DoH отдавала 5 потоков (1080p/720p/SD). Новый формат `hdrezka.me` (2027-01-02): `streams` в player-config — открытый текст `[label]url or url,...` (метка премиум-качества завёрнута в `<span class="pjs-prem-quality">1080p Ultra<img></span>`, первый URL — HLS `<mp4>:hls:manifest.m3u8`, второй — прогрессивный `.mp4`; в `play_url` идёт `.mp4`, остальные — в `fallback_urls`, метка Ultra даёт slug `1080p-ultra` в `source_id`); `sof.tv.initCDNMoviesEvents/initCDNSeriesEvents` теперь содержат доп. флаг `is_fullmode` перед JSON — `parseRezkaInitCall` находит JSON по балансу скобок, берёт `translator_id` по умолчанию из аргумента №2, а `season`/`episode` сериала — из аргументов №3–4 (фолбэк, если в разметке нет `data-season_id/data-episode_id`); при сбое/пустом ответе AJAX-эндпоинта потоки берутся из `streams`/`url` страницы (только для озвучки по умолчанию — страница рендерится под неё), `subtitle` оттуда же. `get_cdn_series` работает анонимно (favs из страницы, иначе случайный UUID); озвучки — якоря `a[data-translator_id]`, серии — `[data-season_id][data-episode_id]`. Live 2027-01-02 с RU-IP (92.37.142.8) через SNI-фронтинг на `hdrezka.me`: `POST /ajax/get_cdn_series/` (`get_movie` 981, translator 56) → `success:true`, потоки для RU-IP; CDN `stream.voidboost.one` → `302` → `tornado.stream.voidboost.one` → `Range` `206` `video/mp4` (HLS `200` `#EXTM3U`). Ограничения сети: с RU-IP HTML-страницы всех зеркал (и `rezka.ag` после Anubis) отвечают `301` на login-портал `hdrezka.sb` (озвучки/серии без аккаунта недоступны), а с датацентр-VPN (DE/NL/PL) страница открывается, но CDN отдаёт `404` на выданные токены; `hdrzk.org` с APK-заголовками из РФ отдаёт главную/списки/поиск `200`, но страницы тайтлов — `403`. |
| `collaps_adapter` | 3         | `GET {base_url}/list?token=&name=` → `iframe_url` (приоритет manifest `embed_host`/`embed/movie/{id}`) → разбор `makePlayer({...})`/`seasons: [...]`; `hls`/`dash`, озвучки, субтитры; запросы идут с полным набором браузерных заголовков (`Referer`, `Origin`, `sec-ch-ua`, `Accept-Language`, `sec-fetch-*`), поток получает `StreamOption.headers`. С RU-IP напрямую embed отдаёт HTTP 422 — нужен прокси/VPN (`PARSER_PROXY_URL` или встроенный VPN); через DE-выход локального SOCKS5 работает 200                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `alloha_adapter`  | 4         | `GET {base_url}/movies/name/list?name=` / `/movies/search?imdb=` с `Authorization: Bearer` → iframe перевода (`translations[].iframe`) → `GET` embed-страницы (браузерные заголовки) → разбор `<meta name="viewporti">` challenge (три обратимые перестановки `gE`/`gg`/`gz`, портированы в `alloha_borth.go`) и параметров (`token`, `refToken`, `loadId`, numeric id) → `POST {origin}/bnsi/movies/{id}` с `Borth: <64 нуля>\|<payload>` и браузерными `sec-ch-ua`/`sec-fetch-*`; ответ `hlsSource[].quality` (эталоны качества и `tracks`). Один rich-ответ содержит все озвучки; при однотрековом ответе опрашивается следующий перевод (до 3), выбор перевода — приоритет «Дубл./многоголос.», на дорожку берутся 2 лучших качества, лимит опций 40. Каждое качество может содержать несколько зеркал через `or`: первое становится `play_url`, остальные — `fallback_urls`. Ответы кэшируются адаптером 5 минут (ключ title/original/imdb/preferred/year/season/episode). `StreamOption.headers` = `Origin`/`Referer` (origin iframe)/браузерный `User-Agent`/`Accept`/`Accept-Language` — CDN без `Origin` отдаёт 403. Сериалы используют numeric id выбранной серии из embed-страницы                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |

**Rezka: бесплатный путь через community-прокси (манифест 1.5.3).** Прямой путь `rezka_adapter` упирается в
HDrezka Premium (бесплатный аккаунт получает превью-фрагмент ~60 с или редирект на `/premium/`). Манифест
объявляет `worker_base_url` = `https://rezka.metrpiva.com` (AhueRezka, Cloudflare Worker поверх HDrezka по
Kinopoisk id), `worker_kp_base_url` = `https://kp.metrpiva.com` (поиск `GET /search?q=` → `{films:[{filmId,
nameRu,nameEn,year}]}`), `worker_referer` = `https://metrpiva.com/` (+ опциональные `worker_mirrors`/
`worker_kp_mirrors`). Адаптер сначала идёт в прокси: `GET /info?id={kp}` (`translators`, `defaultTranslator`,
`hasSeasons`) → для фильма `GET /movie-stream?id={kp}&translator_id={t}`, для сериала
`GET /episodes?id={kp}&translator_id={t}` (`seasons`, `episodes:{"1":[{id,title}]}`) →
`GET /episode-stream?id={kp}&translator_id={t}&s=&e=`. Без заголовка `Referer: https://metrpiva.com/` Cloudflare
отдаёт HTML-челлендж (403), поэтому `Accept: application/json` + `Referer` + браузерный `User-Agent` шлются
всегда. `kp_id` берётся из запроса (`ResolveRequest.kp_id`), иначе ищется через `worker_kp_base_url`.
Строка `stream` разбирается существующим `parseRezkaLinks`; премиум-метки (`1080p Ultra`, `2K`, `4K`) отбрасываются
(в бесплатном прокси это превью-заглушка), остаются реальные 360p/480p/720p/1080p; `play_url` — HLS-вариант
`<mp4>:hls:manifest.m3u8` (прогрессивный `.mp4` на CDN прокси отвечает 404), остальные URL — в `fallback_urls`,
`source_id` содержит `:worker:<kp>:<translator>:<quality>[:s<season>:e<episode>]`. Ошибки прокси JSON `{code,error}`
(`FILM_INFO_FETCH_FAIL`, `INVALID_PARAMS`, `STREAM_FETCH_FAIL`, `SEASONS_EPISODES_FETCH_FAIL`) отдают понятный текст;
`ErrNoMatch` — когда не найден KP id/озвучки/серии. При ошибке прокси (не таймауте) остаётся прямой путь сайта с
его `ErrNoMatch` про Premium. Ответы прокси кэшируются в адаптере: `/info`, `/episodes`, `/search` — 30 мин,
`/movie-stream`/`/episode-stream` — 5 мин, готовые опции — 10 мин, с singleflight на цепочку. Цепочка прокси занимает
5–8 с (медленнее общего дедлайна 4.5 с), поэтому она выполняется в фоне с собственным таймаутом 25 с: Resolver
возвращает частичный результат с `X-Omni-Partial: 1`, а повторный запрос (клиент делает top-up через ~2.5 с)
получает уже прогретый Rezka из кэша и вливает его опции в список (см. `docs/02_ARCHITECTURE.md`). Живая проверка
2027-01-02: `TestLiveRezkaWorker` (Матрица/Игра престолов сезон 1 серия 1 — 4 опции, 1080p HLS) и сквозной
`POST /streams/resolve` через локальный Hub (первый ответ 4.5 с `X-Omni-Partial: 1` без Rezka, top-up через 3 с —
54 опции, из них 4 Rezka: 1080p/720p/SD×2). Ограничение CDN: токены `stream.voidboost.one` привязаны к IP
запросившего — ссылки, выданные прокси по запросу Hub, воспроизводятся только с того же IP (встроенный Hub на
телефоне/ТВ — тот же IP устройства; Hub за датацентр-VPN/в Docker на сервере получит 404 на CDN). HLS/MP4
проверено с телефона (RU residential IP): `302 → 200 application/vnd.apple.mpegurl`, `#EXTM3U` 66 КБ.

Общие правила:

- Все запросы парсинга/метаданных — через прокси-контур (`split.Proxied()`); клиент получает прямой URL потока.
- `REZKA_SNI_FRONTING=<decoy-sni>` (например `www.google.com`) переключает `rezka_adapter` на прямой SNI-фронтинг в обход
  SNI-блокировки провайдера: TLS-SNI = decoy, Host = домен из манифеста, сертификат проверяется по реальному хосту
  (`transport.NewSNIFrontedClient`; `hdrezka.me` отдаёт валидный сертификат `CN=hdrezka.me` при decoy-SNI и пускает
  AJAX-эндпоинты из РФ, но HTML-страницы для RU-IP отвечают `301` на login-портал `hdrezka.sb`); при пустом значении
  используется обычный `PARSER_PROXY_URL`/direct.
- Ответы нормализуются в `StreamOption` (`source_type: hls|mp4|dash`, `voice_studio`, `has_ru_subs`, `quality` из enum
  `4K/1080p/720p/SD/Auto`, `headers` — обязательные для CDN HTTP-заголовки, `fallback_urls` — зеркала потока);
  контракт `openapi.yaml` расширен значением `dash` для DASH-потоков Collaps, полями `headers` и `fallback_urls`.
- Адаптеры Alloha/Kodik/Collaps/Rezka ограничены видео-категориями через `AppliesTo`: `cmd/hub` передаёт в каждый
  адаптер `SetCategories(manifest.categories)` (при отсутствии списка действуют встроенные значения по умолчанию);
  Resolver дедуплицирует `play_url` не-торрентных опций и отдаёт `StreamOption.headers`/`fallback_urls` клиенту
  (`media_kit` получает заголовки через `Media.httpHeaders`, зеркала перебираются при ошибке открытия). На выходе
  Resolver санитизирует `headers` (только `[A-Za-z0-9-]+`, без CRLF, не более 16 заголовков/1024 байт, запрещены
  `Authorization`/`Cookie`/`Proxy-Authorization`/hop-by-hop) и `fallback_urls` (только `http(s)`, дедуп, максимум 8).
- Ответы балансеров «ничего не найдено» возвращаются обёрнутыми в `streams.ErrNoMatch`: Resolver считает их успешным
  пустым ответом (health `ok`), а не сбоем — три несовпадения подряд больше не отправляют адаптер в 30-минутный
  cooldown.
- Embed-ссылки из ответов Alloha/Collaps валидируются `validateEmbedURL`: только `http(s)` без userinfo; при публичном
  `base_url` запрещены localhost/private/link-local IP и локальные имена (SSRF-защита), локальные `base_url`
  (dev/тесты) разрешают локальные embed-хосты. `Referer` embed-запроса Alloha вычисляется из `base_url` манифеста.
- Каждый адаптер изолирован интерфейсом `streams.Balancer` (и опциональным `RequestBalancer` с полным
  `ResolveRequest`: `title`, `original_title`, `imdb_id`, `year`, `season`, `episode`); ошибки/таймауты не ломают общий
  resolve (частичный результат — норма, все источники опрашиваются параллельно в одном errgroup с дедлайном 4.5 с).
- При недоступности/капче адаптер помечается деградировавшим; учитывается circuit breaker; пустой токен = адаптер не
  регистрируется с предупреждением в лог.
- Конкретные эндпоинты/зеркала — только из манифеста; никаких захардкоженных доменов в коде.

## 9. Каскадный failover и матрица переключения

| Ситуация                                  | Действие                                                                                            |
| ----------------------------------------- | --------------------------------------------------------------------------------------------------- |
| `seeders < 5`                             | Понизить приоритет торрента; предложить HTTP/HLS-балансеры                                          |
| Торрент-поток угас / скорость ниже порога | Плеер предлагает/переключает на другой `StreamOption` (HLS/MP4/другой торрент) без выхода из плеера |
| Провайдер: 3 ошибки подряд                | `cooldown` 30 минут; исключение из resolve                                                          |
| `POST /streams/resolve` превысил 4.5 с    | Вернуть то, что успело ответить; отметить таймаут в health/логах                                    |
| Все провайдеры категории недоступны       | Понятная ошибка на русском + `Retry`; без пустого экрана и зависания                                |
| Падение сотовой сети на Mobile            | Предложить переключение на HLS 1080p/720p (профиль Mobile)                                          |

## 10. IPTV-парсеры (M3)

- **M3U/M3U Plus:** парсинг `#EXTM3U`, `#EXTINF` (атрибуты `tvg-id`, `tvg-logo`, `group-title`), `#EXTVLCOPT`,
  `#KODIPROP` (для AceStream — не активировать по умолчанию), URL потоков HLS/UDP/TS.
- **Дедупликация:** ключ `tvg-id` (нормализованный) → иначе нормализованное имя канала; пул зеркал по приоритету
  плейлиста; failover по имени канала.
- **EPG XMLTV (gzip):** потоковый парсер (`compress/gzip` + XML decoder), сопоставление по `channel id` (из `tvg-id`),
  персистентный SQLite-кэш (`cache.Store`, ключ `iptv:epg:v1:<sha256(url)>`, TTL = TTL каналов) + in-memory канал-кэш;
  обновление по расписанию, устойчивость к большим файлам и битым записям; после рестарта Hub EPG берётся из SQLite
  без повторной загрузки.
- **Catch-up/Timeshift:** метаданные плейлиста (`catchup`, `catchup-days`, `catchup-source`, `timeshift`) парсятся в
  `Channel.catchup` (`enabled`, `type`, `days`, `source`, `timeshift_hours`), объединяются при дедупликации и
  отдаются в `GET /iptv/channels`; `catchup=disabled` отключает архив. Канал также содержит окно программы передач
  `programs` (2 часа назад … 12 часов вперёд, до 64 передач) для EPG-сетки клиента; шаблон архива поддерживает
  плейсхолдеры `{start}`/`{end}`/`{utc}`/`${start}`/`${end}` (epoch-секунды) и окно `catchup.days`.
- **Иконки каналов:** внешние архивы/URL из `tvg-logo`; кэширование на клиенте (вне Vault).

## 11. ИИ-сериалы, субтитры и RU-локализация (M3)

- **Фиды:** RSS (YouTube Channels/Playlists), JSON-фиды независимых хабов; oEmbed для метаданных; извлечение прямых
  HLS/DASH/MP4/WebM-потоков; теги генеративных моделей (`Sora`, `Runway`, `Kling`, `Veo`) → `ai_engine_tags`.
- **Отказоустойчивость и заглушки:** `REPLACE_WITH_*` (если появятся в локальном/удалённом манифесте) → фид
  пропускается без сетевых запросов с предупреждением в `/health`; в репозиторном манифесте заглушек нет.
- **Источник субтитров:** `subtitle_sources` манифеста, тип `stremio_addons` — OpenSubtitles v3
  (`https://opensubtitles-v3.strem.io`): `GET /subtitles/movie/{imdb}.json` и
  `/subtitles/series/{imdb}:{season}:{episode}.json` (LIVE: 240 субтитров на «Матрицу», 464 на S01E01 «Игры
  престолов», 4 русских); кандидаты ранжируются (ru → en → другие, UTF-8 приоритет), скачивание с лимитом 5 МБ и
  SSRF-проверкой. Любой совместимый Stremio-аддон подключается тем же `base_url`.
- **Перевод субтитров:** `backend/internal/subtitles` + `subtitles/bergamot` — открытый движок
  Bergamot/Marian NMT (WebAssembly) через `KSpaceer/gobergamot` и `wazero` (чистый Go, без CGO/Python). Встроенная
  модель en→ru (`models/enru`, `go:embed`, SHA-256 в тесте); внешние пары — `localization.translation.models`
  (URL+SHA-256). Опциональный **LLM-переводчик** `subtitles/llm` (OpenAI-совместимый `/chat/completions`) включается
  только при `localization.translation.engine="llm"` (`openai_compatible`) + `llm.enabled=true` + непустом
  `LLM_TRANSLATION_API_KEY`; `LLM_TRANSLATION_BASE_URL`/`model`/`timeout_ms`/`max_batch`/`max_retries` — из манифеста
  и env; ключ никогда не хранится в манифесте/логах; при сбое — `FallbackTranslator` на Bergamot
  (`fallback_to_bergamot`). SRT/VTT/ASS парсятся с сохранением таймингов/тегов/стилей; CP1251/CP1252 декодируются;
  перевод батчами, с кэшем и деградацией до оригинала.
- **Голос (voice-over):** `backend/internal/tts` — Piper TTS: актуальный внешний CLI **Piper 1.9.2** (GPL-3.0-or-later,
  релиз `piper-engine-1.9.2`: Windows zip / Linux tar.gz, HTTPS+SHA-256, безопасная распаковка, кэш
  `LOCALIZATION_DIR/piper-bin/external/<os>-<version>/`, `LD_LIBRARY_PATH` на Linux) + встроенный legacy-бинарник
  для офлайн-совместимости. Голоса: `ru-irinia-medium` (legacy архив) и новые HuggingFace `ru_RU-denis-medium`,
  `ru_RU-dmitri-medium`, `ru_RU-natasha-medium` (direct `model_url`+`config_url` с SHA-256, pinned-ревизия);
  `ParseWAV` читает PCM16/8 и IEEE float32 (Piper 1.9+). `BuildCueClips` параллельно синтезирует реплики
  (worker pool `limits.tts_workers`, глобальный лимитер процессов `limits.tts_concurrency` c singleflight установки),
  подгоняет длительность `length_scale`, обрезает перекрытия с fade, пишет отдельные `voice.cue.NNNNN.wav` без
  полного WAV; `voice.cues.json` (`oc-voice-cues-v1`) — манифест. `BuildVoiceTimeline` сохранён для совместимости.
- **API:** `GET /localization/config`, `GET /subtitles/search?imdb_id=|title=&season=&episode=`,
  `POST /subtitles/translate`, `POST /localization/jobs` (`mode: subtitles|voice|both`, `voice`, `speed`,
  `duration_seconds`, `subtitle_url|subtitle_text` или `imdb_id/title`), `GET /localization/jobs/{id}` (статус,
  прогресс, `result` с `voice_manifest_url`/`voice_manifest_format`/`voice_cues`), `GET /localization/files/{id}/{name}`
  (VTT/SRT/ASS, `voice.cues.json`, `voice.cue.NNNNN.wav`, виртуальный `voice.ru.wav` из клипов через `io.ReadSeeker`
  - `http.ServeContent` с Range/HEAD/206; legacy `voice.ru.wav` на диске тоже обслуживается). Джобы асинхронные
    (`max_jobs` — реальная параллельность job'ов, Close ждёт завершения горутин), прогресс/статус и артефакты
    сохраняются в `LOCALIZATION_DIR/jobs/<id>/`, `job.json` переживает рестарт; сервер отдаёт файлы только из
    allowlist результата и провалидированного манифеста.
- **Манифест:** `localization.{enabled,target_language,default_source_language,translation,tts,limits}`;
  валидация Go + Rust guard (URL, engine/llm, voices/binaries, модели, лимиты, запрет inline-секретов); hot reload
  пересобирает провайдеры/движки без дублирования retired-объектов.
- **Клиент (Flutter):** настройки Hub URL + токен (токен в `flutter_secure_storage`), экран «RU-локализация»
  (поиск субтитров, выбор режима/голоса/скорости, запуск job, прогресс, превью субтитров, ссылки на манифест/WAV),
  карточка в настройках. Плеер автоматически запускает RU-локализацию для потоков без русской озвучки/субтитров:
  WebVTT из SRT/ASS, cue-планировщик (`VoiceCueScheduler` + `VoiceClipLoader`) проигрывает клипы с предзагрузкой,
  ducking оригинала до 35 %, синхронизацией seek/pause/rate/дрейфа; Drift schema v3 кэширует манифест и клипы
  (файлы на IO, BLOB на Web); legacy WAV-путь сохранён. См. `docs/09_RU_LOCALIZATION.md`.
- **Ограничения:** Docker-рантайм Hub — `ubuntu:24.04` (glibc/libstdc++6 для внешнего Linux Piper 1.9.2); на
  Windows нужен MSVC 14 runtime (VC++ Redistributable). Внешний бинарник не встраивается в репозиторий, а
  скачивается из релиза `piper-engine-1.9.2` с SHA-256; исходники и COPYING приложены к релизу (GPLv3).

### 11.1. Маркеры интро и титров (M5.4)

- `intro_markers` в манифесте: `{enabled, provider: "theintrodb", base_url: "https://api.theintrodb.org/v2",
timeout_ms, cache_ttl_minutes}`. Hub проксирует `GET {base_url}/media?imdb_id|tmdb_id=&season=&episode=` через
  split-tunnel HTTP-транспорт (только метаданные, не видеопоток), валидирует параметры, кэширует ответ в общем
  SQLite `cache.Store` (`intro:v1:<provider>:<media>:s<season>e<episode>`, TTL из манифеста) и отдаёт
  `GET /api/v1/intro/markers` (Bearer) с сегментами `intro[]`/`credits[]` в миллисекундах (`end_ms: null` = до конца).
- Клиент запрашивает маркеры при открытии карточки и показывает кнопки «Пропустить интро» / «Пропустить титры»
  (в сериале — переход к следующей серии). Если провайдер не дал маркеров, используются главы MKV из mpv
  (`chapter-list`, заголовки Intro/Opening/Заставка и Credits/Outro/Титры) через `observeProperty`; на Web главы
  недоступны, работают только маркеры Hub.
- Ошибки/недоступность провайдера не блокируют воспроизведение: кнопки просто скрываются.

## 12. Vault 18+: источники и защита (M3)

- Только `adult_vault_sources.torrent_indexers` (`pornolab`, `sukebei_nyaa`) и `http_adapters`/`tube_adapters`
  (`eporner_tube`; адаптеры реализуют `vault.Adapter` и опрашиваются параллельно с изолированным Prowlarr-поиском).
- Все запросы Vault-каталога — через `/api/v1/vault/*` с валидным `X-Vault-Token`; токен выдаётся после разблокировки
  на клиенте (PIN/биометрия) и не логируется.
- Запрет записи постеров/превью на диск, запрет глобальной истории, отдельная БД клиента, очистка RAM-кэша при
  паузе/сворачивании. Клиент (`features/vault/*`): активация скрытым жестом (5 нажатий по заголовку в стандартном
  профиле), PIN профиля → `X-Vault-Token` (хранится только в `flutter_secure_storage`), каталог и постеры
  (`Image.memory`, без дискового кэша) живут в RAM, очищаются при сворачивании/закрытии/перед воспроизведением;
  Drift/SharedPreferences/PocketBase не затрагиваются (`LibraryRepository` отклоняет профиль `vault`).
- Vault-источники не участвуют в общих `/catalog/*`, `/streams/resolve`, `/health` (только факт статуса без деталей).

## 13. Открытые вопросы по источникам

1. **Q1** — период healthcheck (120 с vs 15 мин).
2. **Q3** — контракт и метаданные tube-адаптеров.
3. **Q4** — ✅ решено 2026-12-29: реальные AI-фиды (Curious Refuge, AISTLabs, курируемый JSON независимого AI-кино)
   и публичный резервный IPTV-плейлист `iptv_backup_general` (`categories/general.m3u`); guard `manifest` — 0 warning.
4. **Q5** — веса `Resolution_Weight`.
5. Точные API-контракты TorrServer, Prowlarr, JacRed, Kodik/Rezka/Collaps/Alloha и ТЗ-независимых провайдеров (TMDB,
   KP, Trakt, Shikimori) — проверить по документации при реализации, не выдумывать.
6. Необходимость авторизации `GET /api/v1/health` (решить на M0; по умолчанию — Bearer, как в `openapi.yaml`).

## 14. Метаданные карточек, «Похожее» и освобождение RAM TorrServer (2026-12-30)

- **`MediaCard.overview` / `MediaCard.genres`** (JSON `overview`, `genres`, `omitempty`): описания и жанры для
  детальной карточки. Заполняются в TMDB/TMDB Asia/TMDB Kids (`overview` + русские названия `genre_ids`),
  YTS (`synopsis`/`genres`), TVMaze (`summary` без HTML + `genres`), AniList (`description` без HTML + `genres`),
  Kitsu (`attributes.synopsis`), AniLibria (`description` + жанры), Internet Archive (`description` + `subject`).
  Неизвестные/пустые жанры отбрасываются, дубли удаляются, порядок стабилен; HTML очищается.
- **`GET /api/v1/catalog/similar`**: `profile_type` обязателен (`standard|kids`), опционально `category`,
  `exclude_id` (≤200), `media_type` (≤40), `genre` (≤60), `limit` 1–30 (default 12). `catalog.Service.Similar`
  собирает уникальные карточки из `Home` (дедуп по id и xref), исключает `exclude_id` и adult, для Kids повторно
  проверяет `AllowedForKids`; seed берётся из найденной карточки `exclude_id` либо из query; скоринг:
  `media_type +100`, `category +30`, общий жанр `+25` за каждый, близость года `max(0, 30-|Δyear|)`, тай-брейк
  рейтинг (rating → rating_tmdb → rating_kp) и название. Ответ `{items:[MediaCard], total:N}`.
- **`POST /api/v1/torrents/stop`**: тело `{hash}`; `streams.NormalizeTorrentHash` (trim/lowercase, regex
  `^[A-Za-z0-9]{8,64}$`) → `Streamer.Stop` → TorrServer MatriX `action=drop` (fallback legacy `/torrent/remove`).
  Ответ 200 `{stopped:true, hash}`, 400/413/502/503; клиент вызывает эндпоинт при смене источника и закрытии
  плеера, чтобы освобождать RAM-профиль (FR-TOR-03). Тесты: `catalog/similar_test.go`,
  `api/similar_test.go`, `api/torrents_stop_test.go`, `streams/stats_test.go`.

## 15. Надёжность источников, DoH и ранжирование (2026-12-30)

- **Причина «скудного каталога» и «пустого поиска» в РФ:** отравленный системный DNS (`api.themoviedb.org` и
  `image.tmdb.org → 127.0.0.1`) убирал TMDB-витрины/постеры; смешение провайдеров и алфавитная сортировка ставили
  клипы/концерты выше фильмов; дубли карточек `dailymotion:*` из клипов и концертов вызывали `Duplicate keys` во
  Flutter-списке результатов поиска (пустой экран / красный ErrorWidget в debug).
- **DoH (Go и Dart):** `transport.DoHDialer` в Hub (`SplitTunnel.New`/`NewSNIFrontedClient`) и `HttpOverrides.global` в
  клиенте (`core/doh_http_io.dart`) резолвят публичные домены через `1.1.1.1`/`8.8.8.8` JSON DoH с системным
  fast-path, проверкой публичности A-записей, кэшем (30–600 с по TTL, минимум 30) и singleflight. TMDB-витрины и
  постеры работают на эмуляторе с отравленным DNS.
- **TMDB:** `with_origin_country` передаётся через `|` (иначе 0 результатов); витрины запрашиваются параллельно;
  добавлены полки «Популярные фильмы/сериалы», «Лучшие фильмы/сериалы»; `catalog.Service.Home` коалесцируется
  `singleflight`; SQLite-кэш переведён на `synchronous=NORMAL`.
- **Поиск:** `catalog.Service.Search` ранжирует объединённые результаты (`rankSearchResults`): совпадение запроса с
  `title`/`original_title` (точное, по словам, по подстроке; нормализация `ё→е` и английских артиклей `the/a/an`),
  вес типа контента (movie/series/dorama/anime/kids/ai_series выше clip/concert), бонусы за TMDB ID, IMDB ID, постер,
  описание и рейтинг; тай-брейк — рейтинг и название. Дедупликация по `id`/`tmdb_id`/`kp_id`/`imdb_id` и по
  нормализованному `title`/`original_title` + год + тип; порядок карточек внутри витрин Home сохраняется
  провайдерский. Тесты: `TestSearchRanksMoviesAboveClipsAndKeepsHomeOrder`,
  `TestSearchDeduplicatesLocalizedAndOriginalTitleCards`, `TestSearchDeduplicatesSameCardIDAcrossProviders`.
- **Alloha:** переход на embed-flow (`iframe → viewporti/Borth → POST /bnsi/movies/{id}`), см. §8; живьём через Hub
  подтверждено 34 опции (14 озвучек × 4K/1080p) для «Матрицы»; HLS master/variant/segment требуют `Origin` и
  отдают 200 только с ним. В ответе качества бывают перечислены через `or` — первое зеркало идёт в `play_url`,
  остальные в `fallback_urls`. Ответы адаптера кэшируются 5 минут. При холодном старте (4.5 с дедлайн) Alloha может не
  успеть: Resolver кэширует частичный результат 30 с (а не 5 минут), повторный запрос добирает источник
  (`TestResolverCachesPartialResultBrieflyAfterBalancerTimeout`).
- **Kodik:** строгое совпадение названия/оригинального названия (чужие тайтлы не отдаются).
- **Collaps:** браузерные заголовки на всех шагах, приоритет manifest `embed_host`, `StreamOption.headers` для CDN;
  с RU-IP embed отдаёт 422 (нужен прокси/VPN).
- **Клиент:** `StreamOption.headers`/`fallback_urls` → `PlayableSource`; `PlayerController` передаёт заголовки в
  `media_kit`, при ошибке открытия перебирает зеркала `fallback_urls` с сохранением позиции, затем переключается на
  источник другого провайдера (приоритет «свежих» провайдеров), и только после этого — на оставшиеся опции; при
  недоступном TorrServer (`/api/v1/health`, `torrserver.status != ok`) онлайн-источники поднимаются выше торрентов;
  для Mobile/TV по умолчанию приоритет 1080p (4K ниже), на Desktop порядок не меняется. Результаты поиска
  отрисовываются ленивым `SliverGrid` с уникальными ключами `search-<id>-<index>`.
- **Live QA (эмулятор `lansync36`, x86_64, debug APK + встроенный Hub):** TMDB-витрины 12 полок, поиск «Matrix»
  ставит первым локализованный «Матрица» (1999, TMDB, русские жанры/описание, 8.3); карточка показывает онлайн-потоки
  выше торрентов (TorrServer отсутствует), по умолчанию 1080p; Alloha-поток 4K/1080p открылся в `media_kit`
  (таймкод шёл, `Origin` пробрасывается на HLS-субресурсы); при неудаче Alloha (CDN отдавал 403 после множества
  тестовых запросов с одного IP) плеер перебрал оба зеркала и автоматически переключился на Internet Archive,
  воспроизведение пошло (00:12 / 02:30, кадры на экране).
- **Доработка по ревью (2026-12-30):** `ErrNoMatch` (несовпадение — не сбой health); Alloha не кэширует неполный
  результат (ошибка/дедлайн на 2–3 переводе) и копирует опции глубоко с ограничением кэша 128 записями; `findItem`
  продолжает перебор названий при ошибке и валидирует IMDB-ответ по названию/году; SSRF-валидация embed-ссылок;
  `Referer` из `base_url`; категории `AppliesTo` из манифеста (`SetCategories` в `cmd/hub`); Kodik отбрасывает
  несовпадающий год (±1) и не-совпадения по названию; `rankSearchResults` умножает вес совпадения на 3 (совпадение
  доминирует над метабонусами); Resolver санитизирует `headers`/`fallback_urls`; частичный TTL 30 с применяется при
  любом дедлайне группы балансеров; `Home` singleflight отвязан от контекста первого вызывающего и не кэширует пустой
  каталог, если все провайдеры упали; Go DoH — singleflight с отвязкой контекста, ограниченный кэш, CGNAT/reserved;
  Dart DoH — LAN/локальные имена, системный fast-path, CGNAT/reserved, сохранение SecurityContext/badCertificateCallback;
  клиентский failover для авто-перехода на следующую серию (`_orderResolvedStreams`), `canPlay` учитывает
  `fallbackUrls`; openapi описывает `HealthResponse`/`ProviderHealth`.

## 16. HDVB, Rutube и ключи источников (2026-12-31)

- **Ключи/токены (в `.env`, GitHub Secrets и `--dart-define=OMNI_*` встроенного Hub):** `KP_API_KEY` (Kinopoisk API
  Unofficial, 200 LIVE), `TRAKT_CLIENT_ID` (Trakt API v2, 200 LIVE), `ALLOHA_TOKEN` (рабочий публичный токен,
  embed-flow Alloha: 14 опций / HLS 206 LIVE), `HDVB_TOKEN` (HDVB, 1080p/720p HLS LIVE), `ALLOHA_PUBLIC_IP`;
  `KP_API_KEY`, `TRAKT_CLIENT_ID`, `ALLOHA_SECRET_TOKEN`, `ALLOHA_PUBLIC_IP`, `REZKA_LOGIN`/`REZKA_PASSWORD`, `HDVB_TOKEN`
  прокидываются в `embeddedProviderEnvironment()` (`apps/client/lib/core/embedded_hub.dart`) и в CI (`android`/`windows`/`linux`).
  `ALLOHA_SECRET_TOKEN` не используется текущим embed-путём; `REZKA_COOKIE` — необязательный legacy-путь (вход
  выполняется по `REZKA_LOGIN`/`REZKA_PASSWORD`, а каталог/потоки Rezka резолвятся через community-прокси и worker;
  без аккаунта доступно только ~60-секундное Premium-превью).
- **HDVB (`hdvb_adapter`, priority 5, `https://apivb.com`, `HDVB_TOKEN`):** `GET /api/videos.json?token=&id_kp=`
  (поиск по названию/оригиналу или `id_kp` из xref) → `iframe_url` (SSRF-валидация `validateEmbedURL`) → HTML
  `p2aCon {href,key,file}` → `POST https://<playlist_host_prefix>.<href>/playlist/<file>.txt` с `Origin`/`Referer`
  origin iframe и `x-csrf-token: key` → `#EXTM3U`/ссылка m3u8 → `probeMasterPlaylist` (проверка `#EXTM3U`, выбор
  качества по `RESOLUTION`, редиректы валидируются). Для сериалов разбираются сезоны/серии и озвучки; `ErrNoMatch`
  для несовпадений; заголовки CDN (`Origin`/`Referer`/`User-Agent`/`Accept`) отдаются в `StreamOption.headers`.
  Особенность CDN: на `Range`-запрос m3u8 может вернуть `text/html`, поэтому live-проба не шлёт `Range` для манифестов
  и проверяет тело `#EXTM3U`. Тесты `hdvb_test.go`, live `TestLiveHDVB`.
- **Rutube (`rutube_adapter`, priority 6, `https://rutube.ru`, без ключа):** `GET /api/search/video/?query=&limit=20` →
  строгая фильтрация (`is_adult/hidden/deleted/locked/audio/paid/livestream/on_air`, категория «Фильмы»/«Сериалы»,
  минимальная длительность, маркеры трейлеров/обзоров/реакций, точное совпадение названия/оригинала и года,
  сезон/серия для сериалов) → `GET /api/play/options/<id>/?format=json` (`id` принимается как число или строка) →
  `video_balancer.default/m3u8` (+ `video_balancer_alt` как fallback) с `Referer`/`User-Agent`; `is_licensed=false`
  отбрасывается. Профиль `kids` отклоняется в `AppliesTo` (fail-closed), для `standard` возрастные рейтинги 12+/16+/18+
  допустимы (`is_adult` — отдельный признак). Тесты `rutube_test.go`, live `TestLiveRutube`.
- **Живые пробы 2026-12-31 (локальный Hub + parser-proxy):** `/catalog/home` standard — 12 витрин / 389 карточек;
  поиск «Матрица» — 28 результатов, первый `tmdb:603`; resolve «Матрица» — 44 опции (yts 3, alloha 34, rutube 3,
  internetarchive 2, hdvb 1, collaps 1), «Дюна» — 25; потоки: Alloha 206 `application/vnd.apple.mpegurl`,
  Rutube 200 HLS, HDVB валидный `#EXTM3U`, Kodik live 4 опции 200, Alloha live 14 опций 200.

## 17. Новые источники: OK.ru, PeerTube, Wikipedia/Wikidata и ротация Alloha (2026-12-31)

- **Манифест `1.2.0`:** новые поля `metadata_providers.*.wikidata_sparql_url`, `http_balancers.*.token_fallbacks_env`;
  валидация в `manifest.go` (URL/имя env, обязательные Wikipedia/Wikidata URL), ассет клиента синхронизирован
  (`SHA-256` совпадает).
- **OK.ru (`okru_adapter`, priority 7, `https://ok.ru`, категории `movies/series/concerts/clips`, без ключа):**
  поиск `GET /video/search?st.v.sq=` (hydrated HTML `video-card` или JSON `<video-search-result data-props>`);
  анонимная VK ID-заглушка обрабатывается cookie jar + POST `/dk?st.cmd=anonymVKIDAutologin...` + до 3 повторов;
  `GET /video/<id>` → `data-options` → `flashvars.metadata` → `hlsManifestUrl` и MP4 `videos[].url`; отбрасываются
  трейлеры/аудиокниги/внешние провайдеры, проверяются длительность (полный фильм vs клип), год ±1, сезон/серия;
  `ErrNoMatch`, kids fail-closed, SSRF/redirect-валидация, лимит 8 МБ; заголовки `Referer`/`User-Agent`/`Accept`
  отдаются клиенту. Подписанные CDN-ссылки содержат `srcIp` и живут ~24 ч — резолвить непосредственно перед
  воспроизведением (кэш адаптера короткий). Тесты `okru_test.go`, live `TestLiveOKRu` (20 опций, HLS 200).
- **PeerTube (`peertube_adapter`, priority 8, SepiaSearch `https://sepiasearch.org`, без ключа):** поиск
  `GET /api/v1/search/videos?search=&nsfw=false` → `GET <origin>/api/v1/videos/<uuid>` → HLS
  (`streamingPlaylists[].playlistUrl`) и MP4 (`files[].fileUrl`) с выбором качества; NSFW/live отсекаются,
  проверяются название/год/длительность, SSRF на origin и редиректы, kids fail-closed, `ErrNoMatch`. Teсты
  `peertube_test.go`, live `TestLivePeerTube` (HLS 200).
- **Wikipedia/Wikidata (`wikipedia_wikidata`, priority 8, `https://ru.wikipedia.org` + SPARQL
  `https://query.wikidata.org/sparql`, язык ru, только `movies/series`, в kids не отдаётся):** поиск/извлечения
  Wikipedia + `pageimages`, Wikidata SPARQL (P31/P345/P4947/P4983/P2603/P577/P136) → `Title/OriginalTitle/Year/
Overview/Genres/IMDb/TMDB/KP/PosterURL/SourceURL`, классификация film/series, отсечение не-фильмов; retry с
  backoff на `cirrussearch-too-busy-error`; декларативный User-Agent. Тесты `wikipedia_test.go`, live
  `TestLiveWikipediaMetadata` («Матрица (1999)»: tmdb=603, kp=301, постер, описание).
- **Alloha — ротация токенов:** env `ALLOHA_TOKEN_FALLBACKS` (список через запятую, также
  `http_balancers.alloha_adapter.token_fallbacks_env`), `NewAllohaWithTokens`, перебор при 401/403/429/5xx/сетевой
  ошибке, успешный токен становится активным. Проброшено в `.env`, GitHub Secrets, `.github/workflows/build.yml`
  (`--dart-define=OMNI_ALLOHA_TOKEN_FALLBACKS`), embedded Hub (`embedded_hub.dart`) и `docker-compose.yml`.
  Live `TestLiveAllohaSearch`/`TestLiveAlloha`/`TestLiveAllohaFallbackToken` — PASS.
- **Проверено живьём (2026-12-31, direct из РФ):** OK.ru 20 options / HLS `vd374.okcdn.ru` 200; PeerTube 1 option /
  HLS `peertube.dngr.us` 200; Wikipedia/Wikidata PASS; Alloha 14 options / fallback PASS. Внешние блокеры: VK Video
  (login required), Piped/Invidious (бот-защита/нестабильные инстансы), Vimeo (CAPTCHA/401), OMDb (нужен ключ).

## 18. Восьмая волна: единый каталог источников, YouTube/VK/IVI, key-free торренты и встроенные движки (2026-12-31)

- **Манифест `1.3.0`:** новые поля `metadata_providers.*.{thumbnail_url_template,auth_url,client_id,instances}`,
  `http_balancers.*.{instances,front_sni,embed_hosts,app_headers_hosts,login_env,password_env}`,
  `torrent_providers.aggregators[].base_url`; валидация URL/шаблонов/плейсхолдеров/hostname/имён env в `manifest.go`
  и Rust guard; ассет клиента синхронизирован (`SHA-256` совпадает).
- **VK Video (`vkvideo_adapter` + metadata-провайдер `vkvideo`, без ключей):** анонимный токен
  `POST https://login.vk.ru/?act=get_anonym_token` (`app_id/client_id=6287487`, TTL 24 ч, кэш под мьютексом,
  обновление по `expires`/401/код 5/1116), поиск `POST /method/catalog.getVideoSearchWeb2?v=5.264`,
  точный resolve `video.get`; фильтры длительности/года/маркеров/сезона-серии; ссылки IP-привязаны (`srcIp`) и живут
  ~3 сут — адаптер не кэширует потоки; `ErrNoMatch`, kids fail-closed, SSRF/redirect-валидация. Карточки
  `vkvideo:<owner_id>_<video_id>`, точный resolve по `media_id`/`source_url`. Live: 4K/1080p MP4 206.
- **IVI (`ivi_adapter` + провайдер `ivi`, без ключей):** поиск `/mobileapi/search/v7/`, справочник жанров
  `/mobileapi/categories/v3/`; потоки только AVOD (`drm_only=false`, `content_paid_types` содержит `AVOD`),
  `POST https://api.ivi.ru/light/` (`da.content.get`), коды `4500/4506` → `ErrNoMatch`, MP4 до 720p, серии через
  `compilationinfo/v6` + `videofromcompilation/v5`; ссылки живут ~10 ч; kids fail-closed. Live: фильм и серия 720p
  MP4 206.
- **OK.ru / RuTube / PeerTube — metadata-провайдеры каталога** (`okru`, `rutube`, `peertube`): поиск и полки
  (своя полка + вклад в общую `all_sources` «Все источники»), карточки `okru:<id>`, `rutube:<id>`,
  `peertube:<host>:<uuid>`; в адаптерах — точный resolve по `media_id`/`source_url` (embed/play options/instance API)
  с fallback на поиск по названию. SepiaSearch из РФ: TLS 1.2, без keep-alive, страницы по 3 (до 4 страниц).
- **YouTube (`youtube` metadata-провайдер + `youtube_adapter`):**
  - поиск/метаданные — Piped API (`instances`: `api.piped.private.coffee`, `pipedapi.ducks.party`; failover +
    60-секундный cooldown); когда все Piped-инстансы недоступны/в cooldown, провайдер и балансер падают в
    InnerTube `POST <base_url>/youtubei/v1/search?prettyPrint=false` (WEB-клиент, `hl=ru`, `gl=RU`,
    `clientVersion 2.20261201.01.00`), карточки `youtube:<video_id>`, постер `i.ytimg.com/vi/<id>/hqdefault.jpg` и
    `source_url` по шаблонам манифеста;
  - потоки — InnerTube `POST https://www.youtube.com/youtubei/v1/player?prettyPrint=false` через
    `transport.NewSNIFrontedChainClient` (decoy-SNI `front_sni=www.google.com` из манифеста, проверка цепочки/срока/EKU
    сертификата против системных корней без hostname); клиенты `VISIONOS` → `ANDROID_VR` → `ANDROID` → `IOS`.
    `VISIONOS` (guest, Safari UA, `clientVersion 0.1`, `deviceModel RealityDevice14,1`, `visionOS 1.3.21O771`)
    требует гостевой `visitorData` из `POST /youtubei/v1/visitor_id` (WEB-контекст; кэш 6 ч, при HTTP 400 токен
    сбрасывается и запрос повторяется один раз с новым гостем) и отдаёт adaptive-форматы + `hlsManifestUrl` — HLS
    master-плейлист до 4K с отдельной аудиодорожкой (`#EXT-X-MEDIA TYPE=AUDIO`), качество опции берётся из
    максимального `height` adaptive-форматов; `ANDROID_VR/ANDROID/IOS` дают muxed MP4 (`formats`) и HLS-фолбэк;
    SABR/`LOGIN_REQUIRED`/`UNPLAYABLE` → `ErrNoMatch` (не сбой health); kids отклоняются;
  - **воспроизведение требует VPN:** с РФ `googlevideo` (GGC `92.50.230.x`) блокируется на TLS при любом SNI.
    В приложении с включённым встроенным VPN: Android — TUN маршрутизирует Hub и плеер; desktop — системный прокси
    sing-box пробрасывается в mpv (`http-proxy`) и Dart HTTP (`findProxy`) только для внешних URL (loopback/LAN —
    всегда `DIRECT`).
- **OMDb (`omdb`) и PoiskKino (`poiskkino`) — keyed metadata-провайдеры:** ключи только env
  (`OMDB_API_KEY`/`OMDB_API_KEY_FALLBACKS`, `POISKKINO_API_KEY`/`POISKKINO_API_KEY_FALLBACKS`), ротация по
  401/402/403/429/лимиту с sticky-успешным ключом, кэш 24 ч; OMDb форсирует HTTP/1.1 (нестабильность HTTP/2 из РФ) с
  сохранением DoH/прокси-диала; PoiskKino `https://api.poiskkino.dev/v1.4` (`X-API-KEY`); лимиты free-тарифов:
  OMDb 1000/сутки, PoiskKino ~200/сутки на ключ — запасные ключи обязательны.
- **Key-free торрент-агрегаторы (`knaben_public`, `apibay_public`):** `GET https://api.knaben.org/v2/search`
  (`q`, `sf=title`, `c=2000000,3000000,6000000`, `o=seeders`, `d=desc`, `s=20`; ответ `{hits:[...]}`; gzip;
  кириллица возвращает 0 — нормальный пустой результат) и `GET https://apibay.org/q.php?q=&cat=200` (100 записей,
  строковые поля, sentinel `id:"0"`, магнит из `info_hash`; gzip обязателен — Go транспорт сжимает автоматически).
  `buildSearchers` строит агрегаторы из манифеста (Prowlarr только при `PROWLARR_API_KEY`, JacRed при `JACRED_URL`,
  публичные через `split.Proxied()`), `Resolver.SetSearchers` обновляет их hot reload; standalone resolves 60
  торрент-опций за 1.7 с без Prowlarr/JacRed (live).
- **Collaps (`collaps_adapter`):** пул list-доменов `base_url` + `mirrors` (`apicollaps.cc`) с failover/кэшем,
  пул `embed_hosts` (6 живых хостов, `embed_host` сохранён), порядок кандидатов `iframe_url` → хосты×path/
  `/embed/movie/{id}` → `/embed/imdb/{digits}` → `/embed/kp/{kp_id}` (`kp_id` добавлен в `POST /streams/resolve` и
  openapi), 422/406/403/5xx — ошибка хоста (перебор, не `ErrNoMatch`), одинаковые UA/Origin/Referer/sec-ch/sec-fetch
  для embed и потока, качество из HLS master (`RESOLUTION=`). Live из РФ без прокси: 1 опция HLS 200.
- **Rezka (`rezka_adapter`):** `base_url = https://rezka.fi` + `mirrors = [rezka.ag, rezka-ua.tv, hdrezka.me]`
  (rezka.fi — зеркало, принимающее вход/аккаунт и отдающее страницу тайтла и AJAX); для `app_headers_hosts`
  (`hdrzk.org`) — APK-заголовки (`X-Hdrezka-Android-App: 1`, `...-Version: 2.2.5`, `X-Requested-With`, APK-cookies);
  логин `POST /ajax/login/` (`login_name`, `login_password`, `login_not_save=0`) через env
  `REZKA_LOGIN`/`REZKA_PASSWORD` (`login_env`/`password_env`), cookie-jar держит `dle_user_id`/`dle_password`,
  `ctrl_favs` из страницы (иначе случайный UUID), флаги озвучки `data-camrip/data-ads/data-director` уходят в
  `get_movie` (`is_camrip/is_ads/is_director`), классификация `login-портал`/`403 (105/403)`/`session-expired`/`405` с
  понятными русскими ошибками без утечки кредов. **Premium-ограничение сайта (2027-01-02):** бесплатный аккаунт
  получает на странице премиум-тайтла оверлей `#b-post__prem_holder` («Перейти на Premium»), а премиум-сериалы —
  редирект на `/premium/` (заголовок «HDrezka Premium»); `get_cdn_series` при этом отвечает `success:true` с
  одинаковым ~60-секундным превью (7 949 309 байт) на все качества. Адаптер распознаёт лок (`isRezkaPremiumLocked`)
  и возвращает `ErrNoMatch` с причиной «контент доступен только с подпиской HDrezka Premium» (health не страдает);
  для аккаунта с Premium лок не срабатывает и потоки отдаются как раньше. Повторяющиеся URL одного файла под
  разными метками качества (`[360p]…[1080p Ultra]`, `[2K]`, `[4K]`) сворачиваются в одну опцию с лучшей меткой.
  Live 2027-01-02 (VPN, аккаунт зарегистрирован): `POST /ajax/login/` → `success:true`, страница/сериал → лок
  Premium, `GET /ajax/get_cdn_series/` вручную → потоки, CDN — превью 60 с (см. `docs/10_BACKLOG.md`).
- **Dailymotion:** `player_base_url` → `https://cdndirector.dailymotion.com` (метаданные 200 из РФ); плеерный HLS из
  РФ по-прежнему 403 `E005` (гео-блок, воспроизведение при VPN).
- **TorrServer и PocketBase в автономной поставке:** Windows zip несёт `TorrServer-windows-amd64.exe` (MatriX.153,
  GPL-3.0, SHA-256 pinned) и `pocketbase.exe` (v0.40.6, MIT, SHA-256 pinned) + `pb_migrations` + `licenses/`;
  Android APK — `libtorrserver.so` для `arm64-v8a`/`armeabi-v7a`/`x86_64` в `jniLibs` (pinned SHA-256, `keepDebugSymbols`).
  Desktop launcher поднимает TorrServer на свободном loopback-порту (`--ip 127.0.0.1 --port <p> --path
<appSupport>/embedded_torrserver`, RAM `UseDisk=false`), передаёт `TORRSERVER_URL` в Hub, в фоне применяет
  `/settings` (`EnableBonjour=false`, `EnableLPD=false`, `UseDisk=false`, `TorrentsSavePath=""`) и останавливает
  `/shutdown`; PocketBase запускается на `127.0.0.1:8095` (если свободен; здоровый переиспользуется, занятый чужим —
  пропуск) с миграцией `omnicinema_sync` (owner-only правила, relation `user`). Android `EmbeddedHubBridge` запускает
  TorrServer из `nativeLibraryDir`, хранит port-файл и останавливает осиротевшие процессы. Live smoke: `/echo` →
  `MatriX.153`, `/settings` set→get подтверждён, `/shutdown`; PocketBase health/signup/sync-запись и изоляция
  пользователей — PASS.
- **Проверки (локально, 2026-12-31):** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS
  (47 пакетов); live: VK Video, IVI, YouTube (Piped search + InnerTube player + SAN decoy-сертификата), OK.ru/PeerTube/
  RuTube/VK-провайдеры, Knaben/Apibay (Resolver 60 опций), Collaps, Rezka hdrzk search, Dailymotion metadata — PASS.
  Flutter: `dart format` 0, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **354/354 PASS**.
  `node scripts/oc-guard.mjs all` 7/7, prettier/plugin-syntax PASS, манифест-ассет синхронен.
- **Hardening по ревью/аудиту:** общий `transport.SafeNetworkError` (OMDb-ключи и query не попадают в ошибки/логи/
  health), DoH-dialer fail-closed без raw-fallback (DNS-rebinding/PeerTube SSRF закрыт), SNI-фронт YouTube проверяет
  hostname decoy-сертификата (`www.google.com`), allowlist env-имён манифеста (Go + guard), `NewRedirectGuardedClient`
  у всех внешних провайдеров/балансеров/searcher'ов, SSRF-валидация HLS/DASH-ссылок Collaps и ссылок Rezka, Kids не
  опрашивает не-kids/UGC-провайдеров, лимит 16 КиБ для текстового перевода, токен Collaps только доверенным
  embed-хостам, `updateRule` PocketBase фиксирует `user`, compose слушает loopback и требует `HUB_API_TOKEN`,
  Android-sidecar применяет RAM-настройки TorrServer, клиентский DoH трактует IPv4-mapped IPv6 как локальные;
  `Home(category)` фильтрует items, категории RuTube/PeerTube синхронизированы с адаптерами, embedded Hub без
  JacRed-дефолта, Anubis Rezka ограничен по difficulty/ctx, ранний выход `resolveCandidates`, VK `client_id` из
  манифеста, hot reload обновляет health-список, VPN-краш синхронизирует прокси, Android-мост не блокирует main
  thread, desktop-сайдкары чистят осиротевшие pid/port (`sidecars.json`), экран «Лицензии».
- **Остаточные внешние ограничения:** YouTube/Dailymotion-воспроизведение без VPN; Rezka-потоки без аккаунта; Vimeo
  (CAPTCHA/401); VK ID-ссылки IP-bound; публичные OSS-ключи OMDb/PoiskKino/Trakt/KP/HDVB/Alloha имеют суточные лимиты
  и могут быть отозваны; Piped-инстансы нестабильны (failover); Invidious API из РФ недоступен (401/gandalf).

## Манифест 1.4.0 (2027-01-01): новые key-free источники, скробблинг, расписание и SyncPlay

- **Torrents-CSV (`torrents_csv_public`, type `torrents_csv`):** `GET https://torrents-csv.com/service/search?q=<q>&size=20`
  (200 JSON из РФ, RU-запросы работают) → `internal/torrents/torrentscsv.go`; `infohash` валидируется (40 hex),
  магнит собирается из hash+name, дедупликация, трекер `Torrents-CSV`, приоритет 5. Валидация типа добавлена в Go и
  Rust-guard (`TYPED_AGGREGATORS`).
- **OpenSubtitles legacy REST (`opensubtitles_rest`, приоритет 2):**
  `GET https://rest.opensubtitles.org/search/imdbid-{id}[/season-{s}/episode-{e}]/sublanguageid-rus,eng` (302 → 200 JSON;
  `SubDownloadLink` отдаёт gzip SRT, кодировка CP1251). `internal/subtitles/rest_provider.go` маппит поля в `Candidate`
  (ru-first сортировка), `DownloadSubtitle` автоматически распаковывает gzip с лимитом, `localization.SearchSubtitles`
  опрашивает всех провайдеров параллельно (partial tolerance, дедуп по URL и Source+ID).
- **IPTV/EPG:** добавлены `iptv_series` (457 каналов), `iptv_kids` (429), `iptv_classic` (86), `iptv_documentary` (236)
  из iptv-org; третий EPG-источник `https://www.teleguide.info/download/new3/xmltv.xml.gz`. `ParseM3U` проверен на
  5200 каналах (жёсткого лимита нет).
- **Каталог/расписание/люди/трейлеры (Hub):** `GET /api/v1/catalog/seasons` (TMDB `/tv/{id}/season/{n}` с ru→en
  добором, TVMaze `/shows/{id}?embed=episodes`, AniLibria episodes), `GET /catalog/videos` (TMDB `/videos`, YouTube,
  Trailer→official→ru, kids только official Trailer/Teaser), `GET /catalog/people` (TMDB `/search/person` и
  `/person/{id}/combined_credits`; kids fail-closed), `POST /catalog/schedule` (TVMaze расписание эпизодов в окне
  `[from−1д, from+days−1]` + TMDB `airing_today`/`on_the_air`; kids fail-closed). Все ответы кэшируются (TTL 5 мин,
  namespace манифеста), лимиты и русские ошибки 400/413/502/503, контракт — в `openapi.yaml`.
- **Скробблинг (`scrobbling` в манифесте):** `enabled`, `trakt_base_url`, `shikimori_base_url`, `timeout_ms`; токены —
  только env: `TRAKT_ACCESS_TOKEN` (+ `TRAKT_CLIENT_ID`), `SHIKIMORI_TOKEN` (+ `SHIKIMORI_REFRESH_TOKEN`,
  `SHIKIMORI_CLIENT_ID`, `SHIKIMORI_CLIENT_SECRET`, `SHIKIMORI_TOKEN_FILE`). `POST /api/v1/scrobble`
  (`start/pause/stop`) → Trakt `POST /scrobble/{action}` (409 duplicate и 422 ignored-progress — не ошибки) и Shikimori
  `POST /api/v2/user_rates` (status=1 watching, только episode+stop; `user_id` обязателен и при отсутствии в запросе
  определяется через `GET /api/users/whoami` по Bearer-токену и кэшируется); не настроенный провайдер →
  `skipped:not_configured` без сети; `GET /api/v1/scrobble/status` отдаёт только факт configured (без секретов).
  Kids/Vault не скробблятся (проверка на клиенте, профиль kids запрещён к отправке). Hot reload пересоздаёт сервис
  через `ScrobbleHolder`.
- **SyncPlay (`/api/v1/syncplay/rooms`):** in-memory комнаты (ID 6 символов без 0/O/1/I, host key 32 hex только в ответе
  создания, TTL 2 ч, idle-таймаут, до 16 участников, до 200 комнат, versioned state play/pause/seek/media/progress);
  эндпоинты create/get/state/join/leave/delete, 400/403/404/409, host key сравнивается constant-time и не попадает в
  комнатные ответы/логи. Контракт — в `openapi.yaml`.
- **Проверки:** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS (49 пакетов, включая новые
  `scrobble`, `syncplay`, `torrents`, `subtitles`, `catalog`, `api`); guard `manifest`/`openapi` PASS; манифест-ассет
  синхронен (SHA-256 совпадает). `TRAKT_ACCESS_TOKEN`/`SHIKIMORI_TOKEN` проброшены в `.env.example`, `docker-compose.yml`,
  embedded Hub (`--dart-define=OMNI_*`) и CI workflow.

## Манифест 1.5.0 (2027-01-01, волна 2): расширенный IPTV и аниме-расписание AniList

- **IPTV +5 плейлистов iptv-org** (live-пробы 2027-01-01 из РФ: все HTTP 200): `iptv_sports` (463 канала),
  `iptv_news` (1075), `iptv_music` (775), `iptv_entertainment` (905), `iptv_animation` (172), приоритеты 8–12.
  Вместе с прежними 7 плейлистами (`iptv_primary_ru`, movies 733, general 2907, series 459, kids 432, classic 86,
  documentary 237) манифест описывает ~8,2 тыс. строк плейлистов; слияние/дедупликация по имени и URL —
  в `internal/iptv` без изменений. Манифест-ассет синхронен, `manifest_version` = `1.5.0`. Live-смоук
  (`GET /api/v1/iptv/channels` с манифестом 1.5.0, холодный старт): **8036 уникальных каналов** за 25,8 с; топ-группы
  General 2811, News 991, Entertainment 831, Music 720, Movies 627, Sports 436.
- **AniList в расписании (`catalog.ScheduleProvider`):** `providers/anilist` реализует `ScheduleEpisodes`:
  - резолв шоу: `anilist:<id>` напрямую; для `title` — `Page.media(search, type: ANIME, isAdult: false)` (perPage 3)
    с выбором по году (точный год, затем `±1`/0, иначе пропуск); при `Year = 0` требуется совпадение нормализованного
    названия с `title`/`original_title`, чтобы нечёткий поиск не приклеил чужое аниме; adult исключается; одинаковые
    запросы (название+год) дедуплицируются, не более 12 title-поисков на один запрос расписания;
  - запрос эфиров: `Page { pageInfo { hasNextPage } airingSchedules(mediaId_in, airingAt_greater, airingAt_lesser,
sort: TIME) { airingAt episode media { id title { english romaji native } isAdult coverImage { large } } } }`,
    батчи по 50 id, до 10 страниц, `airingAt_lesser = windowEnd + 1` (граница исключающая) — окно
    `[from 00:00 UTC − 1 с, to 23:59:59 UTC]` включительно + защитная фильтрация по окну;
  - маппинг: `MediaID = anilist:<id>`, `Season = 0`, `Episode`, `Name = «Эпизод N»`, `Airdate`/`Airtime` в UTC,
    `Network = AniList`, `ImageURL` — постер; дедупликация и сортировка по `airingAt/ShowTitle/Episode/MediaID`;
  - ошибки GraphQL/HTTP — понятные русские сообщения, сеть — `transport.SafeNetworkError`, отмена контекста
    сохраняется. `POST /api/v1/catalog/schedule` агрегирует AniList вместе с TVMaze/TMDB (Kids fail-closed,
    кэш/лимиты прежние); описание обновлено в `openapi.yaml`.
  - Особенность API AniList (live): аргумента `Page(search:)` нет (`400 Unknown argument "search" on field "Page"`),
    поиск только через `Page.media(search: ...)`.
- **Проверки:** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS (49 пакетов),
  `go test -race ./...` PASS (локально MinGW GCC 16.2); guard `manifest`/`openapi` PASS; live-смоук AniList
  (`OMNICINEMA_LIVE_ANILIST=1`) — API доступен (200, в локальном окне дат эпизодов не было).

## Манифест 1.5.1 (2027-01-02): Shikimori OAuth, автообновление токена и скробблинг

- **Домен Shikimori:** `https://shikimori.one` отвечает 308 → `https://shiki-mori.com`; канонический API и OAuth —
  `https://shikimori.io` (гайд `https://shikimori.io/oauth`). В манифесте обновлены `shikimori_base_url` и
  `base_url` провайдера `shikimori` (`https://shikimori.io/api`), `manifest_version` = `1.5.1`.
- **OAuth и refresh (`internal/scrobble/shikimori_auth.go`):** access-токен Shikimori живёт `expires_in`
  (у выданного приложения — 86400 с), refresh-токен ротируется. При наличии `SHIKIMORI_REFRESH_TOKEN` +
  `SHIKIMORI_CLIENT_ID` (+ `SHIKIMORI_CLIENT_SECRET`) сервис сам обновляет пару через `POST /oauth/token`
  (`grant_type=refresh_token`): проактивно при истечении `expires_at` и один раз после 401/403, после чего
  повторяет запрос. Новый pair атомарно пишется в `SHIKIMORI_TOKEN_FILE` (по умолчанию `shikimori_token.json`
  рядом с `CACHE_DB_PATH`, вне git), переживает рестарт Hub/встроенного sidecar и имеет приоритет над
  build-time `SHIKIMORI_TOKEN`. Параллельные запросы не дублируют refresh (single-flight). Токены не логируются
  и не попадают в текст ошибок.
- **`user_id` для `user_rates`:** Shikimori API v2 требует `user_id` в теле `POST /api/v2/user_rates` (без него —
  422 `user_id, target_id, target_type required`, проверено live 2027-01-02); если клиент не прислал
  `shikimori_user_id`, Hub резолвит его через `GET /api/users/whoami` по Bearer-токену и кэширует.
- **Клиент:** карточки провайдера Shikimori (`shikimori:<id>` без IMDb/TMDB id) теперь проходят
  `_scrobbleEligible`; в embedded Hub проброшены `OMNI_SHIKIMORI_REFRESH_TOKEN`, `OMNI_SHIKIMORI_CLIENT_ID`,
  `OMNI_SHIKIMORI_CLIENT_SECRET` → env `SHIKIMORI_*` (CI-секреты `SHIKIMORI_TOKEN`, `SHIKIMORI_REFRESH_TOKEN`,
  `SHIKIMORI_CLIENT_ID`, `SHIKIMORI_CLIENT_SECRET`).
- **Rezka (`rezka_adapter`):** `base_url` манифеста → `https://hdrezka.me` (единственное зеркало без Anubis,
  отдающее полную страницу/новый API; `mirrors = [https://rezka.ag, https://rezka-ua.tv]`) — в 1.5.2 `base_url`
  заменён на `https://rezka.fi`, зеркала расширены (см. раздел «Манифест 1.5.2»). Поддержан новый формат
  `hdrezka.me`: `streams` открытым текстом (`[label]url or url,…`, премиум-метка
  `<span class="pjs-prem-quality">1080p Ultra<img></span>`, первый URL — HLS `<mp4>:hls:manifest.m3u8`, второй —
  прогрессивный `.mp4` → `play_url = .mp4`, остальные в `fallback_urls`, Ultra-метка даёт `:1080p-ultra` в
  `source_id`); `sof.tv.initCDNMoviesEvents/initCDNSeriesEvents` с доп. флагом `is_fullmode` перед JSON
  (`parseRezkaInitCall` находит JSON по балансу скобок, берёт переводчика по умолчанию из арг. №2 и серию/сезон из
  арг. №3–4, если в разметке нет `data-season_id/data-episode_id`); при сбое/пустом AJAX потоки берутся из
  page-config (`streams`/`url`) только для озвучки по умолчанию; `get_cdn_series` работает анонимно и без `favs`
  (случайный UUID), озвучки — `a[data-translator_id]`. Сетевые ограничения 2027-01-02: RU-IP → HTML-страницы всех
  зеркал `301 hdrezka.sb` (логин-портал), но AJAX через SNI-фронтинг отдаёт потоки, которые CDN реально играет с
  RU-IP (`302` → `tornado.stream.voidboost.one`, `206 video/mp4`, HLS `#EXTM3U`); датацентр-VPN (DE/NL/PL) → страница
  открывается, но CDN `404` на выданные токены; `hdrzk.org` с APK-заголовками из РФ — главная/списки/поиск `200`,
  страницы тайтлов `403`.
- **Live-проверка (2027-01-02, локальный Hub + реальный Shikimori):** `GET /api/v1/scrobble/status` →
  `shikimori.configured=true` (trakt не настроен); `POST /api/v1/scrobble` (shikimori, episode, stop,
  `shikimori_id` 16498, `shikimori_user_id` не передан) → `{"provider":"shikimori","sent":true}`; в
  `GET /api/v2/user_rates` появилась запись `status=watching, episodes=3` (user_id 1923246 определён через
  whoami), затем удалена. Сценарий «невалидный access + валидный refresh» → 401 → `POST /oauth/token` 200 →
  повторный `user_rates` 200 → токен-файл записан (access/refresh по 64 символа, `expires_at` = now + 86400 с),
  `whoami` с новым токеном 200.

## Манифест 1.5.2 (2027-01-02): Rezka с аккаунтом (Premium-лок) и YouTube через VISIONOS/InnerTube

- **Rezka — домен и аккаунт:** `base_url` `rezka_adapter` → `https://rezka.fi` (зеркало, принимающее вход и
  отдающее страницу тайтла/AJAX; `mirrors = [https://rezka.ag, https://rezka-ua.tv, https://hdrezka.me]`),
  `manifest_version` = `1.5.2`. Зарегистрирован аккаунт (логин/пароль — только `REZKA_LOGIN`/`REZKA_PASSWORD` в
  `.env`, GitHub Secrets и `--dart-define=OMNI_REZKA_*`, CI android/windows → embedded Hub). Вход
  `POST /ajax/login/` (`login_name/login_password/login_not_save=0`) через cookie-jar (`dle_user_id`,
  `dle_password`), повтор при портале/403/session-expired — проверено live (VPN, `https://rezka.fi`).
  `app_headers_hosts` (`hdrzk.org`) сохранён для APK-профиля и live-проверок, в текущие `base_url`/`mirrors` не
  входит (страницы тайтлов с APK-заголовками отвечают `403`).
- **Premium-ограничение сайта:** бесплатный аккаунт видит на премиум-тайтле оверлей `#b-post__prem_holder`
  («Перейти на Premium»), премиум-сериалы редиректят на `/premium/`; `get_cdn_series` (`action=get_movie`/
  `get_stream`) отвечает `success:true`, но `url` — одинаковый для всех тайтлов ~60-секундный фрагмент
  (7 949 309 байт; HLS-плейлист ≈ 11 сегментов). Адаптер распознаёт лок (`isRezkaPremiumLocked`) и возвращает
  `ErrNoMatch` с причиной «контент доступен только с подпиской HDrezka Premium» (health-трекер считает ответ
  успешным, резолвер переходит к другим балансерам). Лок — это видимый оверлей: маркер ищется только как значение
  атрибута `id`/`class` (одинарные/двойные кавычки, любой порядок атрибутов), из страницы вырезаются
  `<script>`/`<style>`/HTML-комментарии, а `display:none`/`visibility:hidden`/атрибут `hidden` (в т.ч. последним
  перед `>`) не считаются локом; редирект на `/premium/` ловится по `<title>HDrezka Premium…`.
  Тарифы — `/payments/` (от 25 €/6 мес.), бесплатного пробного периода нет. Для Premium-аккаунта код готов без
  изменений: лок не срабатывает, потоки отдаются.
- **Формат потоков и озвучки:** `streams` — открытый текст `[label]url or url,…`; один и тот же файл приходит под
  несколькими метками (`[360p]…[1080p Ultra]`, у части тайтлов `[2K]`/`[4K]`) — `parseRezkaLinks` сворачивает их в
  одну опцию, оставляя лучшую метку (ранг: 4K=2160, 2K=1440, 1080p Ultra=1080+100; пример — один файл
  `…/zrkms.mp4` получает `1080p`/`1080p-ultra`), fallback-URL объединяются без дублей; `source_id` метки `4K` — без
  дублирующего slug (сравнение регистронезависимое). Озвучки — `li.b-translator__item[data-translator_id]` с
  флагами `data-camrip/data-ads/data-director`, которые уходят в форму `get_movie`
  (`is_camrip/is_ads/is_director`). `normalizeQuality("2K")` → `1080p`. Фолбэк на page-config при сбое AJAX
  работает только для озвучки по умолчанию, причём её id должен быть явно распознан из `initCDN*Events`.
- **Live Rezka (VPN, 2027-01-02, локальный Hub):** `POST /api/v1/streams/resolve` «Матрица» (1999) и «Игра
  престолов» (s1e1) → 16 и 19 опций (YTS, VK Video, RuTube, YouTube, OK.ru, Internet Archive, Collaps, Alloha),
  Rezka-опций нет (Premium-лок); лог Hub — `rezka_adapter` зарегистрирован, `TestLiveRezka` (movie+series) PASS с
  сообщением о Premium-локе.
- **YouTube — VISIONOS и InnerTube-поиск (по мотивам BloodyTube; `https://github.com/harshabuddala/bloodytube`):**
  в `youtubeClients` первым добавлен `VISIONOS` (guest + гостевой `visitorData` из `POST /youtubei/v1/visitor_id`,
  кэш 6 ч; запрос токена — single-flight, ожидающие учитывают `ctx`, мьютекс на время сети не держится; после
  ошибки `visitor_id` — короткий cooldown 2 с; при HTTP 400 отклонённый токен сбрасывается compare-and-clear и
  делается один повтор с новым гостем; Safari-UA как в BloodyTube); его `hlsManifestUrl` — master-плейлист до 4K
  (`RESOLUTION=3840x2160`) с отдельной аудиодорожкой
  (`#EXT-X-MEDIA TYPE=AUDIO`), качество опции — по максимальному `height` adaptive-форматов (`2160` → `4K`).
  Прежние `ANDROID_VR`/`ANDROID`/`IOS` остаются фолбэками (muxed MP4). Поиск: Piped-инстансы (`instances`) с
  cooldown, при отказе всех — InnerTube `POST /youtubei/v1/search` (WEB, `hl=ru`, `gl=RU`) через общий пакет
  `internal/innertube` (videoRenderer → items, shorts через `reelWatchEndpoint` отсеиваются, длительность из
  `lengthText`) и в провайдере `youtube`, и в `youtube_adapter`; валидный пустой ответ — не ошибка (0 items /
  `ErrNoMatch`), при отказе обоих путей ошибки объединяются (`errors.Join`). Провайдер `youtube` получает
  отдельный `InnerTubeClient` — SNI-фронтированный клиент из `front_sni` записи `youtube_adapter` манифеста —
  только для InnerTube-поиска; Piped-запросы идут прежним split-tunnel `HTTPClient`. Live:
  `TestLiveYouTube` — Piped 20 id, InnerTube 14 id, `youtube:dQw4w9WgXcQ` → `4K hls`, HLS-цепочка (master → вариант
  2160p → видеосегмент; audio-плейлист → аудиосегмент) — `200`; `TestLiveYouTubeProvider` — 5 карточек +
  InnerTube-поиск 14 items. Живой Piped периодически рвёт соединение (первый запуск провайдера — timeout), фолбэк
  InnerTube это закрывает.
- **Проверки:** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test -p 1 -count=1 ./...` PASS (51 пакет, включая
  новый `internal/innertube`); Flutter `flutter analyze --no-pub` 0 issues, `flutter test --no-pub --concurrency=1`
  613/613 PASS; `node scripts/oc-guard.mjs all` 7/7; `prettier --check` PASS; манифесты backend/client
  байт-идентичны (SHA-256 `ead13ff9f4fb0a10…`, `manifest_version` 1.5.2).

## Манифест 1.6.0 (2027-01-02, волны 13–16): новые источники, доноры и фичи

Версия манифеста **1.6.0**; копия `apps/client/assets/hub/sources.manifest.json` синхронизирована (`cmp`).

### Новые торрент-агрегаторы (`torrent_providers.aggregators`)

- `bt4g_public` (`type: bt4g`, `https://bt4gprx.com`): `GET /search?q=&page=rss` — RSS с magnet; размер парсится
  из описания; сиды неизвестны (0 → опция не удаляется, а попадает в низший tier скоринга); фильтр adult-мусора;
  кириллические запросы поддерживаются.
- `eztv_public` (`type: eztv`, `https://eztvx.to`): `GET /api/get-torrents?limit=100&page=N` (до 2 страниц,
  локальный AND-фильтр по токенам запроса; серверного поиска нет), сиды/размер из ответа.
- `animegarden_public` (`type: animegarden`, `https://api.animes.garden`): `GET /resources?page=&pageSize=&search=`
  (пагинация до 2 страниц, base32/hex info-hash).
- `bitmagnet_local` (`type: bitmagnet`, `http://bitmagnet:3333`, по умолчанию **выключен** — нужен Docker-сервис):
  GraphQL `query.torrentContent.search(input:)` по схеме `bitmagnet-io/bitmagnet`, `xxx` исключается.
- Прямые RU-трекеры (порт `trinity-aml/jacred-go`, GPL-3.0; без JacRed): `direct_rutor` (`https://rutor.is`),
  `direct_megapeer` (`https://megapeer.vip`), `direct_selezen` (`https://use.selezen.club`),
  `direct_aniliberty` (`https://aniliberty.top`), `direct_anidub` (`https://tr.anidub.com`),
  `direct_anistar` (`https://anistar.org`), `direct_anifilm` (`https://anifilm.pro`). Общий реестр —
  `torrents.NewDirectTracker(name, baseURL, id, client)`; CP1251-декодирование (`golang.org/x/text`), `.torrent`
  bencode → info-hash/magnet, same-host резолв ссылок, Cloudflare/403 → ошибка без ретраев, лимит 50 результатов.
  Заблокированы гостевые kinozal/bitru/nnmclub/toloka/lostfilm (Cloudflare/логин — см. `docs/12` §3).

### Новые балансеры и metadata-провайдеры

- `animevost_adapter` + провайдер `animevost` (`https://api.animevost.org`, player host `https://animevost.org`):
  GetInfo → `frame5.php` → Playerjs-ссылки `std/hd.miskuzi.link` (MP4 480/720p, RU-озвучка `AnimeVost (RU)`);
  цепочка 4–6 с разрешается в фоне (singleflight, кэш 5/30 мин), резолвер получает результат через partial top-up.
- `wikimedia_adapter` + провайдер `wikimedia` (`https://commons.wikimedia.org`): `videoinfo` derivatives
  (HLS/WebM, сортировка по высоте), обязательный User-Agent `OmniCinema/0.4`, retry на `cirrussearch-too-busy-error`.
- `nasa_adapter` + провайдер `nasa` (`https://images-api.nasa.gov`): поиск `media_type=video` → коллекция ассетов →
  MP4 (предпочтение medium→large→small, `~orig` только если нет производных).
- `vimeo_adapter` + провайдер `vimeo` (`https://player.vimeo.com`, RSS `https://vimeo.com/channels/staffpicks/videos/rss`):
  `video/{id}/config` → HLS master (Referer/Origin обязательны), progressive fallback; unlisted — `vimeo:<id>:<hash>`.
- `filmix_adapter` (порт `n0madic/go-filmix`, MIT; **enabled: false** до появления аккаунта): декодер `#2`,
  mobile API `/api/v2`, сессия сайта, `player-data`; регистрируется только при `FILMIX_USER`/`FILMIX_PASS` (env
  allowlist Go+Rust), без кредов — `ErrNoMatch` без сети. `login_env`/`password_env` уже в записи манифеста.
- `rhs_adapter` (порт `lampac-nextgen` Redheadsound, AGPL-3.0): поиск на зеркалах (`redheadsound1..3.top`), карточка
  → `ladoni`/`lat/{id}` → `window.playerData` → master m3u8; RU-IP only (geo-заглушка → ошибка источника).
- `anime365` провайдер (`https://smotret-anime.online/api`): metadata-only (поток не подтверждён), поиск/полка серий
  с рейтингом MyAnimeList; `isHentai` пропускается.

### Субтитры и маркеры

- `subtitle_sources` + типы: `subf2m` (HTML-поиск → `/russian` → ZIP/CP1251; Referer/UA), `subvault` (JSON API),
  `bsplayer` (SOAP, требует `video_hash`+`file_size`), `fansubs` (`http://fansubs.ru`, RU-IP; в манифесте
  **выключен** — live-скачивание отдаёт RAR v4 solid, неподдерживаемый без внешнего распаковщика; ZIP/raw-путь
  покрыт тестами). `/subtitles/search` принимает опциональные `video_hash`, `file_size`, `language`,
  `release_name`, `original_title`, `tvdb_id`; результат ранжируется `RankCandidates`
  (hash → release-name ≥ 85% → язык ru/en) и дедуплицируется. ZIP-распаковка ограничена `MaxZipEntries=64`,
  `max_subtitle_bytes` (4 МиБ по умолчанию), защита от path traversal/zip-bomb. Конвертеры `ASS→SRT/VTT`
  (`internal/subtitles/convert.go`) готовы к использованию.
- `intro_markers.aniskip` (`https://api.aniskip.com`, `mal_id`+`episode`+`episode_length`, 404 = пусто) и
  `intro_markers.sponsorblock` (`https://sponsor.ajay.app`, `youtube_id` 11 симв., sha256[:4], категории из
  манифеста или query `categories=`); цепочка TheIntroDB → AniSkip → SponsorBlock, ответ `/intro/markers` содержит
  `segments[{start_ms,end_ms,category}]`; кэш SQLite + circuit breaker (3 ошибки → 30 мин cooldown).

### IPTV

- `epg_xmltv_urls`: добавлены `epgshare01.online` (`epg_ripper_UK1/PL1/DE1.xml.gz`; `ALL_SOURCES` 219 МБ не берётся).
- Плейлист `iptv_lang_rus`: `https://iptv-org.github.io/iptv/languages/rus.m3u` (+555 RU-язычных каналов).
- `iptv_sources.acestream_engine`: `enabled:false` (движка нет), `endpoint`, `hls_prefix`, `timeout_ms`; адаптер
  `internal/iptv/acestream.go` (+ маршрут `POST /api/v1/iptv/acestream/start`), каналы `acestream://<id>` получают
  `ace_stream_id`/`has_acestream`.
- Xtream Codes и Stalker Portal (D10): `iptv_sources.xtream_sources` (`username_env: XTREAM_USERNAME`,
  `password_env: XTREAM_PASSWORD`) и `stalker_sources` (`mac_env: STALKER_MAC`); env-имена в allowlist Go+Rust;
  в манифесте 1.6.0 записи не добавлены (нет провайдеров у владельца) — формат описан в `docs/12` §4.
- EPG-алиасы (`NormalizeChannelName`, встроенные RU/EN-алиасы, транслитерация) и поиск по программам
  `GET /api/v1/iptv/programs/search?q=&limit=` (`Service.SearchPrograms`).

### Проверки волн 13–16

- Go: см. `PROGRESS.md` (волна 14); `-race` по новым пакетам (`torrents`, `balancers`, `subtitles`, `intro`,
  `release`, `iptv`, `profiles`, `api`, `manifest`, новым `providers/*`).
- Flutter: новые наборы тестов (настройки/бэкап, Vault separate DB, realtime sync, VPN kill-switch, движок и
  контроллер плеера, hero-трейлер, фильтры потоков, IPTV-поиск/AceStream, апдейтер installer) — см. `PROGRESS.md`.
- Guard: `node scripts/oc-guard.mjs all` 7/7; `cmp` манифестов; `prettier --check`.
