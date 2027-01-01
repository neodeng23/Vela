import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/android_shell.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/pages/settings_page.dart';
import 'package:vela_desktop/shell_navigation.dart';
import 'package:vela_desktop/shell_parts.dart';
import 'package:vela_desktop/theme.dart';

import 'review_fixes_test.dart'
    show
        MockServerHandle,
        MockState,
        libJson,
        installChannelMocksForTest,
        pumpReal,
        waitUntil;

/// Android shell behaviours that only exist on that platform: hardware back
/// at a tab root hands off to the system instead of recursing, the top bar
/// dodges the status bar, no dead "collapse library" button, no Windows
/// updater exposed in Settings.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUpAll(() {
    HttpOverrides.global = null;
    installChannelMocksForTest();
  });

  /// Must be called inside tester.runAsync (the mock server needs the real
  /// event loop for ping()).
  /// Unmount before the mock server is torn down so background polls stop
  /// instead of hitting a closed socket.
  Future<void> cleanShell(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox.shrink());
    await pumpReal(tester, 300);
  }

  Future<void> pumpAndroidShell(WidgetTester tester, String base) async {
    await tester.pumpWidget(
      MaterialApp(
        title: 'Vela',
        theme: buildVelaTheme(),
        home: AndroidShell(
          config: AppConfig(mode: AppMode.connect, baseUrl: base),
          onResetConfig: () async {},
        ),
      ),
    );
    await waitUntil(tester, () => find.text('VELA').evaluate().isNotEmpty);
    await pumpReal(tester, 400);
  }

  testWidgets(
    'back at a tab root calls SystemNavigator.pop once, no recursion',
    (tester) async {
      tester.view.physicalSize = const Size(1280, 800);
      tester.view.devicePixelRatio = 1.0;
      var systemPops = 0;
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        (call) async {
          if (call.method == 'SystemNavigator.pop') systemPops++;
          return null;
        },
      );
      addTearDown(
        () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
          SystemChannels.platform,
          null,
        ),
      );

      await tester.runAsync(() async {
        final handle = await MockServerHandle.start(MockState());
        await pumpAndroidShell(tester, handle.baseUrl);
        // The shell is up (brand text rendered).
        expect(find.byType(AndroidShell), findsOneWidget);

        await tester.binding.handlePopRoute();
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 50));
        // Exactly one hand-off; the review's bug produced an unbounded loop.
        expect(systemPops, 1);
        expect(tester.takeException(), isNull);
        await cleanShell(tester);
      });
    },
  );

  testWidgets('top bar is inset by the status bar (SafeArea)', (tester) async {
    tester.view.physicalSize = const Size(1280, 800);
    tester.view.devicePixelRatio = 1.0;
    tester.view.padding = const FakeViewPadding(top: 48);
    addTearDown(tester.view.reset);

    await tester.runAsync(() async {
      final handle = await MockServerHandle.start(MockState());
      await pumpAndroidShell(tester, handle.baseUrl);
      // Brand text must start below the 48px status bar.
      final brand = find.text('VELA');
      expect(brand, findsOneWidget);
      expect(tester.getTopLeft(brand).dy, greaterThanOrEqualTo(48));
      await cleanShell(tester);
    });
  });

  testWidgets('library rail has no dead collapse button on Android', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1280, 800);
    tester.view.devicePixelRatio = 1.0;
    await tester.runAsync(() async {
      final handle = await MockServerHandle.start(
        MockState()
          ..libraries = [libJson(1, '库甲', 'movie'), libJson(2, '库乙', 'movie')],
      );
      await pumpAndroidShell(tester, handle.baseUrl);
      // Wide layout shows the side rail (library names visible)…
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('库甲'), findsWidgets);
      // …but not the collapse affordance, which has no effect here.
      expect(find.text('收起媒体库'), findsNothing);
      await cleanShell(tester);
    });
  });

  testWidgets('Settings on Android shows the update section (stage 4)', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1280, 800);
    tester.view.devicePixelRatio = 1.0;
    await tester.runAsync(() async {
      final handle = await MockServerHandle.start(MockState());
      await pumpAndroidShell(tester, handle.baseUrl);
      // Switch to the settings tab (index 4).
      // Scope lives below the shell's own context: read it from the brand
      // text the top bar renders inside the scope.
      final shellNav = ShellNavigationScope.maybeOf(
        tester.element(find.text('VELA')),
      )!;
      shellNav.selectTab(4);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.byType(SettingsPage), findsOneWidget);
      // The Android shell owns an UpdateController (APK installer behind
      // it); the section must be reachable, not a Windows-only feature.
      await waitUntil(tester, () => find.text('更新').evaluate().isNotEmpty);
      expect(find.text('更新'), findsOneWidget);
      expect(find.textContaining('检查更新'), findsWidgets);
      // Android wording, never the Windows helper's "exit and replace".
      expect(find.textContaining('退出并替换'), findsNothing);
      // Admin hint reflects the Android shell (browser-only).
      expect(find.textContaining('在顶部「管理」标签内'), findsNothing);
      await cleanShell(tester);
    });
  });

  testWidgets(
    'wide layout: tabs in the top bar, no bottom navigation, no admin tab',
    (tester) async {
      tester.view.physicalSize = const Size(1280, 800);
      tester.view.devicePixelRatio = 1.0;
      await tester.runAsync(() async {
        final handle = await MockServerHandle.start(
          MockState()
            ..libraries = [
              libJson(1, '库甲', 'movie'),
              libJson(2, '库乙', 'movie'),
            ],
        );
        await pumpAndroidShell(tester, handle.baseUrl);
        expect(find.byType(ShellBottomNav), findsNothing);
        expect(find.byType(ShellTabBar), findsOneWidget);
        // Four tabs, admin (3) absent, settings keeps its id 4.
        for (final i in [0, 1, 2, 4]) {
          expect(find.byKey(shellTabButtonKey(i)), findsOneWidget);
        }
        expect(find.byKey(shellTabButtonKey(3)), findsNothing);
        expect(find.text('管理'), findsNothing);
        // Side rail present on the left.
        expect(find.byKey(const ValueKey('library-side-rail')), findsOneWidget);
        expect(find.byKey(const ValueKey('library-top-rail')), findsNothing);
        // Tapping the top-bar tab switches to settings.
        await tester.tap(find.byKey(shellTabButtonKey(4)));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 100));
        expect(find.byType(SettingsPage), findsOneWidget);
        await cleanShell(tester);
      });
    },
  );

  testWidgets(
    'top-bar icon left of VELA hides/shows the whole side library rail',
    (tester) async {
      tester.view.physicalSize = const Size(1280, 800);
      tester.view.devicePixelRatio = 1.0;
      await tester.runAsync(() async {
        final handle = await MockServerHandle.start(
          MockState()
            ..libraries = [
              libJson(1, '库甲', 'movie'),
              libJson(2, '库乙', 'movie'),
            ],
        );
        await pumpAndroidShell(tester, handle.baseUrl);
        final toggle = find.byKey(const ValueKey('android-rail-toggle'));
        expect(toggle, findsOneWidget);
        expect(find.byIcon(Icons.view_sidebar), findsOneWidget);
        // 图标按钮在 VELA 字标左侧。
        expect(
          tester.getTopRight(toggle).dx,
          lessThanOrEqualTo(tester.getTopLeft(find.text('VELA')).dx),
        );
        expect(find.byKey(const ValueKey('library-side-rail')), findsOneWidget);

        // 点一下：整个左侧媒体库栏消失（不是收窄成图标栏）。
        await tester.tap(toggle);
        await tester.pump();
        expect(find.byKey(const ValueKey('library-side-rail')), findsNothing);
        expect(find.text('收起媒体库'), findsNothing);
        expect(find.byType(ShellTabBar), findsOneWidget);

        // 再点一下：恢复显示。
        await tester.tap(toggle);
        await tester.pump();
        expect(find.byKey(const ValueKey('library-side-rail')), findsOneWidget);
        await cleanShell(tester);
      });
    },
  );

  testWidgets('narrow layout: bottom navigation with four tabs, no admin', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(800, 1200);
    tester.view.devicePixelRatio = 1.0;
    await tester.runAsync(() async {
      final handle = await MockServerHandle.start(
        MockState()
          ..libraries = [libJson(1, '库甲', 'movie'), libJson(2, '库乙', 'movie')],
      );
      await pumpAndroidShell(tester, handle.baseUrl);
      expect(find.byType(ShellBottomNav), findsOneWidget);
      expect(
        find.byType(ShellTabBar),
        findsNothing,
        reason: 'top bar drops tabs when a bottom bar exists',
      );
      for (final i in [0, 1, 2, 4]) {
        expect(find.byKey(shellTabButtonKey(i)), findsOneWidget);
      }
      expect(find.byKey(shellTabButtonKey(3)), findsNothing);
      expect(find.text('管理'), findsNothing);
      // Library strip on top, no side rail, and no side-rail toggle in the bar.
      expect(find.byKey(const ValueKey('library-top-rail')), findsOneWidget);
      expect(find.byKey(const ValueKey('library-side-rail')), findsNothing);
      expect(find.byKey(const ValueKey('android-rail-toggle')), findsNothing);
      await tester.tap(find.byKey(shellTabButtonKey(4)));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.byType(SettingsPage), findsOneWidget);
      await cleanShell(tester);
    });
  });
}
