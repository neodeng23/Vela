import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:media_kit/media_kit.dart';
import 'package:media_kit_video/media_kit_video.dart';

import '../api.dart';
import '../models.dart';
import '../player_prefs.dart';
import '../resume.dart';
import '../theme.dart';
import '../widgets.dart';

class _SubtitleCue {
  _SubtitleCue(this.start, this.end, this.text);
  final double start;
  final double end;
  final String text;
}

/// Inline player embedded below the work intro. Media_kit (libmpv) handles
/// playback; resume prompt, server tracks (subtitle/audio) and PGS hints mirror
/// the web player.
class PlayerPanel extends StatefulWidget {
  const PlayerPanel({
    super.key,
    required this.api,
    required this.workId,
    required this.fileId,
    this.detail,
    this.files = const [],
    this.onSwitchFile,
  });

  final ApiClient api;
  final int workId;
  final int fileId;
  final WorkDetail? detail;
  final List<MediaFileRef> files;
  final ValueChanged<MediaFileRef>? onSwitchFile;

  @override
  State<PlayerPanel> createState() => _PlayerPanelState();
}

class _PlayerPanelState extends State<PlayerPanel> {
  late final Player _player;
  late final VideoController _controller;
  final _videoKey = GlobalKey<VideoState>();
  final _fsController = OverlayPortalController();
  bool _windowFullscreen = false;
  Timer? _progressTimer;
  Timer? _retryTimer;
  Timer? _shareTimer;
  Timer? _resumeTimer;
  Timer? _promptTimer;
  StreamSubscription<Tracks>? _tracksSub;
  StreamSubscription<double>? _volumeSub;
  StreamSubscription<Duration>? _positionSub;
  StreamSubscription<Duration>? _durationSub;
  Tracks? _nativeTracks;
  TracksInfo? _serverTracks;
  bool _opened = false;
  Timer? _speedTimer;
  bool _is115 = false;
  double _speedBps = 0;
  bool _disposed = false;
  bool _volumeReady = false;
  bool _tracksLoaded = false;
  bool _prefsReady = false;
  bool _resumeResolved = true;
  bool _promptShown = false;
  bool _programmaticSeek = false;
  int? _resumePromptPos;
  int _audioOrdinal = 0;
  String _subKey = 'off';
  String _planProtocol = '';
  SubtitleTrackInfo? _chunkSub;
  final Map<int, List<_SubtitleCue>> _chunkCache = {};
  final Set<int> _chunkLoading = {};
  int _chunkIdx = -1;
  String _activeCue = '';
  String _status = '正在准备播放…';
  String? _error;
  int _lastPositionSec = 0;

  @override
  void initState() {
    super.initState();
    _speedTimer = Timer.periodic(const Duration(seconds: 1), (_) {
      _pollSpeed();
    });
    _player = Player();
    _controller = VideoController(_player);
    _tracksSub = _player.stream.tracks.listen((t) {
      if (!_disposed && mounted) setState(() => _nativeTracks = t);
    });
    _volumeSub = _player.stream.volume.listen((v) {
      if (!_volumeReady || PlayerPrefs.muted) return;
      PlayerPrefs.volume = (v / 100).clamp(0.0, 1.0);
      _shareTimer?.cancel();
      _shareTimer = Timer(
        const Duration(milliseconds: 400),
        () => unawaited(PlayerPrefs.save()),
      );
    });
    _positionSub = _player.stream.position.listen((p) {
      final sec = p.inSeconds;
      if (!_resumeResolved &&
          _resumePromptPos != null &&
          !_programmaticSeek) {
        if ((sec - _lastPositionSec).abs() > 5) {
          _resolveResumePrompt(seekToSaved: false);
        }
      }
      _lastPositionSec = sec;
      _onSubtitlePosition(sec);
    });
    _durationSub = _player.stream.duration.listen((d) {
      if (d.inSeconds > 0) _maybeShowResumePrompt(d.inSeconds);
    });
    unawaited(_initPrefs());
    _loadTracks();
    _loadPlan();
    _progressTimer = Timer.periodic(
      const Duration(seconds: 5),
      (_) => unawaited(_saveProgress()),
    );
  }

