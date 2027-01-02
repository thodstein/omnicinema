# 12. Мастер-план выполнения OmniCinema (2027-01-02)

> **Статус на 2027-01-02 (волна 14):** программа выполнена — §1.1–§1.9, §2 (D1–D10), §3 (манифест 1.6.0),
> §4 (фичи P1–P2) и §5 (тесты/CI/guard) реализованы и проверены; внешние пункты §1.10 и §3.3 остаются BLOCKED
> (см. `docs/10_BACKLOG.md`, `PROGRESS.md`). Итоги и доказательства — в `PROGRESS.md` (волна 14).

Документ фиксирует **полную программу работ**: закрытие всех незавершённых пунктов текущего плана проекта,
интеграцию open-source доноров (копирование разрешено владельцем), максимальное расширение источников и
развитие фич. Составлен по трём независимым исследованиям (2027-01-02): инвентаризация roadmap/PRD/backlog
против кода, обзор GitHub-доноров, live-проба новых источников из текущей сети; плюс результаты QA волны 12 на
реальном ТВ DEXP H32F8100Q (`192.168.0.2:5555`).

Обозначения приоритетов: **P0** — долг/блокер текущего плана, **P1** — высокая ценность и быстрая победа,
**P2** — важное развитие, **P3** — исследование/долгосрочно. Волны — предложенный порядок исполнения
(§6). Каждый пункт имеет критерий приёмки (DoD) и проверку.

Инварианты, которые соблюдает каждый пункт плана: Go Hub без Python/CGO (ModernC SQLite), Flutter-клиент,
декларативность источников (только `sources.manifest.json`), резолвер с жёстким дедлайном 4.5 с, split-tunnel
(прокси только для парсинга), изоляция Kids/Vault, отсутствие заглушек, русская локализация UI, секреты только в
env/Secrets, обязательная атрибуция доноров.

---

## 0. Состояние на входе (2027-01-02)

- **Закрыто волнами 1–12:** M0–M7, биометрия, P8b RU-локализация, донорские волны, 26 metadata-провайдеров,
  11 HTTP-балансеров, 5 торрент-агрегаторов + 11 Prowlarr-индексеров, 13 IPTV-плейлистов, 2 провайдера субтитров,
  TheIntroDB, Bergamot/Piper 1.9.2/LLM, SyncPlay, скробблинг Trakt/Shikimori, Rezka через community-прокси
  (манифест 1.5.3), группировка потоков, ТВ-клавиатура, ТВ-рендер-экономия. Проверки волны 12: Go 50/50 пакетов
  (`-race` по balancers/streams/api/manifest), Flutter 635/635, analyze 0, guard 7/7, prettier, cmp манифестов.
- **QA на реальном ТВ (волна 12, DEXP H32F8100Q, Android 9, armeabi-v7a, 1280×720):** TV split APK 0.4.4-qa
  (versionCode 3000, release-подпись, встроенные Hub+TorrServer, 20 OMNI-дефайнов) установлен поверх 0.4.3
  обновлением; каталог 347 тайтлов / 18 витрин; «Поиск…» по D-pad → экран «Поиск» с новой подсказкой
  `OK — клавиатура · Вниз — к результатам · Назад — очистить/к поиску`; OK открывает `TvKeyboardPanel`
  (АБВ-раскладка, фокус на «й», ряды клавиш и действия «Пробел/Стереть/Очистить/Найти/Закрыть» влезают в 720p без
  скролла). PSS в покое: 66 018 КБ против 85 764 КБ у сборки 1071 (замер до/после обновления). Детальные шаги
  (ввод текста D-pad, карточка Rezka, воспроизведение) и замеры CPU — в `PROGRESS.md` (волна 13).
- **Незакрытые пункты плана** — §1; **доноры** — §2; **источники** — §3; **фичи** — §4; **качество/CI** — §5.

---

## 1. Закрытие остатков плана проекта (долги и расхождения PRD ↔ код)

### 1.1 Синхронизация PocketBase: realtime-канал и дельты (P1)

- **Факт:** `account_controller.syncNow()` отправляет полный REST-снимок (`pocketbase_client.dart:108/128`),
  тогда как `FR-SYNC-02` (`docs/01_PRD.md:143-144`), `docs/02_ARCHITECTURE.md:15,196,248`, `M4.4`
  (`docs/05_ROADMAP_TASKS.md:107`) требуют WebSocket/SSE и LWW-дельты.
- **План:** пакет `apps/client/lib/features/account/` → выделить `sync/` слой: подписка `GET /api/realtime` (SSE)
  на коллекции `progress`/`bookmarks`/`settings`, дельта по `updated > lastCursor`, LWW-слияние в Drift,
  переподключение с экспоненциальной задержкой, offline-очередь (Drift `outbox`), single-flight push;
  `pocketbase_client.dart` получает `watchState()`/`pushDelta()`; опция в настройках «Синхронизация в реальном
  времени» (по умолчанию выкл. на ТВ-экономе, вкл. на Mobile/Desktop).
