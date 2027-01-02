import 'dart:convert';
import 'dart:io';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/library_scope.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/shell_navigation.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';

Map<String, dynamic> _libJson(int id, String name, String kind) => {
  'id': id,
  'name': name,
  'kind': kind,
  'source': 'local',
  'video_count': 10,
  'matched_count': 10,
  'unmatched_count': 0,
  'root_cid': '',
  'root_path': '/tmp/vela-ctx-test',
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

class _MockState {
  final List<Map<String, dynamic>> scrapeCalls = [];
  final List<Map<String, dynamic>> batchCalls = [];
  final List<Map<String, dynamic>> folderDeleteCalls = [];
  final List<Map<String, dynamic>> folderMoveCalls = [];
  final List<Map<String, dynamic>> folderScrapableCalls = [];
  final List<Map<String, dynamic>> fileFrameCalls = [];
  final List<Map<String, dynamic>> folderFrameCalls = [];
  int worksRequests = 0;
  int folderRequests = 0;

  Future<void> handle(HttpRequest req) async {
    final path = req.uri.path;
    final query = req.uri.queryParameters;
    String body = '';
    if (req.method != 'GET') {
      body = await utf8.decoder.bind(req).join();
    }
    Object? payload;
    try {
      if (req.method == 'GET' && path == '/api/libraries') {
        payload = {
          'items': [_libJson(8, '影视', 'movie')],
        };
      } else if (req.method == 'GET' && path == '/api/works') {
        worksRequests++;
        payload = {
          'items': [_cardJson(101, '片A')],
          'total': 1,
          'page': 1,
          'limit': 120,
        };
      } else if (req.method == 'POST' && path == '/api/works/101/scrape') {
        scrapeCalls.add(
          body.isEmpty
              ? {}
              : Map<String, dynamic>.from(jsonDecode(body) as Map),
        );
        payload = {
          'status': 'ok',
          'fields': ['title', 'poster'],
          'sources': [
            {'source': 'tmdb', 'status': 'ok'},
          ],
        };
      } else if (req.method == 'POST' && path == '/api/works/batch') {
        batchCalls.add(Map<String, dynamic>.from(jsonDecode(body) as Map));
        payload = {
          'ok': true,
          'failed': 0,
          'results': [
            {'work_id': 101, 'ok': true},
          ],
        };
      } else if (req.method == 'GET' && path == '/api/libraries/8/folders') {
        folderRequests++;
        payload = {
          'library_id': 8,
          'library_name': '影视',
          'path': query['path'] ?? '',
          'segments': <dynamic>[],
          'dirs': [
            {
              'name': '剧集A',
              'path': '剧集A',
              'count': 2,
              'work_count': 1,
              'cover': '',
              'cover_mode': '',
              'cover_work_id': 0,
            },
          ],
          'files': [
            {
              'file_id': 11,
              'work_id': 101,
              'file_name': 'a.mp4',
              'title': '文件A',
              'kind': 'movie',
              'relative_path': 'a.mp4',
              'poster_id': 0,
              'poster': '',
              'cover_shape': 'portrait',
              'year': 2025,
              'duration_sec': 3600,
              'series_title': '',
              'episode_number': 0,
            },
          ],
        };
      } else if (req.method == 'POST' &&
          path == '/api/libraries/8/folder-scrapable') {
        folderScrapableCalls.add(
          Map<String, dynamic>.from(jsonDecode(body) as Map),
        );
        payload = {'ok': true, 'works': 1};
      } else if (req.method == 'POST' &&
          path == '/api/libraries/8/folders/delete') {
        folderDeleteCalls.add(
          Map<String, dynamic>.from(jsonDecode(body) as Map),
        );
        payload = {'ok': true, 'deleted_files': 2, 'deleted_works': 1};
      } else if (req.method == 'POST' &&
          path == '/api/libraries/8/folders/move') {
        folderMoveCalls.add(Map<String, dynamic>.from(jsonDecode(body) as Map));
        payload = {
          'ok': true,
          'moved_files': 2,
          'library_id': 8,
          'relative_path': '剧集A',
        };
      } else if (req.method == 'POST' && path == '/api/files/11/frame-cover') {
        fileFrameCalls.add(const {});
        payload = {'job_id': 21, 'total': 1};
      } else if (req.method == 'POST' &&
          path == '/api/libraries/8/folders/frame-cover') {
        folderFrameCalls.add(
          Map<String, dynamic>.from(jsonDecode(body) as Map),
        );
        payload = {'job_id': 22, 'total': 2};
      } else if (req.method == 'GET' && path == '/api/fs/browse') {
        payload = {'dirs': <dynamic>[]};
      } else if (req.method == 'GET' && path == '/api/tags') {
        payload = {'items': <dynamic>[]};
      } else if (req.method == 'GET' && path == '/api/libraries/8/categories') {
        payload = {'items': <dynamic>[]};
      } else if (req.method == 'GET' && path.startsWith('/image/')) {
        req.response.statusCode = HttpStatus.notFound;
        await req.response.close();
        return;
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
  int timeoutMs = 8000,
}) async {
  final end = DateTime.now().add(Duration(milliseconds: timeoutMs));
  while (DateTime.now().isBefore(end)) {
    await tester.pump();
    if (cond()) return;
    await Future<void>.delayed(const Duration(milliseconds: 40));
  }
  await tester.pump();
}

Future<void> _openFoldersPage(
  WidgetTester tester,
  _MockState mock, {
  ShellNavigation? nav,
}) async {
  final dir = Directory.systemTemp.createTempSync('vela_ctx_menu_test_');
  DesktopStateStore.debugPathOverride =
      '${dir.path}${Platform.pathSeparator}desktop_state.json';
  addTearDown(() {
    DesktopStateStore.debugPathOverride = null;
    try {
      dir.deleteSync(recursive: true);
    } catch (_) {}
  });
  tester.view.physicalSize = const Size(1440, 900);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  server.listen(mock.handle, onError: (_) {});
  addTearDown(() => server.close(force: true));
  final api = ApiClient('http://127.0.0.1:${server.port}');
  addTearDown(api.close);
  final scope = LibraryScope(api);
  await scope.load();
  Widget page = Scaffold(
    body: velaSelectionArea(FoldersPage(api: api, scope: scope)),
  );
  if (nav != null) {
    page = ShellNavigationScope(navigation: nav, child: page);
  }
  await tester.pumpWidget(MaterialApp(theme: buildVelaTheme(), home: page));
  await _waitUntil(tester, () => find.text('片A').evaluate().isNotEmpty);
  await _pumpReal(tester, 300);
}

Future<void> _rightClick(WidgetTester tester, Finder finder) async {
  // 真实鼠标右击按下常停留 >100ms：长按会同时触发卡片右键菜单和
  // SelectionArea 的右键文字选区菜单（kPressTimeout 之后），必须用长按
  // 才测得出「还会冒出一个全选」这类双菜单回归。
  final center = tester.getCenter(finder);
  final g = await tester.startGesture(
    center,
    kind: PointerDeviceKind.mouse,
    buttons: kSecondaryButton,
  );
  await tester.pump(const Duration(milliseconds: 150));
  await g.up();
  await tester.pump(const Duration(milliseconds: 400));
  await tester.pumpAndSettle();
}

void main() {
  setUpAll(() {
    HttpOverrides.global = null;
  });

  testWidgets('作品卡片右键刮削：打开与影片内相同的刮削弹窗，弹窗里可重新刮削', (tester) async {
    await tester.runAsync(() async {
      final mock = _MockState();
      await _openFoldersPage(tester, mock);

      await _rightClick(tester, find.text('片A'));
      expect(find.text('刮削'), findsOneWidget);
      expect(find.text('移动'), findsOneWidget);
      expect(find.text('删除'), findsOneWidget);
      await tester.tap(find.text('刮削'));
      await _pumpReal(tester, 400);

      // 电影分类 → 影片布局（按名称手动刮削… / 重新刮削），不是直接后台刮。
      expect(find.text('按名称手动刮削…'), findsOneWidget);
      expect(find.text('重新刮削'), findsOneWidget);
      expect(mock.scrapeCalls, isEmpty, reason: '弹窗打开时不自动刮削');

      await tester.tap(find.text('重新刮削'));
      await _waitUntil(tester, () => mock.scrapeCalls.isNotEmpty);
      await _pumpReal(tester, 400);
      expect(mock.scrapeCalls, hasLength(1));
      expect(mock.scrapeCalls.first, isEmpty);
      expect(find.text('重新刮削'), findsNothing, reason: '刮削成功后弹窗关闭');
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });

  testWidgets('作品卡片右键删除：确认后走批量删除接口并刷新', (tester) async {
    await tester.runAsync(() async {
      final mock = _MockState();
      await _openFoldersPage(tester, mock);
      final before = mock.worksRequests;

      await _rightClick(tester, find.text('片A'));
      await tester.tap(find.text('删除'));
      await _pumpReal(tester, 300);
      expect(find.text('删除作品'), findsOneWidget);
      await tester.tap(find.widgetWithText(FilledButton, '删除'));
      await _waitUntil(tester, () => mock.batchCalls.isNotEmpty);
      await _pumpReal(tester, 400);

      expect(mock.batchCalls.first['action'], 'delete');
      expect(mock.batchCalls.first['work_ids'], [101]);
      expect(mock.worksRequests, greaterThan(before));
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });

  testWidgets('作品卡片右键「多选」：进入批量模式并选中该作品', (tester) async {
    await tester.runAsync(() async {
      final mock = _MockState();
      await _openFoldersPage(tester, mock);

      await _rightClick(tester, find.text('片A'));
      expect(find.text('多选'), findsOneWidget);
      await tester.tap(find.text('多选'));
      await _pumpReal(tester, 300);

      expect(find.text('退出批量'), findsOneWidget);
      expect(find.text('已选 1 项'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });

  testWidgets('多选模式下 Esc 退出多选（经 ShellNavigation.handleEscape 级联）', (
    tester,
  ) async {
    await tester.runAsync(() async {
      final mock = _MockState();
      final nav = ShellNavigation(initialTab: 1);
      addTearDown(nav.dispose);
      await _openFoldersPage(tester, mock, nav: nav);

      // 进入多选前：没有页面模式拦截器，也没返回栈 → 不消费 Esc。
      expect(nav.handleEscape(), isFalse);

      await _rightClick(tester, find.text('片A'));
      await tester.tap(find.text('多选'));
      await _pumpReal(tester, 300);
      expect(find.text('退出批量'), findsOneWidget);
      expect(find.text('已选 1 项'), findsOneWidget);

      // Esc 被页面多选拦截器消费 → 退出多选、清空选择。
      expect(nav.handleEscape(), isTrue);
      await _pumpReal(tester, 300);
      expect(find.text('退出批量'), findsNothing);
      expect(find.text('已选 1 项'), findsNothing);

      // 退出后不再拦截。
      expect(nav.handleEscape(), isFalse);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });

  testWidgets('文件夹右键：刮削提示不支持；删除/移动走文件夹接口', (tester) async {
    await tester.runAsync(() async {
      final mock = _MockState();
      await _openFoldersPage(tester, mock);

      await tester.tap(find.text('文件夹').first);
      await _waitUntil(tester, () => find.text('剧集A').evaluate().isNotEmpty);
      await _pumpReal(tester, 300);

      // 文件夹右键：第一项是「设置封面」（卡片上的封面按钮已挪走），
      // 另有「不可刮削」一次性把整个子树的 可刮削 关掉。
      await _rightClick(tester, find.text('剧集A'));
      expect(find.text('设置封面'), findsOneWidget);
      expect(find.text('不可刮削'), findsOneWidget);
      expect(find.text('刮削'), findsNothing);
      expect(find.text('全选'), findsNothing, reason: '卡片右键菜单不应带出文字选区菜单');
      await tester.tap(find.text('不可刮削'));
      await _waitUntil(tester, () => mock.folderScrapableCalls.isNotEmpty);
      await _pumpReal(tester, 300);
      expect(mock.folderScrapableCalls.first['path'], '剧集A');
      expect(mock.folderScrapableCalls.first['scrapable'], false);
      expect(find.textContaining('设为不可刮削'), findsOneWidget);
      expect(mock.scrapeCalls, isEmpty);

      // 文件夹删除：确认后调文件夹删除接口。
      await _rightClick(tester, find.text('剧集A'));
      await tester.tap(find.text('删除'));
      await _pumpReal(tester, 300);
      expect(find.text('删除文件夹'), findsOneWidget);
      await tester.tap(find.widgetWithText(FilledButton, '删除'));
      await _waitUntil(tester, () => mock.folderDeleteCalls.isNotEmpty);
      await _pumpReal(tester, 400);
      expect(mock.folderDeleteCalls.first['path'], '剧集A');

      // 文件夹移动：复用移动弹窗，提交后调文件夹移动接口。
      await _rightClick(tester, find.text('剧集A'));
      await tester.tap(find.text('移动'));
      await _pumpReal(tester, 500);
      expect(find.text('移动文件夹'), findsOneWidget);
      expect(find.textContaining('剧集A · 2 个文件'), findsOneWidget);
      await _waitUntil(tester, () => find.text('移动到此处').evaluate().isNotEmpty);
      await tester.tap(find.text('移动到此处'));
      await _waitUntil(tester, () => mock.folderMoveCalls.isNotEmpty);
      await _pumpReal(tester, 400);
      expect(mock.folderMoveCalls.first['path'], '剧集A');
      expect(mock.folderMoveCalls.first['target_library_id'], 8);
      expect(mock.folderMoveCalls.first['target_path'], '');
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });

  testWidgets('文件夹内单个媒体右键：刮削/删除走单文件接口', (tester) async {
    await tester.runAsync(() async {
      final mock = _MockState();
      await _openFoldersPage(tester, mock);

      await tester.tap(find.text('文件夹').first);
      await _waitUntil(tester, () => find.text('文件A').evaluate().isNotEmpty);
      await _pumpReal(tester, 300);

      await _rightClick(tester, find.text('文件A'));
      await tester.tap(find.text('刮削'));
      await _pumpReal(tester, 400);
      // 无作品 kind：名称为「名称搜索 / 链接搜索」双 tab 弹窗。
      expect(find.text('名称搜索'), findsOneWidget);
      expect(find.text('链接搜索'), findsOneWidget);
      await tester.tap(find.text('链接搜索'));
      await _pumpReal(tester, 300);
      final urlField = find.byWidgetPredicate(
        (w) => w is TextField && w.decoration?.hintText == '粘贴作品页 URL',
      );
      expect(urlField, findsOneWidget);
      await tester.enterText(urlField, 'https://javdb.com/v/abc');
      await _pumpReal(tester, 200);
      await tester.tap(find.text('通过此地址获取'));
      await _waitUntil(tester, () => mock.scrapeCalls.isNotEmpty);
      await _pumpReal(tester, 400);
      expect(mock.scrapeCalls, hasLength(1));
      expect(mock.scrapeCalls.first['url'], 'https://javdb.com/v/abc');
      expect(find.text('通过此地址获取'), findsNothing, reason: '成功后弹窗关闭');

      await _rightClick(tester, find.text('文件A'));
      await tester.tap(find.text('删除'));
      await _pumpReal(tester, 300);
      expect(find.text('删除媒体文件'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });

  testWidgets('媒体文件/文件夹右键「截帧封面」走对应接口', (tester) async {
    await tester.runAsync(() async {
      final mock = _MockState();
      await _openFoldersPage(tester, mock);

      await tester.tap(find.text('文件夹').first);
      await _waitUntil(tester, () => find.text('剧集A').evaluate().isNotEmpty);
      await _pumpReal(tester, 300);

      await _rightClick(tester, find.text('剧集A'));
      expect(find.text('截帧封面'), findsOneWidget);
      await tester.tap(find.text('截帧封面'));
      await _waitUntil(tester, () => mock.folderFrameCalls.isNotEmpty);
      await _pumpReal(tester, 200);
      expect(mock.folderFrameCalls.first['path'], '剧集A');
      expect(find.textContaining('已开始截帧封面'), findsWidgets);

      await _rightClick(tester, find.text('文件A'));
      expect(find.text('截帧封面'), findsOneWidget);
      await tester.tap(find.text('截帧封面'));
      await _waitUntil(tester, () => mock.fileFrameCalls.isNotEmpty);
      await _pumpReal(tester, 200);
      expect(mock.fileFrameCalls, hasLength(1));
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });
}
