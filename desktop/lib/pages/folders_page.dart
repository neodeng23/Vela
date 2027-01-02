import 'dart:async';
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
import 'work/work_scrape_dialog.dart';
import 'folder_image_lightbox.dart';
import 'series_page.dart';
import '../shell_navigation.dart';
import '../task_wake.dart';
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
  // 右下角「回到顶部」按钮：滚离顶部超过阈值才显示。
  final ValueNotifier<bool> _showBackTop = ValueNotifier<bool>(false);
  late final _ContentWorksController _worksCtrl = _ContentWorksController(
    widget.api,
  );
  final TextEditingController _searchCtrl = TextEditingController();
  Timer? _searchTimer;
  bool _selecting = false;
  final Set<int> _selectedIds = <int>{};
  bool _deleting = false;
  bool _ctxBusy = false;
  LibraryScope? _boundScope;
  ShellNavigation? _shellNav;
  bool _started = false;
  String _lastFilterSig = '';
  int _folderLoadSeq = 0;

  @override
  void initState() {
    super.initState();
    _libId = widget.initialLibraryId;
    _path = widget.initialPath;
    _worksMode = widget.initialWorksMode;
    _lastFilterSig = _worksFilterSig;
    _worksScrollCtrl.addListener(_onWorksScroll);
    _worksScrollCtrl.addListener(_syncBackTop);
    _folderScrollCtrl.addListener(_syncBackTop);
    _worksCtrl.addListener(_onWorksCtrlFilterChanged);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final nav = ShellNavigationScope.maybeOf(context);
    if (!identical(nav, _shellNav)) {
      _shellNav?.removeEscapeHandler(_onEscape);
      _shellNav = nav;
      nav?.addEscapeHandler(_onEscape);
    }
    final effective = widget.scope ?? LibraryScopeScope.maybeOf(context);
    if (!identical(effective, _boundScope)) {
      _boundScope?.removeListener(_onScope);
      _boundScope = effective;
      effective?.addListener(_onScope);
    }
    if (!_started) {
      _started = true;
      // 指定 initialLibraryId 时用页面局部单库覆盖，不修改全局筛选。
      _loadLibraries();
    }
  }

  // Esc 退出多选模式（Shell 的 Esc 级联先问页面内模式）。
  bool _onEscape() {
    if (!_selecting) return false;
    _toggleSelecting();
    return true;
  }

  @override
  void dispose() {
    _shellNav?.removeEscapeHandler(_onEscape);
    _boundScope?.removeListener(_onScope);
    _searchTimer?.cancel();
    _searchCtrl.dispose();
    _worksScrollCtrl.removeListener(_onWorksScroll);
    _worksScrollCtrl.removeListener(_syncBackTop);
    _folderScrollCtrl.removeListener(_syncBackTop);
    _worksCtrl.removeListener(_onWorksCtrlFilterChanged);
    _worksScrollCtrl.dispose();
    _folderScrollCtrl.dispose();
    _showBackTop.dispose();
    _worksCtrl.dispose();
    super.dispose();
  }

  void _syncBackTop() {
    final ctrl = _worksMode ? _worksScrollCtrl : _folderScrollCtrl;
    final show = ctrl.hasClients && ctrl.offset > 480;
    if (_showBackTop.value != show) _showBackTop.value = show;
  }

  void _scrollToTop() {
    final ctrl = _worksMode ? _worksScrollCtrl : _folderScrollCtrl;
    if (!ctrl.hasClients) return;
    ctrl.animateTo(
      0,
      duration: const Duration(milliseconds: 260),
      curve: Curves.easeOut,
    );
  }

  // 滑到底自动加载下一页（不需要手点「加载更多」）
  void _onWorksScroll() {
    if (!_worksMode || !_worksScrollCtrl.hasClients) return;
    final pos = _worksScrollCtrl.position;
    if (pos.pixels >= pos.maxScrollExtent - 600) {
      _worksCtrl.loadMore();
    }
  }

  String get _worksFilterSig {
    final sortedTags = _worksCtrl.tagIds.toList()..sort();
    return [
      _worksCtrl.libId,
      _worksCtrl.sort,
      _worksCtrl.order,
      _worksCtrl.seed,
      _worksCtrl.maker,
      _worksCtrl.category,
      _worksCtrl.favorite,
      _worksCtrl.watched,
      _worksCtrl.playCheck,
      _worksCtrl.query,
      sortedTags.join('.'),
    ].join('|');
  }

  // 任何改变列表内容的筛选/库/随机种子变化都清空批量勾选，
  // 防止看不见的已选 ID 被批量删除/移动一起带走。
  void _onWorksCtrlFilterChanged() {
    final sig = _worksFilterSig;
    if (sig == _lastFilterSig) return;
    _lastFilterSig = sig;
    if (_selectedIds.isNotEmpty && mounted) {
      setState(_selectedIds.clear);
    }
  }

  void _onScope() {
    if (!mounted || widget.initialLibraryId > 0) return;
    // scope 变化即跟随（即使本页当前被压在详情页下或 tab 不可见）：
    // 否则切库后返回内容页仍停在旧库列表。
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
      // 始终拉服务端最新库列表：scope.libraries 只在启动时 load() 一次，
      // 管理页新建库后缓存里没有新库，会导致「打开」显示无可浏览媒体库。
      final libs = await widget.api.libraries();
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

  void _applyActiveLibraries() {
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
      if (libChanged) {
        _data = null;
        _selectedIds.clear();
      }
    });
    if (nextId > 0 && needFolderLoad) {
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
    WidgetsBinding.instance.addPostFrameCallback((_) => _syncBackTop());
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
    final ids = _selectedIds.toList();
    final ok = await showAppDialog<bool>(
      context: context,
      builder: (_) => MoveDialog(
        api: widget.api,
        title: '批量移动',
        sourceLibraryId: _worksCtrl.libId,
        itemLabel: '选中的 ${ids.length} 部作品的全部媒体文件',
        onMove: (targetLibraryId, targetCid, targetPath, progress) async {
          // 一部一部地移，进度条按 部 推进（一次 batch 调用拿不到中间进度）。
          var failed = 0;
          for (var i = 0; i < ids.length; i++) {
            final res = await widget.api.batchWorks(
              action: 'move',
              workIds: [ids[i]],
              targetLibraryId: targetLibraryId,
              targetCid: targetCid,
              targetPath: targetPath,
            );
            final map = asMap(res);
            var f = asInt(map['failed']);
            if (f == 0 && map['results'] is List) {
              for (final r in asMapList(map['results'])) {
                if (!asBool(r['ok'])) f++;
              }
            }
            failed += f;
            progress(i + 1, ids.length);
          }
          if (failed > 0) {
            throw ApiException(0, '$failed 个文件移动失败');
          }
        },
      ),
    );
    if (ok != true || !mounted) return;
    setState(() {
      _selecting = false;
      _selectedIds.clear();
    });
    showSnack(context, '已移动');
    _worksCtrl.load(reset: true);
  }

  Future<void> _tagSelected() async {
    if (_selectedIds.isEmpty) return;
    final ctrl = TextEditingController();
    final op = await showAppDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        backgroundColor: VelaColors.surface,
        title: const Text('批量标签', style: TextStyle(fontSize: 16)),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '给已选的 ${_selectedIds.length} 部作品加减同一个标签',
              style: const TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: ctrl,
              autofocus: true,
              decoration: const InputDecoration(hintText: '标签名', isDense: true),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop('remove'),
            child: const Text('移除该标签'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(ctx).pop('add'),
            child: const Text('加上该标签'),
          ),
        ],
      ),
    );
    final tag = ctrl.text.trim();
    ctrl.dispose();
    if (op == null || tag.isEmpty || !mounted) return;
    try {
      final res = asMap(
        await widget.api.batchWorks(
          action: 'tag',
          workIds: _selectedIds.toList(),
          tag: tag,
          tagOperation: op,
        ),
      );
      final failed = asInt(res['failed']);
      final total = asInt(res['total']);
      if (!mounted) return;
      showSnack(
        context,
        failed == 0
            ? '已给 $total 部作品${op == 'add' ? '加上' : '移除'}标签「$tag」'
            : '完成，$failed 部失败',
      );
      if (failed == 0) setState(_selectedIds.clear);
      _worksCtrl.load(reset: true);
    } catch (e) {
      if (mounted) showSnack(context, '标签操作失败：${friendlyError(e)}');
    }
  }

  Future<void> _watchedSelected(bool watched) async {
    if (_selectedIds.isEmpty) return;
    try {
      final res = asMap(
        await widget.api.batchWorks(
          action: 'watched',
          workIds: _selectedIds.toList(),
          watched: watched,
        ),
      );
      final failed = asInt(res['failed']);
      final total = asInt(res['total']);
      if (!mounted) return;
      showSnack(
        context,
        failed == 0
            ? '已把 $total 部作品标记为${watched ? '已看' : '未看'}'
            : '完成，$failed 部失败',
      );
      if (failed == 0) setState(_selectedIds.clear);
      _worksCtrl.load(reset: true);
    } catch (e) {
      if (mounted) showSnack(context, '标记失败：${friendlyError(e)}');
    }
  }

  Future<void> _scrapeSelected() async {
    if (_selectedIds.isEmpty) return;
    final ids = _selectedIds.toList();
    final ok = await confirmAction(
      context,
      title: '批量刮削',
      message: '给选中的 ${ids.length} 部作品按路由重新刮削？会起一个刮削任务，进度看任务中心。',
      confirmLabel: '开始刮削',
    );
    if (!ok || !mounted) return;
    try {
      final res = asMap(
        await widget.api.batchWorks(action: 'scrape', workIds: ids),
      );
      final jobId = asInt(res['job_id']);
      if (!mounted) return;
      showSnack(context, '已启动刮削任务 #$jobId（${ids.length} 部，进度看任务中心）');
      setState(_selectedIds.clear);
    } catch (e) {
      if (mounted) showSnack(context, '刮削启动失败：${friendlyError(e)}');
    }
  }

  Future<void> _load(String path, {bool silent = false}) async {
    if (_libId == 0) return;
    final seq = ++_folderLoadSeq;
    final reqLibId = _libId;
    final pathChanged = path != _path;
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final data = await widget.api.folders(reqLibId, path: path);
      if (!mounted || seq != _folderLoadSeq || reqLibId != _libId) return;
      setState(() {
        _data = data;
        _path = path;
        _loading = false;
      });
      // 只在进入不同目录时归位滚动；影片/文件夹来回切换同一目录保留位置。
      if (pathChanged && _folderScrollCtrl.hasClients) {
        _folderScrollCtrl.jumpTo(0);
      }
    } catch (e) {
      if (!mounted || seq != _folderLoadSeq || reqLibId != _libId) return;
      if (silent) return;
      setState(() {
        _error = friendlyError(e);
        _loading = false;
      });
    }
  }

  Future<void> _runCtxAction(Future<void> Function() action) async {
    if (_ctxBusy) {
      showSnack(context, '上一个操作还在进行中，请稍候');
      return;
    }
    setState(() => _ctxBusy = true);
    try {
      await action();
    } finally {
      if (mounted) setState(() => _ctxBusy = false);
    }
  }

  Future<void> _refreshAfterMediaChange() async {
    if (_worksCtrl.libId != 0) {
      await _worksCtrl.load(reset: true, silent: true);
    }
    if (mounted && !_worksMode) {
      await _load(_path, silent: true);
    }
  }

  Future<void> _showWorkMenu(WorkCard w, Offset pos) async {
    final action = await showVelaCtxMenu(context, pos, const [
      VelaCtxMenuItem('select', '多选'),
      VelaCtxMenuItem('scrape', '刮削'),
      VelaCtxMenuItem('move', '移动'),
      VelaCtxMenuItem('delete', '删除', danger: true),
    ]);
    if (!mounted || action == null) return;
    switch (action) {
      case 'select':
        setState(() {
          _selecting = true;
          _selectedIds.add(w.id);
        });
        break;
      case 'scrape':
        await _runCtxAction(
          () => _ctxScrape(
            workId: w.id,
            title: w.title,
            kind: w.kind,
            query: w.javNumber.isNotEmpty ? w.javNumber : w.title,
          ),
        );
        break;
      case 'move':
        await _runCtxAction(() => _ctxMoveWork(w));
        break;
      case 'delete':
        await _runCtxAction(() => _ctxDeleteWork(w));
        break;
    }
  }

  Future<void> _showFolderMenu(FolderDir d, Offset pos) async {
    // 整个子树已经全不可刮削 → 提供「可刮削」重新打开；否则提供「不可刮削」一次
    // 性全部关掉（不是文件夹级锁，之后仍可进详情单独开回来）。
    final allDisabled = d.workCount > 0 && d.unscrapableCount >= d.workCount;
    final action = await showVelaCtxMenu(context, pos, [
      const VelaCtxMenuItem('cover', '设置封面'),
      VelaCtxMenuItem('scrapable', allDisabled ? '可刮削' : '不可刮削'),
      const VelaCtxMenuItem('frame', '截帧封面'),
      const VelaCtxMenuItem('move', '移动'),
      const VelaCtxMenuItem('delete', '删除', danger: true),
    ]);
    if (!mounted || action == null) return;
    switch (action) {
      case 'cover':
        await _editCover(d);
        break;
      case 'scrapable':
        await _runCtxAction(() => _ctxFolderScrapable(d, allDisabled));
        break;
      case 'frame':
        await _runCtxAction(() => _ctxFrameCoverFolder(d));
        break;
      case 'move':
        await _runCtxAction(() => _ctxMoveFolder(d));
        break;
      case 'delete':
        await _runCtxAction(() => _ctxDeleteFolder(d));
        break;
    }
  }

  Future<void> _ctxFolderScrapable(FolderDir d, bool scrapable) async {
    final n = await widget.api.folderScrapable(_libId, d.path, scrapable);
    if (!mounted) return;
    showSnack(context, '已将「${d.name}」下 $n 部作品设为${scrapable ? '可刮削' : '不可刮削'}');
    await _load(_path, silent: true);
  }

  Future<void> _ctxFrameCoverFile(FolderFile f) async {
    final r = await widget.api.frameCoverFile(f.fileId);
    if (!mounted) return;
    if (asBool(r['skipped'])) {
      final why = asStr(r['reason']);
      showSnack(context, why.isEmpty ? '已有封面，无需截帧' : why);
      return;
    }
    showSnack(context, '已开始截帧封面（${asInt(r['total'])} 部）');
  }

  Future<void> _ctxFrameCoverFolder(FolderDir d) async {
    final r = await widget.api.frameCoverFolder(_libId, d.path);
    if (!mounted) return;
    if (asBool(r['skipped'])) {
      final why = asStr(r['reason']);
      showSnack(context, why.isEmpty ? '这个文件夹里没有缺封面的媒体' : why);
      return;
    }
    showSnack(context, '已开始截帧封面：${asInt(r['total'])} 部没有封面的媒体');
  }

  Future<void> _showFileMenu(FolderFile f, Offset pos) async {
    final items = f.isImage
        ? const [
            VelaCtxMenuItem('rename', '重命名'),
            VelaCtxMenuItem('move', '移动'),
            VelaCtxMenuItem('delete', '删除', danger: true),
          ]
        : const [
            VelaCtxMenuItem('scrape', '刮削'),
            VelaCtxMenuItem('frame', '截帧封面'),
            VelaCtxMenuItem('move', '移动'),
            VelaCtxMenuItem('delete', '删除', danger: true),
          ];
    final action = await showVelaCtxMenu(context, pos, items);
    if (!mounted || action == null) return;
    switch (action) {
      case 'rename':
        await _runCtxAction(() => _ctxRenameFile(f));
        break;
      case 'frame':
        await _runCtxAction(() => _ctxFrameCoverFile(f));
        break;
      case 'scrape':
        await _runCtxAction(
          () => _ctxScrape(
            workId: f.workId,
            title: f.displayTitle,
            kind: '',
            query: f.title,
          ),
        );
        break;
      case 'move':
        await _runCtxAction(() => _ctxMoveFile(f));
        break;
      case 'delete':
        await _runCtxAction(() => _ctxDeleteFile(f));
        break;
    }
  }

  Future<void> _openImageLightbox(FolderFile f) async {
    final images = (_data?.files ?? const <FolderFile>[])
        .where((x) => x.isImage)
        .toList();
    if (images.isEmpty) return;
    await showAppDialog<void>(
      context: context,
      builder: (_) => FolderImageLightbox(
        api: widget.api,
        libraryId: _libId,
        files: images,
        initialFileId: f.fileId,
        onChanged: () => unawaited(_refreshAfterMediaChange()),
      ),
    );
  }

  Future<void> _ctxRenameFile(FolderFile f) async {
    final next = await showRenameFolderFileDialog(context, widget.api, f);
    if (next == null || !mounted) return;
    showSnack(context, '已重命名为「$next」');
    await _refreshAfterMediaChange();
  }

  Future<void> _ctxScrape({
    required int workId,
    required String title,
    required String kind,
    required String query,
  }) async {
    await showWorkScrapeDialog(
      context,
      api: widget.api,
      workId: workId,
      kind: kind,
      title: title,
      query: query,
      records: const [],
      onDone: () {},
    );
    if (mounted) await _refreshAfterMediaChange();
  }

  Future<void> _ctxDeleteWork(WorkCard w) async {
    final ok = await confirmAction(
      context,
      title: '删除作品',
      message: '将删除作品「${w.title}」的媒体文件。\n115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    var failed = 0;
    try {
      final res = await widget.api.batchWorks(
        action: 'delete',
        workIds: [w.id],
      );
      final map = asMap(res);
      failed = asInt(map['failed']);
      if (failed == 0 && map['results'] is List) {
        for (final r in asMapList(map['results'])) {
          if (!asBool(r['ok'])) failed++;
        }
      }
    } catch (_) {
      failed = 1;
    }
    if (!mounted) return;
    showSnack(context, failed == 0 ? '已删除「${w.title}」' : '删除完成，$failed 项失败');
    await _refreshAfterMediaChange();
  }

  Future<void> _ctxDeleteFile(FolderFile f) async {
    final ok = await confirmAction(
      context,
      title: f.isImage ? '删除图片' : '删除媒体文件',
      message: f.isImage
          ? '将删除「${f.fileName}」。\n115 文件进入回收站，本地文件直接删除且不可恢复。'
          : '将删除「${f.displayTitle}」。\n115 文件进入回收站，本地文件直接删除且不可恢复；这是该作品最后一个文件时，作品记录一并删除。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    try {
      await widget.api.deleteFile(f.fileId);
      if (mounted) showSnack(context, '已删除「${f.displayTitle}」');
    } catch (e) {
      if (mounted) showSnack(context, '删除失败：${friendlyError(e)}');
    }
    await _refreshAfterMediaChange();
  }

  Future<void> _ctxDeleteFolder(FolderDir d) async {
    final ok = await confirmAction(
      context,
      title: '删除文件夹',
      message:
          '将删除文件夹「${d.name}」及其中的全部文件（${d.count} 个）。\n115 进入回收站，本地文件夹直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    try {
      final res = await widget.api.deleteFolder(_libId, d.path);
      if (!mounted) return;
      final m = asMap(res);
      showSnack(context, '已删除文件夹（${asInt(m['deleted_files'])} 个文件）');
    } catch (e) {
      if (mounted) showSnack(context, '删除文件夹失败：${friendlyError(e)}');
    }
    await _refreshAfterMediaChange();
  }

  Future<bool> _openMoveDialog({
    required String title,
    required String itemLabel,
    required int sourceLibraryId,
    required Future<void> Function(
      int targetLib,
      String? targetCid,
      String? targetPath,
      void Function(int done, int total) progress,
    )
    onMove,
  }) async {
    final ok = await showAppDialog<bool>(
      context: context,
      builder: (_) => MoveDialog(
        api: widget.api,
        title: title,
        sourceLibraryId: sourceLibraryId,
        itemLabel: itemLabel,
        onMove: onMove,
      ),
    );
    return ok == true;
  }

  Future<void> _ctxMoveWork(WorkCard w) async {
    final moved = await _openMoveDialog(
      title: '移动作品',
      itemLabel: w.kind == 'series' ? '${w.title} · 剧集' : w.title,
      sourceLibraryId: _libId,
      onMove: (lib, cid, path, progress) => widget.api.batchWorks(
        action: 'move',
        workIds: [w.id],
        targetLibraryId: lib,
        targetCid: cid,
        targetPath: path,
      ),
    );
    if (!moved || !mounted) return;
    showSnack(context, '已移动「${w.title}」');
    await _refreshAfterMediaChange();
  }

  Future<void> _ctxMoveFile(FolderFile f) async {
    final moved = await _openMoveDialog(
      title: '移动媒体文件',
      itemLabel: f.displayTitle,
      sourceLibraryId: _libId,
      onMove: (lib, cid, path, progress) => widget.api.moveFile(
        f.fileId,
        targetLibraryId: lib,
        targetCid: cid,
        targetPath: path,
      ),
    );
    if (!moved || !mounted) return;
    showSnack(context, '已移动「${f.displayTitle}」');
    await _refreshAfterMediaChange();
  }

  Future<void> _ctxMoveFolder(FolderDir d) async {
    final moved = await _openMoveDialog(
      title: '移动文件夹',
      itemLabel: '${d.name} · ${d.count} 个文件',
      sourceLibraryId: _libId,
      onMove: (lib, cid, path, progress) => widget.api.moveFolder(
        _libId,
        d.path,
        targetLibraryId: lib,
        targetCid: cid,
        targetPath: path,
      ),
    );
    if (!moved || !mounted) return;
    showSnack(context, '已移动文件夹「${d.name}」');
    await _refreshAfterMediaChange();
  }

  void _goLib(int id) {
    setState(() {
      _libId = id;
      _path = '';
      _data = null;
      _selectedIds.clear();
    });
    _load('');
    _syncWorksController();
  }

  Future<void> _openWork(WorkCard w) async {
    // 返回时不刷新列表：随机种子已固定，重拉会换一批影片、也丢滚动位置。
    // 剧集卡进剧集详情页：剧集作品本身没有媒体源。
    final removed = await Navigator.of(context).push<bool>(
      velaPageRoute<bool>(
        builder: (_) => w.isSeries
            ? SeriesPage(api: widget.api, seriesId: w.id, title: w.title)
            : WorkDetailPage(api: widget.api, workId: w.id, title: w.title),
      ),
    );
    // 详情页里作品被删除（或改名到无作品）会带 true 返回：静默重拉当前页，
    // 保留排序/随机种子/滚动位置，只让已删卡片消失。
    if (removed == true && mounted && _worksMode) {
      await _worksCtrl.load(reset: true, silent: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    // 右下角「回到顶部」：TaskDock 浮窗出现时往上让开（36 高 + 16 边距 + 间隙），
    // 两个圆角浮钮不叠在一起。
    return ValueListenableBuilder<bool>(
      valueListenable: taskDockVisible,
      builder: (context, dockVisible, _) => Stack(
        children: [
          IndexedStack(
            index: _worksMode ? 0 : 1,
            children: [
              _buildWorksScrollView(context),
              _buildFoldersScrollView(context),
            ],
          ),
          Positioned(
            right: 16,
            bottom: dockVisible ? 72 : 16,
            child: ValueListenableBuilder<bool>(
              valueListenable: _showBackTop,
              builder: (context, show, _) {
                if (!show) return const SizedBox.shrink();
                return Material(
                  color: VelaColors.surface2,
                  shape: const CircleBorder(),
                  elevation: 4,
                  child: InkWell(
                    key: const ValueKey('folders-back-to-top'),
                    customBorder: const CircleBorder(),
                    onTap: _scrollToTop,
                    child: const SizedBox(
                      width: 44,
                      height: 44,
                      child: Icon(
                        Icons.arrow_upward,
                        size: 20,
                        color: VelaColors.fg,
                      ),
                    ),
                  ),
                );
              },
            ),
          ),
        ],
      ),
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
                      _modeBtn('影片', _worksMode, () => _setWorksMode(true)),
                      _modeBtn('文件夹', !_worksMode, () => _setWorksMode(false)),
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
                    padding: const EdgeInsets.symmetric(horizontal: 10),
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
        else if (_data == null || (_data!.dirs.isEmpty && _data!.files.isEmpty))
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
                final cols =
                    ((constraints.maxWidth + spacing) / (260 + spacing))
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
                          onSecondaryTapDown: (details) =>
                              _showFolderMenu(d, details.globalPosition),
                        ),
                      ),
                  ],
                );
              },
            ),
          ],
          if (_data!.files.isNotEmpty) ...[
            SectionTitle('媒体', hint: '${_data!.files.length} 个文件'),
            LayoutBuilder(
              builder: (context, constraints) {
                const spacing = 14.0;
                final cols =
                    ((constraints.maxWidth + spacing) / (150 + spacing))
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
                        child: _FolderFileCard(
                          api: widget.api,
                          file: f,
                          onOpenImage: () => unawaited(_openImageLightbox(f)),
                          onWorkRemoved: () {
                            if (mounted) unawaited(_load(_path));
                          },
                          onSecondaryTapDown: (details) =>
                              _showFileMenu(f, details.globalPosition),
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
                  _filterTabs(c.favorite, const [
                    ('', '全部'),
                    ('1', '已收藏'),
                    ('0', '未收藏'),
                  ], c.pickFavorite),
                  _filterTabs(c.watched, const [
                    ('', '全部'),
                    ('1', '已看'),
                    ('0', '未看'),
                  ], c.pickWatched),
                  _filterTabs(c.playCheck, const [
                    ('', '全部'),
                    ('1', '有问题'),
                  ], c.pickPlayCheck),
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
                    OutlinedButton(
                      key: const ValueKey('folders-batch-scrape'),
                      onPressed: _selectedIds.isEmpty ? null : _scrapeSelected,
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('批量刮削'),
                    ),
                    OutlinedButton(
                      key: const ValueKey('folders-batch-tag'),
                      onPressed: _selectedIds.isEmpty ? null : _tagSelected,
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('加标签…'),
                    ),
                    OutlinedButton(
                      key: const ValueKey('folders-batch-watched-on'),
                      onPressed: _selectedIds.isEmpty
                          ? null
                          : () => _watchedSelected(true),
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('标记已看'),
                    ),
                    OutlinedButton(
                      key: const ValueKey('folders-batch-watched-off'),
                      onPressed: _selectedIds.isEmpty
                          ? null
                          : () => _watchedSelected(false),
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('标记未看'),
                    ),
                    OutlinedButton(
                      key: const ValueKey('folders-batch-move'),
                      onPressed: _selectedIds.isEmpty ? null : _moveSelected,
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('批量移动'),
                    ),
                    FilledButton.icon(
                      key: const ValueKey('folders-batch-delete'),
                      onPressed: _deleting || _selectedIds.isEmpty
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
              if (c.makers.isNotEmpty) ...[
                const SizedBox(height: 10),
                ContentMakerBar(
                  makers: c.makers,
                  selected: c.maker,
                  onPick: c.pickMaker,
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
            onSecondaryTapDown: (w, details) =>
                _showWorkMenu(w, details.globalPosition),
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
    String value,
    List<(String, String)> options,
    ValueChanged<String> onPick,
  ) {
    return Container(
      height: 34,
      padding: const EdgeInsets.symmetric(horizontal: 4),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: VelaColors.line),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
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
    this.onSecondaryTapDown,
  });

  final ApiClient api;
  final FolderDir dir;
  final VoidCallback onOpen;
  final GestureTapDownCallback? onSecondaryTapDown;

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      onSecondaryTapDown: onSecondaryTapDown,
      onLongPress: longPressAsContextMenu(
        context,
        onLongPress: null,
        onSecondaryTapDown: onSecondaryTapDown,
      ).$1,
      child: Container(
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
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.fg,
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
                      dir.workCount > 0
                          ? '${dir.workCount} 部作品 · ${dir.count} 个文件'
                          : '${dir.count} 个文件',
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
      ),
    );
  }
}

class _FolderFileCard extends StatelessWidget {
  const _FolderFileCard({
    required this.api,
    required this.file,
    this.onOpenImage,
    this.onWorkRemoved,
    this.onSecondaryTapDown,
  });
  final ApiClient api;
  final FolderFile file;
  final VoidCallback? onOpenImage;
  final VoidCallback? onWorkRemoved;
  final GestureTapDownCallback? onSecondaryTapDown;

  @override
  Widget build(BuildContext context) {
    final shape = file.coverShape == 'landscape' ? 3 / 2 : 2 / 3;
    final sub = file.isImage
        ? (file.width > 0 && file.height > 0
              ? '${file.width}×${file.height}'
              : '图片')
        : file.fileName;
    return InkWell(
      onTap: () async {
        if (file.isImage) {
          onOpenImage?.call();
          return;
        }
        final removed = await Navigator.of(context).push<bool>(
          velaPageRoute<bool>(
            builder: (_) => WorkDetailPage(
              api: api,
              workId: file.workId,
              title: file.displayTitle,
            ),
          ),
        );
        // 作品被删（返回 true）→ 重拉当前目录，别留一个点进去就 404 的卡片。
        if (removed == true) onWorkRemoved?.call();
      },
      onLongPress: longPressAsContextMenu(
        context,
        onLongPress: null,
        onSecondaryTapDown: onSecondaryTapDown,
      ).$1,
      onSecondaryTapDown: onSecondaryTapDown,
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
                  VelaImage(
                    api: api,
                    url: file.poster,
                    width: 300,
                    fit: file.isImage ? BoxFit.contain : BoxFit.cover,
                    placeholderIcon: file.isImage
                        ? Icons.image_outlined
                        : Icons.movie_outlined,
                  ),
                  if (file.isImage)
                    Positioned(
                      right: 6,
                      bottom: 6,
                      child: Container(
                        padding: const EdgeInsets.all(4),
                        decoration: BoxDecoration(
                          color: Colors.black.withValues(alpha: 0.7),
                          borderRadius: BorderRadius.circular(4),
                        ),
                        child: const Icon(
                          Icons.zoom_in,
                          size: 14,
                          color: Colors.white,
                        ),
                      ),
                    )
                  else if (file.durationSec > 0)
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
            file.isImage ? file.fileName : file.displayTitle,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w500),
          ),
          Text(
            sub,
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
    ('played', '最近播放'),
    ('random', '随机'),
  ];

  int libId = 0;
  String libKind = '';
  bool singleLibrary = false;
  String initialCategory = '';

  String sort = 'added';
  String order = 'desc';
  int seed = Random().nextInt(99999) + 1;
  final Set<int> tagIds = <int>{};
  // 片商筛选：'' 全部；单选（一个作品只有一个片商）
  String maker = '';
  String category = '';
  // 收藏 / 已看筛选：'' 全部 | '1' 是 | '0' 否（同 /api/works 的 favorite/watched）
  String favorite = '';
  String watched = '';
  // 播放体检筛选：'' 全部 | '1' 只看有问题（同 /api/works 的 play_check）
  String playCheck = '';
  List<LibraryCategory> categories = const [];
  final List<WorkCard> items = <WorkCard>[];
  List<Tag> tags = const [];
  List<MakerCount> makers = const [];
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
  int _loadSeq = 0;
  int _tagsSeq = 0;
  int _makerSeq = 0;
  int _catSeq = 0;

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
      if (libKind == 'mixed' && sort == 'climax') sort = 'added';
      this.singleLibrary = singleLibrary;
      this.initialCategory = initialCategory;
      category = initialCategory;
      started = true;
      if (loadNow) {
        loadTags();
        loadMakers();
        loadCategories();
        load(reset: true);
      } else {
        _needsReload = true;
      }
      return;
    }
    final changed = this.libId != libId || this.libKind != libKind;
    if (changed) {
      _loadSeq++;
      _tagsSeq++;
      _makerSeq++;
      _catSeq++;
      loadingMore = false;
      this.libId = libId;
      this.libKind = libKind;
      if (libKind == 'mixed' && sort == 'climax') sort = 'added';
      this.singleLibrary = singleLibrary;
      this.initialCategory = initialCategory;
      tagIds.clear();
      maker = '';
      category = '';
      makers = const [];
      favorite = '';
      watched = '';
      playCheck = '';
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
        loadMakers();
        loadCategories();
        load(reset: true);
      } else {
        _needsReload = true;
      }
      return;
    }
    if (this.singleLibrary != singleLibrary) {
      // singleLibrary 只控制分类胶囊显隐，查询本身只用单个 libId：
      // 多选一个库不能清空搜索词和标签/收藏筛选。
      this.singleLibrary = singleLibrary;
      _notify();
      loadCategories();
    }
    if (this.initialCategory != initialCategory) {
      this.initialCategory = initialCategory;
      _needsReload = true;
    }
    if (loadNow && _needsReload) {
      _needsReload = false;
      loadTags();
      loadMakers();
      loadCategories();
      load(reset: true);
    }
  }

  Future<void> loadCategories() async {
    final seq = ++_catSeq;
    if (!showCategories || libId == 0) {
      if (categories.isNotEmpty) {
        categories = const [];
        _notify();
      }
      return;
    }
    try {
      final list = await api.categories(libId);
      if (_disposed || seq != _catSeq) return;
      categories = list;
      _notify();
    } catch (_) {
      // 分类取不到不影响影片列表
    }
  }

  Future<void> loadTags() async {
    if (libId == 0) return;
    final seq = ++_tagsSeq;
    try {
      // 标签数字跟随当前筛选（分类/收藏/已看），与 Web 端一致
      final list = await api.tags(
        libraryIds: {libId},
        category: category,
        favorite: favorite,
        watched: watched,
        playCheck: playCheck,
        maker: maker,
      );
      if (_disposed || seq != _tagsSeq) return;
      tags = list;
      _notify();
    } catch (_) {
      // 标签列表取不到不影响影片列表
    }
  }

  /// 片商数字跟随当前筛选（分类/收藏/已看/标签），服务端排除片商自身。
  Future<void> loadMakers() async {
    if (libId == 0) return;
    final seq = ++_makerSeq;
    try {
      final list = await api.makers(
        libraryIds: {libId},
        tagIds: tagIds,
        category: category,
        favorite: favorite,
        watched: watched,
        playCheck: playCheck,
      );
      if (_disposed || seq != _makerSeq) return;
      makers = list;
      _notify();
    } catch (_) {
      // 片商列表取不到不影响影片列表
    }
  }

  Future<void> load({bool reset = false, bool silent = false}) async {
    if (libId == 0 || _disposed) return;
    if (reset) {
      if (!silent) {
        loading = true;
        loadingMore = false;
        error = null;
        page = 1;
        _notify();
      }
    } else {
      if (loading || loadingMore || !hasMore) return;
      loadingMore = true;
      _notify();
    }
    final seq = ++_loadSeq;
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
        playCheck: playCheck,
        maker: maker,
        page: page,
        limit: 120,
        order: sort == 'random' ? '' : order,
      );
      if (_disposed || seq != _loadSeq) return;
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
      error = null;
      _notify();
    } catch (e) {
      if (_disposed || seq != _loadSeq) return;
      loadingMore = false;
      // 静默刷新失败就保留原列表，不把整页切到错误态。
      if (reset && silent) return;
      error = '$e';
      loading = false;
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

  void pickMaker(String name) {
    if (maker == name) return;
    maker = name;
    load(reset: true);
    loadTags();
  }

  void pickCategory(String c) {
    if (category == c) return;
    category = c;
    load(reset: true);
    loadTags();
    loadMakers();
  }

  void toggleTag(int id) {
    if (!tagIds.remove(id)) tagIds.add(id);
    load(reset: true);
    loadMakers();
  }

  void clearTags() {
    if (tagIds.isEmpty) return;
    tagIds.clear();
    load(reset: true);
    loadMakers();
  }

  void pickFavorite(String v) {
    if (favorite == v) return;
    favorite = v;
    load(reset: true);
    loadTags();
    loadMakers();
  }

  void pickWatched(String v) {
    if (watched == v) return;
    watched = v;
    load(reset: true);
    loadTags();
    loadMakers();
  }

  void pickPlayCheck(String v) {
    if (playCheck == v) return;
    playCheck = v;
    load(reset: true);
    loadTags();
    loadMakers();
  }

  void setQuery(String q) {
    if (query == q) return;
    query = q;
    load(reset: true);
  }
}
