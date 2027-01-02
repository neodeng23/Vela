import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:media_kit/media_kit.dart';
import 'package:media_kit_video/media_kit_video.dart';
import 'package:path/path.dart' as p;
import '../platform_shell.dart';
import 'player/episode_picker.dart';
import 'player/media_info.dart';
import 'player/player_touch_layer.dart';

import '../api.dart';
import '../app_shutdown.dart';
import '../models.dart';
import '../playback_activity.dart';
import '../player_prefs.dart';
import '../resume.dart';
import '../route_observer.dart';
import '../shell_navigation.dart';
import '../theme.dart';
import '../track_selection.dart';
import '../widgets.dart';

/// Inline player embedded below the work intro. Media_kit (libmpv) handles
/// playback; resume prompt, server tracks (subtitle/audio) and PGS hints mirror
/// the web player.
/// 播放器底部控件区高度（进度条行 48 + 按钮行 40 + 下边距 4，另加进度条上方
/// 「一点点」20）：单击落在这条带里不切换播放/暂停，留给操作进度条和控制按钮。
const double kPlayerControlsDeadZone = 112;

/// 单击播放画面坐标 [localY]（画面高度 [height]）是否应该切换播放/暂停。
bool isPlayerToggleZone(double localY, double height) =>
    localY < height - kPlayerControlsDeadZone;

/// 桌面全局快捷键（[FocusManager.addEarlyKeyEventHandler]）是否该接管这次
/// 按键。全屏层自己处理、焦点本来就在播放器子树、还没开播、播放器页面被盖
/// 住、或焦点在输入框里打字时都不接管。
bool shouldTakeGlobalPlayerKey({
  required bool fullscreen,
  required bool windowFullscreen,
  required bool focusInPlayer,
  required bool opened,
  required bool foreground,
  required bool typing,
}) =>
    !fullscreen &&
    !windowFullscreen &&
    !focusInPlayer &&
    opened &&
    foreground &&
    !typing;

/// 这一路播放是否走「分轨兼容」：手动选择（[override]）优先，否则看播放体检
/// 的结论（`bad` → 分轨）。
bool shouldUseSplitAudio(String playCheck, {bool? override}) =>
    override ?? playCheck == 'bad';

/// 播放器全屏状态的跨面板记忆：切集 / 切碟会重建 [PlayerPanel]（key 换成新文件），
/// 把它传给新旧面板，新面板建出来就能接着全屏，而不是退回普通页面。
class PlayerFullscreenMemory {
  /// OS 全屏（Windows 全屏窗口 / Android 横屏沉浸）。
  bool os = false;

  /// 窗口全屏（桌面：播放器铺满程序窗口）。
  bool window = false;

  /// 面板销毁时若为 true：不退出全屏，交给下一个面板接手；读完清零。
  bool handoff = false;

  void clear() {
    os = false;
    window = false;
    handoff = false;
  }
}

class PlayerPanel extends StatefulWidget {
  const PlayerPanel({
    super.key,
    required this.api,
    required this.workId,
    required this.fileId,
    this.detail,
    this.files = const [],
    this.onSwitchFile,
    this.onEnded,
    this.episodeNav = false,
    this.onPrevEpisode,
    this.onNextEpisode,
    this.episodePicker,
    required this.trackSelection,
    this.fullscreenMemory,
  });

  final ApiClient api;
  final int workId;
  final int fileId;
  final WorkDetail? detail;
  final List<MediaFileRef> files;
  final ValueChanged<MediaFileRef>? onSwitchFile;

  /// Fired once when the current media reaches its end (auto-next hook).
  final VoidCallback? onEnded;

  /// 剧集播放时显示上一集/下一集按钮（null 表示到头，按钮置灰）。
  final bool episodeNav;
  final VoidCallback? onPrevEpisode;
  final VoidCallback? onNextEpisode;

  /// 选集面板：剧集的季/集数据；面板里的多碟片直接用 [files]。
  final EpisodePickerData? episodePicker;

  /// 详情卡片与播放器共用的音轨/字幕选择状态。
  final TrackSelection trackSelection;

  /// 切集 / 切碟时保持全屏用的跨面板记忆（可空）。
  final PlayerFullscreenMemory? fullscreenMemory;

  @override
  State<PlayerPanel> createState() => _PlayerPanelState();
}

class _PlayerPanelState extends State<PlayerPanel> with RouteAware {
  late final Player _player;
  late final VideoController _controller;
  final _fsController = OverlayPortalController();
  final _winFsController = OverlayPortalController();
  final _focusNode = FocusNode(debugLabel: 'vela-player');
  bool _fullscreen = false;
  bool _windowFullscreen = false;
  Timer? _progressTimer;
  Timer? _retryTimer;
  Timer? _upstreamRetryTimer;
  bool _upstreamDialogShowing = false;
  BuildContext? _upstreamDialogCtx;
  bool _planLoading = false;
  Timer? _shareTimer;
  Timer? _resumeTimer;
  Timer? _promptTimer;
  Timer? _controlsTimer;
  StreamSubscription<Tracks>? _tracksSub;
  StreamSubscription<double>? _volumeSub;
  StreamSubscription<Duration>? _positionSub;
  StreamSubscription<Duration>? _durationSub;
  StreamSubscription<bool>? _playingSub;
  StreamSubscription<bool>? _bufferingSub;
  StreamSubscription<bool>? _completedSub;
  bool _endedNotified = false;
  Tracks? _nativeTracks;
  bool _opened = false;
  Timer? _speedTimer;
  bool _is115 = false;
  double _speedBps = 0;
  bool _disposed = false;
  bool _volumeReady = false;
  Future<void>? _mpvSettingsDone;
  bool _resumeResolved = true;
  bool _promptShown = false;
  bool _programmaticSeek = false;
  int? _resumePromptPos;
  bool _menuOpen = false;
  String? _appliedExternalSubUrl;
  String _status = '正在准备播放…';
  String? _error;
  int _lastPositionSec = 0;
  bool _playing = false;
  bool _buffering = false;
  Duration _position = Duration.zero;
  Duration _duration = Duration.zero;
  double _volume = 100;
  double _lastVolume = 100;
  double _rate = 1.0;
  bool _showControls = true;
  bool _epPickerOpen = false;
  bool _seekDragging = false;
  double _seekValue = 0;

  // 分轨兼容播放（音视频数据在文件里严重错位的片）：主文件 aid=no 只解视频，
  // 同一个 URL 再当外挂音轨交给 mpv（= `--audio-file`）→ 两个解复用器各读各的。
  bool _splitAudio = false;
  bool? _splitOverride; // null=按播放体检结论自动；true/false=用户手动指定
  String? _splitUrl; // 分轨模式下要当外挂音轨再加载一次的 URL
  bool _splitAttaching = false;
  bool _showSplitHint = false;
  Timer? _splitHintTimer;

