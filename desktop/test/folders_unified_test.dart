import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/json_file_store.dart';
import 'package:vela_desktop/library_scope.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/pages/series_page.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/player_prefs.dart';
import 'package:vela_desktop/shell_navigation.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';

Map<String, dynamic> _libJson(int id, {String kind = 'movie'}) => {
  'id': id,
  'name': '库$id',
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

class _MockServer {
  _MockServer(this.server, {this.libraries = const <Map<String, dynamic>>[]});

  final HttpServer server;
  final List<Map<String, dynamic>> libraries;
  final List<Map<String, String>> workRequests = [];
  final List<Map<String, dynamic>> batchRequests = [];
  final List<int> folderLibraryIds = [];
  final List<int> categoryLibraryIds = [];
  final List<Map<String, String>> makerRequests = [];

  String get baseUrl => 'http://127.0.0.1:${server.port}';

  static Future<_MockServer> start({
    List<Map<String, dynamic>> libraries = const [],
  }) async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final mock = _MockServer(server, libraries: libraries);
    server.listen(mock._handle, onError: (_) {});
    return mock;
  }

  Future<void> _handle(HttpRequest req) async {
    try {
      final path = req.uri.path;
      final query = req.uri.queryParameters;
      Object? payload;

      if (path.startsWith('/image/')) {
        req.response.statusCode = HttpStatus.notFound;
        await req.response.close();
        return;
      }

      if (req.method == 'GET' && path == '/api/libraries') {
        payload = {'items': libraries};
      } else if (req.method == 'GET' && path == '/api/works') {
        workRequests.add(Map<String, String>.from(query));
        final sort = query['sort'] ?? 'recent';
        final q = query['q'] ?? '';
        final items = <Map<String, dynamic>>[];
        if ((query['maker'] ?? '').isNotEmpty) {
          items.add(_cardJson(808, '片商片'));
        } else if (q.isNotEmpty) {
          items.addAll([
            _cardJson(301, '搜索甲'),
            _cardJson(302, '搜索乙'),
            _cardJson(303, '搜索丙'),
          ]);
        } else if (sort == 'rating') {
          for (var i = 0; i < 24; i++) {
            items.add(_cardJson(201 + i, '评分$i'));
          }
        } else {
          items.addAll([_cardJson(101, '随机甲'), _cardJson(102, '随机乙')]);
        }
        payload = {
          'items': items,
          'total': items.length,
          'page': int.tryParse(query['page'] ?? '1') ?? 1,
          'limit': int.tryParse(query['limit'] ?? '120') ?? 120,
        };
      } else if (req.method == 'POST' && path == '/api/works/batch') {
        final raw = await utf8.decoder.bind(req).join();
        final body = jsonDecode(raw) as Map<String, dynamic>;
        batchRequests.add(body);
        final ids = (body['work_ids'] as List?) ?? const [];
        payload = {
          'failed': 0,
          'results': [
            for (final _ in ids) {'ok': true},
          ],
        };
      } else if (RegExp(r'^/api/libraries/\d+/folders$').hasMatch(path)) {
        final libId = int.parse(path.split('/')[3]);
        folderLibraryIds.add(libId);
        final libName = libraries
            .where((l) => l['id'] == libId)
            .map((l) => l['name'] as String)
            .firstOrNull;
        payload = {
          'library_id': libId,
          'library_name': libName ?? '库$libId',
          'path': query['path'] ?? '',
          'segments': <dynamic>[],
          'dirs': [
            {
              'name': '子目录',
              'path': '子目录',
              'count': 1,
              'work_count': 1,
              'cover': '',
            },
          ],
          'files': <dynamic>[],
        };
      } else if (RegExp(r'^/api/libraries/\d+/categories$').hasMatch(path)) {
        categoryLibraryIds.add(int.parse(path.split('/')[3]));
        payload = {'items': <dynamic>[]};
      } else if (req.method == 'GET' && path == '/api/makers') {
        makerRequests.add(Map<String, String>.from(query));
        payload = {
          'items': [
            {'name': 'S1 NO.1 STYLE', 'work_count': 3},
            {'name': 'MOODYZ', 'work_count': 2},
          ],
        };
      } else if (RegExp(r'^/api/works/\d+$').hasMatch(path)) {
        final id = int.parse(path.split('/').last);
        payload = {
          'id': id,
          'kind': 'movie',
          'title': '影片$id',
          'library_id': 1,
          'library_name': '库1',
          'genres': <dynamic>[],
          'persons': <dynamic>[],
          'tags': <dynamic>[],
          'images': <dynamic>[],
          'files': <dynamic>[],
        };
      } else if (RegExp(r'^/api/series/\d+$').hasMatch(path)) {
        final id = int.parse(path.split('/').last);
        payload = {
          'id': id,
          'title': '剧集$id',
          'library_id': 1,
          'library_name': '库1',
          'poster_id': 0,
          'backdrop_id': 0,
          'episode_count': 0,
          'genres': <dynamic>[],
          'production_countries': <dynamic>[],
          'seasons': <dynamic>[],
          'scrape_records': <dynamic>[],
        };
      } else {
        payload = {'items': <dynamic>[]};
      }

      final bytes = utf8.encode(jsonEncode(payload));
      req.response
        ..statusCode = HttpStatus.ok
        ..headers.contentType = ContentType.json
        ..headers.set('Cache-Control', 'no-store')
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
    await Future<void>.delayed(const Duration(milliseconds: 50));
    await tester.pump(const Duration(milliseconds: 50));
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
    await Future<void>.delayed(const Duration(milliseconds: 60));
  }
  await tester.pump();
}

Finder _sortDropdownFinder() => find.byWidgetPredicate(
  (w) =>
      w is DropdownButton<String> &&
      w.items != null &&
      w.items!.any((i) => i.value == 'rating'),
);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() {
    HttpOverrides.global = null;
  });

  void setupOverrides() {
    final tempDir = Directory.systemTemp.createTempSync(
      'vela_folders_unified_',
    );
    DesktopStateStore.debugPathOverride =
        '${tempDir.path}${Platform.pathSeparator}desktop_state.json';
    PlayerPrefs.debugPathOverride =
        '${tempDir.path}${Platform.pathSeparator}player_prefs.json';
    PlayerPrefs.resetForTesting();
    addTearDown(() {
      DesktopStateStore.debugPathOverride = null;
      PlayerPrefs.debugPathOverride = null;
      PlayerPrefs.resetForTesting();
      try {
        if (tempDir.existsSync()) tempDir.deleteSync(recursive: true);
      } catch (_) {}
    });
  }

  testWidgets('影片→文件夹→影片 保留排序、随机 seed、列表与滚动位置且不重新请求 works', (tester) async {
    setupOverrides();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    final flutterErrors = <FlutterErrorDetails>[];
    final prevOnError = FlutterError.onError;

    await tester
        .runAsync(() async {
          final mock = await _MockServer.start(
            libraries: [
              _libJson(1, kind: 'mixed'),
              _libJson(2, kind: 'mixed'),
              _libJson(3),
              _libJson(4),
            ],
          );
          final api = ApiClient(mock.baseUrl);
          final scope = LibraryScope(api);
          try {
            FlutterError.onError = (d) => flutterErrors.add(d);
            await scope.load();
            await tester.pumpWidget(
              MaterialApp(
                theme: buildVelaTheme(),
                home: Scaffold(
                  body: FoldersPage(api: api, scope: scope),
                ),
              ),
            );
            await _waitUntil(
              tester,
              () =>
                  mock.workRequests.isNotEmpty &&
                  find.byType(PosterCard).evaluate().isNotEmpty,
            );
            await _pumpReal(tester, 200);
            expect(_sortDropdownFinder(), findsOneWidget);
            expect(
              tester
                  .widget<DropdownButton<String>>(_sortDropdownFinder())
                  .value,
              'added',
            );

            // 切到评分排序（产生多条数据以便滚动）。
            tester
                .widget<DropdownButton<String>>(_sortDropdownFinder())
                .onChanged!('rating');
            await tester.pump();
            await _waitUntil(
              tester,
              () =>
                  find.text('共 24 部').evaluate().isNotEmpty &&
                  find.byType(PosterCard).evaluate().isNotEmpty,
            );
            await _pumpReal(tester, 150);

            final scrollFinder = find
                .descendant(
                  of: find.byType(FoldersPage),
                  matching: find.byType(CustomScrollView),
                )
                .first;
            final worksController = tester
                .widget<CustomScrollView>(scrollFinder)
                .controller!;
            worksController.jumpTo(120);
            await tester.pump();
            expect(worksController.offset, greaterThan(0));
            final offsetBefore = worksController.offset;

            final totalBefore = mock.workRequests.length;
            final ratingBefore = mock.workRequests
                .where((r) => r['sort'] == 'rating')
                .length;
            final idsBefore = tester
                .widgetList<PosterCard>(find.byType(PosterCard))
                .map((w) => w.item.id)
                .toList();
            expect(idsBefore, isNotEmpty);
            expect(idsBefore.first, 201);

            // header Sliver 滚出 paint 区域时会被 debugVisitOnstageChildren 过滤；
            // 这里直接取已构建模式按钮的 InkWell 回调触发切换，保持滚动偏移不动。
            Future<void> tapModeBtn(String label) async {
              final textFinder = find.text(label, skipOffstage: false);
              expect(
                textFinder.evaluate(),
                isNotEmpty,
                reason: '模式按钮「$label」已构建',
              );
              final inkFinder = find
                  .ancestor(
                    of: textFinder,
                    matching: find.byType(InkWell, skipOffstage: false),
                  )
                  .first;
              final inkWell = tester.widget<InkWell>(inkFinder);
              expect(inkWell.onTap, isNotNull);
              inkWell.onTap!();
              await tester.pump();
            }

            // 影片 -> 文件夹 -> 影片。
            await tapModeBtn('文件夹');
            await _pumpReal(tester, 350);
            expect(find.text('子文件夹'), findsOneWidget);
            await tapModeBtn('影片');
            await _pumpReal(tester, 450);

            expect(
              tester
                  .widget<DropdownButton<String>>(_sortDropdownFinder())
                  .value,
              'rating',
            );
            expect(mock.workRequests.length, totalBefore);
            expect(
              mock.workRequests.where((r) => r['sort'] == 'rating').length,
              ratingBefore,
            );
            expect(
              tester
                  .widgetList<PosterCard>(find.byType(PosterCard))
                  .map((w) => w.item.id)
                  .toList(),
              idsBefore,
            );
            expect(worksController.offset, offsetBefore);

            // 随机排序的 seed 也在往返后原样保留（不重掷 seed、不重拉）。
            tester
                .widget<DropdownButton<String>>(_sortDropdownFinder())
                .onChanged!('random');
            await tester.pump();
            await _waitUntil(
              tester,
              () =>
                  mock.workRequests.length > totalBefore &&
                  mock.workRequests.last['sort'] == 'random' &&
                  find.text('共 2 部').evaluate().isNotEmpty &&
                  find.byType(PosterCard).evaluate().isNotEmpty,
            );
            await _pumpReal(tester, 200);
            final randomSeed = mock.workRequests.last['seed'];
            expect(randomSeed, isNotNull);
            final randomReqCount = mock.workRequests.length;

            await tapModeBtn('文件夹');
            await _pumpReal(tester, 300);
            await tapModeBtn('影片');
            await _pumpReal(tester, 400);

            expect(
              tester
                  .widget<DropdownButton<String>>(_sortDropdownFinder())
                  .value,
              'random',
            );
            expect(mock.workRequests.length, randomReqCount);
            expect(mock.workRequests.last['seed'], randomSeed);
            expect(flutterErrors, isEmpty);
            expect(tester.takeException(), isNull);
          } finally {
            FlutterError.onError = prevOnError;
            await tester.pumpWidget(const SizedBox.shrink());
            await tester.pump();
            scope.dispose();
            api.close();
            await mock.server.close(force: true);
          }
        })
        .timeout(const Duration(seconds: 60));

    expect(tester.takeException(), isNull);
  }, timeout: const Timeout(Duration(minutes: 2)));

  testWidgets(
    'push FoldersPage(initialLibraryId: 2) 不污染全局 scope、不写盘、pop 后不变且无 build 期异常',
    (tester) async {
      setupOverrides();
      tester.view.physicalSize = const Size(1440, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);

      final flutterErrors = <FlutterErrorDetails>[];
      final prevOnError = FlutterError.onError;

      await tester
          .runAsync(() async {
            final mock = await _MockServer.start(
              libraries: [
                _libJson(1, kind: 'mixed'),
                _libJson(2, kind: 'mixed'),
                _libJson(3, kind: 'mixed'),
                _libJson(4),
              ],
            );
            final api = ApiClient(mock.baseUrl);
            final scope = LibraryScope(api);
            try {
              FlutterError.onError = (d) => flutterErrors.add(d);
              await scope.load();
              scope.selectOnly(1);
              scope.clear();
              await JsonFileStore.flushAll();
              expect(scope.selected.toList()..sort(), [1, 2, 3, 4]);
              final stateFile = File(DesktopStateStore.debugPathOverride!);
              final baselineContent = await stateFile.readAsString();
              final baselineState = await DesktopStateStore.read();
              expect(baselineContent, contains('libraryDisabled'));
              expect(baselineState['libraryDisabled'], <dynamic>[]);

              await tester.pumpWidget(
                MaterialApp(
                  theme: buildVelaTheme(),
                  builder: (context, child) =>
                      LibraryScopeScope(scope: scope, child: child!),
                  home: Scaffold(
                    body: Builder(
                      builder: (ctx) => Center(
                        child: TextButton(
                          onPressed: () => Navigator.of(ctx).push(
                            velaPageRoute<void>(
                              builder: (_) => Scaffold(
                                body: FoldersPage(
                                  api: api,
                                  initialLibraryId: 2,
                                ),
                              ),
                            ),
                          ),
                          child: const Text('打开库2'),
                        ),
                      ),
                    ),
                  ),
                ),
              );
              await tester.pump();
              await tester.tap(find.text('打开库2'));
              await _pumpReal(tester, 500);
              await _waitUntil(
                tester,
                () =>
                    find.byType(PosterCard).evaluate().isNotEmpty &&
                    mock.workRequests.isNotEmpty,
              );
              await _pumpReal(tester, 300);

              expect(scope.selected.toList()..sort(), [1, 2, 3, 4]);
              expect(scope.disabled, isEmpty);
              expect(mock.workRequests, isNotEmpty);
              for (final q in mock.workRequests) {
                expect(q['library'], '2');
              }
              expect(mock.folderLibraryIds, isNotEmpty);
              expect(mock.folderLibraryIds.toSet(), {2});
              expect(await stateFile.readAsString(), baselineContent);
              expect(
                jsonEncode(await DesktopStateStore.read()),
                jsonEncode(baselineState),
              );
              expect(flutterErrors, isEmpty);
              expect(tester.takeException(), isNull);

              Navigator.of(tester.element(find.byType(FoldersPage))).pop();
              await _pumpReal(tester, 600);
              expect(find.byType(FoldersPage), findsNothing);
              expect(scope.selected.toList()..sort(), [1, 2, 3, 4]);
              expect(scope.disabled, isEmpty);
              expect(await stateFile.readAsString(), baselineContent);
              expect(
                jsonEncode(await DesktopStateStore.read()),
                jsonEncode(baselineState),
              );
              expect(flutterErrors, isEmpty);
              expect(tester.takeException(), isNull);
            } finally {
              FlutterError.onError = prevOnError;
              await tester.pumpWidget(const SizedBox.shrink());
              await tester.pump();
              scope.dispose();
              api.close();
              await mock.server.close(force: true);
            }
          })
          .timeout(const Duration(seconds: 60));

      expect(tester.takeException(), isNull);
    },
    timeout: const Timeout(Duration(minutes: 2)),
  );

  testWidgets('库内搜索防抖 q 与批量移动/删除走统一接口，1024 宽度下无溢出', (tester) async {
    setupOverrides();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    final flutterErrors = <FlutterErrorDetails>[];
    final prevOnError = FlutterError.onError;

    await tester
        .runAsync(() async {
          final mock = await _MockServer.start(
            libraries: [_libJson(1), _libJson(2), _libJson(3), _libJson(4)],
          );
          final api = ApiClient(mock.baseUrl);
          final scope = LibraryScope(api);
          try {
            FlutterError.onError = (d) => flutterErrors.add(d);
            await scope.load();
            await tester.pumpWidget(
              MaterialApp(
                theme: buildVelaTheme(),
                home: Scaffold(
                  body: FoldersPage(
                    api: api,
                    scope: scope,
                    initialLibraryId: 1,
                  ),
                ),
              ),
            );
            await _waitUntil(
              tester,
              () =>
                  mock.workRequests.isNotEmpty &&
                  find.byType(PosterCard).evaluate().isNotEmpty,
            );
            await _pumpReal(tester, 150);

            final searchFinder = find.byKey(
              const ValueKey('folders-works-search'),
            );
            expect(searchFinder, findsOneWidget);
            final beforeSearchCount = mock.workRequests.length;
            await tester.enterText(searchFinder, 'ABC123');
            await _pumpReal(tester, 100);
            // 防抖窗口内不应立即发请求。
            expect(mock.workRequests.length, beforeSearchCount);
            await _pumpReal(tester, 550);
            expect(mock.workRequests.length, greaterThan(beforeSearchCount));
            expect(mock.workRequests.last['q'], 'ABC123');
            await _waitUntil(
              tester,
              () =>
                  tester
                      .widgetList<PosterCard>(find.byType(PosterCard))
                      .length ==
                  3,
            );

            // 缩到 1024×768 打开批量条（含搜索清空按钮），验证响应式不溢出。
            tester.view.physicalSize = const Size(1024, 768);
            await tester.pump();
            await tester.tap(
              find.byKey(const ValueKey('folders-batch-toggle')),
            );
            await tester.pump();
            await _waitUntil(
              tester,
              () => find.text('全选当前').evaluate().isNotEmpty,
            );
            await tester.tap(find.text('全选当前'));
            await tester.pump();
            expect(find.text('已选 3 项'), findsOneWidget);
            await _pumpReal(tester, 150);
            expect(tester.takeException(), isNull);
            expect(flutterErrors, isEmpty);

            // 批量移动：点按钮弹选择弹窗，选目标媒体库（+文件夹）后提交。
            await tester.tap(find.byKey(const ValueKey('folders-batch-move')));
            await _pumpReal(tester, 500);
            expect(find.text('移动到此处'), findsOneWidget);
            final targetDropdown = find.byType(DropdownButtonFormField<int>);
            expect(targetDropdown, findsOneWidget);
            await tester.tap(targetDropdown);
            await _pumpReal(tester, 400);
            await tester.tap(find.text('库2（local）').last);
            await _pumpReal(tester, 400);
            await tester.tap(find.text('移动到此处'));
            // 批量移动按部逐个提交（进度条按部推进）：3 部 → 3 次 move 请求。
            await _waitUntil(tester, () => mock.batchRequests.length >= 3);
            final moveReqs = mock.batchRequests.take(3).toList();
            expect(moveReqs.every((b) => b['action'] == 'move'), isTrue);
            expect(moveReqs.expand((b) => (b['work_ids'] as List)).length, 3);
            expect(moveReqs.every((b) => b['target_library_id'] == 2), isTrue);
            await _pumpReal(tester, 400);
            expect(find.text('批量选择'), findsOneWidget);
            expect(tester.takeException(), isNull);

            // 再测批量删除。
            await tester.tap(
              find.byKey(const ValueKey('folders-batch-toggle')),
            );
            await tester.pump();
            await tester.tap(find.text('全选当前'));
            await tester.pump();
            expect(find.text('已选 3 项'), findsOneWidget);
            await tester.tap(
              find.byKey(const ValueKey('folders-batch-delete')),
            );
            await _waitUntil(
              tester,
              () =>
                  find.widgetWithText(FilledButton, '删除').evaluate().isNotEmpty,
            );
            await _pumpReal(tester, 250);
            await tester.tap(find.widgetWithText(FilledButton, '删除').last);
            await _waitUntil(
              tester,
              () => mock.batchRequests.any((b) => b['action'] == 'delete'),
            );
            final deleteBody = mock.batchRequests.last;
            expect(deleteBody['action'], 'delete');
            expect((deleteBody['work_ids'] as List).length, 3);
            await _pumpReal(tester, 300);
            expect(tester.takeException(), isNull);
            expect(flutterErrors, isEmpty);
          } finally {
            FlutterError.onError = prevOnError;
            await tester.pumpWidget(const SizedBox.shrink());
            await tester.pump();
            scope.dispose();
            api.close();
            await mock.server.close(force: true);
          }
        })
        .timeout(const Duration(seconds: 60));

    expect(tester.takeException(), isNull);
  }, timeout: const Timeout(Duration(minutes: 2)));

  testWidgets('面包屑「首页」：有 ShellNavigationScope 调 goHome 切回 tab 0，无则 popUntil 兜底', (
    tester,
  ) async {
    setupOverrides();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    final prevOnError = FlutterError.onError;
    final flutterErrors = <FlutterErrorDetails>[];

    await tester
        .runAsync(() async {
          final mock = await _MockServer.start(
            libraries: [_libJson(1), _libJson(2)],
          );
          final api = ApiClient(mock.baseUrl);
          final shellNav = ShellNavigation(initialTab: 1);
          try {
            FlutterError.onError = (d) => flutterErrors.add(d);

            // 1) WorkDetailPage + ShellNavigationScope：goHome 将 currentTab 切回 0。
            await tester.pumpWidget(
              ShellNavigationScope(
                navigation: shellNav,
                child: MaterialApp(
                  theme: buildVelaTheme(),
                  home: Scaffold(
                    body: Builder(
                      builder: (ctx) => Column(
                        children: [
                          TextButton(
                            onPressed: () => Navigator.of(ctx).push(
                              velaPageRoute<void>(
                                builder: (_) => Scaffold(
                                  body: WorkDetailPage(
                                    api: api,
                                    workId: 101,
                                    title: '影片A',
                                  ),
                                ),
                              ),
                            ),
                            child: const Text('打开作品'),
                          ),
                          TextButton(
                            onPressed: () => Navigator.of(ctx).push(
                              velaPageRoute<void>(
                                builder: (_) => Scaffold(
                                  body: SeriesPage(
                                    api: api,
                                    seriesId: 55,
                                    title: '剧集A',
                                  ),
                                ),
                              ),
                            ),
                            child: const Text('打开剧集'),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            );
            await tester.pump();
            await tester.tap(find.text('打开作品'));
            await _pumpReal(tester, 700);
            await _waitUntil(
              tester,
              () => find.widgetWithText(TextButton, '首页').evaluate().isNotEmpty,
            );
            expect(shellNav.currentTab, 1);
            await tester.tap(find.widgetWithText(TextButton, '首页'));
            await _pumpReal(tester, 300);
            expect(shellNav.currentTab, 0);

            // 返回根并切回内容 tab，再验 SeriesPage 的面包屑「首页」。
            Navigator.of(tester.element(find.byType(WorkDetailPage))).pop();
            await _pumpReal(tester, 500);
            shellNav.selectTab(1);
            expect(shellNav.currentTab, 1);
            await tester.tap(find.text('打开剧集'));
            await _pumpReal(tester, 700);
            await _waitUntil(
              tester,
              () => find.widgetWithText(TextButton, '首页').evaluate().isNotEmpty,
            );
            await tester.tap(find.widgetWithText(TextButton, '首页'));
            await _pumpReal(tester, 300);
            expect(shellNav.currentTab, 0);
            expect(flutterErrors, isEmpty);
            expect(tester.takeException(), isNull);

            // 2) 无 ShellNavigationScope：回退到本栈 popUntil(isFirst)。
            shellNav.selectTab(1);
            await tester.pumpWidget(
              MaterialApp(
                theme: buildVelaTheme(),
                home: Scaffold(
                  body: Builder(
                    builder: (ctx) => Center(
                      child: TextButton(
                        onPressed: () => Navigator.of(ctx).push(
                          velaPageRoute<void>(
                            builder: (_) => Scaffold(
                              body: WorkDetailPage(
                                api: api,
                                workId: 101,
                                title: '影片A',
                              ),
                            ),
                          ),
                        ),
                        child: const Text('单挂打开作品'),
                      ),
                    ),
                  ),
                ),
              ),
            );
            await tester.pump();
            await tester.tap(find.text('单挂打开作品'));
            await _pumpReal(tester, 700);
            expect(find.byType(WorkDetailPage), findsOneWidget);
            await tester.tap(find.widgetWithText(TextButton, '首页'));
            await _pumpReal(tester, 600);
            expect(find.byType(WorkDetailPage), findsNothing);
            expect(find.text('单挂打开作品'), findsOneWidget);
            expect(flutterErrors, isEmpty);
            expect(tester.takeException(), isNull);
          } finally {
            FlutterError.onError = prevOnError;
            await tester.pumpWidget(const SizedBox.shrink());
            await tester.pump();
            shellNav.dispose();
            api.close();
            await mock.server.close(force: true);
          }
        })
        .timeout(const Duration(seconds: 60));

    expect(tester.takeException(), isNull);
  }, timeout: const Timeout(Duration(minutes: 2)));

  testWidgets('片商筛选：片商条带计数，点片商按 maker 过滤 works，点「全部片商」清除', (tester) async {
    setupOverrides();
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    final flutterErrors = <FlutterErrorDetails>[];
    final prevOnError = FlutterError.onError;

    await tester.runAsync(() async {
      final mock = await _MockServer.start(libraries: [_libJson(1)]);
      final api = ApiClient(mock.baseUrl);
      final scope = LibraryScope(api);
      try {
        FlutterError.onError = (d) => flutterErrors.add(d);
        await scope.load();
        await tester.pumpWidget(
          MaterialApp(
            theme: buildVelaTheme(),
            home: Scaffold(
              body: FoldersPage(api: api, scope: scope, initialLibraryId: 1),
            ),
          ),
        );
        await _waitUntil(
          tester,
          () =>
              mock.workRequests.isNotEmpty &&
              find.text('S1 NO.1 STYLE 3').evaluate().isNotEmpty,
        );
        await _pumpReal(tester, 150);
        expect(mock.makerRequests, isNotEmpty);
        expect(mock.makerRequests.first['library'], '1');
        expect(find.text('全部片商'), findsOneWidget);

        await tester.tap(find.text('S1 NO.1 STYLE 3'));
        await _waitUntil(
          tester,
          () =>
              mock.workRequests.any((r) => r['maker'] == 'S1 NO.1 STYLE') &&
              find.text('片商片').evaluate().isNotEmpty,
        );
        // 选片商后标签/片商计数交回服务端按 maker 重算：片商计数请求里排除片商自身。
        expect(mock.makerRequests.last.containsKey('maker'), isFalse);
        expect(flutterErrors, isEmpty);

        await tester.tap(find.text('全部片商'));
        await _waitUntil(tester, () => mock.workRequests.last['maker'] == null);
        await tester.pump();
        expect(flutterErrors, isEmpty);
      } finally {
        FlutterError.onError = prevOnError;
        api.close();
        await mock.server.close(force: true);
      }
    });
  });
}
