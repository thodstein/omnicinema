# PROGRESS — OmniCinema

Фактический статус этапов и журнал проверок. Обновлять после каждого закрытого этапа/существенной задачи: дата,
что сделано, команды проверок и результаты (PASS/FAIL/BLOCKED/SKIP). Правила и критерии готовности — в `AGENTS.md` и
`docs/05_ROADMAP_TASKS.md`.

## Сводка этапов

| Этап | Название                                              | Статус       | Дата       | Комментарий                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| ---- | ----------------------------------------------------- | ------------ | ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Prep | Анализ ТЗ, документация, агентская обвязка, guard CLI | ✅ завершён  | 2026-12-26 | `AGENTS.md`, `docs/01–07`, `.opencode/**`, `tools/oc-guard`, `scripts/oc-guard.mjs`, память проекта                                                                                                                                                                                                                                                                                                                                                                                          |
| M0   | Инициализация и DevOps-фундамент                      | ✅ завершён  | 2026-12-26 | GitHub-репозиторий, CI `build.yml` (кнопка Run workflow + релизы), Go Hub скелет, Flutter-клиент (Android/Windows/Web/Linux), guard CLI. Сборки зелёные в CI (run 1: hub/android/windows/web/tests; guards исправлены в run 2)                                                                                                                                                                                                                                                               |
| M1   | Ядро Go Hub и агрегация метаданных                    | 🟡 частично  | 2026-12-26 | Готово: manifest loader (local+remote), split-tunnel транспорт, HealthChecker+circuit breaker, scoring, release parser, каталог (TMDB, Kinopoisk, Trakt, Shikimori, TMDB Asia — дорамы, AI RSS/Atom/JSON-фиды, kids-фильтр, TTL-кэш in-memory, прогрев витрин по расписанию), эндпоинты `/health`, `/sources/manifest`, `/catalog/home`, `/catalog/search`. Осталось: MyDramaList-адаптер, oEmbed, SQLite-кэш, kids-сертификации TMDB, перечитывание провайдеров при горячей смене манифеста |
| M2   | Мульти-источники и торрент-стриминг                   | ⬜ не начат  | —          | —                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| M3   | IPTV, AI-субтитры, 18+ Vault                          | ⬜ не начат  | —          | —                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| M4   | Flutter-клиент: каркас и состояние                    | 🟡 частично  | 2026-12-26 | Каркас: LayoutDetector, адаптивная оболочка (Mobile/Desktop/TV), тема, главная-основа, настройки (обновления + VPN + о приложении). Drift/PocketBase/каталог — по плану M4                                                                                                                                                                                                                                                                                                                   |
| M5   | Плеер, офлайн, IPTV-витрина                           | ⬜ не начат  | —          | —                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| M6   | Профили, безопасность, релизная сборка                | 🟡 частично  | 2026-12-26 | CI уже собирает Android Mobile (3 APK), Android TV (Leanback), Windows x64, Web/PWA, Docker Hub (job `hub`); подпись Android — секреты репозитория. Профили/Vault/полный релиз — по плану                                                                                                                                                                                                                                                                                                    |
| M7   | Встроенный VPN (движок) и канал обновлений            | 🟡 фундамент | 2026-12-26 | Фундамент: модели/парсер WireGuard `.conf`, VpnController, MethodChannel, Android `OmniVpnService` + consent, экран настроек, тесты; автообновление по кнопке с зеркалами и SHA-256. Движок (M7.1–M7.5) — следующий этап                                                                                                                                                                                                                                                                     |

## Журнал

### 2026-12-26 — Prep: подготовка репозитория и агентской среды

- Проанализированы `01_AGENTS_…docx`, `02_ТЗ_…docx`, `docker-compose.yml`, `sources.manifest.json`, `openapi.yaml`.
- ТЗ канонизировано в `docs/01_PRD.md`, `docs/02_ARCHITECTURE.md`, `docs/03_SOURCES_AND_PARSERS.md`,
  `docs/04_UI_UX_AND_PROFILES.md`, `docs/05_ROADMAP_TASKS.md`, `docs/06_START_PROMPT.md`.