- **DoD:** fake-PocketBase (SSE + REST) в тестах: приход события обновляет Drift и UI без нажатия кнопки; конфликт
  LWW решается по `updated`; обрыв SSE → реконнект; офлайн-правки досылаются при возврате сети; тесты
  `account_sync_test.dart` расширены; `docs/02`/`08` синхронизированы.
- **Альтернатива (только по решению владельца):** официально зафиксировать REST-снимок и поправить PRD/02 —
  тогда пункт закрывается правкой документации.

### 1.2 Vault: «отдельная БД» и серверный Kids-scope (P1)

- **Факт:** Vault хранит каталог/постеры только в RAM без отдельной БД (`vault_controller.dart`), а Hub доверяет
  `profile_type` из тела/запроса (`api/router.go:465-479,716…`). `FR-VLT-03` и `FR-SEC-02` требуют изоляции на
  уровне БД и API.
- **План:**
  1. Клиент: отдельная зашифрованная Drift-БД `vault_separate.db` (ключ из `flutter_secure_storage`
     / Android Keystore; SQLCipher недоступен на web — на web только RAM) для метаданных и постеров Vault;
     очистка ключа/файла при выходе; тест, что общая БД и `SharedPreferences` не содержат vault-данных.
  2. Hub: серверные «профильные сессии» — `POST /api/v1/profiles/session` (PIN-проверка) выдаёт подписанный
     (HMAC) `profile_scope` токен с `kids=true` и TTL; при наличии заголовка `X-Omni-Profile` сервер сам
     применяет kids-фильтр и отклоняет `profile_type=standard` (403), пока сессия kids активна; Vault-маршруты
     по-прежнему требуют `X-Vault-Token`. Обратная совместимость: без заголовка поведение прежнее (клиенты
     старше сборки), но в embedded Hub заголовок шлётся всегда.
- **DoD:** тесты Hub: kids-scope → `/catalog/search` не отдаёт `18+`, попытка `profile_type=standard` с kids
  scope → 403; тесты клиента: отдельный файл БД, отсутствие утечек в общую БД; `docs/04` обновлён.

### 1.3 IPTV: AceStream-движок (FR-IPTV-04) (P2)

- **Факт:** в манифесте `acestream_engine {enabled:false, endpoint}` (`sources.manifest.json:688-691`), кода нет.
- **План:** адаптер `internal/iptv/acestream.go`: если `enabled` и задан `endpoint` (HTTP API внешнего движка,
  напр. `acestream-proxy`/`aceproxy`), Hub создаёт сессию (`POST /ace/start`, HLS/HTTP-выход) и отдаёт `StreamOption`
  с `source_type: acestream` → клиент воспроизводит как HTTP/HLS; при отсутствии движка — честный
  `ErrNoMatch`/`unsupported` без падения канала. Манифест: `endpoint`, `hls_prefix`, таймауты.
- **DoD:** unit-тесты на httptest-движок (start/play/stop, 5xx → ErrNoMatch), поле в `/iptv/channels`
  (`has_acestream`), клиентский fallback сообщает «AceStream недоступен»; живой тест — BLOCKED без движка.

### 1.4 Mobile: мониторинг скорости сети и автоподсказка HLS 1080p/720p (FR-TOR-03) (P2)

- **Факт:** нет в коде (есть только приоритет 1080p и failover).
- **План:** в `PlayerController`/`DownloadManager`: замер пропускной способности/буферизации (раз в 5 с по
  `player.stream.buffer`/`cache_stats` и фактическому битрейту), при устойчивом падении (< порога из
  `PlaybackPreferences.networkSpeedThresholdKbps`) и активном торренте — оверлей «Сеть медленная — переключить на
  HLS 1080p/720p?» с выбором из уже полученных онлайн-опций; авто-переключение по настройке (`autoSwitchOnSlow`).
- **DoD:** unit-тесты порогов/гистерезиса, widget-тест оверлея, настройка в «Воспроизведение»; на реальном
  телефоне проверить троттлингом (adb `svc data` или ограничением скорости).

### 1.5 VPN kill-switch (критерий M7) (P1)

- **Факт:** `OmniVpnService.kt:245` обрабатывает только `onRevoke`; kill-switch не реализован
  (`docs/08:235`).
- **План:** Android: при `connect` устанавливать `Builder.allowFamily(IPv4/IPv6)` и подсеть по умолчанию
  0.0.0.0/0 + `setUnderlyingNetworks(null)`; при отзыве/ошибке — немедленный `establish` пустого блокирующего
  интерфейса или `stopSelf` с уведомлением «VPN отключён — сеть заблокирована до переподключения» (настройка
  `killSwitch`, по умолчанию вкл. на Mobile); Desktop sidecar — системный прокси очищается, плюс правило
  блокировки не реализуемо без драйвера → честно документировать.
