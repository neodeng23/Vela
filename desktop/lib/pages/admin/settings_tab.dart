part of '../admin_page.dart';

// ─────────────────────────── System settings ───────────────────────────

class _SettingsTab extends StatefulWidget {
  const _SettingsTab({required this.api, this.onRestartLocalServer});
  final ApiClient api;
  final Future<void> Function()? onRestartLocalServer;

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
          '服务端设置',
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
        if (widget.onRestartLocalServer != null) ...[
          const SizedBox(height: 4),
          _SyncPullCard(
            api: widget.api,
            onRestartLocalServer: widget.onRestartLocalServer!,
          ),
        ],
      ],
    );
  }
}

/// Standalone mode only: pull the whole dataset (115 libraries + scanned files,
/// works / persons / tags / images, watch progress) from the primary Vela
/// backend. The local server downloads the archive, then restarts to apply it
/// (current DB is backed up first; this machine's 115 cookie is kept).
class _SyncPullCard extends StatefulWidget {
  const _SyncPullCard({required this.api, required this.onRestartLocalServer});
  final ApiClient api;
  final Future<void> Function() onRestartLocalServer;

  @override
  State<_SyncPullCard> createState() => _SyncPullCardState();
}

class _SyncPullCardState extends State<_SyncPullCard> {
  final _ctrl = TextEditingController();
  bool _busy = false;
  String _msg = '';

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _pull() async {
    final base = _ctrl.text.trim();
    if (base.isEmpty) {
      setState(() => _msg = '请填写后端地址，例如 http://192.168.1.100:7788');
      return;
    }
    final ok = await confirmAction(
      context,
      title: '从后端拉取数据',
      message:
          '将用后端的整包数据覆盖本机：115 媒体库与扫描结果、作品与演员标签、海报图片、观看进度。'
          '本机 115 登录态保留，现有数据库会先自动备份。继续？',
      confirmLabel: '拉取',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _busy = true;
      _msg = '正在从后端下载整包数据（约 3GB，视网速可能要几分钟）…';
    });
    try {
      final r = asMap(await widget.api.syncPull(base));
      final mb = (asInt(r['bytes']) / (1024 * 1024)).toStringAsFixed(0);
      if (!mounted) return;
      setState(() {
        _msg = '已下载 $mb MB，正在重启本地服务应用数据…';
      });
      await widget.onRestartLocalServer();
    } catch (e) {
      if (mounted) {
        setState(() {
          _busy = false;
          _msg = '拉取失败：${friendlyError(e)}';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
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
          const Text(
            '从后端拉取数据（独立模式）',
            style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 4),
          const Text(
            '一次性把主后端（Mac）的数据整包拉过来：115 库定义与扫描结果、作品/演员/标签、图片、观看进度。'
            '本机 115 登录态与本地库不动；现有数据库先备份。',
            style: TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _ctrl,
                  style: const TextStyle(fontSize: 13),
                  decoration: const InputDecoration(
                    isDense: true,
                    hintText: 'http://192.168.1.100:7788',
                  ),
                ),
              ),
              const SizedBox(width: 8),
              FilledButton.icon(
                onPressed: _busy ? null : _pull,
                icon: const Icon(Icons.cloud_download_outlined, size: 15),
                label: Text(_busy ? '拉取中…' : '从后端拉取数据'),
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
        ],
      ),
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
        v.isEmpty
            ? '已清空「${asStr(widget.item['label'])}」'
            : '已保存「${asStr(widget.item['label'])}」',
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
    final unchanged = !_secret && _ctrl.text == asStr(it['value']);
    final canSave = !_busy && _ctrl.text.trim().isNotEmpty && !unchanged;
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
                    color: isSet ? const Color(0xFF6EE7B7) : VelaColors.muted,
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
                  onChanged: (_) => setState(() {}),
                  decoration: InputDecoration(
                    isDense: true,
                    hintText: _secret
                        ? (isSet ? '已设置（留空保持不变）' : '未设置')
                        : (isSet ? '' : '未设置'),
                  ),
                ),
              ),
              const SizedBox(width: 8),
              FilledButton.icon(
                onPressed: canSave ? () => _save(_ctrl.text) : null,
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
