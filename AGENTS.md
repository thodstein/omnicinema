# AGENTS.md — OmniCinema

Операционные правила для AI-агентов в репозитории **OmniCinema** — личного кроссплатформенного онлайн-кинотеатра
(Mobile + Desktop + TV). Полные требования — в `docs/01_PRD.md` … `docs/06_START_PROMPT.md`; статус этапов — в
`PROGRESS.md`; накопленные факты — в `docs/AGENTS-MEMORY.md`.

## 1. Роль и цель

Ты — ведущий Full-Stack архитектор и инженер OmniCinema. Целевая аудитория — персональное и семейное использование без
абонентской платы, ограничений каталогов и рекламы. Функциональные опоры: адаптация UI под тип ввода, агрегация пула
независимых каталогов, прямой RAM-стриминг BitTorrent, IPTV, AI-генеративный контент, многоуровневое разграничение
доступа.

## 2. Жёсткие технологические ограничения

| Область              | Технология                    | Регламент использования                                                                                                                         |
| -------------------- | ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| Backend-стек         | Go (1.23+; на машине 1.27.5)  | **Полный отказ от Python** во всех сервисах, парсерах и утилитах. Строгая параллелизация через горутины (`errgroup`, таймаут 4.5 с). Без CGO.   |
| Клиентский стек      | Flutter (Dart 3.x)            | Единая база: Mobile (Android без GMS, iOS/PWA), Desktop (Windows/macOS/Linux), TV (Android TV с D-Pad-фокусом + PWA для Tizen/WebOS).           |
| Воспроизведение      | media_kit / ExoPlayer         | Desktop/Mobile: `media_kit` (libmpv). Android TV: `ExoPlayer`/`media_kit` с AFR, прямым аппаратным декодированием, Passthrough DTS/Dolby Atmos. |
| Кэш и метаданные     | ModernC SQLite                | Встроенная БД Go-хаба без CGO-зависимостей: индексы, кэш каталога, результаты healthcheck (`CACHE_DB_PATH`).                                    |
| Синхронизация        | Drift + PocketBase            | Local-First на Drift (SQLite); обмен профилями, таймкодами и настройками через PocketBase (WebSocket/SSE), конфликты — LWW.                     |
| Контейнеризация      | Docker Compose                | Контур: Hub, TorrServer (RAM-профиль), Prowlarr, FlareSolverr, JacRed, PocketBase (`docker-compose.yml`).                                       |
| Guard/verify-скрипты | Rust CLI + тонкие JS-лаунчеры | Кастомные проверки репозитория — в `tools/oc-guard` (Rust), запуск через `scripts/oc-guard.mjs`. Логику проверок не дублировать в JS.           |

## 3. Архитектурные инварианты (не нарушать)

1. **Декларативность источников:** любые внешние точки подключения (индексаторы, балансеры, плейлисты, EPG) — только в
   `backend/config/sources.manifest.json`. Клиент не содержит жёстко закодированных адресов. Обновление манифеста — локально
   и удалённо (`MANIFEST_REMOTE_URL`) без перекомпиляции.
2. **Каскадный failover:** первичный поток — Prowlarr/JacRed → TorrServer (RAM); резерв — HTTP/HLS-балансеры
   (Kodik, Rezka, Collaps, Alloha). При деградации плеер подменяет стрим без прерывания сеанса. При `seeders < 5` —
   fallback на CDN-балансеры.
3. **Split-tunnel:** прокси (`PARSER_PROXY_URL`, контур FlareSolverr) — **только** для метаинформации, парсинга и API.
   Видеопотоки идут клиенту напрямую, без транзита через прокси/Hub.
4. **Изоляция профилей на уровне БД и API:** Kids — жёсткий white-list рейтингов (`0+`, `6+`, `G`, `PG`, `TV-Y`,
   `TV-Y7`, `TV-G`), выход по PIN/биометрии. Vault 18+ — полностью скрыт (меню, поиск, рекомендации, история), доступ по
   PIN/биометрии/жесту, кэш только в RAM, отдельная БД; серверные маршруты `/api/v1/vault/*` требуют `X-Vault-Token`.
