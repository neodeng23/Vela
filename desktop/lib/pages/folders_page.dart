import 'dart:io';
import 'dart:math';

import 'package:flutter/material.dart';

import '../api.dart';
import '../file_picker.dart';
import '../library_scope.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'work_page.dart';
import 'series_page.dart';

class FoldersPage extends StatefulWidget {
  const FoldersPage({
    super.key,
    required this.api,
    this.scope,
    this.embedded = false,
    this.initialLibraryId = 0,
    this.initialPath = '',
    this.initialWorksMode = true,
    this.initialCategory = '',
  });

  final ApiClient api;
  final LibraryScope? scope;

  /// Shell 里的「内容」tab（顶栏由 Shell 提供）；false = 被 push 出来的
  /// 独立页：自带 Scaffold + VelaHeader（返回键）。不能靠 scope 判断——
  /// 首页分类卡片 push 时也会把 scope 传进来做库过滤。
  final bool embedded;
  final int initialLibraryId;
  final String initialPath;
  final bool initialWorksMode;
  final String initialCategory;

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
  // 内容页两种模式：影片（默认，去掉目录结构平铺影片）/ 文件夹（真实目录树）
  late bool _worksMode;
  final ScrollController _scrollCtrl = ScrollController();
  final GlobalKey<_ContentWorksState> _worksKey =
      GlobalKey<_ContentWorksState>();

  @override
  void initState() {
    super.initState();
    _libId = widget.initialLibraryId;
    _path = widget.initialPath;
    _worksMode = widget.initialWorksMode;
    widget.scope?.addListener(_onScope);
    _scrollCtrl.addListener(_onScroll);
    _loadLibraries();
  }

  @override
  void dispose() {
    widget.scope?.removeListener(_onScope);
    _scrollCtrl.removeListener(_onScroll);
    _scrollCtrl.dispose();
    super.dispose();
  }

  // 滑到底自动加载下一页（不需要手点「加载更多」）
  void _onScroll() {
    if (!_worksMode || !_scrollCtrl.hasClients) return;
    final pos = _scrollCtrl.position;
    if (pos.pixels >= pos.maxScrollExtent - 600) {
      _worksKey.currentState?.loadMore();
    }
  }

  void _onScope() {
    if (!mounted) return;
    _applyActiveLibraries();
  }

  List<Library> get _activeLibs {
    final all = _libraries;
    final scope = widget.scope;
    // 被 push 进来且指定了库（影片/剧集面包屑的库名）：只显示该库，等同
    // web 的 selectOnly(libId)——混库里才会出现分类标签而不是一级库选择。
    if (scope == null && widget.initialLibraryId > 0) {
      return all.where((l) => l.id == widget.initialLibraryId).toList();
    }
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
      if (widget.initialCategory.isNotEmpty && widget.initialLibraryId > 0) {
        widget.scope?.selectOnly(widget.initialLibraryId);
      }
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
    final body = _buildScroll(context);
    if (widget.embedded) return body; // Shell 的内容 tab：顶栏由 Shell 提供
    // 被 push 出来的独立页：补上带返回键的页头，否则整页没有出口
    return Scaffold(
      body: Column(
        children: [
          const VelaHeader(title: '内容', leading: VelaBackButton()),
          Expanded(child: body),
        ],
      ),
    );
  }

