import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/theme.dart';

Map<String, dynamic> _detail({
  required String fileName,
  required String playCheck,
  List<dynamic> detail = const [],
}) => {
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
  'files': [
    {
      'id': 501,
      'library_id': 1,
      'file_kind': 'video',
      'relative_path': 'a/$fileName',
      'file_name': fileName,
      'size_bytes': 1000,
      'valid': 1,
      'projection': 'flat',
    },
  ],
  'scrape_records': <dynamic>[],
  'genres': <dynamic>[],
  'library_id': 1,
  'library_name': '电影',
  'library_kind': 'movie',
  'is_favorite': 0,
  'is_watched': 0,
  'user_rating': 0,
  'scrapable': 1,
  'play_check': playCheck,
  'play_check_detail': detail,
  'play_checked_at': '',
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

  Future<void> runFlow(
    WidgetTester tester, {
    required String fileName,
    required String finalStatus,
    List<dynamic> finalDetail = const [],
    required Future<void> Function(WidgetTester tester, List<String> posts)
    body,
  }) async {
    await tester.runAsync(() async {
      var status = '';
      var detail = <dynamic>[];
      var polls = 0;
      final posts = <String>[];
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((req) async {
        Object? payload;
        final path = req.uri.path;
        if (req.method == 'POST' && path == '/api/works/101/play-check') {
          posts.add('POST');
          status = 'checking';
          polls = 0;
          payload = {
            'play_check': 'checking',
            'play_check_detail': <dynamic>[],
            'play_checked_at': '2027-01-01T00:00:00Z',
          };
        } else if (req.method == 'GET' && path == '/api/works/101/play-check') {
          polls++;
          if (polls >= 2) {
            status = finalStatus;
            detail = finalDetail;
          }
          payload = {
            'play_check': status,
            'play_check_detail': detail,
            'play_checked_at': '2027-01-01T00:00:00Z',
          };
        } else if (path == '/api/works/101') {
          payload = _detail(
            fileName: fileName,
            playCheck: status,
            detail: detail,
          );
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
      await _waitFor(tester, () => find.text('测试影片').evaluate().isNotEmpty);
      await _pumpReal(tester, 200);
      await body(tester, posts);

      await tester.pumpWidget(const SizedBox.shrink());
      await _pumpReal(tester, 100);
    });
  }

  testWidgets('播放体检：点「检查播放」→ 检查中 → 播放正常', (tester) async {
    await runFlow(
      tester,
      fileName: 'a.mp4',
      finalStatus: 'ok',
      body: (tester, posts) async {
        expect(find.text('检查播放'), findsOneWidget);
        await tester.tap(find.text('检查播放'));
        await _waitFor(tester, () => posts.isNotEmpty);
        await _waitFor(tester, () => find.text('播放正常').evaluate().isNotEmpty);
        expect(find.text('播放正常'), findsOneWidget);
        expect(tester.takeException(), isNull);
      },
    );
  });

  testWidgets('播放体检：「播放有问题」自动弹详情，重置后重新检查', (tester) async {
    await runFlow(
      tester,
      fileName: 'a.mp4',
      finalStatus: 'bad',
      finalDetail: [
        {'code': 'av-drift', 'text': '音视频错位：时长 50% 处相差 1.8 GB'},
      ],
      body: (tester, posts) async {
        await tester.tap(find.text('检查播放'));
        await _waitFor(
          tester,
          () => find.text('音视频错位：时长 50% 处相差 1.8 GB').evaluate().isNotEmpty,
        );
        // 弹层标题 + 详情行 + 「重新检查」/「关闭」按钮
        expect(find.text('播放有问题'), findsWidgets);
        expect(find.text('重新检查'), findsOneWidget);
        await tester.tap(find.text('重新检查'));
        await _waitFor(tester, () => posts.length >= 2);
        expect(posts.length, greaterThanOrEqualTo(2));
        // 重新检查又是 bad → 详情弹层再弹出来
        await _waitFor(tester, () => find.text('重新检查').evaluate().isNotEmpty);
        expect(find.text('重新检查'), findsOneWidget);
        expect(tester.takeException(), isNull);
      },
    );
  });

  testWidgets('播放体检：非 MP4 作品显示「不支持」', (tester) async {
    await runFlow(
      tester,
      fileName: 'a.mkv',
      finalStatus: '',
      body: (tester, posts) async {
        expect(find.text('不支持'), findsOneWidget);
        expect(find.text('检查播放'), findsNothing);
        expect(posts, isEmpty);
        expect(tester.takeException(), isNull);
      },
    );
  });
}
