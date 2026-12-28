import 'download_storage_contract.dart';

DownloadStorage createDefaultDownloadStorage() => WebDownloadStorage();

/// Browsers do not expose a persistent app sandbox directory to Dart, so
/// offline downloads are disabled on Web with an honest message.
class WebDownloadStorage implements DownloadStorage {
  @override
  bool get supported => false;

  @override
  bool get allowsCustomDirectory => false;

  @override
  Future<String> defaultDirectory(String profileType) async =>
      throw UnsupportedError('Загрузки недоступны в браузере');

  @override
  Future<bool> fileExists(String path) async => false;

  @override
  Future<int> fileLength(String path) async => 0;

  @override
  Future<void> deleteFile(String path) async {}

  @override
  Future<void> rename(String from, String to) async {}

  @override
  Future<void> createDirectory(String dirPath) async {}

  @override
  Future<DownloadSink> openWrite(String path, {bool append = false}) async =>
      throw UnsupportedError('Загрузки недоступны в браузере');
}
