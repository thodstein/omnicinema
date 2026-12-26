---
description: Подготовить релиз OmniCinema (версия, проверки, артефакты CI: APK Mobile/TV, Windows x64, PWA, Docker Hub)
---

Подготовь релиз OmniCinema по навыку `omnicinema-release`. Что релизить (если указано): $ARGUMENTS

1. Определи версию (semver: патч — исправления, минор — новые фичи, мажор — несовместимые изменения) и проверь
   согласованность версии во всех местах (`apps/client/pubspec.yaml`, `backend/`, changelog/README, теги).
2. Убедись, что `PROGRESS.md` и критерии M0–M6 (для релизных вех — M6) закрыты; прогони полный quality gate:
   `node scripts/oc-guard.mjs all`, `go vet ./...`, `go test ./...`, `flutter analyze --no-pub`, `flutter test --no-pub`,
   prettier/syntax-проверки обвязки (см. `/check`).
3. Проверь CI/CD workflow: Android Mobile APK (split `armeabi-v7a`/`arm64-v8a`), Android TV APK (Leanback compliant),
   Desktop Windows x64 (portable/installer), Web/PWA, Docker-образ Go Hub (`backend/Dockerfile`). Артефакты — из CI
   (локальные сборки не заменяют CI).
4. После зелёного CI на целевом коммите — тег версии и релиз с артефактами (только по явной просьбе пользователя:
   commit/push/тег/релиз без неё не выполняй).
5. Дождись завершения release-workflow (`gh run list`, `gh run view <id> --json status,conclusion,jobs`,
   `gh run watch <id> --exit-status`), проверь `gh release view <tag> --json assets,body,url`: все артефакты на месте,
   контрольные суммы/размеры совпадают.
6. Обнови `README.md`/`PROGRESS.md`/память проекта. Отчёт: версия, ссылка на CI-run и релиз, список артефактов, честные
   ограничения (что не удалось проверить локально).
