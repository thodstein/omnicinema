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

### 2.2 Что уже заложено (фундамент)

| Слой                   | Артефакт                                                                      | Что делает                                                                                                                                                                                                                                                                                                          |
| ---------------------- | ----------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Модели                 | `apps/client/lib/features/vpn/vpn_models.dart`                                | `VpnState`, `VpnCapabilities`, `VpnConfig`, `WireGuardPeer`, парсер/валидатор WireGuard `.conf` (`[Interface]`: PrivateKey, Address, DNS, MTU; `[Peer]`: PublicKey, PresharedKey, Endpoint, AllowedIPs, PersistentKeepalive) с русскими ошибками; приватный ключ не попадает в `summary`                            |
| Платформенный контракт | `vpn_platform.dart`                                                           | `VpnPlatform` (`capabilities`, `status`, `prepare`, `connect`, `disconnect`) + `MethodChannelVpnPlatform` (канал `com.thodstein.omnicinema/vpn`); на платформах без плагина — `unsupported`                                                                                                                         |
| Контроллер             | `vpn_controller.dart`                                                         | загрузка/сохранение конфигурации (`SharedPreferences`, ключ `vpn.wireguard_config`), статус, запрос согласия ОС, честная обработка `engineReady=false` (ошибка с объяснением, без фиктивного «Подключён»)                                                                                                           |
| Android                | `android/.../vpn/OmniVpnService.kt`, `MainActivity.kt`, `AndroidManifest.xml` | настоящий `VpnService` (permission `BIND_VPN_SERVICE`, intent-filter `android.net.VpnService`), `establishInterface(...)` с `VpnService.Builder` для будущего движка; `VpnBridge` — методы канала `capabilities/status/prepare/connect/disconnect`, запрос согласия `VpnService.prepare()` через `onActivityResult` |
| UI                     | `features/settings/settings_screen.dart` («Встроенный VPN»)                   | статус, импорт/замена/удаление `.conf`, «Подключить»/«Отключить», сообщения об ошибках                                                                                                                                                                                                                              |
| Тесты                  | `test/vpn_test.dart`, `test/widget_test.dart`                                 | парсер (валидные/невалидные конфиги, приватный ключ не утекает), контроллер (unsupported, notConfigured, engine not ready, consent dialog, connect/disconnect, ошибки платформы), widget-тест импорта и честного статуса                                                                                            |

### 2.3 Границы готовности и следующий этап (M7 — VPN-движок)

Сейчас `VpnBridge` на Android возвращает `capabilities {supported: true, engineReady: false}` и ошибку
`VPN_ENGINE_NOT_READY` на `connect`; UI объясняет, что движок ещё не подключён. Это осознанная граница: фундамент
(модель, валидация, consent, VpnService, канал, UI, тесты) готов, движок WireGuard/AmneziaWG подключается следующим
этапом:

- **Android:** WireGuard-протокол (Noise_IKpsk2, Curve25519, ChaCha20-Poly1305, BLAKE2s) в `OmniVpnService` или
  встраивание проверенной библиотеки (например, `wireguard-android`/`tunnel` AAR) с пробросом пакетов из TUN в
  UDP-сокет, защищённый `VpnService.protect()`; маршруты `AllowedIPs`, DNS, kill-switch, `onRevoke`; после реализации
  `engineReady=true`.
- **Windows/Linux:** WireGuard tunnel service (wireguard.exe / wireguard-go / wireguard-tools) через MethodChannel или
  sidecar; альтернатива — системный SOCKS5/HTTP-прокси.
- **Web/PWA:** WireGuard в браузере невозможен — честный `unsupported` (при необходимости — прокси-режим через Hub).
- **Интеграция с Hub:** хранение адреса Hub в локальной сети для сценария «VPN до дома»; при подключённом VPN клиент
  обращается к Hub по туннельному адресу; на Hub split-tunnel парсеров остаётся обязательным.
- **Безопасность:** приватные ключи WireGuard — только в защищённом хранилище ОС (не в `SharedPreferences`; текущее
  хранение в `SharedPreferences` — временное для фундамента и подлежит замене на `flutter_secure_storage` при
  подключении движка), не логировать ключи, не отправлять их в сеть; DNS-утечки исключать (DNS через туннель).
- Тесты движка: тестовые векторы WireGuard handshake/transport, интеграционный тест на эмуляторе Android с локальным
  WireGuard-сервером, проверка отсутствия трафика вне туннеля.

## 3. Связанные документы

- `docs/02_ARCHITECTURE.md` §8 (безопасность), §1.1 (сервисы).
- `docs/03_SOURCES_AND_PARSERS.md` §4 (split-tunnel для парсеров).
- `docs/05_ROADMAP_TASKS.md` M0, M6 (артефакты релиза), M7 (VPN-движок — следующий этап после M6).
- `AGENTS.md` §7 (инструменты агента), §6 (протокол работы).
