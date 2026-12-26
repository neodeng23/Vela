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
    ('organize', '整理', Icons.folder_open_outlined),
    ('invalid', '无效媒体', Icons.broken_image_outlined),
    ('people', '演员', Icons.people_outline),
    ('tags', '标签', Icons.sell_outlined),
    ('jobs', '任务中心', Icons.task_alt),
    ('scrape', '刮削源', Icons.storage_outlined),
    ('account', '115 账号', Icons.account_circle_outlined),
    ('settings', '系统设置', Icons.settings_outlined),
    ('logs', '日志', Icons.article_outlined),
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
            'organize' => _OrganizeTab(api: widget.api),
            'invalid' => _InvalidTab(api: widget.api),
            'people' => _PeopleTab(api: widget.api),
            'tags' => _TagsTab(api: widget.api),
            'jobs' => _JobsTab(api: widget.api),
            'scrape' => _ScrapeTab(api: widget.api),
            'account' => _AccountTab(api: widget.api),
            'settings' => _SettingsTab(api: widget.api),
            'logs' => _LogsTab(api: widget.api),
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
        Row(
          children: [
            const Text(
              '演员',
              style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
            ),
            const Spacer(),
            OutlinedButton.icon(
              onPressed: () async {
                final merged = await showDialog<bool>(
                  context: context,
                  builder: (_) => _PersonMergeDialog(api: widget.api),
                );
                if (merged == true) _load();
              },
              icon: const Icon(Icons.merge_type, size: 15),
              label: const Text('合并演员'),
              style: OutlinedButton.styleFrom(
                visualDensity: VisualDensity.compact,
              ),
            ),
          ],
        ),
        const SizedBox(height: 2),
        const Text(
          '按演员类型分组查看；点进演员页可合并重复演员、改分类、更换头像（Gfriends / 本地上传 / 图片地址）。合并演员：选一个主名，把同名不同人的演员并进去（旧名会记为曾用名，之后自动归类）。',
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
  String _mode = 'sha1';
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
      final res = _mode == 'sha1'
          ? await widget.api.duplicates()
          : await widget.api.duplicatesWorks();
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

  void _switchMode(String mode) {
    if (_mode == mode) return;
    setState(() {
      _mode = mode;
      _data = null;
      _msg = '';
      _busy = '';
    });
    _load();
  }

  String _keyOf(Map<String, dynamic> g) =>
      _mode == 'sha1' ? asStr(g['sha1']) : asStr(g['key']);

  List<Map<String, dynamic>> _groupsOf(Map<String, dynamic>? data) {
    if (data == null) return const [];
    if (_mode == 'multidisc') return asMapList(data['multi_disc_items']);
    return asMapList(data['items']);
  }

  String get _dismissKind => _mode == 'sha1' ? 'media' : 'works';

  Future<void> _dismiss(Map<String, dynamic> g) async {
    final key = _keyOf(g);
    setState(() {
      _busy = key;
      _msg = '';
    });
    try {
      await widget.api.dismissDuplicate(_dismissKind, key);
      if (mounted) {
        setState(() {
          _msg = _mode == 'multidisc'
              ? '已确认多碟片并隐藏该组'
              : '已标记为不是重复（全部保留），不再提示';
        });
      }
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '操作失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = '');
    }
  }

  Future<void> _restoreIgnored() async {
    try {
      await widget.api.restoreDuplicates(_dismissKind);
      if (mounted) setState(() => _msg = '已恢复显示被忽略的分组');
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '恢复失败：${friendlyError(e)}');
    }
  }

  int _keepOf(Map<String, dynamic> g) {
    final key = _keyOf(g);
    final files = asMapList(g['files']);
    final saved = _keeps[key];
    if (saved != null && files.any((f) => asInt(f['id']) == saved)) {
      return saved;
    }
    return files.isEmpty ? 0 : asInt(files.first['id']);
  }

  Future<void> _resolve(Map<String, dynamic> g) async {
    final key = _keyOf(g);
    final keep = _keepOf(g);
    final files = asMapList(g['files']);
    final rest = files
        .where((f) => asInt(f['id']) != keep)
        .map((f) => asInt(f['id']))
        .toList();
    if (keep == 0 || rest.isEmpty) return;
    final title = _mode == 'sha1'
        ? '删除重复文件'
        : '删除同一部片子的重复文件';
    final what = _mode == 'sha1'
        ? '同组其余 ${rest.length} 个重复文件'
        : '同一部片子「${asStr(g['title'])}」的其余 ${rest.length} 个文件';
    final ok = await confirmAction(
      context,
      title: title,
      message:
          '保留文件 #$keep，删除$what？\n115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _busy = key;
      _msg = '';
    });
    try {
      final res = _mode == 'sha1'
          ? await widget.api.resolveDuplicates(
              keepFileId: keep,
              deleteFileIds: rest,
            )
          : await widget.api.resolveDuplicatesWorks(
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
    final groups = _groupsOf(data);
    final ignored = data == null ? 0 : asInt(data['ignored_groups']);
    final multiCount =
        _mode == 'multidisc' ? 0 : asInt(data?['multi_disc_groups']);
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '重复媒体',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '① 内容相同（SHA1 一致）；② 同一部片子（刮削一致/同作品重复文件）；③ 多碟片（同作品多段文件，不参与去重）。不是重复的分组可点「都不是重复」保留全部并隐藏。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            _modeBtn('内容相同（SHA1）', _mode == 'sha1', () => _switchMode('sha1')),
            _modeBtn('同一部片子（刮削）', _mode == 'works', () => _switchMode('works')),
            _modeBtn(
              '多碟片${multiCount > 0 ? '（$multiCount）' : ''}',
              _mode == 'multidisc',
              () => _switchMode('multidisc'),
            ),
            if (ignored > 0)
              OutlinedButton(
                onPressed: _restoreIgnored,
                style: OutlinedButton.styleFrom(
                  visualDensity: VisualDensity.compact,
                ),
                child: Text('已忽略 $ignored 组 · 恢复显示'),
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
        if (data != null && _mode != 'multidisc' && asInt(data['total_groups']) > 0)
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
          Padding(
            padding: const EdgeInsets.all(32),
            child: Center(
              child: Text(
                _mode == 'sha1'
                    ? '没有发现内容重复的媒体文件'
                    : _mode == 'works'
                    ? '没有发现刮削到同一部片子的重复文件'
                    : '没有发现多碟片/多文件作品',
                style: const TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else
          for (final g in groups) _groupCard(g),
      ],
    );
  }

  Widget _modeBtn(String label, bool active, VoidCallback onTap) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
        decoration: BoxDecoration(
          color: active ? VelaColors.fg : VelaColors.surface,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: active ? VelaColors.fg : VelaColors.line,
          ),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            color: active ? VelaColors.bg : VelaColors.muted,
            fontWeight: active ? FontWeight.w600 : FontWeight.w400,
          ),
        ),
      ),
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
    final key = _keyOf(g);
    final keep = _keepOf(g);
    final files = asMapList(g['files']);
    final count = asInt(g['count']);
    final title = _mode == 'sha1'
        ? '$count 个重复文件'
        : (asStr(g['title']).isNotEmpty ? asStr(g['title']) : '$count 个文件');
    final isMulti = _mode == 'multidisc';
    final meta = _mode == 'sha1'
        ? '${asStr(g['sha1']).substring(0, asStr(g['sha1']).length > 12 ? 12 : asStr(g['sha1']).length)} · 每个 ${formatBytes(asInt(g['size_bytes']))} · 可释放 ${formatBytes(asInt(g['wasted_bytes']))}'
        : isMulti
        ? '同一作品的多碟片/多文件（自动识别，不参与去重）${asStr(g['jav_number']).isNotEmpty ? ' · ${asStr(g['jav_number'])}' : ''} · 共 ${formatBytes(asInt(g['size_bytes']))}'
        : '${asStr(g['reason']) == 'same_work' ? '同一作品多个文件（疑似重复）' : '同一部影片（刮削一致）'}${asStr(g['jav_number']).isNotEmpty ? ' · ${asStr(g['jav_number'])}' : ''} · 可释放 ${formatBytes(asInt(g['wasted_bytes']))}';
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
              if (_mode == 'sha1')
                VelaTag(asStr(g['sha1']).length > 12
                    ? asStr(g['sha1']).substring(0, 12)
                    : asStr(g['sha1']))
              else
                const Icon(Icons.movie_outlined, size: 16, color: VelaColors.dim),
              const SizedBox(width: 8),
              Flexible(
                child: Text(
                  title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  meta,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 11, color: VelaColors.muted),
                ),
              ),
              if (isMulti)
                OutlinedButton(
                  onPressed: _busy == key ? null : () => _dismiss(g),
                  style: OutlinedButton.styleFrom(
                    visualDensity: VisualDensity.compact,
                  ),
                  child: Text(_busy == key ? '处理中…' : '确认保留全部'),
                )
              else ...[
                OutlinedButton(
                  onPressed: _busy == key ? null : () => _dismiss(g),
                  style: OutlinedButton.styleFrom(
                    visualDensity: VisualDensity.compact,
                  ),
                  child: Text(_busy == key ? '处理中…' : '都不是重复（全部保留）'),
                ),
                const SizedBox(width: 6),
                OutlinedButton(
                  onPressed: _busy == key ? null : () => _resolve(g),
                  style: OutlinedButton.styleFrom(
                    foregroundColor: Colors.red.shade300,
                    side: BorderSide(color: Colors.red.shade900),
                    visualDensity: VisualDensity.compact,
                  ),
                  child: Text(_busy == key ? '删除中…' : '删除其余 ${count - 1} 个'),
                ),
              ],
            ],
          ),
          const SizedBox(height: 8),
          for (final f in files)
            InkWell(
              onTap: isMulti
                  ? null
                  : () => setState(() => _keeps[key] = asInt(f['id'])),
              child: Container(
                margin: const EdgeInsets.only(bottom: 6),
                padding: const EdgeInsets.all(8),
                decoration: BoxDecoration(
                  color: !isMulti && asInt(f['id']) == keep
                      ? VelaColors.accent.withValues(alpha: 0.08)
                      : VelaColors.bg.withValues(alpha: 0.4),
                  borderRadius: BorderRadius.circular(8),
                  border: Border.all(
                    color: !isMulti && asInt(f['id']) == keep
                        ? VelaColors.accent.withValues(alpha: 0.6)
                        : Colors.white.withValues(alpha: 0.06),
                  ),
                ),
                child: Row(
                  children: [
                    if (!isMulti)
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



class _PersonMergeDialog extends StatefulWidget {
  const _PersonMergeDialog({required this.api});
  final ApiClient api;

  @override
  State<_PersonMergeDialog> createState() => _PersonMergeDialogState();
}

class _PersonMergeDialogState extends State<_PersonMergeDialog> {
  List<Person> _all = const [];
  Person? _target;
  Person? _source;
  String _active = 'target';
  final _ctrl = TextEditingController();
  bool _loading = true;
  bool _busy = false;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final res = await widget.api.persons(limit: 2000);
      if (!mounted) return;
      setState(() {
        _all = res.items;
        _loading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _msg = '加载演员失败：${friendlyError(e)}';
        });
      }
    }
  }

  List<Person> get _items {
    final q = _ctrl.text.trim().toLowerCase();
    return _all.where((p) {
      if (p.id == _target?.id || p.id == _source?.id) return false;
      if (q.isEmpty) return true;
      if (p.name.toLowerCase().contains(q)) return true;
      return p.aliases.any((a) => a.toLowerCase().contains(q));
    }).toList();
  }

  void _pick(Person p) {
    setState(() {
      if (_active == 'target') {
        _target = p;
        _active = 'source';
      } else {
        _source = p;
        _active = 'target';
      }
      _ctrl.clear();
    });
  }

  Future<void> _merge() async {
    final target = _target;
    final source = _source;
    if (target == null || source == null) return;
    final ok = await confirmAction(
      context,
      title: '合并演员',
      message:
          '把「${source.name}」合并到「${target.name}」？\n「${source.name}」的作品与别名会并入「${target.name}」，旧名会记成曾用名；之后刮削/导入遇到旧名会自动归到「${target.name}」。',
      confirmLabel: '合并',
    );
    if (!ok || !mounted) return;
    setState(() {
      _busy = true;
      _msg = '';
    });
    try {
      await widget.api.mergePerson(sourceId: source.id, targetId: target.id);
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) {
        setState(() {
          _busy = false;
          _msg = '合并失败：${friendlyError(e)}';
        });
      }
    }
  }

  Widget _slot(String label, Person? p, String which) {
    final active = _active == which;
    return InkWell(
      onTap: () => setState(() => _active = which),
      borderRadius: BorderRadius.circular(10),
      child: Container(
        padding: const EdgeInsets.all(10),
        decoration: BoxDecoration(
          color: active
              ? VelaColors.accent.withValues(alpha: 0.06)
              : VelaColors.bg.withValues(alpha: 0.6),
          borderRadius: BorderRadius.circular(10),
          border: Border.all(
            color: active
                ? VelaColors.accent.withValues(alpha: 0.6)
                : Colors.white12,
          ),
        ),
        child: Row(
          children: [
            Text(
              label,
              style: const TextStyle(fontSize: 11, color: VelaColors.dim),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: p == null
                  ? Text(
                      active ? '在下面列表里点选一位演员' : '点击后从列表选择',
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.dim,
                      ),
                    )
                  : Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          p.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontSize: 13,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        Text(
                          '${p.workCount} 部 · ${personCategoryLabels[p.category] ?? '未分类'}',
                          style: const TextStyle(
                            fontSize: 11,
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
  }

  @override
  Widget build(BuildContext context) {
    final items = _items;
    return Dialog(
      backgroundColor: VelaColors.surface,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 640, maxHeight: 640),
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text(
                '合并演员',
                style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700),
              ),
              const SizedBox(height: 2),
              const Text(
                '选择保留的主名（主演员）和要被并入的演员；合并后旧名作为曾用名保留',
                style: TextStyle(fontSize: 11, color: VelaColors.muted),
              ),
              const SizedBox(height: 10),
              Row(
                children: [
                  Expanded(child: _slot('主演员（保留）', _target, 'target')),
                  const Padding(
                    padding: EdgeInsets.symmetric(horizontal: 8),
                    child: Icon(
                      Icons.compare_arrows,
                      size: 16,
                      color: VelaColors.dim,
                    ),
                  ),
                  Expanded(child: _slot('并入（合并后消失）', _source, 'source')),
                ],
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _ctrl,
                autofocus: true,
                style: const TextStyle(fontSize: 12),
                decoration: InputDecoration(
                  isDense: true,
                  prefixIcon: const Icon(Icons.search, size: 16),
                  hintText:
                      '搜索演员名或别名，为「${_active == 'target' ? '主演员' : '并入演员'}」选人…',
                ),
                onChanged: (_) => setState(() {}),
              ),
              const SizedBox(height: 8),
              Container(
                constraints: const BoxConstraints(maxHeight: 280),
                decoration: BoxDecoration(
                  color: VelaColors.bg.withValues(alpha: 0.6),
                  borderRadius: BorderRadius.circular(8),
                  border: Border.all(color: Colors.white12),
                ),
                child: _loading
                    ? const Padding(
                        padding: EdgeInsets.all(24),
                        child: Center(child: CircularProgressIndicator()),
                      )
                    : items.isEmpty
                    ? const Padding(
                        padding: EdgeInsets.all(16),
                        child: Text(
                          '没有匹配的演员',
                          style: TextStyle(color: VelaColors.dim),
                        ),
                      )
                    : ListView(
                        shrinkWrap: true,
                        children: [
                          for (final p in items.take(300))
                            InkWell(
                              onTap: () => _pick(p),
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 10,
                                  vertical: 6,
                                ),
                                child: Row(
                                  children: [
                                    Expanded(
                                      child: Column(
                                        crossAxisAlignment:
                                            CrossAxisAlignment.start,
                                        children: [
                                          Text(
                                            p.name,
                                            maxLines: 1,
                                            overflow: TextOverflow.ellipsis,
                                            style: const TextStyle(
                                              fontSize: 12,
                                            ),
                                          ),
                                          if (p.aliases.isNotEmpty)
                                            Text(
                                              p.aliases.take(3).join(' / '),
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
                                    Text(
                                      '${p.workCount} 部',
                                      style: const TextStyle(
                                        fontSize: 11,
                                        color: VelaColors.muted,
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                        ],
                      ),
              ),
              if (_msg.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 8),
                  child: Text(
                    _msg,
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
              const SizedBox(height: 10),
              Row(
                mainAxisAlignment: MainAxisAlignment.end,
                children: [
                  OutlinedButton(
                    onPressed: () => Navigator.of(context).pop(),
                    child: const Text('关闭'),
                  ),
                  const SizedBox(width: 8),
                  FilledButton(
                    onPressed: _busy || _target == null || _source == null
                        ? null
                        : _merge,
                    child: Text(_busy ? '合并中…' : '确认合并'),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}

// ─────────────────────────── 整理 ───────────────────────────

class _OrganizeTab extends StatefulWidget {
  const _OrganizeTab({required this.api});
  final ApiClient api;

  @override
  State<_OrganizeTab> createState() => _OrganizeTabState();
}

class _OrganizeTabState extends State<_OrganizeTab> {
  List<Library> _libs = const [];
  bool _libsLoading = true;
  String _msg = '';

  // ── 空文件夹检测
  int _emptyLib = 0;
  int _jobId = 0;
  Map<String, dynamic>? _job;
  Timer? _poll;
  bool _deleting = false;
  final Set<String> _removed = {};

  // ── 批量移动
  int _srcLib = 0;
  int _dstLib = 0;
  final _qCtrl = TextEditingController();
  final List<WorkCard> _works = [];
  int _worksTotal = 0;
  int _worksPage = 1;
  bool _worksLoading = false;
  bool _worksHasMore = false;
  final Set<int> _picked = {};
  bool _moveBusy = false;
  String _moveMsg = '';
  String _dstPath = '';
  final List<({String cid, String name})> _cidStack = [];
  List<Map<String, dynamic>> _dirs = const [];
  bool _browseLoading = false;
  String? _browseErr;
  final _dstFilter = TextEditingController();

  @override
  void initState() {
    super.initState();
    _loadLibs();
  }

  @override
  void dispose() {
    _poll?.cancel();
    _qCtrl.dispose();
    _dstFilter.dispose();
    super.dispose();
  }

  Future<void> _loadLibs() async {
    try {
      final libs = await widget.api.libraries();
      if (!mounted) return;
      setState(() {
        _libs = libs;
        _libsLoading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _libsLoading = false;
          _msg = '加载媒体库失败：${friendlyError(e)}';
        });
      }
    }
  }

  Library? _lib(int id) => _libs.where((l) => l.id == id).firstOrNull;

  // ── 空文件夹 ──
  Future<void> _startCheck() async {
    if (_emptyLib == 0) {
      setState(() => _msg = '先选择要检测的媒体库');
      return;
    }
    setState(() {
      _msg = '';
      _job = null;
      _removed.clear();
    });
    try {
      final jobId = await widget.api.checkEmptyFolders(_emptyLib);
      if (!mounted) return;
      setState(() => _jobId = jobId);
      _poll?.cancel();
      _poll = Timer.periodic(const Duration(milliseconds: 1500), (_) async {
        try {
          final j = asMap(await widget.api.job(jobId));
          if (!mounted) return;
          setState(() => _job = j);
          final st = asStr(j['status']);
          if (st != 'queued' && st != 'running') {
            _poll?.cancel();
          }
        } catch (_) {
          // keep polling; transient errors
        }
      });
    } catch (e) {
      if (mounted) setState(() => _msg = '启动检测失败：${friendlyError(e)}');
    }
  }

  List<Map<String, dynamic>> get _empties {
    final det = asMap(_job?['detail']);
    return asMapList(det['empty_folders'])
        .where((f) => !_removed.contains(asStr(f['path'])))
        .toList();
  }

  bool get _jobRunning {
    final st = asStr(_job?['status']);
    return _job == null || st == 'queued' || st == 'running';
  }

  Future<void> _deleteFolders(List<Map<String, dynamic>> items) async {
    if (items.isEmpty) return;
    final src = _lib(_emptyLib)?.source ?? '';
    final ok = await confirmAction(
      context,
      title: '删除空文件夹',
      message: '删除 ${items.length} 个空文件夹？\n${src == '115' ? '115 上会进入回收站。' : '本地磁盘上直接删除文件夹（不可恢复）。'}',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() => _deleting = true);
    try {
      final res = asMap(await widget.api.deleteEmptyFolders(
        _emptyLib,
        items
            .map((f) => {
                  'path': asStr(f['path']),
                  if (asStr(f['cid']).isNotEmpty) 'cid': asStr(f['cid']),
                  if (asStr(f['parent_cid']).isNotEmpty)
                    'parent_cid': asStr(f['parent_cid']),
                })
            .toList(),
      ));
      final results = asMapList(res['results']);
      for (final r in results) {
        if (asBool(res['ok']) || r['ok'] == true) {
          _removed.add(asStr(r['path']));
        }
      }
      final deleted = asInt(res['deleted']);
      final failed = asInt(res['failed']);
      if (mounted) {
        setState(() {
          _msg = failed == 0
              ? '已删除 $deleted 个空文件夹'
              : '已删除 $deleted 个，失败 $failed';
        });
      }
    } catch (e) {
      if (mounted) setState(() => _msg = '删除失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _deleting = false);
    }
  }

  // ── 批量移动 ──
  Future<void> _loadWorks({bool reset = false}) async {
    if (_srcLib == 0) return;
    if (reset) {
      setState(() {
        _worksLoading = true;
        _worksPage = 1;
      });
    } else {
      if (_worksLoading || !_worksHasMore) return;
      setState(() => _worksLoading = true);
    }
    try {
      final page = reset ? 1 : _worksPage + 1;
      final data = await widget.api.works(
        libraryIds: {_srcLib},
        q: _qCtrl.text,
        sort: 'recent',
        page: page,
        limit: 120,
      );
      if (!mounted) return;
      setState(() {
        if (reset) _works.clear();
        _works.addAll(data.items);
        _worksTotal = data.total;
        _worksPage = page;
        _worksHasMore = _works.length < data.total;
        _worksLoading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _worksLoading = false;
          _moveMsg = '加载作品失败：${friendlyError(e)}';
        });
      }
    }
  }

  void _pickSrc(int id) {
    setState(() {
      _srcLib = id;
      _picked.clear();
      _works.clear();
      _worksTotal = 0;
      _worksHasMore = false;
      _moveMsg = '';
      if (_dstLib != 0 && _lib(_dstLib)?.source != _lib(id)?.source) {
        _dstLib = 0;
      }
    });
    _loadWorks(reset: true);
  }

  void _pickDst(int id) {
    setState(() {
      _dstLib = id;
      _dstPath = '';
      _cidStack.clear();
      _dirs = const [];
      _browseErr = null;
      _dstFilter.clear();
    });
    final lib = _lib(id);
    if (lib != null && lib.source == '115' && lib.rootCid.isNotEmpty) {
      _cidStack.add((cid: lib.rootCid, name: lib.name));
    }
    _browseDst();
  }

  Future<void> _browseDst() async {
    final lib = _lib(_dstLib);
    if (lib == null) return;
    setState(() {
      _browseLoading = true;
      _browseErr = null;
    });
    try {
      dynamic res;
      if (lib.source == '115') {
        final cid = _cidStack.isEmpty ? '' : _cidStack.last.cid;
        if (cid.isEmpty) {
          setState(() {
            _browseLoading = false;
            _dirs = const [];
          });
          return;
        }
        res = await widget.api.browse115(cid);
      } else {
        res = await widget.api.browseFs(lib.id, _dstPath);
      }
      if (!mounted) return;
      final raw = asMap(res)['dirs'];
      final dirs = <Map<String, dynamic>>[];
      if (raw is List) {
        for (final d in raw) {
          if (d is Map) {
            dirs.add({
              'key': lib.source == '115' ? asStr(d['id']) : asStr(d),
              'name': lib.source == '115' ? asStr(d['name']) : asStr(d),
            });
          } else {
            dirs.add({'key': asStr(d), 'name': asStr(d)});
          }
        }
      }
      setState(() {
        _dirs = dirs;
        _browseLoading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _browseErr = friendlyError(e);
          _browseLoading = false;
        });
      }
    }
  }

  List<Map<String, dynamic>> get _visibleDirs {
    final q = _dstFilter.text.trim().toLowerCase();
    if (q.isEmpty) return _dirs;
    return _dirs.where((d) => asStr(d['name']).toLowerCase().contains(q)).toList();
  }

  Future<void> _enterDir(Map<String, dynamic> d) async {
    final lib = _lib(_dstLib);
    if (lib == null) return;
    _dstFilter.clear();
    if (lib.source == '115') {
      setState(() => _cidStack.add((cid: asStr(d['key']), name: asStr(d['name']))));
    } else {
      setState(() => _dstPath = _dstPath.isEmpty ? asStr(d['name']) : '$_dstPath/${asStr(d['name'])}');
    }
    await _browseDst();
  }

  Future<void> _createDstFolder() async {
    final lib = _lib(_dstLib);
    final name = _dstFilter.text.trim();
    if (lib == null || name.isEmpty) return;
    try {
      await widget.api.createFolder(
        libraryId: lib.id,
        parentCid: lib.source == '115'
            ? (_cidStack.isEmpty ? null : _cidStack.last.cid)
            : null,
        parentPath: lib.source == '115' ? null : _dstPath,
        name: name,
      );
      _dstFilter.clear();
      await _browseDst();
    } catch (e) {
      if (mounted) setState(() => _moveMsg = '新建文件夹失败：${friendlyError(e)}');
    }
  }

  Future<void> _doMove() async {
    final dst = _lib(_dstLib);
    if (dst == null) {
      setState(() => _moveMsg = '先选择目标媒体库');
      return;
    }
    if (_picked.isEmpty) {
      setState(() => _moveMsg = '先勾选要移动的作品');
      return;
    }
    final is115 = dst.source == '115';
    if (is115 && (_cidStack.isEmpty || _cidStack.last.cid.isEmpty)) {
      setState(() => _moveMsg = '目标 115 媒体库缺少 root_cid');
      return;
    }
    final target = is115
        ? _cidStack.map((c) => c.name).join(' / ')
        : '${dst.name}${_dstPath.isEmpty ? '' : ' / $_dstPath'}';
    final ok = await confirmAction(
      context,
      title: '批量移动',
      message: '把选中的 ${_picked.length} 部作品的全部文件移动到「$target」？',
      confirmLabel: '移动',
    );
    if (!ok || !mounted) return;
    setState(() {
      _moveBusy = true;
      _moveMsg = '移动中…';
    });
    try {
      final res = asMap(await widget.api.batchWorks(
        action: 'move',
        workIds: _picked.toList(),
        targetLibraryId: _dstLib,
        targetCid: is115 ? _cidStack.last.cid : null,
        targetPath: is115 ? null : _dstPath,
      ));
      final total = asInt(res['total']);
      final failed = asInt(res['failed']);
      if (mounted) {
        setState(() {
          _moveMsg = failed == 0
              ? '完成：$total 个文件全部移动成功'
              : '完成：成功 ${total - failed} / $total，失败 $failed';
        });
      }
      if (failed == 0) {
        setState(() => _picked.clear());
        await _loadWorks(reset: true);
      }
    } catch (e) {
      if (mounted) setState(() => _moveMsg = '移动失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _moveBusy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_libsLoading) {
      return const Center(child: CircularProgressIndicator());
    }
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '整理',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '库内整理工具：检测并删除空文件夹、批量移动作品到指定媒体库/文件夹。',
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
        const SizedBox(height: 16),
        _sectionTitle('空文件夹'),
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
                runSpacing: 8,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  _libDropdown(
                    value: _emptyLib,
                    hint: '选择媒体库…',
                    items: _libs,
                    onChanged: (id) {
                      setState(() {
                        _emptyLib = id;
                        _jobId = 0;
                        _job = null;
                        _removed.clear();
                        _msg = '';
                      });
                      _poll?.cancel();
                    },
                  ),
                  OutlinedButton.icon(
                    onPressed: _emptyLib == 0 || (_jobId > 0 && _jobRunning)
                        ? null
                        : _startCheck,
                    icon: _jobId > 0 && _jobRunning
                        ? const SizedBox(
                            width: 13,
                            height: 13,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : const Icon(Icons.search, size: 15),
                    label: Text(_jobId > 0 && _jobRunning ? '检测中…' : '检测空文件夹'),
                    style: OutlinedButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                    ),
                  ),
                  if (_job != null && _jobRunning)
                    Text(
                      '已扫描 ${asInt(asMap(_job!['detail'])['dirs_scanned'])} 个文件夹…（115 库按接口节流逐个列目录，可能较慢；可在任务中心取消）',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    )
                  else if (_job != null)
                    Text(
                      asStr(_job!['status']) == 'failed' ||
                              asStr(_job!['status']) == 'canceled'
                          ? '检测${asStr(_job!['status']) == 'canceled' ? '已取消' : '失败'}${asStr(_job!['error']).isNotEmpty ? '：${asStr(_job!['error'])}' : ''}'
                          : '扫描 ${asInt(asMap(_job!['detail'])['dirs_scanned'])} 个文件夹，发现 ${asMapList(asMap(_job!['detail'])['empty_folders']).length} 个空文件夹',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    ),
                ],
              ),
              if (_job != null && !_jobRunning && _empties.isNotEmpty) ...[
                const SizedBox(height: 10),
                Row(
                  children: [
                    Text(
                      '共 ${_empties.length} 个空文件夹（已按从深到浅排序）',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    ),
                    const Spacer(),
                    OutlinedButton(
                      onPressed: _deleting ? null : () => _deleteFolders(_empties),
                      style: OutlinedButton.styleFrom(
                        foregroundColor: Colors.red.shade300,
                        side: BorderSide(color: Colors.red.shade900),
                        visualDensity: VisualDensity.compact,
                      ),
                      child: Text(_deleting ? '删除中…' : '删除全部 ${_empties.length} 个'),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                Container(
                  constraints: const BoxConstraints(maxHeight: 260),
                  decoration: BoxDecoration(
                    color: VelaColors.bg.withValues(alpha: 0.6),
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
                  ),
                  child: ListView(
                    shrinkWrap: true,
                    children: [
                      for (final f in _empties)
                        Padding(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 10,
                            vertical: 5,
                          ),
                          child: Row(
                            children: [
                              const Icon(
                                Icons.delete_outline,
                                size: 15,
                                color: Colors.amber,
                              ),
                              const SizedBox(width: 6),
                              Expanded(
                                child: Text(
                                  asStr(f['path']),
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 11,
                                    color: VelaColors.muted,
                                    fontFamily: 'monospace',
                                  ),
                                ),
                              ),
                              TextButton(
                                onPressed: _deleting
                                    ? null
                                    : () => _deleteFolders([f]),
                                child: Text(
                                  '删除',
                                  style: TextStyle(
                                    fontSize: 11,
                                    color: Colors.red.shade300,
                                  ),
                                ),
                              ),
                            ],
                          ),
                        ),
                    ],
                  ),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 20),
        _sectionTitle('批量移动'),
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
                runSpacing: 8,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  _libDropdown(
                    value: _srcLib,
                    hint: '来源媒体库…',
                    items: _libs,
                    onChanged: _pickSrc,
                  ),
                  SizedBox(
                    width: 220,
                    child: TextField(
                      controller: _qCtrl,
                      style: const TextStyle(fontSize: 12),
                      decoration: const InputDecoration(
                        isDense: true,
                        prefixIcon: Icon(Icons.search, size: 15),
                        hintText: '搜索片名 / 番号…',
                      ),
                      onSubmitted: (_) => _loadWorks(reset: true),
                    ),
                  ),
                  _libDropdown(
                    value: _dstLib,
                    hint: '目标媒体库…',
                    items: _srcLib == 0
                        ? _libs
                        : _libs
                            .where((l) => l.source == _lib(_srcLib)?.source)
                            .toList(),
                    onChanged: _pickDst,
                  ),
                ],
              ),
              if (_lib(_dstLib) != null) ...[
                const SizedBox(height: 10),
                Container(
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: VelaColors.bg.withValues(alpha: 0.7),
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Wrap(
                        spacing: 4,
                        runSpacing: 4,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: [
                          if (_lib(_dstLib)!.source == '115')
                            for (var i = 0; i < _cidStack.length; i++)
                              InkWell(
                                onTap: () {
                                  setState(() {
                                    _cidStack.removeRange(i + 1, _cidStack.length);
                                    _dstFilter.clear();
                                  });
                                  _browseDst();
                                },
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 6,
                                    vertical: 3,
                                  ),
                                  child: Text(
                                    _cidStack[i].name,
                                    style: TextStyle(
                                      fontSize: 12,
                                      color: i == _cidStack.length - 1
                                          ? VelaColors.fg
                                          : VelaColors.muted,
                                    ),
                                  ),
                                ),
                              )
                          else ...[
                            InkWell(
                              onTap: () {
                                setState(() {
                                  _dstPath = '';
                                  _dstFilter.clear();
                                });
                                _browseDst();
                              },
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 6,
                                  vertical: 3,
                                ),
                                child: Text(
                                  _lib(_dstLib)!.name,
                                  style: const TextStyle(
                                    fontSize: 12,
                                    color: VelaColors.muted,
                                  ),
                                ),
                              ),
                            ),
                            for (var i = 0; i < _dstPath.split('/').where((s) => s.isNotEmpty).length; i++) ...[
                              const Icon(Icons.chevron_right, size: 13, color: VelaColors.dim),
                              InkWell(
                                onTap: () {
                                  setState(() {
                                    _dstPath = _dstPath
                                        .split('/')
                                        .where((s) => s.isNotEmpty)
                                        .take(i + 1)
                                        .join('/');
                                    _dstFilter.clear();
                                  });
                                  _browseDst();
                                },
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 6,
                                    vertical: 3,
                                  ),
                                  child: Text(
                                    _dstPath.split('/').where((s) => s.isNotEmpty).elementAt(i),
                                    style: const TextStyle(
                                      fontSize: 12,
                                      color: VelaColors.muted,
                                    ),
                                  ),
                                ),
                              ),
                            ],
                          ],
                          const SizedBox(width: 8),
                          Text(
                            '目标位置：${_lib(_dstLib)!.source == '115' ? _cidStack.map((c) => c.name).join(' / ') : '${_lib(_dstLib)!.name}${_dstPath.isEmpty ? '' : ' / $_dstPath'}'}',
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 6),
                      Container(
                        height: 150,
                        decoration: BoxDecoration(
                          color: VelaColors.surface,
                          borderRadius: BorderRadius.circular(6),
                          border: Border.all(color: Colors.white10),
                        ),
                        child: _browseLoading
                            ? const Center(
                                child: SizedBox(
                                  width: 18,
                                  height: 18,
                                  child: CircularProgressIndicator(strokeWidth: 2),
                                ),
                              )
                            : _browseErr != null
                            ? Center(
                                child: Text(
                                  _browseErr!,
                                  style: TextStyle(
                                    fontSize: 12,
                                    color: Colors.red.shade300,
                                  ),
                                ),
                              )
                            : _visibleDirs.isEmpty
                            ? Center(
                                child: Text(
                                  _dstFilter.text.trim().isEmpty
                                      ? '当前文件夹内没有子文件夹'
                                      : '没有匹配「${_dstFilter.text.trim()}」的文件夹，可点右侧新建',
                                  style: const TextStyle(
                                    fontSize: 12,
                                    color: VelaColors.dim,
                                  ),
                                ),
                              )
                            : ListView(
                                children: [
                                  for (final d in _visibleDirs)
                                    ListTile(
                                      dense: true,
                                      leading: const Icon(
                                        Icons.folder,
                                        size: 18,
                                        color: Colors.amber,
                                      ),
                                      title: Text(
                                        asStr(d['name']),
                                        style: const TextStyle(fontSize: 12),
                                      ),
                                      onTap: () => _enterDir(d),
                                    ),
                                ],
                              ),
                      ),
                      const SizedBox(height: 6),
                      Row(
                        children: [
                          Expanded(
                            child: TextField(
                              controller: _dstFilter,
                              style: const TextStyle(fontSize: 12),
                              decoration: const InputDecoration(
                                isDense: true,
                                prefixIcon: Icon(Icons.search, size: 15),
                                hintText: '筛选文件夹，或输入名称新建…',
                              ),
                              onChanged: (_) => setState(() {}),
                              onSubmitted: (_) {
                                final q = _dstFilter.text.trim().toLowerCase();
                                final exact = _dirs
                                    .where((d) => asStr(d['name']).toLowerCase() == q)
                                    .firstOrNull;
                                if (exact != null) {
                                  _enterDir(exact);
                                } else {
                                  _createDstFolder();
                                }
                              },
                            ),
                          ),
                          const SizedBox(width: 6),
                          OutlinedButton(
                            onPressed: _dstFilter.text.trim().isEmpty
                                ? null
                                : _createDstFolder,
                            child: const Text('新建'),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
              ],
              if (_srcLib > 0) ...[
                const SizedBox(height: 10),
                Row(
                  children: [
                    Text(
                      '已选 ${_picked.length} 部 / 共 $_worksTotal 部',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    ),
                    const SizedBox(width: 8),
                    TextButton(
                      onPressed: () {
                        setState(() {
                          if (_picked.length == _works.length && _works.isNotEmpty) {
                            _picked.clear();
                          } else {
                            _picked
                              ..clear()
                              ..addAll(_works.map((w) => w.id));
                          }
                        });
                      },
                      child: Text(
                        _picked.length == _works.length && _works.isNotEmpty
                            ? '取消全选'
                            : '全选本页',
                        style: const TextStyle(fontSize: 11),
                      ),
                    ),
                    const Spacer(),
                    if (_moveMsg.isNotEmpty)
                      Padding(
                        padding: const EdgeInsets.only(right: 10),
                        child: Text(
                          _moveMsg,
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.muted,
                          ),
                        ),
                      ),
                    FilledButton.icon(
                      onPressed: _moveBusy || _picked.isEmpty || _lib(_dstLib) == null
                          ? null
                          : _doMove,
                      icon: _moveBusy
                          ? const SizedBox(
                              width: 13,
                              height: 13,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(Icons.drive_file_move_outline, size: 15),
                      label: Text(_moveBusy ? '移动中…' : '移动选中（${_picked.length}）'),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                Container(
                  constraints: const BoxConstraints(maxHeight: 320),
                  decoration: BoxDecoration(
                    color: VelaColors.bg.withValues(alpha: 0.6),
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
                  ),
                  child: _worksLoading && _works.isEmpty
                      ? const Padding(
                          padding: EdgeInsets.all(24),
                          child: Center(child: CircularProgressIndicator()),
                        )
                      : _works.isEmpty
                      ? const Padding(
                          padding: EdgeInsets.all(24),
                          child: Center(
                            child: Text(
                              '没有作品',
                              style: TextStyle(color: VelaColors.muted),
                            ),
                          ),
                        )
                      : ListView(
                          shrinkWrap: true,
                          children: [
                            for (final w in _works)
                              InkWell(
                                onTap: () => setState(() {
                                  if (!_picked.remove(w.id)) _picked.add(w.id);
                                }),
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                    vertical: 6,
                                  ),
                                  child: Row(
                                    children: [
                                      Icon(
                                        _picked.contains(w.id)
                                            ? Icons.check_box
                                            : Icons.check_box_outline_blank,
                                        size: 17,
                                        color: _picked.contains(w.id)
                                            ? VelaColors.accent
                                            : VelaColors.dim,
                                      ),
                                      const SizedBox(width: 8),
                                      if (w.poster.isNotEmpty)
                                        ClipRRect(
                                          borderRadius: BorderRadius.circular(3),
                                          child: SizedBox(
                                            width: 28,
                                            height: 38,
                                            child: VelaImage(
                                              api: widget.api,
                                              url: w.poster,
                                              width: 120,
                                            ),
                                          ),
                                        )
                                      else
                                        Container(
                                          width: 28,
                                          height: 38,
                                          decoration: BoxDecoration(
                                            color: VelaColors.surface2,
                                            borderRadius: BorderRadius.circular(3),
                                          ),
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
                                              style: const TextStyle(fontSize: 12),
                                            ),
                                            Text(
                                              [
                                                if (w.javNumber.isNotEmpty) w.javNumber,
                                                if (w.year > 0) '${w.year}',
                                                if (w.kind == 'series') '剧集',
                                              ].join(' · '),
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
                            if (_worksHasMore)
                              Padding(
                                padding: const EdgeInsets.all(8),
                                child: Center(
                                  child: OutlinedButton(
                                    onPressed: _worksLoading
                                        ? null
                                        : () => _loadWorks(),
                                    child: Text(_worksLoading ? '加载中…' : '加载更多'),
                                  ),
                                ),
                              ),
                          ],
                        ),
                ),
              ],
            ],
          ),
        ),
      ],
    );
  }

  Widget _sectionTitle(String text) => Padding(
        padding: const EdgeInsets.only(bottom: 8),
        child: Text(
          text,
          style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
        ),
      );

  Widget _libDropdown({
    required int value,
    required String hint,
    required List<Library> items,
    required ValueChanged<int> onChanged,
  }) {
    return Container(
      height: 34,
      padding: const EdgeInsets.symmetric(horizontal: 10),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: VelaColors.line),
      ),
      child: DropdownButtonHideUnderline(
        child: DropdownButton<int>(
          value: value,
          isDense: true,
          dropdownColor: VelaColors.surface,
          style: const TextStyle(fontSize: 12, color: VelaColors.fg),
          iconSize: 16,
          items: [
            DropdownMenuItem(value: 0, child: Text(hint)),
            for (final l in items)
              DropdownMenuItem(
                value: l.id,
                child: Text('${l.name}（${l.source} · ${l.videoCount}）'),
              ),
          ],
          onChanged: (v) => onChanged(v ?? 0),
        ),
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


// ─────────────────────────── Invalid media ───────────────────────────

class _InvalidTab extends StatefulWidget {
  const _InvalidTab({required this.api});
  final ApiClient api;

  @override
  State<_InvalidTab> createState() => _InvalidTabState();
}

class _InvalidTabState extends State<_InvalidTab> {
  List<Map<String, dynamic>> _items = const [];
  int _total = 0;
  bool _loading = true;
  bool _busy = false;
  String? _err;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final res = await widget.api.invalidMedia(limit: 300);
      if (!mounted) return;
      setState(() {
        _items = asMapList(res['items']);
        _total = asInt(res['total']);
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

  Future<void> _cleanup() async {
    final ok = await confirmAction(
      context,
      title: '清理失效媒体记录',
      message:
          '清理全部 $_total 条失效媒体记录？只删文件记录（valid=0），不删作品，也不动 115/本地文件。',
      confirmLabel: '清理',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _busy = true;
      _msg = '';
    });
    try {
      final n = await widget.api.cleanupInvalidMedia();
      if (!mounted) return;
      setState(() {
        _msg = '已清理 $n 条失效媒体记录';
        _busy = false;
      });
      await _load();
    } catch (e) {
      if (mounted) {
        setState(() {
          _msg = '清理失败：${friendlyError(e)}';
          _busy = false;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '无效媒体',
                    style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
                  ),
                  SizedBox(height: 2),
                  Text(
                    '扫描时发现 115 / 本地已不存在的文件（valid=0）。这些记录只是墓碑，清理会删掉它们（不删作品）。',
                    style: TextStyle(fontSize: 12, color: VelaColors.muted),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 12),
            OutlinedButton.icon(
              onPressed: _busy || _total == 0 ? null : _cleanup,
              icon: const Icon(Icons.delete_sweep_outlined, size: 16),
              label: Text(_busy ? '清理中…' : '清理全部'),
            ),
          ],
        ),
        if (_msg.isNotEmpty) ...[
          const SizedBox(height: 8),
          Text(
            _msg,
            style: const TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
        ],
        const SizedBox(height: 10),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else if (_items.isEmpty)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(
              child: Text(
                '没有失效媒体文件',
                style: TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else
          Container(
            decoration: BoxDecoration(
              color: VelaColors.surface,
              borderRadius: BorderRadius.circular(8),
              border: Border.all(color: VelaColors.line),
            ),
            child: Column(
              children: [
                for (final it in _items)
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 16,
                      vertical: 10,
                    ),
                    decoration: const BoxDecoration(
                      border: Border(
                        bottom: BorderSide(color: VelaColors.line, width: 0.5),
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
                              const SizedBox(height: 2),
                              Text(
                                '${asStr(it['library_name'])} / ${asStr(it['relative_path'])}',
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
                        const SizedBox(width: 12),
                        Text(
                          formatBytes(asInt(it['size_bytes'])),
                          style: const TextStyle(
                            fontSize: 12,
                            color: VelaColors.muted,
                          ),
                        ),
                        const SizedBox(width: 12),
                        SizedBox(
                          width: 150,
                          child: Text(
                            asStr(it['work_title']).isEmpty
                                ? '无作品'
                                : asStr(it['work_title']),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            textAlign: TextAlign.right,
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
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

// ─────────────────────────── System settings ───────────────────────────

class _SettingsTab extends StatefulWidget {
  const _SettingsTab({required this.api});
  final ApiClient api;

  @override
  State<_SettingsTab> createState() => _SettingsTabState();
}

class _SettingsTabState extends State<_SettingsTab> {
  List<Map<String, dynamic>> _items = const [];
  bool _loading = true;
  String? _err;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final items = await widget.api.settings();
      if (!mounted) return;
      setState(() {
        _items = items;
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
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '系统设置',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '保存在数据库 setting 表；改动立即生效（TMDB key / JavBus cookie 每次请求现读）。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        if (_msg.isNotEmpty) ...[
          const SizedBox(height: 8),
          Text(
            _msg,
            style: const TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
        ],
        const SizedBox(height: 10),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else
          for (final it in _items)
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: _SettingRow(
                item: it,
                api: widget.api,
                onMsg: (m) {
                  setState(() => _msg = m);
                  _load();
                },
              ),
            ),
      ],
    );
  }
}

class _SettingRow extends StatefulWidget {
  const _SettingRow({
    required this.item,
    required this.api,
    required this.onMsg,
  });
  final Map<String, dynamic> item;
  final ApiClient api;
  final void Function(String) onMsg;

  @override
  State<_SettingRow> createState() => _SettingRowState();
}

class _SettingRowState extends State<_SettingRow> {
  late final bool _secret;
  late final TextEditingController _ctrl;
  bool _busy = false;

  @override
  void initState() {
    super.initState();
    _secret = asBool(widget.item['secret']);
    _ctrl = TextEditingController(
      text: _secret ? '' : asStr(widget.item['value']),
    );
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _save(String v) async {
    setState(() => _busy = true);
    try {
      await widget.api.putSetting(asStr(widget.item['key']), v);
      widget.onMsg(
        v.isEmpty ? '已清空「${asStr(widget.item['label'])}」' : '已保存「${asStr(widget.item['label'])}」',
      );
      if (_secret) _ctrl.clear();
    } catch (e) {
      widget.onMsg('保存失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final it = widget.item;
    final isSet = asBool(it['is_set']);
    final label = asStr(it['label']);
    return Container(
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: VelaColors.line),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                label,
                style: const TextStyle(
                  fontSize: 14,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(width: 8),
              Text(
                asStr(it['key']),
                style: const TextStyle(
                  fontSize: 11,
                  color: VelaColors.dim,
                  fontFamily: 'monospace',
                ),
              ),
              const SizedBox(width: 8),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                decoration: BoxDecoration(
                  color: isSet
                      ? const Color(0xFF10B981).withValues(alpha: 0.15)
                      : Colors.white.withValues(alpha: 0.06),
                  borderRadius: BorderRadius.circular(4),
                ),
                child: Text(
                  isSet ? '已设置' : '未设置',
                  style: TextStyle(
                    fontSize: 10,
                    color: isSet
                        ? const Color(0xFF6EE7B7)
                        : VelaColors.muted,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 4),
          Text(
            asStr(it['description']),
            style: const TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _ctrl,
                  obscureText: _secret,
                  style: const TextStyle(fontSize: 13),
                  decoration: InputDecoration(
                    isDense: true,
                    hintText: _secret
                        ? (isSet ? '已设置（留空保持不变）' : '未设置')
                        : '',
                  ),
                ),
              ),
              const SizedBox(width: 8),
              FilledButton.icon(
                onPressed: _busy || (_secret && _ctrl.text.trim().isEmpty)
                    ? null
                    : () => _save(_ctrl.text),
                icon: const Icon(Icons.save_outlined, size: 15),
                label: Text(_busy ? '保存中…' : '保存'),
              ),
              if (isSet) ...[
                const SizedBox(width: 8),
                OutlinedButton(
                  onPressed: _busy ? null : () => _save(''),
                  child: const Text('清空'),
                ),
              ],
            ],
          ),
        ],
      ),
    );
  }
}

// ─────────────────────────── Logs ───────────────────────────

class _LogsTab extends StatefulWidget {
  const _LogsTab({required this.api});
  final ApiClient api;

  @override
  State<_LogsTab> createState() => _LogsTabState();
}

class _LogsTabState extends State<_LogsTab> {
  int _lines = 300;
  List<String> _rows = const [];
  String _path = '';
  bool _exists = true;
  bool _loading = true;
  String? _err;
  Timer? _timer;

  @override
  void initState() {
    super.initState();
    _load();
    _timer = Timer.periodic(const Duration(seconds: 5), (_) => _load());
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final res = await widget.api.logs(lines: _lines);
      if (!mounted) return;
      setState(() {
        _rows = (res['lines'] is List ? res['lines'] as List : const [])
            .map((e) => '$e')
            .toList();
        _path = asStr(res['path']);
        _exists = res['exists'] != false;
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
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text(
                    '日志',
                    style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
                  ),
                  const SizedBox(height: 2),
                  Text(
                    '服务端 slog 输出（$_path）。最多取最后 2000 行，每 5 秒刷新。',
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 12),
            DropdownButton<int>(
              value: _lines,
              underline: const SizedBox.shrink(),
              items: const [
                DropdownMenuItem(value: 100, child: Text('100 行', style: TextStyle(fontSize: 12))),
                DropdownMenuItem(value: 300, child: Text('300 行', style: TextStyle(fontSize: 12))),
                DropdownMenuItem(value: 1000, child: Text('1000 行', style: TextStyle(fontSize: 12))),
                DropdownMenuItem(value: 2000, child: Text('2000 行', style: TextStyle(fontSize: 12))),
              ],
              onChanged: (v) {
                if (v == null) return;
                setState(() => _lines = v);
                _load();
              },
            ),
            const SizedBox(width: 8),
            OutlinedButton.icon(
              onPressed: _load,
              icon: const Icon(Icons.refresh, size: 16),
              label: const Text('刷新'),
            ),
            const SizedBox(width: 8),
            OutlinedButton.icon(
              onPressed: () => launchUrl(
                Uri.parse(widget.api.resolveUrl('/api/logs/archive')),
                mode: LaunchMode.externalApplication,
              ),
              icon: const Icon(Icons.download, size: 16),
              label: const Text('下载归档'),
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
        else if (_rows.isEmpty)
          Padding(
            padding: const EdgeInsets.all(32),
            child: Center(
              child: Text(
                '暂无日志（${_exists ? '空' : '日志文件还没生成'}）',
                style: const TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else
          Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: VelaColors.bg,
              borderRadius: BorderRadius.circular(8),
              border: Border.all(color: VelaColors.line),
            ),
            child: SelectableText(
              _rows.join('\n'),
              style: const TextStyle(
                fontSize: 11,
                height: 1.5,
                color: VelaColors.muted,
                fontFamily: 'monospace',
              ),
            ),
          ),
      ],
    );
  }
}
