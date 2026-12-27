part of '../admin_page.dart';

// ─────────────────────────── Unmatched ───────────────────────────

class _UnmatchedTab extends StatefulWidget {
  const _UnmatchedTab({
    super.key,
    required this.api,
    this.initialLibraryId = 0,
  });
  final ApiClient api;

  /// >0 时进来只看这个库的未匹配（媒体库卡片点「未匹配」传进来）。
  final int initialLibraryId;

  @override
  State<_UnmatchedTab> createState() => _UnmatchedTabState();
}

class _UnmatchedTabState extends State<_UnmatchedTab> {
  List<Map<String, dynamic>> _items = const [];
  List<Library> _libs = const [];
  bool _loading = true;
  String? _err;
  String _filter = 'all';
  bool _initialFilterApplied = false;
  String _text = '';
  int? _rescanning;
  String _msg = '';
  Set<int> _selected = {};
  bool _batching = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final res = await widget.api.unmatched(limit: 500);
      final libs = await widget.api.libraries();
      if (!mounted) return;
      setState(() {
        _items = asMapList(res is Map ? res['items'] : res);
        _libs = libs;
        _loading = false;
        _err = null;
        // 初始带库过滤：等库列表到位后再设，避免 DropdownButton 找不到当前值
        if (!_initialFilterApplied) {
          _initialFilterApplied = true;
          final id = widget.initialLibraryId;
          if (id > 0 && libs.any((l) => l.id == id)) _filter = '$id';
        }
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

  Future<void> _toggleAll(List<Map<String, dynamic>> items) async {
    final all =
        items.isNotEmpty &&
        items.every((it) => _selected.contains(asInt(it['id'])));
    setState(() {
      _selected = all ? {} : {for (final it in items) asInt(it['id'])};
    });
  }

  Future<void> _toggleOne(int id) async {
    setState(() {
      final next = {..._selected};
      if (!next.remove(id)) next.add(id);
      _selected = next;
    });
  }

  // 批量忽略：放过去不再管（离开未匹配池，文件本身不动）
  Future<void> _ignoreSelected(List<int> ids) async {
    if (ids.isEmpty) return;
    final ok = await confirmAction(
      context,
      title: '忽略未匹配文件',
      message: '忽略所选 ${ids.length} 个未匹配文件？它们会离开未匹配列表，文件本身不动。',
      confirmLabel: '忽略',
    );
    if (!ok || !mounted) return;
    setState(() {
      _batching = true;
      _msg = '';
    });
    try {
      final n = await widget.api.unmatchedIgnoreBatch(ids);
      if (!mounted) return;
      setState(() {
        _msg = '已忽略 $n 个文件（文件本身未动）';
        _selected = {};
      });
      await _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '批量忽略失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _batching = false);
    }
  }

  Future<void> _rescan(Map<String, dynamic> it) async {
    final libId = asInt(it['library_id']);
    final name = asStr(it['library_name']);
    final ok = await confirmAction(
      context,
      title: '重新扫描媒体库',
      message: '重新扫描「$name」？只触发扫描，不会删除文件。',
      confirmLabel: '扫描',
    );
    if (!ok || !mounted) return;
    setState(() {
      _rescanning = libId;
      _msg = '';
    });
    try {
      final id = await widget.api.scanLibrary(libId);
      if (mounted) setState(() => _msg = '已启动「$name」扫描任务 #$id');
    } catch (e) {
      if (mounted) setState(() => _msg = '重新扫描失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _rescanning = null);
    }
  }

  @override
  Widget build(BuildContext context) {
    final needle = _text.trim().toLowerCase();
    final items = _items.where((it) {
      if (_filter != 'all' && '${asInt(it['library_id'])}' != _filter) {
        return false;
      }
      if (needle.isEmpty) return true;
      return asStr(it['relative_path']).toLowerCase().contains(needle) ||
          asStr(it['file_name']).toLowerCase().contains(needle) ||
          asStr(it['parse_error']).toLowerCase().contains(needle);
    }).toList();
    final selectedIds = items
        .map((it) => asInt(it['id']))
        .where(_selected.contains)
        .toList();
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '未匹配',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '扫描后未能识别番号或匹配到作品的视频文件。最多加载 500 条；可勾选批量忽略（离开列表、文件不动），或重扫所在媒体库。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        if (_msg.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              _msg,
              style: const TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
          ),
        const SizedBox(height: 10),
        Row(
          children: [
            SizedBox(
              width: 260,
              child: TextField(
                onChanged: (v) => setState(() => _text = v),
                style: const TextStyle(fontSize: 12),
                decoration: const InputDecoration(
                  isDense: true,
                  hintText: '筛选文件名 / 错误…',
                  prefixIcon: Icon(Icons.search, size: 16),
                ),
              ),
            ),
            const SizedBox(width: 10),
            DropdownButton<String>(
              value: _filter,
              dropdownColor: VelaColors.surface2,
              underline: const SizedBox.shrink(),
              style: const TextStyle(fontSize: 12, color: VelaColors.fg),
              items: [
                const DropdownMenuItem(value: 'all', child: Text('全部媒体库')),
                for (final l in _libs)
                  DropdownMenuItem(
                    value: '${l.id}',
                    child: Text('${l.name}（${l.unmatchedCount}）'),
                  ),
              ],
              onChanged: (v) => setState(() {
                _filter = v ?? 'all';
                _selected = {};
              }),
            ),
            const Spacer(),
            Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Checkbox(
                  value:
                      items.isNotEmpty &&
                      items.every((it) => _selected.contains(asInt(it['id']))),
                  onChanged: items.isEmpty ? null : (_) => _toggleAll(items),
                  visualDensity: VisualDensity.compact,
                ),
                const Text(
                  '全选当前',
                  style: TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ],
            ),
            const SizedBox(width: 8),
            SizedBox(
              width: 140,
              child: OutlinedButton(
                onPressed: _batching || selectedIds.isEmpty
                    ? null
                    : () => _ignoreSelected(selectedIds),
                style: OutlinedButton.styleFrom(
                  visualDensity: VisualDensity.compact,
                  foregroundColor: Colors.amber.shade200,
                  side: BorderSide(color: Colors.amber.shade700),
                ),
                child: Text(
                  _batching ? '忽略中…' : '批量忽略（${selectedIds.length}）',
                  style: const TextStyle(fontSize: 11),
                ),
              ),
            ),
            const SizedBox(width: 10),
            Text(
              '显示 ${items.length} / 已加载 ${_items.length}',
              style: const TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
          ],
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
              child: Text('没有未匹配文件', style: TextStyle(color: VelaColors.muted)),
            ),
          )
        else
          Container(
            decoration: BoxDecoration(
              color: VelaColors.surface,
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
            ),
            clipBehavior: Clip.antiAlias,
            child: Column(
              children: [
                for (final it in items)
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 9,
                    ),
                    decoration: BoxDecoration(
                      border: Border(
                        bottom: BorderSide(
                          color: Colors.white.withValues(alpha: 0.05),
                        ),
                      ),
                    ),
                    child: Row(
                      children: [
                        Checkbox(
                          value: _selected.contains(asInt(it['id'])),
                          onChanged: (_) => _toggleOne(asInt(it['id'])),
                          visualDensity: VisualDensity.compact,
                        ),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                asStr(it['file_name']),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(fontSize: 13),
                              ),
                              Text(
                                asStr(it['relative_path']),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 11,
                                  color: VelaColors.dim,
                                  fontFamily: 'monospace',
                                ),
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(width: 8),
                        VelaTag(asStr(it['library_name'])),
                        if (asInt(it['size_bytes']) > 0) ...[
                          const SizedBox(width: 8),
                          Text(
                            formatBytes(asInt(it['size_bytes'])),
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
                          ),
                        ],
                        if (asStr(it['parsed_number']).isNotEmpty) ...[
                          const SizedBox(width: 8),
                          Text(
                            asStr(it['parsed_number']),
                            style: TextStyle(
                              fontSize: 11,
                              color: Colors.lightBlue.shade300,
                              fontFamily: 'monospace',
                            ),
                          ),
                        ],
                        const SizedBox(width: 8),
                        SizedBox(
                          width: 150,
                          child: Text(
                            asStr(it['parse_error']).isNotEmpty
                                ? asStr(it['parse_error'])
                                : '未识别',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: 11,
                              color: asStr(it['parse_error']).isNotEmpty
                                  ? Colors.amber.shade300
                                  : VelaColors.dim,
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        OutlinedButton(
                          onPressed: _rescanning == asInt(it['library_id'])
                              ? null
                              : () => _rescan(it),
                          style: OutlinedButton.styleFrom(
                            visualDensity: VisualDensity.compact,
                            padding: const EdgeInsets.symmetric(horizontal: 10),
                          ),
                          child: Text(
                            _rescanning == asInt(it['library_id'])
                                ? '扫描中…'
                                : '重扫该库',
                            style: const TextStyle(fontSize: 11),
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
          ),
      ],
    );
  }
}
