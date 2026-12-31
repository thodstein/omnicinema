import 'dart:io';

import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'dvr_storage_contract.dart';

DvrStorage createDefaultDvrStorage() => IoDvrStorage();

/// IO implementation: recordings live in `<app support>/recordings`.
class IoDvrStorage implements DvrStorage {
  @override
  bool get supported => true;

  @override
  Future<String> defaultDirectory() async {
    final support = await getApplicationSupportDirectory();
    return p.join(support.path, 'recordings');
  }

  @override
  Future<void> createDirectory(String path) async {
    await Directory(path).create(recursive: true);
  }

  @override
  Future<DvrSink> openWrite(String path) async {
    final parent = Directory(p.dirname(path));
    if (!await parent.exists()) {
      await parent.create(recursive: true);
    }
    final sink = File(path).openWrite(mode: FileMode.write);
    return _FileDvrSink(sink);
  }

  @override
  Future<bool> exists(String path) => File(path).exists();

  @override
  Future<String?> readText(String path) async {
    final file = File(path);
    if (!await file.exists()) return null;
    return file.readAsString();
  }

  @override
  Future<void> writeText(String path, String data) async {
    final parent = Directory(p.dirname(path));
    if (!await parent.exists()) {
      await parent.create(recursive: true);
    }
    await File(path).writeAsString(data, flush: true);
  }

  @override
  Future<void> deleteFile(String path) async {
    final file = File(path);
    if (!await file.exists()) return;
    try {
      await file.delete();
    } on FileSystemException {
      // Best-effort cleanup: a locked file disappears on the next attempt.
    }
  }

  @override
  Future<List<String>> listFiles(String dirPath) async {
    final dir = Directory(dirPath);
    if (!await dir.exists()) return const <String>[];
    final out = <String>[];
    await for (final entity in dir.list(followLinks: false)) {
      if (entity is File) out.add(entity.path);
    }
    return out;
  }
}

class _FileDvrSink implements DvrSink {
  _FileDvrSink(this._sink);

  final IOSink _sink;
  bool _closed = false;

  @override
  void add(List<int> chunk) {
    if (_closed) return;
    _sink.add(chunk);
  }

  @override
  Future<void> close() async {
    if (_closed) return;
    _closed = true;
    await _sink.flush();
    await _sink.close();
  }

  @override
  Future<void> abort() async {
    if (_closed) return;
    _closed = true;
    try {
      await _sink.close();
    } catch (_) {
      // Aborting a broken sink is best-effort.
    }
  }
}
