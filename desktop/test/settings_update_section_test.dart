import 'dart:async';
import 'dart:convert';
import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:vela_desktop/pages/settings_update_section.dart';
import 'package:vela_desktop/updater/app_version.dart';
import 'package:vela_desktop/updater/update_controller.dart';
import 'package:vela_desktop/updater/update_handshake.dart';
import 'package:vela_desktop/updater/update_installer.dart';
import 'package:vela_desktop/shell_platform.dart';
import 'package:vela_desktop/updater/update_installer_base.dart';
import 'package:vela_desktop/updater/update_manifest.dart';
import 'package:vela_desktop/updater/update_service.dart';

const String _repo = 'https://github.com/neodeng23/Vela';

UpdateManifest _manifest({
  String version = '0.0.3',
  int build = 3,
  String notes = '修复了若干问题\n优化了播放体验',
}) {
  final parts = version.split('.').map(int.parse).toList();
  return UpdateManifest(
    schemaVersion: 1,
    version: AppVersion(parts[0], parts[1], parts[2]),
    build: build,
    tag: 'v$version',
    builtAt: DateTime.utc(2026, 12, 27, 8, 30),
    releaseUrl: '$_repo/releases/tag/v$version',
    notes: notes,
    platform: UpdatePlatform.windowsX64,
    asset: UpdateAsset(
      name: 'Vela-$version-windows-x64.zip',
      url: '$_repo/releases/download/v$version/Vela-$version-windows-x64.zip',
      size: 100,
      sha256: 'b' * 64,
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

class FakeInstaller implements UpdateInstallerBase {
  int installCalls = 0;
  UpdateManifest? lastManifest;
  UpdateInstallHost? lastHost;
  Object? error;

  /// Set to mimic the Android installer: a successful install only hands
  /// the package to the system and this process keeps running.
  bool handsOff = false;

  @override
  bool get handsOffToSystem => handsOff;

  @override
  String get installDescription => 'fake install';

  @override
  Future<void> install({
    required UpdateManifest manifest,
    required UpdateInstallHost host,
  }) async {
    installCalls++;
    lastManifest = manifest;
    lastHost = host;
    if (error != null) throw error!;
  }
}

class FakeHost {
  bool syncRunning = false;
  int prepareCalls = 0;
  int closeCalls = 0;
  int isSyncCalls = 0;

  UpdateInstallHost get host => UpdateInstallHost(
    mode: 'standalone',
    prepareForUpdate: () async {
      prepareCalls++;
      return true;
    },
    closeWindow: () async {
      closeCalls++;
    },
    isSyncRunning: () async {
      isSyncCalls++;
      return syncRunning;
    },
  );
}

class Harness {
  Harness({
    required this.tmp,
    required this.controller,
    required this.service,
    required this.installer,
    required this.host,
    required this.opened,
    required this.handshake,
  });

  final Directory tmp;
  final UpdateController controller;
  final FakeUpdateService service;
  final FakeInstaller installer;
  final FakeHost host;
  final List<String> opened;
  final UpdateHandshake handshake;

  File get resultFile => File(handshake.resultPath);
  File get pendingFile => File(handshake.pendingPath);
}

Future<Harness> _pumpSection(
  WidgetTester tester, {
  Future<AppVersion> Function()? versionLoader,
  bool initialize = true,
}) async {
  final tmp = Directory.systemTemp.createTempSync('vela_settings_update_test_');
  addTearDown(() {
    try {
      tmp.deleteSync(recursive: true);
    } catch (_) {}
  });
  final service = FakeUpdateService();
  final appDir = p.join(tmp.path, 'app');
  final installer = FakeInstaller();
  final host = FakeHost();
  final opened = <String>[];
  final handshake = UpdateHandshake(dataDir: tmp.path);
  final controller = UpdateController(
    service: service,
    handshake: handshake,
    installer: installer,
    versionLoader:
        versionLoader ?? () async => const AppVersion(0, 0, 2, build: 2),
    launch: const UpdateLaunch.manual(),
    appDir: appDir,
  );
  addTearDown(controller.dispose);

  await tester.pumpWidget(
    MaterialApp(
      home: Scaffold(
        body: SingleChildScrollView(
          child: SettingsUpdateSection(
            controller: controller,
            host: host.host,
            openExternal: (url) async {
              opened.add(url);
            },
          ),
        ),
      ),
    ),
  );
  if (initialize) {
    await controller.initialize();
    await tester.pump();
  }
  return Harness(
    tmp: tmp,
    controller: controller,
    service: service,
    installer: installer,
    host: host,
    opened: opened,
    handshake: handshake,
  );
}

/// Drives the controller to [UpdatePhase.downloaded] without touching the UI.
Future<void> _driveToDownloaded(WidgetTester tester, Harness h) async {
  h.service.checkResult = UpdateCheckResult(
    status: UpdateCheckStatus.available,
    current: const AppVersion(0, 0, 2, build: 2),
    manifest: _manifest(),
  );
  h.service.onDownload = (asset, {onProgress, cancelToken}) async {
    onProgress?.call(asset.size, asset.size);
    return File(p.join(h.tmp.path, asset.name));
  };
  await h.controller.checkForUpdates();
  await h.controller.downloadUpdate();
  await tester.pump();
}

void main() {
  group('SettingsUpdateSection 初始渲染与检查', () {
    testWidgets('初始只展示版本/检查按钮/说明，不自动发请求；发布页默认打开仓库 Releases', (tester) async {
      final h = await _pumpSection(tester);

      expect(h.service.checkCalls, 0);
      expect(h.service.downloadCalls, 0);
      expect(find.text('当前版本'), findsOneWidget);
      expect(find.text('v0.0.2 (build 2)'), findsOneWidget);
      expect(find.text('检查更新'), findsOneWidget);
      expect(find.textContaining('仅在手动点击「检查更新」时访问 GitHub'), findsOneWidget);
      expect(find.textContaining('v0.0.2 只'), findsNothing);
      expect(find.text('下载更新'), findsNothing);
      expect(find.text('已是最新版本。'), findsNothing);
      expect(h.opened, isEmpty);

      await tester.tap(find.text('打开发布页'));
      await tester.pump();
      expect(h.opened, [kReleasePageUrl]);
    });

    testWidgets('检查中：按钮变为“检查中…”并禁用，显示“正在检查更新…”，完成后进入 available', (
      tester,
    ) async {
      final h = await _pumpSection(tester);
      final gate = Completer<UpdateCheckResult>();
      h.service.onCheck = (current) => gate.future;

      await tester.tap(find.text('检查更新'));
      await tester.pump();

      expect(h.service.checkCalls, 1);
      expect(h.controller.isChecking, isTrue);
      expect(find.text('检查中…'), findsOneWidget);
      expect(find.text('正在检查更新…'), findsOneWidget);
      // 忙碌时检查按钮禁用，重复点击不会再次请求。
      final button = tester.widget<OutlinedButton>(
        find.widgetWithText(OutlinedButton, '检查中…'),
      );
      expect(button.onPressed, isNull);
      await tester.tap(find.text('检查中…'), warnIfMissed: false);
      await tester.pump();
      expect(h.service.checkCalls, 1);

      gate.complete(
        UpdateCheckResult(
          status: UpdateCheckStatus.available,
          current: const AppVersion(0, 0, 2, build: 2),
          manifest: _manifest(),
        ),
      );
      await tester.pumpAndSettle();

      expect(h.controller.isChecking, isFalse);
      expect(find.text('检查更新'), findsOneWidget);
      expect(find.text('正在检查更新…'), findsNothing);
      expect(find.text('发现新版本 v0.0.3 (build 3)'), findsOneWidget);
    });

    testWidgets('本平台暂无更新包：muted 提示而非红字错误', (tester) async {
      final h = await _pumpSection(tester);
      h.service.checkResult = const UpdateCheckResult(
        status: UpdateCheckStatus.noPackageForPlatform,
        current: AppVersion(0, 0, 2, build: 2),
        note: '本平台（android-arm64）暂无更新包',
      );

      await tester.tap(find.text('检查更新'));
      await tester.pumpAndSettle();

      expect(h.controller.phase, UpdatePhase.upToDate);
      expect(h.controller.error, isNull);
      expect(h.controller.noPlatformPackage, '本平台（android-arm64）暂无更新包');
      expect(find.text('本平台（android-arm64）暂无更新包'), findsOneWidget);
      expect(find.text('已是最新版本。'), findsNothing);
      expect(find.text('下载更新'), findsNothing);
    });

    testWidgets('已是最新版本：展示“已是最新版本。”且不出现下载按钮', (tester) async {
      final h = await _pumpSection(tester);
      h.service.checkResult = const UpdateCheckResult(
        status: UpdateCheckStatus.upToDate,
        current: AppVersion(0, 0, 2, build: 2),
      );

      await tester.tap(find.text('检查更新'));
      await tester.pumpAndSettle();

      expect(h.service.checkCalls, 1);
      expect(h.controller.phase, UpdatePhase.upToDate);
      expect(find.text('已是最新版本。'), findsOneWidget);
      expect(find.text('下载更新'), findsNothing);
      expect(find.textContaining('发现新版本'), findsNothing);
      expect(find.textContaining('仅在手动点击'), findsNothing);
    });

    testWidgets('发现新版本：展示版本号、打包时间、更新说明、下载按钮，发布页打开 manifest.releaseUrl', (
      tester,
    ) async {
      final h = await _pumpSection(tester);
      final manifest = _manifest();
      h.service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: manifest,
      );

      await tester.tap(find.text('检查更新'));
      await tester.pumpAndSettle();

      expect(find.text('发现新版本 v0.0.3 (build 3)'), findsOneWidget);
      expect(find.text('打包时间：${manifest.builtAtLocalText}'), findsOneWidget);
      // notes 去掉首尾空白后展示。
      expect(find.text('修复了若干问题\n优化了播放体验'), findsOneWidget);
      expect(find.text('下载更新'), findsOneWidget);
      expect(find.text('重试下载'), findsNothing);
      expect(find.text('立即更新并重启'), findsNothing);

      await tester.tap(find.text('打开发布页'));
      await tester.pump();
      expect(h.opened, [manifest.releaseUrl]);
    });

    testWidgets('notes 为空或仅空白时不渲染说明区', (tester) async {
      final h = await _pumpSection(tester);
      h.service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(notes: '   '),
      );

      await tester.tap(find.text('检查更新'));
      await tester.pumpAndSettle();

      expect(find.text('发现新版本 v0.0.3 (build 3)'), findsOneWidget);
      expect(find.text('下载更新'), findsOneWidget);
      // 头部当前版本用普通 Text（可选中/复制由 SelectionArea 统一提供）；notes 为空时说明区不渲染。
      expect(find.text('v0.0.2 (build 2)'), findsOneWidget);
      expect(find.text('   '), findsNothing);
    });

    testWidgets('检查失败：展示错误文案，按钮恢复可点击', (tester) async {
      final h = await _pumpSection(tester);
      h.service.checkError = UpdateException('检查更新失败：HTTP 500');

      await tester.tap(find.text('检查更新'));
      await tester.pumpAndSettle();

      expect(find.text('检查更新失败：HTTP 500'), findsOneWidget);
      expect(find.text('检查更新'), findsOneWidget);
      expect(find.text('下载更新'), findsNothing);
      final button = tester.widget<OutlinedButton>(
        find.widgetWithText(OutlinedButton, '检查更新'),
      );
      expect(button.onPressed, isNotNull);
    });

    testWidgets('读取当前版本失败：头部显示“读取失败”并展示 versionError，checkForUpdate 不会被调用', (
      tester,
    ) async {
      final h = await _pumpSection(
        tester,
        versionLoader: () async => throw StateError('version resource missing'),
      );

      expect(h.controller.currentVersion, isNull);
      expect(find.text('读取失败'), findsOneWidget);
      expect(find.textContaining('读取当前版本失败'), findsOneWidget);
      expect(find.textContaining('version resource missing'), findsOneWidget);
      expect(find.text('检查更新'), findsOneWidget);
      expect(h.service.checkCalls, 0);
      expect(h.opened, isEmpty);
    });
  });

  group('SettingsUpdateSection 下载', () {
    testWidgets('下载中展示进度与取消按钮；取消后提示已保留部分并可重试下载', (tester) async {
      final h = await _pumpSection(tester);
      h.service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(),
      );
      await tester.tap(find.text('检查更新'));
      await tester.pumpAndSettle();

      final gate = Completer<void>();
      DownloadCancelToken? captured;
      h.service.onDownload = (asset, {onProgress, cancelToken}) async {
        captured = cancelToken;
        onProgress?.call(50, asset.size);
        await gate.future;
        if (cancelToken?.isCancelled ?? false) {
          throw UpdateCancelledException();
        }
        return File(p.join(h.tmp.path, asset.name));
      };

      await tester.tap(find.text('下载更新'));
      await tester.pump();

      expect(h.service.downloadCalls, 1);
      expect(h.controller.isDownloading, isTrue);
      expect(find.text('已下载 50 B / 100 B（50%）'), findsOneWidget);
      expect(find.widgetWithText(OutlinedButton, '取消下载'), findsOneWidget);
      expect(find.byType(LinearProgressIndicator), findsOneWidget);
      expect(find.text('下载更新'), findsNothing);

      await tester.tap(find.text('取消下载'));
      await tester.pump();
      expect(captured, isNotNull);
      expect(captured!.isCancelled, isTrue);
      gate.complete();
      await tester.pumpAndSettle();

      expect(h.controller.isDownloading, isFalse);
      expect(h.controller.phase, UpdatePhase.available);
      expect(find.text('已取消下载，已保留已下载部分，可继续下载'), findsOneWidget);
      expect(find.text('取消下载'), findsNothing);
      expect(find.text('重试下载'), findsOneWidget);
      expect(find.text('发现新版本 v0.0.3 (build 3)'), findsOneWidget);
    });

    testWidgets('下载完成：展示“已下载并校验完成”与“立即更新并重启”，下载按钮消失', (tester) async {
      final h = await _pumpSection(tester);
      h.service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(),
      );
      await tester.tap(find.text('检查更新'));
      await tester.pumpAndSettle();

      final gate = Completer<File>();
      h.service.onDownload = (asset, {onProgress, cancelToken}) async {
        onProgress?.call(100, asset.size);
        return gate.future;
      };
      await tester.tap(find.text('下载更新'));
      await tester.pump();
      expect(find.text('已下载 100 B / 100 B（100%）'), findsOneWidget);

      gate.complete(File(p.join(h.tmp.path, 'Vela-0.0.3-windows-x64.zip')));
      await tester.pumpAndSettle();

      expect(h.controller.phase, UpdatePhase.downloaded);
      expect(find.text('新版本 v0.0.3 (build 3) 已下载并校验完成'), findsOneWidget);
      expect(find.text('已下载并校验完成，可以退出并替换程序文件。'), findsOneWidget);
      expect(find.widgetWithText(FilledButton, '立即更新并重启'), findsOneWidget);
      expect(find.widgetWithText(OutlinedButton, '重新下载'), findsOneWidget);
      expect(find.text('下载更新'), findsNothing);
      expect(find.text('取消下载'), findsNothing);
      expect(find.byType(LinearProgressIndicator), findsNothing);
      // 下载阶段错误区已清空。
      expect(find.textContaining('下载失败'), findsNothing);
    });

    testWidgets('已下载阶段点“重新下载”：重新进入下载并回到已下载', (tester) async {
      final h = await _pumpSection(tester);
      await _driveToDownloaded(tester, h);
      expect(h.service.downloadCalls, 1);
      expect(find.widgetWithText(OutlinedButton, '重新下载'), findsOneWidget);

      final gate = Completer<File>();
      h.service.onDownload = (asset, {onProgress, cancelToken}) async {
        onProgress?.call(20, asset.size);
        return gate.future;
      };

      await tester.tap(find.text('重新下载'));
      await tester.pump();

      expect(h.service.downloadCalls, 2);
      expect(h.controller.isDownloading, isTrue);
      expect(h.controller.error, isNull);
      expect(find.text('已下载 20 B / 100 B（20%）'), findsOneWidget);
      expect(find.text('重新下载'), findsNothing);
      expect(find.widgetWithText(OutlinedButton, '取消下载'), findsOneWidget);

      gate.complete(File(p.join(h.tmp.path, 'Vela-0.0.3-windows-x64.zip')));
      await tester.pumpAndSettle();

      expect(h.controller.phase, UpdatePhase.downloaded);
      expect(h.controller.error, isNull);
      expect(find.widgetWithText(FilledButton, '立即更新并重启'), findsOneWidget);
      expect(find.widgetWithText(OutlinedButton, '重新下载'), findsOneWidget);
    });

    testWidgets('下载失败：展示错误文案与“重试下载”按钮', (tester) async {
      final h = await _pumpSection(tester);
      h.service.checkResult = UpdateCheckResult(
        status: UpdateCheckStatus.available,
        current: const AppVersion(0, 0, 2, build: 2),
        manifest: _manifest(),
      );
      await tester.tap(find.text('检查更新'));
      await tester.pumpAndSettle();
      h.service.onDownload = (asset, {onProgress, cancelToken}) async {
        throw UpdateException('下载失败：HTTP 403');
      };

      await tester.tap(find.text('下载更新'));
      await tester.pumpAndSettle();

      expect(h.service.downloadCalls, 1);
      expect(find.text('下载失败：HTTP 403'), findsOneWidget);
      expect(find.text('重试下载'), findsOneWidget);
      expect(find.text('发现新版本 v0.0.3 (build 3)'), findsOneWidget);
      expect(find.text('立即更新并重启'), findsNothing);
    });
  });

  group('SettingsUpdateSection 安装确认', () {
    testWidgets('点击“立即更新并重启”弹出确认框；取消不启动安装器', (tester) async {
      final h = await _pumpSection(tester);
      await _driveToDownloaded(tester, h);
      expect(find.text('立即更新并重启'), findsOneWidget);

      await tester.tap(find.text('立即更新并重启'));
      await tester.pumpAndSettle();

      expect(find.byType(AlertDialog), findsOneWidget);
      expect(find.text('立即更新并重启？'), findsOneWidget);
      expect(find.textContaining('将退出 Vela 并重启到 v0.0.3。'), findsOneWidget);
      expect(find.textContaining('独立模式会停止本地服务'), findsOneWidget);
      expect(find.textContaining('同步进行中时不会允许更新。'), findsOneWidget);
      expect(
        find.textContaining('vela-data、ffmpeg.exe、ffprobe.exe 会保留。'),
        findsOneWidget,
      );
      expect(find.textContaining('保留旧程序备份（大小与当前安装相近）。'), findsOneWidget);
      expect(find.textContaining('约 200 MB'), findsNothing);
      expect(find.text('取消'), findsOneWidget);
      expect(find.widgetWithText(FilledButton, '立即更新'), findsOneWidget);
      expect(h.host.isSyncCalls, 1);

      await tester.tap(find.text('取消'));
      await tester.pumpAndSettle();

      expect(find.byType(AlertDialog), findsNothing);
      expect(h.installer.installCalls, 0);
      expect(h.host.prepareCalls, 0);
      expect(h.controller.phase, UpdatePhase.downloaded);
      expect(find.text('已下载并校验完成，可以退出并替换程序文件。'), findsOneWidget);
    });

    testWidgets(
      '确认后调用 controller.install：安装器收到 manifest/current/host，界面显示“正在退出并应用更新…”',
      (tester) async {
        final h = await _pumpSection(tester);
        await _driveToDownloaded(tester, h);
        final manifest = h.controller.manifest!;

        await tester.tap(find.text('立即更新并重启'));
        await tester.pumpAndSettle();
        await tester.tap(find.widgetWithText(FilledButton, '立即更新'));
        await tester.pump();

        expect(h.installer.installCalls, 1);
        expect(h.installer.lastManifest, same(manifest));
        expect(h.installer.lastHost, isNotNull);
        expect(h.installer.lastHost!.mode, 'standalone');
        expect(h.controller.isStarting, isTrue);
        expect(h.controller.phase, UpdatePhase.starting);
        // 不调用真实 host：安装器是 fake，prepare/close 都由真实安装器内部触发。
        expect(h.host.prepareCalls, 0);
        expect(h.host.closeCalls, 0);

        await tester.pump();
        expect(find.text('正在退出并应用更新…'), findsOneWidget);
        expect(find.text('立即更新并重启'), findsNothing);
        expect(find.text('下载更新'), findsNothing);
        expect(find.byType(CircularProgressIndicator), findsOneWidget);
      },
    );

    testWidgets('安装失败（更新包缺失）：回到可重新下载状态并弹出错误 snack', (tester) async {
      final h = await _pumpSection(tester);
      await _driveToDownloaded(tester, h);
      h.installer.error = UpdatePackageInvalidException('更新包不存在，请重新下载');

      await tester.tap(find.text('立即更新并重启'));
      await tester.pumpAndSettle();
      await tester.tap(find.widgetWithText(FilledButton, '立即更新'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));

      expect(h.installer.installCalls, 1);
      expect(h.controller.phase, UpdatePhase.available);
      expect(h.controller.isStarting, isFalse);
      expect(h.controller.downloadedPath, isNull);
      expect(find.text('更新包不存在，请重新下载'), findsWidgets);
      expect(find.byType(SnackBar), findsOneWidget);
      expect(find.text('立即更新并重启'), findsNothing);
      expect(find.text('重新下载'), findsNothing);
      expect(find.text('重试下载'), findsOneWidget);
      expect(find.text('正在退出并应用更新…'), findsNothing);
    });

    testWidgets('安装失败（非更新包错误）：仍停留在已下载态，可重试安装或重新下载', (tester) async {
      final h = await _pumpSection(tester);
      await _driveToDownloaded(tester, h);
      h.installer.error = UpdateException('正在同步，完成后再更新');

      await tester.tap(find.text('立即更新并重启'));
      await tester.pumpAndSettle();
      await tester.tap(find.widgetWithText(FilledButton, '立即更新'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));

      expect(h.installer.installCalls, 1);
      expect(h.controller.phase, UpdatePhase.downloaded);
      expect(h.controller.isStarting, isFalse);
      expect(h.controller.downloadedPath, isNotNull);
      expect(find.text('正在同步，完成后再更新'), findsWidgets);
      expect(find.byType(SnackBar), findsOneWidget);
      expect(find.widgetWithText(FilledButton, '立即更新并重启'), findsOneWidget);
      expect(find.widgetWithText(OutlinedButton, '重新下载'), findsOneWidget);
      expect(find.text('正在退出并应用更新…'), findsNothing);
    });

    testWidgets('同步进行中：不弹确认框，弹 snack 提示，且不调用 prepareForUpdate/安装器', (
      tester,
    ) async {
      final h = await _pumpSection(tester);
      await _driveToDownloaded(tester, h);
      h.host.syncRunning = true;

      await tester.tap(find.text('立即更新并重启'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));

      expect(h.host.isSyncCalls, 1);
      expect(h.host.prepareCalls, 0);
      expect(h.installer.installCalls, 0);
      expect(h.host.closeCalls, 0);
      expect(find.byType(AlertDialog), findsNothing);
      expect(find.text('立即更新并重启？'), findsNothing);
      expect(find.text('正在同步，完成后再更新'), findsOneWidget);
      expect(h.controller.phase, UpdatePhase.downloaded);
      expect(find.text('立即更新并重启'), findsOneWidget);
    });
  });

  group('SettingsUpdateSection 上次更新结果与启动警告', () {
    Future<void> writeResult(
      Harness h,
      String status, {
      String from = '0.0.2',
      String to = '0.0.3',
      String message = '',
      String logPath = '',
      bool acknowledged = false,
    }) async {
      h.resultFile.parent.createSync(recursive: true);
      h.resultFile.writeAsStringSync(
        jsonEncode({
          'schema_version': 1,
          'status': status,
          'from_version': from,
          'to_version': to,
          'message': message,
          'log_path': logPath,
          'started_at': '2026-12-27T08:30:00Z',
          'finished_at': '2026-12-27T08:31:00Z',
          'acknowledged': acknowledged,
        }),
      );
    }

    testWidgets('lastResult 各终态展示对应中文文案、message 与日志路径，并写回 acknowledged', (
      tester,
    ) async {
      final h = await _pumpSection(tester);
      final cases = <(String, UpdateResultStatus, String)>[
        ('ok', UpdateResultStatus.ok, '已更新到 v0.0.3'),
        ('rolled_back', UpdateResultStatus.rolledBack, '新版本启动失败，已回滚到 v0.0.2'),
        ('not_applied', UpdateResultStatus.notApplied, '上次更新未执行/未应用'),
        ('timeout', UpdateResultStatus.timeout, '新版本已启动但未确认'),
        ('failed', UpdateResultStatus.failed, '更新失败'),
      ];

      for (final (status, expected, label) in cases) {
        final message = '状态详情：$status';
        final logPath = 'C:\\Vela\\data\\updates\\updater-$status.log';
        await writeResult(h, status, message: message, logPath: logPath);
        final notice = await tester.runAsync(
          () => h.controller.processStartup(),
        );
        expect(notice, isNotNull, reason: status);
        await tester.pump();

        expect(find.text('上次更新结果：$label'), findsOneWidget, reason: status);
        expect(find.text(message), findsOneWidget, reason: status);
        expect(find.text('日志：$logPath'), findsOneWidget, reason: status);
        // 已 acknowledged，启动时不重复提示。
        final raw = jsonDecode(h.resultFile.readAsStringSync()) as Map;
        expect(raw['acknowledged'], isTrue, reason: status);
        expect(h.controller.lastResult!.status, expected);
        expect(h.controller.startupWarning, isNull, reason: status);
      }
    });

    testWidgets('无 message 与 logPath 时只展示结果标题，不渲染空行', (tester) async {
      final h = await _pumpSection(tester);
      await writeResult(h, 'not_applied');

      final notice = await tester.runAsync(() => h.controller.processStartup());
      expect(notice, isNotNull);
      await tester.pump();

      expect(find.text('上次更新结果：上次更新未执行/未应用'), findsOneWidget);
      expect(find.textContaining('日志：'), findsNothing);
    });

    testWidgets('pending 无终态：展示“上次更新未完成”警告与可恢复提示', (tester) async {
      final h = await _pumpSection(tester);
      h.pendingFile.parent.createSync(recursive: true);
      h.pendingFile.writeAsStringSync(
        jsonEncode({'schema_version': 1, 'to_version': '0.0.3'}),
      );

      final notice = await tester.runAsync(() => h.controller.processStartup());
      expect(notice, isNotNull);
      expect(notice!.title, '上次更新未完成');
      await tester.pump();

      expect(find.textContaining('上次更新未完成：检测到 pending.json'), findsOneWidget);
      expect(find.textContaining('--recover'), findsOneWidget);
      expect(find.textContaining('updater.log'), findsOneWidget);
      expect(find.textContaining('上次更新结果：'), findsNothing);
      // pending 保留，等待 helper/用户处理。
      expect(h.pendingFile.existsSync(), isTrue);
    });

    testWidgets('acknowledged 终态：不弹提示但展示“上次更新结果”', (tester) async {
      final h = await _pumpSection(tester);
      await writeResult(h, 'ok', message: '更新成功', acknowledged: true);

      final notice = await tester.runAsync(() => h.controller.processStartup());
      expect(notice, isNull);
      await tester.pump();

      expect(find.text('上次更新结果：已更新到 v0.0.3'), findsOneWidget);
      expect(find.text('更新成功'), findsOneWidget);
      expect(find.textContaining('上次更新未完成'), findsNothing);
    });
  });

  testWidgets(
    'Android hand-off: stays in downloaded, says the installer is open, second tap re-opens without a dialog',
    (tester) async {
      final h = await _pumpSection(tester);
      h.installer.handsOff = true;
      useAndroidShell();
      addTearDown(resetShellPlatform);
      await _driveToDownloaded(tester, h);
      expect(find.text('安装更新'), findsOneWidget);
      expect(find.textContaining('退出并替换'), findsNothing);

      await tester.tap(find.widgetWithText(FilledButton, '安装更新'));
      await tester.pumpAndSettle();
      // Confirmation dialog → confirm.
      expect(find.text('安装更新？'), findsOneWidget);
      expect(find.textContaining('同签名覆盖安装'), findsOneWidget);
      await tester.tap(find.widgetWithText(FilledButton, '安装更新').last);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      expect(h.installer.installCalls, 1);
      expect(h.controller.phase, UpdatePhase.downloaded);
      expect(h.controller.isStarting, isFalse);
      expect(h.controller.installerOpened, isTrue);
      expect(find.text('再次打开安装器'), findsOneWidget);
      expect(find.textContaining('已打开系统安装器'), findsOneWidget);
      expect(find.textContaining('正在退出'), findsNothing);

      // Second tap: straight to the installer again, no dialog.
      await tester.tap(find.widgetWithText(FilledButton, '再次打开安装器'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(h.installer.installCalls, 2);
      expect(find.text('安装更新？'), findsNothing);
      expect(h.controller.phase, UpdatePhase.downloaded);
    },
  );

  testWidgets(
    'Android permission missing: error shown, "去允许安装" opens settings, install can be retried',
    (tester) async {
      final h = await _pumpSection(tester);
      h.installer.handsOff = true;
      useAndroidShell();
      addTearDown(resetShellPlatform);
      await _driveToDownloaded(tester, h);

      h.installer.error = UpdateInstallPermissionException('请先允许 Vela「安装未知应用」');
      await tester.tap(find.widgetWithText(FilledButton, '安装更新'));
      await tester.pumpAndSettle();
      await tester.tap(find.widgetWithText(FilledButton, '安装更新').last);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(h.controller.needsInstallPermission, isTrue);
      expect(h.controller.phase, UpdatePhase.downloaded);
      expect(find.textContaining('请先允许'), findsWidgets);
      expect(find.widgetWithText(OutlinedButton, '去允许安装'), findsOneWidget);

      // Grant it, retry → succeeds.
      h.installer.error = null;
      await tester.tap(find.widgetWithText(FilledButton, '安装更新').first);
      await tester.pumpAndSettle();
      await tester.tap(find.widgetWithText(FilledButton, '安装更新').last);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(h.installer.installCalls, 2);
      expect(h.controller.needsInstallPermission, isFalse);
      expect(h.controller.installerOpened, isTrue);
      expect(find.widgetWithText(OutlinedButton, '去允许安装'), findsNothing);
    },
  );
}
