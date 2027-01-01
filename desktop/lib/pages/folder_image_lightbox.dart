import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../api.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'work_page.dart';

/// Prompts for a new filename for an image media file; returns the trimmed
/// name or null on cancel. Shared by the lightbox and folder context menu.
Future<String?> showRenameFolderFileDialog(
  BuildContext context,
  ApiClient api,
  FolderFile file,
) async {
  return showAppDialog<String>(
    context: context,
    builder: (ctx) => _RenameFolderFileDialog(api: api, file: file),
  );
}

class _RenameFolderFileDialog extends StatefulWidget {
  const _RenameFolderFileDialog({required this.api, required this.file});
  final ApiClient api;
  final FolderFile file;

  @override
  State<_RenameFolderFileDialog> createState() =>
      _RenameFolderFileDialogState();
}

class _RenameFolderFileDialogState extends State<_RenameFolderFileDialog> {
  late final TextEditingController _ctrl;
  bool _busy = false;
  String _err = '';

  @override
  void initState() {
    super.initState();
    _ctrl = TextEditingController(text: widget.file.fileName);
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final next = _ctrl.text.trim();
    if (next.isEmpty) {
      setState(() => _err = '文件名不能为空');
      return;
    }
    if (next == widget.file.fileName) {
      Navigator.of(context).pop(null);
      return;
    }
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      await widget.api.renameFile(widget.file.fileId, next);
      if (mounted) Navigator.of(context).pop(next);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: const Text('重命名图片', style: TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 420,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '${widget.file.relativePath} · 扩展名不可修改',
              style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _ctrl,
              autofocus: true,
              onSubmitted: (_) => _submit(),
              decoration: const InputDecoration(labelText: '文件名'),
            ),
            if (_err.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  _err,
                  style: TextStyle(fontSize: 12, color: Colors.red.shade300),
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(null),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: Text(_busy ? '保存中…' : '确认改名'),
        ),
      ],
    );
  }
}

/// Full lightbox for folder images: prev/next across the same folder's image
/// files (arrow keys + buttons), zoom/pan, and a right-side action rail with
/// move / rename / delete.
class FolderImageLightbox extends StatefulWidget {
  const FolderImageLightbox({
    super.key,
    required this.api,
    required this.libraryId,
    required this.files,
    required this.initialFileId,
    required this.onChanged,
  });

  final ApiClient api;
  final int libraryId;
  final List<FolderFile> files;
  final int initialFileId;
  final VoidCallback onChanged;

  @override
  State<FolderImageLightbox> createState() => _FolderImageLightboxState();
}

class _FolderImageLightboxState extends State<FolderImageLightbox> {
  late final List<FolderFile> _files = List.of(widget.files);
  late int _index = () {
    final i = _files.indexWhere((f) => f.fileId == widget.initialFileId);
    return i < 0 ? 0 : i;
  }();
  final FocusNode _focusNode = FocusNode();
  int? _fullReadyFor;
  int _precacheSeq = 0;
  ImageStream? _precacheStream;
  ImageStreamListener? _precacheListener;
  bool _busy = false;

