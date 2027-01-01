import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/app_paths.dart';
import 'package:vela_desktop/pages/settings_storage_section.dart';
import 'package:vela_desktop/theme.dart';

import 'review_fixes_test.dart'
    show
        MockServerHandle,
        MockState,
        installChannelMocksForTest,
        pumpReal,
        waitUntil;

/// Settings → 存储 (plan §8.3): sizes come from the server API, the local
/// cache is measured on the device, server cleans confirm first and POST
/// the chosen target.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUpAll(() {
    HttpOverrides.global = null;
    installChannelMocksForTest();
  });

  /// Redirect toolDataDir to a temp dir so the local measurement and clean
  /// do not touch the real vela-data. useAndroidDataDir is the only hook
  /// app_paths has; the Windows path derivation is identical once set.
  Directory useTempDataDir() {
    final dir = Directory.systemTemp.createTempSync('vela_storage_test_');
    useAndroidDataDir(dir.path);
    addTearDown(() {
      resetDataDirOverride();
      try {
        dir.deleteSync(recursive: true);
      } catch (_) {}
    });
    return dir;
  }

  Future<void> pumpSection(WidgetTester tester, String base) async {
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: Scaffold(
          body: ListView(
            padding: const EdgeInsets.all(24),
            children: [SettingsStorageSection(api: ApiClient(base))],
          ),
        ),
      ),
    );
  }

  testWidgets(
    'shows local + server sizes and cleans the server cache after confirmation',
    (tester) async {
      final dataDir = useTempDataDir();
      // Local: a config file (app data) + a stale download (clearable).
      File(
        '${dataDir.path}/desktop.json',
      ).writeAsStringSync('{"mode":"connect"}');
      Directory(updatesDownloadsDirPath()).createSync(recursive: true);
      File(
        '${updatesDownloadsDirPath()}/Vela-0.0.6-windows-x64.zip',
      ).writeAsStringSync('x' * 4096);
      final apiDir = dataDir;

      await tester.runAsync(() async {
        final mock = MockState()
          ..cachePlaybackBytes =
              5 *
              1024 *
              1024 *
              1024 // 5 GiB
          ..cacheThumbBytes = 300 * 1024;
        final handle = await MockServerHandle.start(mock);
        await pumpSection(tester, handle.baseUrl);
        await waitUntil(
          tester,
          () => find.textContaining('5.00 GB').evaluate().isNotEmpty,
        );
        // Local cache measured from the temp data dir.
        expect(find.text('4.00 KB'), findsOneWidget);
        expect(find.textContaining('本地'), findsOneWidget);
        expect(find.textContaining('播放转码'), findsOneWidget);
        expect(
          find.textContaining('20.00 GB'),
          findsOneWidget,
          reason: 'playback cap',
        );
        expect(find.textContaining('300.00 KB'), findsOneWidget);
        // Two clean buttons for the server rows + one for local.
        expect(find.widgetWithText(TextButton, '清理'), findsNWidgets(3));

        // Clean server playback → confirm dialog → POST with the target.
        await tester.tap(find.widgetWithText(TextButton, '清理').at(1));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 400));
        expect(find.text('清理服务器播放缓存'), findsOneWidget);
        await tester.tap(find.widgetWithText(FilledButton, '清理'));
        await tester.pump();
        await pumpReal(tester, 600);
        expect(mock.cacheCleanBodies, hasLength(1));
        expect(mock.cacheCleanBodies.single, contains('"target":"playback"'));
        // Snackbar reports what was freed.
        expect(find.textContaining('已释放 5.00 GB'), findsOneWidget);
        // Mock now reports the same numbers (fixture is static) so the
        // buttons stay; that is the fixture, not the section.
        expect(tester.takeException(), isNull);

        // Cancel path: open the thumbs clean and dismiss → no POST.
        await tester.tap(find.widgetWithText(TextButton, '清理').at(2));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 400));
        expect(find.text('清理服务器图片缩略图'), findsOneWidget);
        await tester.tap(find.text('取消'));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 400));
        expect(
          mock.cacheCleanBodies,
          hasLength(1),
          reason: 'cancel must not POST',
        );

        // Clean local → download gone, image cache cleared, snack shown.
        await tester.tap(find.widgetWithText(TextButton, '清理').first);
        await pumpReal(tester, 600);
        expect(
          File(
            '${apiDir.path}/updates/downloads/Vela-0.0.6-windows-x64.zip',
          ).existsSync(),
          isFalse,
        );
        expect(
          File('${apiDir.path}/desktop.json').existsSync(),
          isTrue,
          reason: 'app data must survive',
        );
        expect(find.textContaining('本地缓存已清理'), findsOneWidget);
        await tester.pumpWidget(const SizedBox.shrink());
        await pumpReal(tester, 300);
      });
    },
  );

  testWidgets('server error leaves the local rows populated and offers retry', (
    tester,
  ) async {
    final dataDir = useTempDataDir();
    // A staged sync snapshot in the server's tmp must never be touched by
    // the client's local clean (standalone mode shares the data dir).
    Directory('${dataDir.path}/tmp').createSync(recursive: true);
    File('${dataDir.path}/tmp/sync-incoming.tar').writeAsStringSync('x' * 2048);
    File('${dataDir.path}/vela.db').writeAsStringSync('d' * 4096);
    File(desktopConfigPath()).writeAsStringSync('{}');
    await tester.runAsync(() async {
      final handle = await MockServerHandle.start(
        MockState()..failCacheStats = true,
      );
      await pumpSection(tester, handle.baseUrl);
      await waitUntil(tester, () => find.text('重试').evaluate().isNotEmpty);
      // Local measurement is independent of the server failure.
      await waitUntil(tester, () => find.text('2.00 B').evaluate().isNotEmpty);
      expect(find.textContaining('本地缓存'), findsOneWidget);
      // Only the client's own files are counted — not vela.db, not tmp.
      expect(
        find.textContaining('2.00 B'),
        findsOneWidget,
        reason: 'desktop.json only — not vela.db, not tmp',
      );
      expect(find.textContaining('客户端文件'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await pumpReal(tester, 300);
      expect(
        File('${dataDir.path}/tmp/sync-incoming.tar').existsSync(),
        isTrue,
      );
    });
  });
}
