import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:vela_desktop/updater/app_version.dart';
import 'package:vela_desktop/updater/update_controller.dart';
import 'package:vela_desktop/updater/update_files.dart';
import 'package:vela_desktop/updater/update_handshake.dart';
import 'package:vela_desktop/updater/update_installer.dart';
import 'package:vela_desktop/updater/update_manifest.dart';
import 'package:vela_desktop/updater/update_service.dart';

const String _repo = 'https://github.com/neodeng23/Vela';

UpdateManifest _manifest({
  String version = '0.0.3',
  int build = 3,
  int size = 100,
}) {
  final parts = version.split('.').map(int.parse).toList();
  return UpdateManifest(
    schemaVersion: 1,
    version: AppVersion(parts[0], parts[1], parts[2]),
    build: build,
    tag: 'v$version',
    builtAt: DateTime.utc(2026, 12, 27, 8, 30),
    releaseUrl: '$_repo/releases/tag/v$version',
    notes: '更新说明 $version',
    asset: UpdateAsset(
      name: 'Vela-$version-windows-x64.zip',
      url: '$_repo/releases/download/v$version/Vela-$version-windows-x64.zip',
      size: size,
      sha256: 'a' * 64,
      installedSize: 1024,
    ),
  );
}

class FakeUpdateService implements UpdateService {
  int checkCalls = 0;
  int downloadCalls = 0;
  int closeCalls = 0;

  Future<UpdateCheckResult> Function(AppVersion current)? onCheck;
  Future<File> Function(
    UpdateAsset asset, {
    void Function(int received, int total)? onProgress,
    DownloadCancelToken? cancelToken,
  })?
  onDownload;

  UpdateCheckResult? checkResult;
  Object? checkError;
  Object? downloadError;

  @override
  Future<UpdateCheckResult> checkForUpdate(AppVersion current) async {
    checkCalls++;
    if (checkError != null) throw checkError!;
    if (onCheck != null) return onCheck!(current);
    return checkResult ??
        UpdateCheckResult(status: UpdateCheckStatus.upToDate, current: current);
  }

  @override
  Future<File> download(
    UpdateAsset asset, {
    void Function(int received, int total)? onProgress,
    DownloadCancelToken? cancelToken,
  }) async {
    downloadCalls++;
    if (downloadError != null) throw downloadError!;
    if (onDownload != null) {
      return onDownload!(
        asset,
        onProgress: onProgress,
        cancelToken: cancelToken,
      );
    }
    onProgress?.call(asset.size, asset.size);
    return File(p.join(Directory.systemTemp.path, asset.name));
  }

