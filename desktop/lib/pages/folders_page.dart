import 'dart:io';

import 'package:flutter/material.dart';

import '../api.dart';
import '../file_picker.dart';
import '../library_scope.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'work_page.dart';

class FoldersPage extends StatefulWidget {
  const FoldersPage({
    super.key,
    required this.api,
    this.scope,
    this.initialLibraryId = 0,
    this.initialPath = '',
  });

  final ApiClient api;
  final LibraryScope? scope;
  final int initialLibraryId;
  final String initialPath;

  @override
  State<FoldersPage> createState() => _FoldersPageState();
}

class _FoldersPageState extends State<FoldersPage> {
  List<Library> _libraries = const [];
  int _libId = 0;
  String _path = '';
  FolderBrowse? _data;
  bool _loading = true;
  String? _error;
  bool _libsLoading = true;

  @override
  void initState() {
    super.initState();
    _libId = widget.initialLibraryId;
    _path = widget.initialPath;
    widget.scope?.addListener(_onScope);
    _loadLibraries();
  }

  @override
  void dispose() {
    widget.scope?.removeListener(_onScope);
    super.dispose();
  }

  void _onScope() {
    if (!mounted) return;
    _applyActiveLibraries();
  }

  List<Library> get _activeLibs {
    final all = _libraries;
    final scope = widget.scope;
    if (scope == null || !scope.filtered) return all;
    return all.where((l) => scope.contains(l.id)).toList();
  }

