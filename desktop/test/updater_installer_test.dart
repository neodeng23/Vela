import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:vela_desktop/updater/app_version.dart';
import 'package:vela_desktop/updater/update_files.dart';
import 'package:vela_desktop/updater/update_installer.dart';
import 'package:vela_desktop/updater/update_manifest.dart';
import 'package:vela_desktop/updater/update_service.dart';

const String _assetName = 'Vela-0.0.3-windows-x64.zip';
const String _repo = 'https://github.com/neodeng23/Vela';

final List<int> _zipBytes = List<int>.generate(
  256,
  (i) => (i * 17 + 3) & 0xff,
  growable: false,
);

UpdateManifest _manifest({
  int? size,
  String? sha256Hex,
  int installedSize = 1024,
}) {
  return UpdateManifest(
    schemaVersion: 1,
    version: const AppVersion(0, 0, 3),
    build: 3,
    tag: 'v0.0.3',
    builtAt: DateTime.utc(2026, 12, 27, 8, 30),
    releaseUrl: '$_repo/releases/tag/v0.0.3',
    notes: '',
    asset: UpdateAsset(
      name: _assetName,
      url: '$_repo/releases/download/v0.0.3/$_assetName',
      size: size ?? _zipBytes.length,
      sha256: sha256Hex ?? sha256.convert(_zipBytes).toString(),
      installedSize: installedSize,
    ),
  );
}

class FakeHost {
  String mode = 'standalone';
  bool prepareResult = true;
  bool syncRunning = false;
  Object? prepareError;
  Object? closeError;

  int prepareCalls = 0;
  int restoreCalls = 0;
  int closeCalls = 0;
  int isSyncCalls = 0;

  UpdateInstallHost get host => UpdateInstallHost(
    mode: mode,
    prepareForUpdate: () async {
      prepareCalls++;
      if (prepareError != null) throw prepareError!;
      return prepareResult;
    },
    restoreAutoSync: () async {
      restoreCalls++;
    },
    closeWindow: () async {
      closeCalls++;
      if (closeError != null) throw closeError!;
    },
    isSyncRunning: () async {
      isSyncCalls++;
      return syncRunning;
    },
  );
}

class InstallerFixture {
  InstallerFixture({
    required this.tmp,
    required this.appDir,
    required this.dataDir,
    required this.helperSource,
    required this.zipFile,
    required this.manifest,
  });

  final Directory tmp;
  final String appDir;
  final String dataDir;
  final File helperSource;
  final File zipFile;
  final UpdateManifest manifest;

  UpdateInstaller get installer =>
      UpdateInstaller(appDir: appDir, dataDir: dataDir);

  String get updatesDir => p.join(dataDir, 'updates');
  String get pendingPath => p.join(updatesDir, 'pending.json');
  String get runHelperPath => p.join(updatesDir, 'run', 'vela-updater.exe');
  String get runDir => p.join(updatesDir, 'run');
}

Future<InstallerFixture> _createFixture({
  bool withHelper = true,
  bool withZip = true,
  int? zipLength,
  int? manifestSize,
  String? helperContent,
}) async {
  final tmp = await Directory.systemTemp.createTemp(
    'vela_update_installer_test_',
  );
  addTearDown(() async {
    try {
      await tmp.delete(recursive: true);
    } catch (_) {}
  });
  final appDir = p.join(tmp.path, 'app');
  final dataDir = p.join(tmp.path, 'data');
  await Directory(appDir).create(recursive: true);
  await Directory(dataDir).create(recursive: true);
  final helperSource = File(p.join(appDir, 'vela-updater.exe'));
  if (withHelper) {
    await helperSource.writeAsString(helperContent ?? 'not-a-real-helper');
  }
  final zipFile = File(p.join(dataDir, 'updates', 'downloads', _assetName));
  if (withZip) {
    await zipFile.parent.create(recursive: true);
    await zipFile.writeAsBytes(
      zipLength == null ? _zipBytes : _zipBytes.sublist(0, zipLength),
    );
  }
  return InstallerFixture(
    tmp: tmp,
    appDir: appDir,
    dataDir: dataDir,
    helperSource: helperSource,
    zipFile: zipFile,
    manifest: _manifest(size: manifestSize),
  );
}

