part of '../work_page.dart';

class ManualScrapeDialog extends StatefulWidget {
  const ManualScrapeDialog({
    required this.api,
    required this.workId,
    required this.kind,
    required this.initialQuery,
  });

  final ApiClient api;
  final int workId;
  final String kind;
  final String initialQuery;

  @override
  State<ManualScrapeDialog> createState() => ManualScrapeDialogState();
}

class ManualScrapeDialogState extends State<ManualScrapeDialog> {
  late final TextEditingController _ctrl;
  List<Map<String, dynamic>> _items = const [];
  bool _busy = false;
  String _picking = '';
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _ctrl = TextEditingController(text: widget.initialQuery.trim());
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _search() async {
    final q = _ctrl.text.trim();
    if (q.isEmpty) {
      setState(() => _msg = '请输入片名或剧名');
      return;
    }
    setState(() {
      _busy = true;
      _msg = '搜索中…';
      _items = const [];
    });
    try {
      final res = await widget.api.scrapeSearch(widget.workId, q);
      if (!mounted) return;
      final m = asMap(res);
      final items = asMapList(m['items']);
      final failed = asMapList(m['sources'])
          .where((s) => asStr(s['status']) != 'ok')
          .toList();
      setState(() {
        _items = items;
        _msg = items.isNotEmpty
            ? '找到 ${items.length} 个候选，点击选择'
            : failed.isNotEmpty
            ? '没有结果（${failed.map((s) => '${asStr(s['source'])}: ${asStr(s['status'])}').join('；')}）'
            : '没有找到匹配的结果';
      });
    } catch (e) {
      if (mounted) setState(() => _msg = '搜索失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pick(Map<String, dynamic> c) async {
    final source = asStr(c['source']);
    final id = asStr(c['id']);
    setState(() {
      _picking = '$source:$id';
      _msg = '刮削中…';
    });
    try {
      await widget.api.scrapeCandidate(widget.workId, source, id);
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) {
        setState(() {
          _picking = '';
          _msg = '刮削失败：${friendlyError(e)}';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: Text(
        widget.kind == 'series' ? '手动刮削剧集' : '手动刮削电影',
        style: const TextStyle(fontSize: 16),
      ),
      content: SizedBox(
        width: 560,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              '输入剧名 / 片名搜索，选一个匹配的条目',
              style: TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _ctrl,
                    autofocus: true,
                    onSubmitted: (_) {
                      if (!_busy) _search();
                    },
                    decoration: const InputDecoration(
                      isDense: true,
                      hintText: '片名 / 剧名',
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                FilledButton(
                  onPressed: _busy ? null : _search,
                  child: Text(_busy ? '搜索中…' : '搜索'),
                ),
              ],
            ),
            if (_msg.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  _msg,
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ),
            if (_items.isNotEmpty)
              ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 380),
                child: SingleChildScrollView(
                  child: Column(
                    children: [
                      for (final c in _items)
                        InkWell(
                          onTap: _picking.isNotEmpty ? null : () => _pick(c),
                          child: Padding(
                            padding: const EdgeInsets.symmetric(vertical: 6),
                            child: Row(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                _ManualCandidatePoster(
                                  api: widget.api,
                                  url: asStr(c['poster_url']),
                                ),
                                const SizedBox(width: 10),
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: [
                                      Row(
                                        children: [
                                          Expanded(
                                            child: Text(
                                              asStr(c['title']),
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: const TextStyle(
                                                fontSize: 13,
                                                fontWeight: FontWeight.w600,
                                              ),
                                            ),
                                          ),
                                          if (asInt(c['year']) > 0)
                                            Padding(
                                              padding: const EdgeInsets.only(
                                                left: 6,
                                              ),
                                              child: Text(
                                                '${asInt(c['year'])}',
                                                style: const TextStyle(
                                                  fontSize: 12,
                                                  color: VelaColors.muted,
                                                ),
                                              ),
                                            ),
                                          const SizedBox(width: 6),
                                          VelaTag(asStr(c['source'])),
                                          if (_picking ==
                                              '${asStr(c['source'])}:${asStr(c['id'])}')
                                            const Padding(
                                              padding: EdgeInsets.only(left: 6),
                                              child: SizedBox(
                                                width: 12,
                                                height: 12,
                                                child:
                                                    CircularProgressIndicator(
                                                      strokeWidth: 2,
                                                    ),
                                              ),
                                            ),
                                        ],
                                      ),
                                      if (asStr(c['overview']).isNotEmpty)
                                        Padding(
                                          padding: const EdgeInsets.only(
                                            top: 2,
                                          ),
                                          child: Text(
                                            asStr(c['overview']),
                                            maxLines: 2,
                                            overflow: TextOverflow.ellipsis,
                                            style: const TextStyle(
                                              fontSize: 11,
                                              color: VelaColors.muted,
                                              height: 1.3,
                                            ),
                                          ),
                                        ),
                                    ],
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
      ],
    );
  }
}

class _ManualCandidatePoster extends StatelessWidget {
  const _ManualCandidatePoster({required this.api, required this.url});
  final ApiClient api;
  final String url;

  @override
  Widget build(BuildContext context) {
    const placeholder = SizedBox(
      width: 44,
      height: 62,
      child: DecoratedBox(
        decoration: BoxDecoration(color: VelaColors.surface2),
      ),
    );
    if (url.isEmpty) return placeholder;
    return ClipRRect(
      borderRadius: BorderRadius.circular(4),
      child: Image(
        image: VelaImageProvider(url, client: api.imageHttpClient),
        width: 44,
        height: 62,
        fit: BoxFit.cover,
        errorBuilder: (_, _, _) => placeholder,
      ),
    );
  }
}
