# Остаток работ OmniCinema (не потерять)

> Живой чек-лист незакрытых пунктов после M0–M6. Обновляется по мере выполнения; при закрытии пункта
> фиксируется запись в `PROGRESS.md` и `docs/AGENTS-MEMORY.md`.

## M7 — VPN и канал обновлений (закрыт; открыт только опциональный M7.6)

- [x] **M7.3 — Windows/Linux VPN:** sidecar `sing-box run` + системный прокси (Windows WinINET registry,
      Linux GNOME gsettings), безопасный temp-config, восстановление после аварийного завершения, честный
      `unsupported` при отсутствии `sing-box`/`gsettings`; Web — `unsupported`.
- [x] **M7.4 — VPN до домашнего Hub:** проверка связности Hub по текущему адресу, подсказка про локальную сеть
      (LAN/split-tunnel), статический анализ DNS-утечек по sing-box JSON (шифрованный DNS / fakeip / local).
- [x] **M7.5 — Каналы обновлений и подпись:** `channel: stable|beta` в манифесте и выборе в UI (по умолчанию
      beta/auto-latest), Ed25519-подпись канонического JSON манифеста (приватный ключ — только в GitHub Secrets
      `UPDATE_SIGNING_PRIVATE_KEY` и локальном бэкапе
      `C:\Users\thods\.config\omnicinema\update_signing_key.pem`; публичный — в `AppConfig`), отказ от
      неподписанных/подделанных манифестов.
- [x] **M7.5 (остаток) — проверка установки APK поверх предыдущей сборки:** выполнено на эмуляторе
      `lansync36` (x86_64, Android 16, AEHD): установлен universal APK build 27 (versionCode 27), поверх него
      успешно установлен build 28 (versionCode 28, `adb install -r` → Success), приложение запустилось,
      `libmpv.so`/`libmediakitandroidhelper.so` загрузились без FATAL. Живой подписанный манифест build 28 проверен
      публичным ключом (`live_signature_valid=true`).
- [ ] **M7.6 (опционально):** генератор конфигов NahemVPN (WARP/VLESS Worker/PAC) и проверка VPN на физическом
      Android-устройстве (arm64-v8a; на x86_64-эмуляторе libbox arm64 недоступен).

## Отложено до финала (просьба владельца)

- [x] **Биометрия — в самом конце (сделано):** `local_auth 3.0.4` (`LocalAuthBiometricVerifier`,
      `MainActivity : FlutterFragmentActivity`, `USE_BIOMETRIC`), кнопки «Выйти по биометрии» в диалоге выхода из
      Kids и «Открыть по биометрии» в Vault; PIN остаётся обязательным fallback (биометрия не предлагается без
      заданного PIN), биометрические данные не хранятся в приложении. На платформах без биометрии/плагина
      (`isBiometricsAvailable=false`) UI и тесты используют PIN. Сборка Windows: `local_auth_windows 2.0.2`
      требует `_SILENCE_EXPERIMENTAL_COROUTINE_DEPRECATION_WARNINGS` в `apps/client/windows/CMakeLists.txt`
      (MSVC 14.52 / VS 18 иначе падает с C2338 на `/await`).
- [ ] **Проверка на устройствах:** реальное воспроизведение `media_kit` (HLS/MP4/TorrentServer) на Windows и
      Android (на эмуляторе x86_64 подтверждены запуск приложения и загрузка `libmpv.so`; воспроизведение HLS/MP4
      и VPN-туннель на физическом arm64-устройстве требуют устройства).

## Источники и live-проверки

- [ ] Заполнить в `.env` (локально/на сервере): `PROWLARR_API_KEY`, `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID`,
      `PARSER_PROXY_URL`, `REZKA_COOKIE`, `ALLOHA_SECRET_TOKEN`; проверить live-резолв Rezka/Alloha direct через VPN.
- [ ] Заменить 4 заглушки в `backend/config/sources.manifest.json`: `ai_cinema_rss_1`, `ai_series_playlist_1`,
      `ai_independent_json` (URL-фиды) и `iptv_sources.playlists` personal M3U/EPG URL. До замены guard выдаёт
      предупреждения, а загрузчик их пропускает.
- [ ] Live-проверки источников, заблокированных локальной сетью (YTS/Kitsu/AniList/Dailymotion/YouTube/TVMaze/
      Jikan/Eporner/TMDB — нужен `PARSER_PROXY_URL`/VPN).

## P8b — RU-локализация (будущее)

- [x] ASS-сохранение проверено: `TestParseRenderASSKeepsStylesAndEvents` подтверждает сохранение `[V4+ Styles]`,
      `Style: Default,Arial`, тегов `{\i1}` и `Comment`-событий при переводе (переименование шрифтов/стилей не
      требуется — стили остаются исходными).
- [ ] Новые голоса Piper 1.9+ (текущий бинарник совместим с `ru-irinia-medium`), стриминг озвучки по cue вместо
      полного WAV, опциональный LLM-провайдер перевода, параллельная озвучка нескольких job'ов.

## Клиентские улучшения

- [x] PiP на Android: канал `com.thodstein.omnicinema/pip` (`MainActivity`, `supportsPictureInPicture=true`),
      кнопка «В окне» в плеере при поддержке; на остальных платформах кнопка скрыта.
- [x] Системная яркость на Android: канал `com.thodstein.omnicinema/display` (`screenBrightness`), на остальных
      платформах — честный fallback на затемняющий оверлей.
- [x] HLS-загрузки с AES-128: парсер `EXT-X-KEY`/`EXT-X-MAP`/IV (явный и производный от media sequence), ключ
      кэшируется, сегменты расшифровываются AES-128-CBC/PKCS7 (`cryptography`); SAMPLE-AES по-прежнему отклоняется.
- [x] Live-обновление `cache_stats` TorrServer в HUD: Hub `GET /api/v1/torrents/stats?hash=`, опрос в
      `PlayerController` каждые 3 с, при 404 HUD скрывается и опрос останавливается.
- [ ] Docker/local проверки: локально Docker отсутствует, compose проверяется в CI.

## Закрыто (для контекста)

- [x] M0–M6: фундамент, Go Hub + метаданные/источники, мульти-источники + TorrServer, IPTV/EPG/AI/Vault,
      Flutter-каталог + Drift + синхронизация + D-Pad, плеер media_kit + RU-дорожки + загрузки + IPTV-сетка,
      профили/Kids инвариант + Vault RAM-only + CI/CD.
- [x] RU-локализация P0–P8a (Bergamot WASM, Piper, OpenSubtitles, Internet Archive, плеер/ducking/кэш).
