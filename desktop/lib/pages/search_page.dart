import 'package:flutter/material.dart';

import '../api.dart';
import '../library_scope.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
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
  bool _searched = false;
  String? _error;
  List<WorkCard> _items = const [];

  @override
  void initState() {
    super.initState();
    widget.scope.addListener(_onScopeChanged);
  }

  @override
  void dispose() {
    widget.scope.removeListener(_onScopeChanged);
    _ctrl.dispose();
    super.dispose();
  }

  void _onScopeChanged() {
    if (!mounted) return;
    setState(() {});
    if (_searched && _ctrl.text.trim().isNotEmpty) _search();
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
      final res = await widget.api.works(
        q: q,
        limit: 120,
        libraryIds: widget.scope.selected,
        noLibraries: widget.scope.isNone,
      );
      if (!mounted) return;
      setState(() => _items = res.items);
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
                    hintText: '搜索标题 / 番号',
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
          '输入片名或番号开始搜索',
          style: TextStyle(color: VelaColors.muted, fontSize: 13),
        ),
      );
    }
    if (_items.isEmpty) {
      return const Center(
        child: Text('没有找到结果', style: TextStyle(color: VelaColors.muted)),
      );
    }
    return PosterGrid(
      api: widget.api,
      items: _items,
      onTap: (item) {
        Navigator.of(context).push(
          MaterialPageRoute<void>(
            builder: (_) => WorkDetailPage(
              api: widget.api,
              workId: item.id,
              title: item.title,
            ),
          ),
        );
      },
    );
  }
}
