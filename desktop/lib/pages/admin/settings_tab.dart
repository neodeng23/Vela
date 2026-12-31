part of '../admin_page.dart';

// ─────────────────────────── System settings ───────────────────────────

class _SettingsTab extends StatefulWidget {
  const _SettingsTab({
    required this.api,
    required this.syncController,
    this.onRestartLocalServer,
  });
  final ApiClient api;
  final SyncController syncController;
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
                  if (!mounted) return;
                  setState(() => _msg = m);
                  _load();
                },
              ),
            ),
        if (widget.onRestartLocalServer != null) ...[
          const SizedBox(height: 4),
          _SyncPullCard(api: widget.api, controller: widget.syncController),
        ],
      ],
    );
  }
}

/// Standalone mode only: manual two-way sync with the primary Vela backend.
/// Push this machine's user state (progress / favorite / watched / rating /
/// climax) back to the primary, then pull its merged snapshot (115 libraries,
/// works, persons, tags, images). If the snapshot actually changed, restart
/// the local server in place to apply it (never automatically in background).
class _SyncPullCard extends StatefulWidget {
  const _SyncPullCard({required this.api, required this.controller});
  final ApiClient api;
  final SyncController controller;

  @override
  State<_SyncPullCard> createState() => _SyncPullCardState();
}

class _SyncPullCardState extends State<_SyncPullCard> {
  final _ctrl = TextEditingController();
  bool _busy = false;
  bool _loading = true;
  String _error = '';

  @override
  void initState() {
    super.initState();
    _loading = widget.controller.status.isEmpty;
    widget.controller.addListener(_onSyncChanged);
    _load();
  }

  @override
  void dispose() {
    widget.controller.removeListener(_onSyncChanged);
    _ctrl.dispose();
    super.dispose();
  }

  void _onSyncChanged() {
    if (!mounted) return;
    final base = asStr(widget.controller.status['base_url']);
    if (_ctrl.text.isEmpty && base.isNotEmpty) _ctrl.text = base;
    setState(() {});
  }

  Future<void> _load() async {
    await widget.controller.refresh();
    if (!mounted) return;
    final base = asStr(widget.controller.status['base_url']);
    if (_ctrl.text.isEmpty && base.isNotEmpty) _ctrl.text = base;
    setState(() => _loading = false);
  }

  static String _mb(int bytes) => (bytes / (1024 * 1024)).toStringAsFixed(1);

  static String _localTime(String raw) {
    final t = DateTime.tryParse(raw)?.toLocal();
    if (t == null) return raw;
    String two(int v) => v.toString().padLeft(2, '0');
    return '${two(t.month)}-${two(t.day)} ${two(t.hour)}:${two(t.minute)}';
  }

  String _statusLine() {
    final c = widget.controller;
    final last = asStr(c.status['last_sync_at']);
    final result = asStr(c.status['last_result']);
    String lastText;
    if (last.isEmpty) {
      lastText = '尚未同步';
    } else {
      final when = _localTime(last);
      if (result == 'ok') {
        final mb = _mb(asInt(c.status['last_bytes']));
        final imgs = asInt(c.status['last_images']);
        lastText = '上次同步：$when · 成功（$mb MB，图片 $imgs 张）';
      } else {
        final err = asStr(c.status['last_error']);
        lastText = err.isNotEmpty
            ? '上次同步：$when · 失败：$err'
            : '上次同步：$when · ${result.isEmpty ? '失败' : result}';
      }
    }
    if (c.canceled) {
      return '已取消同步（已下载图片已保留，下次只补剩余）· $lastText';
    }
    return lastText;
  }

  String _progressText() {
    final c = widget.controller;
    final head = c.paused ? '已暂停' : '同步中';
    switch (c.phase) {
      case 'pushing':
        return '$head · 推送本机数据';
      case 'preparing':
        return '$head · 主端准备数据';
      case 'downloading_db':
        if (c.total > 0) {
          return '$head · 下载数据库 ${_mb(c.done)} / ${_mb(c.total)} MB';
        }
        return '$head · 下载数据库 ${_mb(c.done)} MB';
      case 'checking_images':
        {
          final count = c.imagesTotal > 0
              ? '${c.imagesDone}/${c.imagesTotal} 张'
              : '${c.imagesDone} 张';
          return '$head · 检查本机图片 $count';
        }
      case 'downloading_images':
        {
          final count = c.imagesTotal > 0
              ? '${c.imagesDone}/${c.imagesTotal} 张'
              : '${c.imagesDone} 张';
          if (c.total > 0) {
            return '$head · 拉取图片 $count（${_mb(c.done)} / ${_mb(c.total)} MB）';
          }
          return '$head · 拉取图片 $count';
        }
      case 'saving':
        return '$head · 保存数据';
      case 'applying':
        return '$head · 应用数据';
      default:
        return c.paused ? '已暂停…' : '同步中…';
    }
  }

