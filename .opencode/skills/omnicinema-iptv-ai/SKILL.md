---
name: "OmniCinema IPTV & AI series"
description: "IPTV: слияние M3U8/M3U Plus, дедупликация каналов, XMLTV EPG (gzip) в SQLite, failover зеркал, catch-up/timeshift, EPG Grid; ИИ-сериалы: RSS/JSON/oEmbed-витрины, теги моделей, автоперевод субтитров"
---

# IPTV и ИИ-сериалы

Полная версия — `docs/03_SOURCES_AND_PARSERS.md` §10–11, `docs/04_UI_UX_AND_PROFILES.md` §7.

## IPTV

### Источники (манифест `iptv_sources`)

- `auto_refresh_hours: 6`, `failover_by_channel_name: true`.
- EPG: `https://iptvx.one/epg/epg.xml.gz`, `https://epg.it999.ru/edem.xml.gz` (XMLTV, gzip).
- Плейлисты: `iptv_primary_ru` (`https://iptv-org.github.io/iptv/countries/ru.m3u`, p1),
  `iptv_world_movies_sport` (`https://iptv-org.github.io/iptv/categories/movies.m3u`, p2), `iptv_backup_general`
  (`https://iptv-org.github.io/iptv/categories/general.m3u`, p3, `enabled: true`; Q4 закрыт).
- `acestream_engine`: `enabled: false`, `endpoint: http://acestream:6878` (не активировать по умолчанию).

### Парсинг M3U/M3U Plus

- Заголовок `#EXTM3U`; строки `#EXTINF:-1 tvg-id="..." tvg-logo="..." group-title="...",Имя канала`; опции `#EXTVLCOPT`,
  `#KODIPROP` (AceStream — только при включённом движке); URL потоков: HLS (`.m3u8`), UDP (`udp://`), TS.
- Устойчивость к BOM, CRLF, пустым строкам, комментариям, битым атрибутам, отсутствию `tvg-id`.
- Плейлист с `REPLACE_WITH_*`/недоступным URL не роняет остальные; фиксируется предупреждение в статусе.

### Дедупликация и failover

- Ключ: нормализованный `tvg-id` → иначе нормализованное имя канала (trim, lower, схлопывание пробелов/кавычек).
- Один канал = entity с пулом зеркал, отсортированных по приоритету плейлиста; при отказе потока — следующее зеркало
  (и в плеере вручную).
- `GET /api/v1/iptv/channels?group=...` отдаёт каналы с зеркалами и текущей/следующей передачей.

### EPG XMLTV

- Потоковый парсер: `compress/gzip` + XML decoder; большие файлы не читать целиком в память без необходимости.
- Сопоставление по `channel id` (из `tvg-id`), нормализация; программы: `start`/`stop` (формат `YYYYMMDDHHMMSS +ZZZZ`),
  `title`, `desc`, `category`, иконки.
- Кэш программ в SQLite (ModernC), обновление по расписанию; устойчивость к битым записям/неизвестным часовым поясам.
- Catch-up/Timeshift: если источник заявляет архив — хранить окно архива и шаблон URL, показывать доступность в EPG Grid.

### UI (M5)

- EPG Grid «канал × время»: текущая передача выделена, горизонтальная/вертикальная D-Pad-навигация, крупные элементы на TV.
- Список каналов по `group-title`; переключение зеркал; метка Catch-up.

## ИИ-сериалы

### Источники (манифест `ai_series_sources`)

- `adapter: native_rss_and_oembed_extractor` — собственный Go-парсер (без Python).
- `feeds` (Q4 закрыт: реальные URL, заглушек нет):
  - `ai_cinema_rss_1` — Atom/RSS канала Curious Refuge (AI short films; YouTube, нужен прокси/VPN из РФ);
  - `ai_series_playlist_1` — RSS плейлиста AI Short Films | AISTLabs (AI-сериалы/короткометражки);
  - `ai_independent_json` — курируемый JSON-фид независимого AI-кино
    (`backend/config/feeds/ai_independent.json` → raw.githubusercontent.com; реальные AI-фильмы Internet Archive).
- Защитная обработка: если в локальном/удалённом манифесте появится `REPLACE_WITH_*`, фид пропускается без сетевых
  запросов с предупреждением в `/health`.
- `ai_subtitle_translation`: `enabled: true`, `target_language: ru`,
  `provider_mode: configurable_llm_or_local_endpoint`.

### Обработка

- RSS: `encoding/xml` (atom/rss; `<img src>` из `description` → постер), YouTube Atom, JSON Feed 1.0/1.1
  (`summary`/`content_text`/`content_html`, `date_published`/`date_modified`, `image`/`banner_image`/`attachments`) и
  собственный формат `{items:[...]}`.
- Извлечение прямых потоков HLS/DASH/MP4/WebM с CDN-хостингов (без прокси-трансляции видео).
- `ai_engine_tags`: Sora, Runway (Gen-3), Kling, Veo и др. — из названий/описаний; теги фида — только тематические.
- Витрина ИИ-контента в `/catalog/home`; карточки `MediaCard` с `media_type: ai_series`, `ai_engine_tags`.

### Хук перевода субтитров (M3 / P8b)

- Вход: субтитры (SRT/VTT/ASS) + целевой язык `ru`; базовый провайдер — встроенный Bergamot WASM (офлайн),
  опционально LLM OpenAI-совместимый endpoint (`localization.translation.engine=llm`, `llm.enabled=true`, ключ только
  из `LLM_TRANSLATION_API_KEY`, fallback на Bergamot).
- Результат кэшируется; при отсутствии ключа/сети — понятная деградация: показать оригинальные субтитры, не ломать
  воспроизведение.
- Секреты не логировать; текст субтитров не отправлять без явной настройки провайдера.

## Чек-лист и тесты

- [x] M3U фикстуры: дубли по имени, дубли по `tvg-id`, битые строки, несколько плейлистов → один канал с пулом зеркал.
- [x] XMLTV (gzip) фикстура: сопоставление по `tvg-id`, кэш в SQLite, повторное обновление идемпотентно.
- [x] `REPLACE_WITH_*` не вызывает сетевых запросов; `/health` отражает предупреждение.
- [x] ИИ-фиды: RSS/JSON/oEmbed парсятся на фикстурах, теги моделей извлекаются, пустой фид не роняет витрину.
- [x] Перевод субтитров: успех/ошибка/нет ключа — покрыты тестами (fake-провайдер).
- [x] `go vet ./...`, `go test ./...`, `node scripts/oc-guard.mjs all`.
