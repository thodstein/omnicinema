import 'package:drift/drift.dart';
import 'package:drift/wasm.dart';

import 'app_database.dart';

/// Opens the persistent IndexedDB/OPFS-backed Drift database in the browser.
///
/// `web/sqlite3.wasm` and `web/drift_worker.js` are shipped with the PWA from
/// the same drift release (2.36.0).
AppDatabase openAppDatabase() {
  return AppDatabase(
    DatabaseConnection.delayed(
      Future(() async {
        final result = await WasmDatabase.open(
          databaseName: 'omnicinema',
          sqlite3Uri: Uri.parse('sqlite3.wasm'),
          driftWorkerUri: Uri.parse('drift_worker.js'),
        );
        return result.resolvedExecutor;
      }),
    ),
  );
}

/// Tests run on the VM (IO opener); this fallback is only for completeness.
AppDatabase openMemoryDatabase() {
  return AppDatabase(
    DatabaseConnection.delayed(
      Future(() async {
        final result = await WasmDatabase.open(
          databaseName: 'omnicinema_memory',
          sqlite3Uri: Uri.parse('sqlite3.wasm'),
          driftWorkerUri: Uri.parse('drift_worker.js'),
        );
        return result.resolvedExecutor;
      }),
    ),
  );
}
