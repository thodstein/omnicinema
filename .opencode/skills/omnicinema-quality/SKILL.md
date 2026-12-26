---
name: "OmniCinema quality gates"
description: "Проверки качества OmniCinema: guard CLI (structure, manifest, openapi, no-python, stubs, secrets, skills), gofmt/go vet/go test, dart format/flutter analyze/flutter test, prettier, синтаксис плагинов, политика нулевой терпимости к заглушкам и критерии DoD"
---

# Проверки качества OmniCinema

## Быстрый выбор проверок

- Изменены файлы Go / `backend/api/openapi.yaml` / `backend/config/sources.manifest.json` / `docker-compose.yml` →
  guard + `gofmt -l .` + `go vet ./...` + `go test ./...` в `backend/`.
- Изменены файлы Flutter/Dart в `apps/client/` → `dart format` + `flutter analyze --no-pub` + `flutter test --no-pub`.
- Изменены `.opencode/**`, `docs/**`, `AGENTS.md`, `PROGRESS.md`, `README.md`, `scripts/**`, `tools/oc-guard/**` →
  guard + синтаксис плагинов + `prettier --check`.
- Всё вместе — `tools.project.verify({})` или команда `/verify`.

## Guard CLI (`tools/oc-guard`, Rust; лаунчер `scripts/oc-guard.mjs`)

```powershell
node scripts/oc-guard.mjs all        # все проверки (рекомендуется перед отчётом)
node scripts/oc-guard.mjs manifest   # схема/ссылочная целостность sources.manifest.json (+ warning'и REPLACE_WITH_*, tube-адаптеры)
node scripts/oc-guard.mjs openapi    # контракт openapi.yaml: версия, servers, security, BearerAuth/VaultToken, Vault-маршруты, ответы
node scripts/oc-guard.mjs structure  # обязательные файлы/каталоги репозитория
node scripts/oc-guard.mjs no-python  # запрет Python в сервисах/скриптах
node scripts/oc-guard.mjs stubs      # TODO/FIXME/panic("implement")/UnimplementedError в исходниках
node scripts/oc-guard.mjs secrets    # захардкоженные секреты и .env в репозитории
node scripts/oc-guard.mjs skills     # frontmatter навыков/агентов/команд, синтаксис плагинов
```

- Лаунчер сам собирает release-бинарник при первом запуске/изменении исходников (нужен `cargo`; ищется в PATH и
  `~/.cargo/bin`).
- Код возврата 0 — PASS (warning'и печатаются, но не валят), 1 — FAIL, 2 — ошибка использования.
- Логику проверок не дублировать в JS/скриптах — только Rust-крейт `tools/oc-guard`.

## Go (backend/)

```powershell
cd backend
gofmt -l .            # пусто (иначе gofmt -w <files>)
go vet ./...
go test ./...
```

- Тесты — детерминированные, без реальных ключей и внешней сети (httptest, fake-клиенты).
- Гонки: `go test -race ./...` — где доступен C-тулчейн; на Windows без gcc может быть недоступно (отметить BLOCKED).
- Покрытие ключевых пакетов: manifest, health, transport, resolve, release, catalog, vault, iptv.

## Flutter (apps/client/)

```powershell
$env:Path = "D:\tools\flutter\bin;D:\tools\flutter\bin\cache\dart-sdk\bin;" + $env:Path
cd apps\client
dart format lib test
flutter analyze --no-pub      # 0 issues (error/warning/info — исправлять все)
flutter test --no-pub
dart run build_runner build --delete-conflicting-outputs   # после изменения Drift-схемы
```

- Пока `apps/client/pubspec.yaml` не существует — проверки Flutter не применимы (M0 ещё не закрыт).
- Сгенерированные файлы (`*.g.dart`) не форматировать вручную; коммитить вместе со схемой.

## Агентская обвязка

```powershell
node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts
prettier --check ".opencode/**" "docs/**/*.md" AGENTS.md PROGRESS.md README.md
opencode debug agents
opencode debug config
```

## Политика нулевой терпимости

- Нет `TODO`, `FIXME`, `XXX`, `panic("implement")`, `UnimplementedError`, моковых ответов в критических путях.
- Нет Python-файлов и вызовов Python в сервисах/скриптах.
- Все интерфейсные строки — на русском.
- Нет секретов в репозитории/логах; `.env` не коммитится.
- Каждое изменение поведения покрыто тестом; негативные сценарии (таймаут, пустой ответ, отказ провайдера, 401/403)
  обязательны.

## Внешние ограничения

- Docker CLI/Desktop отсутствует на машине разработки → `docker compose config` и интеграционные проверки сервисов —
  **BLOCKED** (указать причину в отчёте; не выдавать за PASS/FAIL).
- CI-проверки (GitHub Actions) доступны только при наличии remote: `gh run list -L 5`, `gh run view <id> --json
status,conclusion,jobs`, `gh run view <id> --log-failed`. При TLS-ошибках `gh` повторить запрос.

## Формат отчёта

Таблица: проверка → команда → exit code → PASS/FAIL/BLOCKED/SKIP → краткая выдержка. Затем — дефекты с `file:line` и
следующим шагом. Закрытие этапа фиксируется в `PROGRESS.md` (дата, что сделано, команды, результаты).
