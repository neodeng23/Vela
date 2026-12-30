import 'package:flutter/foundation.dart';

/// Tracks how many [PlayerPanel] widgets are currently mounted.
///
/// Standalone sync apply restarts the local server, which would kill an active
/// mpv stream. The sync card refuses to start while this is > 0, and the shell
/// also checks it right before applying a pulled snapshot.
class PlaybackActivity {
  PlaybackActivity._();

  static final ValueNotifier<int> activePlayers = ValueNotifier<int>(0);

  static bool get isActive => activePlayers.value > 0;

  static void register() {
    activePlayers.value++;
  }

  static void unregister() {
    if (activePlayers.value > 0) activePlayers.value--;
  }
}