- `sources.manifest.json` → `backend/config/sources.manifest.json`; `openapi.yaml` → `backend/api/openapi.yaml`
  (в соответствии со структурой из ТЗ и `docker-compose.yml`).
- Инвентаризированы глобальный конфиг OpenCode и `.opencode` соседних проектов (`doctracker`, `NahemShare`,
  `NahemVPN`, `BodyBuildHealth`); перенесены и адаптированы агенты, команды, плагины (`learning`, `omni-tools`,
  `keep-awake`), навыки; происхождение — в `docs/07_AGENT_TOOLING.md`.
- Создан нативный guard CLI `tools/oc-guard` (Rust) + лаунчер `scripts/oc-guard.mjs`; проверки: `structure`,
  `manifest`, `openapi`, `no-python`, `stubs`, `secrets`, `skills` (и `all`).
- Добавлены `.env.example`, `.editorconfig`, `.gitignore`, `.prettierignore`, `package.json` (только скрипты
  инструментария), `README.md`, `docs/07_AGENT_TOOLING.md`.
- Инициализирован git-репозиторий (`main`), локальная git-идентичность `thodstein`; коммит не создавался.
- Проверки: см. раздел «Проверки Prep» ниже.

### 2026-12-26 — M0, автообновление, фундамент VPN, M1 (часть)

