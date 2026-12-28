# OmniCinema — агентская обвязка: состав и происхождение

Документ фиксирует, какие инструменты качества и OpenCode-обвязка установлены в репозитории, откуда они взяты
(глобальный конфиг и соседние проекты) и что сознательно не переносилось.

## 1. Глобальный конфиг OpenCode (`C:\Users\thods\.config\opencode`)

Действует во всех проектах и наследуется OmniCinema:

- **Агенты:** `implementer`, `researcher`, `reviewer`, `verifier` (в OmniCinema переопределены своими версиями без
  DocRadar-специфики).
- **Команда:** `/max`.
- **Плагин:** `web_search.ts` — провайдер `local-bing` (Bing HTML без API-ключа).
- **Навыки:** `a11y-debugging`, `chrome-devtools`, `frontend-design`, `no-slop-ui`, `playwright-cli`.
- **Пакетные плагины:** `opencode-design-system@1.1.0`, `@frontendxlab/opencode-visual-inspector@1.5.1` (навыки
  `opencode-design-*`, инструменты `design_system.*`, `/inspect`).
- **MCP:** `browse` (локальный браузер).
- **Форматтеры:** Dart, Prettier, clang-format, ktlint.

## 2. Что взято из соседних проектов

| Проект                                 | Что там было                                                                                                                                                                                                                                                                                                                                                                                | Что взято в OmniCinema                                                                                                                                                                                                                                                                                                                                                                     |
| -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **doctracker** (Flutter)               | Агенты `implementer`/`researcher`/`reviewer`/`verifier`; команды `/learn`, `/max`; плагины `learning.ts`, `web_search.ts`; навыки `flutter-quality`, `max-execution`, `ci-triage`, `self-learning`, `web-research`, `docradar-widget-tests`                                                                                                                                                 | `learning.ts` → `.opencode/plugins/learning.ts` (адаптирован: области памяти OmniCinema, описание namespace); навыки `self-learning`, `max-execution`, `web-research`, `ci-triage`, `flutter-quality` переписаны под OmniCinema; структура команд `/learn`, `/max`; агенты переопределены                                                                                                  |
| **NahemShare** (Flutter)               | Команды `/check`, `/fix-ci`, `/max`, `/release`, `/security-review`, `/ui-review`; плагин `lan-sync-tools.ts` (PATH Flutter/Dart + резервный SearXNG-поиск); навыки `lan-sync-*`                                                                                                                                                                                                            | Идея и код PATH-хука + SearXNG-fallback → `.opencode/plugins/omni-tools.ts`; структура команд `/check`, `/fix-ci`, `/release`, `/security-review`, `/ui-review`, `/max`; проектные навыки `lan-sync-*` не переносились (специфичны для LAN Sync)                                                                                                                                           |
| **NahemVPN** (Kotlin/Go/Rust)          | Агенты `architect`, `security-reviewer`, `qa-verifier`, `protocol-researcher`, `worker-dev`; команды `/check`, `/security-review`; Rust-крейт `tools/rs-guard` + лаунчер `scripts/rs-guard-run.mjs`                                                                                                                                                                                         | Ролевые промпты `architect`, `security-reviewer`, `verifier` (адаптированы под ТЗ OmniCinema); канонический паттерн Rust guard CLI + тонкий JS-лаунчер → `tools/oc-guard` + `scripts/oc-guard.mjs`; проектные навыки RoadShield не переносились                                                                                                                                            |
| **BodyBuildHealth** (TS/Web + Android) | Плагины `learning.ts`, `project-tools.ts`, `keep-awake.ts`, `task-router.ts`, `quality-gates.ts`, `repo-knowledge.ts`, `system-guard.ts`, `evidence.ts`, `android-emulator.ts`; команды `/doctor`, `/verify`, `/route`, `/quality`, `/learn`, `/orchestra`; навыки `orchestration`, `professional-quality`, `app-design-quality` и др.; `plugin-syntax-check.cjs`; `scripts/keep-awake.ps1` | `keep-awake.ts` + `scripts/keep-awake.ps1` (скопированы как есть, смена шапки); паттерн `project-tools.ts` → инструмент `project.verify` в `omni-tools.ts`; `task-router.ts` → `project.route`; `plugin-syntax-check.cjs` переписан без зависимости от `typescript` (Node 24 `node --check`); навык `orchestration` адаптирован; структура команд `/doctor`, `/verify`, `/route`, `/learn` |
| **Глобальный конфиг**                  | Правила `AGENTS.md`: tsgo, Rust-guard CLI, Dart-native проверки Flutter; готовые formatters/plugins/skills                                                                                                                                                                                                                                                                                  | Rust-guard CLI для кастомных проверок (`tools/oc-guard` + `scripts/oc-guard.mjs`); Dart-native проверки (`flutter analyze --no-pub`, `flutter test --no-pub`); секции `AGENTS.md` про окружение и команды                                                                                                                                                                                  |

