import 'dart:async';

import 'package:flutter/material.dart';
import 'package:media_kit/media_kit.dart';
import 'package:media_kit_video/media_kit_video.dart';

import '../api.dart';
import '../theme.dart';
import '../widgets.dart';

/// Player backed by media_kit (libmpv): uses the server's plan endpoint
/// (range / remux / HLS), resumes from saved progress and saves it every 5s.
class PlayerPage extends StatefulWidget {
  const PlayerPage({
    super.key,
    required this.api,
    required this.workId,
    required this.fileId,
    required this.title,
    this.resumeSec = 0,
  });

  final ApiClient api;
  final int workId;
  final int fileId;
  final String title;
  final int resumeSec;

  @override
  State<PlayerPage> createState() => _PlayerPageState();
}

class _PlayerPageState extends State<PlayerPage> {
  late final Player _player;
  late final VideoController _controller;
  Timer? _progressTimer;
  Timer? _retryTimer;
  StreamSubscription<Tracks>? _tracksSub;
  Tracks? _tracks;
  bool _opened = false;
  bool _disposed = false;
  String _status = '正在准备播放…';
  String? _error;

  @override
  void initState() {
    super.initState();
    _player = Player();
    _controller = VideoController(_player);
    _tracksSub = _player.stream.tracks.listen((t) {
      if (!_disposed && mounted) setState(() => _tracks = t);
    });
    _loadPlan();
    _progressTimer = Timer.periodic(
      const Duration(seconds: 5),
      (_) => unawaited(_saveProgress()),
    );
  }

  @override
  void dispose() {
    _disposed = true;
    _retryTimer?.cancel();
    _progressTimer?.cancel();
    _tracksSub?.cancel();
    unawaited(_saveProgress());
    unawaited(_player.dispose());
    super.dispose();
  }

  Future<void> _loadPlan() async {
    if (_disposed) return;
    setState(() {
      _error = null;
      _status = '正在向服务器获取播放方案…';
    });
    try {
      final plan = await widget.api.plan(
        widget.fileId,
        decode: 'hevc,hevc10,h264,vp9,av1',
      );
      if (_disposed) return;
      if (plan.processing) {
        setState(() => _status = '正在转封装，稍候…');
        _retryTimer?.cancel();
        _retryTimer = Timer(const Duration(seconds: 1), _loadPlan);
        return;
      }
      if (plan.src.isEmpty) {
        throw ApiException(0, '服务端没有返回播放地址');
      }
      final url = widget.api.resolveUrl(plan.src);
      setState(() {
        _status = plan.reason.isEmpty
            ? 'level ${plan.level} · ${plan.protocol}'
            : plan.reason;
      });
      if (!_opened) {
        _opened = true;
        await _player.open(Media(url), play: true);
        if (widget.resumeSec > 5) {
          await _player.seek(Duration(seconds: widget.resumeSec));
        }
      } else {
        await _player.open(Media(url), play: true);
      }
    } catch (e) {
      if (!_disposed) {
        setState(() {
          _error = friendlyError(e);
          _status = '';
        });
      }
    }
  }

  Future<void> _saveProgress() async {
    if (!_opened) return;
    final pos = _player.state.position.inSeconds;
    final dur = _player.state.duration.inSeconds;
    if (pos <= 0) return;
    final finished = dur > 0 && pos >= dur - 10;
    try {
      await widget.api.saveProgress(
        widget.workId,
        mediaFileId: widget.fileId,
        positionSec: pos,
        durationSec: dur > 0 ? dur : 0,
        finished: finished,
      );
    } catch (_) {
      // Progress saving is best-effort; playback must keep going.
    }
  }

  String _audioLabel(AudioTrack t) {
    if (t.id == 'auto') return '音轨：自动';
    if (t.id == 'no') return '音轨：关闭';
    final parts = <String>[
      if (t.language != null && t.language!.isNotEmpty) t.language!,
      if (t.title != null && t.title!.isNotEmpty) t.title!,
      if (t.codec != null && t.codec!.isNotEmpty) t.codec!,
      if (t.channels != null && t.channels!.isNotEmpty) t.channels!,
    ];
    return parts.isEmpty ? '音轨 ${t.id}' : parts.join(' · ');
  }

