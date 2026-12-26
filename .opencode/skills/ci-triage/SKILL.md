---
name: "GitHub Actions CI triage"
description: "Разбор упавших проверок GitHub Actions OmniCinema через gh CLI: поиск run/job, скачивание лога, диагностика Go/Flutter/Android/Windows/Docker/guard ошибок, повтор до зелёного"
---

# CI-триаж через `gh`

## Диагностика

1. Список запусков и релизов:
   - `gh run list -L 8` (или с фильтром `-w "<workflow>"`);
   - `gh release list -L 10`, `gh release view <tag> --json assets,body,url`.
2. Статус запуска: `gh run view <runId> --json status,conclusion,jobs`; при необходимости — job id.
3. Лог упавшего job'а:
   - `gh run view <runId> --log-failed` (после завершения run);
   - `gh api repos/<owner>/<repo>/actions/jobs/<jobId>/logs > fail.log` (можно во время run).
     Лог в UTF-8; консоль PowerShell может искажать кириллицу — читай файл через `read` или ищи ASCII-маркеры
     (`error`, `FAIL`, `Expected`, `Actual`, `--- FAIL`, `exit code`, `Exception`).
4. Сеть до `api.github.com` периодически даёт TLS timeout/EOF — просто повтори запрос через несколько секунд.
5. `gh` авторизован как `thodstein`; remote может отсутствовать — тогда CI-проверки BLOCKED, работай локально.

## Типовые причины и что смотреть

| Симптом                      | Где искать причину                                                                                            |
| ---------------------------- | ------------------------------------------------------------------------------------------------------------- |
| `go vet`/`go test` FAIL      | сначала локально `go test ./...`; читай `--- FAIL: TestName` и стек; проверь таймауты/горутины/гонки          |
| `gofmt -l` не пуст           | `gofmt -w` на изменённые файлы; не форматируй сгенерированные файлы                                           |
| `flutter analyze` issues     | локально `flutter analyze --no-pub`; исправлять все error/warning/info                                        |
| `flutter test` падает        | `flutter test --no-pub <файл>`; проверь детерминизм (время, рандом, сеть, temp-каталоги)                      |
| Drift/build_runner конфликт  | `dart run build_runner build --delete-conflicting-outputs`, закоммить сгенерированные файлы                   |
| Android build failed         | лог Gradle/Kotlin/манифеста; JDK 21; `compileSdk`/`minSdk`/`targetSdk`; Leanback-требования для TV APK        |
| Windows desktop build failed | Visual Studio Build Tools/CMake; кодировка; путь без спецсимволов                                             |
| Docker build failed          | `backend/Dockerfile` (multi-stage, без CGO/Python), контекст `./backend`; локально Docker может отсутствовать |
| guard/CI step failed         | `node scripts/oc-guard.mjs all` локально; чини причину (структура/манифест/openapi/заглушки/секреты)          |
| Release не содержит артефакт | шаг сборки/загрузки в release workflow; имя файла/путь; `gh release view <tag> --json assets`                 |

## После исправления

1. Воспроизведи команду локально, исправь корневую причину (не симптом), добавь тест на регрессию, если это баг кода.
2. Прогони полный локальный набор (`/check` или `project.verify`) до зелёного.
3. Если есть remote и пользователь просил пуш — запушь и дождись завершения: `gh run watch <id> --exit-status`
   (или `--interval 20`). Все job'ы должны быть `success`.
4. Если CI остаётся красным после исправлений — приложи выдержку из лога и точную причину.

## Гигиена

- Не коммить временные логи (`fail.log` и т.п.) — удаляй после разбора.
- Не пушь тег/релиз, пока CI на коммите не зелёный.
- Коммит/пуш/тег/релиз — только по явной просьбе пользователя.