  Future<void> _loadLibraries() async {
    setState(() => _libsLoading = true);
    try {
      final scope = widget.scope;
      final libs = scope != null && scope.libraries.isNotEmpty
          ? scope.libraries
          : await widget.api.libraries();
      if (!mounted) return;
      _libraries = libs;
      _applyActiveLibraries();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _libsLoading = false;
        _error = friendlyError(e);
        _loading = false;
      });
    }
  }

  void _applyActiveLibraries() {
    final active = _activeLibs;
    var nextId = _libId;
    var nextPath = _path;
    if (nextId == 0 || !active.any((l) => l.id == nextId)) {
      nextId = active.isNotEmpty ? active.first.id : 0;
      nextPath = '';
    }
    setState(() {
      _libsLoading = false;
      _libId = nextId;
      _path = nextPath;
    });
    if (nextId > 0) _load(nextPath);
  }

  Future<void> _load(String path) async {
    if (_libId == 0) return;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final data = await widget.api.folders(_libId, path: path);
      if (!mounted) return;
      setState(() {
        _data = data;
        _path = path;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = friendlyError(e);
        _loading = false;
      });
    }
  }

  void _goLib(int id) {
    setState(() {
      _libId = id;
      _path = '';
      _data = null;
    });
    _load('');
  }

  @override
  Widget build(BuildContext context) {
    final active = _activeLibs;
    final lib = active.where((l) => l.id == _libId).firstOrNull;
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        Row(
          crossAxisAlignment: CrossAxisAlignment.end,
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text(
                    '媒体库',
                    style: TextStyle(
                      fontSize: 11,
                      letterSpacing: 1.4,
                      color: VelaColors.dim,
                    ),
                  ),
                  const SizedBox(height: 4),
                  Row(
                    children: [
                      const Icon(
                        Icons.folder_open,
                        color: VelaColors.accent,
                        size: 24,
                      ),
                      const SizedBox(width: 8),
                      const Text(
                        '目录',
                        style: TextStyle(
                          fontSize: 26,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 4),
                  const Text(
                    '仓库内部实际目录结构（按扫描到的媒体文件生成）',
                    style: TextStyle(fontSize: 12, color: VelaColors.muted),
                  ),
                ],
              ),
            ),
            OutlinedButton.icon(
              onPressed: _libId > 0 ? () => _load(_path) : null,
              icon: const Icon(Icons.refresh, size: 15),
              label: const Text('刷新'),
              style: OutlinedButton.styleFrom(
                visualDensity: VisualDensity.compact,
              ),
            ),
          ],
        ),
        const SizedBox(height: 12),
        if (_libsLoading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (active.isEmpty)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(
              child: Text(
                '没有可浏览的媒体库，先在左侧打开至少一个媒体库',
                style: TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else ...[
          if (active.length > 1)
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final l in active)
                  InkWell(
                    onTap: () => _goLib(l.id),
                    borderRadius: BorderRadius.circular(999),
                    child: Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 14,
                        vertical: 7,
                      ),
                      decoration: BoxDecoration(
                        color: l.id == _libId
                            ? VelaColors.fg
                            : VelaColors.surface,
                        borderRadius: BorderRadius.circular(999),
                        border: Border.all(
                          color: l.id == _libId
                              ? VelaColors.fg
                              : VelaColors.line,
                        ),
                      ),
                      child: Text(
                        l.name,
                        style: TextStyle(
                          fontSize: 12,
                          color: l.id == _libId
                              ? VelaColors.bg
                              : VelaColors.muted,
                          fontWeight: l.id == _libId
                              ? FontWeight.w600
                              : FontWeight.w400,
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          const SizedBox(height: 12),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
            decoration: BoxDecoration(
              color: VelaColors.surface,
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
            ),
            child: Wrap(
              spacing: 4,
              runSpacing: 4,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                InkWell(
                  onTap: () => _load(''),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 6,
                      vertical: 3,
                    ),
                    child: Text(
                      lib?.name ?? _data?.libraryName ?? '根目录',
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.muted,
                      ),
                    ),
                  ),
                ),
                for (final seg in _data?.segments ?? const <FolderSegment>[])
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const Icon(
                        Icons.chevron_right,
                        size: 14,
                        color: VelaColors.dim,
                      ),
                      InkWell(
                        onTap: () => _load(seg.path),
                        child: Padding(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 6,
                            vertical: 3,
                          ),
                          child: Text(
                            seg.name,
                            style: const TextStyle(
                              fontSize: 12,
                              color: VelaColors.muted,
                            ),
                          ),
                        ),
                      ),
                    ],
                  ),
              ],
            ),
          ),
          const SizedBox(height: 10),
          if (_loading)
            const Padding(
              padding: EdgeInsets.all(40),
              child: Center(child: CircularProgressIndicator()),
            )
          else if (_error != null)
            ErrorRetry(message: _error!, onRetry: () => _load(_path))
          else if (_data == null ||
              (_data!.dirs.isEmpty && _data!.files.isEmpty))
            const Padding(
              padding: EdgeInsets.all(40),
              child: Center(
                child: Text(
                  '这个文件夹是空的',
                  style: TextStyle(color: VelaColors.muted),
                ),
              ),
            )
          else ...[
            if (_data!.dirs.isNotEmpty) ...[
              SectionTitle('子文件夹', hint: '${_data!.dirs.length} 个文件夹'),
              LayoutBuilder(
                builder: (context, constraints) {
                  const spacing = 12.0;
                  final cols = ((constraints.maxWidth + spacing) / (260 + spacing))
                      .floor()
                      .clamp(1, 6);
                  final width =
                      (constraints.maxWidth - spacing * (cols - 1)) / cols;
                  return Wrap(
                    spacing: spacing,
                    runSpacing: spacing,
                    children: [
                      for (final d in _data!.dirs)
                        SizedBox(
                          width: width,
                          child: _FolderCard(
                            api: widget.api,
                            dir: d,
                            onOpen: () => _load(d.path),
                            onEditCover: () => _editCover(d),
                          ),
                        ),
                    ],
                  );
                },
              ),
            ],
            if (_data!.files.isNotEmpty) ...[
              SectionTitle('影片', hint: '${_data!.files.length} 部影片'),
              LayoutBuilder(
                builder: (context, constraints) {
                  const spacing = 14.0;
                  final cols = ((constraints.maxWidth + spacing) / (150 + spacing))
                      .floor()
                      .clamp(2, 12);
                  final width =
                      (constraints.maxWidth - spacing * (cols - 1)) / cols;
                  return Wrap(
                    spacing: spacing,
                    runSpacing: 18,
                    children: [
                      for (final f in _data!.files)
                        SizedBox(
                          width: width,
                          child: _FolderFileCard(api: widget.api, file: f),
                        ),
                    ],
                  );
                },
              ),
            ],
          ],
        ],
      ],
    );
  }

  Future<void> _editCover(FolderDir dir) async {
    final changed = await showDialog<bool>(
      context: context,
      builder: (_) => _FolderCoverDialog(
        api: widget.api,
        libraryId: _libId,
        dir: dir,
      ),
    );
    if (changed == true) _load(_path);
  }
}

