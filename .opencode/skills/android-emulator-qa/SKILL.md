---
name: "Android emulator smoke QA"
description: "Smoke-проверка release-APK OmniCinema на headless-эмуляторе lansync36: флаги запуска (host GPU, без Vulkan), установка, ожидание первого кадра встроенного Hub, скриншоты/UI-дамп, известные падения qemu"
---

# Smoke-проверка Android APK на эмуляторе (headless, Windows)

Когда: нужно проверить установку/запуск release-APK OmniCinema со встроенным Hub+TorrServer на машине без
физического arm64-устройства. Окружение: AVD `lansync36` (x86_64, Android 16 / API 36). Физическая приставка
`2FK0224C04004938` — Android 9 (API 28 < minSdk 29), для установки APK не подходит. Все `adb`-команды — с
явным `-s emulator-5554` (в списке устройств бывает несколько).

## Подготовка

- APK: universal `apps/client/dist/OmniCinema-<ver>-android-universal.apk` (~286 МБ) должен содержать
  `libomnicinema_hub.so` и `libtorrserver.so`: сайдкары TorrServer кладутся в
  `apps/client/android/app/src/main/jniLibs/<abi>/` вручную (см. `docs/AGENTS-MEMORY.md`, раздел `ci`; CI
  скачивает их из GitHub Release с проверкой SHA-256).
- Место на C:: при `-no-snapshot` не нужен
  `%USERPROFILE%\.android\avd\lansync36.avd\snapshots\default_boot\ram.img` (~2.5 ГБ) — удалить, если диск
  забит.

## Запуск и установка

1. Запустить эмулятор detached, чтобы он пережил перезапуск shell-сессии (`Win32_Process.Create`):
   `cmd /c "<sdk>\emulator\emulator.exe" -avd lansync36 -no-window -no-snapshot -no-audio -no-boot-anim -gpu host
-feature -Vulkan -memory 1536 -cores 2 > emu.log 2>&1`.
   Только `-gpu host` + `-feature -Vulkan`: режимы `swiftshader_indirect`/`swiftshader`/`swangle` роняют
   `qemu-system-x86_64-headless` (0xc0000005 в unknown module) при рендере первого кадра Flutter.
2. Дождаться `adb -s emulator-5554 shell getprop sys.boot_completed` = `1` (~50–65 с).
3. `adb -s emulator-5554 install -r apps/client/dist/OmniCinema-<ver>-android-universal.apk` (~25 с).
4. `adb -s emulator-5554 shell am start -n com.thodstein.omnicinema/.MainActivity` (без `-W` — может зависнуть).
   Первый кадр наступает через ~90–105 с: приложение поднимает `libtorrserver.so` и
   `libomnicinema_hub.so`, до этого висит splash с иконкой-хлопушкой. Прогресс:
   `adb -s emulator-5554 shell "ps -A | grep -E 'omnicinema|torrserver|pocketbase'"`.
5. Диалог «System UI isn't responding» — сбой медленного эмулятора, не приложения: нажать «Wait»
   (`adb -s emulator-5554 shell input tap 324 1300` на 1080×2400).

## Снятие доказательств

- Скриншот: `adb -s emulator-5554 shell screencap -p /sdcard/x.png`, затем
  `adb -s emulator-5554 pull /sdcard/x.png <host>`. Не использовать PowerShell
  `adb exec-out screencap -p > file` — PS 5.1 портит бинарник (0 байт).
- Тексты/координаты: `adb -s emulator-5554 shell uiautomator dump /sdcard/ui.xml` + `adb pull`; разбирать
  `text="..."` и `content-desc="..."`. Нижняя панель 5 вкладок на 1080×2400: y≈2185,
  x≈108/324/540/756/972 (Главная/Поиск/Библиотека/IPTV/Настройки).
- Что проверить: Главная (Aurora, «В каталоге: N тайтлов · M витрин»), «Подробнее» → `MediaDetailScreen`,
  Поиск (`adb shell input text matrix`), Настройки (версия/сборка), IPTV (список каналов грузится долго).

## Завершение

- `adb -s emulator-5554 emu kill`; убедиться, что процессы `qemu*`/`netsim*` завершились.
