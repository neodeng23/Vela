// ignore: deprecated_member_use
import 'package:flutter/material.dart';

import '../theme.dart';
import '../updater/update_controller.dart';
import '../updater/update_handshake.dart';
import '../updater/update_installer.dart';
import '../updater/update_manifest.dart';
import '../updater/update_service.dart';
import '../widgets.dart';

/// The 「更新」 card in the settings page. It only renders controller state and
/// asks the shell (via [host]) to suspend sync / close the window.
class SettingsUpdateSection extends StatelessWidget {
  const SettingsUpdateSection({
    super.key,
    required this.controller,
    required this.host,
    required this.openExternal,
  });

  final UpdateController controller;
  final UpdateInstallHost host;
  final Future<void> Function(String url) openExternal;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: controller,
      builder: (context, _) {
        final m = controller.manifest;
        return Container(
          padding: const EdgeInsets.all(16),
          decoration: BoxDecoration(
            color: VelaColors.surface,
            borderRadius: BorderRadius.circular(8),
            border: Border.all(color: VelaColors.line),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              _header(context),
              if (controller.versionError != null) ...[
                const SizedBox(height: 8),
                _errorText(controller.versionError!),
              ],
              if (controller.error != null) ...[
                const SizedBox(height: 12),
                _errorText(controller.error!),
              ],
              const SizedBox(height: 12),
              ..._body(context, m),
              if (controller.lastResult != null) ...[
                const SizedBox(height: 14),
                const Divider(height: 1, color: VelaColors.line),
                const SizedBox(height: 10),
                _lastResult(controller.lastResult!),
              ],
              if (controller.startupWarning != null) ...[
                const SizedBox(height: 10),
                _errorText(controller.startupWarning!),
              ],
              const SizedBox(height: 8),
              Align(
                alignment: Alignment.centerLeft,
                child: TextButton.icon(
                  onPressed: () => openExternal(
                    controller.manifest?.releaseUrl ?? kReleasePageUrl,
                  ),
                  icon: const Icon(Icons.open_in_new, size: 16),
                  label: const Text('打开发布页'),
                ),
              ),
            ],
          ),
        );
      },
    );
  }

  Widget _header(BuildContext context) {
    final current = controller.currentVersion;
    final text = current != null
        ? current.display
        : (controller.versionError != null ? '读取失败' : '读取中…');
    final busy =
        controller.isChecking ||
        controller.isDownloading ||
        controller.isStarting;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.center,
      children: [
        const SizedBox(
          width: 88,
          child: Text(
            '当前版本',
            style: TextStyle(fontSize: 13, color: VelaColors.muted),
          ),
        ),
        Expanded(
          child: Text(
            text,
            style: const TextStyle(fontSize: 13, color: VelaColors.fg),
          ),
        ),
        OutlinedButton(
          onPressed: busy ? null : controller.checkForUpdates,
          child: Text(controller.isChecking ? '检查中…' : '检查更新'),
        ),
      ],
    );
  }

  List<Widget> _body(BuildContext context, UpdateManifest? m) {
    final phase = controller.phase;
    if (controller.isStarting) {
      return [
        Row(
          children: [
            const SizedBox(
              width: 16,
              height: 16,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
            const SizedBox(width: 10),
            Text(
              isAndroidShell ? '正在打开系统安装器…' : '正在退出并应用更新…',
              style: const TextStyle(fontSize: 13),
            ),
          ],
        ),
      ];
    }
    if (controller.isChecking) {
      return const [
        Text(
          '正在检查更新…',
          style: TextStyle(fontSize: 13, color: VelaColors.muted),
        ),
      ];
    }
    if (phase == UpdatePhase.upToDate) {
      final note = controller.noPlatformPackage;
      return [
        Text(
          note ?? '已是最新版本。',
          style: const TextStyle(fontSize: 13, color: VelaColors.muted),
        ),
      ];
    }
    if (m == null) {
      return const [
        Text(
          '仅在手动点击「检查更新」时访问 GitHub；不会自动检查，也不会调用 GitHub API。',
          style: TextStyle(fontSize: 12, color: VelaColors.dim, height: 1.6),
        ),
      ];
    }
    final children = <Widget>[
      Text(
        phase == UpdatePhase.downloaded
            ? '新版本 v${m.versionText} (build ${m.build}) 已下载并校验完成'
            : '发现新版本 v${m.versionText} (build ${m.build})',
        style: const TextStyle(
          fontSize: 14,
          fontWeight: FontWeight.w600,
          color: VelaColors.fg,
        ),
      ),
      const SizedBox(height: 4),
      Text(
        '打包时间：${m.builtAtLocalText}',
        style: const TextStyle(fontSize: 12, color: VelaColors.dim),
      ),
      if (m.notes.trim().isNotEmpty) ...[
        const SizedBox(height: 10),
        ConstrainedBox(
          constraints: const BoxConstraints(maxHeight: 170),
          child: SingleChildScrollView(
            child: Text(
              m.notes.trim(),
              style: const TextStyle(
                fontSize: 13,
                color: VelaColors.muted,
                height: 1.6,
              ),
            ),
          ),
        ),
      ],
      const SizedBox(height: 12),
    ];
    if (controller.isDownloading) {
      final pct = (controller.progress * 100).clamp(0, 100).toStringAsFixed(0);
      children.addAll([
        LinearProgressIndicator(
          value: controller.progress <= 0 ? null : controller.progress,
          minHeight: 4,
          backgroundColor: VelaColors.line,
          color: VelaColors.accent,
        ),
        const SizedBox(height: 6),
        Row(
          children: [
            Expanded(
              child: Text(
                '已下载 ${_fmtBytes(controller.downloadedBytes)} / '
                '${_fmtBytes(controller.totalBytes)}（$pct%）',
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
            OutlinedButton(
              onPressed: controller.cancelDownload,
              child: const Text('取消下载'),
            ),
          ],
        ),
      ]);
    } else if (phase == UpdatePhase.downloaded) {
      final android = isAndroidShell;
      final opened = controller.installerOpened;
      children.addAll([
        Text(
          android
              ? (opened
                    ? '已打开系统安装器，请按提示完成安装；完成后应用会自动重启。'
                    : '已下载并校验完成，可以交给系统安装器覆盖安装。')
              : '已下载并校验完成，可以退出并替换程序文件。',
          style: const TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 12,
          runSpacing: 8,
          children: [
            FilledButton(
              style: FilledButton.styleFrom(backgroundColor: VelaColors.accent),
              onPressed: () => _confirmInstall(context),
              child: Text(android ? (opened ? '再次打开安装器' : '安装更新') : '立即更新并重启'),
            ),
            OutlinedButton(
              onPressed: controller.downloadUpdate,
              child: const Text('重新下载'),
            ),
            if (controller.needsInstallPermission)
              OutlinedButton(
                onPressed: controller.openInstallPermissionSettings,
                child: const Text('去允许安装'),
              ),
          ],
        ),
      ]);
    } else {
      children.add(
        FilledButton(
          style: FilledButton.styleFrom(backgroundColor: VelaColors.accent),
          onPressed: controller.downloadUpdate,
          child: Text(controller.error != null ? '重试下载' : '下载更新'),
        ),
      );
    }
    return children;
  }

  Future<void> _confirmInstall(BuildContext context) async {
    if (controller.isStarting || controller.isDownloading) return;
    final android = isAndroidShell;
    try {
      if (await host.isSyncRunning()) {
        if (context.mounted) showSnack(context, '正在同步，完成后再更新');
        return;
      }
    } catch (_) {
      // The installer performs the authoritative sync check again.
    }
    if (!context.mounted) return;
    final m = controller.manifest;
    final to = m == null ? '新版本' : 'v${m.versionText}';
    if (android) {
      // Already handed off once: the user backed out of the system dialog
      // or wants to see it again — just open it, no second confirmation.
      if (controller.installerOpened) {
        await controller.install(host);
        if (context.mounted && controller.error != null) {
          showSnack(context, controller.error!);
        }
        return;
      }
      // No exit on our side: the system installer replaces the package
      // and restarts the app. Same signature keeps config and progress.
      final ok = await confirmAction(
        context,
        title: '安装更新？',
        message:
            '将打开系统安装器升级到 $to。\n\n'
            '• 同签名覆盖安装，服务器地址、播放进度和偏好都会保留。\n'
            '• 安装期间应用会短暂关闭，由系统重新打开。\n'
            '• 首次需要允许 Vela「安装未知应用」（只一次）。',
        confirmLabel: '安装更新',
      );
      if (!ok || !context.mounted) return;
      await controller.install(host);
      if (!context.mounted) return;
      if (controller.error != null) showSnack(context, controller.error!);
      return;
    }
    final ok = await confirmAction(
      context,
      title: '立即更新并重启？',
      message:
          '将退出 Vela 并重启到 $to。\n\n'
          '• 独立模式会停止本地服务，正在进行的播放/扫描会中断。\n'
          '• 同步进行中时不会允许更新。\n'
          '• vela-data、ffmpeg.exe、ffprobe.exe 会保留。\n'
          '• 更新后会在 vela-data\\updates\\backup\\previous\\ 保留旧程序备份（大小与当前安装相近）。',
      confirmLabel: '立即更新',
      destructive: true,
    );
    if (!ok || !context.mounted) return;
    await controller.install(host);
    if (!context.mounted) return;
    if (controller.error != null) {
      showSnack(context, controller.error!);
    }
  }

  Widget _lastResult(UpdateResult result) {
    final label = switch (result.status) {
      UpdateResultStatus.ok => '已更新到 v${result.toVersion}',
      UpdateResultStatus.rolledBack => '新版本启动失败，已回滚到 v${result.fromVersion}',
      UpdateResultStatus.notApplied => '上次更新未执行/未应用',
      UpdateResultStatus.timeout => '新版本已启动但未确认',
      UpdateResultStatus.failed => '更新失败',
      UpdateResultStatus.starting => '更新进行中',
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          '上次更新结果：$label',
          style: const TextStyle(fontSize: 13, color: VelaColors.fg),
        ),
        if (result.message.trim().isNotEmpty) ...[
          const SizedBox(height: 4),
          Text(
            result.message.trim(),
            style: const TextStyle(
              fontSize: 12,
              color: VelaColors.muted,
              height: 1.5,
            ),
          ),
        ],
        if (result.logPath.isNotEmpty) ...[
          const SizedBox(height: 4),
          Text(
            '日志：${result.logPath}',
            style: const TextStyle(fontSize: 11, color: VelaColors.dim),
          ),
        ],
      ],
    );
  }

  Widget _errorText(String text) {
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: const Color(0x22E50914),
        borderRadius: BorderRadius.circular(6),
        border: Border.all(color: const Color(0x55E50914)),
      ),
      child: Text(
        text,
        style: const TextStyle(
          fontSize: 12,
          color: Color(0xFFFF8A80),
          height: 1.5,
        ),
      ),
    );
  }
}

String _fmtBytes(int n) {
  if (n >= 1024 * 1024 * 1024) {
    return '${(n / (1024 * 1024 * 1024)).toStringAsFixed(2)} GB';
  }
  if (n >= 1024 * 1024) {
    return '${(n / (1024 * 1024)).toStringAsFixed(1)} MB';
  }
  if (n >= 1024) return '${(n / 1024).toStringAsFixed(0)} KB';
  return '$n B';
}
