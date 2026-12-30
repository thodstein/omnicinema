# OmniCinema — Обновления приложения и фундамент встроенного VPN

> Дополнение к ТЗ (запрос владельца от 2026-12-26): автообновление по явной кнопке во всех версиях приложения с
> зеркалами (работает без VPN) и фундамент встроенного VPN. Документ описывает контракты, зеркала, CI/CD и границы
> готовности.

## 1. Автообновление по явной кнопке

### 1.1 Принципы

- **Только по явной кнопке.** «Настройки → Обновления → Проверить обновления». Никаких фоновых авто-загрузок и скрытых
  установок.
- **Работает без VPN.** Манифест обновлений и файлы сборок доступны через цепочку источников: CDN-зеркало (jsDelivr) →
  raw GitHub (`updates`-ветка) → GitHub Releases; для файлов — основной URL GitHub Releases и список зеркал
  (`gh-proxy.com`, `ghproxy.net`, `ghfast.top` по умолчанию; переопределяется переменной репозитория
  `UPDATE_MIRROR_TEMPLATES` и `--dart-define=OMNI_UPDATE_MIRROR_TEMPLATES`).
- **Целостность.** Для каждого файла в манифесте указаны `size` и `sha256`; приложение проверяет оба параметра и при
  ошибке пробует следующее зеркало.
- **Подпись и каналы.** Манифест подписывается Ed25519-ключом в CI (`signature: {algorithm, key_id, value}` над
  каноническим JSON без поля `signature`), клиент проверяет подпись по встроенному публичному ключу
  (`app_config.dart` / `OMNI_UPDATE_PUBLIC_KEYS`) и отклоняет неподписанные/подделанные манифесты
  (`OMNI_UPDATE_REQUIRE_SIGNATURE`). Приватный ключ — только в GitHub Secrets `UPDATE_SIGNING_PRIVATE_KEY` и в
  локальном бэкапе `C:\Users\thods\.config\omnicinema\update_signing_key.pem` (вне репозитория; потеря ключа
  потребует ротации публичного ключа в сборке). Поле `channel` (`beta` для сборок main `build-<N>` и их зеркала
  `auto-latest`, `stable` для тегов `v*`) позволяет выбирать канал в настройках: «Бета (сборки main)» по умолчанию
  принимает beta+stable, «Стабильные релизы» — только stable.
- **Все версии приложения.** Android Mobile (universal APK), Android TV (Leanback APK), Windows x64 (zip), Web/PWA
  (кнопка открывает ссылку на скачивание в новой вкладке и предлагает обновить файлы PWA).

### 1.2 Формат `omnicinema_update.json`

Генерируется `scripts/generate_update_manifest.mjs` в publish-job и публикуется:

1. в GitHub Release: **новый релиз каждой сборки** `build-<N>` (метка Latest, канал beta) для main/ручного запуска,
   а также `vX.Y.Z` — стабильный релиз по тегу; rolling-алиас `auto-latest` (prerelease) обновляется тем же набором
   артефактов для совместимости постоянных ссылок и fallback-манифеста;
2. в ветку `updates` (единственный файл `omnicinema_update.json`) — для `raw.githubusercontent.com` и `cdn.jsdelivr.net`
   (после push CI вызывает purge jsDelivr, чтобы CDN не отдавал старый манифест);
3. в `SHA256SUMS.txt` релиза.

```json
{
  "format": 1,
  "version": "0.1.0",
  "build": 2,
  "channel": "beta",
  "release_tag": "build-2",
  "released_at": "2026-12-26T12:00:00Z",
  "notes": "OmniCinema 0.1.0 (сборка 2)…",
  "signature": {
    "algorithm": "ed25519",
    "key_id": "omnicinema-1",
    "value": "base64(Ed25519(canonicalJson(manifest без signature)))"
  },
  "assets": {
    "android": {
      "file_name": "OmniCinema-android-universal.apk",
      "size": 123456789,
      "sha256": "…",
      "url": "https://github.com/thodstein/omnicinema/releases/download/build-2/OmniCinema-android-universal.apk",
      "mirrors": ["https://gh-proxy.com/https://github.com/…", "…"]
    },
    "android_arm64": { "…": "OmniCinema-android-arm64-v8a.apk" },
    "android_armv7": { "…": "OmniCinema-android-armeabi-v7a.apk" },
    "android_tv": { "…": "OmniCinema-android-tv.apk" },
    "windows": { "…": "OmniCinema-windows-x64.zip" },
    "web": { "…": "OmniCinema-web-pwa.zip" }
  }
}
```

