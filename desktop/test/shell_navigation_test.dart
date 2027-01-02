import 'dart:async';
import 'dart:convert';
import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:media_kit/media_kit.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/pages/admin_nav.dart';
import 'package:vela_desktop/pages/admin_page.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/pages/home_page.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/shell.dart';
import 'package:vela_desktop/shell_navigation.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';

void _installMediaKitVideoChannelMock() {
  const channelName = 'com.alexmercerind/media_kit_video';
  const codec = StandardMethodCodec();
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  messenger.setMockMethodCallHandler(const MethodChannel(channelName), (
    call,
  ) async {
    if (call.method == 'VideoOutputManager.Create') {
      final args = (call.arguments as Map).cast<String, dynamic>();
      final handle = int.parse('${args['handle']}');
      Future<void>.delayed(const Duration(milliseconds: 30), () {
        final payload = codec.encodeMethodCall(
          MethodCall('VideoOutput.Resize', {
            'handle': handle,
            'id': 9001,
            'rect': {'left': 0, 'top': 0, 'width': 1280, 'height': 720},
          }),
        );
        messenger.handlePlatformMessage(channelName, payload, (data) {});
      });
    }
    return null;
  });
}

void _installPluginChannelMocks() {
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  messenger.setMockMethodCallHandler(const MethodChannel('window_manager'), (
    call,
  ) async {
    switch (call.method) {
      case 'isMaximized':
      case 'isFullScreen':
      case 'isMinimized':
      case 'isPreventClose':
      case 'isResizable':
      case 'isMovable':
      case 'isMinimizable':
      case 'isClosable':
      case 'isMaximizable':
      case 'isAlwaysOnTop':
      case 'isVisibleOnAllWorkspaces':
      case 'isDockable':
      case 'isSkipTaskbar':
      case 'hasShadow':
        return false;
      case 'isFocused':
      case 'isVisible':
        return true;
      case 'getBounds':
        return <String, double>{
          'x': 0.0,
          'y': 0.0,
          'width': 1440.0,
          'height': 900.0,
        };
      case 'getId':
      case 'getTitleBarHeight':
        return 32;
      case 'getOpacity':
        return 1.0;
      case 'getTitle':
        return 'Vela';
      default:
        return null;
    }
  });
  messenger.setMockMethodCallHandler(
    const MethodChannel('dev.fluttercommunity.plus/package_info'),
    (call) async {
      if (call.method == 'getAll') {
        return <String, dynamic>{
          'appName': 'Vela',
          'packageName': 'com.vela.desktop',
          'version': '0.0.2',
          'buildNumber': '2',
          'buildSignature': '',
        };
      }
      return null;
    },
  );
}

const _mockLibraries = [
  {
    'id': 1,
    'name': '电影',
    'kind': 'movie',
    'source': 'local',
    'video_count': 10,
    'matched_count': 10,
    'unmatched_count': 0,
    'root_path': 'D:/Movies',
    'scan_settings': <String, dynamic>{},
    'region': '',
  },
  {
    'id': 2,
    'name': '剧集',
    'kind': 'series',
    'source': 'local',
    'video_count': 20,
    'matched_count': 20,
    'unmatched_count': 0,
    'root_path': 'D:/Series',
    'scan_settings': <String, dynamic>{},
    'region': '',
  },
];

const _mockWorkCard = {
  'id': 101,
  'kind': 'movie',
  'title': '测试影片',
  'year': 2024,
  'jav_number': '',
  'rating': 7.5,
  'rating_source': 'tmdb',
  'duration_sec': 6000,
  'cover_shape': 'portrait',
  'poster_id': 0,
  'poster': '',
  'position_sec': 0,
  'progress_duration': 0,
  'finished': false,
};