  String _subtitleLabel(SubtitleTrack t) {
    if (t.id == 'auto') return '字幕：自动';
    if (t.id == 'no') return '字幕：关闭';
    final parts = <String>[
      if (t.language != null && t.language!.isNotEmpty) t.language!,
      if (t.title != null && t.title!.isNotEmpty) t.title!,
      if (t.codec != null && t.codec!.isNotEmpty) t.codec!,
    ];
    return parts.isEmpty ? '字幕 ${t.id}' : parts.join(' · ');
  }

  Widget? _buildTrackMenus() {
    final t = _tracks;
    if (t == null) return null;
    final hasAudio = t.audio.length > 2;
    final hasSubs = t.subtitle.length > 2;
    if (!hasAudio && !hasSubs) return null;
    final currentAudio = _player.state.track.audio.id;
    final currentSub = _player.state.track.subtitle.id;
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (hasAudio)
          PopupMenuButton<AudioTrack>(
            tooltip: '音轨',
            onSelected: (track) => unawaited(_player.setAudioTrack(track)),
            itemBuilder: (_) => [
              for (final a in t.audio)
                PopupMenuItem(
                  value: a,
                  child: Text(
                    a.id == currentAudio
                        ? '● ${_audioLabel(a)}'
                        : _audioLabel(a),
                    style: const TextStyle(fontSize: 13),
                  ),
                ),
            ],
            child: const Padding(
              padding: EdgeInsets.symmetric(horizontal: 8, vertical: 6),
              child: Icon(Icons.audiotrack, size: 18, color: VelaColors.muted),
            ),
          ),
        if (hasSubs)
          PopupMenuButton<SubtitleTrack>(
            tooltip: '字幕',
            onSelected: (track) => unawaited(_player.setSubtitleTrack(track)),
            itemBuilder: (_) => [
              for (final sub in t.subtitle)
                PopupMenuItem(
                  value: sub,
                  child: Text(
                    sub.id == currentSub
                        ? '● ${_subtitleLabel(sub)}'
                        : _subtitleLabel(sub),
                    style: const TextStyle(fontSize: 13),
                  ),
                ),
            ],
            child: const Padding(
              padding: EdgeInsets.symmetric(horizontal: 8, vertical: 6),
              child: Icon(
                Icons.subtitles_outlined,
                size: 18,
                color: VelaColors.muted,
              ),
            ),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: Colors.black,
      body: Column(
        children: [
          VelaHeader(
            title: widget.title,
            subtitle: _status.isEmpty ? null : _status,
            leading: const VelaBackButton(),
            trailing: _buildTrackMenus(),
          ),
          Expanded(
            child: Stack(
              fit: StackFit.expand,
              children: [
                Video(
                  controller: _controller,
                  fit: BoxFit.contain,
                  fill: Colors.black,
                ),
                if (_error != null)
                  Container(
                    color: Colors.black.withValues(alpha: 0.85),
                    alignment: Alignment.center,
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const Icon(
                          Icons.error_outline,
                          size: 40,
                          color: VelaColors.muted,
                        ),
                        const SizedBox(height: 12),
                        Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 40),
                          child: Text(
                            _error!,
                            textAlign: TextAlign.center,
                            style: const TextStyle(
                              color: VelaColors.fg,
                              fontSize: 13,
                            ),
                          ),
                        ),
                        const SizedBox(height: 16),
                        FilledButton(
                          onPressed: _loadPlan,
                          child: const Text('重试'),
                        ),
                      ],
                    ),
                  )
                else if (!_opened)
                  Container(
                    color: Colors.black.withValues(alpha: 0.6),
                    alignment: Alignment.center,
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const CircularProgressIndicator(),
                        const SizedBox(height: 14),
                        Text(
                          _status,
                          style: const TextStyle(
                            color: VelaColors.muted,
                            fontSize: 13,
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
