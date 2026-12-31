import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/library_scope.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/pages/home_page.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/shell.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';
import 'package:vela_desktop/shell_navigation.dart';
import 'package:window_manager/window_manager.dart';

Map<String, dynamic> _libJson(int id, String name, String kind) => {
  'id': id,
  'name': name,
  'kind': kind,
  'source': 'local',
  'video_count': 24,
  'matched_count': 24,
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

Map<String, dynamic> _movieDetailJson(int id, String title) => {
  'id': id,
  'kind': 'movie',
  'title': title,
  'original_title': '',
  'year': 2025,
  'release_date': '',
  'duration_sec': 3600,
  'synopsis': '',
  'critic_rating': 0,
  'critic_rating_source': '',
  'jav_number': '',
  'maker': '',
  'label': '',
  'director': '',
  'series_name': '',
  'release_family': '',
  'region': '',
  'region_label': '',
  'cover_shape': '',
  'genres': <dynamic>[],
  'persons': <dynamic>[],
  'tags': <dynamic>[],
  'images': <dynamic>[],
  'files': <dynamic>[],
  'progress': {'position_sec': 0, 'duration_sec': 3600, 'finished': false},
  'series_id': 0,
  'season_number': 0,
  'episode_number': 0,
  'series_title': '',
  'category_path': '',
  'category_label': '',
  'library_id': 1,
  'library_name': 'J',
  'library_kind': 'jav',
  'climax_count': 0,
  'is_favorite': 0,
  'is_watched': 0,
  'user_rating': 0,
  'scrape_records': <dynamic>[],
};

class _MockState {
  _MockState({this.deleted = const <int>{}});

  final List<Map<String, String>> worksRequests = [];
  int randomCounter = 0;
  Set<int> deleted;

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
        payload = {
          'items': [_libJson(8, '影视', 'mixed'), _libJson(1, 'J', 'jav')],
        };
      } else if (req.method == 'GET' && path == '/api/works') {
        worksRequests.add(Map<String, String>.from(query));
        final sort = query['sort'] ?? '';
        final n = 24;
        var ids = [for (var i = 0; i < n; i++) 101 + i]
          ..removeWhere(deleted.contains);
        if (sort == 'random') {
          final seed = int.tryParse(query['seed'] ?? '');
          final shift = seed != null ? seed % n : randomCounter++;
          ids = [for (var i = 0; i < n; i++) 101 + ((i + shift) % n)]
            ..removeWhere(deleted.contains);
        }
        payload = {
          'items': [
            for (final id in ids)
              _cardJson(id, '片${String.fromCharCode(65 + (id - 101) % 26)}'),
          ],
          'total': ids.length,
          'page': 1,
          'limit': 120,
        };
      } else if (req.method == 'GET' && path.startsWith('/api/works/')) {
        final id = int.tryParse(path.split('/').last) ?? 0;
        final title = '片${String.fromCharCode(65 + (id - 101) % 26)}';
        payload = _movieDetailJson(id, title);
      } else if (path == '/api/libraries/8/categories' ||
          path == '/api/libraries/1/categories') {
        payload = {'items': <dynamic>[]};
      } else if (path == '/api/continue') {
        payload = {'items': <dynamic>[]};
      } else if (req.method == 'GET' && path == '/api/sync/status') {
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

Future<void> _pumpReal(WidgetTester tester, int ms) async {
  final end = DateTime.now().add(Duration(milliseconds: ms));
  while (DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 40));
    await tester.pump(const Duration(milliseconds: 40));
  }
  await tester.pump();
}

Future<void> _waitUntil(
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

ScrollableState _mainScroll(WidgetTester tester) {
  final all = tester.stateList<ScrollableState>(
    find.byWidgetPredicate((w) => w is Scrollable),
  );
  ScrollableState? best;
  for (final st in all) {
    if (st.axisDirection != AxisDirection.down) continue;
    if (best == null ||
        st.position.maxScrollExtent > best.position.maxScrollExtent) {
      best = st;
    }
  }
  return best!;
}

void _installChannelMocks() {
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
          'version': '0.0.3',
          'buildNumber': '3',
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
  final dir = Directory.systemTemp.createTempSync('vela_back_restore_test_');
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
      dir.deleteSync(recursive: true);
    } catch (_) {}
  });
}

