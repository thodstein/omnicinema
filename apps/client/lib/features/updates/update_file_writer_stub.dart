import 'dart:async';

import 'update_file_writer_base.dart';

/// Web builds never stream the update into a local file: the installer opens
/// the download link in a browser tab instead.
Future<UpdateFileWriteResult> writeUpdateStreamToFile({
  required String path,
  required Stream<List<int>> stream,
  required Duration idleTimeout,
  int? totalHint,
  void Function(int received, int? total)? onProgress,
}) async {
  throw UnsupportedError(
    'Потоковая запись обновления в файл недоступна на web.',
  );
}

/// Renames a verified `.part` file into its final location.
Future<void> promoteUpdateFile(String partPath, String targetPath) async {
  throw UnsupportedError(
    'Потоковая запись обновления в файл недоступна на web.',
  );
}

/// Best-effort removal of an unfinished download on web is a no-op.
Future<void> deleteUpdateFileIfExists(String path) async {}