- **DoD:** тест `VpnBridge` (unit) + ручной QA на телефоне `ed5d93d4`: обрыв туннеля → HTTP-запросы падают,
  после переподключения работают; `docs/08` обновлён.

### 1.6 Windows installer (M6.4) (P1)

- **Факт:** CI публикует только portable zip (`build.yml:311-432`); `M6.4` требует portable/installer.
- **План:** job `windows` собирает установщик **Inno Setup** (`iscc`, предустановлен на `windows-latest`):
  `OmniCinemaSetup-<version>.exe` (ярлык меню Пуск, ассоциация `omnicinema://`, автозапуск обновления через
  `apply-update.ps1`, деинсталлятор), кладётся в Release и `omnicinema_update.json` (новый `asset_key` только
  для Windows installer); in-app апдейтер при наличии installer-ассета использует его, иначе zip.
- **DoD:** зелёный CI, `SHA256SUMS.txt` содержит installer, установка/удаление проверены на Windows-машине
  (локально — BLOCKED по ATL только для сборки из исходников; скачанный CI-артефакт ставится).

### 1.7 Платформенная матрица: Linux/macOS/iOS/Tizen/WebOS (P2/P3)

- **Факт:** PRD заявляет Windows/macOS/Linux + iOS/PWA + Tizen/WebOS; фактически собираются Android/Windows/Web/Docker.
- **План (P2):** Linux desktop CI-джоба (ubuntu-24.04: `flutter build linux --release`, артефакт tar.gz) —
  код уже есть (`apps/client/linux`); PWA-упаковка для Tizen (`.wgt`) / WebOS (`.ipk`) — отдельные скрипты на
  базе `flutter-tizen`/`flutter-webos` или TWA-обёртки (донор `sunic007/lampa-samsung` — идеи); **P3:** macOS/iOS
  — требуют macOS-раннера и Apple-подписи (внешний блокер), до этого явно сузить PRD.
- **DoD:** Linux-артефакт в CI и Release; Tizen/WebOS чек-лист PWA + инструкция; PRD синхронизирован с реальностью.

### 1.8 Синхронизация документации с кодом (P0)

- Исправить устаревшие места: `docs/03:558` (`REZKA_COOKIE` — уже не блокер, есть логин/worker),
  `docs/11:133-134` (TorrServer/PocketBase уже в автономной поставке), `docs/05` (модуль `internal/shelves` —
  фактически тикер `warmShelves` в `cmd/hub/main.go`; M4.4 — sync), `docs/02` (REST-снимок vs realtime),
  `docs/01` FR-TOR-03/FR-IPTV-04/FR-VLT-03 — отметить статус после реализации §1.1–1.5.
- **DoD:** `prettier --check`, отсутствие противоречий по grep «остаётся внешним блокером»/«не входят в поставку».

### 1.9 Решения, требующие фиксации (P0, без кода)

- Плеер: зафиксировать `media_kit`/libmpv как выбранный движок (ТЗ допускает ExoPlayer/media_kit) — строка в
  `docs/02`/`docs/04` и памяти.
- Vault: если владелец предпочтёт «RAM-only без отдельной БД» — заменить §1.2(1) на правку PRD.
- macOS/iOS: если нет планов Apple-раннеров — сузить PRD до Windows+Linux+Android+Web.

### 1.10 Внешние BLOCKED (не требуют кода; владельцу — решение/ресурс)

| Пункт                     | Что нужно                                                                             | Проверка                                                         |
| ------------------------- | ------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| Rezka Premium             | подписка либо стабильный community-прокси                                             | `TestLiveRezka`, `TestLiveRezkaWorker`, resolve с resident IP    |
| CDN Rezka                 | IP-привязка ссылок: embedded Hub на устройстве — ок, датацентр-Hub — 404              | live на TV/телефоне                                              |
| Квоты ключей              | OMDb 1000/сут, PoiskKino ~200/сут, KP 500/сут — fallback-ключи обязательны            | `/health`, live-тесты                                            |
| YouTube/Dailymotion/Vimeo | YouTube играет только с VPN (TLS-блок googlevideo), Dailymotion CF/geo, Vimeo CAPTCHA | live с VPN/без                                                   |
| WARP-регистрация          | `api.cloudflareclient.com` timeout локально                                           | `vpn_warp` live                                                  |
| Docker                    | установить Docker Desktop/WSL2 или удалённый хост                                     | `docker compose up`, live Prowlarr/JacRed/FlareSolverr/bitmagnet |
| Windows ATL               | `Microsoft.VisualStudio.Component.VC.ATL` (права админа)                              | локальная сборка Windows из исходников                           |
| ТВ DEXP                   | AFR — панель только 1280×720@60; passthrough — нужен HDMI-ресивер                     | `dumpsys display`                                                |
| LLM-перевод               | `LLM_TRANSLATION_API_KEY`/`BASE_URL`                                                  | `/localization` job с engine=llm                                 |
| PocketBase на Android     | официальных сборок нет; ModernC SQLite → SIGSYS                                       | внешний PocketBase                                               |
| VPN на armeabi-v7a/API<29 | libbox только arm64-v8a                                                               | `VpnBridge.capabilities`                                         |

