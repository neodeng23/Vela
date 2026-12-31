part of '../work_page.dart';

class _UserDimsRow extends StatefulWidget {
  const _UserDimsRow({
    required this.api,
    required this.workId,
    required this.isFavorite,
    required this.isWatched,
    required this.userRating,
    required this.scrapable,
    required this.onChanged,
  });

  final ApiClient api;
  final int workId;
  final int isFavorite;
  final int isWatched;
  final int userRating;

  /// 1 = 可刮削（参与库级刮削），0 = 不可刮削。
  final int scrapable;
  final VoidCallback onChanged;

  @override
  State<_UserDimsRow> createState() => _UserDimsRowState();
}

class _UserDimsRowState extends State<_UserDimsRow> {
  bool _busy = false;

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
