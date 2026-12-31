import 'dart:io';

import 'package:flutter/material.dart';
import 'package:path/path.dart' as p;

import '../api.dart';
import '../app_paths.dart';
import '../platform_shell.dart';
import '../theme.dart';
import '../widgets.dart';

/// Settings → 存储 (Android plan §8.3, shared by both shells).
///
/// Three rows: the app's own files on this device, the local cache
/// (updater downloads + Flutter's in-memory image cache + temp), and the
/// server's derived caches, which are only displayed here — cleaning
/// them goes through the server API because that is where they live.
class SettingsStorageSection extends StatefulWidget {
  const SettingsStorageSection({super.key, required this.api});

  final ApiClient api;

  @override
  State<SettingsStorageSection> createState() => _SettingsStorageSectionState();
}

class _SettingsStorageSectionState extends State<SettingsStorageSection> {
  LocalStorageUsage? _local;
  ({
    int playbackBytes,
    int playbackFiles,
    int imageThumbsBytes,
    int imageThumbFiles,
    int maxBytes,
    int imageThumbsMaxBytes,
  })?
  _server;
  String? _error;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() => _error = null);
    try {
      final results = await Future.wait([
        measureLocalStorage(),
        widget.api.cacheStats(),
      ]);
      if (!mounted) return;
      setState(() {
        _local = results[0] as LocalStorageUsage;
        _server =
            results[1]
                as ({
                  int playbackBytes,
                  int playbackFiles,
                  int imageThumbsBytes,
                  int imageThumbFiles,
                  int maxBytes,
                  int imageThumbsMaxBytes,
                });
      });
    } catch (e) {
      if (mounted) setState(() => _error = friendlyError(e));
    }
  }

  Future<void> _cleanLocal() async {
    setState(() => _busy = true);
    try {
      await cleanLocalCache();
      await _load();
      if (mounted) showSnack(context, '本地缓存已清理');
    } catch (e) {
      if (mounted) showSnack(context, '清理失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _cleanServer(String target, String what) async {
    final ok = await confirmAction(
      context,
      title: '清理服务器$what',
      message: '下一次播放要重新生成，跳播会慢一阵。继续？',
      confirmLabel: '清理',
      destructive: true,
    );
    if (ok == false || !mounted) return;
    setState(() => _busy = true);
    try {
      final r = await widget.api.cacheClean(target);
      await _load();
      if (mounted) {
        final skipped = r.skippedFiles > 0 ? '，${r.skippedFiles} 个正在使用跳过' : '';
        showSnack(context, '已释放 ${formatBytes(r.freedBytes)}$skipped');
      }
    } catch (e) {
      if (mounted) showSnack(context, '清理失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final local = _local;
    final server = _server;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          padding: const EdgeInsets.all(16),
          decoration: BoxDecoration(
            color: VelaColors.surface,
            borderRadius: BorderRadius.circular(8),
            border: Border.all(color: VelaColors.line),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              _row(
                '应用数据',
                local == null
                    ? '…'
                    : '${formatBytes(local.appBytes)}（${local.appLabel}）',
              ),
              const SizedBox(height: 8),
              _row(
                '本地缓存',
                local == null ? '…' : formatBytes(local.cacheBytes),
                trailing: local == null || local.cacheBytes == 0
                    ? null
                    : TextButton(
                        onPressed: _busy ? null : _cleanLocal,
                        child: const Text('清理'),
                      ),
              ),
              const SizedBox(height: 8),
              _row(
                '服务器缓存',
                server == null
                    ? '…'
                    : '${formatBytes(server.playbackBytes)}（播放转码，上限 ${formatBytes(server.maxBytes)}）',
                trailing: server == null || server.playbackBytes == 0
                    ? null
                    : TextButton(
                        onPressed: _busy
                            ? null
                            : () => _cleanServer('playback', '播放缓存'),
                        child: const Text('清理'),
                      ),
              ),
              const SizedBox(height: 8),
              _row(
                '图片缩略图',
                server == null
                    ? '…'
                    : '${formatBytes(server.imageThumbsBytes)}（服务器上，上限 ${formatBytes(server.imageThumbsMaxBytes)}）',
                trailing: server == null || server.imageThumbsBytes == 0
                    ? null
                    : TextButton(
                        onPressed: _busy
                            ? null
                            : () => _cleanServer('image_thumbs', '图片缩略图'),
                        child: const Text('清理'),
                      ),
              ),
              if (_error != null) ...[
                const SizedBox(height: 8),
                Text(
                  _error!,
                  style: const TextStyle(
                    fontSize: 13,
                    color: VelaColors.accent,
                  ),
                ),
                TextButton(onPressed: _load, child: const Text('重试')),
              ],
            ],
          ),
        ),
      ],
    );
  }

  Widget _row(String label, String value, {Widget? trailing}) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 88,
          child: Text(
            label,
            style: const TextStyle(fontSize: 13, color: VelaColors.muted),
          ),
        ),
        Expanded(
          child: Text(
            value,
            style: const TextStyle(fontSize: 13, color: VelaColors.fg),
          ),
        ),
        if (trailing != null) trailing,
      ],
    );
  }
}

/// What this device holds for the app (plan §8.1).
class LocalStorageUsage {
  const LocalStorageUsage({
    required this.appBytes,
    required this.appLabel,
    required this.cacheBytes,
  });

  /// Persistent app files: config / TLS pins / playback prefs. On Android
  /// the APK itself is managed by the system and is not included.
  final int appBytes;
  final String appLabel;

  /// Clearable: updater downloads + temp files.
  final int cacheBytes;
}

int _dirSize(String path) {
  final dir = Directory(path);
  if (!dir.existsSync()) return 0;
  var total = 0;
  for (final e in dir.listSync(recursive: true, followLinks: false)) {
    if (e is File) {
      try {
        total += e.lengthSync();
      } catch (_) {}
    }
  }
  return total;
}

/// Synchronous walk; call from a Future / isolate if the dirs get big.
Future<LocalStorageUsage> measureLocalStorage() async {
  final dataDir = toolDataDir();
  final downloads = updatesDownloadsDirPath();
  final cacheBytes = _dirSize(downloads) + _dirSize(_tempDir());
  // Everything under dataDir except the clearable part.
  final appBytes = _dirSize(dataDir) - _dirSize(downloads);
  return LocalStorageUsage(
    appBytes: appBytes < 0 ? 0 : appBytes,
    appLabel: isAndroidShell ? '配置与偏好，不含 APK' : 'vela-data 目录',
    cacheBytes: cacheBytes,
  );
}

/// Clears updater downloads, temp files and Flutter's image cache.
Future<void> cleanLocalCache() async {
  for (final dir in [updatesDownloadsDirPath(), _tempDir()]) {
    final d = Directory(dir);
    if (!d.existsSync()) continue;
    await for (final e in d.list(followLinks: false)) {
      try {
        if (e is File) {
          await e.delete();
        } else if (e is Directory) {
          await e.delete(recursive: true);
        }
      } catch (_) {
        // A file still held by the updater / player is left alone.
      }
    }
  }
  PaintingBinding.instance.imageCache
    ..clear()
    ..clearLiveImages();
}

String _tempDir() => p.join(toolDataDir(), 'tmp');
