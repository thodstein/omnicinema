import 'dvr_storage_contract.dart';

DvrStorage createDefaultDvrStorage() => const WebDvrStorage();

/// Browsers do not expose a persistent app sandbox file system to Dart, so
/// DVR recording is disabled on Web with an honest Russian message.
class WebDvrStorage implements DvrStorage {
  const WebDvrStorage();

  static const String unsupportedMessage =
      'Запись эфира доступна на Android и Desktop';

  @override
  bool get supported => false;

  @override
  Future<String> defaultDirectory() async =>
      throw UnsupportedError(unsupportedMessage);

  @override
  Future<void> createDirectory(String path) async {}

  @override
  Future<DvrSink> openWrite(String path) async =>
      throw UnsupportedError(unsupportedMessage);

  @override
  Future<bool> exists(String path) async => false;

  @override
  Future<String?> readText(String path) async => null;

  @override
  Future<void> writeText(String path, String data) async {}

  @override
  Future<void> deleteFile(String path) async {}

  @override
  Future<List<String>> listFiles(String dirPath) async => const <String>[];
}
