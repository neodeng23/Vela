import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path/path.dart' as p;

/// Single persistence channel for JSON object files.
///
/// - One shared instance (in-memory state + write queue) per absolute path.
/// - Concurrent callers share one disk-load Future.
/// - Corrupt files are renamed to `.corrupt.<yyyyMMddHHmmss>` instead of being
///   overwritten with `{}`.
/// - Writes are serialized on an internal FIFO queue and committed by atomic
///   temp-file rename (never delete-then-rename).
class JsonFileStore {
  factory JsonFileStore(String path) {
    final normalized = p.normalize(p.absolute(path));
    final key = Platform.isWindows ? normalized.toLowerCase() : normalized;
    return _instances.putIfAbsent(key, () => JsonFileStore._(File(normalized)));
  }

  JsonFileStore._(this._file);

  static final Map<String, JsonFileStore> _instances =
      <String, JsonFileStore>{};

  final File _file;
  Map<String, dynamic>? _data;
  Future<void>? _loading;
  Future<void> _tail = Future<void>.value();

  @visibleForTesting
  static void debugResetInstancesForTesting() {
    _instances.clear();
  }

  static Future<void> flushAll() async {
    final stores = List<JsonFileStore>.of(_instances.values);
    await Future.wait(stores.map((s) => s.flush()));
  }

  Future<void> _ensureLoaded() => _loading ??= _loadFromDisk();

  Future<void> _loadFromDisk() async {
    String content;
    try {
      if (!await _file.exists()) {
        _data = <String, dynamic>{};
        return;
      }
      content = await _file.readAsString();
    } catch (e) {
      debugPrint('[JsonFileStore] Failed to read ${_file.path}: $e');
      _data ??= <String, dynamic>{};
      return;
    }

    if (content.trim().isEmpty) {
      _data = <String, dynamic>{};
      return;
    }

    Object? decoded;
    try {
      decoded = jsonDecode(content);
    } catch (e) {
      await _quarantineCorrupt(e);
      return;
    }
    if (decoded is! Map) {
      await _quarantineCorrupt('Top-level JSON value is not an object');
      return;
    }
    _data = decoded.map<String, dynamic>((k, v) => MapEntry('$k', v));
  }

  Future<void> _quarantineCorrupt(Object error) async {
    debugPrint('[JsonFileStore] Corrupt JSON in ${_file.path}: $error');
    _data ??= <String, dynamic>{};
    try {
      if (!await _file.exists()) return;
      final now = DateTime.now();
      String two(int v) => v.toString().padLeft(2, '0');
      final stamp =
          '${now.year.toString().padLeft(4, '0')}'
          '${two(now.month)}${two(now.day)}'
          '${two(now.hour)}${two(now.minute)}${two(now.second)}';
      var backupPath = '${_file.path}.corrupt.$stamp';
      if (await File(backupPath).exists()) {
        backupPath =
            '$backupPath.${now.millisecond.toString().padLeft(3, '0')}';
      }
      await _file.rename(backupPath);
    } catch (e) {
      debugPrint('[JsonFileStore] Failed to quarantine ${_file.path}: $e');
    }
  }

  Future<Map<String, dynamic>> read() async {
    await _ensureLoaded();
    return Map<String, dynamic>.from(_data!);
  }

  Future<void> patch(Map<String, dynamic> values) async {
    await _ensureLoaded();
    _data!.addAll(values);
    final snapshot = Map<String, dynamic>.from(_data!);
    await _enqueueWrite(snapshot);
  }

  Future<void> replace(Map<String, dynamic> values) async {
    await _ensureLoaded();
    _data = Map<String, dynamic>.from(values);
    final snapshot = Map<String, dynamic>.from(_data!);
    await _enqueueWrite(snapshot);
  }

  Future<void> clear() async {
    await _ensureLoaded();
    _data = <String, dynamic>{};
    await _enqueue(() async {
      if (await _file.exists()) await _file.delete();
      final tmp = File('${_file.path}.tmp');
      if (await tmp.exists()) await tmp.delete();
    });
  }

  Future<void> flush() async {
    await _ensureLoaded();
    await _tail;
  }

  Future<void> _enqueueWrite(Map<String, dynamic> snapshot) =>
      _enqueue(() => _writeAtomic(snapshot));

  Future<void> _enqueue(Future<void> Function() action) {
    final c = Completer<void>();
    _tail = _tail.then((_) async {
      try {
        await action();
        c.complete();
      } catch (e, st) {
        c.completeError(e, st);
      }
    });
    return c.future;
  }

  Future<void> _writeAtomic(Map<String, dynamic> snapshot) async {
    await _file.parent.create(recursive: true);
    final tmp = File('${_file.path}.tmp');
    await tmp.writeAsString(jsonEncode(snapshot), flush: true);
    for (var attempt = 0; ; attempt++) {
      try {
        await tmp.rename(_file.path);
        return;
      } on FileSystemException {
        if (attempt >= 4) rethrow;
        await Future<void>.delayed(const Duration(milliseconds: 15));
      }
    }
  }
}