---

## 2. Интеграция доноров (копирование разрешено, лицензии учитываем)

Правила: MIT/Apache/BSD/MPL — копируем с атрибуцией; GPL/AGPL — разрешено решением владельца, обязательны
комментарий-атрибуция в файле (`// Адаптировано из <repo> (<файл>), <лицензия>`), запись в
`docs/11_OPEN_SOURCE_DONORS.md` §13 и сохранение уведомления о лицензии; Python-код не копируем (инвариант),
переписываем алгоритмы на Go/Dart; чужие ключи/токены не тянем.

### 2.1 ТОП-10 донорских заимствований (P1–P2)

| #   | Донор (лицензия)                                                                                     | Что берём                                                                                                                                                         | Куда в OmniCinema                                                                                                                                                                         | Критерий приёмки                                                                                                             |
| --- | ---------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| D1  | `n0madic/go-filmix` (MIT)                                                                            | клиент Filmix (`filmix.go`, `auth/`, `download/`, декодер `#2` из 5 base64-чанков, host discovery)                                                                | `backend/internal/balancers/filmix.go` + `filmix_adapter` в манифесте, env `FILMIX_USER/FILMIX_PASS` (allowlist Go+Rust)                                                                  | unit-тесты декодера/сериалов/SSRF; live с аккаунтом (`ErrNoMatch` для гостя 480p при Pro-контенте); P1 при наличии аккаунта  |
| D2  | `trinity-aml/jacred-go` (GPL-3.0) + `ulov`                                                           | Go-парсеры ~25 RU-трекеров (`cron/*`, `testdata`): rutracker, rutor, kinozal, nnmclub, megapeer, toloka, selezen, bitru, lostfilm, anidub, aniliberty…            | `backend/internal/torrents/<tracker>_direct.go` + `aggregators` type `direct_<name>`; убирает зависимость от JacRed                                                                       | табличные тесты на фикстурах донора, магниты/сиды, 403/CF → ошибка без demote health; live для key-free                      |
| D3  | `yjl9903/AnimeGarden` (AGPL-3.0, API live 200)                                                       | `GET https://api.animes.garden/resources?page&pageSize&search`                                                                                                    | `internal/torrents/animegarden.go` (type `animegarden`) + агрегатор `animegarden_public`                                                                                                  | тест JSON-фикстуры, пустой ответ → ErrNoMatch, пагинация                                                                     |
| D4  | `bitmagnet-io/bitmagnet` (MIT)                                                                       | DHT-индексатор с GraphQL                                                                                                                                          | сервис в `docker-compose.yml` + `internal/torrents/bitmagnet.go`                                                                                                                          | фикстура GraphQL, infoHash→magnet, лимит; live BLOCKED без Docker                                                            |
| D5  | `lampac-nextgen/lampac` → `Modules/OnlineRUS/Redheadsound` (AGPL-3.0)                                | `Api.cs`/`Ladoni.cs`/`StreamData.cs`: поиск → `ladoni.pro/lat/{ID}` → `window.playerData` → master m3u8                                                           | `internal/balancers/rhs.go` + `rhs_adapter` (mirrors, RU-IP)                                                                                                                              | фикстура `playerData` (озвучки/сезоны/качество), 545-байт заглушка → ErrNoMatch, кэш зеркал; live только с RU-IP             |
| D6  | `aniskip/aniskip-api` (MIT) + `ajayyy/SponsorBlock` (GPL-3.0)                                        | `GET /v2/skip-times/{mal}/{ep}`; SponsorBlock `GET /api/skipSegments/{sha256[:4]}`                                                                                | `internal/intro/aniskip.go`, `sponsorblock.go`; цепочка `intro_markers`: TheIntroDB → AniSkip (по MAL из AniList/Shikimori) → SponsorBlock (для `youtube:`), кэш SQLite + circuit breaker | фикстуры found/op/ed и segments; 404/пусто → не ошибка; live-тесты; UI-категории SponsorBlock в настройках                   |
| D7  | `LavX/bazarr-provider-catalog` (MIT) + `Augustofabg/AIOsubs` (GPL-3.0) + `asticode/go-astisub` (MIT) | провайдеры fansubs.ru / Subvault (`api.subvault.tv`) / BSPlayer (SOAP); ранжирование hash→release-name ≥85 %→язык, ISO 639-2→1; серверная конвертация ASS→SRT/VTT | `internal/subtitles/{fansubs,subvault,bsplayer,ranking,convert}.go`, новые `subtitle_sources`; лимиты ZIP, Referer/UA, redirect-guard                                                     | unit-фикстуры HTML/JSON/SOAP; порядок ранжирования; дедуп по URL/ID/hash; конвертация ASS-теста; live fansubs только с RU-IP |
| D8  | `erengy/anitomy` (MPL-2.0) / `nssteinbrenner/anitogo`                                                | расширенный разбор релиз-имён: fansub, эпизод/сезон, CRC32, source, audio, batch, диапазон серий                                                                  | `backend/internal/release/release.go` (сейчас 107 строк regex)                                                                                                                            | таблица 50+ имён из тест-кейсов Anitomy, fuzz, текущие ожидания сохранены                                                    |
| D9  | `mpv-android/mpv-android` (MIT) + `yuliskov/SmartTube` (MIT)                                         | HDR/тонемаппинг (`target-colorspace-hint`, `tone-mapping`), MediaSession-метаданные/кнопки пульта, вторые субтитры (dual subs), scalers/deband                    | `media_kit_backend.dart`, `mpv_property*.dart`, `MainActivity.kt`, `PlaybackPreferences` («HDR/тонемаппинг», «Вторые субтитры»)                                                           | тесты маппинга свойств (web stub no-op), персист настройки, widget-переключатель; ручной QA на ТВ                            |
| D10 | `4gray/iptvnator` (MIT) + `AIOStreams` (AGPL-3.0, идеи) + `AIOsubs`                                  | Xtream Codes/Stalker-плейлисты через манифест, EPG-поиск/алиасы каналов; фильтры/сортировки потоков (resolution/HDR/DV/audio/language/seeders/regex)              | `internal/iptv` (Xtream-парсер+манифест), `ui/` EPG-поиск; `streams.go` фильтры-подписи                                                                                                   | тесты Xtream JSON→Channel, EPG-алиасы; фильтры применяются в resolve без изменения контракта                                 |

