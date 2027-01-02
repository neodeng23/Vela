import 'dart:async';

import 'package:flutter/material.dart';

import 'api.dart';
import 'job_progress.dart';
import 'models.dart';
import 'task_wake.dart';
import 'theme.dart';
import 'widgets.dart';

/// Floating bottom-right background-task panel (Windows client counterpart of
/// web/src/TaskDock.tsx). Polls every 2 s while a job is active and every 30 s
/// when idle (job-start actions wake it immediately via jobsWake), shows
/// progress bars, can be collapsed to a compact pill, keeps just-finished jobs
/// for a few seconds as completion feedback, and opens the task center on click.
class TaskDock extends StatefulWidget {
  const TaskDock({
    super.key,
    required this.api,
    this.onOpenTasks,
    this.onJobFinished,
  });

  final ApiClient api;
  final VoidCallback? onOpenTasks;

  /// Called once when one or more jobs transitioned to a terminal state, so
  /// the shell can refresh library/content data.
  final VoidCallback? onJobFinished;

  @override
  State<TaskDock> createState() => _TaskDockState();
}

class _TaskDockState extends State<TaskDock> {
  static const _recentDuration = Duration(seconds: 8);
  static const _activePoll = Duration(seconds: 2);
  static const _idlePoll = Duration(seconds: 30);

  Timer? _timer;
  Timer? _recentTimer;
  StreamSubscription<void>? _wakeSub;
  bool _wakePending = false;
  bool _busy = false;
  bool _collapsed = false;
  bool _initialized = false;
  int? _canceling;
  List<Map<String, dynamic>> _active = const [];
  List<Map<String, dynamic>> _recent = const [];
  final Map<int, DateTime> _recentExpiry = {};
  final Set<int> _seenIds = {};
  final Set<int> _activeIds = {};
  List<Library> _libs = const [];
  DateTime _libsAt = DateTime.fromMillisecondsSinceEpoch(0);

  @override
  void initState() {
    super.initState();
    _wakeSub = jobsWake.stream.listen((_) => _wakeNow());
    unawaited(_poll());
  }

  @override
  void dispose() {
    _wakeSub?.cancel();
    _timer?.cancel();
    _recentTimer?.cancel();
    if (taskDockVisible.value) taskDockVisible.value = false;
    super.dispose();
  }

  /// Keep [taskDockVisible] in sync with the dock's own visibility so pages
  /// with a bottom-right floating button (内容页「回到顶部」) can move out of
  /// its way.
  void _publishVisibility() {
    final v = _active.isNotEmpty || _recent.isNotEmpty;
    if (taskDockVisible.value != v) taskDockVisible.value = v;
  }

  void _scheduleNext() {
    _timer?.cancel();
    if (!mounted) return;
    _timer = Timer(_active.isNotEmpty ? _activePoll : _idlePoll, () {
      unawaited(_poll());
    });
  }

  void _wakeNow() {
    if (!mounted) return;
    if (_busy) {
      _wakePending = true;
      return;
    }
    _timer?.cancel();
    unawaited(_poll());
  }

  void _scheduleRecentExpiry() {
    _recentTimer?.cancel();
    if (_recent.isEmpty) return;
    DateTime? earliest;
    for (final j in _recent) {
      final t = _recentExpiry[asInt(j['id'])];
      if (t != null && (earliest == null || t.isBefore(earliest))) {
        earliest = t;
      }
    }
    if (earliest == null) return;
    final wait = earliest.difference(DateTime.now());
    _recentTimer = Timer(
      wait.isNegative ? Duration.zero : wait + const Duration(milliseconds: 20),
      () {
        if (!mounted) return;
        final now = DateTime.now();
        setState(() {
          _recent = _recent
              .where((j) => (_recentExpiry[asInt(j['id'])] ?? now).isAfter(now))
              .toList();
          _publishVisibility();
        });
        _scheduleRecentExpiry();
      },
    );
  }