const _mockWorkDetail = {
  'id': 101,
  'kind': 'movie',
  'title': '测试影片',
  'original_title': '',
  'year': 2024,
  'release_date': '2024-01-02',
  'duration_sec': 6000,
  'synopsis': '简短测试简介',
  'critic_rating': 7.5,
  'critic_rating_source': 'tmdb',
  'jav_number': '',
  'maker': '',
  'label': '',
  'director': '',
  'series_name': '',
  'release_family': '',
  'region': '',
  'region_label': '',
  'cover_shape': 'portrait',
  'genres': <dynamic>[],
  'persons': <dynamic>[],
  'tags': <dynamic>[],
  'images': <dynamic>[],
  'files': <dynamic>[],
  'progress': null,
  'series_id': 0,
  'season_number': 0,
  'episode_number': 0,
  'category_path': '',
  'category_label': '',
  'library_id': 1,
  'library_name': '电影',
  'library_kind': 'movie',
};

Future<void> _serveMockApi(HttpRequest req) async {
  try {
    await req.drain<void>();
    final path = req.uri.path;
    Object? payload;
    if (path == '/api/libraries') {
      payload = {'items': _mockLibraries};
    } else if (path == '/api/works') {
      payload = {
        'items': [_mockWorkCard],
        'total': 1,
        'page': 1,
        'limit': 60,
      };
    } else if (RegExp(r'^/api/works/\d+$').hasMatch(path)) {
      payload = _mockWorkDetail;
    } else if (path == '/api/sync/status') {
      payload = {
        'running': false,
        'paused': false,
        'base_url': '',
        'last_sync_at': '',
      };
    } else if (RegExp(r'^/api/libraries/\d+/categories$').hasMatch(path)) {
      payload = {'items': <dynamic>[]};
    } else if (RegExp(r'^/api/libraries/\d+/folders$').hasMatch(path)) {
      final libId = int.parse(path.split('/')[3]);
      payload = {
        'library_id': libId,
        'library_name': '库$libId',
        'path': '',
        'segments': <dynamic>[],
        'dirs': <dynamic>[],
        'files': <dynamic>[],
      };
    } else if (path == '/api/scrape/routing') {
      payload = <String, dynamic>{};
    } else if (path == '/api/continue' ||
        path == '/api/tags' ||
        path == '/api/jobs' ||
        path == '/api/settings' ||
        path == '/api/unmatched' ||
        path == '/api/persons' ||
        path == '/api/scrape/sources') {
      payload = {'items': <dynamic>[]};
    } else if (req.method != 'GET') {
      payload = {'ok': true};
    } else {
      payload = {'items': <dynamic>[]};
    }

    final bytes = utf8.encode(jsonEncode(payload));
    req.response
      ..statusCode = HttpStatus.ok
      ..headers.contentType = ContentType.json
      ..headers.set('Cache-Control', 'no-store')
      ..headers.contentLength = bytes.length
      ..add(bytes);
    await req.response.close();
  } catch (_) {
    try {
      await req.response.close();
    } catch (_) {}
  }
}

Future<void> _pumpReal(WidgetTester tester, int ms) async {
  final end = DateTime.now().add(Duration(milliseconds: ms));
  while (DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 100));
    await tester.pump(const Duration(milliseconds: 100));
  }
  await tester.pump();
}

Future<void> _waitFor(WidgetTester tester, bool Function() cond) async {
  final deadline = DateTime.now().add(const Duration(seconds: 10));
  while (DateTime.now().isBefore(deadline) && !cond()) {
    await Future<void>.delayed(const Duration(milliseconds: 100));
    await tester.pump(const Duration(milliseconds: 100));
  }
  await tester.pump();
}

Future<({HttpServer server, String base, ApiClient api})>
_startMockEnv() async {
  final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  server.listen((req) {
    _serveMockApi(req);
  });
  final base = 'http://127.0.0.1:${server.port}';
  final tempDir = Directory.systemTemp.createTempSync('vela_shell_nav_');
  DesktopStateStore.debugPathOverride =
      '${tempDir.path}${Platform.pathSeparator}desktop_state.json';
  PlayerPrefs.debugPathOverride =
      '${tempDir.path}${Platform.pathSeparator}player_prefs.json';
  PlayerPrefs.resetForTesting();

  addTearDown(() {
    DesktopStateStore.debugPathOverride = null;
    PlayerPrefs.debugPathOverride = null;
    PlayerPrefs.resetForTesting();
    try {
      if (tempDir.existsSync()) tempDir.deleteSync(recursive: true);
    } catch (_) {}
  });
  final api = ApiClient(base);
  addTearDown(api.close);
  return (server: server, base: base, api: api);
}