### 2.2 Резервные донорские направления (P3)

- `anacrolix/torrent` (MPL-2.0) — in-process BitTorrent-стриминг вместо внешнего TorrServer (большой объём).
- `ardanlabs/bucky` (Apache-2.0) — генерация субтитров из аудио (Whisper.cpp из Go) для контента без субтитров.
- `kaegi/alass` (GPL-3.0) — авто-синхронизация субтитров (алгоритм → Dart).
- `rtp2httpd` (GPL-2.0) — multicast RTP→HTTP для IPTV-провайдеров (Go-порт, по запросу).
- `SIMKL/API` — третий scrobbler (после Trakt/Shikimori), требует регистрации приложения.
- `manami-project/anime-offline-database` (ODbL) — кросс-ID аниме MAL/AniList/Kitsu/Shikimori (атрибуция ODbL).
- `Stremio/stremio-core` (MIT), `REVENGE977/stremio-enhanced` (MIT) — идеи каталога/настроек Desktop.
- `flutter-tizen`/`flutter-webos` (BSD-3) — нативные embedder'ы для Tizen/WebOS (альтернатива PWA).
- `tuliprox` (MIT), `m3u-editor` (лицензия NOASSERTION — сначала уточнить), `iptv-org/epg` (Unlicense) — EPG-алиасы,
  готовые XMLTV-выгрузки, нормализация M3U.

---

## 3. Расширение источников (live-проба 2027-01-02)

Все кандидаты ниже проверены curl с машины разработки (VPN Варшава + частично RU-выход). Новая версия манифеста —
**1.6.0**; обязательные правки: allowlist env/типов в `backend/internal/manifest/manifest.go` **и**
`tools/oc-guard/src/manifest.rs`, регистрация в `backend/cmd/hub/main.go`, синхронизация копии
`apps/client/assets/hub/sources.manifest.json` (`cmp`), фикстуры+unit-тесты, live-тесты под env-флагами,
Kids fail-closed, SSRF/redirect-guard, санитизация ссылок.

### 3.1 P1–P2: добавляем первыми

