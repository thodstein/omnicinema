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
- **Все версии приложения.** Android Mobile (universal APK), Android TV (Leanback APK), Windows x64 (zip), Web/PWA
  (кнопка открывает ссылку на скачивание в новой вкладке и предлагает обновить файлы PWA).

### 1.2 Формат `omnicinema_update.json`

Генерируется `scripts/generate_update_manifest.mjs` в publish-job и публикуется:

1. в GitHub Release (`auto-latest` — rolling prerelease для main/ручного запуска; `vX.Y.Z` — стабильный релиз по тегу);
2. в ветку `updates` (единственный файл `omnicinema_update.json`) — для `raw.githubusercontent.com` и `cdn.jsdelivr.net`
   (после push CI вызывает purge jsDelivr, чтобы CDN не отдавал старый манифест);
3. в `SHA256SUMS.txt` релиза.

```json
{
  "format": 1,
  "version": "0.1.0",
  "build": 2,
  "release_tag": "auto-latest",
  "released_at": "2026-12-26T12:00:00Z",
  "notes": "OmniCinema 0.1.0 (сборка 2)…",
  "assets": {
    "android": {
      "file_name": "OmniCinema-android-universal.apk",
      "size": 123456789,
      "sha256": "…",
      "url": "https://github.com/thodstein/omnicinema/releases/download/auto-latest/OmniCinema-android-universal.apk",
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
  `latest`). Переопределяется `--dart-define=OMNI_UPDATE_MANIFEST_URLS=a,b`.
- `UpdateService.checkForUpdates()` — опрашивает все источники манифеста **параллельно** (таймаут 8 с на источник) и
  выбирает самый свежий валидный манифест. Это защищает от устаревшего кэша CDN (jsDelivr может ещё отдавать
  предыдущую сборку) и от блокировки отдельных зеркал: если ответил хотя бы один источник — проверка успешна.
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
error`; прогресс в процентах; русские сообщения об ошибках (включая перечень недоступных источников).
- Подпись Android-сборок: CI подписывает release APK ключом из секретов репозитория
  (`ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`). Без стабильного
  ключа Android не установит обновление поверх старой версии — секреты обязательны для обновляемых сборок.

### 1.4 CI/CD (`.github/workflows/build.yml`)

- **Кнопка «Run workflow»** (`workflow_dispatch`, `publish=true` по умолчанию): полная сборка + публикация
  rolling-prerelease `auto-latest` и обновление манифеста в ветке `updates`.
- **Push тега `vX.Y.Z`** — стабильный GitHub Release (`--latest`) с теми же артефактами.
- **Push в `main`** — сборка и обновление `auto-latest`; **PR** — только проверки, без публикации.
- Job'ы: `meta` (версия и монотонный build = build из pubspec + номер запуска − 1), `guards` (Rust guard CLI, синтаксис
  плагинов, prettier), `hub` (gofmt, go vet, go test, `docker build backend`), `client-test` (dart format, flutter
  analyze/test), `android` (split APK + universal APK + TV APK), `windows` (zip), `web` (PWA zip с локальным CanvasKit),
  `publish` (Release + `omnicinema_update.json` + `SHA256SUMS.txt` + ветка `updates` + purge jsDelivr).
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

