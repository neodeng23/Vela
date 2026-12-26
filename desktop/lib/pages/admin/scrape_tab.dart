part of '../admin_page.dart';

// ─────────────────────────── Scrape ───────────────────────────

class _ScrapeTab extends StatefulWidget {
  const _ScrapeTab({required this.api});
  final ApiClient api;

  @override
  State<_ScrapeTab> createState() => _ScrapeTabState();
}

class _ScrapeTabState extends State<_ScrapeTab> {
  List<Map<String, dynamic>> _sources = const [];
  Map<String, dynamic> _routing = const {};
  List<Library> _libs = const [];
  bool _loading = true;
  String? _err;
  String _msg = '';
  int _batchLib = 0;
  final _batchLimit = TextEditingController();
  bool _batchAll = false;
  bool _batchBusy = false;
  bool _editing = false;
  final _draft = TextEditingController();

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _batchLimit.dispose();
    _draft.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final sources = await widget.api.scrapeSources();
      final routing = await widget.api.scrapeRouting();
      final libs = await widget.api.libraries();
      if (!mounted) return;
      setState(() {
        _sources = asMapList(sources is Map ? sources['items'] : sources);
        _routing = asMap(routing);
        _libs = libs;
        _loading = false;
        _err = null;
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

  Future<void> _clearCooldown(String name) async {
    try {
      await widget.api.clearCooldown(name);
      if (mounted) setState(() => _msg = '已清除 $name 冷却');
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '失败：${friendlyError(e)}');
    }
  }

  Future<void> _startBatch() async {
    final lib = _libs.where((l) => l.id == _batchLib).firstOrNull;
    if (lib == null) {
      setState(() => _msg = '先选择要刮削的媒体库');
      return;
    }
    final limitText = _batchLimit.text.trim();
    final limit = limitText.isEmpty ? 0 : int.tryParse(limitText);
    if (limit == null || limit < 0) {
      setState(() => _msg = '数量上限必须是非负整数（留空 = 不限）');
      return;
    }
    final scope = _batchAll ? '全部作品重刮（包含已刮过的）' : '只处理还没有成功刮削记录的作品';
    final ok = await confirmAction(
      context,
      title: '启动批量刮削',
      message:
          '给「${lib.name}」启动批量刮削？$scope${limit > 0 ? '，最多 $limit 部' : ''}。\n这会按各源节流/冷却与预算后台运行，不会删除源文件。',
      confirmLabel: '启动',
    );
    if (!ok || !mounted) return;
    setState(() {
      _batchBusy = true;
      _msg = '';
    });
    try {
      final id = await widget.api.scrapeLibrary(
        lib.id,
        limit: limit,
        all: _batchAll,
      );
      if (mounted) {
        setState(() => _msg = '已启动「${lib.name}」刮削任务 #$id（进度看任务中心）');
      }
    } catch (e) {
      if (mounted) setState(() => _msg = '启动失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _batchBusy = false);
    }
  }

  Future<void> _saveRouting() async {
    try {
      final decoded = jsonDecode(_draft.text.trim().isEmpty ? '{}' : _draft.text);
      await widget.api.putScrapeRouting(decoded);
      if (!mounted) return;
      setState(() {
        _editing = false;
        _msg = '刮削路由已保存';
      });
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '保存失败：${friendlyError(e)}');
    }
  }

  String _fmtSec(dynamic v) {
    final n = asInt(v);
    if (n <= 0) return '0s';
    if (n < 60) return '${n}s';
    if (n < 3600) return '${(n / 60).toStringAsFixed(n % 60 == 0 ? 0 : 1)}m';
    return '${(n / 3600).toStringAsFixed(1)}h';
  }

  @override
  Widget build(BuildContext context) {
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '刮削源',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '各源节流参数、冷却状态与路由优先级。冷却由后台预算/源站限流自动触发，也可手动清除。',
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
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else ...[
          const SizedBox(height: 14),
          const Text(
            '源状态 / 冷却',
            style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 8),
          LayoutBuilder(
            builder: (context, constraints) {
              final cols = constraints.maxWidth >= 960 ? 2 : 1;
              const spacing = 12.0;
              final width =
                  (constraints.maxWidth - spacing * (cols - 1)) / cols;
              return Wrap(
                spacing: spacing,
                runSpacing: spacing,
                children: [
                  for (final s in _sources)
                    SizedBox(
                      width: width,
                      child: _sourceCard(s),
                    ),
                ],
              );
            },
          ),
          const SizedBox(height: 18),
          const Text(
            '批量刮削',
            style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 8),
          Container(
            padding: const EdgeInsets.all(14),
            decoration: BoxDecoration(
              color: VelaColors.surface,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Wrap(
                  spacing: 10,
                  runSpacing: 10,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    SizedBox(
                      width: 240,
                      child: DropdownButtonFormField<int>(
                        initialValue: _batchLib == 0 ? null : _batchLib,
                        decoration: const InputDecoration(
                          labelText: '媒体库',
                          isDense: true,
                        ),
                        dropdownColor: VelaColors.surface2,
                        items: [
                          for (final l in _libs)
                            DropdownMenuItem(
                              value: l.id,
                              child: Text(
                                '${l.name}（${l.source} · ${l.videoCount}）',
                              ),
                            ),
                        ],
                        onChanged: (v) =>
                            setState(() => _batchLib = v ?? 0),
                      ),
                    ),
                    SizedBox(
                      width: 150,
                      child: TextField(
                        controller: _batchLimit,
                        keyboardType: TextInputType.number,
                        decoration: const InputDecoration(
                          labelText: '数量上限（留空不限）',
                          isDense: true,
                        ),
                      ),
                    ),
                    Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Checkbox(
                          value: _batchAll,
                          onChanged: (v) =>
                              setState(() => _batchAll = v == true),
                        ),
                        const Text(
                          '全部重刮（默认只刮没成功过的）',
                          style: TextStyle(fontSize: 12),
                        ),
                      ],
                    ),
                    FilledButton.icon(
                      onPressed: _batchBusy ? null : _startBatch,
                      icon: const Icon(Icons.storage, size: 15),
                      label: Text(_batchBusy ? '启动中…' : '启动批量刮削'),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                const Text(
                  '后台任务，按各源 Policy、冷却与请求预算节流；17k 全库是小时级长跑，只刮少量验证可填上限。',
                  style: TextStyle(fontSize: 11, color: VelaColors.dim),
                ),
              ],
            ),
          ),
          const SizedBox(height: 18),
          Row(
            children: [
              const Text(
                '路由与字段优先级',
                style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
              ),
              const Spacer(),
              if (!_editing)
                OutlinedButton(
                  onPressed: () {
                    _draft.text = const JsonEncoder.withIndent('  ').convert(
                      asMap(_routing['overrides']),
                    );
                    setState(() => _editing = true);
                  },
                  child: const Text('高级覆盖（JSON）'),
                )
              else ...[
                FilledButton(
                  onPressed: _saveRouting,
                  child: const Text('保存'),
                ),
                const SizedBox(width: 8),
                OutlinedButton(
                  onPressed: () => setState(() => _editing = false),
                  child: const Text('取消'),
                ),
              ],
            ],
          ),
          const SizedBox(height: 8),
          if (_editing)
            Container(
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: VelaColors.surface,
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: Colors.white12),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  TextField(
                    controller: _draft,
                    maxLines: 10,
                    style: const TextStyle(
                      fontSize: 12,
                      fontFamily: 'monospace',
                    ),
                    decoration: const InputDecoration(isDense: true),
                  ),
                  const SizedBox(height: 6),
                  const Text(
                    '形如 {"routes":{"jav_censored":["r18dev","dmm","javdb"]},"priorities":{"jav_censored":{"title":["javdb"]}}}；留 {} 恢复默认。',
                    style: TextStyle(fontSize: 11, color: VelaColors.dim),
                  ),
                ],
              ),
            )
          else
            LayoutBuilder(
              builder: (context, constraints) {
                final cols = constraints.maxWidth >= 960 ? 2 : 1;
                const spacing = 12.0;
                final width =
                    (constraints.maxWidth - spacing * (cols - 1)) / cols;
                final items = asMapList(_routing['items']);
                return Wrap(
                  spacing: spacing,
                  runSpacing: spacing,
                  children: [
                    for (final k in items)
                      SizedBox(width: width, child: _routingCard(k)),
                  ],
                );
              },
            ),
        ],
      ],
    );
  }

  Widget _sourceCard(Map<String, dynamic> s) {
    final name = asStr(s['name']);
    final policy = asMap(s['policy']);
    final cooldown = asMap(s['cooldown']);
    final active = asBool(cooldown['active']);
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                width: 8,
                height: 8,
                decoration: BoxDecoration(
                  color: active
                      ? Colors.amber.shade400
                      : Colors.greenAccent.shade400,
                  shape: BoxShape.circle,
                ),
              ),
              const SizedBox(width: 8),
              Text(
                name,
                style: const TextStyle(
                  fontSize: 14,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const Spacer(),
              VelaTag(active ? '冷却中' : '正常'),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 18,
            runSpacing: 8,
            children: [
              _kv('主机间隔', '${asInt(policy['host_interval_sec'])}s'),
              _kv(
                '搜索间隔',
                asInt(policy['search_interval_sec']) > 0
                    ? '${asInt(policy['search_interval_sec'])}s'
                    : '同主机',
              ),
              _kv('每问预算', '${asInt(policy['max_requests'])} 次'),
              _kv('403/拒绝停', _fmtSec(policy['refuse_pause_sec'])),
              _kv('封顶', _fmtSec(policy['refuse_cap_sec'])),
              _kv('429 限流停', _fmtSec(policy['rate_limit_pause_sec'])),
            ],
          ),
          if (active)
            Container(
              margin: const EdgeInsets.only(top: 10),
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              decoration: BoxDecoration(
                color: Colors.amber.withValues(alpha: 0.06),
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: Colors.amber.withValues(alpha: 0.2)),
              ),
              child: Row(
                children: [
                  Expanded(
                    child: Text(
                      '冷却至 ${asStr(cooldown['until'])} · strikes ${asInt(cooldown['strikes'])}${asStr(cooldown['reason']).isNotEmpty ? ' · ${asStr(cooldown['reason'])}' : ''}',
                      style: TextStyle(
                        fontSize: 11,
                        color: Colors.amber.shade200,
                      ),
                    ),
                  ),
                  OutlinedButton(
                    onPressed: () => _clearCooldown(name),
                    style: OutlinedButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                      padding: const EdgeInsets.symmetric(horizontal: 10),
                    ),
                    child: const Text('清除冷却', style: TextStyle(fontSize: 11)),
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }

  Widget _kv(String k, String v) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(k, style: const TextStyle(fontSize: 10, color: VelaColors.dim)),
        Text(
          v,
          style: const TextStyle(fontSize: 12, fontFamily: 'monospace'),
        ),
      ],
    );
  }

  Widget _routingCard(Map<String, dynamic> k) {
    final route = (k['route'] is List)
        ? (k['route'] as List).map((e) => '$e').toList()
        : <String>[];
    final priority = asMap(k['priority']);
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            asStr(k['kind']),
            style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 8),
          Wrap(
            spacing: 6,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              const Text(
                '路由',
                style: TextStyle(fontSize: 11, color: VelaColors.dim),
              ),
              if (route.isEmpty)
                const Text(
                  '（空）',
                  style: TextStyle(fontSize: 11, color: VelaColors.dim),
                )
              else
                for (var i = 0; i < route.length; i++) ...[
                  if (i > 0)
                    const Icon(
                      Icons.chevron_right,
                      size: 13,
                      color: VelaColors.dim,
                    ),
                  VelaTag(route[i]),
                ],
            ],
          ),
          const SizedBox(height: 8),
          if (priority.isEmpty)
            const Text(
              '没有字段覆盖，使用默认优先级',
              style: TextStyle(fontSize: 11, color: VelaColors.dim),
            )
          else
            for (final e in priority.entries)
              Padding(
                padding: const EdgeInsets.only(bottom: 3),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    SizedBox(
                      width: 96,
                      child: Text(
                        e.key,
                        style: const TextStyle(
                          fontSize: 11,
                          color: VelaColors.dim,
                        ),
                      ),
                    ),
                    Expanded(
                      child: Text(
                        e.value is List
                            ? (e.value as List).map((x) => '$x').join(' › ')
                            : '—',
                        style: const TextStyle(
                          fontSize: 11,
                          color: VelaColors.muted,
                        ),
                      ),
                    ),
                  ],
                ),
              ),
        ],
      ),
    );
  }
}
