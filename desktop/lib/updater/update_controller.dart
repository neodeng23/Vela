import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';

import '../app_paths.dart';
import 'app_version.dart';
import 'update_handshake.dart';
import 'update_installer.dart';
import 'update_installer_base.dart';
import 'update_manifest.dart';
import 'update_mutex.dart';
import 'update_service.dart';

enum UpdatePhase {
  idle,
  checking,
  upToDate,
  available,
  downloading,
  downloaded,
  starting,
}

class UpdateStartupNotice {
  const UpdateStartupNotice({
    required this.title,
    required this.message,
    this.useDialog = true,
  });

  final String title;
  final String message;
  final bool useDialog;
}

/// Owns the update state machine for one app session. Created and disposed by
/// `_ShellPageState`; the settings section only listens to it.
class UpdateController extends ChangeNotifier {
  UpdateController({
    UpdateService? service,
    UpdateHandshake? handshake,
    UpdateInstallerBase? installer,
    Future<AppVersion> Function()? versionLoader,
    UpdateLaunch? launch,
    String? appDir,
  }) : _appDir = appDir ?? toolDirectory(),
       _launch = launch ?? UpdateLaunch.fromEnvironment(),
       _versionLoader = versionLoader ?? currentAppVersion,
       _service = service ?? UpdateService(),
       _handshake = handshake ?? UpdateHandshake(),
       _installer = installer ?? defaultUpdateInstaller(appDir: appDir);

  final String _appDir;
  final UpdateLaunch _launch;
  final Future<AppVersion> Function() _versionLoader;
  final UpdateService _service;
  final UpdateHandshake _handshake;
  final UpdateInstallerBase _installer;

  UpdatePhase _phase = UpdatePhase.idle;
  AppVersion? _currentVersion;
  String? _versionError;
  Future<AppVersion>? _versionFuture;
  UpdateManifest? _manifest;
  UpdateResult? _lastResult;
  String? _error;
  String? _startupWarning;
  String? _downloadedPath;
  DownloadCancelToken? _cancelToken;
  bool _starting = false;
  bool _processingStartup = false;
  bool _disposed = false;
  double _progress = 0;
  int _downloadedBytes = 0;
  int _totalBytes = 0;

  UpdatePhase get phase => _phase;

  AppVersion? get currentVersion => _currentVersion;

  String? get versionError => _versionError;

  UpdateManifest? get manifest => _manifest;

  UpdateResult? get lastResult => _lastResult;

  String? get error => _error;

  String? get startupWarning => _startupWarning;

  String? get downloadedPath => _downloadedPath;

  double get progress => _progress;

  int get downloadedBytes => _downloadedBytes;

  int get totalBytes => _totalBytes;

  bool get isStarting => _starting || _phase == UpdatePhase.starting;

  bool get isDownloading => _phase == UpdatePhase.downloading;

  bool get isChecking => _phase == UpdatePhase.checking;

  bool get isDownloaded => _phase == UpdatePhase.downloaded;

  UpdateLaunch get launch => _launch;

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  Future<void> initialize() async {
    try {
      await ensureVersion();
    } catch (_) {
      // versionError is set by _loadVersion; the update section displays it.
    }
  }

  /// Resolves the running app version once; shared with the ready handshake.
  Future<AppVersion> ensureVersion() {
    final existing = _currentVersion;
    if (existing != null) return Future.value(existing);
    final pending = _versionFuture;
    if (pending != null) return pending;
    final future = _loadVersion();
    _versionFuture = future;
    return future;
  }

  Future<AppVersion> _loadVersion() async {
    try {
      final version = await _versionLoader();
      _currentVersion = version;
      _versionError = null;
      _notify();
      return version;
    } catch (e) {
      _versionError = '读取当前版本失败：$e';
      _versionFuture = null;
      _notify();
      rethrow;
    }
  }

