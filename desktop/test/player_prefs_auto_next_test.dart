import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/player_prefs.dart';

void main() {
  test('autoNext defaults on and persists off/on', () async {
    final dir = Directory.systemTemp.createTempSync('vela_prefs_auto_next_');
    PlayerPrefs.debugPathOverride =
        '${dir.path}${Platform.pathSeparator}player_prefs.json';
    PlayerPrefs.resetForTesting();
    addTearDown(() {
      PlayerPrefs.debugPathOverride = null;
      PlayerPrefs.resetForTesting();
      try {
        if (dir.existsSync()) dir.deleteSync(recursive: true);
      } catch (_) {}
    });

    await PlayerPrefs.ensureLoaded();
    expect(PlayerPrefs.autoNext, isTrue);
    PlayerPrefs.autoNext = false;
    await PlayerPrefs.save();

    // Simulate a fresh process reading the same file.
    PlayerPrefs.debugPathOverride = null;
    PlayerPrefs.resetForTesting();
    PlayerPrefs.debugPathOverride =
        '${dir.path}${Platform.pathSeparator}player_prefs.json';
    await PlayerPrefs.ensureLoaded();
    expect(PlayerPrefs.autoNext, isFalse);
  });
}