  @override
  void initState() {
    super.initState();
    PlaybackActivity.register();
    AppShutdown.registerProgressFlusher(_progressFlusher);
    _speedTimer = Timer.periodic(const Duration(seconds: 1), (_) {
      _pollSpeed();
    });
    // libass: subtitles (text + PGS/DVD bitmaps) are rendered by mpv itself.
    // media_kit defaults to libass:false, which sets sub-visibility=no and
    // renders text via a Flutter overlay — bitmap subtitles then never show.
    // 128MB demuxer cache (~40s at 4K) smooths cloud/Wi-Fi jitter.
    _player = Player(
      configuration: const PlayerConfiguration(
        libass: true,
        bufferSize: 128 * 1024 * 1024,
        // 安卓的 libmpv 没有 fontconfig，libass 找不到系统字体：不喂字体资产的话
        // 文本字幕（ASS/SRT）什么都画不出来。media_kit 会把这份资产拷到应用
        // 目录并设 sub-fonts-dir + sub-font（PGS 位图字幕不需要字体）。
        libassAndroidFont: 'assets/fonts/NotoSansSC-Regular.otf',
        libassAndroidFontName: 'Noto Sans SC',
      ),
    );
    _controller = VideoController(_player);
    // mpv 选项必须在第一次 open 之前设好（顺序有确定性）：media_kit 初始化时强制
    // cache-on-disk=yes，后设会晚一步 —— 打开时 demux 已按磁盘缓存建 cache，
    // 建失败就报 "mkv: Failed to create file cache."。
    _mpvSettingsDone = _applyMpvSettings();
    _tracksSub = _player.stream.tracks.listen((t) {
      if (!_disposed && mounted) {
        setState(() => _nativeTracks = t);
        unawaited(_applyTracksToPlayer());
        unawaited(_maybeAttachSplitAudio());
      }
    });
    widget.trackSelection.addListener(_onTrackSelectionChanged);
    // 切集 / 切碟接手：上一个面板是全屏（OS 或窗口）的话，新面板建出来直接回全屏。
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (_disposed || !mounted) return;
      final mem = widget.fullscreenMemory;
      if (mem == null) return;
      mem.handoff = false; // 已经被这个面板接住
      if (mem.os && !_fullscreen) {
        unawaited(_toggleFullscreen());
      } else if (mem.window && !_windowFullscreen) {
        _toggleWindowFullscreen();
      }
    });
    _playingSub = _player.stream.playing.listen((v) {
      if (!mounted || _disposed) return;
      setState(() => _playing = v);
      _bumpControls();
    });
    _bufferingSub = _player.stream.buffering.listen((v) {
      if (mounted && !_disposed) setState(() => _buffering = v);
    });
    _completedSub = _player.stream.completed.listen((done) {
      if (!mounted || _disposed) return;
      if (!done) {
        _endedNotified = false;
        return;
      }
      if (_endedNotified) return;
      _endedNotified = true;
      // Flush the finished flag before switching episodes (dispose also saves).
      unawaited(_saveProgress(force: true));
      widget.onEnded?.call();
    });
    _volumeSub = _player.stream.volume.listen((v) {
      if (!mounted || _disposed) return;
      if (v != _volume) setState(() => _volume = v);
      if (!_volumeReady) return;
      PlayerPrefs.muted = v <= 0;
      if (v > 0) {
        _lastVolume = v;
        PlayerPrefs.volume = (v / 100).clamp(0.0, 1.0);
      }
      _shareTimer?.cancel();
      _shareTimer = Timer(
        const Duration(milliseconds: 400),
        () => unawaited(PlayerPrefs.save()),
      );
    });
    _positionSub = _player.stream.position.listen((p) {
      final sec = p.inSeconds;
      if (!_resumeResolved && _resumePromptPos != null && !_programmaticSeek) {
        if ((sec - _lastPositionSec).abs() > 5) {
          _resolveResumePrompt(seekToSaved: false);
        }
      }
      _lastPositionSec = sec;
      if (p.inSeconds != _position.inSeconds && mounted) {
        setState(() => _position = p);
      }
    });
    _durationSub = _player.stream.duration.listen((d) {
      if (d.inSeconds > 0) _maybeShowResumePrompt(d.inSeconds);
      if (d != _duration && mounted) setState(() => _duration = d);
    });
    unawaited(_initPrefs());
    // 桌面：没进全屏 / 窗口全屏时也要能用方向键等快捷键 —— 焦点常在页面别处
    // （文字选区、页面按钮），只靠下面的 Focus 节点会漏。挂 FocusManager 的
    // early handler，等价 web 的 window keydown；只在「这个播放器是当前前台
    // 播放器」时生效，输入框 / 全屏层 / 后台页都放行。
    if (!isAndroidShell) {
      FocusManager.instance.addEarlyKeyEventHandler(_onGlobalKeyEvent);
    }
    _loadPlan();
    _progressTimer = Timer.periodic(
      const Duration(seconds: 5),
      (_) => unawaited(_saveProgress()),
    );
  }

  Future<void> _initPrefs() async {
    await PlayerPrefs.ensureLoaded();
    if (_disposed) return;
    final initialVolume = PlayerPrefs.muted
        ? 0.0
        : (PlayerPrefs.volume * 100).clamp(0.0, 100.0);
    // 先把音量/倍速设好再开放 prefs 写入，避免启动期的初始事件被当成用户改动。
    await _player.setVolume(initialVolume);
    await _player.setRate(PlayerPrefs.rate);
    _volumeReady = true;
    if (mounted) {
      setState(() {
        _rate = PlayerPrefs.rate;
        _volume = initialVolume;
        _lastVolume = initialVolume > 0 ? initialVolume : 100.0;
      });
    }
  }

  /// mpv options media_kit leaves at defaults that matter for streaming
  /// playback through Vela's 115 relay:
  /// - cache-on-disk=yes (media_kit default) writes the demuxer cache to disk;
  ///   keep the 128MB cache in memory instead;
  /// - network-timeout=5 aborts the HTTP stream on a 5s CDN stall; allow 20s;
  /// - subtitle appearance prefs map onto mpv's libass style (subtitles are now
  ///   rendered by mpv, not Flutter).
  Future<void> _applyMpvSettings() async {
    final platform = _player.platform;
    if (platform is! NativePlayer) return;
    try {
      await platform.setProperty('cache-on-disk', 'no');
      await platform.setProperty('network-timeout', '20');
      await platform.setProperty(
        'sub-font-size',
        (PlayerPrefs.subtitleSize * 1.2).round().toString(),
      );
      await platform.setProperty(
        'sub-color',
        _mpvColor(PlayerPrefs.subtitleColor),
      );
      await platform.setProperty(
        'sub-back-color',
        _mpvColor(PlayerPrefs.subtitleBackground),
      );
      await platform.setProperty(
        'sub-border-style',
        PlayerPrefs.subtitleBackground == 'transparent'
            ? 'outline-and-shadow'
            : 'opaque-box',
      );
    } catch (_) {
      // mpv option names differ across libmpv builds; styling is best-effort.
    }
  }

  String _mpvColor(String value) {
    final v = value.trim();
    if (v == 'transparent') return '#00000000';
    if (v.startsWith('#') && v.length == 7) return v;
    if (v.startsWith('rgba')) {
      final parts = v.replaceAll('rgba(', '').replaceAll(')', '').split(',');
      if (parts.length == 4) {
        final r = int.tryParse(parts[0].trim()) ?? 0;
        final g = int.tryParse(parts[1].trim()) ?? 0;
        final b = int.tryParse(parts[2].trim()) ?? 0;
        final a = (((double.tryParse(parts[3].trim()) ?? 1.0) * 255).round())
            .clamp(0, 255);
        String hex(int n) => n.toRadixString(16).padLeft(2, '0');
        return '#${hex(a)}${hex(r)}${hex(g)}${hex(b)}';
      }
    }
    return '#FFFFFF';
  }

  PageRoute<dynamic>? _hostRoute;
  RouteObserver<PageRoute<dynamic>>? _hostObserver;
  bool _tabVisible = true;
  late final Future<void> Function() _progressFlusher = () =>
      _saveProgress(force: true);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final modal = ModalRoute.of(context);
    final route = modal is PageRoute<dynamic> ? modal : null;
    final obs = pageRouteObserverOf(context);
    if (!identical(route, _hostRoute) || !identical(obs, _hostObserver)) {
      final oldRoute = _hostRoute;
      final oldObs = _hostObserver;
      if (oldObs != null && oldRoute != null) oldObs.unsubscribe(this);
      _hostRoute = route;
      _hostObserver = obs;
      if (obs != null && route != null) obs.subscribe(this, route);
    }
    final tabVisible = TabVisibilityScope.isVisibleOf(context);
    if (_tabVisible && !tabVisible) {
      _suspendPlayback();
    }
    _tabVisible = tabVisible;
  }

  // 切 tab 或 push 新页把播放器盖住/隐藏时：暂停并收起挂在根 Overlay 上的
  // 窗口全屏黑层（否则新 tab 会被旧播放器的黑层整片盖住）。转封装轮询继续跑，
  // 完成后 _isPlaybackForeground 为 false 会以 play:false 静默加载、不抢焦点。
  void _suspendPlayback() {
    unawaited(_player.pause());
    if (_windowFullscreen) {
      _winFsController.hide();
      if (mounted) setState(() => _windowFullscreen = false);
    }
  }

  bool get _isPlaybackForeground =>
      !_disposed && mounted && _tabVisible && (_hostRoute?.isCurrent ?? true);

  // 从详情页跳到演员/标签等新页面时，当前页被盖住：立即暂停，别在底下继续出声。
  @override
  void didPushNext() {
    if (_disposed) return;
    _suspendPlayback();
  }

  @override
  void dispose() {
    PlaybackActivity.unregister();
    AppShutdown.unregisterProgressFlusher(_progressFlusher);
    _disposed = true;
    FocusManager.instance.removeEarlyKeyEventHandler(_onGlobalKeyEvent);
    widget.trackSelection.removeListener(_onTrackSelectionChanged);
    final obs = _hostObserver;
    final route = _hostRoute;
    if (obs != null && route != null) obs.unsubscribe(this);
    _hostObserver = null;
    _hostRoute = null;
    _speedTimer?.cancel();
    _retryTimer?.cancel();
    _upstreamRetryTimer?.cancel();
    _progressTimer?.cancel();
    _shareTimer?.cancel();
    _resumeTimer?.cancel();
    _promptTimer?.cancel();
    _controlsTimer?.cancel();
    _splitHintTimer?.cancel();
    _playingSub?.cancel();
    _bufferingSub?.cancel();
    _completedSub?.cancel();
    _focusNode.dispose();
    // 切集 / 切碟时调用方会把 fullscreenMemory.handoff 置 true：全屏状态留给下一个
    // 面板接手，这里不能退全屏（否则切集就掉出全屏）。
    final fsMem = widget.fullscreenMemory;
    final keepFullscreen = fsMem != null && fsMem.handoff;
    if (fsMem != null) {
      fsMem.handoff = false;
      if (!keepFullscreen) fsMem.clear();
    }
    // Only undo OS fullscreen if we actually entered it: on Windows an
    // unconditional setFullScreen(false) re-applies GWL_STYLE / DWM margins
    // / SetWindowPos even when the window was never fullscreen, which can
    // flicker the borderless chrome of any page hosting this player.
    if (_fullscreen && !keepFullscreen) unawaited(resetShellFullScreen());
    _tracksSub?.cancel();
    _volumeSub?.cancel();
    _positionSub?.cancel();
    _durationSub?.cancel();
    unawaited(_saveProgress());
    unawaited(PlayerPrefs.save());
    unawaited(_player.dispose());
    super.dispose();
  }

  void _onTrackSelectionChanged() {
    if (_disposed || !mounted) return;
    setState(() {});
    unawaited(_applyTracksToPlayer());
  }

  /// 把当前选择套到 mpv 原生轨道上。
  ///
  /// 服务端 ordinal 是「按类型、按流顺序」的 0-based 编号；mpv 的 track id 是
  /// 另一套编号（可能带视频轨偏移，也可能每类各自从 1 开始），不能按 id 猜。
  /// 原生轨道列表里 `auto`/`no` 之后的部分与文件内同类轨道的顺序一致：音轨按
  /// 第 ordinal 条取；内嵌字幕按第 ordinal 条取（外挂字幕由 mpv 追加在末尾，
  /// 不影响内嵌序号）。外挂字幕仍由服务端转 WebVTT 后以 URI 交给 mpv。
  Future<void> _applyTracksToPlayer() async {
    if (_disposed || !_opened) return;
    final selection = widget.trackSelection;
    if (selection.tracks == null) return;
    try {
      await _applyAudioSelection(selection);
      if (_disposed || !_opened) return;
      await _applySubtitleSelection(selection);
    } catch (_) {
      // mpv 轨道切换失败时保持当前轨道，避免未处理的异步异常。
    }
  }

  Future<void> _applyAudioSelection(TrackSelection selection) async {
    // 分轨兼容播放中：音轨固定为外挂音轨，别让轨道变化把内部音轨顶回来。
    if (_splitAudio) return;
    final native = (_nativeTracks?.audio ?? const <AudioTrack>[])
        .where((t) => t.id != 'auto' && t.id != 'no')
        .toList();
    final ordinal = selection.audioOrdinal;
    if (ordinal < 0 || ordinal >= native.length) return;
    final target = native[ordinal];
    if (_player.state.track.audio.id == target.id) return;
    await _player.setAudioTrack(target);
  }

  Future<void> _applySubtitleSelection(TrackSelection selection) async {
    final s = selection.selectedSubtitle;
    if (s == null) {
      _appliedExternalSubUrl = null;
      if (_player.state.track.subtitle.id != 'no') {
        await _player.setSubtitleTrack(SubtitleTrack.no());
      }
      return;
    }
    if (s.source == 'embedded') {
      _appliedExternalSubUrl = null;
      final native = (_nativeTracks?.subtitle ?? const <SubtitleTrack>[])
          .where((t) => t.id != 'auto' && t.id != 'no')
          .toList();
      if (s.ordinal < 0 || s.ordinal >= native.length) return;
      final target = native[s.ordinal];
      final current = _player.state.track.subtitle;
      if (!current.uri && current.id == target.id) return;
      await _player.setSubtitleTrack(target);
      return;
    }
    final url = widget.api.resolveUrl(s.url);
    if (_appliedExternalSubUrl == url) return;
    _appliedExternalSubUrl = url;
    try {
      await _player.setSubtitleTrack(
        SubtitleTrack.uri(url, title: s.label, language: s.language),
      );
    } catch (_) {
      _appliedExternalSubUrl = null;
      rethrow;
    }
  }

  Future<void> _loadPlan({
    Duration? resumeAt,
    bool preserveResume = false,
  }) async {
    if (_disposed || _planLoading) return;
    _planLoading = true;
    try {
      await _loadPlanOnce(resumeAt: resumeAt, preserveResume: preserveResume);
    } finally {
      _planLoading = false;
    }
  }

  Future<void> _loadPlanOnce({
    Duration? resumeAt,
    bool preserveResume = false,
  }) async {
    if (_disposed) return;
    setState(() {
      _error = null;
      _status = _upstreamRetryTimer != null
          ? '115 服务暂时异常，稍后自动重试…'
          : '正在向服务器获取播放方案…';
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
      setState(() {
        _status = plan.reason.isEmpty
            ? 'level ${plan.level} · ${plan.protocol}'
            : plan.reason;
      });
      final wasOpened = _opened;
      _opened = true;
      await (_mpvSettingsDone ?? Future<void>.value());
      if (_disposed) return;
      _nativeTracks = null;
      _appliedExternalSubUrl = null;
      // 若用户在 plan 请求/转封装等待期间切走了 tab 或 push 了新页，不要
      // 在隐藏 tab 里自动开播出声，也不要把焦点抢回隐藏页面。
      final playNow = _isPlaybackForeground;
      // 播放体检判过 bad 的文件自动走分轨兼容；用户手动切换（_splitOverride）优先。
      final split = shouldUseSplitAudio(
        plan.playCheck,
        override: _splitOverride,
      );
      _splitAudio = split;
      // mpv 会跨文件保留 aid：每次打开前显式声明目标音轨（normal=auto）。
      await _player.setAudioTrack(split ? AudioTrack.no() : AudioTrack.auto());
      if (_disposed) return;
      _splitUrl = split ? url : null;
      await _player.open(Media(url), play: playNow);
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
      await _applyTracksToPlayer();
      if (playNow) {
        _focusNode.requestFocus();
        _bumpControls();
      }
      if (mounted) setState(() {});
      _clearUpstreamUnavailable();
    } catch (e) {
      if (_disposed) return;
      if (isUpstreamUnavailableError(e)) {
        _handleUpstreamUnavailable();
        return;
      }
      setState(() {
        _error = friendlyError(e);
        _status = '';
      });
    }
  }

  /// 文件载入（轨道列表出来）后，把同一个 URL 再当外挂音轨挂给 mpv：
  /// media_kit 的 `AudioTrack.uri` → mpv `audio-add`，等于 `--audio-file`，
  /// mpv 因而为音频再开一路解复用器，音频/视频各自顺序读，不再跨 GB 来回跳。
  Future<void> _maybeAttachSplitAudio() async {
    final url = _splitUrl;
    if (_disposed || !_splitAudio || url == null) return;
    final internal = (_nativeTracks?.audio ?? const <AudioTrack>[]).where(
      (t) => t.id != 'auto' && t.id != 'no',
    );
    // 文件还没载入完（轨道列表还没出来）→ 等下一次 tracks 事件再来。
    if (internal.isEmpty) return;
    // 外挂音轨已经挂上并选中了。
    if (_player.state.track.audio.uri) return;
    if (_splitAttaching) return;
    _splitAttaching = true;
    try {
      await _player.setAudioTrack(AudioTrack.uri(url, title: '分轨音轨'));
      if (!_disposed && _splitAudio) _showSplitHintForAWhile();
    } catch (_) {
      // 外挂音轨挂不上 → 退回普通播放（内部音轨）。
      _splitAudio = false;
      try {
        await _player.setAudioTrack(AudioTrack.auto());
      } catch (_) {}
    } finally {
      _splitAttaching = false;
    }
  }

  /// 分轨兼容提示条：显示 8 秒自动消失，也可以点 × 立刻关掉。
  void _showSplitHintForAWhile() {
    _splitHintTimer?.cancel();
    if (mounted) setState(() => _showSplitHint = true);
    _splitHintTimer = Timer(const Duration(seconds: 8), _dismissSplitHint);
  }

  void _dismissSplitHint() {
    _splitHintTimer?.cancel();
    if (mounted && _showSplitHint) setState(() => _showSplitHint = false);
  }

  /// 控制条「分轨」按钮：手动在 分轨 / 普通 之间切换（未体检过的文件也能用）。
  Future<void> _toggleSplitAudio() async {
    _splitOverride = !_splitAudio;
    await _reloadKeepingPosition();
  }

  /// 提示条里的「普通播放」：切回普通播放（内部音轨）。
  Future<void> _switchToNormalAudio() async {
    _dismissSplitHint();
    _splitOverride = false;
    await _reloadKeepingPosition();
  }

  /// 重新要一次播放方案并接着当前进度播（不弹续播提示）。
  Future<void> _reloadKeepingPosition() async {
    final pos = _position;
    await _loadPlan(
      resumeAt: pos > const Duration(seconds: 2) ? pos : null,
      preserveResume: true,
    );
  }

  /// 115 服务暂时异常（/plan 返回 503 + code=115_unavailable）：弹窗提示一次，
  /// 后台每 5 秒自动重试 _loadPlan；115 恢复后清掉弹窗照常开播。
  void _handleUpstreamUnavailable() {
    if (_disposed) return;
    setState(() {
      _error = null;
      _status = '115 服务暂时异常，稍后自动重试…';
    });
    _upstreamRetryTimer ??= Timer.periodic(
      const Duration(seconds: 5),
      (_) => _loadPlan(),
    );
    _showUpstreamDialog();
  }

  void _showUpstreamDialog() {
    if (_upstreamDialogShowing || _disposed || !mounted) return;
    _upstreamDialogShowing = true;
    showAppDialog<void>(
      context: context,
      builder: (dialogContext) {
        _upstreamDialogCtx = dialogContext;
        return AlertDialog(
          backgroundColor: VelaColors.surface,
          title: const Text('115 服务暂时异常', style: TextStyle(fontSize: 16)),
          content: const SizedBox(
            width: 380,
            child: Text(
              '115 暂时无法提供播放链接，稍后会自动重试。',
              style: TextStyle(fontSize: 13, color: VelaColors.muted),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: const Text('知道了'),
            ),
          ],
        );
      },
    ).whenComplete(() {
      _upstreamDialogShowing = false;
      _upstreamDialogCtx = null;
    });
  }

  void _clearUpstreamUnavailable() {
    _upstreamRetryTimer?.cancel();
    _upstreamRetryTimer = null;
    final ctx = _upstreamDialogCtx;
    if (ctx != null && ctx.mounted) Navigator.of(ctx).pop();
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

  Future<void> _saveProgress({bool force = false}) async {
    // 后台不可见 tab 里的定时进度保存由 AppShutdown 的 flusher 在关机时兜底，
    // 不在隐藏页每 5s 反复 POST 同一个暂停位置；关机落盘（force）照常执行。
    if (!force && !_tabVisible) return;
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

  Widget _menuLabel(IconData icon, String text, {bool active = false}) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(
            icon,
            size: 17,
            color: active ? VelaColors.accent : Colors.white70,
          ),
          const SizedBox(width: 4),
          Text(text, style: const TextStyle(fontSize: 12, color: Colors.white)),
        ],
      ),
    );
  }

  Widget _subtitleMenu() {
    final selection = widget.trackSelection;
    final enabled =
        selection.selectableSubtitles.isNotEmpty ||
        selection.unsupportedSubtitles.isNotEmpty;
    return _menuButton<String>(
      tooltip: '字幕',
      enabled: enabled,
      onSelected: (key) {
        if (key.startsWith('__disabled')) return;
        unawaited(selection.selectSubtitle(key));
      },
      itemBuilder: (_) => buildSubtitleMenuItems(selection),
      child: _menuLabel(Icons.subtitles_outlined, '字幕'),
    );
  }

  Widget? _audioMenu() {
    if (_splitAudio) return null;
    final selection = widget.trackSelection;
    if (selection.audioTracks.length <= 1) return null;
    return _menuButton<String>(
      tooltip: '音轨',
      onSelected: (v) => unawaited(selection.selectAudio(int.tryParse(v) ?? 0)),
      itemBuilder: (_) => buildAudioMenuItems(selection),
      child: _menuLabel(Icons.audiotrack, '音轨'),
    );
  }

  /// A control-bar menu button. Desktop: a PopupMenuButton anchored to the
  /// button (pushed to the root navigator so it sits above the fullscreen
  /// overlay). Android touch: the same button opens a modal bottom sheet
  /// listing the same items — easier to hit on a tablet, and it never
  /// fights the fullscreen overlay for z-order. Both keep the control bar
  /// visible while open (see _onMenuOpened/_onMenuClosed).
  Widget _menuButton<T>({
    required String tooltip,
    required PopupMenuItemSelected<T> onSelected,
    required List<PopupMenuEntry<T>> Function(BuildContext) itemBuilder,
    required Widget child,
    bool enabled = true,
  }) {
    if (!isAndroidShell) {
      return PopupMenuButton<T>(
        tooltip: tooltip,
        enabled: enabled,
        // 窗口全屏层挂在根 Overlay 上；菜单必须压到根 Navigator 才能显示在它上面。
        useRootNavigator: true,
        onOpened: _onMenuOpened,
        onCanceled: _onMenuClosed,
        onSelected: (v) {
          _onMenuClosed();
          onSelected(v);
        },
        itemBuilder: itemBuilder,
        child: child,
      );
    }
    return Opacity(
      opacity: enabled ? 1 : 0.35,
      child: InkWell(
        onTap: enabled
            ? () async {
                _onMenuOpened();
                final items = itemBuilder(context);
                final rootNav = Navigator.of(context, rootNavigator: true);
                final T? picked = await showModalBottomSheet<T>(
                  context: context,
                  useRootNavigator: true,
                  backgroundColor: VelaColors.surface,
                  shape: const RoundedRectangleBorder(
                    borderRadius: BorderRadius.vertical(
                      top: Radius.circular(12),
                    ),
                  ),
                  builder: (ctx) => SafeArea(
                    child: ListView(
                      shrinkWrap: true,
                      padding: const EdgeInsets.only(bottom: 8),
                      children: [
                        Padding(
                          padding: const EdgeInsets.fromLTRB(16, 14, 16, 6),
                          child: Text(
                            tooltip,
                            style: const TextStyle(
                              fontSize: 12,
                              color: VelaColors.muted,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        for (final it in items)
                          if (it is PopupMenuItem<T>)
                            ListTile(
                              enabled: it.enabled,
                              title: it.child,
                              onTap: () => rootNav.pop(it.value),
                            ),
                      ],
                    ),
                  ),
                );
                _onMenuClosed();
                if (picked != null) onSelected(picked);
              }
            : null,
        child: child,
      ),
    );
  }

  // ---- 桌面播放器原生控制条（替代 media_kit 默认控件） ----

  void _onMenuOpened() {
    _menuOpen = true;
    _controlsTimer?.cancel();
  }

  void _onMenuClosed() {
    _menuOpen = false;
    _bumpControls();
  }

  void _bumpControls() {
    _controlsTimer?.cancel();
    if (!mounted) return;
    if (!_showControls) setState(() => _showControls = true);
    // 菜单展开期间保持控制条可见：按钮一旦被卸载，PopupMenuButton 会丢弃选中项。
    if (_playing && !_seekDragging && !_menuOpen && !_epPickerOpen) {
      _controlsTimer = Timer(const Duration(milliseconds: 2600), () {
        if (mounted &&
            !_seekDragging &&
            _playing &&
            !_menuOpen &&
            !_epPickerOpen) {
          setState(() => _showControls = false);
        }
      });
    }
  }

  /// 电视剧/多碟片场景才显示「选集」：有集可列，或不止一个媒体文件。
  bool get _hasEpisodePicker {
    final p = widget.episodePicker;
    final hasEpisodes =
        p != null && p.seasons.any((s) => s.episodes.any((e) => e.id > 0));
    final hasDiscs = widget.files.length > 1 && widget.onSwitchFile != null;
    return hasEpisodes || hasDiscs;
  }

  void _toggleEpisodePicker() {
    setState(() => _epPickerOpen = !_epPickerOpen);
    _bumpControls();
  }

  Future<void> _toggleFullscreen() async {
    final entering = !_fullscreen;
    if (entering) {
      // 窗口全屏 → 显示器全屏：先收起窗口全屏层，再进 OS 全屏
      if (_windowFullscreen) {
        _winFsController.hide();
        setState(() => _windowFullscreen = false);
      }
      _fsController.show();
    } else {
      _fsController.hide();
    }
    setState(() => _fullscreen = entering);
    final mem = widget.fullscreenMemory;
    if (mem != null) {
      mem.os = entering;
      if (entering) mem.window = false;
    }
    try {
      await setShellFullScreen(entering);
    } catch (_) {
      // ignore platform fullscreen errors
    }
    _focusNode.requestFocus();
    _bumpControls();
  }

  /// 窗口全屏（网页全屏的桌面版）：播放器铺满程序窗口（盖住应用全部 UI），
  /// 不动 OS 窗口状态。Esc / W / 按钮退出。
  void _toggleWindowFullscreen() {
    final entering = !_windowFullscreen;
    if (entering) {
      _winFsController.show();
    } else {
      _winFsController.hide();
    }
    setState(() => _windowFullscreen = entering);
    widget.fullscreenMemory?.window = entering;
    _focusNode.requestFocus();
    _bumpControls();
  }

  Future<void> _togglePlay() async {
    await _player.playOrPause();
    _bumpControls();
  }

  Future<void> _seekTo(double seconds) async {
    final max = _duration.inMilliseconds > 0
        ? _duration.inMilliseconds / 1000.0
        : 0.0;
    var target = seconds < 0 ? 0.0 : seconds;
    if (max > 0 && target > max) target = max;
    if (!_resumeResolved && _resumePromptPos != null) {
      await _resolveResumePrompt(seekToSaved: false);
    }
    _programmaticSeek = true;
    await _player.seek(Duration(milliseconds: (target * 1000).round()));
    _programmaticSeek = false;
    _lastPositionSec = target.round();
    if (mounted) {
      setState(
        () => _position = Duration(milliseconds: (target * 1000).round()),
      );
    }
  }

  Future<void> _skipBy(int seconds) =>
      _seekTo(_position.inMilliseconds / 1000.0 + seconds);

  Future<void> _setVolume(double value) async {
    final v = value.clamp(0.0, 100.0).toDouble();
    if (v > 0) _lastVolume = v;
    await _player.setVolume(v);
    if (mounted) setState(() => _volume = v);
  }

  Future<void> _toggleMute() => _volume > 0
      ? _setVolume(0)
      : _setVolume(_lastVolume > 0 ? _lastVolume : 100);

  Future<void> _setRate(double rate) async {
    PlayerPrefs.rate = rate;
    if (mounted) setState(() => _rate = rate);
    await _player.setRate(rate);
    unawaited(PlayerPrefs.save());
  }

  void _onPointerSignal(PointerSignalEvent event) {
    if (event is PointerScrollEvent) {
      final delta = event.scrollDelta.dy > 0 ? -5.0 : 5.0;
      unawaited(_setVolume(_volume + delta));
      _bumpControls();
    }
  }

  KeyEventResult _onKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    final key = event.logicalKey;
    final shift = HardwareKeyboard.instance.isShiftPressed;
    if (key == LogicalKeyboardKey.space || key == LogicalKeyboardKey.keyK) {
      unawaited(_togglePlay());
    } else if (key == LogicalKeyboardKey.arrowLeft ||
        key == LogicalKeyboardKey.keyJ) {
      unawaited(_skipBy(shift ? -30 : -10));
    } else if (key == LogicalKeyboardKey.arrowRight ||
        key == LogicalKeyboardKey.keyL) {
      unawaited(_skipBy(shift ? 30 : 10));
    } else if (key == LogicalKeyboardKey.arrowUp) {
      unawaited(_setVolume(_volume + 5));
    } else if (key == LogicalKeyboardKey.arrowDown) {
      unawaited(_setVolume(_volume - 5));
    } else if (key == LogicalKeyboardKey.keyM) {
      unawaited(_toggleMute());
    } else if (key == LogicalKeyboardKey.keyF) {
      unawaited(_toggleFullscreen());
    } else if (key == LogicalKeyboardKey.keyW && !_fullscreen) {
      _toggleWindowFullscreen();
    } else if (key == LogicalKeyboardKey.escape && _fullscreen) {
      unawaited(_toggleFullscreen());
    } else if (key == LogicalKeyboardKey.escape && _windowFullscreen) {
      _toggleWindowFullscreen();
    } else {
      return KeyEventResult.ignored;
    }
    _bumpControls();
    return KeyEventResult.handled;
  }

  /// 桌面全局快捷键入口（等价 web 的 window keydown）：播放器在前台页面里、
  /// 且没进全屏/窗口全屏时，即使焦点不在播放器上（点过页面文字、页面按钮）
  /// 方向键也照常快进/音量。以下情况放行不抢键：全屏层自己的 Focus 在处理、
  /// 焦点本来就在播放器子树里、还没开播、页面被盖住、正在输入框里打字。
  KeyEventResult _onGlobalKeyEvent(KeyEvent event) {
    if (_disposed || !mounted) return KeyEventResult.ignored;
    if (!shouldTakeGlobalPlayerKey(
      fullscreen: _fullscreen,
      windowFullscreen: _windowFullscreen,
      focusInPlayer: _focusNode.hasFocus,
      opened: _opened,
      foreground: _isPlaybackForeground,
      typing: _isTypingInTextField,
    )) {
      return KeyEventResult.ignored;
    }
    return _onKeyEvent(_focusNode, event);
  }

  bool get _isTypingInTextField {
    final ctx = FocusManager.instance.primaryFocus?.context;
    if (ctx == null) return false;
    return ctx.widget is EditableText ||
        ctx.findAncestorWidgetOfExactType<EditableText>() != null;
  }

  double get _sliderMax =>
      _duration.inMilliseconds > 0 ? _duration.inMilliseconds / 1000.0 : 1.0;

  double get _sliderValue {
    final v = _seekDragging ? _seekValue : _position.inMilliseconds / 1000.0;
    return v.clamp(0.0, _sliderMax).toDouble();
  }

  Widget _controlButton(
    IconData icon,
    String tooltip,
    VoidCallback onTap, {
    double size = 22,
    Color color = Colors.white,
    bool enabled = true,
  }) {
    // Touch targets: 44dp on Android (Material's 48 would make the bar
    // too tall for a tablet held in portrait); desktop stays compact.
    final min = isAndroidShell ? 44.0 : 34.0;
    return IconButton(
      tooltip: tooltip,
      onPressed: enabled ? onTap : null,
      icon: Icon(
        icon,
        size: isAndroidShell ? size + 2 : size,
        color: enabled ? color : Colors.white24,
      ),
      padding: EdgeInsets.zero,
      constraints: BoxConstraints(minWidth: min, minHeight: min),
      visualDensity: VisualDensity.compact,
    );
  }

  SliderThemeData _sliderTheme() => const SliderThemeData(
    trackHeight: 3,
    thumbShape: RoundSliderThumbShape(enabledThumbRadius: 6),
    overlayShape: RoundSliderOverlayShape(overlayRadius: 12),
    activeTrackColor: VelaColors.accent,
    inactiveTrackColor: Colors.white24,
    thumbColor: Colors.white,
    overlayColor: Colors.white24,
  );

  String _rateLabel(double r) =>
      '${r == r.roundToDouble() ? r.toStringAsFixed(1) : r}x';

  Widget _rateMenu() {
    const rates = [0.5, 0.75, 1.0, 1.25, 1.5, 2.0];
    return _menuButton<double>(
      tooltip: '倍速',
      onSelected: (r) => unawaited(_setRate(r)),
      itemBuilder: (_) => [
        for (final r in rates)
          PopupMenuItem(
            value: r,
            child: Text(
              r == _rate ? '● ${_rateLabel(r)}' : _rateLabel(r),
              style: const TextStyle(fontSize: 13),
            ),
          ),
      ],
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
        child: Text(
          _rateLabel(_rate),
          style: const TextStyle(
            fontSize: 12,
            color: Colors.white,
            fontWeight: FontWeight.w600,
          ),
        ),
      ),
    );
  }

  Widget _controlsOverlay() {
    final volIcon = _volume <= 0
        ? Icons.volume_off
        : _volume < 50
        ? Icons.volume_down
        : Icons.volume_up;
    final audioMenu = _audioMenu();
    const timeStyle = TextStyle(
      fontSize: 11,
      color: Colors.white70,
      fontFeatures: [FontFeature.tabularFigures()],
    );
    return Stack(
      children: [
        Positioned.fill(
          child: IgnorePointer(
            child: DecoratedBox(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: [
                    Colors.transparent,
                    Colors.black.withValues(alpha: 0.78),
                  ],
                  stops: const [0.5, 1.0],
                ),
              ),
            ),
          ),
        ),
        Positioned(
          left: 0,
          right: 0,
          bottom: 0,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(8, 0, 8, 4),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Row(
                  children: [
                    Text(formatDuration(_position.inSeconds), style: timeStyle),
                    Expanded(
                      child: SliderTheme(
                        data: _sliderTheme(),
                        child: Slider(
                          min: 0.0,
                          max: _sliderMax,
                          value: _sliderValue,
                          onChangeStart: (v) {
                            _controlsTimer?.cancel();
                            setState(() {
                              _seekDragging = true;
                              _seekValue = v;
                            });
                          },
                          onChanged: (v) => setState(() => _seekValue = v),
                          onChangeEnd: (v) {
                            setState(() => _seekDragging = false);
                            unawaited(_seekTo(v));
                            _bumpControls();
                          },
                        ),
                      ),
                    ),
                    Text(formatDuration(_duration.inSeconds), style: timeStyle),
                  ],
                ),
                Row(
                  children: [
                    if (widget.files.length > 1 && widget.onSwitchFile != null)
                      _controlButton(Icons.skip_previous, '上一碟', () {
                        final next = widget.files[_discIndex - 1];
                        widget.onSwitchFile?.call(next);
                      }, enabled: _discIndex > 0),
                    if (widget.episodeNav)
                      _controlButton(
                        Icons.chevron_left,
                        '上一集',
                        widget.onPrevEpisode ?? () {},
                        enabled: widget.onPrevEpisode != null,
                      ),
                    _controlButton(
                      _playing ? Icons.pause : Icons.play_arrow,
                      _playing ? '暂停（空格）' : '播放（空格）',
                      () => unawaited(_togglePlay()),
                      size: 26,
                    ),
                    if (widget.episodeNav)
                      _controlButton(
                        Icons.chevron_right,
                        '下一集',
                        widget.onNextEpisode ?? () {},
                        enabled: widget.onNextEpisode != null,
                      ),
                    if (widget.files.length > 1 && widget.onSwitchFile != null)
                      _controlButton(
                        Icons.skip_next,
                        '下一碟',
                        () {
                          final next = widget.files[_discIndex + 1];
                          widget.onSwitchFile?.call(next);
                        },
                        enabled:
                            _discIndex >= 0 &&
                            _discIndex < widget.files.length - 1,
                      ),
                    _controlButton(
                      Icons.replay_10,
                      '后退 10 秒（←）',
                      () => unawaited(_skipBy(-10)),
                    ),
                    _controlButton(
                      Icons.forward_10,
                      '前进 10 秒（→）',
                      () => unawaited(_skipBy(10)),
                    ),
                    _controlButton(
                      volIcon,
                      _volume > 0 ? '静音（M）' : '取消静音（M）',
                      () => unawaited(_toggleMute()),
                    ),
                    SizedBox(
                      width: 88,
                      child: SliderTheme(
                        data: _sliderTheme(),
                        child: Slider(
                          min: 0.0,
                          max: 100.0,
                          value: _volume.clamp(0.0, 100.0).toDouble(),
                          onChangeStart: (_) => _controlsTimer?.cancel(),
                          onChanged: (v) => unawaited(_setVolume(v)),
                          onChangeEnd: (_) => _bumpControls(),
                        ),
                      ),
                    ),
                    const Spacer(),
                    _rateMenu(),
                    _subtitleMenu(),
                    if (audioMenu != null) audioMenu,
                    if (_hasEpisodePicker)
                      InkWell(
                        onTap: _toggleEpisodePicker,
                        borderRadius: BorderRadius.circular(6),
                        child: _menuLabel(
                          Icons.playlist_play,
                          '选集',
                          active: _epPickerOpen,
                        ),
                      ),
                    _controlButton(
                      Icons.call_split,
                      _splitAudio ? '切回普通播放' : '分轨播放（音画错位时用）',
                      () => unawaited(_toggleSplitAudio()),
                      size: 20,
                      color: _splitAudio ? VelaColors.accent : Colors.white,
                    ),
                    // Window fullscreen (overlay inside the OS window) is a
                    // desktop-only affordance; on Android the real fullscreen
                    // button below already goes landscape + immersive.
                    if (!isAndroidShell)
                      _controlButton(
                        Icons.open_in_full,
                        _windowFullscreen ? '退出窗口全屏（Esc）' : '窗口全屏（W）',
                        _toggleWindowFullscreen,
                        size: 20,
                      ),
                    _controlButton(
                      _fullscreen ? Icons.fullscreen_exit : Icons.fullscreen,
                      _fullscreen ? '退出全屏（Esc）' : '全屏（F）',
                      () => unawaited(_toggleFullscreen()),
                      size: 24,
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  /// Video + our overlays (gesture layer, resume prompt,
  /// buffering, error/loading and the desktop control bar).
  int get _discIndex => widget.files.indexWhere((f) => f.id == widget.fileId);

  /// 视频画布（视频 + 手势层 + 控制条）：不参与文字选区。双击是播放器自己
  /// 的手势（全屏 / ±10s），包在 SelectionArea 里安卓上会被「双击选词」抢走，
  /// 弹出「复制 / 全选」菜单。用 SelectionContainer.disabled 也挡住外层页面
  /// （详情页、安卓 Shell）的选区。
  Widget _videoSurface() {
    final surface = SelectionContainer.disabled(child: _videoStack());
    if (!isAndroidShell) return surface;
    // 安卓：触摸手势层走裸指针事件（不进手势竞技场），外层页面（详情页 / 安卓
    // Shell）的 SelectionArea 会趁机把双击当成「双击选词」，弹出「复制 / 全选」
    // 菜单。这里声明一组空手势占住这几种手势，选区就收不到它们；真正的动作
    // 仍由 PlayerTouchLayer 的裸指针状态机处理。
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: () {},
      onDoubleTap: () {},
      onLongPress: () {},
      onHorizontalDragStart: (_) {},
      onHorizontalDragUpdate: (_) {},
      onHorizontalDragEnd: (_) {},
      child: surface,
    );
  }

  Widget _videoStack() {
    return MouseRegion(
      onHover: (_) => _bumpControls(),
      child: Stack(
        fit: StackFit.expand,
        children: [
          Video(
            controller: _controller,
            fit: BoxFit.contain,
            fill: Colors.black,
            // 控制条是自建的（见 _controlsOverlay）；media_kit 默认控制条会在
            // 全屏路由里叠出第二组按钮。
            controls: null,
          ),
          // 点击视频 = 播放/暂停（底部控件区除外），双击 = 全屏，滚轮 = 音量。
          // 触摸（Android）：手势层接管——单击显隐控制条、双击两侧 ±10s、
          // 横滑 seek、长按 2×、右半屏竖滑音量（规则同 web gestures.ts）。
          Positioned.fill(
            child: LayoutBuilder(
              builder: (context, constraints) => Listener(
                onPointerSignal: _onPointerSignal,
                child: isAndroidShell
                    ? PlayerTouchLayer(
                        host: PlayerTouchHost(
                          positionSeconds: () =>
                              _position.inMilliseconds / 1000.0,
                          durationSeconds: () =>
                              _duration.inMilliseconds / 1000.0,
                          isPlaying: () => _playing,
                          seekTo: _seekTo,
                          togglePlay: _togglePlay,
                          setRate: _setRate,
                          currentRate: () => _rate,
                          volume: () => _volume,
                          setVolume: _setVolume,
                          controlsVisible: () => _showControls,
                          setControlsVisible: (v) =>
                              setState(() => _showControls = v),
                          pokeControls: _bumpControls,
                          // Web rule: volume swipe only in fullscreen; an
                          // inline player lets a vertical drag scroll the page.
                          volumeSwipeEnabled: () => _fullscreen,
                        ),
                        child: const SizedBox.expand(),
                      )
                    : GestureDetector(
                        behavior: HitTestBehavior.opaque,
                        onTapUp: (details) {
                          if (!isPlayerToggleZone(
                            details.localPosition.dy,
                            constraints.maxHeight,
                          )) {
                            // 进度条 + 上方一小条 + 下方按钮行：不切暂停，顺手把控制条亮出来。
                            _bumpControls();
                            return;
                          }
                          _focusNode.requestFocus();
                          unawaited(_togglePlay());
                        },
                        onDoubleTap: () {
                          _focusNode.requestFocus();
                          unawaited(_toggleFullscreen());
                        },
                        // 右击播放画面：截图 / 属性（桌面客户端）。
                        onSecondaryTapUp: _onVideoSecondaryTapUp,
                        child: const SizedBox.expand(),
                      ),
              ),
            ),
          ),
          if (_resumePromptPos != null)
            Positioned(
              left: 12,
              bottom: 96,
              child: Container(
                padding: const EdgeInsets.symmetric(
                  horizontal: 12,
                  vertical: 8,
                ),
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
          if (_buffering && _opened && _error == null)
            const Center(
              child: SizedBox(
                width: 34,
                height: 34,
                child: CircularProgressIndicator(
                  strokeWidth: 3,
                  color: Colors.white70,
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
                      style: const TextStyle(
                        color: VelaColors.fg,
                        fontSize: 13,
                      ),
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
                    style: const TextStyle(
                      color: VelaColors.muted,
                      fontSize: 13,
                    ),
                  ),
                ],
              ),
            ),
          if (_showSplitHint && _splitAudio && _opened && _error == null)
            Positioned(
              top: 12,
              left: 12,
              right: 12,
              child: Align(
                alignment: Alignment.centerLeft,
                child: Container(
                  padding: const EdgeInsets.fromLTRB(10, 4, 4, 4),
                  decoration: BoxDecoration(
                    color: Colors.black.withValues(alpha: 0.78),
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(color: Colors.white12),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const Icon(
                        Icons.call_split,
                        size: 14,
                        color: Colors.white70,
                      ),
                      const SizedBox(width: 6),
                      const Text(
                        '音画交错异常，已用分轨兼容播放',
                        style: TextStyle(fontSize: 12, color: Colors.white),
                      ),
                      const SizedBox(width: 4),
                      TextButton(
                        onPressed: () => unawaited(_switchToNormalAudio()),
                        style: TextButton.styleFrom(
                          padding: const EdgeInsets.symmetric(horizontal: 8),
                          minimumSize: const Size(0, 28),
                          visualDensity: VisualDensity.compact,
                          textStyle: const TextStyle(fontSize: 12),
                        ),
                        child: const Text('普通播放'),
                      ),
                      IconButton(
                        tooltip: '关闭提示',
                        onPressed: _dismissSplitHint,
                        padding: EdgeInsets.zero,
                        constraints: const BoxConstraints(
                          minWidth: 28,
                          minHeight: 28,
                        ),
                        visualDensity: VisualDensity.compact,
                        icon: const Icon(
                          Icons.close,
                          size: 14,
                          color: Colors.white70,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          if (_epPickerOpen && _opened && _error == null)
            Positioned.fill(
              child: LayoutBuilder(
                builder: (context, constraints) => Align(
                  alignment: Alignment.centerRight,
                  child: SizedBox(
                    width: constraints.maxWidth * 0.2,
                    height: constraints.maxHeight,
                    child: EpisodePickerPanel(
                      seasons: widget.episodePicker?.seasons ?? const [],
                      currentEpisodeId:
                          widget.episodePicker?.currentEpisodeId ?? 0,
                      onSelectEpisode: (ep, si) {
                        setState(() => _epPickerOpen = false);
                        widget.episodePicker?.onSelectEpisode(ep, si);
                      },
                      discCount: widget.files.length,
                      currentDisc: _discIndex < 0 ? 0 : _discIndex,
                      onSelectDisc: (i) {
                        if (i < 0 || i >= widget.files.length) return;
                        setState(() => _epPickerOpen = false);
                        widget.onSwitchFile?.call(widget.files[i]);
                      },
                    ),
                  ),
                ),
              ),
            ),
          if (_opened && _error == null && (_showControls || _seekDragging))
            Positioned.fill(child: _controlsOverlay()),
        ],
      ),
    );
  }

  Future<void> _pollSpeed() async {
    if (!mounted || _disposed) return;
    if (!_opened || !_playing) {
      // 没在播就不打服务端：不会在面板打开/暂停/出错时每秒发请求。
      if (_speedBps != 0) setState(() => _speedBps = 0);
      return;
    }
    try {
      final st = await widget.api.streamStats(widget.fileId);
      if (!mounted || _disposed) return;
      if (st.is115 != _is115 || (st.bytesPerSec - _speedBps).abs() > 1024) {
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

  // ── 右击播放画面的小菜单：截图 / 属性 ──────────────────────────────

  Future<void> _onVideoSecondaryTapUp(TapUpDetails details) async {
    final choice = await showVelaCtxMenu(
      context,
      details.globalPosition,
      const [
        VelaCtxMenuItem('screenshot', '截图'),
        VelaCtxMenuItem('properties', '属性'),
      ],
    );
    if (!mounted || choice == null) return;
    if (choice == 'screenshot') {
      await _saveScreenshot();
    } else if (choice == 'properties') {
      await _showMediaInfo();
    }
  }

  /// 截图：抓当前帧存 PNG 到「图片\Vela\<视频名>-<时间>.png」。
  Future<void> _saveScreenshot() async {
    Uint8List? bytes;
    try {
      bytes = await _player.screenshot(format: 'image/png');
    } catch (_) {
      bytes = null;
    }
    if (!mounted) return;
    if (bytes == null || bytes.isEmpty) {
      showSnack(context, '截图失败：当前没有可截取的画面');
      return;
    }
    try {
      final now = DateTime.now();
      String two(int v) => v.toString().padLeft(2, '0');
      final stamp =
          '${now.year}${two(now.month)}${two(now.day)}-${two(now.hour)}${two(now.minute)}${two(now.second)}';
      final file = _discIndex >= 0 && _discIndex < widget.files.length
          ? widget.files[_discIndex]
          : null;
      final base = _safeFileName(
        file == null ? 'vela' : p.basenameWithoutExtension(file.fileName),
      );
      final out = File(p.join(_screenshotsDir().path, '$base-$stamp.png'));
      await out.writeAsBytes(bytes, flush: true);
      if (!mounted) return;
      showSnack(context, '截图已保存：${out.path}');
    } catch (e) {
      if (mounted) showSnack(context, '截图保存失败：$e');
    }
  }

  static String _safeFileName(String name) {
    final s = name.replaceAll(RegExp(r'[\\/:*?"<>|]'), '_').trim();
    return s.isEmpty ? 'vela' : s;
  }

  /// 截图目录：%USERPROFILE%\Pictures\Vela（没有 Pictures 用 Documents）。
  Directory _screenshotsDir() {
    final env = Platform.environment;
    final home = env['USERPROFILE'] ?? env['HOME'] ?? '';
    Directory? base;
    if (home.isNotEmpty) {
      for (final sub in const ['Pictures', 'Documents']) {
        final d = Directory(p.join(home, sub));
        if (d.existsSync()) {
          base = d;
          break;
        }
      }
    }
    base ??= Directory.systemTemp;
    final dir = Directory(p.join(base.path, 'Vela'));
    if (!dir.existsSync()) dir.createSync(recursive: true);
    return dir;
  }

  /// 属性弹窗：当前文件信息 + mpv 能读到的全部属性和轨道参数。
  Future<void> _showMediaInfo() async {
    final report = await _collectMediaInfoReport();
    if (!mounted) return;
    await showAppDialog<void>(
      context: context,
      builder: (_) => MediaInfoDialog(report: report),
    );
  }

  Future<MediaInfoReport> _collectMediaInfoReport() async {
    final file = _discIndex >= 0 && _discIndex < widget.files.length
        ? widget.files[_discIndex]
        : null;
    final platform = _player.platform;
    final native = platform is NativePlayer ? platform : null;

    Future<String> prop(String name) async {
      if (native == null) return '';
      try {
        return (await native.getProperty(name)).trim();
      } catch (_) {
        return '';
      }
    }

    Future<Map<String, dynamic>> jsonObject(String name) async {
      final s = await prop(name);
      if (s.isEmpty) return const <String, dynamic>{};
      try {
        final v = jsonDecode(s);
        if (v is Map) return v.cast<String, dynamic>();
      } catch (_) {}
      return const <String, dynamic>{};
    }

    final tracks = <Map<String, dynamic>>[];
    final trackJson = await prop('track-list');
    if (trackJson.isNotEmpty) {
      try {
        final raw = jsonDecode(trackJson);
        if (raw is List) {
          for (final t in raw) {
            if (t is Map) tracks.add(t.cast<String, dynamic>());
          }
        }
      } catch (_) {}
    }

    final videoParams = await jsonObject('video-params');
    final audioParams = await jsonObject('audio-params');

    final props = <String, String>{};
    for (final name in const [
      'file-format',
      'demuxer',
      'container-fps',
      'video-codec',
      'audio-codec',
      'video-bitrate',
      'audio-bitrate',
      'hwdec-current',
      'mpv-version',
      'ffmpeg-version',
      'media-title',
    ]) {
      final v = await prop(name);
      if (v.isNotEmpty) props[name] = v;
    }

    // 全部可读的 mpv 属性：property-list 给名字，逐个读一遍。
    final rawProps = <String, String>{};
    final listJson = await prop('property-list');
    if (listJson.isNotEmpty) {
      try {
        final raw = jsonDecode(listJson);
        if (raw is List) {
          final names = raw.whereType<String>().toList()..sort();
          for (final n in names) {
            final v = await prop(n);
            if (v.isNotEmpty) rawProps[n] = v;
          }
        }
      } catch (_) {}
    }

    return MediaInfoReport(
      title: '属性 — ${file?.fileName ?? '播放器'}',
      text: buildMediaInfoText(
        file: file,
        duration: _duration,
        tracks: tracks,
        videoParams: videoParams,
        audioParams: audioParams,
        props: props,
        rawProps: rawProps,
      ),
    );
  }

  Widget _buildPanel(BuildContext context) {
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
            height: 34,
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
                if (_is115)
                  Tooltip(
                    message: '115 实时读取速度',
                    child: Text(
                      '115 $_speedLabel',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                        fontFeatures: [FontFeature.tabularFigures()],
                      ),
                    ),
                  ),
              ],
            ),
          ),
          AspectRatio(aspectRatio: 16 / 9, child: _videoSurface()),
        ],
      ),
    );
  }

  /// OS 全屏：媒体画面铺满整窗（OverlayPortal 盖住应用全部 UI），同时
  /// [setShellFullScreen] 让窗口真正全屏（Windows）/ 横屏沉浸（Android）；Esc/双击/按钮退出。
  Widget _buildFullscreen(BuildContext context) {
    return Positioned.fill(
      child: Material(
        color: Colors.black,
        // 全屏层挂在根 Overlay 上，不在 build() 那个 Focus 的子树里；
        // 这里再挂一个 Focus 让快捷键在点过全屏控制条按钮后仍然生效。
        child: Focus(
          autofocus: true,
          onKeyEvent: _onKeyEvent,
          child: _videoSurface(),
        ),
      ),
    );
  }

  /// 窗口全屏：播放器铺满顶栏以下的程序窗口（盖住侧栏/详情页，顶栏保持可见），
  /// 不切 OS 全屏；Esc / W / 控制条上的窗口全屏键退出（不常驻退出提示）。
  Widget _buildWindowFullscreen(BuildContext context) {
    return Positioned(
      top: velaTopBarHeight,
      left: 0,
      right: 0,
      bottom: 0,
      child: Material(
        color: Colors.black,
        child: Focus(
          autofocus: true,
          onKeyEvent: _onKeyEvent,
          child: _videoSurface(),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Focus(
      focusNode: _focusNode,
      onKeyEvent: _onKeyEvent,
      child: OverlayPortal(
        controller: _winFsController,
        overlayLocation: OverlayChildLocation.rootOverlay,
        overlayChildBuilder: _buildWindowFullscreen,
        child: OverlayPortal(
          controller: _fsController,
          overlayLocation: OverlayChildLocation.rootOverlay,
          overlayChildBuilder: _buildFullscreen,
          child: _buildPanel(context),
        ),
      ),
    );
  }
}
