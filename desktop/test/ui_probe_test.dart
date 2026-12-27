// Layout probe: renders the main pages against a live Vela server at the
// desktop window size and fails on any FlutterError (overflow, assertion…).
// Skipped automatically when no server answers on 127.0.0.1:7788.
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/library_scope.dart';
import 'package:vela_desktop/models.dart';
import 'package:vela_desktop/pages/admin_page.dart';
import 'package:vela_desktop/pages/entity_page.dart';
import 'package:vela_desktop/pages/folders_page.dart';
import 'package:vela_desktop/pages/home_page.dart';
import 'package:vela_desktop/pages/series_page.dart';
import 'package:vela_desktop/pages/work_page.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';

Future<bool> _serverUp() async {
  try {
    final c = HttpClient()..connectionTimeout = const Duration(seconds: 2);
    final req = await c.getUrl(
      Uri.parse('http://127.0.0.1:7788/api/libraries'),
    );
    final res = await req.close();
    await res.drain<void>();
    c.close(force: true);
    return res.statusCode == 200;
  } catch (_) {
    return false;
  }
}

void main() {
  setUpAll(() {
    // flutter_test blocks real HTTP by default; this probe talks to a local
    // server, so restore the real HttpClient.
    HttpOverrides.global = null;
  });

  testWidgets('main pages render without layout errors', (tester) async {
    await tester.runAsync(() async {
      if (!await _serverUp()) {
        // ignore: avoid_print
        print('ui probe skipped: no server on 127.0.0.1:7788');
        return;
      }
      tester.view.physicalSize = const Size(1455, 909);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);

      final api = ApiClient('http://127.0.0.1:7788');
      final libs = await api.libraries();
      final lib = libs.firstWhere(
        (l) => l.name == 'J',
        orElse: () => libs.first,
      );
      final works = await api.works(libraryIds: {lib.id}, limit: 5);
      final workId = works.items.isNotEmpty ? works.items.first.id : 0;
      final persons = await api.persons(limit: 5);

      final scope = LibraryScope(api);
      await scope.load();
      addTearDown(scope.dispose);

      Future<void> probe(String name, Widget page) async {
        final errors = <String>[];
        final prev = FlutterError.onError;
        FlutterError.onError = (details) {
          errors.add(details.exceptionAsString().split('\n').first);
        };
        try {
          await tester.pumpWidget(
            MaterialApp(
              theme: buildVelaTheme(),
              home: Scaffold(body: page),
            ),
          );
          await tester.pump(const Duration(milliseconds: 600));
          await tester.pump(const Duration(milliseconds: 600));
          final ex = tester.takeException();
          if (ex != null) errors.add('$ex'.split('\n').first);
        } finally {
          FlutterError.onError = prev;
        }
        // ignore: avoid_print
        print('probe $name: ${errors.isEmpty ? 'OK' : errors.join(' | ')}');
        expect(errors, isEmpty, reason: '$name layout errors');
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
      }

      // Also probe a narrower window: overflow bugs usually show up there.
      tester.view.physicalSize = const Size(1024, 768);
      await probe('home@1024', HomePage(api: api, scope: scope));
      await probe(
        'folders@1024',
        FoldersPage(api: api, scope: scope, initialLibraryId: lib.id),
      );
      tester.view.physicalSize = const Size(1455, 909);
      await tester.pump();
      await probe('home', HomePage(api: api, scope: scope));
      await probe(
        'folders',
        FoldersPage(api: api, scope: scope, initialLibraryId: lib.id),
      );
      await probe(
        'folders-mode',
        FoldersPage(
          api: api,
          scope: scope,
          initialLibraryId: lib.id,
          initialWorksMode: false,
        ),
      );
      await probe(
        'folders-embedded',
        FoldersPage(
          api: api,
          scope: scope,
          embedded: true,
          initialLibraryId: lib.id,
        ),
      );
      // 被 push 出来的内容页（首页分类卡片也传 scope）必须自带顶栏+返回键：
      // 是否嵌入 Shell 由 embedded 决定，不能拿 scope 是否存在来猜。
      await probe(
        'folders-pushed-with-scope',
        FoldersPage(api: api, scope: scope, initialLibraryId: lib.id),
      );
      // 面包屑「库名」入口：不带 scope、只带 initialLibraryId（混库要出分类而不是一级库选择）
      await probe(
        'folders-pushed-bare-lib8',
        FoldersPage(api: api, initialLibraryId: 8),
      );
      await probe(
        'folders-pushed-lib9',
        FoldersPage(api: api, initialLibraryId: 9),
      );
      await probe(
        'admin-unmatched-lib8',
        AdminPage(
          api: api,
          initialTab: 'unmatched',
          initialUnmatchedLibrary: 8,
        ),
      );
      // 剧集作品没有媒体源：从任何入口进 WorkDetailPage 都要转 SeriesPage
      WorkDetail? seriesProbe;
      try {
        seriesProbe = await api.work(917);
      } catch (_) {
        seriesProbe = null;
      }
      if (seriesProbe != null && seriesProbe.kind == 'series') {
        await tester.pumpWidget(
          MaterialApp(
            theme: buildVelaTheme(),
            home: WorkDetailPage(
              api: api,
              workId: 917,
              title: seriesProbe.title,
            ),
          ),
        );
        await tester.pump(const Duration(milliseconds: 400));
        await tester.pump(const Duration(milliseconds: 400));
        // 真网络请求在 runAsync 里等真实时间，再 pump 推路由动画
        await Future<void>.delayed(const Duration(milliseconds: 500));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 600));
        expect(find.byType(SeriesPage), findsOneWidget);
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
      }
      await tester.pumpWidget(
        MaterialApp(
          theme: buildVelaTheme(),
          home: FoldersPage(api: api, scope: scope, initialLibraryId: lib.id),
        ),
      );
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.byType(VelaHeader), findsOneWidget);
      expect(find.byType(VelaBackButton), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      await probe('admin', AdminPage(api: api));
      if (workId > 0) {
        await probe(
          'work',
          WorkDetailPage(api: api, workId: workId, title: ''),
        );
      }
      if (persons.items.isNotEmpty) {
        await probe(
          'person',
          EntityPage(api: api, kind: 'person', id: persons.items.first.id),
        );
      }
    });
  }, timeout: const Timeout(Duration(minutes: 3)));
}