  Future<void> _sync() async {
    if (widget.controller.busy) return;
    if (PlaybackActivity.isActive) {
      setState(() => _error = '正在播放视频，请先退出播放后再同步');
      return;
    }
    final base = _ctrl.text.trim();
    if (base.isEmpty) {
      setState(() => _error = '请填写后端地址，例如 http://192.168.1.100:7788');
      return;
    }
    final ok = await confirmAction(
      context,
      title: '与主后端同步',
      message: '推送本机观看进度/收藏等，再拉取主端最新数据；有新数据时重启本地服务应用（保持当前页面，不退回首页）。继续？',
      confirmLabel: '开始同步',
      destructive: false,
    );
    if (!ok || !mounted) return;
    final api = widget.api;
    final controller = widget.controller;
    setState(() {
      _busy = true;
      _error = '';
    });
    try {
      await api.syncConfig(base);
      await controller.runSync();
    } catch (e) {
      if (mounted) setState(() => _error = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pause() async {
    await widget.controller.pause();
  }

  Future<void> _resume() async {
    await widget.controller.resume();
  }

  Future<void> _cancel() async {
    final c = widget.controller;
    if (c.controlBusy) return;
    final ok = await confirmAction(
      context,
      title: '取消同步',
      message: '已下载并校验的图片会保留且下次不会重下，不会应用半成品数据库。确定取消？',
      confirmLabel: '取消同步',
      destructive: true,
    );
    if (!ok || !mounted) return;
    await c.cancel();
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.controller;
    final syncing = c.busy || _busy;
    final statusFailed = asStr(c.status['last_result']) == 'error';
    final localErr = _error.isNotEmpty ? _error : (c.localError ?? '');
    final showErr =
        localErr.isNotEmpty &&
        !(statusFailed && asStr(c.status['last_error']) == localErr);
    final controlErr = c.controlError ?? '';
    final showControls =
        c.canPause || c.canResume || c.canCancel || c.controlBusy;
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
            '与主后端同步（独立模式）',
            style: TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 4),
          const Text(
            '仅在点击「立即同步」时执行，不会后台自动同步或探测主后端。推送本机观看进度/收藏等，再拉取主端最新数据；无数据变化时不重启本地服务。',
            style: TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
          const SizedBox(height: 6),
          if (syncing) ...[
            ClipRRect(
              borderRadius: BorderRadius.circular(4),
              child: LinearProgressIndicator(
                value: c.progress,
                minHeight: 6,
                backgroundColor: VelaColors.surface2,
                color: VelaColors.accent,
              ),
            ),
            const SizedBox(height: 6),
            Row(
              children: [
                Expanded(
                  child: Text(
                    _progressText(),
                    style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                  ),
                ),
                if (c.percent != null)
                  Text(
                    '${c.percent}%',
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
              ],
            ),
          ] else
            Text(
              _loading ? '读取同步状态…' : _statusLine(),
              style: const TextStyle(fontSize: 12, color: VelaColors.dim),
            ),
          if (showErr)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text(
                '同步失败：$localErr',
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
          if (controlErr.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text(
                controlErr,
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
          const SizedBox(height: 8),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _ctrl,
                  enabled: !syncing,
                  style: const TextStyle(fontSize: 13),
                  decoration: const InputDecoration(
                    isDense: true,
                    hintText: 'http://192.168.1.100:7788',
                  ),
                ),
              ),
              const SizedBox(width: 8),
              FilledButton.icon(
                onPressed: syncing ? null : _sync,
                icon: const Icon(Icons.sync, size: 15),
                label: Text(syncing ? '同步中…' : '立即同步'),
              ),
            ],
          ),
          if (showControls) ...[
            const SizedBox(height: 8),
            Row(
              children: [
                if (c.paused)
                  FilledButton.icon(
                    onPressed: c.canResume ? _resume : null,
                    icon: const Icon(Icons.play_arrow_rounded, size: 15),
                    label: const Text('继续'),
                  )
                else
                  OutlinedButton.icon(
                    onPressed: c.canPause ? _pause : null,
                    icon: const Icon(Icons.pause_rounded, size: 15),
                    label: const Text('暂停'),
                  ),
                const SizedBox(width: 8),
                OutlinedButton.icon(
                  onPressed: c.canCancel ? _cancel : null,
                  icon: const Icon(Icons.close_rounded, size: 15),
                  label: const Text('取消'),
                ),
              ],
            ),
          ],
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
  bool _testing = false;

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
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.api.putSetting(asStr(widget.item['key']), v);
      if (!mounted) return;
      widget.onMsg(
        v.isEmpty
            ? '已清空「${asStr(widget.item['label'])}」'
            : '已保存「${asStr(widget.item['label'])}」',
      );
      if (_secret) _ctrl.clear();
    } catch (e) {
      if (mounted) widget.onMsg('保存失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _test() async {
    if (_testing) return;
    setState(() => _testing = true);
    try {
      final r = await widget.api.testSetting(
        asStr(widget.item['key']),
        _ctrl.text.trim(),
      );
      if (!mounted) return;
      widget.onMsg(
        '${asBool(r['ok']) ? '测试通过' : '测试失败'}：${asStr(r['detail'])}',
      );
    } catch (e) {
      if (mounted) widget.onMsg('测试失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _testing = false);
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
          Row(
            children: [
              Expanded(
                child: Text(
                  asStr(it['description']),
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ),
              if (asStr(it['help_url']).isNotEmpty)
                TextButton(
                  onPressed: () => launchUrl(
                    Uri.parse(asStr(it['help_url'])),
                    mode: LaunchMode.externalApplication,
                  ),
                  child: const Text('去获取 ↗', style: TextStyle(fontSize: 12)),
                ),
            ],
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
              const SizedBox(width: 8),
              OutlinedButton.icon(
                onPressed: _testing ? null : _test,
                icon: const Icon(Icons.science_outlined, size: 15),
                label: Text(_testing ? '测试中…' : '测试'),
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
