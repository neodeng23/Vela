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
    // Resetting the connection also forgets the pinned certificates so a
    // reinstalled server (new self-signed CA) can be pinned again.
    TlsPinStore.instance.clear();
  }
}

/// Trust-on-first-use pin for the backend's self-signed HTTPS certificate.
///
/// The first certificate accepted for a `host:port` is remembered in
/// `<exe dir>\vela-data\tls_pins.json`; any later connection that presents a
/// different certificate is refused, so an attacker cannot silently swap it.
/// Clearing the connection (or deleting the file) re-arms the first use.
class TlsPinStore {
  TlsPinStore({File? file}) : _file = file ?? File(tlsPinsPath());

  static final TlsPinStore instance = TlsPinStore();

  final File _file;
  Map<String, String>? _pins;

  Map<String, String> _read() {
    if (_pins != null) return _pins!;
    try {
      if (_file.existsSync()) {
        final doc = jsonDecode(_file.readAsStringSync());
        if (doc is Map) {
          _pins = {
            for (final e in doc.entries) '${e.key}': '${e.value}',
          };
          return _pins!;
        }
      }
    } catch (_) {
      // unreadable pins file: treat as empty and re-pin on first use
    }
    _pins = {};
    return _pins!;
  }

  static String keyOf(String host, int port) =>
      '${host.toLowerCase()}:$port';

  /// Returns true when [fingerprint] matches the pin stored for host:port,
  /// or pins it on first use. A mismatch returns false (connection refused).
  bool trust(String host, int port, String fingerprint) {
    final pins = _read();
    final key = keyOf(host, port);
    final pinned = pins[key];
    if (pinned != null) return pinned == fingerprint;
    pins[key] = fingerprint;
    try {
      _file.parent.createSync(recursive: true);
      _file.writeAsStringSync(jsonEncode(pins), flush: true);
    } catch (_) {
      // persistence is best effort; the in-memory pin still applies
    }
    return true;
  }

  void clear() {
    _pins = {};
    try {
      if (_file.existsSync()) _file.deleteSync();
    } catch (_) {}
  }
}
