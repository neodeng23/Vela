import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'entity_page.dart';
import 'library_page.dart';

class AdminPage extends StatefulWidget {
  const AdminPage({super.key, required this.api});
  final ApiClient api;

  @override
  State<AdminPage> createState() => _AdminPageState();
}

class _AdminPageState extends State<AdminPage> {
  String _tab = 'overview';

  static const _tabs = [
    ('overview', '概览', Icons.dashboard_outlined),
    ('libraries', '媒体库', Icons.video_library_outlined),
    ('unmatched', '未匹配', Icons.error_outline),
    ('duplicates', '重复媒体', Icons.copy_outlined),
    ('people', '演员', Icons.people_outline),
    ('tags', '标签', Icons.sell_outlined),
    ('jobs', '任务中心', Icons.task_alt),
    ('scrape', '刮削源', Icons.storage_outlined),
    ('account', '115 账号', Icons.account_circle_outlined),
  ];

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        Container(
          padding: const EdgeInsets.fromLTRB(24, 14, 24, 10),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text(
                'VELA ADMIN',
                style: TextStyle(
                  fontSize: 10,
                  letterSpacing: 2,
                  color: VelaColors.dim,
                ),
              ),
              const SizedBox(height: 2),
              const Text(
                '管理控制台',
                style: TextStyle(fontSize: 22, fontWeight: FontWeight.w700),
              ),
              const SizedBox(height: 10),
              SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: [
                    for (final t in _tabs)
                      Padding(
                        padding: const EdgeInsets.only(right: 6),
                        child: InkWell(
                          onTap: () => setState(() => _tab = t.$1),
                          borderRadius: BorderRadius.circular(999),
                          child: Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 14,
                              vertical: 8,
                            ),
                            decoration: BoxDecoration(
                              color: _tab == t.$1
                                  ? VelaColors.fg
                                  : VelaColors.surface,
                              borderRadius: BorderRadius.circular(999),
                              border: Border.all(
                                color: _tab == t.$1
                                    ? VelaColors.fg
                                    : VelaColors.line,
                              ),
                            ),
                            child: Row(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Icon(
                                  t.$3,
                                  size: 15,
                                  color: _tab == t.$1
                                      ? VelaColors.bg
                                      : VelaColors.muted,
                                ),
                                const SizedBox(width: 6),
                                Text(
                                  t.$2,
                                  style: TextStyle(
                                    fontSize: 12,
                                    color: _tab == t.$1
                                        ? VelaColors.bg
                                        : VelaColors.muted,
                                    fontWeight: _tab == t.$1
                                        ? FontWeight.w600
                                        : FontWeight.w400,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
            ],
          ),
        ),
        const Divider(height: 1, color: VelaColors.line),
        Expanded(
          child: switch (_tab) {
            'overview' => _OverviewTab(
              api: widget.api,
              onNavigate: (t) => setState(() => _tab = t),
            ),
            'libraries' => _LibrariesTab(api: widget.api),
            'unmatched' => _UnmatchedTab(api: widget.api),
            'duplicates' => _DuplicatesTab(api: widget.api),
            'people' => _PeopleTab(api: widget.api),
            'tags' => _TagsTab(api: widget.api),
            'jobs' => _JobsTab(api: widget.api),
            'scrape' => _ScrapeTab(api: widget.api),
            'account' => _AccountTab(api: widget.api),
            _ => const SizedBox.shrink(),
          },
        ),
      ],
    );
  }
}

// ─────────────────────────── Overview ───────────────────────────

class _OverviewTab extends StatefulWidget {
  const _OverviewTab({required this.api, required this.onNavigate});
  final ApiClient api;
  final ValueChanged<String> onNavigate;

  @override
  State<_OverviewTab> createState() => _OverviewTabState();
}

class _OverviewTabState extends State<_OverviewTab> {
  List<Library> _libs = const [];
  List<Map<String, dynamic>> _jobs = const [];
  int _workTotal = 0;
  bool _loading = true;
  String? _err;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final libs = await widget.api.libraries();
      final jobsRes = await widget.api.jobs(limit: 50);
      final worksRes = await widget.api.works(limit: 1);
      if (!mounted) return;
      setState(() {
        _libs = libs;
        _jobs = asMapList(jobsRes is Map ? jobsRes['items'] : jobsRes);
        _workTotal = worksRes.total;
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

  @override
  Widget build(BuildContext context) {
    if (_loading) return const Center(child: CircularProgressIndicator());
    if (_err != null) return ErrorRetry(message: _err!, onRetry: _load);
    final totalVideos = _libs.fold<int>(0, (n, l) => n + l.videoCount);
    final matched = _libs.fold<int>(0, (n, l) => n + l.matchedCount);
    final unmatched = _libs.fold<int>(0, (n, l) => n + l.unmatchedCount);
    final pct = totalVideos > 0 ? (matched * 100 / totalVideos).round() : 0;
    final running = _jobs.where((j) => asStr(j['status']) == 'running').length;
    final failed = _jobs
        .where((j) => asStr(j['status']) == 'failed')
        .length;
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '仪表盘',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '媒体库、任务与 115 账号的运行概况。所有写操作都在对应页面手动触发。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 14),
        LayoutBuilder(
          builder: (context, constraints) {
            final cols = constraints.maxWidth >= 900 ? 4 : 2;
            const spacing = 12.0;
            final width =
                (constraints.maxWidth - spacing * (cols - 1)) / cols;
            Widget stat(String label, String value, String sub) => Container(
              width: width,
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
                    label,
                    style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    value,
                    style: const TextStyle(
                      fontSize: 22,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    sub,
                    style: const TextStyle(fontSize: 11, color: VelaColors.muted),
                  ),
                ],
              ),
            );
            return Wrap(
              spacing: spacing,
              runSpacing: spacing,
              children: [
                stat('作品总数', fmtCount(_workTotal), '${fmtCount(totalVideos)} 个视频文件'),
                stat(
                  '媒体库',
                  '${_libs.length}',
                  '${_libs.where((l) => l.source == '115').length} 个 115 · ${_libs.where((l) => l.source == 'local').length} 个本地',
                ),
                stat(
                  '匹配率',
                  totalVideos > 0 ? '$pct%' : '—',
                  '${fmtCount(matched)} 已匹配 · ${fmtCount(unmatched)} 待处理',
                ),
                stat(
                  '任务',
                  '$running 运行中',
                  '最近 ${_jobs.length} 条 · $failed 条失败',
                ),
              ],
            );
          },
        ),
        const SizedBox(height: 14),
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
              Row(
                children: [
                  const Text(
                    '媒体库',
                    style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
                  ),
                  const SizedBox(width: 8),
                  Text(
                    '${_libs.length} 个',
                    style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                  ),
                  const Spacer(),
                  OutlinedButton(
                    onPressed: () => widget.onNavigate('libraries'),
                    child: const Text('管理媒体库'),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              if (_libs.isEmpty)
                const Padding(
                  padding: EdgeInsets.all(12),
                  child: Text(
                    '还没有媒体库，去「媒体库」新增一个。',
                    style: TextStyle(fontSize: 12, color: VelaColors.muted),
                  ),
                )
              else
                for (final l in _libs)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 4),
                    child: Row(
                      children: [
                        const Icon(
                          Icons.video_library_outlined,
                          size: 18,
                          color: VelaColors.muted,
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                '${l.name}  ·  ${l.source}  ·  ${l.kind}',
                                style: const TextStyle(fontSize: 13),
                              ),
                              const SizedBox(height: 3),
                              Row(
                                children: [
                                  Expanded(
                                    child: LinearProgressIndicator(
                                      value: l.videoCount > 0
                                          ? (l.matchedCount / l.videoCount).clamp(
                                              0.0,
                                              1.0,
                                            )
                                          : 0,
                                      minHeight: 3,
                                      backgroundColor: VelaColors.surface2,
                                    ),
                                  ),
                                  const SizedBox(width: 8),
                                  Text(
                                    '${l.matchedCount}/${l.videoCount} · ${l.unmatchedCount} 未匹配',
                                    style: const TextStyle(
                                      fontSize: 11,
                                      color: VelaColors.dim,
                                    ),
                                  ),
                                ],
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
        const SizedBox(height: 14),
        Wrap(
          spacing: 10,
          runSpacing: 10,
          children: [
            _QuickTile(
              label: '未匹配文件',
              value: fmtCount(unmatched),
              onTap: () => widget.onNavigate('unmatched'),
            ),
            _QuickTile(
              label: '刮削源',
              value: '路由/冷却',
              onTap: () => widget.onNavigate('scrape'),
            ),
            _QuickTile(
              label: '演员库',
              value: '合并 / Gfriends',
              onTap: () => widget.onNavigate('people'),
            ),
            _QuickTile(
              label: '标签',
              value: '浏览 / 跳转',
              onTap: () => widget.onNavigate('tags'),
            ),
            _QuickTile(
              label: '115 账号',
              value: '状态 / 扫码',
              onTap: () => widget.onNavigate('account'),
            ),
          ],
        ),
      ],
    );
  }
}

class _QuickTile extends StatelessWidget {
  const _QuickTile({
    required this.label,
    required this.value,
    required this.onTap,
  });
  final String label;
  final String value;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(10),
      child: Container(
        width: 200,
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: VelaColors.surface,
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              label,
              style: const TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
            const SizedBox(height: 4),
            Text(
              value,
              style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
            ),
          ],
        ),
      ),
    );
  }
}

