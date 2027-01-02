import 'dart:convert';
import 'package:flutter/material.dart';

import 'models.dart';
import 'theme.dart';

/// Human-readable progress state for one background job (scan / scrape /
/// organize), mirroring web/src/jobProgress.ts.
class JobProgressInfo {
  const JobProgressInfo({
    required this.pct,
    required this.indeterminate,
    required this.label,
    required this.detail,
    this.stageText,
  });

  /// 0-100, or null when the total is unknown (indeterminate bar).
  final double? pct;
  final bool indeterminate;
  final String label;
  final String detail;

  /// Scan only: stage badge such as "阶段 2/4"; replaces a global % while active.
  final String? stageText;

  JobProgressInfo withStage(String? stage) => JobProgressInfo(
    pct: pct,
    indeterminate: indeterminate,
    label: label,
    detail: detail,
    stageText: stage,
  );
}

/// Active scan stages: listing -> dirs -> confirm/reconcile -> process tasks.
String? _scanStageText(String phase) {
  switch (phase) {
    case 'listing':
      return '阶段 1/4';
    case 'dirs':
      return '阶段 2/4';
    case 'confirming':
    case 'starting':
      return '阶段 3/4';
    case 'videos':
    case 'probe_retry':
    case 'files':
      return '阶段 4/4';
    default:
      return null;
  }
}

/// Badge text beside an active task: scan shows its stage, others show %/status.
String jobProgressBadge(JobProgressInfo info) {
  if (info.stageText != null) return info.stageText!;
  return info.indeterminate ? '进行中' : '${info.pct?.round() ?? 0}%';
}

bool isActiveJob(Map<String, dynamic> job) {
  final s = asStr(job['status']);
  return s == 'running' || s == 'queued';
}

/// Jobs that just finished since the previous poll: a previously active job
/// now in a terminal state, or a new job id that already ended between polls.
List<Map<String, dynamic>> finishedJobsBetween(
  Set<int> prevSeen,
  Set<int> prevActive,
  List<Map<String, dynamic>> items,
) {
  const terminal = {'done', 'failed', 'interrupted', 'canceled'};
  return items.where((j) {
    final st = asStr(j['status']);
    final id = asInt(j['id']);
    return !isActiveJob(j) &&
        terminal.contains(st) &&
        (prevActive.contains(id) || !prevSeen.contains(id));
  }).toList();
}

String jobTypeLabel(String type) {
  switch (type) {
    case 'scan':
      return '扫描';
    case 'scrape':
      return '刮削';
    case 'organize':
      return '整理';
    case 'frame_cover':
      return '截帧';
    default:
      return type.isEmpty ? '任务' : type;
  }
}

/// 是否由定时调度启动（detail.trigger == 'schedule'）。
bool jobIsScheduled(Map<String, dynamic> job) {
  final d = asMap(job['detail']);
  return asStr(d['trigger']) == 'schedule';
}

String jobTitleLine(Map<String, dynamic> job, List<Library> libs) {
  final type = jobTypeLabel(asStr(job['type']));
  final libId = asInt(job['library_id']);
  Library? lib;
  for (final l in libs) {
    if (l.id == libId) {
      lib = l;
      break;
    }
  }
  final base = lib == null ? type : '$type · ${lib.name}';
  return jobIsScheduled(job) ? '$base · 定时' : base;
}

int? _optInt(dynamic v) {
  if (v is num) return v.toInt();
  if (v is String) return int.tryParse(v);
  return null;
}

double? _clampPct(int? done, int? total) {
  if (done == null || total == null || total <= 0) return null;
  final p = (done / total * 100).round().toDouble();
  return p.clamp(0, 100).toDouble();
}

String _scrapeStats(Map<String, dynamic> d, {required bool includeZeros}) {
  final parts = <String>[];
  const pairs = [
    ('ok', '成功'),
    ('not_found', '未找到'),
    ('skipped', '跳过'),
    ('errors', '错误'),
  ];
  for (final (key, label) in pairs) {
    final n = _optInt(d[key]);
    if (n != null && (includeZeros || n > 0)) parts.add('$label $n');
  }
  return parts.join(' · ');
}

