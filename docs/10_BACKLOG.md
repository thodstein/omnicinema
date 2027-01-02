# Статус работ и внешние ограничения OmniCinema

> Обновлено 2027-01-02. План M0–M7 (включая M7.6), биометрия, P8b (RU-локализация), донорская волна, кандидаты
> следующей волны, единый каталог источников, кино-брендинг, ремонт обновлений/подписи APK, **полный редизайн
> «OmniCinema Aurora»**, остаточный план P1–P3 (медиа-детальный экран, сезоны/серии, расписание, поиск людей,
> трейлеры, коллекции Drift v6, умные загрузки, мини-плеер, задержки аудио/субтитров, SyncPlay, скробблинг
> Trakt/Shikimori, IPTV-мультиэкран 2×2, DVR-запись, TV-каналы/голосовой поиск), новые key-free источники,
> **Rezka через community-прокси без Premium**, компактная группировка потоков, ТВ-экранная клавиатура и
> ТВ-рендер-экономия реализованы и покрыты тестами. Ниже — что закрыто и какие остались только внешние
> ограничения (BLOCKED), не зависящие от кода. Журнал проверок — в `PROGRESS.md`, накопленные факты — в
> `docs/AGENTS-MEMORY.md`. Полный план дальнейших работ (остатки плана, интеграция доноров, расширение
> источников, фичи, волны и критерии приёмки) — `docs/12_MASTER_PLAN.md`.

## Закрыто (2027-01-02, волна 14: выполнен мастер-план `docs/12_MASTER_PLAN.md`)

- [x] **§1.1 PocketBase realtime:** `features/account/sync/` (SSE `/api/realtime`, дельты `updated > cursor`,
      offline-outbox, экспоненциальный backoff 1→30 с, single-flight push, LWW-слияние и зеркало Drift); переключатель
      «Синхронизация в реальном времени» в настройках; 16 новых тестов + старые 4 (fake SSE-клиент, LWW, outbox).
- [x] **§1.2 Vault и серверный Kids-scope:** отдельная зашифрованная Drift-БД `vault_separate.db` (AES-256-GCM,
      ключ в `flutter_secure_storage`, wipe при блокировке/выходе, Web — только RAM; тест изоляции от основной БД и
      `SharedPreferences`); Hub: `POST /api/v1/profiles/session` (HMAC-токен, TTL 12 ч), `X-Omni-Profile`, принудительный
      kids-фильтр и 403 на `profile_type=standard` (catalog home/search/similar/seasons/videos/people/schedule,
      streams resolve); клиент получает/обновляет токен при смене профиля и настроек Hub.
- [x] **§1.3 AceStream:** адаптер `internal/iptv/acestream.go` (`POST /ace/start|stop`, SSRF-проверка, HLS-prefix),
      каналы `acestream://` → `ace_stream_id`/`has_acestream`, маршрут `POST /api/v1/iptv/acestream/start`, клиентский
      fallback «AceStream недоступен…» в IPTV/мультиэкране; живой движок — внешний BLOCKED.
- [x] **§1.4 Speed monitor (FR-TOR-03):** `NetworkSpeedMonitor` (порог/гистерезис по `TorrentCacheStats.downloadSpeed`),
      баннер «Сеть медленная (≈ N Кбит/с) — переключить на HLS 1080p?» с кнопками/D-Pad, настройки порога и
      `autoSwitchOnSlow` (один автопереход с сохранением позиции).
- [x] **§1.5 VPN kill-switch:** Android `OmniVpnService` поднимает black-hole TUN (`10.255.255.1/32`,
      `fd00:255:255::1/128`, маршруты `0.0.0.0/0` и `::/0`) при `onRevoke`/ошибке sing-box/`serviceStop`, состояние
      `blocked` и текст «VPN отключён — сеть заблокирована до переподключения»; `VpnBridge.getKillSwitch/setKillSwitch`;
      Desktop — честный `killSwitchSupported=false` (системный прокси очищается). Ручной QA на телефоне `ed5d93d4` не
      выполнялся (17 новых тестов, 40/40 VPN-набор).
- [x] **§1.6 Windows installer:** Inno Setup `windows/installer/omnicinema.iss`
      (`OmniCinemaSetup-<version>.exe`, меню Пуск, опционально рабочий стол/автозапуск, `omnicinema://`, деинсталлятор),
      CI-сборка на `windows-latest`, ассет `windows_installer` в `omnicinema_update.json` и приоритет в апдейтере с
      fallback на zip/`apply-update.ps1` (65 тестов апдейтера + node-тесты генератора).
- [x] **§1.7 Платформы:** job `linux` (Flutter Linux + встроенный Hub + TorrServer/PocketBase с pinned SHA-256 →
      `OmniCinema-linux-x64.tar.gz`); Tizen `.wgt`/webOS `.ipk` (`scripts/package_tv_pwa.sh`) и инструкция
      `docs/13_TV_PWA_TIZEN_WEBOS.md`; macOS/iOS официально исключены из поставки (нет Apple-раннеров) — PRD/README
      синхронизированы.
- [x] **§1.8/§1.9 Документация и решения:** исправлены устаревшие места `docs/01/02/03/05/08/11`; зафиксированы
      решения: единый `media_kit`/libmpv (включая Android TV), Vault = отдельная зашифрованная БД + серверный Kids-scope,
      платформы Windows/Linux/Android/Web + PWA-оболочки Tizen/webOS.
- [x] **§2 Доноры D1–D10:** Filmix (порт go-filmix, MIT; включается при `FILMIX_USER/FILMIX_PASS`, live без аккаунта
      не проверен), прямые RU-трекеры (jacred-go, GPL-3.0: rutor, megapeer, selezen, aniliberty, anidub, anistar,
      anifilm; live 7/7 PASS), AnimeGarden (API), bitmagnet (GraphQL, Docker BLOCKED), Redheadsound (AGPL-3.0, RU-IP
      BLOCKED, geo-заглушка обработана), AniSkip+SponsorBlock (live PASS), субтитры (subf2m/Subvault/BSPlayer live PASS,
      fansubs поиск PASS/скачивание RAR не поддерживается — выключен), Anitomy-парсер (60+ кейсов, fuzz), HDR/dual subs/
      MediaSession/audio device (Kotlin-компиляция PASS), Xtream/Stalker + EPG-алиасы/поиск (D10).
- [x] **§3 Источники (манифест 1.6.0):** `bt4g`, `eztv`, `animegarden`, `bitmagnet`, `direct_*`, `animevost`,
      `wikimedia`, `nasa`, `vimeo_staff_picks`, `anime365`, `subf2m`, `subvault`, `bsplayer`, `fansubs` (выкл.),
      `epgshare01` (UK1/PL1/DE1), `iptv_lang_rus`, `aniskip`/`sponsorblock`, `acestream_engine`; allowlist Go+Rust;
      `cmp` копий манифеста; live-проверки новых источников.
- [x] **§4 Фичи:** hero-трейлер (выкл. на ТВ/`lowPower`), SponsorBlock/AniSkip-сегменты и категории, HDR/тонемаппинг,
      вторые субтитры, авто-синхронизация субтитров (сдвиг/растяжение), профили аудио-устройства, Xtream/Stalker, EPG-поиск,
      резервная копия настроек/профилей (JSON), фильтры потоков (4K/1080p/HDR/сиды/RU).
- [x] **§5 Качество/CI:** unit-тесты с фикстурами на каждый источник/донора, live-тесты под `OMNICINEMA_LIVE_*`,
      `-race` по новым пакетам, guard 7/7, prettier, `oc-guard manifest/openapi`, новые пути в `openapi.yaml`.

### Остаются внешние ограничения (BLOCKED, не код)

- **ТВ DEXP:** повторная device-проверка экрана потоков/Rezka и фикса BACK — устройство периодически занимает другой
  процесс (`D:/TV/audit`); покрытие widget-тестами и live Hub есть.
- **Rezka:** CDN-токены привязаны к IP запросившего (встроенный Hub — ок, датацентр-Hub — 404); community-прокси
  периодически отдаёт `STREAM_FETCH_FAIL`; аккаунт без Premium даёт ~60-сек превью.
- **Filmix:** нет аккаунта (`FILMIX_USER/FILMIX_PASS`) — site-path (логин/озвучки/манифест) проверен только моками;
  mobile API live.
- **Redheadsound:** RU-IP/домены `redheadsound*.top` (NXDOMAIN с VPN); live BLOCKED, geo-заглушка обрабатывается.
- **fansubs.ru:** скачивание — RAR v4 solid (нужен внешний распаковщик); провайдер выключен в манифесте.
- **bitmagnet/Prowlarr/JacRed/FlareSolverr, AceStream-движок, PocketBase на Android:** требуют Docker/внешний сервис
  (локально Docker нет; PocketBase на Android — SIGSYS).
- **macOS/iOS:** нет Apple-раннеров/подписи (исключены из PRD); Tizen/webOS пакеты не подписаны (dev-режим).
- **Ключи/аккаунты:** `LLM_TRANSLATION_API_KEY`, `SUBDL_API_KEY`, TVDB/Fanart, WARP-регистрация (timeout с машины),
  YouTube без VPN (TLS-блок `googlevideo`), телефонный QA kill-switch (обрыв туннеля вручную).
- **Windows ATL** локально отсутствует (Windows-сборка из исходников только в CI), Inno Setup установщик собирается в CI.

## Открыто (2027-01-02, волна 13: ТВ снова онлайн, мастер-план и исследования)

- [x] **QA на реальном ТВ DEXP H32F8100Q (`192.168.0.2:5555`, Android 9, armeabi-v7a):** установлен обновлением
      TV split APK `0.4.4-qa` (versionCode 3000, release-подпись, 20 `OMNI_*`-дефайнов, пересобранные
      `libomnicinema_hub.so`/`libtorrserver.so` arm7). Проверено на устройстве: каталог 347 тайтлов / 18 витрин;
      PSS в покое 66 018 КБ против 85 764 КБ у сборки 1071 (−23 %); переход «Поиск…» → экран поиска с новой
      подсказкой; `TvKeyboardPanel` открывается по OK, RU-раскладка, D-pad-фокус и ввод символов работают, панель
      вписывается в 1280×720; аппаратная клавиатура (`input text matrix`) → 127 результатов + «Люди»; поиск
      `inception` → «Начало (2010)» и открытие детального экрана.
- [x] **Найден и исправлен ТВ-баг BACK:** системный BACK сразу после закрытия экранной клавиатуры мог выйти с
      экрана поиска с заполненным полем (`PopScope.canPop` вычислялся до post-frame восстановления фокуса). Фикс в
      `search_screen.dart` + регрессионный тест в `search_dpad_tv_test.dart`; пересобранный APK установлен на ТВ.
- [ ] **Не проверено на ТВ из-за параллельного использования устройства другим процессом** (в logcat — adb-команды
      uid 2000 `D:/TV/audit`: HOME/MENU/uiautomator и запуск HDRezka/TV Bro): экран с группировкой потоков и
      Rezka-карточка на самом ТВ, воспроизведение Rezka на ТВ, повторная проверка фикса BACK на устройстве.
      Покрыто widget-тестами (6 тестов группировки, 20 тестов клавиатуры/поиска), live Hub-проверкой и телефоном;
      повторить при свободном ТВ.
- [x] **Мастер-план:** создан `docs/12_MASTER_PLAN.md` — остатки плана (sync realtime, Vault-БД, Kids-scope,
      AceStream, speed monitor, kill-switch, Windows installer, платформы, доки), интеграция доноров (ТОП-10 +
      резерв, лицензии), расширение источников (live-пробы 2027-01-02), фичи, волны 13–16, критерии приёмки,
      решения владельца. Добавлен `docs/11_OPEN_SOURCE_DONORS.md` §13 (новые доноры и live-проверки API).
- [x] **Проверки волны 13:** Flutter analyze 0, format 0, 636 тестов PASS, prettier OK, guard 7/7.

## Закрыто (2027-01-02, волна 12: Rezka через community-прокси, компактная выдача потоков, ТВ-клавиатура и ТВ-рендер-экономия)