class _FolderCard extends StatelessWidget {
  const _FolderCard({
    required this.api,
    required this.dir,
    required this.onOpen,
    required this.onEditCover,
  });

  final ApiClient api;
  final FolderDir dir;
  final VoidCallback onOpen;
  final VoidCallback onEditCover;

  @override
  Widget build(BuildContext context) {
    return Container(
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Stack(
            children: [
              InkWell(
                onTap: onOpen,
                child: AspectRatio(
                  aspectRatio: 16 / 9,
                  child: dir.cover.isNotEmpty
                      ? VelaImage(api: api, url: dir.cover)
                      : Container(
                          color: VelaColors.surface2,
                          alignment: Alignment.center,
                          child: Icon(
                            Icons.folder_open,
                            size: 40,
                            color: VelaColors.accent.withValues(alpha: 0.6),
                          ),
                        ),
                ),
              ),
              Positioned(
                left: 8,
                top: 8,
                child: Container(
                  padding: const EdgeInsets.all(5),
                  decoration: BoxDecoration(
                    color: Colors.black.withValues(alpha: 0.65),
                    borderRadius: BorderRadius.circular(6),
                  ),
                  child: const Icon(
                    Icons.folder,
                    size: 16,
                    color: VelaColors.accent,
                  ),
                ),
              ),
              Positioned(
                right: 8,
                bottom: 8,
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 6,
                    vertical: 2,
                  ),
                  decoration: BoxDecoration(
                    color: Colors.black.withValues(alpha: 0.7),
                    borderRadius: BorderRadius.circular(4),
                  ),
                  child: Text(
                    '${dir.count} 个文件',
                    style: const TextStyle(fontSize: 11, color: VelaColors.fg),
                  ),
                ),
              ),
              Positioned(
                right: 8,
                top: 8,
                child: InkWell(
                  onTap: onEditCover,
                  borderRadius: BorderRadius.circular(999),
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 8,
                      vertical: 4,
                    ),
                    decoration: BoxDecoration(
                      color: Colors.black.withValues(alpha: 0.7),
                      borderRadius: BorderRadius.circular(999),
                      border: Border.all(color: Colors.white24),
                    ),
                    child: const Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(Icons.image, size: 12, color: Colors.white),
                        SizedBox(width: 3),
                        Text(
                          '封面',
                          style: TextStyle(fontSize: 10, color: Colors.white),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ],
          ),
          InkWell(
            onTap: onOpen,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(12, 10, 12, 10),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    dir.name,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 13,
                      fontWeight: FontWeight.w500,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    '${dir.workCount} 部作品 · ${dir.count} 个文件',
                    style: const TextStyle(
                      fontSize: 11,
                      color: VelaColors.dim,
                    ),
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _FolderFileCard extends StatelessWidget {
  const _FolderFileCard({required this.api, required this.file});
  final ApiClient api;
  final FolderFile file;

  @override
  Widget build(BuildContext context) {
    final shape = file.coverShape == 'landscape' ? 3 / 2 : 2 / 3;
    return InkWell(
      onTap: () {
        Navigator.of(context).push(
          MaterialPageRoute<void>(
            builder: (_) => WorkDetailPage(
              api: api,
              workId: file.workId,
              title: file.displayTitle,
              autoplay: true,
              initialFileId: file.fileId,
            ),
          ),
        );
      },
      borderRadius: BorderRadius.circular(4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          AspectRatio(
            aspectRatio: shape,
            child: ClipRRect(
              borderRadius: BorderRadius.circular(4),
              child: Stack(
                fit: StackFit.expand,
                children: [
                  VelaImage(api: api, url: file.poster, width: 300),
                  if (file.durationSec > 0)
                    Positioned(
                      right: 6,
                      bottom: 6,
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 5,
                          vertical: 2,
                        ),
                        decoration: BoxDecoration(
                          color: Colors.black.withValues(alpha: 0.75),
                          borderRadius: BorderRadius.circular(4),
                        ),
                        child: Text(
                          formatDuration(file.durationSec),
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.fg,
                          ),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 6),
          Text(
            file.displayTitle,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w500),
          ),
          Text(
            file.fileName,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
        ],
      ),
    );
  }
}

class _FolderCoverDialog extends StatefulWidget {
  const _FolderCoverDialog({
    required this.api,
    required this.libraryId,
    required this.dir,
  });
  final ApiClient api;
  final int libraryId;
  final FolderDir dir;

  @override
  State<_FolderCoverDialog> createState() => _FolderCoverDialogState();
}

class _FolderCoverDialogState extends State<_FolderCoverDialog> {
  List<FolderCoverCandidate> _candidates = const [];
  int _selectedWork = 0;
  bool _loading = true;
  bool _busy = false;
  String _err = '';
  String _localFile = '';

  @override
  void initState() {
    super.initState();
    _selectedWork = widget.dir.coverMode == 'work' ? widget.dir.coverWorkId : 0;
    _load();
  }

  Future<void> _load() async {
    try {
      final items = await widget.api.folderCoverCandidates(
        widget.libraryId,
        widget.dir.path,
      );
      if (!mounted) return;
      setState(() {
        _candidates = items;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _err = '读取候选失败：${friendlyError(e)}';
        _loading = false;
      });
    }
  }

  Future<void> _setWork() async {
    if (_selectedWork == 0) return;
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      await widget.api.setFolderCoverWork(
        widget.libraryId,
        widget.dir.path,
        _selectedWork,
      );
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pick() async {
    final path = await pickImageFile();
    if (path != null && mounted) setState(() => _localFile = path);
  }

  Future<void> _upload() async {
    if (_localFile.isEmpty) return;
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      await widget.api.uploadFolderCover(
        widget.libraryId,
        widget.dir.path,
        _localFile,
      );
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _clear() async {
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      await widget.api.deleteFolderCover(widget.libraryId, widget.dir.path);
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final dir = widget.dir;
    return Dialog(
      backgroundColor: VelaColors.surface,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 720, maxHeight: 720),
        child: Padding(
          padding: const EdgeInsets.all(20),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        const Text(
                          '设置文件夹封面',
                          style: TextStyle(
                            fontSize: 16,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        const SizedBox(height: 2),
                        Text(
                          dir.name,
                          style: const TextStyle(
                            fontSize: 12,
                            color: VelaColors.muted,
                          ),
                        ),
                      ],
                    ),
                  ),
                  IconButton(
                    onPressed: () => Navigator.of(context).pop(false),
                    icon: const Icon(Icons.close, size: 18),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Expanded(
                child: ListView(
                  children: [
                    if (dir.cover.isNotEmpty)
                      Container(
                        padding: const EdgeInsets.all(10),
                        margin: const EdgeInsets.only(bottom: 14),
                        decoration: BoxDecoration(
                          color: VelaColors.bg.withValues(alpha: 0.6),
                          borderRadius: BorderRadius.circular(10),
                          border: Border.all(color: Colors.white12),
                        ),
                        child: Row(
                          children: [
                            ClipRRect(
                              borderRadius: BorderRadius.circular(6),
                              child: SizedBox(
                                width: 112,
                                height: 63,
                                child: VelaImage(
                                  api: widget.api,
                                  url: dir.cover,
                                ),
                              ),
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  const Text(
                                    '当前封面',
                                    style: TextStyle(
                                      fontSize: 12,
                                      fontWeight: FontWeight.w500,
                                    ),
                                  ),
                                  Text(
                                    dir.coverMode == 'custom'
                                        ? '自定义图片'
                                        : '来自文件夹里的影片封面',
                                    style: const TextStyle(
                                      fontSize: 11,
                                      color: VelaColors.dim,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                            OutlinedButton.icon(
                              onPressed: _busy ? null : _clear,
                              icon: const Icon(Icons.delete_outline, size: 15),
                              label: const Text('清除封面'),
                              style: OutlinedButton.styleFrom(
                                foregroundColor: Colors.red.shade300,
                                side: BorderSide(color: Colors.red.shade900),
                                visualDensity: VisualDensity.compact,
                              ),
                            ),
                          ],
                        ),
                      ),
                    const Text(
                      '用文件夹里的影片封面',
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    const SizedBox(height: 8),
                    if (_loading)
                      const Padding(
                        padding: EdgeInsets.all(20),
                        child: Center(child: CircularProgressIndicator()),
                      )
                    else if (_candidates.isEmpty)
                      const Text(
                        '这个文件夹里的视频还没有可用的海报封面（先刮削出海报，或在下面上传自定义封面）。',
                        style: TextStyle(fontSize: 12, color: VelaColors.dim),
                      )
                    else
                      SizedBox(
                        height: 190,
                        child: GridView.builder(
                          gridDelegate:
                              const SliverGridDelegateWithFixedCrossAxisCount(
                                crossAxisCount: 5,
                                mainAxisSpacing: 8,
                                crossAxisSpacing: 8,
                                childAspectRatio: 0.86,
                              ),
                          itemCount: _candidates.length,
                          itemBuilder: (context, i) {
                            final c = _candidates[i];
                            final active = _selectedWork == c.workId;
                            return InkWell(
                              onTap: () =>
                                  setState(() => _selectedWork = c.workId),
                              borderRadius: BorderRadius.circular(8),
                              child: Container(
                                decoration: BoxDecoration(
                                  borderRadius: BorderRadius.circular(8),
                                  border: Border.all(
                                    color: active
                                        ? VelaColors.accent
                                        : Colors.white12,
                                    width: active ? 2 : 1,
                                  ),
                                ),
                                clipBehavior: Clip.antiAlias,
                                child: Column(
                                  crossAxisAlignment:
                                      CrossAxisAlignment.stretch,
                                  children: [
                                    Expanded(
                                      child: VelaImage(
                                        api: widget.api,
                                        url: c.poster,
                                        width: 200,
                                      ),
                                    ),
                                    Padding(
                                      padding: const EdgeInsets.all(4),
                                      child: Text(
                                        c.title,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: const TextStyle(
                                          fontSize: 10,
                                          color: VelaColors.muted,
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            );
                          },
                        ),
                      ),
                    const SizedBox(height: 8),
                    Align(
                      alignment: Alignment.centerRight,
                      child: FilledButton(
                        onPressed: _busy || _selectedWork == 0
                            ? null
                            : _setWork,
                        child: Text(_busy ? '保存中…' : '设为封面'),
                      ),
                    ),
                    const Divider(height: 28),
                    const Text(
                      '自定义封面',
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    const SizedBox(height: 8),
                    Row(
                      children: [
                        Container(
                          width: 112,
                          height: 63,
                          decoration: BoxDecoration(
                            color: VelaColors.surface2,
                            borderRadius: BorderRadius.circular(6),
                            border: Border.all(color: Colors.white12),
                          ),
                          clipBehavior: Clip.antiAlias,
                          child: _localFile.isNotEmpty
                              ? Image.file(File(_localFile), fit: BoxFit.cover)
                              : const Icon(
                                  Icons.image_outlined,
                                  color: VelaColors.dim,
                                ),
                        ),
                        const SizedBox(width: 12),
                        Expanded(
                          child: Text(
                            _localFile.isEmpty
                                ? 'JPG / PNG / WebP / GIF，≤ 16 MB；显示时按 16:9 裁切填充。'
                                : _localFile,
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        OutlinedButton.icon(
                          onPressed: _busy ? null : _pick,
                          icon: const Icon(Icons.upload, size: 15),
                          label: const Text('选择本地图片'),
                        ),
                        const SizedBox(width: 8),
                        FilledButton(
                          onPressed: _busy || _localFile.isEmpty ? null : _upload,
                          child: Text(_busy ? '上传中…' : '上传并设为封面'),
                        ),
                      ],
                    ),
                  ],
                ),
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
      ),
    );
  }
}
