import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/pages/series_page.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/theme.dart';

const int _epCount = 16;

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
  'episode_count': _epCount,
  'seasons': [
    {
      'id': 5501,
      'season_number': 1,
      'name': '第 1 季',
      'episodes': [
        for (var i = 1; i <= _epCount; i++)
          {
            'id': 100 + i,
            'title': '第 $i 集',
            'episode_number': i,
            'duration_sec': 1200,
            'position_sec': 0,
            'progress_duration': 1200,
            'finished': false,
            'file_id': 400 + i,
            'relative_path': 'S01E${i.toString().padLeft(2, '0')}.mkv',
          },
      ],
    },
  ],
  'scrape_records': <dynamic>[],
};

Map<String, dynamic> _episodeDetailJson(int id) {
  final n = id - 100;
  return {
    'id': id,
    'kind': 'episode',
    'title': '第 $n 集',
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
        'id': 400 + n,
        'library_id': 8,
        'library_name': '影视',
        'file_kind': 'video',
        'relative_path': 'S01E${n.toString().padLeft(2, '0')}.mkv',
        'file_name': 'S01E${n.toString().padLeft(2, '0')}.mkv',
        'size_bytes': 1024,
        'valid': 1,
        'projection': 'flat',
      },
    ],
    'progress': {'position_sec': 0, 'duration_sec': 1200, 'finished': false},
    'series_id': 55,
    'season_number': 1,
    'episode_number': n,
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
}

Map<String, dynamic> _multiDiscWorkJson() => {
  'id': 101,
  'kind': 'movie',
  'title': '多碟测试影片',
  'original_title': '',
  'year': 2024,
  'release_date': '',
  'duration_sec': 6000,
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
  'cover_shape': 'portrait',
  'genres': <dynamic>[],
  'persons': <dynamic>[],
  'images': <dynamic>[],
  'tags': [
    for (var i = 1; i <= 40; i++) {'id': i, 'name': '标签$i'},
  ],
  'files': [
    for (var i = 1; i <= 3; i++)
      {
        'id': 500 + i,
        'library_id': 8,
        'library_name': '影视',
        'file_kind': 'video',
        'relative_path': 'disc$i.mp4',
        'file_name': 'disc$i.mp4',
        'size_bytes': 1024 * i,
        'valid': 1,
        'projection': 'flat',
      },
  ],
  'progress': null,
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
  'scrapable': 0,
  'scrape_records': <dynamic>[],
};

Future<void> _handle(HttpRequest req) async {
  final path = req.uri.path;
  Object? payload;
  if (path.startsWith('/image/')) {
    req.response.statusCode = HttpStatus.notFound;
    await req.response.close();
    return;
  }
  if (path == '/api/series/55') {
    payload = _seriesJson();
  } else if (path == '/api/works/101') {
    payload = _multiDiscWorkJson();
  } else if (path.startsWith('/api/works/')) {
    final id = int.tryParse(path.substring('/api/works/'.length)) ?? 0;
    payload = _episodeDetailJson(id);
  } else if (path.startsWith('/api/files/')) {
    payload = {'audio': <dynamic>[], 'subtitles': <dynamic>[]};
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

Future<void> _pumpReal(WidgetTester tester, int ms) async {
  final end = DateTime.now().add(Duration(milliseconds: ms));
  while (DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 40));
    await tester.pump(const Duration(milliseconds: 40));
  }
  await tester.pump();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUpAll(() {
    HttpOverrides.global = null;
  });

  testWidgets('剧集页滚到列表下方再点某一集：播放器出现在可见区域', (tester) async {
    final dir = Directory.systemTemp.createTempSync('vela_series_scroll_test_');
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

    tester.view.physicalSize = const Size(1024, 768);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    await tester.runAsync(() async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) => _handle(req));
      addTearDown(() => server.close(force: true));
      final api = ApiClient('http://127.0.0.1:${server.port}');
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

      // 往下滚到剧集列表深处（顶部内容与播放器槽位都滚出屏幕外）。
      final scrollable = tester.state<ScrollableState>(
        find.byType(Scrollable).first,
      );
      await tester.drag(find.byType(ListView).first, const Offset(0, -1600));
      await tester.pump();
      await _pumpReal(tester, 200);
      expect(
        scrollable.position.pixels,
        greaterThan(600),
        reason: '应该已经滚到列表下方',
      );

      // 点当前可见的某一集的「播放」。
      final playButtons = find.widgetWithText(FilledButton, '播放');
      expect(playButtons.evaluate().isNotEmpty, isTrue);
      await tester.tap(playButtons.last, warnIfMissed: false);
      await _waitUntil(
        tester,
        () => find.textContaining('FAKE_PLAYER_').evaluate().isNotEmpty,
      );
      // 等滚动动画跑完。
      await _pumpReal(tester, 500);

      // 播放器应该滚回可见区域，用户能直接看到它开始播。
      final nowPlaying = find.textContaining('正在播放');
      expect(nowPlaying, findsOneWidget, reason: '播放器槽位应该在可见区域内被构建');
      final rect = tester.getRect(nowPlaying);
      expect(rect.top, greaterThanOrEqualTo(0));
      expect(rect.bottom, lessThanOrEqualTo(768));

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });

  testWidgets('多碟片详情滚到媒体源下方点某一碟：播放器出现在可见区域', (tester) async {
    final dir = Directory.systemTemp.createTempSync('vela_work_scroll_test_');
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

    tester.view.physicalSize = const Size(1024, 360);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    await tester.runAsync(() async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) => _handle(req));
      addTearDown(() => server.close(force: true));
      final api = ApiClient('http://127.0.0.1:${server.port}');
      addTearDown(api.close);

      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: WorkDetailPage(
              api: api,
              workId: 101,
              title: '多碟测试影片',
              playerBuilder: (ctx, detail, file, defaultPlayer) =>
                  Center(child: Text('FAKE_PLAYER_${file.id}')),
            ),
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.text('多碟测试影片').evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 200);

      final scrollable = tester.state<ScrollableState>(
        find
            .descendant(
              of: find.byType(ListView).first,
              matching: find.byType(Scrollable),
            )
            .first,
      );
      await tester.drag(find.byType(ListView).first, const Offset(0, -1600));
      await tester.pump();
      await _pumpReal(tester, 200);
      expect(
        scrollable.position.pixels,
        greaterThan(400),
        reason: '应该已经滚到媒体源列表附近',
      );

      final playButtons = find.widgetWithText(FilledButton, '播放');
      expect(playButtons.evaluate().isNotEmpty, isTrue);
      await tester.tap(playButtons.last, warnIfMissed: false);
      await _waitUntil(
        tester,
        () => find.textContaining('FAKE_PLAYER_').evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 500);

      final nowPlaying = find.textContaining('正在播放');
      expect(nowPlaying, findsOneWidget, reason: '播放器槽位应该在可见区域内被构建');
      final rect = tester.getRect(nowPlaying);
      expect(rect.top, greaterThanOrEqualTo(0));
      expect(rect.bottom, lessThanOrEqualTo(360));

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });
}