Ключи `assets`: `android` (universal APK — используется апдейтером на Mobile), `android_arm64`/`android_armv7` (split
APK для ручной установки), `android_tv` (TV-вариант, `OMNI_VARIANT=tv`), `windows`, `web` (при наличии файла в
`dist/` — остальные ключи опускаются).

### 1.3 Логика клиента (`apps/client/lib/features/updates/`)

- `AppConfig.manifestUrls` — порядок источников манифеста: jsDelivr → raw.githubusercontent → Releases (`auto-latest` →
  `latest`, где `latest` указывает на свежий релиз `build-<N>`). Переопределяется
  `--dart-define=OMNI_UPDATE_MANIFEST_URLS=a,b`.
- `UpdateService.checkForUpdates(channel:)` — опрашивает все источники манифеста **параллельно** (таймаут 8 с на
  источник), проверяет Ed25519-подпись (`update_signature.dart`, канонический JSON `update_canonical.dart` совпадает
  с `canonicalJson` в `scripts/generate_update_manifest.mjs`), фильтрует по выбранному каналу и выбирает самый свежий
  валидный манифест. Это защищает от устаревшего кэша CDN (jsDelivr может ещё отдавать предыдущую сборку), от
  блокировки отдельных зеркал и от подмены манифеста (неподписанный/с изменёнными полями отклоняется).
  `updateAvailable` считается по версиям: сначала semver (`version`), при равной версии — числовой `build` (если
  известны оба). Semver приоритетнее, потому что split APK получают ABI-смещение `versionCode` (например, 1003 для
  build 3), а universal APK апдейтера — чистый build.
- `UpdateService.downloadAndInstall()` — кандидаты URL: основной URL → зеркала из манифеста → зеркала из шаблонов
  (`{url}`). Скачивание потоковое (прогресс), проверка размера и SHA-256, затем платформенная установка:
  - **Android/TV:** файл `omnicinema-update.apk` во временный каталог → MethodChannel
    `com.thodstein.omnicinema/updater.installApk` → `FileProvider` + системный установщик пакетов (`REQUEST_INSTALL_PACKAGES`;
    при необходимости приложение открывает настройки «Установка неизвестных приложений»). Fallback — открыть ссылку на
    скачивание в браузере.
  - **Windows/Linux:** файл сохраняется в «Загрузки» (или temp), открывается Проводником; пользователь распаковывает
    portable-архив и заменяет файлы.
  - **Web/PWA:** открывается ссылка на скачивание в новой вкладке.
- `UpdateController` — состояния: `idle → checking → available | upToDate | error`; `available → downloading → done |
error`; прогресс в процентах; русские сообщения об ошибках (включая перечень недоступных источников); выбранный канал
  обновлений (`UpdateChannel.beta` по умолчанию / `UpdateChannel.stable`) сохраняется в `SharedPreferences`
  (`updates.channel`) и переключается чипами в карточке «Обновления».
- Подпись Android-сборок: CI подписывает release APK ключом из секретов репозитория
  (`ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`). Без стабильного
  ключа Android не установит обновление поверх старой версии — секреты обязательны для обновляемых сборок.

### 1.4 CI/CD (`.github/workflows/build.yml`)

- **Кнопка «Run workflow»** (`workflow_dispatch`, `publish=true` по умолчанию): полная сборка + публикация **нового
  релиза `build-<N>`** (заголовок «OmniCinema 0.1.0 (сборка N)», метка Latest, все артефакты и подписанный манифест),
  обновление rolling-алиаса `auto-latest` и манифеста в ветке `updates`.
- **Push тега `vX.Y.Z`** — стабильный GitHub Release (`--latest`) с теми же артефактами.
- **Push в `main`** — сборка + новый релиз `build-<N>` и обновление `auto-latest`; **PR** — только проверки, без
  публикации. Старые релизы `build-*` автоматически чистятся (остаются 8 последних; `auto-latest` и стабильные теги не
  затрагиваются).
- Job'ы: `meta` (версия и монотонный build = build из pubspec + номер запуска − 1), `guards` (Rust guard CLI, синтаксис
  плагинов, prettier), `hub` (gofmt, go vet, go test, `docker build backend`), `client-test` (dart format, flutter
  analyze/test), `android` (split APK + universal APK + TV APK), `windows` (zip), `web` (PWA zip с локальным CanvasKit),
  `publish` (новый релиз `build-<N>` + алиас `auto-latest` + `omnicinema_update.json` + `SHA256SUMS.txt` + ветка
  `updates` + purge jsDelivr + очистка старых `build-*`).
