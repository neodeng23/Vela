part of '../admin_page.dart';

class _TagsTab extends StatefulWidget {
  const _TagsTab({required this.api});
  final ApiClient api;

  @override
  State<_TagsTab> createState() => _TagsTabState();
}

class _TagsTabState extends State<_TagsTab> {
  List<Tag> _items = const [];
  bool _loading = true;
  String? _err;
  String _text = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final items = await widget.api.tags(limit: 500);
      if (!mounted) return;
      setState(() {
        _items = items;
        _loading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _err = friendlyError(e);
          _loading = false;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final needle = _text.trim().toLowerCase();
    final items = _items
        .where((t) => needle.isEmpty || t.name.toLowerCase().contains(needle))
        .toList();
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '标签',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '按作品数排序（最多 500 个）。点标签进入对应作品浏览页。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 10),
        SizedBox(
          width: 280,
          child: TextField(
            onChanged: (v) => setState(() => _text = v),
            style: const TextStyle(fontSize: 12),
            decoration: const InputDecoration(
              isDense: true,
              hintText: '筛选标签…',
              prefixIcon: Icon(Icons.search, size: 16),
            ),
          ),
        ),
        const SizedBox(height: 10),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else if (items.isEmpty)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(
              child: Text('没有标签', style: TextStyle(color: VelaColors.muted)),
            ),
          )
        else
          LayoutBuilder(
            builder: (context, constraints) {
              final cols = (constraints.maxWidth / 190).floor().clamp(2, 6);
              const spacing = 8.0;
              final width =
                  (constraints.maxWidth - spacing * (cols - 1)) / cols;
              return Wrap(
                spacing: spacing,
                runSpacing: spacing,
                children: [
                  for (final t in items)
                    SizedBox(
                      width: width,
                      child: InkWell(
                        onTap: () => Navigator.of(context).push(
                          velaPageRoute<void>(
                            name: 'entity',
                            builder: (_) => EntityPage(
                              api: widget.api,
                              kind: 'tag',
                              id: t.id,
                            ),
                          ),
                        ),
                        borderRadius: BorderRadius.circular(8),
                        child: Container(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 10,
                            vertical: 9,
                          ),
                          decoration: BoxDecoration(
                            color: VelaColors.surface,
                            borderRadius: BorderRadius.circular(8),
                            border: Border.all(
                              color: Colors.white.withValues(alpha: 0.06),
                            ),
                          ),
                          child: Row(
                            children: [
                              const Icon(
                                Icons.sell_outlined,
                                size: 14,
                                color: VelaColors.dim,
                              ),
                              const SizedBox(width: 6),
                              Expanded(
                                child: Text(
                                  t.name,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(fontSize: 12),
                                ),
                              ),
                              const SizedBox(width: 4),
                              Text(
                                '${t.workCount}',
                                style: const TextStyle(
                                  fontSize: 11,
                                  color: VelaColors.muted,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                ],
              );
            },
          ),
      ],
    );
  }
}