  Future<void> _initPrefs() async {
    await PlayerPrefs.ensureLoaded();
    if (_disposed) return;
    _volumeReady = true;
    await _player.setVolume(
      PlayerPrefs.muted ? 0 : (PlayerPrefs.volume * 100).clamp(0, 100),
    );
    await _player.setRate(PlayerPrefs.rate);
    if (mounted) setState(() => _prefsReady = true);
    _restoreTrackPrefs();
  }

  @override
  void dispose() {
    _disposed = true;
    _speedTimer?.cancel();
    _retryTimer?.cancel();
    _progressTimer?.cancel();
    _shareTimer?.cancel();
    _resumeTimer?.cancel();
    _promptTimer?.cancel();
    _tracksSub?.cancel();
    _volumeSub?.cancel();
    _positionSub?.cancel();
    _durationSub?.cancel();
    unawaited(_saveProgress());
    unawaited(PlayerPrefs.save());
    unawaited(_player.dispose());
    super.dispose();
  }

  Future<void> _loadTracks() async {
    try {
      final t = await widget.api.tracks(widget.fileId);
      if (_disposed) return;
      setState(() {
        _serverTracks = t;
        _tracksLoaded = true;
      });
      _restoreTrackPrefs();
      _applySubtitle();
    } catch (_) {
      if (!_disposed) {
        setState(() => _tracksLoaded = true);
      }
    }
  }

  void _restoreTrackPrefs() {
    if (!_tracksLoaded || !_prefsReady) return;
    if (_prefsReady) {
      final pr = widget.detail?.progress;
      if (PlayerPrefs.rememberTracks && pr != null) {
        if (pr.audioStreamIndex != null &&
            pr.audioStreamIndex! > 0 &&
            (_serverTracks?.audio.any(
                  (a) => a.ordinal == pr.audioStreamIndex,
                ) ??
                false)) {
          _audioOrdinal = pr.audioStreamIndex!;
        }
        if (pr.subtitleStreamIndex != null) {
          final found = _selectableSubtitles
              .where((s) => s.ordinal == pr.subtitleStreamIndex)
              .toList();
          if (found.isNotEmpty) _subKey = found.first.key;
        }
      }
      if (_subKey == 'off' &&
          PlayerPrefs.defaultSubtitleLanguage != 'off' &&
          PlayerPrefs.rememberTracks) {
        final lang = PlayerPrefs.defaultSubtitleLanguage.toLowerCase();
        final found = _selectableSubtitles.where((s) {
          final l = s.language.toLowerCase();
          if (lang == 'zh') {
            return l.startsWith('zh') ||
                l == 'chi' ||
                l == 'zho' ||
                s.label.contains('中');
          }
          return l.startsWith(lang);
        }).toList();
        if (found.isNotEmpty) _subKey = found.first.key;
      }
      _applySubtitle();
    }
  }

  List<SubtitleTrackInfo> get _usableSubtitles =>
      (_serverTracks?.subtitles ?? const [])
          .where(
            (s) =>
                s.convertible &&
                s.url.isNotEmpty &&
                (!s.chunked || _planProtocol != 'range'),
          )
          .toList();

  // 内嵌图形字幕（PGS/DVD）：libmpv 原生支持位图字幕渲染，按 mpv 的 sid 直接选轨。
  List<SubtitleTrackInfo> get _burnableSubtitles =>
      (_serverTracks?.subtitles ?? const [])
          .where((s) => s.burnable && s.source == 'embedded')
          .toList();

  List<SubtitleTrackInfo> get _selectableSubtitles => [
    ..._usableSubtitles,
    ..._burnableSubtitles,
  ];

  List<SubtitleTrackInfo> get _unsupportedSubtitles =>
      (_serverTracks?.subtitles ?? const [])
          .where((s) => !s.convertible && !s.burnable)
          .toList();

  /// 找到服务端字幕轨对应的 mpv subtitle track id（mpv 的 sid 从 1 起）。
  String _mpvSubtitleSid(SubtitleTrackInfo s) {
    final native = _nativeTracks?.subtitle ?? const <SubtitleTrack>[];
    for (final t in native) {
      if (t.id == 'no' || t.id == 'auto') continue;
      if (s.title.isNotEmpty && (t.title ?? '') == s.title) return t.id;
      final codec = (t.codec ?? '').toLowerCase();
      if (s.isBitmap &&
          (codec.contains('pgs') ||
              codec.contains('dvd_sub') ||
              codec.contains('dvb_sub'))) {
        if (s.language.isNotEmpty &&
            (t.language ?? '').toLowerCase() == s.language.toLowerCase()) {
          return t.id;
        }
      }
    }
    return '${s.ordinal + 1}';
  }