- Версия берётся из `apps/client/pubspec.yaml`; номер сборки монотонно растёт с каждым запуском, поэтому установленное
  приложение видит новые сборки как обновление.

## 2. Фундамент встроенного VPN

### 2.1 Назначение

Встроенный VPN нужен для двух сценариев:

1. **Безопасный доступ к домашнему Hub снаружи** (WireGuard-туннель до домашней сети/VPS: клиент подключается к Hub по
   LAN-адресу через туннель, не открывая Hub в интернет).
2. **Маршрутизация трафика устройства** через собственный VPN-сервер (WireGuard/AmneziaWG) для обхода блокировок и
   приватности. Это не заменяет split-tunnel парсеров на Hub (`PARSER_PROXY_URL`) — они дополняют друг друга.

### 2.2 Движок VPN (портирован из NahemVPN / RoadShield)

Движок — **sing-box libbox** (v1.15.0-alpha.13 + AmneziaWG + MASQUE + XHTTP, сборка `wireguard,utls,clash_api,awg`),
взятый из проекта `D:\NahemVPN` (`app/libs/libbox.aar`, `app/vpn/RoadShieldVpnService.kt`) вместе с нативным
`libgojni.so`. AAR лежит в `apps/client/android/app/libs/libbox.aar` (arm64-v8a) и входит в APK, поэтому **движок
обновляется вместе с приложением** той же кнопкой «Проверить обновления» (Настройки → Обновления): новый APK = новая
версия движка; в карточке VPN отображаются имя и версия движка.

| Слой           | Артефакт                                                                    | Что делает                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| -------------- | --------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Движок (AAR)   | `apps/client/android/app/libs/libbox.aar`                                   | Нативный sing-box libbox: AmneziaWG, WireGuard, VLESS/Reality, MASQUE, XHTTP, Clash API, TUN; `libgojni.so` только arm64-v8a (как в NahemVPN); `implementation(files("libs/libbox.aar"))`, `minSdk = 29` (Android 10+)                                                                                                                                                                                                                                                                  |
| Android-сервис | `android/.../vpn/OmniVpnService.kt`                                         | Реальный `VpnService` + `libbox.PlatformInterface`: `Libbox.setup(SetupOptions)`, `Libbox.newCommandServer(...)`, `startOrReloadService(configJson, OverrideOptions)`, `openTun(TunOptions)` (адреса/маршруты/DNS/MTU через `VpnService.Builder`, `addDisallowedApplication(packageName)`), `autoDetectInterfaceControl` → `protect(fd)`, мониторинг default-интерфейса, foreground-уведомление с кнопкой «Отключить», состояния `disconnected/connecting/connected/error`, `lastError` |
| Мост           | `vpn/VpnBridge.kt`, `vpn/MainActivity.kt`                                   | Канал `com.thodstein.omnicinema/vpn`: `capabilities` (`supported=true`, `engineReady=true`, `engine`, `engineVersion`), `status`, `lastError`, `prepare` (`VpnService.prepare` + consent через `onActivityResult`), `connect` (sing-box JSON → foreground `OmniVpnService`), `disconnect`                                                                                                                                                                                               |
| Flutter-модели | `lib/features/vpn/vpn_models.dart`                                          | `VpnState`, `VpnCapabilities` (включая `engine`/`engineVersion`), `VpnConfig`, `SingBoxConfigParser` — валидация sing-box JSON (`outbounds` непустой массив, `inbounds` — массив при наличии), русские ошибки; в `summary` попадают только теги outbounds, без ключей/UUID                                                                                                                                                                                                              |
| Контроллер     | `lib/features/vpn/vpn_controller.dart`                                      | Хранение профиля (`flutter_secure_storage`, ключ `vpn.singbox_config`), статус, consent, подключение с опросом состояния сервиса (до 10×300 мс), `refreshStatus` («Обновить статус»), отключение, честные ошибки движка (`lastError`), статические предупреждения об утечках DNS (`vpn_analysis.dart`), проверка связности Hub (`vpn_hub_probe.dart`) с подсказкой про локальную сеть                                                                                                   |
| Desktop        | `lib/features/vpn/vpn_desktop_{core,io}.dart`                               | Windows/Linux: sidecar `sing-box run -c <temp config>` + loopback `mixed` inbound (`127.0.0.1:<free port>`), системный прокси (Windows WinINET registry + refresh, Linux GNOME gsettings), сохранение состояния для восстановления после аварии, удаление temp-config, `OMNI_SINGBOX_BIN`/PATH; при отсутствии `sing-box`/`gsettings` — честный `unsupported`; Web — `unsupported`                                                                                                      |
| UI             | `lib/features/settings/settings_screen.dart` («Встроенный VPN»)             | Движок и версия, статус, предупреждения DNS/режима, импорт/замена/удаление sing-box JSON, «Подключить» / «Обновить статус» / «Отключить» / «Проверить связность с Hub», сообщения об ошибках; на платформах без движка — честный `unsupported`                                                                                                                                                                                                                                          |
| Тесты          | `test/vpn_test.dart`, `test/vpn_desktop_test.dart`, `test/widget_test.dart` | Парсер sing-box JSON, контроллер (unsupported, notConfigured, engine not ready, consent, connect/disconnect, ошибки), desktop sidecar (конфиг, прокси, recovery, сбои), DNS-анализ, Hub-проба, widget-тест импорта и подключения                                                                                                                                                                                                                                                        |

