import 'dart:io';

import 'package:flutter/foundation.dart';

import 'app_paths.dart';
import 'json_file_store.dart';

/// Persistent UI state under <exe dir>\vela-data\desktop_state.json.
class DesktopStateStore {
  @visibleForTesting
  static String? debugPathOverride;

  static String get _path =>
      debugPathOverride ??
      '${toolDataDir()}${Platform.pathSeparator}desktop_state.json';

  static JsonFileStore get _store => JsonFileStore(_path);

  static Future<Map<String, dynamic>> read() async {
    try {
      return await _store.read();
    } catch (_) {
      return {};
    }
  }

  static Future<void> patch(Map<String, dynamic> values) async {
    try {
      await _store.patch(values);
    } catch (_) {
      /* best-effort */
    }
  }
}
