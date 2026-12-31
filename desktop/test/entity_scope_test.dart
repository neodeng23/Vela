import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/library_scope.dart';
import 'package:vela_desktop/pages/entity_page.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/pages/home_page.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/shell.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';
import 'package:vela_desktop/shell_navigation.dart';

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
  'persons': [
    {'person_id': 7, 'name': '演员甲', 'role': 'actress', 'order': 0},
  ],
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
  'library_id': 8,
  'library_name': '影视',
  'library_kind': 'mixed',
  'climax_count': 0,
  'is_favorite': 0,
  'is_watched': 0,
  'user_rating': 0,
  'scrape_records': <dynamic>[],
};

class _MockState {
  final List<Map<String, String>> worksRequests = [];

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
        final pid = query['person_id'];
        if (pid != null) {
          final n = pid == '7' ? 2 : 0;
          payload = {
            'items': [for (var i = 0; i < n; i++) _cardJson(101 + i, '演员作品$i')],
            'total': n,
            'page': 1,
            'limit': 120,
          };
        } else {
          final n = 24;
          payload = {
            'items': [for (var i = 0; i < n; i++) _cardJson(101 + i, '片$i')],
            'total': n,
            'page': 1,
            'limit': 120,
          };
        }
      } else if (req.method == 'GET' && path.startsWith('/api/works/')) {
        final id = int.tryParse(path.split('/').last) ?? 0;
        payload = _movieDetailJson(id, '片$id');
      } else if (req.method == 'GET' && path == '/api/persons/7') {
        payload = {
          'id': 7,
          'name': '演员甲',
          'kind': 'person',
          'category': 'japanese_adult',
          'work_count': 2,
          'birthday': '1994-02-03',
          'height_cm': 160,
          'cup': 'E',
        };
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
          'version': '0.0.4',
          'buildNumber': '4',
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
  final dir = Directory.systemTemp.createTempSync('vela_entity_scope_test_');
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

Future<_MockState> _pumpShell(WidgetTester tester) async {
  _setupPaths();
  tester.view.physicalSize = const Size(1440, 900);
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.reset);
  final mock = _MockState();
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

/// 内容 tab → 影片卡 → 作品详情 → 点演员 → 演员页（路由名 entity）。
Future<void> _openEntityFromContent(
  WidgetTester tester,
  LibraryScope scope,
) async {
  scope.selectOnly(8);
  await _pumpReal(tester, 300);
  await tester.tap(find.byKey(shellTabButtonKey(1)));
  await _waitUntil(
    tester,
    () =>
        find.byType(FoldersPage).evaluate().isNotEmpty &&
        find.byType(PosterCard).evaluate().isNotEmpty,
  );
  await _pumpReal(tester, 300);
  await tester.tap(find.byType(PosterCard).hitTestable().first);
  await _waitUntil(
    tester,
    () => find.byType(WorkDetailPage).evaluate().isNotEmpty,
  );
  await _pumpReal(tester, 300);
  await tester.tap(find.text('演员甲'));
  await _waitUntil(tester, () => find.byType(EntityPage).evaluate().isNotEmpty);
  await _pumpReal(tester, 300);
}

void main() {
  setUpAll(() {
    _installChannelMocks();
    HttpOverrides.global = null;
  });

  testWidgets('切媒体库时演员页不弹出：留在演员页并按新库重拉作品', (tester) async {
    await tester.runAsync(() async {
      final mock = await _pumpShell(tester);
      final scope = LibraryScopeScope.of(tester.element(find.byType(HomePage)));
      await _openEntityFromContent(tester, scope);
      expect(find.byType(EntityPage), findsOneWidget);
      expect(
        mock.worksRequests.where(
          (r) => r['person_id'] == '7' && r['library'] == '8',
        ),
        isNotEmpty,
      );

      // 切库（只选 J）：旧行为会把内容 tab 的栈弹回根（演员页没了）；
      // 现在应留在演员页，只按新库重拉作品。
      scope.selectOnly(1);
      await _pumpReal(tester, 500);
      expect(find.byType(EntityPage), findsOneWidget);
      expect(
        mock.worksRequests.where(
          (r) => r['person_id'] == '7' && r['library'] == '1',
        ),
        isNotEmpty,
      );

      // 返回：先回作品详情页（演员页退出后堆栈恢复原样）。
      await tester.tap(find.byType(VelaBackButton));
      await _waitUntil(
        tester,
        () => find.byType(EntityPage).evaluate().isEmpty,
      );
      await _pumpReal(tester, 200);
      expect(find.byType(WorkDetailPage), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('切媒体库时非演员页的详情页仍然退栈回根（原行为保持）', (tester) async {
    await tester.runAsync(() async {
      await _pumpShell(tester);
      final scope = LibraryScopeScope.of(tester.element(find.byType(HomePage)));
      scope.selectOnly(8);
      await _pumpReal(tester, 300);
      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _waitUntil(
        tester,
        () =>
            find.byType(FoldersPage).evaluate().isNotEmpty &&
            find.byType(PosterCard).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 300);
      await tester.tap(find.byType(PosterCard).hitTestable().first);
      await _waitUntil(
        tester,
        () => find.byType(WorkDetailPage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 200);

      scope.selectOnly(1);
      await _pumpReal(tester, 500);
      expect(find.byType(WorkDetailPage), findsNothing);
      expect(find.byType(FoldersPage), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });
}
