# Остаток работ OmniCinema (не потерять)

> Живой чек-лист незакрытых пунктов после M0–M6. Обновляется по мере выполнения; при закрытии пункта
> фиксируется запись в `PROGRESS.md` и `docs/AGENTS-MEMORY.md`.

## Сейчас в работе — M7 (VPN и канал обновлений)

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
- [ ] **M7.5 (остаток) — проверка установки APK поверх предыдущей сборки** на эмуляторе/устройстве: локально
      устройство не подключено (`adb devices` пуст), AVD `lansync36` не запускался — BLOCKED до появления
      подключённого устройства/эмулятора; после установки проверить, что новая сборка встаёт поверх старой с тем же
      ключом подписи и видит подписанный манифест.
- [ ] **M7.6 (опционально):** генератор конфигов NahemVPN (WARP/VLESS Worker/PAC) и проверка на физическом
      Android-устройстве (arm64-v8a).

## Отложено до финала (просьба владельца)

- [ ] **Биометрия — в самом конце:** `local_auth` (Android BiometricPrompt / Windows Hello / iOS FaceID) для
      выхода из детского профиля и разблокировки Vault с откатом на PIN; никогда не хранить биометрию в приложении.
- [ ] **Проверка на устройствах:** реальное воспроизведение `media_kit` (HLS/MP4/TorrentServer) на Windows и
      Android; проверка VPN на Android-устройстве (TUN, уведомление, отсутствие утечек DNS).

## Источники и live-проверки

- [ ] Заполнить в `.env` (локально/на сервере): `PROWLARR_API_KEY`, `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID`,
      `PARSER_PROXY_URL`, `REZKA_COOKIE`, `ALLOHA_SECRET_TOKEN`; проверить live-резолв Rezka/Alloha direct через VPN.
- [ ] Заменить 4 заглушки в `backend/config/sources.manifest.json`: `ai_cinema_rss_1`, `ai_series_playlist_1`,
      `ai_independent_json` (URL-фиды) и `iptv_sources.playlists` personal M3U/EPG URL. До замены guard выдаёт
      предупреждения, а загрузчик их пропускает.
- [ ] Live-проверки источников, заблокированных локальной сетью (YTS/Kitsu/AniList/Dailymotion/YouTube/TVMaze/
      Jikan/Eporner/TMDB — нужен `PARSER_PROXY_URL`/VPN).

## P8b — RU-локализация (будущее)

- [ ] ASS-стили при переводе (сейчас теги сохраняются, стили не переводятся), новые голоса Piper 1.9+ (текущий
      бинарник совместим с `ru-irinia-medium`), стриминг озвучки по cue вместо полного WAV, опциональный
      LLM-провайдер перевода, параллельная озвучка нескольких job'ов.

## Клиентские улучшения (не блокируют M0–M6)

- [ ] PiP на Android/iOS (нативный `PictureInPicture`/AVKit), системная яркость вместо оверлея на Mobile.
- [ ] HLS-загрузки с AES-128 (сейчас честный отказ с сообщением), live-обновление `cache_stats` TorrServer в HUD
      (сейчас снимок из `POST /torrents/stream`).
- [ ] Docker/local проверки: локально Docker отсутствует, compose проверяется в CI.

## Закрыто (для контекста)

- [x] M0–M6: фундамент, Go Hub + метаданные/источники, мульти-источники + TorrServer, IPTV/EPG/AI/Vault,
      Flutter-каталог + Drift + синхронизация + D-Pad, плеер media_kit + RU-дорожки + загрузки + IPTV-сетка,
      профили/Kids инвариант + Vault RAM-only + CI/CD.
- [x] RU-локализация P0–P8a (Bergamot WASM, Piper, OpenSubtitles, Internet Archive, плеер/ducking/кэш).
