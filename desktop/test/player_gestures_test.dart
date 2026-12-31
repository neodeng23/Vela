import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/pages/player/player_gestures.dart';

/// Mirrors web/src/gestures.test.ts so the touch rules stay identical on
/// both clients.
void main() {
  group('touch gesture math', () {
    test('double tap zones: 35% sides, middle pause', () {
      expect(doubleTapZone(100, 1000), -1);
      expect(doubleTapZone(349, 1000), -1);
      expect(doubleTapZone(350, 1000), 0);
      expect(doubleTapZone(650, 1000), 0);
      expect(doubleTapZone(651, 1000), 1);
      expect(doubleTapZone(900, 1000), 1);
    });

    test('clamps seek target into the media duration', () {
      expect(clampSeekTime(-5, 100), 0);
      expect(clampSeekTime(50, 100), 50);
      expect(clampSeekTime(500, 100), closeTo(99.9, 1e-9));
      expect(clampSeekTime(50, 0), 50);
    });

    test('swipe seek quantizes to 15s steps based on duration', () {
      // 2h movie: full-width swipe span = max(150, 7200*0.04=288) = 288s.
      // Half-width = 144s => ceil(144/15)=10 steps => 150s.
      expect(swipeSeekTarget(100, 500, 1000, 7200), 250);
      expect(swipeSeekTarget(1000, -500, 1000, 7200), 850);
      // Short video: span clamped to duration (60s < 150) => 60*0.1 = 6 => 1 step.
      expect(swipeSeekTarget(10, 100, 1000, 60), 25);
      expect(swipeSeekTarget(10, 0, 1000, 0), isNull);
    });

    test(
      'swipe seek with dx == 0 mirrors web Math.sign(0) and returns from',
      () {
        expect(swipeSeekTarget(100, 0, 1000, 7200), 100);
      },
    );

    test('vertical swipe maps full height to the full volume range', () {
      expect(swipeVolumeTarget(50, -1000, 1000), 100);
      expect(swipeVolumeTarget(50, 1000, 1000), 0);
      expect(swipeVolumeTarget(50, 0, 1000), 50);
      expect(swipeVolumeTarget(50, -250, 1000), 75);
    });

    test('gesture clock formats m:ss and h:mm:ss', () {
      expect(gestureClock(0), '00:00');
      expect(gestureClock(65), '01:05');
      expect(gestureClock(3661), '1:01:01');
    });
  });
}
