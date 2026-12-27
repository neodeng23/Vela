part of '../admin_page.dart';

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
    final failed = _jobs.where((j) => asStr(j['status']) == 'failed').length;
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
            final width = (constraints.maxWidth - spacing * (cols - 1)) / cols;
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
                    style: const TextStyle(
                      fontSize: 11,
                      color: VelaColors.muted,
                    ),
                  ),
                ],
              ),
            );
            return Wrap(
              spacing: spacing,
              runSpacing: spacing,
              children: [
                stat(
                  '作品总数',
                  fmtCount(_workTotal),
                  '${fmtCount(totalVideos)} 个视频文件',
                ),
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
                                          ? (l.matchedCount / l.videoCount)
                                                .clamp(0.0, 1.0)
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
