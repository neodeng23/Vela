import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/theme.dart';

Map<String, dynamic> _libJson(
  int id,
  String name, {
  String source = '115',
  String rootCid = '',
}) => {
  'id': id,
  'name': name,
  'kind': 'jav',
  'source': source,
  'video_count': 10,
  'matched_count': 10,
  'unmatched_count': 0,
  'root_cid': rootCid,
  'root_path': source == 'local' ? '/tmp/vela-move-test' : '',
  'scan_settings': <String, dynamic>{},
  'region': '',
};

class _MockState {
  final List<String> browseCids = [];
  final List<String> searchQueries = [];
  final List<String> categoryPathCids = [];

  Future<void> handle(HttpRequest req) async {
    final path = req.uri.path;
    final query = req.uri.queryParameters;
    Object? payload;
    try {
      if (req.method == 'GET' && path == '/api/libraries') {
        payload = {
          'items': [
            _libJson(1, 'J', rootCid: 'rootJ'),
            _libJson(6, 'new', rootCid: 'rootN'),
          ],
        };
      } else if (req.method == 'GET' && path == '/api/115/browse') {
        final cid = query['cid'] ?? '';
        browseCids.add(cid);
        payload = {
          'cid': cid,
          'dirs': cid == 'rootJ'
              ? [
                  {'id': 'cid-a', 'name': '山岸琴音'},
                ]
              : <dynamic>[],
        };
      } else if (req.method == 'GET' &&
          path == '/api/libraries/1/folders/search') {
        searchQueries.add(query['q'] ?? '');
        payload = {
          'items': [
            {'name': '合集', 'path': '山岸琴音/合集', 'cid': 'cid-sub', 'count': 2},
          ],
          'total': 1,
        };
      } else if (req.method == 'GET' && path == '/api/115/category-path') {
        final cid = query['cid'] ?? '';
        categoryPathCids.add(cid);
        payload = {
          'cid': cid,
          'name': '合集',
          'ancestors': [
            {'cid': 'rootJ', 'name': 'J'},
            {'cid': 'cid-a', 'name': '山岸琴音'},
          ],
        };
      } else {
        payload = {'ok': true};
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

void main() {
  setUpAll(() {
    HttpOverrides.global = null;
  });

  testWidgets('移动弹窗：默认目标库 J、搜索框全库搜文件夹并可跳入、移动时显示进度条', (tester) async {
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

      int? movedLib;
      String? movedCid;
      final gate = Completer<void>();

      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Builder(
            builder: (ctx) => Scaffold(
              body: Center(
                child: TextButton(
                  onPressed: () {
                    Navigator.of(ctx).push(
                      MaterialPageRoute<bool>(
                        builder: (_) => MoveDialog(
                          api: api,
                          sourceLibraryId: 6, // 从 new 库发起
                          itemLabel: '测试文件',
                          onMove: (lib, cid, path, progress) async {
                            movedLib = lib;
                            movedCid = cid;
                            progress(0, 1);
                            await gate.future;
                            progress(1, 1);
                          },
                        ),
                      ),
                    );
                  },
                  child: const Text('打开弹窗'),
                ),
              ),
            ),
          ),
        ),
      );
      await tester.tap(find.text('打开弹窗'));
      await tester.pump();
      await _pumpReal(tester, 400);
      await _waitUntil(tester, () => find.text('山岸琴音').evaluate().isNotEmpty);

      // 默认目标库 = J（不是来源库 new）。
      expect(find.text('J（115）'), findsOneWidget);
      expect(find.text('new（115）'), findsNothing);
      expect(mock.browseCids, contains('rootJ'));

      // 搜索框：全库范围（调 folders/search），不是只过滤当前文件夹。
      await tester.enterText(find.byType(TextField), '合集');
      await _pumpReal(tester, 500);
      await _waitUntil(tester, () => mock.searchQueries.isNotEmpty);
      expect(mock.searchQueries.last, '合集');
      final hitTile = find.widgetWithText(ListTile, '合集');
      await _waitUntil(tester, () => hitTile.evaluate().isNotEmpty);
      expect(find.text('山岸琴音/合集'), findsOneWidget);
      expect(find.text('2 个文件'), findsOneWidget);

      // 点搜索结果：取祖先链重建面包屑、跳进该目录。
      await tester.tap(hitTile);
      await _pumpReal(tester, 400);
      await _waitUntil(tester, () => mock.browseCids.contains('cid-sub'));
      expect(mock.categoryPathCids, contains('cid-sub'));

      // 移动到此处：显示进度条（确定态 1/1 由 onMove 的 progress 驱动）。
      await tester.tap(find.text('移动到此处'));
      await _pumpReal(tester, 200);
      expect(find.byType(LinearProgressIndicator), findsOneWidget);
      expect(movedLib, 1);
      expect(movedCid, 'cid-sub');
      expect(find.text('已移动 0 / 1'), findsOneWidget);

      gate.complete();
      await _pumpReal(tester, 300);
      await _waitUntil(tester, () => find.text('打开弹窗').evaluate().isNotEmpty);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  });
}