## 3. Что сознательно не переносилось

| Артефакт                                                                                                                                                                                          | Причина                                                                                                                                                                             |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `android-emulator.ts` (BodyBuildHealth)                                                                                                                                                           | 72 КБ, жёстко зашиты AVD `bbh_api36` и пути BodyBuildHealth; для OmniCinema нужен собственный адаптер под Android TV AVD (можно сделать позже отдельно)                             |
| `evidence.ts`, `repo-knowledge.ts`, `system-guard.ts`, `quality-gates.ts` (BodyBuildHealth)                                                                                                       | Завязаны на медицинские/предметные данные BodyBuildHealth и его структуру; для OmniCinema неприменимы                                                                               |
| `project_apk_preflight`, `/orchestra`, `/recon`, `/debrief`, `/harden`, `/charter`, `/design`, `/evidence` и др.                                                                                  | Специфичны для процессов BodyBuildHealth/STRIDE-обвязки; в OmniCinema заменены `/milestone`, `/check`, `/verify`, `/route`, `/ui-review`, `/security-review`, `/fix-ci`, `/release` |
| Навыки `biomechanics-*`, `bb-*`, `nutrition-ocr`, `lab-ocr`, `aas-medicine`, `android-vpn-app`, `cloudflare-worker-vless`, `desktop-tauri`, `lan-sync-*`, `docradar-widget-tests`, `roadshield-*` | Доменные навыки других продуктов; не относятся к ТЗ OmniCinema                                                                                                                      |
| `web_search.ts` (doctracker)                                                                                                                                                                      | Дублирует глобальный провайдер `local-bing`; вместо него в `omni-tools.ts` добавлен резервный провайдер `omnicinema-search` (SearXNG-пул)                                           |
| `vpn-toolkit`, `lan-sync-tools` (как есть)                                                                                                                                                        | Привязаны к VPN/LAN-Sync; из них взяты только общие идеи (PATH-хук, резервный поиск), реализованные в `omni-tools.ts`                                                               |

## 4. Состав обвязки OmniCinema

### 4.1 Конфиг `.opencode/opencode.jsonc`

- `instructions`: `docs/AGENTS-MEMORY.md`.
- Форматтеры: Dart (`D:\tools\flutter\...\dart.exe format`), `gofmt -w`, Prettier.
- Permissions: разрешены subagent/skill/websearch/webfetch; запрещены правки `.env*` (кроме `.env.example`), `node_modules`,
  `tools/oc-guard/target`, `apps/client/build`, `apps/client/.dart_tool`; `git commit/push` — ask; `git reset --hard`,
  `git clean -fd`, `rm -rf` — deny.
- `references`: `omnicinema-docs` → `../docs`, `omnicinema-contracts` → `../backend`.
- MCP: `browse` (локальный браузер) и `context7` (документация библиотек).
- `watcher.ignore`: сборки, `target`, `node_modules`, `.dart_tool`, `ephemeral`.

### 4.2 Агенты (`.opencode/agents/`)

| Агент               | Роль                                                                                          | Права                   |
| ------------------- | --------------------------------------------------------------------------------------------- | ----------------------- |
| `researcher`        | Факты о внешних API, библиотеках, платформах (Context7/websearch/webfetch), со ссылками       | только чтение           |
| `architect`         | Контракты, границы модулей, план волнами, риски, критерии приёмки                             | только чтение           |
| `implementer`       | Сфокусированные изменения в заданных файлах + тесты                                           | правки, без commit      |
| `go-dev`            | Go Hub (`backend/**`): адаптеры, API, healthcheck, TorrServer, Vault                          | правки в `backend/`     |
| `flutter-dev`       | Flutter-клиент (`apps/client/**`): адаптивный UI, Drift, PocketBase, media_kit, D-Pad         | правки в `apps/client/` |
| `reviewer`          | Ревью: баги, регрессии, инварианты ТЗ, контракт API, пропущенные тесты                        | только чтение           |
| `security-reviewer` | Аудит: Vault 18+/Kids, split-tunnel, секреты, auth, SSRF/валидация, RAM-only кэш              | только чтение           |
| `verifier`          | Прогон guard/go/flutter/prettier/CI-проверок, отчёт PASS/FAIL/BLOCKED/SKIP с доказательствами | только чтение           |

