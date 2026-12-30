import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/playback_activity.dart';

void main() {
  test('PlaybackActivity counts mounted players', () {
    // Reset to a clean baseline for this isolated test.
    PlaybackActivity.activePlayers.value = 0;
    expect(PlaybackActivity.isActive, isFalse);
    PlaybackActivity.register();
    expect(PlaybackActivity.isActive, isTrue);
    expect(PlaybackActivity.activePlayers.value, 1);
    PlaybackActivity.register();
    expect(PlaybackActivity.activePlayers.value, 2);
    PlaybackActivity.unregister();
    expect(PlaybackActivity.isActive, isTrue);
    PlaybackActivity.unregister();
    expect(PlaybackActivity.isActive, isFalse);
    PlaybackActivity.unregister(); // never goes negative
    expect(PlaybackActivity.activePlayers.value, 0);
  });
}