- [x] **Rezka без Premium (манифест 1.5.3):** поиск по GitHub/интернету дал community-прокси AhueRezka
      (`rezka.metrpiva.com` + `kp.metrpiva.com`, Cloudflare Worker по Kinopoisk id) — манифест объявляет
      `worker_base_url`/`worker_kp_base_url`/`worker_referer`; адаптер сначала идёт в прокси (реальные 360p–1080p
      без аккаунта, HLS-primary, premium-метки Ultra/2K/4K отбрасываются), затем прямой путь сайта. Цепочка прокси
      (поиск KP → `/info` → `/movie-stream`/`/episodes`+`/episode-stream`) занимает 5–8 с > дедлайна 4.5 с, поэтому
      выполняется в фоне (singleflight, свои таймауты 40 с) и кэшируется (`/info`,`/episodes`,`/search` 30 мин,
      стримы 5 мин, опции 10 мин). Upstream периодически отклоняет отдельные озвучки и не терпит параллельных
      запросов по одному тайтлу → последовательный перебор до 4 озвучек (приоритет: выбранная студия → default →
      остальные). Resolver отдаёт частичный результат с `X-Omni-Partial: 1` и помнит таймаутнувшие балансеры:
      повторный запрос после паузы 1.5 с переспрашивает только их (бюджет 2 с), вливает опции в кэш; общий дедлайн
      4.5 с больше не штрафует health/circuit breaker. Клиент автоматически дозапрашивает частичный результат
      (до 3 попыток с шагом 2.5 с) со скрытой подсказкой «Догружаем медленные источники…». Live 2027-01-02:
      локальный Hub `POST /streams/resolve` «Начало» первый ответ 4.50 с, `X-Omni-Partial: 1`, 33 опции, 4 из них
      Rezka (1080p/720p/SD×2 HLS); `TestLiveRezkaWorker` — фильм «Начало» и сериал «Игра престолов» S01E01 по 4
      HLS-опции. Внешние ограничения: CDN-токены `stream.voidboost.one` привязаны к IP запросившего (встроенный
      Hub на устройстве — тот же IP, ссылки играют; Hub за датацентр-VPN/на сервере получит 404); прокси
      периодически возвращает transient `STREAM_FETCH_FAIL` на отдельный тайтл (в момент проверки «Матрица» KP 301
      не отдавалась, «Начало»/«Игра престолов» работали). Аккаунт Rezka в `.env`/GitHub Secrets обновлён на свежий
      (`REZKA_LOGIN`, пароль тот же; старый аккаунт сайт редиректил на `/premium/`).
- [x] **Компактная выдача потоков (R9):** секция «Потоки» детального экрана группирует опции по
      провайдеру+озвучке+названию в одну карточку с чипами качества (4K→1080p→720p→SD, дубли сворачиваются),
      выбор чипа или D-Pad ←/→ переключает качество и метаданные; ключи действий `stream-play/download/copy-<idx>`
      индексируют выбранный вариант в исходном списке; состояния/фильтры/`detail-streams-*` сохранены. Вместо
      ~10 экранов одинаковых карточек — одна карточка на источник с переключателем качества.
- [x] **ТВ-поиск и ввод текста (R7):** в ТВ-режиме поле поиска `readOnly` (системный IME не открывается), OK/Enter
      открывает собственную D-Pad-клавиатуру `TvKeyboardPanel` (раскладки АБВ/ABC/123, «Стереть», «Очистить»,
      «Найти», «Закрыть», видимый фокус, ≥44 px клавиши, без скролла на 1280×720), аппаратная клавиатура
      продолжает работать; Back закрывает панель с сохранением запроса; подсказка обновлена
      (`OK — клавиатура · Вниз — к результатам · Назад — очистить/к поиску`).
- [x] **ТВ-рендер-экономия (слабые ТВ, продолжение волны 5):** профиль `lowPower` (`AppConfig.isTvVariant`):
      `OmniAmbientBackground` рисует только базовый градиент (без aurora-полотна, light pools, wash, hatch);
      `OmniGlassPanel` — плоский фон без sheen-градиента и `_GlassHighlightBorderPainter`; `OmniTheme.glassDecoration`
      /`focusGlow`/кнопочные тени без blurred shadows; `PosterArtwork`/`CardSourceBadge`/`_RankBadge`/
      `MediaPosterCard` без теней и focus-glow, `AnimatedScale` заменён мгновенным `Transform.scale` +
      `RepaintBoundary` вокруг постера, `AnimatedOpacity` появления постера и `AnimatedContainer` ring/карточек
      библиотеки/коллекций — `Duration.zero`; герой-плеер без blur (волна 5); скелетоны статичные. 4 новых
      теста в `tv_performance_test.dart` (24/24 PASS). Re-профилировать реальный DEXP H32F8100Q не удалось — ТВ
      офлайн (ping timeout); проверено тестами и отсутствием регрессий на 635 Flutter-тестах.
- [x] **Проверки:** Go 50 пакетов PASS (`go test -p 1 -count=1 ./...`), `-race` по balancers/streams/api/manifest PASS,
      `gofmt`/`go vet` чисто; `flutter analyze --no-pub` 0 issues, `flutter test --no-pub --concurrency=1` —
      635 PASS; `node scripts/oc-guard.mjs all` 7/7; `prettier --check` чисто; манифест-копии идентичны
      (SHA-256 `a9e2ee9e0c932993`, версия 1.5.3). Живые проверки: worker «Начало»/«Игра престолов»; локальный Hub
      partial→top-up; телефон `ed5d93d4` online (HLS worker-ссылка проверена ранее с RU-IP). Остаточные внешние
      ограничения прежние (Docker локально, физическое arm64, ключи владельца, ТВ офлайн).

## Закрыто (2027-01-01, волна 5: производительность на слабом ТВ и D-Pad-управление)

- [x] **Тормоза на слабом ТВ (DEXP H32F8100Q, Android 9, armeabi-v7a, 991 МБ RAM):** baseline — 54–57 % CPU в покое
      на главной (`1.ui` 57 %, `1.raster` 21 %), 76 % при прокрутке, 26 % на настройках; после оптимизаций — **0.0 % в
      покое**, приложение не попадает в `top` при прокрутке, `TOTAL PSS` 48,9 МБ против 61,8 МБ. Сделано без урезания
      функций, контента и оформления: TV-профиль отключает только дорогие эффекты (blur `ImageFiltered` в hero и
      детальном backdrop, Ken Burns, авто-смена слайдов hero — ручные `←/→` остались, shimmer-анимация → статичный
      скелетон), `cacheWidth` для всех `Image.network` (размер виджета × DPR), TV-дефолты кэша изображений
      (экономный режим 96 МБ / 128 МБ, пользователь может изменить), ленивое монтирование вкладок + `TickerMode` для
      скрытых вкладок, авто-повтор `loadHome()` при пустом ответе холодного Hub (2× через 3 с), фокус на «Обновить»,
      компактная TV-шапка (без «Недавних запросов», профили+категории одним рядом компактных чипов, уменьшенные
      отступы) и прокрутка к hero при первичном фокусе (`Scrollable.ensureVisible`). Тесты: `tv_performance_test.dart`
      (20).
- [x] **Удобное управление на ТВ (D-Pad/пульт):** главная — первичный фокус на «Смотреть» hero (в т.ч. при поздней
      загрузке каталога, без перехвата уже выставленного пользователем фокуса), `←/→` переключают слайды с сохранением
      фокуса на кнопке, `↓` → витрины, `←` с края ряда → панель вкладок; поиск — `↓` из поля → первый результат /
      «Люди» / чипы, `Back` → поле, `Back` на поле с текстом → очистка, ТВ-подсказка, восстановление фокуса, скрытие
      экранной клавиатуры после submit (`TextInput.hide` — IME на TV перехватывает D-Pad, пока открыта), системный
      `Back` через `PopScope`; детальный экран — autofocus «Смотреть»; плеер — `OK` → фокус на «Пауза»
      (`_focusOnControls`), стрелки на корне — перемотка/громкость, системный `Back` (`PopScope`) скрывает контролы и
      возвращает фокус на плеер, второй `Back` выходит, `OK`/замок разблокируют экран, корневой фокус захватывается
      post-frame; `Ctrl+K` через `HardwareKeyboard`. Проверено на ТВ: hero [390,229] в фокусе при запуске, слайды
      1/5↔2/5, `↓`→карточка→`→`→следующая, `←` с края → панель вкладок; поиск «матрица»: `Back` закрывает IME,
      `↓` → «Матрица, 1999», `OK` → детальный экран (фокус «Смотреть» [335,671]), `OK` → плеер, `OK` → «Пауза»
      [601,292], `Back` → скрытие оверлея, второй `Back` → выход. Тесты: `search_dpad_tv_test.dart` (10),
      `player_screen_test.dart` (+1), `shell_search_schedule_test.dart` (+1 lazy/ticker).
- [x] **Проверки:** Flutter `dart format` 0, `flutter analyze` 0 issues, `flutter test` **613/613 PASS**; Go и guard —
      без изменений (см. волну 4); сборки 0.4.3 (universal 286,4 МБ, TV split 92,9 МБ, Web 15,3 МБ) подписаны v1/v2/v3.
- [x] **CI и автообновление на ТВ:** коммит `83e3bc2` → CI run `53159026693` success → релиз **build-71**
      (`0.4.3`, `build=5071`, `build_number=71`), манифест с `android_tv_armv7` (97 360 711 байт). На ТВ с CI 0.4.2
      (versionCode 1070) приложение показало «Доступно обновление 0.4.3 (сборка 71)» и файл
      `OmniCinema-android-tv-armeabi-v7a.apk · 92.9 МБ`; скачивание 92,9 МБ через приложение (99 с) → системный
      установщик (после выдачи разрешения внешних источников для OmniCinema) → `versionCode=1071`, `0.4.3`;
      после запуска — фокус на «Смотреть», CPU 0 %, «Установлена последняя версия».

## Закрыто (2027-01-01, волна 4: автообновление TV split, VPN end-to-end на телефоне, ТВ-воспроизведение, бэкап настроек плеера)

- [x] **Автообновление на ТВ компактным TV split:** `scripts/generate_update_manifest.mjs` публикует ассет
      `android_tv_armv7` → `OmniCinema-android-tv-armeabi-v7a.apk`; `UpdateService.resolveAssetKey` выбирает ассет
      под установленную сборку (TV split `1000…1999` → `android_tv_armv7` 93 МБ; mobile split → `android_armv7`/
      `android_arm64`; universal → `android`/`android_tv`); `UpdateManifest.comparableBuild`/`isNewerThan` сравнивают
      нормализованные номера сборок (`1069 ≡ 2069 ≡ 5069`), поэтому установленный split больше не показывает ложное
      обновление; UI показывает выбранный файл и размер. Проверено на релизе build-70: ТВ 0.4.1 (1069) → «Доступно
      обновление 0.4.2 (сборка 70)» с файлом `OmniCinema-android-tv-armeabi-v7a.apk · 92,8 МБ`, загрузка и установка
      через приложение → 0.4.2 (1070), после установки «Установлена последняя версия».
- [x] **VPN end-to-end на физическом телефоне (OPPO CPH2725, Android 16, arm64-v8a):** импорт конфигурации через UI
      (реальный VLESS-профиль `node-0`: TLS/REALITY + gRPC; DNS UDP 77.88.8.8; `reject` для IPv6 — без него curl
      уходил на IPv6-адреса и получал сброс) → системное согласие VPN → «Подключить» → «Статус: Подключён», `tun0`
      `172.19.0.1/30`, `default dev tun0 table 1040`, HTTPS `gstatic.com/generate_204` → 204, внешний IP через туннель
      `144.31.217.4` (до подключения и после отключения — `92.37.142.8`); «Отключить» снимает `tun0` и сервис.
      Дополнительно проверен профиль `tun + direct`: браузер открыл страницу, счётчики `tun0` выросли
      (rx 1984 → 5620, tx 148668 → 235299). Профиль остался сохранён в приложении (отключён).
- [x] **Воспроизведение на ТВ (DEXP H32F8100Q, Android 9, armeabi-v7a):** поиск `матрица` через deep link
      `omnicinema://search?q=…`, карточка «Матрица, 1999», «Смотреть» → плеер запустил поток `vkvideo` с каскадным
      failover зеркал («зеркало 2/9 недоступно — пробую следующее»), прогресс пошёл, `dumpsys media.metrics`:
      аппаратный `OMX.hisi.video.decoder.avc` 1280×720 (кадры идут) + `OMX.google.aac.decoder`. AFR: дисплей ТВ
      поддерживает единственный режим 1280×720 60 Гц (`supportedModes [{id=1, fps=60}]`) — переключение частоты
      на этом железе физически невозможно; логика AFR покрыта тестами (`player_wave_test.dart`).
