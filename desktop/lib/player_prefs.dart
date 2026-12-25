import 'dart:convert';
import 'dart:io';

import 'app_paths.dart';

/// Volume memory for the desktop player (lives under <exe dir>\vela-data).
class PlayerPrefs {
  static const _defaultVolume = 1.0;
  static double volume = _defaultVolume;
  static bool _loaded = false;

  static Future<void> ensureLoaded() async {
    if (_loaded) return;
    _loaded = true;
    try {
      final f = File(
        '${toolDataDir()}${Platform.pathSeparator}player_prefs.json',
      );
      if (await f.exists()) {
        final doc = jsonDecode(await f.readAsString());
        if (doc is Map && doc['volume'] is num) {
          volume = (doc['volume'] as num).toDouble().clamp(0.0, 1.0);
        }
      }
    } catch (_) {
      volume = _defaultVolume;
    }
  }

  static Future<void> save() async {
    try {
      final f = File(
        '${toolDataDir()}${Platform.pathSeparator}player_prefs.json',
      );
      await f.parent.create(recursive: true);
      await f.writeAsString(jsonEncode({'volume': volume}), flush: true);
    } catch (_) {
      /* best-effort */
    }
  }
}
