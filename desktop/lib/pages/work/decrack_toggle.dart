part of '../work_page.dart';

class _DecrackToggle extends StatefulWidget {
  const _DecrackToggle({
    required this.api,
    required this.workId,
    required this.active,
    required this.onChanged,
  });

  final ApiClient api;
  final int workId;
  final bool active;
  final VoidCallback onChanged;

  @override
  State<_DecrackToggle> createState() => _DecrackToggleState();
}

class _DecrackToggleState extends State<_DecrackToggle> {
  bool _busy = false;

  Future<void> _toggle() async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.api.mutateWorkTag(
        widget.workId,
        tag: '无码破解',
        add: !widget.active,
      );
      widget.onChanged();
    } catch (e) {
      // 失败保持原状态，并告知用户
      if (mounted) showSnack(context, '保存失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final active = widget.active;
    return InkWell(
      onTap: _toggle,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: active ? VelaColors.accent.withValues(alpha: 0.15) : null,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: active
                ? VelaColors.accent.withValues(alpha: 0.6)
                : VelaColors.line,
          ),
        ),
        child: Text(
          '无码破解',
          style: TextStyle(
            fontSize: 12,
            color: active ? VelaColors.accent : VelaColors.dim,
          ),
        ),
      ),
    );
  }
}
