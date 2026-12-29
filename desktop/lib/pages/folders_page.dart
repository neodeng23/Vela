import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:flutter/material.dart';

import '../api.dart';
import '../file_picker.dart';
import '../library_scope.dart';
import '../models.dart';
import '../shell_navigation.dart';
import '../theme.dart';
import '../widgets.dart';
import 'work_page.dart';
import 'series_page.dart';
import '../tag_filter.dart';

class FoldersPage extends StatefulWidget {
  const FoldersPage({
    super.key,
    required this.api,
    this.scope,
    this.initialLibraryId = 0,
    this.initialPath = '',
    this.initialWorksMode = true,
    this.initialCategory = '',
  });

  final ApiClient api;
  final LibraryScope? scope;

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
  final ScrollController _worksScrollCtrl = ScrollController();
  final ScrollController _folderScrollCtrl = ScrollController();
  late final _ContentWorksController _worksCtrl = _ContentWorksController(
    widget.api,
  );
  final TextEditingController _searchCtrl = TextEditingController();
  Timer? _searchTimer;
  bool _selecting = false;
  final Set<int> _selectedIds = <int>{};
  bool _deleting = false;
  bool _moving = false;
  int _targetLib = 0;
  LibraryScope? _boundScope;
  bool _started = false;
  bool _isVisible = true;
  bool _scopeDirty = false;

  @override
  void initState() {
    super.initState();
    _libId = widget.initialLibraryId;
    _path = widget.initialPath;
    _worksMode = widget.initialWorksMode;
    _worksScrollCtrl.addListener(_onWorksScroll);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final effective = widget.scope ?? LibraryScopeScope.maybeOf(context);
    if (!identical(effective, _boundScope)) {
      _boundScope?.removeListener(_onScope);
      _boundScope = effective;
      effective?.addListener(_onScope);
    }
    final vis = TabVisibilityScope.isVisibleOf(context);
    _isVisible = vis;
    if (vis && _scopeDirty) {
      _scopeDirty = false;
      if (widget.initialLibraryId == 0 && mounted) {
        _applyActiveLibraries(force: true);
      }
    }
    if (!_started) {
      _started = true;
      // 指定 initialLibraryId 时用页面局部单库覆盖，不修改全局筛选。
      _loadLibraries();
    }
  }

  @override
  void dispose() {
    _boundScope?.removeListener(_onScope);
    _searchTimer?.cancel();
    _searchCtrl.dispose();
    _worksScrollCtrl.removeListener(_onWorksScroll);
    _worksScrollCtrl.dispose();
    _folderScrollCtrl.dispose();
    _worksCtrl.dispose();
    super.dispose();
  }

  // 滑到底自动加载下一页（不需要手点「加载更多」）
  void _onWorksScroll() {
    if (!_worksMode || !_worksScrollCtrl.hasClients) return;
    final pos = _worksScrollCtrl.position;
    if (pos.pixels >= pos.maxScrollExtent - 600) {
      _worksCtrl.loadMore();
    }
  }

  void _onScope() {
    if (!mounted || widget.initialLibraryId > 0) return;
    if (!_isVisible) {
      _scopeDirty = true;
      return;
    }
    _applyActiveLibraries();
  }

  List<Library> get _activeLibs {
    final all = _libraries;
    if (widget.initialLibraryId > 0) {
      return all.where((l) => l.id == widget.initialLibraryId).toList();
    }
    final scope = _boundScope;
    if (scope == null || !scope.filtered) return all;
    return all.where((l) => scope.contains(l.id)).toList();
  }

  String get _currentLibKind {
    final active = _activeLibs;
    return active.where((l) => l.id == _libId).firstOrNull?.kind ?? '';
  }