  /// Called by `_start()` after the bundled server is ready, the API answers
  /// and the library scope is loaded. Only a helper-launched new build writes
  /// ready; a rollback launch must never impersonate the new build.
  Future<void> writeReadyForLaunch() async {
    if (!_launch.isNewVersion) return;
    final version = await ensureVersion();
    await _handshake.writeReady(
      token: _launch.token!,
      version: version.version,
      build: version.build,
      processId: pid,
      at: DateTime.now().toUtc(),
    );
  }

  /// Called from the `_start()` catch; never throws.
  Future<void> writeStartupFailedForLaunch(String message) async {
    if (!_launch.isNewVersion) return;
    try {
      await _handshake.writeStartupFailed(
        token: _launch.token!,
        message: message,
        at: DateTime.now().toUtc(),
      );
    } catch (_) {
      // The helper will time out and roll back if it never sees the file.
    }
  }

  Future<void> checkForUpdates() async {
    if (isChecking || isDownloading || isStarting) return;
    _error = null;
    final wasDownloaded = _phase == UpdatePhase.downloaded;
    final previous = _manifest;
    _phase = UpdatePhase.checking;
    _notify();
    try {
      final current = await ensureVersion();
      final result = await _service.checkForUpdate(current);
      if (result.isAvailable && result.manifest != null) {
        final next = result.manifest!;
        _manifest = next;
        final sameDownloaded =
            wasDownloaded &&
            previous?.versionText == next.versionText &&
            _downloadedPath != null;
        _phase = sameDownloaded
            ? UpdatePhase.downloaded
            : UpdatePhase.available;
      } else {
        _manifest = null;
        _downloadedPath = null;
        _installerOpened = false;
        _noPlatformPackage =
            result.status == UpdateCheckStatus.noPackageForPlatform
            ? (result.note ?? '本平台暂无更新包')
            : null;
        _phase = UpdatePhase.upToDate;
      }
    } on UpdateException catch (e) {
      _phase = UpdatePhase.idle;
      _error = e.message;
    } catch (e) {
      _phase = UpdatePhase.idle;
      _error = '检查更新失败：$e';
    } finally {
      _notify();
    }
  }

  Future<void> downloadUpdate() async {
    if (isDownloading || isStarting) return;
    final manifest = _manifest;
    if (manifest == null) {
      _error = '请先检查更新';
      _notify();
      return;
    }
    final token = DownloadCancelToken();
    _cancelToken = token;
    _error = null;
    _downloadedPath = null;
    _installerOpened = false;
    _phase = UpdatePhase.downloading;
    _progress = 0;
    _downloadedBytes = 0;
    _totalBytes = manifest.asset.size;
    _notify();
    try {
      final file = await _service.download(
        manifest.asset,
        onProgress: _onDownloadProgress,
        cancelToken: token,
      );
      _downloadedPath = file.path;
      _downloadedBytes = manifest.asset.size;
      _totalBytes = manifest.asset.size;
      _progress = 1;
      _phase = UpdatePhase.downloaded;
    } on UpdateCancelledException {
      _phase = UpdatePhase.available;
      _error = '已取消下载，已保留已下载部分，可继续下载';
    } on UpdateException catch (e) {
      _phase = UpdatePhase.available;
      _error = e.message;
    } catch (e) {
      _phase = UpdatePhase.available;
      _error = '下载失败：$e';
    } finally {
      _cancelToken = null;
      _notify();
    }
  }

  void _onDownloadProgress(int received, int total) {
    _downloadedBytes = received;
    _totalBytes = total;
    final next = total > 0 ? received / total : 0.0;
    if (received == total || (next - _progress).abs() >= 0.01) {
      _progress = next;
      _notify();
    }
  }

  void cancelDownload() {
    _cancelToken?.cancel();
  }