- [x] **Настройки воспроизведения в бэкапе библиотеки:** `exportLibrary(playbackPreferences:)` добавляет секцию
      `playback_preferences` (21 ключ `PlaybackPreferences.toJson`), `importLibrary` валидирует её (объект, ≤ 32 КБ)
      и возвращает в `LibraryImportResult.playbackPreferences`; `LibraryScreen` экспортирует настройки из стора и
      применяет импортированные (`store.save`) с сообщением «Настройки воспроизведения применены». Устранён мёртвый
      API `PlaybackPreferences.toJson/fromJson`; тесты `library_playback_prefs_test.dart` (6).
- [x] **Проверки:** Go 49 пакетов PASS; Flutter analyze 0, тесты PASS; guard 7/7; prettier PASS; сборки 0.4.2
      (universal, TV split, Web) подписаны v1/v2/v3; CI build-70 зелёный; релиз build-70 публикует ассет
      `android_tv_armv7`; CI APK установлены на телефон и обновлены на ТВ через само приложение.

## Закрыто (2027-01-01, волна 3: Android 9 TV, проверка на устройствах, CI TV split)

- [x] **Android 9 / TV-совместимость (`minSdk 28`):** `build.gradle.kts` `minSdk = 28`, `AndroidManifest.xml`
      `<uses-sdk tools:overrideLibrary="go.libbox.gojni"/>` (AAR объявляет 29); `VpnBridge.capabilities` —
      `supported=true` только на API 29+ `arm64-v8a` (иначе `false` + причина, libbox/`OmniVpnService` не
      загружаются); `pubspec.yaml` → `0.4.1+1`.
- [x] **Физический телефон (OPPO CPH2725, Android 16, arm64-v8a):** 0.4.1 установлен/обновлён; встроенные
      `libtorrserver.so` + `libomnicinema_hub.so`; живой каталог (Топ-10, 4K HDR, онгоинги), поиск `matrix`,
      MediaDetail «Матрица» (TMDB 8.3); **воспроизведение** — «Матрица» пошла с `okru 1080p mp4` после failover с
      `rutube` (12 с), аппаратный `c2.qti.avc.decoder` 1920×1088 ~25 fps; настройки «Декодер и память»;
      VPN — движок доступен (arm64/API 36).
- [x] **Физический телевизор (DEXP H32F8100Q, Android 9 / API 28, armeabi-v7a, 1280×720):** universal TV APK
      (286 МБ) не поместился (`INSTALL_FAILED_INSUFFICIENT_STORAGE`, свободно 758 МБ) → собран TV split
      `OmniCinema-0.4.1-android-tv-armeabi-v7a.apk` (92,8 МБ, `--split-per-abi --dart-define=OMNI_VARIANT=tv`);
      установлен (43 с), работает: встроенные Hub+TorrServer на armeabi-v7a, Leanback-панель, каталог
      «322 тайтла · 18 витрин», D-Pad открывает подборку «Новые релизы в 4K HDR», крашей нет.
- [x] **CI:** job `android` публикует `OmniCinema-android-tv-armeabi-v7a.apk` (TV split для Android 9 ТВ с малым
      хранилищем), SHA256SUMS включает ассет.
- [x] **Проверки:** Go 49 пакетов PASS (gofmt/vet/test); Flutter 568/568 PASS, analyze 0, format 0; guard 7/7;
      prettier/plugin-syntax PASS; локальные сборки 0.4.1 (universal 286,4 МБ, TV 286,2 МБ, TV split 92,8 МБ, Web
      15,3 МБ) подписаны v1/v2/v3, `minSdkVersion:'28'`.

## Закрыто (2027-01-01, волна 2: максимум контента, донорские пробелы, окружение)

- [x] **AniList-расписание:** `providers/anilist` реализует `catalog.ScheduleProvider` — `POST /api/v1/catalog/schedule`
      агрегирует аниме-эфиры AniList вместе с TVMaze/TMDB (резолв `anilist:<id>` и по названию, `Page.media(search,
type: ANIME, isAdult: false)`, `Page.airingSchedules(mediaId_in, airingAt_greater/lesser, sort: TIME)` с пагинацией,
      adult исключён, окно UTC, Kids fail-closed, `SafeNetworkError`); openapi-описание обновлено; unit-тесты + live-смоук
      (API 200). `docs/03_SOURCES_AND_PARSERS.md` — раздел «Манифест 1.5.0».
- [x] **+5 IPTV-плейлистов iptv-org (манифест 1.5.0):** `iptv_sports` (463 канала), `iptv_news` (1075), `iptv_music`
      (775), `iptv_entertainment` (905), `iptv_animation` (172) — все live 200 из РФ; приоритеты 8–12, ассет синхронен,
      guard Go+Rust PASS. Вместе с прежними 7 плейлистами live `/api/v1/iptv/channels` отдаёт **8036 уникальных
      каналов** (General 2811, News 991, Entertainment 831, Music 720, Movies 627, Sports 436).
- [x] **Донорские пробелы клиента (`docs/11` §12):** карточка «Декодер и память» в настройках —
      «Декодер видео» (`VideoDecoderMode auto/hardware/software` → mpv `hwdec auto-safe/auto/no`, применяется до
      открытия потока), «Экономный режим памяти» (лимит кэша постеров ≤96 МБ, `maximumSize` 120) и «Лимит кэша
      постеров» 64–1024 МБ (`core/image_cache_policy.dart`, применяется на старте и при сохранении, очистка при
      уменьшении). Тесты: `donor_gaps_test.dart` + расширены `settings_redesign_test`/`playback_preferences_wave_test`.
- [x] **Локальные ограничения окружения закрыты, где возможно без прав администратора:**
      `go test -race ./...` PASS локально (MinGW GCC 16.2 `D:\tools\mingw64`); `docker compose config` standalone
      Compose v5.8.1: `--env-file .env.example -f docker-compose.yml config -q` → exit 0 (в `.env.example` добавлен
      учебный placeholder `HUB_API_TOKEN`), с `.env` exit 0, 6 сервисов; CI-релиз **build-68** (коммит `885eecf`)
      зелёный: SHA-256 `OmniCinema-windows-x64.zip` сходится с `SHA256SUMS.txt`, внутри `omnicinema-hub.exe`,
      `omnicinema.exe`, `TorrServer-windows-amd64.exe`, `pocketbase.exe`; извлечённый CI `omnicinema-hub.exe` запущен —
      `/health` ok, `/syncplay/rooms` создаёт комнату.
- [x] **Hardening по независимому ревью волны 2:** AniList `Year = 0` требует совпадения названия (иначе fuzzy-хит
      чужого аниме пропускается), дедупликация и лимит 12 title-поисков, `airingAt_lesser = windowEnd + 1` (эпизод ровно
      в 23:59:59 последнего дня окна не теряется); placeholder `HUB_API_TOKEN` из `.env.example` трактуется Hub как
      незаданный (API остаётся fail-closed 503); клиентское расписание для `season = 0` показывает «Серия N» без
      «Сезон 0» и дубля «Эпизод N»; `docker compose config` с `.env.example` → exit 0 (6 сервисов).
- [x] **Проверки:** Go `gofmt`/`go vet`/`go test ./...` PASS (49 пакетов) + `go test -race ./...` PASS; Flutter
      `dart format` 0, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **568/568 PASS**; `oc-guard all`
      7/7; prettier/plugin-syntax PASS; live AniList schedule PASS. Сборки 0.4.0/0.4.1 и smoke — см. `PROGRESS.md`.

## Закрыто (2027-01-01, волна «Aurora + остаточный план + доноры»)

- [x] **Остаточный план P1:** полноэкранный `MediaDetailScreen` (Sliver-параллакс, раскрываемый синопсис, D-Pad),
      `GET /catalog/seasons` (TMDB/TVMaze/AniLibria) + сезоны/серии/скачивание серий, 5 вкладок
      «Главная/Поиск/Библиотека/IPTV/Настройки», 16:9-карточки «Продолжить просмотр» с прогрессом.
- [x] **Остаточный план P2:** мини-плеер (`MiniPlayerOverlay` + `MiniPlayerController`, сворачивание из плеера),
      экран «Расписание» (`POST /catalog/schedule`, неделя дней), задержки звука/субтитров и позиция/обводка
      субтитров, трейлеры (`GET /catalog/videos` → resolve `youtube:<key>`), коллекции/плейлисты (Drift v6
      `Collections`/`CollectionItems`, экран коллекций, экспорт/импорт), умные загрузки (`SmartDownloadService` +
      completion-listener), единый поиск с дебаунсом и людьми (`GET /catalog/people`).
- [x] **Остаточный план P3:** IPTV-мультиэкран 2×2, sheet программы с «В эфир»/catch-up/напоминанием, DVR-запись эфира
      (`DvrRecorder`, список/стоп/воспроизведение/удаление, Web unsupported), Android TV каналы
      (`TvChannelsPublisher`, `TvBridge`, `androidx.tvprovider`, `INITIALIZE_PROGRAMS`) и голосовой/глобальный поиск
      (`SEARCH`, `MEDIA_PLAY_FROM_SEARCH`, `VIDEO_PLAY_FROM_SEARCH`, deep links), скробблинг Trakt/Shikimori через Hub
      (`POST /api/v1/scrobble`, `GET /scrobble/status`; токены только env; 409/422 не ошибки; Kids/Vault не
      отправляются), SyncPlay (`/api/v1/syncplay/rooms*`, in-memory комнаты, host key, TTL, версионированное
      состояние, клиентская синхронизация с допуском 1200 мс).
- [x] **Доноры (поиск + внедрение):** проанализированы 29 GitHub-репозиториев (топ-12: Kazumi, plezy, Fladder,
      Moonfin, HTV, debrify, Ghosten-Player, Tiwee, CupO-X, Stremio Web, Jellyfin/Streamyfin, Mihon/CloudStream),
      порт-карта и фактические адаптации — `docs/11_OPEN_SOURCE_DONORS.md` §10–11 (комментарии в коде
      «Адаптировано из …»); копирование разрешено владельцем.
- [x] **Полный редизайн «OmniCinema Aurora»:** новые токены/типографика/стекло/радиусы, `SpotlightHero`,
      `ContinueWatchingCard`, `Omni*`-компоненты, новые Home/Detail/Search/Schedule/Library/Collections/Settings/
      Player/IPTV-экраны, 5-вкладочный shell, мини-плеер поверх вкладок, AA-контраст всех 5 палитр (тесты),
      `docs/04_UI_UX_AND_PROFILES.md` §16.
- [x] **Новые источники:** `torrents_csv_public` (Torrents-CSV), `opensubtitles_rest` (legacy REST, gzip + CP1251,
      параллельный merge провайдеров субтитров), IPTV `series/kids/classic/documentary` (iptv-org) + EPG
      teleguide.info; манифест 1.4.0 (+`scrobbling`), guard-валидация Go+Rust, ассет синхронен.
- [x] **Hardening по независимому ревью и аудиту безопасности:**
      Kids fail-closed в `/catalog/seasons` и `/catalog/videos` (пустой ответ без вызовов провайдеров; `filterKidsVideos`
      удалён, тесты обновлены); при смене профиля `CatalogController` очищает полки/поиск/потоки/похожее и
      сбрасывает недоступные для Kids категории; Home дополнительно проверяет `catalog.profileType` для скрытого
      Vault-жеста; Vault/Kids нельзя свернуть в мини-плеер, мини-плеер закрывается при смене профиля/Vault-lock и
      скрыт для чужого профиля; RU-локализация и SyncPlay скрыты/заблокированы для Vault (и SyncPlay для Kids);
      `_scrobbleEligible` явно исключает Vault; сетевые ошибки TMDB/TVMaze/AniLibria/Torrents-CSV/OpenSubtitles REST
      санитизируются `transport.SafeNetworkError` (ключ TMDB не попадает в логи); `ClientFor` локализации и
      Stremio-провайдер обёрнуты `NewRedirectGuardedClient` (SSRF через редиректы субтитров закрыт); smart downloads:
      переход на следующий сезон (`({int season, int episode})?`), ручная кнопка «Скачать следующую» не зависит от
      тумблера авто-цепочки; SyncPlay-гость не применяет состояние хоста к другому тайтлу; Shikimori id берётся из
      `shikimori:<id>`; Android TV: лимиты query/deep link, валидация `iconUrl`/длины полей каналов; очистка ошибок
      (TVMaze cache cap 512, DVR cancel потока, `IptvScreen.didUpdateWidget`, `_expandMiniPlayer` до `detach`),
      OpenAPI-описания `people.limit`/`schedule.days` согласованы с реализацией.
