import 'dart:io';

import 'package:drift/drift.dart';
import 'package:drift/native.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'app_database.dart';

/// Opens the on-device SQLite database (Drift + bundled sqlite3).
AppDatabase openAppDatabase() {
  return AppDatabase(_openConnection());
}

LazyDatabase _openConnection() {
  return LazyDatabase(() async {
    final dir = await getApplicationSupportDirectory();
    await dir.create(recursive: true);
    final file = File(p.join(dir.path, 'omnicinema.sqlite'));
    return NativeDatabase.createInBackground(file);
  });
}

/// In-memory database for tests and ephemeral features.
AppDatabase openMemoryDatabase() => AppDatabase(NativeDatabase.memory());