void main() {
  group('buildPendingPayload', () {
    test('输出全部字段：绝对路径、版本、资产、token、parent_pid、UTC 时间', () {
      final tmp = Directory.systemTemp.createTempSync(
        'vela_update_payload_test_',
      );
      addTearDown(() {
        try {
          tmp.deleteSync(recursive: true);
        } catch (_) {}
      });
      final appDir = p.join(tmp.path, 'app');
      final zipPath = p.join(
        tmp.path,
        'data',
        'updates',
        'downloads',
        _assetName,
      );
      final manifest = _manifest();

      final payload = buildPendingPayload(
        appDir: appDir,
        mode: 'connect',
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: manifest,
        zipPath: zipPath,
        token: 'token-abc',
        parentPid: 4321,
        createdAt: DateTime.utc(2026, 12, 27, 8, 30, 5),
      );

      expect(payload.keys.toSet(), <String>{
        'schema_version',
        'app_dir',
        'mode',
        'from_version',
        'from_build',
        'to_version',
        'to_build',
        'zip_path',
        'zip_size',
        'zip_sha256',
        'installed_size',
        'launch_token',
        'parent_pid',
        'created_at',
      });
      expect(payload['schema_version'], 1);
      expect(payload['mode'], 'connect');
      expect(payload['from_version'], '0.0.2');
      expect(payload['from_build'], 2);
      expect(payload['to_version'], '0.0.3');
      expect(payload['to_build'], 3);
      expect(payload['zip_size'], _zipBytes.length);
      expect(payload['zip_sha256'], sha256.convert(_zipBytes).toString());
      expect(payload['installed_size'], 1024);
      expect(payload['launch_token'], 'token-abc');
      expect(payload['parent_pid'], 4321);
      expect(payload['created_at'], '2026-12-27T08:30:05.000Z');

      final app = payload['app_dir'] as String;
      final zip = payload['zip_path'] as String;
      expect(p.isAbsolute(app), isTrue);
      expect(p.isAbsolute(zip), isTrue);
      expect(app, p.normalize(p.absolute(appDir)));
      expect(zip, p.normalize(p.absolute(zipPath)));
      // 资产名和 SHA 与清单一致。
      expect(p.basename(zip), manifest.asset.name);
    });

    test('相对路径与 .. 段被规整为绝对规范路径', () {
      final payload = buildPendingPayload(
        appDir: p.join('some', 'rel', '..', 'app'),
        mode: 'standalone',
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(),
        zipPath: p.join('some', 'rel', '..', 'downloads', _assetName),
        token: 't',
        parentPid: 1,
      );
      expect(
        payload['app_dir'],
        p.normalize(p.absolute(p.join('some', 'rel', '..', 'app'))),
      );
      expect(
        payload['zip_path'],
        p.normalize(
          p.absolute(p.join('some', 'rel', '..', 'downloads', _assetName)),
        ),
      );
      expect(p.isAbsolute(payload['app_dir'] as String), isTrue);
      expect(p.isAbsolute(payload['zip_path'] as String), isTrue);
      // 规整后不含 .. 段。
      expect((payload['app_dir'] as String).contains('..'), isFalse);
      expect((payload['zip_path'] as String).contains('..'), isFalse);
    });

    test('created_at 缺省为当前 UTC；本地时间入参转成 UTC Z 格式', () {
      final before = DateTime.now().toUtc();
      final fromLocal = buildPendingPayload(
        appDir: 'C:\\Vela\\app',
        mode: 'standalone',
        current: const AppVersion(1, 2, 3),
        manifest: _manifest(),
        zipPath: 'C:\\Vela\\data\\zip.zip',
        token: 't',
        parentPid: 1,
        createdAt: DateTime(2026, 12, 27, 16, 30, 5),
      );
      final after = DateTime.now().toUtc();
      final rawLocal = fromLocal['created_at'] as String;
      expect(rawLocal.endsWith('Z'), isTrue);
      final parsedLocal = DateTime.parse(rawLocal);
      expect(parsedLocal.isUtc, isTrue);
      expect(parsedLocal, DateTime(2026, 12, 27, 16, 30, 5).toUtc());

      final fromDefault = buildPendingPayload(
        appDir: 'C:\\Vela\\app',
        mode: 'standalone',
        current: const AppVersion(1, 2, 3),
        manifest: _manifest(),
        zipPath: 'C:\\Vela\\data\\zip.zip',
        token: 't',
        parentPid: 1,
      );
      final rawDefault = fromDefault['created_at'] as String;
      expect(rawDefault.endsWith('Z'), isTrue);
      final parsedDefault = DateTime.parse(rawDefault);
      expect(parsedDefault.isUtc, isTrue);
      // 允许秒级截断误差。
      expect(
        parsedDefault.isBefore(before.subtract(const Duration(seconds: 1))),
        isFalse,
      );
      expect(
        parsedDefault.isAfter(after.add(const Duration(seconds: 1))),
        isFalse,
      );
    });
  });

  group('writeJsonAtomic / readJsonMap', () {
    late Directory tmp;
    setUp(() async {
      tmp = await Directory.systemTemp.createTemp('vela_update_files_test_');
    });
    tearDown(() async {
      try {
        await tmp.delete(recursive: true);
      } catch (_) {}
    });

    test('写入不存在的嵌套目录，重新读取内容一致，不残留临时文件', () async {
      final path = p.join(tmp.path, 'a', 'b', 'c', 'state.json');
      final data = <String, dynamic>{
        'schema_version': 1,
        'message': '中文消息',
        'nested': {
          'list': [1, 2, 3],
          'flag': true,
          'nothing': null,
        },
      };

      await writeJsonAtomic(path, data);

      final file = File(path);
      expect(await file.exists(), isTrue);
      expect(await readJsonMap(path), data);
      final leftovers = await Directory(p.dirname(path))
          .list()
          .where((e) => e.path.endsWith('.tmp'))
          .toList();
      expect(leftovers, isEmpty);
      // 落盘内容是可读 JSON。
      final rawText = await file.readAsString();
      expect(jsonDecode(rawText), data);
      // 落盘内容是带缩进的 JSON。
      expect(rawText, contains('\n  "schema_version": 1,'));
      expect(rawText, contains('\n  "message": "中文消息",'));
    });

    test('覆盖已存在文件：后写入的内容生效，不残留临时文件', () async {
      final path = p.join(tmp.path, 'state.json');
      await writeJsonAtomic(path, {'value': 1, 'stale': true});
      await writeJsonAtomic(path, {'value': 2});

      final map = await readJsonMap(path);
      expect(map, {'value': 2});
      expect(map!.containsKey('stale'), isFalse);
      final names = await Directory(tmp.path)
          .list()
          .map((e) => p.basename(e.path))
          .toList();
      expect(names, ['state.json']);
    });

    test('readJsonMap：文件缺失、坏 JSON、非对象 JSON 都返回 null', () async {
      expect(await readJsonMap(p.join(tmp.path, 'missing.json')), isNull);

      final malformed = File(p.join(tmp.path, 'malformed.json'));
      await malformed.writeAsString('{not json');
      expect(await readJsonMap(malformed.path), isNull);

      final array = File(p.join(tmp.path, 'array.json'));
      await array.writeAsString('[1, 2, 3]');
      expect(await readJsonMap(array.path), isNull);

      final scalar = File(p.join(tmp.path, 'scalar.json'));
      await scalar.writeAsString('"text"');
      expect(await readJsonMap(scalar.path), isNull);

      final empty = File(p.join(tmp.path, 'empty.json'));
      await empty.writeAsString('');
      expect(await readJsonMap(empty.path), isNull);
    });

    test('readJsonMap 兼容 UTF-8 BOM 之外的普通 UTF-8 文本', () async {
      final path = p.join(tmp.path, 'utf8.json');
      await File(path).writeAsString('{"标题":"更新","版本":"0.0.3"}');
      expect(await readJsonMap(path), {'标题': '更新', '版本': '0.0.3'});
    });

    test('deleteIfExists：存在时删除，缺失时静默成功', () async {
      final path = p.join(tmp.path, 'x.json');
      await File(path).writeAsString('{}');
      await deleteIfExists(path);
      expect(await File(path).exists(), isFalse);
      await deleteIfExists(path);
      await deleteIfExists(p.join(tmp.path, 'no-such-dir', 'y.json'));
    });
  });

  group('UpdateInstaller.install 前置校验', () {
    test('host.mode 非法：直接拒绝，不调用 prepareForUpdate', () async {
      final fx = await _createFixture();
      final host = FakeHost()..mode = 'bogus';

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
        ),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('未知的运行模式：bogus'),
          ),
        ),
      );
      expect(host.prepareCalls, 0);
      expect(host.closeCalls, 0);
      expect(host.restoreCalls, 0);
      expect(await File(fx.pendingPath).exists(), isFalse);
      expect(await Directory(fx.runDir).exists(), isFalse);
    });

    test('pending.json 已存在：拒绝并保留原 pending 文件', () async {
      final fx = await _createFixture();
      final pending = File(fx.pendingPath);
      await pending.parent.create(recursive: true);
      await pending.writeAsString('{"schema_version":1,"marker":"old"}');
      final host = FakeHost();

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
        ),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('上次更新尚未完成'),
          ),
        ),
      );
      expect(host.prepareCalls, 0);
      expect(await pending.exists(), isTrue);
      // 旧 pending 内容原样保留。
      expect(jsonDecode(await pending.readAsString()), {
        'schema_version': 1,
        'marker': 'old',
      });
      expect(await Directory(fx.runDir).exists(), isFalse);
    });

    test('vela-updater.exe 不存在：拒绝且不写 pending、不调用 prepare', () async {
      final fx = await _createFixture(withHelper: false);
      final host = FakeHost();

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
        ),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('未找到 vela-updater.exe'),
          ),
        ),
      );
      expect(host.prepareCalls, 0);
      expect(host.restoreCalls, 0);
      expect(await File(fx.pendingPath).exists(), isFalse);
      expect(await Directory(fx.runDir).exists(), isFalse);
    });

    test('更新包不存在：拒绝且不写 pending、不调用 prepare', () async {
      final fx = await _createFixture(withZip: false);
      final host = FakeHost();

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
        ),
        throwsA(
          isA<UpdatePackageInvalidException>().having(
            (e) => e.message,
            'message',
            contains('更新包不存在，请重新下载'),
          ),
        ),
      );
      expect(host.prepareCalls, 0);
      expect(await File(fx.pendingPath).exists(), isFalse);
      expect(await Directory(fx.runDir).exists(), isFalse);
    });

    test('更新包大小与清单不一致：拒绝且不调用 prepare', () async {
      final fx = await _createFixture(manifestSize: _zipBytes.length + 1);
      final host = FakeHost();

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
        ),
        throwsA(
          isA<UpdatePackageInvalidException>().having(
            (e) => e.message,
            'message',
            contains('更新包大小与清单不一致'),
          ),
        ),
      );
      expect(host.prepareCalls, 0);
      expect(await File(fx.pendingPath).exists(), isFalse);
      expect(await Directory(fx.runDir).exists(), isFalse);
    });

    test('prepareForUpdate 返回 false：拒绝，不写 pending、不复制更新器，并恢复自动同步', () async {
      final fx = await _createFixture();
      final host = FakeHost()..prepareResult = false;

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
        ),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('正在同步，完成后再更新'),
          ),
        ),
      );
      expect(host.prepareCalls, 1);
      expect(host.restoreCalls, 1);
      expect(host.closeCalls, 0);
      expect(await File(fx.pendingPath).exists(), isFalse);
      expect(await Directory(fx.runDir).exists(), isFalse);
    });

    test('prepareForUpdate 抛异常：包装为启动更新失败，恢复自动同步，不写 pending', () async {
      final fx = await _createFixture();
      final host = FakeHost()..prepareError = StateError('boom');

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
        ),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            allOf(contains('启动更新失败'), contains('boom')),
          ),
        ),
      );
      expect(host.prepareCalls, 1);
      expect(host.restoreCalls, 1);
      expect(host.closeCalls, 0);
      expect(await File(fx.pendingPath).exists(), isFalse);
      expect(await Directory(fx.runDir).exists(), isFalse);
    });
  });

  group('UpdateInstaller.install 启动更新器', () {
    test('更新器不是可执行文件：Process.start 失败后删除 pending、恢复自动同步、保留已复制的更新器', () async {
      // 普通文本文件在 Windows 上不是有效 PE，Process.start 会抛 ProcessException。
      // 这是测试里不依赖真实 helper 就能覆盖到的“helper 启动失败”路径。
      final fx = await _createFixture(
        helperContent: 'definitely not a PE binary',
      );
      final host = FakeHost();

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
          launchToken: 'tok-fail',
        ),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('启动更新失败'),
          ),
        ),
      );

      expect(host.prepareCalls, 1);
      expect(host.restoreCalls, 1);
      expect(host.closeCalls, 0);
      // 更新器启动失败：pending 被清理，不会把上次更新卡死。
      expect(await File(fx.pendingPath).exists(), isFalse);
      // 更新器已复制到 run 目录，且内容与源文件一致。
      final runHelper = File(fx.runHelperPath);
      expect(await runHelper.exists(), isTrue);
      expect(await runHelper.readAsString(), 'definitely not a PE binary');
      // run 目录里不残留临时复制文件。
      final runNames = await Directory(fx.runDir)
          .list()
          .map((e) => p.basename(e.path))
          .toList();
      expect(runNames, ['vela-updater.exe']);
      // 更新包与源更新器未被删除。
      expect(await fx.zipFile.exists(), isTrue);
      expect(await fx.helperSource.exists(), isTrue);
    });

    test('run 目录已有旧更新器时覆盖复制：无论占用与否都不会留下 pending', () async {
      final fx = await _createFixture(
        helperContent: 'definitely not a PE binary either',
      );
      final runDir = Directory(fx.runDir);
      await runDir.create(recursive: true);
      final target = File(fx.runHelperPath);
      await target.writeAsString('old helper');
      // 在 Windows 上持有目标文件句柄，尝试模拟“更新器被占用”；
      // 若文件系统仍允许替换，则走 Process.start 失败分支。两条路径都必须
      // 恢复自动同步、清理 pending 且不调用 closeWindow。
      RandomAccessFile? lock;
      if (Platform.isWindows) {
        lock = await target.open(mode: FileMode.append);
      }
      addTearDown(() async {
        try {
          await lock?.close();
        } catch (_) {}
      });
      final host = FakeHost();

      await expectLater(
        fx.installer.install(
          manifest: fx.manifest,
          current: const AppVersion(0, 0, 2, build: 2),
          host: host.host,
        ),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            anyOf(contains('更新器被占用'), contains('启动更新失败')),
          ),
        ),
      );
      expect(host.prepareCalls, 1);
      expect(host.restoreCalls, 1);
      expect(host.closeCalls, 0);
      expect(await File(fx.pendingPath).exists(), isFalse);
    });

    test('Process.start 成功后：写 pending、调用 closeWindow、不恢复自动同步', () async {
      // 仅在 Windows 上可用系统自带的 where.exe 充当“可启动的更新器”替身：
      // 它只接收 `--plan <临时 pending 路径>` 并立即退出，不触碰任何真实安装。
      if (!Platform.isWindows) return;
      final systemRoot = Platform.environment['SystemRoot'];
      if (systemRoot == null) return;
      final standIn = File(p.join(systemRoot, 'System32', 'where.exe'));
      if (!await standIn.exists()) return;

      final fx = await _createFixture();
      await fx.helperSource.writeAsBytes(await standIn.readAsBytes());
      final host = FakeHost();

      await fx.installer.install(
        manifest: fx.manifest,
        current: const AppVersion(0, 0, 2, build: 2),
        host: host.host,
        launchToken: 'tok-success',
      );

      expect(host.prepareCalls, 1);
      expect(host.closeCalls, 1);
      expect(host.restoreCalls, 0);
      // 启动成功后 pending 保留给 helper 处理。
      final pending = await readJsonMap(fx.pendingPath);
      expect(pending, isNotNull);
      expect(pending!['schema_version'], 1);
      expect(pending['app_dir'], p.normalize(p.absolute(fx.appDir)));
      expect(pending['mode'], 'standalone');
      expect(pending['from_version'], '0.0.2');
      expect(pending['from_build'], 2);
      expect(pending['to_version'], '0.0.3');
      expect(pending['to_build'], 3);
      expect(pending['zip_path'], p.normalize(p.absolute(fx.zipFile.path)));
      expect(pending['zip_size'], _zipBytes.length);
      expect(pending['zip_sha256'], sha256.convert(_zipBytes).toString());
      expect(pending['installed_size'], 1024);
      expect(pending['launch_token'], 'tok-success');
      expect(pending['parent_pid'], pid);
      expect((pending['created_at'] as String).endsWith('Z'), isTrue);
      // 实际落盘的 pending 是带缩进的 JSON。
      final rawPending = await File(fx.pendingPath).readAsString();
      expect(rawPending, contains('\n  "schema_version": 1,'));
      expect(rawPending, contains('\n  "to_version": "0.0.3",'));
      expect(jsonDecode(rawPending), pending);
      // 更新器副本内容与替身一致。
      expect(
        await File(fx.runHelperPath).readAsBytes(),
        await standIn.readAsBytes(),
      );
      // 源更新器与更新包保持原样。
      expect(await fx.helperSource.exists(), isTrue);
      expect(await fx.zipFile.exists(), isTrue);
    }, timeout: const Timeout(Duration(seconds: 30)));
  });
}