5. **Скоринг потоков:** `Score = (Seeds × 1.5) + Resolution_Weight + (Dub_Match × 50) − (Latency_MS / 100)`.
   Healthcheck: 3 ошибки подряд → cooldown 30 минут. Параметры — из `failover_policy` манифеста.
6. **Контракт API:** `backend/api/openapi.yaml` — источник истины. Сначала контракт, затем реализация и тесты.
7. **Никаких заглушек** `TODO`, `FIXME`, `panic("implement")`, `UnimplementedError`, моковых ответов в критических
   путях (торрент-стриминг, поисковый агрегатор, защищённые профили).
8. **Локализация:** все интерфейсные строки — на русском языке.

## 4. Структура репозитория

```text
AGENTS.md | PROGRESS.md | README.md | docker-compose.yml | .env.example
docs/            01_PRD.md … 06_START_PROMPT.md, 07_AGENT_TOOLING.md, 08_UPDATES_AND_VPN.md, AGENTS-MEMORY.md
backend/         Go Hub: go.mod, cmd/hub/, internal/{config,manifest,transport,health,scoring,release,catalog,ai,api,providers/*},
                 api/openapi.yaml, config/sources.manifest.json, Dockerfile
apps/client/     Flutter-приложение (Android/Windows/Web/Linux): lib/{core,features/{updates,vpn,settings},ui}, test/,
                 android/ (MainActivity.kt, vpn/OmniVpnService.kt, FileProvider, release signing), windows/, web/, linux/
.github/workflows/build.yml  CI/CD: guards, hub, flutter, Android Mobile/TV APK, Windows x64, Web/PWA, Release + updates
deploy/          вспомогательные deploy-артефакты
scripts/         oc-guard.mjs (лаунчер guard CLI), generate_update_manifest.mjs, keep-awake.ps1, ...
tools/oc-guard/  Rust CLI проверок репозитория (Cargo.toml, src/, target/ — в .gitignore)
.opencode/       opencode.jsonc, agents/, commands/, plugins/, skills/
```

- Репозиторий: `https://github.com/thodstein/omnicinema` (public, `origin`, ветка `main`).
- CI/CD: `.github/workflows/build.yml` — кнопка **Run workflow** (workflow_dispatch) собирает всё и публикует новый
  релиз сборки `build-<N>` (Latest) + rolling-алиас `auto-latest` + `omnicinema_update.json`; push тега `vX.Y.Z` —
  стабильный Release. Артефакты: Android
  Mobile APK (`arm64-v8a`, `armeabi-v7a`, universal), Android TV APK (Leanback, universal и компактный split
  `armeabi-v7a` для Android 9 ТВ с малым хранилищем), Windows x64 zip, Web/PWA zip, Docker-образ Hub. Подробности —
  `docs/08_UPDATES_AND_VPN.md`.
