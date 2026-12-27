part of '../work_page.dart';

class _MediaSourceRow extends StatefulWidget {
  const _MediaSourceRow({
    required this.api,
    required this.detail,
    required this.file,
    required this.onPlay,
    required this.onChanged,
    this.onScrape,
  });
  final ApiClient api;
  final WorkDetail detail;
  final MediaFileRef file;
  final VoidCallback? onPlay;
  final VoidCallback onChanged;
  final VoidCallback? onScrape;

  @override
  State<_MediaSourceRow> createState() => _MediaSourceRowState();
}

class _MediaSourceRowState extends State<_MediaSourceRow> {
  bool _busy = false;

  @override
  Widget build(BuildContext context) {
    final f = widget.file;
    final libName = f.libraryName.isNotEmpty
        ? f.libraryName
        : widget.detail.libraryName;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        border: Border(
          bottom: BorderSide(color: Colors.white.withValues(alpha: 0.05)),
        ),
      ),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  f.fileName,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 13),
                ),
                const SizedBox(height: 2),
                Text(
                  '实际路径：${libName.isNotEmpty ? '$libName / ' : ''}${f.relativePath} · ${formatBytes(f.sizeBytes)}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          DropdownButton<String>(
            value:
                const [
                  'flat',
                  'equirect180',
                  'equirect360',
                  'stereo_sbs',
                  'stereo_tb',
                ].contains(f.projection)
                ? f.projection
                : 'flat',
            dropdownColor: VelaColors.surface2,
            underline: const SizedBox.shrink(),
            style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            items: const [
              DropdownMenuItem(value: 'flat', child: Text('平面')),
              DropdownMenuItem(value: 'equirect180', child: Text('球面 180')),
              DropdownMenuItem(value: 'equirect360', child: Text('球面 360')),
              DropdownMenuItem(value: 'stereo_sbs', child: Text('3D 左右')),
              DropdownMenuItem(value: 'stereo_tb', child: Text('3D 上下')),
            ],
            onChanged: _busy
                ? null
                : (v) async {
                    if (v == null || v == f.projection) return;
                    setState(() => _busy = true);
                    try {
                      await widget.api.patchProjection(f.id, v);
                      widget.onChanged();
                    } catch (e) {
                      if (context.mounted) showSnack(context, friendlyError(e));
                    } finally {
                      if (mounted) setState(() => _busy = false);
                    }
                  },
          ),
          const SizedBox(width: 6),
          if (widget.onPlay != null)
            FilledButton(
              onPressed: widget.onPlay,
              style: FilledButton.styleFrom(
                padding: const EdgeInsets.symmetric(
                  horizontal: 12,
                  vertical: 8,
                ),
                visualDensity: VisualDensity.compact,
              ),
              child: const Text('播放', style: TextStyle(fontSize: 12)),
            ),
          const SizedBox(width: 6),
          _smallBtn('改名', () async {
            final res = await showDialog<({int? workId, bool workChanged})>(
              context: context,
              builder: (_) => _RenameDialog(api: widget.api, file: f),
            );
            if (res == null || !mounted) return;
            // A rename re-matches on the spot: the file may now belong to
            // another work (or to none) — follow it.
            if (res.workChanged) {
              if (res.workId != null) {
                Navigator.of(context).pushReplacement(
                  MaterialPageRoute<void>(
                    builder: (_) => WorkDetailPage(
                      api: widget.api,
                      workId: res.workId!,
                      title: '',
                    ),
                  ),
                );
              } else {
                Navigator.of(context).pop(true);
              }
              return;
            }
            widget.onChanged();
          }),
          const SizedBox(width: 6),
          _smallBtn('移动到', () async {
            final ok = await showDialog<bool>(
              context: context,
              builder: (_) => _MoveDialog(api: widget.api, file: f),
            );
            if (ok == true) widget.onChanged();
          }),
          if (widget.onScrape != null) ...[
            const SizedBox(width: 6),
            _smallBtn('刮削', () async => widget.onScrape!()),
          ],
          const SizedBox(width: 6),
          _smallBtn('删除', danger: true, () async {
            final res = await showDialog<String>(
              context: context,
              builder: (_) => _DeleteDialog(api: widget.api, file: f),
            );
            if (res == null || !mounted) return;
            // The work goes with its last file — leave the detail page.
            if (res == 'work_deleted') {
              Navigator.of(context).pop(true);
              return;
            }
            widget.onChanged();
          }),
        ],
      ),
    );
  }

  Widget _smallBtn(
    String label,
    Future<void> Function() onTap, {
    bool danger = false,
  }) {
    return OutlinedButton(
      onPressed: _busy ? null : onTap,
      style: OutlinedButton.styleFrom(
        foregroundColor: danger ? Colors.red.shade300 : VelaColors.muted,
        side: BorderSide(color: danger ? Colors.red.shade900 : Colors.white24),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
        visualDensity: VisualDensity.compact,
        minimumSize: const Size(0, 30),
      ),
      child: Text(label, style: const TextStyle(fontSize: 11)),
    );
  }
}
