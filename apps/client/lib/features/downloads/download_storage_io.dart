import 'dart:io';

import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'download_storage_contract.dart';

DownloadStorage createDefaultDownloadStorage() => IoDownloadStorage();

class IoDownloadStorage implements DownloadStorage {
  @override
  bool get supported => true;

  @override
  bool get allowsCustomDirectory =>
      Platform.isWindows || Platform.isLinux || Platform.isMacOS;

  @override
  Future<String> defaultDirectory(String profileType) async {
    Directory? dir;
    if (allowsCustomDirectory) {
      dir = await getDownloadsDirectory();
    }
    dir ??= await getApplicationDocumentsDirectory();
    final target = Directory(
      allowsCustomDirectory
          ? p.join(dir.path, 'OmniCinema')
          : p.join(dir.path, 'downloads'),
    );
    await target.create(recursive: true);
    return target.path;
  }

  @override
  Future<bool> fileExists(String path) => File(path).exists();

  @override
  Future<int> fileLength(String path) async {
    final file = File(path);
    if (!await file.exists()) return 0;
    return file.length();
  }

  @override
  Future<void> deleteFile(String path) async {
    final file = File(path);
    if (await file.exists()) {
      await file.delete();
    }
  }

  @override
  Future<void> rename(String from, String to) async {
    final target = File(to);
    if (await target.exists()) {
      await target.delete();
    }
    await File(from).rename(to);
  }

  @override
  Future<void> createDirectory(String dirPath) async {
    await Directory(dirPath).create(recursive: true);
  }

  @override
  Future<DownloadSink> openWrite(String path, {bool append = false}) async {
    final dir = Directory(p.dirname(path));
    if (!await dir.exists()) {
      await dir.create(recursive: true);
    }
    final sink = File(path)
        .openWrite(mode: append ? FileMode.append : FileMode.write);
    return _IoSink(sink);
  }
}

class _IoSink implements DownloadSink {
  _IoSink(this._sink);

  final IOSink _sink;

  @override
  void add(List<int> chunk) => _sink.add(chunk);

  @override
  Future<void> close() async {
    await _sink.flush();
    await _sink.close();
  }

  @override
  Future<void> abort() async {
    try {
      await _sink.close();
    } catch (_) {}
  }
}
