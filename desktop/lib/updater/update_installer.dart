import 'dart:io';
import 'dart:math';

import 'package:path/path.dart' as p;

import '../app_paths.dart';
import 'app_version.dart';
import 'update_files.dart';
import 'update_manifest.dart';
import 'update_mutex.dart';
import 'update_service.dart';

/// The downloaded zip is missing or no longer matches the manifest; the user
/// must download it again instead of retrying the install.
class UpdatePackageInvalidException extends UpdateException {
  UpdatePackageInvalidException(super.message);
}

/// Callbacks into the shell that owns sync state and window lifecycle.
class UpdateInstallHost {
  const UpdateInstallHost({
    required this.mode,
    required this.prepareForUpdate,
    required this.restoreAutoSync,
    required this.closeWindow,
    required this.isSyncRunning,
  });

  /// `standalone` or `connect`.
  final String mode;

  /// Suspends auto-sync and checks `syncStatus().running`; returns false when
  /// a sync is in progress (and restores auto-sync in that case).
  final Future<bool> Function() prepareForUpdate;

  /// Resumes auto-sync after a failed installation attempt.
  final Future<void> Function() restoreAutoSync;

  /// Requests the normal window close (which stops the bundled server).
  final Future<void> Function() closeWindow;

  /// Read-only sync check used before showing the confirmation dialog.
  final Future<bool> Function() isSyncRunning;
}

class UpdateInstaller {
  UpdateInstaller({String? appDir, String? dataDir})
    : appDir = appDir ?? toolDirectory(),
      dataDir = dataDir ?? toolDataDir();

  final String appDir;
  final String dataDir;

  String get pendingPath => updaterPendingPath(dataDir: dataDir);

  String get _downloadsDir => updatesDownloadsDirPath(dataDir: dataDir);

  String get _runDir => updatesRunDirPath(dataDir: dataDir);

  /// Runs the install sequence up to and including the window-close request.
  /// The helper then waits for this process to exit before touching files.
  Future<void> install({
    required UpdateManifest manifest,
    required AppVersion current,
    required UpdateInstallHost host,
    String? launchToken,
  }) async {
    if (host.mode != 'standalone' && host.mode != 'connect') {
      throw UpdateException('未知的运行模式：${host.mode}');
    }
    if (await File(pendingPath).exists()) {
      throw UpdateException('上次更新尚未完成，请先关闭/重启客户端或按 README 使用 --recover 处理');
    }
    if (helperMutexHeld(appDir)) {
      throw UpdateException('正在更新，请稍候');
    }

    final helperSource = File(p.join(appDir, 'vela-updater.exe'));
    if (!await helperSource.exists()) {
      throw UpdateException('未找到 vela-updater.exe，无法安装更新');
    }

    final zipPath = p.join(_downloadsDir, manifest.asset.name);
    final zipFile = File(zipPath);
    if (!await zipFile.exists()) {
      throw UpdatePackageInvalidException('更新包不存在，请重新下载');
    }
    if (await zipFile.length() != manifest.asset.size) {
      throw UpdatePackageInvalidException('更新包大小与清单不一致，请重新下载');
    }

    var helperStarted = false;
    try {
      final ready = await host.prepareForUpdate();
      if (!ready) {
        throw UpdateException('正在同步，完成后再更新');
      }

      await _copyHelper(helperSource);
      final token = launchToken ?? _randomToken();
      final pending = buildPendingPayload(
        appDir: appDir,
        mode: host.mode,
        current: current,
        manifest: manifest,
        zipPath: zipPath,
        token: token,
        parentPid: pid,
      );
      await writeJsonAtomic(pendingPath, pending);

      final helperPath = p.join(_runDir, 'vela-updater.exe');
      await Process.start(helperPath, [
        '--plan',
        pendingPath,
      ], workingDirectory: appDir);
      helperStarted = true;

      await host.closeWindow();
    } catch (e) {
      if (!helperStarted) {
        await deleteIfExists(pendingPath);
      }
      // If the helper was started but the window could not be closed, the
      // helper will time out (60s) and clean pending itself; resume auto-sync
      // so the still-running client keeps working normally.
      try {
        await host.restoreAutoSync();
      } catch (_) {}
      if (e is UpdateException) rethrow;
      throw UpdateException('启动更新失败：$e');
    }
  }

  Future<void> _copyHelper(File source) async {
    await Directory(_runDir).create(recursive: true);
    final target = File(p.join(_runDir, 'vela-updater.exe'));
    final tmp = File(
      p.join(
        _runDir,
        'vela-updater.$pid.${DateTime.now().microsecondsSinceEpoch}.tmp.exe',
      ),
    );
    try {
      await tmp.delete().catchError((_) => tmp);
      await source.copy(tmp.path);
      try {
        await tmp.rename(target.path);
      } catch (e) {
        // MoveFileEx replaces an existing target on Windows, but if a
        // filesystem/filter rejects the replace form, retry after deleting the
        // old copy. A locked target still fails and is reported clearly.
        if (await target.exists()) {
          try {
            await target.delete();
          } catch (_) {
            throw UpdateException('更新器被占用，请重启后再试');
          }
          await tmp.rename(target.path);
        } else {
          rethrow;
        }
      }
    } catch (e) {
      try {
        if (await tmp.exists()) await tmp.delete();
      } catch (_) {}
      if (e is UpdateException) rethrow;
      throw UpdateException('复制更新器失败（可能被占用）：$e');
    }
  }

  String _randomToken() {
    final rng = Random.secure();
    final bytes = List<int>.generate(16, (_) => rng.nextInt(256));
    return bytes.map((b) => b.toRadixString(16).padLeft(2, '0')).join();
  }
}

/// Exposed for tests that want to inspect the pending payload without starting
/// a real helper.
Map<String, dynamic> buildPendingPayload({
  required String appDir,
  required String mode,
  required AppVersion current,
  required UpdateManifest manifest,
  required String zipPath,
  required String token,
  required int parentPid,
  DateTime? createdAt,
}) {
  return {
    'schema_version': 1,
    'app_dir': p.normalize(p.absolute(appDir)),
    'mode': mode,
    'from_version': current.version,
    'from_build': current.build,
    'to_version': manifest.versionText,
    'to_build': manifest.build,
    'zip_path': p.normalize(p.absolute(zipPath)),
    'zip_size': manifest.asset.size,
    'zip_sha256': manifest.asset.sha256,
    'installed_size': manifest.asset.installedSize,
    'launch_token': token,
    'parent_pid': parentPid,
    'created_at': (createdAt ?? DateTime.now().toUtc())
        .toUtc()
        .toIso8601String(),
  };
}
