import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:vela_desktop/app_paths.dart';
import 'package:vela_desktop/shell_platform.dart';
import 'package:vela_desktop/updater/app_version.dart';
import 'package:vela_desktop/updater/update_installer.dart';
import 'package:vela_desktop/updater/update_installer_base.dart';
import 'package:vela_desktop/updater/update_manifest.dart';

/// Android APK hand-off (plan §7.2): permission gate, re-verify, copy into
/// the FileProvider tree, open the system installer.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  const wrongSha =
      '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef';
  const apkBytes = 'hello-apk!!';

  UpdateManifest mk({
    String sha = wrongSha,
    UpdatePlatform platform = UpdatePlatform.androidArm64,
  }) => UpdateManifest(
    schemaVersion: 1,
    version: const AppVersion(0, 0, 7),
    build: 7,
    tag: 'v0.0.7',
    builtAt: DateTime.utc(2027, 1, 1),
    releaseUrl: 'https://github.com/neodeng23/Vela/releases/tag/v0.0.7',
    notes: '',
    platform: platform,
    asset: UpdateAsset(
      name: platform == UpdatePlatform.androidArm64
          ? 'Vela-0.0.7-android-arm64.apk'
          : 'Vela-0.0.7-windows-x64.zip',
      url: platform == UpdatePlatform.androidArm64
          ? 'https://github.com/neodeng23/Vela/releases/download/v0.0.7/Vela-0.0.7-android-arm64.apk'
          : 'https://github.com/neodeng23/Vela/releases/download/v0.0.7/Vela-0.0.7-windows-x64.zip',
      size: apkBytes.length,
      sha256: sha,
      installedSize: apkBytes.length,
    ),
  );

  late List<MethodCall> calls;
  late bool canInstall;
  late Directory dataDir;
  late Directory cacheDir;

  setUp(() {
    calls = [];
    canInstall = true;
    dataDir = Directory.systemTemp.createTempSync('vela_apk_installer_data_');
    cacheDir = Directory.systemTemp.createTempSync('vela_apk_installer_cache_');
    // The installer reads the download from updatesDownloadsDirPath(), which
    // derives from toolDataDir(); point that at the temp data dir.
    useAndroidDataDir(dataDir.path);
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(const MethodChannel('vela/apk_install'), (
          call,
        ) async {
          calls.add(call);
          switch (call.method) {
            case 'canInstall':
              return canInstall;
            case 'openInstaller':
            case 'openPermissionSettings':
              return true;
          }
          return null;
        });
  });

  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(
          const MethodChannel('vela/apk_install'),
          null,
        );
    resetDataDirOverride();
    dataDir.deleteSync(recursive: true);
    cacheDir.deleteSync(recursive: true);
  });

  UpdateInstallHost host() => UpdateInstallHost(
    mode: 'connect',
    prepareForUpdate: () async => true,
    closeWindow: () async {},
    isSyncRunning: () async => false,
  );

  void putDownload(String name) {
    final f = File(p.join(updatesDownloadsDirPath(), name));
    f.createSync(recursive: true);
    f.writeAsStringSync(apkBytes);
  }

  String realSha() => sha256.convert(apkBytes.codeUnits).toString();

  test(
    'missing permission → UpdateInstallPermissionException; nothing copied, installer not opened',
    () async {
      canInstall = false;
      putDownload(mk().asset.name);
      final inst = AndroidApkInstaller(cacheDir: cacheDir.path);
      await expectLater(
        inst.install(manifest: mk(), host: host()),
        throwsA(isA<UpdateInstallPermissionException>()),
      );
      expect(calls.map((c) => c.method), ['canInstall']);
      expect(
        File(p.join(cacheDir.path, 'updates', mk().asset.name)).existsSync(),
        isFalse,
      );
      await inst.openInstallPermissionSettings();
      expect(calls.last.method, 'openPermissionSettings');
    },
  );

  test(
    'wrong platform manifest is refused before touching the channel',
    () async {
      final inst = AndroidApkInstaller(cacheDir: cacheDir.path);
      await expectLater(
        inst.install(
          manifest: mk(platform: UpdatePlatform.windowsX64),
          host: host(),
        ),
        throwsA(isA<UpdatePackageInvalidException>()),
      );
      expect(calls, isEmpty);
    },
  );

  test(
    'missing package → invalid (re-download), installer not opened',
    () async {
      final inst = AndroidApkInstaller(cacheDir: cacheDir.path);
      await expectLater(
        inst.install(manifest: mk(), host: host()),
        throwsA(isA<UpdatePackageInvalidException>()),
      );
      expect(calls.map((c) => c.method), ['canInstall']);
    },
  );

  test('hash mismatch → invalid, installer not opened', () async {
    putDownload(mk().asset.name);
    final inst = AndroidApkInstaller(cacheDir: cacheDir.path);
    await expectLater(
      inst.install(manifest: mk(), host: host()), // wrongSha
      throwsA(isA<UpdatePackageInvalidException>()),
    );
    expect(calls.map((c) => c.method), ['canInstall']);
  });

  test(
    'happy path: re-verify, copy into cache/updates, open installer with that path',
    () async {
      putDownload(mk().asset.name);
      final inst = AndroidApkInstaller(cacheDir: cacheDir.path);
      await inst.install(
        manifest: mk(sha: realSha()),
        host: host(),
      );
      expect(calls.map((c) => c.method), ['canInstall', 'openInstaller']);
      final shared = File(p.join(cacheDir.path, 'updates', mk().asset.name));
      expect(shared.existsSync(), isTrue);
      expect(shared.readAsStringSync(), apkBytes);
      expect((calls.last.arguments as Map)['path'], shared.path);
      expect(inst.installDescription, contains('系统安装器'));
    },
  );

  test('defaultUpdateInstaller picks by shell', () {
    resetShellPlatform();
    expect(defaultUpdateInstaller(), isA<WindowsUpdateInstaller>());
    useAndroidShell();
    expect(defaultUpdateInstaller(), isA<AndroidApkInstaller>());
    resetShellPlatform();
  });
}
