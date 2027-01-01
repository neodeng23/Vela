import 'dart:convert';
import 'dart:io';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/pages/entity_page.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';

Map<String, dynamic> _cardJson(int id, String title) => {
  'id': id,
  'kind': 'jav',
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
  final List<Map<String, dynamic>> batchCalls = [];
  int worksRequests = 0;

  Future<void> handle(HttpRequest req) async {
    final path = req.uri.path;
    String body = '';
    if (req.method != 'GET') {
      body = await utf8.decoder.bind(req).join();
    }
    Object? payload;
    try {
      if (req.method == 'GET' && path == '/api/persons/7') {
        payload = {
          'id': 7,
          'name': '佐山爱',
          'kind': 'jav_performer',
          'category': 'japanese_adult',
          'image_id': 0,
          'work_count': 2,
          'aliases': <dynamic>[],
          'scrape_profile': false,
        };
      } else if (req.method == 'GET' && path == '/api/works') {
        worksRequests++;
        payload = {
          'items': [_cardJson(201, '片A'), _cardJson(202, '片B')],
          'total': 2,
          'page': 1,
          'limit': 120,
        };
      } else if (req.method == 'POST' && path == '/api/works/batch') {
        batchCalls.add(Map<String, dynamic>.from(jsonDecode(body) as Map));
        payload = {
          'ok': true,
          'failed': 0,
          'results': [
            {'work_id': 201, 'ok': true},
            {'work_id': 202, 'ok': true},
          ],
        };
      } else if (req.method == 'GET' &&
          path == '/api/persons/7/merge-candidates') {
        payload = {'items': <dynamic>[]};
      } else if (req.method == 'GET' && path == '/api/tags') {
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

Future<void> _rightClick(WidgetTester tester, Finder finder) async {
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

  testWidgets('演员详情页：右击作品「多选」进入批量并选中，可勾选第二部并删除', (tester) async {
    await tester.runAsync(() async {
      tester.view.physicalSize = const Size(1440, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);
      final mock = _MockState();
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen(mock.handle, onError: (_) {});
      addTearDown(() => server.close(force: true));
      final api = ApiClient('http://127.0.0.1:${server.port}');
      addTearDown(api.close);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: velaSelectionArea(
              EntityPage(api: api, kind: 'person', id: 7),
            ),
          ),
        ),
      );
      await _waitUntil(tester, () => find.text('片A').evaluate().isNotEmpty);
      await _pumpReal(tester, 300);
      expect(find.text('批量选择'), findsOneWidget);

      await _rightClick(tester, find.text('片A'));
      expect(find.text('多选'), findsOneWidget);
      await tester.tap(find.text('多选'));
      await _pumpReal(tester, 300);

      // 进入多选模式，且右击的那一部已选上。
      expect(find.text('退出批量'), findsOneWidget);
      expect(find.text('已选 1 项'), findsOneWidget);

      // 多选模式下点第二部 = 切换选中。
      await tester.tap(find.text('片B'));
      await _pumpReal(tester, 200);
      expect(find.text('已选 2 项'), findsOneWidget);

      // 删除所选 → 确认框 → 批量删除接口。
      await tester.tap(find.text('删除所选'));
      await _pumpReal(tester, 300);
      expect(find.text('删除作品'), findsOneWidget);
      await tester.tap(find.widgetWithText(FilledButton, '删除'));
      await _waitUntil(tester, () => mock.batchCalls.isNotEmpty);
      await _pumpReal(tester, 400);
      expect(mock.batchCalls.first['action'], 'delete');
      expect(mock.batchCalls.first['work_ids'], [201, 202]);
      expect(find.text('退出批量'), findsNothing, reason: '删除后退出多选');
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });
}
