import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../api.dart';
import '../../models.dart';
import '../../theme.dart';
import '../../widgets.dart';

bool _isFilmKind(String kind) => kind == 'movie' || kind == 'series';

/// Opens the scrape dialog shared by the work page and the content page
/// context menu (right-click → 刮削). [query] prefills the name search
/// (typically the JAV number).
Future<void> showWorkScrapeDialog(
  BuildContext context, {
  required ApiClient api,
  required int workId,
  required String kind,
  required String title,
  required String query,
  required List<ScrapeRecordRef> records,
  required VoidCallback onDone,
}) {
  return showAppDialog<void>(
    context: context,
    builder: (dialogContext) => Dialog(
      backgroundColor: VelaColors.surface,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 820, maxHeight: 760),
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  const Text(
                    '刮削',
                    style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Text(
                      title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.muted,
                      ),
                    ),
                  ),
                  IconButton(
                    onPressed: () => Navigator.of(dialogContext).pop(),
                    icon: const Icon(Icons.close, size: 18),
                  ),
                ],
              ),
              WorkScrapePanel(
                api: api,
                workId: workId,
                kind: kind,
                title: title,
                query: query,
                records: records,
                onDone: () {
                  onDone();
                  if (dialogContext.mounted) {
                    Navigator.of(dialogContext).pop();
                  }
                },
              ),
            ],
          ),
        ),
      ),
    ),
  );
}

/// The scrape dialog body: adult works get two tabs (名称搜索 / 链接搜索),
/// movie / series keep the name-search entry + link block.
class WorkScrapePanel extends StatefulWidget {
  const WorkScrapePanel({
    super.key,
    required this.api,
    required this.workId,
    required this.kind,
    required this.title,
    required this.query,
    required this.records,
    required this.onDone,
  });

  final ApiClient api;
  final int workId;
  final String kind;
  final String title;
  final String query;
  final List<ScrapeRecordRef> records;
  final VoidCallback onDone;

  @override
  State<WorkScrapePanel> createState() => _WorkScrapePanelState();
}

class _WorkScrapePanelState extends State<WorkScrapePanel> {
  List<dynamic> _sources = const [];
  String _source = '';
  final _urlCtrl = TextEditingController();
  String _msg = '';
  String _busy = '';
  Map<String, dynamic>? _preview;
  final Map<String, bool> _checked = {};

  String _tab = 'name';
  List<Map<String, dynamic>> _links = const [];

  bool get _isFilm => _isFilmKind(widget.kind);

