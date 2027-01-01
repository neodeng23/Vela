import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';
import 'package:vela_desktop/shell_platform.dart' show isAndroidShell;

import '../app_paths.dart';
import 'app_version.dart';
import 'update_installer.dart';
import 'update_manifest.dart';
import 'update_service.dart';

/// The user has not granted "install unknown apps" for this app
/// (Android 8+). The UI offers to open the system settings page.
class UpdateInstallPermissionException extends UpdateException {
  UpdateInstallPermissionException(super.message);
}

/// Installs a verified update package on the running platform.
///
/// Windows: the helper (`UpdateInstaller`) swaps files after this process
/// exits; it needs the shell's [UpdateInstallHost] for the sync check and
/// the window close. Android: the system package installer takes the APK
/// and restarts the app after a same-signature update; the host's close
/// callback is not used (the OS kills the process). The controller only
/// knows this interface; which implementation it gets is decided at
/// construction from the shell (see [defaultUpdateInstaller]).
abstract class UpdateInstallerBase {
  /// Verifies the downloaded package once more against [manifest] and
  /// hands it to the platform. Must throw [UpdateException] (or
  /// [UpdatePackageInvalidException]) on failure; on success the process
  /// is about to be replaced or restarted.
  Future<void> install({
    required UpdateManifest manifest,
    required UpdateInstallHost host,
  });

  /// Human-facing description of what "install" does here, for the
  /// confirmation dialog.
  String get installDescription;

  /// True when handing the package to the system is all this process does
  /// (Android: the system installer replaces the APK and restarts us).
  /// The controller then stays in `downloaded` after a successful hand-off
  /// instead of `starting`, so a user who backs out of the system dialog
  /// is not stuck on a spinner — they can tap install again.
  bool get handsOffToSystem => false;
}

UpdateInstallerBase defaultUpdateInstaller({String? appDir, String? dataDir}) =>
    isAndroidShell
    ? AndroidApkInstaller()
    : WindowsUpdateInstaller(appDir: appDir, dataDir: dataDir);

/// Windows: `vela-updater.exe` replaces the program directory after this
/// process exits. Same code as before, behind the common interface.
class WindowsUpdateInstaller implements UpdateInstallerBase {
  WindowsUpdateInstaller({String? appDir, String? dataDir})
    : _inner = UpdateInstaller(appDir: appDir, dataDir: dataDir);

  final UpdateInstaller _inner;

  @override
  bool get handsOffToSystem => false;

  @override
  String get installDescription => '退出 Vela 并由更新器替换程序文件';

  @override
  Future<void> install({
    required UpdateManifest manifest,
    required UpdateInstallHost host,
  }) async {
    final current = await currentAppVersion();
    await _inner.install(manifest: manifest, current: current, host: host);
  }
}

/// Android: the APK was downloaded and SHA-256 verified by
/// `UpdateService`; it is copied into `cache/updates/` (the only tree
/// `file_paths.xml` exposes) and handed to the system installer through a
/// FileProvider. Same signature → the user taps "update" → the system
/// replaces the package and restarts the app.
class AndroidApkInstaller implements UpdateInstallerBase {
  AndroidApkInstaller({MethodChannel? channel, String? cacheDir})
    : _channel = channel ?? const MethodChannel('vela/apk_install'),
      _cacheDir = cacheDir;

  final MethodChannel _channel;
  // Test seam; null = resolve from path_provider.
  final String? _cacheDir;

  static const _methodCanInstall = 'canInstall';
  static const _methodOpen = 'openInstaller';

  @override
  String get installDescription => '交给系统安装器覆盖安装（同签名，配置和进度保留）';

  @override
  bool get handsOffToSystem => true;

  /// Whether the user has allowed "install unknown apps" for this app.
  /// Android 8+; always true before.
  Future<bool> canInstall() async {
    try {
      return await _channel.invokeMethod<bool>(_methodCanInstall) ?? false;
    } on MissingPluginException {
      return false;
    }
  }

  /// Android settings page for the "install unknown apps" permission.
  /// The installer flow sends the user here once if needed.
  Future<void> openInstallPermissionSettings() async {
    try {
      await _channel.invokeMethod<void>('openPermissionSettings');
    } on MissingPluginException {
      // Not running on Android; nothing to open.
    }
  }

  @override
  Future<void> install({
    required UpdateManifest manifest,
    required UpdateInstallHost host,
  }) async {
    if (manifest.platform != UpdatePlatform.androidArm64) {
      throw UpdatePackageInvalidException('更新包不是 Android APK');
    }
    if (!await canInstall()) {
      throw UpdateInstallPermissionException('请先允许 Vela「安装未知应用」');
    }
    final src = File(p.join(updatesDownloadsDirPath(), manifest.asset.name));
    if (!await src.exists()) {
      throw UpdatePackageInvalidException('更新包不存在，请重新下载');
    }
    // Re-verify: the download was checked, but the file sat on disk since.
    final digest = await sha256File(src);
    if (digest != manifest.asset.sha256) {
      throw UpdatePackageInvalidException('更新包校验失败，请重新下载');
    }
    // getApplicationCacheDirectory == context.getCacheDir() on Android,
    // which is exactly what <cache-path> in file_paths.xml exposes.
    final cache = _cacheDir ?? (await getApplicationCacheDirectory()).path;
    final shareDir = Directory(p.join(cache, 'updates'));
    await shareDir.create(recursive: true);
    final dst = File(p.join(shareDir.path, manifest.asset.name));
    await src.copy(dst.path);
    try {
      await _channel.invokeMethod<void>(_methodOpen, {'path': dst.path});
    } on PlatformException catch (e) {
      throw UpdateException('系统安装器启动失败：${e.message}');
    } on MissingPluginException {
      throw UpdateException('当前设备不支持应用内安装');
    }
  }
}
