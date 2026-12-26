import 'dart:async';

import 'package:flutter/material.dart';

import '../api.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'series_page.dart';
import 'work_page.dart';

/// One library's poster wall with search, filters, sort, batch select/delete
/// and infinite scroll (60 per page).
class LibraryPage extends StatefulWidget {
  const LibraryPage({super.key, required this.api, required this.library});

  final ApiClient api;
  final Library library;

  @override
  State<LibraryPage> createState() => _LibraryPageState();
}

class _LibraryPageState extends State<LibraryPage> {
  final _scroll = ScrollController();
  final _searchCtrl = TextEditingController();
  Timer? _searchTimer;
  final List<WorkCard> _items = [];
  int _total = 0;
  int _page = 0;
  bool _loading = false;
  String? _error;
  String _sort = 'recent';
  String _query = '';
  bool _selecting = false;
  final Set<int> _selected = {};
  bool _deleting = false;
  bool _moving = false;
  List<Library> _allLibs = const [];
  int _targetLib = 0;

  bool get _hasMore => _page == 0 || _items.length < _total;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onScroll);
    _reload();
    _loadLibs();
  }

  Future<void> _loadLibs() async {
    try {
      final libs = await widget.api.libraries();
      if (mounted) setState(() => _allLibs = libs);
    } catch (_) {}
  }

  @override
  void dispose() {
    _searchTimer?.cancel();
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
    _searchCtrl.dispose();
    super.dispose();
  }

  void _onScroll() {
    if (!_scroll.hasClients) return;
    if (_scroll.position.pixels >= _scroll.position.maxScrollExtent - 900) {
      _loadMore();
    }
  }

  void _onSearchChanged(String value) {
    _searchTimer?.cancel();
    _searchTimer = Timer(const Duration(milliseconds: 350), () {
      final q = value.trim();
      if (q == _query) return;
      _query = q;
      _reload();
    });
  }

  Future<void> _reload() async {
    setState(() {
      _items.clear();
      _page = 0;
      _total = 0;
      _error = null;
      _selected.clear();
    });
    await _loadMore();
  }

  Future<void> _loadMore() async {
    if (_loading || !_hasMore) return;
    setState(() => _loading = true);
    try {
      final res = await widget.api.works(
        libraryIds: {widget.library.id},
        sort: _sort,
        q: _query,
        page: _page + 1,
        limit: 60,
      );
      if (!mounted) return;
      setState(() {
        _items.addAll(res.items);
        _page = res.page;
        _total = res.total;
        _error = null;
      });
    } catch (e) {
      if (mounted) setState(() => _error = friendlyError(e));
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  void _toggleSelect(WorkCard item) {
    setState(() {
      _selecting = true;
      if (!_selected.remove(item.id)) _selected.add(item.id);
    });
  }

  Future<void> _deleteSelected() async {
    if (_selected.isEmpty) return;
    final ok = await confirmAction(
      context,
      title: '删除作品',
      message: '将删除选中的 ${_selected.length} 部作品的媒体文件。\n115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() => _deleting = true);
    var failed = 0;
    final ids = _selected.toList();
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
      _selected.clear();
    });
    showSnack(
      context,
      failed == 0 ? '已删除' : '删除完成，$failed 部失败',
    );
    _reload();
  }

  Future<void> _moveSelected() async {
    if (_selected.isEmpty) return;
    if (_targetLib == 0) {
      showSnack(context, '先选择目标媒体库');
      return;
    }
    final target = _allLibs.where((l) => l.id == _targetLib).firstOrNull;
    final ok = await confirmAction(
      context,
      title: '批量移动',
      message:
          '把选中的 ${_selected.length} 部作品的全部媒体文件移动到「${target?.name ?? _targetLib}」根目录？',
      confirmLabel: '移动',
    );
    if (!ok || !mounted) return;
    setState(() => _moving = true);
    var failed = 0;
    final ids = _selected.toList();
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
        _selected.clear();
      }
    });
    showSnack(context, failed == 0 ? '已移动' : '移动完成，$failed 部失败');
    _reload();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Column(
        children: [
          VelaHeader(
            title: widget.library.name,
            subtitle: '$_total 部',
            leading: const VelaBackButton(),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(24, 12, 24, 0),
            child: Column(
              children: [
                Row(
                  children: [
                    SizedBox(
                      width: 260,
                      child: TextField(
                        controller: _searchCtrl,
                        onChanged: _onSearchChanged,
                        style: const TextStyle(fontSize: 13),
                        decoration: InputDecoration(
                          isDense: true,
                          prefixIcon: const Icon(Icons.search, size: 17),
                          hintText: '搜索标题 / 番号 / 演员',
                          suffixIcon: _searchCtrl.text.isEmpty
                              ? null
                              : IconButton(
                                  icon: const Icon(Icons.close, size: 15),
                                  onPressed: () {
                                    _searchCtrl.clear();
                                    _query = '';
                                    _reload();
                                  },
                                ),
                        ),
                      ),
                    ),
                    const SizedBox(width: 12),
                    const Text(
                      '排序',
                      style: TextStyle(fontSize: 12, color: VelaColors.muted),
                    ),
                    const SizedBox(width: 6),
                    DropdownButton<String>(
                      value: _sort,
                      dropdownColor: VelaColors.surface2,
                      underline: const SizedBox.shrink(),
                      style: const TextStyle(
                        fontSize: 13,
                        color: VelaColors.fg,
                      ),
                      items: const [
                        DropdownMenuItem(
                          value: 'recent',
                          child: Text('最近更新'),
                        ),
                        DropdownMenuItem(value: 'title', child: Text('标题')),
                        DropdownMenuItem(value: 'year', child: Text('年份')),
                        DropdownMenuItem(value: 'rating', child: Text('评分')),
                        DropdownMenuItem(value: 'random', child: Text('随机')),
                      ],
                      onChanged: (v) {
                        if (v == null || v == _sort) return;
                        setState(() => _sort = v);
                        _reload();
                      },
                    ),
                    const Spacer(),
                    OutlinedButton.icon(
                      onPressed: () {
                        setState(() {
                          _selecting = !_selecting;
                          _selected.clear();
                        });
                      },
                      icon: Icon(
                        _selecting ? Icons.close : Icons.checklist,
                        size: 15,
                      ),
                      label: Text(_selecting ? '退出批量' : '批量选择'),
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                    ),
                  ],
                ),
                if (_selecting)
                  Padding(
                    padding: const EdgeInsets.only(top: 8),
                    child: Row(
                      children: [
                        Text(
                          '已选 ${_selected.length} / ${_items.length}',
                          style: const TextStyle(
                            fontSize: 12,
                            color: VelaColors.muted,
                          ),
                        ),
                        const SizedBox(width: 10),
                        TextButton(
                          onPressed: () => setState(
                            () => _selected.addAll(_items.map((e) => e.id)),
                          ),
                          child: const Text('全选当前'),
                        ),
                        TextButton(
                          onPressed: () => setState(_selected.clear),
                          child: const Text('清空'),
                        ),
                        const Spacer(),
                        DropdownButton<int>(
                          value: _targetLib == 0 ? null : _targetLib,
                          hint: const Text(
                            '目标库…',
                            style: TextStyle(fontSize: 12),
                          ),
                          dropdownColor: VelaColors.surface2,
                          underline: const SizedBox.shrink(),
                          style: const TextStyle(
                            fontSize: 12,
                            color: VelaColors.fg,
                          ),
                          items: [
                            for (final l in _allLibs)
                              DropdownMenuItem(
                                value: l.id,
                                child: Text('${l.name}（${l.source}）'),
                              ),
                          ],
                          onChanged: (v) => setState(() => _targetLib = v ?? 0),
                        ),
                        const SizedBox(width: 6),
                        OutlinedButton(
                          onPressed: _moving || _selected.isEmpty
                              ? null
                              : _moveSelected,
                          style: OutlinedButton.styleFrom(
                            visualDensity: VisualDensity.compact,
                          ),
                          child: Text(_moving ? '移动中…' : '批量移动'),
                        ),
                        const SizedBox(width: 6),
                        FilledButton.icon(
                          onPressed: _deleting || _moving || _selected.isEmpty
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
                  ),
              ],
            ),
          ),
          const SizedBox(height: 8),
          Expanded(
            child: _error != null && _items.isEmpty
                ? ErrorRetry(message: _error!, onRetry: _reload)
                : _loading && _items.isEmpty
                ? const Center(child: CircularProgressIndicator())
                : _items.isEmpty
                ? const Center(
                    child: Text(
                      '没有内容',
                      style: TextStyle(color: VelaColors.muted),
                    ),
                  )
                : LayoutBuilder(
                    builder: (context, constraints) {
                      const spacing = 14.0;
                      final cols = ((constraints.maxWidth - 48 + spacing) /
                              (190 + spacing))
                          .floor()
                          .clamp(2, 12);
                      final width =
                          (constraints.maxWidth - 48 - spacing * (cols - 1)) /
                          cols;
                      return CustomScrollView(
                        controller: _scroll,
                        slivers: [
                          SliverPadding(
                            padding: const EdgeInsets.fromLTRB(24, 4, 24, 24),
                            sliver: SliverGrid(
                              gridDelegate:
                                  SliverGridDelegateWithFixedCrossAxisCount(
                                    crossAxisCount: cols,
                                    mainAxisSpacing: 18,
                                    crossAxisSpacing: spacing,
                                    childAspectRatio: width / (width * 1.5 + 46),
                                  ),
                              delegate: SliverChildBuilderDelegate(
                                (context, i) {
                                  final item = _items[i];
                                  return _LibraryPoster(
                                    api: widget.api,
                                    item: item,
                                    selected: _selected.contains(item.id),
                                    selecting: _selecting,
                                    onTap: () {
                                      if (_selecting) {
                                        _toggleSelect(item);
                                        return;
                                      }
                                      if (item.isSeries) {
                                        Navigator.of(context).push(
                                          MaterialPageRoute<void>(
                                            builder: (_) => SeriesPage(
                                              api: widget.api,
                                              seriesId: item.id,
                                              title: item.title,
                                            ),
                                          ),
                                        );
                                        return;
                                      }
                                      Navigator.of(context)
                                          .push(
                                            MaterialPageRoute<void>(
                                              builder: (_) => WorkDetailPage(
                                                api: widget.api,
                                                workId: item.id,
                                                title: item.title,
                                              ),
                                            ),
                                          )
                                          .then((_) => _reload());
                                    },
                                    onLongPress: () => _toggleSelect(item),
                                  );
                                },
                                childCount: _items.length,
                              ),
                            ),
                          ),
                          SliverToBoxAdapter(
                            child: _loading
                                ? const Padding(
                                    padding: EdgeInsets.all(24),
                                    child: Center(
                                      child: CircularProgressIndicator(),
                                    ),
                                  )
                                : const SizedBox(height: 24),
                          ),
                        ],
                      );
                    },
                  ),
          ),
        ],
      ),
    );
  }
}