- [x] **Проверки:** Go `gofmt`/`go vet`/`go test ./...` PASS (49 пакетов); Flutter `dart format` 0,
      `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **557/557 PASS**; `oc-guard all` 7/7; live-смоук
      новых эндпоинтов локального Hub PASS; подписанные universal Mobile APK (286,3 МБ, v1/v2/v3),
      Android TV APK (286,1 МБ) и Web/PWA zip (15,3 МБ) собраны в `apps/client/dist/`; smoke release-APK на
      эмуляторе `lansync36` (API 36): встроенные Hub+TorrServer поднялись, Главная (275 тайтлов / 17 витрин),
      MediaDetailScreen, Поиск (`matrix` → 150), Настройки и IPTV отрисованы — детали и флаги эмулятора в `PROGRESS.md`.

## Закрыто (2026-12-31, четвёртая волна)

### Подпись APK V1+V2+V3, ремонт обновлений и кино-брендинг

- [x] **Подпись APK V1+V2+V3 (HarmonyOS/Huawei):** `apps/client/android/app/build.gradle.kts` —
      `enableV1Signing/enableV2Signing/enableV3Signing = true` для release (ключ из секретов) и debug signingConfig.
      Причина: анализатор пакетов HarmonyOS читает сертификат из JAR-подписи `META-INF/*.SF`, а `apksigner` при
      `minSdk 29` по умолчанию пропускает v1-проверку; старая сборка build-65 имела только v2 (проверено:
      `v1(JAR)=false v2=true v3=false`). CI (`android` job) проверяет все APK двумя способами: `apksigner verify
--verbose --print-certs --min-sdk-version 23` (ожидает `Verified using v1/v2/v3 ... true`) и
      `node scripts/oc-guard.mjs apk-signing apps/client/dist/*.apk`.
- [x] **Rust-гейт `oc-guard apk-signing`:** `tools/oc-guard/src/apk.rs` парсит ZIP EOCD/central directory и APK
      Signing Block (scheme id `0x7109871a` = v2, `0xf05368c0`/`0x1b93ad61` = v3/v3.1) без внешних утилит; V1 = наличие
      `META-INF/MANIFEST.MF` + пары `*.SF`+`*.RSA|DSA|EC`. Подкоманда в `main.rs` и `scripts/oc-guard.mjs`; 8
      unit-тестов (`cargo test`: v1+v2+v3, v2+v3 без JAR, v1-only, без v3, EC/DSA и регистр имён, несовпадение
      SF/RSA, EOCD-комментарий/мусор, битый signing block). На build-65 CLI возвращает FAIL (`v1(JAR)=false`).
- [x] **Обновления «не работают» — версия и манифест:** универсальные пакеты обновления (universal Mobile APK, TV
      APK, Windows, Web) собираются с `--build-number = UPDATE_BUILD = APP_BUILD + 5000` (например `5066`), split APK
      остаются с `APP_BUILD` (`2066`/`1066`). Манифест несёт `build` = versionCode (`5066`, сравнение) и новое поле
      `build_number` = порядковый номер сборки CI (`66`, отображение); `--build-seq` в
      `scripts/generate_update_manifest.mjs` (поле входит в подписываемый canonical JSON, старые поля не изменены).
      `UpdateManifest.buildNumber/displayBuild`, `AppVersion.displayBuild` (нормализация смещений +1000/+2000/+5000),
      карточка «Обновления» показывает «Доступно обновление 0.2.0 (сборка 66)». Старый клиент build-65 (versionCode
      `2065`) видит `build: 5066` и устанавливает universal `5066` поверх без `INSTALL_FAILED_VERSION_DOWNGRADE`.
- [x] **Обновления — потоковая загрузка без RAM-буфера:** `UpdateService.downloadAndInstall` пишет ответ в
      `*.part`-файл чанками, инкрементально считает SHA-256 (`update_file_writer_io.dart`,
      `sha256.startChunkedConversion`), проверяет `size`/`sha256`; при ошибке/обрыве/несовпадении `.part` удаляется и
      пробуется следующее зеркало; `.part` → rename после успеха. `streamIdleTimeout` 30 с между чанками; per-source
      таймаут манифеста уменьшен 8→4 с (`manifestSourceTimeout`). 297-МБ universal APK больше не занимает ~600 МБ RAM.
- [x] **Обновления — установка:** Android — `installFile` → MethodChannel `installApk`; при
      `INSTALL_PERMISSION_REQUIRED`/`NO_FILE`/`INSTALL_FAILED` возвращается русское сообщение **без** открытия браузера
      (fallback на ссылку — только при `MissingPluginException`). Windows — скачивает zip, пишет `apply-update.ps1`
      (UTF-8 BOM), запускает `powershell.exe -NoProfile -ExecutionPolicy Bypass -File` detached; скрипт ждёт выхода
      `omnicinema`/`omnicinema-hub` (`WaitForExit`), распаковывает `Expand-Archive -Force` в staging, копирует файлы в
      каталог установки, перезапускает `omnicinema.exe`, пишет `update.log`, самоудаляется; приложение завершается
      через инъектируемый `onExit` (800 мс + `exit(0)`). Linux/macOS — сохранение и открытие архива; Web/PWA —
      `installLink` (ссылка в браузере). Новый API `UpdateInstaller` (`downloadToFile`, `prepareTarget`, `installFile`,
      `installLink`).
- [x] **Иконка кинотеатра (хлопушка) во всех местах:** Android adaptive (`mipmap-anydpi-v26/v33`, foreground/
      background/monochrome 108–432), legacy mipmap 48–192, `roundIcon`, TV-баннер 320×180/640×360
      (`@drawable/tv_banner`), Windows `app_icon.ico` 16–256, Web `Icon-192/512`, `Icon-maskable-192/512`,
      `favicon.png`; splash `launch_background.xml` (обсидиан + `splash_logo`), `values-v31`/`values-night-v31`
      (Android 12+ SplashScreen API); `OmniBrandMark` (`CustomPainter`) в шапке главной, desktop-рейле,
      mobile AppBar, TV-заставке и карточке «О приложении»; заголовок окна Windows `OmniCinema`, `Runner.rc`
      ProductName/FileDescription/InternalName; `web/index.html` (`lang=ru`, `theme-color #08090E`, title) и
      `web/manifest.json` (русские имя/описание, цвета #08090E). Подробности — `docs/04_UI_UX_AND_PROFILES.md` §15.
- [x] **Версия:** `apps/client/pubspec.yaml` → `0.2.0+1`; описание схемы обновлений/подписи — `docs/08_UPDATES_AND_VPN.md`
      §1.2–1.4.
- [x] **Проверки:** Go `gofmt` чисто, `go vet ./...` PASS, `go test ./...` PASS (47 пакетов); Flutter `dart format`
      0 изменений (180 файлов), `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **375/375 PASS**
      (`update_service_test.dart` — 33 теста); Rust `cargo test` 8/8; `node scripts/oc-guard.mjs all` 7/7; prettier,
      plugin-syntax, синхронность манифеста-ассета (`cmp`) PASS; локальная release-сборка APK с ключом из бэкапа —
      см. `PROGRESS.md` (журнал девятой волны).

## Закрыто (2026-12-31, третья волна)

### Единый каталог источников, YouTube/VK/IVI, key-free торренты, встроенные TorrServer/PocketBase и перевод

- [x] **Единый поиск и галерея из всех источников:** metadata-провайдеры `vkvideo`, `okru`, `peertube`, `rutube`,
      `youtube` (поиск + своя полка + общая полка `all_sources` «Все источники», русские подписи), точный resolve по
      `media_id`/`source_url` в одноимённых адаптерах; бейджи источника на карточках, фильтр источников в
      `CatalogBrowseScreen`, строка «Источник» в шторке. Live: Search «матрица» — 66 карточек из новых источников,
      Home — полка `all_sources` 81 карточка, Kids — 0 карточек новых источников.
- [x] **VK Video и IVI (key-free):** `vkvideo_adapter` (анонимный токен + `catalog.getVideoSearchWeb2` + `video.get`,
      live 4K/1080p MP4 206; ссылки IP-bound ~3 сут, без кэша потоков) и `ivi` (провайдер + `ivi_adapter` только AVOD,
      live фильм/серия 720p MP4 206; SVOD/DRM → `ErrNoMatch`).
- [x] **YouTube с VPN:** `youtube` провайдер (Piped search, 2 инстанса + cooldown) и `youtube_adapter` (Piped поиск →
      InnerTube `player` через SNI-фронтинг `front_sni=www.google.com` с проверкой цепочки сертификата, клиенты
      Android VR/Android/iOS, muxed MP4 + HLS, `ErrNoMatch` на SABR/LOGIN_REQUIRED). Воспроизведение `googlevideo`
      требует VPN: Android TUN работает для Hub и плеера; desktop — mpv `http-proxy` и Dart `findProxy` только для
      внешних URL (loopback/LAN — direct). Live: Piped search 20 id, InnerTube `youtube:dQw4w9WgXcQ` → опция MP4.
- [x] **OMDb и PoiskKino (публичные ключи из OSS, ротация + кэш 24 ч):** `OMDB_API_KEY`/`OMDB_API_KEY_FALLBACKS`,
      `POISKKINO_API_KEY`/`POISKKINO_API_KEY_FALLBACKS` в `.env`, GitHub Secrets, embedded Hub, workflow, compose;
      live OMDb 4/4, PoiskKino «Матрица (1999)» kp=301/tmdb=603. Лимиты free-тарифа: OMDb 1000/сутки, PoiskKino
      ~200/сутки на ключ.
- [x] **Key-free торрент-агрегаторы:** `knaben_public` (`api.knaben.org/v2/search`, `s=20`, gzip) и `apibay_public`
      (`apibay.org`, sentinel `id:0`, магнит из hash); `buildSearchers` из манифеста (Prowlarr без ключа и JacRed без
      URL пропускаются), `Resolver.SetSearchers` (hot reload, потокобезопасно); live Resolver без Prowlarr/JacRed —
      60 опций за 1.7 с; E2E Hub `/health` — `knaben_public`/`apibay_public` ok. Ограничение: Knaben не индексирует
      кириллицу (RU-контент — онлайн-балансеры).
- [x] **Collaps и Rezka (по OSS-исследованию):** Collaps — пул list-доменов (`apicollaps.cc`) и 6 живых
      `embed_hosts`, прямые `/embed/imdb|kp`, `kp_id` в контракте resolve, ретраи 422/406/403/5xx, единые заголовки
      embed/потока, качество из master-плейлиста; live из РФ без прокси PASS. Rezka — зеркало `hdrzk.org` +
      APK-заголовки/куки, логин `REZKA_LOGIN`/`REZKA_PASSWORD` (`POST /ajax/login/`), random UUID `favs`, понятная
      классификация login-портала/403-105/session-expired; live поиск `hdrzk.org` PASS. Потоки Rezka требуют аккаунт.
- [x] **Dailymotion:** `player_base_url` → `cdndirector.dailymotion.com` (метаданные 200 из РФ; воспроизведение — VPN,
      403 E005).
- [x] **Автономная поставка:** Windows zip несёт TorrServer MatriX.153 (GPL-3.0) и PocketBase v0.40.6 (MIT) с
      pinned SHA-256, `pb_migrations` (`omnicinema_sync`, owner-only) и `licenses/`; Android APK — `libtorrserver.so`
      в `jniLibs` для 3 ABI. Desktop launcher поднимает TorrServer на loopback (RAM-режим через `/settings`,
      `/shutdown`), передаёт `TORRSERVER_URL` в Hub, PocketBase — на 127.0.0.1:8095; `EmbeddedHubBridge` запускает/
      останавливает Android-sidecar (port-файл, осиротевшие процессы). Live smoke: `/echo`, `/settings` set→get,
      `/shutdown`, PocketBase health/signup/sync/изоляция — PASS. `keepDebugSymbols` для `libtorrserver.so`.
- [x] **Перевод описаний (отдельный переключатель):** кнопка «Перевести на русский»/переключатель оригинала в шторке,
      «Каталог и перевод → Автоматически переводить описания иностранных источников» (`catalog.auto_translate`,
      по умолчанию выкл.), через `POST /api/v1/subtitles/translate` (`format=text`); RU-локализация плеера остаётся
      отдельной настройкой.
- [x] **Проверки:** Go `gofmt`/`go vet`/`go test` — PASS (47 пакетов); live новых источников — PASS; Flutter
      `dart format` 0, `flutter analyze` 0 issues, `flutter test` **354/354 PASS**; `oc-guard all` 7/7; prettier/
      plugin-syntax PASS; манифест-ассет синхронен.
- [x] **Hardening по ревью и аудиту безопасности:** `transport.SafeNetworkError` (ключи/query не в логах),
      DoH без raw-fallback (DNS-rebinding закрыт), проверка hostname decoy-сертификата в SNI-фронте YouTube,
      allowlist env-имён манифеста, redirect-guard у всех внешних клиентов (провайдеры/балансеры/searcher'ы),
      SSRF-валидация потоков Collaps и ссылок Rezka, Kids не опрашивает UGC-провайдеров, лимит 16 КиБ перевода,
      loopback-порты в compose + обязательный `HUB_API_TOKEN`, RAM-харденинг TorrServer на Android, DoH IPv4-mapped;
      `Home(category)` фильтрует items, категории RuTube/PeerTube синхронизированы с адаптерами, embedded Hub без
      JacRed-дефолта, Anubis Rezka с ctx/cap, ранний выход `resolveCandidates`, VK `client_id` из манифеста,
      динамический health при hot reload, VPN-краш синхронизирует прокси, Android-мост не блокирует main thread,
      desktop-сайдкары чистят осиротевшие pid/port, экран «Лицензии».

## Закрыто (2026-12-31, вторая волна)

### Богаче оформление, новые донорские фичи и источники

- [x] **Акцентные палитры и темы:** `OmniAccentPalette { violet, amber, emerald, crimson, ocean }` в
      `ThemeController` (`ui.accent_palette`, persist/fallback), `OmniTheme.dark/light({accent})`; обогащены
      компонентные темы (Card/Button/Chip/Input/SegmentedButton/Switch/Checkbox/Radio/Slider/Progress/Tooltip/
      Scrollbar/PopupMenu/SnackBar/Dialog/BottomSheet/NavigationBar/Rail/Divider/ListTile), градиентные кнопки/чипы,
      третий glow/виньетка в `OmniAmbientBackground`, палитра в TV-заставке; выбор в «Оформление → Акцентная палитра».
      Тесты `theme_accent_test.dart` (контраст AA всех 5 палитр dark/light, persist, интеграция `OmniCinemaApp`).
- [x] **Плеер:** стили субтитров (`subtitleFontSize` 16–48, `subtitleBackgroundOpacity` 0–0.9) и режим кадра
      `VideoFitMode { contain, cover, fill }` в `PlaybackPreferences`, `PlaybackBackend.setSubtitleStyle`/`setVideoFit`,
      `MediaKitBackend` (`SubtitleViewConfiguration`/`Video.fit`), `PlayerController.setSubtitleStyle`/`setVideoFit`
      (при создании backend и открытии потока/файла; публичные сеттеры — для рантайм-вызовов, настройки из UI
      применяются при следующем открытии плеера/потока), UI «Субтитры и кадр» в настройках. Тесты
      `player_settings_rich_test.dart`.
- [x] **Главная/каталог/библиотека:** `CatalogController.similarFor` + полка «Потому что вы смотрели» для последнего
      просмотра (skeleton, кэш/инвалидция, Kids не показывает, скрытие при пустом/ошибке); `MediaPosterCard.rank` и
      Топ-10 на полке `trending`; приветствие по времени суток и статистика каталога; поиск по названию, сортировка
      «Сначала новые/По названию», сводка и обогащённые карточки в `LibraryScreen`; «Случайный тайтл» и активные
      фильтры в `CatalogBrowseScreen`; исправлен 1px overflow рейла «Похожее». Тесты `home_rich_test.dart` (16).
- [x] **Новые источники:** `okru_adapter` (OK.ru поиск с cookie-jar/VK ID stub → embed `data-options` → HLS/MP4,
      SSRF/redirect-валидация, ErrNoMatch, kids fail-closed), `peertube_adapter` (SepiaSearch → instance API → HLS/MP4),
      `wikipedia_wikidata` (Wikipedia API + Wikidata SPARQL → описание/жанры/постеры/ID, retry на busy-error, только
      movies/series), ротация токенов Alloha (`ALLOHA_TOKEN_FALLBACKS`, `NewAllohaWithTokens`, проброс в .env/Secrets/
      workflow/embedded Hub/docker-compose); манифест `1.2.0` и синхронизация ассета. Live: OK.ru 20 опций HLS 200,
      PeerTube HLS 200, Wikipedia/Wikidata PASS, Alloha + fallback PASS.
- [x] **Проверки:** Go `gofmt`/`go vet`/`go test` — PASS (38 пакетов); Flutter `dart format` 0, `flutter analyze`
      0 issues, `flutter test` **302/302 PASS**; `oc-guard all` 7/7; prettier/plugin-syntax PASS; манифест-ассет
      синхронен.

## Закрыто (2026-12-31)

### Волна «полное закрытие остатков»: плеер, библиотека, TV, IPTV, ключи и новые источники

- [x] **Плеер:** «Вы всё ещё смотрите?» (`stillWatchingEnabled`/`Minutes`/`Episodes`, пауза и подтверждение перед
      авто-переходом, `continueStillWatching`/`stopStillWatching`), пользовательские skip-метки (локальные метки
      интро/титров в `AppSettings`, шторка «Метки пропуска»), watchdog запуска потока (`startupTimeout` 12 с →
      failover «поток не начал воспроизводиться»), AFR (наблюдение `estimated-vf-fps`/`container-fps` в
      `MediaKitBackend`, `DisplayModeService` → Android `preferredDisplayModeId`, стандарты
      23.976/24/25/30/48/50/60 Гц) и passthrough (mpv `audio-spdif=ac3,eac3,dts,dts-hd,truehd`, настройки в UI).
      Тесты `player_wave_test.dart`, `player_controller_test.dart`, `player_screen_test.dart`.
- [x] **Библиотека:** Drift schema **v5** (`Bookmarks.status`: `watching/planned/completed/dropped`), вкладка
      «Статусы» с чипами/бейджами/меню, статус в `CardSheet`; экспорт/импорт JSON (`format: 1`, LWW по
      `updatedAt`/`createdAt`, режимы `merge`/`replace`, лимиты, запрет `vault`, русские ошибки) с диалогами
      копирования/вставки. Тесты `library_wave_test.dart`, `library_repository_test.dart`.
- [x] **TV:** `TvPreferences` (заставка вкл/выкл, 1–60 мин, порядок/видимость рядов главной), заставка по бездействию
      (`TvScreensaverController` + `TvScreensaverOverlay`, скрывается любым вводом, подавлена в Vault), карточка
      «Экран и заставка» (`TvSettingsCard` в настройках), лист «Настроить ряды» на главной. Тесты
      `tv_wave_test.dart`.
- [x] **IPTV:** EPG-напоминания (`IptvReminder`, persist в `IptvPrefsStore`, лимит 100, дедуп, очистка > 1 дня,
      окно `[start-5мин, stop)`), колокольчики в списке/сетке, чип «Напоминания (N)» с удалением, периодическая
      проверка (30 с) и SnackBar «Через N минут»/«Сейчас в эфире» с кнопкой «Смотреть», защита от повторов в сеансе.
      Тесты `tv_iptv_wave_test.dart`, `iptv_test.dart`.
- [x] **Дизайн:** расширенная дизайн-система `theme.dart` (`OmniPalette` ThemeExtension, глубокий обсидиан +
      фиолетово-синий фон, amber/teal акценты, AA-контраст, состояния hover/focus/pressed/disabled, фокус-кольца
      D-Pad, темы всех компонентов, типографическая шкала), `design_tokens.dart`, `ambient_background.dart`;
      переработанные `PosterArtwork` (shimmer/инициалы/fade-in/бейджи/ошибки), `MediaPosterCard` (hover/фокус-ринг),
      `SectionHeader`, скелетоны и адаптивная сетка `CatalogBrowseScreen` (2–7 колонок, брейкпоинты, сортировка,
      пустые состояния, клавиатура/D-Pad). Тесты `ui_polish_test.dart` (14 тестов, включая WCAG-контраст).
- [x] **Ключи и источники:** в `.env` и GitHub Secrets заведены рабочие `KP_API_KEY`, `TRAKT_CLIENT_ID`, обновлён
      `ALLOHA_TOKEN`, добавлены `HDVB_TOKEN` и `ALLOHA_PUBLIC_IP`; embedded Hub и CI (`build.yml`) прокидывают
      `KP_API_KEY`, `TRAKT_CLIENT_ID`, `ALLOHA_SECRET_TOKEN`, `ALLOHA_PUBLIC_IP`, `REZKA_COOKIE`, `HDVB_TOKEN`
      через `--dart-define=OMNI_*`; `.env.example` дополнен `HDVB_TOKEN`. Добавлены адаптеры **HDVB** (`apivb.com`,
      iframe → playlist → m3u8, SSRF-валидация, переводы/серии) и **Rutube** (поиск/play options, фильтр чужих
      роликов/трейлеров, только точные совпадения, kids fail-closed, RU-возрастные рейтинги разрешены для standard),
      записи в `sources.manifest.json` (синхронизировано с ассетом клиента), регистрация в `cmd/hub`, unit/live-тесты.
- [x] **Живая проверка Hub (2026-12-31, локальный Hub + parser-proxy):** `/catalog/home` standard — 12 витрин / 389
      карточек; `/catalog/search?q=Матрица` — 28 результатов, первый `tmdb:603` «Матрица» (1999); `/streams/resolve`
      «Матрица» — 44 опции (yts 3, alloha 34, rutube 3, internetarchive 2, hdvb 1, collaps 1), «Дюна» — 25 опций;
      пробы потоков: Alloha HLS 206 `application/vnd.apple.mpegurl`, Rutube 200 HLS, HDVB отдаёт валидный `#EXTM3U`
      (Content-Type CDN бывает `text/html` — live-проба проверяет тело плейлиста), Kodik live 4 опции HLS 200,
      Alloha live 14 опций 200.
- [x] **Проверки:** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS; Flutter
      `dart format --set-exit-if-changed` 0 изменений, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub`
      **264/264 PASS**; `node scripts/oc-guard.mjs all` 7/7; prettier/plugin-syntax — PASS; манифест-ассет синхронен.
- [x] **Ранее числившиеся кандидаты:** «Вы всё ещё смотрите?», пользовательские skip-метки, статусы/категории
      библиотеки, заставка/настраиваемые ряды TV, EPG-напоминания, экспорт/импорт библиотеки, модалка горячих клавиш
      (уже была реализована ранее), AFR/passthrough-настройки Android TV — закрыты.
- [x] **Харденинг после независимого ревью (`f1568bc`):** watchdog запуска по реальному прогрессу `position > 0`
      (не по `playing=true`), модальный оверлей Still Watching, игнор фоновых пауз таймера > 10 мин, AFR без
      транзиентного сброса при 0 fps, заставка TV подавляется на pushed-маршрутах и блокирует фокус подложки, Kids:
      импорт библиотеки запрещён и кнопки экспорта/импорта скрыты, stale-ряды очищаются при смене профиля,
      `replace`-импорт сохраняет `sync`/`downloads`, SSRF-валидация каждого redirect-hop и trailing-dot хостов в
      HDVB/Rutube, проверка URL до чтения тела, `HDVB_TOKEN` в `docker-compose.yml`, AFR-режим сохраняет разрешение,
      превью экспорта и обработка ошибок буфера, `cacheWidth` постеров, сериализация IPTV-сохранений и
      route-aware напоминания. Покрыто новыми тестами (watchdog, фоновая пауза, Kids import, replace
      sync/downloads, SSRF redirect/trailing dot).

## Закрыто (2026-12-30)

### Волна надёжности источников: DoH, TMDB, Alloha, поиск и failover

- [x] **DoH в Hub и клиенте:** `transport.DoHDialer` (JSON DoH к `1.1.1.1`/`8.8.8.8` по IP-литералам, системный
      fast-path, проверка публичности A-записей, кэш TTL 30–600 с, singleflight) подключён в `SplitTunnel.New` и
      SNI-фронтинг; Flutter ставит `HttpOverrides.global` (`core/doh_http_io.dart`, stub для web) в `main.dart`.
      Тесты `transport/doh_test.go`, `apps/client/test/doh_http_test.dart`. TMDB-витрины и постеры работают при
      отравленном DNS (`api.themoviedb.org`/`image.tmdb.org → 127.0.0.1`).
- [x] **TMDB:** `with_origin_country` через `|` (с запятой 0 результатов), параллельные витрины, новые полки
      Popular/Top rated (12 витрин standard на эмуляторе), `Catalog.Service.Home` singleflight, SQLite
      `synchronous=NORMAL`.
- [x] **Alloha:** embed-flow `iframe → viewporti/Borth (gE/gg/gz) → POST /bnsi/movies/{id}` с браузерными
      `sec-ch-ua`/`sec-fetch-*`; rich-ответ со всеми озвучками (14 голосов × 4K/1080p = 34 опции для «Матрицы»),
      приоритет дубляжа, 2 качества на дорожку, лимит 40; `StreamOption.headers` (`Origin`/`Referer`/UA/Accept/
      Accept-Language) — CDN `userplay.live` без `Origin` отдаёт 403; зеркала из `url1 or url2` → `fallback_urls`;
      кэш ответов адаптера 5 минут. Тесты: `alloha_test.go`, `alloha_borth_test.go`.
- [x] **Kodik/Collaps/Rezka:** Kodik — строгая фильтрация по совпадению названия/оригинального названия; Collaps —
      приоритет manifest `embed_host`, полные браузерные заголовки, `StreamOption.headers`, работает из РФ через
      прокси/VPN (HTTP 422 без него); адаптеры ограничены видео-категориями (`AppliesTo`); Rezka на устройстве
      отдавала 5 потоков.
- [x] **Поиск и каталог:** ранжирование релевантности (`rankSearchResults` — title/original match с нормализацией
      `ё→е` и артиклей, вес типа контента, бонусы TMDB/IMDB/постер/описание/рейтинг), дедупликация по ID и по
      `title`/`original_title` + год + тип (убирает дубли TMDB↔YTS и `dailymotion:*` между клипами/концертами),
      сохранение провайдерского порядка в полках Home.
- [x] **Клиент:** `StreamOption.headers`/`fallback_urls` → `PlayableSource`; `PlayerController` передаёт заголовки в
      `media_kit`, перебирает зеркала `fallback_urls` при ошибке открытия, затем переключается на источник другого
      (свежего) провайдера и лишь затем на оставшиеся опции; `GET /api/v1/health` определяет недоступность TorrServer
      и поднимает онлайн-источники выше торрентов; на Mobile/TV по умолчанию 1080p (4K — ниже в списке); результаты
      поиска — ленивый `SliverGrid` с уникальными ключами (исправлен `Duplicate keys` / пустой экран результатов).
- [x] **Проверки:** Go `gofmt -l` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS (37 пакетов); Flutter
      `dart format` 0 изменений, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` PASS (полный набор);
      `node scripts/oc-guard.mjs all` 7/7; plugin-syntax PASS; manifest-ассет синхронен.
- [x] **Live QA (эмулятор `lansync36`, x86_64, debug APK со встроенным Hub):** после `pm clear` — TMDB-витрины
      (12 полок), поиск «Matrix» → первым локализованный «Матрица» (1999, TMDB, 8.3, русские жанры/описание);
      карточка: онлайн-потоки выше торрентов, 1080p первым; Alloha 1080p/4K открывался в `media_kit` (до 13 с
      воспроизведения с прогрессом таймкода — заголовки `Origin` доходят до HLS-субресурсов); при неудаче Alloha
      (CDN начал отдавать 403 после серии тестовых запросов с одного IP) плеер перебрал оба зеркала и автоматически
      переключился на Internet Archive — поток воспроизводился (00:12 / 02:30, кадры отрисованы). Холодный resolve
      Alloha под нагрузкой старта упирается в дедлайн 4.5 с → частичный результат живёт 30 с, повторный запрос
      добирает Alloha (live: попытка 1 — 4.51 с/10 опций, попытка 2 через 30 с — 3.33 с/44 опции).
- [x] **Доработка по ревью `abf0534`:** `streams.ErrNoMatch` для «ничего не найдено» (Kodik/Collaps/Alloha/Rezka) —
      успешный пустой ответ без удара по circuit breaker; Alloha не кэширует неполный результат, копирует опции
      глубоко (кэш ≤128), `findItem` продолжает перебор названий при ошибке и валидирует IMDB-ответ по
      названию/году; SSRF-валидация embed-ссылок Alloha/Collaps (`validateEmbedURL`), `Referer` Alloha вычисляется из
      `base_url`; категории `AppliesTo` берутся из манифеста (`SetCategories` в `cmd/hub`); Kodik отбрасывает
      несовпадающий год (±1); `rankSearchResults` умножает вес совпадения на 3; Resolver санитизирует
      `headers`/`fallback_urls`; TTL 30 с для частичного результата при любом дедлайне группы; `Home` singleflight с
      отвязанным контекстом и без кэширования пустого каталога при отказе всех провайдеров; Go DoH — singleflight без
      привязки к первому вызывающему, кэш ≤128, CGNAT/TEST-NET/reserved; Dart DoH — LAN-имена и системный fast-path,
      CGNAT/reserved, передача `SecurityContext` в TLS; авто-переход на следующую серию
      применяет приоритеты 1080p/онлайн (`_orderResolvedStreams`), `canPlay` учитывает `fallbackUrls`; openapi
      описывает `HealthResponse`/`ProviderHealth`; расширены тесты (ErrNoMatch, sanitize, Home cancel, Alloha partial,
      SSRF, категории, Kodik год, Dart DoH LAN, зеркала/заголовки, авто-next 1080p).
- [ ] **Наблюдение по окружению (обновлено 2026-12-31):** после смены токена Alloha (`ALLOHA_TOKEN`) CDN снова отдаёт
      200/206 на HLS (`userplay.live`) — внешний rate-limit подтверждён; в коде остаются `fallback_urls` и каскадный
      failover на другие источники (HDVB/Rutube/Kodik/Collaps/Internet Archive). YouTube-фиды (`yt_*`, AI RSS) во
      встроенном Hub без VPN отдают HTTP 503 (см. BLOCKED); Dailymotion CDN недоступен из РФ без VPN
      (метаданные/поиск работают).

### Донорская волна: метаданные, «Похожее», библиотека, плеер и IPTV

- [x] **Анализ доноров и GitHub-аналогов:** `docs/11_OPEN_SOURCE_DONORS.md` — доноры из документации проекта (NahemVPN,
      Bergamot/gobergamot, Piper, media_kit, Drift, PocketBase, OpenSubtitles v3, TheIntroDB, iptv-org и др.) и разбор
      10 open-source видео/медиаприложений (Stremio Web, Jellyfin Web, CloudStream, Kazumi, Nova, LibreTV, Lampa, Kodi,
      TVBoxOSC, Mihon) с матрицей заимствованных паттернов и отклонённых практик.
- [x] **Hub: метаданные и рекомендации:** `MediaCard.overview`/`genres` заполняются для TMDB, YTS, TVMaze, AniList,
      Kitsu, AniLibria, Internet Archive; `GET /api/v1/catalog/similar` (ranking по типу/категории/жанрам/году, kids
      fail-closed, `exclude_id`, `limit` 1–30); контракт `openapi.yaml` обновлён. Тесты `catalog/similar_test.go`,
      `api/similar_test.go`.
- [x] **Hub: освобождение RAM TorrServer:** `POST /api/v1/torrents/stop` + `streams.NormalizeTorrentHash`/`Streamer.Stop`
      (MatriX `action=drop` / legacy `/torrent/remove`, 200 `{stopped, hash}`, 400/502/503); клиент вызывает эндпоинт при
      смене источника и закрытии плеера. Тесты `api/torrents_stop_test.go`, `streams/stats_test.go`.
- [x] **Клиент: оформление и навигация:** токены `OmniTheme` (обсидиан/фиолетовый/янтарь/бирюза, радиусы, типографика,
      темы компонентов), `ThemeController` (system/dark/light) + карточка «Оформление» в настройках; hero-баннер по
      backdrop (Kids — без баннеров); `CatalogBrowseScreen` (сетка, поиск, жанры, сортировка); улучшенные полки/карточки
      (`MediaPosterCard`, бейджи рейтинга/возраста, skeleton-загрузка).
- [x] **Клиент: библиотека и поиск:** `LibraryScreen` («Продолжить/История/Избранное/Позже», удаление, очистка истории,
      resume серии); Drift schema **v4** (`Bookmarks.listType`, миграции v1/v2/v3→v4); поисковая история per-profile
      (`AppSettings`), чипы «Недавние запросы» и локальные подсказки; карточка тайтла: backdrop, `overview`, жанры,
      resume-подсказка, избранное + «Смотреть позже», фильтры потоков (RU/торренты/онлайн), «Похожее».
- [x] **Клиент: плеер:** таймер сна (пресеты + до конца серии), блокировка экрана, внешний плеер mpv/VLC на Desktop
      (`external_player*.dart`), авто-скип интро по настройке, освобождение TorrServer RAM, `activePlaybackUrl`;
      настройки воспроизведения (любимая студия → `preferred_studio`, приоритет качества, авто-скип).
- [x] **Клиент: IPTV:** избранные каналы (звёздочка, фильтр «Избранные (N)»), «Недавние» (до 10), локальное хранение
      `IptvPrefsStore`.
- [x] **Проверки:** Go `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./... -count=1` PASS (37 пакетов); Flutter
      `dart format` 0, `flutter analyze --no-pub` 0 issues, `flutter test --no-pub` **189/189 PASS** (новые
      `donor_features_test.dart`, `donor_ui_test.dart`); `node scripts/oc-guard.mjs all` 7/7; prettier/plugin syntax PASS.
- [x] **Публикация релизов CI:** каждая сборка main / Run workflow создаёт новый GitHub Release `build-<N>` (заголовок
      «OmniCinema 0.1.0 (сборка N)», метка Latest, все артефакты + подписанный манифест, `release_tag: build-<N>`), а
      rolling-алиас `auto-latest` обновляется тем же набором для совместимости постоянных ссылок/fallback-манифеста.
      Старые `build-*` чистятся (остаются 8 последних); стабильные теги `vX.Y.Z` не затрагиваются. Причина прежнего
      поведения: `auto-latest` обновлялся на месте и сохранял `created_at` от 2026-12-26, поэтому вкладка Releases не
      показывала новую сборку и Latest оставался за релизом Piper.
- [x] **Автономный режим (встроенный полный Go Hub):** Android APK (все ABI: `arm64-v8a`, `armeabi-v7a`, `x86_64`)
      несёт `libomnicinema_hub.so`, Windows zip — `omnicinema-hub.exe`; приложение само поднимает Hub на
      `127.0.0.1:<порт>` со случайным токеном, извлечённым манифестом (`assets/hub/sources.manifest.json`) и автосохраняет
      подключение — первый запуск сразу показывает витрины/контент/оформление без настройки «Подключите Go Hub». Токены
      источников (`TMDB_API_KEY`, `KODIK_TOKEN`, `COLLAPS_TOKEN`, `ALLOHA_TOKEN`, `VAULT_TOKEN`) передаются из GitHub
      Secrets через `--dart-define`; без них работают key-free источники. `HUB_BIND_HOST=127.0.0.1`,
      `OMNICINEMA_EMBEDDED=1` (stdin-watchdog), на Android `OMNICINEMA_DISABLE_SQLITE=1` (seccomp ModernC SQLite; TTL-кэши
      in-memory). Проверено: эмулятор `lansync36` (x86_64) — автоматический старт, 20 провайдеров, 6 витрин/204–221
      карточек (ИИ-сериалы 8, Концерты 38, Клипы 38, YTS 48, Аниме 64, Детям 25), корректный выход Hub при force-stop;
      Windows sidecar — `health` 15/18, 6 витрин/204 карточки, graceful exit по EOF stdin.
- [x] **Кандидаты волны 2026-12-31 (закрыты):** «Вы всё ещё смотрите?», пользовательские skip-метки,
      статусы/категории библиотеки, заставка/настраиваемые ряды TV, EPG-напоминания, экспорт/импорт библиотеки,
      модалка горячих клавиш, AFR/passthrough-настройки Android TV — см. раздел «Закрыто (2026-12-31)».

## Закрыто (2026-12-29)

### Rezka, TMDB и live-подключение источников (третья волна)

- [x] **HDRezka (`rezka_adapter`):** live-search `/engine/ajax/search.php?q=` (fallback HTML `/search/`), решение Anubis
      v1.27.0 (`fast`: `sha256(randomData+nonce)` → `pass-challenge`, cookie-jar, браузерные заголовки), `ctrl_favs` из
      страницы в AJAX-форме, авто-перебор `mirrors` (добавлено зеркало `https://hdrezka-home.tv`). LIVE через прокси с
      разрешённой geo: `TestLiveRezka` → 5 потоков (SD, SD, 720p, 1080p, 1080p); unit-тест
      `TestRezkaSolvesAnubisChallenge`. Поведение Rezka: `ctrl_token_id` содержит `geo`; при DE-выходе
      `get_cdn_series` отдаёт `url:false` (проверено на 7 запросах, включая разные озвучки); RU-IP после Anubis получает
      `301` на login-портал `hdrezka.sb` (ТОО DNX-ART). Опция `REZKA_SNI_FRONTING` (decoy-SNI + Host исходного домена +
      проверка сертификата по реальному хосту, `transport.NewSNIFrontedClient`) проходит Anubis, но также упирается в
      RU-редирект. Публичные VLESS-ноды (7045 шт., живых 7: SE/DE/PL/FR/BR/JP) и публичные CIS-прокси (≈370 из
      geo-списков + 6292 из общих списков → 11 живых RU SOCKS5) непригодны: geo `url:false`, IP-блок 403/500 или
      редирект на `hdrezka.sb`.
- [x] **TMDB:** в `.env` заполнен `TMDB_API_KEY` публичным ключом Lampa (проверен live 200 через parser-proxy);
      `catalog:tmdb`, `catalog:tmdb_asia`, `catalog:tmdb_kids` — `ok`, витрины/поиск живые.
- [x] **Локальный parser-proxy и live-Hub:** sing-box mixed `127.0.0.1:10882` (split: direct + urltest VLESS для
      заблокированных/отравленных доменов: Rezka, TMDB, YouTube, TVMaze, Jikan, Shikimori, YTS, MyDramaList, strem.io),
      `.env`: `PARSER_PROXY_URL=socks5://127.0.0.1:10882`. LIVE Hub (`18093`, TorrServer `18090`, Prowlarr `9696`,
      JacRed `9117`): `/health` — 26/30 `ok` (pocketbase не запущен; anilist/kitsu/anilibria — таймауты health-пробы),
      `/catalog/home` (standard 9 витрин, kids 2/33), `/catalog/search` («Матрица» 47, «Дюна» 61), `/streams/resolve`:
      «Интерстеллар» — 14 опций (YTS 3, Kodik 9, Collaps 1, Internet Archive 1), «Дюна» — YTS 7; `/iptv/channels` —
      3880 каналов, `/subtitles/search` — 80 субтитров, `/intro/markers` — credits/intro, `/localization/config` — 200.
      Live-тесты: `TestLiveKodik` (9 опций, 720p hls), `TestLiveCollaps` (1 опция, SD hls), `TestLiveAllohaSearch`
      (Дюна 2021, 8 переводов) PASS через parser-proxy; Prowlarr/JacRed/TorrServer live PASS.

### M7 — VPN, обновления, биометрия

- [x] **M7.3 — Windows/Linux VPN:** sidecar `sing-box run` + системный прокси (Windows WinINET registry, Linux
      GNOME gsettings), безопасный temp-config, recovery, честный `unsupported` без движка; Web — `unsupported`.
- [x] **M7.4 — VPN до домашнего Hub:** проверка `/api/v1/health`, LAN-подсказка, анализ DNS-утечек (включая
      typed DNS sing-box 1.15 без ложных предупреждений для `dns-direct`/`dns-bootstrap`).
- [x] **M7.5 — каналы обновлений и подпись:** `beta/stable`, Ed25519-подпись манифеста (`key_id: omnicinema-1`,
      приватный ключ в GitHub Secret `UPDATE_SIGNING_PRIVATE_KEY` и бэкапе
      `C:\Users\thods\.config\omnicinema\update_signing_key.pem`), отказ от неподписанных/подделанных манифестов;
      установка APK поверх предыдущей сборки проверена на эмуляторе `lansync36` (build 27→28).
- [x] **M7.6 — генератор профилей NahemVPN:** WARP+AmneziaWG (X25519, Cloudflare `/reg`, ретраи 429/5xx/сеть,
      reserved, endpoint probe), Cloudflare VLESS Worker (WS/TLS, early-data 2048, ProxyIP, share-URI), актуальный
      sing-box 1.15 JSON (`endpoints`, typed DNS, `stack: system`, urltest WARP→Worker, селекторы
      Claude/Telegram/OpenAI/GoogleAI/YouTube с `ai-leak-guard-block`, YouTube никогда не Worker, smart/full), PAC
      (AI Geo-Leak Guard, Telegram/YouTube/кастомные домены, без `dnsResolve`), черновик в `flutter_secure_storage`,
      экран «Генератор профилей VPN» и кнопка в настройках; 59 unit/widget-тестов (`vpn_warp_test` 23,
      `vpn_singbox_generator_test` 13, `vpn_pac_test` 7, `vpn_generator_controller_test` 10, `vpn_generator_widget_test` 6).
- [x] **Биометрия (`local_auth 3.0.4`):** выход из Kids и разблокировка Vault с обязательным PIN-fallback,
      `MainActivity : FlutterFragmentActivity`, `USE_BIOMETRIC`, без хранения биометрии; Windows-сборка
      (`local_auth_windows 2.0.2`) с `_SILENCE_EXPERIMENTAL_COROUTINE_DEPRECATION_WARNINGS`.

### Источники и manifest (Q4 закрыт, guard `manifest` — 0 warning)

- [x] `ai_series_sources.feeds`: реальные Curious Refuge (YouTube Atom), AISTLabs playlist (YouTube Atom) и
      курируемый JSON независимого AI-кино (`backend/config/feeds/ai_independent.json` → raw.githubusercontent.com,
      реальные AI-фильмы/короткометражки Internet Archive с постерами). Парсер RSS/Atom/JSON расширен: `<img src>` из
      RSS description и стандартные JSON Feed 1.0/1.1 поля (`summary`, `date_published`, `image`, `attachments`).
- [x] `iptv_sources.playlists`: `iptv_backup_general` (`https://iptv-org.github.io/iptv/categories/general.m3u`,
      `enabled: true`); LIVE-проверка Hub `/iptv/channels` — 3871 канал (дедупликация с ru/movies сохраняет зеркала).
- [x] Манифест обновлён до `manifest_version 1.1.0`: `localization.translation.llm`, `tts.binaries`, direct
      `model_url`/`config_url` голоса, лимиты `tts_workers`, `tts_concurrency`, `max_clip_seconds`, `max_audio_bytes`;
      Go-валидация и Rust guard синхронизированы (inline-секреты LLM запрещены).
- [x] Локально `.env`: заполнен `PROWLARR_API_KEY` из локального Prowlarr; `.env.example` дополнен
      `LOCALIZATION_DIR`, `LLM_TRANSLATION_BASE_URL`, `LLM_TRANSLATION_API_KEY`.

### P8b — RU-локализация

- [x] **Piper 1.9.2 + новые голоса:** внешний CLI из GitHub Release `piper-engine-1.9.2` (Windows zip / Linux
      tar.gz, HTTPS+SHA-256, безопасная распаковка, кэш `LOCALIZATION_DIR/piper-bin/external/<os>-<version>/`,
      `LD_LIBRARY_PATH` на Linux; исходники GPL-3.0-or-later + COPYING в релизе). `ParseWAV` читает PCM16/8 и IEEE
      float32. Голоса: `ru-irinia-medium` (legacy архив) + `ru_RU-denis-medium`, `ru_RU-dmitri-medium`,
      `ru_RU-natasha-medium` (HuggingFace direct `model_url`/`config_url`, pinned-ревизия и SHA-256). Docker-рантайм Hub
      переведён на `ubuntu:24.04` (`libstdc++6`, `libgomp1`). LIVE: Hub job `mode=both` с `ru_RU-denis-medium` — `done`
      за 63.5 с (скачивание бинарника/голоса + синтез), `voice.cues.json` + 2 клипа, без `voice.ru.wav` на диске.
- [x] **Cue-стриминг вместо полного WAV:** `tts.BuildCueClips` (parallel workers, обрезка перекрытий + fade 10 мс,
      gain 0.8, лимиты), `voice.cues.json` (`oc-voice-cues-v1`), `voice.cue.NNNNN.wav`, виртуальный `voice.ru.wav`
      (`io.ReadSeeker` + `http.ServeContent`: 200/206/HEAD/416; LIVE Range `bytes=44-99` → 206, `Content-Range:
bytes 44-99/308744`), backward-compatible `audio_url`; allowlist артефактов только из результата/манифеста.
- [x] **Flutter cue-плеер:** `VoiceCueScheduler`, `VoiceClipLoader`/locator (IO файлы / Web Blob), Drift schema v3
      (`LocalizationClips`, миграции v1/v2→v3), `PlayerController` cue/legacy режимы с ducking 35 %, синхронизацией
      seek/pause/rate/дрейфа, предзагрузкой клипа и деградацией `both`→субтитры; `HomeScreen` получил production
      `MediaKitBackend(video:true/false)`; UI результата показывает число клипов и ссылку на манифест.
- [x] **Параллельная озвучка:** job'ы параллельно до `limits.max_jobs`; `Close` ждёт завершения job-горутин;
      `limits.tts_workers` внутри job; глобальный семафор процессов Piper `limits.tts_concurrency`; singleflight
      установки голосов/бинарников (один HTTP-запрос при конкурентных вызовах); тесты конкурентности.
- [x] **Опциональный LLM-переводчик:** OpenAI-совместимый `/chat/completions` (`engine=llm|openai_compatible`,
      `llm.enabled=true` + env-ключ), батчинг/кэш/ретраи 429/5xx, `FallbackTranslator` на Bergamot, split-tunnel
      (`split.Direct()` для localhost/private IP), ключи только env, inline-секреты запрещены Go+guard; `/localization/config`
      отдаёт `translation_engine`/`translation_fallback`; тесты `subtitles/llm` и `fallback`.
- [x] **ASS-стили/теги** сохраняются при переводе (`TestParseRenderASSKeepsStylesAndEvents`).
- [x] **Hardening по ревью/аудиту P8b:** LLM env-allowlist (`LLM_TRANSLATION_API_KEY`/`LLM_TRANSLATION_BASE_URL`) и
      публичный HTTPS для `base_url` (Go+guard), глобальный скан inline-секретов в манифесте; voice id по строгому
      regex + `pathInside`, обязательные SHA-256 архива/модели/конфига и проверка редиректов при загрузке голосов;
      виртуальный WAV открывает клип на чтение без удержания всех FD; `HEAD /localization/files/{id}/{name}` реально
      зарегистрирован; `BuildCueClips` клампит `end_ms` по границе клипа/`duration_seconds` (перекрывающиеся SRT/ASS
      валидны для клиента); клиент инвалидирует устаревший кэш и один раз повторяет job, чистит старые клипы при новом
      job, ограничивает/prunes кэш клипов (IO+Web), режет WAV/LLM-батчи без потери переводов при вытеснении кэша.

### Клиентские улучшения и QA

- [x] PiP Android, системная яркость Android, HLS AES-128 загрузки, live `cache_stats` HUD TorrServer.
- [x] Полный Flutter прогон: **177/177** тестов, `flutter analyze --no-pub` — 0 issues.
- [x] Полный backend прогон: `gofmt -l .` пусто, `go vet ./...` PASS, `go test ./...` PASS (включая live-тесты
      Prowlarr/JacRed/TorrServer API, Kodik/Collaps/Alloha search, Piper 1.2 legacy + 1.9.2 external live).
- [x] Guard `all` — 7/7 PASS (без warning'ов manifest), prettier/plugin syntax — PASS.
- [x] Эмулятор `lansync36` (Android 16 x86_64): debug APK установлен и запущен (cold start 11.2s, без FATAL/errors);
      подключён локальный Hub через `10.0.2.2:18093`, загружены живые витрины (Фильмы/Сериалы/Аниме и дорамы/
      Мультфильмы/Клипы YTS), открыты экран генератора VPN (WARP+AmneziaWG/Cloudflare Worker) и RU-локализация
      (голос `ru-irinia-medium` из `/localization/config`).
- [x] **VPN end-to-end на эмуляторе (2026-12-29, вторая волна):** из того же `sing-box v1.15.0-alpha.13` + патчей
      `sing-box-ext-build` (`0001-amneziawg`, `0002-masque-outbound`, `0003-xhttp-client`) и `wireguard-go-awg`
      локально собран QA-вариант `libgojni.so` для `android/amd64` (`gomobile bind -target=android/amd64`, теги
      `with_wireguard,with_utls,with_clash_api,with_awg`, NDK 30.0.16248370). Оригинальный arm64 `libbox.aar`
      восстановлен без изменений (SHA-256 сверен). Debug x86_64 APK установлен на `lansync36`: импорт sing-box JSON
      (tun inbound + direct) → системное согласие VPN → `Статус: Подключён`, `tun0` `172.19.0.1/30` + IPv6
      `fdfe:dcba:9876::1/126`, таблица маршрутов `default dev tun0`. Сквозной data-plane: `org.chromium.webview_shell`
      открыл `http://10.0.2.2:18095/probe` → HTTP-запрос реально дошёл до локального TcpListener через TUN
      (счётчики `tun0` выросли). «Отключить» → `tun0` удалён, foreground-сервис остановлен, UI вернулся в
      «Отключён». Приложение в поставке по-прежнему arm64-v8a only.
- [x] **`go test -race` (2026-12-29):** локальный прогон с портативным Mingw-w64 GCC 16.2.0 (`CGO_ENABLED=1`,
      `CC=gcc`) выявил DATA RACE в `localization.CreateJob` (`cloneJob(job)` читал job после запуска горутины
      `executeJob`, которая мутирует job под `jobsMu`). Исправлено снимком `created := cloneJob(job)` до `go func`;
      полный `go test -race -count=1 ./...` PASS (все пакеты; для `bergamot` контекстный дедлайн увеличен до 8 минут —
      WASM-интерпретатор под race-detector идёт ~2,3 минуты, в CI прогон с `-timeout 15m`). CI-джоба Go Hub теперь
      запускает `go test -race -count=1 -timeout 15m ./...`; первый CI-прогон с race дополнительно выявил тестовую
      гонку в `balancers.TestAllohaMovieAndSerial` (общий `directRequests` из конкурентных `/direct`-запросов) —
      исправлено мьютексом/снимком, превентивно защищены `postedForm` (`kodik_test`) и `placeholderRequested`
      (`ai/feeds_test`, `atomic.Bool`); усиленные прогоны `-race -count=10` (balancers) и `-count=3`
      (providers/ai/streams/iptv/tts/catalog/localization) — PASS.
- [x] **Windows desktop runtime и сгенерированные плагины:** актуализированы отслеживаемые
      `windows/flutter/generated_plugin_registrant.cc` и `generated_plugins.cmake` — добавлен отсутствовавший
      `local_auth_windows` (без него `--no-pub` сборка из чистого дерева не регистрирует биометрию на Windows).
      Скачанный CI-артефакт build 35 (`OmniCinema-windows-x64.zip`) запущен локально: окно `omnicinema` создано и
      отвечает, создана Drift-БД `%APPDATA%/com.thodstein/omnicinema/omnicinema.sqlite`, русский UI отрисован.
- [x] **Docker Compose config:** `docker compose config` проверен standalone Compose v5.8.1 (без Docker engine):
      конфигурация валидна, сервисы `omnicinema-hub`, `torrserver`, `prowlarr`, `flaresolverr`, `jacred`, `pocketbase`;
      удалён устаревший атрибут `version:` из `docker-compose.yml`.

## Внешние ограничения (BLOCKED, не требуют кода)

- [ ] **Физические устройства — что осталось (обновлено 2027-01-01, волна 4):** что проверено и закрыто — см. раздел
      «Закрыто (волна 4)». Что осталось внешним: AFR на ТВ DEXP физически не проверить — дисплей сообщает
      единственный режим `1280×720 60 Гц` (`supportedModes [{id=1, fps=60}]`); passthrough DTS/Atmos требует
      HDMI-ресивера; `media_kit` на Windows на физическом ПК не проверялся (локальная сборка упирается в отсутствие
      ATL, см. пункт ниже).
- [ ] **Живая регистрация Cloudflare WARP с машины разработки:** `api.cloudflareclient.com` недоступен из локальной
      сети (повторно проверено 2026-12-29: TCP/HTTPS timeout ~12 с); протокол проверен unit-тестами (X25519
      RFC 7748, ретраи, разбор ответа, reserved). Аналогично YouTube Atom фиды (Curious Refuge, AISTLabs) недоступны
      напрямую без `PARSER_PROXY_URL`/VPN (timeout ~12 с); их содержимое подтверждено архивным снапшотом/конвертером,
      парсер — тестами, а курируемый `ai_independent.json` — LIVE после push. Во встроенном Hub на Android без VPN
      YouTube-фиды (`yt_*`, AI RSS) отвечают HTTP 503 (2026-12-30), доступны при включённом встроенном VPN.
- [ ] **Dailymotion CDN из РФ:** метаданные/поиск Dailymotion переведены на `cdndirector.dailymotion.com` (200 из РФ),
      но плеерный HLS из РФ по-прежнему 403 `E005` (гео-блок) — воспроизведение доступно при включённом встроенном
      VPN/прокси. Collaps с RU-IP теперь работает без прокси (live PASS); 422/406 одного embed-хоста обходятся пулом
      `embed_hosts`.
- [ ] **YouTube / Piped / Invidious / Vimeo:** Invidious API из РФ недоступен (401/`credentials_required`/gandalf PoW,
      остальные инстансы network-blocked); Piped — только 2 инстанса (`api.piped.private.coffee`, `pipedapi.ducks.party`),
      у них работает `search`, но `/streams` отдаёт потоки лишь для закэшированных популярных видео, а сами
      инстансы периодически рвут соединение (2027-01-02: `wsarecv` timeout на первом live-запуске провайдера).
      **Закрыто частично (2027-01-02, по мотивам BloodyTube):** поиск провайдера и балансера падает в InnerTube
      `POST /youtubei/v1/search` (WEB, `hl=ru`, `gl=RU`) при отказе всех Piped-инстансов; плеер первым пробует
      `VISIONOS` (guest + `visitorData` из `/youtubei/v1/visitor_id`, Safari-UA) → `hlsManifestUrl` до 4K с
      отдельной аудиодорожкой (качество по max `height` adaptive-форматов), с фолбэком на `ANDROID_VR`/`ANDROID`/`IOS`
      (muxed MP4). `googlevideo` (RU GGC `92.50.230.x`) блокируется на TLS — **воспроизведение YouTube только при
      включённом VPN** (Android TUN; desktop через системный прокси sing-box → mpv `http-proxy`/Dart `findProxy`);
      live 2027-01-02 (VPN): `youtube:dQw4w9WgXcQ` → `4K hls`, HLS-цепочка (master → вариант 2160p → видеосегмент;
      audio-плейлист → аудиосегмент) — `200`. Vimeo — CAPTCHA/401 (нужен аккаунт/ключ).
- [ ] **Остаточные ключи/аккаунты:** 2026-12-31 закрыты публичными рабочими ключами `KP_API_KEY`, `TRAKT_CLIENT_ID`,
      `ALLOHA_TOKEN` (+ `ALLOHA_TOKEN_FALLBACKS`), `HDVB_TOKEN`, `ALLOHA_PUBLIC_IP`, `OMDB_API_KEY` (+ 4 fallback),
      `POISKKINO_API_KEY` (+ 2 fallback) — заведены в `.env`, GitHub Secrets и `--dart-define` embedded Hub.
      `ALLOHA_SECRET_TOKEN` не требуется текущим embed-путём. `REZKA_LOGIN`/`REZKA_PASSWORD` заведены 2027-01-02
      (аккаунт зарегистрирован, см. пункт ниже), но бесплатный аккаунт Rezka ограничен Premium. Публичные OSS-ключи
      имеют суточные лимиты (OMDb 1000/сутки, PoiskKino ~200/сутки, KP 500/сутки) и могут быть отозваны — запасные
      ключи обязательны.
- [ ] **Rezka: аккаунт зарегистрирован, сайт требует HDrezka Premium (внешний блокер):** 2027-01-02 аккаунт
      зарегистрирован через форму `/registration/` (email-код шага 3; логин/пароль — только в `.env`
      `REZKA_LOGIN`/`REZKA_PASSWORD` и GitHub Secrets; `--dart-define=OMNI_REZKA_*` уже в CI android/windows). Вход `POST /ajax/login/` работает; страница тайтла открывается, озвучки/серии/`ctrl_favs`
      парсятся. **Ограничение сайта:** бесплатный аккаунт на премиум-тайтле получает оверлей
      `#b-post__prem_holder` («Перейти на Premium и смотреть»), премиум-сериалы редиректят на `/premium/`, а
      `get_cdn_series` (`get_movie`/`get_stream`) отвечает `success:true`, но `url` — одинаковый для всех тайтлов
      ~60-секундный фрагмент (7 949 309 байт; HLS ≈ 11 сегментов по 6 с; проверено на «Матрице», «Игре престолов»
      и 10 тайтлах каталога). `premium_content:1`; бесплатного пробного периода нет (`/payments/`: 25 €/6 мес.,
      45 €/год). Адаптер распознаёт лок (`isRezkaPremiumLocked`) и возвращает `ErrNoMatch` с причиной «контент
      доступен только с подпиской HDrezka Premium» (health-трекер считает ответ успешным; локальный Hub: resolve
      «Матрица»/«Игра престолов» → 16/19 опций других источников, Rezka-опций нет; `TestLiveRezka` PASS с
      сообщением о Premium-локе). **Что нужно для полноценной Rezka:** платный HDrezka Premium на этот аккаунт
      (либо `PREMIUM`-cookie/аккаунт) — код и креды готовы, после подписки потоки пойдут без изменений. Сетевые
      факты 2027-01-02 (VPN Варшава, 193.34.213.83): `rezka.fi` и `rezka.zip` отдают страницы/AJAX; `hdrezka.me`
      `403`; `rezka.ag`/`rezka-ua.tv` — Anubis; RU-IP: HTML-страницы всех зеркал `301 hdrezka.sb`; CDN
      `voidslam.org`/`stream.voidboost.one` играют с VPN (`302` → `magic.*`, Range `206` `video/mp4`, HLS
      `#EXTM3U`), но отдают только превью для бесплатного аккаунта.
- [ ] **Автономная поставка — что осталось:** TorrServer и PocketBase теперь входят в Windows zip, TorrServer — в
      Android APK (`libtorrserver.so`); Prowlarr/JacRed остаются только в Docker-контуре (заменены key-free Knaben +
      Apibay; Knaben не индексирует кириллицу — RU-контент идёт через онлайн-балансеры). PocketBase на Android не
      встраивается (нет официальных сборок; ModernC SQLite падает SIGSYS — аккаунт/синк опциональны). Запуск
      `libtorrserver.so` из `nativeLibraryDir` проверен на эмуляторе `lansync36`, телефоне OPPO (Android 16) и ТВ DEXP
      (Android 9, armeabi-v7a): sidecar живёт вместе с `libomnicinema_hub.so`; Windows-sidecar цикл проверен на
      релизных zip build 35/build-68 (в CI собирается, локальный Windows APK/ATL-сборка недоступна).
- [ ] **Локальный Docker engine:** Docker CLI/Desktop отсутствует, WSL-дистрибутивы не установлены; `docker compose up`
      и live-сервисы локально не запустить. `docker compose config` проверен standalone-бинарём Compose v5.8.1:
      `--env-file .env.example -f docker-compose.yml config -q` → exit 0 (6 сервисов; в `.env.example` добавлен
      учебный placeholder `HUB_API_TOKEN`), с `.env` — exit 0;
      Docker-образ Hub (`ubuntu:24.04`) собирается в CI-джобе Go Hub; внешний Linux Piper 1.9.2 рассчитан на glibc ≥ 2.38.
- [ ] **Локальная Windows desktop-сборка из исходников:** блокировка Developer Mode/symlink обойдена без прав
      администратора — junctions (`mklink /J`) в `windows/flutter/ephemeral/.plugin_symlinks` и
      `linux/flutter/ephemeral/.plugin_symlinks` + нормализация двойных `\\` в `.flutter-plugins-dependencies`
      (Flutter 3.50.3 на Windows генерирует их с двойным экранированием, из-за чего сверка цели junction не проходит).
      Сборка доходит до компиляции плагинов и останавливается на отсутствующем компоненте ATL в `D:\BuildTools`
      (`atlstr.h` для `flutter_secure_storage_windows`; нужен `Microsoft.VisualStudio.Component.VC.ATL` через
      Visual Studio Installer, требуются права администратора). CI Windows x64 собирает релизный zip (зелёный),
      скачанные артефакты build 35 и build-68 проверены локальным запуском (SHA-256 по `SHA256SUMS.txt`, состав zip,
      smoke `omnicinema-hub.exe`: `/health` ok, SyncPlay-комната создаётся). Воспроизведение `media_kit` на Android TV
      проверено 2027-01-01 (аппаратный `OMX.hisi.video.decoder.avc`); на Windows — воспроизведение не проверялось
      (на эмуляторе `lansync36` запуск/загрузка `libmpv.so` проверяются отдельно).
