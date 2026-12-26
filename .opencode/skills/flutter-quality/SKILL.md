---
name: "OmniCinema Flutter quality"
description: "Проверка качества Flutter-клиента OmniCinema: dart format, flutter analyze --no-pub (0 issues), flutter test --no-pub, build_runner после Drift-схемы, widget/D-Pad/Drift-тесты, типовые ловушки окружения"
---

# Проверка качества Flutter-клиента

Проект — `apps/client/` (появляется на M0). Пока `pubspec.yaml` отсутствует, проверки не применимы — так и укажи в
отчёте.

## Окружение

Flutter/Dart лежат в `D:\tools\flutter\bin` и `D:\tools\flutter\bin\cache\dart-sdk\bin`; обёртки — в
`C:\Users\thods\.local\bin`. Проектный плагин `omni-tools.ts` добавляет их в PATH shell-команд; при ручном запуске в
PowerShell:

```powershell
$env:Path = "D:\tools\flutter\bin;D:\tools\flutter\bin\cache\dart-sdk\bin;" + $env:Path
```

## Обязательные проверки

```powershell
cd apps\client
dart format lib test
flutter analyze --no-pub          # 0 issues: errors, warnings и info
flutter test --no-pub
```

- `--no-pub` используйте, когда `flutter pub get` уже выполнялся (не перекачивать зависимости на каждый прогон).
- После изменения Drift-схемы/таблиц/колонок:
  `dart run build_runner build --delete-conflicting-outputs` (поднять `schemaVersion`, добавить миграцию в `onUpgrade`,
  закоммитить сгенерированные `*.g.dart` вместе со схемой; не пересоздавать БД).
- Новые зависимости — только осознанно; после изменения `pubspec.yaml` — `flutter pub get`.

## Как писать тесты

- **Widget-тесты:** детерминированный размер экрана (`tester.view.physicalSize`, `devicePixelRatio = 1.0`, сброс в
  `addTearDown`), `EditableText.debugDeterministicCursor = true`; избегайте бесконечных `pumpAndSettle` при
  `CircularProgressIndicator` — используйте `pump(Duration)`/ожидание условия.
- **Три форм-фактора:** тесты `LayoutDetector`/каркаса для Mobile (узкий экран), Desktop (широкий), TV (leanback/флаг);
  проверка переключения `BottomNavigationBar` ↔ `NavigationRail` ↔ Leanback.
- **D-Pad:** перемещение фокуса стрелками, `OK`/`Enter` — активация, `Back` — закрытие оверлея, восстановление фокуса
  после диалога.
- **Drift:** in-memory БД (`NativeDatabase.memory()`), тесты миграции с предыдущей `schemaVersion`, CRUD истории/закладок/
  таймкодов.
- **Синхронизация:** fake PocketBase/HTTP-клиент, проверка LWW-разрешения конфликтов и того, что Vault-данные не
  синхронизируются.
- **Плеер:** логика переключения источника при деградации и сохранение позиции — через абстракцию без реального
  воспроизведения.
- Временные каталоги — `Directory.systemTemp.createTemp(...)` с удалением в `finally`; никакой реальной сети в тестах.

## Типовые ловушки

| Симптом                                                 | Причина / решение                                                                                               |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| `flutter`/`dart` не найдены                             | Добавь каталоги Flutter/Dart в PATH (см. выше)                                                                  |
| `flutter analyze` шумит на сгенерированных файлах       | Исключи `*.g.dart`/`*.freezed.dart` в `analysis_options.yaml` (analyzer exclude), но не отключай линты для кода |
| Тест висит на `pumpAndSettle`                           | Индикатор загрузки/анимация бесконечны — используй `pump` с длительностью/условие                               |
| Ошибки после правки таблиц Drift                        | Запусти `build_runner build --delete-conflicting-outputs` и проверь `schemaVersion`/миграцию                    |
| Тест зависит от текущего времени/сети                   | Зафиксируй часы/инжектируй зависимости; сеть — только loopback/fake                                             |
| `flutter test` падает на Windows из-за нативных ассетов | Зафиксируй как ограничение окружения; проверь в CI/на Linux-раннере, не скрывай                                 |

## Чек-лист перед завершением

- [ ] `dart format` применён к изменённым файлам.
- [ ] `flutter analyze --no-pub` — 0 issues.
- [ ] `flutter test --no-pub` — зелёный (или честный BLOCKED с причиной, если проект ещё не создан/нет тулчейна).
- [ ] Изменения Drift-схемы сопровождаются миграцией и `build_runner`.
- [ ] Все строки UI — на русском; `print()` в production отсутствует.
- [ ] `node scripts/oc-guard.mjs all` — зелёный.