### 4.3 Команды (`.opencode/commands/`)

| Команда            | Назначение                                                                                                                   |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------- |
| `/max`             | Максимальное выполнение: маршрутизация, параллельные субагенты, реализация, проверки до зелёного, обновление PROGRESS/памяти |
| `/milestone`       | Запуск/закрытие очередного этапа M0–M6 по `docs/05_ROADMAP_TASKS.md` с отчётом и запросом подтверждения                      |
| `/check`           | Полный quality gate (guard CLI, Go, Flutter, prettier, поиск заглушек, CI)                                                   |
| `/verify`          | Проверки по изменённым файлам через `tools.project.verify({})`                                                               |
| `/doctor`          | Проверка окружения и здоровья репозитория                                                                                    |
| `/route`           | Маршрутизация задачи по доменам → навыки, документы, файлы, проверки                                                         |
| `/ui-review`       | UI/UX-аудит (Mobile/Desktop/TV, D-Pad, локализация, состояния, доступность)                                                  |
| `/security-review` | Аудит безопасности (Vault, Kids, split-tunnel, секреты, auth, SSRF)                                                          |
| `/fix-ci`          | Разбор и исправление упавшего GitHub Actions CI                                                                              |
| `/release`         | Подготовка релиза (версия, проверки, артефакты APK Mobile/TV, Windows x64, PWA, Docker Hub)                                  |
| `/learn`           | Дистилляция сессии в память/навыки; `auto on                                                                                 | off` — автообучение |

### 4.4 Плагины (`.opencode/plugins/`)

| Плагин          | Что делает                                                                                                                                                                                                                       | Происхождение                              |
| --------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------ |
| `learning.ts`   | `project_learn`, `project_learn_skill`, `project_learn_config`; `context`-хук подмешивает память; авто-дистилляция после успешной сессии                                                                                         | doctracker / BodyBuildHealth (адаптирован) |
| `omni-tools.ts` | PATH-хук (Flutter/Dart, Go, JDK, cargo, Android SDK platform-tools/emulator, `~/.local/bin`, `ANDROID_HOME`); резервный websearch `omnicinema-search` (SearXNG); инструменты `project.status`, `project.route`, `project.verify` | NahemShare + BodyBuildHealth (адаптирован) |
| `keep-awake.ts` | Не даёт Windows заснуть во время длинных сессий/сборок (через `scripts/keep-awake.ps1`)                                                                                                                                          | BodyBuildHealth (как есть)                 |

Проверка синтаксиса плагинов: `node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts` (Node 24 `node --check`,
без внешних зависимостей).

### 4.5 Навыки (`.opencode/skills/`)

| Навык                          | О чём                                                                           | Происхождение                 |
| ------------------------------ | ------------------------------------------------------------------------------- | ----------------------------- |
| `omnicinema-project`           | Карта проекта, термины, инварианты, где искать ответы                           | новый                         |
| `omnicinema-architecture`      | Четыре слоя, топология, API-контракт, поток resolve → play → failover           | новый                         |
| `omnicinema-sources`           | Манифест, скоринг, circuit breaker, split-tunnel, парсер релиз-неймов, адаптеры | новый                         |
| `omnicinema-torrent-streaming` | TorrServer, RAM-профили, жизненный цикл потока, HUD буфера, деградация          | новый                         |
| `omnicinema-profiles-security` | Kids/Vault 18+, auth, секреты, SSRF, split-tunnel, чек-лист аудита              | новый                         |
| `omnicinema-iptv-ai`           | M3U/EPG, дедупликация, failover, ИИ-фиды, перевод субтитров                     | новый                         |
| `omnicinema-flutter-client`    | LayoutDetector, media_kit, Drift, PocketBase LWW, офлайн, D-Pad                 | новый                         |
| `omnicinema-ui-ux`             | Три форм-фактора, 10-foot UI, локализация, доступность, визуальная рамка        | новый                         |
| `omnicinema-quality`           | Guard CLI, Go/Flutter/prettier-проверки, политика нулевой терпимости, DoD       | новый                         |
| `omnicinema-release`           | Версии, артефакты, CI/CD, процедура релиза                                      | новый                         |
| `self-learning`                | Куда писать выученное (память/навык/AGENTS.md)                                  | doctracker (адаптирован)      |
| `web-research`                 | Context7 → документация → websearch/webfetch, фиксация источников               | doctracker (адаптирован)      |
| `max-execution`                | Плейбук `/max` для OmniCinema                                                   | doctracker (адаптирован)      |
| `orchestration`                | Декомпозиция, параллельные субагенты, fan-in, стоп-условия                      | BodyBuildHealth (адаптирован) |
| `ci-triage`                    | Разбор упавших GitHub Actions через `gh`                                        | doctracker (адаптирован)      |
| `flutter-quality`              | Dart format, flutter analyze/test, build_runner, widget/D-Pad/Drift-тесты       | doctracker (адаптирован)      |