class _LibraryPoster extends StatelessWidget {
  const _LibraryPoster({
    required this.api,
    required this.item,
    required this.selected,
    required this.selecting,
    required this.onTap,
    required this.onLongPress,
  });
  final ApiClient api;
  final WorkCard item;
  final bool selected;
  final bool selecting;
  final VoidCallback onTap;
  final VoidCallback onLongPress;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      onLongPress: onLongPress,
      borderRadius: BorderRadius.circular(4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            child: ClipRRect(
              borderRadius: BorderRadius.circular(4),
              child: Stack(
                fit: StackFit.expand,
                children: [
                  VelaImage(api: api, url: item.poster, width: 400),
                  if (item.javNumber.isNotEmpty)
                    Positioned(
                      left: 6,
                      top: 6,
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 5,
                          vertical: 2,
                        ),
                        decoration: BoxDecoration(
                          color: Colors.black.withValues(alpha: 0.7),
                          borderRadius: BorderRadius.circular(4),
                        ),
                        child: Text(
                          item.javNumber,
                          style: const TextStyle(
                            fontSize: 10,
                            color: Colors.white70,
                          ),
                        ),
                      ),
                    ),
                  if (item.rating > 0)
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
                          '★ ${item.rating.toStringAsFixed(1)}',
                          style: const TextStyle(
                            fontSize: 10,
                            color: Colors.white,
                          ),
                        ),
                      ),
                    ),
                  if (selecting || selected)
                    Positioned(
                      left: 6,
                      top: 6,
                      child: Container(
                        width: 22,
                        height: 22,
                        decoration: BoxDecoration(
                          color: selected
                              ? VelaColors.accent
                              : Colors.black.withValues(alpha: 0.55),
                          shape: BoxShape.circle,
                          border: Border.all(color: Colors.white70, width: 1.5),
                        ),
                        child: selected
                            ? const Icon(
                                Icons.check,
                                size: 15,
                                color: Colors.black,
                              )
                            : null,
                      ),
                    ),
                  if (selected)
                    Positioned.fill(
                      child: IgnorePointer(
                        child: Container(
                          color: VelaColors.accent.withValues(alpha: 0.15),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 6),
          Text(
            item.title,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w500),
          ),
          Text(
            [
              if (item.year > 0) '${item.year}',
              if (item.kind.isNotEmpty) item.kind,
            ].join(' · '),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 11, color: VelaColors.dim),
          ),
        ],
      ),
    );
  }
}
