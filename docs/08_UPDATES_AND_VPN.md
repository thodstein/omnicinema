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
- **Все версии приложения.** Android Mobile (universal APK), Android TV (Leanback APK), Windows x64 (установщик
  `OmniCinemaSetup-<version>.exe`, при его отсутствии — portable zip), Linux x64 (tar.gz — обновление вручную),
  Web/PWA (кнопка открывает ссылку на скачивание в новой вкладке и предлагает обновить файлы PWA), PWA-оболочки
  Tizen (`.wgt`) и LG webOS (`.ipk`) — см. `docs/13_TV_PWA_TIZEN_WEBOS.md`.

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
  "version": "0.2.0",
  "build": 5066,
  "build_number": 66,
  "channel": "beta",
  "release_tag": "build-66",
  "released_at": "2026-12-26T12:00:00Z",
  "notes": "OmniCinema 0.2.0 (сборка 66)…",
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
      "url": "https://github.com/thodstein/omnicinema/releases/download/build-66/OmniCinema-android-universal.apk",
      "mirrors": ["https://gh-proxy.com/https://github.com/…", "…"]
    },
    "android_arm64": { "…": "OmniCinema-android-arm64-v8a.apk" },
    "android_armv7": { "…": "OmniCinema-android-armeabi-v7a.apk" },
    "android_tv": { "…": "OmniCinema-android-tv.apk" },
    "android_tv_armv7": { "…": "OmniCinema-android-tv-armeabi-v7a.apk" },
    "windows": { "…": "OmniCinema-windows-x64.zip" },
    "web": { "…": "OmniCinema-web-pwa.zip" }
  }
}
```

Ключи `assets`: `android` (universal APK — апдейтер на Mobile с универсальной установкой), `android_arm64`/
`android_armv7` (split APK Mobile; используются апдейтером, если установлен соответствующий split), `android_tv`
(TV universal, `OMNI_VARIANT=tv`), `android_tv_armv7` (компактный TV split `OmniCinema-android-tv-armeabi-v7a.apk`
~93 МБ — автообновление на Android 9 ТВ с малым `/data`, где universal 286 МБ не ставится), `windows`, `web`
(при наличии файла в `dist/` — остальные ключи опускаются).

Два числовых поля нужны из-за смещений `versionCode` в Android-сборках Flutter:

- `build` — **versionCode** пакета обновления. Universal APK (Mobile), TV APK, Windows и Web собираются с
  `--build-number = baseBuild + 5000` (например `5066`), поэтому пакет обновления старше любого установленного split
  APK (`arm64` = base + 2000 → `2066`, `armv7` = base + 1000 → `1066`) и любого прежнего universal (`65`). Это и
  лечит «обновления не работают»: старая сборка `build-65` (versionCode `2065` в split-варианте) видит манифест
  `build: 5066` и может установить universal `5066` поверх себя без `INSTALL_FAILED_VERSION_DOWNGRADE`.
- `build_number` — порядковый номер сборки CI (`build-<N>`), показывается людям в настройках
  (`UpdateManifest.displayBuild`, фолбэк на `build` для старых манифестов). В `AppVersion.displayBuild` смещения
  нормализуются (`≥5000 → −5000`, `≥2000 → −2000`, `≥1000 → −1000`), поэтому «Установлена версия 0.2.0 (сборка 66)»
  совпадает с «Доступно обновление 0.2.0 (сборка 67)».

### 1.3 Логика клиента (`apps/client/lib/features/updates/`)

- `AppConfig.manifestUrls` — порядок источников манифеста: jsDelivr → raw.githubusercontent → Releases (`auto-latest` →
  `latest`, где `latest` указывает на свежий релиз `build-<N>`). Переопределяется
  `--dart-define=OMNI_UPDATE_MANIFEST_URLS=a,b`.
- `UpdateService.checkForUpdates(channel:)` — опрашивает все источники манифеста **параллельно** (таймаут 4 с на
  источник, чтобы зависшее зеркало не тормозило проверку), проверяет Ed25519-подпись (`update_signature.dart`,
  канонический JSON `update_canonical.dart` совпадает с `canonicalJson` в `scripts/generate_update_manifest.mjs`),
  фильтрует по выбранному каналу и выбирает самый свежий валидный манифест. Это защищает от устаревшего кэша CDN
  (jsDelivr может ещё отдавать предыдущую сборку), от блокировки отдельных зеркал и от подмены манифеста
  (неподписанный/с изменёнными полями отклоняется). `updateAvailable` считается по версиям: сначала semver
  (`version`), при равной версии — нормализованный номер сборки: `AppVersion.displayBuild` снимает смещение
  `versionCode` установленного пакета (`+1000` armeabi-v7a split, `+2000` arm64-v8a split, `+5000` universal), а
  `UpdateManifest.comparableBuild` — смещение манифеста (`build_number` — порядковый номер CI; для legacy-манифестов
  без `build_number` смещение `+5000` снимается с `build`). Поэтому установленный TV split (1069) считается
  актуальным для релиза с `build: 5069, build_number: 69` и не показывает ложное обновление.
- `UpdateService.resolveAssetKey(manifest)` — выбор ассета под установленную сборку, чтобы Android не отклонил
  установку как `INSTALL_FAILED_VERSION_DOWNGRADE`: установленный split обновляется своим split-ассетом
  (`android_tv` + сборка `1000…1999` → `android_tv_armv7`; `android` + `1000…1999` → `android_armv7`; `2000…4999` →
  `android_arm64`), универсальный — универсальным (`android_tv`/`android`). Если split-ассета в манифесте нет —
  fallback на базовый ключ. На Android 9 ТВ с ~758 МБ свободного `/data` это дает обновление 93 МБ вместо 286 МБ.
- `UpdateService.downloadAndInstall()` — кандидаты URL: основной URL → зеркала из манифеста → зеркала из шаблонов
  (`{url}`). Скачивание **потоковое в файл** (`.part` → rename после успеха) с инкрементальным SHA-256: тяжёлый
  universal APK (~290 МБ) больше не буферизуется в RAM, прогресс идёт по мере записи; при несовпадении размера/SHA-256
  или обрыве `.part` удаляется и пробуется следующее зеркало. Затем платформенная установка:
  - **Android/TV:** файл `omnicinema-update.apk` во временный каталог → MethodChannel
    `com.thodstein.omnicinema/updater.installApk` → `FileProvider` + системный установщик пакетов (`REQUEST_INSTALL_PACKAGES`).
    Если пользователь не разрешил установку из OmniCinema (`INSTALL_PERMISSION_REQUIRED`) или установщик вернул
    ошибку, показывается русское сообщение с путём исправления — **без** скрытого открытия браузера; ссылка на
    скачивание используется только как fallback при отсутствии нативного канала.
  - **Windows:** если в манифесте есть ассет `windows_installer` (`OmniCinemaSetup-<version>.exe`, Inno Setup),
    приложение скачивает его потоково с проверкой SHA-256 и запускает с флагами
    `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /CLOSEAPPLICATIONS /SP-` (установка поверх `%LOCALAPPDATA%\Programs\OmniCinema`,
    ярлык меню Пуск, опционально рабочий стол/автозапуск, ассоциация `omnicinema://`, деинсталлятор). При успехе
    приложение завершается; при ошибке скачивания/хэша установщик не запускается, при ошибке запуска/ненулевом коде
    выхода показывается русская ошибка с кодом. Если ассета `windows_installer` нет (старые манифесты) или запуск
    установщика невозможен — fallback на прежний zip-поток: `apply-update.ps1` ждёт завершения `omnicinema.exe`
    (`WaitForExit`), распаковывает архив (`Expand-Archive -Force`) в staging, копирует файлы поверх каталога
    установки, перезапускает `omnicinema.exe` и пишет `update.log` при сбое. **Linux/macOS:** файл сохраняется в
    «Загрузки»/temp и открывается Проводником.
  - **Web/PWA:** открывается ссылка на скачивание в новой вкладке.
