import 'dart:async';

import 'package:flutter/material.dart';

import 'api.dart';
import 'job_progress.dart';
import 'models.dart';
import 'theme.dart';

/// Floating bottom-right background-task panel (Windows client counterpart of
/// web/src/TaskDock.tsx). Polls active jobs every 2 s, lists them with progress
/// bars, and can be collapsed to a compact pill.
class TaskDock extends StatefulWidget {
  const TaskDock({super.key, required this.api});

  final ApiClient api;

  @override
  State<TaskDock> createState() => _TaskDockState();
}

class _TaskDockState extends State<TaskDock> {
  Timer? _timer;
  bool _busy = false;
  bool _collapsed = false;
  List<Map<String, dynamic>> _active = const [];
  List<Library> _libs = const [];
  DateTime _libsAt = DateTime.fromMillisecondsSinceEpoch(0);

  @override
  void initState() {
    super.initState();
    unawaited(_poll());
    _timer = Timer.periodic(const Duration(seconds: 2), (_) {
      unawaited(_poll());
    });
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  Future<void> _poll() async {
    if (_busy || !mounted) return;
    _busy = true;
    try {
      final res = await widget.api.jobs(limit: 50);
      final items = asMapList(res is Map ? res['items'] : res);
      final active = items.where(isActiveJob).toList();
      List<Library> libs = _libs;
      final now = DateTime.now();
      if (!mounted) return;
      if (now.difference(_libsAt) > const Duration(seconds: 60) ||
          (active.isNotEmpty && libs.isEmpty)) {
        try {
          libs = await widget.api.libraries();
          _libsAt = now;
        } catch (_) {
          // keep cached libraries; titles fall back to the job type
        }
      }
      if (!mounted) return;
      setState(() {
        _libs = libs;
        _active = active;
      });
    } catch (_) {
      // Transient polling errors keep the last known panel state.
    } finally {
      _busy = false;
    }
  }

  void _toggle() => setState(() => _collapsed = !_collapsed);

  @override
  Widget build(BuildContext context) {
    if (_active.isEmpty) return const SizedBox.shrink();
    final screenW = MediaQuery.sizeOf(context).width;
    final panelW = (screenW - 32).clamp(220.0, 340.0);
    if (_collapsed) {
      final first = _active.first;
      final info = jobProgressInfo(first);
      final title = jobTitleLine(first, _libs);
      final summary = _active.length == 1
          ? '$title${info.pct != null ? ' ${info.pct!.round()}%' : ' · 进行中'}'
          : '${_active.length} 个任务运行中';
      return MouseRegion(
        cursor: SystemMouseCursors.click,
        child: GestureDetector(
          onTap: _toggle,
          child: Container(
            constraints: BoxConstraints(maxWidth: panelW),
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
            decoration: BoxDecoration(
              color: VelaColors.surface.withValues(alpha: 0.97),
              borderRadius: BorderRadius.circular(999),
              border: Border.all(color: VelaColors.border),
              boxShadow: const [
                BoxShadow(
                  color: Color(0x66000000),
                  blurRadius: 18,
                  offset: Offset(0, 6),
                ),
              ],
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                const SizedBox(
                  width: 14,
                  height: 14,
                  child: CircularProgressIndicator(
                    strokeWidth: 2,
                    color: VelaColors.accent,
                  ),
                ),
                const SizedBox(width: 8),
                Flexible(
                  child: Text(
                    summary,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 12.5,
                      fontWeight: FontWeight.w600,
                      color: VelaColors.fg,
                    ),
                  ),
                ),
                const SizedBox(width: 6),
                const Icon(
                  Icons.expand_less,
                  size: 17,
                  color: VelaColors.muted,
                ),
              ],
            ),
          ),
        ),
      );
    }
    return Container(
      width: panelW,
      decoration: BoxDecoration(
        color: VelaColors.surface.withValues(alpha: 0.97),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: VelaColors.border),
        boxShadow: const [
          BoxShadow(
            color: Color(0x77000000),
            blurRadius: 24,
            offset: Offset(0, 8),
          ),
        ],
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(12, 8, 6, 8),
            child: Row(
              children: [
                const SizedBox(
                  width: 14,
                  height: 14,
                  child: CircularProgressIndicator(
                    strokeWidth: 2,
                    color: VelaColors.accent,
                  ),
                ),
                const SizedBox(width: 8),
                const Text(
                  '后台任务',
                  style: TextStyle(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                    color: VelaColors.fg,
                  ),
                ),
                const SizedBox(width: 6),
                Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 6,
                    vertical: 1,
                  ),
                  decoration: BoxDecoration(
                    color: VelaColors.surface2,
                    borderRadius: BorderRadius.circular(999),
                  ),
                  child: Text(
                    '${_active.length}',
                    style: const TextStyle(
                      fontSize: 10,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
                const Spacer(),
                InkWell(
                  onTap: _toggle,
                  borderRadius: BorderRadius.circular(999),
                  child: const Padding(
                    padding: EdgeInsets.all(5),
                    child: Icon(
                      Icons.expand_more,
                      size: 18,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
              ],
            ),
          ),
          const Divider(height: 1, color: VelaColors.line),
          ConstrainedBox(
            constraints: const BoxConstraints(maxHeight: 320),
            child: SingleChildScrollView(
              padding: const EdgeInsets.fromLTRB(12, 10, 12, 12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  for (var i = 0; i < _active.length; i++) ...[
                    if (i > 0) const SizedBox(height: 10),
                    _activeJobRow(_active[i]),
                  ],
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _activeJobRow(Map<String, dynamic> job) {
    final info = jobProgressInfo(job);
    final pctText = info.indeterminate ? '进行中' : '${info.pct?.round() ?? 0}%';
    final sub = [
      info.label,
      info.detail,
    ].where((e) => e.isNotEmpty).join(' · ');
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Expanded(
              child: Text(
                jobTitleLine(job, _libs),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w600,
                  color: VelaColors.fg,
                ),
              ),
            ),
            const SizedBox(width: 8),
            Text(
              pctText,
              style: const TextStyle(
                fontSize: 11,
                fontFamily: 'monospace',
                color: VelaColors.muted,
              ),
            ),
          ],
        ),
        if (sub.isNotEmpty) ...[
          const SizedBox(height: 2),
          Text(
            sub,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 11, color: VelaColors.muted),
          ),
        ],
        const SizedBox(height: 6),
        JobProgressBar(job: job, height: 5),
      ],
    );
  }
}