  Future<void> _applySubtitle() async {
    if (_disposed) return;
    if (_subKey == 'off') {
      _clearChunkedSubtitle();
      await _player.setSubtitleTrack(SubtitleTrack.no());
      return;
    }
    final found = _selectableSubtitles.where((s) => s.key == _subKey).toList();
    if (found.isEmpty) {
      _clearChunkedSubtitle();
      await _player.setSubtitleTrack(SubtitleTrack.no());
      return;
    }
    final s = found.first;
    if (s.burnable) {
      _clearChunkedSubtitle();
      await _player.setSubtitleTrack(SubtitleTrack(_mpvSubtitleSid(s), null, null));
      return;
    }
    if (s.chunked) {
      _chunkSub = s;
      _chunkCache.clear();
      _chunkLoading.clear();
      _chunkIdx = -1;
      _activeCue = '';
      await _player.setSubtitleTrack(SubtitleTrack.no());
      _ensureChunk(_lastPositionSec ~/ 60);
      _updateActiveCue(_lastPositionSec);
      return;
    }
    _clearChunkedSubtitle();
    await _player.setSubtitleTrack(
      SubtitleTrack.uri(
        widget.api.resolveUrl(s.url),
        title: s.label,
        language: s.language,
      ),
    );
  }

  void _clearChunkedSubtitle() {
    if (_chunkSub != null || _activeCue.isNotEmpty) {
      _chunkSub = null;
      _chunkCache.clear();
      _chunkLoading.clear();
      _chunkIdx = -1;
      _activeCue = '';
      if (mounted) setState(() {});
    }
  }

  void _onSubtitlePosition(int sec) {
    final sub = _chunkSub;
    if (sub == null) return;
    final idx = sec ~/ 60;
    if (idx != _chunkIdx) {
      _chunkIdx = idx;
      _ensureChunk(idx);
    }
    if (sec - idx * 60 >= 35) _ensureChunk(idx + 1);
    _updateActiveCue(sec);
  }

  void _ensureChunk(int idx) {
    final sub = _chunkSub;
    if (_disposed || sub == null || idx < 0) return;
    if (_chunkCache.containsKey(idx) || _chunkLoading.contains(idx)) return;
    _chunkLoading.add(idx);
    unawaited(_fetchChunk(sub, idx));
  }

  Future<void> _fetchChunk(SubtitleTrackInfo sub, int idx) async {
    try {
      final res = await widget.api.get(
        sub.url,
        query: {'start': '${idx * 60}'},
      );
      if (_disposed || _chunkSub?.key != sub.key) return;
      final cues = asMapList(asMap(res)['cues'])
          .map(
            (j) => _SubtitleCue(
              asDouble(j['start']),
              asDouble(j['end']),
              _cleanCueText(asStr(j['text'])),
            ),
          )
          .toList();
      _chunkCache[idx] = cues;
      _updateActiveCue(_lastPositionSec);
    } catch (_) {
      // Subtitle chunk extraction is best-effort; playback continues.
    } finally {
      _chunkLoading.remove(idx);
    }
  }

  String _cleanCueText(String raw) {
    return raw
        .replaceAll(RegExp(r'<br\s*/?>', caseSensitive: false), '\n')
        .replaceAll(RegExp(r'<[^>]*>'), '')
        .replaceAll('&amp;', '&')
        .replaceAll('&lt;', '<')
        .replaceAll('&gt;', '>')
        .replaceAll('&nbsp;', ' ')
        .trim();
  }

  void _updateActiveCue(int sec) {
    if (_disposed || _chunkSub == null) return;
    final t = sec.toDouble();
    final texts = <String>[];
    for (final idx in [sec ~/ 60, (sec ~/ 60) + 1]) {
      final cues = _chunkCache[idx];
      if (cues == null) continue;
      for (final c in cues) {
        if (t >= c.start && t < c.end && c.text.isNotEmpty) {
          if (!texts.contains(c.text)) texts.add(c.text);
        }
      }
    }
    final text = texts.join('\n');
    if (text != _activeCue && mounted) {
      setState(() => _activeCue = text);
    }
  }

