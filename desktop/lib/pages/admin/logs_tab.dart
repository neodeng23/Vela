part of '../admin_page.dart';

// ─────────────────────────── Logs ───────────────────────────

class _LogsTab extends StatefulWidget {
  const _LogsTab({required this.api, required this.active});
  final ApiClient api;

  /// 管理区整页是否在前台（Shell 的 IndexedStack 不会销毁它）；不在前台时
  /// 停止 5 秒轮询，回到前台立刻补一次。
  final bool active;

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
    _timer = Timer.periodic(const Duration(seconds: 5), (_) {
      if (widget.active) _load();
    });
  }

  @override
  void didUpdateWidget(covariant _LogsTab oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.active && !oldWidget.active) _load();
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
                  Tooltip(
                    message: _path.isEmpty ? '服务端日志' : '日志文件：$_path',
                    child: const Text(
                      '日志',
                      style: TextStyle(
                        fontSize: 20,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  const SizedBox(height: 2),
                  const Text(
                    '服务端 slog 输出；每 5 秒刷新。右上角选择取最后多少行（最多 2000 行）。',
                    style: TextStyle(fontSize: 12, color: VelaColors.muted),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 12),
            DropdownButton<int>(
              value: _lines,
              underline: const SizedBox.shrink(),
              items: const [
                DropdownMenuItem(
                  value: 100,
                  child: Text('100 行', style: TextStyle(fontSize: 12)),
                ),
                DropdownMenuItem(
                  value: 300,
                  child: Text('300 行', style: TextStyle(fontSize: 12)),
                ),
                DropdownMenuItem(
                  value: 1000,
                  child: Text('1000 行', style: TextStyle(fontSize: 12)),
                ),
                DropdownMenuItem(
                  value: 2000,
                  child: Text('2000 行', style: TextStyle(fontSize: 12)),
                ),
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
