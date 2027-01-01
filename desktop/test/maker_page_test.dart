import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/pages/maker_page.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/theme.dart';

Map<String, dynamic> _cardJson(int id, String title) => {
  'id': id,
  'kind': 'movie',
  'title': title,
  'year': 2025,
  'jav_number': 'ABC-$id',
  'rating': 4.0,
  'duration_sec': 3600,
  'cover_shape': 'portrait',
  'poster_id': 0,
  'poster': '',
  'position_sec': 0,
  'progress_duration': 0,
  'finished': false,
};

Map<String, dynamic> _workDetail(String maker) => {
  'id': 101,
  'kind': 'jav',
  'title': '测试影片',
  'year': 2024,
  'duration_sec': 6000,
  'critic_rating': 0,
  'cover_shape': 'portrait',
  'region': '',
  'region_label': '',
  'jav_number': 'ABC-101',
  'maker': maker,
  'director': '',
  'series_name': '',
  'persons': <dynamic>[],
  'tags': <dynamic>[],
  'images': <dynamic>[],
  'files': [
    {
      'id': 501,
      'library_id': 1,
      'file_kind': 'video',
      'relative_path': 'a/x.mp4',
      'file_name': 'x.mp4',
      'size_bytes': 1000,
      'valid': 1,
      'projection': 'flat',
    },
  ],
  'scrape_records': <dynamic>[],
  'genres': <dynamic>[],
  'library_id': 1,
  'library_name': '电影',
  'library_kind': 'jav',
  'is_favorite': 0,
  'is_watched': 0,
  'user_rating': 0,
  'scrapable': 1,
};

Future<void> _pumpReal(WidgetTester tester, int ms) async {
  final end = DateTime.now().add(Duration(milliseconds: ms));
  while (DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 50));
    await tester.pump(const Duration(milliseconds: 50));
  }
  await tester.pump();
}

Future<void> _waitUntil(WidgetTester tester, bool Function() cond) async {
  final end = DateTime.now().add(const Duration(seconds: 10));
  while (DateTime.now().isBefore(end) && !cond()) {
    await tester.pump();
    await Future<void>.delayed(const Duration(milliseconds: 50));
  }
  await tester.pump();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() {
    HttpOverrides.global = null;
  });

  testWidgets('作品详情的片商可点：进入片商页并列出该片商全部作品', (tester) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    await tester.runAsync(() async {
      final makerQueries = <Map<String, String>>[];
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) async {
        final path = req.uri.path;
        Object? payload;
        if (path == '/api/works/101') {
          payload = _workDetail('S1 NO.1 STYLE');
        } else if (path == '/api/works' &&
            req.uri.queryParameters['maker'] != null) {
          makerQueries.add(Map<String, String>.from(req.uri.queryParameters));
          payload = {
            'items': [_cardJson(8301, '片商片甲'), _cardJson(8302, '片商片乙')],
            'total': 2,
            'page': 1,
            'limit': 120,
          };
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
      });
      final api = ApiClient('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        api.close();
        await server.close(force: true);
      });

      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          // 真实应用里各 tab 的 Navigator 在 Shell 的 Scaffold 之内（有 Material
          // 祖先）；测试里补一层透明 Material，压进的新路由 PosterCard 才能找得到。
          builder: (context, child) =>
              Material(type: MaterialType.transparency, child: child),
          home: Scaffold(
            body: WorkDetailPage(api: api, workId: 101, title: '测试影片'),
          ),
        ),
      );
      await _waitUntil(
        tester,
        () =>
            find.byKey(const ValueKey('work-maker-link')).evaluate().isNotEmpty,
      );
      expect(find.text('S1 NO.1 STYLE'), findsOneWidget);

      await tester.tap(find.byKey(const ValueKey('work-maker-link')));
      await _pumpReal(tester, 300);
      await _waitUntil(tester, () => find.text('片商片甲').evaluate().isNotEmpty);

      expect(find.byType(MakerPage), findsOneWidget);
      expect(
        find.descendant(
          of: find.byType(MakerPage),
          matching: find.text('S1 NO.1 STYLE'),
        ),
        findsOneWidget,
      );
      expect(find.text('共 2 部'), findsOneWidget);
      expect(find.text('片商片甲'), findsOneWidget);
      expect(find.text('片商片乙'), findsOneWidget);
      expect(makerQueries, isNotEmpty);
      expect(makerQueries.first['maker'], 'S1 NO.1 STYLE');
    });
  });
}
