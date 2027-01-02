part of '../admin_page.dart';

// ─────────────────────────── Libraries ───────────────────────────

class _LibrariesTab extends StatefulWidget {
  const _LibrariesTab({required this.api, this.onOpenUnmatched});
  final ApiClient api;
  final void Function(int libraryId)? onOpenUnmatched;

  @override
  State<_LibrariesTab> createState() => _LibrariesTabState();
}

class _LibrariesTabState extends State<_LibrariesTab> {
  List<Library> _libs = const [];
  Map<int, Map<String, dynamic>> _scanJobs = const {};
  Map<int, Map<String, dynamic>> _scrapeJobs = const {};
  Set<int> _activeJobIds = {};
  bool _loading = true;
  String? _err;
  bool _showCreate = false;
  String _msg = '';
  Timer? _timer;
  bool _fetching = false;

  @override
  void initState() {
    super.initState();
    _load();
    _timer = Timer.periodic(const Duration(seconds: 2), (_) {
      if (!mounted) return;
      if (!TabVisibilityScope.isVisibleOf(context)) return;
      if (!(ModalRoute.of(context)?.isCurrent ?? true)) return;
      _loadJobs();
    });
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  static Map<int, Map<String, dynamic>> _jobsByLibrary(
    List<Map<String, dynamic>> jobs,
    String type,
  ) {
    final out = <int, Map<String, dynamic>>{};
    for (final j in jobs) {
      final libId = asInt(j['library_id']);
      if (asStr(j['type']) == type && isActiveJob(j) && libId > 0) {
        out[libId] = j;
      }
    }
    return out;
  }

  static Set<int> _activeIdsOf(List<Map<String, dynamic>> jobs) => {
    for (final j in jobs)
      if (isActiveJob(j)) asInt(j['id']),
  };

  Future<void> _loadJobs() async {
    if (_fetching) return;
    _fetching = true;
    try {
      final jobsRes = await widget.api.jobs(limit: 50);
      final jobs = asMapList(jobsRes is Map ? jobsRes['items'] : jobsRes);
      final activeIds = _activeIdsOf(jobs);
      final finished =
          _activeJobIds.isNotEmpty &&
          _activeJobIds.difference(activeIds).isNotEmpty;
      _activeJobIds = activeIds;
      if (!mounted) return;
      if (finished) {
        // A scan/scrape finished: refresh library counts as well as job state.
        await _load();
        return;
      }
      setState(() {
        _scanJobs = _jobsByLibrary(jobs, 'scan');
        _scrapeJobs = _jobsByLibrary(jobs, 'scrape');
      });
    } catch (_) {
      // transient polling error: keep the last known active jobs
    } finally {
      _fetching = false;
    }
  }

  Future<void> _load() async {
    try {
      final libs = await widget.api.libraries();
      final jobsRes = await widget.api.jobs(limit: 50);
      final jobs = asMapList(jobsRes is Map ? jobsRes['items'] : jobsRes);
      if (!mounted) return;
      setState(() {
        _libs = libs;
        _scanJobs = _jobsByLibrary(jobs, 'scan');
        _scrapeJobs = _jobsByLibrary(jobs, 'scrape');
        _activeJobIds = _activeIdsOf(jobs);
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
      });
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '扫描失败：${friendlyError(e)}');
    }
  }