- **GitHub:** создан публичный репозиторий `https://github.com/thodstein/omnicinema` (`origin`, `main`), первичный
  коммит отправлен; секреты подписи Android (`ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`,
  `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`) заданы в настройках репозитория; локальный бэкап ключа —
  `C:\Users\thods\.config\omnicinema\` (вне репозитория).
- **CI/CD (`.github/workflows/build.yml`):** `meta`, `guards` (Rust guard CLI, синтаксис плагинов, prettier), `hub`
  (gofmt, go vet, go test, `docker build backend`), `client-test` (dart format, flutter analyze, flutter test),
  `android` (split APK arm64/armv7 + universal + Android TV), `windows` (zip), `web` (PWA zip, локальный CanvasKit),
  `publish` (Releases: rolling `auto-latest` + стабильные `v*`; `omnicinema_update.json` + `SHA256SUMS.txt`; ветка
  `updates` как зеркало манифеста; purge jsDelivr). Ручной запуск — кнопка **Run workflow**.
- **Go Hub (M0 + M1 часть):** `backend/go.mod` (Go 1.27.5, Gin v1.12, Zap, x/sync, x/net), `cmd/hub/main.go`,
  `internal/config`, `internal/manifest` (local + `MANIFEST_REMOTE_URL`, валидация, атомарная подмена, заглушки Q3/Q4),
  `internal/transport` (split-tunnel SOCKS5/HTTP), `internal/health` (3 ошибки → cooldown 30 мин, фоновый checker),
  `internal/scoring` (формула Q5), `internal/release` (парсер релиз-неймов), `internal/catalog` (агрегация, TTL-кэш 1 ч/5 мин,
  дедупликация, kids white-list), `internal/providers/{tmdb,kinopoisk}`, `internal/ai` (RSS/Atom/JSON-фиды + движки Sora/
  Runway/Kling/Veo), `internal/api` (Bearer-auth, `/api/v1/health`, `/sources/manifest`, `/catalog/home`,
  `/catalog/search`), `Dockerfile`, unit-тесты на все пакеты.
- **Flutter-клиент (`apps/client/`, M0 + M4-каркас):** `flutter create` (android/windows/web/linux), тема «домашний
  кинотеатр», `LayoutDetector`/`AppShell` (BottomNavigationBar / NavigationRail / Leanback-rail), главная-основа,
  настройки; **автообновление по кнопке** (`features/updates/*`: манифест, цепочка зеркал jsDelivr → raw → Releases,
  зеркала файлов, SHA-256, прогресс, Android FileProvider-установщик через MethodChannel, Windows/Web-сценарии);
  **фундамент VPN** (`features/vpn/*`, Android `OmniVpnService` + `VpnBridge` + consent, `FileProvider`, TV-манифест
  Leanback, `REQUEST_INSTALL_PACKAGES`, `kotlin.incremental=false` для Windows); `test/` — 16 тестов (обновления, VPN,
  widget, адаптивность).
- **Документация:** `docs/08_UPDATES_AND_VPN.md`, дополнение M7 в `docs/05_ROADMAP_TASKS.md`, обновлены `AGENTS.md`,
  `README.md`, `PROGRESS.md`.
- **Проверки (локально):** `go vet ./...` → PASS; `go test ./...` → PASS (11 пакетов); `dart format` → без изменений;
  `flutter analyze --no-pub` → 0 issues; `flutter test --no-pub` → PASS (16/16); `node scripts/oc-guard.mjs all` → PASS
  (7/7, warning'и Q3/Q4); `flutter build apk --debug --no-pub --build-number=1` → PASS (APK собран, Kotlin/манифест
  компилируются); `docker compose config` → BLOCKED (Docker не установлен локально).
- **Проверки (CI), запуск 1 (push `c171ea6`):** `Version metadata` ✅, `Flutter analyze & tests` ✅, `Go Hub (vet,
tests, Docker image)` ✅ (включая `docker build backend`), `Android APK (Mobile + TV)` ✅ (подпись из секретов,
  split + universal + TV APK), `Windows x64` ✅, `Web / PWA` ✅; `Guards & harness checks` ❌ — на раннере Node без
  type-stripping (`node --check *.ts`), исправлено: `actions/setup-node@v7` (Node 24) + fallback
  `--experimental-strip-types` в `plugin-syntax-check.cjs`; `Publish` пропущен из-за упавших guards.
- **Дополнено после запуска 1:** провайдеры `trakt`, `shikimori`, `tmdb_asia` (дорамы), прогрев витрин по расписанию
  (`warmShelves`), порядок зеркал `gh-proxy.com → ghproxy.net → ghfast.top` (ghfast.top не резолвится с машины
  разработки, остальные доступны), обновлены навыки `omnicinema-release`/`omnicinema-flutter-client`.

## Проверки Prep (2026-12-26)

| Проверка                             | Команда                                                                          | Результат | Примечание                                                                                                                                                                                  |
| ------------------------------------ | -------------------------------------------------------------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Синтаксис плагинов `.opencode`       | `node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts`                  | PASS      | 3/3: `keep-awake.ts`, `learning.ts`, `omni-tools.ts`                                                                                                                                        |
| Сборка и прогон guard CLI            | `node scripts/oc-guard.mjs all`                                                  | PASS      | 7/7; `manifest` — 5 ожидаемых warning'ов (Q3/Q4: `REPLACE_WITH_*`, tube-адаптеры)                                                                                                           |
| Форматирование `.opencode/**` и docs | `prettier --check ".opencode/**" "docs/**/*.md" AGENTS.md PROGRESS.md README.md` | PASS      | Prettier code style                                                                                                                                                                         |
| Агенты и конфиг OpenCode             | `opencode debug agents`, `opencode debug config`                                 | PASS      | 8 проектных субагентов (`architect`, `flutter-dev`, `go-dev`, `implementer`, `researcher`, `reviewer`, `security-reviewer`, `verifier`); конфиг проекта подхвачен, MCP `context7` подключён |
| Инструменты плагина `omni-tools`     | Code Mode: `project.status`, `project.route`, `project.verify`                   | PASS      | статус тулчейна, маршрутизация по доменам, verify по путям                                                                                                                                  |
| Go / Flutter / Rust / Node / JDK     | `go version`, `flutter doctor -v`, `cargo --version`, `node --version`           | PASS      | Go 1.27.5, Flutter 3.50.3 / Dart 3.14.3, cargo/rustc 1.100.1, Node 24.16 (shell), JDK 21, Android SDK 37 + emulator, VS Build Tools 2022                                                    |
| Docker Compose локально              | `docker compose config`                                                          | BLOCKED   | Docker не установлен на машине разработки (`Test-Path 'C:\Program Files\Docker'` = False)                                                                                                   |
| Go/Flutter проверки кода             | `go vet ./...`, `go test ./...`, `flutter analyze --no-pub`                      | SKIP      | `backend/go.mod` и `apps/client/pubspec.yaml` появятся на M0                                                                                                                                |