  Widget _buildScroll(BuildContext context) {
    final active = _activeLibs;
    final lib = active.where((l) => l.id == _libId).firstOrNull;
    final showBody = !_libsLoading && active.isNotEmpty;
    return CustomScrollView(
      controller: _scrollCtrl,
      slivers: [
        SliverPadding(
          padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
          sliver: SliverList(
            delegate: SliverChildListDelegate([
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
                        const Row(
                          children: [
                            Icon(
                              Icons.folder_open,
                              color: VelaColors.accent,
                              size: 24,
                            ),
                            SizedBox(width: 8),
                            const Text(
                              '内容',
                              style: TextStyle(
                                fontSize: 26,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 4),
                        Text(
                          _worksMode
                              ? '去掉目录结构，直接平铺影片；支持排序、随机与标签筛选'
                              : '仓库内部实际目录结构（按扫描到的媒体文件生成）',
                          style: const TextStyle(
                            fontSize: 12,
                            color: VelaColors.muted,
                          ),
                        ),
                      ],
                    ),
                  ),
                  Container(
                    decoration: BoxDecoration(
                      color: VelaColors.surface,
                      borderRadius: BorderRadius.circular(999),
                      border: Border.all(color: VelaColors.line),
                    ),
                    padding: const EdgeInsets.all(3),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        _modeBtn('影片', _worksMode, () {
                          setState(() => _worksMode = true);
                        }),
                        _modeBtn('文件夹', !_worksMode, () {
                          setState(() => _worksMode = false);
                          _load(_path);
                        }),
                      ],
                    ),
                  ),
                  if (!_worksMode) ...[
                    const SizedBox(width: 8),
                    OutlinedButton.icon(
                      onPressed: _libId > 0 ? () => _load(_path) : null,
                      icon: const Icon(Icons.refresh, size: 15),
                      label: const Text('刷新'),
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                    ),
                  ],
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
              ],
            ]),
          ),
        ),
        if (showBody)
          SliverPadding(
            padding: const EdgeInsets.symmetric(horizontal: 24),
            sliver: _worksMode
                ? _ContentWorks(
                    key: _worksKey,
                    api: widget.api,
                    libId: _libId,
                    libKind: lib?.kind ?? '',
                    singleLibrary: active.length == 1,
                    initialCategory: widget.initialCategory,
                  )
                : SliverList(
                    delegate: SliverChildListDelegate([
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 12,
                          vertical: 8,
                        ),
                        decoration: BoxDecoration(
                          color: VelaColors.surface,
                          borderRadius: BorderRadius.circular(10),
                          border: Border.all(
                            color: Colors.white.withValues(alpha: 0.06),
                          ),
                        ),
                        child: Wrap(
                          spacing: 4,
                          runSpacing: 4,
                          crossAxisAlignment: WrapCrossAlignment.center,
                          children: [
                            if (_path.isNotEmpty)
                              OutlinedButton.icon(
                                onPressed: () {
                                  final idx = _path.lastIndexOf('/');
                                  _load(idx > 0 ? _path.substring(0, idx) : '');
                                },
                                icon: const Icon(Icons.arrow_upward, size: 13),
                                label: const Text('返回上一级'),
                                style: OutlinedButton.styleFrom(
                                  visualDensity: VisualDensity.compact,
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                  ),
                                  textStyle: const TextStyle(fontSize: 12),
                                ),
                              ),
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
                            for (final seg
                                in _data?.segments ?? const <FolderSegment>[])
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
                        ErrorRetry(
                          message: _error!,
                          onRetry: () => _load(_path),
                        )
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
                          SectionTitle(
                            '子文件夹',
                            hint: '${_data!.dirs.length} 个文件夹',
                          ),
                          LayoutBuilder(
                            builder: (context, constraints) {
                              const spacing = 12.0;
                              final cols =
                                  ((constraints.maxWidth + spacing) /
                                          (260 + spacing))
                                      .floor()
                                      .clamp(1, 6);
                              final width =
                                  (constraints.maxWidth -
                                      spacing * (cols - 1)) /
                                  cols;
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
                          SectionTitle(
                            '影片',
                            hint: '${_data!.files.length} 部影片',
                          ),
                          LayoutBuilder(
                            builder: (context, constraints) {
                              const spacing = 14.0;
                              final cols =
                                  ((constraints.maxWidth + spacing) /
                                          (150 + spacing))
                                      .floor()
                                      .clamp(2, 12);
                              final width =
                                  (constraints.maxWidth -
                                      spacing * (cols - 1)) /
                                  cols;
                              return Wrap(
                                spacing: spacing,
                                runSpacing: 18,
                                children: [
                                  for (final f in _data!.files)
                                    SizedBox(
                                      width: width,
                                      child: _FolderFileCard(
                                        api: widget.api,
                                        file: f,
                                      ),
                                    ),
                                ],
                              );
                            },
                          ),
                        ],
                      ],
                    ]),
                  ),
          ),
        const SliverToBoxAdapter(child: SizedBox(height: 40)),
      ],
    );
  }

  Widget _modeBtn(String label, bool active, VoidCallback onTap) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        height: 30,
        padding: const EdgeInsets.symmetric(horizontal: 14),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: active ? VelaColors.fg : null,
          borderRadius: BorderRadius.circular(999),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            color: active ? VelaColors.bg : VelaColors.muted,
            fontWeight: active ? FontWeight.w600 : FontWeight.w400,
          ),
        ),
      ),
    );
  }

  Future<void> _editCover(FolderDir dir) async {
    final changed = await showAppDialog<bool>(
      context: context,
      builder: (_) =>
          _FolderCoverDialog(api: widget.api, libraryId: _libId, dir: dir),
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
                    style: const TextStyle(fontSize: 11, color: VelaColors.dim),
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
                          onPressed: _busy || _localFile.isEmpty
                              ? null
                              : _upload,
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

/// 内容 · 影片模式：平铺所选媒体库的影片，支持排序（含带种子的随机：刷新换
/// 一批）与标签筛选（无码破解固定在最左第一个）。

/// 标签多选区：默认最多两行，超出时显示展开/收起箭头。
class _CollapsibleTagWrap extends StatefulWidget {
  const _CollapsibleTagWrap({required this.chips});

  final List<Widget> chips;

  @override
  State<_CollapsibleTagWrap> createState() => _CollapsibleTagWrapState();
}

class _CollapsibleTagWrapState extends State<_CollapsibleTagWrap> {
  static const double _gap = 6;

  bool _expanded = false;
  bool _overflow = false;
  double? _collapsedHeight;
  double? _lastWidth;
  final GlobalKey _wrapKey = GlobalKey();
  final GlobalKey _firstChipKey = GlobalKey();

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _measure());
  }

  @override
  void didUpdateWidget(covariant _CollapsibleTagWrap oldWidget) {
    super.didUpdateWidget(oldWidget);
    WidgetsBinding.instance.addPostFrameCallback((_) => _measure());
  }

  void _measure() {
    if (!mounted) return;
    final chipBox =
        _firstChipKey.currentContext?.findRenderObject() as RenderBox?;
    final wrapBox = _wrapKey.currentContext?.findRenderObject() as RenderBox?;
    if (chipBox == null || wrapBox == null) return;
    final collapsed = chipBox.size.height * 2 + _gap;
    final overflow = wrapBox.size.height > collapsed + 1;
    if (overflow != _overflow || collapsed != _collapsedHeight) {
      setState(() {
        _overflow = overflow;
        _collapsedHeight = collapsed;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        // 宽度变了（窗口 resize / 布局变化）才重新测；父级任意 setState 引起的
        // 重建不再每帧调度 post-frame 回调。
        if (constraints.maxWidth != _lastWidth) {
          _lastWidth = constraints.maxWidth;
          WidgetsBinding.instance.addPostFrameCallback((_) => _measure());
        }
        final wrap = Wrap(
          key: _wrapKey,
          spacing: _gap,
          runSpacing: _gap,
          children: [
            for (var i = 0; i < widget.chips.length; i++)
              i == 0
                  ? KeyedSubtree(key: _firstChipKey, child: widget.chips[i])
                  : widget.chips[i],
          ],
        );
        final collapsedHeight = _collapsedHeight;
        final clip = !_expanded && _overflow && collapsedHeight != null;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (clip)
              SizedBox(
                height: collapsedHeight,
                width: double.infinity,
                child: ClipRect(
                  child: OverflowBox(
                    alignment: Alignment.topLeft,
                    minWidth: constraints.maxWidth,
                    maxWidth: constraints.maxWidth,
                    minHeight: 0,
                    maxHeight: double.infinity,
                    child: wrap,
                  ),
                ),
              )
            else
              wrap,
            if (_overflow)
              Padding(
                padding: const EdgeInsets.only(top: 2),
                child: Center(
                  child: Tooltip(
                    message: _expanded ? '收起标签' : '展开全部标签',
                    child: InkWell(
                      onTap: () => setState(() => _expanded = !_expanded),
                      borderRadius: BorderRadius.circular(999),
                      child: Container(
                        height: 24,
                        width: 48,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          borderRadius: BorderRadius.circular(999),
                          border: Border.all(color: VelaColors.line),
                        ),
                        child: Icon(
                          _expanded
                              ? Icons.keyboard_arrow_up
                              : Icons.keyboard_arrow_down,
                          size: 16,
                          color: VelaColors.muted,
                        ),
                      ),
                    ),
                  ),
                ),
              ),
          ],
        );
      },
    );
  }
}

