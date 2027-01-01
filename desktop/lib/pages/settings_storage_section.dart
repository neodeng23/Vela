import 'dart:io';

import 'package:flutter/material.dart';
import 'package:path/path.dart' as p;

import '../api.dart';
import '../app_paths.dart';
import '../theme.dart';
import '../widgets.dart';

/// Settings → 存储 (Android plan §8.3, shared by both shells).
///
/// Rows: the client's own files on this device, the local cache (updater
/// downloads + Flutter's in-memory image cache), and the server's derived
/// caches, which are only displayed here — cleaning them goes through the
/// server API because that is where they live. Nothing under the data
/// directory that belongs to the server (standalone mode: DB, originals,
/// playback cache, tmp) is walked or touched: in standalone mode that is
/// tens of GB and the walk would freeze the settings tab.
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
  String? _serverError;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  /// Local and server are measured independently: an old server without
  /// /api/cache/stats (404) or a flaky link must not leave the local rows
  /// stuck on "…".
  Future<void> _load() async {
    setState(() => _serverError = null);
    await Future.wait([
      measureLocalStorage().then((u) {
        if (mounted) setState(() => _local = u);
      }),
      widget.api
          .cacheStats()
          .then((s) {
            if (mounted) setState(() => _server = s);
          })
          .catchError((Object e) {
            if (mounted) setState(() => _serverError = friendlyError(e));
          }),
    ]);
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
          _row(
            '客户端文件',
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
                ? _serverError ?? '…'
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
                ? _serverError ?? '…'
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
          if (_serverError != null) ...[
            const SizedBox(height: 8),
            TextButton(onPressed: _load, child: const Text('重试')),
          ],
        ],
      ),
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

/// What this device holds for the client itself (plan §8.1). Only the
/// client's own files are counted; anything else under the data directory
/// belongs to the server in standalone mode and is not the client's to
/// report or clean.
class LocalStorageUsage {
  const LocalStorageUsage({
    required this.appBytes,
    required this.appLabel,
    required this.cacheBytes,
  });

  /// Persistent client files: config, TLS pins, playback prefs, shell
  /// state. On Android the APK itself is managed by the system and is not
  /// included.
  final int appBytes;
  final String appLabel;

  /// Clearable: updater downloads.
  final int cacheBytes;
}

/// The client's own files under the data directory (connect mode: the
/// whole directory; standalone mode: a handful next to the server's data).
List<String> _clientFiles(String dataDir) => [
  desktopConfigPath(),
  p.join(dataDir, 'desktop_state.json'),
  tlsPinsPath(),
  p.join(dataDir, 'player_prefs.json'),
];

int _fileSize(String path) {
  try {
    return File(path).lengthSync();
  } catch (_) {
    return 0;
  }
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

/// A few stat calls on known paths; nothing is walked recursively except
/// the updater's downloads folder (bounded by the package size).
Future<LocalStorageUsage> measureLocalStorage() async {
  final dataDir = toolDataDir();
  final downloads = updatesDownloadsDirPath();
  return LocalStorageUsage(
    appBytes: _clientFiles(dataDir).fold(0, (n, f) => n + _fileSize(f)),
    appLabel: isAndroidShell ? '配置与偏好，不含 APK' : '配置、TLS pin、播放偏好',
    cacheBytes: _dirSize(downloads),
  );
}

/// Clears updater downloads and Flutter's image cache. The data dir's tmp/
/// is the server's (standalone mode stages sync snapshots and transcodes
/// there) and is never touched.
Future<void> cleanLocalCache() async {
  final d = Directory(updatesDownloadsDirPath());
  if (d.existsSync()) {
    await for (final e in d.list(followLinks: false)) {
      try {
        if (e is File) {
          await e.delete();
        } else if (e is Directory) {
          await e.delete(recursive: true);
        }
      } catch (_) {
        // A file still held by the updater is left alone.
      }
    }
  }
  PaintingBinding.instance.imageCache
    ..clear()
    ..clearLiveImages();
}
