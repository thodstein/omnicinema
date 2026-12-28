---
name: "OmniCinema project map"
description: "Карта проекта OmniCinema для любой задачи: назначение, структура репозитория, инварианты ТЗ, термины, где искать ответы и что проверять. Загружай первым перед планированием работ"
---

# OmniCinema: карта проекта

## Что это

Персональный и семейный кроссплатформенный онлайн-кинотеатр без подписок, ограничений каталогов и рекламы:
**Mobile (Android без GMS, iOS/PWA) + Desktop (Windows/macOS/Linux) + TV (Android TV Leanback, PWA Tizen/WebOS)**.
Единое ядро: **Go Hub** (`backend/`) + **Flutter-клиент** (`apps/client/`) + сервисный контур Docker Compose
(TorrServer, Prowlarr, FlareSolverr, JacRed, PocketBase).

## Где что лежит

| Вопрос                                                                                      | Где искать                                                               |
| ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| Что за продукт, 6 категорий, профили, сценарии, функциональные требования                   | `docs/01_PRD.md`                                                         |
| Слои, топология, сервисы, env, API-контракт, безопасность, клиентская архитектура           | `docs/02_ARCHITECTURE.md`                                                |
| Манифест источников, скоринг, healthcheck, split-tunnel, парсеры, IPTV, AI, Vault-источники | `docs/03_SOURCES_AND_PARSERS.md`, `backend/config/sources.manifest.json` |
| Экраны, плеер, профили Kids/Vault, локализация, доступность                                 | `docs/04_UI_UX_AND_PROFILES.md`                                          |
| Этапы M0–M6 и критерии готовности                                                           | `docs/05_ROADMAP_TASKS.md`, `PROGRESS.md`                                |
| Стартовый промпт для новой сессии                                                           | `docs/06_START_PROMPT.md`                                                |
| Агентская обвязка и её происхождение                                                        | `docs/07_AGENT_TOOLING.md`                                               |
| Накопленные факты/решения                                                                   | `docs/AGENTS-MEMORY.md`                                                  |
| API-контракт (источник истины)                                                              | `backend/api/openapi.yaml`                                               |
| Сервисный контур                                                                            | `docker-compose.yml`, `.env.example`                                     |
| Правила для AI-агентов                                                                      | `AGENTS.md`                                                              |

## Ключевые термины

- **Hub (Go Aggregator & API Gateway)** — единая точка входа для клиента: `/api/v1/*`.
- **Манифест** — `backend/config/sources.manifest.json`: все провайдеры, индексаторы, балансеры, плейлисты, EPG, Vault.
- **Resolve** — `POST /api/v1/streams/resolve`: параллельный (errgroup, 4.5 с) поиск и ранжирование потоков.
- **StreamOption** — вариант потока (`torrent`, `hls`, `mp4`, `iptv`, `acestream`), качество, озвучка, субтитры, сиды,
  `health_score`.
- **TorrServer RAM-профили** — `tv` (64–128 МБ), `mobile` (96–128 МБ), `desktop` (512 МБ).
- **Failover** — торрент (Prowlarr/JacRed → TorrServer) → HTTP/HLS-балансеры (Kodik, Rezka, Collaps, Alloha).
- **Split-tunnel** — прокси (`PARSER_PROXY_URL`) только для парсинга/метаданных; видеопотоки и локальные сервисы —
  напрямую.
- **Kids** — профиль с white-list рейтингов (`0+`, `6+`, `G`, `PG`, `TV-Y`, `TV-Y7`, `TV-G`), выход по PIN/биометрии.
- **Vault 18+** — скрытый изолированный контур: RAM-only кэш, отдельная БД, `X-Vault-Token`, источники `pornolab`,
  `sukebei_nyaa` + tube-адаптеры.
- **LWW** — Last-Write-Wins, стратегия разрешения конфликтов синхронизации Drift ↔ PocketBase.

## Инварианты (нарушать нельзя)

1. **Ноль Python** во всех сервисах, парсерах, утилитах. Guard/verify — Rust CLI (`tools/oc-guard`) + тонкие JS-лаунчеры.
2. **Backend — Go 1.23+** (на машине 1.27.5), без CGO (ModernC SQLite), горутины/`errgroup`.
3. **Декларативность источников** — никаких захардкоженных адресов/ключей; всё в манифесте/env.
4. **Каскадный failover**: торрент → HTTP/HLS; `seeders < 5` → fallback на балансеры; circuit breaker (3 ошибки →
   cooldown 30 мин).
5. **Split-tunnel**: прокси только для парсеров; потоки — напрямую.
6. **Изоляция Kids/Vault** на уровне БД и API, а не только UI.
7. **Контракт API** — `backend/api/openapi.yaml`; сначала контракт, потом код и тесты.
8. **Никаких заглушек** (`TODO`, `panic("implement")`, `UnimplementedError`, моки в критических путях).
9. **Русский язык** всех интерфейсных строк.
10. **Секреты** — только через env; не логировать токены и `X-Vault-Token`.

## Принятые решения и открытые вопросы

- Go Hub — в `backend/` (Q2; так собирает `docker-compose.yml`), клиент — в `apps/client/`.
- `sources.manifest.json` → `backend/config/`, `openapi.yaml` → `backend/api/`.
- Q1: healthcheck 120 с (ТЗ) vs 15 мин (манифест) — берём значение манифеста.
- Q3: tube-адаптеры описаны в `adult_vault_sources.tube_adapters` (закрыт в M3).
- Q4: ✅ закрыт 2026-12-29 — реальные AI-фиды (Curious Refuge, AISTLabs, курируемый JSON) и `iptv_backup_general`;
  защитная обработка `REPLACE_WITH_*` сохранена.
- Q5: веса `Resolution_Weight` — предложение в `docs/03_SOURCES_AND_PARSERS.md` §2.
- Q6: роутер (Gin/Fiber) и state-management клиента — решить на M0/M4 и записать в память.

## С чего начинать любую задачу

1. Прочитай `AGENTS.md`, `PROGRESS.md`, `docs/AGENTS-MEMORY.md`.
2. Определи этап/домен: `project_route` (или `/route`) → профильные навыки (`omnicinema-*`).
3. Проверь, что уже реализовано в коде (не доверяй только документации).
4. После работы — проверки (`project.verify` / `/verify`), обновление `PROGRESS.md` при закрытии пунктов этапа, запись
   0–3 фактов через `project_learn`.