  Future<void> _selectSubtitle(String key) async {
    setState(() => _subKey = key);
    await _applySubtitle();
    _saveTrackPrefs();
  }

  Future<void> _selectAudio(int ordinal) async {
    if (ordinal == _audioOrdinal) return;
    setState(() => _audioOrdinal = ordinal);
    _saveTrackPrefs();
    // 原生码流下用 mpv 自己的音轨切换（mpv 的 aid 从 1 起，服务端 ordinal 从 0 起）。
    final native = _nativeTracks?.audio ?? const <AudioTrack>[];
    AudioTrack? match;
    for (final t in native) {
      if (t.id == 'no' || t.id == 'auto') continue;
      if (t.id == '${ordinal + 1}' || t.id == '$ordinal') {
        match = t;
        break;
      }
    }
    if (match != null) {
      await _player.setAudioTrack(match);
      return;
    }
    // 找不到对应原生轨时退回重新取播放方案（服务端转码路径）。
    final pos = _player.state.position;
    _resumeResolved = true;
    await _loadPlan(resumeAt: pos, preserveResume: true);
  }

  void _saveTrackPrefs() {
    if (!PlayerPrefs.rememberTracks) return;
    final subs = _serverTracks?.subtitles ?? const <SubtitleTrackInfo>[];
    final sub = subs.where((s) => s.key == _subKey).firstOrNull;
    unawaited(
      widget.api
          .saveTrackPrefs(
            widget.workId,
            audioOrdinal: _audioOrdinal,
            subtitleOrdinal: sub?.ordinal ?? -1,
          )
          .catchError((_) {}),
    );
  }

  Future<void> _loadPlan({
    Duration? resumeAt,
    bool preserveResume = false,
  }) async {
    if (_disposed) return;
    setState(() {
      _error = null;
      _status = '正在向服务器获取播放方案…';
    });
    try {
      // 桌面客户端自带 mpv：直接要原始码流（native=1），不做服务端转码/降质，
      // 音轨切换也交给 mpv 原生轨道，不再走服务端 HLS 转码。
      final plan = await widget.api.plan(widget.fileId, native: true);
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
      _planProtocol = plan.protocol;
      setState(() {
        _status = plan.reason.isEmpty
            ? 'level ${plan.level} · ${plan.protocol}'
            : plan.reason;
      });
      final wasOpened = _opened;
      _opened = true;
      await _player.open(Media(url), play: true);
      if (resumeAt != null && resumeAt.inSeconds > 2) {
        _programmaticSeek = true;
        await _player.seek(resumeAt);
        _programmaticSeek = false;
      }
      if (preserveResume) {
        _resumeResolved = true;
        if (mounted) setState(() => _resumePromptPos = null);
      } else if (!wasOpened) {
        _maybeShowResumePrompt(0);
      }
      if (_subKey != 'off') unawaited(_applySubtitle());
      if (mounted) setState(() {});
    } catch (e) {
      if (!_disposed) {
        setState(() {
          _error = friendlyError(e);
          _status = '';
        });
      }
    }
  }

  void _maybeShowResumePrompt(int durationSec) {
    if (_promptShown || _disposed) return;
    final pr = widget.detail?.progress;
    if (pr == null || pr.finished) return;
    final dur = pr.durationSec > 0 ? pr.durationSec : durationSec;
    final pos = resolvePlaybackResumePosition(pr.positionSec, dur);
    if (pos == null) return;
    _promptShown = true;
    _resumeResolved = false;
    _resumeTimer?.cancel();
    _resumeTimer = Timer(const Duration(milliseconds: 600), () {
      if (!mounted || _disposed) return;
      setState(() => _resumePromptPos = pos);
      _promptTimer?.cancel();
      _promptTimer = Timer(
        const Duration(milliseconds: resumePromptTimeoutMs),
        () => _resolveResumePrompt(seekToSaved: false),
      );
    });
  }

  Future<void> _resolveResumePrompt({required bool seekToSaved}) async {
    if (_resumeResolved && _resumePromptPos == null) return;
    _promptTimer?.cancel();
    _resumeResolved = true;
    final pos = _resumePromptPos;
    if (mounted) setState(() => _resumePromptPos = null);
    if (seekToSaved && pos != null) {
      _programmaticSeek = true;
      await _player.seek(Duration(seconds: pos));
      _lastPositionSec = pos;
      await _player.play();
      _programmaticSeek = false;
    }
  }

