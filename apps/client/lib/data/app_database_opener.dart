import 'app_database.dart';
import 'app_database_opener_io.dart'
    if (dart.library.js_interop) 'app_database_opener_web.dart'
    as impl;

/// Opens the persistent local Drift database for the current platform
/// (SQLite file on Mobile/Desktop, IndexedDB/OPFS via sqlite3.wasm on Web).
AppDatabase openAppDatabase() => impl.openAppDatabase();

/// In-memory database for tests and ephemeral features.
AppDatabase openMemoryDatabase() => impl.openMemoryDatabase();
