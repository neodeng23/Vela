import 'dart:async';
import 'dart:convert';
import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/pages/admin_page.dart';
import 'package:vela_desktop/playback_activity.dart';
import 'package:vela_desktop/sync_controller.dart';
import 'package:vela_desktop/theme.dart';

/// 本地假服务端：按契约模拟 /api/sync/status、pause、resume、cancel、run。
/// /api/sync/run 会一直挂起，直到测试调用 [finishRun] 或 cancel 被受理。
class _FakeSyncServer {
  _FakeSyncServer._(this._server) {
    _server.listen(_handle);
  }

  static Future<_FakeSyncServer> start() async {
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    return _FakeSyncServer._(server);
  }

  final HttpServer _server;

  bool running = false;
  bool paused = false;
  String phase = '';
  int done = 0;
  int total = 0;
  int imagesDone = 0;
  int imagesTotal = 0;
  String lastResult = '';
  String lastError = '';
  String lastSyncAt = '';
  int lastBytes = 0;
  int lastImages = 0;

  int runCalls = 0;
  int pauseCalls = 0;
  int resumeCalls = 0;
  int cancelCalls = 0;
  Duration pauseDelay = Duration.zero;
  Duration cancelDelay = Duration.zero;
  int? pauseErrorStatus;

  Completer<String>? _runGate;

  String get baseUrl => 'http://127.0.0.1:${_server.port}';

  Future<void> close() => _server.close(force: true);

  /// 让挂起的 /api/sync/run 以成功响应结束（服务端回到空闲）。
  void finishRun() {
    final gate = _runGate;
    if (gate == null || gate.isCompleted) return;
    running = false;
    paused = false;
    phase = '';
    lastResult = 'ok';
    lastError = '';
    lastSyncAt = '2026-12-29T06:00:00Z';
    lastBytes = 1048576;
    lastImages = 3;
    gate.complete('ok');
  }

  Future<void> _handle(HttpRequest req) async {
    await req.drain<void>();
    switch ('${req.method} ${req.uri.path}') {
      case 'GET /api/sync/status':
        await _json(req.response, 200, {
          'configured': true,
          'base_url': 'http://192.168.1.100:7788',
          'last_sync_at': lastSyncAt,
          'last_result': lastResult,
          'last_error': lastError,
          'last_bytes': lastBytes,
          'last_images': lastImages,
          'running': running,
          'paused': paused,
          'phase': phase,
          'done': done,
          'total': total,
          'images_done': imagesDone,
          'images_total': imagesTotal,
        });
      case 'POST /api/sync/pause':
        pauseCalls++;
        if (!running) {
          await _json(req.response, 409, {'error': '当前没有正在运行的同步'});
          return;
        }
        paused = true;
        if (pauseDelay > Duration.zero) {
          await Future<void>.delayed(pauseDelay);
        }
        if (pauseErrorStatus != null) {
          paused = false;
          await _json(req.response, pauseErrorStatus!, {'error': '暂停接口异常'});
          return;
        }
        await _json(req.response, 200, {'ok': true, 'paused': true});
      case 'POST /api/sync/resume':
        resumeCalls++;
        paused = false;
        await _json(req.response, 200, {'ok': true, 'paused': false});
      case 'POST /api/sync/cancel':
        cancelCalls++;
        if (cancelDelay > Duration.zero) {
          await Future<void>.delayed(cancelDelay);
        }
        if (!running) {
          await _json(req.response, 200, {'ok': true, 'canceled': false});
          return;
        }
        paused = false;
        final gate = _runGate;
        await _json(req.response, 200, {'ok': true, 'canceled': true});
        if (gate != null && !gate.isCompleted) gate.complete('canceled');
      case 'POST /api/sync/run':
        runCalls++;
        if (running) {
          await _json(req.response, 409, {'error': '同步进行中，请稍候'});
          return;
        }
        running = true;
        paused = false;
        phase = 'pushing';
        done = 0;
        total = 0;
        imagesDone = 0;
        imagesTotal = 0;
        final gate = Completer<String>();
        _runGate = gate;
        final outcome = await gate.future;
        _runGate = null;
        if (outcome == 'canceled') {
          running = false;
          paused = false;
          phase = '';
          await _json(req.response, 200, {'ok': false, 'canceled': true});
        } else {
          await _json(req.response, 200, {
            'ok': true,
            'bytes': 1048576,
            'restart_required': true,
            'images_fetched': 3,
          });
        }
      default:
        await _json(req.response, 404, {'error': 'not found'});
    }
  }