  Future<void> _saveProgress() async {
    if (!_opened || !_resumeResolved) return;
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
    final usable = _selectableSubtitles;
    final unsupported = _unsupportedSubtitles;
    final enabled = usable.isNotEmpty || unsupported.isNotEmpty;
    return PopupMenuButton<String>(
      tooltip: '字幕',
      enabled: enabled,
      onSelected: (key) {
        if (key.startsWith('__disabled')) return;
        _selectSubtitle(key);
      },
      itemBuilder: (_) => [
        if (usable.isNotEmpty)
          PopupMenuItem(
            value: 'off',
            child: Text(
              _subKey == 'off' ? '● 关闭' : '关闭',
              style: const TextStyle(fontSize: 13),
            ),
          ),
        for (final s in usable)
          PopupMenuItem(
            value: s.key,
            child: Text(
              _subKey == s.key
                  ? '● ${s.label}${s.burnable ? '（图形字幕）' : ''}'
                  : '${s.label}${s.burnable ? '（图形字幕）' : ''}',
              style: const TextStyle(fontSize: 13),
            ),
          ),
        if (usable.isEmpty && unsupported.isEmpty)
          const PopupMenuItem(
            enabled: false,
            child: Text('无字幕', style: TextStyle(fontSize: 13)),
          ),
        for (final s in unsupported)
          PopupMenuItem(
            enabled: false,
            value: '__disabled_${s.key}',
            child: Text(
              '${s.label}（${s.isBitmap ? '图形字幕' : s.chunked ? '分块字幕' : '字幕格式'}不支持）',
              style: const TextStyle(fontSize: 12, color: VelaColors.dim),
            ),
          ),
      ],
      child: _menuLabel(Icons.subtitles_outlined, '字幕'),
    );
  }

  Widget? _audioMenu() {
    final list = _serverTracks?.audio ?? const <AudioTrackInfo>[];
    final native = _nativeTracks?.audio ?? const <AudioTrack>[];
    if (list.length <= 1 && native.length <= 2) return null;
    return PopupMenuButton<String>(
      tooltip: '音轨',
      onSelected: (v) {
        if (v == 'auto') return;
        _selectAudio(int.tryParse(v) ?? 0);
      },
      itemBuilder: (_) {
        if (list.isNotEmpty) {
          return [
            for (final a in list)
              PopupMenuItem(
                value: '${a.ordinal}',
                child: Text(
                  a.ordinal == _audioOrdinal ? '● ${a.label}' : a.label,
                  style: const TextStyle(fontSize: 13),
                ),
              ),
          ];
        }
        return [
          for (final a in native)
            PopupMenuItem(
              value: a.id,
              child: Text(
                a.id == _player.state.track.audio.id
                    ? '● ${_nativeAudioLabel(a)}'
                    : _nativeAudioLabel(a),
                style: const TextStyle(fontSize: 13),
              ),
            ),
        ];
      },
      child: _menuLabel(Icons.audiotrack, '音轨'),
    );
  }

