import 'package:flutter/material.dart';

import '../api.dart';
import '../library_scope.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'work_page.dart';

/// 片商页：该片商的全部作品（跟随媒体库 scope，与演员/标签页一致）。
/// 片商目前是 work.maker 文本、没有独立资料表，所以这一页只有作品列表。
class MakerPage extends StatefulWidget {
  const MakerPage({super.key, required this.api, required this.name});

  final ApiClient api;
  final String name;

  @override
  State<MakerPage> createState() => _MakerPageState();
}

class _MakerPageState extends State<MakerPage> {
  WorkPage? _works;
  bool _loading = true;
  bool _loadingMore = false;
  String? _error;
  final ScrollController _scrollCtrl = ScrollController();
  LibraryScope? _scope;
  bool _started = false;

  @override
  void initState() {
    super.initState();
    _scrollCtrl.addListener(_onScroll);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final scope = LibraryScopeScope.maybeOf(context);
    final changed = !identical(scope, _scope);
    if (changed) {
      _scope?.removeListener(_onScopeChanged);
      _scope = scope;
      _scope?.addListener(_onScopeChanged);
    }
    if (!_started) {
      _started = true;
      _load();
    } else if (changed) {
      _reloadWorks();
    }
  }

  @override
  void dispose() {
    _scope?.removeListener(_onScopeChanged);
    _scrollCtrl.removeListener(_onScroll);
    _scrollCtrl.dispose();
    super.dispose();
  }

  void _onScopeChanged() {
    if (!mounted) return;
    _reloadWorks();
  }

  void _onScroll() {
    if (!_scrollCtrl.hasClients) return;
    if (_scrollCtrl.position.pixels >=
        _scrollCtrl.position.maxScrollExtent - 600) {
      _loadMoreWorks();
    }
  }

  Future<WorkPage> _fetchWorks(int page) {
    final scope = _scope;
    return widget.api.works(
      maker: widget.name,
      libraryIds: scope?.selected ?? const {},
      noLibraries: scope?.isNone ?? false,
      page: page,
      limit: 120,
    );
  }

  Future<void> _reloadWorks() async {
    try {
      final w = await _fetchWorks(1);
      if (!mounted) return;
      setState(() {
        _works = w;
        _error = null;
      });
    } catch (_) {}
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final w = await _fetchWorks(1);
      if (!mounted) return;
      setState(() {
        _works = w;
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

  Future<void> _loadMoreWorks() async {
    final w = _works;
    if (w == null || _loadingMore || w.items.length >= w.total) return;
    setState(() => _loadingMore = true);
    try {
      final next = await _fetchWorks(w.page + 1);
      if (!mounted) return;
      setState(() {
        _works = WorkPage(
          items: [...w.items, ...next.items],
          total: next.total,
          page: next.page,
          limit: next.limit,
        );
        _loadingMore = false;
      });
    } catch (_) {
      if (mounted) setState(() => _loadingMore = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    final works = _works;
    return CustomScrollView(
      controller: _scrollCtrl,
      slivers: [
        SliverPadding(
          padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
          sliver: SliverList(
            delegate: SliverChildListDelegate([
              Row(
                crossAxisAlignment: CrossAxisAlignment.center,
                children: [
                  const VelaTag('片商'),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Text(
                      widget.name,
                      style: const TextStyle(
                        fontSize: 22,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  if (works != null)
                    Text(
                      '共 ${works.total} 部',
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.muted,
                      ),
                    ),
                ],
              ),
              const SizedBox(height: 12),
            ]),
          ),
        ),
        if (works != null && works.items.isNotEmpty)
          PosterGridSliver(
            api: widget.api,
            items: works.items,
            padding: const EdgeInsets.symmetric(horizontal: 24),
            onTap: (w) {
              Navigator.of(context).push(
                velaPageRoute<void>(
                  builder: (_) => WorkDetailPage(
                    api: widget.api,
                    workId: w.id,
                    title: w.title,
                  ),
                ),
              );
            },
          ),
        if (works != null && works.items.isEmpty)
          SliverToBoxAdapter(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
              child: Wrap(
                spacing: 10,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  Text(
                    _scope?.filtered == true ? '当前媒体库筛选下没有作品' : '这个片商还没有作品',
                    style: const TextStyle(
                      fontSize: 13,
                      color: VelaColors.muted,
                    ),
                  ),
                  if (_scope?.filtered == true)
                    TextButton(
                      onPressed: () => _scope?.clear(),
                      child: const Text('显示全部媒体库'),
                    ),
                ],
              ),
            ),
          ),
        if (_loadingMore)
          const SliverToBoxAdapter(
            child: Padding(
              padding: EdgeInsets.only(top: 8),
              child: Center(child: CircularProgressIndicator()),
            ),
          ),
        const SliverToBoxAdapter(child: SizedBox(height: 40)),
      ],
    );
  }
}
