import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../models.dart';
import '../../theme.dart';
import '../../widgets.dart';

/// 播放器「属性」弹窗的数据：标题 + 一整段可复制的纯文本报告。
class MediaInfoReport {
  const MediaInfoReport({required this.title, required this.text});

  final String title;
  final String text;
}

String _fmtClock(double seconds) {
  final total = seconds.round();
  final h = total ~/ 3600;
  final m = (total % 3600) ~/ 60;
  final s = total % 60;
  String two(int v) => v.toString().padLeft(2, '0');
  return h > 0 ? '$h:${two(m)}:${two(s)}' : '${two(m)}:${two(s)}';
}

String _grouped(int n) {
  final s = n.toString();
  final b = StringBuffer();
  for (var i = 0; i < s.length; i++) {
    if (i > 0 && (s.length - i) % 3 == 0) b.write(',');
    b.write(s[i]);
  }
  return b.toString();
}

String _fmtBitrate(double bps) {
  if (bps <= 0) return '';
  if (bps >= 1e6) return '${(bps / 1e6).toStringAsFixed(2)} Mb/s';
  if (bps >= 1e3) return '${(bps / 1e3).toStringAsFixed(1)} kb/s';
  return '${bps.toStringAsFixed(0)} b/s';
}

String _fmtValue(Object? v) {
  if (v == null) return '';
  if (v is String) return v.trim();
  if (v is num || v is bool) return '$v';
  return jsonEncode(v);
}

const _propLabels = <String, String>{
  'file-format': '容器格式',
  'demuxer': '解复用器',
  'container-fps': '容器帧率',
  'video-codec': '当前视频编码',
  'audio-codec': '当前音频编码',
  'video-bitrate': '当前视频码率',
  'audio-bitrate': '当前音频码率',
  'hwdec-current': '硬件解码',
  'media-title': '媒体标题',
  'mpv-version': 'mpv 版本',
  'ffmpeg-version': 'FFmpeg 版本',
};

/// 把播放器能拿到的媒体信息拼成一份纯文本报告（「属性」弹窗内容）。
///
/// [tracks] / [videoParams] / [audioParams] 是 mpv `track-list` /
/// `video-params` / `audio-params` 解码后的 JSON；[props] 是零散属性
/// （file-format、hwdec-current、mpv-version …）；[rawProps] 是
/// `property-list` 抓到的全部 mpv 属性（name → value）。拿不到的自然缺省。
String buildMediaInfoText({
  MediaFileRef? file,
  required Duration duration,
  required List<Map<String, dynamic>> tracks,
  required Map<String, dynamic> videoParams,
  required Map<String, dynamic> audioParams,
  required Map<String, String> props,
  required Map<String, String> rawProps,
}) {
  final b = StringBuffer();

  b.writeln('【文件】');
  if (file != null) {
    b.writeln('文件名：${file.fileName}');
    if (file.relativePath.isNotEmpty) b.writeln('路径：${file.relativePath}');
    if (file.libraryName.isNotEmpty) b.writeln('媒体库：${file.libraryName}');
    if (file.fileKind.isNotEmpty) b.writeln('文件类型：${file.fileKind}');
    if (file.sizeBytes > 0) {
      b.writeln(
        '大小：${formatBytes(file.sizeBytes)}（${_grouped(file.sizeBytes)} 字节）',
      );
    }
  }
  final sec = duration.inMilliseconds / 1000;
  if (sec > 0) b.writeln('时长：${_fmtClock(sec)}（${sec.toStringAsFixed(2)} 秒）');
  if (file != null && file.sizeBytes > 0 && sec > 0) {
    b.writeln('平均码率：${_fmtBitrate(file.sizeBytes * 8 / sec)}');
  }

  // 零散属性（容器 / 解码器 / 版本）。
  final shown = <String>{};
  if (props.isNotEmpty) {
    b.writeln();
    b.writeln('【容器与解码】');
    for (final e in props.entries) {
      shown.add(e.key);
      final label = _propLabels[e.key] ?? e.key;
      b.writeln('$label：${e.value}');
    }
  }

  void writeTracks(String heading, String type) {
    final list = tracks.where((t) => t['type'] == type).toList();
    b.writeln();
    b.writeln('【$heading】${list.isEmpty ? '无' : '共 ${list.length} 条'}');
    for (var i = 0; i < list.length; i++) {
      final t = list[i];
      b.writeln('— 第 ${i + 1} 条（id ${t['id'] ?? '?'}）');
      for (final e in t.entries) {
        final v = _fmtValue(e.value);
        if (v.isEmpty) continue;
        b.writeln('  ${e.key}：$v');
      }
    }
  }

  writeTracks('视频轨', 'video');
  writeTracks('音频轨', 'audio');
  writeTracks('字幕轨', 'sub');

  void writeParams(String heading, Map<String, dynamic> params) {
    if (params.isEmpty) return;
    b.writeln();
    b.writeln('【$heading】');
    for (final e in params.entries) {
      final v = _fmtValue(e.value);
      if (v.isEmpty) continue;
      b.writeln('${e.key}：$v');
    }
  }

  writeParams('当前画面参数（video-params）', videoParams);
  writeParams('当前音频参数（audio-params）', audioParams);

  if (rawProps.isNotEmpty) {
    b.writeln();
    b.writeln('【mpv 全部属性（${rawProps.length} 项）】');
    for (final e in rawProps.entries) {
      b.writeln('${e.key} = ${e.value}');
    }
  } else if (shown.isEmpty && tracks.isEmpty) {
    b.writeln();
    b.writeln('（当前没有拿到播放器属性：视频可能还没开始播放或走的是网页/远程播放）');
  }

  return b.toString().trimRight();
}

/// 「属性」弹窗：展示 [report]，整段文字可选可复制，另有「复制全部」。
class MediaInfoDialog extends StatelessWidget {
  const MediaInfoDialog({super.key, required this.report});

  final MediaInfoReport report;

  Future<void> _copyAll(BuildContext context) async {
    await Clipboard.setData(ClipboardData(text: report.text));
    if (context.mounted) showSnack(context, '已复制全部属性');
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: Text(
        report.title,
        style: const TextStyle(fontSize: 16),
        overflow: TextOverflow.ellipsis,
      ),
      content: SizedBox(
        width: 680,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxHeight: 520),
          child: SingleChildScrollView(
            primary: false,
            child: Text(
              report.text,
              style: const TextStyle(
                fontSize: 12.5,
                height: 1.55,
                color: VelaColors.fg,
              ),
            ),
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => _copyAll(context),
          child: const Text('复制全部'),
        ),
        FilledButton(
          onPressed: () => Navigator.of(context).pop(),
          child: const Text('关闭'),
        ),
      ],
    );
  }
}