  /// Starts the helper and requests window close. On success the process is
  /// about to exit; on failure the UI stays open with `error` set.
  Future<void> install(UpdateInstallHost host) async {
    if (_starting || isDownloading || isChecking) return;
    final manifest = _manifest;
    if (manifest == null || _phase != UpdatePhase.downloaded) {
      _error = '请先下载并校验更新包';
      _notify();
      return;
    }
    _starting = true;
    _error = null;
    _needsInstallPermission = false;
    _notify();
    try {
      await _installer.install(manifest: manifest, host: host);
      if (_installer.handsOffToSystem) {
        // Android: the system installer is now on screen; this process
        // keeps running. Stay in `downloaded` so backing out of the
        // system dialog leaves a tappable "open again" instead of a
        // spinner that nothing ever clears.
        _starting = false;
        _installerOpened = true;
        _notify();
        return;
      }
      _phase = UpdatePhase.starting;
      _notify();
    } on UpdatePackageInvalidException catch (e) {
      _starting = false;
      _phase = UpdatePhase.available;
      _downloadedPath = null;
      _error = e.message;
      _notify();
    } on UpdateInstallPermissionException catch (e) {
      _starting = false;
      _phase = UpdatePhase.downloaded;
      _error = e.message;
      _needsInstallPermission = true;
      _notify();
    } on UpdateException catch (e) {
      _starting = false;
      _phase = UpdatePhase.downloaded;
      _error = e.message;
      _needsInstallPermission = false;
      _notify();
    } catch (e) {
      _starting = false;
      _phase = UpdatePhase.downloaded;
      _error = '启动更新失败：$e';
      _needsInstallPermission = false;
      _notify();
    }
  }

  /// True after an install attempt failed only because Android's "install
  /// unknown apps" permission is missing; the UI offers to open settings.
  bool get needsInstallPermission => _needsInstallPermission;
  bool _needsInstallPermission = false;

  /// Set when the latest manifest is valid but ships nothing for this
  /// platform; shown as a plain note, not an error.
  String? get noPlatformPackage => _noPlatformPackage;
  String? _noPlatformPackage;

  /// True once the package was handed to the system installer (Android);
  /// the UI says so and offers to open it again. Cleared by a new download
  /// or a successful check that finds nothing newer.
  bool get installerOpened => _installerOpened;
  bool _installerOpened = false;

  /// Opens the system page for "install unknown apps" (Android). No-op
  /// elsewhere.
  Future<void> openInstallPermissionSettings() async {
    final inst = _installer;
    if (inst is AndroidApkInstaller) {
      await inst.openInstallPermissionSettings();
    }
  }

  /// Human-facing description of what the install step does on this
  /// platform (helper swap on Windows, system installer on Android).
  String get installDescription => _installer.installDescription;

  /// Called when `_CloseGuard` failed to stop the server / close the window
  /// after the helper had already been started.
  void notifyCloseFailed(Object error) {
    if (!_starting && _phase != UpdatePhase.starting) return;
    _starting = false;
    _phase = UpdatePhase.downloaded;
    _error = '关闭窗口失败：$error；更新器会在约 60 秒内取消本次更新，请稍后重试';
    _notify();
  }

  /// Reads the last helper result, waits briefly for the helper to finish
  /// writing it after a new build reports ready, acknowledges a terminal
  /// result once, and returns a notice to show in the UI.
  Future<UpdateStartupNotice?> processStartup() async {
    if (_disposed || _processingStartup) return null;
    _processingStartup = true;
    try {
      return await _processStartup();
    } finally {
      _processingStartup = false;
    }
  }

  Future<UpdateStartupNotice?> _processStartup() async {
    final first = await _handshake.readResult();
    final pending = await _handshake.pendingExists();

    if (first != null && first.status.isTerminal) {
      return _finishTerminal(first);
    }

    final waitingForHelper =
        first?.status == UpdateResultStatus.starting ||
        (pending && helperMutexHeld(_appDir));
    if (waitingForHelper) {
      for (var i = 0; i < 60; i++) {
        if (_disposed) return null;
        await Future<void>.delayed(const Duration(milliseconds: 500));
        final r = await _handshake.readResult();
        if (r != null && r.status.isTerminal) {
          return _finishTerminal(r);
        }
        if (!helperMutexHeld(_appDir)) {
          break;
        }
      }
      if (helperMutexHeld(_appDir)) {
        return const UpdateStartupNotice(
          title: '正在完成更新',
          message: '更新器正在确认新版本启动，请稍候。',
          useDialog: false,
        );
      }
      return const UpdateStartupNotice(
        title: '更新结果未确认',
        message:
            '新版本已启动，但更新器未在预期时间内写入结果；请检查新版本运行状态，必要时查看 updater.log 或按 README 处理。',
      );
    }

    if (pending) {
      _startupWarning =
          '上次更新未完成：检测到 pending.json，但没有终态 result 且更新器未在运行。当前版本可能不是预期版本；请查看 vela-data\\updates\\updater.log，必要时按 README 使用 --recover。';
      _notify();
      return const UpdateStartupNotice(
        title: '上次更新未完成',
        message:
            '检测到未完成的更新事务，当前版本可能不是预期版本。请查看 vela-data\\updates\\updater.log，必要时按 README 使用 --recover。',
      );
    }

    if (first != null) {
      _lastResult = first;
      _notify();
    }
    return null;
  }