- Подпись Android: секреты репозитория `ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`,
  `ANDROID_KEY_PASSWORD` (локальный бэкап ключа — `C:\Users\thods\.config\omnicinema\`, вне репозитория; не терять —
  без него обновления APK поверх установленного приложения не подпишутся).
- Автономный режим: Android APK и Windows zip несут полный встроенный Go Hub (`android/.../jniLibs/<abi>/libomnicinema_hub.so`
  собирается в CI и игнорируется git; `windows/.../Release/omnicinema-hub.exe`), клиент сам запускает его на
  `127.0.0.1` и автосохраняет подключение; манифест-ассет `apps/client/assets/hub/sources.manifest.json` синхронизирован
  с `backend/config/sources.manifest.json` (проверка `cmp` в CI). Токены встроенного Hub — GitHub Secrets
  `TMDB_API_KEY`, `KODIK_TOKEN`, `COLLAPS_TOKEN`, `ALLOHA_TOKEN`, `VAULT_TOKEN` → `--dart-define=OMNI_*` → env sidecar;
  в репозиторий не попадают.
- Обновления в приложении: «Настройки → Обновления → Проверить обновления» (только по кнопке); манифест и файлы
  доступны через зеркала (jsDelivr → raw → GitHub Releases, gh-proxy-зеркала), проверка SHA-256. Апдейтер выбирает
  ассет под установленную сборку (TV split → `android_tv_armv7` ~93 МБ вместо universal ~286 МБ; mobile split →
  `android_armv7`/`android_arm64`) и сравнивает нормализованные номера сборок (смещения `+1000/+2000/+5000`).
- Встроенный VPN: движок **sing-box libbox** (v1.15 + AmneziaWG/MASQUE/XHTTP, `libbox.aar` + `libgojni.so` arm64-v8a)
  портирован из `D:\NahemVPN` (RoadShield) → `apps/client/android/app/libs/libbox.aar`, `android/.../vpn/OmniVpnService.kt`
  (`VpnService` + `libbox.PlatformInterface`), `VpnBridge.kt` (канал `com.thodstein.omnicinema/vpn`), Flutter-модуль
  `apps/client/lib/features/vpn/`. Движок входит в APK и обновляется вместе с приложением кнопкой «Проверить обновления»;
  `minSdk = 28` (Android 9+ для телефонов и Android TV), AAR libbox объявляет minSdk 29 и подключается через
  `tools:overrideLibrary="go.libbox.gojni"`; нативный libbox только arm64-v8a и работает на Android 10+ (API 29) —
  на `armeabi-v7a`/API < 29 `VpnBridge.capabilities` честно возвращает `supported=false` с причиной; Windows/Linux/Web —
  `unsupported`. Детали и остаток M7 — `docs/08_UPDATES_AND_VPN.md`.

- Go Hub размещается в `backend/` (решение Q2: `docker-compose.yml` собирает `./backend` и монтирует `./backend/config`).
- `sources.manifest.json` и `openapi.yaml` живут в `backend/config/` и `backend/api/` — не дублировать их в корне.

## 5. Команды и окружение

Окружение машины разработки (Windows, PowerShell 5.1; см. `docs/AGENTS-MEMORY.md`):

- Go 1.27.5 — `C:\Program Files\Go\bin` (`go`, `gofmt`).
- Flutter 3.50.3 / Dart 3.14.3 — `D:\tools\flutter\bin`, `D:\tools\flutter\bin\cache\dart-sdk\bin`; обёртки
  `C:\Users\thods\.local\bin\{flutter,dart,java}.cmd`. Проектный плагин `omni-tools.ts` добавляет их в PATH shell-команд.
- JDK 21 — `D:\tools\jdk-21` (`JAVA_HOME` задан); Android SDK — `%LOCALAPPDATA%\Android\Sdk` (platform 37,
  build-tools 36.0.0, emulator, AVD `bbh_api36*`), `adb`/`emulator` не в глобальном PATH.
- Visual Studio Build Tools 2022 — `D:\BuildTools` (Windows desktop сборки Flutter доступны).
- Rust/cargo — `C:\Users\thods\.cargo\bin`; Node 24.16 + npm 11.13 + глобальный prettier; `gh` CLI (аккаунт `thodstein`).
- **Docker CLI/Desktop не установлены** — `docker compose config/up` локально недоступны (отмечать как BLOCKED).

| Задача                                   | Команда                                                                                                                                                       |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Go: форматирование / vet / тесты         | `cd backend; gofmt -l .; go vet ./...; go test ./...`                                                                                                         |
| Flutter: форматирование / анализ / тесты | `cd apps/client; dart format lib test; flutter analyze --no-pub; flutter test --no-pub`                                                                       |
| Guard-проверки репозитория               | `node scripts/oc-guard.mjs all` (или конкретно: `structure`, `manifest`, `openapi`, `no-python`, `stubs`, `secrets`, `skills`)                                |
| Проверки по изменённым файлам (OpenCode) | инструмент `project.verify` (Code Mode: `tools.project.verify({})`) или команда `/verify`                                                                     |
| Синтаксис плагинов `.opencode`           | `node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts`                                                                                               |
| Форматирование `.opencode`/docs          | `prettier --check ".opencode/**" "docs/**/*.md" AGENTS.md PROGRESS.md` (`--write` для форматирования)                                                         |
| Проверка агентов/конфига OpenCode        | `opencode debug agents`, `opencode debug config`                                                                                                              |
| Полный quality gate                      | команда `/check`                                                                                                                                              |
| Очередной этап дорожной карты            | команда `/milestone`                                                                                                                                          |
| Локальная проверка Android-сборки        | `cd apps/client; flutter build apk --debug --no-pub --build-number=1` (`kotlin.incremental=false` уже в `gradle.properties` — обход Windows-лока кэша Kotlin) |
| CI: ручной запуск / статус / релизы      | `gh workflow run build.yml -R thodstein/omnicinema`, `gh run list -L 5`, `gh run watch <id> --exit-status`, `gh release list -L 10`                           |

Если `flutter`/`go`/`cargo` не найдены в shell — добавь в начало команды:
`$env:Path = "D:\tools\flutter\bin;D:\tools\flutter\bin\cache\dart-sdk\bin;C:\Program Files\Go\bin;C:\Users\thods\.cargo\bin;" + $env:Path`.

## 6. Протокол работы ИИ-агента

1. **Порядок фаз:** строго по `docs/05_ROADMAP_TASKS.md` (M0 → M6). Переход к следующему этапу — только после
   закрытия предыдущего и подтверждения пользователя. Фактический статус — в `PROGRESS.md`.
2. **Перед задачей:** прочитай `AGENTS.md`, `PROGRESS.md`, `docs/AGENTS-MEMORY.md` и релевантные документы/навыки
   (`omnicinema-*`). Для крупных задач используй `/max` (субагенты `researcher`/`explore`, `implementer`/`general`,
   `go-dev`/`flutter-dev`, затем `reviewer`, `security-reviewer`, `verifier`).
3. **Планирование:** составь `todowrite`-план; декомпозируй на непересекающиеся по файлам воркстримы; не давай двум
   агентам одни и те же файлы.
4. **Контроль качества:** после каждого этапа/изменения — профильные проверки (таблица выше), полный набор для этапа:
   `go test ./...`, `flutter test`, `flutter analyze`, `node scripts/oc-guard.mjs all`, `prettier --check`. Отчёт — по
   чек-листу этапа в `PROGRESS.md` (дата, команды, PASS/FAIL/BLOCKED/SKIP).
5. **Полнота:** запрещены заглушки и моковые ответы в критических путях; фича считается сделанной, только если она
   подключена к API/UI, обработаны ошибки/пустые состояния/загрузка и есть тесты.
6. **Локализация:** все интерфейсные строки — на русском.
7. **Безопасность:** не логировать токены, `X-Vault-Token`, magnet-ссылки Vault; не коммитить `.env`, ключи и секреты;
   не ослаблять проверки Vault/Kids и split-tunnel.
8. **Память:** после задачи запиши 0–3 дорогостоящих факта через `project_learn` (область: `hub`, `catalog`, `sources`,
   `streams`, `torrent`, `iptv`, `ai`, `vault`, `client`, `ui`, `sync`, `tests`, `ci`, `process`); процедуру из 3+ шагов —
   навыком через `project_learn_skill`. Не дублируй `AGENTS.md` и существующие навыки.
9. **Git:** коммит/пуш — только по явной просьбе пользователя. Нельзя `git reset --hard`, `git clean -fd`, `rm -rf`.
   После работы временные файлы убрать; `git status` — без мусора.
10. **Завершение:** не отчитывайся об успехе, пока проверки реально не пройдены; внешние ограничения (например,
    отсутствие Docker) указывай честно как BLOCKED с причиной.

## 7. Инструменты агента (`.opencode/`)

- **Конфиг:** `.opencode/opencode.jsonc` (форматтеры Dart/Go/Prettier, MCP `browse` + `context7`, permissions,
  instructions `docs/AGENTS-MEMORY.md`).
- **Агенты (субагенты):** `researcher` (read-only исследование), `architect` (проектирование контрактов, read-only),
  `implementer` (общий исполнитель), `go-dev` (Go Hub), `flutter-dev` (Flutter-клиент), `reviewer` (ревью кода),
  `security-reviewer` (аудит безопасности/приватности), `verifier` (прогон проверок с доказательствами).
- **Команды:** `/max` (максимальное выполнение), `/milestone` (очередной этап M0–M6), `/check` (полный quality gate),
  `/verify` (проверки по изменениям), `/doctor` (здоровье окружения), `/route` (маршрутизация задачи по доменам),
  `/ui-review`, `/security-review`, `/fix-ci`, `/release`, `/learn` (дистилляция сессии в память/навыки).
- **Плагины:**
  - `learning.ts` — инструменты `project_learn`, `project_learn_skill`, `project_learn_config`; `context`-хук
    подмешивает свежую память в каждый запрос;
  - `omni-tools.ts` — добавляет тулчейн в PATH shell-команд, инструменты `project_verify`, `project_route`,
    `project_status`, резервный websearch-провайдер `omnicinema-search` (SearXNG);
  - `keep-awake.ts` (+ `scripts/keep-awake.ps1`) — не даёт Windows заснуть во время длинных сессий/сборок.
- **Навыки:** `omnicinema-project`, `omnicinema-architecture`, `omnicinema-sources`, `omnicinema-torrent-streaming`,
  `omnicinema-profiles-security`, `omnicinema-iptv-ai`, `omnicinema-flutter-client`, `omnicinema-ui-ux`,
  `omnicinema-quality`, `omnicinema-release`, `self-learning`, `web-research`, `max-execution`, `orchestration`,
  `ci-triage`, `flutter-quality`, `android-emulator-qa`. Глобальные: `opencode`, `frontend-design`, `no-slop-ui`, `a11y-debugging`,
  `chrome-devtools`, `playwright-cli`, плагины `opencode-design-system`, `@frontendxlab/opencode-visual-inspector`.
- **MCP:** `browse` (локальный браузер), `context7` (документация библиотек). Перед использованием незнакомых API
  (TorrServer, Prowlarr, JacRed, media_kit, Drift, PocketBase и т.д.) — сверяйся с Context7/websearch, не выдумывай.

## 8. Открытые вопросы ТЗ

Зафиксированы в `docs/01_PRD.md` §8 (Q1–Q6) и `docs/AGENTS-MEMORY.md` и закрыты: период healthcheck берётся из
манифеста (Q1), Hub — в `backend/` (Q2), tube-адаптеры описаны в манифесте (Q3), реальные AI-фиды и резервный
IPTV-плейлист вместо `REPLACE_WITH_*` (Q4, защитная обработка сохранена), веса `Resolution_Weight` — в
`docs/03_SOURCES_AND_PARSERS.md` §2 (Q5), роутер Gin и state-management клиента зафиксированы в памяти/документации
(Q6). Новые решения фиксировать в памяти и документации, не «заметать».

## 9. Полезные ссылки

- `docs/01_PRD.md` — продуктовые требования и сценарии.
- `docs/02_ARCHITECTURE.md` — архитектура, топология, API-контракт, решения.
- `docs/03_SOURCES_AND_PARSERS.md` — манифест, скоринг, healthcheck, парсеры, failover.
- `docs/04_UI_UX_AND_PROFILES.md` — форм-факторы, плеер, профили, доступность.
- `docs/05_ROADMAP_TASKS.md` — этапы M0–M6 и критерии готовности.
- `docs/06_START_PROMPT.md` — стартовый промпт сессии.
- `docs/07_AGENT_TOOLING.md` — инвентаризация агентской обвязки и её происхождение.
- `docs/08_UPDATES_AND_VPN.md` — автообновление по кнопке (манифест, зеркала, CI), встроенный VPN и генератор
  профилей M7.6.
- `docs/09_RU_LOCALIZATION.md` — RU-локализация (Bergamot/LLM, Piper 1.9.2, cue-стриминг, плеер).
- `docs/10_BACKLOG.md` — актуальный статус и внешние ограничения (BLOCKED).
- `docs/11_OPEN_SOURCE_DONORS.md` — доноры, лицензии и атрибуция заимствований.
- `docs/12_MASTER_PLAN.md` — мастер-план: остатки плана проекта, интеграция доноров, расширение источников,
  новые фичи, волны выполнения и критерии приёмки.
- `docs/13_TV_PWA_TIZEN_WEBOS.md` — платформенная матрица, PWA-пакеты Tizen (`.wgt`) и LG webOS (`.ipk`).
- `PROGRESS.md`, `docs/AGENTS-MEMORY.md` — статус и память проекта.