| ID / type                             | Секция манифеста                       | Endpoint (live)                                                                                                          | Что даёт                                                       | Замечания реализации                                                                                                      |
| ------------------------------------- | -------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `animevost` + `animevost_adapter`     | metadata + http_balancers              | `api.animevost.org/animevost/api/v0.2/GetInfo/{id}` (200 JSON), `frame.php`→`frame5.php`→`std/hd.miskuzi.link` (MP4 206) | RU-озвучка аниме, прямые MP4 360/720                           | цепочка 4–6 с → фон/partial как Rezka; ссылки с `ip=` привязкой (проверить с RU-IP); **не Kids** (соседний adult-контент) |
| `subf2m`                              | `subtitle_sources`                     | поиск → карточка → `/russian` (нужен Referer) → `/download` 302 → ZIP                                                    | RU-субтитры для фильмов/сериалов (сейчас только OpenSubtitles) | ZIP-распаковка с лимитом `max_subtitle_bytes`, Referer/UA, redirect-guard, кодировки                                      |
| `epgshare01`                          | `iptv_sources.epg_xmltv_urls`          | `epgshare01.online/epgshare01/epg_ripper_{UK1,PL1,DE1,…}.xml.gz` (gzip XMLTV 3–9 МБ)                                     | EPG для международных каналов iptv-org                         | не брать `ALL_SOURCES` (219 МБ); RU-файла нет                                                                             |
| `bt4g_public` / `bt4g`                | `torrent_providers.aggregators`        | `GET bt4gprx.com/search?q=&page=rss` (RSS+magnet, 2 с)                                                                   | key-free поиск с кириллицей (Knaben её не индексирует)         | RSS без seeders/size → nullable seeders (не резать `seeders<5`), фильтр adult-мусора                                      |
| `wikimedia` + `wikimedia_adapter`     | metadata + balancers                   | `commons.wikimedia.org/w/api.php` categorymembers/videoinfo → HLS/DASH/webm                                              | public domain/CC видео (док/клипы)                             | свой User-Agent; поиск нестабилен (retry как Wikipedia); лицензии файлов показывать; UGC — не Kids                        |
| `nasa` + `nasa_adapter`               | metadata + balancers                   | `images-api.nasa.gov/search?media_type=video&q=` → `/asset/{id}` → MP4                                                   | public domain образовательный/документальный контент           | выбирать меньший derivative; язык EN                                                                                      |
| `vimeo_staff_picks` + `vimeo_adapter` | media_feeds + balancers                | RSS Staff Picks + oEmbed + `player.vimeo.com/video/{id}/config` (HLS/MP4)                                                | клипы/короткометражки без YouTube                              | поиск Vimeo API требует токен — только RSS-каналы; ссылки временные                                                       |
| `anime365`                            | metadata (`anilist`/`shikimori`-класс) | `smotret-anime.online/api/series`, `/episodes` (JSON)                                                                    | богатый аниме-каталог + кросс-ID                               | поток не подтверждён (`data-sources=[]`) → пока metadata-only                                                             |
| `eztv_public` / `eztv`                | aggregators                            | `eztvx.to/api/get-torrents?limit&page` (JSON: seeds, peers, imdb_id, s/e, size)                                          | свежие западные сериалы                                        | серверного поиска нет → скан 1–2 страниц + локальный фильтр                                                               |
| `iptv_lang_rus` (+ `free_tv_iptv`)    | `iptv_sources`                         | `iptv-org.github.io/iptv/languages/rus.m3u` (+555 каналов); `Free-TV/IPTV playlist.m3u8`                                 | +RU-язычные каналы СНГ; доп. плейлист                          | дедуп уже есть; проверить лицензию Free-TV                                                                                |

### 3.2 P3 / условные

- `mikan_public` (RSS+torrent, CN-сабы), `dmhy_public` (RSS→HTML), `nyaa_rss` (лёгкий RSS для автономного Hub без
  Prowlarr), `anidb_titles` (gzip XML алиасы), `douban` (7.9 с, CN), `animego`/`kinogo`/`yummyanime` (HTML, хрупко;
  kinogo embed не воспроизводится — нужен реверс), `mailru_video` (внутренний API), `addic7ed` (12.6 с, EN-сериалы),
  `yifysubtitles` (скачивание ZIP за CF), `subdl` (нужен ключ `SUBDL_API_KEY`), `opensubtitles.com` (нужен ключ),
  `i.mjh.nz/PlutoTV` (только XMLTV), `epg.best` (платный), `anime365` playback, `IVI mobile API` (ToS),
  `Smotrim.ru`/`Odysee` (из docs/11 — потоки не подтверждены), `bitmagnet` (D4, нужен Docker).

### 3.3 BLOCKED / FAIL по live-пробе (не тратить время)

BitSearch/SolidTorrents (домены мертвы), TorrentGalaxy (NXDOMAIN), TokyoTosho/AniDex/Zooqle (TLS/connect),
Rutracker (403 CF + логин), Sibnet и AnimeJoy (timeout с EU-выхода; проверить только с RU-IP), Filmix API (404 —
нужен партнёрский токен/аккаунт), Vibix (партнёрский API), VideoCDN/Looked/Podnapisi (NXDOMAIN), Ashdi (парковка),
Dzen (SSO-редирект), SubDL/OpenSubtitles.com (403 без ключа), TVDB/Fanart.tv/AnimeSchedule (401),
TED RSS (404), PlutoTV m3u8 (404).

---

## 4. Новые фичи (из доноров и пробелов)