  Future<void> _poll() async {
    if (_busy || !mounted) return;
    _busy = true;
    try {
      final res = await widget.api.jobs(limit: 50);
      final items = asMapList(res is Map ? res['items'] : res);
      final active = items.where(isActiveJob).toList();
      final now = DateTime.now();
      var nextRecent = _recent;
      var didFinish = false;
      if (!_initialized) {
        _initialized = true;
        _seenIds
          ..clear()
          ..addAll(items.map((j) => asInt(j['id'])));
        _activeIds
          ..clear()
          ..addAll(active.map((j) => asInt(j['id'])));
      } else {
        final finished = finishedJobsBetween(_seenIds, _activeIds, items);
        _seenIds
          ..clear()
          ..addAll(items.map((j) => asInt(j['id'])));
        _activeIds
          ..clear()
          ..addAll(active.map((j) => asInt(j['id'])));
        if (finished.isNotEmpty) {
          didFinish = true;
          final finishedIds = finished.map((j) => asInt(j['id'])).toSet();
          final merged = nextRecent
              .where((j) => !finishedIds.contains(asInt(j['id'])))
              .toList();
          for (final j in finished) {
            merged.add(j);
            _recentExpiry[asInt(j['id'])] = now.add(_recentDuration);
          }
          if (merged.length > 5) {
            merged.removeRange(0, merged.length - 5);
          }
          nextRecent = merged;
        }
      }
      nextRecent = nextRecent
          .where((j) => (_recentExpiry[asInt(j['id'])] ?? now).isAfter(now))
          .toList();
      List<Library> libs = _libs;
      if (now.difference(_libsAt) > const Duration(seconds: 60) ||
          (libs.isEmpty && (active.isNotEmpty || nextRecent.isNotEmpty))) {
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
        _recent = nextRecent;
        _publishVisibility();
      });
      _scheduleRecentExpiry();
      if (didFinish) widget.onJobFinished?.call();
    } catch (_) {
      // Transient polling errors keep the last known panel state.
    } finally {
      _busy = false;
      if (mounted) {
        if (_wakePending) {
          _wakePending = false;
          unawaited(_poll());
        } else {
          _scheduleNext();
        }
      }
    }
  }

  void _toggle() => setState(() => _collapsed = !_collapsed);

  Future<void> _cancel(Map<String, dynamic> job) async {
    final id = asInt(job['id']);
    final ok = await confirmAction(
      context,
      title: '取消任务',
      message: '取消任务 #$id「${jobTitleLine(job, _libs)}」？已处理的部分不会回滚。',
      confirmLabel: '取消任务',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() => _canceling = id);
    try {
      await widget.api.cancelJob(id);
      await _poll();
    } catch (e) {
      if (mounted) showSnack(context, '取消失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _canceling = null);
    }
  }

  ({IconData icon, Color color, String label}) _statusMeta(String status) {
    switch (status) {
      case 'done':
        return (
          icon: Icons.check_circle_outline,
          color: Colors.green.shade300,
          label: '完成',
        );
      case 'failed':
        return (
          icon: Icons.error_outline,
          color: Colors.red.shade300,
          label: '失败',
        );
      case 'interrupted':
        return (
          icon: Icons.warning_amber_outlined,
          color: Colors.amber.shade300,
          label: '已中断',
        );
      case 'canceled':
        return (
          icon: Icons.cancel_outlined,
          color: Colors.amber.shade300,
          label: '已取消',
        );
      default:
        return (
          icon: Icons.info_outline,
          color: VelaColors.muted,
          label: status,
        );
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_active.isEmpty && _recent.isEmpty) return const SizedBox.shrink();
    final screenW = MediaQuery.sizeOf(context).width;
    final panelW = (screenW - 32).clamp(220.0, 340.0);
    final hasActive = _active.isNotEmpty;
    final recentFirst = _recent.isNotEmpty ? _recent.first : null;
    final recentMeta = recentFirst == null
        ? null
        : _statusMeta(asStr(recentFirst['status']));

    if (_collapsed) {
      final first = _active.isNotEmpty ? _active.first : recentFirst!;
      final info = jobProgressInfo(first);
      final title = hasActive
          ? (_active.length == 1
                ? '${jobTitleLine(first, _libs)} · ${jobProgressBadge(info)}'
                : '${_active.length} 个任务运行中')
          : '${jobTitleLine(first, _libs)} · ${recentMeta!.label}';
      return MouseRegion(
        cursor: SystemMouseCursors.click,
        child: Container(
          constraints: BoxConstraints(maxWidth: panelW),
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
              GestureDetector(
                onTap: widget.onOpenTasks ?? _toggle,
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(12, 9, 6, 9),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (hasActive)
                        const SizedBox(
                          width: 14,
                          height: 14,
                          child: CircularProgressIndicator(
                            strokeWidth: 2,
                            color: VelaColors.accent,
                          ),
                        )
                      else
                        Icon(
                          recentMeta!.icon,
                          size: 15,
                          color: recentMeta.color,
                        ),
                      const SizedBox(width: 8),
                      Flexible(
                        child: Text(
                          title,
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
                      const Text(
                        '任务中心',
                        style: TextStyle(fontSize: 10, color: VelaColors.muted),
                      ),
                    ],
                  ),
                ),
              ),
              GestureDetector(
                onTap: _toggle,
                child: const Padding(
                  padding: EdgeInsets.fromLTRB(2, 9, 10, 9),
                  child: Icon(
                    Icons.expand_less,
                    size: 17,
                    color: VelaColors.muted,
                  ),
                ),
              ),
            ],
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
            padding: const EdgeInsets.fromLTRB(12, 6, 6, 6),
            child: Row(
              children: [
                if (hasActive)
                  const SizedBox(
                    width: 14,
                    height: 14,
                    child: CircularProgressIndicator(
                      strokeWidth: 2,
                      color: VelaColors.accent,
                    ),
                  )
                else
                  Icon(recentMeta!.icon, size: 15, color: recentMeta.color),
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
                    '${_active.length + _recent.length}',
                    style: const TextStyle(
                      fontSize: 10,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
                const Spacer(),
                if (widget.onOpenTasks != null)
                  MouseRegion(
                    cursor: SystemMouseCursors.click,
                    child: GestureDetector(
                      onTap: widget.onOpenTasks,
                      child: const Padding(
                        padding: EdgeInsets.symmetric(
                          horizontal: 6,
                          vertical: 5,
                        ),
                        child: Text(
                          '任务中心',
                          style: TextStyle(
                            fontSize: 11,
                            color: VelaColors.muted,
                          ),
                        ),
                      ),
                    ),
                  ),
                MouseRegion(
                  cursor: SystemMouseCursors.click,
                  child: GestureDetector(
                    onTap: _toggle,
                    child: const Padding(
                      padding: EdgeInsets.all(5),
                      child: Icon(
                        Icons.expand_more,
                        size: 18,
                        color: VelaColors.muted,
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
          const Divider(height: 1, color: VelaColors.line),
          ConstrainedBox(
            constraints: const BoxConstraints(maxHeight: 340),
            child: SingleChildScrollView(
              padding: const EdgeInsets.fromLTRB(12, 10, 12, 12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  for (var i = 0; i < _active.length; i++) ...[
                    if (i > 0) const SizedBox(height: 10),
                    _activeJobRow(_active[i]),
                  ],
                  if (_recent.isNotEmpty) ...[
                    if (_active.isNotEmpty) ...[
                      const SizedBox(height: 12),
                      const Text(
                        '刚刚结束',
                        style: TextStyle(
                          fontSize: 10,
                          letterSpacing: 0.6,
                          color: VelaColors.dim,
                        ),
                      ),
                      const SizedBox(height: 6),
                    ],
                    for (var i = 0; i < _recent.length; i++) ...[
                      if (i > 0) const SizedBox(height: 10),
                      _recentJobRow(_recent[i]),
                    ],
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
    final id = asInt(job['id']);
    final info = jobProgressInfo(job);
    final pctText = jobProgressBadge(info);
    final elapsed = jobElapsedText(job);
    final sub = [
      info.label,
      info.detail,
      if (elapsed.isNotEmpty) '已运行 $elapsed',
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
            const SizedBox(width: 4),
            MouseRegion(
              cursor: _canceling == id
                  ? SystemMouseCursors.basic
                  : SystemMouseCursors.click,
              child: GestureDetector(
                onTap: _canceling == id ? null : () => _cancel(job),
                child: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 4,
                    vertical: 2,
                  ),
                  child: Text(
                    _canceling == id ? '取消中…' : '取消',
                    style: TextStyle(
                      fontSize: 10,
                      color: _canceling == id
                          ? VelaColors.dim
                          : Colors.red.shade300,
                    ),
                  ),
                ),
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

  Widget _recentJobRow(Map<String, dynamic> job) {
    final meta = _statusMeta(asStr(job['status']));
    final elapsed = jobElapsedText(job);
    final summary = [
      jobSummaryLine(job),
      if (elapsed.isNotEmpty) '耗时 $elapsed',
    ].where((e) => e.isNotEmpty).join(' · ');
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            Icon(meta.icon, size: 15, color: meta.color),
            const SizedBox(width: 6),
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
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
              decoration: BoxDecoration(
                color: meta.color.withValues(alpha: 0.14),
                borderRadius: BorderRadius.circular(999),
              ),
              child: Text(
                meta.label,
                style: TextStyle(fontSize: 10, color: meta.color),
              ),
            ),
            MouseRegion(
              cursor: SystemMouseCursors.click,
              child: GestureDetector(
                onTap: () {
                  setState(() {
                    _recent = _recent
                        .where((j) => asInt(j['id']) != asInt(job['id']))
                        .toList();
                    _publishVisibility();
                  });
                },
                child: const Padding(
                  padding: EdgeInsets.fromLTRB(6, 2, 0, 2),
                  child: Icon(Icons.close, size: 14, color: VelaColors.muted),
                ),
              ),
            ),
          ],
        ),
        if (summary.isNotEmpty) ...[
          const SizedBox(height: 3),
          Text(
            summary,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: 11,
              color: asStr(job['status']) == 'failed'
                  ? Colors.red.shade300
                  : VelaColors.muted,
            ),
          ),
        ],
      ],
    );
  }
}
