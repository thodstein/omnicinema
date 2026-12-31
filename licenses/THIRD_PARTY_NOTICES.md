# Сторонние компоненты OmniCinema

OmniCinema поставляет некоторые вспомогательные сервисы в виде отдельных неизменённых исполняемых файлов, которые
запускаются приложением как самостоятельные процессы на локальном интерфейсе `127.0.0.1`.

## TorrServer (MatriX.153)

- Назначение: RAM-стриминг BitTorrent-потоков для встроенного Go Hub (без записи торрентов на диск).
- Лицензия: GNU General Public License v3.0 (GPL-3.0). Полный текст — [`TorrServer-GPL-3.0.txt`](TorrServer-GPL-3.0.txt).
- Исходный код: <https://github.com/YouROK/TorrServer> (тег `MatriX.153`).
- Поставляемые бинарники (без изменений):
  - Windows x64: `TorrServer-windows-amd64.exe` (рядом с `omnicinema-hub.exe`);
  - Android: `TorrServer-android-arm64`, `TorrServer-android-arm7`, `TorrServer-android-amd64` в APK как
    `libtorrserver.so` для соответствующей ABI.
- Бинарники распространяются как отдельные процессы и не связаны с кодом OmniCinema единым исполняемым модулем;
  исходники TorrServer доступны по ссылке выше.

## PocketBase (v0.40.6)

- Назначение: лёгкие аккаунты и синхронизация библиотеки/настроек (коллекции `users` и `omnicinema_sync`).
- Лицензия: MIT. Полный текст — [`PocketBase-MIT.txt`](PocketBase-MIT.txt).
- Исходный код: <https://github.com/pocketbase/pocketbase> (тег `v0.40.6`).
- Поставляемый бинарник (без изменений): `pocketbase.exe` (Windows x64, рядом с `omnicinema-hub.exe`).
- Запускается отдельным процессом на `http://127.0.0.1:8095`; миграция `omnicinema_sync` лежит в `pb_migrations/`
  и применяется при первом старте.
