# PROGRESS — OmniCinema

Фактический статус этапов и журнал проверок. Обновлять после каждого закрытого этапа/существенной задачи: дата,
что сделано, команды проверок и результаты (PASS/FAIL/BLOCKED/SKIP). Правила и критерии готовности — в `AGENTS.md` и
`docs/05_ROADMAP_TASKS.md`.

## Сводка этапов

| Этап | Название                                              | Статус      | Дата       | Комментарий                                                                                                                                                         |
| ---- | ----------------------------------------------------- | ----------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Prep | Анализ ТЗ, документация, агентская обвязка, guard CLI | ✅ завершён | 2026-12-26 | `AGENTS.md`, `docs/01–07`, `.opencode/**`, `tools/oc-guard`, `scripts/oc-guard.mjs`, память проекта                                                                 |
| M0   | Инициализация и DevOps-фундамент                      | 🟡 частично | 2026-12-26 | Есть: docs, docker-compose, манифест, openapi (перенесены в `backend/`), `.env.example`, guard CLI, git init, агентская обвязка. Нет: Go-скелет, Flutter-проект, CI |
| M1   | Ядро Go Hub и агрегация метаданных                    | ⬜ не начат | —          | —                                                                                                                                                                   |
| M2   | Мульти-источники и торрент-стриминг                   | ⬜ не начат | —          | —                                                                                                                                                                   |
| M3   | IPTV, AI-субтитры, 18+ Vault                          | ⬜ не начат | —          | —                                                                                                                                                                   |
| M4   | Flutter-клиент: каркас и состояние                    | ⬜ не начат | —          | —                                                                                                                                                                   |
| M5   | Плеер, офлайн, IPTV-витрина                           | ⬜ не начат | —          | —                                                                                                                                                                   |
| M6   | Профили, безопасность, релизная сборка                | ⬜ не начат | —          | —                                                                                                                                                                   |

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