  @override
  void close() {
    closeCalls++;
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

class FakeInstaller extends UpdateInstaller {
  FakeInstaller({required super.appDir, required super.dataDir});

  int installCalls = 0;
  UpdateManifest? lastManifest;
  AppVersion? lastCurrent;
  UpdateInstallHost? lastHost;
  String? lastLaunchToken;
  Object? error;

  @override
  Future<void> install({
    required UpdateManifest manifest,
    required AppVersion current,
    required UpdateInstallHost host,
    String? launchToken,
  }) async {
    installCalls++;
    lastManifest = manifest;
    lastCurrent = current;
    lastHost = host;
    lastLaunchToken = launchToken;
    if (error != null) throw error!;
  }
}

class FakeInstallHost {
  int prepareCalls = 0;
  int restoreCalls = 0;
  int closeCalls = 0;
  bool syncRunning = false;

  UpdateInstallHost get host => UpdateInstallHost(
    mode: 'standalone',
    prepareForUpdate: () async {
      prepareCalls++;
      return true;
    },
    restoreAutoSync: () async {
      restoreCalls++;
    },
    closeWindow: () async {
      closeCalls++;
    },
    isSyncRunning: () async => syncRunning,
  );
}

void main() {
  late Directory tmp;
  late UpdateHandshake handshake;

  setUp(() async {
    tmp = await Directory.systemTemp.createTemp('vela_update_handshake_test_');
    handshake = UpdateHandshake(dataDir: tmp.path);
  });

  tearDown(() async {
    try {
      await tmp.delete(recursive: true);
    } catch (_) {}
  });

  group('UpdateHandshake 文件路径', () {
    test('所有控制文件位于 <dataDir>/updates 下', () {
      final updates = p.join(tmp.path, 'updates');
      expect(handshake.updatesDir, updates);
      expect(handshake.pendingPath, p.join(updates, 'pending.json'));
      expect(handshake.resultPath, p.join(updates, 'result.json'));
      expect(handshake.readyPath, p.join(updates, 'ready.json'));
      expect(
        handshake.startupFailedPath,
        p.join(updates, 'startup-failed.json'),
      );
    });
  });

  group('UpdateHandshake.writeReady', () {
    test('写入 schema/token/version/build/pid/at 字段', () async {
      await handshake.writeReady(
        token: 'abc123',
        version: '0.0.3',
        build: 3,
        processId: 4321,
        at: DateTime.utc(2026, 12, 27, 8, 30, 5),
      );

      expect(await File(handshake.readyPath).exists(), isTrue);
      final raw = jsonDecode(await File(handshake.readyPath).readAsString());
      expect(raw, {
        'schema_version': 1,
        'token': 'abc123',
        'version': '0.0.3',
        'build': 3,
        'pid': 4321,
        'at': '2026-12-27T08:30:05.000Z',
      });
    });

    test('at 缺省为当前 UTC 时间', () async {
      final before = DateTime.now().toUtc();
      await handshake.writeReady(
        token: 't',
        version: '0.0.3',
        build: 3,
        processId: 1,
      );
      final after = DateTime.now().toUtc();
      final raw = await readJsonMap(handshake.readyPath);
      final at = raw!['at'] as String;
      expect(at.endsWith('Z'), isTrue);
      final parsed = DateTime.parse(at);
      expect(parsed.isUtc, isTrue);
      expect(
        parsed.isBefore(before.subtract(const Duration(seconds: 1))),
        isFalse,
      );
      expect(parsed.isAfter(after.add(const Duration(seconds: 1))), isFalse);
      // 不覆盖 result.json / pending.json。
      expect(await File(handshake.resultPath).exists(), isFalse);
      expect(await File(handshake.pendingPath).exists(), isFalse);
    });

    test('重复写入覆盖旧内容', () async {
      await handshake.writeReady(
        token: 'old',
        version: '0.0.2',
        build: 2,
        processId: 1,
      );
      await handshake.writeReady(
        token: 'new',
        version: '0.0.3',
        build: 3,
        processId: 2,
      );
      final raw = await readJsonMap(handshake.readyPath);
      expect(raw!['token'], 'new');
      expect(raw['version'], '0.0.3');
      expect(raw['build'], 3);
      expect(raw['pid'], 2);
    });
  });

  group('UpdateHandshake.writeStartupFailed', () {
    test('写入 schema/token/message/at 字段', () async {
      await handshake.writeStartupFailed(
        token: 'abc123',
        message: '内置服务启动失败：端口占用',
        at: DateTime.utc(2026, 12, 27, 8, 31, 2),
      );

      expect(await File(handshake.startupFailedPath).exists(), isTrue);
      final raw = jsonDecode(
        await File(handshake.startupFailedPath).readAsString(),
      );
      expect(raw, {
        'schema_version': 1,
        'token': 'abc123',
        'message': '内置服务启动失败：端口占用',
        'at': '2026-12-27T08:31:02.000Z',
      });
      // 不写 ready / result / pending。
      expect(await File(handshake.readyPath).exists(), isFalse);
      expect(await File(handshake.resultPath).exists(), isFalse);
      expect(await File(handshake.pendingPath).exists(), isFalse);
    });

    test('at 缺省为当前 UTC 时间', () async {
      await handshake.writeStartupFailed(token: 't', message: '失败');
      final raw = await readJsonMap(handshake.startupFailedPath);
      final at = raw!['at'] as String;
      expect(at.endsWith('Z'), isTrue);
      expect(DateTime.parse(at).isUtc, isTrue);
    });
  });

  group('UpdateResultStatus', () {
    test('tryParse 与线格式字符串一一对应，且仅 starting 非终态', () {
      const wire = <String, UpdateResultStatus>{
        'starting': UpdateResultStatus.starting,
        'ok': UpdateResultStatus.ok,
        'rolled_back': UpdateResultStatus.rolledBack,
        'not_applied': UpdateResultStatus.notApplied,
        'timeout': UpdateResultStatus.timeout,
        'failed': UpdateResultStatus.failed,
      };
      expect(UpdateResultStatus.values, hasLength(6));
      expect(wire, hasLength(UpdateResultStatus.values.length));
      for (final entry in wire.entries) {
        expect(
          UpdateResultStatus.tryParse(entry.key),
          entry.value,
          reason: entry.key,
        );
      }
      for (final status in UpdateResultStatus.values) {
        expect(status.isTerminal, status != UpdateResultStatus.starting);
      }
    });

    test('tryParse 对未知或空值返回 null', () {
      for (final raw in <String?>[
        null,
        '',
        'OK',
        'finished',
        'rolledback',
        'rolled-back',
        'success',
      ]) {
        expect(UpdateResultStatus.tryParse(raw), isNull, reason: '$raw');
      }
    });
  });

  group('UpdateResult.tryParse', () {
    test('解析所有字段与时间；acknowledged 只有 true 才为真', () {
      final r = UpdateResult.tryParse({
        'schema_version': 1,
        'status': 'rolled_back',
        'from_version': '0.0.2',
        'to_version': '0.0.3',
        'message': '新版本启动失败',
        'log_path': 'C:\\Vela\\data\\updates\\updater.log',
        'started_at': '2026-12-27T08:30:00Z',
        'finished_at': '2026-12-27T08:31:00Z',
        'acknowledged': false,
      })!;
      expect(r.schemaVersion, 1);
      expect(r.status, UpdateResultStatus.rolledBack);
      expect(r.fromVersion, '0.0.2');
      expect(r.toVersion, '0.0.3');
      expect(r.message, '新版本启动失败');
      expect(r.logPath, 'C:\\Vela\\data\\updates\\updater.log');
      expect(r.startedAt, DateTime.utc(2026, 12, 27, 8, 30));
      expect(r.finishedAt, DateTime.utc(2026, 12, 27, 8, 31));
      expect(r.acknowledged, isFalse);

      final acked = UpdateResult.tryParse({
        'schema_version': 1,
        'status': 'ok',
        'acknowledged': true,
      })!;
      expect(acked.acknowledged, isTrue);
      expect(acked.fromVersion, isEmpty);
      expect(acked.toVersion, isEmpty);
      expect(acked.message, isEmpty);
      expect(acked.logPath, isEmpty);
      expect(acked.startedAt, isNull);
      expect(acked.finishedAt, isNull);
    });

    test('acknowledged 非 true（字符串/数字/null）按 false 处理', () {
      for (final bad in <Object?>[null, 'true', 1, 'yes', false]) {
        final r = UpdateResult.tryParse({
          'schema_version': 1,
          'status': 'ok',
          'acknowledged': bad,
        })!;
        expect(r.acknowledged, isFalse, reason: '$bad');
      }
    });

    test('schema 缺失/非 1/int 以外类型返回 null', () {
      for (final map in <Map<String, dynamic>?>[
        null,
        {'status': 'ok'},
        {'schema_version': 2, 'status': 'ok'},
        {'schema_version': 0, 'status': 'ok'},
        {'schema_version': '1', 'status': 'ok'},
        {'schema_version': 1.0, 'status': 'ok'},
        {'schema_version': true, 'status': 'ok'},
      ]) {
        expect(UpdateResult.tryParse(map), isNull, reason: '$map');
      }
    });

    test('status 缺失/非字符串/未知值返回 null', () {
      for (final map in <Map<String, dynamic>>[
        {'schema_version': 1},
        {'schema_version': 1, 'status': null},
        {'schema_version': 1, 'status': 1},
        {'schema_version': 1, 'status': 'unknown'},
        {'schema_version': 1, 'status': ''},
      ]) {
        expect(UpdateResult.tryParse(map), isNull, reason: '$map');
      }
    });

    test('可选字段类型错误时回退默认值而不抛异常', () {
      final r = UpdateResult.tryParse({
        'schema_version': 1,
        'status': 'failed',
        'from_version': 2,
        'to_version': ['0.0.3'],
        'message': {'text': 'x'},
        'log_path': false,
        'started_at': 123,
        'finished_at': 'not-a-date',
        'acknowledged': 'true',
      })!;
      expect(r.status, UpdateResultStatus.failed);
      expect(r.fromVersion, isEmpty);
      expect(r.toVersion, isEmpty);
      expect(r.message, isEmpty);
      expect(r.logPath, isEmpty);
      expect(r.startedAt, isNull);
      expect(r.finishedAt, isNull);
      expect(r.acknowledged, isFalse);
    });
  });

  group('UpdateHandshake.readResult', () {
    test('文件缺失、坏 JSON、schema 错误、状态未知都返回 null', () async {
      expect(await handshake.readResult(), isNull);

      await File(handshake.resultPath).parent.create(recursive: true);
      await File(handshake.resultPath).writeAsString('{bad');
      expect(await handshake.readResult(), isNull);

      await File(
        handshake.resultPath,
      ).writeAsString(jsonEncode({'schema_version': 2, 'status': 'ok'}));
      expect(await handshake.readResult(), isNull);

      await File(
        handshake.resultPath,
      ).writeAsString(jsonEncode({'schema_version': 1, 'status': 'weird'}));
      expect(await handshake.readResult(), isNull);

      await File(
        handshake.resultPath,
      ).writeAsString(jsonEncode({'schema_version': 1, 'status': 7}));
      expect(await handshake.readResult(), isNull);
    });

    test('解析各终态与 starting，并带上 acknowledged 标志', () async {
      final cases = <String, UpdateResultStatus>{
        'starting': UpdateResultStatus.starting,
        'ok': UpdateResultStatus.ok,
        'rolled_back': UpdateResultStatus.rolledBack,
        'not_applied': UpdateResultStatus.notApplied,
        'timeout': UpdateResultStatus.timeout,
        'failed': UpdateResultStatus.failed,
      };
      for (final entry in cases.entries) {
        await writeJsonAtomic(handshake.resultPath, {
          'schema_version': 1,
          'status': entry.key,
          'acknowledged': entry.value == UpdateResultStatus.ok,
        });
        final r = await handshake.readResult();
        expect(r, isNotNull, reason: entry.key);
        expect(r!.status, entry.value, reason: entry.key);
        expect(
          r.acknowledged,
          entry.value == UpdateResultStatus.ok,
          reason: entry.key,
        );
      }
    });
  });

  group('UpdateHandshake.acknowledge / pending', () {
    test('结果文件不存在时 acknowledge 返回 false', () async {
      expect(
        await handshake.acknowledge(
          UpdateResult.tryParse({'schema_version': 1, 'status': 'ok'})!,
        ),
        isFalse,
      );
      expect(await File(handshake.resultPath).exists(), isFalse);
    });

    test('acknowledge 把 acknowledged 置 true 且保留其余字段', () async {
      final original = <String, dynamic>{
        'schema_version': 1,
        'status': 'ok',
        'from_version': '0.0.2',
        'to_version': '0.0.3',
        'message': '更新成功',
        'log_path': 'C:\\Vela\\data\\updates\\updater.log',
        'started_at': '2026-12-27T08:30:00Z',
        'finished_at': '2026-12-27T08:31:00Z',
        'acknowledged': false,
        'helper_extra': 'kept',
      };
      await writeJsonAtomic(handshake.resultPath, original);
      final parsed = await handshake.readResult();
      expect(parsed!.acknowledged, isFalse);

      final ok = await handshake.acknowledge(parsed);

      expect(ok, isTrue);
      final raw = await readJsonMap(handshake.resultPath);
      expect(raw!['acknowledged'], isTrue);
      expect(raw['helper_extra'], 'kept');
      expect(raw['status'], 'ok');
      expect(raw['from_version'], '0.0.2');
      expect(raw['to_version'], '0.0.3');
      expect(raw['message'], '更新成功');
      expect(raw['log_path'], 'C:\\Vela\\data\\updates\\updater.log');
      expect(raw['started_at'], '2026-12-27T08:30:00Z');
      expect(raw['finished_at'], '2026-12-27T08:31:00Z');
      final reread = await handshake.readResult();
      expect(reread!.acknowledged, isTrue);
      // 第二次 acknowledge 仍为 true。
      expect(await handshake.acknowledge(reread), isTrue);
      expect(
        (await readJsonMap(handshake.resultPath))!['acknowledged'],
        isTrue,
      );
    });

    test('pendingExists / deletePending', () async {
      expect(await handshake.pendingExists(), isFalse);
      await deleteIfExists(handshake.pendingPath); // 缺失时静默成功
      expect(await handshake.pendingExists(), isFalse);

      await writeJsonAtomic(handshake.pendingPath, {'schema_version': 1});
      expect(await handshake.pendingExists(), isTrue);
      // pending 与 result 互不影响。
      expect(await handshake.readResult(), isNull);

      await handshake.deletePending();
      expect(await handshake.pendingExists(), isFalse);
      expect(await File(handshake.pendingPath).exists(), isFalse);
      // 重复删除不抛异常。
      await handshake.deletePending();
    });

    test(
      'readPendingCreatedAt 读取 RFC3339 created_at；缺失/非法/坏 JSON 返回 null',
      () async {
        expect(await handshake.readPendingCreatedAt(), isNull);
        await writeJsonAtomic(handshake.pendingPath, {
          'schema_version': 1,
          'created_at': '2026-12-27T08:30:05Z',
        });
        expect(
          await handshake.readPendingCreatedAt(),
          DateTime.utc(2026, 12, 27, 8, 30, 5),
        );
        await writeJsonAtomic(handshake.pendingPath, {'schema_version': 1});
        expect(await handshake.readPendingCreatedAt(), isNull);
        await writeJsonAtomic(handshake.pendingPath, {
          'created_at': 'not-a-time',
        });
        expect(await handshake.readPendingCreatedAt(), isNull);
        await File(handshake.pendingPath).writeAsString('{bad');
        expect(await handshake.readPendingCreatedAt(), isNull);
      },
    );
  });

  group('UpdateLaunch.fromEnvironment', () {
    test('new:<token> 解析为 newVersion 并保留 token', () {
      final launch = UpdateLaunch.fromEnvironment({
        'VELA_UPDATE_LAUNCH': 'new:abc',
      });
      expect(launch.kind, UpdateLaunchKind.newVersion);
      expect(launch.token, 'abc');
      expect(launch.isNewVersion, isTrue);
      expect(launch.isHelperLaunched, isTrue);
    });

    test('token 与整体环境值会 trim，token 可含冒号', () {
      final launch = UpdateLaunch.fromEnvironment({
        'VELA_UPDATE_LAUNCH': '  new:  abc  ',
      });
      expect(launch.kind, UpdateLaunchKind.newVersion);
      expect(launch.token, 'abc');

      final withColon = UpdateLaunch.fromEnvironment({
        'VELA_UPDATE_LAUNCH': 'new:abc:def',
      });
      expect(withColon.kind, UpdateLaunchKind.newVersion);
      expect(withColon.token, 'abc:def');
    });

    test('rollback（含首尾空白）解析为 rollback，无 token', () {
      for (final raw in <String>['rollback', '  rollback  ']) {
        final launch = UpdateLaunch.fromEnvironment({
          'VELA_UPDATE_LAUNCH': raw,
        });
        expect(launch.kind, UpdateLaunchKind.rollback, reason: raw);
        expect(launch.token, isNull);
        expect(launch.isNewVersion, isFalse);
        expect(launch.isHelperLaunched, isTrue);
      }
    });

    test('缺失、空值、空 token、非法值与 unknown 一律回退 manual', () {
      for (final env in <Map<String, String>>[
        <String, String>{},
        {'VELA_UPDATE_LAUNCH': ''},
        {'VELA_UPDATE_LAUNCH': '   '},
        {'VELA_UPDATE_LAUNCH': 'new:'},
        {'VELA_UPDATE_LAUNCH': 'new:   '},
        {'VELA_UPDATE_LAUNCH': 'new'},
        {'VELA_UPDATE_LAUNCH': 'manual'},
        {'VELA_UPDATE_LAUNCH': 'rollback:abc'},
        {'VELA_UPDATE_LAUNCH': 'rollback new:abc'},
        {'VELA_UPDATE_LAUNCH': 'NEW:abc'},
        {'VELA_UPDATE_LAUNCH': 'new :abc'},
        {'VELA_UPDATE_LAUNCH': 'old:abc'},
        {'OTHER': 'new:abc'},
      ]) {
        final launch = UpdateLaunch.fromEnvironment(env);
        expect(launch.kind, UpdateLaunchKind.manual, reason: '$env');
        expect(launch.token, isNull, reason: '$env');
        expect(launch.isNewVersion, isFalse, reason: '$env');
        expect(launch.isHelperLaunched, isFalse, reason: '$env');
      }
    });

    test('const 构造与默认环境（未设置变量时回退 manual）', () {
      const manual = UpdateLaunch.manual();
      expect(manual.kind, UpdateLaunchKind.manual);
      expect(manual.token, isNull);
      expect(manual.isHelperLaunched, isFalse);

      const newVersion = UpdateLaunch.newVersion('tok');
      expect(newVersion.kind, UpdateLaunchKind.newVersion);
      expect(newVersion.token, 'tok');

      const rollback = UpdateLaunch.rollback();
      expect(rollback.kind, UpdateLaunchKind.rollback);
      expect(rollback.token, isNull);

      if (!Platform.environment.containsKey('VELA_UPDATE_LAUNCH')) {
        final fromRealEnv = UpdateLaunch.fromEnvironment();
        expect(fromRealEnv.kind, UpdateLaunchKind.manual);
      }
    });
  });

  group('UpdateController 版本与检查', () {
    late FakeUpdateService service;
    late FakeInstaller installer;
    late String appDir;

    UpdateController makeController({
      Future<AppVersion> Function()? versionLoader,
      UpdateLaunch? launch,
      UpdateHandshake? handshakeOverride,
    }) {
      appDir = p.join(tmp.path, 'app');
      installer = FakeInstaller(appDir: appDir, dataDir: tmp.path);
      final controller = UpdateController(
        service: service,
        handshake: handshakeOverride ?? handshake,
        installer: installer,
        versionLoader:
            versionLoader ?? () async => const AppVersion(0, 0, 2, build: 2),
        launch: launch ?? const UpdateLaunch.manual(),
        appDir: appDir,
      );
      addTearDown(controller.dispose);
      return controller;
    }

    setUp(() {
      service = FakeUpdateService();
    });

    test(
      'initialize 读取版本并缓存：currentVersion/display 正确，第二次不再调用 loader',
      () async {
        var loads = 0;
        final controller = makeController(
          versionLoader: () async {
            loads++;
            return const AppVersion(0, 0, 2, build: 2);
          },
        );
        expect(controller.phase, UpdatePhase.idle);
        expect(controller.currentVersion, isNull);

        await controller.initialize();

        expect(controller.currentVersion, const AppVersion(0, 0, 2, build: 2));
        expect(controller.currentVersion!.display, 'v0.0.2 (build 2)');
        expect(controller.versionError, isNull);
        expect(loads, 1);
        await controller.initialize();
        expect(loads, 1);
        expect(service.checkCalls, 0, reason: '初始化不应自动检查更新');
        expect(service.closeCalls, 0);
      },
    );

    test('并发 ensureVersion 共享同一次加载；已有版本时直接返回缓存', () async {
      final completer = Completer<AppVersion>();
      var loads = 0;
      final controller = makeController(
        versionLoader: () {
          loads++;
          return completer.future;
        },
      );
      final f1 = controller.ensureVersion();
      final f2 = controller.ensureVersion();
      final f3 = controller.ensureVersion();
      expect(loads, 1);
      completer.complete(const AppVersion(0, 0, 2, build: 2));
      expect(await f1, const AppVersion(0, 0, 2, build: 2));
      expect(await f2, await f3);
      expect(await controller.ensureVersion(), await f1);
      expect(loads, 1);
    });

    test('versionLoader 抛错：initialize 不抛出，记录 versionError；之后可重试', () async {
      var loads = 0;
      var fail = true;
      final controller = makeController(
        versionLoader: () async {
          loads++;
          if (fail) throw StateError('no package info');
          return const AppVersion(0, 0, 2, build: 2);
        },
      );

      await controller.initialize();

      expect(controller.currentVersion, isNull);
      expect(controller.versionError, contains('读取当前版本失败'));
      expect(controller.versionError, contains('no package info'));
      expect(controller.phase, UpdatePhase.idle);

      fail = false;
      await controller.initialize();
      expect(controller.currentVersion, const AppVersion(0, 0, 2, build: 2));
      expect(controller.versionError, isNull);
      expect(loads, 2);
    });

    test('checkForUpdates 发现新版本：phase=available，manifest 就绪', () async {
      final controller = makeController();
      final manifest = _manifest();
      service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: manifest,
      );

      await controller.checkForUpdates();

      expect(service.checkCalls, 1);
      expect(controller.phase, UpdatePhase.available);
      expect(controller.manifest, same(manifest));
      expect(controller.error, isNull);
      expect(controller.isChecking, isFalse);
      expect(controller.isDownloaded, isFalse);
      expect(controller.currentVersion, const AppVersion(0, 0, 2, build: 2));
    });

    test('checkForUpdates 已是最新：phase=upToDate，清空 manifest 与下载路径', () async {
      final controller = makeController();
      service.checkResult = const UpdateCheckResult(
        status: UpdateCheckStatus.upToDate,
        current: AppVersion(0, 0, 2, build: 2),
      );

      await controller.checkForUpdates();

      expect(controller.phase, UpdatePhase.upToDate);
      expect(controller.manifest, isNull);
      expect(controller.downloadedPath, isNull);
      expect(controller.error, isNull);
    });

    test('checkForUpdates 进行中显示 checking，并阻止重入', () async {
      final gate = Completer<UpdateCheckResult>();
      service.onCheck = (current) {
        return gate.future;
      };
      final controller = makeController();
      final states = <UpdatePhase>[];
      final errors = <String?>[];
      controller.addListener(() {
        states.add(controller.phase);
        errors.add(controller.error);
      });

      final first = controller.checkForUpdates();
      await Future<void>.delayed(Duration.zero);
      expect(controller.isChecking, isTrue);
      expect(controller.phase, UpdatePhase.checking);
      // 重入调用直接返回，不触发第二次请求。
      await controller.checkForUpdates();
      expect(service.checkCalls, 1);

      gate.complete(
        UpdateCheckResult(
          status: UpdateCheckStatus.available,
          current: const AppVersion(0, 0, 2, build: 2),
          manifest: _manifest(),
        ),
      );
      await first;

      expect(service.checkCalls, 1);
      expect(controller.phase, UpdatePhase.available);
      expect(states.first, UpdatePhase.checking);
      expect(states.last, UpdatePhase.available);
      expect(errors.every((e) => e == null), isTrue);
    });

    test('checkForUpdates 抛 UpdateException：回到 idle 并展示 message', () async {
      final controller = makeController();
      service.checkError = UpdateException('检查更新失败：HTTP 404');

      await controller.checkForUpdates();

      expect(controller.phase, UpdatePhase.idle);
      expect(controller.error, '检查更新失败：HTTP 404');
      expect(controller.manifest, isNull);
      expect(controller.isChecking, isFalse);
    });

    test('checkForUpdates 抛未知异常：回到 idle 并包装错误文案', () async {
      final controller = makeController();
      service.checkError = StateError('boom');

      await controller.checkForUpdates();

      expect(controller.phase, UpdatePhase.idle);
      expect(controller.error, contains('检查更新失败：'));
      expect(controller.error, contains('boom'));
    });

    test('versionLoader 失败时 checkForUpdates 不发请求，phase 回 idle 且记录错误', () async {
      final controller = makeController(
        versionLoader: () async => throw StateError('bad version'),
      );

      await controller.checkForUpdates();

      expect(service.checkCalls, 0);
      expect(controller.phase, UpdatePhase.idle);
      expect(controller.error, contains('检查更新失败：'));
      expect(controller.versionError, contains('读取当前版本失败'));
    });
  });

  group('UpdateController 下载', () {
    late FakeUpdateService service;
    late FakeInstaller installer;

    UpdateController makeController() {
      final appDir = p.join(tmp.path, 'app');
      installer = FakeInstaller(appDir: appDir, dataDir: tmp.path);
      final controller = UpdateController(
        service: service,
        handshake: handshake,
        installer: installer,
        versionLoader: () async => const AppVersion(0, 0, 2, build: 2),
        launch: const UpdateLaunch.manual(),
        appDir: appDir,
      );
      addTearDown(controller.dispose);
      return controller;
    }

    Future<void> driveToAvailable(UpdateController controller) async {
      service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(),
      );
      await controller.checkForUpdates();
      expect(controller.phase, UpdatePhase.available);
    }

    setUp(() {
      service = FakeUpdateService();
    });

    test('未检查更新就下载：提示先检查，不调用服务', () async {
      final controller = makeController();

      await controller.downloadUpdate();

      expect(service.downloadCalls, 0);
      expect(controller.phase, UpdatePhase.idle);
      expect(controller.error, '请先检查更新');
    });

    test('下载成功：进度/字节数更新，phase=downloaded，downloadedPath 指向 zip', () async {
      final controller = makeController();
      await driveToAvailable(controller);
      final zip = File(p.join(tmp.path, 'Vela-0.0.3-windows-x64.zip'));
      await zip.writeAsBytes(List<int>.filled(100, 7));
      service.onDownload = (asset, {onProgress, cancelToken}) async {
        onProgress?.call(0, asset.size);
        onProgress?.call(25, asset.size);
        onProgress?.call(50, asset.size);
        onProgress?.call(60, asset.size);
        onProgress?.call(asset.size, asset.size);
        return zip;
      };
      // 记录下载期间通过监听器观察到的阶段与进度。
      final phases = <UpdatePhase>[];
      final progressValues = <double>[];
      final progressEvents = <List<int>>[];
      controller.addListener(() {
        phases.add(controller.phase);
        progressValues.add(controller.progress);
        if (controller.phase == UpdatePhase.downloading) {
          progressEvents.add([
            controller.downloadedBytes,
            controller.totalBytes,
          ]);
        }
      });

      await controller.downloadUpdate();

      expect(service.downloadCalls, 1);
      expect(controller.phase, UpdatePhase.downloaded);
      expect(controller.isDownloaded, isTrue);
      expect(controller.isDownloading, isFalse);
      expect(controller.downloadedPath, zip.path);
      expect(controller.progress, 1.0);
      expect(controller.downloadedBytes, 100);
      expect(controller.totalBytes, 100);
      expect(controller.error, isNull);
      expect(phases, contains(UpdatePhase.downloading));
      expect(progressValues, contains(0.5));
      expect(progressValues, contains(0.6));
      expect(progressValues, contains(1.0));
      expect(progressEvents, isNotEmpty);
      expect(progressEvents.every((e) => e[1] == 100), isTrue);
    });

    test(
      '下载中 cancelDownload 会取消 token；取消后 phase 回 available 并提示已保留部分',
      () async {
        final controller = makeController();
        await driveToAvailable(controller);
        DownloadCancelToken? captured;
        final gate = Completer<void>();
        service.onDownload = (asset, {onProgress, cancelToken}) async {
          captured = cancelToken;
          onProgress?.call(10, asset.size);
          await gate.future;
          if (cancelToken?.isCancelled ?? false) {
            throw UpdateCancelledException();
          }
          return File(p.join(tmp.path, asset.name));
        };

        final future = controller.downloadUpdate();
        await Future<void>.delayed(const Duration(milliseconds: 10));
        expect(controller.phase, UpdatePhase.downloading);
        expect(controller.isDownloading, isTrue);
        expect(captured, isNotNull);
        expect(captured!.isCancelled, isFalse);

        controller.cancelDownload();

        expect(captured!.isCancelled, isTrue);
        gate.complete();
        await future;

        expect(service.downloadCalls, 1);
        expect(controller.phase, UpdatePhase.available);
        expect(controller.isDownloading, isFalse);
        expect(controller.error, '已取消下载，已保留已下载部分，可继续下载');
        expect(controller.manifest, isNotNull);
        expect(controller.isDownloaded, isFalse);
      },
    );

    test('下载抛 UpdateCancelledException：保留 available 与提示文案', () async {
      final controller = makeController();
      await driveToAvailable(controller);
      service.onDownload = (asset, {onProgress, cancelToken}) async {
        throw UpdateCancelledException();
      };

      await controller.downloadUpdate();

      expect(controller.phase, UpdatePhase.available);
      expect(controller.error, '已取消下载，已保留已下载部分，可继续下载');
      expect(controller.isDownloading, isFalse);
      expect(controller.manifest, isNotNull);
    });

    test('下载抛 UpdateException：phase 回 available，error 为原始 message', () async {
      final controller = makeController();
      await driveToAvailable(controller);
      service.onDownload = (asset, {onProgress, cancelToken}) async {
        throw UpdateException('磁盘空间不足：需要 100 MiB');
      };

      await controller.downloadUpdate();

      expect(controller.phase, UpdatePhase.available);
      expect(controller.error, '磁盘空间不足：需要 100 MiB');
      expect(controller.isDownloading, isFalse);
      expect(controller.progress, 0);
    });

    test('下载抛未知异常：包装为下载失败文案', () async {
      final controller = makeController();
      await driveToAvailable(controller);
      service.onDownload = (asset, {onProgress, cancelToken}) async {
        throw StateError('socket closed');
      };

      await controller.downloadUpdate();

      expect(controller.phase, UpdatePhase.available);
      expect(controller.error, contains('下载失败：'));
      expect(controller.error, contains('socket closed'));
    });

    test('下载进行中重复调用 downloadUpdate 不会发起第二次下载', () async {
      final controller = makeController();
      await driveToAvailable(controller);
      final gate = Completer<File>();
      service.onDownload = (asset, {onProgress, cancelToken}) => gate.future;

      final first = controller.downloadUpdate();
      await Future<void>.delayed(Duration.zero);
      expect(controller.isDownloading, isTrue);
      await controller.downloadUpdate();
      expect(service.downloadCalls, 1);

      gate.complete(File(p.join(tmp.path, 'Vela-0.0.3-windows-x64.zip')));
      await first;
      expect(controller.phase, UpdatePhase.downloaded);
    });

    test('已下载后再次 downloadUpdate：清空旧错误与进度并重新进入 downloaded', () async {
      final controller = makeController();
      await driveToAvailable(controller);
      final zip1 = File(p.join(tmp.path, 'Vela-0.0.3-windows-x64.zip'));
      await zip1.writeAsBytes(List<int>.filled(100, 7));
      service.onDownload = (asset, {onProgress, cancelToken}) async {
        onProgress?.call(asset.size, asset.size);
        return zip1;
      };
      await controller.downloadUpdate();
      expect(controller.phase, UpdatePhase.downloaded);

      final host = FakeInstallHost();
      installer.error = UpdateException('正在同步，完成后再更新');
      await controller.install(host.host);
      expect(controller.phase, UpdatePhase.downloaded);
      expect(controller.error, '正在同步，完成后再更新');

      final zip2 = File(
        p.join(tmp.path, 'Vela-0.0.3-windows-x64-redownload.zip'),
      );
      await zip2.writeAsBytes(List<int>.filled(100, 7));
      final gate = Completer<File>();
      service.onDownload = (asset, {onProgress, cancelToken}) {
        onProgress?.call(10, asset.size);
        return gate.future;
      };

      final future = controller.downloadUpdate();
      await Future<void>.delayed(Duration.zero);
      expect(controller.phase, UpdatePhase.downloading);
      expect(controller.error, isNull);
      expect(controller.downloadedPath, isNull);
      expect(controller.progress, closeTo(0.1, 0.0001));
      expect(controller.downloadedBytes, 10);
      expect(controller.totalBytes, 100);

      gate.complete(zip2);
      await future;

      expect(service.downloadCalls, 2);
      expect(controller.phase, UpdatePhase.downloaded);
      expect(controller.error, isNull);
      expect(controller.downloadedPath, zip2.path);
      expect(controller.progress, 1.0);
      expect(controller.isStarting, isFalse);
    });

    test('已下载后重新检查同版本：保持 downloaded 与已下载路径', () async {
      final controller = makeController();
      await driveToAvailable(controller);
      final zip = File(p.join(tmp.path, 'Vela-0.0.3-windows-x64.zip'));
      await zip.writeAsBytes(List<int>.filled(100, 7));
      service.onDownload = (asset, {onProgress, cancelToken}) async {
        onProgress?.call(asset.size, asset.size);
        return zip;
      };
      await controller.downloadUpdate();
      expect(controller.phase, UpdatePhase.downloaded);
      final pathBefore = controller.downloadedPath;
      expect(pathBefore, zip.path);

      // 同版本再次可用：保留已下载状态。
      service.onCheck = (_) async => UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(),
      );
      await controller.checkForUpdates();
      expect(controller.phase, UpdatePhase.downloaded);
      expect(controller.downloadedPath, pathBefore);
      expect(controller.manifest!.versionText, '0.0.3');

      // 出现更高版本：回到 available。
      service.onCheck = (_) async => UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(version: '0.0.4', build: 4),
      );
      await controller.checkForUpdates();
      expect(controller.phase, UpdatePhase.available);
      expect(controller.manifest!.versionText, '0.0.4');
    });

