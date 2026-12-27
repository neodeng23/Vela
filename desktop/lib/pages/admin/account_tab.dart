part of '../admin_page.dart';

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
            child: Center(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  CircularProgressIndicator(),
                  SizedBox(height: 12),
                  Text(
                    '正在查询 115 状态…',
                    style: TextStyle(fontSize: 12, color: VelaColors.muted),
                  ),
                ],
              ),
            ),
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
                      const SizedBox(height: 4),
                      Text(
                        '登录渠道：${_loginAppLabel(asStr(st?['login_app']))}',
                        style: const TextStyle(
                          fontSize: 11,
                          color: VelaColors.dim,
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

String _loginAppLabel(String app) {
  switch (app) {
    case 'alipaymini':
      return '支付宝小程序（alipaymini）';
    case 'wechatmini':
      return '微信小程序（wechatmini）';
    case 'tv':
      return 'TV 端（tv）';
    case 'web':
      return '网页端（web）';
    default:
      return app.isEmpty ? '默认（alipaymini）' : app;
  }
}
