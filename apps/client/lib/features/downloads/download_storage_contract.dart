/// File-system abstraction for the offline download manager so the same logic
/// runs on Mobile/Desktop (real files) and compiles on Web (honest unsupported).
abstract class DownloadStorage {
  bool get supported;
  bool get allowsCustomDirectory;

  Future<String> defaultDirectory(String profileType);
  Future<bool> fileExists(String path);
  Future<int> fileLength(String path);
  Future<void> deleteFile(String path);
  Future<void> rename(String from, String to);
  Future<void> createDirectory(String dirPath);
  Future<DownloadSink> openWrite(String path, {bool append = false});
}

abstract class DownloadSink {
  void add(List<int> chunk);
  Future<void> close();
  Future<void> abort();
}
