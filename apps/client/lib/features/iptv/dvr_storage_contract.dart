/// File-system boundary of the IPTV DVR recorder so the same logic runs on
/// Android/Desktop (real files) and compiles on Web (honest unsupported).
abstract class DvrStorage {
  bool get supported;

  /// Directory where recordings and their JSON sidecars are stored.
  Future<String> defaultDirectory();

  Future<void> createDirectory(String path);
  Future<DvrSink> openWrite(String path);
  Future<bool> exists(String path);
  Future<String?> readText(String path);
  Future<void> writeText(String path, String data);
  Future<void> deleteFile(String path);

  /// Lists regular files directly inside [dirPath] (empty when missing).
  Future<List<String>> listFiles(String dirPath);
}

/// Append-only byte sink of one recording file.
abstract class DvrSink {
  void add(List<int> chunk);
  Future<void> close();
  Future<void> abort();
}
