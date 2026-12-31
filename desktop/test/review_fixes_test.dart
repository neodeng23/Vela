import 'dart:async';
import 'dart:convert';
import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/library_scope.dart';
import 'package:vela_desktop/pages/admin_nav.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/pages/home_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/shell.dart';
import 'package:vela_desktop/shell_navigation.dart';
import 'package:vela_desktop/sync_controller.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';

Map<String, dynamic> libJson(int id, String name, String kind) => {
  'id': id,
  'name': name,
  'kind': kind,
  'source': 'local',
  'video_count': 10,
  'matched_count': 10,
  'unmatched_count': 0,
  'root_cid': '',
  'root_path': '',
  'scan_settings': <String, dynamic>{},
  'region': '',
};

Map<String, dynamic> _cardJson(int id, String title) => {
  'id': id,
  'kind': 'movie',
  'title': title,
  'year': 2025,
  'jav_number': '',
  'rating': 0,
  'duration_sec': 3600,
  'cover_shape': 'portrait',
  'poster_id': 0,
  'poster': '',
  'position_sec': 0,
  'progress_duration': 0,
  'finished': false,
};

class MockState {
  List<Map<String, dynamic>> libraries = [];
  List<Map<String, dynamic>> batchRequests = [];
  List<Map<String, String>> workRequests = [];
  bool slowAStarted = false;
  bool slowACompleted = false;
  // /api/cache/* fixtures (storage section tests).
  int cachePlaybackBytes = 0;
  int cacheThumbBytes = 0;
  List<String> cacheCleans = [];
  List<String> cacheCleanBodies = [];
  bool failCacheStats = false;

  Future<void> handle(HttpRequest req) async {
    final path = req.uri.path;
    final query = req.uri.queryParameters;
    Object? payload;
    try {
      if (path.startsWith('/image/')) {
        req.response.statusCode = HttpStatus.notFound;
        await req.response.close();
        return;
      }
      if (req.method == 'GET' && path == '/api/libraries') {
        payload = {'items': libraries};
      } else if (req.method == 'GET' && path == '/api/works') {
        workRequests.add(Map<String, String>.from(query));
        final lib = query['library'] ?? '';
        final q = query['q'] ?? '';
        if (q == 'a') {
          slowAStarted = true;
          await Future<void>.delayed(const Duration(milliseconds: 800));
          slowACompleted = true;
          payload = {
            'items': [_cardJson(901, '慢A结果')],
            'total': 1,
            'page': 1,
            'limit': 120,
          };
        } else if (q == 'ab') {
          await Future<void>.delayed(const Duration(milliseconds: 60));
          payload = {
            'items': [_cardJson(902, '快AB结果')],
            'total': 1,
            'page': 1,
            'limit': 120,
          };
        } else if (lib.split(',').contains('2') ||
            lib.split(',').contains('9')) {
          final id = lib.split(',').contains('9') ? 9 : 2;
          payload = {
            'items': [
              _cardJson(id * 100 + 1, '库${id}片A'),
              _cardJson(id * 100 + 2, '库${id}片B'),
            ],
            'total': 2,
            'page': 1,
            'limit': 120,
          };
        } else {
          payload = {
            'items': [_cardJson(101, '库1片A'), _cardJson(102, '库1片B')],
            'total': 2,
            'page': 1,
            'limit': 120,
          };
        }
      } else if (req.method == 'POST' && path == '/api/works/batch') {
        final raw = await utf8.decoder.bind(req).join();
        final body = jsonDecode(raw) as Map<String, dynamic>;
        batchRequests.add(body);
        final ids = (body['work_ids'] as List?) ?? const [];
        payload = {
          'failed': 0,
          'results': [
            for (final _ in ids) {'ok': true},
          ],
        };
      } else if (RegExp(r'^/api/libraries/\d+/folders$').hasMatch(path)) {
        final libId = int.parse(path.split('/')[3]);
        payload = {
          'library_id': libId,
          'library_name': '库$libId',
          'path': query['path'] ?? '',
          'segments': <dynamic>[],
          'dirs': <dynamic>[],
          'files': <dynamic>[],
        };
      } else if (path == '/api/sync/status') {
        payload = {
          'running': false,
          'paused': false,
          'base_url': '',
          'last_sync_at': '',
        };
      } else if (path == '/api/logs') {
        payload = {'lines': <dynamic>[], 'exists': false};
      } else if (path == '/api/cache/stats') {
        if (failCacheStats) {
          req.response.statusCode = HttpStatus.internalServerError;
          await req.response.close();
          return;
        }
        payload = {
          'playback_bytes': cachePlaybackBytes,
          'playback_files': 3,
          'image_thumbs_bytes': cacheThumbBytes,
          'image_thumb_files': 1,
          'max_bytes': 20 << 30,
          'image_thumbs_max_bytes': 1 << 30,
        };
      } else if (path == '/api/cache/clean') {
        cacheCleans.add(query.isEmpty ? path : '$path?${req.uri.query}');
        final body = await utf8.decodeStream(req);
        cacheCleanBodies.add(body);
        payload = {
          'target': 'playback',
          'removed_files': 3,
          'skipped_files': 0,
          'freed_bytes': cachePlaybackBytes,
          'remaining_bytes': 0,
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
        ..headers.contentLength = bytes.length
        ..add(bytes);
      await req.response.close();
    } catch (_) {
      try {
        await req.response.close();
      } catch (_) {}
    }
  }
}

Future<void> pumpReal(WidgetTester tester, int ms) async {
  final end = DateTime.now().add(Duration(milliseconds: ms));
  while (DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 40));
    await tester.pump(const Duration(milliseconds: 40));
  }
  await tester.pump();
}