  String _nativeAudioLabel(AudioTrack t) {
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

  Future<void> _toggleFullscreen() async {
    final vs = _videoKey.currentState;
    if (vs == null) return;
    try {
      await vs.toggleFullscreen();
    } catch (_) {
      // ignore platform fullscreen errors
    }
  }

  /// Toggles the in-app window fullscreen (player fills the app window).
  void _toggleWindowFullscreen() {
    if (_windowFullscreen) {
      _fsController.hide();
      setState(() => _windowFullscreen = false);
    } else {
      _fsController.show();
      setState(() => _windowFullscreen = true);
    }
  }

  Color _parseColor(String value) {
    final v = value.trim();
    if (v == 'transparent') return Colors.transparent;
    if (v.startsWith('rgba')) {
      final parts = v.replaceAll('rgba(', '').replaceAll(')', '').split(',');
      if (parts.length == 4) {
        final r = int.tryParse(parts[0].trim()) ?? 0;
        final g = int.tryParse(parts[1].trim()) ?? 0;
        final b = int.tryParse(parts[2].trim()) ?? 0;
        final a = double.tryParse(parts[3].trim()) ?? 0.65;
        return Color.fromRGBO(r, g, b, a);
      }
    }
    if (v.startsWith('#') && v.length == 7) {
      final n = int.tryParse(v.substring(1), radix: 16);
      if (n != null) return Color(0xFF000000 | n);
    }
    return Colors.white;
  }

  TextStyle _subtitleStyle() => TextStyle(
    fontSize: PlayerPrefs.subtitleSize.toDouble(),
    color: _parseColor(PlayerPrefs.subtitleColor),
    backgroundColor: _parseColor(PlayerPrefs.subtitleBackground),
    height: 1.35,
  );

  /// Video + our overlays (chunk subtitles, resume prompt, error/loading).
  /// Built twice while the window-fullscreen overlay is open: the inline
  /// player stays mounted underneath (same controller, like media_kit's own
  /// fullscreen route does), the overlay one is what the user sees.
  int get _discIndex =>
      widget.files.indexWhere((f) => f.id == widget.fileId);

  Widget _discButton({
    required IconData icon,
    required String label,
    required bool enabled,
    required VoidCallback onTap,
  }) {
    return Tooltip(
      message: label,
      child: IconButton(
        onPressed: enabled ? onTap : null,
        icon: Icon(icon, size: 26),
        color: Colors.white,
        disabledColor: Colors.white24,
        style: IconButton.styleFrom(
          backgroundColor: Colors.black.withValues(alpha: 0.45),
        ),
      ),
    );
  }

  Widget _videoStack({Key? videoKey}) {
    return Stack(
      fit: StackFit.expand,
      children: [
        Video(
          key: videoKey,
          controller: _controller,
          fit: BoxFit.contain,
          fill: Colors.black,
          subtitleViewConfiguration: SubtitleViewConfiguration(
            style: _subtitleStyle(),
          ),
        ),
        if (widget.files.length > 1 && widget.onSwitchFile != null)
          Positioned.fill(
            child: Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Padding(
                  padding: const EdgeInsets.only(left: 8),
                  child: _discButton(
                    icon: Icons.skip_previous,
                    label: '上一碟',
                    enabled: _discIndex > 0,
                    onTap: () {
                      final next = widget.files[_discIndex - 1];
                      widget.onSwitchFile?.call(next);
                    },
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.only(right: 8),
                  child: _discButton(
                    icon: Icons.skip_next,
                    label: '下一碟',
                    enabled:
                        _discIndex >= 0 &&
                        _discIndex < widget.files.length - 1,
                    onTap: () {
                      final next = widget.files[_discIndex + 1];
                      widget.onSwitchFile?.call(next);
                    },
                  ),
                ),
              ],
            ),
          ),
        if (_chunkSub != null && _activeCue.isNotEmpty)
          Positioned(
            left: 24,
            right: 24,
            bottom: 28,
            child: IgnorePointer(
              child: Center(
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 8,
                    vertical: 2,
                  ),
                  decoration: BoxDecoration(
                    color: _parseColor(PlayerPrefs.subtitleBackground),
                    borderRadius: BorderRadius.circular(3),
                  ),
                  child: Text(
                    _activeCue,
                    textAlign: TextAlign.center,
                    style: TextStyle(
                      fontSize: PlayerPrefs.subtitleSize.toDouble(),
                      color: _parseColor(PlayerPrefs.subtitleColor),
                      height: 1.35,
                    ),
                  ),
                ),
              ),
            ),
          ),
        if (_resumePromptPos != null)
          Positioned(
            left: 12,
            bottom: 64,
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              decoration: BoxDecoration(
                color: Colors.black.withValues(alpha: 0.85),
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: Colors.white12),
              ),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const Icon(Icons.history, size: 16, color: Colors.white70),
                  const SizedBox(width: 6),
                  Text(
                    '上次看到 ${formatDuration(_resumePromptPos!)}',
                    style: const TextStyle(fontSize: 12, color: Colors.white),
                  ),
                  const SizedBox(width: 8),
                  FilledButton(
                    onPressed: () => _resolveResumePrompt(seekToSaved: true),
                    style: FilledButton.styleFrom(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 12,
                        vertical: 6,
                      ),
                      minimumSize: const Size(0, 30),
                      visualDensity: VisualDensity.compact,
                    ),
                    child: const Text('继续播放', style: TextStyle(fontSize: 12)),
                  ),
                  const SizedBox(width: 6),
                  OutlinedButton(
                    onPressed: () => _resolveResumePrompt(seekToSaved: false),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: Colors.white70,
                      side: const BorderSide(color: Colors.white24),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 12,
                        vertical: 6,
                      ),
                      minimumSize: const Size(0, 30),
                      visualDensity: VisualDensity.compact,
                    ),
                    child: const Text('从头播放', style: TextStyle(fontSize: 12)),
                  ),
                ],
              ),
            ),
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
                    style: const TextStyle(color: VelaColors.fg, fontSize: 13),
                  ),
                ),
                const SizedBox(height: 16),
                FilledButton(onPressed: _loadPlan, child: const Text('重试')),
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
                  style: const TextStyle(color: VelaColors.muted, fontSize: 13),
                ),
              ],
            ),
          ),
      ],
    );
  }

  Future<void> _pollSpeed() async {
    if (!mounted || _disposed) return;
    try {
      final st = await widget.api.streamStats(widget.fileId);
      if (!mounted || _disposed) return;
      if (st.is115 != _is115 ||
          (st.bytesPerSec - _speedBps).abs() > 1024) {
        setState(() {
          _is115 = st.is115;
          _speedBps = st.bytesPerSec;
        });
      }
    } catch (_) {
      // ignore stats failures
    }
  }

  String get _speedLabel {
    if (_speedBps >= 1024 * 1024) {
      return '${(_speedBps / (1024 * 1024)).toStringAsFixed(2)} MB/s';
    }
    return '${(_speedBps / 1024).round()} KB/s';
  }

  Widget _buildPanel(BuildContext context) {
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
                if (_is115) ...[
                  Tooltip(
                    message: '115 实时读取速度',
                    child: Padding(
                      padding: const EdgeInsets.only(right: 8),
                      child: Text(
                        '115 ${_speedLabel}',
                        style: const TextStyle(
                          fontSize: 11,
                          color: VelaColors.muted,
                          fontFeatures: [FontFeature.tabularFigures()],
                        ),
                      ),
                    ),
                  ),
                ],
                _subtitleMenu(),
                if (audioMenu != null) audioMenu,
                Tooltip(
                  message: '窗口全屏（铺满程序窗口，不切显示器全屏）',
                  child: TextButton.icon(
                    onPressed: _toggleWindowFullscreen,
                    style: TextButton.styleFrom(
                      foregroundColor: VelaColors.fg,
                      visualDensity: VisualDensity.compact,
                      padding: const EdgeInsets.symmetric(horizontal: 8),
                    ),
                    icon: const Icon(Icons.open_in_full, size: 17),
                    label: const Text('窗口全屏', style: TextStyle(fontSize: 12)),
                  ),
                ),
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
          AspectRatio(aspectRatio: 16 / 9, child: _videoStack(videoKey: _videoKey)),
        ],
      ),
    );
  }

  /// 程序框内全屏: the player covers the whole app window (top bar + sidebar
  /// included) without touching the OS window state. Esc or the corner button
  /// exits. Mirrors the web player's 网页全屏 mode.
  Widget _buildWindowFullscreen(BuildContext context) {
    return Positioned.fill(
      child: Material(
        color: Colors.black,
        child: Focus(
          autofocus: true,
          onKeyEvent: (node, event) {
            if (event is KeyDownEvent &&
                event.logicalKey == LogicalKeyboardKey.escape) {
              _toggleWindowFullscreen();
              return KeyEventResult.handled;
            }
            return KeyEventResult.ignored;
          },
          child: Stack(
            fit: StackFit.expand,
            children: [
              _videoStack(),
              Positioned(
                top: 12,
                right: 12,
                child: Material(
                  color: Colors.black.withValues(alpha: 0.6),
                  borderRadius: BorderRadius.circular(999),
                  child: InkWell(
                    borderRadius: BorderRadius.circular(999),
                    onTap: _toggleWindowFullscreen,
                    child: const Padding(
                      padding: EdgeInsets.symmetric(
                        horizontal: 12,
                        vertical: 8,
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Icon(
                            Icons.close_fullscreen,
                            size: 18,
                            color: Colors.white,
                          ),
                          SizedBox(width: 6),
                          Text(
                            '退出窗口全屏 (Esc)',
                            style: TextStyle(fontSize: 12, color: Colors.white),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return OverlayPortal(
      controller: _fsController,
      overlayLocation: OverlayChildLocation.rootOverlay,
      overlayChildBuilder: _buildWindowFullscreen,
      child: _buildPanel(context),
    );
  }
}
