---
name: "OmniCinema release & CI/CD"
description: "Релиз и CI/CD OmniCinema: версионирование, артефакты (Android Mobile APK armeabi-v7a/arm64-v8a, Android TV Leanback APK, Windows x64 portable/installer, Web/PWA, Docker-образ Go Hub), GitHub Actions, проверка релиза и откат"
---

# Релиз и CI/CD OmniCinema

Требования ТЗ — `docs/05_ROADMAP_TASKS.md` M0 и M6, `docs/02_ARCHITECTURE.md` §1.

## Артефакты релиза (M6)

| Артефакт                | Требования                                                                                                               |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| **Android Mobile APK**  | `flutter build apk --release --split-per-abi` → `armeabi-v7a`, `arm64-v8a`; Android без GMS                              |
| **Android TV APK**      | Leanback compliant: `android.software.leanback`, `android.hardware.touchscreen` not required, TV-баннер, D-Pad-навигация |
| **Desktop Windows x64** | portable/installer (`flutter build windows --release`, упаковка)                                                         |
| **Web / PWA**           | `flutter build web --release` (+ PWA-манифест/иконки), Tizen/WebOS                                                       |
| **Go Hub Docker-образ** | `backend/Dockerfile`, multi-stage сборка, без CGO, без Python                                                            |

(Сборки под Linux/macOS/iOS/Tizen/WebOS — по возможности и в CI на соответствующих раннерах; MVP-набор по ТЗ — в таблице.)

## Версионирование

- Semver `MAJOR.MINOR.PATCH`: патч — исправления, минор — новые фичи, мажор — несовместимые изменения/контракта.
- Версия синхронизируется в `apps/client/pubspec.yaml` (и `version` build number), `README.md`/changelog, теге
  `vX.Y.Z`. Для Go Hub — тег/версия образа (`omnicinema-hub:X.Y.Z`).
- До релиза: `PROGRESS.md` отражает закрытые пункты M0–M6, критерии DoD выполнены.

## CI (GitHub Actions)

- CI workflow (создать при появлении remote/на M0):
  - **hub**: `go vet ./...`, `go test ./...`, `gofmt -l .`, `node scripts/oc-guard.mjs all`;
  - **client**: `flutter pub get`, `dart run build_runner build --delete-conflicting-outputs` (если Drift),
    `flutter analyze --no-pub`, `flutter test --no-pub`;
  - **docker**: сборка `backend/Dockerfile` (на раннере с Docker);
  - **guards**: `node scripts/oc-guard.mjs all`, prettier/syntax-проверки обвязки.
- Release workflow по тегу `v*` / `workflow_dispatch`: собирает артефакты таблицы выше, публикует GitHub Release,
  прикладывает контрольные суммы/размеры.
- Секреты CI (подпись Android, ключи) — только в GitHub Secrets; не логировать и не печатать в артефактах.

## Локальные ограничения этой машины

- Docker отсутствует → сборка образа и `docker compose config` локально **BLOCKED** (выполнять в CI/на машине с Docker).
- Android SDK (platform 37, build-tools 36.0.0, emulator/AVD `bbh_api36*`), JDK 21, Visual Studio Build Tools 2022
  доступны — APK/Windows сборки возможны локально, но релизные артефакты должны быть подтверждены CI.
- `gh` авторизован как `thodstein`; сеть до api.github.com иногда даёт TLS timeout — повтори запрос.

## Процедура релиза

1. Определи версию и обнови её в источниках истины; обнови changelog/README.
2. Полный quality gate: `/check` (guard `all`, `go vet/test`, `flutter analyze/test`, prettier/syntax). Убедись, что
   `git status` чистый (после коммита).
3. Дождись зелёного CI на целевом коммите (`gh run list -L 5`, `gh run watch <id> --exit-status`).
4. Тег `vX.Y.Z` и релиз — **только по явной просьбе пользователя** (commit/push/тег без просьбы не выполнять).
5. После релиза проверь `gh release view <tag> --json assets,body,url`: все артефакты на месте, размеры/суммы
   соответствуют; проверь установку/запуск хотя бы одного артефакта (APK на эмуляторе, Windows exe, образ Hub).
6. Запиши итог в `PROGRESS.md` и `docs/AGENTS-MEMORY.md` (если есть чему научиться).

## Откат и хотфикс

- Хотфикс: ветка/коммит от тега, минимальное исправление + тест на регрессию, патч-версия `X.Y.Z+1`.
- При проблеме релиза — не переписывать историю; выпустить исправленную версию, старые артефакты пометить как
  устаревшие. Не удалять чужие релизы/теги без явной просьбы.