  Future<void> _scrape(Library l, {bool all = false}) async {
    if (all) {
      final ok = await confirmAction(
        context,
        title: '全部重刮',
        message: '给「${l.name}」全部重刮？库里所有作品都会按路由重新刮一遍，耗时较长。',
        confirmLabel: '全部重刮',
        destructive: true,
      );
      if (!ok || !mounted) return;
    }
    try {
      // all=false：只刮还没有成功刮削记录的作品；all=true 全量重刮。
      final jobId = await widget.api.scrapeLibrary(l.id, all: all);
      if (!mounted) return;
      setState(() {
        _msg = all
            ? '已启动「${l.name}」全部重刮任务 #$jobId（进度看任务中心）'
            : '已启动「${l.name}」刮削任务 #$jobId（只刮缺失的，进度看任务中心）';
      });
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '刮削启动失败：${friendlyError(e)}');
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
                    '管理 115 与本地媒体库。扫描只在你点「扫描」或设定的定时到点时执行，不自动监听本地目录；定时到点会先扫描，扫描发现新片后自动把该库没刮过的作品刮一遍。',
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
                if (!mounted) return;
                setState(() {
                  _msg = msg;
                  _showCreate = false;
                });
                _load();
                // 同步刷新全局 LibraryScope 缓存，让侧栏和其他页面立即看到新库。
                unawaited(LibraryScopeScope.maybeOf(context)?.load());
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
                        scanning: _scanJobs.containsKey(l.id),
                        scraping: _scrapeJobs.containsKey(l.id),
                        scanJob: _scanJobs[l.id],
                        scrapeJob: _scrapeJobs[l.id],
                        onScan: () => _scan(l),
                        onScrape: (all) => _scrape(l, all: all),
                        onOpenUnmatched: () =>
                            widget.onOpenUnmatched?.call(l.id),
                        onChanged: _load,
                        onMsg: (m) {
                          if (!mounted) return;
                          setState(() => _msg = m);
                        },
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
      if (!mounted) return;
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
                  decoration: const InputDecoration(
                    labelText: '类型',
                    isDense: true,
                  ),
                  dropdownColor: VelaColors.surface2,
                  items: const [
                    DropdownMenuItem(value: 'jav', child: Text('JAV 有码（jav）')),
                    DropdownMenuItem(
                      value: 'jav_western',
                      child: Text('JAV 欧美（jav_western）'),
                    ),
                    DropdownMenuItem(
                      value: 'jav_fc2',
                      child: Text('FC2（jav_fc2）'),
                    ),
                    DropdownMenuItem(value: 'mixed', child: Text('混合（mixed）')),
                    DropdownMenuItem(value: 'movie', child: Text('电影（movie）')),
                    DropdownMenuItem(
                      value: 'series',
                      child: Text('剧集（series）'),
                    ),
                  ],
                  onChanged: (v) => setState(() => _kind = v ?? 'jav'),
                ),
              ),
              SizedBox(
                width: 200,
                child: DropdownButtonFormField<String>(
                  initialValue: _source,
                  decoration: const InputDecoration(
                    labelText: '来源',
                    isDense: true,
                  ),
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
                    labelText: '定时（分钟，0=关；到点扫描，有新片自动刮削）',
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
    required this.scraping,
    this.scanJob,
    this.scrapeJob,
    required this.onScan,
    required this.onScrape,
    required this.onOpenUnmatched,
    required this.onChanged,
    required this.onMsg,
  });
  final ApiClient api;
  final Library library;
  final bool scanning;
  final bool scraping;
  final Map<String, dynamic>? scanJob;
  final Map<String, dynamic>? scrapeJob;
  final VoidCallback onScan;
  final void Function(bool all) onScrape;
  final VoidCallback onOpenUnmatched;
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
      if (!mounted) return;
      widget.onMsg('已保存「${widget.library.name}」的扫描设置');
      widget.onChanged();
    } catch (e) {
      if (mounted) widget.onMsg('保存失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  // 刮削两种范围：默认只刮未刮过的，或全部重刮（要再确认一次）。
  Future<void> _pickScrape() async {
    final all = await showAppDialog<bool>(
      context: context,
      builder: (ctx) => SimpleDialog(
        backgroundColor: VelaColors.surface,
        title: const Text('刮削', style: TextStyle(fontSize: 15)),
        children: [
          SimpleDialogOption(
            onPressed: () => Navigator.of(ctx).pop(false),
            child: const Text('刮未刮过的（默认）'),
          ),
          SimpleDialogOption(
            onPressed: () => Navigator.of(ctx).pop(true),
            child: const Text('全部重刮…'),
          ),
        ],
      ),
    );
    if (all == null || !mounted) return;
    widget.onScrape(all);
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
                          : (l.rootCid.isNotEmpty ? 'cid ${l.rootCid}' : '—'),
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
                  velaPageRoute<void>(
                    builder: (_) =>
                        FoldersPage(api: widget.api, initialLibraryId: l.id),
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
                  onTap: widget.onOpenUnmatched,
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
          if (widget.scanJob != null || widget.scrapeJob != null) ...[
            const SizedBox(height: 10),
            Container(
              padding: const EdgeInsets.fromLTRB(10, 8, 10, 9),
              decoration: BoxDecoration(
                color: VelaColors.bg.withValues(alpha: 0.6),
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: Colors.white.withValues(alpha: 0.05)),
              ),
              child: Column(
                children: [
                  if (widget.scanJob != null)
                    _ActiveJobRow(label: '扫描', job: widget.scanJob!),
                  if (widget.scanJob != null && widget.scrapeJob != null)
                    const SizedBox(height: 8),
                  if (widget.scrapeJob != null)
                    _ActiveJobRow(label: '刮削', job: widget.scrapeJob!),
                ],
              ),
            ),
          ],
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
              _rowActionButton(
                label: _saving ? '保存中…' : '保存',
                onPressed: _saving ? null : _save,
              ),
              const Spacer(),
              Tooltip(
                message: '默认只刮没有成功刮削记录的作品；也可选全部重刮',
                child: _rowActionButton(
                  icon: Icons.auto_awesome,
                  label: widget.scraping ? '刮削中…' : '刮削',
                  onPressed: widget.scraping ? null : () => _pickScrape(),
                ),
              ),
              const SizedBox(width: 6),
              _rowActionButton(
                icon: Icons.radar,
                label: widget.scanning ? '扫描中…' : '扫描',
                onPressed: widget.scanning ? null : widget.onScan,
              ),
            ],
          ),
          if (widget.library.nextScheduledAt.isNotEmpty) ...[
            const SizedBox(height: 6),
            Text(
              '下次定时（扫描，有新片自动刮削）：${_fmtScheduledTime(widget.library.nextScheduledAt)}',
              style: const TextStyle(fontSize: 11, color: VelaColors.dim),
            ),
          ],
        ],
      ),
    );
  }

  // 保存/刮削/扫描共用同一套按钮尺寸与字体基线，保证三个按钮文字对齐。
  Widget _rowActionButton({
    IconData? icon,
    required String label,
    required VoidCallback? onPressed,
  }) {
    const textStyle = TextStyle(
      fontSize: 14,
      height: 1.2,
      fontWeight: FontWeight.w500,
    );
    final style = OutlinedButton.styleFrom(
      visualDensity: VisualDensity.compact,
      minimumSize: const Size(0, 32),
      padding: const EdgeInsets.symmetric(horizontal: 12),
      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
      textStyle: textStyle,
    );
    final text = Text(label, style: textStyle);
    if (icon == null) {
      return OutlinedButton(onPressed: onPressed, style: style, child: text);
    }
    return OutlinedButton.icon(
      onPressed: onPressed,
      icon: Icon(icon, size: 15),
      label: text,
      style: style,
    );
  }

  Widget _stat(
    String value,
    String label, {
    Color? color,
    VoidCallback? onTap,
  }) {
    final content = Column(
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
    );
    return Expanded(
      child: onTap == null
          ? content
          : InkWell(
              onTap: onTap,
              borderRadius: BorderRadius.circular(6),
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 2),
                child: content,
              ),
            ),
    );
  }
}

class _ActiveJobRow extends StatelessWidget {
  const _ActiveJobRow({required this.label, required this.job});

  final String label;
  final Map<String, dynamic> job;

  @override
  Widget build(BuildContext context) {
    final info = jobProgressInfo(job);
    final sub = [
      info.label,
      info.detail,
    ].where((e) => e.isNotEmpty).join(' · ');
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Text(
              label,
              style: const TextStyle(
                fontSize: 11.5,
                fontWeight: FontWeight.w600,
                color: VelaColors.fg,
              ),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                sub,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(fontSize: 11, color: VelaColors.muted),
              ),
            ),
            const SizedBox(width: 8),
            Text(
              jobProgressBadge(info),
              style: const TextStyle(
                fontSize: 11,
                fontFamily: 'monospace',
                color: VelaColors.muted,
              ),
            ),
          ],
        ),
        const SizedBox(height: 5),
        JobProgressBar(job: job, height: 5),
      ],
    );
  }
}

String _fmtScheduledTime(String iso) {
  final t = DateTime.tryParse(iso)?.toLocal();
  if (t == null) return iso;
  String two(int v) => v.toString().padLeft(2, '0');
  return '${two(t.month)}-${two(t.day)} ${two(t.hour)}:${two(t.minute)}';
}
