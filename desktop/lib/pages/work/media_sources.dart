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
            final res = await showAppDialog<({int? workId, bool workChanged})>(
              context: context,
              builder: (_) => _RenameDialog(api: widget.api, file: f),
            );
            if (res == null || !mounted) return;
            // A rename re-matches on the spot: the file may now belong to
            // another work (or to none) — follow it.
            if (res.workChanged) {
              if (res.workId != null) {
                Navigator.of(context).pushReplacement(
                  velaPageRoute<void>(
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
            final ok = await showAppDialog<bool>(
              context: context,
              builder: (_) => MoveDialog(
                api: widget.api,
                sourceLibraryId: f.libraryId,
                itemLabel: '${f.fileName} · ${formatBytes(f.sizeBytes)}',
                onMove: (targetLib, targetCid, targetPath, progress) =>
                    widget.api.moveFile(
                      f.id,
                      targetLibraryId: targetLib,
                      targetCid: targetCid,
                      targetPath: targetPath,
                    ),
              ),
            );
            if (ok == true) widget.onChanged();
          }),
          if (widget.onScrape != null) ...[
            const SizedBox(width: 6),
            _smallBtn('刮削', () async => widget.onScrape!()),
          ],
          const SizedBox(width: 6),
          _smallBtn('删除', danger: true, () async {
            final res = await showAppDialog<String>(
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
      onPressed: onTap,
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
