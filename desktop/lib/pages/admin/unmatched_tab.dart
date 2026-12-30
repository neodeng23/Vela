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
  int? _rowBusy;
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

  Future<void> _ignoreOne(Map<String, dynamic> it) async {
    final id = asInt(it['id']);
    final name = asStr(it['file_name']);
    final ok = await confirmAction(
      context,
      title: '忽略未匹配文件',
      message: '忽略「$name」？之后不再出现在未匹配列表（文件本身不动）。',
      confirmLabel: '忽略',
    );
    if (!ok || !mounted) return;
    setState(() {
      _rowBusy = id;
      _msg = '';
    });
    try {
      await widget.api.unmatchedIgnore(id);
      if (!mounted) return;
      setState(() {
        _selected = {..._selected}..remove(id);
        _msg = '已忽略「$name」';
      });
      await _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '忽略失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _rowBusy = null);
    }
  }

  Future<void> _attach(Map<String, dynamic> it) async {
    final id = asInt(it['id']);
    final name = asStr(it['file_name']);
    final workId = await showAppDialog<int>(
      context: context,
      builder: (_) => _AttachUnmatchedDialog(api: widget.api, item: it),
    );
    if (workId == null || !mounted) return;
    setState(() {
      _rowBusy = id;
      _msg = '';
    });
    try {
      final wid = await widget.api.unmatchedAttach(id, workId);
      if (!mounted) return;
      setState(() {
        _selected = {..._selected}..remove(id);
        _msg = '已把「$name」挂到作品 #$wid';
      });
      await _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '挂载失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _rowBusy = null);
    }
  }

  Future<void> _create(Map<String, dynamic> it) async {
    final id = asInt(it['id']);
    final name = asStr(it['file_name']);
    final workId = await showAppDialog<int>(
      context: context,
      builder: (_) => _CreateUnmatchedWorkDialog(api: widget.api, item: it),
    );
    if (workId == null || !mounted) return;
    setState(() {
      _selected = {..._selected}..remove(id);
      _msg = '已新建作品 #$workId 并挂上「$name」';
    });
    await _load();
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
          '扫描后未能识别番号或匹配到作品的视频文件。最多加载 500 条；可重扫、挂到已有作品、新建作品或忽略（单条/批量）。',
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
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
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
                          ],
                        ),
                        Padding(
                          padding: const EdgeInsets.only(left: 36, top: 6),
                          child: Wrap(
                            spacing: 6,
                            runSpacing: 6,
                            children: [
                              OutlinedButton(
                                onPressed:
                                    _rescanning == asInt(it['library_id'])
                                    ? null
                                    : () => _rescan(it),
                                style: OutlinedButton.styleFrom(
                                  visualDensity: VisualDensity.compact,
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                  ),
                                ),
                                child: Text(
                                  _rescanning == asInt(it['library_id'])
                                      ? '扫描中…'
                                      : '重扫该库',
                                  style: const TextStyle(fontSize: 11),
                                ),
                              ),
                              OutlinedButton(
                                onPressed: _rowBusy == asInt(it['id'])
                                    ? null
                                    : () => _attach(it),
                                style: OutlinedButton.styleFrom(
                                  visualDensity: VisualDensity.compact,
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                  ),
                                ),
                                child: const Text(
                                  '挂到已有',
                                  style: TextStyle(fontSize: 11),
                                ),
                              ),
                              OutlinedButton(
                                onPressed: _rowBusy == asInt(it['id'])
                                    ? null
                                    : () => _create(it),
                                style: OutlinedButton.styleFrom(
                                  visualDensity: VisualDensity.compact,
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                  ),
                                ),
                                child: const Text(
                                  '新建作品',
                                  style: TextStyle(fontSize: 11),
                                ),
                              ),
                              OutlinedButton(
                                onPressed: _rowBusy == asInt(it['id'])
                                    ? null
                                    : () => _ignoreOne(it),
                                style: OutlinedButton.styleFrom(
                                  visualDensity: VisualDensity.compact,
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                  ),
                                  foregroundColor: Colors.amber.shade200,
                                  side: BorderSide(
                                    color: Colors.amber.shade700,
                                  ),
                                ),
                                child: const Text(
                                  '忽略',
                                  style: TextStyle(fontSize: 11),
                                ),
                              ),
                            ],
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