class _ContentWorks extends StatefulWidget {
  const _ContentWorks({
    super.key,
    required this.api,
    required this.libId,
    required this.libKind,
    this.singleLibrary = false,
    this.initialCategory = '',
  });

  final ApiClient api;
  final int libId;
  final String libKind;
  final bool singleLibrary;
  final String initialCategory;

  @override
  State<_ContentWorks> createState() => _ContentWorksState();
}

class _ContentWorksState extends State<_ContentWorks> {
  static const _allSorts = <(String, String)>[
    ('recent', '最近更新'),
    ('added', '入库时间'),
    ('release', '发行时间'),
    ('title', '标题'),
    ('year', '年份'),
    ('rating', '评分'),
    ('duration', '时长'),
    ('watched', '观看时长'),
    ('climax', '高潮次数'),
    ('random', '随机'),
  ];

  String _sort = 'random';
  String _order = 'desc';
  int _seed = Random().nextInt(99999) + 1;
  final Set<int> _tagIds = <int>{};
  String _category = '';
  List<LibraryCategory> _categories = const [];
  final List<WorkCard> _items = [];
  List<Tag> _tags = const [];
  int _total = 0;
  int _page = 1;
  bool _loading = true;
  bool _loadingMore = false;
  bool _hasMore = false;
  String? _error;

