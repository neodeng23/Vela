import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/library_scope.dart';
import 'package:vela_desktop/pages/home_page.dart';
import 'package:vela_desktop/pages/series_page.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/shell.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/shell_navigation.dart';

Map<String, dynamic> _libJson(int id, String name, String kind) => {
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

Map<String, dynamic> _cardJson(int id, String title, {String kind = 'movie'}) =>
    {
      'id': id,
      'kind': kind,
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

Map<String, dynamic> _episodeDetailJson(
  int id,
  String title,
  int fileId,
  String path,
) => {
  'id': id,
  'kind': 'episode',
  'title': title,
  'original_title': '',
  'year': 2024,
  'release_date': '',
  'duration_sec': 1200,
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
  'files': [
    {
      'id': fileId,
      'library_id': 8,
      'library_name': '影视',
      'file_kind': 'video',
      'relative_path': path,
      'file_name': path,
      'size_bytes': 1024,
      'valid': 1,
      'projection': 'flat',
    },
  ],
  'progress': {'position_sec': 0, 'duration_sec': 1200, 'finished': false},
  'series_id': 55,
  'season_number': 1,
  'episode_number': 1,
  'series_title': '测试剧集',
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

Map<String, dynamic> _seriesJson() => {
  'id': 55,
  'title': '测试剧集',
  'original_title': '',
  'year': 2024,
  'release_date': '',
  'end_date': '',
  'synopsis': '',
  'critic_rating': 8.5,
  'critic_rating_source': 'user',
  'genres': ['剧情'],
  'production_countries': <dynamic>[],
  'tmdb_id': '',
  'poster_id': 0,
  'backdrop_id': 0,
  'library_id': 8,
  'library_name': '影视',
  'category_path': '',
  'category_label': '',
  'episode_count': 2,
  'seasons': [
    {
      'id': 5501,
      'season_number': 1,
      'name': '第 1 季',
      'episodes': [
        {
          'id': 101,
          'title': '第 1 集',
          'episode_number': 1,
          'duration_sec': 1200,
          'position_sec': 0,
          'progress_duration': 1200,
          'finished': false,
          'file_id': 401,
          'relative_path': 'S01E01.mkv',
        },
        {
          'id': 102,
          'title': '第 2 集',
          'episode_number': 2,
          'duration_sec': 1200,
          'position_sec': 0,
          'progress_duration': 1200,
          'finished': false,
          'file_id': 402,
          'relative_path': 'S01E02.mkv',
        },
      ],
    },
  ],
  'scrape_records': <dynamic>[],
};

class _MockState {
  final List<Map<String, String>> workRequests = [];
  final List<int> workDetailIds = [];
  int seriesCalls = 0;
  bool noPlayable102 = false;
  bool error102 = false;
  int delay102Ms = 0;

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
        workRequests.add(Map<String, String>.from(query));
        final lib = query['library'] ?? '';
        if (lib.contains('1') && !lib.contains('8')) {
          payload = {
            'items': [_cardJson(201, 'J库片A')],
            'total': 1,
            'page': 1,
            'limit': 120,
          };
        } else {
          payload = {
            'items': [_cardJson(55, '测试剧集', kind: 'series')],
            'total': 1,
            'page': 1,
            'limit': 120,
          };
        }
      } else if (req.method == 'GET' && path == '/api/works/101') {
        workDetailIds.add(101);
        payload = _episodeDetailJson(101, '第 1 集', 401, 'S01E01.mkv');
      } else if (req.method == 'GET' && path == '/api/works/102') {
        workDetailIds.add(102);
        if (delay102Ms > 0) {
          await Future<void>.delayed(Duration(milliseconds: delay102Ms));
        }
        if (error102) {
          final bytes = utf8.encode(jsonEncode({'error': 'boom'}));
          req.response
            ..statusCode = HttpStatus.internalServerError
            ..headers.contentLength = bytes.length
            ..add(bytes);
          await req.response.close();
          return;
        }
        final detail = _episodeDetailJson(102, '第 2 集', 402, 'S01E02.mkv');
        if (noPlayable102) detail['files'] = <dynamic>[];
        payload = detail;
      } else if (req.method == 'GET' && path == '/api/series/55') {
        seriesCalls++;
        payload = _seriesJson();
      } else if (req.method == 'GET' && path.startsWith('/api/files/')) {
        payload = {'audio': <dynamic>[], 'subtitles': <dynamic>[]};
      } else if (req.method == 'GET' && path == '/api/sync/status') {
        payload = {
          'running': false,
          'paused': false,
          'base_url': '',
          'last_sync_at': '',
        };
      } else if (req.method == 'GET' && path == '/api/logs') {
        payload = {'lines': <dynamic>[], 'exists': false};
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

class MockServerHandle {
  MockServerHandle(this.server, this.baseUrl);
  final HttpServer server;
  final String baseUrl;

  static Future<MockServerHandle> start(_MockState mock) async {
    final s = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    s.listen(mock.handle, onError: (_) {});
    addTearDown(() => s.close(force: true));
    return MockServerHandle(s, 'http://127.0.0.1:${s.port}');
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
  final dir = Directory.systemTemp.createTempSync('vela_series_fix_test_');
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

Future<void> _expectSwitchCrashGuards(WidgetTester tester) async {
  final second = find.widgetWithText(FilledButton, '播放').at(1);
  await tester.ensureVisible(second);
  await tester.tap(second);
  await tester.pump();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUpAll(() {
    HttpOverrides.global = null;
    _installChannelMocks();
  });

  testWidgets('SeriesPage 点某一集直接内嵌播放，不再跳到单集详情页', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = _MockState();
      final handle = await MockServerHandle.start(mock);
      final api = ApiClient(handle.baseUrl);
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: SeriesPage(
              api: api,
              seriesId: 55,
              title: '测试剧集',
              playerBuilder: (ctx, detail, file, defaultPlayer) =>
                  Center(child: Text('FAKE_PLAYER_${file.id}')),
            ),
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.widgetWithText(FilledButton, '播放').evaluate().isNotEmpty,
      );

      // 点第一行「播放」→ 内嵌播放器出现、没跳单集详情页、发了该集详情请求。
      await tester.tap(find.widgetWithText(FilledButton, '播放').first);
      await _waitUntil(
        tester,
        () => find.text('FAKE_PLAYER_401').evaluate().isNotEmpty,
      );
      expect(find.textContaining('正在播放'), findsOneWidget);
      expect(mock.workDetailIds, contains(101));
      expect(find.byType(WorkDetailPage), findsNothing);
      expect(find.byType(SeriesPage), findsOneWidget);

      // 收起播放器 → 播放器消失并刷新剧集进度。
      final seriesBefore = mock.seriesCalls;
      await tester.tap(find.widgetWithText(TextButton, '收起播放器'));
      await _waitUntil(
        tester,
        () => find.text('FAKE_PLAYER_401').evaluate().isEmpty,
      );
      await _pumpReal(tester, 300);
      expect(find.textContaining('正在播放'), findsNothing);
      expect(mock.seriesCalls, greaterThan(seriesBefore));

      // 点第二集 → 播放器切到 402。
      final secondPlay = find.widgetWithText(FilledButton, '播放').at(1);
      await tester.ensureVisible(secondPlay);
      await tester.tap(secondPlay);
      await _waitUntil(
        tester,
        () => find.text('FAKE_PLAYER_402').evaluate().isNotEmpty,
      );
      expect(mock.workDetailIds.last, 102);
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('切媒体库后内容 tab 退回根并跟随新库，不再停留旧剧集页', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = _MockState();
      final handle = await MockServerHandle.start(mock);
      await tester.pumpWidget(
        MaterialApp(
          title: 'Vela',
          theme: buildVelaTheme(),
          home: ShellPage(
            config: AppConfig(mode: AppMode.connect, baseUrl: handle.baseUrl),
            onResetConfig: () async {},
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.byType(HomePage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 600);
      final scope = LibraryScopeScope.of(tester.element(find.byType(HomePage)));
      scope.selectOnly(8);
      await _pumpReal(tester, 600);

      // 内容 tab → 库8 的剧集卡 → 进剧集页。
      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _waitUntil(tester, () => find.text('测试剧集').evaluate().isNotEmpty);
      await tester.tap(find.text('测试剧集').first);
      await _waitUntil(
        tester,
        () => find.byType(SeriesPage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 400);
      expect(find.byType(SeriesPage), findsOneWidget);

      // 切到库 J：内容 tab 栈应退回根并显示新库列表，而不是旧剧集页。
      scope.selectOnly(1);
      await _pumpReal(tester, 900);
      expect(find.byType(SeriesPage), findsNothing);
      await _waitUntil(tester, () => find.text('J库片A').evaluate().isNotEmpty);
      expect(find.text('J库片A'), findsOneWidget);
      expect(find.text('测试剧集'), findsNothing);

      // 再切首页再回内容：仍应是新库内容页。
      await tester.tap(find.byKey(shellTabButtonKey(0)));
      await _pumpReal(tester, 500);
      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _pumpReal(tester, 500);
      expect(find.byType(SeriesPage), findsNothing);
      expect(find.text('J库片A'), findsOneWidget);
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 200);
    });
  });

  testWidgets('剧集页面包屑「首页」后内容 tab 不残留旧剧集页', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = _MockState();
      final handle = await MockServerHandle.start(mock);
      await tester.pumpWidget(
        MaterialApp(
          title: 'Vela',
          theme: buildVelaTheme(),
          home: ShellPage(
            config: AppConfig(mode: AppMode.connect, baseUrl: handle.baseUrl),
            onResetConfig: () async {},
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.byType(HomePage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 600);
      final scope = LibraryScopeScope.of(tester.element(find.byType(HomePage)));
      scope.selectOnly(8);
      await _pumpReal(tester, 500);

      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _waitUntil(tester, () => find.text('测试剧集').evaluate().isNotEmpty);
      await tester.tap(find.text('测试剧集').first);
      await _waitUntil(
        tester,
        () => find.byType(SeriesPage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 400);

      // 剧集页面包屑「首页」→ 回首页 tab，并把内容 tab 的剧集页退栈。
      await tester.tap(find.widgetWithText(TextButton, '首页'));
      await _pumpReal(tester, 600);
      expect(find.byType(HomePage), findsOneWidget);

      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _pumpReal(tester, 600);
      expect(find.byType(SeriesPage), findsNothing);
      expect(find.text('测试剧集'), findsOneWidget);
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('播放中切到没有媒体文件的集：显示错误条且不崩溃', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = _MockState();
      final handle = await MockServerHandle.start(mock);
      final api = ApiClient(handle.baseUrl);
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: SeriesPage(
              api: api,
              seriesId: 55,
              title: '测试剧集',
              playerBuilder: (ctx, detail, file, defaultPlayer) =>
                  Center(child: Text('FAKE_PLAYER_${file.id}')),
            ),
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.widgetWithText(FilledButton, '播放').evaluate().isNotEmpty,
      );
      await tester.tap(find.widgetWithText(FilledButton, '播放').first);
      await _waitUntil(
        tester,
        () => find.text('FAKE_PLAYER_401').evaluate().isNotEmpty,
      );

      // 正在播第 1 集时点第 2 集（该集没有可播放文件）→ 旧播放器收起、显示错误条、不崩溃。
      mock.noPlayable102 = true;
      await _expectSwitchCrashGuards(tester);
      await _waitUntil(
        tester,
        () => find.text('这一集没有可播放的媒体文件').evaluate().isNotEmpty,
      );
      expect(tester.takeException(), isNull);
      expect(find.byType(SeriesPage), findsOneWidget);
      expect(find.text('FAKE_PLAYER_401'), findsNothing);

      // 关闭错误条后播放区消失，再点第 1 集可正常播。
      await tester.tap(find.widgetWithText(TextButton, '关闭'));
      await _pumpReal(tester, 200);
      expect(find.text('这一集没有可播放的媒体文件'), findsNothing);
      await tester.tap(find.widgetWithText(FilledButton, '播放').first);
      await _waitUntil(
        tester,
        () => find.text('FAKE_PLAYER_401').evaluate().isNotEmpty,
      );
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('播放中切到接口报错的集：显示加载失败且不崩溃', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = _MockState();
      final handle = await MockServerHandle.start(mock);
      final api = ApiClient(handle.baseUrl);
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: SeriesPage(
              api: api,
              seriesId: 55,
              title: '测试剧集',
              playerBuilder: (ctx, detail, file, defaultPlayer) =>
                  Center(child: Text('FAKE_PLAYER_${file.id}')),
            ),
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.widgetWithText(FilledButton, '播放').evaluate().isNotEmpty,
      );
      await tester.tap(find.widgetWithText(FilledButton, '播放').first);
      await _waitUntil(
        tester,
        () => find.text('FAKE_PLAYER_401').evaluate().isNotEmpty,
      );

      mock.error102 = true;
      await _expectSwitchCrashGuards(tester);
      await _waitUntil(
        tester,
        () => find.textContaining('加载这一集失败').evaluate().isNotEmpty,
      );
      expect(tester.takeException(), isNull);
      expect(find.byType(SeriesPage), findsOneWidget);
      expect(find.text('FAKE_PLAYER_401'), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('切集加载中旧播放器立即收起，不出现标题与画面错位', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = _MockState();
      final handle = await MockServerHandle.start(mock);
      final api = ApiClient(handle.baseUrl);
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: SeriesPage(
              api: api,
              seriesId: 55,
              title: '测试剧集',
              playerBuilder: (ctx, detail, file, defaultPlayer) =>
                  Center(child: Text('FAKE_PLAYER_${file.id}')),
            ),
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.widgetWithText(FilledButton, '播放').evaluate().isNotEmpty,
      );
      await tester.tap(find.widgetWithText(FilledButton, '播放').first);
      await _waitUntil(
        tester,
        () => find.text('FAKE_PLAYER_401').evaluate().isNotEmpty,
      );

      mock.delay102Ms = 700;
      await _expectSwitchCrashGuards(tester);
      await _pumpReal(tester, 150);
      // 加载期间：旧播放器应已收起，显示「正在载入第 2 集」占位。
      expect(find.text('FAKE_PLAYER_401'), findsNothing);
      expect(find.textContaining('正在载入'), findsOneWidget);
      expect(find.textContaining('正在播放'), findsNothing);

      await _waitUntil(
        tester,
        () => find.text('FAKE_PLAYER_402').evaluate().isNotEmpty,
        timeoutMs: 5000,
      );
      expect(find.text('FAKE_PLAYER_402'), findsOneWidget);
      expect(find.text('FAKE_PLAYER_401'), findsNothing);
      expect(find.textContaining('正在播放'), findsOneWidget);
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });

  testWidgets('单库选择下内容页正常跟随切库（无详情页时）', (tester) async {
    _setupPaths();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      final mock = _MockState();
      final handle = await MockServerHandle.start(mock);
      await tester.pumpWidget(
        MaterialApp(
          title: 'Vela',
          theme: buildVelaTheme(),
          home: ShellPage(
            config: AppConfig(mode: AppMode.connect, baseUrl: handle.baseUrl),
            onResetConfig: () async {},
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.byType(HomePage).evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 600);
      final scope = LibraryScopeScope.of(tester.element(find.byType(HomePage)));
      scope.selectOnly(8);
      await _pumpReal(tester, 500);

      await tester.tap(find.byKey(shellTabButtonKey(1)));
      await _waitUntil(tester, () => find.text('测试剧集').evaluate().isNotEmpty);
      expect(find.text('测试剧集'), findsOneWidget);

      scope.selectOnly(1);
      await _waitUntil(tester, () => find.text('J库片A').evaluate().isNotEmpty);
      expect(find.text('J库片A'), findsOneWidget);
      expect(find.text('测试剧集'), findsNothing);
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 150);
    });
  });
}