- `UpdateController` — состояния: `idle → checking → available | upToDate | error`; `available → downloading → done |
error`; прогресс в процентах; русские сообщения об ошибках (включая перечень недоступных источников); выбранный канал
  обновлений (`UpdateChannel.beta` по умолчанию / `UpdateChannel.stable`) сохраняется в `SharedPreferences`
  (`updates.channel`) и переключается чипами в карточке «Обновления».
- Подпись Android-сборок: CI подписывает release APK ключом из секретов репозитория
  (`ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`) со всеми тремя
  схемами — **V1 (JAR) + V2 + V3** (`enableV1Signing/enableV2Signing/enableV3Signing = true` в
  `android/app/build.gradle.kts`). V1 нужен Huawei/HarmonyOS (их анализатор читает сертификат из `META-INF/*.SF`),
  V2/V3 — Android 7+. Без стабильного ключа Android не установит обновление поверх старой версии — секреты
  обязательны для обновляемых сборок. Схемы проверяются в CI двумя независимыми способами: `apksigner verify
--min-sdk-version 23` (без флага v1-проверка пропускается из-за `minSdk = 29`) и Rust-guard
  `node scripts/oc-guard.mjs apk-signing <apk>...` (парсит ZIP central directory и APK Signing Block без внешних
  утилит; тесты — `cargo test` в `tools/oc-guard`).