  Future<UpdateStartupNotice?> _finishTerminal(UpdateResult result) async {
    await _clearStalePending(result);
    _startupWarning = null;
    _lastResult = result;
    _notify();
    if (result.acknowledged) return null;
    await _handshake.acknowledge(result);
    final latest = await _handshake.readResult();
    if (latest != null) {
      _lastResult = latest;
      _notify();
    }
    return _noticeFor(result);
  }

  /// Deletes pending.json left behind by the helper that produced [result].
  /// A pending created after the result finished belongs to a newer update
  /// (old result lingering before the new helper starts) and must be kept.
  /// Missing timestamps are treated conservatively: keep pending.
  Future<void> _clearStalePending(UpdateResult result) async {
    if (!await _handshake.pendingExists()) return;
    final pendingAt = await _handshake.readPendingCreatedAt();
    final resultAt = result.finishedAt ?? result.startedAt;
    if (pendingAt == null || resultAt == null) return;
    if (pendingAt.isAfter(resultAt)) return;
    await _handshake.deletePending();
  }

  UpdateStartupNotice _noticeFor(UpdateResult result) {
    final from = result.fromVersion.isEmpty ? '旧版本' : 'v${result.fromVersion}';
    final to = result.toVersion.isEmpty ? '新版本' : 'v${result.toVersion}';
    String withDetail(String base) {
      final msg = result.message.trim();
      final parts = <String>[base];
      if (msg.isNotEmpty) parts.add(msg);
      if (result.logPath.isNotEmpty) parts.add('日志：${result.logPath}');
      return parts.join('\n\n');
    }

    switch (result.status) {
      case UpdateResultStatus.ok:
        return UpdateStartupNotice(
          title: '更新完成',
          message: withDetail('已更新到 $to。'),
        );
      case UpdateResultStatus.rolledBack:
        return UpdateStartupNotice(
          title: '新版本启动失败，已回滚',
          message: withDetail(
            '已回滚程序文件并重启 $from。数据库保留新版本写入的状态，不会自动恢复旧快照；请尽快升回新版本。',
          ),
        );
      case UpdateResultStatus.notApplied:
        return UpdateStartupNotice(
          title: '上次更新未执行',
          message: withDetail('更新器未应用本次更新，当前版本未变。'),
        );
      case UpdateResultStatus.timeout:
        return UpdateStartupNotice(
          title: '新版本已启动但未确认',
          message: withDetail(
            '新版本已启动，但更新器未在 360 秒内收到就绪信号，因此没有回滚。请检查新版本是否正常运行；需要回退可按 README 使用 --rollback。',
          ),
        );
      case UpdateResultStatus.failed:
        return UpdateStartupNotice(
          title: '更新失败',
          message: withDetail(
            '更新回滚失败或状态未知。请按 README 手动恢复，backup 与日志已保留，不要继续运行半状态。',
          ),
        );
      case UpdateResultStatus.starting:
        return UpdateStartupNotice(
          title: '更新进行中',
          message: withDetail('更新器正在确认新版本启动，请稍候。'),
        );
    }
  }

  @override
  void dispose() {
    _disposed = true;
    _cancelToken?.cancel();
    _service.close();
    super.dispose();
  }
}