  @override
  void initState() {
    super.initState();
    _loadSources();
    if (!_isFilm) _loadLinks();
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

  Future<void> _loadLinks() async {
    try {
      final res = await widget.api.scrapeLinks(widget.workId);
      if (!mounted) return;
      setState(() => _links = asMapList(asMap(res)['items']));
    } catch (_) {
      if (mounted) setState(() => _links = const []);
    }
  }

  Future<void> _run({required bool useUrl, String? url}) async {
    setState(() {
      _busy = 'apply';
      _msg = '刮削中…';
    });
    try {
      final res = await widget.api.scrapeWork(
        widget.workId,
        url: useUrl ? (url ?? _urlCtrl.text.trim()) : '',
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

  Future<void> _openSiteLink(Map<String, dynamic> link) async {
    final url = asStr(link['url']);
    if (url.isEmpty) return;
    final ok = await launchUrl(
      Uri.parse(url),
      mode: LaunchMode.externalApplication,
    );
    if (!ok && mounted) {
      setState(() => _msg = '无法打开浏览器：$url');
    }
  }

  Widget _tabButton(String key, String label) {
    final active = _tab == key;
    return TextButton(
      onPressed: () => setState(() => _tab = key),
      style: TextButton.styleFrom(
        backgroundColor: active ? VelaColors.fg : null,
        foregroundColor: active ? VelaColors.bg : VelaColors.muted,
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 6),
        minimumSize: const Size(0, 32),
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        visualDensity: VisualDensity.compact,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(999),
          side: BorderSide(color: active ? Colors.transparent : Colors.white12),
        ),
      ),
      child: Text(
        label,
        style: TextStyle(
          fontSize: 12,
          fontWeight: active ? FontWeight.w600 : FontWeight.w400,
        ),
      ),
    );
  }

  /// 链接搜索 tab: pick a source, open its own site link, paste the found
  /// work-page URL back and scrape through it.
  Widget _buildLinkTab() {
    final activeLink =
        _links.where((l) => asStr(l['source']) == _source).firstOrNull ??
        (_links.isEmpty ? null : _links.first);
    final activeSource = activeLink == null ? '' : asStr(activeLink['source']);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            const Text(
              '刮削源',
              style: TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
            DropdownButton<String>(
              value: _links.any((l) => asStr(l['source']) == activeSource)
                  ? activeSource
                  : null,
              dropdownColor: VelaColors.surface2,
              underline: const SizedBox.shrink(),
              style: const TextStyle(fontSize: 12, color: VelaColors.fg),
              items: [
                for (final l in _links)
                  DropdownMenuItem(
                    value: asStr(l['source']),
                    child: Text(asStr(l['source'])),
                  ),
              ],
              onChanged: (v) => setState(() => _source = v ?? ''),
            ),
            if (activeLink != null)
              OutlinedButton.icon(
                onPressed: () => _openSiteLink(activeLink),
                icon: const Icon(Icons.open_in_new, size: 14),
                label: Text('打开 $activeSource 搜作品'),
              ),
          ],
        ),
        const SizedBox(height: 8),
        const Text(
          '到站点里搜到对应作品后，把作品页地址填到下面，再点「通过此地址获取」。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 8),
        Row(
          children: [
            Expanded(
              child: TextField(
                controller: _urlCtrl,
                onChanged: (_) => setState(() {}),
                style: const TextStyle(fontSize: 12),
                decoration: const InputDecoration(
                  isDense: true,
                  hintText: '粘贴作品页 URL',
                ),
              ),
            ),
            const SizedBox(width: 8),
            FilledButton(
              onPressed: _busy.isNotEmpty || _urlCtrl.text.trim().isEmpty
                  ? null
                  : () => _run(useUrl: true),
              child: Text(
                _busy == 'apply' && _urlCtrl.text.trim().isNotEmpty
                    ? '获取中…'
                    : '通过此地址获取',
              ),
            ),
          ],
        ),
      ],
    );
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
          if (widget.records.isNotEmpty) ...[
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
          ],
          if (_isFilm) ...[
            Wrap(
              spacing: 8,
              runSpacing: 8,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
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
                    onChanged: (_) => setState(() {}),
                    style: const TextStyle(fontSize: 12),
                    decoration: const InputDecoration(
                      isDense: true,
                      hintText: '作品页 URL（可选）',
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
                  onPressed: _busy.isNotEmpty
                      ? null
                      : () => _run(useUrl: false),
                  child: const Text('重新刮削'),
                ),
              ],
            ),
          ] else ...[
            Row(
              children: [
                _tabButton('name', '名称搜索'),
                const SizedBox(width: 6),
                _tabButton('link', '链接搜索'),
              ],
            ),
            const SizedBox(height: 10),
            if (_tab == 'name')
              NameSearchPanel(
                api: widget.api,
                workId: widget.workId,
                kind: widget.kind,
                initialQuery: widget.query.trim().isNotEmpty
                    ? widget.query
                    : widget.title,
                onDone: widget.onDone,
              )
            else
              _buildLinkTab(),
            const SizedBox(height: 10),
            const Divider(height: 1, color: Colors.white12),
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 6,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                OutlinedButton(
                  onPressed: _busy.isNotEmpty ? null : _previewRun,
                  child: Text(_busy == 'preview' ? '预览中…' : '预览字段'),
                ),
                OutlinedButton(
                  onPressed: _busy.isNotEmpty
                      ? null
                      : () => _run(useUrl: false),
                  child: const Text('按路由重新刮削'),
                ),
                if (_msg.isNotEmpty)
                  Text(
                    _msg,
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
              ],
            ),
          ],
          if (_isFilm && _msg.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Text(
                _msg,
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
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

/// Name search used both inside the adult scrape dialog tab and the
/// film "手动刮削" dialog: type a name/number, get candidates from the routed
/// sources, pick one to apply.
class NameSearchPanel extends StatefulWidget {
  const NameSearchPanel({
    super.key,
    required this.api,
    required this.workId,
    required this.kind,
    required this.initialQuery,
    required this.onDone,
    this.autofocus = false,
  });

  final ApiClient api;
  final int workId;
  final String kind;
  final String initialQuery;
  final VoidCallback onDone;
  final bool autofocus;

  @override
  State<NameSearchPanel> createState() => _NameSearchPanelState();
}

class _NameSearchPanelState extends State<NameSearchPanel> {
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
      setState(() => _msg = '请输入片名 / 番号 / 剧名');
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
      final failed = asMapList(
        m['sources'],
      ).where((s) => asStr(s['status']) != 'ok').toList();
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
      if (mounted) widget.onDone();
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
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Expanded(
              child: TextField(
                controller: _ctrl,
                autofocus: widget.autofocus,
                onSubmitted: (_) {
                  if (!_busy) _search();
                },
                decoration: const InputDecoration(
                  isDense: true,
                  hintText: '片名 / 番号 / 剧名',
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
                            _CandidatePoster(
                              api: widget.api,
                              url: asStr(c['poster_url']),
                            ),
                            const SizedBox(width: 10),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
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
                                            child: CircularProgressIndicator(
                                              strokeWidth: 2,
                                            ),
                                          ),
                                        ),
                                    ],
                                  ),
                                  if (asStr(c['overview']).isNotEmpty)
                                    Padding(
                                      padding: const EdgeInsets.only(top: 2),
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
    );
  }
}

class _CandidatePoster extends StatelessWidget {
  const _CandidatePoster({required this.api, required this.url});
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

/// Film manual scrape dialog (movie / series): search by name, pick a hit.
class ManualScrapeDialog extends StatelessWidget {
  const ManualScrapeDialog({
    super.key,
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
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: Text(
        kind == 'series' ? '手动刮削剧集' : '手动刮削电影',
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
            NameSearchPanel(
              api: api,
              workId: workId,
              kind: kind,
              initialQuery: initialQuery,
              autofocus: true,
              onDone: () {
                if (context.mounted) Navigator.of(context).pop(true);
              },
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
