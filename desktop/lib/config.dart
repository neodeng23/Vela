import 'dart:convert';
import 'dart:io';

import 'app_paths.dart';

enum AppMode { connect, standalone }

/// How the Windows client reaches its backend.
///
/// - [AppMode.connect]: talk to the Mac backend at [baseUrl].
/// - [AppMode.standalone]: spawn the bundled `vela-server.exe` on
///   `127.0.0.1:7788` with data under `<exe dir>\vela-data`.
class AppConfig {
  const AppConfig({required this.mode, required this.baseUrl});

  final AppMode mode;
  final String baseUrl;

  static const standaloneBase = 'http://127.0.0.1:7788';

  bool get isStandalone => mode == AppMode.standalone;

  String get effectiveBase => isStandalone ? standaloneBase : baseUrl;

  static String normalizeUrl(String raw) {
    var s = raw.trim();
    if (s.isEmpty) return s;
    if (!s.startsWith('http://') && !s.startsWith('https://')) {
      s = 'http://$s';
    }
    return s.replaceAll(RegExp(r'/+$'), '');
  }
}

/// Persists the mode + backend URL in `<exe dir>\vela-data\desktop.json` (never in
/// AppData / C:).
class ConfigStore {
  static File _file() => File(desktopConfigPath());

  static Future<AppConfig?> load() async {
    try {
      final file = _file();
      if (!await file.exists()) return null;
      final doc = jsonDecode(await file.readAsString()) as Map<String, dynamic>;
      final rawMode = doc['mode'];
      if (rawMode == AppMode.standalone.name) {
        return const AppConfig(
          mode: AppMode.standalone,
          baseUrl: AppConfig.standaloneBase,
        );
      }
      if (rawMode != AppMode.connect.name) return null;
      final url = doc['base_url'] as String? ?? '';
      if (url.isEmpty) return null;
      return AppConfig(mode: AppMode.connect, baseUrl: url);
    } catch (_) {
      return null;
    }
  }

  static Future<void> save(AppConfig config) async {
    final file = _file();
    await file.parent.create(recursive: true);
    await file.writeAsString(
      jsonEncode({'mode': config.mode.name, 'base_url': config.baseUrl}),
      flush: true,
    );
  }

  static Future<void> clear() async {
    try {
      final file = _file();
      if (await file.exists()) await file.delete();
    } catch (_) {}
  }
}
