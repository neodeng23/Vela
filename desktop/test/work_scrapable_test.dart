import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/theme.dart';

Map<String, dynamic> _detail(int scrapable) => {
  'id': 101,
  'kind': 'movie',
  'title': '测试影片',
  'year': 2024,
  'duration_sec': 6000,
  'critic_rating': 0,
  'cover_shape': 'portrait',
  'region': '',
  'region_label': '',
  'persons': <dynamic>[],
  'tags': <dynamic>[],
  'images': <dynamic>[],
  'files': <dynamic>[],
  'scrape_records': <dynamic>[],
  'genres': <dynamic>[],
  'library_id': 1,
  'library_name': '电影',
  'library_kind': 'movie',
  'is_favorite': 0,
  'is_watched': 0,
  'user_rating': 0,
  'scrapable': scrapable,
};

Future<void> _pumpReal(WidgetTester tester, int ms) async {
  final end = DateTime.now().add(Duration(milliseconds: ms));
  while (DateTime.now().isBefore(end)) {
    await Future<void>.delayed(const Duration(milliseconds: 100));
    await tester.pump(const Duration(milliseconds: 100));
  }
  await tester.pump();
}

Future<void> _waitFor(WidgetTester tester, bool Function() cond) async {
  final deadline = DateTime.now().add(const Duration(seconds: 10));
  while (DateTime.now().isBefore(deadline) && !cond()) {
    await Future<void>.delayed(const Duration(milliseconds: 100));
    await tester.pump(const Duration(milliseconds: 100));
  }
  await tester.pump();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() {
    HttpOverrides.global = null;
  });

  testWidgets('作品详情「可刮削」：点击 PATCH scrapable 并在 可刮削/不可刮削 间切换', (tester) async {
    await tester.runAsync(() async {
      var scrapable = 1;
      final patches = <Map<String, dynamic>>[];
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) async {
        Object? payload;
        if (req.method == 'PATCH' && req.uri.path == '/api/works/101') {
          final body = await utf8.decoder.bind(req).join();
          final m = Map<String, dynamic>.from(jsonDecode(body) as Map);
          patches.add(m);
          if (m['scrapable'] is bool) {
            scrapable = (m['scrapable'] as bool) ? 1 : 0;
          }
          payload = {'ok': true};
        } else if (req.uri.path == '/api/works/101') {
          payload = _detail(scrapable);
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
          home: Scaffold(
            body: WorkDetailPage(api: api, workId: 101, title: '测试影片'),
          ),
        ),
      );
      await _waitFor(tester, () => find.text('可刮削').evaluate().isNotEmpty);
      await _pumpReal(tester, 300);
      expect(find.text('可刮削'), findsOneWidget);
      expect(find.text('不可刮削'), findsNothing);

      await tester.tap(find.text('可刮削'));
      await _waitFor(tester, () => patches.isNotEmpty);
      await _waitFor(tester, () => find.text('不可刮削').evaluate().isNotEmpty);
      expect(patches.single, {'scrapable': false});
      expect(find.text('不可刮削'), findsOneWidget);
      expect(find.text('可刮削'), findsNothing);

      await tester.tap(find.text('不可刮削'));
      await _waitFor(tester, () => patches.length == 2);
      await _waitFor(tester, () => find.text('可刮削').evaluate().isNotEmpty);
      expect(patches.last, {'scrapable': true});
      expect(tester.takeException(), isNull);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });
}
