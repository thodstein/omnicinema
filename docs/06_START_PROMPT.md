# OmniCinema — Стартовый промпт для инициализации сессии

> Скопируйте текст ниже в первичное диалоговое окно AI-агента (OpenCode / Claude Code / Cursor / Codex) при старте
> новой сессии разработки. Промпт адаптирован под фактическую структуру репозитория (см. `docs/02_ARCHITECTURE.md`).

---

Ты работаешь над проектом **OmniCinema** — личным кроссплатформенным онлайн-кинотеатром без подписок
(Mobile + Desktop + TV).

Перед написанием любого кода **ОБЯЗАТЕЛЬНО** прочитай:

1. `AGENTS.md` — жёсткие правила, стек (Go + Flutter + Docker, строгий запрет Python), инварианты, команды;
2. `docs/01_PRD.md` — продуктовые требования, 6 категорий контента, профили;
3. `docs/02_ARCHITECTURE.md` — четырёхслойная архитектура, топология сервисов, контракты;
4. `docs/03_SOURCES_AND_PARSERS.md` — манифест источников, скоринг, парсеры, failover;
5. `docs/04_UI_UX_AND_PROFILES.md` — адаптивные макеты, плеер, Kids и Vault 18+;
6. `docs/05_ROADMAP_TASKS.md` — этапы M0–M6 и критерии готовности;
7. `PROGRESS.md` — фактический статус этапов (что уже закрыто);
8. `docs/AGENTS-MEMORY.md` — накопленная память проекта;
9. `docker-compose.yml`, `backend/config/sources.manifest.json`, `backend/api/openapi.yaml`.

Затем загрузи проектные навыки через `skill`:

- `omnicinema-project` — карта проекта и инварианты;
- `omnicinema-architecture` — слои и контракты;
- профильные навыки текущего этапа (например: `omnicinema-sources`, `omnicinema-torrent-streaming`,
  `omnicinema-flutter-client`, `omnicinema-profiles-security`, `omnicinema-quality`).

После чтения:

1. Кратко подтверди понимание архитектуры, ограничений (ноль Python, мульти-источники, TorrServer RAM-кэш, split-tunnel,
   изоляция Kids и скрытого 18+ Vault) и структуры проекта. Перечисли открытые вопросы из `docs/01_PRD.md` §8, если они
   влияют на текущий этап.
2. Посмотри `PROGRESS.md` и определи первый незакрытый этап. Если это **M0/M1** — сразу приступай: доведи структуру
   монорепозитория, инициализируй Go Hub (`backend/`), реализуй загрузчик манифеста, провайдеры каталога, HealthChecker,
   split-tunnel транспорт и эндпоинты по `backend/api/openapi.yaml`, а также скелет Flutter-клиента (`apps/client/`).
3. По завершении этапа прогони проверки: `go vet ./...` и `go test ./...` в `backend/`, `flutter analyze --no-pub` и
   `flutter test --no-pub` в `apps/client/`, `node scripts/oc-guard.mjs all` из корня. Отчитайся по чек-листу этапа в
   `PROGRESS.md` (дата, команды, результаты PASS/FAIL/BLOCKED), запиши 0–3 выученных факта через `project_learn`.
4. Не оставляй заглушек `TODO`/`FIXME`/`panic("implement")`/`UnimplementedError` и моковых ответов в критических путях;
   все интерфейсные строки — на русском.
5. Не начинай следующий этап без подтверждения пользователя: запроси подтверждение на переход к следующему этапу
   (M2, M3, …).

---