| Приоритет | Фича                                                                               | Источник/донор                    | Куда                                                            | Критерий                                                                                          |
| --------- | ---------------------------------------------------------------------------------- | --------------------------------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| P1        | **Hero-трейлер фоном** на главной (muted-превью, на ТВ-экономе отключён/по кнопке) | `hero_trailer_backdrop` (docs/11) | `ui/home_screen.dart`, `omni_components.dart` (`SpotlightHero`) | widget-тест: на ТВ не запускается, на Desktop играет без звука; настройка в `PlaybackPreferences` |
| P1        | **SponsorBlock/AniSkip** skip-сегменты + категории в настройках                    | D6                                | Hub `internal/intro`, `media_detail`/player                     | live-тест API; UI-переключатели категорий; skip работает в плеере                                 |
| P1        | **HDR/тонемаппинг + MediaSession**                                                 | D9                                | `mpv_property*.dart`, `MainActivity.kt`                         | тесты свойств, ручной QA на ТВ                                                                    |
| P1        | **Вторые субтитры (dual subs)**                                                    | D9                                | `MediaKitBackend` (второй sub-track), настройки                 | widget/unit-тест маппинга; QA на Android                                                          |
| P2        | **Auto-sync субтитров** (alass-подход: cross-correlation по таймкодам)             | `kaegi/alass`                     | `features/player` + кнопка «Синхронизировать»                   | unit-тест на сдвиге/растяжении SRT; кнопка в плеере                                               |
| P2        | **Профили аудио-устройства**                                                       | docs/11 §7                        | `PlaybackPreferences`, настройки                                | список устройств на Desktop/Android, персист                                                      |
| P2        | **Xtream Codes / Stalker IPTV** через манифест                                     | D10 (`iptvnator`)                 | `internal/iptv`, настройки источников                           | тесты парсинга, секреты в env                                                                     |
| P2        | **EPG-поиск и алиасы каналов**                                                     | D10, `m3u-editor` идеи            | `internal/iptv/epg.go`, UI IPTV                                 | тест сопоставления имён/алиасов, поиск по программам                                              |
| P2        | **Экспорт/импорт всех настроек и профилей** (бэкап)                                | собственное                       | настройки                                                       | JSON-бэкап, тесты round-trip (частично уже есть)                                                  |
| P2        | **Фильтры выдачи потоков** (HDR/DV/язык/качество/сиды)                             | `AIOStreams` идеи                 | `streams.go` + UI секции потоков                                | unit-тесты фильтров; чипы в детальном экране                                                      |
| P3        | **ASR-субтитры** (аудио→текст)                                                     | `bucky`/Whisper                   | `internal/localization`                                         | POC на 1 файле, требования к CPU/RAM                                                              |
| P3        | **Полный дубляж с миксом** (ffmpeg/Go)                                             | docs/09                           | `internal/localization`                                         | архитектурная проработка (внешний ffmpeg)                                                         |
| P3        | **In-process BitTorrent-стриминг**                                                 | `anacrolix/torrent`               | `internal/torrents`                                             | POC, сравнение RAM/CPU с TorrServer                                                               |
| P3        | **Multicast IPTV прокси**                                                          | `rtp2httpd`                       | `internal/iptv`                                                 | POC Go-порта                                                                                      |
| P3        | **Simkl scrobble**                                                                 | `SIMKL/API`                       | `internal/scrobble`                                             | OAuth-flow, тесты                                                                                 |

---

## 5. Качество, безопасность, CI и релизы

- **Тесты на каждый новый источник/донора:** unit с фикстурами (httptest/JSON/HTML/RSS/gzip/ZIP), live-тесты под
  `OMNICINEMA_LIVE_*` (не в CI), `-race` для новых пакетов, Kids fail-closed тесты, SSRF/redirect-guard тесты,
  лимиты размеров ответов/архивов.
- **Guard-валидация:** синхронно расширять allowlist'ы в `backend/internal/manifest/manifest.go` и
  `tools/oc-guard/src/manifest.rs` (типы агрегаторов, провайдеров, балансеров, env-имена) + тесты Rust; `cmp`
  манифестов в CI.
- **Контракт:** изменения `openapi.yaml` до кода (новые поля `/intro/markers` и пр.), `oc-guard openapi`.
- **Безопасность:** новые HTML-скрейперы — только через `transport.NewRedirectGuardedClient`, `SafeNetworkError`,
  `validateEmbedURL`; новые ключи — env + `IsAllowedManifestEnvName` + `.env.example` + GitHub Secrets +
  `--dart-define=OMNI_*` для embedded Hub; не логировать токены; Vault-изоляция сохраняется.
- **Производительность ТВ:** каждый новый UI-эффект проходит `OmniTheme.lowPower` (ТВ-эконом); бюджеты из волны 5
  (0 % CPU в покое, PSS ≤ ~85 МБ) проверять `top`/`dumpsys meminfo` на DEXP.
- **CI:** Linux desktop job (§1.7), Windows Inno Setup (§1.6), `go test -race` по новым пакетам; релизы build-<N>
  и теги vX.Y.Z по текущей схеме; `omnicinema_update.json` с новыми ассетами.
- **Атрибуция доноров:** `docs/11_OPEN_SOURCE_DONORS.md` §13, комментарии в файлах; лицензии GPL/AGPL —
  по решению владельца, с сохранением уведомления.

---

## 6. Дорожная карта волн (предлагаемый порядок исполнения)

