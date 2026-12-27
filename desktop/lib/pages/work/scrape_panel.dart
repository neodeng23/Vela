part of '../work_page.dart';

class _ScrapePanel extends StatefulWidget {
  const _ScrapePanel({
    required this.api,
    required this.workId,
    required this.kind,
    required this.title,
    required this.records,
    required this.onDone,
  });
  final ApiClient api;
  final int workId;
  final String kind;
  final String title;
  final List<ScrapeRecordRef> records;
  final VoidCallback onDone;

  @override
  State<_ScrapePanel> createState() => _ScrapePanelState();
}

class _ScrapePanelState extends State<_ScrapePanel> {
  List<dynamic> _sources = const [];
  String _source = '';
  final _urlCtrl = TextEditingController();
  String _msg = '';
  String _busy = '';
  Map<String, dynamic>? _preview;
  final Map<String, bool> _checked = {};

  @override
  void initState() {
    super.initState();
    _loadSources();
  }

  @override
  void dispose() {
    _urlCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadSources() async {
    try {
      final res = await widget.api.scrapeSources();
      if (!mounted) return;
      setState(() {
        _sources = (res is Map && res['items'] is List)
            ? res['items'] as List
            : const [];
      });
    } catch (_) {}
  }

  Future<void> _run({required bool useUrl}) async {
    setState(() {
      _busy = 'apply';
      _msg = '刮削中…';
    });
    try {
      final res = await widget.api.scrapeWork(
        widget.workId,
        url: useUrl ? _urlCtrl.text.trim() : '',
      );
      if (!mounted) return;
      final m = asMap(res);
      final status = asStr(m['status']);
      final sources = asMapList(m['sources'])
          .map(
            (s) =>
                '${asStr(s['source'])}: ${asStr(s['status'])}${asStr(s['error']).isNotEmpty ? '（${asStr(s['error'])}）' : ''}',
          )
          .join('；');
      setState(() {
        if (status == 'ok') {
          final n = (m['fields'] is List) ? (m['fields'] as List).length : 0;
          _msg = '完成：已应用 $n 个字段${sources.isNotEmpty ? ' · $sources' : ''}';
        } else {
          _msg =
              '未生效：${status.isEmpty ? '未知状态' : status}${sources.isNotEmpty ? ' · $sources' : ''}';
        }
      });
      if (status == 'ok') widget.onDone();
    } catch (e) {
      if (mounted) setState(() => _msg = '失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = '');
    }
  }

  Future<void> _previewRun() async {
    setState(() {
      _busy = 'preview';
      _msg = '预览中…';
    });
    try {
      final res = await widget.api.scrapePreview(
        widget.workId,
        source: _source,
        url: _urlCtrl.text.trim(),
      );
      if (!mounted) return;
      final p = asMap(res);
      setState(() {
        _preview = p;
        _checked.clear();
        for (final f in asMapList(p['fields'])) {
          final key = asStr(f['key']);
          if (asBool(f['changed'])) _checked[key] = true;
        }
        _msg = asStr(p['status']) == 'ok'
            ? '预览完成：${asMapList(p['fields']).length} 个字段'
            : asStr(p['message']).isNotEmpty
            ? asStr(p['message'])
            : '预览状态：${asStr(p['status'])}';
      });
    } catch (e) {
      if (mounted) setState(() => _msg = '预览失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = '');
    }
  }

  Future<void> _applyPreview() async {
    final p = _preview;
    if (p == null || asStr(p['token']).isEmpty) return;
    final fields = <String>[];
    for (final f in asMapList(p['fields'])) {
      final key = asStr(f['key']);
      if (_checked[key] == true) fields.add(key);
    }
    if (fields.isEmpty) {
      setState(() => _msg = '至少勾选一个字段');
      return;
    }
    setState(() {
      _busy = 'apply';
      _msg = '应用中…';
    });
    try {
      final res = await widget.api.scrapeApply(
        widget.workId,
        asStr(p['token']),
        fields,
      );
      if (!mounted) return;
      final count = res is Map && res['fields'] is List
          ? (res['fields'] as List).length
          : fields.length;
      setState(() => _msg = '已应用 $count 个字段');
      widget.onDone();
    } catch (e) {
      if (mounted) setState(() => _msg = '应用失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = '');
    }
  }

  Future<void> _openManual() async {
    final ok = await showAppDialog<bool>(
      context: context,
      builder: (_) => ManualScrapeDialog(
        api: widget.api,
        workId: widget.workId,
        kind: widget.kind,
        initialQuery: widget.title,
      ),
    );
    if (ok == true && mounted) {
      setState(() => _msg = '已按所选条目刮削');
      widget.onDone();
    }
  }

  @override
  Widget build(BuildContext context) {
    final previewFields = _preview == null
        ? const <Map<String, dynamic>>[]
        : asMapList(_preview!['fields']);
    final previewSources = _preview == null
        ? const <Map<String, dynamic>>[]
        : asMapList(_preview!['sources']);
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Wrap(
            spacing: 8,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              const Text(
                '刮削记录',
                style: TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
              for (final r in widget.records)
                VelaTag('${r.source}: ${r.status}'),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              if (widget.kind == 'movie' || widget.kind == 'series')
                FilledButton(
                  onPressed: _busy.isNotEmpty ? null : _openManual,
                  style: FilledButton.styleFrom(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 8,
                    ),
                    visualDensity: VisualDensity.compact,
                  ),
                  child: const Text('按名称手动刮削…'),
                ),
              DropdownButton<String>(
                value: _source,
                dropdownColor: VelaColors.surface2,
                underline: const SizedBox.shrink(),
                style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                items: [
                  const DropdownMenuItem(value: '', child: Text('自动路由')),
                  for (final s in _sources)
                    DropdownMenuItem(
                      value: asStr(s['name']),
                      child: Text(asStr(s['name'])),
                    ),
                ],
                onChanged: (v) => setState(() => _source = v ?? ''),
              ),
              SizedBox(
                width: 280,
                child: TextField(
                  controller: _urlCtrl,
                  style: const TextStyle(fontSize: 12),
                  decoration: const InputDecoration(
                    isDense: true,
                    hintText: 'JavDB / JavBus 作品页 URL（可选）',
                  ),
                ),
              ),
              FilledButton(
                onPressed: _busy.isNotEmpty ? null : _previewRun,
                style: FilledButton.styleFrom(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 8,
                  ),
                  visualDensity: VisualDensity.compact,
                ),
                child: Text(_busy == 'preview' ? '预览中…' : '预览字段'),
              ),
              OutlinedButton(
                onPressed: _busy.isNotEmpty || _urlCtrl.text.trim().isEmpty
                    ? null
                    : () => _run(useUrl: true),
                child: const Text('链接刮削'),
              ),
              OutlinedButton(
                onPressed: _busy.isNotEmpty ? null : () => _run(useUrl: false),
                child: const Text('重新刮削'),
              ),
              if (_msg.isNotEmpty)
                Text(
                  _msg,
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
            ],
          ),
          if (_preview != null) ...[
            const SizedBox(height: 12),
            Container(
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(
                color: VelaColors.bg.withValues(alpha: 0.6),
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: Colors.white12),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Wrap(
                    spacing: 8,
                    runSpacing: 4,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      const Text(
                        '手动刮削预览',
                        style: TextStyle(
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      for (final s in previewSources)
                        VelaTag('${asStr(s['source'])}: ${asStr(s['status'])}'),
                      if (asStr(_preview!['token']).isNotEmpty) ...[
                        TextButton(
                          onPressed: () => setState(() {
                            _checked.clear();
                            for (final f in previewFields) {
                              _checked[asStr(f['key'])] = asBool(f['changed']);
                            }
                          }),
                          child: const Text('只勾变更'),
                        ),
                        TextButton(
                          onPressed: () => setState(() {
                            for (final f in previewFields) {
                              _checked[asStr(f['key'])] = true;
                            }
                          }),
                          child: const Text('全选'),
                        ),
                        FilledButton(
                          onPressed: _busy.isNotEmpty ? null : _applyPreview,
                          child: Text(
                            '应用勾选（${previewFields.where((f) => _checked[asStr(f['key'])] == true).length}）',
                          ),
                        ),
                      ],
                    ],
                  ),
                  if (previewFields.isEmpty)
                    Text(
                      asStr(_preview!['message']).isNotEmpty
                          ? asStr(_preview!['message'])
                          : '没有可预览的字段',
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.muted,
                      ),
                    )
                  else
                    ConstrainedBox(
                      constraints: const BoxConstraints(maxHeight: 320),
                      child: SingleChildScrollView(
                        child: Column(
                          children: [
                            for (final f in previewFields)
                              InkWell(
                                onTap: () => setState(() {
                                  final k = asStr(f['key']);
                                  _checked[k] = !(_checked[k] == true);
                                }),
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    vertical: 4,
                                  ),
                                  child: Row(
                                    children: [
                                      Checkbox(
                                        value:
                                            _checked[asStr(f['key'])] == true,
                                        onChanged: (v) => setState(() {
                                          _checked[asStr(f['key'])] = v == true;
                                        }),
                                        visualDensity: VisualDensity.compact,
                                      ),
                                      SizedBox(
                                        width: 110,
                                        child: Text(
                                          asStr(f['key']),
                                          style: const TextStyle(
                                            fontSize: 11,
                                            color: VelaColors.muted,
                                          ),
                                        ),
                                      ),
                                      Expanded(
                                        child: Text(
                                          _fmtPreview(f['current']),
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: const TextStyle(
                                            fontSize: 11,
                                            color: VelaColors.dim,
                                            decoration:
                                                TextDecoration.lineThrough,
                                          ),
                                        ),
                                      ),
                                      const Padding(
                                        padding: EdgeInsets.symmetric(
                                          horizontal: 6,
                                        ),
                                        child: Text('→'),
                                      ),
                                      Expanded(
                                        child: Text(
                                          _fmtPreview(f['proposed']),
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: TextStyle(
                                            fontSize: 11,
                                            color: asBool(f['changed'])
                                                ? VelaColors.fg
                                                : VelaColors.muted,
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
                    ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }

  String _fmtPreview(dynamic v) {
    if (v == null || '$v'.isEmpty) return '（空）';
    if (v is List) {
      return v.isEmpty ? '（空）' : v.map((e) => '$e').join('、');
    }
    if (v is Map) return '$v';
    return '$v';
  }
}
