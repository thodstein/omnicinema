import 'dart:async';
import 'dart:io';

import 'package:crypto/crypto.dart';

import 'update_file_writer_base.dart';

class _DigestCapture implements Sink<Digest> {
  Digest? _value;

  Digest get value {
    final digest = _value;
    if (digest == null) {
      throw StateError('Контрольная сумма SHA-256 не была вычислена.');
    }
    return digest;
  }

  @override
  void add(Digest data) {
    _value = data;
  }

  @override
  void close() {}
}

/// Streams [stream] into [path] chunk by chunk while computing SHA-256 and the
/// received size. The file is written incrementally so large APKs never sit in
/// memory. On any error the partially written file is removed and the original
/// exception is rethrown.
Future<UpdateFileWriteResult> writeUpdateStreamToFile({
  required String path,
  required Stream<List<int>> stream,
  required Duration idleTimeout,
  int? totalHint,
  void Function(int received, int? total)? onProgress,
}) async {
  final file = File(path);
  await file.parent.create(recursive: true);
  final digestCapture = _DigestCapture();
  final hashSink = sha256.startChunkedConversion(digestCapture);
  final sink = file.openWrite();
  var received = 0;
  var sinkClosed = false;
  try {
    await for (final chunk in stream.timeout(idleTimeout)) {
      if (chunk.isEmpty) continue;
      hashSink.add(chunk);
      received += chunk.length;
      sink.add(chunk);
      await sink.flush();
      onProgress?.call(received, totalHint);
    }
    hashSink.close();
    await sink.flush();
    await sink.close();
    sinkClosed = true;
    return (size: received, sha256: digestCapture.value.toString());
  } catch (_) {
    try {
      hashSink.close();
    } catch (_) {
      // Hashing is discarded together with the partial file.
    }
    if (!sinkClosed) {
      try {
        await sink.close();
      } catch (_) {
        // The sink may already be broken by the failing write.
      }
    }
    try {
      if (await file.exists()) {
        await file.delete();
      }
    } catch (_) {
      // Best-effort cleanup; the next attempt truncates the file anyway.
    }
    rethrow;
  }
}

/// Replaces [targetPath] with the verified [partPath] (atomic-ish rename).
Future<void> promoteUpdateFile(String partPath, String targetPath) async {
  final target = File(targetPath);
  if (await target.exists()) {
    await target.delete();
  }
  await File(partPath).rename(targetPath);
}

/// Deletes [path] when it exists, ignoring filesystem cleanup errors.
Future<void> deleteUpdateFileIfExists(String path) async {
  final file = File(path);
  try {
    if (await file.exists()) {
      await file.delete();
    }
  } on FileSystemException {
    // A leftover .part file is harmless: the next download truncates it.
  }
}