### 1.4 CI/CD (`.github/workflows/build.yml`)

- **Кнопка «Run workflow»** (`workflow_dispatch`, `publish=true` по умолчанию): полная сборка + публикация **нового
  релиза `build-<N>`** (заголовок «OmniCinema 0.2.0 (сборка N)», метка Latest, все артефакты и подписанный манифест),
  обновление rolling-алиаса `auto-latest` и манифеста в ветке `updates`.
- **Push тега `vX.Y.Z`** — стабильный GitHub Release (`--latest`) с теми же артефактами.
- **Push в `main`** — сборка + новый релиз `build-<N>` и обновление `auto-latest`; **PR** — только проверки, без
  публикации. Старые релизы `build-*` автоматически чистятся (остаются 8 последних; `auto-latest` и стабильные теги не
  затрагиваются).
- Job'ы: `meta` (версия из pubspec, монотонный `build = pub_build + номер запуска − 1` и `update_build = build + 5000`),
  `guards` (Rust guard CLI, синтаксис плагинов, prettier), `hub` (gofmt, go vet, go test, `docker build backend`),
  `client-test` (dart format, flutter analyze/test), `android` (split APK с `--build-number=APP_BUILD` + universal и TV
  APK с `--build-number=UPDATE_BUILD`, проверка подписи `apksigner` + `oc-guard apk-signing`), `windows` (zip +
  Inno Setup установщик `OmniCinemaSetup-<version>.exe` из `windows/installer/omnicinema.iss`, сборка с
  `UPDATE_BUILD`), `linux` (Flutter Linux release + встроенный Go Hub + TorrServer/PocketBase (pinned SHA-256) →
  `OmniCinema-linux-x64.tar.gz`), `web` (PWA zip с локальным CanvasKit + Tizen `.wgt` и webOS `.ipk` через
  `scripts/package_tv_pwa.sh`, `UPDATE_BUILD`), `publish` (новый релиз `build-<N>` + алиас `auto-latest` +
  `omnicinema_update.json` с `--build UPDATE_BUILD --build-seq APP_BUILD` + `SHA256SUMS.txt` + ветка `updates` +
  purge jsDelivr + очистка старых `build-*`).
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
| Движок (AAR)   | `apps/client/android/app/libs/libbox.aar`                                   | Нативный sing-box libbox: AmneziaWG, WireGuard, VLESS/Reality, MASQUE, XHTTP, Clash API, TUN; `libgojni.so` только arm64-v8a (как в NahemVPN); `implementation(files("libs/libbox.aar"))`, `minSdk = 28` у приложения (Android 9+ для телефонов и ТВ; AAR объявляет 29 и подключается через `tools:overrideLibrary="go.libbox.gojni"`), движок работает только на Android 10+ arm64-v8a                                                                                                 |
| Android-сервис | `android/.../vpn/OmniVpnService.kt`                                         | Реальный `VpnService` + `libbox.PlatformInterface`: `Libbox.setup(SetupOptions)`, `Libbox.newCommandServer(...)`, `startOrReloadService(configJson, OverrideOptions)`, `openTun(TunOptions)` (адреса/маршруты/DNS/MTU через `VpnService.Builder`, `addDisallowedApplication(packageName)`), `autoDetectInterfaceControl` → `protect(fd)`, мониторинг default-интерфейса, foreground-уведомление с кнопкой «Отключить», состояния `disconnected/connecting/connected/error`, `lastError` |
| Мост           | `vpn/VpnBridge.kt`, `vpn/MainActivity.kt`                                   | Канал `com.thodstein.omnicinema/vpn`: `capabilities` (`supported`/`engineReady` = `true` только на Android 10+ (API 29) с `arm64-v8a`, иначе `false` + русская причина; `engine`, `engineVersion`), `status`, `lastError`, `prepare` (`VpnService.prepare` + consent через `onActivityResult`), `connect` (sing-box JSON → foreground `OmniVpnService`), `disconnect`                                                                                                                   |
| Flutter-модели | `lib/features/vpn/vpn_models.dart`                                          | `VpnState`, `VpnCapabilities` (включая `engine`/`engineVersion`), `VpnConfig`, `SingBoxConfigParser` — валидация sing-box JSON (`outbounds` непустой массив, `inbounds` — массив при наличии), русские ошибки; в `summary` попадают только теги outbounds, без ключей/UUID                                                                                                                                                                                                              |
| Контроллер     | `lib/features/vpn/vpn_controller.dart`                                      | Хранение профиля (`flutter_secure_storage`, ключ `vpn.singbox_config`), статус, consent, подключение с опросом состояния сервиса (до 10×300 мс), `refreshStatus` («Обновить статус»), отключение, честные ошибки движка (`lastError`), статические предупреждения об утечках DNS (`vpn_analysis.dart`), проверка связности Hub (`vpn_hub_probe.dart`) с подсказкой про локальную сеть                                                                                                   |
| Desktop        | `lib/features/vpn/vpn_desktop_{core,io}.dart`                               | Windows/Linux: sidecar `sing-box run -c <temp config>` + loopback `mixed` inbound (`127.0.0.1:<free port>`), системный прокси (Windows WinINET registry + refresh, Linux GNOME gsettings), сохранение состояния для восстановления после аварии, удаление temp-config, `OMNI_SINGBOX_BIN`/PATH; при отсутствии `sing-box`/`gsettings` — честный `unsupported`; Web — `unsupported`                                                                                                      |
| UI             | `lib/features/settings/settings_screen.dart` («Встроенный VPN»)             | Движок и версия, статус, предупреждения DNS/режима, импорт/замена/удаление sing-box JSON, «Подключить» / «Обновить статус» / «Отключить» / «Проверить связность с Hub», сообщения об ошибках; на платформах без движка — честный `unsupported`                                                                                                                                                                                                                                          |
| Тесты          | `test/vpn_test.dart`, `test/vpn_desktop_test.dart`, `test/widget_test.dart` | Парсер sing-box JSON, контроллер (unsupported, notConfigured, engine not ready, consent, connect/disconnect, ошибки), desktop sidecar (конфиг, прокси, recovery, сбои), DNS-анализ, Hub-проба, widget-тест импорта и подключения                                                                                                                                                                                                                                                        |

