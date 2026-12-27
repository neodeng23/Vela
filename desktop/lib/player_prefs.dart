import 'dart:convert';
import 'dart:io';

import 'app_paths.dart';

/// Playback preferences persisted under <exe dir>\vela-data\player_prefs.json.
/// Mirrors web/src/prefs.ts (localStorage) for desktop parity.
class PlayerPrefs {
  static const double defaultVolume = 1.0;
  static const bool defaultMuted = false;
  static const double defaultRate = 1.0;
  static const int defaultSubtitleSize = 22;
  static const String defaultSubtitleColor = '#ffffff';
  static const String defaultSubtitleBackground = 'rgba(0,0,0,0.65)';
  static const bool defaultRememberTracks = true;
  static const String defaultSubtitleLanguageValue = 'zh';

  static double volume = defaultVolume;
  static bool muted = defaultMuted;
  static double rate = defaultRate;
  static int subtitleSize = defaultSubtitleSize;
  static String subtitleColor = defaultSubtitleColor;
  static String subtitleBackground = defaultSubtitleBackground;
  static bool rememberTracks = defaultRememberTracks;
  static String defaultSubtitleLanguage = defaultSubtitleLanguageValue;

  static bool _loaded = false;

  static String get _path =>
      '${toolDataDir()}${Platform.pathSeparator}player_prefs.json';

  static Future<void> ensureLoaded() async {
    if (_loaded) return;
    _loaded = true;
    try {
      final f = File(_path);
      if (await f.exists()) {
        final doc = jsonDecode(await f.readAsString());
        if (doc is Map) {
          if (doc['volume'] is num) {
            volume = (doc['volume'] as num).toDouble().clamp(0.0, 1.0);
          }
          if (doc['muted'] is bool) muted = doc['muted'] as bool;
          if (doc['rate'] is num) {
            rate = (doc['rate'] as num).toDouble().clamp(0.25, 4.0);
          }
          if (doc['subtitleSize'] is num) {
            subtitleSize = (doc['subtitleSize'] as num).toInt();
          }
          if (doc['subtitleColor'] is String) {
            subtitleColor = doc['subtitleColor'] as String;
          }
          if (doc['subtitleBackground'] is String) {
            subtitleBackground = doc['subtitleBackground'] as String;
          }
          if (doc['rememberTracks'] is bool) {
            rememberTracks = doc['rememberTracks'] as bool;
          }
          if (doc['defaultSubtitleLanguage'] is String) {
            defaultSubtitleLanguage = doc['defaultSubtitleLanguage'] as String;
          }
        }
      }
    } catch (_) {
      resetMemory();
    }
    // 音量 0 是「静音」状态的表示，不该出现在未静音的正常音量里；旧版
    // 监听器把一次 0 音量事件写进 volume 后，每次启动都以 0 音量开局（无声）。
    if (volume <= 0) volume = defaultVolume;
  }

  static void resetMemory() {
    volume = defaultVolume;
    muted = defaultMuted;
    rate = defaultRate;
    subtitleSize = defaultSubtitleSize;
    subtitleColor = defaultSubtitleColor;
    subtitleBackground = defaultSubtitleBackground;
    rememberTracks = defaultRememberTracks;
    defaultSubtitleLanguage = defaultSubtitleLanguageValue;
  }

  static Future<void> save() async {
    try {
      final f = File(_path);
      await f.parent.create(recursive: true);
      await f.writeAsString(
        jsonEncode({
          'volume': volume,
          'muted': muted,
          'rate': rate,
          'subtitleSize': subtitleSize,
          'subtitleColor': subtitleColor,
          'subtitleBackground': subtitleBackground,
          'rememberTracks': rememberTracks,
          'defaultSubtitleLanguage': defaultSubtitleLanguage,
        }),
        flush: true,
      );
    } catch (_) {
      /* best-effort */
    }
  }

  static Future<void> resetAndSave() async {
    resetMemory();
    await save();
  }
}