Future<_MockState> _pumpShell(
  WidgetTester tester, {
  Set<int> deleted = const <int>{},
}) async {
  _setupPaths();
  tester.view.physicalSize = const Size(1440, 900);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  final mock = _MockState(deleted: deleted);
  final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  server.listen(mock.handle, onError: (_) {});
  addTearDown(() => server.close(force: true));
  final baseUrl = 'http://127.0.0.1:${server.port}';
  await tester.pumpWidget(
    MaterialApp(
      title: 'Vela',
      theme: buildVelaTheme(),
      home: ShellPage(
        config: AppConfig(mode: AppMode.connect, baseUrl: baseUrl),
        onResetConfig: () async {},
      ),
    ),
  );
  await _waitUntil(tester, () => find.byType(HomePage).evaluate().isNotEmpty);
  await _pumpReal(tester, 500);
  return mock;
}

List<String> _seeds(List<Map<String, String>> reqs, String lib) => [
  for (final r in reqs)
    if (r['sort'] == 'random' && (r['library'] ?? '').contains(lib))
      r['seed'] ?? '',
];

List<String> _visibleTitles(WidgetTester tester) => tester
    .widgetList<Text>(
      find.byWidgetPredicate(
        (w) => w is Text && (w.data ?? '').startsWith('片'),
      ),
    )
    .map((t) => t.data!)
    .toList();

