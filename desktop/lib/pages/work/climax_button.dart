part of '../work_page.dart';

class _ClimaxButton extends StatefulWidget {
  const _ClimaxButton({
    required this.api,
    required this.workId,
    required this.value,
    required this.onChanged,
  });

  final ApiClient api;
  final int workId;
  final int value;
  final VoidCallback onChanged;

  @override
  State<_ClimaxButton> createState() => _ClimaxButtonState();
}

class _ClimaxButtonState extends State<_ClimaxButton> {
  bool _busy = false;

  Future<void> _bump(int delta) async {
    if (_busy) return;
    final next = (widget.value + delta).clamp(0, 10);
    if (next == widget.value) return;
    setState(() => _busy = true);
    try {
      await widget.api.patchWork(widget.workId, {'climax_count': next});
      widget.onChanged();
    } catch (e) {
      // 保存失败保持原值，并告知用户
      if (mounted) showSnack(context, '保存失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: '左键 +1 · 右键 -1',
      child: GestureDetector(
        onTap: () => _bump(1),
        onSecondaryTap: () => _bump(-1),
        child: Container(
          height: 36,
          padding: const EdgeInsets.symmetric(horizontal: 12),
          decoration: BoxDecoration(
            color: VelaColors.accent.withValues(alpha: 0.12),
            borderRadius: BorderRadius.circular(999),
            border: Border.all(
              color: VelaColors.accent.withValues(alpha: 0.35),
            ),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Text('高潮次数', style: TextStyle(fontSize: 12)),
              const SizedBox(width: 6),
              Text(
                '${widget.value}',
                style: const TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w700,
                  color: VelaColors.accent,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