### 2.3 Границы готовности и что осталось по VPN

- **Android arm64-v8a:** движок подключён и собирается в APK (проверено `flutter build apk --debug`: `lib/arm64-v8a/
libgojni.so` в APK). На armeabi-v7a/x86_64 нативной библиотеки libbox в поставляемом APK нет — VPN на этих ABI
  недоступен (как и в NahemVPN); Android Mobile/TV устройства актуальны с arm64. Runtime-путь движка проверен
  end-to-end на эмуляторе `lansync36` (Android 16 x86_64) с локальной QA-сборкой `android/amd64` из того же
  `sing-box v1.15.0-alpha.13` + AmneziaWG/MASQUE/XHTTP-патчей (не входит в релиз): согласие VPN → `tun0`
  `172.19.0.1/30`, `default dev tun0`, HTTP-запрос WebView Shell дошёл до хоста через TUN, «Отключить» снимает
  `tun0` и сервис. Физическая проверка arm64 `libgojni.so`/AFR/аппаратных кодеков — на arm64-устройстве.
- **Windows/Linux (M7.3 — сделано):** sidecar-режим: клиент находит `sing-box` (`OMNI_SINGBOX_BIN` или PATH),
  готовит копию профиля без `tun`-inbound с loopback `mixed`-портом (`SingBoxDesktopConfig`), запускает
  `sing-box run` и включает системный прокси (Windows: WinINET registry + `InternetSetOption`; Linux: GNOME
  `gsettings`). Временный конфиг и состояние (pid + снимок прокси) удаляются при отключении; после аварийного
  завершения следующий запуск восстанавливает прокси и убивает зависший sidecar. Ограничения честные: системный
  прокси не перехватывает приложения, игнорирующие прокси (игры/консоль) — предупреждение показывается в UI; без
  установленного `sing-box` (или `gsettings` на Linux) — `unsupported` с инструкцией. Web — `unsupported`.
- **VPN до домашнего Hub (M7.4 — сделано):** кнопка «Проверить связность с Hub» в карточке VPN проверяет
  `GET /api/v1/health` по текущему адресу Hub; при локальном/приватном адресе и подключённом VPN показывается
  предупреждение о необходимости LAN/split-tunnel. Статический анализ профиля предупреждает о DNS без шифрования
  (нужны `tls://`/`https://`/fakeip/local) и об ограничении системного прокси.
- **Канал обновлений и подпись (M7.5 — сделано):** `channel` в манифесте (`beta`/`stable`), переключатель канала в
  настройках, Ed25519-подпись манифеста в CI с проверкой в клиенте. Ключ: приватный — GitHub Secret
  `UPDATE_SIGNING_PRIVATE_KEY` + бэкап `C:\Users\thods\.config\omnicinema\update_signing_key.pem`; публичный
  (`key_id: omnicinema-1`) зашит в `app_config.dart`. Установка APK поверх предыдущей сборки проверена на
  эмуляторе `lansync36` (x86_64, Android 16): build 27 (versionCode 27) → build 28 (versionCode 28) через
  `adb install -r` — Success, приложение запустилось, нативные библиотеки `libmpv.so` загрузились; живой манифест
  build 28 в ветке `updates` подписан и проверен публичным ключом. Осталось: проверка VPN на физическом
  arm64-устройстве и опциональный генератор конфигов NahemVPN (см. `docs/10_BACKLOG.md`).
- **Безопасность (M7.2 — сделано):** профиль sing-box содержит ключи/UUID и хранится в защищённом хранилище ОС
  (`flutter_secure_storage`: Android Keystore / Windows DPAPI, ключ `vpn.singbox_config`, `SecureVpnConfigStore`);
  конфигурация не логируется; в `summary` попадают только теги outbounds; при необходимости — kill-switch/только-туннель
  через `disallow`/`includePackage`.
