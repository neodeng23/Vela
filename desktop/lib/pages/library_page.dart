import 'package:flutter/material.dart';

import '../api.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'work_page.dart';

/// One library's poster wall with sort + infinite scroll (60 per page).
class LibraryPage extends StatefulWidget {
  const LibraryPage({super.key, required this.api, required this.library});

  final ApiClient api;
  final Library library;

  @override
  State<LibraryPage> createState() => _LibraryPageState();
}

class _LibraryPageState extends State<LibraryPage> {
  final _scroll = ScrollController();
  final List<WorkCard> _items = [];
  int _total = 0;
  int _page = 0;
  bool _loading = false;
  String? _error;
  String _sort = 'recent';

  bool get _hasMore => _page == 0 || _items.length < _total;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onScroll);
    _reload();
  }

  @override
  void dispose() {
    _scroll.removeListener(_onScroll);
    _scroll.dispose();
    super.dispose();
  }

  void _onScroll() {
    if (!_scroll.hasClients) return;
    if (_scroll.position.pixels >= _scroll.position.maxScrollExtent - 900) {
      _loadMore();
    }
  }

  Future<void> _reload() async {
    setState(() {
      _items.clear();
      _page = 0;
      _total = 0;
      _error = null;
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
            child: Row(
              children: [
                const Text(
                  '排序',
                  style: TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
                const SizedBox(width: 8),
                DropdownButton<String>(
                  value: _sort,
                  dropdownColor: VelaColors.surface2,
                  underline: const SizedBox.shrink(),
                  style: const TextStyle(fontSize: 13, color: VelaColors.fg),
                  items: const [
                    DropdownMenuItem(value: 'recent', child: Text('最近更新')),
                    DropdownMenuItem(value: 'title', child: Text('标题')),
                    DropdownMenuItem(value: 'year', child: Text('年份')),
                    DropdownMenuItem(value: 'rating', child: Text('评分')),
                  ],
                  onChanged: (v) {
                    if (v == null || v == _sort) return;
                    setState(() => _sort = v);
                    _reload();
                  },
                ),
              ],
            ),
          ),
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
                : PosterGrid(
                    api: widget.api,
                    items: _items,
                    controller: _scroll,
                    onTap: (item) {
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
                    footerSliver: _loading
                        ? const SliverToBoxAdapter(
                            child: Padding(
                              padding: EdgeInsets.all(24),
                              child: Center(child: CircularProgressIndicator()),
                            ),
                          )
                        : const SliverToBoxAdapter(child: SizedBox(height: 24)),
                  ),
          ),
        ],
      ),
    );
  }
}
