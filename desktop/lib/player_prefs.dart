import 'dart:io';

import 'package:flutter/foundation.dart';

import 'app_paths.dart';
import 'json_file_store.dart';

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
  static const bool defaultAutoNext = true;

  static final Set<String> _dirty = <String>{};

  static double _volume = defaultVolume;
  static bool _muted = defaultMuted;
  static double _rate = defaultRate;
  static int _subtitleSize = defaultSubtitleSize;
  static String _subtitleColor = defaultSubtitleColor;
  static String _subtitleBackground = defaultSubtitleBackground;
  static bool _rememberTracks = defaultRememberTracks;
  static String _defaultSubtitleLanguage = defaultSubtitleLanguageValue;
  static bool _autoNext = defaultAutoNext;

  static double get volume => _volume;
  static set volume(double v) {
    _dirty.add('volume');
    _volume = v;
  }

  static bool get muted => _muted;
  static set muted(bool v) {
    _dirty.add('muted');
    _muted = v;
  }

  static double get rate => _rate;
  static set rate(double v) {
    _dirty.add('rate');
    _rate = v;
  }

  static int get subtitleSize => _subtitleSize;
  static set subtitleSize(int v) {
    _dirty.add('subtitleSize');
    _subtitleSize = v;
  }

  static String get subtitleColor => _subtitleColor;
  static set subtitleColor(String v) {
    _dirty.add('subtitleColor');
    _subtitleColor = v;
  }

  static String get subtitleBackground => _subtitleBackground;
  static set subtitleBackground(String v) {
    _dirty.add('subtitleBackground');
    _subtitleBackground = v;
  }

  static bool get rememberTracks => _rememberTracks;
  static set rememberTracks(bool v) {
    _dirty.add('rememberTracks');
    _rememberTracks = v;
  }

  static String get defaultSubtitleLanguage => _defaultSubtitleLanguage;
  static set defaultSubtitleLanguage(String v) {
    _dirty.add('defaultSubtitleLanguage');
    _defaultSubtitleLanguage = v;
  }

  static bool get autoNext => _autoNext;
  static set autoNext(bool v) {
    _dirty.add('autoNext');
    _autoNext = v;
  }

  static Future<void>? _loading;

  @visibleForTesting
  static String? debugPathOverride;

  static String get _path =>
      debugPathOverride ??
      '${toolDataDir()}${Platform.pathSeparator}player_prefs.json';

  static JsonFileStore get _store => JsonFileStore(_path);

  static Future<void> ensureLoaded() => _loading ??= _doLoad();

  static Future<void> _doLoad() async {
    try {
      final doc = await _store.read();
      if (!_dirty.contains('volume') && doc['volume'] is num) {
        _volume = (doc['volume'] as num).toDouble().clamp(0.0, 1.0);
      }
      if (!_dirty.contains('muted') && doc['muted'] is bool) {
        _muted = doc['muted'] as bool;
      }
      if (!_dirty.contains('rate') && doc['rate'] is num) {
        _rate = (doc['rate'] as num).toDouble().clamp(0.25, 4.0);
      }
      if (!_dirty.contains('subtitleSize') && doc['subtitleSize'] is num) {
        _subtitleSize = (doc['subtitleSize'] as num).toInt();
      }
      if (!_dirty.contains('subtitleColor') && doc['subtitleColor'] is String) {
        _subtitleColor = doc['subtitleColor'] as String;
      }
      if (!_dirty.contains('subtitleBackground') &&
          doc['subtitleBackground'] is String) {
        _subtitleBackground = doc['subtitleBackground'] as String;
      }
      if (!_dirty.contains('rememberTracks') && doc['rememberTracks'] is bool) {
        _rememberTracks = doc['rememberTracks'] as bool;
      }
      if (!_dirty.contains('defaultSubtitleLanguage') &&
          doc['defaultSubtitleLanguage'] is String) {
        _defaultSubtitleLanguage = doc['defaultSubtitleLanguage'] as String;
      }
      if (!_dirty.contains('autoNext') && doc['autoNext'] is bool) {
        _autoNext = doc['autoNext'] as bool;
      }
    } catch (_) {
      resetMemory();
    }
    // 音量 0 是「静音」状态的表示，不该出现在未静音的正常音量里；旧版
    // 监听器把一次 0 音量事件写进 volume 后，每次启动都以 0 音量开局（无声）。
    if (_volume <= 0) _volume = defaultVolume;
  }

  static void resetMemory() {
    _dirty.clear();
    _volume = defaultVolume;
    _muted = defaultMuted;
    _rate = defaultRate;
    _subtitleSize = defaultSubtitleSize;
    _subtitleColor = defaultSubtitleColor;
    _subtitleBackground = defaultSubtitleBackground;
    _rememberTracks = defaultRememberTracks;
    _defaultSubtitleLanguage = defaultSubtitleLanguageValue;
    _autoNext = defaultAutoNext;
  }

  static Future<void> save() async {
    // 先把磁盘已有值读进静态字段（_dirty 里本次会话已改过的字段保持内存值），
    // 避免关窗/同步重启在未打开播放器时把偏好全写成默认值。
    await ensureLoaded();
    final snapshot = <String, dynamic>{
      'volume': _volume,
      'muted': _muted,
      'rate': _rate,
      'subtitleSize': _subtitleSize,
      'subtitleColor': _subtitleColor,
      'subtitleBackground': _subtitleBackground,
      'rememberTracks': _rememberTracks,
      'defaultSubtitleLanguage': _defaultSubtitleLanguage,
      'autoNext': _autoNext,
    };
    try {
      await _store.replace(snapshot);
    } catch (_) {
      /* best-effort */
    }
  }

  static Future<void> resetAndSave() async {
    resetMemory();
    await save();
  }

  @visibleForTesting
  static void resetForTesting() {
    _loading = null;
    _dirty.clear();
    resetMemory();
  }
}