### Волна 13 — «Долги P0 + быстрые источники и доноры» (1–2 дня)

1. §1.8 синхронизация документации + §1.9 решения (плеер/Vault/платформы).
2. QA ТВ: закрыть полный сценарий (ввод D-pad, карточка Rezka, воспроизведение, замеры CPU/PSS), зафиксировать в
   `PROGRESS.md`.
3. Источники: `epgshare01`, `iptv_lang_rus`, `subf2m`, `bt4g_public` (4 источника + тесты + манифест 1.6.0).
4. Доноры: D6 (AniSkip+SponsorBlock), D8 (Anitomy-парсер), D9 (HDR/MediaSession/dual subs — каркас настроек).
5. §1.5 VPN kill-switch (Android) + §1.6 Windows installer.
6. Полный gate: Go/race, Flutter, guard, prettier, cmp, live-тесты; релиз build-<N>.

### Волна 14 — «Новые семейства источников + синхронизация»

1. `animevost` (+partial/фон), `wikimedia`, `nasa`, `vimeo_staff_picks`, `anime365` (metadata), `eztv_public`.
2. §1.1 realtime-синхронизация PocketBase (или решение владельца), §1.2 Vault-БД + Kids-scope, §1.4 speed monitor.
3. D7 субтитры (fansubs/subvault/bsplayer + ранжирование + go-astisub).
4. Hero-трейлер, фильтры потоков, EPG-поиск.
5. Релиз + QA на ТВ/телефоне/эмуляторе.

### Волна 15 — «Тяжёлые доноры и RU-трекеры»

1. D1 Filmix (после решения по аккаунту), D2 прямые RU-трекеры (jacred-go), D3 AnimeGarden, D4 bitmagnet
   (при наличии Docker), D5 Redheadsound (live с RU-IP).
2. Xtream/Stalker IPTV (D10), авто-синхронизация субтитров (alass), профили аудио-устройства.
3. Релиз + live-проверки.

### Волна 16 — «Платформы и P3-исследования»

1. Linux desktop CI, Tizen/WebOS PWA-упаковка, macOS/iOS решение.
2. Simkl, ASR-субтитры (POC), полный дубляж (проработка), multicast, anacrolix POC.
3. Итоговый аудит PRD ↔ код, обновление матрицы покрытия.

---

## 7. Матрица трассировки (сводно)

| Область                                      | Пункты         | Приоритет | Волна        |
| -------------------------------------------- | -------------- | --------- | ------------ |
| Документация/решения                         | §1.8, §1.9     | P0        | 13           |
| QA ТВ (закрытие волны 12)                    | §1.10, QA в §0 | P0        | 13           |
| Синхронизация realtime + Vault БД/Kids scope | §1.1, §1.2     | P1        | 14           |
| AceStream, speed monitor                     | §1.3, §1.4     | P2        | 14           |
| VPN kill-switch, Windows installer           | §1.5, §1.6     | P1        | 13           |
| Linux/Tizen/WebOS/macOS                      | §1.7           | P2/P3     | 16           |
| Доноры D1–D10                                | §2.1           | P1/P2     | 13–15        |
| Доноры резерв                                | §2.2           | P3        | 16           |
| Источники P1–P2 (10 шт.)                     | §3.1           | P1/P2     | 13–14        |
| Источники P3                                 | §3.2           | P3        | 15–16        |
| Фичи P1                                      | §4             | P1        | 13–14        |
| Фичи P2/P3                                   | §4             | P2/P3     | 14–16        |
| Качество/CI/релизы                           | §5             | P0        | каждая волна |

## 8. Решения владельца, нужные до старта соответствующих волн

1. **Rezka:** остаёмся на community-прокси (бесплатно, нестабильно, IP-привязка CDN) или покупаем HDrezka Premium
   (стабильно, 25 €/6 мес или 45 €/год) — влияет на приоритет D5/прокси-зеркал.
2. **Filmix:** есть ли аккаунт (free/Pro) и допустимо ли использовать сервис — от этого зависит D1.
3. **Vault и синхронизация:** подтвердить реализацию realtime-синхронизации и отдельной Vault-БД (или официально
   закрепить текущий REST/RAM-вариант в PRD).
4. **Платформы:** нужны ли Linux desktop / Tizen / WebOS / macOS-iOS в поставке; для macOS/iOS — Apple-раннеры и
   подпись.
5. **Ключи:** `SUBDL_API_KEY`, `LLM_TRANSLATION_API_KEY`, TVDB/Fanart (если добавлять провайдеры с ключами),
   аккаунт для live-проверки Redheadsound/fansubs с RU-IP.
6. **Лицензии:** подтверждение копирования GPL/AGPL-доноров (D2, D3, D5, D7-часть, D10-часть) с обязательной
   атрибуцией в `docs/11` §13.
7. **Docker-хост:** наличие Docker (локально/удалённо) для bitmagnet/Prowlarr/JacRed/FlareSolverr.