class _AttachUnmatchedDialog extends StatefulWidget {
  const _AttachUnmatchedDialog({required this.api, required this.item});
  final ApiClient api;
  final Map<String, dynamic> item;

  @override
  State<_AttachUnmatchedDialog> createState() => _AttachUnmatchedDialogState();
}

class _AttachUnmatchedDialogState extends State<_AttachUnmatchedDialog> {
  late final TextEditingController _ctrl;
  List<WorkCard> _results = const [];
  bool _loading = false;
  int? _selected;
  String _err = '';
  int _seq = 0;

  @override
  void initState() {
    super.initState();
    _ctrl = TextEditingController(text: asStr(widget.item['parsed_number']));
    if (_ctrl.text.trim().isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _search();
      });
    }
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _search() async {
    final q = _ctrl.text.trim();
    if (q.isEmpty) {
      setState(() {
        _results = const [];
        _selected = null;
        _err = '';
      });
      return;
    }
    final seq = ++_seq;
    setState(() {
      _loading = true;
      _err = '';
    });
    try {
      final page = await widget.api.works(q: q, limit: 12);
      if (!mounted || seq != _seq) return;
      setState(() {
        _results = page.items;
        _loading = false;
        if (_selected != null && !page.items.any((w) => w.id == _selected)) {
          _selected = null;
        }
      });
    } catch (e) {
      if (!mounted || seq != _seq) return;
      setState(() {
        _loading = false;
        _err = friendlyError(e);
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: const Text('挂到已有作品', style: TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 520,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              asStr(widget.item['file_name']),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _ctrl,
                    autofocus: true,
                    onSubmitted: (_) => _search(),
                    decoration: const InputDecoration(
                      isDense: true,
                      hintText: '搜索番号 / 标题…',
                      prefixIcon: Icon(Icons.search, size: 16),
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                FilledButton(
                  onPressed: _loading ? null : _search,
                  child: const Text('搜索'),
                ),
              ],
            ),
            const SizedBox(height: 10),
            if (_loading)
              const LinearProgressIndicator(minHeight: 2)
            else if (_err.isNotEmpty)
              Text(
                _err,
                style: TextStyle(fontSize: 12, color: Colors.red.shade300),
              )
            else if (_results.isEmpty)
              Text(
                _ctrl.text.trim().isEmpty ? '输入番号或标题搜索要挂到的作品' : '没有找到匹配作品',
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              )
            else
              SizedBox(
                height: 240,
                child: ListView.builder(
                  itemCount: _results.length,
                  itemBuilder: (context, i) {
                    final w = _results[i];
                    final selected = _selected == w.id;
                    final kindLabel = w.kind == 'movie'
                        ? '电影'
                        : w.kind == 'series'
                        ? '剧集'
                        : w.kind == 'jav'
                        ? 'JAV'
                        : w.kind;
                    final bits = <String>[
                      '#${w.id}',
                      kindLabel,
                      if (w.year > 0) '${w.year}',
                      if (w.javNumber.isNotEmpty) w.javNumber,
                    ];
                    return InkWell(
                      onTap: () => setState(() => _selected = w.id),
                      borderRadius: BorderRadius.circular(6),
                      child: Padding(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 6,
                          vertical: 7,
                        ),
                        child: Row(
                          children: [
                            Icon(
                              selected
                                  ? Icons.radio_button_checked
                                  : Icons.radio_button_off,
                              size: 17,
                              color: selected
                                  ? VelaColors.accent
                                  : VelaColors.muted,
                            ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    w.title,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(fontSize: 12.5),
                                  ),
                                  Text(
                                    bits.join(' · '),
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(
                                      fontSize: 10.5,
                                      color: VelaColors.muted,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                      ),
                    );
                  },
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(null),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _selected == null
              ? null
              : () => Navigator.of(context).pop(_selected),
          child: const Text('挂到该作品'),
        ),
      ],
    );
  }
}

class _CreateUnmatchedWorkDialog extends StatefulWidget {
  const _CreateUnmatchedWorkDialog({required this.api, required this.item});
  final ApiClient api;
  final Map<String, dynamic> item;

  @override
  State<_CreateUnmatchedWorkDialog> createState() =>
      _CreateUnmatchedWorkDialogState();
}

class _CreateUnmatchedWorkDialogState
    extends State<_CreateUnmatchedWorkDialog> {
  String _kind = 'movie';
  late final TextEditingController _title;
  late final TextEditingController _year;
  late final TextEditingController _javNumber;
  String _family = 'censored';
  bool _busy = false;
  String _err = '';

  @override
  void initState() {
    super.initState();
    final name = asStr(widget.item['file_name']);
    final dot = name.lastIndexOf('.');
    _title = TextEditingController(
      text: dot > 0 ? name.substring(0, dot) : name,
    );
    _year = TextEditingController();
    _javNumber = TextEditingController(
      text: asStr(widget.item['parsed_number']),
    );
  }

  @override
  void dispose() {
    _title.dispose();
    _year.dispose();
    _javNumber.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final title = _title.text.trim();
    if (title.isEmpty) {
      setState(() => _err = '标题不能为空');
      return;
    }
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      final workId = await widget.api.unmatchedCreate(
        asInt(widget.item['id']),
        kind: _kind,
        title: title,
        year: int.tryParse(_year.text.trim()) ?? 0,
        javNumber: _javNumber.text.trim(),
        releaseFamily: _family,
      );
      if (mounted) Navigator.of(context).pop(workId);
    } catch (e) {
      if (mounted) setState(() => _err = '新建失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: const Text('新建作品并挂上文件', style: TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 480,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              asStr(widget.item['file_name']),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: DropdownButtonFormField<String>(
                    initialValue: _kind,
                    decoration: const InputDecoration(
                      labelText: '类型',
                      isDense: true,
                    ),
                    items: const [
                      DropdownMenuItem(value: 'movie', child: Text('电影')),
                      DropdownMenuItem(value: 'series', child: Text('剧集')),
                      DropdownMenuItem(value: 'jav', child: Text('JAV')),
                    ],
                    onChanged: (v) => setState(() => _kind = v ?? 'movie'),
                  ),
                ),
                const SizedBox(width: 10),
                SizedBox(
                  width: 110,
                  child: TextField(
                    controller: _year,
                    keyboardType: TextInputType.number,
                    decoration: const InputDecoration(
                      labelText: '年份',
                      isDense: true,
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _title,
              autofocus: true,
              decoration: const InputDecoration(labelText: '标题', isDense: true),
            ),
            if (_kind == 'jav') ...[
              const SizedBox(height: 10),
              Row(
                children: [
                  Expanded(
                    child: TextField(
                      controller: _javNumber,
                      decoration: const InputDecoration(
                        labelText: '番号',
                        isDense: true,
                      ),
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: DropdownButtonFormField<String>(
                      initialValue: _family,
                      decoration: const InputDecoration(
                        labelText: '片源家族',
                        isDense: true,
                      ),
                      items: const [
                        DropdownMenuItem(value: 'censored', child: Text('有码')),
                        DropdownMenuItem(value: 'amateur', child: Text('素人')),
                        DropdownMenuItem(
                          value: 'uncensored',
                          child: Text('无码'),
                        ),
                        DropdownMenuItem(value: 'fc2', child: Text('FC2')),
                        DropdownMenuItem(value: 'western', child: Text('欧美')),
                      ],
                      onChanged: (v) =>
                          setState(() => _family = v ?? 'censored'),
                    ),
                  ),
                ],
              ),
            ],
            if (_err.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  _err,
                  style: TextStyle(fontSize: 12, color: Colors.red.shade300),
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(null),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: Text(_busy ? '保存中…' : '创建并挂上'),
        ),
      ],
    );
  }
}
