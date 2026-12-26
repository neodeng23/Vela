import 'dart:convert';
import 'dart:io';

import 'app_paths.dart';

/// Persistent UI state under <exe dir>\vela-data\desktop_state.json.
class DesktopStateStore {
  static String get _path =>
      '${toolDataDir()}${Platform.pathSeparator}desktop_state.json';

  static Future<Map<String, dynamic>> read() async {
    try {
      final f = File(_path);
      if (!await f.exists()) return {};
      final doc = jsonDecode(await f.readAsString());
      return doc is Map ? Map<String, dynamic>.from(doc) : {};
    } catch (_) {
      return {};
    }
  }

  static Future<void> patch(Map<String, dynamic> values) async {
    try {
      final data = await read();
      data.addAll(values);
      final f = File(_path);
      await f.parent.create(recursive: true);
      await f.writeAsString(jsonEncode(data), flush: true);
    } catch (_) {
      /* best-effort */
    }
  }
}
