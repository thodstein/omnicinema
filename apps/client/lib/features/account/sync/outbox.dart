import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

/// One queued local synchronization change waiting for delivery to PocketBase.
class SyncOutboxEntry {
  const SyncOutboxEntry({
    required this.id,
    required this.kind,
    required this.updatedAt,
    required this.payload,
  });

  /// Stable entry identifier (e.g. `state` for the sync snapshot).
  final String id;

  /// Entry kind/type (e.g. `snapshot`); together with [id] forms the dedupe
  /// key.
  final String kind;

  /// Write time in milliseconds since epoch (LWW ordering).
  final int updatedAt;

  /// JSON-serializable payload delivered to the server.
  final Map<String, dynamic> payload;

  Map<String, dynamic> toJson() => {
    'id': id,
    'kind': kind,
    'updated_at': updatedAt,
    'payload': payload,
  };

  static SyncOutboxEntry? fromJson(Object? raw) {
    if (raw is! Map) return null;
    final id = raw['id']?.toString() ?? '';
    final kind = raw['kind']?.toString() ?? '';
    final updated = raw['updated_at'];
    final payload = raw['payload'];
    if (id.isEmpty || kind.isEmpty || updated is! num || payload is! Map) {
      return null;
    }
    return SyncOutboxEntry(
      id: id,
      kind: kind,
      updatedAt: updated.toInt(),
      payload: Map<String, dynamic>.from(payload),
    );
  }
}

/// Persistent offline outbox for realtime sync pushes.
///
/// Entries are deduplicated by `kind`/`id` keeping the latest `updated_at`,
/// bounded to [maxEntries] (oldest evicted first), persisted in
/// [SharedPreferences] under [storageKey] and drained in LWW order with
/// single-flight semantics.
class SyncOutbox {
  SyncOutbox({required this.preferences, this.maxEntries = defaultMaxEntries}) {
    if (maxEntries <= 0) {
      throw ArgumentError.value(maxEntries, 'maxEntries', 'должно быть > 0');
    }
  }

  static const int defaultMaxEntries = 500;
  static const String storageKey = 'sync.outbox.v1';

  final SharedPreferences preferences;
  final int maxEntries;

  final List<SyncOutboxEntry> _entries = <SyncOutboxEntry>[];
  bool _loaded = false;
  Future<void>? _draining;

  void _ensureLoaded() {
    if (_loaded) return;
    _loaded = true;
    final raw = preferences.getString(storageKey);
    if (raw == null || raw.trim().isEmpty) return;
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! List) return;
      for (final item in decoded) {
        final entry = SyncOutboxEntry.fromJson(item);
        if (entry != null) _entries.add(entry);
      }
      _trim();
    } catch (_) {
      // Corrupt queue: start empty instead of blocking sync forever.
      _entries.clear();
    }
  }

  void _trim() {
    if (_entries.length <= maxEntries) return;
    _entries.sort((a, b) {
      final byTime = a.updatedAt.compareTo(b.updatedAt);
      if (byTime != 0) return byTime;
      final byKind = a.kind.compareTo(b.kind);
      if (byKind != 0) return byKind;
      return a.id.compareTo(b.id);
    });
    _entries.removeRange(0, _entries.length - maxEntries);
  }

  Future<void> _persist() async {
    if (_entries.isEmpty) {
      await preferences.remove(storageKey);
      return;
    }
    final encoded = jsonEncode([for (final entry in _entries) entry.toJson()]);
    await preferences.setString(storageKey, encoded);
  }

  /// Number of queued entries (loads the persisted queue lazily).
  int get length {
    _ensureLoaded();
    return _entries.length;
  }

  bool get isEmpty => length == 0;

  /// Pending entries ordered by `updated_at` ascending (oldest first, so the
  /// latest write is delivered last and wins on the server).
  List<SyncOutboxEntry> get pending {
    _ensureLoaded();
    final sorted = _entries.toList(growable: false)
      ..sort((a, b) {
        final byTime = a.updatedAt.compareTo(b.updatedAt);
        if (byTime != 0) return byTime;
        final byKind = a.kind.compareTo(b.kind);
        if (byKind != 0) return byKind;
        return a.id.compareTo(b.id);
      });
    return List<SyncOutboxEntry>.unmodifiable(sorted);
  }

  /// Enqueues [payload]; an existing entry with the same [kind] and [id] is
  /// replaced only when the new [updatedAt] is not older (LWW).
  Future<void> add({
    required String id,
    required String kind,
    required int updatedAt,
    required Map<String, dynamic> payload,
  }) async {
    _ensureLoaded();
    final entry = SyncOutboxEntry(
      id: id,
      kind: kind,
      updatedAt: updatedAt,
      payload: Map<String, dynamic>.from(payload),
    );
    final index = _entries.indexWhere(
      (item) => item.id == entry.id && item.kind == entry.kind,
    );
    var changed = false;
    if (index >= 0) {
      if (entry.updatedAt >= _entries[index].updatedAt) {
        _entries[index] = entry;
        changed = true;
      }
    } else {
      _entries.add(entry);
      changed = true;
    }
    if (!changed) return;
    _trim();
    await _persist();
  }

  /// Removes all entries with [id] (any kind).
  Future<void> ack(String id) async {
    _ensureLoaded();
    final before = _entries.length;
    _entries.removeWhere((entry) => entry.id == id);
    if (_entries.length != before) await _persist();
  }

  /// Removes a delivered entry only if it was not superseded meanwhile.
  Future<void> _ackDelivered(SyncOutboxEntry delivered) async {
    _ensureLoaded();
    final index = _entries.indexWhere(
      (item) => item.id == delivered.id && item.kind == delivered.kind,
    );
    if (index < 0) return;
    if (_entries[index].updatedAt > delivered.updatedAt) return;
    _entries.removeAt(index);
    await _persist();
  }

  /// Drops every queued entry (used on logout to avoid cross-account leaks).
  Future<void> clear() async {
    _ensureLoaded();
    if (_entries.isEmpty) return;
    _entries.clear();
    await _persist();
  }

  /// Delivers pending entries in LWW order with single-flight semantics.
  ///
  /// Concurrent calls while a drain is active share the in-flight future.
  /// On [send] failure the failed entry and everything after it stay queued
  /// and the error is rethrown.
  Future<void> drain(Future<void> Function(SyncOutboxEntry entry) send) {
    final active = _draining;
    if (active != null) return active;
    late final Future<void> future;
    future = _drain(send).whenComplete(() {
      if (identical(_draining, future)) _draining = null;
    });
    _draining = future;
    return future;
  }

  Future<void> _drain(Future<void> Function(SyncOutboxEntry entry) send) async {
    for (final entry in pending) {
      await send(entry);
      await _ackDelivered(entry);
    }
  }
}
