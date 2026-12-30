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

## CI (GitHub Actions) — реализовано в `.github/workflows/build.yml`

- Триггеры: `push` в `main`, `push` тега `v*`, `pull_request` (только проверки), **`workflow_dispatch`** — кнопка
  **Run workflow** (input `publish`, по умолчанию `true`).
- Job'ы:
  - `meta` — версия из `apps/client/pubspec.yaml` + монотонный build = pubspec build + `GITHUB_RUN_NUMBER` − 1;
  - `guards` — `node scripts/oc-guard.mjs all`, синтаксис плагинов (нужен Node 24 — `actions/setup-node@v7`),
    `prettier --check`;
  - `hub` — `gofmt -l .`, `go vet ./...`, `go test ./...`, `docker build -t omnicinema-hub:ci backend`;
  - `client-test` — `dart format --set-exit-if-changed`, `flutter analyze --no-pub`, `flutter test --no-pub`;
  - `android` — подпись из секретов (`ANDROID_KEYSTORE_BASE64` → `android/app/upload-keystore.jks` +
    `android/key.properties`), сборка встроенного полного Go Hub под `arm64-v8a`/`armeabi-v7a`/`x86_64`
    (`CGO_ENABLED=1`, NDK API 29 clang → `jniLibs/<abi>/libomnicinema_hub.so`), сборка split APK
    (`arm64-v8a`, `armeabi-v7a`), universal APK, Android TV APK (`--dart-define=OMNI_VARIANT=tv`); токены источников
    передаются `--dart-define=OMNI_*` из GitHub Secrets (`TMDB_API_KEY`, `KODIK_TOKEN`, `COLLAPS_TOKEN`,
    `ALLOHA_TOKEN`, `VAULT_TOKEN`);
  - `windows` — Go sidecar `omnicinema-hub.exe` в `Release/`, `flutter build windows --release` с теми же
    `--dart-define=OMNI_*` → `OmniCinema-windows-x64.zip`; приложение автоматически запускает встроенный Hub на
    `127.0.0.1` (без ручной настройки);
  - `web` — `flutter build web --release --no-web-resources-cdn` → `OmniCinema-web-pwa.zip`;
  - `publish` — `scripts/generate_update_manifest.mjs` → `omnicinema_update.json` + `SHA256SUMS.txt`; для main/кнопки
    создаётся **новый релиз** `build-<N>` (заголовок с номером сборки, `--latest`, манифест ссылается на его тег) и
    обновляется rolling-алиас `auto-latest` (prerelease) для совместимости; для тега `vX.Y.Z` — стабильный релиз
    (`--latest`). Манифест публикуется в ветку `updates` (raw.githubusercontent + jsDelivr) с purge; старые релизы
    `build-*` чистятся (остаются 8 последних).
- Секреты CI: `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`
  (заданы в репозитории; локальный бэкап — `C:\Users\thods\.config\omnicinema\`, вне git). Без стабильного ключа
  обновления Android APK поверх установленного приложения не подпишутся. Для встроенного Hub заданы также
  `TMDB_API_KEY`, `KODIK_TOKEN`, `COLLAPS_TOKEN`, `ALLOHA_TOKEN`, `VAULT_TOKEN` (→ `OMNI_*` dart-define).
  `UPDATE_MIRROR_TEMPLATES` (variable) — переопределение списка зеркал (`{url}`).
- Подробности формата манифеста, зеркал и клиентского апдейтера — `docs/08_UPDATES_AND_VPN.md`.
- Проверка релиза: `gh api repos/thodstein/omnicinema/releases?per_page=5 --jq '.[]|{tag_name,published_at,prerelease}'`
  (новый `build-<N>` должен быть Latest; `auto-latest` — rolling-алиас), `gh release view build-<N> --json assets,body`
  (или `vX.Y.Z`), `gh run watch <id> --exit-status`, манифест:
  `curl https://cdn.jsdelivr.net/gh/thodstein/omnicinema@updates/omnicinema_update.json` и
  `https://raw.githubusercontent.com/thodstein/omnicinema/updates/omnicinema_update.json`.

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
