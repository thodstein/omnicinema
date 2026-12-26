---
description: Разобрать и исправить упавший CI OmniCinema (GitHub Actions): лог, причина, фикс, зелёный прогон
---

Разбери упавший CI OmniCinema по навыку `ci-triage`. Контекст (run id / workflow / job): $ARGUMENTS

1. Найди последний упавший запуск: `gh run list -L 8` (при необходимости `-w "<workflow>"`); статус:
   `gh run view <runId> --json status,conclusion,jobs`.
2. Найди job id упавшего job'а и скачай лог: `gh api repos/<owner>/<repo>/actions/jobs/<jobId>/logs > fail.log`
   (или `gh run view <runId> --log-failed`). Лог — в UTF-8; читай через `read`/`Select-String` по ASCII-маркерам
   (`error`, `FAIL`, `Expected`, `Actual`, `exit code`). При TLS timeout/EOF к api.github.com просто повтори запрос.
3. Найди корневую причину (не симптом): Go (`go vet`/`go test`), Flutter (`flutter analyze`/`flutter test`/сборка
   Android/Windows/Web), Docker-сборка Hub, guard-проверки, секреты/переменные workflow.
4. Воспроизведи локально ту же команду (добавь тулчейн в PATH; для Docker/Android-сборок — если доступно, иначе укажи
   ограничение), исправь причину и добавь/обнови тест, покрывающий регрессию, если это баг кода.
5. Прогони локальные проверки (`node scripts/oc-guard.mjs all`, `go vet ./...`, `go test ./...`, `flutter analyze --no-pub`,
   `flutter test --no-pub` — что применимо). Убедись, что `git status` показывает только осмысленные изменения.
6. Если есть remote и пользователь просил пуш — запушь и дождись зелёного CI (`gh run watch <id> --exit-status`); без
   явной просьбы не коммить и не пушь. Отчёт: причина → фикс → доказательство (команда/лог/ссылка на run).
