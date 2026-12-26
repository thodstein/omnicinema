---
description: Полный quality gate OmniCinema: guard CLI, go vet/test, flutter analyze/test, prettier, отчёты reviewer/verifier
subagent: false
---

Проведи полный quality gate текущего состояния OmniCinema. Фокус (если указан): $ARGUMENTS

1. Прочитай `AGENTS.md`, `PROGRESS.md`, `docs/AGENTS-MEMORY.md`; загрузи навыки `omnicinema-quality` и профильные по
   затронутой области.
2. Запусти проверки (или `tools.project.verify({})` для изменённых файлов, затем полный набор):
   - `node scripts/oc-guard.mjs all` (структура, манифест, openapi, no-python, stubs, secrets, skills);
   - Go (если есть `backend/go.mod`): `gofmt -l .` (пусто), `go vet ./...`, `go test ./...`;
   - Flutter (если есть `apps/client/pubspec.yaml`): `dart format --output=none --set-exit-if-changed lib test`,
     `flutter analyze --no-pub` (0 issues), `flutter test --no-pub`;
   - обвязка: `node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts`,
     `prettier --check ".opencode/**" "docs/**/*.md" AGENTS.md PROGRESS.md README.md`;
   - поиск заглушек: `rg -n "TODO|FIXME|XXX|NotImplemented|UnimplementedError|заглушк" backend apps`;
   - CI (если репозиторий на GitHub): `gh run list -L 5`, статус последнего запуска.
3. При необходимости запусти субагентов параллельно: `verifier` — независимый прогон с доказательствами,
   `reviewer` — ревью текущего diff, `security-reviewer` — если затронуты Vault/Kids/сеть/секреты/auth.
4. Найденные ошибки исправь (сам или через профильного субагента) и повтори проверки до зелёного состояния.
5. Отчёт: таблица «проверка → команда → exit code → PASS/FAIL/BLOCKED/SKIP», найденные дефекты и их статус, что не удалось
   проверить из-за отсутствия тулчейна (например, Docker). Обнови `PROGRESS.md`, если изменился статус этапа.