  List<(String, String)> get _sorts => _allSorts
      .where((s) => !(s.$1 == 'climax' && widget.libKind == 'mixed'))
      .toList();

  bool get _showCategories =>
      widget.libKind == 'mixed' &&
      (widget.singleLibrary || widget.initialCategory.isNotEmpty);

  @override
  void initState() {
    super.initState();
    _category = widget.initialCategory;
    _loadTags();
    _loadCategories();
    _load(reset: true);
  }

  Future<void> _loadCategories() async {
    if (!_showCategories) {
      if (_categories.isNotEmpty && mounted)
        setState(() => _categories = const []);
      return;
    }
    try {
      final list = await widget.api.categories(widget.libId);
      if (!mounted) return;
      setState(() => _categories = list);
    } catch (_) {
      // 分类取不到不影响影片列表
    }
  }

  @override
  void didUpdateWidget(covariant _ContentWorks oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.libId != widget.libId ||
        oldWidget.libKind != widget.libKind ||
        oldWidget.singleLibrary != widget.singleLibrary) {
      _tagIds.clear();
      _category = '';
      _categories = const [];
      _items.clear();
      _total = 0;
      _loadTags();
      _loadCategories();
      _load(reset: true);
    }
  }

  /// 父页面滚动到底部时调用：自动加载下一页。
  void loadMore() {
    if (_loading || _loadingMore || !_hasMore) return;
    _load();
  }

  Future<void> _loadTags() async {
    try {
      final list = await widget.api.tags(libraryId: widget.libId);
      if (!mounted) return;
      list.sort((a, b) {
        final pa = a.name == '无码破解' ? 0 : 1;
        final pb = b.name == '无码破解' ? 0 : 1;
        if (pa != pb) return pa - pb;
        return b.workCount.compareTo(a.workCount);
      });
      setState(() => _tags = list);
    } catch (_) {
      // 标签列表取不到不影响影片列表
    }
  }

  Future<void> _load({bool reset = false}) async {
    if (widget.libId == 0) return;
    if (reset) {
      setState(() {
        _loading = true;
        _error = null;
        _page = 1;
      });
    } else {
      if (_loadingMore || !_hasMore) return;
      setState(() => _loadingMore = true);
    }
    try {
      final page = reset ? 1 : _page + 1;
      final data = await widget.api.works(
        libraryIds: {widget.libId},
        sort: _sort,
        seed: _sort == 'random' ? _seed : null,
        tagIds: _tagIds,
        category: _category.isEmpty ? null : _category,
        page: page,
        limit: 120,
        order: _sort == 'random' ? '' : _order,
      );
      if (!mounted) return;
      setState(() {
        if (reset) {
          _items
            ..clear()
            ..addAll(data.items);
        } else {
          _items.addAll(data.items);
        }
        _page = page;
        _total = data.total;
        _hasMore = _items.length < data.total;
        _loading = false;
        _loadingMore = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = '$e';
        _loading = false;
        _loadingMore = false;
      });
    }
  }

  void _refresh() {
    if (_sort == 'random') {
      _seed = Random().nextInt(99999) + 1;
    }
    _load(reset: true);
  }

  void _openWork(WorkCard w) {
    // 返回时不刷新列表：随机种子已固定，重拉会换一批影片、也丢滚动位置。
    // 剧集卡进剧集详情页：剧集作品本身没有媒体源。
    Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => w.isSeries
            ? SeriesPage(api: widget.api, seriesId: w.id, title: w.title)
            : WorkDetailPage(api: widget.api, workId: w.id, title: w.title),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return SliverMainAxisGroup(
      slivers: [
        SliverToBoxAdapter(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Wrap(
                spacing: 10,
                runSpacing: 8,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  Container(
                    height: 34,
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    decoration: BoxDecoration(
                      color: VelaColors.surface,
                      borderRadius: BorderRadius.circular(999),
                      border: Border.all(color: VelaColors.line),
                    ),
                    child: DropdownButtonHideUnderline(
                      child: DropdownButton<String>(
                        value: _sort,
                        isDense: true,
                        dropdownColor: VelaColors.surface,
                        style: const TextStyle(
                          fontSize: 12,
                          color: VelaColors.muted,
                        ),
                        iconSize: 16,
                        items: [
                          for (final s in _sorts)
                            DropdownMenuItem(value: s.$1, child: Text(s.$2)),
                        ],
                        onChanged: (v) {
                          if (v == null) return;
                          setState(() => _sort = v);
                          _load(reset: true);
                        },
                      ),
                    ),
                  ),
                  if (_sort != 'random')
                    OutlinedButton.icon(
                      onPressed: () {
                        setState(
                          () => _order = _order == 'asc' ? 'desc' : 'asc',
                        );
                        _load(reset: true);
                      },
                      icon: Icon(
                        _order == 'asc'
                            ? Icons.arrow_upward
                            : Icons.arrow_downward,
                        size: 14,
                      ),
                      label: Text(_order == 'asc' ? '升序' : '降序'),
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                    ),
                  OutlinedButton.icon(
                    onPressed: _refresh,
                    icon: const Icon(Icons.refresh, size: 15),
                    label: const Text('刷新'),
                    style: OutlinedButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                    ),
                  ),
                  Text(
                    '共 $_total 部',
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ],
              ),
              if (_showCategories && _categories.isNotEmpty) ...[
                const SizedBox(height: 10),
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: [
                    _tagChip('全部', _category.isEmpty, () {
                      if (_category.isEmpty) return;
                      setState(() => _category = '');
                      _load(reset: true);
                    }),
                    for (final c in _categories)
                      _tagChip(
                        c.workCount > 0 ? '${c.label} ${c.workCount}' : c.label,
                        _category == c.path,
                        () {
                          if (_category == c.path) return;
                          setState(() => _category = c.path);
                          _load(reset: true);
                        },
                      ),
                  ],
                ),
              ],
              if (_tags.isNotEmpty) ...[
                const SizedBox(height: 10),
                _CollapsibleTagWrap(
                  chips: [
                    _tagChip('全部标签', _tagIds.isEmpty, () {
                      if (_tagIds.isEmpty) return;
                      setState(() => _tagIds.clear());
                      _load(reset: true);
                    }),
                    for (final t in _tags)
                      _tagChip(
                        t.workCount > 0 ? '${t.name} ${t.workCount}' : t.name,
                        _tagIds.contains(t.id),
                        () {
                          setState(() {
                            if (!_tagIds.remove(t.id)) _tagIds.add(t.id);
                          });
                          _load(reset: true);
                        },
                        accent: t.name == '无码破解' && !_tagIds.contains(t.id),
                      ),
                  ],
                ),
              ],
              const SizedBox(height: 12),
            ],
          ),
        ),
        if (_loading)
          const SliverToBoxAdapter(
            child: Padding(
              padding: EdgeInsets.all(40),
              child: Center(child: CircularProgressIndicator()),
            ),
          )
        else if (_error != null)
          SliverToBoxAdapter(
            child: ErrorRetry(
              message: _error!,
              onRetry: () => _load(reset: true),
            ),
          )
        else if (_items.isEmpty)
          const SliverToBoxAdapter(
            child: Padding(
              padding: EdgeInsets.all(40),
              child: Center(
                child: Text(
                  '这里还没有内容',
                  style: TextStyle(color: VelaColors.muted),
                ),
              ),
            ),
          )
        else ...[
          PosterGridSliver(api: widget.api, items: _items, onTap: _openWork),
          if (_hasMore)
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.only(top: 4, bottom: 12),
                child: Center(
                  child: OutlinedButton(
                    onPressed: _loadingMore ? null : () => _load(),
                    child: Text(_loadingMore ? '加载中…' : '加载更多'),
                  ),
                ),
              ),
            ),
        ],
      ],
    );
  }

  Widget _tagChip(
    String label,
    bool active,
    VoidCallback onTap, {
    bool accent = false,
  }) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 5),
        decoration: BoxDecoration(
          color: active ? VelaColors.fg : null,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: active
                ? VelaColors.fg
                : accent
                ? VelaColors.accent.withValues(alpha: 0.45)
                : VelaColors.line,
          ),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            color: active
                ? VelaColors.bg
                : accent
                ? VelaColors.accent
                : VelaColors.muted,
            fontWeight: active ? FontWeight.w600 : FontWeight.w400,
          ),
        ),
      ),
    );
  }
}