### 2.3 Границы готовности и что осталось по VPN

- **Android arm64-v8a:** движок подключён и собирается в APK (проверено `flutter build apk --debug`: `lib/arm64-v8a/
libgojni.so` в APK). На armeabi-v7a/x86_64 нативной библиотеки libbox в поставляемом APK нет — VPN на этих ABI
  недоступен (как и в NahemVPN); Android Mobile/TV устройства актуальны с arm64. С версии 0.4.1 `minSdk = 28`:
  на Android 9 (API 28) и/или `armeabi-v7a` (ТВ DEXP H32F8100Q) `VpnBridge.capabilities` возвращает
  `supported=false` с причиной, `OmniVpnService`/libbox не загружаются, приложение работает полностью без VPN.
  **End-to-end на физическом телефоне (OPPO CPH2725, Android 16, arm64-v8a, 2027-01-01, сборка 0.4.1/5069):**
  импорт sing-box JSON через UI → системный диалог согласия → «Подключить» → `Статус: Подключён`, `tun0`
  `172.19.0.1/30`, таблица маршрутов `default dev tun0 table 1040`, правило `uidrange 0-10118 lookup 1040`; трафик
  реальный: на профиле `tun + direct` браузер открыл страницу, счётчики `/proc/net/dev` для `tun0` выросли
  (rx 1984 → 5620, tx 148668 → 235299); затем проверен реальный VLESS-профиль (`node-0`, TLS/REALITY + gRPC, DNS
  через UDP 77.88.8.8, правило `reject` для IPv6 — иначе curl уходил на IPv6-адреса и получал сброс): HTTPS
  `gstatic.com/generate_204` → 204, `api.ipify.org`/`ifconfig.me` → внешний IP ноды `144.31.217.4` (до подключения
  `92.37.142.8`), после «Отключить» — `tun0` исчез, сервис остановлен, статус «Отключён», IP вернулся. Ранее
  runtime-путь движка был проверен end-to-end на эмуляторе `lansync36` (Android 16 x86_64) с локальной QA-сборкой
  `android/amd64` из того же `sing-box v1.15.0-alpha.13` + AmneziaWG/MASQUE/XHTTP-патчей (не входит в релиз).
  **AFR:** на ТВ DEXP H32F8100Q дисплей сообщает единственный режим `1280×720 60 Гц` (`supportedModes [{id=1,
fps=60}]`), поэтому переключение 23.976/24/25/30/50 Гц на этом железе физически не проверить; логика AFR
  покрыта тестами (`player_wave_test.dart`). **Аппаратный декодер/воспроизведение на ТВ:** «Матрица» запущена из
  приложения на Android 9 (armeabi-v7a): каскадный failover зеркал `vkvideo` (сообщение «зеркало 2/9 недоступно,
  пробую следующее»), прогресс пошёл, системные метрики подтверждают аппаратный `OMX.hisi.video.decoder.avc`
  1280×720 и AAC (`playingMs` растёт).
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
  конфигурация не логируется; в `summary` попадают только теги outbounds.
