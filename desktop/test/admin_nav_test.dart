import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/pages/admin_nav.dart';
import 'package:vela_desktop/pages/admin_page.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/sync_controller.dart';
import 'package:vela_desktop/theme.dart';

const List<Map<String, dynamic>> _baseLibraries = [
  {
    'id': 1,
    'name': '电影',
    'kind': 'movie',
    'source': 'local',
    'video_count': 10,
    'matched_count': 9,
    'unmatched_count': 1,
    'root_path': 'D:/Movies',
    'scan_settings': {'scan_interval_minutes': 0},
    'region': '',
  },
  {
    'id': 2,
    'name': '剧集',
    'kind': 'series',
    'source': 'local',
    'video_count': 20,
    'matched_count': 18,
    'unmatched_count': 2,
    'root_path': 'D:/Series',
    'scan_settings': {'scan_interval_minutes': 0},
    'region': '',
  },
];

const Map<String, dynamic> _library8 = {
  'id': 8,
  'name': '外置库8',
  'kind': 'movie',
  'source': 'local',
  'video_count': 5,
  'matched_count': 4,
  'unmatched_count': 1,
  'root_path': 'D:/Lib8',
  'scan_settings': {'scan_interval_minutes': 0},
  'region': '',
};

class _MockServerConfig {
  _MockServerConfig({
    List<Map<String, dynamic>>? libraries,
    List<Map<String, dynamic>>? unmatchedItems,
    List<Map<String, dynamic>>? settingsItems,
    this.putSettingDelay = Duration.zero,
    this.patchLibraryDelay = Duration.zero,
  }) : libraries = libraries ?? _baseLibraries,
       unmatchedItems = unmatchedItems ?? _defaultUnmatched,
       settingsItems = settingsItems ?? _defaultSettings;

  static const _defaultUnmatched = [
    {
      'id': 101,
      'library_id': 1,
      'library_name': '电影',
      'file_name': 'mv1.mp4',
      'relative_path': 'videos/mv1.mp4',
      'size_bytes': 1024,
      'parse_error': '未识别',
    },
    {
      'id': 102,
      'library_id': 2,
      'library_name': '剧集',
      'file_name': 'ep2.mkv',
      'relative_path': 'videos/ep2.mkv',
      'size_bytes': 2048,
      'parse_error': '未识别',
    },
  ];
  static const _defaultSettings = [
    {
      'key': 'proxy_url',
      'label': '代理地址',
      'value': 'http://old',
      'secret': false,
      'is_set': true,
      'description': 'mock setting',
    },
  ];

  List<Map<String, dynamic>> libraries;
  List<Map<String, dynamic>> unmatchedItems;
  List<Map<String, dynamic>> settingsItems;
  final Duration putSettingDelay;
  final Duration patchLibraryDelay;
  final Completer<void> putSettingReceived = Completer<void>();
  final Completer<void> patchLibraryReceived = Completer<void>();