### 4.6 Guard CLI (`tools/oc-guard`, Rust)

Нативный крейт (`regex`, `serde_json`), запуск через `node scripts/oc-guard.mjs <check>`; лаунчер собирает release-бинарник
при первом запуске/изменении исходников.

| Проверка    | Что проверяет                                                                                                                                                                                                                                                   |
| ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `structure` | Обязательные файлы/каталоги; отсутствие дублей `sources.manifest.json`/`openapi.yaml` в корне; соответствие `docker-compose.yml` решению Q2 (`./backend`, монтирование `./backend/config`, 6 сервисов)                                                          |
| `manifest`  | JSON, версия, `failover_policy`, провайдеры метаданных, агрегаторы (`jacred` + `prowlarr`), уникальные ID, категории, `isolated_vault` для adult-индексеров, флаги `adult_vault_sources`, заглушки `REPLACE_WITH_*` и неописанные tube-адаптеры — **warning'и** |
| `openapi`   | `openapi: 3.1.x`, `info/servers/security`, `BearerAuth` + `VaultToken`/`X-Vault-Token`, схемы `MediaCard`/`StreamOption`, 8 обязательных путей, метод/`responses:`/2xx у каждого пути, `VaultToken` у Vault-путей                                               |
| `no-python` | Запрет `.py`/`.pyw`/`.pyc` и вызовов Python в скриптах/Dockerfile/compose/`backend`/`apps`/`deploy` (комментарии и документация не считаются)                                                                                                                   |
| `stubs`     | `TODO`/`FIXME`/`XXX`/`panic("implement`/`UnimplementedError`/`NotImplementedException`/`unimplemented!(`/`todo!(` в исходниках `backend/`, `apps/`, `services/`, `deploy/`, `scripts/` (кроме сгенерированных)                                                  |
| `secrets`   | Приватные ключи, захардкоженные `api_key/secret/password/token = "..."`, наличие `.env`/`tools/oc-guard/target/` в `.gitignore`, предупреждение о локальном `.env`                                                                                              |
| `skills`    | Frontmatter `name`/`description` и непустое тело у навыков/агентов/команд, наличие `Plugin.define`/`export default` у плагинов, валидность JSONC `.opencode/opencode.jsonc`                                                                                     |

`all` запускает все 7 проверок; код возврата 0 — PASS, 1 — FAIL.

## 5. Проверка обвязки

```powershell
node scripts/oc-guard.mjs all
node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts
prettier --check ".opencode/**" "docs/**/*.md" AGENTS.md PROGRESS.md README.md
opencode debug agents
opencode debug config
```

## 6. Ограничения окружения

- Docker engine/Desktop не установлен (WSL-дистрибутивов нет) → `docker compose up` и сборка образа Hub локально
  BLOCKED (проверка в CI/на машине с Docker); `docker compose config` проверяется standalone-бинарём Compose v5.8.1
  (`docker-compose-windows-x86_64.exe`, engine не нужен).
- MCP `browse`/`context7`: remote-MCP может требовать входа (`/mcps`) — интерактивную авторизацию агент не запускает.
- Состав обвязки может расширяться по мере этапов (например, Android-эмулятор-плагин под TV AVD — отдельной задачей).
