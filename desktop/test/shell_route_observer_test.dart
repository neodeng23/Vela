import 'dart:convert';
import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:media_kit/media_kit.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/pages/home_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/route_observer.dart';
import 'package:vela_desktop/shell.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/shell_navigation.dart';

void installMediaKitVideoChannelMock() {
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

void installPluginChannelMocks() {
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
    'region': 'west',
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

Future<void> _serveMockApi(HttpRequest req) async {
  try {
    await req.drain<void>();
    final path = req.uri.path;
    Object? payload;
    if (path == '/api/libraries') {
      payload = {'items': _mockLibraries};
    } else if (path == '/api/works') {
      payload = {'items': <dynamic>[], 'total': 0, 'page': 1, 'limit': 60};
    } else if (path == '/api/continue' ||
        path == '/api/tags' ||
        path == '/api/jobs' ||
        path == '/api/settings' ||
        path == '/api/unmatched' ||
        path == '/api/persons' ||
        path == '/api/scrape/sources' ||
        path == '/api/scrape/routing') {
      payload = {'items': <dynamic>[]};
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

class _RouteAwareProbe extends StatefulWidget {
  const _RouteAwareProbe({
    required this.onObserver,
    required this.onPushNext,
    required this.onPopNext,
  });

  final ValueChanged<RouteObserver<PageRoute<dynamic>>?> onObserver;
  final VoidCallback onPushNext;
  final VoidCallback onPopNext;

  @override
  State<_RouteAwareProbe> createState() => _RouteAwareProbeState();
}

class _RouteAwareProbeState extends State<_RouteAwareProbe> with RouteAware {
  RouteObserver<PageRoute<dynamic>>? _obs;
  PageRoute<dynamic>? _route;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final modal = ModalRoute.of(context);
    final route = modal is PageRoute<dynamic> ? modal : null;
    final obs = pageRouteObserverOf(context);
    if (!identical(route, _route) || !identical(obs, _obs)) {
      final oldObs = _obs;
      final oldRoute = _route;
      if (oldObs != null && oldRoute != null) oldObs.unsubscribe(this);
      _obs = obs;
      _route = route;
      if (obs != null && route != null) obs.subscribe(this, route);
      widget.onObserver(obs);
    }
  }

  @override
  void didPushNext() => widget.onPushNext();

  @override
  void didPopNext() => widget.onPopNext();

  @override
  void dispose() {
    final obs = _obs;
    final route = _route;
    if (obs != null && route != null) obs.unsubscribe(this);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return const Scaffold(body: Center(child: Text('route-aware-probe')));
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() async {
    HttpOverrides.global = null;
    installMediaKitVideoChannelMock();
    installPluginChannelMocks();
    try {
      MediaKit.ensureInitialized();
    } catch (_) {}
  });

  testWidgets('pageRouteObserverOf returns each Navigator own observer', (
    tester,
  ) async {
    final obsA = RouteObserver<PageRoute<dynamic>>();
    final obsB = RouteObserver<PageRoute<dynamic>>();
    RouteObserver<PageRoute<dynamic>>? foundA;
    RouteObserver<PageRoute<dynamic>>? foundB;
    RouteObserver<PageRoute<dynamic>>? foundPlain = obsA;

    await tester.pumpWidget(
      Directionality(
        textDirection: TextDirection.ltr,
        child: Row(
          children: [
            Expanded(
              child: Navigator(
                observers: [obsA],
                onGenerateRoute: (_) => MaterialPageRoute<void>(
                  builder: (ctx) {
                    foundA = pageRouteObserverOf(ctx);
                    return const SizedBox();
                  },
                ),
              ),
            ),
            Expanded(
              child: Navigator(
                observers: [obsB],
                onGenerateRoute: (_) => MaterialPageRoute<void>(
                  builder: (ctx) {
                    foundB = pageRouteObserverOf(ctx);
                    return const SizedBox();
                  },
                ),
              ),
            ),
            Expanded(
              child: Navigator(
                onGenerateRoute: (_) => MaterialPageRoute<void>(
                  builder: (ctx) {
                    foundPlain = pageRouteObserverOf(ctx);
                    return const SizedBox();
                  },
                ),
              ),
            ),
          ],
        ),
      ),
    );
    await tester.pump();

    expect(identical(foundA, obsA), isTrue);
    expect(identical(foundB, obsB), isTrue);
    expect(identical(foundA, foundB), isFalse);
    expect(foundPlain, isNull);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'ShellPage mounts inner Navigator observer without root dual-mount assertion',
    (tester) async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) {
        _serveMockApi(req);
      });
      final base = 'http://127.0.0.1:${server.port}';
      final tempDir = Directory.systemTemp.createTempSync('vela_shell_obs_');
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
      addTearDown(tester.view.reset);
      tester.view.physicalSize = const Size(1440, 900);
      tester.view.devicePixelRatio = 1.0;

      Object? bodyError;
      StackTrace? bodyStack;
      try {
        await tester
            .runAsync(() async {
              try {
                // 与修复后的 main.dart 完全一致：根 MaterialApp 不传 navigatorObservers。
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

                final deadline = DateTime.now().add(
                  const Duration(seconds: 10),
                );
                while (DateTime.now().isBefore(deadline) &&
                    find.byType(HomePage).evaluate().isEmpty) {
                  await Future<void>.delayed(const Duration(milliseconds: 100));
                  await tester.pump(const Duration(milliseconds: 100));
                }
                await _pumpReal(tester, 800);

                expect(
                  tester.takeException(),
                  isNull,
                  reason: '修复前双挂载同一全局 observer 必抛 observer.navigator == null',
                );

                final app = tester.widget<MaterialApp>(
                  find.byType(MaterialApp).first,
                );
                expect(app.navigatorObservers, isEmpty);
                expect(find.byType(IndexedStack), findsWidgets);
                expect(find.byType(HomePage), findsOneWidget);

                // 冷启动只挂载已访问的首页 tab Navigator（懒挂载，其余 tab 尚未访问）。
                final innerNavFinder = find.descendant(
                  of: find.byType(ShellPage),
                  matching: find.byType(Navigator),
                );
                expect(innerNavFinder, findsOneWidget);
                final mountedNavFinder = find.descendant(
                  of: find.byType(ShellPage),
                  matching: find.byType(Navigator, skipOffstage: false),
                  skipOffstage: false,
                );
                expect(mountedNavFinder, findsOneWidget);
                final innerNav = tester.widget<Navigator>(innerNavFinder);
                final routeObservers = innerNav.observers
                    .whereType<RouteObserver<PageRoute<dynamic>>>()
                    .toList();
                expect(routeObservers, hasLength(1));
                final shellObserver = routeObservers.single;

                final navState = tester.state<NavigatorState>(innerNavFinder);
                final seenObservers = <RouteObserver<PageRoute<dynamic>>?>[];
                var pushNextCount = 0;
                var popNextCount = 0;

                navState.push(
                  MaterialPageRoute<void>(
                    builder: (_) => _RouteAwareProbe(
                      onObserver: seenObservers.add,
                      onPushNext: () => pushNextCount++,
                      onPopNext: () => popNextCount++,
                    ),
                  ),
                );
                await _pumpReal(tester, 500);
                expect(tester.takeException(), isNull);
                expect(seenObservers, isNotEmpty);
                expect(identical(seenObservers.last, shellObserver), isTrue);

                // 再压一层详情路由：壳自己的 RouteObserver 通知下层 didPushNext。
                navState.push(
                  MaterialPageRoute<void>(
                    builder: (_) => const Scaffold(
                      body: Center(child: Text('detail-page-probe')),
                    ),
                  ),
                );
                await _pumpReal(tester, 400);
                expect(pushNextCount, 1);
                expect(tester.takeException(), isNull);

                // 返回上一层：壳自己的 RouteObserver 通知下层 didPopNext。
                navState.pop();
                await _pumpReal(tester, 400);
                expect(popNextCount, 1);
                expect(tester.takeException(), isNull);

                // 再弹回壳根路由：5-tab 容器与首页仍在。
                navState.pop();
                await _pumpReal(tester, 600);
                expect(
                  find.byType(HomePage, skipOffstage: false),
                  findsOneWidget,
                );
                expect(
                  find.byType(IndexedStack, skipOffstage: false),
                  findsWidgets,
                );
                expect(tester.takeException(), isNull);

                // 切到内容 tab：挂载第 2 个 Navigator，且 observer 与首页不共享实例。
                await tester.tap(find.byKey(shellTabButtonKey(1)));
                final tabDeadline = DateTime.now().add(
                  const Duration(seconds: 10),
                );
                while (DateTime.now().isBefore(tabDeadline) &&
                    find.byType(FoldersPage).evaluate().isEmpty) {
                  await Future<void>.delayed(const Duration(milliseconds: 100));
                  await tester.pump(const Duration(milliseconds: 100));
                }
                await _pumpReal(tester, 600);
                expect(tester.takeException(), isNull);
                expect(find.byType(FoldersPage), findsOneWidget);
                expect(
                  find.byType(HomePage, skipOffstage: false),
                  findsOneWidget,
                );
                // 可见子树只有当前 tab 的 Navigator；未销毁的全部挂载 Navigator 为 2 个。
                expect(innerNavFinder, findsOneWidget);
                expect(mountedNavFinder, findsNWidgets(2));

                final contentNav = tester.widget<Navigator>(innerNavFinder);
                final contentObservers = contentNav.observers
                    .whereType<RouteObserver<PageRoute<dynamic>>>()
                    .toList();
                expect(contentObservers, hasLength(1));
                expect(
                  identical(contentObservers.single, shellObserver),
                  isFalse,
                );

                // 切回首页：首页可见且无异常。
                await tester.tap(find.byKey(shellTabButtonKey(0)));
                await _pumpReal(tester, 600);
                expect(find.byType(HomePage), findsOneWidget);
                expect(tester.takeException(), isNull);
              } catch (e, st) {
                bodyError = e;
                bodyStack = st;
              } finally {
                // 无论成败都在 runAsync 内卸载 ShellPage 并关闭本地 server，
                // 避免失败路径残留挂载状态或真实 IO 句柄。
                try {
                  await tester.pumpWidget(const SizedBox.shrink());
                  await _pumpReal(tester, 400);
                } catch (_) {}
                await server.close(force: true);
              }
            })
            .timeout(const Duration(seconds: 45));
      } finally {
        server.close(force: true);
      }

      expect(tester.takeException(), isNull);
      if (bodyError != null) {
        Error.throwWithStackTrace(bodyError!, bodyStack!);
      }
    },
  );
}
