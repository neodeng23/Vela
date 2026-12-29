import 'package:flutter/material.dart';

import '../api.dart';
import '../library_scope.dart';
import '../models.dart';
import '../shell_navigation.dart';
import '../theme.dart';
import '../widgets.dart';
import 'entity_page.dart';
import 'series_page.dart';
import 'work_page.dart';

class SearchPage extends StatefulWidget {
  const SearchPage({super.key, required this.api, required this.scope});

  final ApiClient api;
  final LibraryScope scope;

  @override
  State<SearchPage> createState() => _SearchPageState();
}

class _SearchPageState extends State<SearchPage> {
  final _ctrl = TextEditingController();
  bool _loading = false;
  bool _loadingMore = false;
  int _page = 1;
  int _total = 0;
  final ScrollController _scrollCtrl = ScrollController();
  bool _searched = false;
  String? _error;
  List<WorkCard> _items = const [];
  List<Person> _persons = const [];
  List<Tag> _tags = const [];
  List<Tag>? _allTags;
  bool _isVisible = true;
  bool _scopeDirty = false;

  @override
  void initState() {
    super.initState();
    widget.scope.addListener(_onScopeChanged);
    _scrollCtrl.addListener(_onScroll);
  }

  @override
  void dispose() {
    widget.scope.removeListener(_onScopeChanged);
    _scrollCtrl.removeListener(_onScroll);
    _scrollCtrl.dispose();
    _ctrl.dispose();
    super.dispose();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final vis = TabVisibilityScope.isVisibleOf(context);
    _isVisible = vis;
    if (vis && _scopeDirty) {
      _scopeDirty = false;
      setState(() {});
      if (_searched && _ctrl.text.trim().isNotEmpty) _search();
    }
  }

  void _onScopeChanged() {
    if (!mounted) return;
    if (!_isVisible) {
      _scopeDirty = true;
      return;
    }
    setState(() {});
    if (_searched && _ctrl.text.trim().isNotEmpty) _search();
  }

  Future<void> _loadTags() async {
    if (_allTags != null) return;
    try {
      // 标签表很小（几百个），一次拉全量后本地过滤；演员有几千条，走服务端 q。
      _allTags = await widget.api.tags(limit: 2000);
    } catch (_) {
      _allTags = const [];
    }
  }

  void _onScroll() {
    if (!_scrollCtrl.hasClients) return;
    final pos = _scrollCtrl.position;
    if (pos.pixels >= pos.maxScrollExtent - 600) _loadMore();
  }

  Future<void> _loadMore() async {
    if (_loading || _loadingMore || _items.length >= _total) return;
    final q = _ctrl.text.trim();
    if (q.isEmpty) return;
    setState(() => _loadingMore = true);
    try {
      final res = await widget.api.works(
        q: q,
        page: _page + 1,
        limit: 120,
        libraryIds: widget.scope.selected,
        noLibraries: widget.scope.isNone,
      );
      if (!mounted) return;
      setState(() {
        _items = [..._items, ...res.items];
        _page = res.page;
        _total = res.total;
        _loadingMore = false;
      });
    } catch (_) {
      if (mounted) setState(() => _loadingMore = false);
    }
  }