## Проверки M0 (CI, 2026-12-26)

| Проверка (job) | Команда/действие                                                 | Результат | Примечание                                                                                                                                                                                                                                                                         |
| -------------- | ---------------------------------------------------------------- | --------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `guards`       | guard CLI, синтаксис плагинов, prettier                          | PASS      | Run 3 (`44a886d`): 7/7 guard, 3/3 плагина; правки после run 1–2: `actions/setup-node@v7` (Node 24) + `stripTypeScriptTypes` перед `node --check`                                                                                                                                   |
| `hub`          | gofmt, go vet, go test, `docker build backend`                   | PASS      | Run 1–3 зелёные (Docker-образ Hub собирается в CI)                                                                                                                                                                                                                                 |
| `client-test`  | dart format, flutter analyze, flutter test                       | PASS      | Run 1–3 зелёные; локально 16/16 тестов, analyze 0 issues                                                                                                                                                                                                                           |
| `android`      | split APK + universal + TV APK (release, signing)                | PASS      | Run 3: `arm64-v8a` 17.8 МБ, `armeabi-v7a` 15.5 МБ, `universal` 50.7 МБ, `tv` 50.7 МБ; подпись release-ключом CN=OmniCinema (`apksigner verify` пройден), Leanback features в манифесте                                                                                             |
| `windows`      | `flutter build windows --release` + zip                          | PASS      | Run 3: `OmniCinema-windows-x64.zip` 12.2 МБ                                                                                                                                                                                                                                        |
| `web`          | `flutter build web --release --no-web-resources-cdn`             | PASS      | Run 3: `OmniCinema-web-pwa.zip` 14.2 МБ (CanvasKit локально)                                                                                                                                                                                                                       |
| `publish`      | Release `auto-latest`, `omnicinema_update.json`, ветка `updates` | PASS      | Run 3 (`44a886d`, build 3): Release `auto-latest` (prerelease) — 8 ассетов; манифест в ветке `updates` (version 0.1.0, build 3, 6 платформ, по 3 зеркала); jsDelivr/raw/gh-proxy отдают манифест и APK (HTTP 200); зеркало gh-proxy: Content-Length = 15 464 124 (совпадает с APK) |

**Ручной запуск (кнопка Run workflow):** run 4 (`workflow_dispatch`, `2dc47b3`, input `publish=true`) — все 8 job'ов
`success`, `auto-latest` обновлён до build 4, манифест в ветке `updates` — build 4. Кнопка проверена.

**Найдено и исправлено после run 4:** jsDelivr после purge всё ещё отдавал закэшированный манифест build 3, пока в
ветке `updates` и в релизе уже лежал build 4. Клиент переведён на **параллельный опрос всех источников манифеста с
выбором самого свежего** (плюс приоритет semver над build — split APK получают ABI-смещение `versionCode`, например
1003 для build 3). Добавлен тест «stale CDN mirror»; локально 17/17 тестов, `flutter analyze --no-pub` — 0 issues.
**Run 5** (push `7ec3d36`): все 8 job'ов `success`, `auto-latest` и ветка `updates` — build 5; raw-манифест и
манифест-ассет релиза отдают build 5; все 6 платформ + `omnicinema_update.json` + `SHA256SUMS.txt` в релизе.

## Шаблон записи о закрытии этапа

```markdown
### YYYY-MM-DD — M<N>: <краткое название>

- Что сделано: …
- Изменённые/созданные файлы: …
- Проверки:
  - `go vet ./...` → …
  - `go test ./...` → …
  - `flutter analyze --no-pub` → …
  - `flutter test --no-pub` → …
  - `node scripts/oc-guard.mjs all` → …
- Открытые вопросы/ограничения: …
```
