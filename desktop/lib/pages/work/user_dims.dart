part of '../work_page.dart';

/// 播放体检只查 MP4：文件名是否 MP4 系。
bool isPlayCheckMp4Name(String name) {
  final lower = name.toLowerCase();
  return lower.endsWith('.mp4') || lower.endsWith('.m4v');
}

class _UserDimsRow extends StatefulWidget {
  const _UserDimsRow({
    required this.api,
    required this.workId,
    required this.isFavorite,
    required this.isWatched,
    required this.userRating,
    required this.scrapable,
    required this.hasMp4,
    required this.playCheck,
    required this.playCheckDetail,
    required this.playCheckedAt,
    required this.onChanged,
  });

  final ApiClient api;
  final int workId;
  final int isFavorite;
  final int isWatched;
  final int userRating;

  /// 1 = 可刮削（参与库级刮削），0 = 不可刮削。
  final int scrapable;

  /// 作品里是否有可体检的 MP4 视频文件。
  final bool hasMp4;

  /// 播放体检：'' 未查 | checking | ok | bad | error。
  final String playCheck;
  final List<PlayCheckIssue> playCheckDetail;
  final String playCheckedAt;
  final VoidCallback onChanged;

  @override
  State<_UserDimsRow> createState() => _UserDimsRowState();
}

class _UserDimsRowState extends State<_UserDimsRow> {
  bool _busy = false;

  // 播放体检的本地状态（点完立刻变「检查中…」，轮询到结果后更新）。
  late String _pcStatus;
  List<PlayCheckIssue> _pcDetail = const [];
  String _pcStage = '';
  int _pcDone = 0;
  int _pcTotal = 0;
  int _pcSeq = 0;
  bool _pcStarting = false;

  @override
  void initState() {
    super.initState();
    _pcStatus = widget.playCheck;
    _pcDetail = widget.playCheckDetail;
    if (_pcStatus == 'checking') _startPlayCheckPolling();
  }

