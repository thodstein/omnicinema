# PocketBase для аккаунтов и синхронизации OmniCinema

PocketBase уже есть в `docker-compose.yml` (сервис `pocketbase`, хост-порт `8095` → контейнер `8090`).

## Автоматическая настройка (идемпотентно)

```powershell
# сервер PocketBase уже запущен (например: pocketbase serve --http=127.0.0.1:8095 --dir <pb_data>)
$env:POCKETBASE_ADMIN_EMAIL = "admin@omnicinema.local"
$env:POCKETBASE_ADMIN_PASSWORD = "<пароль суперпользователя>"
node deploy/pocketbase/provision.mjs
```

Скрипт выставляет правила встроенной коллекции `users` (публичная регистрация, чтение/изменение — только владелец) и
создаёт коллекцию `omnicinema_sync` (`user` → relation на `users` с cascade delete, `state` text, `updated_at` number;
API-rules `user = @request.auth.id`). Скрипт не хранит секретов; для локального запуска без env можно указать
`POCKETBASE_ADMIN_FILE` — файл из двух строк (email, пароль).

**Локальный provisioning выполнен на машине разработки (2026-12-27):** PocketBase v0.40.6 запущен на
`http://127.0.0.1:8095`, данные — `C:\Users\thods\.config\omnicinema\pocketbase\pb_data`, учётные данные
суперпользователя — `C:\Users\thods\.config\omnicinema\pocketbase-admin.txt` (вне репозитория; сменить пароль можно в
админке `http://127.0.0.1:8095/_/`). Коллекция `omnicinema_sync` создана и проверена e2e: регистрация, вход, push/pull
состояния, изоляция записей между пользователями, каскадное удаление.

## Ручная настройка в админке PocketBase (`http://localhost:8095/_/`)

1. Встроенная коллекция **`users`** (тип Auth) — используется как есть; при необходимости включите
   `emailVisibility`, подтверждение email можно не включать (лёгкая авторизация email+пароль).
2. Создайте коллекцию **`omnicinema_sync`** (тип Base) с полями:
   - `user` — Relation → `users`, обязательное, одно значение, cascade delete;
   - `state` — Text (большой текст), обязательное: JSON состояния библиотеки (`progress`, `favorites`,
     `watchlist`, `settings`, `setting_times`);
   - `updated_at` — Number (целое), обязательное: миллисекунды последнего изменения.
3. API-rules коллекции `omnicinema_sync`: `list/view/create/update/delete` — только владелец записи:
   `user = @request.auth.id`.
4. В приложении: «Настройки → Аккаунт и синхронизация» → email/пароль → «Регистрация» или «Войти» →
   «Синхронизировать». Адрес сервера по умолчанию — `http://127.0.0.1:8095`
   (переопределяется `--dart-define=OMNI_POCKETBASE_URL=http://192.168.x.x:8095`; для Android-эмулятора — `http://10.0.2.2:8095`).

## Как устроена синхронизация

- Локальные изменения (прогресс/таймкоды, избранное, «что посмотреть», настройки) сразу сохраняются на устройстве.
- «Синхронизировать»: GET последней записи пользователя → LWW-слияние по каждому элементу/настройке
  (удаление — tombstone с более новым временем) → POST объединённого состояния.
- Данные Vault 18+ не входят в `SyncSnapshot` и не синхронизируются; Kids-профиль использует те же правила
  локальных настроек, но контент по-прежнему фильтруется white-list'ом на Hub и клиенте.
