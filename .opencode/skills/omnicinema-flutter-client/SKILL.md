---
name: "OmniCinema Flutter client"
description: "Flutter-клиент OmniCinema (apps/client): LayoutDetector и три форм-фактора (Mobile/Desktop/TV), media_kit/ExoPlayer, Drift-миграции, синхронизация с PocketBase (LWW), офлайн-загрузки, D-Pad-навигация, тесты и проверки"
---

# Flutter-клиент OmniCinema

Полная версия — `docs/02_ARCHITECTURE.md` §7, `docs/04_UI_UX_AND_PROFILES.md`, `docs/05_ROADMAP_TASKS.md` M4–M6.
Каталог — `apps/client/` (создаётся на M0).

## Каркас и форм-факторы

- `LayoutDetector` → `DeviceType {mobile, desktop, tv}` по размеру экрана, типу ввода, ТВ-признакам (leanback).
- **Mobile:** `BottomNavigationBar` + `Collapsible SliverAppBar`, сенсорные жесты, Pull-to-refresh.
- **Desktop:** `NavigationRail` + `Expanded` контент-сетка; мышь/тачпад; хоткеи `Ctrl+K` (поиск/палитра), `Пробел`
  (пауза), `F` (полный экран); запуск во внешнем `mpv`/`VLC` одной кнопкой.
- **TV:** 10-foot Leanback UI, горизонтальные карусели, 100% D-Pad (5 направлений + OK/Back), крупные элементы,
  видимый контрастный фокус, восстановление фокуса после диалогов/оверлеев.

## Плеер (M5)

- Единый движок `media_kit` (libmpv) на Desktop/Mobile. На Android TV — `ExoPlayer`/`media_kit` с AFR, прямым аппаратным
  декодированием, Passthrough DTS/Dolby Atmos (сверяться с документацией пакетов через Context7).
- Mobile: свайп яркости (слева) / громкости (справа), двойной тап ±10 с, PiP.
- Desktop: окно/полный экран, внешний плеер.
- Унифицированные функции: селектор аудиодорожек и ASS-субтитров (позиционирование, шрифты, караоке), горячая смена
  источника/зеркала без выхода из плеера, HUD буфера TorrServer на паузе, автопереход за 15 с до конца серии с
  сохранением дорожки/субтитров, скип интро/аутро (TheIntroDB + главы MKV).
- Деградация: при отказе источника — следующий `StreamOption` с сохранением позиции; на Mobile при падении сети —
  предложение HLS 1080p/720p.

## Данные и синхронизация (M4)

- **Drift (SQLite):** история, закладки, таймкоды, настройки. Схему менять только версионированными миграциями
  (`schemaVersion` + `onUpgrade`), не пересоздавать БД. После изменения схемы:
  `dart run build_runner build --delete-conflicting-outputs`.
- **PocketBase:** инкрементальный обмен дельтами через WebSocket/SSE, конфликты — **LWW** (Last-Write-Wins). Профили,
  таймкоды, настройки; Vault-данные не синхронизируются.
- **API-клиент Hub:** `Authorization: Bearer <HUB_API_TOKEN>`, таймауты, ретраи, понятные русские ошибки; модели
  соответствуют `openapi.yaml` (`MediaCard`, `StreamOption`).
- **Офлайн-загрузки (M5):** Mobile — фоновая загрузка в изолированное хранилище приложения (sandbox); Desktop — выбор
  директории; TV — отключено.

## Профили (M6)

- Kids: white-list рейтингов, упрощённый крупный UI, выход только по PIN/биометрии.
- Vault 18+: скрытая активация жестом → `local_auth` → отдельный экран; отдельная БД; RAM-only кэш изображений без
  записи на диск и с очисткой при паузе/сворачивании; нет следов в меню/поиске/истории/«продолжить просмотр».

## Правила кода

