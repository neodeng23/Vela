import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/pages/player/player_touch_layer.dart';

/// Drives the touch layer with synthetic pointer sequences and asserts the
/// host callbacks. Timers (hold 500ms / double-tap 300ms) run under
/// fakeAsync via tester.pump.
void main() {
  late _Host host;

  setUp(() {
    host = _Host();
  });

  Future<void> pumpLayer(
    WidgetTester tester, {
    Size size = const Size(1000, 600),
  }) async {
    // Default test view is 800x600 and would clip the layer; hit-testing
    // then lands outside the widget and nothing fires.
    tester.view.physicalSize = const Size(1400, 900);
    tester.view.devicePixelRatio = 1.0;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Center(
            child: SizedBox(
              width: size.width,
              height: size.height,
              child: PlayerTouchLayer(
                host: host.touch,
                child: const SizedBox.expand(),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pump();
  }

  /// Layer is centred in the test view; translate local coords to global.
  Offset layerOrigin(WidgetTester tester) =>
      tester.getTopLeft(find.byType(PlayerTouchLayer));

  Future<void> tap(WidgetTester tester, Offset local, {int pointer = 1}) async {
    final o = layerOrigin(tester);
    final g = await tester.startGesture(o + local, pointer: pointer);
    await g.up();
  }

  Future<void> drag(
    WidgetTester tester,
    Iterable<Offset> locals, {
    int pointer = 1,
  }) async {
    final o = layerOrigin(tester);
    final it = locals.iterator;
    it.moveNext();
    final g = await tester.startGesture(o + it.current, pointer: pointer);
    while (it.moveNext()) {
      await g.moveTo(o + it.current);
      await tester.pump();
    }
    await g.up();
    await tester.pump();
  }

  testWidgets(
    'single tap while playing hides the control bar after the double-tap window',
    (tester) async {
      host._playing = true;
      await pumpLayer(tester);
      await tap(tester, const Offset(500, 300));
      await tester.pump(const Duration(milliseconds: 100));
      expect(
        host._controlsVisible,
        isTrue,
        reason: 'tap must wait for the double-tap window',
      );
      await tester.pump(const Duration(milliseconds: 250));
      expect(host._controlsVisible, isFalse);
      expect(host.seekTargets, isEmpty);
      expect(host.togglePlayCalls, 0);
    },
  );

  testWidgets(
    'double tap right zone seeks +10s, left zone seeks -10s, centre toggles play',
    (tester) async {
      host._position = 100;
      host._duration = 1000;
      await pumpLayer(tester);
      await tap(tester, const Offset(900, 300));
      await tester.pump(const Duration(milliseconds: 100));
      await tap(tester, const Offset(900, 300));
      await tester.pump();
      expect(host.seekTargets, [110]);
      await tester.pump(const Duration(milliseconds: 400));
      host.seekTargets.clear();
      await tap(tester, const Offset(100, 300));
      await tester.pump(const Duration(milliseconds: 100));
      await tap(tester, const Offset(100, 300));
      await tester.pump();
      expect(host.seekTargets, [90]);
      await tester.pump(const Duration(milliseconds: 400));
      await tap(tester, const Offset(500, 300));
      await tester.pump(const Duration(milliseconds: 100));
      await tap(tester, const Offset(500, 300));
      await tester.pump();
      expect(host.togglePlayCalls, 1);
    },
  );

  testWidgets('horizontal swipe seeks on release, not during the drag', (
    tester,
  ) async {
    host._position = 100;
    host._duration = 7200;
    await pumpLayer(tester);
    final o = layerOrigin(tester);
    final g = await tester.startGesture(o + const Offset(200, 300));
    // 12px slop before the axis locks.
    await g.moveTo(o + const Offset(215, 300));
    await tester.pump();
    await g.moveTo(o + const Offset(700, 300));
    await tester.pump();
    expect(host.seekTargets, isEmpty, reason: 'seek commits on pointer up');
    expect(find.textContaining('快进'), findsOneWidget);
    await g.up();
    await tester.pump();
    // 2h movie: span 288s; 500/1000 width => 144s => ceil(144/15)=10 => +150s.
    expect(host.seekTargets, [250]);
    expect(find.textContaining('已定位到'), findsOneWidget);
  });

  testWidgets(
    'hold for 500ms engages 2x rate and releases back on pointer up',
    (tester) async {
      host._playing = true;
      host._rate = 1;
      await pumpLayer(tester);
      final o = layerOrigin(tester);
      final g = await tester.startGesture(o + const Offset(500, 300));
      await tester.pump(const Duration(milliseconds: 400));
      expect(host.rates, isEmpty);
      await tester.pump(const Duration(milliseconds: 120));
      expect(host.rates, [2.0]);
      expect(find.textContaining('倍速播放中'), findsOneWidget);
      await g.up();
      await tester.pump();
      expect(host.rates, [2.0, 1.0]);
    },
  );

  testWidgets('vertical swipe on the right half adjusts volume', (
    tester,
  ) async {
    host._vol = 50;
    await pumpLayer(tester);
    await drag(tester, const [
      Offset(800, 500),
      Offset(800, 480),
      Offset(800, 200),
    ]);
    // dy = -300 over 600px height => +50 => 100.
    expect(host.volumes.last, closeTo(100, 0.01));
    expect(find.textContaining('音量 100%'), findsOneWidget);
    expect(host.seekTargets, isEmpty);
  });

  testWidgets('vertical swipe adjusts volume only when enabled (fullscreen)', (
    tester,
  ) async {
    host._vol = 50;
    host.volumeSwipe = false;
    await pumpLayer(tester);
    await drag(tester, const [
      Offset(800, 500),
      Offset(800, 480),
      Offset(800, 200),
    ]);
    expect(
      host.volumes,
      isEmpty,
      reason: 'inline player: the drag must scroll the page instead',
    );
    expect(find.textContaining('音量'), findsNothing);
    host.volumeSwipe = true;
    await pumpLayer(tester);
    await drag(tester, const [
      Offset(800, 500),
      Offset(800, 480),
      Offset(800, 200),
    ]);
    expect(host.volumes.last, closeTo(100, 0.01));
  });

  testWidgets('vertical swipe on the left half does nothing (scroll axis)', (
    tester,
  ) async {
    host._vol = 50;
    await pumpLayer(tester);
    await drag(tester, const [
      Offset(200, 500),
      Offset(200, 480),
      Offset(200, 200),
    ]);
    expect(host.volumes, isEmpty);
    expect(host.seekTargets, isEmpty);
    expect(host.togglePlayCalls, 0);
  });

  testWidgets('second finger cancels a volume swipe and restores the volume', (
    tester,
  ) async {
    host._vol = 50;
    await pumpLayer(tester);
    final o = layerOrigin(tester);
    final g1 = await tester.startGesture(
      o + const Offset(800, 500),
      pointer: 1,
    );
    await g1.moveTo(o + const Offset(800, 480));
    await g1.moveTo(o + const Offset(800, 200));
    await tester.pump();
    expect(host.volumes.last, closeTo(100, 0.01));
    final g2 = await tester.startGesture(
      o + const Offset(600, 300),
      pointer: 2,
    );
    await tester.pump();
    expect(
      host.volumes.last,
      50,
      reason: 'cancel must undo the half-applied volume',
    );
    await g2.up();
    await g1.up();
    await tester.pump();
  });

  testWidgets('second finger cancels an in-flight hold and restores the rate', (
    tester,
  ) async {
    host._playing = true;
    await pumpLayer(tester);
    final o = layerOrigin(tester);
    final g1 = await tester.startGesture(
      o + const Offset(500, 300),
      pointer: 1,
    );
    await tester.pump(const Duration(milliseconds: 520));
    expect(host.rates, [2.0]);
    final g2 = await tester.startGesture(
      o + const Offset(600, 300),
      pointer: 2,
    );
    await tester.pump();
    expect(host.rates.last, 1.0, reason: 'cancel restores the rate');
    await g2.up();
    await g1.up();
    await tester.pump();
  });
}

class _Host {
  double _position = 0;
  double _duration = 0;
  bool _playing = false;
  double _rate = 1;
  double _vol = 100;
  bool _controlsVisible = true;
  bool volumeSwipe = true;
  final seekTargets = <double>[];
  final rates = <double>[];
  final volumes = <double>[];
  int togglePlayCalls = 0;

  PlayerTouchHost get touch => PlayerTouchHost(
    positionSeconds: () => _position,
    durationSeconds: () => _duration,
    isPlaying: () => _playing,
    seekTo: (s) async => seekTargets.add(s),
    togglePlay: () async => togglePlayCalls++,
    setRate: (r) async {
      _rate = r;
      rates.add(r);
    },
    currentRate: () => _rate,
    volume: () => _vol,
    setVolume: (v) async {
      _vol = v;
      volumes.add(v);
    },
    controlsVisible: () => _controlsVisible,
    setControlsVisible: (v) => _controlsVisible = v,
    pokeControls: () {},
    volumeSwipeEnabled: () => volumeSwipe,
  );
}
