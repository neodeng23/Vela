import 'package:shared_preferences/shared_preferences.dart';

enum AppMode { connect, standalone }

/// How the Windows client reaches its backend.
///
/// - [AppMode.connect]: talk to the Mac backend at [baseUrl].
/// - [AppMode.standalone]: spawn the bundled `vela-server.exe` on
///   `127.0.0.1:7788` with data under `%APPDATA%\Vela`.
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

/// Persists the mode behind SharedPreferences (`%APPDATA%` on Windows).
class ConfigStore {
  static const _modeKey = 'vela.mode';
  static const _urlKey = 'vela.base_url';

  static Future<AppConfig?> load() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      final rawMode = prefs.getString(_modeKey);
      if (rawMode == null) return null;
      if (rawMode == AppMode.standalone.name) {
        return const AppConfig(
          mode: AppMode.standalone,
          baseUrl: AppConfig.standaloneBase,
        );
      }
      final url = prefs.getString(_urlKey) ?? '';
      if (url.isEmpty) return null;
      return AppConfig(mode: AppMode.connect, baseUrl: url);
    } catch (_) {
      return null;
    }
  }

  static Future<void> save(AppConfig config) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_modeKey, config.mode.name);
    await prefs.setString(_urlKey, config.baseUrl);
  }

  static Future<void> clear() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_modeKey);
    await prefs.remove(_urlKey);
  }
}
