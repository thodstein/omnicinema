---
description: Проверка окружения и здоровья репозитория OmniCinema (тулчейн, контракты, обвязка)
---

Проверь окружение и состояние репозитория и верни компактную таблицу (шаг → результат → примечание). Ничего не исправляй
без явной просьбы — только отчёт.

1. `project_status` (Code Mode: `tools.project.status({})`) — версии go/flutter/dart/cargo/node/java/adb/emulator/docker,
   наличие ключевых файлов и число навыков.
2. `git status --short` и `git log --oneline -3` (если git инициализирован).
3. `node scripts/oc-guard.mjs all`.
4. Если есть `backend/go.mod`: `gofmt -l .`, `go vet ./...`, `go test ./...` в `backend/`.
5. Если есть `apps/client/pubspec.yaml`: `flutter analyze --no-pub`, `flutter test --no-pub` в `apps/client/`.
6. `node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts`.
7. `opencode debug agents` и `opencode debug config` — агенты/конфиг подхватились (кратко: число агентов, источники
   конфига).
8. Интеграции: MCP `browse` и `context7` (если remote-MCP требует входа — сказать пользователю открыть `/mcps`, не запускать
   интерактивную авторизацию).
9. Честно перечисли, что недоступно в этом окружении (например, Docker CLI/Desktop отсутствует → compose-проверки
   BLOCKED), и что нужно для устранения.