JobProgressInfo _jobProgressInfoBase(Map<String, dynamic> job) {
  final d = asMap(job['detail']);
  final phase = asStr(d['phase']);
  final done = _optInt(d['done']);
  final total = _optInt(d['total']);
  final pct = _clampPct(done, total);
  final status = asStr(job['status']);
  final active = status == 'running' || status == 'queued';
  if (!active) {
    final raw = asDouble(job['progress']).clamp(0.0, 1.0);
    return JobProgressInfo(
      pct: (raw * 100).round().toDouble(),
      indeterminate: false,
      label: '',
      detail: '',
    );
  }
  final doneTotal = pct != null && done != null && total != null
      ? ' $done/$total'
      : '';
  final type = asStr(job['type']);

  if (type == 'scan') {
    if (phase == 'listing') {
      if (pct != null) {
        return JobProgressInfo(
          pct: pct,
          indeterminate: false,
          label: '正在列出文件$doneTotal',
          detail: '',
        );
      }
      if (done != null && done > 0) {
        return JobProgressInfo(
          pct: null,
          indeterminate: true,
          label: '正在列出文件（已发现 $done 个）',
          detail: '',
        );
      }
      return const JobProgressInfo(
        pct: null,
        indeterminate: true,
        label: '正在列出文件…',
        detail: '',
      );
    }
    if (phase == 'dirs') {
      if (pct != null) {
        return JobProgressInfo(
          pct: pct,
          indeterminate: false,
          label: '正在解析目录$doneTotal',
          detail: '',
        );
      }
      return const JobProgressInfo(
        pct: null,
        indeterminate: true,
        label: '正在解析目录…',
        detail: '',
      );
    }
    if (phase == 'confirming') {
      if (pct != null) {
        return JobProgressInfo(
          pct: pct,
          indeterminate: false,
          label: '正在确认消失文件$doneTotal',
          detail: '',
        );
      }
      return const JobProgressInfo(
        pct: null,
        indeterminate: true,
        label: '正在确认消失文件…',
        detail: '',
      );
    }
    if (phase == 'videos' || phase == 'probe_retry' || phase == 'files') {
      final base = phase == 'videos'
          ? '处理视频'
          : phase == 'probe_retry'
          ? '重试探测'
          : '处理附属文件';
      if (pct != null) {
        return JobProgressInfo(
          pct: pct,
          indeterminate: false,
          label: '$base$doneTotal',
          detail: '',
        );
      }
      return JobProgressInfo(
        pct: null,
        indeterminate: true,
        label: '$base…',
        detail: '',
      );
    }
    if (pct != null) {
      return JobProgressInfo(
        pct: pct,
        indeterminate: false,
        label: '准备扫描$doneTotal',
        detail: '',
      );
    }
    return const JobProgressInfo(
      pct: null,
      indeterminate: true,
      label: '正在准备扫描…',
      detail: '',
    );
  }

  if (type == 'scrape') {
    final detail = _scrapeStats(d, includeZeros: false);
    if (pct != null) {
      return JobProgressInfo(
        pct: pct,
        indeterminate: false,
        label: '正在刮削$doneTotal',
        detail: detail,
      );
    }
    if (phase == 'scraping' && total != null && total > 0) {
      return JobProgressInfo(
        pct: 0,
        indeterminate: false,
        label: '正在刮削 0/$total',
        detail: detail,
      );
    }
    return JobProgressInfo(
      pct: null,
      indeterminate: true,
      label: phase == 'starting' || phase.isEmpty ? '正在准备刮削…' : '正在刮削…',
      detail: detail,
    );
  }

  if (type == 'frame_cover') {
    final parts = <String>[];
    for (final (key, label) in [
      ('ok', '成功'),
      ('skipped', '跳过'),
      ('failed', '失败'),
    ]) {
      final n = _optInt(d[key]);
      if (n != null && n > 0) parts.add('$label $n');
    }
    final detail = parts.join(' · ');
    if (pct != null) {
      return JobProgressInfo(
        pct: pct,
        indeterminate: false,
        label: '正在截帧$doneTotal',
        detail: detail,
      );
    }
    if (phase == 'running' && total != null && total > 0) {
      return JobProgressInfo(
        pct: 0,
        indeterminate: false,
        label: '正在截帧 0/$total',
        detail: detail,
      );
    }
    return JobProgressInfo(
      pct: null,
      indeterminate: true,
      label: phase == 'starting' || phase.isEmpty ? '正在准备截帧…' : '正在截帧…',
      detail: detail,
    );
  }

  if (type == 'organize') {
    final scanned = _optInt(d['dirs_scanned']);
    return JobProgressInfo(
      pct: null,
      indeterminate: true,
      label: phase == 'starting'
          ? '正在准备检查…'
          : scanned != null
          ? '正在检查空文件夹（已扫 $scanned 个目录）'
          : '正在检查空文件夹…',
      detail: '',
    );
  }

  if (pct != null) {
    return JobProgressInfo(
      pct: pct,
      indeterminate: false,
      label: phase.isEmpty ? '处理中' : phase,
      detail: '',
    );
  }
  final raw = asDouble(job['progress']).clamp(0.0, 1.0);
  if (raw > 0) {
    return JobProgressInfo(
      pct: (raw * 100).round().toDouble(),
      indeterminate: false,
      label: '处理中',
      detail: '',
    );
  }
  return const JobProgressInfo(
    pct: null,
    indeterminate: true,
    label: '处理中…',
    detail: '',
  );
}

