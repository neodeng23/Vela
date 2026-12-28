import 'package:flutter/material.dart';

import 'api.dart';
import 'models.dart';
import 'player_prefs.dart';
import 'theme.dart';

/// 详情卡片与播放器共用的音轨/字幕选择状态。
///
/// 服务端 `/api/files/{id}/tracks` 的 `ordinal` 是按流顺序从 0 开始的编号；
/// mpv 的 track id 是另一套编号，由播放器按原生轨道顺序完成映射。这里只维护
/// 「选了哪一条」，把选择即时通知给播放器，并按作品记到服务端。
class TrackSelection extends ChangeNotifier {
  TrackSelection({required this.api, required this.workId});

  final ApiClient api;
  final int workId;

  int? _fileId;
  TracksInfo? _tracks;
  bool _loading = false;
  String? _error;
  int _audioOrdinal = 0;
  String _subKey = 'off';
  bool _disposed = false;

  int? get fileId => _fileId;
  TracksInfo? get tracks => _tracks;
  bool get loading => _loading;
  String? get error => _error;
  int get audioOrdinal => _audioOrdinal;
  String get subKey => _subKey;

  List<AudioTrackInfo> get audioTracks => _tracks?.audio ?? const [];

  bool _isNativeSub(SubtitleTrackInfo s) => s.source == 'embedded';

  List<SubtitleTrackInfo> get selectableSubtitles =>
      (_tracks?.subtitles ?? const [])
          .where(
            (s) =>
                _isNativeSub(s) ||
                (!_isNativeSub(s) && s.convertible && s.url.isNotEmpty),
          )
          .toList();

  List<SubtitleTrackInfo> get unsupportedSubtitles =>
      (_tracks?.subtitles ?? const [])
          .where(
            (s) =>
                !_isNativeSub(s) &&
                !(!_isNativeSub(s) && s.convertible && s.url.isNotEmpty),
          )
          .toList();

  SubtitleTrackInfo? get selectedSubtitle {
    if (_subKey == 'off') return null;
    for (final s in selectableSubtitles) {
      if (s.key == _subKey) return s;
    }
    return null;
  }

  /// 指向当前要操作的视频文件（播放器已打开的文件，或详情页「播放」将打开的文件）。
  Future<void> setFile(int fileId, {ProgressInfo? progress}) async {
    if (_fileId == fileId && (_tracks != null || _loading)) return;
    _fileId = fileId;
    _tracks = null;
    _error = null;
    _loading = true;
    _audioOrdinal = 0;
    _subKey = 'off';
    notifyListeners();
    await PlayerPrefs.ensureLoaded();
    if (_disposed) return;
    try {
      final t = await api.tracks(fileId);
      if (_disposed || _fileId != fileId) return;
      _tracks = t;
      _loading = false;
      _restoreFromPrefs(progress);
    } catch (e) {
      if (_disposed || _fileId != fileId) return;
      _loading = false;
      _error = friendlyError(e);
    }
    notifyListeners();
  }

  void _restoreFromPrefs(ProgressInfo? progress) {
    final audio = audioTracks;
    final savedAudio = progress?.audioStreamIndex;
    _audioOrdinal =
        PlayerPrefs.rememberTracks &&
            savedAudio != null &&
            savedAudio >= 0 &&
            savedAudio < audio.length
        ? savedAudio
        : 0;

    final usable = selectableSubtitles;
    var nextSub = 'off';
    final savedSub = progress?.subtitleStreamIndex;
    if (PlayerPrefs.rememberTracks && savedSub != null) {
      for (final s in usable) {
        if (s.ordinal == savedSub) {
          nextSub = s.key;
          break;
        }
      }
    }
    if (nextSub == 'off' &&
        PlayerPrefs.rememberTracks &&
        PlayerPrefs.defaultSubtitleLanguage != 'off') {
      final lang = PlayerPrefs.defaultSubtitleLanguage.toLowerCase();
      final found = usable.where((s) {
        final l = s.language.toLowerCase();
        if (lang == 'zh') {
          return l.startsWith('zh') ||
              l == 'chi' ||
              l == 'zho' ||
              s.label.contains('中');
        }
        return l.startsWith(lang);
      }).toList();
      if (found.isNotEmpty) nextSub = found.first.key;
    }
    _subKey = nextSub;
  }

  Future<void> selectAudio(int ordinal) async {
    if (ordinal < 0 || ordinal >= audioTracks.length) return;
    if (ordinal == _audioOrdinal) return;
    _audioOrdinal = ordinal;
    notifyListeners();
    await _save();
  }

  Future<void> selectSubtitle(String key) async {
    if (key == _subKey) return;
    if (key != 'off' && !selectableSubtitles.any((s) => s.key == key)) return;
    _subKey = key;
    notifyListeners();
    await _save();
  }

  Future<void> _save() async {
    if (!PlayerPrefs.rememberTracks) return;
    try {
      await api.saveTrackPrefs(
        workId,
        audioOrdinal: _audioOrdinal,
        subtitleOrdinal: selectedSubtitle?.ordinal,
      );
    } catch (_) {
      // 记住轨道是尽力而为，保存失败不影响当前播放与选择。
    }
  }

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }
}

/// 字幕菜单项（播放器控制条与详情卡片共用）。
List<PopupMenuEntry<String>> buildSubtitleMenuItems(TrackSelection selection) {
  final usable = selection.selectableSubtitles;
  final unsupported = selection.unsupportedSubtitles;
  const itemStyle = TextStyle(fontSize: 13);
  return [
    if (usable.isNotEmpty)
      PopupMenuItem(
        value: 'off',
        child: Text(
          selection.subKey == 'off' ? '● 关闭' : '关闭',
          style: itemStyle,
        ),
      ),
    for (final s in usable)
      PopupMenuItem(
        value: s.key,
        child: Text(
          '${selection.subKey == s.key ? '● ' : ''}${s.ordinal + 1}. ${s.label}'
          '${s.isBitmap ? '（图形字幕）' : ''}',
          style: itemStyle,
        ),
      ),
    if (usable.isEmpty && unsupported.isEmpty)
      const PopupMenuItem(enabled: false, child: Text('无字幕', style: itemStyle)),
    for (final s in unsupported)
      PopupMenuItem(
        enabled: false,
        value: '__disabled_${s.key}',
        child: Text(
          '${s.label}（${s.isBitmap ? '图形字幕' : '字幕格式'}不支持）',
          style: const TextStyle(fontSize: 12, color: VelaColors.dim),
        ),
      ),
  ];
}

/// 音轨菜单项（播放器控制条与详情卡片共用）。
List<PopupMenuEntry<String>> buildAudioMenuItems(TrackSelection selection) {
  const itemStyle = TextStyle(fontSize: 13);
  return [
    for (final a in selection.audioTracks)
      PopupMenuItem(
        value: '${a.ordinal}',
        child: Text(
          '${a.ordinal == selection.audioOrdinal ? '● ' : ''}${a.ordinal + 1}. ${a.label}',
          style: itemStyle,
        ),
      ),
  ];
}