- **Генератор конфигураций NahemVPN (M7.6 — сделано 2026-12-29):** `apps/client/lib/features/vpn/vpn_warp.dart`
  (X25519, `POST https://api.cloudflareclient.com/v0a5641/reg`, ретраи 429/5xx/сеть, разбор `reserved`/IPv4/IPv6,
  AmneziaWG-пресет, UDP-probe endpoint), `vpn_worker.dart` (Cloudflare VLESS Worker: UUID/домен/ProxyIP, WS/TLS,
  early-data 2048, share-URI), `vpn_singbox_generator.dart` (актуальный sing-box 1.15 JSON: `endpoints` WireGuard,
  typed DNS, `stack: "system"`, urltest WARP→Worker, селекторы Claude/Telegram/OpenAI/GoogleAI/YouTube с
  `ai-leak-guard-block`, YouTube никогда не через Worker, smart/full маршрутизация), `vpn_pac_generator.dart`
  (PAC по эталону RoadShield: AI Geo-Leak Guard, Telegram/YouTube/кастомные домены, без `dnsResolve`),
  `vpn_generator_store.dart` (черновик в `flutter_secure_storage`), `vpn_generator_controller.dart` и экран
  «Генератор профилей VPN» в настройках (регистрация WARP, проверка Worker `GET /`, генерация/применение через
  `VpnController.saveConfigText`, предпросмотр и копирование PAC). `vpn_analysis.dart` понимает typed DNS и не даёт
  ложных предупреждений для `dns-direct`/`dns-bootstrap` при `hijack-dns`. Тесты: `vpn_warp_test.dart` (23),
  `vpn_singbox_generator_test.dart` (13), `vpn_pac_test.dart` (7), `vpn_generator_controller_test.dart` (10),
  `vpn_generator_widget_test.dart` (6). Живая регистрация WARP и подключение на физическом arm64-устройстве —
  BLOCKED (в локальной сети `api.cloudflareclient.com` недоступен по таймауту; на x86_64-эмуляторе нет arm64 libbox).
- **Интеграция с Hub:** при подключённом VPN клиент может обращаться к домашнему Hub по туннельному адресу; split-tunnel
  парсеров на Hub (`PARSER_PROXY_URL`) остаётся обязательным.
- **Проверка на устройстве:** после установки APK (arm64) импортировать тестовый sing-box JSON, подключить VPN,
  убедиться в наличии TUN/уведомления и отсутствии утечек DNS; покрыть инструментальным тестом на эмуляторе.

## 3. Лёгкая авторизация и синхронизация между устройствами

- **Клиент:** `apps/client/lib/features/account/` — `PocketBaseClient` (REST: `users/auth-with-password`, создание
  пользователя, `omnicinema_sync` records GET/POST с `Authorization: токен`), `SyncSnapshot` (прогресс/таймкоды,
  избранное, «что посмотреть», настройки; LWW по каждому элементу, удаление — tombstone с новым временем),
  `AccountController` (сессия и состояние в `SharedPreferences`, вход/регистрация/выход, `syncNow` = pull → merge →
  push), карточка «Аккаунт и синхронизация» в настройках (email, пароль, «Войти», «Регистрация»,
  «Синхронизировать», «Выйти», счётчики избранного/списка/прогресса).
- **Сервер:** PocketBase из `docker-compose.yml` (`:8095`), коллекция `omnicinema_sync` — схема и правила доступа в
  `deploy/pocketbase/README.md`; адрес задаётся `OMNI_POCKETBASE_URL` (по умолчанию `http://127.0.0.1:8095`).
- **Изоляция:** данные Vault 18+ не входят в синхронизируемый снимок; Kids/Vault-ограничения остаются на Hub и клиенте.

## 4. Связанные документы

- `docs/02_ARCHITECTURE.md` §8 (безопасность), §1.1 (сервисы).
- `docs/03_SOURCES_AND_PARSERS.md` §4 (split-tunnel для парсеров).
- `docs/05_ROADMAP_TASKS.md` M0, M6 (артефакты релиза), M7 (VPN-движок, desktop sidecar, каналы и подпись).
- `docs/10_BACKLOG.md` — актуальный статус и внешние ограничения (BLOCKED); все запланированные работы M0–M7/P8b закрыты.
- `AGENTS.md` §7 (инструменты агента), §6 (протокол работы).
