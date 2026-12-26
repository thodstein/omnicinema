---
description: Аудит безопасности и приватности OmniCinema (Vault 18+, Kids, split-tunnel, секреты, auth, SSRF)
---

Проведи аудит безопасности OmniCinema (только чтение, без правок файлов). Фокус (если указан): $ARGUMENTS

1. Загрузи навыки `omnicinema-profiles-security`, `omnicinema-architecture`, `omnicinema-quality`,
   `omnicinema-sources`; прочитай `AGENTS.md`, `docs/AGENTS-MEMORY.md`, `docs/02_ARCHITECTURE.md` §8,
   `docs/03_SOURCES_AND_PARSERS.md` §4, §12, `docs/04_UI_UX_AND_PROFILES.md` §6, `backend/api/openapi.yaml`.
2. Проверь по коду и конфигам (что существует в репозитории; для отсутствующих модулей так и укажи):
   - секреты: захардкоженные токены/ключи/пароли, `.env` в репозитории, секреты в логах/исключениях, дефолтный
     `HUB_API_TOKEN`;
   - auth: `BearerAuth` на всех `/api/v1/*`; `/api/v1/vault/*` требует валидный `X-Vault-Token`; токен не логируется;
   - изоляция Vault 18+: нет Vault-контента/источников в `/catalog/*`, `/streams/resolve`, `/health`, синхронизации;
     отдельная БД на клиенте, RAM-only кэш изображений, очистка при паузе/сворачивании, нет следов в UI/истории;
   - Kids: white-list рейтингов (`0+`, `6+`, `G`, `PG`, `TV-Y`, `TV-Y7`, `TV-G`) и жанров, серверная фильтрация по
     `profile_type=kids`, выход только по PIN/биометрии, нет обхода через поиск/категорию/API;
   - split-tunnel: прокси только для парсинга/метаданных; локальные сервисы и видеопотоки — напрямую; утечек нет;
   - валидация входа: никаких произвольных URL/magnet/`play_url` без проверки схемы и источника; защита от SSRF к
     внутренним сервисам/cloud metadata, path traversal, SQL-инъекций; лимиты тела/таймауты;
   - клиент: PIN/биометрия (`local_auth`), защищённое хранилище ОС, отсутствие `print()`/логов с токенами, минимум
     разрешений Android, нет телеметрии/рекламных SDK;
   - конфигурация: `docker-compose.yml` (порты наружу, `TS_HTTPAUTH=0`, пароли по умолчанию), `MANIFEST_REMOTE_URL`.
3. При необходимости запусти `node scripts/oc-guard.mjs secrets`, `node scripts/oc-guard.mjs no-python`,
   `node scripts/oc-guard.mjs all` и поиск секретов/паттернов (`rg`).
4. Отчёт: находки по критичности (Critical/High/Medium/Low/Info) с `file:line`, сценарием/доказательством и конкретной
   рекомендацией; отдельно — что проверено и чисто. Не меняй файлы, не делай `git commit`/`git push`.