Future<void> waitUntil(
  WidgetTester tester,
  bool Function() cond, {
  int timeoutMs = 10000,
}) async {
  final end = DateTime.now().add(Duration(milliseconds: timeoutMs));
  while (DateTime.now().isBefore(end)) {
    await tester.pump();
    if (cond()) return;
    await Future<void>.delayed(const Duration(milliseconds: 40));
  }
  await tester.pump();
}

void installChannelMocksForTest() {
  final messenger =
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  messenger.setMockMethodCallHandler(const MethodChannel('window_manager'), (
    call,
  ) async {
    if (call.method == 'isFocused' || call.method == 'isVisible') return true;
    if (call.method == 'getBounds') {
      return <String, double>{'x': 0, 'y': 0, 'width': 1440, 'height': 900};
    }
    if (call.method == 'getId' || call.method == 'getTitleBarHeight') return 32;
    if (call.method == 'getOpacity') return 1.0;
    if (call.method == 'getTitle') return 'Vela';
    return null;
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
  messenger.setMockMethodCallHandler(
    const MethodChannel('com.alexmercerind/media_kit_video'),
    (call) async => null,
  );
}

void _setupPaths() {
  final dir = Directory.systemTemp.createTempSync('vela_fix_test_');
  DesktopStateStore.debugPathOverride =
      '${dir.path}${Platform.pathSeparator}desktop_state.json';
  PlayerPrefs.debugPathOverride =
      '${dir.path}${Platform.pathSeparator}player_prefs.json';
  PlayerPrefs.resetForTesting();
  addTearDown(() {
    DesktopStateStore.debugPathOverride = null;
    PlayerPrefs.debugPathOverride = null;
    PlayerPrefs.resetForTesting();
    try {
      if (dir.existsSync()) dir.deleteSync(recursive: true);
    } catch (_) {}
  });
}

Future<({String base, ApiClient api, LibraryScope scope})> _makeScope(
  MockState mock,
  MockServerHandle handle,
) async {
  final api = ApiClient(handle.baseUrl);
  addTearDown(api.close);
  final scope = LibraryScope(api);
  addTearDown(scope.dispose);
  await scope.load();
  scope.clear();
  return (base: handle.baseUrl, api: api, scope: scope);
}

class MockServerHandle {
  MockServerHandle(this.server, this.baseUrl);
  final HttpServer server;
  final String baseUrl;

  static Future<MockServerHandle> start(MockState mock) async {
    final s = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    s.listen(mock.handle, onError: (_) {});
    addTearDown(() => s.close(force: true));
    return MockServerHandle(s, 'http://127.0.0.1:${s.port}');
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUpAll(() {
    HttpOverrides.global = null;
    installChannelMocksForTest();
  });

  test('PlayerPrefs.save 未加载时保留磁盘偏好，不被默认值覆盖', () async {
    _setupPaths();
    final path = PlayerPrefs.debugPathOverride!;
    await File(path).writeAsString(
      jsonEncode({
        'volume': 0.42,
        'muted': false,
        'rate': 1.25,
        'subtitleSize': 30,
        'subtitleColor': '#ffee00',
        'subtitleBackground': 'rgba(0,0,0,0.4)',
        'rememberTracks': false,
        'defaultSubtitleLanguage': 'ja',
      }),
    );
    PlayerPrefs.resetForTesting(); // 模拟本次会话还没打开过播放器

    await PlayerPrefs.save();
    final saved = jsonDecode(await File(path).readAsString()) as Map;
    expect(saved['volume'], closeTo(0.42, 1e-6));
    expect(saved['rate'], closeTo(1.25, 1e-6));
    expect(saved['subtitleSize'], 30);
    expect(saved['subtitleColor'], '#ffee00');
    expect(saved['rememberTracks'], false);
    expect(saved['defaultSubtitleLanguage'], 'ja');
  });

  test('SyncController 取消后保持 canceled 状态，下一次手动 runSync 正常开始', () async {
    // 假同步后端：run 挂起直到 cancel 或手动 finish
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    var running = false;
    var runCalls = 0;
    HttpResponse? pendingResp;
    var autoFinish = false;
    server.listen((req) async {
      final p = req.uri.path;
      await req.drain<void>();
      Map<String, dynamic> out;
      if (p == '/api/sync/status') {
        out = {
          'running': running,
          'paused': false,
          'base_url': 'http://example.invalid',
          'last_sync_at': '2026-12-29T00:00:00Z',
          'last_result': 'ok',
        };
      } else if (p == '/api/sync/run') {
        runCalls++;
        if (autoFinish) {
          running = false;
          out = {'ok': true, 'restart_required': false};
        } else {
          running = true;
          pendingResp = req.response;
          return; // 挂起，等 cancel 或 finish
        }
      } else if (p == '/api/sync/cancel') {
        running = false;
        final r = pendingResp;
        pendingResp = null;
        if (r != null) {
          r.headers.contentType = ContentType.json;
          r.write('{"ok":false,"canceled":true}');
          await r.close();
        }
        out = {'ok': true, 'canceled': true};
      } else {
        out = {'ok': true, 'running': false, 'restart_required': false};
      }
      req.response
        ..statusCode = 200
        ..headers.contentType = ContentType.json
        ..write(jsonEncode(out));
      await req.response.close();
    });

    final api = ApiClient('http://127.0.0.1:${server.port}');
    addTearDown(api.close);
    final c = SyncController();
    addTearDown(c.dispose);
    c.attach(api, restartLocalServer: () async {});
    await c.refresh();
    expect(c.canceled, isFalse);

    final run1 = c.runSync();
    while (!c.canCancel) {
      await Future<void>.delayed(const Duration(milliseconds: 30));
    }
    await c.cancel();
    await run1;
    expect(c.canceled, isTrue);
    expect(runCalls, 1);

    await c.refresh();
    expect(c.canceled, isTrue);

    autoFinish = true;
    await c.runSync();
    expect(c.canceled, isFalse);
    expect(runCalls, 2);
  });

  testWidgets('修复 D1：切库清空批量勾选，不会把上一库作品一起删除', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = MockState()
        ..libraries = [libJson(1, '库甲', 'movie'), libJson(2, '库乙', 'movie')];
      final handle = await MockServerHandle.start(mock);
      final env = await _makeScope(mock, handle);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: FoldersPage(api: env.api, scope: env.scope),
          ),
        ),
      );
      await waitUntil(tester, () => find.text('库1片A').evaluate().isNotEmpty);
      await tester.tap(find.byKey(const ValueKey('folders-batch-toggle')));
      await pumpReal(tester, 150);
      await tester.tap(find.text('全选当前'));
      await pumpReal(tester, 150);
      expect(find.text('已选 2 项'), findsOneWidget);

      await tester.tap(find.text('库乙').first);
      await waitUntil(tester, () => find.text('库2片A').evaluate().isNotEmpty);
      await pumpReal(tester, 200);

      // 勾选已清空：不再残留「已选 2 项」
      expect(find.text('已选 2 项'), findsNothing);
      final delBtn = tester.widget<FilledButton>(
        find.byKey(const ValueKey('folders-batch-delete')),
      );
      expect(delBtn.onPressed, isNull, reason: '清空勾选后删除按钮必须置灰');

      // 在库乙重新勾选后删除，只能带库乙的 ID
      await tester.tap(find.text('全选当前'));
      await pumpReal(tester, 100);
      await tester.tap(find.byKey(const ValueKey('folders-batch-delete')));
      await waitUntil(
        tester,
        () => find.widgetWithText(FilledButton, '删除').evaluate().isNotEmpty,
      );
      await pumpReal(tester, 100);
      await tester.tap(find.widgetWithText(FilledButton, '删除').last);
      await waitUntil(tester, () => mock.batchRequests.isNotEmpty);
      final ids = ((mock.batchRequests.single['work_ids'] as List?) ?? const [])
          .map((e) => '$e')
          .toSet();
      expect(ids, {'201', '202'});
      expect(tester.takeException(), isNull);
    });
  });

  testWidgets('修复 D1b：搜索/筛选变化同样清空批量勾选', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = MockState()..libraries = [libJson(1, '库甲', 'movie')];
      final handle = await MockServerHandle.start(mock);
      final env = await _makeScope(mock, handle);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: FoldersPage(api: env.api, scope: env.scope),
          ),
        ),
      );
      await waitUntil(tester, () => find.text('库1片A').evaluate().isNotEmpty);
      await tester.tap(find.byKey(const ValueKey('folders-batch-toggle')));
      await pumpReal(tester, 100);
      await tester.tap(find.text('全选当前'));
      await pumpReal(tester, 100);
      expect(find.text('已选 2 项'), findsOneWidget);

      await tester.enterText(
        find.byKey(const ValueKey('folders-works-search')),
        'xyz',
      );
      await pumpReal(tester, 700);
      expect(find.text('已选 2 项'), findsNothing);
      expect(mock.batchRequests, isEmpty);
      expect(tester.takeException(), isNull);
    });
  });

  testWidgets('修复 D6：切到 mixed 库排序回落 added 不抛 DropdownButton 越界', (
    tester,
  ) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = MockState()
        ..libraries = [libJson(1, 'JAV库', 'jav'), libJson(2, '混合库', 'mixed')];
      final handle = await MockServerHandle.start(mock);
      final env = await _makeScope(mock, handle);
      env.scope.selectOnly(1);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: FoldersPage(api: env.api, scope: env.scope),
          ),
        ),
      );
      await waitUntil(tester, () => find.text('库1片A').evaluate().isNotEmpty);
      final dd = find.byType(DropdownButton<String>).first;
      tester.widget<DropdownButton<String>>(dd).onChanged!('climax');
      await pumpReal(tester, 400);

      env.scope.selectOnly(2);
      await pumpReal(tester, 600);
      expect(tester.takeException(), isNull);
      final ddAfter = tester.widget<DropdownButton<String>>(
        find.byType(DropdownButton<String>).first,
      );
      expect(ddAfter.value, 'added');
      expect(mock.workRequests.last['sort'], 'added');
    });
  });

  testWidgets('修复 D10：多选一个库不清空搜索词', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = MockState()
        ..libraries = [libJson(1, '库甲', 'movie'), libJson(2, '库乙', 'movie')];
      final handle = await MockServerHandle.start(mock);
      final env = await _makeScope(mock, handle);
      env.scope.selectOnly(1);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: FoldersPage(api: env.api, scope: env.scope),
          ),
        ),
      );
      await waitUntil(tester, () => find.text('库1片A').evaluate().isNotEmpty);
      final tf = find.byKey(const ValueKey('folders-works-search'));
      await tester.enterText(tf, 'abc');
      await pumpReal(tester, 600);
      env.scope.toggle(2);
      await pumpReal(tester, 500);
      expect(tester.widget<TextField>(tf).controller?.text, 'abc');
      expect(tester.takeException(), isNull);
    });
  });

  testWidgets('修复 D7：旧搜索请求晚返回不会覆盖新搜索结果', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = MockState()..libraries = [libJson(1, '库甲', 'movie')];
      final handle = await MockServerHandle.start(mock);
      final env = await _makeScope(mock, handle);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: FoldersPage(api: env.api, scope: env.scope),
          ),
        ),
      );
      await waitUntil(tester, () => find.text('库1片A').evaluate().isNotEmpty);
      final tf = find.byKey(const ValueKey('folders-works-search'));
      await tester.enterText(tf, 'a');
      await waitUntil(tester, () => mock.slowAStarted, timeoutMs: 5000);
      await tester.enterText(tf, 'ab');
      await waitUntil(
        tester,
        () => find.text('快AB结果').evaluate().isNotEmpty,
        timeoutMs: 5000,
      );
      await waitUntil(tester, () => mock.slowACompleted, timeoutMs: 5000);
      await pumpReal(tester, 300);
      expect(find.text('快AB结果'), findsOneWidget);
      expect(find.text('慢A结果'), findsNothing);
      expect(tester.takeException(), isNull);
    });
  });

  testWidgets('修复 D8：新建库后 initialLibraryId 拉最新列表直接打开', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = MockState()..libraries = [libJson(1, '库甲', 'movie')];
      final handle = await MockServerHandle.start(mock);
      final env = await _makeScope(mock, handle);
      mock.libraries = [libJson(1, '库甲', 'movie'), libJson(9, '新库9', 'movie')];
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: FoldersPage(
              api: env.api,
              scope: env.scope,
              initialLibraryId: 9,
            ),
          ),
        ),
      );
      await waitUntil(tester, () => find.text('库9片A').evaluate().isNotEmpty);
      expect(find.textContaining('没有可浏览的媒体库'), findsNothing);
      expect(mock.workRequests.any((q) => q['library'] == '9'), isTrue);
      expect(tester.takeException(), isNull);
    });
  });

  Future<void> pumpShell(WidgetTester tester, String base) async {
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
    await waitUntil(tester, () => find.byType(HomePage).evaluate().isNotEmpty);
    await pumpReal(tester, 700);
  }

  Future<void> cleanShell(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox.shrink());
    await pumpReal(tester, 300);
  }

  testWidgets('修复 D5：管理左栏点击在已 push 页面上会 pop 回管理根并切换', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = MockState()
        ..libraries = [libJson(1, '库甲', 'movie'), libJson(2, '库乙', 'movie')];
      final handle = await MockServerHandle.start(mock);
      await pumpShell(tester, handle.baseUrl);
      await tester.tap(find.byKey(shellTabButtonKey(3)));
      await waitUntil(
        tester,
        () => find.byKey(adminNavItemKey('libraries')).evaluate().isNotEmpty,
      );
      await tester.tap(find.byKey(adminNavItemKey('libraries')));
      await waitUntil(
        tester,
        () => find.widgetWithText(OutlinedButton, '打开').evaluate().isNotEmpty,
      );
      await pumpReal(tester, 300);
      final openBtn = find.widgetWithText(OutlinedButton, '打开').first;
      await tester.ensureVisible(openBtn);
      await tester.tap(openBtn);
      await waitUntil(
        tester,
        () => find.byType(FoldersPage).evaluate().isNotEmpty,
      );
      await pumpReal(tester, 400);
      expect(find.byType(FoldersPage), findsOneWidget);

      await tester.tap(find.byKey(adminNavItemKey('unmatched')));
      await pumpReal(tester, 700);
      expect(find.byType(FoldersPage), findsNothing, reason: '管理栈必须 pop 回根');
      final ctrl = AdminNavScope.maybeOf(
        tester.element(find.byKey(adminNavItemKey('unmatched'))),
      )!;
      expect(ctrl.currentTab, 'unmatched');
      expect(tester.takeException(), isNull);
      await cleanShell(tester);
    });
  });

  testWidgets('修复 D11：弹窗开着时顶栏返回只关弹窗不 pop 详情页，切 tab 先关弹窗', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = MockState()..libraries = [libJson(1, '库甲', 'movie')];
      final handle = await MockServerHandle.start(mock);
      await pumpShell(tester, handle.baseUrl);

      final innerNav = Navigator.of(tester.element(find.byType(HomePage)));
      late final MaterialPageRoute<void> detailRoute;
      detailRoute = MaterialPageRoute<void>(
        builder: (_) =>
            const Scaffold(body: Center(child: Text('DETAIL_PAGE'))),
      );
      unawaited(innerNav.push(detailRoute));
      await pumpReal(tester, 500);
      final detailCtx = tester.element(find.text('DETAIL_PAGE'));
      unawaited(
        showAppDialog<void>(
          context: detailCtx,
          builder: (_) => const AlertDialog(content: Text('DIALOG_OPEN')),
        ),
      );
      await pumpReal(tester, 400);
      expect(find.text('DIALOG_OPEN'), findsOneWidget);
      expect(innerNav.canPop(), isTrue);

      await tester.tap(find.byType(VelaBackButton));
      await pumpReal(tester, 500);
      expect(detailRoute.isActive, isTrue, reason: '详情页不能被顶栏返回 pop 掉');
      expect(find.text('DIALOG_OPEN'), findsNothing, reason: '弹窗应被关闭');
      expect(innerNav.canPop(), isTrue);

      // 2) 弹窗开着点「当前所在 tab」：只关弹窗，底下详情页保持不动
      final detailCtx2 = tester.element(find.text('DETAIL_PAGE'));
      unawaited(
        showAppDialog<void>(
          context: detailCtx2,
          builder: (_) => const AlertDialog(content: Text('DIALOG_2')),
        ),
      );
      await pumpReal(tester, 400);
      await tester.tap(find.byKey(shellTabButtonKey(0)));
      await pumpReal(tester, 500);
      expect(find.text('DIALOG_2'), findsNothing);
      expect(detailRoute.isActive, isTrue);
      expect(innerNav.canPop(), isTrue);

      // 3) 弹窗开着点「另一个 tab」：关弹窗并正常切到新 tab（弹窗不跨 tab 悬着）
      final detailCtx3 = tester.element(find.text('DETAIL_PAGE'));
      unawaited(
        showAppDialog<void>(
          context: detailCtx3,
          builder: (_) => const AlertDialog(content: Text('DIALOG_3')),
        ),
      );
      await pumpReal(tester, 400);
      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await pumpReal(tester, 600);
      expect(find.text('DIALOG_3'), findsNothing);
      final nav = ShellNavigationScope.maybeOf(
        tester.element(find.byKey(shellTabButtonKey(0))),
      )!;
      expect(nav.currentTab, 1);
      expect(tester.takeException(), isNull);
      await cleanShell(tester);
    });
  });
}