- **Kill-switch (2026-01-02 — сделано для Android):** настройка «Kill-switch VPN» (`PlaybackPreferences.killSwitchEnabled`,
  по умолчанию вкл.; `VpnBridge.getKillSwitch/setKillSwitch`, `vpn_kill_switch` в SharedPreferences; `VpnController.setKillSwitch`).
  `OmniVpnService` при обрыве/отзыве (`onRevoke`), ошибке запуска sing-box или `serviceStop` поднимает блокирующий
  TUN-интерфейс (`10.255.255.1/32` + `fd00:255:255::1/128`, маршруты `0.0.0.0/0` и `::/0`, без DNS/исключений),
  состояние `blocked` с текстом «VPN отключён — сеть заблокирована до переподключения»; если `establish()` недоступен
  (отозвано разрешение/другой VPN) — уведомление и остановка сервиса. Явное отключение пользователем снимает блок.
  На Desktop (sing-box sidecar) системный прокси очищается при сбое/дисконнекте, но OS-level firewall без драйвера
  недоступен — `killSwitchSupported=false`; на armeabi-v7a/API<29 (libbox только arm64-v8a) — `unsupported`.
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
  `vpn_generator_widget_test.dart` (6). Живая регистрация WARP — BLOCKED (в локальной сети
  `api.cloudflareclient.com` недоступен по таймауту); подключение на физическом arm64-устройстве проверено с
  реальным VLESS-профилем (см. §2.3 выше).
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
