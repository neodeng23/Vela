import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/pages/series_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/theme.dart';

Map<String, dynamic> _seriesJson() => {
  'id': 56,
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
  'episode_count': 3,
  'seasons': [
    {
      'id': 5601,
      'season_number': 1,
      'name': '第 1 季',
      'episodes': [
        for (var i = 1; i <= 3; i++)
          {
            'id': 200 + i,
            'title': '第 $i 集',
            'episode_number': i,
            'duration_sec': 1200,
            'position_sec': 0,
            'progress_duration': 1200,
            'finished': false,
            'file_id': 500 + i,
            'relative_path': 'S01E0$i.mkv',
          },
      ],
    },
  ],
  'scrape_records': <dynamic>[],
};

Map<String, dynamic> _episodeDetailJson(int id) {
  final n = id - 200;
  return {
    'id': id,
    'kind': 'episode',
    'title': '第 $n 集',
    'year': 2024,
    'duration_sec': 1200,
    'critic_rating': 0,
    'cover_shape': '',
    'genres': <dynamic>[],
    'persons': <dynamic>[],
    'tags': <dynamic>[],
    'images': <dynamic>[],
    'files': [
      {
        'id': 500 + n,
        'library_id': 8,
        'library_name': '影视',
        'file_kind': 'video',
        'relative_path': 'S01E0$n.mkv',
        'file_name': 'S01E0$n.mkv',
        'size_bytes': 1024,
        'valid': 1,
        'projection': 'flat',
      },
    ],
    'progress': {'position_sec': 0, 'duration_sec': 1200, 'finished': false},
    'series_id': 56,
    'season_number': 1,
    'episode_number': n,
    'series_title': '测试剧集',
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

Future<void> _handle(HttpRequest req) async {
  final path = req.uri.path;
  Object? payload;
  if (path.startsWith('/image/')) {
    req.response.statusCode = HttpStatus.notFound;
    await req.response.close();
    return;
  }
  if (path == '/api/series/56') {
    payload = _seriesJson();
  } else if (path.startsWith('/api/works/')) {
    final id = int.tryParse(path.substring('/api/works/'.length)) ?? 0;
    payload = _episodeDetailJson(id);
  } else if (path.startsWith('/api/files/')) {
    payload = {'audio': <dynamic>[], 'subtitles': <dynamic>[]};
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

  testWidgets('继续观看起点：SeriesPage(initialEpisodeId) 加载完直接播那一集', (tester) async {
    final dir = Directory.systemTemp.createTempSync('vela_series_autoplay_');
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
              seriesId: 56,
              title: '测试剧集',
              initialEpisodeId: 202,
              playerBuilder: (ctx, detail, file, defaultPlayer) =>
                  Center(child: Text('FAKE_PLAYER_${file.id}')),
            ),
          ),
        ),
      );
      await _waitUntil(
        tester,
        () => find.textContaining('FAKE_PLAYER_').evaluate().isNotEmpty,
      );
      await _pumpReal(tester, 300);
      // 第 2 集（work 202 / file 502）自动开播，而不是第 1 集。
      expect(find.text('FAKE_PLAYER_502'), findsOneWidget);
      expect(find.textContaining('正在播放 · 第 2 集'), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });
}