Future<void> _pumpShell(WidgetTester tester, String base) async {
  await tester.pumpWidget(
    MaterialApp(
      title: 'Vela',
      theme: buildVelaTheme(),
      home: ShellPage(
        config: AppConfig(mode: AppMode.connect, baseUrl: base),
        onResetConfig: () async {},
      ),
    ),
  );
  await _waitFor(tester, () => find.byType(HomePage).evaluate().isNotEmpty);
  await _pumpReal(tester, 800);
}

Future<void> _cleanUpShell(WidgetTester tester, HttpServer server) async {
  try {
    await tester.pumpWidget(const SizedBox.shrink());
    await _pumpReal(tester, 400);
  } catch (_) {}
  await server.close(force: true);
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() async {
    HttpOverrides.global = null;
    _installMediaKitVideoChannelMock();
    _installPluginChannelMocks();
    try {
      MediaKit.ensureInitialized();
    } catch (_) {}
  });

  testWidgets('进详情切顶栏再切回详情保留 + 返回只 pop 当前 tab', (tester) async {
    final env = await _startMockEnv();
    final server = env.server;
    final api = env.api;
    addTearDown(tester.view.reset);
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;

    Object? bodyError;
    StackTrace? bodyStack;
    try {
      await tester
          .runAsync(() async {
            try {
              await _pumpShell(tester, env.base);
              expect(tester.takeException(), isNull);
              expect(find.byType(HomePage), findsOneWidget);

              final shellNav = ShellNavigationScope.maybeOf(
                tester.element(find.byKey(shellTabButtonKey(0))),
              )!;
              expect(shellNav.currentTab, ShellNavigation.homeTabIndex);
              expect(shellNav.canPopCurrent, isFalse);

              // 切到内容 tab：懒挂载内容栈并显示 FoldersPage。
              await tester.tap(find.byKey(shellTabButtonKey(1)));
              await _waitFor(
                tester,
                () => find.byType(FoldersPage).evaluate().isNotEmpty,
              );
              await _pumpReal(tester, 600);
              expect(tester.takeException(), isNull);
              expect(find.byType(FoldersPage), findsOneWidget);

              // 在内容 tab 自己的 Navigator 上 push 真实作品详情页。
              unawaited(
                Navigator.of(tester.element(find.byType(FoldersPage))).push(
                  velaPageRoute<void>(
                    builder: (_) =>
                        WorkDetailPage(api: api, workId: 101, title: '测试影片'),
                  ),
                ),
              );
              await _waitFor(
                tester,
                () =>
                    find.widgetWithText(TextButton, '首页').evaluate().isNotEmpty,
              );
              await _pumpReal(tester, 600);
              expect(tester.takeException(), isNull);
              expect(find.byType(WorkDetailPage), findsOneWidget);
              expect(find.widgetWithText(TextButton, '首页'), findsOneWidget);
              expect(shellNav.canPopCurrent, isTrue);

              // 切到顶栏首页：首页显示，详情页保留在内容 tab 栈内（不销毁、不可见）。
              await tester.tap(find.byKey(shellTabButtonKey(0)));
              await _pumpReal(tester, 600);
              expect(tester.takeException(), isNull);
              expect(find.byType(HomePage), findsOneWidget);
              expect(
                find.byType(WorkDetailPage, skipOffstage: false),
                findsOneWidget,
              );
              expect(find.byType(WorkDetailPage), findsNothing);

              // 切回内容 tab：详情页原样回来，且本 tab 栈仍可 pop。
              await tester.tap(find.byKey(shellTabButtonKey(1)));
              await _pumpReal(tester, 600);
              expect(tester.takeException(), isNull);
              expect(find.byType(WorkDetailPage), findsOneWidget);
              expect(
                Navigator.of(
                  tester.element(find.byType(WorkDetailPage)),
                ).canPop(),
                isTrue,
              );
              expect(shellNav.canPopCurrent, isTrue);

              // 详情页面包屑「首页」→ goHome()：切回首页 tab 并回首页根路由。
              await tester.tap(find.widgetWithText(TextButton, '首页'));
              await _pumpReal(tester, 600);
              expect(tester.takeException(), isNull);
              expect(find.byType(HomePage), findsOneWidget);
              expect(shellNav.currentTab, ShellNavigation.homeTabIndex);

              // 顶栏返回按钮只 pop 当前 tab 的栈。
              await tester.tap(find.byKey(shellTabButtonKey(1)));
              await _pumpReal(tester, 600);
              shellNav.popToRoot(1);
              await _pumpReal(tester, 600);
              expect(shellNav.currentTab, 1);
              expect(shellNav.canPopCurrent, isFalse);
              expect(find.byType(VelaBackButton), findsNothing);

              unawaited(
                Navigator.of(tester.element(find.byType(FoldersPage))).push(
                  velaPageRoute<void>(
                    builder: (_) =>
                        const Scaffold(body: Center(child: Text('占位详情'))),
                  ),
                ),
              );
              await _pumpReal(tester, 600);
              expect(tester.takeException(), isNull);
              expect(find.text('占位详情'), findsOneWidget);
              expect(shellNav.canPopCurrent, isTrue);
              expect(find.byType(VelaBackButton), findsOneWidget);

              await tester.tap(find.byType(VelaBackButton));
              // 退场动画约 450ms 且首帧只记录起始时间：循环推进直到路由真正移出 Overlay。
              final backDeadline = DateTime.now().add(
                const Duration(seconds: 5),
              );
              while (DateTime.now().isBefore(backDeadline) &&
                  find
                      .text('占位详情', skipOffstage: false)
                      .evaluate()
                      .isNotEmpty) {
                await Future<void>.delayed(const Duration(milliseconds: 20));
                await tester.pump(const Duration(milliseconds: 50));
              }
              expect(tester.takeException(), isNull);
              expect(find.text('占位详情', skipOffstage: false), findsNothing);
              expect(shellNav.canPopCurrent, isFalse);
              expect(find.byType(VelaBackButton), findsNothing);
              expect(
                Navigator.of(tester.element(find.byType(FoldersPage))).canPop(),
                isFalse,
              );
            } catch (e, st) {
              bodyError = e;
              bodyStack = st;
            } finally {
              await _cleanUpShell(tester, server);
            }
          })
          .timeout(const Duration(seconds: 60));
    } finally {
      await server.close(force: true);
    }

    expect(tester.takeException(), isNull);
    if (bodyError != null) {
      Error.throwWithStackTrace(bodyError!, bodyStack!);
    }
  }, timeout: const Timeout(Duration(minutes: 2)));

  testWidgets('壳左栏与管理导航槽位互斥（无双左栏）', (tester) async {
    final env = await _startMockEnv();
    final server = env.server;
    addTearDown(tester.view.reset);
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;

    Object? bodyError;
    StackTrace? bodyStack;
    try {
      await tester
          .runAsync(() async {
            try {
              await _pumpShell(tester, env.base);
              expect(tester.takeException(), isNull);

              const sideLibraryKey = ValueKey('library-side-rail');
              const sideAdminKey = ValueKey('admin-side-rail');
              const topLibraryKey = ValueKey('library-top-rail');
              const topAdminKey = ValueKey('admin-top-rail');

              // 宽屏首页：只显示媒体库侧栏，不显示壳管理侧栏。
              expect(find.byKey(sideLibraryKey), findsOneWidget);
              expect(find.byKey(sideAdminKey), findsNothing);

              // 切到管理 tab：只显示壳管理侧栏，媒体库侧栏完全卸载。
              await tester.tap(find.byKey(shellTabButtonKey(3)));
              await _waitFor(
                tester,
                () => find.byType(AdminPage).evaluate().isNotEmpty,
              );
              await _pumpReal(tester, 600);
              expect(tester.takeException(), isNull);
              expect(find.byType(AdminPage), findsOneWidget);
              expect(find.byKey(sideAdminKey), findsOneWidget);
              expect(find.byKey(sideLibraryKey), findsNothing);

              final adminPageElement = tester.element(find.byType(AdminPage));
              final adminCtrl = AdminNavScope.maybeOf(adminPageElement)!;
              expect(adminCtrl.currentTab, 'overview');

              // 通过壳管理侧栏切换管理子页：控制器与子页同步更新。
              await tester.tap(find.byKey(adminNavItemKey('libraries')));
              await _pumpReal(tester, 600);
              expect(adminCtrl.currentTab, 'libraries');
              expect(
                find.descendant(
                  of: find.byType(AdminPage),
                  matching: find.text('新增媒体库'),
                ),
                findsOneWidget,
              );
              expect(tester.takeException(), isNull);

              await tester.tap(find.byKey(adminNavItemKey('overview')));
              await _waitFor(
                tester,
                () => find
                    .descendant(
                      of: find.byType(AdminPage),
                      matching: find.text('仪表盘'),
                    )
                    .evaluate()
                    .isNotEmpty,
              );
              expect(adminCtrl.currentTab, 'overview');
              expect(
                find.descendant(
                  of: find.byType(AdminPage),
                  matching: find.text('仪表盘'),
                ),
                findsOneWidget,
              );
              expect(tester.takeException(), isNull);

              await tester.tap(find.byKey(adminNavItemKey('settings')));
              await _waitFor(
                tester,
                () => find
                    .descendant(
                      of: find.byType(AdminPage),
                      matching: find.text('服务端设置'),
                    )
                    .evaluate()
                    .isNotEmpty,
              );
              expect(adminCtrl.currentTab, 'settings');
              expect(
                find.descendant(
                  of: find.byType(AdminPage),
                  matching: find.text('服务端设置'),
                ),
                findsOneWidget,
              );
              expect(tester.takeException(), isNull);

              // 窄屏（<900）：管理 tab 只显示顶部单行横向滚动管理导航。
              tester.view.physicalSize = const Size(800, 900);
              tester.view.devicePixelRatio = 1.0;
              await _pumpReal(tester, 600);
              expect(tester.takeException(), isNull);

              final topAdminFinder = find.byKey(topAdminKey);
              expect(topAdminFinder, findsOneWidget);
              expect(find.byKey(topLibraryKey), findsNothing);
              expect(find.byKey(sideLibraryKey), findsNothing);
              expect(find.byKey(sideAdminKey), findsNothing);

              final scrollFinder = find.descendant(
                of: topAdminFinder,
                matching: find.byType(SingleChildScrollView),
              );
              expect(scrollFinder, findsOneWidget);
              expect(
                tester
                    .widget<SingleChildScrollView>(scrollFinder)
                    .scrollDirection,
                Axis.horizontal,
              );
              expect(
                find.descendant(
                  of: topAdminFinder,
                  matching: find.byType(Wrap),
                ),
                findsNothing,
              );

              final itemInkWells = find.descendant(
                of: topAdminFinder,
                matching: find.byType(InkWell),
              );
              expect(itemInkWells, findsNWidgets(kAdminFlatTabs.length));
              final firstDy = tester.getTopLeft(itemInkWells.first).dy;
              for (var i = 0; i < kAdminFlatTabs.length; i++) {
                expect(
                  tester.getTopLeft(itemInkWells.at(i)).dy,
                  closeTo(firstDy, 0.5),
                );
              }

              // 窄屏切回首页 tab：恢复顶部媒体库栏，顶部管理栏消失。
              await tester.tap(find.byKey(shellTabButtonKey(0)));
              await _pumpReal(tester, 600);
              expect(find.byKey(topLibraryKey), findsOneWidget);
              expect(topAdminFinder, findsNothing);
              expect(find.byType(HomePage), findsOneWidget);
              expect(tester.takeException(), isNull);

              // 恢复宽屏尺寸。
              tester.view.physicalSize = const Size(1440, 900);
              tester.view.devicePixelRatio = 1.0;
              await _pumpReal(tester, 300);
              expect(tester.takeException(), isNull);
            } catch (e, st) {
              bodyError = e;
              bodyStack = st;
            } finally {
              await _cleanUpShell(tester, server);
            }
          })
          .timeout(const Duration(seconds: 60));
    } finally {
      await server.close(force: true);
    }

    expect(tester.takeException(), isNull);
    if (bodyError != null) {
      Error.throwWithStackTrace(bodyError!, bodyStack!);
    }
  }, timeout: const Timeout(Duration(minutes: 2)));
  testWidgets('Esc = 返回：顶部出现返回箭头时 Esc pop 当前 tab；根路由上 Esc 无动作', (tester) async {
    final env = await _startMockEnv();
    final server = env.server;
    addTearDown(tester.view.reset);
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;

    Object? bodyError;
    StackTrace? bodyStack;
    try {
      await tester
          .runAsync(() async {
            try {
              await _pumpShell(tester, env.base);
              expect(tester.takeException(), isNull);
              final shellNav = ShellNavigationScope.maybeOf(
                tester.element(find.byKey(shellTabButtonKey(0))),
              )!;

              // 根路由没有返回箭头：Esc 什么也不做。
              await tester.sendKeyEvent(LogicalKeyboardKey.escape);
              await _pumpReal(tester, 200);
              expect(tester.takeException(), isNull);
              expect(shellNav.canPopCurrent, isFalse);

              // 内容 tab 进详情页：顶栏出现返回箭头 → Esc 等同点它。
              await tester.tap(find.byKey(shellTabButtonKey(1)));
              await _waitFor(
                tester,
                () => find.byType(FoldersPage).evaluate().isNotEmpty,
              );
              await _pumpReal(tester, 400);
              unawaited(
                Navigator.of(tester.element(find.byType(FoldersPage))).push(
                  velaPageRoute<void>(
                    builder: (_) =>
                        const Scaffold(body: Center(child: Text('占位详情'))),
                  ),
                ),
              );
              await _waitFor(
                tester,
                () => find.text('占位详情').evaluate().isNotEmpty,
              );
              await _pumpReal(tester, 300);
              expect(shellNav.canPopCurrent, isTrue);
              expect(find.byType(VelaBackButton), findsOneWidget);

              await tester.sendKeyEvent(LogicalKeyboardKey.escape);
              final deadline = DateTime.now().add(const Duration(seconds: 5));
              while (DateTime.now().isBefore(deadline) &&
                  find
                      .text('占位详情', skipOffstage: false)
                      .evaluate()
                      .isNotEmpty) {
                await Future<void>.delayed(const Duration(milliseconds: 20));
                await tester.pump(const Duration(milliseconds: 50));
              }
              expect(tester.takeException(), isNull);
              expect(find.text('占位详情', skipOffstage: false), findsNothing);
              expect(shellNav.canPopCurrent, isFalse);
              expect(find.byType(VelaBackButton), findsNothing);
            } catch (e, st) {
              bodyError = e;
              bodyStack = st;
            } finally {
              await _cleanUpShell(tester, server);
            }
          })
          .timeout(const Duration(seconds: 60));
    } finally {
      await server.close(force: true);
    }

    expect(tester.takeException(), isNull);
    if (bodyError != null) {
      Error.throwWithStackTrace(bodyError!, bodyStack!);
    }
  }, timeout: const Timeout(Duration(minutes: 2)));
}