String jobSummaryLine(Map<String, dynamic> job) {
  final err = asStr(job['error']);
  if (err.isNotEmpty) return err;
  final d = asMap(job['detail']);
  if (d.isEmpty) return '';
  final status = asStr(job['status']);
  if (status == 'running' || status == 'queued') {
    final info = jobProgressInfo(job);
    return [info.label, info.detail].where((e) => e.isNotEmpty).join(' · ');
  }
  final type = asStr(job['type']);
  if (type == 'scrape') {
    final stats = _scrapeStats(d, includeZeros: true);
    if (stats.isNotEmpty) return stats;
  }
  final pairs = <(String, String)>[
    ('new', '新增'),
    ('changed', '变更'),
    ('vanished', '移除'),
    ('moved', '移动'),
    ('matched', '匹配'),
    ('unmatched', '未匹配'),
    ('probe_failed', '探测失败'),
    ('probe_risk', '探测风控'),
    ('ok', '成功'),
    ('not_found', '未找到'),
    ('skipped', '跳过'),
    ('failed', '失败'),
    ('errors', '错误'),
    ('dirs_scanned', '已扫目录'),
  ];
  final parts = <String>[];
  for (final (k, label) in pairs) {
    final n = _optInt(d[k]);
    if (n != null) parts.add('$label $n');
  }
  final empties = d['empty_folders'];
  if (empties is List) parts.add('空文件夹 ${empties.length}');
  if (parts.isNotEmpty) return parts.join(' · ');
  final phase = asStr(d['phase']);
  if (phase.isNotEmpty) return '阶段 $phase';
  final raw = jsonEncode(d);
  return raw.length > 140 ? raw.substring(0, 140) : raw;
}

/// Progress bar shared by task center, library cards and the floating dock.
class JobProgressBar extends StatelessWidget {
  const JobProgressBar({super.key, required this.job, this.height = 6});

  final Map<String, dynamic> job;
  final double height;

  @override
  Widget build(BuildContext context) {
    final info = jobProgressInfo(job);
    final status = asStr(job['status']);
    final color = status == 'failed'
        ? Colors.red.shade300
        : status == 'interrupted'
        ? Colors.amber.shade300
        : VelaColors.accent;
    return ClipRRect(
      borderRadius: BorderRadius.circular(999),
      child: LinearProgressIndicator(
        value: info.indeterminate ? null : (info.pct ?? 0) / 100,
        minHeight: height,
        backgroundColor: VelaColors.surface2,
        color: color,
      ),
    );
  }
}

/// Formats a duration in seconds for task elapsed-time labels.
String formatElapsed(int seconds) {
  final s = seconds < 0 ? 0 : seconds;
  if (s < 60) return '$s 秒';
  if (s < 3600) {
    final m = s ~/ 60;
    final r = s % 60;
    return r > 0 ? '$m 分 $r 秒' : '$m 分';
  }
  final h = s ~/ 3600;
  final m = (s % 3600) ~/ 60;
  return m > 0 ? '$h 小时 $m 分' : '$h 小时';
}

/// Elapsed runtime for an active job, or total duration once it finished.
String jobElapsedText(Map<String, dynamic> job, {DateTime? now}) {
  final started = asStr(job['started_at']);
  final created = asStr(job['created_at']);
  final startRaw = started.isNotEmpty ? started : created;
  if (startRaw.isEmpty) return '';
  final start = DateTime.tryParse(startRaw)?.toUtc();
  if (start == null) return '';
  final finishedRaw = asStr(job['finished_at']);
  DateTime? finished = finishedRaw.isEmpty
      ? null
      : DateTime.tryParse(finishedRaw)?.toUtc();
  final end = finished ?? (now ?? DateTime.now()).toUtc();
  return formatElapsed(end.difference(start).inSeconds);
}

JobProgressInfo jobProgressInfo(Map<String, dynamic> job) {
  final info = _jobProgressInfoBase(job);
  if (asStr(job['type']) != 'scan' || !isActiveJob(job)) return info;
  final phase = asStr(asMap(job['detail'])['phase']);
  final stage = _scanStageText(phase);
  return stage == null ? info : info.withStage(stage);
}