  Future<void> handle(HttpRequest req) async {
    try {
      final path = req.uri.path;
      Object? payload;
      if (req.method == 'PUT' && path == '/api/settings') {
        await utf8.decoder.bind(req).join();
        if (!putSettingReceived.isCompleted) putSettingReceived.complete();
        if (putSettingDelay > Duration.zero) {
          await Future<void>.delayed(putSettingDelay);
        }
        payload = {'ok': true};
      } else if (req.method == 'PATCH' &&
          RegExp(r'^/api/libraries/\d+$').hasMatch(path)) {
        await utf8.decoder.bind(req).join();
        if (!patchLibraryReceived.isCompleted) {
          patchLibraryReceived.complete();
        }
        if (patchLibraryDelay > Duration.zero) {
          await Future<void>.delayed(patchLibraryDelay);
        }
        payload = {'ok': true};
      } else {
        await req.drain<void>();
        if (path == '/api/libraries') {
          payload = {'items': libraries};
        } else if (path == '/api/works') {
          payload = {'items': <dynamic>[], 'total': 0, 'page': 1, 'limit': 60};
        } else if (path == '/api/unmatched') {
          payload = {'items': unmatchedItems};
        } else if (path == '/api/settings') {
          payload = {'items': settingsItems};
        } else if (path == '/api/jobs' ||
            path == '/api/tags' ||
            RegExp(r'^/api/libraries/\d+/categories$').hasMatch(path)) {
          payload = {'items': <dynamic>[]};
        } else if (RegExp(r'^/api/libraries/\d+/folders$').hasMatch(path)) {
          final libId = int.parse(path.split('/')[3]);
          payload = {
            'library_id': libId,
            'library_name': libId == 2 ? '剧集' : '电影',
            'path': '',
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
        } else if (req.method != 'GET') {
          payload = {'ok': true};
        } else {
          payload = {'items': <dynamic>[]};
        }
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
}

Future<void> _pumpReal(WidgetTester tester, int ms) async {
  final end = DateTime.now().add(Duration(milliseconds: ms));
  while (DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 50));
    await tester.pump(const Duration(milliseconds: 50));
  }
  await tester.pump();
}

Future<void> _pumpUntil(
  WidgetTester tester,
  bool Function() condition, {
  String description = 'condition',
}) async {
  final deadline = DateTime.now().add(const Duration(seconds: 10));
  while (!condition()) {
    if (DateTime.now().isAfter(deadline)) {
      throw TimeoutException('Timed out waiting for $description');
    }
    await Future<void>.delayed(const Duration(milliseconds: 50));
    await tester.pump(const Duration(milliseconds: 50));
  }
  await tester.pump();
}

/// Completer 的 complete() 同步置 isCompleted，但完成回调 microtask 投递在创建
/// Completer 的 FakeAsync zone；runAsync 中若阻塞 await 而不 pump 会卡到超时，
/// 因此这里轮询同步标志位。
Future<void> _waitCompleterFlag(
  Completer<void> completer,
  String description,
) async {
  final deadline = DateTime.now().add(const Duration(seconds: 5));
  while (!completer.isCompleted) {
    if (DateTime.now().isAfter(deadline)) {
      throw TimeoutException('Timed out waiting for $description');
    }
    await Future<void>.delayed(const Duration(milliseconds: 20));
  }
}

Finder _libraryDropdownFinder() {
  return find.byWidgetPredicate(
    (w) =>
        w is DropdownButton<String> &&
        (w.items?.any((item) => item.value == 'all') ?? false),
  );
}

String? _libraryDropdownValue(WidgetTester tester) {
  final finder = _libraryDropdownFinder();
  if (finder.evaluate().isEmpty) return null;
  return tester.widget<DropdownButton<String>>(finder).value;
}

Finder _libraryCard(String name) {
  return find
      .ancestor(
        of: find.text(name),
        matching: find.byWidgetPredicate((w) => w is Container),
      )
      .first;
}

Finder _cardUnmatchedStat(String name) {
  return find.descendant(
    of: _libraryCard(name),
    matching: find.widgetWithText(InkWell, '未匹配'),
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() {
    HttpOverrides.global = null;
  });

  void setupTestEnv(WidgetTester tester) {
    final tempDir = Directory.systemTemp.createTempSync('vela_admin_nav_');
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
  }

  testWidgets('普通未匹配导航把库下拉重置为 all，库卡片入口带指定库', (tester) async {
    setupTestEnv(tester);
    final cfg = _MockServerConfig();
    final sync = SyncController();
    addTearDown(sync.dispose);

    await tester.runAsync(() async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) {
        cfg.handle(req);
      });
      final api = ApiClient('http://127.0.0.1:${server.port}');
      try {
        // 1) 外部 AdminNavScope：初始带库 2，切走再普通导航回未匹配应回到 all。
        final ctrl = AdminNavController(
          initialTab: 'unmatched',
          initialUnmatchedLibrary: 2,
        );
        addTearDown(ctrl.dispose);
        await tester.pumpWidget(
          MaterialApp(
            theme: buildVelaTheme(),
            home: Scaffold(
              body: AdminNavScope(
                controller: ctrl,
                child: AdminPage(api: api, syncController: sync),
              ),
            ),
          ),
        );
        await _pumpUntil(
          tester,
          () =>
              _libraryDropdownValue(tester) == '2' &&
              find.text('ep2.mkv').evaluate().isNotEmpty,
          description: 'unmatched initial library filter == 2',
        );
        expect(_libraryDropdownValue(tester), '2');
        expect(find.text('ep2.mkv'), findsOneWidget);
        expect(find.text('mv1.mp4'), findsNothing);

        ctrl.openTab('overview');
        await _pumpReal(tester, 300);
        expect(ctrl.currentTab, 'overview');

        ctrl.openTab('unmatched');
        await _pumpUntil(
          tester,
          () =>
              _libraryDropdownValue(tester) == 'all' &&
              find.text('mv1.mp4').evaluate().isNotEmpty,
          description: 'plain unmatched navigation resets filter to all',
        );
        expect(_libraryDropdownValue(tester), 'all');
        expect(find.text('ep2.mkv'), findsOneWidget);
        expect(find.text('mv1.mp4'), findsOneWidget);
        expect(tester.takeException(), isNull);

        // 2) 独立 AdminPage（无 AdminNavScope，走内部 _ownedNav）：点剧集库卡片「未匹配」带库 2。
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
        await tester.pumpWidget(
          MaterialApp(
            theme: buildVelaTheme(),
            home: Scaffold(
              body: AdminPage(
                api: api,
                syncController: sync,
                initialTab: 'libraries',
              ),
            ),
          ),
        );
        await _pumpUntil(
          tester,
          () =>
              find.text('剧集').evaluate().isNotEmpty &&
              _cardUnmatchedStat('剧集').evaluate().length == 1,
          description: 'library card 2 unmatched stat rendered',
        );
        final cardTap = _cardUnmatchedStat('剧集');
        await tester.tap(cardTap);
        await _pumpUntil(
          tester,
          () =>
              _libraryDropdownValue(tester) == '2' &&
              find.text('ep2.mkv').evaluate().isNotEmpty,
          description: 'library card unmatched tap filters library 2',
        );
        expect(_libraryDropdownValue(tester), '2');
        expect(find.text('ep2.mkv'), findsOneWidget);
        expect(find.text('mv1.mp4'), findsNothing);
        expect(tester.takeException(), isNull);

        // 3) 外部 AdminNavScope 场景点媒体库卡片「未匹配」，外部 controller 同步联动。
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
        final ctrl2 = AdminNavController(initialTab: 'libraries');
        addTearDown(ctrl2.dispose);
        await tester.pumpWidget(
          MaterialApp(
            theme: buildVelaTheme(),
            home: Scaffold(
              body: AdminNavScope(
                controller: ctrl2,
                child: AdminPage(api: api, syncController: sync),
              ),
            ),
          ),
        );
        await _pumpUntil(
          tester,
          () =>
              find.text('剧集').evaluate().isNotEmpty &&
              _cardUnmatchedStat('剧集').evaluate().length == 1,
          description: 'scoped library card 2 unmatched stat rendered',
        );
        await tester.tap(_cardUnmatchedStat('剧集'));
        await _pumpUntil(
          tester,
          () => _libraryDropdownValue(tester) == '2',
          description: 'scoped library card unmatched filters library 2',
        );
        expect(ctrl2.currentTab, 'unmatched');
        expect(ctrl2.unmatchedLibraryId, 2);
        expect(_libraryDropdownValue(tester), '2');
        expect(tester.takeException(), isNull);
      } finally {
        try {
          await tester.pumpWidget(const SizedBox.shrink());
          await _pumpReal(tester, 200);
        } catch (_) {}
        await server.close(force: true);
        api.close();
      }
    });

    expect(tester.takeException(), isNull);
  });

  testWidgets('设置保存与媒体库保存后立刻切概览零跨销毁 setState 异常', (tester) async {
    setupTestEnv(tester);
    final cfg = _MockServerConfig(
      putSettingDelay: const Duration(milliseconds: 350),
      patchLibraryDelay: const Duration(milliseconds: 350),
    );
    final sync = SyncController();
    addTearDown(sync.dispose);

    await tester.runAsync(() async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) {
        cfg.handle(req);
      });
      final api = ApiClient('http://127.0.0.1:${server.port}');
      final flutterErrors = <FlutterErrorDetails>[];
      final prevOnError = FlutterError.onError;
      FlutterError.onError = (details) {
        flutterErrors.add(details);
      };
      try {
        final ctrl = AdminNavController(initialTab: 'settings');
        addTearDown(ctrl.dispose);
        await tester.pumpWidget(
          MaterialApp(
            theme: buildVelaTheme(),
            home: Scaffold(
              body: AdminNavScope(
                controller: ctrl,
                child: AdminPage(api: api, syncController: sync),
              ),
            ),
          ),
        );
        await _pumpUntil(
          tester,
          () => find.byType(TextField).evaluate().isNotEmpty,
          description: 'settings row TextField rendered',
        );

        await tester.enterText(
          find.byType(TextField).first,
          'http://new-value',
        );
        await tester.pump();
        final saveBtn = find.widgetWithText(FilledButton, '保存');
        expect(saveBtn, findsOneWidget);
        expect(tester.widget<FilledButton>(saveBtn).onPressed, isNotNull);

        await tester.tap(saveBtn);
        await tester.pump();
        // 等 mock 服务端确认收到 PUT 且正阻塞 350ms 时，立刻切到「概览」销毁设置子树。
        await _waitCompleterFlag(cfg.putSettingReceived, 'settings PUT');
        ctrl.openTab('overview');
        await tester.pump();
        await _pumpUntil(
          tester,
          () => find.text('仪表盘').evaluate().isNotEmpty,
          description: 'overview rendered after settings save switch',
        );

        expect(ctrl.currentTab, 'overview');
        expect(find.text('仪表盘'), findsOneWidget);
        expect(
          flutterErrors,
          isEmpty,
          reason: flutterErrors
              .map((e) => e.exceptionAsString())
              .join('\n---\n'),
        );
        expect(tester.takeException(), isNull);

        // 对称场景：媒体库卡片「保存」PATCH 在途时立刻切到「概览」。
        ctrl.openTab('libraries');
        await _pumpUntil(
          tester,
          () =>
              find.text('电影').evaluate().isNotEmpty &&
              find
                  .descendant(
                    of: _libraryCard('电影'),
                    matching: find.widgetWithText(OutlinedButton, '保存'),
                  )
                  .evaluate()
                  .isNotEmpty,
          description: 'library card 1 save button rendered',
        );
        final libSaveBtn = find.descendant(
          of: _libraryCard('电影'),
          matching: find.widgetWithText(OutlinedButton, '保存'),
        );
        expect(libSaveBtn, findsOneWidget);
        await tester.ensureVisible(libSaveBtn);
        await tester.pump();
        await tester.tap(libSaveBtn);
        await tester.pump();
        await _waitCompleterFlag(cfg.patchLibraryReceived, 'library PATCH');
        ctrl.openTab('overview');
        await tester.pump();
        await _pumpUntil(
          tester,
          () => find.text('仪表盘').evaluate().isNotEmpty,
          description: 'overview rendered after library save switch',
        );

        expect(ctrl.currentTab, 'overview');
        expect(find.text('仪表盘'), findsOneWidget);
        expect(
          flutterErrors,
          isEmpty,
          reason: flutterErrors
              .map((e) => e.exceptionAsString())
              .join('\n---\n'),
        );
        expect(tester.takeException(), isNull);
      } finally {
        FlutterError.onError = prevOnError;
        try {
          await tester.pumpWidget(const SizedBox.shrink());
          await _pumpReal(tester, 200);
        } catch (_) {}
        await server.close(force: true);
        api.close();
      }
    });

    expect(tester.takeException(), isNull);
  });

  testWidgets('管理页无内嵌 208px 左栏，媒体库「打开」进入统一 FoldersPage', (tester) async {
    setupTestEnv(tester);
    final cfg = _MockServerConfig();
    final sync = SyncController();
    addTearDown(sync.dispose);

    await tester.runAsync(() async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) {
        cfg.handle(req);
      });
      final api = ApiClient('http://127.0.0.1:${server.port}');
      try {
        // 内层 Navigator 放在外层 Scaffold 内，与壳中 inner Navigator 的层级一致，
        // 让 push 出来的 FoldersPage 自带 Material/Scaffold 祖先。
        await tester.pumpWidget(
          MaterialApp(
            theme: buildVelaTheme(),
            home: Scaffold(
              body: Navigator(
                onGenerateRoute: (_) => MaterialPageRoute<void>(
                  builder: (_) => AdminPage(
                    api: api,
                    syncController: sync,
                    initialTab: 'libraries',
                  ),
                ),
              ),
            ),
          ),
        );

        // 窄屏 <720：胶囊墙与标题头也不存在。
        tester.view.physicalSize = const Size(600, 900);
        await _pumpReal(tester, 400);
        expect(find.text('管理控制台'), findsNothing);
        expect(find.text('VELA ADMIN'), findsNothing);
        for (final t in kAdminFlatTabs) {
          expect(find.byKey(adminNavItemKey(t.$1)), findsNothing);
        }

        // 宽屏 1440×900：无 208 左栏、无壳侧栏 key。
        tester.view.physicalSize = const Size(1440, 900);
        await _pumpUntil(
          tester,
          () => find
              .descendant(
                of: _libraryCard('电影'),
                matching: find.widgetWithText(OutlinedButton, '打开'),
              )
              .evaluate()
              .isNotEmpty,
          description: 'library card 1 open button rendered',
        );
        expect(find.text('管理控制台'), findsNothing);
        expect(find.text('VELA ADMIN'), findsNothing);
        expect(find.text('任务与刮削'), findsNothing);
        for (final t in kAdminFlatTabs) {
          expect(find.byKey(adminNavItemKey(t.$1)), findsNothing);
        }
        expect(
          find.byWidgetPredicate(
            (w) => w is SizedBox && w.width == 208,
          ),
          findsNothing,
        );

        final openBtn = find.descendant(
          of: _libraryCard('电影'),
          matching: find.widgetWithText(OutlinedButton, '打开'),
        );
        expect(openBtn, findsOneWidget);
        await tester.tap(openBtn);
        await _pumpUntil(
          tester,
          () => find.byType(FoldersPage).evaluate().isNotEmpty,
          description: 'FoldersPage pushed',
        );
        await _pumpReal(tester, 600);

        expect(find.byType(FoldersPage), findsOneWidget);
        final folders = tester.widget<FoldersPage>(
          find.byType(FoldersPage),
        );
        expect(folders.initialLibraryId, 1);
        expect(tester.takeException(), isNull);

        Navigator.of(tester.element(find.byType(FoldersPage))).pop();
        final popDeadline = DateTime.now().add(const Duration(seconds: 5));
        while (DateTime.now().isBefore(popDeadline) &&
            find
                .byType(FoldersPage, skipOffstage: false)
                .evaluate()
                .isNotEmpty) {
          await Future<void>.delayed(const Duration(milliseconds: 20));
          await tester.pump(const Duration(milliseconds: 50));
        }
        expect(find.byType(FoldersPage), findsNothing);
        expect(find.text('管理控制台'), findsNothing);
        expect(tester.takeException(), isNull);
      } finally {
        try {
          await tester.pumpWidget(const SizedBox.shrink());
          await _pumpReal(tester, 200);
        } catch (_) {}
        await server.close(force: true);
        api.close();
      }
    });

    expect(tester.takeException(), isNull);
  });

  testWidgets('独立挂载 AdminPage 的 initialTab / initialUnmatchedLibrary 参数仍生效', (
    tester,
  ) async {
    setupTestEnv(tester);
    final cfg = _MockServerConfig(
      libraries: [..._baseLibraries, _library8],
      unmatchedItems: const [
        {
          'id': 108,
          'library_id': 8,
          'library_name': '外置库8',
          'file_name': 'u8.mp4',
          'relative_path': 'sub/u8.mp4',
          'size_bytes': 4096,
          'parse_error': '未识别',
        },
        {
          'id': 101,
          'library_id': 1,
          'library_name': '电影',
          'file_name': 'u1.mp4',
          'relative_path': 'videos/u1.mp4',
          'size_bytes': 1024,
          'parse_error': '未识别',
        },
      ],
    );
    final sync = SyncController();
    addTearDown(sync.dispose);

    await tester.runAsync(() async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) {
        cfg.handle(req);
      });
      final api = ApiClient('http://127.0.0.1:${server.port}');
      try {
        await tester.pumpWidget(
          MaterialApp(
            theme: buildVelaTheme(),
            home: Scaffold(
              body: AdminPage(
                api: api,
                syncController: sync,
                initialTab: 'unmatched',
                initialUnmatchedLibrary: 8,
              ),
            ),
          ),
        );
        await _pumpUntil(
          tester,
          () => _libraryDropdownValue(tester) == '8',
          description: 'standalone initialUnmatchedLibrary 8 applied',
        );
        expect(_libraryDropdownValue(tester), '8');
        expect(find.text('u8.mp4'), findsOneWidget);
        expect(find.text('u1.mp4'), findsNothing);
        expect(tester.takeException(), isNull);
      } finally {
        try {
          await tester.pumpWidget(const SizedBox.shrink());
          await _pumpReal(tester, 200);
        } catch (_) {}
        await server.close(force: true);
        api.close();
      }
    });

    expect(tester.takeException(), isNull);
  });
}