  Future<void> _search() async {
    final q = _ctrl.text.trim();
    if (q.isEmpty) return;
    setState(() {
      _loading = true;
      _error = null;
      _searched = true;
    });
    try {
      await _loadTags();
      final personsFuture = widget.api
          .searchPersons(q, limit: 30)
          .then<List<Person>>((v) => v, onError: (_) => const <Person>[]);
      final res = await widget.api.works(
        q: q,
        limit: 120,
        libraryIds: widget.scope.selected,
        noLibraries: widget.scope.isNone,
      );
      _page = res.page;
      _total = res.total;
      final lower = q.toLowerCase();
      final persons = await personsFuture;
      final tags = (_allTags ?? const <Tag>[])
          .where((t) => t.name.toLowerCase().contains(lower))
          .take(30)
          .toList();
      if (!mounted) return;
      setState(() {
        _items = res.items;
        _persons = persons;
        _tags = tags;
      });
    } catch (e) {
      if (mounted) setState(() => _error = friendlyError(e));
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(24, 16, 24, 8),
          child: Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _ctrl,
                  autofocus: true,
                  decoration: const InputDecoration(
                    hintText: '搜索标题 / 番号 / 演员 / 标签',
                    prefixIcon: Icon(Icons.search, size: 20),
                  ),
                  onSubmitted: (_) => _search(),
                ),
              ),
              const SizedBox(width: 10),
              FilledButton(
                onPressed: _loading ? null : _search,
                child: const Text('搜索'),
              ),
            ],
          ),
        ),
        if (!widget.scope.isAll)
          Padding(
            padding: const EdgeInsets.fromLTRB(24, 0, 24, 8),
            child: Align(
              alignment: Alignment.centerLeft,
              child: Text(
                widget.scope.isNone
                    ? '媒体库筛选：全部已隐藏'
                    : '媒体库筛选：${widget.scope.libraries.where((l) => widget.scope.contains(l.id)).map((l) => l.name).join('、')}',
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
          ),
        Expanded(child: _buildBody()),
      ],
    );
  }

  Widget _buildBody() {
    if (_loading) return const Center(child: CircularProgressIndicator());
    if (_error != null) return ErrorRetry(message: _error!, onRetry: _search);
    if (!_searched) {
      return const Center(
        child: Text(
          '输入片名、番号、演员或标签开始搜索',
          style: TextStyle(color: VelaColors.muted, fontSize: 13),
        ),
      );
    }
    if (_items.isEmpty && _persons.isEmpty && _tags.isEmpty) {
      return const Center(
        child: Text('没有找到结果', style: TextStyle(color: VelaColors.muted)),
      );
    }
    return CustomScrollView(
      controller: _scrollCtrl,
      slivers: [
        SliverPadding(
          padding: const EdgeInsets.fromLTRB(24, 4, 24, 0),
          sliver: SliverList(
            delegate: SliverChildListDelegate([
              if (_persons.isNotEmpty) ...[
                SectionTitle('演员', hint: '${_persons.length} 位'),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    for (final p in _persons)
                      InkWell(
                        onTap: () => Navigator.of(context).push(
                          velaPageRoute<void>(
                            builder: (_) => EntityPage(
                              api: widget.api,
                              kind: 'person',
                              id: p.id,
                            ),
                          ),
                        ),
                        borderRadius: BorderRadius.circular(999),
                        child: Container(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 12,
                            vertical: 7,
                          ),
                          decoration: BoxDecoration(
                            color: VelaColors.surface,
                            borderRadius: BorderRadius.circular(999),
                            border: Border.all(color: VelaColors.line),
                          ),
                          child: Text(
                            '${p.name} · ${p.workCount} 部',
                            style: const TextStyle(fontSize: 12),
                          ),
                        ),
                      ),
                  ],
                ),
              ],
              if (_tags.isNotEmpty) ...[
                SectionTitle('标签', hint: '${_tags.length} 个'),
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: [
                    for (final t in _tags)
                      InkWell(
                        onTap: () => Navigator.of(context).push(
                          velaPageRoute<void>(
                            builder: (_) => EntityPage(
                              api: widget.api,
                              kind: 'tag',
                              id: t.id,
                            ),
                          ),
                        ),
                        child: VelaTag(t.name),
                      ),
                  ],
                ),
              ],
              if (_items.isNotEmpty)
                SectionTitle('影片', hint: '${_items.length} 条结果'),
            ]),
          ),
        ),
        if (_items.isNotEmpty)
          PosterGridSliver(
            api: widget.api,
            items: _items,
            padding: const EdgeInsets.symmetric(horizontal: 24),
            onTap: _openItem,
          ),
        const SliverToBoxAdapter(child: SizedBox(height: 32)),
      ],
    );
  }

  void _openItem(WorkCard item) {
    if (item.isSeries) {
      Navigator.of(context).push(
        velaPageRoute<void>(
          builder: (_) =>
              SeriesPage(api: widget.api, seriesId: item.id, title: item.title),
        ),
      );
      return;
    }
    Navigator.of(context).push(
      velaPageRoute<void>(
        builder: (_) =>
            WorkDetailPage(api: widget.api, workId: item.id, title: item.title),
      ),
    );
  }
}