  FolderFile? get _current =>
      _index >= 0 && _index < _files.length ? _files[_index] : null;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _precacheCurrent());
  }

  @override
  void dispose() {
    _cancelPrecache();
    _focusNode.dispose();
    super.dispose();
  }

  ImageProvider _previewProvider(FolderFile f) => VelaImageProvider(
    widget.api.urlForPath('/api/files/${f.fileId}/image', width: 1280),
    client: widget.api.imageHttpClient,
  );

  ImageProvider _fullProvider(FolderFile f) => VelaImageProvider(
    widget.api.urlForPath('/api/files/${f.fileId}/stream'),
    client: widget.api.imageHttpClient,
  );

  void _cancelPrecache() {
    if (_precacheStream != null && _precacheListener != null) {
      _precacheStream!.removeListener(_precacheListener!);
    }
    _precacheStream = null;
    _precacheListener = null;
  }

  void _precacheCurrent() {
    _cancelPrecache();
    if (!mounted) return;
    final f = _current;
    if (f == null || _fullReadyFor == f.fileId) return;
    final id = f.fileId;
    final seq = ++_precacheSeq;
    final stream = _fullProvider(f).resolve(ImageConfiguration.empty);
    late final ImageStreamListener listener;
    listener = ImageStreamListener(
      (info, _) {
        info.dispose();
        stream.removeListener(listener);
        if (_precacheStream == stream) {
          _precacheStream = null;
          _precacheListener = null;
        }
        if (!mounted || seq != _precacheSeq) return;
        if (_current?.fileId == id) setState(() => _fullReadyFor = id);
      },
      onError: (_, _) {
        stream.removeListener(listener);
        if (_precacheStream == stream) {
          _precacheStream = null;
          _precacheListener = null;
        }
      },
    );
    _precacheStream = stream;
    _precacheListener = listener;
    stream.addListener(listener);
  }

  void _go(int delta) {
    final next = _index + delta;
    if (next < 0 || next >= _files.length) return;
    setState(() {
      _index = next;
      _fullReadyFor = null;
    });
    _precacheCurrent();
  }

  KeyEventResult _onKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    if (event.logicalKey == LogicalKeyboardKey.escape) {
      Navigator.of(context).maybePop();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowLeft) {
      _go(-1);
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowRight) {
      _go(1);
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  void _removeCurrent(int removedIndex) {
    if (removedIndex < 0 || removedIndex >= _files.length) return;
    setState(() {
      _files.removeAt(removedIndex);
      if (_files.isEmpty) {
        _index = 0;
      } else if (removedIndex >= _files.length) {
        _index = _files.length - 1;
      } else {
        _index = removedIndex;
      }
    });
    if (_files.isEmpty && mounted) {
      Navigator.of(context).maybePop();
    } else {
      _fullReadyFor = null;
      _precacheCurrent();
    }
  }

  Future<void> _rename() async {
    final file = _current;
    if (file == null || _busy) return;
    final next = await showRenameFolderFileDialog(context, widget.api, file);
    if (next == null || !mounted) return;
    final cut = file.relativePath.lastIndexOf('/');
    final rel = cut >= 0
        ? '${file.relativePath.substring(0, cut + 1)}$next'
        : next;
    setState(() {
      _files[_index] = file.copyWith(
        fileName: next,
        title: next,
        relativePath: rel,
      );
    });
    widget.onChanged();
  }

  Future<void> _move() async {
    final file = _current;
    if (file == null || _busy) return;
    final removedIndex = _index;
    setState(() => _busy = true);
    try {
      final ok = await showAppDialog<bool>(
        context: context,
        builder: (_) => MoveDialog(
          api: widget.api,
          sourceLibraryId: widget.libraryId,
          title: '移动图片',
          itemLabel: file.fileName,
          onMove: (lib, cid, path, progress) => widget.api.moveFile(
            file.fileId,
            targetLibraryId: lib,
            targetCid: cid,
            targetPath: path,
          ),
        ),
      );
      if (ok == true && mounted) {
        widget.onChanged();
        _removeCurrent(removedIndex);
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _delete() async {
    final file = _current;
    if (file == null || _busy) return;
    final removedIndex = _index;
    final ok = await confirmAction(
      context,
      title: '删除图片',
      message: '将删除「${file.fileName}」。\n115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() => _busy = true);
    try {
      await widget.api.deleteFile(file.fileId);
      if (!mounted) return;
      widget.onChanged();
      _removeCurrent(removedIndex);
    } catch (e) {
      if (mounted) showSnack(context, '删除失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _railButton({
    required IconData icon,
    required String label,
    required VoidCallback onTap,
    bool danger = false,
  }) {
    final color = danger ? Colors.red.shade300 : Colors.white70;
    return InkWell(
      onTap: _busy ? null : onTap,
      borderRadius: BorderRadius.circular(12),
      child: Container(
        width: 68,
        padding: const EdgeInsets.symmetric(vertical: 10),
        decoration: BoxDecoration(
          color: danger ? Colors.red.withValues(alpha: 0.12) : Colors.white10,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(
            color: danger ? Colors.red.withValues(alpha: 0.28) : Colors.white12,
          ),
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 21, color: color),
            const SizedBox(height: 4),
            Text(label, style: TextStyle(fontSize: 11, color: color)),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final file = _current;
    return Focus(
      focusNode: _focusNode,
      autofocus: true,
      onKeyEvent: _onKey,
      child: Material(
        color: Colors.black,
        child: file == null
            ? const Center(child: CircularProgressIndicator())
            : Stack(
                fit: StackFit.expand,
                children: [
                  Positioned.fill(
                    top: 56,
                    bottom: 56,
                    left: 64,
                    right: 112,
                    child: LayoutBuilder(
                      builder: (context, constraints) => InteractiveViewer(
                        minScale: 0.8,
                        maxScale: 6,
                        child: SizedBox(
                          width: constraints.maxWidth,
                          height: constraints.maxHeight,
                          child: Image(
                            image: _fullReadyFor == file.fileId
                                ? _fullProvider(file)
                                : _previewProvider(file),
                            fit: BoxFit.contain,
                            filterQuality: FilterQuality.medium,
                            errorBuilder: (_, _, _) => Center(
                              child: Column(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  const Icon(
                                    Icons.broken_image_outlined,
                                    size: 48,
                                    color: Colors.white38,
                                  ),
                                  const SizedBox(height: 8),
                                  Text(
                                    '图片加载失败：${file.fileName}',
                                    style: const TextStyle(
                                      fontSize: 12,
                                      color: Colors.white54,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                  // Top bar: filename / index / close.
                  Positioned(
                    left: 0,
                    right: 0,
                    top: 0,
                    child: Container(
                      height: 56,
                      padding: const EdgeInsets.symmetric(horizontal: 16),
                      color: Colors.black.withValues(alpha: 0.55),
                      child: Row(
                        children: [
                          const Icon(
                            Icons.zoom_in,
                            size: 18,
                            color: Colors.white60,
                          ),
                          const SizedBox(width: 8),
                          Expanded(
                            child: Text(
                              file.fileName,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                fontSize: 13,
                                color: Colors.white,
                              ),
                            ),
                          ),
                          if (_files.length > 1) ...[
                            const SizedBox(width: 12),
                            Text(
                              '${_index + 1} / ${_files.length}',
                              style: const TextStyle(
                                fontSize: 12,
                                color: Colors.white60,
                                fontFeatures: [FontFeature.tabularFigures()],
                              ),
                            ),
                          ],
                          const SizedBox(width: 12),
                          IconButton(
                            tooltip: '关闭（Esc）',
                            onPressed: () => Navigator.of(context).maybePop(),
                            icon: const Icon(
                              Icons.close,
                              size: 20,
                              color: Colors.white,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                  // Prev / next image buttons.
                  Align(
                    alignment: Alignment.centerLeft,
                    child: Padding(
                      padding: const EdgeInsets.only(left: 14),
                      child: _NavButton(
                        icon: Icons.chevron_left,
                        tooltip: '上一张（←）',
                        enabled: _index > 0,
                        onTap: () => _go(-1),
                      ),
                    ),
                  ),
                  Align(
                    alignment: Alignment.centerRight,
                    child: Padding(
                      padding: const EdgeInsets.only(right: 116),
                      child: _NavButton(
                        icon: Icons.chevron_right,
                        tooltip: '下一张（→）',
                        enabled: _index < _files.length - 1,
                        onTap: () => _go(1),
                      ),
                    ),
                  ),
                  // Right-side action rail.
                  Positioned(
                    right: 0,
                    top: 56,
                    bottom: 0,
                    child: Container(
                      width: 94,
                      decoration: const BoxDecoration(
                        color: Colors.black54,
                        border: Border(left: BorderSide(color: Colors.white12)),
                      ),
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          _railButton(
                            icon: Icons.drive_file_move_outline,
                            label: '移动',
                            onTap: _move,
                          ),
                          const SizedBox(height: 12),
                          _railButton(
                            icon: Icons.edit_outlined,
                            label: '重命名',
                            onTap: _rename,
                          ),
                          const SizedBox(height: 12),
                          _railButton(
                            icon: Icons.delete_outline,
                            label: '删除',
                            danger: true,
                            onTap: _delete,
                          ),
                        ],
                      ),
                    ),
                  ),
                  const Positioned(
                    left: 0,
                    right: 0,
                    bottom: 18,
                    child: Center(
                      child: Text(
                        '← / → 切换同目录图片 · Esc 关闭',
                        style: TextStyle(fontSize: 11, color: Colors.white38),
                      ),
                    ),
                  ),
                ],
              ),
      ),
    );
  }
}

class _NavButton extends StatelessWidget {
  const _NavButton({
    required this.icon,
    required this.tooltip,
    required this.enabled,
    required this.onTap,
  });

  final IconData icon;
  final String tooltip;
  final bool enabled;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: tooltip,
      child: IconButton(
        onPressed: enabled ? onTap : null,
        icon: Icon(icon, size: 28),
        color: Colors.white,
        disabledColor: Colors.white24,
        style: IconButton.styleFrom(
          backgroundColor: Colors.black.withValues(alpha: 0.55),
        ),
      ),
    );
  }
}
