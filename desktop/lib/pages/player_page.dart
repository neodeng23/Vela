import 'dart:async';

import 'package:flutter/material.dart';
import 'package:media_kit/media_kit.dart';
import 'package:media_kit_video/media_kit_video.dart';

import '../api.dart';
import '../player_prefs.dart';
import '../theme.dart';

/// Inline player embedded below the work intro. Media_kit (libmpv) handles
/// playback; a labelled 字幕 menu and 全屏 button are always visible.
class PlayerPanel extends StatefulWidget {
  const PlayerPanel({
    super.key,
    required this.api,
    required this.workId,
    required this.fileId,
    this.resumeSec = 0,
  });

  final ApiClient api;
  final int workId;
  final int fileId;
  final int resumeSec;

  @override
  State<PlayerPanel> createState() => _PlayerPanelState();
}

class _PlayerPanelState extends State<PlayerPanel> {
  late final Player _player;
  late final VideoController _controller;
  final _videoKey = GlobalKey<VideoState>();
  Timer? _progressTimer;
  Timer? _retryTimer;
  Timer? _shareTimer;
  StreamSubscription<Tracks>? _tracksSub;
  StreamSubscription<double>? _volumeSub;
  Tracks? _tracks;
  bool _opened = false;
  bool _disposed = false;
  bool _volumeReady = false;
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
    _volumeSub = _player.stream.volume.listen((v) {
      if (!_volumeReady) return;
      PlayerPrefs.volume = (v / 100).clamp(0.0, 1.0);
      _shareTimer?.cancel();
      _shareTimer = Timer(
        const Duration(milliseconds: 400),
        () => unawaited(PlayerPrefs.save()),
      );
    });
    unawaited(_initVolume());
    _loadPlan();
    _progressTimer = Timer.periodic(
      const Duration(seconds: 5),
      (_) => unawaited(_saveProgress()),
    );
  }

  Future<void> _initVolume() async {
    await PlayerPrefs.ensureLoaded();
    if (_disposed) return;
    await _player.setVolume(PlayerPrefs.volume * 100);
    _volumeReady = true;
  }

  @override
  void dispose() {
    _disposed = true;
    _retryTimer?.cancel();
    _progressTimer?.cancel();
    _shareTimer?.cancel();
    _tracksSub?.cancel();
    _volumeSub?.cancel();
    unawaited(_saveProgress());
    unawaited(PlayerPrefs.save());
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
    if (t.id == 'auto') return '自动';
    if (t.id == 'no') return '关闭';
    final parts = <String>[
      if (t.language != null && t.language!.isNotEmpty) t.language!,
      if (t.title != null && t.title!.isNotEmpty) t.title!,
      if (t.codec != null && t.codec!.isNotEmpty) t.codec!,
      if (t.channels != null && t.channels!.isNotEmpty) t.channels!,
    ];
    return parts.isEmpty ? '音轨 ${t.id}' : parts.join(' · ');
  }

  String _subtitleLabel(SubtitleTrack t) {
    if (t.id == 'auto') return '自动';
    if (t.id == 'no') return '关闭';
    final parts = <String>[
      if (t.language != null && t.language!.isNotEmpty) t.language!,
      if (t.title != null && t.title!.isNotEmpty) t.title!,
      if (t.codec != null && t.codec!.isNotEmpty) t.codec!,
    ];
    return parts.isEmpty ? '字幕 ${t.id}' : parts.join(' · ');
  }

  Widget _menuLabel(IconData icon, String text) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 17, color: VelaColors.muted),
          const SizedBox(width: 4),
          Text(
            text,
            style: const TextStyle(fontSize: 12, color: VelaColors.fg),
          ),
        ],
      ),
    );
  }

  Widget _subtitleMenu() {
    final list = _tracks?.subtitle ?? const <SubtitleTrack>[];
    final current = _player.state.track.subtitle.id;
    return PopupMenuButton<SubtitleTrack>(
      tooltip: '字幕',
      enabled: list.isNotEmpty,
      onSelected: (track) => unawaited(_player.setSubtitleTrack(track)),
      itemBuilder: (_) => list.isEmpty
          ? [const PopupMenuItem(enabled: false, child: Text('无字幕'))]
          : [
              for (final sub in list)
                PopupMenuItem(
                  value: sub,
                  child: Text(
                    sub.id == current
                        ? '● ${_subtitleLabel(sub)}'
                        : _subtitleLabel(sub),
                    style: const TextStyle(fontSize: 13),
                  ),
                ),
            ],
      child: _menuLabel(Icons.subtitles_outlined, '字幕'),
    );
  }

  Widget? _audioMenu() {
    final list = _tracks?.audio ?? const <AudioTrack>[];
    if (list.length <= 2) return null;
    final current = _player.state.track.audio.id;
    return PopupMenuButton<AudioTrack>(
      tooltip: '音轨',
      onSelected: (track) => unawaited(_player.setAudioTrack(track)),
      itemBuilder: (_) => [
        for (final a in list)
          PopupMenuItem(
            value: a,
            child: Text(
              a.id == current ? '● ${_audioLabel(a)}' : _audioLabel(a),
              style: const TextStyle(fontSize: 13),
            ),
          ),
      ],
      child: _menuLabel(Icons.audiotrack, '音轨'),
    );
  }

  Future<void> _toggleFullscreen() async {
    final vs = _videoKey.currentState;
    if (vs == null) return;
    try {
      await vs.toggleFullscreen();
    } catch (_) {
      // ignore platform fullscreen errors
    }
  }

  @override
  Widget build(BuildContext context) {
    final audioMenu = _audioMenu();
    return Container(
      decoration: BoxDecoration(
        color: Colors.black,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: VelaColors.line),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            height: 42,
            color: VelaColors.surface,
            padding: const EdgeInsets.symmetric(horizontal: 10),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    _status.isEmpty ? '播放器' : _status,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
                _subtitleMenu(),
                if (audioMenu != null) audioMenu,
                TextButton.icon(
                  onPressed: _toggleFullscreen,
                  style: TextButton.styleFrom(
                    foregroundColor: VelaColors.fg,
                    visualDensity: VisualDensity.compact,
                    padding: const EdgeInsets.symmetric(horizontal: 8),
                  ),
                  icon: const Icon(Icons.fullscreen, size: 19),
                  label: const Text('全屏', style: TextStyle(fontSize: 12)),
                ),
              ],
            ),
          ),
          AspectRatio(
            aspectRatio: 16 / 9,
            child: Stack(
              fit: StackFit.expand,
              children: [
                Video(
                  key: _videoKey,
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