    test('已下载后检查更新变成 upToDate：清空 downloadedPath', () async {
      final controller = makeController();
      await driveToAvailable(controller);
      final zip = File(p.join(tmp.path, 'Vela-0.0.3-windows-x64.zip'));
      await zip.writeAsBytes(List<int>.filled(100, 7));
      service.onDownload = (asset, {onProgress, cancelToken}) async {
        onProgress?.call(asset.size, asset.size);
        return zip;
      };
      await controller.downloadUpdate();
      expect(controller.isDownloaded, isTrue);

      service.onCheck = (current) async => UpdateCheckResult(
        status: UpdateCheckStatus.upToDate,
        current: current,
      );
      await controller.checkForUpdates();

      expect(controller.phase, UpdatePhase.upToDate);
      expect(controller.manifest, isNull);
      expect(controller.downloadedPath, isNull);
    });
  });

  group('UpdateController 安装与启动', () {
    late FakeUpdateService service;
    late FakeInstaller installer;
    late FakeInstallHost host;

    UpdateController makeController() {
      final appDir = p.join(tmp.path, 'app');
      installer = FakeInstaller(appDir: appDir, dataDir: tmp.path);
      final controller = UpdateController(
        service: service,
        handshake: handshake,
        installer: installer,
        versionLoader: () async => const AppVersion(0, 0, 2, build: 2),
        launch: const UpdateLaunch.manual(),
        appDir: appDir,
      );
      addTearDown(controller.dispose);
      return controller;
    }

    Future<void> driveToDownloaded(UpdateController controller) async {
      service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(),
      );
      await controller.checkForUpdates();
      final zip = File(p.join(tmp.path, 'Vela-0.0.3-windows-x64.zip'));
      await zip.writeAsBytes(List<int>.filled(100, 7));
      service.onDownload = (asset, {onProgress, cancelToken}) async {
        onProgress?.call(asset.size, asset.size);
        return zip;
      };
      await controller.downloadUpdate();
      expect(controller.phase, UpdatePhase.downloaded);
    }

    setUp(() {
      service = FakeUpdateService();
      host = FakeInstallHost();
    });

    test(
      'install 成功后 phase=starting，isStarting=true，并把 manifest/current/host 交给安装器',
      () async {
        final controller = makeController();

        await controller.install(host.host);

        expect(controller.error, '请先下载并校验更新包');
        expect(installer.installCalls, 0);
        expect(controller.isStarting, isFalse);

        await driveToDownloaded(controller);
        final installHost = host.host;
        await controller.install(installHost);

        expect(installer.installCalls, 1);
        expect(installer.lastManifest, same(controller.manifest));
        expect(installer.lastCurrent, const AppVersion(0, 0, 2, build: 2));
        expect(installer.lastHost, same(installHost));
        expect(installer.lastLaunchToken, isNull);
        expect(controller.phase, UpdatePhase.starting);
        expect(controller.isStarting, isTrue);
        expect(controller.error, isNull);
        // 安装器只负责到请求关窗，controller 不自行调用 closeWindow。
        expect(host.closeCalls, 0);
      },
    );

    test(
      'install 抛非包错误 UpdateException：回到 downloaded 并展示 message，可再次重试',
      () async {
        final controller = makeController();
        await driveToDownloaded(controller);
        installer.error = UpdateException('正在同步，完成后再更新');

        await controller.install(host.host);

        expect(installer.installCalls, 1);
        expect(controller.phase, UpdatePhase.downloaded);
        expect(controller.isStarting, isFalse);
        expect(controller.isDownloaded, isTrue);
        expect(controller.error, '正在同步，完成后再更新');
        expect(controller.downloadedPath, isNotNull);

        installer.error = null;
        await controller.install(host.host);
        expect(installer.installCalls, 2);
        expect(controller.phase, UpdatePhase.starting);
        expect(controller.error, isNull);
      },
    );

    test(
      'install 抛 UpdatePackageInvalidException：回到 available、清空 downloadedPath，可立即重新下载',
      () async {
        for (final message in <String>['更新包不存在，请重新下载', '更新包大小与清单不一致，请重新下载']) {
          final controller = makeController();
          await driveToDownloaded(controller);
          installer.error = UpdatePackageInvalidException(message);

          await controller.install(host.host);

          expect(controller.phase, UpdatePhase.available, reason: message);
          expect(controller.isStarting, isFalse, reason: message);
          expect(controller.downloadedPath, isNull, reason: message);
          expect(controller.error, message, reason: message);

          final zip = File(p.join(tmp.path, 'Vela-0.0.3-windows-x64.zip'));
          await zip.writeAsBytes(List<int>.filled(100, 7));
          service.onDownload = (asset, {onProgress, cancelToken}) async {
            onProgress?.call(asset.size, asset.size);
            return zip;
          };
          await controller.downloadUpdate();
          expect(controller.phase, UpdatePhase.downloaded, reason: message);
          expect(controller.error, isNull, reason: message);
          expect(controller.downloadedPath, zip.path, reason: message);
        }
      },
    );

    test('install 抛未知异常：回到 downloaded 并包装为启动更新失败', () async {
      final controller = makeController();
      await driveToDownloaded(controller);
      installer.error = StateError('unexpected');

      await controller.install(host.host);

      expect(controller.phase, UpdatePhase.downloaded);
      expect(controller.isStarting, isFalse);
      expect(controller.error, contains('启动更新失败：'));
      expect(controller.error, contains('unexpected'));
    });

    test('starting 后 notifyCloseFailed：回到 downloaded，错误提示 60 秒内取消', () async {
      final controller = makeController();
      await driveToDownloaded(controller);
      await controller.install(host.host);
      expect(controller.phase, UpdatePhase.starting);

      controller.notifyCloseFailed(StateError('server still stopping'));

      expect(controller.phase, UpdatePhase.downloaded);
      expect(controller.isStarting, isFalse);
      expect(controller.error, contains('关闭窗口失败：'));
      expect(controller.error, contains('server still stopping'));
      expect(controller.error, contains('60 秒内取消本次更新'));
    });

    test('非 starting 状态调用 notifyCloseFailed 不改变状态', () async {
      final controller = makeController();
      await driveToDownloaded(controller);
      final before = controller.error;

      controller.notifyCloseFailed(StateError('ignored'));

      expect(controller.phase, UpdatePhase.downloaded);
      expect(controller.error, before);
    });
  });

  group('UpdateController 启动握手写入', () {
    test('newVersion 启动：writeReadyForLaunch 写 ready.json 并带上版本与 pid', () async {
      final service = FakeUpdateService();
      final appDir = p.join(tmp.path, 'app');
      final controller = UpdateController(
        service: service,
        handshake: handshake,
        installer: FakeInstaller(appDir: appDir, dataDir: tmp.path),
        versionLoader: () async => const AppVersion(0, 0, 2, build: 2),
        launch: const UpdateLaunch.newVersion('tok-ready'),
        appDir: appDir,
      );
      addTearDown(controller.dispose);

      await controller.writeReadyForLaunch();

      final raw = await readJsonMap(handshake.readyPath);
      expect(raw, isNotNull);
      expect(raw!['schema_version'], 1);
      expect(raw['token'], 'tok-ready');
      expect(raw['version'], '0.0.2');
      expect(raw['build'], 2);
      expect(raw['pid'], pid);
      expect((raw['at'] as String).endsWith('Z'), isTrue);
      expect(DateTime.parse(raw['at'] as String).isUtc, isTrue);
    });

    test(
      'manual / rollback 启动：不写 ready.json，也不写 startup-failed.json',
      () async {
        for (final launch in <UpdateLaunch>[
          const UpdateLaunch.manual(),
          const UpdateLaunch.rollback(),
        ]) {
          final appDir = p.join(tmp.path, 'app');
          final controller = UpdateController(
            service: FakeUpdateService(),
            handshake: handshake,
            installer: FakeInstaller(appDir: appDir, dataDir: tmp.path),
            versionLoader: () async => const AppVersion(0, 0, 2, build: 2),
            launch: launch,
            appDir: appDir,
          );
          addTearDown(controller.dispose);

          await controller.writeReadyForLaunch();
          await controller.writeStartupFailedForLaunch('启动失败');

          expect(await File(handshake.readyPath).exists(), isFalse);
          expect(await File(handshake.startupFailedPath).exists(), isFalse);
        }
      },
    );

    test(
      'newVersion 启动失败：writeStartupFailedForLaunch 写 startup-failed.json，不写 ready.json',
      () async {
        final service = FakeUpdateService();
        final appDir = p.join(tmp.path, 'app');
        final controller = UpdateController(
          service: service,
          handshake: handshake,
          installer: FakeInstaller(appDir: appDir, dataDir: tmp.path),
          versionLoader: () async => const AppVersion(0, 0, 2, build: 2),
          launch: const UpdateLaunch.newVersion('tok-fail'),
          appDir: appDir,
        );
        addTearDown(controller.dispose);

        await controller.writeStartupFailedForLaunch('内置服务启动失败：端口被占用');

        final raw = await readJsonMap(handshake.startupFailedPath);
        expect(raw, isNotNull);
        expect(raw!['schema_version'], 1);
        expect(raw['token'], 'tok-fail');
        expect(raw['message'], '内置服务启动失败：端口被占用');
        expect((raw['at'] as String).endsWith('Z'), isTrue);
        expect(await File(handshake.readyPath).exists(), isFalse);
      },
    );

    test('writeStartupFailedForLaunch 写入失败时不抛出（helper 会超时回滚）', () async {
      // 让 updates 路径被一个普通文件占住，writeJsonAtomic 必然失败。
      final blocker = File(p.join(tmp.path, 'blocked'));
      await blocker.writeAsString('not a directory');
      final broken = UpdateHandshake(dataDir: blocker.path);
      final appDir = p.join(tmp.path, 'app');
      final controller = UpdateController(
        service: FakeUpdateService(),
        handshake: broken,
        installer: FakeInstaller(appDir: appDir, dataDir: tmp.path),
        versionLoader: () async => const AppVersion(0, 0, 2, build: 2),
        launch: const UpdateLaunch.newVersion('tok-broken'),
        appDir: appDir,
      );
      addTearDown(controller.dispose);

      await expectLater(
        controller.writeStartupFailedForLaunch('失败'),
        completes,
      );
    });
  });

  group('UpdateController.processStartup 结果处理', () {
    late FakeUpdateService service;

    UpdateController makeController({
      UpdateLaunch? launch,
      String? appDir,
      bool autoDispose = true,
    }) {
      final dir = appDir ?? p.join(tmp.path, 'app');
      final controller = UpdateController(
        service: service,
        handshake: handshake,
        installer: FakeInstaller(appDir: dir, dataDir: tmp.path),
        versionLoader: () async => const AppVersion(0, 0, 2, build: 2),
        launch: launch ?? const UpdateLaunch.manual(),
        appDir: dir,
      );
      if (autoDispose) addTearDown(controller.dispose);
      return controller;
    }

    Future<void> writeResult(Map<String, dynamic> map) =>
        writeJsonAtomic(handshake.resultPath, map);

    Map<String, dynamic> terminalResult(
      String status, {
      String from = '0.0.2',
      String to = '0.0.3',
      String message = '',
      String logPath = '',
    }) => <String, dynamic>{
      'schema_version': 1,
      'status': status,
      'from_version': from,
      'to_version': to,
      'message': message,
      'log_path': logPath,
      'started_at': '2026-12-27T08:30:00Z',
      'finished_at': '2026-12-27T08:31:00Z',
      'acknowledged': false,
    };

    setUp(() {
      service = FakeUpdateService();
    });

    test('无 result 无 pending：返回 null，lastResult 与 startupWarning 为空', () async {
      final controller = makeController();
      await controller.initialize();

      final notice = await controller.processStartup();

      expect(notice, isNull);
      expect(controller.lastResult, isNull);
      expect(controller.startupWarning, isNull);
      expect(controller.error, isNull);
    });

    test('终态 ok：返回“更新完成”提示，删除 pending，写回 acknowledged，第二次不再提示', () async {
      final controller = makeController();
      await writeJsonAtomic(handshake.pendingPath, {
        'schema_version': 1,
        'created_at': '2026-12-27T08:30:00Z',
      });
      await writeResult(
        terminalResult(
          'ok',
          message: '已成功切换到新版本',
          logPath: 'C:\\Vela\\data\\updates\\updater.log',
        ),
      );

      final notice = await controller.processStartup();

      expect(notice, isNotNull);
      expect(notice!.title, '更新完成');
      expect(notice.message, contains('已更新到 v0.0.3。'));
      expect(notice.message, contains('已成功切换到新版本'));
      expect(
        notice.message,
        contains('日志：C:\\Vela\\data\\updates\\updater.log'),
      );
      expect(notice.useDialog, isTrue);
      expect(await handshake.pendingExists(), isFalse);
      final raw = await readJsonMap(handshake.resultPath);
      expect(raw!['acknowledged'], isTrue);
      expect(controller.lastResult, isNotNull);
      expect(controller.lastResult!.status, UpdateResultStatus.ok);
      expect(controller.lastResult!.acknowledged, isTrue);
      expect(controller.lastResult!.fromVersion, '0.0.2');
      expect(controller.lastResult!.toVersion, '0.0.3');
      expect(controller.startupWarning, isNull);

      // 终态只提示一次：第二次读到的已是 acknowledged。
      final second = await controller.processStartup();
      expect(second, isNull);
      expect(controller.lastResult!.status, UpdateResultStatus.ok);
    });

    test('已 acknowledged 的终态：不提示，但仍加载 lastResult 并清理 pending', () async {
      final controller = makeController();
      await writeJsonAtomic(handshake.pendingPath, {
        'schema_version': 1,
        'created_at': '2026-12-27T08:30:00Z',
      });
      final result = terminalResult('ok')..['acknowledged'] = true;
      await writeResult(result);

      final notice = await controller.processStartup();

      expect(notice, isNull);
      expect(controller.lastResult, isNotNull);
      expect(controller.lastResult!.status, UpdateResultStatus.ok);
      expect(controller.lastResult!.acknowledged, isTrue);
      expect(await handshake.pendingExists(), isFalse);
    });

    test('终态结果早于 pending：保留新写入的 pending（旧 result 残留 + 新 pending）', () async {
      final controller = makeController();
      await writeJsonAtomic(handshake.pendingPath, {
        'schema_version': 1,
        'created_at': '2026-12-27T08:31:00.001Z',
      });
      await writeResult(terminalResult('ok'));

      final notice = await controller.processStartup();

      expect(notice, isNotNull);
      expect(notice!.title, '更新完成');
      expect(controller.lastResult!.status, UpdateResultStatus.ok);
      expect(controller.lastResult!.acknowledged, isTrue);
      expect(await handshake.pendingExists(), isTrue);
    });

    test('pending.created_at 等于 finishedAt：清理 pending', () async {
      final controller = makeController();
      await writeJsonAtomic(handshake.pendingPath, {
        'schema_version': 1,
        'created_at': '2026-12-27T08:31:00Z',
      });
      await writeResult(terminalResult('ok'));

      await controller.processStartup();

      expect(await handshake.pendingExists(), isFalse);
    });

    test('finished_at 缺失时回退到 started_at 比较 pending', () async {
      final controller = makeController();
      await writeJsonAtomic(handshake.pendingPath, {
        'schema_version': 1,
        'created_at': '2026-12-27T08:30:30Z',
      });
      await writeResult({
        'schema_version': 1,
        'status': 'ok',
        'started_at': '2026-12-27T08:30:00Z',
        'acknowledged': false,
      });

      await controller.processStartup();
      expect(await handshake.pendingExists(), isTrue, reason: '晚于 started_at');

      await writeJsonAtomic(handshake.pendingPath, {
        'schema_version': 1,
        'created_at': '2026-12-27T08:29:59Z',
      });
      await controller.processStartup();
      expect(
        await handshake.pendingExists(),
        isFalse,
        reason: '不晚于 started_at',
      );
    });

    test('时间戳缺失或非法时保守保留 pending', () async {
      final controller = makeController();
      final cases = <(Map<String, dynamic>, Map<String, dynamic>)>[
        (terminalResult('ok')..['acknowledged'] = true, {'schema_version': 1}),
        (
          terminalResult('ok')..['acknowledged'] = true,
          {'schema_version': 1, 'created_at': 'not-a-time'},
        ),
        (
          {'schema_version': 1, 'status': 'ok', 'acknowledged': true},
          {'schema_version': 1, 'created_at': '2026-12-27T08:00:00Z'},
        ),
      ];
      for (final (result, pending) in cases) {
        await writeJsonAtomic(handshake.pendingPath, pending);
        await writeResult(result);
        await controller.processStartup();
        expect(
          await handshake.pendingExists(),
          isTrue,
          reason: '$result / $pending',
        );
      }
    });

    test('processStartup 重入：在途调用未完成时第二次直接返回 null，只处理一次', () async {
      final controller = makeController();
      await writeResult({
        'schema_version': 1,
        'status': 'starting',
        'from_version': '0.0.2',
        'to_version': '0.0.3',
      });
      Timer(const Duration(milliseconds: 120), () {
        writeJsonAtomic(
          handshake.resultPath,
          terminalResult('ok', message: '启动确认完成'),
        );
      });

      final first = controller.processStartup();
      final second = await controller.processStartup();
      expect(second, isNull);
      final notice = await first;
      expect(notice, isNotNull);
      expect(notice!.title, '更新完成');
      expect(controller.lastResult!.status, UpdateResultStatus.ok);
      expect(controller.lastResult!.acknowledged, isTrue);
      // 第一次完成后 guard 复位：再次调用按已 acknowledged 处理，不再提示。
      expect(await controller.processStartup(), isNull);
    });

    test('终态 rolled_back：提示“已回滚”，文案含旧版本、数据库保留说明与详情', () async {
      final controller = makeController();
      await writeResult(
        terminalResult(
          'rolled_back',
          message: '新版本 10 秒内未就绪',
          logPath: 'C:\\Vela\\data\\updates\\updater.log',
        ),
      );

      final notice = await controller.processStartup();

      expect(notice, isNotNull);
      expect(notice!.title, '新版本启动失败，已回滚');
      expect(notice.message, contains('已回滚程序文件并重启 v0.0.2。'));
      expect(notice.message, contains('数据库保留新版本写入的状态，不会自动恢复旧快照'));
      expect(notice.message, contains('新版本 10 秒内未就绪'));
      expect(
        notice.message,
        contains('日志：C:\\Vela\\data\\updates\\updater.log'),
      );
      expect(controller.lastResult!.status, UpdateResultStatus.rolledBack);
      expect(controller.lastResult!.acknowledged, isTrue);
      expect(
        (await readJsonMap(handshake.resultPath))!['acknowledged'],
        isTrue,
      );
      expect(await controller.processStartup(), isNull);
    });

    test('终态 not_applied：提示“上次更新未执行”，文案含未应用说明', () async {
      final controller = makeController();
      await writeResult(terminalResult('not_applied', message: '同步进行中，已取消更新'));

      final notice = await controller.processStartup();

      expect(notice, isNotNull);
      expect(notice!.title, '上次更新未执行');
      expect(notice.message, contains('更新器未应用本次更新，当前版本未变。'));
      expect(notice.message, contains('同步进行中，已取消更新'));
      expect(controller.lastResult!.status, UpdateResultStatus.notApplied);
      expect(await controller.processStartup(), isNull);
    });

    test('终态 timeout：提示“已启动但未确认”，文案含 360 秒与 --rollback', () async {
      final controller = makeController();
      await writeResult(terminalResult('timeout'));

      final notice = await controller.processStartup();

      expect(notice, isNotNull);
      expect(notice!.title, '新版本已启动但未确认');
      expect(notice.message, contains('新版本已启动，但更新器未在 360 秒内收到就绪信号'));
      expect(notice.message, contains('--rollback'));
      expect(controller.lastResult!.status, UpdateResultStatus.timeout);
      expect(await controller.processStartup(), isNull);
    });

    test('终态 failed：提示“更新失败”，文案含手动恢复与 backup 保留', () async {
      final controller = makeController();
      await writeResult(
        terminalResult(
          'failed',
          message: '回滚时复制旧程序失败',
          logPath: 'C:\\Vela\\data\\updates\\updater.log',
        ),
      );

      final notice = await controller.processStartup();

      expect(notice, isNotNull);
      expect(notice!.title, '更新失败');
      expect(notice.message, contains('更新回滚失败或状态未知。'));
      expect(notice.message, contains('backup 与日志已保留'));
      expect(notice.message, contains('回滚时复制旧程序失败'));
      expect(controller.lastResult!.status, UpdateResultStatus.failed);
      expect(
        (await readJsonMap(handshake.resultPath))!['acknowledged'],
        isTrue,
      );
      expect(await controller.processStartup(), isNull);
    });

    test('终态缺 from/to 版本时使用“旧版本/新版本”占位', () async {
      final controller = makeController();
      await writeResult(terminalResult('rolled_back', from: '', to: ''));

      final notice = await controller.processStartup();

      expect(notice, isNotNull);
      expect(notice!.message, contains('已回滚程序文件并重启 旧版本。'));
      expect(notice.message, isNot(contains('旧版本，')));
      // ok 的占位版本另测一次。
      await writeResult(terminalResult('ok', from: '', to: ''));
      final okNotice = await controller.processStartup();
      expect(okNotice!.message, contains('已更新到 新版本。'));
    });

    test('starting 结果：每 500ms 轮询，直到变成 ok 后提示并 ack', () async {
      final controller = makeController();
      await writeResult({
        'schema_version': 1,
        'status': 'starting',
        'from_version': '0.0.2',
        'to_version': '0.0.3',
      });
      Timer(const Duration(milliseconds: 120), () {
        writeJsonAtomic(
          handshake.resultPath,
          terminalResult('ok', message: '启动确认完成'),
        );
      });

      final stopwatch = Stopwatch()..start();
      final notice = await controller.processStartup();
      stopwatch.stop();

      expect(notice, isNotNull);
      expect(notice!.title, '更新完成');
      expect(notice.message, contains('已更新到 v0.0.3。'));
      expect(notice.message, contains('启动确认完成'));
      // 至少等了一次 500ms 轮询。
      expect(stopwatch.elapsedMilliseconds, greaterThanOrEqualTo(450));
      expect(stopwatch.elapsedMilliseconds, lessThan(5000));
      expect(controller.lastResult!.status, UpdateResultStatus.ok);
      expect(controller.lastResult!.acknowledged, isTrue);
      expect(
        (await readJsonMap(handshake.resultPath))!['acknowledged'],
        isTrue,
      );
      expect(await controller.processStartup(), isNull);
    });

    test('starting 结果但轮询期间结果文件消失且 helper 未运行：提示“更新结果未确认”', () async {
      final controller = makeController();
      await writeResult({
        'schema_version': 1,
        'status': 'starting',
        'from_version': '0.0.2',
        'to_version': '0.0.3',
      });
      Timer(const Duration(milliseconds: 120), () {
        deleteIfExists(handshake.resultPath);
      });

      final stopwatch = Stopwatch()..start();
      final notice = await controller.processStartup();
      stopwatch.stop();

      expect(notice, isNotNull);
      expect(notice!.title, '更新结果未确认');
      expect(notice.message, contains('新版本已启动，但更新器未在预期时间内写入结果'));
      expect(notice.message, contains('updater.log'));
      expect(stopwatch.elapsedMilliseconds, greaterThanOrEqualTo(450));
      expect(stopwatch.elapsedMilliseconds, lessThan(5000));
      // 这不是终态：不写 acknowledged，lastResult 保持为空。
      expect(controller.lastResult, isNull);
      expect(await File(handshake.resultPath).exists(), isFalse);
    });

    test(
      'pending 存在且无终态、helper 未运行：提示“上次更新未完成”并设置 startupWarning，保留 pending',
      () async {
        final controller = makeController();
        await writeJsonAtomic(handshake.pendingPath, {
          'schema_version': 1,
          'to_version': '0.0.3',
          'created_at': '2026-12-27T08:30:00Z',
        });

        final notice = await controller.processStartup();

        expect(notice, isNotNull);
        expect(notice!.title, '上次更新未完成');
        expect(notice.message, contains('检测到未完成的更新事务，当前版本可能不是预期版本'));
        expect(notice.message, contains('updater.log'));
        expect(notice.message, contains('--recover'));
        expect(controller.startupWarning, isNotNull);
        expect(controller.startupWarning, contains('上次更新未完成：检测到 pending.json'));
        expect(controller.startupWarning, contains('--recover'));
        expect(controller.lastResult, isNull);
        expect(await handshake.pendingExists(), isTrue);
        // 即使后来再读到 acknowledged 终态，清理 pending 后 warning 被清除。
        await writeResult(terminalResult('ok')..['acknowledged'] = true);
        final second = await controller.processStartup();
        expect(second, isNull);
        expect(controller.startupWarning, isNull);
        expect(await handshake.pendingExists(), isFalse);
      },
    );

    test(
      'pending + 非终态（starting）且 helper 未运行：轮询一次后给出“更新结果未确认”，不当作未完成事务',
      () async {
        final controller = makeController();
        await writeJsonAtomic(handshake.pendingPath, {'schema_version': 1});
        await writeResult({
          'schema_version': 1,
          'status': 'starting',
          'from_version': '0.0.2',
          'to_version': '0.0.3',
        });
        Timer(const Duration(milliseconds: 120), () {
          deleteIfExists(handshake.resultPath);
        });

        final notice = await controller.processStartup();

        expect(notice, isNotNull);
        expect(notice!.title, '更新结果未确认');
        expect(controller.startupWarning, isNull);
        expect(controller.lastResult, isNull);
        // pending 留给用户/helper 处理，不在这里删除。
        expect(await handshake.pendingExists(), isTrue);
      },
    );

    test('dispose 后 processStartup 直接返回 null', () async {
      final controller = makeController(autoDispose: false);
      controller.dispose();

      expect(await controller.processStartup(), isNull);
      expect(controller.lastResult, isNull);
    });
  });

  group('UpdateController.dispose', () {
    test('取消进行中的下载 token 并关闭 service', () async {
      final service = FakeUpdateService();
      final appDir = p.join(tmp.path, 'app');
      final controller = UpdateController(
        service: service,
        handshake: handshake,
        installer: FakeInstaller(appDir: appDir, dataDir: tmp.path),
        versionLoader: () async => const AppVersion(0, 0, 2, build: 2),
        launch: const UpdateLaunch.manual(),
        appDir: appDir,
      );
      service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(),
      );
      await controller.checkForUpdates();
      DownloadCancelToken? captured;
      final gate = Completer<File>();
      service.onDownload = (asset, {onProgress, cancelToken}) {
        captured = cancelToken;
        return gate.future;
      };
      final downloading = controller.downloadUpdate();
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(captured, isNotNull);
      expect(captured!.isCancelled, isFalse);

      controller.dispose();

      expect(captured!.isCancelled, isTrue);
      expect(service.closeCalls, 1);
      gate.complete(File(p.join(tmp.path, 'Vela-0.0.3-windows-x64.zip')));
      await downloading;
      // dispose 后不再通知监听者（ChangeNotifier 已释放）。
      expect(service.closeCalls, 1);
    });
  });
}
