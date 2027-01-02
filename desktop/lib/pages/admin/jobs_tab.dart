part of '../admin_page.dart';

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
  int? _canceling;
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
      _load(silent: true);
    });
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  Future<void> _load({bool silent = false}) async {
    if (_fetching) return;
    _fetching = true;
    try {
      final res = await widget.api.jobs(limit: 50);
      List<Library> libs = _libs;
      if (!silent || libs.isEmpty) {
        libs = await widget.api.libraries();
      }
      if (!mounted) return;
      setState(() {
        _jobs = asMapList(res is Map ? res['items'] : res);
        _libs = libs;
        _loading = false;
        _err = null;
      });
    } catch (e) {
      if (!mounted) return;
      if (!silent) {
        setState(() {
          _err = friendlyError(e);
          _loading = false;
        });
      }
    } finally {
      _fetching = false;
    }
  }

  Future<void> _retry(Map<String, dynamic> j) async {
    final libId = asInt(j['library_id']);
    if (libId <= 0) return;
    final oldId = asInt(j['id']);
    setState(() {
      _retrying = oldId;
      _msg = '';
    });
    try {
      final id = await widget.api.retryJob(oldId);
      if (!mounted) return;
      final label = asStr(j['type']) == 'scrape' ? '刮削' : '扫描';
      setState(() => _msg = '已重新启动$label任务 #$id');
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '重试失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _retrying = null);
    }
  }

  Future<void> _cancel(Map<String, dynamic> j) async {
    final id = asInt(j['id']);
    final ok = await confirmAction(
      context,
      title: '取消任务',
      message: '取消任务 #$id「${_jobTitle(j)}」？已处理的部分不会回滚。',
      confirmLabel: '取消任务',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _canceling = id;
      _msg = '';
    });
    try {
      await widget.api.cancelJob(id);
      if (!mounted) return;
      setState(() => _msg = '已请求取消任务 #$id');
      await _load(silent: true);
    } catch (e) {
      if (mounted) setState(() => _msg = '取消失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _canceling = null);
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
    final base = lib == null ? name : '$name · ${lib.name}';
    return jobIsScheduled(j) ? '$base · 定时' : base;
  }

  @override
  Widget build(BuildContext context) {
    final counts = {
      'all': _jobs.length,
      'running': _jobs
          .where(
            (j) => const {'running', 'queued'}.contains(asStr(j['status'])),
          )
          .length,
      'failed': _jobs
          .where(
            (j) => const {
              'failed',
              'interrupted',
              'canceled',
            }.contains(asStr(j['status'])),
          )
          .length,
      'done': _jobs.where((j) => asStr(j['status']) == 'done').length,
    };
    final shown = _jobs.where((j) {
      final s = asStr(j['status']);
      if (_filter == 'all') return true;
      if (_filter == 'failed') {
        return const {'failed', 'interrupted', 'canceled'}.contains(s);
      }
      if (_filter == 'running') {
        return const {'running', 'queued'}.contains(s);
      }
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
                    '扫描与刮削后台任务（2 秒自动刷新）。失败/中断的扫描或刮削任务可一键重试（保留原参数）；运行中任务可取消。',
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
                    color: _filter == f.$1 ? VelaColors.fg : Colors.transparent,
                    borderRadius: BorderRadius.circular(999),
                    border: Border.all(
                      color: _filter == f.$1 ? VelaColors.fg : Colors.white12,
                    ),
                  ),
                  child: Text(
                    '${f.$2} ${counts[f.$1]}',
                    style: TextStyle(
                      fontSize: 12,
                      color: _filter == f.$1 ? VelaColors.bg : VelaColors.muted,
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
    final info = jobProgressInfo(j);
    final open = _expanded == id;
    final failed = status == 'failed' || status == 'interrupted';
    final summary = jobSummaryLine(j);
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
                jobProgressBadge(info),
                style: const TextStyle(fontSize: 13, fontFamily: 'monospace'),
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
          JobProgressBar(job: j, height: 5),
          const SizedBox(height: 6),
          Row(
            children: [
              if (asInt(j['library_id']) > 0)
                Text(
                  '库 #${asInt(j['library_id'])}',
                  style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                ),
              if (jobElapsedText(j).isNotEmpty) ...[
                const SizedBox(width: 8),
                Text(
                  '${status == 'running' || status == 'queued' ? '已运行' : '耗时'} ${jobElapsedText(j)}',
                  style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                ),
              ],
              const Spacer(),
              if (status == 'running' || status == 'queued')
                OutlinedButton.icon(
                  onPressed: _canceling == id ? null : () => _cancel(j),
                  icon: _canceling == id
                      ? const SizedBox(
                          width: 12,
                          height: 12,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Icons.stop_circle_outlined, size: 13),
                  label: Text(_canceling == id ? '取消中…' : '取消'),
                  style: OutlinedButton.styleFrom(
                    visualDensity: VisualDensity.compact,
                    padding: const EdgeInsets.symmetric(horizontal: 10),
                  ),
                ),
              if (failed &&
                  (asStr(j['type']) == 'scan' ||
                      asStr(j['type']) == 'scrape') &&
                  asInt(j['library_id']) > 0)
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
              child: Text(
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