void main() {
  setUpAll(() {
    _installChannelMocks();
    HttpOverrides.global = null;
  });

  testWidgets('内容页随机列表：返回不重拉，seed 与滚动位置保持', (tester) async {
    await tester.runAsync(() async {
      final mock = await _pumpShell(tester);
      final scope = LibraryScopeScope.of(tester.element(find.byType(HomePage)));
      scope.selectOnly(8);
      await _pumpReal(tester, 300);
      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _waitUntil(
        tester,
        () =>
            find.byType(FoldersPage).evaluate().isNotEmpty &&
            find.textContaining('片').evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 500);
      // 默认排序已改为入库时间；这里显式切到随机排序验证 seed 保持。
      tester
          .widget<DropdownButton<String>>(
            find.byType(DropdownButton<String>).first,
          )
          .onChanged!('random');
      await _pumpReal(tester, 500);
      final seedsBefore = _seeds(mock.worksRequests, '8');
      expect(seedsBefore, isNotEmpty);

      _mainScroll(tester).position.jumpTo(400);
      await _pumpReal(tester, 300);
      expect(_mainScroll(tester).position.pixels, closeTo(400, 1));
      final titlesBefore = _visibleTitles(tester);

      await tester.tap(find.byType(PosterCard).hitTestable().first);
      await _waitUntil(
        tester,
        () => find.byType(WorkDetailPage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 400);
      await tester.tap(find.byType(VelaBackButton));
      await _waitUntil(
        tester,
        () => find.byType(WorkDetailPage).evaluate().isEmpty,
      );
      await _pumpReal(tester, 400);

      expect(_seeds(mock.worksRequests, '8'), seedsBefore);
      expect(
        _visibleTitles(tester).take(titlesBefore.length).toList(),
        titlesBefore,
      );
      expect(_mainScroll(tester).position.pixels, closeTo(400, 1));
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('首页单库随机推荐：返回后 seed/顺序/滚动位置保持', (tester) async {
    await tester.runAsync(() async {
      final mock = await _pumpShell(tester);
      final scope = LibraryScopeScope.of(tester.element(find.byType(HomePage)));
      scope.selectOnly(1);
      await _waitUntil(
        tester,
        () => _seeds(mock.worksRequests, '1').isNotEmpty,
      );
      await _pumpReal(tester, 600);
      final seedsBefore = _seeds(mock.worksRequests, '1');

      _mainScroll(tester).position.jumpTo(400);
      await _pumpReal(tester, 300);
      expect(_mainScroll(tester).position.pixels, closeTo(400, 1));
      final orderBefore = tester
          .widgetList<PosterCard>(find.byType(PosterCard))
          .map((c) => c.item.id)
          .toList();

      await tester.tap(find.byType(PosterCard).hitTestable().first);
      await _waitUntil(
        tester,
        () => find.byType(WorkDetailPage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 400);
      await tester.tap(find.byType(VelaBackButton));
      await _waitUntil(
        tester,
        () => find.byType(WorkDetailPage).evaluate().isEmpty,
      );
      await _pumpReal(tester, 600);

      final seedsAfter = _seeds(mock.worksRequests, '1');
      expect(seedsAfter.length, seedsBefore.length + 1);
      expect(seedsAfter.toSet(), {seedsBefore.last});
      expect(
        tester
            .widgetList<PosterCard>(find.byType(PosterCard))
            .map((c) => c.item.id)
            .take(orderBefore.length)
            .toList(),
        orderBefore,
      );
      expect(_mainScroll(tester).position.pixels, closeTo(400, 1));
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('内容页作品被删除后返回：静默重拉（同 seed）、滚动保持、卡片消失', (tester) async {
    await tester.runAsync(() async {
      final mock = await _pumpShell(tester);
      final scope = LibraryScopeScope.of(tester.element(find.byType(HomePage)));
      scope.selectOnly(8);
      await _pumpReal(tester, 300);
      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _waitUntil(
        tester,
        () =>
            find.byType(FoldersPage).evaluate().isNotEmpty &&
            find.textContaining('片').evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 500);
      // 默认排序已改为入库时间；这里显式切到随机排序验证「同 seed 重拉」。
      tester
          .widget<DropdownButton<String>>(
            find.byType(DropdownButton<String>).first,
          )
          .onChanged!('random');
      await _pumpReal(tester, 500);
      final seedsBefore = _seeds(mock.worksRequests, '8');
      final firstCard = tester
          .widgetList<PosterCard>(find.byType(PosterCard).hitTestable())
          .first;
      final deletedId = firstCard.item.id;

      await tester.tap(find.byType(PosterCard).hitTestable().first);
      await _waitUntil(
        tester,
        () => find.byType(WorkDetailPage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 300);
      _mainScroll(tester).position.jumpTo(200);
      await _pumpReal(tester, 200);

      mock.deleted = {deletedId};
      Navigator.of(tester.element(find.byType(WorkDetailPage))).pop(true);
      await _waitUntil(
        tester,
        () =>
            find.byType(WorkDetailPage).evaluate().isEmpty &&
            _seeds(mock.worksRequests, '8').length > seedsBefore.length,
      );
      await _pumpReal(tester, 500);

      expect(_seeds(mock.worksRequests, '8'), [
        ...seedsBefore,
        seedsBefore.last,
      ]);
      expect(
        tester
            .widgetList<PosterCard>(find.byType(PosterCard))
            .map((c) => c.item.id)
            .contains(deletedId),
        isFalse,
      );
      expect(_mainScroll(tester).position.pixels, closeTo(200, 1));
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('顶栏返回键/标签键不再被 DragToMoveArea 的双击手势包裹（避免 300ms 延迟）', (
    tester,
  ) async {
    await tester.runAsync(() async {
      await _pumpShell(tester);
      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _pumpReal(tester, 400);
      final tab = find.byKey(shellTabButtonKey(1));
      expect(
        find.ancestor(of: tab, matching: find.byType(DragToMoveArea)),
        findsNothing,
      );
      final scope = LibraryScopeScope.of(
        tester.element(find.byType(FoldersPage)),
      );
      scope.selectOnly(8);
      await _waitUntil(
        tester,
        () => find.byType(PosterCard).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 400);
      await tester.tap(find.byType(PosterCard).hitTestable().first);
      await _waitUntil(
        tester,
        () => find.byType(WorkDetailPage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 300);
      expect(find.byType(VelaBackButton), findsOneWidget);
      expect(
        find.ancestor(
          of: find.byType(VelaBackButton),
          matching: find.byType(DragToMoveArea),
        ),
        findsNothing,
      );
      await tester.tap(find.byType(VelaBackButton));
      await _waitUntil(
        tester,
        () => find.byType(WorkDetailPage).evaluate().isEmpty,
      );
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });
}