- Все строки UI — на русском; единый слой локализации, без «сырых» строк в виджетах, где это принято в проекте.
- Обязательные состояния: загрузка, пусто, ошибка (+ «Повторить»), занятость; никаких кнопок-заглушек и моковых данных.
- Не использовать `print()` в production; секреты/токены не логировать.
- Тяжёлые операции — не в `build`; отменять подписки/контроллеры в `dispose`; списки ленивые.
- Доступность: `Semantics`/tooltip, тач-таргеты ≥ 48 dp, контраст из темы, `ellipsis`/`maxLines` для длинных строк.
- Новые зависимости — осознанно и с проверкой совместимости платформ (Android/Windows/Web/Linux/macOS).

## Обновления и встроенный VPN (фундамент M0/M7)

- **Обновления по кнопке:** `lib/features/updates/` — `UpdateManifest`/`UpdateAsset`, `UpdateService` (параллельный
  опрос источников манифеста jsDelivr/raw/Releases с выбором самого свежего — защита от устаревшего CDN-кэша; зеркала файлов `gh-proxy.com`/`ghproxy.net`/`ghfast.top`,
  проверка размера и SHA-256, прогресс), `UpdateController` (idle/checking/available/downloading/done/error),
  `update_installer*.dart` (Android: MethodChannel `com.thodstein.omnicinema/updater.installApk` + FileProvider;
  Windows/Linux: сохранение в «Загрузки» и открытие; Web: ссылка в новой вкладке). UI — «Настройки → Обновления →
  Проверить обновления»; никаких фоновых авто-загрузок. Контракт и CI — `docs/08_UPDATES_AND_VPN.md`.
- **Встроенный VPN (движок из NahemVPN):** `lib/features/vpn/` — `SingBoxConfigParser` (валидация sing-box JSON:
  непустой `outbounds`, `inbounds` массив при наличии), `VpnController` (профиль в `SharedPreferences` — временно, до
  `flutter_secure_storage`; статусы unsupported/notConfigured/disconnected/connecting/connected/error + `refreshStatus`),
  `MethodChannelVpnPlatform` (канал `com.thodstein.omnicinema/vpn`: capabilities/status/lastError/prepare/connect/disconnect).
  Android: `libbox.aar` (sing-box v1.15 + AmneziaWG, arm64-v8a, minSdk 29) в `android/app/libs/`, `OmniVpnService`
  (`VpnService` + `libbox.PlatformInterface`, `openTun` из `TunOptions`, `protect(fd)`, foreground-уведомление),
  `VpnBridge`. Движок входит в APK → обновляется вместе с приложением кнопкой «Проверить обновления». Windows/Linux/Web —
  `unsupported`.
- **Проверки:** `flutter analyze --no-pub` (0 issues), `flutter test --no-pub` (16+ тестов: updates, vpn, widget,
  адаптивность), локальная Android-сборка `flutter build apk --debug --no-pub --build-number=1`
  (`kotlin.incremental=false` в `android/gradle.properties` — обход Windows-лока кэша Kotlin).

## Проверки

```powershell
$env:Path = "D:\tools\flutter\bin;D:\tools\flutter\bin\cache\dart-sdk\bin;" + $env:Path
cd apps\client
dart format lib test
flutter analyze --no-pub          # 0 issues (включая info/warning)
flutter test --no-pub
dart run build_runner build --delete-conflicting-outputs   # после изменения Drift-схемы
```

Из корня: `node scripts/oc-guard.mjs all`; при изменении обвязки — `project.verify` / `/verify`.

## Тесты

- Widget-тесты для экранов и состояний; тесты `LayoutDetector`/адаптивного каркаса; D-Pad-навигация (фокус, OK/Back,
  восстановление фокуса).
- Drift: in-memory БД, миграции с предыдущей версии, LWW-конфликты синхронизации (fake PocketBase/HTTP).
- Плеер: логика выбора источника/переключения при деградации, сохранение позиции, автопереход (без реального
  воспроизведения — через абстракцию).
- Тесты детерминированные, без сети (кроме loopback), временные каталоги удаляются в `finally`.
