part of '../admin_page.dart';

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