  @override
  void didUpdateWidget(covariant _UserDimsRow oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.playCheck != widget.playCheck ||
        oldWidget.playCheckedAt != widget.playCheckedAt) {
      _pcStatus = widget.playCheck;
      _pcDetail = widget.playCheckDetail;
      if (_pcStatus == 'checking') _startPlayCheckPolling();
    }
  }

  @override
  void dispose() {
    _pcSeq++;
    super.dispose();
  }

  /// 检查中每 800ms 拉一次轻量状态。服务端体检上限 90 秒（api_play_check.go
  /// playCheckTimeout），客户端轮询必须比它长，否则慢检查会被提前判成「超时」；
  /// 超过 2 分钟服务端会把残留的 checking 当未检查，这里兜底停轮询。
  void _startPlayCheckPolling() {
    final seq = ++_pcSeq;
    final deadline = DateTime.now().add(const Duration(seconds: 125));
    Future<void> tick() async {
      await Future<void>.delayed(const Duration(milliseconds: 800));
      if (!mounted || seq != _pcSeq) return;
      try {
        final st = await widget.api.playCheck(widget.workId);
        if (!mounted || seq != _pcSeq) return;
        if (st.status != 'checking') {
          setState(() {
            _pcStatus = st.status;
            _pcDetail = st.detail;
            _pcStage = '';
            _pcDone = 0;
            _pcTotal = 0;
          });
          widget.onChanged();
          if (st.status == 'bad') unawaited(_showPlayCheckIssues());
          return;
        }
        if (st.stage != _pcStage ||
            st.done != _pcDone ||
            st.total != _pcTotal) {
          setState(() {
            _pcStage = st.stage;
            _pcDone = st.done;
            _pcTotal = st.total;
          });
        }
      } catch (_) {
        // 单次失败继续轮询
      }
      if (DateTime.now().isAfter(deadline)) {
        if (mounted && seq == _pcSeq) setState(() => _pcStatus = 'timeout');
        return;
      }
      unawaited(tick());
    }

    unawaited(tick());
  }

  Future<void> _startPlayCheck() async {
    if (_pcStarting) return;
    _pcStarting = true;
    _pcSeq++;
    setState(() {
      _pcStatus = 'checking';
      _pcDetail = const [];
      _pcStage = '';
      _pcDone = 0;
      _pcTotal = 0;
    });
    try {
      final st = await widget.api.startPlayCheck(widget.workId);
      if (!mounted) return;
      setState(() {
        _pcStatus = st.status;
        _pcDetail = st.detail;
        _pcStage = st.stage;
        _pcDone = st.done;
        _pcTotal = st.total;
      });
      if (st.status == 'checking') _startPlayCheckPolling();
      if (st.status == 'bad') unawaited(_showPlayCheckIssues());
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _pcStatus = 'error';
        _pcDetail = [PlayCheckIssue(code: 'error', text: friendlyError(e))];
      });
    } finally {
      _pcStarting = false;
    }
  }

  Future<void> _showPlayCheckIssues() async {
    if (!mounted) return;
    final detail = _pcDetail.isNotEmpty
        ? _pcDetail
        : const <PlayCheckIssue>[
            PlayCheckIssue(code: 'bad', text: '文件索引有问题（没有更多细节）'),
          ];
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('播放有问题'),
        content: SizedBox(
          width: 460,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              for (final it in detail)
                Padding(
                  padding: const EdgeInsets.only(bottom: 8),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      const Icon(
                        Icons.warning_amber_rounded,
                        size: 18,
                        color: Colors.amber,
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          it.text,
                          style: const TextStyle(fontSize: 13),
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () {
              Navigator.of(ctx).pop();
              unawaited(_startPlayCheck());
            },
            child: const Text('重新检查'),
          ),
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(),
            child: const Text('关闭'),
          ),
        ],
      ),
    );
  }

  Widget _playCheckChip() {
    if (!widget.hasMp4) {
      return Tooltip(
        message: '仅支持 MP4 体检',
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(999),
            border: Border.all(color: VelaColors.line),
          ),
          child: const Text(
            '不支持',
            style: TextStyle(fontSize: 12, color: VelaColors.dim),
          ),
        ),
      );
    }
    String label;
    Color? color;
    IconData? icon;
    var spinner = false;
    VoidCallback? onTap;
    var tip = '';
    switch (_pcStatus) {
      case 'checking':
        label = '检查中…';
        if (_pcTotal > 0 || _pcStage.isNotEmpty) {
          final bits = <String>[
            if (_pcTotal > 0) '$_pcDone/$_pcTotal',
            if (_pcStage.isNotEmpty) _pcStage,
          ];
          label = '检查中 · ${bits.join(' · ')}';
        }
        spinner = true;
      case 'ok':
        label = '播放正常';
        icon = Icons.check_circle_outline;
        color = const Color(0xFF34D399);
        tip = '重新检查';
        onTap = () => unawaited(_startPlayCheck());
      case 'bad':
        label = '播放有问题';
        icon = Icons.warning_amber_rounded;
        color = Colors.amber;
        tip = '查看详情';
        onTap = () => unawaited(_showPlayCheckIssues());
      case 'error':
        label = '检查失败 · 重试';
        color = Colors.redAccent;
        onTap = () => unawaited(_startPlayCheck());
      case 'timeout':
        label = '检查超时 · 重试';
        color = Colors.redAccent;
        onTap = () => unawaited(_startPlayCheck());
      default:
        label = '检查播放';
        tip = '检查文件索引，看看能不能正常播放 / 拖动进度条';
        onTap = () => unawaited(_startPlayCheck());
    }
    final fg = color ?? VelaColors.muted;
    Widget chip = InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
        decoration: BoxDecoration(
          color: color == null ? null : color.withValues(alpha: 0.12),
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: color == null
                ? VelaColors.line
                : color.withValues(alpha: 0.5),
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (spinner) ...[
              const SizedBox(
                width: 12,
                height: 12,
                child: CircularProgressIndicator(strokeWidth: 1.6),
              ),
              const SizedBox(width: 6),
            ] else if (icon != null) ...[
              Icon(icon, size: 14, color: fg),
              const SizedBox(width: 4),
            ],
            Text(label, style: TextStyle(fontSize: 12, color: fg)),
          ],
        ),
      ),
    );
    if (tip.isNotEmpty) chip = Tooltip(message: tip, child: chip);
    return chip;
  }

  Future<void> _patch(Map<String, dynamic> body) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.api.patchWork(widget.workId, body);
      widget.onChanged();
    } catch (e) {
      // keep previous state on failure, and tell the user
      if (mounted) showSnack(context, '保存失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _chip(String label, bool on, VoidCallback onTap, {Color? color}) {
    return InkWell(
      onTap: _busy ? null : onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
        decoration: BoxDecoration(
          color: on
              ? (color ?? VelaColors.accent).withValues(alpha: 0.12)
              : null,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: on
                ? (color ?? VelaColors.accent).withValues(alpha: 0.5)
                : VelaColors.line,
          ),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            color: on ? (color ?? VelaColors.accent) : VelaColors.muted,
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final fav = widget.isFavorite != 0;
    final watched = widget.isWatched != 0;
    final scrapable = widget.scrapable != 0;
    final rating = widget.userRating;
    return Wrap(
      spacing: 8,
      runSpacing: 6,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        _chip(
          fav ? '★ 已收藏' : '☆ 收藏',
          fav,
          () => _patch({'is_favorite': !fav}),
          color: Colors.amber,
        ),
        _chip(
          watched ? '✓ 已看' : '标记已看',
          watched,
          () => _patch({'is_watched': !watched}),
          color: const Color(0xFF34D399),
        ),
        _chip(
          scrapable ? '可刮削' : '不可刮削',
          scrapable,
          () => _patch({'scrapable': !scrapable}),
        ),
        _playCheckChip(),
        Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text(
              '我的评分',
              style: TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
            const SizedBox(width: 4),
            Tooltip(
              message: '点击星星评分，再点同一颗星取消',
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  for (var n = 1; n <= 5; n++)
                    InkWell(
                      onTap: _busy
                          ? null
                          : () => _patch({'user_rating': rating == n ? 0 : n}),
                      borderRadius: BorderRadius.circular(999),
                      child: Padding(
                        padding: const EdgeInsets.all(2),
                        child: Icon(
                          Icons.star,
                          size: 18,
                          color: n <= rating ? Colors.amber : VelaColors.muted,
                        ),
                      ),
                    ),
                ],
              ),
            ),
            if (rating > 0)
              Text(
                '$rating 星',
                style: const TextStyle(fontSize: 11, color: VelaColors.dim),
              ),
          ],
        ),
      ],
    );
  }
}