  Future<void> _json(
    HttpResponse resp,
    int status,
    Map<String, dynamic> body,
  ) async {
    resp.statusCode = status;
    resp.headers.contentType = ContentType.json;
    resp.write(jsonEncode(body));
    await resp.close();
  }
}

class _Harness {
  _Harness(this.server, this.api, this.controller);

  final _FakeSyncServer server;
  final ApiClient api;
  final SyncController controller;
  int restarts = 0;
  bool _disposed = false;

  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    controller.dispose();
    api.close();
    await server.close();
  }
}

/// 设置页卡片测试用的假 ApiClient：不碰真实网络，状态由测试直接改。
class _FakeSyncApi extends ApiClient {
  _FakeSyncApi() : super('http://127.0.0.1:1');

  final Map<String, dynamic> state = {
    'configured': true,
    'base_url': 'http://192.168.1.100:7788',
    'last_sync_at': '',
    'last_result': '',
    'last_error': '',
    'last_bytes': 0,
    'last_images': 0,
    'running': false,
    'paused': false,
    'phase': '',
    'done': 0,
    'total': 0,
    'images_done': 0,
    'images_total': 0,
  };

  int pauseCalls = 0;
  int resumeCalls = 0;
  int cancelCalls = 0;
  int runCalls = 0;
  Completer<Map<String, dynamic>>? _run;

  @override
  Future<Map<String, dynamic>> syncStatus() async =>
      Map<String, dynamic>.from(state);

  @override
  Future<void> syncConfig(String baseUrl) async {
    state['base_url'] = baseUrl;
  }

  @override
  Future<Map<String, dynamic>> syncRun() async {
    runCalls++;
    state['running'] = true;
    state['paused'] = false;
    state['phase'] = 'pushing';
    final gate = Completer<Map<String, dynamic>>();
    _run = gate;
    return gate.future;
  }

  @override
  Future<void> syncPause() async {
    pauseCalls++;
    if (state['running'] != true) {
      throw ApiException(409, '当前没有正在运行的同步');
    }
    state['paused'] = true;
  }

  @override
  Future<void> syncResume() async {
    resumeCalls++;
    state['paused'] = false;
  }

  @override
  Future<bool> syncCancel() async {
    cancelCalls++;
    final gate = _run;
    if (gate == null || gate.isCompleted) return false;
    state['running'] = false;
    state['paused'] = false;
    state['phase'] = '';
    gate.complete({'ok': false, 'canceled': true});
    return true;
  }

  @override
  Future<List<Map<String, dynamic>>> settings() async => const [];

  @override
  void close() {}
}

Future<_Harness> _attach({Future<void> Function(_Harness h)? restart}) async {
  final server = await _FakeSyncServer.start();
  final api = ApiClient(server.baseUrl);
  final controller = SyncController();
  final h = _Harness(server, api, controller);
  controller.attach(
    api,
    restartLocalServer: () async {
      h.restarts++;
      if (restart != null) await restart(h);
      await Future<void>.delayed(const Duration(milliseconds: 10));
    },
  );
  addTearDown(h.dispose);
  return h;
}

