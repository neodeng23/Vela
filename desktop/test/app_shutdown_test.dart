import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/app_shutdown.dart';
import 'package:vela_desktop/player_prefs.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late Directory tempDir;

  setUp(() {
    tempDir = Directory.systemTemp.createTempSync('vela_shutdown_test_');
    PlayerPrefs.resetForTesting();
    PlayerPrefs.debugPathOverride =
        '${tempDir.path}${Platform.pathSeparator}player_prefs.json';
  });

  tearDown(() async {
    PlayerPrefs.debugPathOverride = null;
    PlayerPrefs.resetForTesting();
    try {
      if (await tempDir.exists()) {
        await tempDir.delete(recursive: true);
      }
    } catch (_) {}
  });

  test(
    'stopLocalServer awaits progress flush before stopping background tasks',
    () async {
      final events = <String>[];
      Future<void> progressFlusher() async {
        await Future<void>.delayed(const Duration(milliseconds: 200));
        events.add('progress_flushed');
      }

      Future<void> bgStopper() async {
        events.add('stop_background');
      }

      AppShutdown.registerProgressFlusher(progressFlusher);
      AppShutdown.registerBackgroundStopper(bgStopper);
      try {
        await AppShutdown.stopLocalServer();

        expect(events, contains('progress_flushed'));
        expect(events, contains('stop_background'));
        expect(events, [
          'progress_flushed',
          'stop_background',
        ], reason: '先落完播放进度，再停后台轮询');
        expect(await File(PlayerPrefs.debugPathOverride!).exists(), isTrue);
      } finally {
        AppShutdown.unregisterProgressFlusher(progressFlusher);
        AppShutdown.unregisterBackgroundStopper(bgStopper);
      }
    },
  );

  test(
    'stopLocalServer falls back on timeout instead of hanging forever',
    () async {
      final never = Completer<void>();
      Future<void> stuckFlusher() => never.future;
      var bgStopped = false;
      Future<void> bgStopper() async {
        bgStopped = true;
      }

      AppShutdown.registerProgressFlusher(stuckFlusher);
      AppShutdown.registerBackgroundStopper(bgStopper);
      try {
        final sw = Stopwatch()..start();
        await AppShutdown.stopLocalServer();
        sw.stop();

        expect(sw.elapsedMilliseconds, greaterThanOrEqualTo(1000));
        expect(sw.elapsedMilliseconds, lessThan(3000));
        expect(bgStopped, isTrue, reason: '进度保存超时后仍要继续执行停机流程');
      } finally {
        AppShutdown.unregisterProgressFlusher(stuckFlusher);
        AppShutdown.unregisterBackgroundStopper(bgStopper);
        if (!never.isCompleted) never.complete();
      }
    },
  );

  test(
    'concurrent stopLocalServer calls deduplicate in flight and run again later',
    () async {
      var stopCount = 0;
      Future<void> bgStopper() async {
        stopCount++;
        await Future<void>.delayed(const Duration(milliseconds: 150));
      }

      AppShutdown.registerBackgroundStopper(bgStopper);
      try {
        await Future.wait<void>([
          AppShutdown.stopLocalServer(),
          AppShutdown.stopLocalServer(),
        ]);
        expect(stopCount, 1, reason: '进行中的停机事务必须并发去重');

        await AppShutdown.stopLocalServer();
        expect(stopCount, 2, reason: '上一轮完成后必须允许新一轮停机');
      } finally {
        AppShutdown.unregisterBackgroundStopper(bgStopper);
      }
    },
  );
}