  Future<void> _loadLibraries() async {
    setState(() => _libsLoading = true);
    try {
      final scope = _boundScope;
      final libs = scope != null && scope.libraries.isNotEmpty
          ? scope.libraries
          : await widget.api.libraries();
      if (!mounted) return;
      setState(() => _libraries = libs);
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

  void _applyActiveLibraries({bool force = false}) {
    if (!mounted) return;
    final active = _activeLibs;
    var nextId = _libId;
    var nextPath = _path;
    if (nextId == 0 || !active.any((l) => l.id == nextId)) {
      nextId = active.isNotEmpty ? active.first.id : 0;
      nextPath = '';
    }
    final libChanged = nextId != _libId;
    final needFolderLoad = libChanged || (nextId > 0 && _data == null);
    setState(() {
      _libsLoading = false;
      _libId = nextId;
      _path = nextPath;
    });
    if (nextId > 0 && (needFolderLoad || force)) {
      _load(nextPath);
    }
    _syncWorksController();
  }

  void _syncWorksController() {
    if (!mounted || _libId == 0) return;
    final prevQuery = _worksCtrl.query;
    _worksCtrl.ensureConfigured(
      libId: _libId,
      libKind: _currentLibKind,
      singleLibrary: _activeLibs.length == 1,
      initialCategory: widget.initialCategory,
      loadNow: _worksMode,
    );
    if (_worksCtrl.query != prevQuery && _searchCtrl.text != _worksCtrl.query) {
      _searchTimer?.cancel();
      _searchCtrl.text = _worksCtrl.query;
    }
  }

  void _setWorksMode(bool v) {
    if (_worksMode == v) return;
    setState(() => _worksMode = v);
    if (v) {
      _syncWorksController();
    } else if (_libId > 0) {
      _load(_path);
    }
  }

  void _onSearchChanged(String v) {
    _searchTimer?.cancel();
    _searchTimer = Timer(const Duration(milliseconds: 350), () {
      if (!mounted) return;
      _worksCtrl.setQuery(v.trim());
    });
  }

  void _toggleSelecting() {
    setState(() {
      _selecting = !_selecting;
      _selectedIds.clear();
    });
  }

  void _toggleSelectItem(WorkCard item, {bool enterSelecting = false}) {
    setState(() {
      if (enterSelecting) _selecting = true;
      if (!_selectedIds.remove(item.id)) _selectedIds.add(item.id);
    });
  }

  Future<void> _deleteSelected() async {
    if (_selectedIds.isEmpty) return;
    final ok = await confirmAction(
      context,
      title: '删除作品',
      message:
          '将删除选中的 ${_selectedIds.length} 部作品的媒体文件。\n115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() => _deleting = true);
    var failed = 0;
    final ids = _selectedIds.toList();
    try {
      final res = await widget.api.batchWorks(action: 'delete', workIds: ids);
      final map = asMap(res);
      failed = asInt(map['failed']);
      if (failed == 0 && map['results'] is List) {
        for (final r in asMapList(map['results'])) {
          if (!asBool(r['ok'])) failed++;
        }
      }
    } catch (_) {
      failed = ids.length;
    }
    if (!mounted) return;
    setState(() {
      _deleting = false;
      _selecting = false;
      _selectedIds.clear();
    });
    showSnack(context, failed == 0 ? '已删除' : '删除完成，$failed 部失败');
    _worksCtrl.load(reset: true);
  }

  Future<void> _moveSelected() async {
    if (_selectedIds.isEmpty) return;
    if (_targetLib == 0) {
      showSnack(context, '先选择目标媒体库');
      return;
    }
    final target = _libraries.where((l) => l.id == _targetLib).firstOrNull;
    final ok = await confirmAction(
      context,
      title: '批量移动',
      message:
          '把选中的 ${_selectedIds.length} 部作品的全部媒体文件移动到「${target?.name ?? _targetLib}」根目录？',
      confirmLabel: '移动',
    );
    if (!ok || !mounted) return;
    setState(() => _moving = true);
    var failed = 0;
    final ids = _selectedIds.toList();
    try {
      final res = await widget.api.batchWorks(
        action: 'move',
        workIds: ids,
        targetLibraryId: _targetLib,
      );
      final map = asMap(res);
      failed = asInt(map['failed']);
      if (failed == 0 && map['results'] is List) {
        for (final r in asMapList(map['results'])) {
          if (!asBool(r['ok'])) failed++;
        }
      }
    } catch (_) {
      failed = ids.length;
    }
    if (!mounted) return;
    setState(() {
      _moving = false;
      if (failed == 0) {
        _selecting = false;
        _selectedIds.clear();
      }
    });
    showSnack(context, failed == 0 ? '已移动' : '移动完成，$failed 部失败');
    _worksCtrl.load(reset: true);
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
    _syncWorksController();
  }

  void _openWork(WorkCard w) {
    // 返回时不刷新列表：随机种子已固定，重拉会换一批影片、也丢滚动位置。
    // 剧集卡进剧集详情页：剧集作品本身没有媒体源。
    Navigator.of(context).push(
      velaPageRoute<void>(
        builder: (_) => w.isSeries
            ? SeriesPage(api: widget.api, seriesId: w.id, title: w.title)
            : WorkDetailPage(api: widget.api, workId: w.id, title: w.title),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return IndexedStack(
      index: _worksMode ? 0 : 1,
      children: [
        _buildWorksScrollView(context),
        _buildFoldersScrollView(context),
      ],
    );
  }

  List<Widget> _headerSlivers() {
    final active = _activeLibs;
    return [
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
                      _modeBtn(
                        '影片',
                        _worksMode,
                        () => _setWorksMode(true),
                      ),
                      _modeBtn(
                        '文件夹',
                        !_worksMode,
                        () => _setWorksMode(false),
                      ),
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
    ];
  }

  Widget _buildWorksScrollView(BuildContext context) {
    final showBody = !_libsLoading && _activeLibs.isNotEmpty;
    return CustomScrollView(
      controller: _worksScrollCtrl,
      slivers: [
        ..._headerSlivers(),
        if (showBody)
          ListenableBuilder(
            listenable: _worksCtrl,
            builder: (context, _) => SliverPadding(
              padding: const EdgeInsets.symmetric(horizontal: 24),
              sliver: _buildWorksSliver(),
            ),
          ),
        const SliverToBoxAdapter(child: SizedBox(height: 40)),
      ],
    );
  }

  Widget _buildFoldersScrollView(BuildContext context) {
    final active = _activeLibs;
    final lib = active.where((l) => l.id == _libId).firstOrNull;
    final showBody = !_libsLoading && active.isNotEmpty;
    return CustomScrollView(
      controller: _folderScrollCtrl,
      slivers: [
        ..._headerSlivers(),
        if (showBody)
          SliverPadding(
            padding: const EdgeInsets.symmetric(horizontal: 24),
            sliver: _folderBodySliver(lib),
          ),
        const SliverToBoxAdapter(child: SizedBox(height: 40)),
      ],
    );
  }

  Widget _folderBodySliver(Library? lib) {
    return SliverList(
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
    );
  }

  Widget _buildWorksSliver() {
    final c = _worksCtrl;
    final targetLibId = _libraries.any((l) => l.id == _targetLib)
        ? _targetLib
        : null;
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
                        value: c.sort,
                        isDense: true,
                        dropdownColor: VelaColors.surface,
                        style: const TextStyle(
                          fontSize: 12,
                          color: VelaColors.muted,
                        ),
                        iconSize: 16,
                        items: [
                          for (final s in c.sorts)
                            DropdownMenuItem(value: s.$1, child: Text(s.$2)),
                        ],
                        onChanged: (v) {
                          if (v != null) c.setSort(v);
                        },
                      ),
                    ),
                  ),
                  if (c.sort != 'random')
                    OutlinedButton.icon(
                      onPressed: c.toggleOrder,
                      icon: Icon(
                        c.order == 'asc'
                            ? Icons.arrow_upward
                            : Icons.arrow_downward,
                        size: 14,
                      ),
                      label: Text(c.order == 'asc' ? '升序' : '降序'),
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                    ),
                  OutlinedButton.icon(
                    onPressed: c.refresh,
                    icon: const Icon(Icons.refresh, size: 15),
                    label: const Text('刷新'),
                    style: OutlinedButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                    ),
                  ),
                  _filterTabs('收藏', c.favorite, const [
                    ('', '全部'),
                    ('1', '已收藏'),
                    ('0', '未收藏'),
                  ], c.pickFavorite),
                  _filterTabs('已看', c.watched, const [
                    ('', '全部'),
                    ('1', '已看'),
                    ('0', '未看'),
                  ], c.pickWatched),
                  SizedBox(
                    width: 240,
                    child: ValueListenableBuilder<TextEditingValue>(
                      valueListenable: _searchCtrl,
                      builder: (context, value, _) => TextField(
                        key: const ValueKey('folders-works-search'),
                        controller: _searchCtrl,
                        onChanged: _onSearchChanged,
                        style: const TextStyle(fontSize: 13),
                        decoration: InputDecoration(
                          isDense: true,
                          prefixIcon: const Icon(Icons.search, size: 17),
                          prefixIconConstraints: const BoxConstraints(
                            minWidth: 32,
                            minHeight: 32,
                          ),
                          hintText: '搜索标题 / 番号 / 演员',
                          suffixIcon: value.text.isEmpty
                              ? null
                              : IconButton(
                                  icon: const Icon(Icons.close, size: 15),
                                  onPressed: () {
                                    _searchTimer?.cancel();
                                    _searchCtrl.clear();
                                    _worksCtrl.setQuery('');
                                  },
                                ),
                          suffixIconConstraints: const BoxConstraints(
                            minWidth: 32,
                            minHeight: 32,
                          ),
                        ),
                      ),
                    ),
                  ),
                  OutlinedButton.icon(
                    key: const ValueKey('folders-batch-toggle'),
                    onPressed: _toggleSelecting,
                    icon: Icon(
                      _selecting ? Icons.close : Icons.checklist,
                      size: 15,
                    ),
                    label: Text(_selecting ? '退出批量' : '批量选择'),
                    style: OutlinedButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                    ),
                  ),
                  Text(
                    '共 ${c.total} 部',
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ],
              ),
              if (_selecting) ...[
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  runSpacing: 6,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    Text(
                      '已选 ${_selectedIds.length} 项',
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.muted,
                      ),
                    ),
                    TextButton(
                      onPressed: () => setState(
                        () => _selectedIds.addAll(
                          _worksCtrl.items.map((e) => e.id),
                        ),
                      ),
                      style: TextButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('全选当前'),
                    ),
                    TextButton(
                      onPressed: () => setState(_selectedIds.clear),
                      style: TextButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('清空'),
                    ),
                    DropdownButton<int>(
                      value: targetLibId,
                      hint: const Text('目标库', style: TextStyle(fontSize: 12)),
                      dropdownColor: VelaColors.surface2,
                      underline: const SizedBox.shrink(),
                      isDense: true,
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.fg,
                      ),
                      items: [
                        for (final l in _libraries)
                          DropdownMenuItem(value: l.id, child: Text(l.name)),
                      ],
                      onChanged: (v) => setState(() => _targetLib = v ?? 0),
                    ),
                    OutlinedButton(
                      key: const ValueKey('folders-batch-move'),
                      onPressed: _moving || _selectedIds.isEmpty
                          ? null
                          : _moveSelected,
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: Text(_moving ? '移动中…' : '批量移动'),
                    ),
                    FilledButton.icon(
                      key: const ValueKey('folders-batch-delete'),
                      onPressed: _deleting || _moving || _selectedIds.isEmpty
                          ? null
                          : _deleteSelected,
                      style: FilledButton.styleFrom(
                        backgroundColor: Colors.red.shade700,
                        visualDensity: VisualDensity.compact,
                      ),
                      icon: const Icon(Icons.delete_outline, size: 15),
                      label: Text(_deleting ? '删除中…' : '删除所选'),
                    ),
                  ],
                ),
              ],
              if (c.showCategories && c.categories.isNotEmpty) ...[
                const SizedBox(height: 10),
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: [
                    _tagChip('全部', c.category.isEmpty, () {
                      c.pickCategory('');
                    }),
                    for (final cat in c.categories)
                      _tagChip(
                        cat.workCount > 0
                            ? '${cat.label} ${cat.workCount}'
                            : cat.label,
                        c.category == cat.path,
                        () => c.pickCategory(cat.path),
                      ),
                  ],
                ),
              ],
              if (c.tags.isNotEmpty) ...[
                const SizedBox(height: 10),
                ContentTagBar(
                  tags: c.tags,
                  selectedIds: c.tagIds,
                  onClear: c.clearTags,
                  onToggle: c.toggleTag,
                ),
              ],
              const SizedBox(height: 12),
            ],
          ),
        ),
        if (c.loading)
          const SliverToBoxAdapter(
            child: Padding(
              padding: EdgeInsets.all(40),
              child: Center(child: CircularProgressIndicator()),
            ),
          )
        else if (c.error != null)
          SliverToBoxAdapter(
            child: ErrorRetry(
              message: c.error!,
              onRetry: () => c.load(reset: true),
            ),
          )
        else if (c.items.isEmpty)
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
          PosterGridSliver(
            api: widget.api,
            items: c.items,
            selecting: _selecting,
            selectedIds: _selectedIds,
            onLongPress: (item) =>
                _toggleSelectItem(item, enterSelecting: true),
            onTap: (w) {
              if (_selecting) {
                _toggleSelectItem(w);
              } else {
                _openWork(w);
              }
            },
          ),
          if (c.hasMore)
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.only(top: 4, bottom: 12),
                child: Center(
                  child: OutlinedButton(
                    onPressed: c.loadingMore ? null : () => c.load(),
                    child: Text(c.loadingMore ? '加载中…' : '加载更多'),
                  ),
                ),
              ),
            ),
        ],
      ],
    );
  }

  Widget _filterTabs(
    String label,
    String value,
    List<(String, String)> options,
    ValueChanged<String> onPick,
  ) {
    return Container(
      height: 34,
      padding: const EdgeInsets.symmetric(horizontal: 8),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: VelaColors.line),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            label,
            style: const TextStyle(fontSize: 11, color: VelaColors.dim),
          ),
          for (final o in options) ...[
            const SizedBox(width: 4),
            InkWell(
              onTap: () => onPick(o.$1),
              borderRadius: BorderRadius.circular(999),
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
                decoration: BoxDecoration(
                  color: value == o.$1 ? VelaColors.fg : null,
                  borderRadius: BorderRadius.circular(999),
                ),
                child: Text(
                  o.$2,
                  style: TextStyle(
                    fontSize: 12,
                    color: value == o.$1 ? VelaColors.bg : VelaColors.muted,
                    fontWeight: value == o.$1
                        ? FontWeight.w600
                        : FontWeight.w400,
                  ),
                ),
              ),
            ),
          ],
        ],
      ),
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
          velaPageRoute<void>(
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

/// 内容 · 影片模式状态控制器：挂在 _FoldersPageState 上，跨「影片/文件夹」
/// 模式切换常驻，保留排序、随机种子、筛选、查询与已加载分页。
class _ContentWorksController extends ChangeNotifier {
  _ContentWorksController(this.api);

  final ApiClient api;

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

  int libId = 0;
  String libKind = '';
  bool singleLibrary = false;
  String initialCategory = '';

  String sort = 'random';
  String order = 'desc';
  int seed = Random().nextInt(99999) + 1;
  final Set<int> tagIds = <int>{};
  String category = '';
  // 收藏 / 已看筛选：'' 全部 | '1' 是 | '0' 否（同 /api/works 的 favorite/watched）
  String favorite = '';
  String watched = '';
  List<LibraryCategory> categories = const [];
  final List<WorkCard> items = <WorkCard>[];
  List<Tag> tags = const [];
  int total = 0;
  int page = 1;
  bool loading = true;
  bool loadingMore = false;
  bool hasMore = false;
  String? error;
  String query = '';

  bool started = false;
  bool _needsReload = false;
  bool _disposed = false;

  List<(String, String)> get sorts => _allSorts
      .where((s) => !(s.$1 == 'climax' && libKind == 'mixed'))
      .toList();

  bool get showCategories =>
      libKind == 'mixed' && (singleLibrary || initialCategory.isNotEmpty);

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  void ensureConfigured({
    required int libId,
    required String libKind,
    required bool singleLibrary,
    required String initialCategory,
    required bool loadNow,
  }) {
    if (_disposed || libId == 0) return;
    if (!started) {
      this.libId = libId;
      this.libKind = libKind;
      this.singleLibrary = singleLibrary;
      this.initialCategory = initialCategory;
      category = initialCategory;
      started = true;
      if (loadNow) {
        loadTags();
        loadCategories();
        load(reset: true);
      } else {
        _needsReload = true;
      }
      return;
    }
    final changed = this.libId != libId ||
        this.libKind != libKind ||
        this.singleLibrary != singleLibrary;
    if (changed) {
      this.libId = libId;
      this.libKind = libKind;
      this.singleLibrary = singleLibrary;
      this.initialCategory = initialCategory;
      tagIds.clear();
      category = '';
      favorite = '';
      watched = '';
      query = '';
      categories = const [];
      items.clear();
      total = 0;
      loading = true;
      hasMore = false;
      error = null;
      _notify();
      if (loadNow) {
        _needsReload = false;
        loadTags();
        loadCategories();
        load(reset: true);
      } else {
        _needsReload = true;
      }
      return;
    }
    if (this.initialCategory != initialCategory) {
      this.initialCategory = initialCategory;
      _needsReload = true;
    }
    if (loadNow && _needsReload) {
      _needsReload = false;
      loadTags();
      loadCategories();
      load(reset: true);
    }
  }

  Future<void> loadCategories() async {
    if (!showCategories || libId == 0) {
      if (categories.isNotEmpty) {
        categories = const [];
        _notify();
      }
      return;
    }
    try {
      final list = await api.categories(libId);
      if (_disposed) return;
      categories = list;
      _notify();
    } catch (_) {
      // 分类取不到不影响影片列表
    }
  }

  Future<void> loadTags() async {
    if (libId == 0) return;
    try {
      // 标签数字跟随当前筛选（分类/收藏/已看），与 Web 端一致
      final list = await api.tags(
        libraryIds: {libId},
        category: category,
        favorite: favorite,
        watched: watched,
      );
      if (_disposed) return;
      tags = list;
      _notify();
    } catch (_) {
      // 标签列表取不到不影响影片列表
    }
  }

  Future<void> load({bool reset = false}) async {
    if (libId == 0 || _disposed) return;
    if (reset) {
      loading = true;
      error = null;
      page = 1;
      _notify();
    } else {
      if (loading || loadingMore || !hasMore) return;
      loadingMore = true;
      _notify();
    }
    _needsReload = false;
    try {
      final page = reset ? 1 : this.page + 1;
      final data = await api.works(
        libraryIds: {libId},
        sort: sort,
        seed: sort == 'random' ? seed : null,
        tagIds: tagIds,
        q: query,
        category: category.isEmpty ? null : category,
        favorite: favorite,
        watched: watched,
        page: page,
        limit: 120,
        order: sort == 'random' ? '' : order,
      );
      if (_disposed) return;
      if (reset) {
        items
          ..clear()
          ..addAll(data.items);
      } else {
        items.addAll(data.items);
      }
      this.page = page;
      total = data.total;
      hasMore = items.length < data.total;
      loading = false;
      loadingMore = false;
      _notify();
    } catch (e) {
      if (_disposed) return;
      error = '$e';
      loading = false;
      loadingMore = false;
      _notify();
    }
  }

  /// 父页面滚动到底部时调用：自动加载下一页。
  void loadMore() {
    if (loading || loadingMore || !hasMore) return;
    load();
  }

  void setSort(String v) {
    sort = v;
    load(reset: true);
  }

  void toggleOrder() {
    order = order == 'asc' ? 'desc' : 'asc';
    load(reset: true);
  }

  void refresh() {
    if (sort == 'random') {
      seed = Random().nextInt(99999) + 1;
    }
    load(reset: true);
  }

  void pickCategory(String c) {
    if (category == c) return;
    category = c;
    load(reset: true);
    loadTags();
  }

  void toggleTag(int id) {
    if (!tagIds.remove(id)) tagIds.add(id);
    load(reset: true);
  }

  void clearTags() {
    if (tagIds.isEmpty) return;
    tagIds.clear();
    load(reset: true);
  }

  void pickFavorite(String v) {
    if (favorite == v) return;
    favorite = v;
    load(reset: true);
    loadTags();
  }

  void pickWatched(String v) {
    if (watched == v) return;
    watched = v;
    load(reset: true);
    loadTags();
  }

  void setQuery(String q) {
    if (query == q) return;
    query = q;
    load(reset: true);
  }
}