Future<void> _waitFor(
  bool Function() condition, {
  Duration timeout = const Duration(seconds: 5),
  String reason = '',
}) async {
  final deadline = DateTime.now().add(timeout);
  while (!condition()) {
    if (DateTime.now().isAfter(deadline)) {
      fail('等待超时${reason.isEmpty ? '' : '：$reason'}');
    }
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}

Future<void> _pumpUntil(
  WidgetTester tester,
  bool Function() condition, {
  int maxPumps = 80,
}) async {
  for (var i = 0; i < maxPumps && !condition(); i++) {
    await tester.pump(const Duration(milliseconds: 50));
  }
  expect(condition(), isTrue, reason: 'UI 状态未在预期时间内出现');
  await tester.pump();
}

void main() {
  setUpAll(() {
    // flutter_test 默认拦截真实 HTTP；这里要连本地假服务端。
    HttpOverrides.global = null;
  });

  test('运行中状态：paused 仅在 serverRunning 时有效，进度与按钮能力正确', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    expect(c.busy, isFalse);
    expect(c.paused, isFalse);
    expect(c.canPause, isFalse);
    expect(c.canResume, isFalse);
    expect(c.canCancel, isFalse);

    h.server.running = true;
    h.server.phase = 'downloading_images';
    h.server.imagesDone = 3;
    h.server.imagesTotal = 10;
    // 模拟外部已开始的同步：主动刷新一次，轮询才会启动。
    await c.refresh();
    expect(c.phase, 'downloading_images');
    expect(c.busy, isTrue);
    expect(c.imagesDone, 3);
    expect(c.imagesTotal, 10);
    expect(c.progress, closeTo(0.3, 1e-9));
    expect(c.percent, 30);
    expect(c.paused, isFalse);
    expect(c.canPause, isTrue);
    expect(c.canResume, isFalse);
    expect(c.canCancel, isTrue);

    // 服务端暂停状态随 status 反映。
    h.server.paused = true;
    await _waitFor(() => c.paused);
    expect(c.canPause, isFalse);
    expect(c.canResume, isTrue);
    expect(c.canCancel, isTrue);

    // 同步结束后 paused 不再有效，也不再提供暂停/取消。
    h.server.running = false;
    h.server.paused = false;
    h.server.phase = '';
    await _waitFor(() => !c.busy);
    expect(c.paused, isFalse);
    expect(c.canPause, isFalse);
    expect(c.canResume, isFalse);
    expect(c.canCancel, isFalse);
  });

  test('checking_images 用 images_done/images_total 计算进度', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    h.server.running = true;
    h.server.phase = 'checking_images';
    h.server.imagesDone = 5;
    h.server.imagesTotal = 20;
    // checking_images 不看字节进度。
    h.server.done = 900;
    h.server.total = 1000;
    // 模拟外部已开始的同步：主动刷新一次，轮询才会启动。
    await c.refresh();
    expect(c.phase, 'checking_images');
    expect(c.imagesDone, 5);
    expect(c.imagesTotal, 20);
    expect(c.progress, closeTo(0.25, 1e-9));
    expect(c.percent, 25);

    // images_total 未知（0）时进度不确定。
    h.server.imagesDone = 0;
    h.server.imagesTotal = 0;
    await _waitFor(() => c.imagesTotal == 0);
    expect(c.progress, isNull);
    expect(c.percent, isNull);

    // downloading_images 仍按字节优先，没有字节时退回图片张数。
    h.server.phase = 'downloading_images';
    h.server.done = 50;
    h.server.total = 200;
    h.server.imagesDone = 1;
    h.server.imagesTotal = 10;
    await _waitFor(() => c.phase == 'downloading_images');
    expect(c.progress, closeTo(0.25, 1e-9));
    h.server.done = 0;
    h.server.total = 0;
    await _waitFor(() => c.total == 0);
    expect(c.progress, closeTo(0.1, 1e-9));
  });

  test('暂停时 syncRun 保持挂起，继续后正常完成并重启本地服务', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    final run = c.runSync();
    await _waitFor(() => h.server.running && c.canPause);
    expect(c.busy, isTrue);
    expect(h.restarts, 0);

    await c.pause();
    expect(h.server.pauseCalls, 1);
    expect(h.server.paused, isTrue);
    expect(c.paused, isTrue);
    expect(c.canPause, isFalse);
    expect(c.canResume, isTrue);
    expect(c.canCancel, isTrue);
    expect(c.busy, isTrue);

    // 暂停期间 syncRun future 一直挂起：既没完成也没重启本地服务。
    var finished = false;
    unawaited(run.then((_) => finished = true));
    await Future<void>.delayed(const Duration(milliseconds: 120));
    expect(finished, isFalse);
    expect(h.restarts, 0);
    expect(c.busy, isTrue);

    await c.resume();
    expect(h.server.resumeCalls, 1);
    expect(h.server.paused, isFalse);
    expect(c.paused, isFalse);
    expect(c.canPause, isTrue);
    expect(c.canResume, isFalse);
    expect(c.busy, isTrue);

    h.server.finishRun();
    await run;
    expect(finished, isTrue);
    expect(h.restarts, 1);
    expect(c.busy, isFalse);
    expect(c.paused, isFalse);
    expect(c.canceled, isFalse);
    expect(c.localError, isNull);
    expect(c.controlError, isNull);
  });

  test('播放中拒绝应用快照：SyncApplyRefused 显示为 localError，不当成服务端 409 等待', () async {
    // Playback started mid-sync: the host's restartLocalServer drops the
    // staged snapshot and throws SyncApplyRefused. The controller must
    // surface it, not wait for a server that is already idle.
    final h = await _attach(
      restart: (_) async =>
          throw SyncApplyRefused('正在播放视频，本次同步数据未应用；请退出播放后重新同步'),
    );
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    final run = c.runSync();
    await _waitFor(() => h.server.running && c.canPause);
    h.server.finishRun();
    await run;
    expect(h.restarts, 1, reason: 'the host was asked to apply the snapshot');
    expect(c.busy, isFalse);
    expect(c.canceled, isFalse);
    expect(c.paused, isFalse);
    expect(c.localError, '正在播放视频，本次同步数据未应用；请退出播放后重新同步');
    expect(c.controlError, isNull);
  });

  test('取消：syncRun 返回 canceled，不重启、不报错，下次运行清除 canceled', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);

    final run = c.runSync();
    await _waitFor(() => h.server.running && c.canCancel);
    await c.cancel();
    await run;

    expect(h.server.cancelCalls, 1);
    expect(h.restarts, 0);
    expect(c.canceled, isTrue);
    expect(c.localError, isNull);
    expect(c.controlError, isNull);
    expect(c.busy, isFalse);
    expect(c.paused, isFalse);
    expect(c.canPause, isFalse);
    expect(c.canCancel, isFalse);
    expect(h.server.running, isFalse);

    // 下一次运行开始即清除 canceled，正常完成并重启。
    final run2 = c.runSync();
    expect(c.canceled, isFalse);
    await _waitFor(() => h.server.running && c.canPause);
    h.server.finishRun();
    await run2;
    expect(h.restarts, 1);
    expect(c.canceled, isFalse);
    expect(c.busy, isFalse);
    expect(c.localError, isNull);
  });

  test('暂停中取消：清除暂停状态，标记已取消且不重启', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    final run = c.runSync();
    await _waitFor(() => h.server.running && c.canPause);
    await c.pause();
    expect(c.paused, isTrue);
    expect(c.canCancel, isTrue);

    await c.cancel();
    await run;
    expect(c.canceled, isTrue);
    expect(c.paused, isFalse);
    expect(c.canPause, isFalse);
    expect(c.canResume, isFalse);
    expect(c.canCancel, isFalse);
    expect(c.controlBusy, isFalse);
    expect(h.restarts, 0);
    expect(c.localError, isNull);
    expect(c.controlError, isNull);
    expect(c.busy, isFalse);
  });

  test('暂停返回 409（同步刚好结束）：不显示同步失败，状态回到空闲', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    h.server.running = true;
    h.server.phase = 'downloading_images';
    await c.refresh();
    await _waitFor(() => c.canPause);
    // 服务端已结束，但控制器状态还没轮询到：此时点暂停会收到 409。
    h.server.running = false;
    h.server.phase = '';
    await c.pause();
    expect(h.server.pauseCalls, 1);
    expect(c.localError, isNull);
    expect(c.controlError, isNull);
    await _waitFor(() => !c.busy);
    expect(c.paused, isFalse);
    expect(c.canPause, isFalse);
  });

  test('取消返回 canceled:false（同步刚好结束）：不报错、不标记已取消', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    h.server.running = true;
    h.server.phase = 'downloading_images';
    await c.refresh();
    await _waitFor(() => c.canCancel);
    h.server.running = false;
    h.server.phase = '';
    h.server.lastResult = 'ok';
    h.server.lastSyncAt = '2026-12-29T06:00:00Z';
    await c.cancel();
    expect(h.server.cancelCalls, 1);
    expect(c.canceled, isFalse);
    expect(c.localError, isNull);
    expect(c.controlError, isNull);
    await _waitFor(() => !c.busy);
    expect(c.canCancel, isFalse);
  });

  test('暂停接口返回 500：只记录 controlError，不进入「同步失败」', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    h.server.running = true;
    h.server.phase = 'downloading_images';
    h.server.pauseErrorStatus = 500;
    await c.refresh();
    await _waitFor(() => c.canPause);
    await c.pause();
    expect(c.localError, isNull);
    expect(c.controlError, '暂停失败：暂停接口异常');
    expect(c.paused, isFalse);
    expect(c.canPause, isTrue);

    // 下一次控制请求开始时清掉旧提示。
    h.server.pauseErrorStatus = null;
    await c.pause();
    expect(c.controlError, isNull);
    expect(c.paused, isTrue);
  });

  test('暂停/取消请求期间防重复点击', () async {
    final h = await _attach();
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    final run = c.runSync();
    await _waitFor(() => h.server.running && c.canPause);

    h.server.pauseDelay = const Duration(milliseconds: 150);
    final p1 = c.pause();
    final p2 = c.pause();
    expect(c.controlBusy, isTrue);
    expect(c.canPause, isFalse);
    expect(c.canResume, isFalse);
    expect(c.canCancel, isFalse);
    await Future.wait([p1, p2]);
    expect(h.server.pauseCalls, 1);
    expect(c.paused, isTrue);
    expect(c.controlBusy, isFalse);

    h.server.pauseDelay = Duration.zero;
    h.server.cancelDelay = const Duration(milliseconds: 150);
    final c1 = c.cancel();
    final c2 = c.cancel();
    expect(c.controlBusy, isTrue);
    expect(c.canCancel, isFalse);
    await Future.wait([c1, c2]);
    expect(h.server.cancelCalls, 1);
    await run;
    expect(c.canceled, isTrue);
    expect(c.controlBusy, isFalse);
    expect(h.restarts, 0);
  });

  test('应用数据（本地重启）阶段不提供暂停/取消', () async {
    final seen = <({bool pause, bool resume, bool cancel, bool applying})>[];
    final h = await _attach(
      restart: (h) async {
        final c = h.controller;
        seen.add((
          pause: c.canPause,
          resume: c.canResume,
          cancel: c.canCancel,
          applying: c.applying,
        ));
        expect(c.phase, 'applying');
      },
    );
    final c = h.controller;
    await _waitFor(() => c.status.isNotEmpty);
    final run = c.runSync();
    await _waitFor(() => h.server.running);
    h.server.finishRun();
    await run;
    expect(seen, hasLength(1));
    expect(seen.single.applying, isTrue);
    expect(seen.single.pause, isFalse);
    expect(seen.single.resume, isFalse);
    expect(seen.single.cancel, isFalse);
    expect(c.busy, isFalse);
    expect(c.canceled, isFalse);
  });

  testWidgets('设置页同步卡片：进度文案、暂停/继续、取消确认与已取消提示', (tester) async {
    tester.view.physicalSize = const Size(1455, 909);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    final api = _FakeSyncApi();
    final controller = SyncController();
    addTearDown(() {
      controller.dispose();
      api.close();
    });
    controller.attach(api, restartLocalServer: () async {});

    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: Scaffold(
          body: AdminPage(
            api: api,
            syncController: controller,
            onRestartLocalServer: () async {},
            initialTab: 'settings',
          ),
        ),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));

    expect(find.text('与主后端同步（独立模式）'), findsOneWidget);
    expect(find.widgetWithText(FilledButton, '立即同步'), findsOneWidget);
    expect(find.widgetWithText(OutlinedButton, '暂停'), findsNothing);
    expect(find.widgetWithText(OutlinedButton, '取消'), findsNothing);

    // 开始同步：确认 → 运行中（轮询到服务端状态后出现暂停/取消）。
    await tester.tap(find.widgetWithText(FilledButton, '立即同步'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 200));
    expect(find.text('与主后端同步'), findsOneWidget);
    await tester.tap(find.widgetWithText(FilledButton, '开始同步'));
    await tester.pump();
    await _pumpUntil(
      tester,
      () => find.widgetWithText(OutlinedButton, '暂停').evaluate().isNotEmpty,
    );

    api.state['phase'] = 'checking_images';
    api.state['images_done'] = 5;
    api.state['images_total'] = 20;
    await _pumpUntil(
      tester,
      () => find.text('同步中 · 检查本机图片 5/20 张').evaluate().isNotEmpty,
    );
    expect(find.text('25%'), findsOneWidget);
    expect(find.widgetWithText(OutlinedButton, '暂停'), findsOneWidget);
    expect(find.widgetWithText(OutlinedButton, '取消'), findsOneWidget);

    // 暂停：文案前缀改为「已暂停 · 」，按钮变为「继续」。
    await tester.tap(find.widgetWithText(OutlinedButton, '暂停'));
    await _pumpUntil(
      tester,
      () => find.text('已暂停 · 检查本机图片 5/20 张').evaluate().isNotEmpty,
    );
    expect(find.widgetWithText(FilledButton, '继续'), findsOneWidget);
    expect(find.widgetWithText(OutlinedButton, '暂停'), findsNothing);
    expect(find.widgetWithText(OutlinedButton, '取消'), findsOneWidget);
    expect(api.pauseCalls, 1);

    // 继续：恢复「同步中 · 」前缀与暂停按钮。
    await tester.tap(find.widgetWithText(FilledButton, '继续'));
    await _pumpUntil(
      tester,
      () => find.text('同步中 · 检查本机图片 5/20 张').evaluate().isNotEmpty,
    );
    expect(find.widgetWithText(OutlinedButton, '暂停'), findsOneWidget);
    expect(find.widgetWithText(FilledButton, '继续'), findsNothing);
    expect(api.resumeCalls, 1);

    // 取消：先弹确认框（destructive），确认后才真正取消。
    await tester.tap(find.widgetWithText(OutlinedButton, '取消'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 200));
    expect(find.text('已下载并校验的图片会保留且下次不会重下，不会应用半成品数据库。确定取消？'), findsOneWidget);
    final confirmBtn = tester.widget<FilledButton>(
      find.widgetWithText(FilledButton, '取消同步'),
    );
    expect(
      confirmBtn.style?.backgroundColor?.resolve(<WidgetState>{}),
      Colors.red.shade700,
    );
    expect(api.cancelCalls, 0);
    await tester.tap(find.widgetWithText(FilledButton, '取消同步'));
    await _pumpUntil(
      tester,
      () => find.textContaining('已取消同步（已下载图片已保留，下次只补剩余）').evaluate().isNotEmpty,
    );
    expect(api.cancelCalls, 1);
    expect(find.widgetWithText(OutlinedButton, '暂停'), findsNothing);
    expect(find.widgetWithText(FilledButton, '继续'), findsNothing);
    expect(find.widgetWithText(OutlinedButton, '取消'), findsNothing);
    expect(find.widgetWithText(FilledButton, '立即同步'), findsOneWidget);
    expect(controller.canceled, isTrue);
    expect(controller.localError, isNull);
  });
  testWidgets('播放中点击立即同步：提示并阻止同步，不弹确认框', (tester) async {
    PlaybackActivity.activePlayers.value = 1;
    addTearDown(() => PlaybackActivity.activePlayers.value = 0);
    final api = _FakeSyncApi();
    final controller = SyncController();
    addTearDown(() {
      controller.dispose();
      api.close();
    });
    controller.attach(api, restartLocalServer: () async {});

    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: Scaffold(
          body: AdminPage(
            api: api,
            syncController: controller,
            onRestartLocalServer: () async {},
            initialTab: 'settings',
          ),
        ),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    await tester.tap(find.widgetWithText(FilledButton, '立即同步'));
    await tester.pump();

    expect(find.text('同步失败：正在播放视频，请先退出播放后再同步'), findsOneWidget);
    expect(find.text('与主后端同步'), findsNothing);
    expect(api.runCalls, 0);
  });
}