// ─────────────────────────── Libraries ───────────────────────────

class _LibrariesTab extends StatefulWidget {
  const _LibrariesTab({required this.api});
  final ApiClient api;

  @override
  State<_LibrariesTab> createState() => _LibrariesTabState();
}

class _LibrariesTabState extends State<_LibrariesTab> {
  List<Library> _libs = const [];
  Set<int> _scanning = {};
  bool _loading = true;
  String? _err;
  bool _showCreate = false;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final libs = await widget.api.libraries();
      final jobsRes = await widget.api.jobs(limit: 50);
      final jobs = asMapList(jobsRes is Map ? jobsRes['items'] : jobsRes);
      if (!mounted) return;
      setState(() {
        _libs = libs;
        _scanning = {
          for (final j in jobs)
            if (asStr(j['type']) == 'scan' &&
                asStr(j['status']) == 'running' &&
                asInt(j['library_id']) > 0)
              asInt(j['library_id']),
        };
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

  Future<void> _scan(Library l) async {
    try {
      final jobId = await widget.api.scanLibrary(l.id);
      if (!mounted) return;
      setState(() {
        _msg = '已启动「${l.name}」扫描任务 #$jobId（进度看任务中心）';
        _scanning = {..._scanning, l.id};
      });
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '扫描失败：${friendlyError(e)}');
    }
  }

  @override
  Widget build(BuildContext context) {
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        Row(
          children: [
            const Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '媒体库',
                    style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
                  ),
                  SizedBox(height: 2),
                  Text(
                    '管理 115 与本地媒体库。扫描只在你点「扫描」或设定的定时到点时执行，不自动监听本地目录。',
                    style: TextStyle(fontSize: 12, color: VelaColors.muted),
                  ),
                ],
              ),
            ),
            FilledButton.icon(
              onPressed: () => setState(() => _showCreate = !_showCreate),
              icon: Icon(_showCreate ? Icons.close : Icons.add, size: 16),
              label: Text(_showCreate ? '取消新增' : '新增媒体库'),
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
        if (_showCreate)
          Padding(
            padding: const EdgeInsets.only(top: 12),
            child: _CreateLibraryForm(
              api: widget.api,
              onCreated: (msg) {
                setState(() {
                  _msg = msg;
                  _showCreate = false;
                });
                _load();
              },
            ),
          ),
        const SizedBox(height: 12),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else if (_libs.isEmpty)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(
              child: Text(
                '还没有媒体库，点右上角「新增媒体库」。',
                style: TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else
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
                  for (final l in _libs)
                    SizedBox(
                      width: width,
                      child: _LibraryCard(
                        api: widget.api,
                        library: l,
                        scanning: _scanning.contains(l.id),
                        onScan: () => _scan(l),
                        onChanged: _load,
                        onMsg: (m) => setState(() => _msg = m),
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

class _CreateLibraryForm extends StatefulWidget {
  const _CreateLibraryForm({required this.api, required this.onCreated});
  final ApiClient api;
  final ValueChanged<String> onCreated;

  @override
  State<_CreateLibraryForm> createState() => _CreateLibraryFormState();
}

class _CreateLibraryFormState extends State<_CreateLibraryForm> {
  final _name = TextEditingController();
  final _rootCid = TextEditingController();
  final _rootPath = TextEditingController();
  final _interval = TextEditingController(text: '0');
  String _kind = 'jav';
  String _source = '115';
  bool _busy = false;
  String _err = '';

  @override
  void dispose() {
    _name.dispose();
    _rootCid.dispose();
    _rootPath.dispose();
    _interval.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final name = _name.text.trim();
    if (name.isEmpty) {
      setState(() => _err = '填库名称');
      return;
    }
    if (_source == '115' && _rootCid.text.trim().isEmpty) {
      setState(() => _err = '115 库需要 root_cid');
      return;
    }
    if (_source == 'local' && _rootPath.text.trim().isEmpty) {
      setState(() => _err = '本地库需要 root_path（服务器上的绝对路径）');
      return;
    }
    final minutes = int.tryParse(_interval.text.trim());
    if (minutes == null || minutes < 0) {
      setState(() => _err = '定时扫描间隔必须是非负整数（0 = 关闭）');
      return;
    }
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      final body = <String, dynamic>{
        'name': name,
        'kind': _kind,
        'source': _source,
        'scan_settings': {'scan_interval_minutes': minutes},
        if (_source == '115')
          'root_cid': _rootCid.text.trim()
        else
          'root_path': _rootPath.text.trim(),
      };
      final created = await widget.api.createLibrary(body);
      widget.onCreated('已创建媒体库「${created.name}」#${created.id}；可点「扫描」开始入库');
    } catch (e) {
      if (mounted) setState(() => _err = '创建失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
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
          const Text(
            '新增媒体库',
            style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 10,
            runSpacing: 10,
            children: [
              SizedBox(
                width: 200,
                child: TextField(
                  controller: _name,
                  decoration: const InputDecoration(
                    labelText: '名称',
                    hintText: '例如 J 或 P/new',
                    isDense: true,
                  ),
                ),
              ),
              SizedBox(
                width: 200,
                child: DropdownButtonFormField<String>(
                  initialValue: _kind,
                  decoration: const InputDecoration(labelText: '类型', isDense: true),
                  dropdownColor: VelaColors.surface2,
                  items: const [
                    DropdownMenuItem(value: 'jav', child: Text('JAV 有码（jav）')),
                    DropdownMenuItem(
                      value: 'jav_western',
                      child: Text('JAV 欧美（jav_western）'),
                    ),
                    DropdownMenuItem(value: 'jav_fc2', child: Text('FC2（jav_fc2）')),
                    DropdownMenuItem(value: 'mixed', child: Text('混合（mixed）')),
                    DropdownMenuItem(value: 'movie', child: Text('电影（movie）')),
                    DropdownMenuItem(value: 'series', child: Text('剧集（series）')),
                  ],
                  onChanged: (v) => setState(() => _kind = v ?? 'jav'),
                ),
              ),
              SizedBox(
                width: 200,
                child: DropdownButtonFormField<String>(
                  initialValue: _source,
                  decoration: const InputDecoration(labelText: '来源', isDense: true),
                  dropdownColor: VelaColors.surface2,
                  items: const [
                    DropdownMenuItem(value: '115', child: Text('115 网盘')),
                    DropdownMenuItem(
                      value: 'local',
                      child: Text('本地目录（含 NAS/PVR 挂载）'),
                    ),
                  ],
                  onChanged: (v) => setState(() => _source = v ?? '115'),
                ),
              ),
              SizedBox(
                width: 180,
                child: TextField(
                  controller: _interval,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: '定时扫描（分钟，0=关）',
                    isDense: true,
                  ),
                ),
              ),
              SizedBox(
                width: 380,
                child: TextField(
                  controller: _source == '115' ? _rootCid : _rootPath,
                  decoration: InputDecoration(
                    labelText: _source == '115'
                        ? '115 根目录 CID'
                        : '本地根目录（服务器路径）',
                    hintText: _source == '115'
                        ? '例如 3368614887171294840'
                        : '/Volumes/Media/PVR 或 D:\\Media\\Movies',
                    isDense: true,
                  ),
                ),
              ),
              FilledButton.icon(
                onPressed: _busy ? null : _submit,
                icon: const Icon(Icons.add, size: 16),
                label: Text(_busy ? '创建中…' : '创建'),
              ),
            ],
          ),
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
    );
  }
}

class _LibraryCard extends StatefulWidget {
  const _LibraryCard({
    required this.api,
    required this.library,
    required this.scanning,
    required this.onScan,
    required this.onChanged,
    required this.onMsg,
  });
  final ApiClient api;
  final Library library;
  final bool scanning;
  final VoidCallback onScan;
  final VoidCallback onChanged;
  final ValueChanged<String> onMsg;

  @override
  State<_LibraryCard> createState() => _LibraryCardState();
}

class _LibraryCardState extends State<_LibraryCard> {
  late final TextEditingController _interval;
  bool _saving = false;

  @override
  void initState() {
    super.initState();
    _interval = TextEditingController(
      text: '${widget.library.scanIntervalMinutes}',
    );
  }

  @override
  void didUpdateWidget(covariant _LibraryCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.library.scanIntervalMinutes !=
        widget.library.scanIntervalMinutes) {
      _interval.text = '${widget.library.scanIntervalMinutes}';
    }
  }

  @override
  void dispose() {
    _interval.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final n = int.tryParse(_interval.text.trim());
    if (n == null || n < 0) {
      widget.onMsg('定时扫描间隔必须是非负整数（分钟）');
      return;
    }
    setState(() => _saving = true);
    try {
      await widget.api.patchLibrary(widget.library.id, {
        'scan_settings': {'scan_interval_minutes': n},
      });
      widget.onMsg('已保存「${widget.library.name}」的扫描设置');
      widget.onChanged();
    } catch (e) {
      widget.onMsg('保存失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l = widget.library;
    final pct = l.videoCount > 0
        ? (l.matchedCount * 100 / l.videoCount).round()
        : 0;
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
              const Icon(
                Icons.video_library_outlined,
                size: 20,
                color: VelaColors.muted,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Wrap(
                      spacing: 6,
                      runSpacing: 3,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        Text(
                          l.name,
                          style: const TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        Text(
                          '#${l.id}',
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.dim,
                          ),
                        ),
                        VelaTag(l.source),
                        VelaTag(l.kind),
                      ],
                    ),
                    Text(
                      l.rootPath.isNotEmpty
                          ? l.rootPath
                          : (l.rootCid.isNotEmpty
                                ? 'cid ${l.rootCid}'
                                : '—'),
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
              OutlinedButton(
                onPressed: () => Navigator.of(context).push(
                  MaterialPageRoute<void>(
                    builder: (_) =>
                        LibraryPage(api: widget.api, library: l),
                  ),
                ),
                style: OutlinedButton.styleFrom(
                  visualDensity: VisualDensity.compact,
                ),
                child: const Text('打开'),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Container(
            padding: const EdgeInsets.symmetric(vertical: 8),
            decoration: BoxDecoration(
              color: VelaColors.bg.withValues(alpha: 0.6),
              borderRadius: BorderRadius.circular(8),
            ),
            child: Row(
              children: [
                _stat('${fmtCount(l.videoCount)}', '视频'),
                _stat('${fmtCount(l.matchedCount)}', '已匹配'),
                _stat(
                  '${fmtCount(l.unmatchedCount)}',
                  '未匹配',
                  color: l.unmatchedCount > 0 ? Colors.amber.shade300 : null,
                ),
              ],
            ),
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              Expanded(
                child: LinearProgressIndicator(
                  value: pct / 100,
                  minHeight: 4,
                  backgroundColor: VelaColors.surface2,
                ),
              ),
              const SizedBox(width: 8),
              Text(
                '$pct%',
                style: const TextStyle(fontSize: 11, color: VelaColors.dim),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              const Text(
                '定时',
                style: TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
              const SizedBox(width: 6),
              SizedBox(
                width: 60,
                child: TextField(
                  controller: _interval,
                  keyboardType: TextInputType.number,
                  textAlign: TextAlign.right,
                  style: const TextStyle(fontSize: 12),
                  decoration: const InputDecoration(isDense: true),
                ),
              ),
              const SizedBox(width: 4),
              const Text(
                '分钟',
                style: TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
              const SizedBox(width: 8),
              OutlinedButton(
                onPressed: _saving ? null : _save,
                style: OutlinedButton.styleFrom(
                  visualDensity: VisualDensity.compact,
                ),
                child: Text(_saving ? '保存中…' : '保存'),
              ),
              const Spacer(),
              OutlinedButton.icon(
                onPressed: widget.scanning ? null : widget.onScan,
                icon: const Icon(Icons.radar, size: 15),
                label: Text(widget.scanning ? '扫描中…' : '扫描'),
                style: OutlinedButton.styleFrom(
                  visualDensity: VisualDensity.compact,
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _stat(String value, String label, {Color? color}) {
    return Expanded(
      child: Column(
        children: [
          Text(
            value,
            style: TextStyle(
              fontSize: 16,
              fontWeight: FontWeight.w600,
              color: color ?? VelaColors.fg,
            ),
          ),
          Text(
            label,
            style: const TextStyle(fontSize: 10, color: VelaColors.dim),
          ),
        ],
      ),
    );
  }
}

// ─────────────────────────── Jobs ───────────────────────────

class _JobsTab extends StatefulWidget {
  const _JobsTab({required this.api});
  final ApiClient api;

  @override
  State<_JobsTab> createState() => _JobsTabState();
}

class _JobsTabState extends State<_JobsTab> {
  List<Map<String, dynamic>> _jobs = const [];
  List<Library> _libs = const [];
  bool _loading = true;
  String? _err;
  String _filter = 'all';
  int? _expanded;
  int? _retrying;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final res = await widget.api.jobs(limit: 50);
      final libs = await widget.api.libraries();
      if (!mounted) return;
      setState(() {
        _jobs = asMapList(res is Map ? res['items'] : res);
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

  Future<void> _retry(Map<String, dynamic> j) async {
    final libId = asInt(j['library_id']);
    if (libId <= 0) return;
    setState(() {
      _retrying = asInt(j['id']);
      _msg = '';
    });
    try {
      final id = await widget.api.scanLibrary(libId);
      if (mounted) setState(() => _msg = '已重新启动扫描任务 #$id');
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '重试失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _retrying = null);
    }
  }

  String _jobTitle(Map<String, dynamic> j) {
    final type = asStr(j['type']);
    final libId = asInt(j['library_id']);
    final lib = _libs.where((l) => l.id == libId).firstOrNull;
    final name = type == 'scan'
        ? '扫描'
        : type == 'scrape'
        ? '刮削'
        : type.isEmpty
        ? '任务'
        : type;
    return lib == null ? name : '$name · ${lib.name}';
  }

  String _jobSummary(Map<String, dynamic> j) {
    final d = asMap(j['detail']);
    final parts = <String>[];
    for (final k in [
      'message',
      'stage',
      'seen',
      'new',
      'changed',
      'vanished',
      'total',
      'ok',
      'not_found',
      'errors',
    ]) {
      if (d[k] != null) parts.add('$k ${d[k]}');
    }
    if (parts.isEmpty && j['error'] != null && asStr(j['error']).isNotEmpty) {
      return asStr(j['error']);
    }
    return parts.join(' · ');
  }

  @override
  Widget build(BuildContext context) {
    final counts = {
      'all': _jobs.length,
      'running': _jobs.where((j) => asStr(j['status']) == 'running').length,
      'failed': _jobs
          .where(
            (j) =>
                asStr(j['status']) == 'failed' ||
                asStr(j['status']) == 'interrupted',
          )
          .length,
      'done': _jobs.where((j) => asStr(j['status']) == 'done').length,
    };
    final shown = _jobs.where((j) {
      final s = asStr(j['status']);
      if (_filter == 'all') return true;
      if (_filter == 'failed') return s == 'failed' || s == 'interrupted';
      return s == _filter;
    }).toList();
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        Row(
          children: [
            const Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '任务中心',
                    style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
                  ),
                  SizedBox(height: 2),
                  Text(
                    '扫描与刮削后台任务。扫描任务失败/中断且带媒体库的可直接重试；后台任务没有取消接口。',
                    style: TextStyle(fontSize: 12, color: VelaColors.muted),
                  ),
                ],
              ),
            ),
            OutlinedButton.icon(
              onPressed: _load,
              icon: const Icon(Icons.refresh, size: 15),
              label: const Text('刷新'),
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
        const SizedBox(height: 10),
        Wrap(
          spacing: 6,
          children: [
            for (final f in const [
              ('all', '全部'),
              ('running', '进行中'),
              ('failed', '失败/中断'),
              ('done', '已完成'),
            ])
              InkWell(
                onTap: () => setState(() => _filter = f.$1),
                borderRadius: BorderRadius.circular(999),
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  decoration: BoxDecoration(
                    color: _filter == f.$1
                        ? VelaColors.fg
                        : Colors.transparent,
                    borderRadius: BorderRadius.circular(999),
                    border: Border.all(
                      color: _filter == f.$1
                          ? VelaColors.fg
                          : Colors.white12,
                    ),
                  ),
                  child: Text(
                    '${f.$2} ${counts[f.$1]}',
                    style: TextStyle(
                      fontSize: 12,
                      color: _filter == f.$1
                          ? VelaColors.bg
                          : VelaColors.muted,
                    ),
                  ),
                ),
              ),
          ],
        ),
        const SizedBox(height: 12),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else if (shown.isEmpty)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(
              child: Text(
                '没有符合条件的任务',
                style: TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else
          for (final j in shown) _jobCard(j),
      ],
    );
  }

  Widget _jobCard(Map<String, dynamic> j) {
    final id = asInt(j['id']);
    final status = asStr(j['status']);
    final progress = (asDouble(j['progress']) * 100).round();
    final open = _expanded == id;
    final failed = status == 'failed' || status == 'interrupted';
    final summary = _jobSummary(j);
    final color = status == 'failed'
        ? Colors.red.shade300
        : status == 'interrupted'
        ? Colors.amber.shade300
        : status == 'done'
        ? Colors.green.shade300
        : VelaColors.accent;
    return Container(
      margin: const EdgeInsets.only(bottom: 8),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(
                status == 'running'
                    ? Icons.sync
                    : failed
                    ? Icons.error_outline
                    : Icons.check_circle_outline,
                size: 16,
                color: color,
              ),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  '#$id ${_jobTitle(j)}',
                  style: const TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w500,
                  ),
                ),
              ),
              VelaTag(status),
              const SizedBox(width: 8),
              Text(
                '$progress%',
                style: const TextStyle(
                  fontSize: 13,
                  fontFamily: 'monospace',
                ),
              ),
            ],
          ),
          if (summary.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(
                summary,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: 11,
                  color: asStr(j['error']).isNotEmpty
                      ? Colors.red.shade300
                      : VelaColors.muted,
                ),
              ),
            ),
          const SizedBox(height: 6),
          LinearProgressIndicator(
            value: (progress / 100).clamp(0.0, 1.0),
            minHeight: 4,
            backgroundColor: VelaColors.surface2,
            color: color,
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              if (asInt(j['library_id']) > 0)
                Text(
                  '库 #${asInt(j['library_id'])}',
                  style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                ),
              const Spacer(),
              if (failed && asStr(j['type']) == 'scan' && asInt(j['library_id']) > 0)
                OutlinedButton.icon(
                  onPressed: _retrying == id ? null : () => _retry(j),
                  icon: const Icon(Icons.refresh, size: 13),
                  label: Text(_retrying == id ? '重试中…' : '重试'),
                  style: OutlinedButton.styleFrom(
                    visualDensity: VisualDensity.compact,
                    padding: const EdgeInsets.symmetric(horizontal: 10),
                  ),
                ),
              TextButton(
                onPressed: () => setState(() => _expanded = open ? null : id),
                child: Text(open ? '收起详情' : '详情'),
              ),
            ],
          ),
          if (open)
            Container(
              width: double.infinity,
              margin: const EdgeInsets.only(top: 6),
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(
                color: VelaColors.bg.withValues(alpha: 0.7),
                borderRadius: BorderRadius.circular(6),
              ),
              child: SelectableText(
                j['detail'] != null
                    ? const JsonEncoder.withIndent('  ').convert(j['detail'])
                    : '（无 detail）',
                style: const TextStyle(
                  fontSize: 11,
                  fontFamily: 'monospace',
                  color: VelaColors.muted,
                ),
              ),
            ),
        ],
      ),
    );
  }
}

// ─────────────────────────── Unmatched ───────────────────────────

class _UnmatchedTab extends StatefulWidget {
  const _UnmatchedTab({required this.api});
  final ApiClient api;

  @override
  State<_UnmatchedTab> createState() => _UnmatchedTabState();
}

class _UnmatchedTabState extends State<_UnmatchedTab> {
  List<Map<String, dynamic>> _items = const [];
  List<Library> _libs = const [];
  bool _loading = true;
  String? _err;
  String _filter = 'all';
  String _text = '';
  int? _rescanning;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final res = await widget.api.unmatched(limit: 300);
      final libs = await widget.api.libraries();
      if (!mounted) return;
      setState(() {
        _items = asMapList(res is Map ? res['items'] : res);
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
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '未匹配',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '扫描后未能识别番号或匹配到作品的视频文件。最多加载 300 条；可重新扫描所在媒体库，或到作品里手动编辑字段。',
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
              onChanged: (v) => setState(() => _filter = v ?? 'all'),
            ),
            const Spacer(),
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
              child: Text(
                '没有未匹配文件',
                style: TextStyle(color: VelaColors.muted),
              ),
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

// ─────────────────────────── People / Tags ───────────────────────────

class _PeopleTab extends StatefulWidget {
  const _PeopleTab({required this.api});
  final ApiClient api;

  @override
  State<_PeopleTab> createState() => _PeopleTabState();
}

class _PeopleTabState extends State<_PeopleTab> {
  List<Person> _items = const [];
  Map<String, int> _counts = const {};
  bool _loading = true;
  String? _err;
  String _category = '';
  String _text = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _err = null;
    });
    try {
      final res = await widget.api.persons(category: _category);
      if (!mounted) return;
      setState(() {
        _items = res.items;
        _counts = res.categories;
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
    final total = _counts.values.fold<int>(0, (n, v) => n + v);
    final needle = _text.trim().toLowerCase();
    final items = _items
        .where((p) => needle.isEmpty || p.name.toLowerCase().contains(needle))
        .toList();
    const categories = [
      ('', '全部'),
      ('domestic', '国内演员'),
      ('western', '欧美演员'),
      ('western_adult', '欧美成人演员'),
      ('japanese_adult', '日本成人演员'),
      ('other', '其他演员'),
    ];
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '演员',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '按演员类型分组查看；点进演员页可合并重复演员、改分类、更换头像（Gfriends / 本地上传 / 图片地址）。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: [
            for (final c in categories)
              InkWell(
                onTap: () {
                  setState(() => _category = c.$1);
                  _load();
                },
                borderRadius: BorderRadius.circular(999),
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  decoration: BoxDecoration(
                    color: _category == c.$1
                        ? VelaColors.fg
                        : Colors.transparent,
                    borderRadius: BorderRadius.circular(999),
                    border: Border.all(
                      color: _category == c.$1
                          ? VelaColors.fg
                          : Colors.white12,
                    ),
                  ),
                  child: Text(
                    '${c.$2} ${c.$1.isEmpty ? total : (_counts[c.$1] ?? 0)}',
                    style: TextStyle(
                      fontSize: 12,
                      color: _category == c.$1
                          ? VelaColors.bg
                          : VelaColors.muted,
                    ),
                  ),
                ),
              ),
          ],
        ),
        const SizedBox(height: 8),
        SizedBox(
          width: 280,
          child: TextField(
            onChanged: (v) => setState(() => _text = v),
            style: const TextStyle(fontSize: 12),
            decoration: const InputDecoration(
              isDense: true,
              hintText: '筛选演员名…',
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
              child: Text('没有演员', style: TextStyle(color: VelaColors.muted)),
            ),
          )
        else
          LayoutBuilder(
            builder: (context, constraints) {
              final cols = (constraints.maxWidth / 200).floor().clamp(2, 6);
              const spacing = 10.0;
              final width =
                  (constraints.maxWidth - spacing * (cols - 1)) / cols;
              return Wrap(
                spacing: spacing,
                runSpacing: spacing,
                children: [
                  for (final p in items)
                    SizedBox(
                      width: width,
                      child: InkWell(
                        onTap: () => Navigator.of(context).push(
                          MaterialPageRoute<void>(
                            builder: (_) => EntityPage(
                              api: widget.api,
                              kind: 'person',
                              id: p.id,
                            ),
                          ),
                        ),
                        borderRadius: BorderRadius.circular(10),
                        child: Container(
                          padding: const EdgeInsets.all(10),
                          decoration: BoxDecoration(
                            color: VelaColors.surface,
                            borderRadius: BorderRadius.circular(10),
                            border: Border.all(
                              color: Colors.white.withValues(alpha: 0.06),
                            ),
                          ),
                          child: Row(
                            children: [
                              ClipOval(
                                child: SizedBox(
                                  width: 42,
                                  height: 42,
                                  child: p.imageId > 0
                                      ? VelaImage(
                                          api: widget.api,
                                          url: '/image/${p.imageId}',
                                          width: 200,
                                        )
                                      : Container(
                                          color: VelaColors.surface2,
                                          alignment: Alignment.center,
                                          child: Text(
                                            p.name.isNotEmpty
                                                ? p.name.substring(0, 1)
                                                : '?',
                                            style: const TextStyle(
                                              fontSize: 13,
                                              fontWeight: FontWeight.w600,
                                              color: VelaColors.muted,
                                            ),
                                          ),
                                        ),
                                ),
                              ),
                              const SizedBox(width: 8),
                              Expanded(
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(
                                      p.name,
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: const TextStyle(
                                        fontSize: 12,
                                        fontWeight: FontWeight.w500,
                                      ),
                                    ),
                                    Text(
                                      '${p.workCount} 部作品',
                                      style: const TextStyle(
                                        fontSize: 11,
                                        color: VelaColors.muted,
                                      ),
                                    ),
                                    Text(
                                      personCategoryLabels[p.category] ?? '未分类',
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: const TextStyle(
                                        fontSize: 10,
                                        color: VelaColors.dim,
                                      ),
                                    ),
                                  ],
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
                          MaterialPageRoute<void>(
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

// ─────────────────────────── Duplicates ───────────────────────────

class _DuplicatesTab extends StatefulWidget {
  const _DuplicatesTab({required this.api});
  final ApiClient api;

  @override
  State<_DuplicatesTab> createState() => _DuplicatesTabState();
}

class _DuplicatesTabState extends State<_DuplicatesTab> {
  Map<String, dynamic>? _data;
  bool _loading = true;
  String? _err;
  final Map<String, int> _keeps = {};
  String _busy = '';
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _err = null;
    });
    try {
      final res = await widget.api.duplicates();
      if (!mounted) return;
      setState(() {
        _data = asMap(res);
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

  int _keepOf(Map<String, dynamic> g) {
    final sha = asStr(g['sha1']);
    final files = asMapList(g['files']);
    final saved = _keeps[sha];
    if (saved != null && files.any((f) => asInt(f['id']) == saved)) {
      return saved;
    }
    return files.isEmpty ? 0 : asInt(files.first['id']);
  }

  Future<void> _resolve(Map<String, dynamic> g) async {
    final keep = _keepOf(g);
    final files = asMapList(g['files']);
    final rest = files
        .where((f) => asInt(f['id']) != keep)
        .map((f) => asInt(f['id']))
        .toList();
    if (keep == 0 || rest.isEmpty) return;
    final ok = await confirmAction(
      context,
      title: '删除重复文件',
      message:
          '保留文件 #$keep，删除同组其余 ${rest.length} 个重复文件？\n115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _busy = asStr(g['sha1']);
      _msg = '';
    });
    try {
      final res = await widget.api.resolveDuplicates(
        keepFileId: keep,
        deleteFileIds: rest,
      );
      final map = asMap(res);
      final deleted = asInt(map['deleted']);
      final failed = asInt(map['failed']);
      if (mounted) {
        setState(() {
          _msg = failed == 0
              ? '已保留 #$keep，删除 $deleted 个重复文件'
              : '完成：保留 #$keep，删除 $deleted 个，失败 $failed';
        });
      }
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '删除失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = '');
    }
  }

  @override
  Widget build(BuildContext context) {
    final data = _data;
    final groups = data == null
        ? const <Map<String, dynamic>>[]
        : asMapList(data['items']);
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '重复媒体',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '按文件内容 SHA1 聚合的重复视频（同一内容出现在多个库/作品下）。每组选择一个保留文件，其余会被删除。',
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
        if (data != null && asInt(data['total_groups']) > 0)
          Padding(
            padding: const EdgeInsets.only(top: 12),
            child: Wrap(
              spacing: 10,
              runSpacing: 10,
              children: [
                _miniStat('重复分组', '${asInt(data['total_groups'])}'),
                _miniStat('重复文件', '${asInt(data['total_files'])}'),
                _miniStat(
                  '可释放空间',
                  formatBytes(asInt(data['wasted_bytes'])),
                ),
              ],
            ),
          ),
        const SizedBox(height: 12),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else if (groups.isEmpty)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(
              child: Text(
                '没有发现内容重复的媒体文件',
                style: TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else
          for (final g in groups) _groupCard(g),
      ],
    );
  }

  Widget _miniStat(String label, String value) {
    return Container(
      width: 170,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: const TextStyle(fontSize: 11, color: VelaColors.muted),
          ),
          const SizedBox(height: 4),
          Text(
            value,
            style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w700),
          ),
        ],
      ),
    );
  }

  Widget _groupCard(Map<String, dynamic> g) {
    final sha = asStr(g['sha1']);
    final keep = _keepOf(g);
    final files = asMapList(g['files']);
    final count = asInt(g['count']);
    return Container(
      margin: const EdgeInsets.only(bottom: 12),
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
              VelaTag(sha.length > 12 ? sha.substring(0, 12) : sha),
              const SizedBox(width: 8),
              Text(
                '$count 个重复文件',
                style: const TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  '每个 ${formatBytes(asInt(g['size_bytes']))} · 可释放 ${formatBytes(asInt(g['wasted_bytes']))}',
                  style: const TextStyle(fontSize: 11, color: VelaColors.muted),
                ),
              ),
              OutlinedButton(
                onPressed: _busy == sha ? null : () => _resolve(g),
                style: OutlinedButton.styleFrom(
                  foregroundColor: Colors.red.shade300,
                  side: BorderSide(color: Colors.red.shade900),
                  visualDensity: VisualDensity.compact,
                ),
                child: Text(_busy == sha ? '删除中…' : '删除其余 ${count - 1} 个'),
              ),
            ],
          ),
          const SizedBox(height: 8),
          for (final f in files)
            InkWell(
              onTap: () => setState(() => _keeps[sha] = asInt(f['id'])),
              child: Container(
                margin: const EdgeInsets.only(bottom: 6),
                padding: const EdgeInsets.all(8),
                decoration: BoxDecoration(
                  color: asInt(f['id']) == keep
                      ? VelaColors.accent.withValues(alpha: 0.08)
                      : VelaColors.bg.withValues(alpha: 0.4),
                  borderRadius: BorderRadius.circular(8),
                  border: Border.all(
                    color: asInt(f['id']) == keep
                        ? VelaColors.accent.withValues(alpha: 0.6)
                        : Colors.white.withValues(alpha: 0.06),
                  ),
                ),
                child: Row(
                  children: [
                    Icon(
                      asInt(f['id']) == keep
                          ? Icons.radio_button_checked
                          : Icons.radio_button_unchecked,
                      size: 16,
                      color: asInt(f['id']) == keep
                          ? VelaColors.accent
                          : VelaColors.dim,
                    ),
                    const SizedBox(width: 8),
                    if (asInt(f['poster_id']) > 0)
                      ClipRRect(
                        borderRadius: BorderRadius.circular(3),
                        child: SizedBox(
                          width: 36,
                          height: 48,
                          child: VelaImage(
                            api: widget.api,
                            url: '/image/${asInt(f['poster_id'])}',
                            width: 200,
                          ),
                        ),
                      )
                    else
                      Container(
                        width: 36,
                        height: 48,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          color: VelaColors.surface2,
                          borderRadius: BorderRadius.circular(3),
                        ),
                        child: const Text(
                          '无图',
                          style: TextStyle(
                            fontSize: 9,
                            color: VelaColors.dim,
                          ),
                        ),
                      ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            asStr(f['work_title']).isNotEmpty
                                ? asStr(f['work_title'])
                                : asStr(f['file_name']),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(fontSize: 12),
                          ),
                          Text(
                            '${asStr(f['library_name'])}（${asStr(f['library_source'])}） · ${asStr(f['relative_path'])}',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(width: 8),
                    Text(
                      formatBytes(asInt(f['size_bytes'])),
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    ),
                    const SizedBox(width: 8),
                    VelaTag(asInt(f['id']) == keep ? '保留' : '将删除'),
                  ],
                ),
              ),
            ),
        ],
      ),
    );
  }
}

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

// ─────────────────────────── Account ───────────────────────────

class _AccountTab extends StatefulWidget {
  const _AccountTab({required this.api});
  final ApiClient api;

  @override
  State<_AccountTab> createState() => _AccountTabState();
}

class _AccountTabState extends State<_AccountTab> {
  Map<String, dynamic>? _st;
  bool _loading = true;
  String? _err;
  Map<String, dynamic>? _qr;
  String _qrMsg = '';
  bool _qrBusy = false;
  Timer? _qrTimer;
  String _cleanMsg = '';
  bool _cleaning = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _qrTimer?.cancel();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _err = null;
    });
    try {
      final res = await widget.api.status115();
      if (!mounted) return;
      setState(() {
        _st = asMap(res);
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

  Future<void> _startQr() async {
    setState(() {
      _qrBusy = true;
      _qrMsg = '';
    });
    try {
      final r = await widget.api.startQr();
      if (!mounted) return;
      setState(() {
        _qr = asMap(r);
        _qrMsg = '请用 115 App 扫码并确认登录';
      });
      _pollQr();
    } catch (e) {
      if (mounted) setState(() => _qrMsg = '生成二维码失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _qrBusy = false);
    }
  }

  void _pollQr() {
    _qrTimer?.cancel();
    _qrTimer = Timer.periodic(const Duration(seconds: 2), (_) async {
      final qr = _qr;
      if (qr == null) return;
      try {
        final r = asMap(await widget.api.pollQr(asStr(qr['uid'])));
        if (!mounted) return;
        final status = asStr(r['status']);
        if (status == 'allowed') {
          _qrTimer?.cancel();
          setState(() {
            _qr = null;
            _qrMsg = '登录成功，已保存新的 115 Cookie';
          });
          _load();
        } else if (status == 'scanned') {
          setState(() => _qrMsg = '已扫码，请在手机上确认登录…');
        } else if (status == 'expired' || status == 'canceled') {
          _qrTimer?.cancel();
          setState(() {
            _qr = null;
            _qrMsg = status == 'expired' ? '二维码已过期，请重新生成' : '登录已取消';
          });
        }
      } catch (e) {
        _qrTimer?.cancel();
        if (mounted) {
          setState(() {
            _qr = null;
            _qrMsg = '查询扫码状态失败：${friendlyError(e)}';
          });
        }
      }
    });
  }

  Future<void> _cleanupImages() async {
    final ok = await confirmAction(
      context,
      title: '清理无引用图片',
      message: '清理无引用图片行与磁盘孤儿文件？此操作删除孤立图片，不可恢复。',
      confirmLabel: '清理',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _cleaning = true;
      _cleanMsg = '';
    });
    try {
      final r = asMap(await widget.api.cleanupImages());
      if (mounted) {
        setState(
          () => _cleanMsg =
              '清理完成：删除 ${asInt(r['removed_rows'])} 行 / ${asInt(r['removed_files'])} 个文件，保留 ${asInt(r['kept'])} 张',
        );
      }
    } catch (e) {
      if (mounted) setState(() => _cleanMsg = '清理失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _cleaning = false);
    }
  }

  Future<void> _open(String path) async {
    final url = '${widget.api.baseUrl}$path';
    final ok = await launchUrl(
      Uri.parse(url),
      mode: LaunchMode.externalApplication,
    );
    if (!ok && mounted) showSnack(context, '无法打开浏览器：$url');
  }

  Uint8List? _qrBytes(String image) {
    if (!image.startsWith('data:')) return null;
    final idx = image.indexOf('base64,');
    if (idx < 0) return null;
    try {
      return base64Decode(image.substring(idx + 7));
    } catch (_) {
      return null;
    }
  }

  @override
  Widget build(BuildContext context) {
    final st = _st;
    final space = asMap(st?['space']);
    final total = asInt(space['total']);
    final used = asInt(space['used']);
    final free = asInt(space['free']);
    final usedPct = total > 0 ? (used * 100 / total).round() : 0;
    final configured = asBool(st?['configured']);
    final alive = asBool(st?['alive']);
    final statusLabel = _loading
        ? '检查中…'
        : st == null
        ? '未知'
        : configured
        ? (alive ? '在线' : 'Cookie 失效')
        : '未配置';
    final qr = _qr;
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '115 账号',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '查看 115 连接状态与容量、扫码更新 Cookie，以及备份/证书/清理等系统工具。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 12),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else ...[
          Wrap(
            spacing: 14,
            runSpacing: 14,
            children: [
              Container(
                width: 460,
                padding: const EdgeInsets.all(14),
                decoration: BoxDecoration(
                  color: VelaColors.surface,
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(
                    color: Colors.white.withValues(alpha: 0.06),
                  ),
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
                            color: !configured
                                ? Colors.white24
                                : alive
                                ? Colors.greenAccent.shade400
                                : Colors.red.shade400,
                            shape: BoxShape.circle,
                          ),
                        ),
                        const SizedBox(width: 8),
                        const Text(
                          '115 网盘连接',
                          style: TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        const Spacer(),
                        VelaTag(statusLabel),
                      ],
                    ),
                    const SizedBox(height: 12),
                    if (total > 0) ...[
                      Row(
                        children: [
                          Text(
                            '已用 ${formatBytes(used)}',
                            style: const TextStyle(
                              fontSize: 12,
                              color: VelaColors.muted,
                            ),
                          ),
                          const Spacer(),
                          Text(
                            '总 ${formatBytes(total)} · 剩余 ${formatBytes(free)}',
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 6),
                      LinearProgressIndicator(
                        value: usedPct / 100,
                        minHeight: 6,
                        backgroundColor: VelaColors.surface2,
                      ),
                      const SizedBox(height: 4),
                      Align(
                        alignment: Alignment.centerRight,
                        child: Text(
                          '$usedPct%',
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.dim,
                          ),
                        ),
                      ),
                    ] else
                      Container(
                        padding: const EdgeInsets.all(10),
                        decoration: BoxDecoration(
                          color: VelaColors.bg.withValues(alpha: 0.6),
                          borderRadius: BorderRadius.circular(8),
                        ),
                        child: Text(
                          configured
                              ? (asStr(st?['error']).isNotEmpty
                                    ? asStr(st?['error'])
                                    : 'Cookie 可用但未取到容量信息')
                              : '还没有配置 115 Cookie，可用右侧扫码登录。',
                          style: const TextStyle(
                            fontSize: 12,
                            color: VelaColors.muted,
                          ),
                        ),
                      ),
                    if (asStr(st?['error']).isNotEmpty && total > 0)
                      Padding(
                        padding: const EdgeInsets.only(top: 6),
                        child: Text(
                          asStr(st?['error']),
                          style: TextStyle(
                            fontSize: 12,
                            color: Colors.red.shade300,
                          ),
                        ),
                      ),
                  ],
                ),
              ),
              Container(
                width: 360,
                padding: const EdgeInsets.all(14),
                decoration: BoxDecoration(
                  color: VelaColors.surface,
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(
                    color: Colors.white.withValues(alpha: 0.06),
                  ),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        const Icon(
                          Icons.qr_code_2,
                          size: 18,
                          color: VelaColors.muted,
                        ),
                        const SizedBox(width: 6),
                        const Expanded(
                          child: Text(
                            '扫码登录 / 更新 Cookie',
                            style: TextStyle(
                              fontSize: 14,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        if (qr != null)
                          OutlinedButton(
                            onPressed: () {
                              _qrTimer?.cancel();
                              setState(() {
                                _qr = null;
                                _qrMsg = '';
                              });
                            },
                            style: OutlinedButton.styleFrom(
                              visualDensity: VisualDensity.compact,
                            ),
                            child: const Text('取消'),
                          ),
                      ],
                    ),
                    const SizedBox(height: 10),
                    if (qr != null) ...[
                      Center(
                        child: _qrBytes(asStr(qr['image'])) != null
                            ? Container(
                                width: 208,
                                height: 208,
                                padding: const EdgeInsets.all(8),
                                color: Colors.white,
                                child: Image.memory(
                                  _qrBytes(asStr(qr['image']))!,
                                  fit: BoxFit.contain,
                                ),
                              )
                            : Container(
                                width: 208,
                                height: 208,
                                alignment: Alignment.center,
                                color: Colors.white,
                                child: Text(
                                  '二维码图片无法解码',
                                  style: TextStyle(
                                    fontSize: 12,
                                    color: Colors.red.shade700,
                                  ),
                                ),
                              ),
                      ),
                      const SizedBox(height: 8),
                      Center(
                        child: Text(
                          _qrMsg,
                          style: const TextStyle(
                            fontSize: 12,
                            color: VelaColors.muted,
                          ),
                        ),
                      ),
                    ] else ...[
                      const Text(
                        '生成二维码后用 115 App 扫码确认，成功后新 Cookie 写入服务端并立即生效。',
                        style: TextStyle(
                          fontSize: 12,
                          height: 1.6,
                          color: VelaColors.muted,
                        ),
                      ),
                      const SizedBox(height: 10),
                      FilledButton.icon(
                        onPressed: _qrBusy ? null : _startQr,
                        icon: const Icon(Icons.qr_code_2, size: 16),
                        label: Text(_qrBusy ? '生成中…' : '生成登录二维码'),
                      ),
                      if (_qrMsg.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.only(top: 8),
                          child: Text(
                            _qrMsg,
                            style: const TextStyle(
                              fontSize: 12,
                              color: VelaColors.muted,
                            ),
                          ),
                        ),
                    ],
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 14),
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
                const Text(
                  '系统工具',
                  style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 10),
                Wrap(
                  spacing: 10,
                  runSpacing: 10,
                  children: [
                    OutlinedButton.icon(
                      onPressed: () => _open('/api/backup'),
                      icon: const Icon(Icons.download, size: 15),
                      label: const Text('下载数据库备份'),
                    ),
                    OutlinedButton.icon(
                      onPressed: () => _open('/api/tls/ca.crt'),
                      icon: const Icon(Icons.verified_user_outlined, size: 15),
                      label: const Text('下载自签 CA 证书'),
                    ),
                    OutlinedButton.icon(
                      onPressed: () => _open('/vr'),
                      icon: const Icon(Icons.open_in_new, size: 15),
                      label: const Text('打开 VR 轻量页'),
                    ),
                  ],
                ),
                const SizedBox(height: 14),
                const Divider(height: 1, color: VelaColors.line),
                const SizedBox(height: 12),
                Row(
                  children: [
                    OutlinedButton.icon(
                      onPressed: _cleaning ? null : _cleanupImages,
                      icon: const Icon(Icons.delete_sweep_outlined, size: 15),
                      label: Text(_cleaning ? '清理中…' : '清理无引用图片'),
                    ),
                    const SizedBox(width: 10),
                    const Expanded(
                      child: Text(
                        '删除无引用的 image 行和 images/ 下孤儿文件（含 thumb/mid 临时文件）；不可恢复。',
                        style: TextStyle(fontSize: 11, color: VelaColors.dim),
                      ),
                    ),
                  ],
                ),
                if (_cleanMsg.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 8),
                    child: Text(
                      _cleanMsg,
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.muted,
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ],
      ],
    );
  }
}