| Слой           | Артефакт                                                        | Что делает                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| -------------- | --------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Движок (AAR)   | `apps/client/android/app/libs/libbox.aar`                       | Нативный sing-box libbox: AmneziaWG, WireGuard, VLESS/Reality, MASQUE, XHTTP, Clash API, TUN; `libgojni.so` только arm64-v8a (как в NahemVPN); `implementation(files("libs/libbox.aar"))`, `minSdk = 29` (Android 10+)                                                                                                                                                                                                                                                                  |
| Android-сервис | `android/.../vpn/OmniVpnService.kt`                             | Реальный `VpnService` + `libbox.PlatformInterface`: `Libbox.setup(SetupOptions)`, `Libbox.newCommandServer(...)`, `startOrReloadService(configJson, OverrideOptions)`, `openTun(TunOptions)` (адреса/маршруты/DNS/MTU через `VpnService.Builder`, `addDisallowedApplication(packageName)`), `autoDetectInterfaceControl` → `protect(fd)`, мониторинг default-интерфейса, foreground-уведомление с кнопкой «Отключить», состояния `disconnected/connecting/connected/error`, `lastError` |
| Мост           | `vpn/VpnBridge.kt`, `vpn/MainActivity.kt`                       | Канал `com.thodstein.omnicinema/vpn`: `capabilities` (`supported=true`, `engineReady=true`, `engine`, `engineVersion`), `status`, `lastError`, `prepare` (`VpnService.prepare` + consent через `onActivityResult`), `connect` (sing-box JSON → foreground `OmniVpnService`), `disconnect`                                                                                                                                                                                               |
| Flutter-модели | `lib/features/vpn/vpn_models.dart`                              | `VpnState`, `VpnCapabilities` (включая `engine`/`engineVersion`), `VpnConfig`, `SingBoxConfigParser` — валидация sing-box JSON (`outbounds` непустой массив, `inbounds` — массив при наличии), русские ошибки; в `summary` попадают только теги outbounds, без ключей/UUID                                                                                                                                                                                                              |
| Контроллер     | `lib/features/vpn/vpn_controller.dart`                          | Хранение профиля (`SharedPreferences`, ключ `vpn.singbox_config`), статус, consent, подключение с опросом состояния сервиса (до 10×300 мс), `refreshStatus` («Обновить статус»), отключение, честные ошибки движка (`lastError`)                                                                                                                                                                                                                                                        |
| UI             | `lib/features/settings/settings_screen.dart` («Встроенный VPN») | Движок и версия, статус, импорт/замена/удаление sing-box JSON, «Подключить» / «Подключиться» / «Обновить статус» / «Отключить», сообщения об ошибках; на платформах без движка — честный `unsupported`                                                                                                                                                                                                                                                                                  |
| Тесты          | `test/vpn_test.dart`, `test/widget_test.dart`                   | Парсер sing-box JSON (валидные/невалидные профили, отсутствие утечки UUID в summary), контроллер (unsupported, notConfigured, engine not ready, consent dialog, connect/disconnect, ошибки платформы/движка, connecting → refreshStatus), widget-тест импорта и подключения                                                                                                                                                                                                             |

### 2.3 Границы готовности и что осталось по VPN

- **Android arm64-v8a:** движок подключён и собирается в APK (проверено `flutter build apk --debug`: `lib/arm64-v8a/
libgojni.so` в APK). На armeabi-v7a/x86_64 нативной библиотеки libbox нет — VPN на этих ABI недоступен (как и в
  NahemVPN); Android Mobile/TV устройства актуальны с arm64.
- **Платформы:** Windows/Linux/Web пока возвращают `unsupported` (движок libbox в этих сборках не поставляется;
  возможно подключение `sing-box.exe`/WireGuard-сервиса на этапе M7).
- **Безопасность (M7.2 — сделано):** профиль sing-box содержит ключи/UUID и хранится в защищённом хранилище ОС
  (`flutter_secure_storage`: Android Keystore / Windows DPAPI, ключ `vpn.singbox_config`, `SecureVpnConfigStore`);
  конфигурация не логируется; в `summary` попадают только теги outbounds; при необходимости — kill-switch/только-туннель
  через `disallow`/`includePackage`.
- **Генератор конфигураций NahemVPN** (WARP-регистрация, `SingboxConfigGenerator`, Cloudflare Worker, PAC,
  failover-движок) в OmniCinema не переносился: пользователь импортирует готовый sing-box JSON (например, собранный
  RoadShield/вручную). Это отдельный возможный этап M7.6.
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
- `docs/05_ROADMAP_TASKS.md` M0, M6 (артефакты релиза), M7 (VPN-движок — следующий этап после M6).
- `AGENTS.md` §7 (инструменты агента), §6 (протокол работы).
