part of '../admin_page.dart';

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
