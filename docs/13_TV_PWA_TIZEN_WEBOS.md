# 13. PWA-оболочки для Tizen TV и LG webOS, платформенная матрица

Документ фиксирует фактическую платформенную матрицу OmniCinema и порядок установки PWA-пакетов на телевизоры
Samsung Tizen и LG webOS. Пакеты собираются в CI-джобе `web` скриптом `scripts/package_tv_pwa.sh` из одного и того
же Flutter Web/PWA-бандла (`flutter build web --release --no-web-resources-cdn`).

## 1. Платформенная матрица (2026-01-02)

| Платформа                               | Статус                                      | Артефакт CI                                                                | Примечание                                                                 |
| --------------------------------------- | ------------------------------------------- | -------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| Android Mobile (arm64-v8a, armeabi-v7a) | Поддерживается                              | `OmniCinema-android-*.apk`, universal                                      | Встроенные Hub + TorrServer; VPN-движок только arm64-v8a/API 29+           |
| Android TV (Leanback, D-Pad)            | Поддерживается                              | `OmniCinema-android-tv.apk`, TV split `armeabi-v7a`                        | Встроенные Hub + TorrServer, ТВ-эконом                                     |
| Windows x64                             | Поддерживается                              | `OmniCinema-windows-x64.zip`, `OmniCinemaSetup-<version>.exe` (Inno Setup) | Встроенные Hub + TorrServer + PocketBase                                   |
| Linux x64                               | Поддерживается                              | `OmniCinema-linux-x64.tar.gz`                                              | Встроенные Hub (собран Go-сборкой в CI) + TorrServer + PocketBase          |
| Web / PWA (браузер)                     | Поддерживается                              | `OmniCinema-web-pwa.zip`                                                   | Vault только в RAM; локальная БД — Drift WASM                              |
| Samsung Tizen TV                        | PWA-оболочка                                | `OmniCinema-tizen-<version>.wgt`                                           | Требует Developer Mode / подписи Samsung для установки                     |
| LG webOS TV                             | PWA-оболочка                                | `OmniCinema-webos-<version>.ipk`                                           | Требует Developer Mode (`ares-install`) или подписи LG                     |
| macOS / iOS                             | Не поддерживается в CI (решение 2026-01-02) | —                                                                          | Требуются macOS-раннеры и подпись Apple; PRD синхронизирован с реальностью |

## 2. Tizen TV: установка `.wgt`

1. На ТВ включить **Developer Mode** (Apps → Settings → Developer mode → On; перезагрузка).
2. Для установки нужен Tizen Studio CLI (`tizen` / `sdb`).
3. Подключение и установка:
   ```bash
   sdb connect <IP_ТВ>:26101
   tizen install -n OmniCinema-tizen-<version>.wgt -s <device-name>
   ```
   Для подписи release-пакета: `tizen package -t wgt -s <profile> -- OmniCinema-tizen-<version>.wgt` (сертификат
   Samsung, выдаётся в Tizen Certificate Extension).
4. Запуск: приложение **OmniCinema** появится в списке приложений; Hub можно указать внешний (Docker/ПК) или
   локальный в той же сети — встроенный Go Hub в Tizen-оболочку не входит.

## 3. LG webOS: установка `.ipk`

1. На ТВ включить **Developer Mode** (приложение Developer Mode из LG Content Store; аккаунт LG Developer).
2. Установить LG webOS TV CLI (`ares`): `npm install -g @webos-tools/cli`.
3. Подключение и установка:
   ```bash
   ares-setup-device --add omnicinema --info '{"host":"<IP_ТВ>","port":"9922","username":"prisoner"}'
   ares-install -d omnicinema OmniCinema-webos-<version>.ipk
   ares-launch -d omnicinema com.thodstein.omnicinema
   ```
4. Для постоянной установки без Developer Mode пакет подписывается сертификатом LG (`ares-package --sign`).

## 4. Чек-лист QA PWA на ТВ

- [ ] `index.html` открывается с локального адреса/внешнего Hub, пульт D-Pad перемещает фокус (CSS-фокус-ринги).
- [ ] Воспроизведение HLS/MP4 в браузере ТВ-приложения (Chromium Tizen / webOS) — проверить звук/субтитры.
- [ ] Возврат с экрана плеера системной кнопкой Back, поиск с экранной клавиатуры ТВ (`TvKeyboardPanel`).
- [ ] `omnicinema://channel/<id>` deep-link (если поддерживается платформой) и запуск из иконки ТВ.
- [ ] Настройки → Подключение к Hub: внешний адрес в LAN, встроенный Hub недоступен (его нет в PWA-сборке).
- [ ] Vault: каталог и постеры не сохраняются после перезагрузки вкладки (web = RAM-only).

## 5. Важно

- Скрипт `scripts/package_tv_pwa.sh` не подписывает пакеты: `.wgt`/`.ipk` — валидные developer-пакеты для
  установки в dev-режиме. Для продакшн-подписи требуются сертификаты Samsung/LG (внешний ресурс, не входит в CI).
- Встроенный Hub/TorrServer/PocketBase поставляется только с Windows/Linux/Android-сборками; Tizen/webOS используют
  внешний Hub в локальной сети (или VPN до него).
