import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/task_dock.dart';
import 'package:vela_desktop/task_wake.dart';
import 'package:vela_desktop/theme.dart';

Map<String, dynamic> _libJson() => {
  'id': 8,
  'name': '影视',
  'kind': 'mixed',
  'source': 'local',
  'video_count': 10,
  'matched_count': 10,
  'unmatched_count': 0,
  'root_path': '/tmp',
  'root_cid': '',
  'scan_settings': <String, dynamic>{},
  'region': '',
};

class _Mock {
  _Mock(this.jobs);
  List<Map<String, dynamic>> jobs;
  final List<String> cancelRequests = [];

  Future<void> handle(HttpRequest req) async {
    final path = req.uri.path;
    Object? payload;
    if (req.method == 'POST' &&
        RegExp(r'^/api/jobs/\d+/cancel$').hasMatch(path)) {
      await utf8.decoder.bind(req).join();
      cancelRequests.add(path);
      payload = {'ok': true};
    } else if (path == '/api/jobs') {
      payload = {'items': jobs};
    } else if (path == '/api/libraries') {
      payload = {
        'items': [_libJson()],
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
  }
}

Future<void> _waitFor(WidgetTester tester, bool Function() cond) async {
  final end = DateTime.now().add(const Duration(seconds: 5));
  while (DateTime.now().isBefore(end)) {
    await tester.pump();
    if (cond()) return;
    await Future<void>.delayed(const Duration(milliseconds: 30));
  }
  await tester.pump();
}

void main() {
  setUpAll(() {
    HttpOverrides.global = null;
  });

  Future<({_Mock mock, ApiClient api, HttpServer server})> setup(
    WidgetTester tester,
    List<Map<String, dynamic>> jobs,
  ) async {
    final mock = _Mock(jobs);
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    server.listen(mock.handle, onError: (_) {});
    addTearDown(() => server.close(force: true));
    final api = ApiClient('http://127.0.0.1:${server.port}');
    addTearDown(api.close);
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    return (mock: mock, api: api, server: server);
  }

  testWidgets('运行中的扫描显示可折叠/展开的右下角任务浮窗和不确定进度条', (tester) async {
    await tester.runAsync(() async {
      final env = await setup(tester, [
        {
          'id': 11,
          'type': 'scan',
          'library_id': 8,
          'status': 'running',
          'progress': 0,
          'detail': {'phase': 'listing', 'done': 0, 'total': 0},
          'created_at': '2026-12-30T00:00:00Z',
        },
      ]);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: Stack(
              children: [
                const SizedBox.expand(),
                Positioned(
                  right: 16,
                  bottom: 16,
                  child: TaskDock(api: env.api),
                ),
              ],
            ),
          ),
        ),
      );
      await _waitFor(tester, () => find.text('后台任务').evaluate().isNotEmpty);
      expect(find.text('后台任务'), findsOneWidget);
      expect(find.text('扫描 · 影视'), findsOneWidget);
      expect(find.textContaining('正在列出文件'), findsOneWidget);
      final bar = tester.widget<LinearProgressIndicator>(
        find.byType(LinearProgressIndicator),
      );
      expect(bar.value, isNull, reason: 'unknown total uses indeterminate bar');

      await tester.tap(find.byIcon(Icons.expand_more));
      await tester.pump();
      expect(find.text('后台任务'), findsNothing);
      expect(find.byIcon(Icons.expand_less), findsOneWidget);
      expect(find.textContaining('扫描 · 影视'), findsOneWidget);

      await tester.tap(find.byIcon(Icons.expand_less));
      await tester.pump();
      expect(find.text('后台任务'), findsOneWidget);

      // dispose to cancel the polling timer
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      await Future<void>.delayed(const Duration(milliseconds: 50));
    });
  });

  testWidgets('刮削任务显示百分比进度条和 done/total', (tester) async {
    await tester.runAsync(() async {
      final env = await setup(tester, [
        {
          'id': 12,
          'type': 'scrape',
          'library_id': 8,
          'status': 'running',
          'progress': 0.2,
          'detail': {
            'phase': 'scraping',
            'done': 2,
            'total': 10,
            'ok': 1,
            'not_found': 1,
            'skipped': 0,
            'errors': 0,
          },
          'created_at': '2026-12-30T00:00:00Z',
        },
      ]);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: Stack(
              children: [
                const SizedBox.expand(),
                Positioned(
                  right: 16,
                  bottom: 16,
                  child: TaskDock(api: env.api),
                ),
              ],
            ),
          ),
        ),
      );
      await _waitFor(tester, () => find.text('后台任务').evaluate().isNotEmpty);
      expect(find.textContaining('正在刮削 2/10'), findsOneWidget);
      expect(find.text('20%'), findsOneWidget);
      final bar = tester.widget<LinearProgressIndicator>(
        find.byType(LinearProgressIndicator),
      );
      expect(bar.value, 0.2);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      await Future<void>.delayed(const Duration(milliseconds: 50));
    });
  });

  testWidgets('没有运行中的任务时不显示浮窗', (tester) async {
    await tester.runAsync(() async {
      final env = await setup(tester, [
        {
          'id': 13,
          'type': 'scan',
          'library_id': 8,
          'status': 'done',
          'progress': 1,
          'detail': {'new': 1},
          'created_at': '2026-12-30T00:00:00Z',
        },
      ]);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: Stack(
              children: [
                const SizedBox.expand(),
                Positioned(
                  right: 16,
                  bottom: 16,
                  child: TaskDock(api: env.api),
                ),
              ],
            ),
          ),
        ),
      );
      await _waitFor(tester, () => true);
      await Future<void>.delayed(const Duration(milliseconds: 200));
      await tester.pump();
      expect(find.text('后台任务'), findsNothing);
      expect(find.byType(LinearProgressIndicator), findsNothing);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      await Future<void>.delayed(const Duration(milliseconds: 50));
    });
  });

  testWidgets('任务结束后浮窗保留完成反馈并回调刷新；折叠胶囊主区域可跳任务中心', (tester) async {
    await tester.runAsync(() async {
      final env = await setup(tester, [
        {
          'id': 21,
          'type': 'scan',
          'library_id': 8,
          'status': 'running',
          'progress': 0.5,
          'detail': {'phase': 'videos', 'done': 5, 'total': 10},
          'created_at': '2026-12-30T00:00:00Z',
        },
      ]);
      var opened = 0;
      var finished = 0;
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: Stack(
              children: [
                const SizedBox.expand(),
                Positioned(
                  right: 16,
                  bottom: 16,
                  child: TaskDock(
                    api: env.api,
                    onOpenTasks: () => opened++,
                    onJobFinished: () => finished++,
                  ),
                ),
              ],
            ),
          ),
        ),
      );
      await _waitFor(tester, () => find.text('后台任务').evaluate().isNotEmpty);
      await tester.tap(find.text('任务中心'));
      await tester.pump();
      expect(opened, 1);

      env.mock.jobs = [
        {
          'id': 21,
          'type': 'scan',
          'library_id': 8,
          'status': 'done',
          'progress': 1,
          'detail': {'new': 3, 'vanished': 1},
          'created_at': '2026-12-30T00:00:00Z',
        },
      ];
      await tester.pump(const Duration(seconds: 2));
      await Future<void>.delayed(const Duration(milliseconds: 250));
      await tester.pump();
      await _waitFor(
        tester,
        () => find.textContaining('新增 3').evaluate().isNotEmpty,
      );
      expect(finished, 1);
      expect(find.text('完成'), findsOneWidget);
      expect(find.textContaining('新增 3'), findsOneWidget);

      // 完成结果可手动关闭；关掉后浮窗隐藏
      await tester.tap(find.byIcon(Icons.close));
      await tester.pump();
      expect(find.textContaining('新增 3'), findsNothing);
      expect(find.text('后台任务'), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      await Future<void>.delayed(const Duration(milliseconds: 50));
    });
  });

  testWidgets('浮窗运行中任务可点取消并调用取消接口', (tester) async {
    await tester.runAsync(() async {
      final env = await setup(tester, [
        {
          'id': 22,
          'type': 'scan',
          'library_id': 8,
          'status': 'running',
          'progress': 0.5,
          'detail': {'phase': 'videos', 'done': 5, 'total': 10},
          'created_at': '2026-12-30T00:00:00Z',
        },
      ]);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: Stack(
              children: [
                const SizedBox.expand(),
                Positioned(
                  right: 16,
                  bottom: 16,
                  child: TaskDock(api: env.api),
                ),
              ],
            ),
          ),
        ),
      );
      await _waitFor(tester, () => find.text('后台任务').evaluate().isNotEmpty);
      await tester.tap(find.text('取消'));
      await tester.pump(const Duration(milliseconds: 200));
      expect(find.text('取消任务'), findsWidgets);
      await tester.tap(find.widgetWithText(FilledButton, '取消任务'));
      await _waitFor(tester, () => env.mock.cancelRequests.isNotEmpty);
      expect(env.mock.cancelRequests, ['/api/jobs/22/cancel']);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      await Future<void>.delayed(const Duration(milliseconds: 50));
    });
  });

  testWidgets('空闲 30s 轮询期间，新任务通过 jobsWake 立即唤醒浮窗', (tester) async {
    await tester.runAsync(() async {
      final env = await setup(tester, const []);
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: Scaffold(
            body: Stack(
              children: [
                const SizedBox.expand(),
                Positioned(
                  right: 16,
                  bottom: 16,
                  child: TaskDock(api: env.api),
                ),
              ],
            ),
          ),
        ),
      );
      // Idle initial poll: no panel, next poll is 30 s away.
      await Future<void>.delayed(const Duration(milliseconds: 250));
      await tester.pump();
      expect(find.text('后台任务'), findsNothing);

      // A job starts elsewhere -> wake signal makes the dock poll right away.
      env.mock.jobs = [
        {
          'id': 31,
          'type': 'scan',
          'library_id': 8,
          'status': 'running',
          'progress': 0,
          'detail': {'phase': 'listing', 'done': 0, 'total': 0},
          'created_at': '2026-12-30T00:00:00Z',
        },
      ];
      jobsWake.add(null);
      await _waitFor(
        tester,
        () => find.textContaining('扫描 · 影视').evaluate().isNotEmpty,
      );
      expect(find.textContaining('扫描 · 影视'), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      await Future<void>.delayed(const Duration(milliseconds: 50));
    });
  });
}
