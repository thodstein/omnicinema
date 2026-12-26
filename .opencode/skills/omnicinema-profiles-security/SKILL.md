---
name: "OmniCinema profiles, Vault & security"
description: "Изоляция профилей и безопасность OmniCinema: Kids white-list и PIN, скрытый 18+ Vault (X-Vault-Token, RAM-only кэш, отдельная БД), секреты, auth, SSRF/валидация входа, split-tunnel, чек-лист аудита"
---

# Профили, Vault 18+ и безопасность

Полная версия — `docs/02_ARCHITECTURE.md` §8, `docs/03_SOURCES_AND_PARSERS.md` §4, §12,
`docs/04_UI_UX_AND_PROFILES.md` §6, `docs/01_PRD.md` §3, §5.7, §5.10.

## Профили (изоляция на уровне БД и API, не только UI)

| Профиль           | Доступ               | Видимость                                   | Данные                                                           |
| ----------------- | -------------------- | ------------------------------------------- | ---------------------------------------------------------------- |
| Стандартный       | Свободный            | Всё, кроме Vault                            | Drift + PocketBase                                               |
| Детский (Kids)    | Свободный            | White-list рейтингов и жанров (`tmdb_kids`) | Стандартная локальная БД                                         |
| Скрытый Vault 18+ | Жест → PIN/биометрия | Полностью скрыт                             | Отдельная БД, RAM-only кэш, без глобальной истории/синхронизации |

### Kids

- Разрешённые рейтинги: `0+`, `6+`, `G`, `PG`, `TV-Y`, `TV-Y7`, `TV-G`; жанры/сертификации — из `tmdb_kids`
  (`genres_include: [16, 10751]`).
- Упрощённый крупный UI без баннеров.
- Выход из профиля — **только** PIN или биометрия (`local_auth`); PIN хранить в защищённом виде (хеш + соль/защищённое
  хранилище ОС), не в открытом тексте.
- Обход запрещён: поиск, смена категории, «похожее», история, прямые ссылки, API с `profile_type=standard` в детском
  контексте. Сервер обязан фильтровать по `profile_type=kids` и не отдавать недетские `MediaCard`/`StreamOption`.

### Vault 18+

- Полное сокрытие: нет пункта меню/вкладки/результатов поиска/рекомендаций/записей истории/«продолжить просмотр»/
  превью в переключателе задач.
- Активация скрытым жестом → PIN/биометрия → `X-Vault-Token` → отдельный экран каталога.
- Маршруты `/api/v1/vault/*` (в `openapi.yaml`: `GET /vault/adult/catalog` под server `/api/v1`) требуют
  `Authorization: Bearer <HUB_API_TOKEN>` **и** `X-Vault-Token`; неверный/просроченный токен → 401/403; токен не
  логируется.
- Источники Vault: только `adult_vault_sources.torrent_indexers` (`pornolab`, `sukebei_nyaa`, `isolated_vault: true`) и
  `http_adapters` (tube-адаптеры; контракт и описания — M3, Q3).
- Кэш постеров/превью — только в RAM: запрет записи на диск (в т.ч. стандартных image cache плагинов), очистка при
  паузе и сворачивании приложения.
- Отдельная БД; данные Vault не попадают в общую БД, экспорт, бэкап настроек и синхронизацию PocketBase.
- Vault-контент не появляется в `/catalog/home`, `/catalog/search`, `/streams/resolve`, `/health` (только факт статуса
  без деталей) и в общих логах.

## Аутентификация и секреты

- Все `/api/v1/*` — `Authorization: Bearer <HUB_API_TOKEN>` (по `openapi.yaml`); `HUB_API_TOKEN` по умолчанию
  `change_me_personal_secret` — в production заменить (guard `secrets` предупреждает).
- Секреты только через env/`.env` (`.env` в `.gitignore`; шаблон — `.env.example`): `HUB_API_TOKEN`, `PROWLARR_API_KEY`,
  `TMDB_API_KEY`, `KP_API_KEY`, `TRAKT_CLIENT_ID`, `PARSER_PROXY_URL`, `MANIFEST_REMOTE_URL`.
- Не логировать: токены, `X-Vault-Token`, magnet-ссылки Vault, содержимое Vault-запросов.
- Сравнение токенов — по возможности без timing-утечек (`subtle.ConstantTimeCompare`).

## Валидация входа и сетевая безопасность

- Hub не принимает произвольные URL/magnet/`play_url` от клиента без валидации: проверять схему (`magnet:`), допустимые
  источники, размеры строк; защита от SSRF к внутренним сервисам (`torrserver`, `pocketbase`, metadata endpoint).
- Защита от path traversal в путях/файлах, SQL-инъекций (только параметризованные запросы ModernC SQLite), лимиты
  размера тела и таймауты.
- `MANIFEST_REMOTE_URL`: загружать только по HTTPS, валидировать схему манифеста и версию; не исполнять произвольные
  поля.
- Split-tunnel: прокси (`PARSER_PROXY_URL`) — только парсинг/метаданные; локальные сервисы и видеопотоки — напрямую.
- `docker-compose.yml`: `TS_HTTPAUTH=0` — только для доверенной локальной сети, не публиковать TorrServer/PocketBase в
  интернет без защиты; `HUB_API_TOKEN` — сменить.

## Клиент

- `local_auth` для PIN/биометрии Vault и выхода из Kids.
- Секреты/токены — в защищённом хранилище ОС (`flutter_secure_storage`), не в обычных настройках/логах.
- Нет `print()` и логов с секретами в production; нет телеметрии, аналитики и рекламных SDK.
- Минимум разрешений Android; Vault-изображения не кэшируются на диск.

## Чек-лист аудита / ревью

- [ ] `node scripts/oc-guard.mjs secrets` и `node scripts/oc-guard.mjs all` — чисто (warning'и осознаны).
- [ ] Все Vault-маршруты закрыты `X-Vault-Token`; тесты на 401/403 и на отсутствие Vault в общих ответах.
- [ ] Kids: тесты фильтрации white-list и попыток обхода (поиск/категория/`profile_type`).
- [ ] Split-tunnel: тесты маршрутизации (прокси только парсеры, локальные сервисы напрямую).
- [ ] Нет секретов в коде/логах/`.env` в репозитории; токены не попадают в сообщения об ошибках.
- [ ] Для web/UI-изменений — глобальные навыки `a11y-debugging`, `no-slop-ui`, visual-inspector по необходимости.
