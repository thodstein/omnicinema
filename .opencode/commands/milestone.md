---
description: Запустить или закрыть очередной этап дорожной карты OmniCinema (M0–M6) по docs/05_ROADMAP_TASKS.md
subagent: false
---

Этап/задача: $ARGUMENTS

Если аргументы пусты — возьми первый незакрытый этап из `PROGRESS.md` (сверься с `docs/05_ROADMAP_TASKS.md`).

1. Прочитай `AGENTS.md`, `PROGRESS.md`, `docs/AGENTS-MEMORY.md`, нужный раздел `docs/05_ROADMAP_TASKS.md`, профильные
   документы и загрузи навыки этапа (`omnicinema-project`, `omnicinema-architecture`, `omnicinema-quality` + доменные).
2. Проверь, что предыдущий этап закрыт (статус в `PROGRESS.md`, зелёные проверки). Если нет — сначала доведи предыдущий
   или явно сообщи пользователю о блокере.
3. Составь `todowrite`-план по пунктам этапа (M<N>.<k>), определи непересекающиеся по файлам воркстримы и запусти
   субагентов (`researcher`, `architect`, `go-dev`, `flutter-dev`, `implementer`), затем `reviewer`/`security-reviewer`/
   `verifier`.
4. Реализуй все пункты этапа полностью (без заглушек и TODO), с тестами и русскими строками UI; соблюдай инварианты
   `AGENTS.md` и контракт `backend/api/openapi.yaml`.
5. Прогони полный набор проверок этапа:
   - `go vet ./...`, `go test ./...` в `backend/` (если модуль уже есть);
   - `flutter analyze --no-pub`, `flutter test --no-pub` в `apps/client/` (если проект уже есть);
   - `node scripts/oc-guard.mjs all`;
   - при изменении обвязки — синтаксис плагинов и prettier;
   - `docker compose config` — если доступен Docker, иначе BLOCKED.
6. Обнови `PROGRESS.md`: статус этапа, журнал (дата, что сделано, файлы, команды → результаты, ограничения), при
   необходимости — `docs/` и память (`project_learn`).
7. Отчитайся по чек-листу этапа (PASS/FAIL/BLOCKED по каждому критерию) и **запроси у пользователя подтверждение** на
   переход к следующему этапу. Commit/push — только по явной просьбе.
