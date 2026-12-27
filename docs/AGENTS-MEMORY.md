# AGENTS memory — OmniCinema

Копилка проверенных фактов проекта (окружение, решения, ловушки). Пополняется инструментом `project_learn`
(плагин `.opencode/plugins/learning.ts`); новые записи автоматически подмешиваются в контекст запросов.
Формат: `- YYYY-MM-DD · **область** — факт (источник)`.

## process

- 2026-12-26 · **process** — Окружение разработки: Go 1.27.5 (`C:\Program Files\Go\bin`), Flutter 3.50.3 / Dart 3.14.3 (`D:\tools\flutter\bin`, обёртки в `C:\Users\thods\.local\bin`), JDK 21 (`D:\tools\jdk-21`, `JAVA_HOME`), Android SDK `%LOCALAPPDATA%\Android\Sdk` (platform 37, build-tools 36.0.0, emulator, AVD `bbh_api36*`), Visual Studio Build Tools 2022 (`D:\BuildTools` — Windows desktop сборки доступны), Rust/cargo (`C:\Users\thods\.cargo\bin`), Node 24.16, GitHub CLI `gh` (аккаунт `thodstein`) (проверено 2026-12-26: `go version`, `flutter doctor -v`, `gh auth status`)
- 2026-12-26 · **process** — Docker CLI/Desktop на машине разработки отсутствуют: `docker compose up/config` локально недоступны, проверки compose и сервисов отмечать как BLOCKED (нужен Docker на другой машине/CI) (проверено `Test-Path 'C:\Program Files\Docker'` = False)
- 2026-12-26 · **process** — Go Hub размещён в `backend/`, а не в `services/hub` (M0): `docker-compose.yml` собирает `./backend` и монтирует `./backend/config`, а структура docx 01 содержит `backend/config` и `backend/api` (Q2 в `docs/01_PRD.md` §8)
- 2026-12-26 · **process** — Расхождение ТЗ: healthcheck «каждые 120 секунд» (ТЗ §2.2) vs `failover_policy.healthcheck_interval_minutes = 15` в манифесте; реализация берёт интервал из манифеста (Q1)
- 2026-12-26 · **process** — В `sources.manifest.json` есть заглушки `REPLACE_WITH_*` у включённых ИИ-фидов и резервного IPTV-плейлиста, а `tube_adapter_1/2` в `adult_vault_sources.http_adapters` не описаны в манифесте (Q3/Q4): загрузчик обязан их пропускать/помечать, guard `manifest` выдаёт warning
- 2026-12-26 · **process** — Проверка агентской обвязки: `opencode debug agents` и `opencode debug config` работают без запуска сессии; синтаксис плагинов — `node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts`; guard-проверки — `node scripts/oc-guard.mjs all`
- 2026-12-26 · **process** — Git-идентичность для локальных репозиториев пользователя: `thodstein <thodstein@users.noreply.github.com>` (как в `D:\NahemShare\.git\config`); коммиты/пуш — только по явной просьбе пользователя
- 2026-12-26 · **process** — В .opencode/opencode.jsonc пути в `references` считаются относительно каталога .opencode/, а не корня репозитория: для docs/backend нужно `../docs` и `../backend` (с `docs` ссылка резолвится в .opencode/docs). (.opencode/opencode.jsonc)
- 2026-12-26 · **process** — Инструменты проектного плагина (project_status/project_route/project_verify/project_learn) в Code Mode возвращают строку, а не объект {content}: нельзя писать `(await tools.project.route(...)).content` — используй результат напрямую. (.opencode/plugins/omni-tools.ts)

## hub

- 2026-12-26 · **hub** — Контракт API — `backend/api/openapi.yaml` (OpenAPI 3.1.0, server `http://localhost:8080/api/v1`, BearerAuth + VaultToken `X-Vault-Token`); существующие пути: `/health`, `/catalog/home`, `/catalog/search`, `/streams/resolve`, `/torrents/stream`, `/iptv/channels`, `/vault/adult/catalog`, `/sources/manifest` (`backend/api/openapi.yaml`)

## streams

- 2026-12-26 · **streams** — Формула скоринга из ТЗ: `Score = (Seeds × 1.5) + Resolution_Weight + (Dub_Match × 50) − (Latency_MS / 100)`; веса `Resolution_Weight` в ТЗ не заданы, предложение зафиксировано в `docs/03_SOURCES_AND_PARSERS.md` §2 (Q5)
- 2026-12-27 · **streams** — M2-конвейер потоков OmniCinema: POST /api/v1/streams/resolve (тело ResolveRequest -> массив StreamOption; Prowlarr GET /api/v1/search с X-Api-Key, JacRed GET /api/v1.0/torrents?search=; errgroup + таймаут манифеста + скоринг + demote seeders<5) и POST /api/v1/torrents/stream (magnet_uri/file_index/device_class -> TorrServer /torrent/add save_to_db=false, /torrents, /stream?link=<hash>&index=<n>&play; RAM-профили tv 64–128, mobile 96–128, desktop 512 МБ). (backend/internal/streams/streams.go, backend/internal/torrents/torrents.go, backend/internal/api/router.go)

## client

- 2026-12-27 · **client** — VPN-движок OmniCinema — sing-box libbox из NahemVPN (RoadShield): apps/client/android/app/libs/libbox.aar (sing-box 1.15 + AmneziaWG/MASQUE/XHTTP, libgojni.so только arm64-v8a) требует minSdk 29 и jniLibs.useLegacyPackaging=true; движок входит в APK и обновляется вместе с приложением кнопкой «Проверить обновления»; Windows/Linux/Web возвращают unsupported. (apps/client/android/app/build.gradle.kts, docs/08_UPDATES_AND_VPN.md)
- 2026-12-27 · **client** — В OmniCinema профиль встроенного VPN — конфигурация sing-box JSON (не WireGuard .conf): SingBoxConfigParser проверяет JSON и непустой outbounds; Android-мост com.thodstein.omnicinema/vpn принимает connect {config: <json>} и запускает OmniVpnService (VpnService + libbox.PlatformInterface); состояние после connect опрашивается через status/lastError. (apps/client/lib/features/vpn/, apps/client/android/app/src/main/kotlin/com/thodstein/omnicinema/vpn/)
