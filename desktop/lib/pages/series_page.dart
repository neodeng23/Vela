import 'dart:async';

import 'package:flutter/material.dart';

import '../api.dart';
import '../models.dart';
import '../platform_shell.dart';
import '../player_prefs.dart';
import '../resume.dart';
import '../shell_navigation.dart';
import '../theme.dart';
import '../track_selection.dart';
import '../widgets.dart';
import 'folders_page.dart';
import 'player/episode_picker.dart';
import 'player_page.dart';

class SeriesPage extends StatefulWidget {
  const SeriesPage({
    super.key,
    required this.api,
    required this.seriesId,
    this.title = '',
    this.initialEpisodeId = 0,
    this.playerBuilder,
  });

  final ApiClient api;
  final int seriesId;
  final String title;

  /// 从「继续观看」进来时，加载完剧集数据后直接播放这一集（单集 work id）。
  final int initialEpisodeId;

  /// 测试用：自定义内嵌播放器（默认用 [PlayerPanel]）。
  final Widget Function(
    BuildContext context,
    WorkDetail detail,
    MediaFileRef file,
    Widget defaultPlayer,
  )?
  playerBuilder;

  @override
  State<SeriesPage> createState() => _SeriesPageState();
}

class _SeriesPageState extends State<SeriesPage> {
  bool _loading = true;
  String? _error;
  SeriesDetail? _detail;
  int _seasonIdx = 0;

  // 内嵌播放：点某一集直接在本页播放，不再跳到单集详情页再点一次。
  TrackSelection? _trackSelection;
  WorkDetail? _playingDetail;
  MediaFileRef? _playingFile;
  SeriesEpisode? _playingEpisode;
  bool _episodeLoading = false;
  String? _episodeError;
  int _playSeq = 0;
  bool _autoNext = PlayerPrefs.defaultAutoNext;
  final GlobalKey _playerKey = GlobalKey();
  final ScrollController _scroll = ScrollController();

  /// 切集保持全屏用的跨面板记忆（见 [PlayerFullscreenMemory]）。
  final PlayerFullscreenMemory _fullscreenMemory = PlayerFullscreenMemory();
  bool _initialEpisodePlayed = false;

  @override
  void initState() {
    super.initState();
    _load();
    unawaited(
      PlayerPrefs.ensureLoaded().then((_) {
        if (mounted) setState(() => _autoNext = PlayerPrefs.autoNext);
      }),
    );
  }

  void _setAutoNext(bool v) {
    setState(() => _autoNext = v);
    PlayerPrefs.autoNext = v;
    unawaited(PlayerPrefs.save());
  }

  void _handleEpisodeEnded() {
    if (!mounted) return;
    final ep = _playingEpisode;
    if (ep == null) return;
    final d = _detail;
    final next = d == null ? null : nextEpisodeAfter(d, ep.id);
    unawaited(_load(silent: true));
    if (!_autoNext || next == null) return;
    _playEpisodeAt(next);
  }

  void _playEpisodeAt(({SeriesEpisode episode, int seasonIndex}) pos) {
    if (pos.seasonIndex != _seasonIdx) {
      setState(() => _seasonIdx = pos.seasonIndex);
    }
    unawaited(_playEpisode(pos.episode));
  }

  @override
  void dispose() {
    _playSeq++;
    _trackSelection?.dispose();
    _scroll.dispose();
    super.dispose();
  }

  Future<void> _load({bool silent = false}) async {
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final d = await widget.api.series(widget.seriesId);
      if (!mounted) return;
      setState(() {
        _detail = d;
        _loading = false;
        _error = null;
      });
      if (!silent &&
          widget.initialEpisodeId > 0 &&
          !_initialEpisodePlayed) {
        _initialEpisodePlayed = true;
        final pos = episodePosById(d, widget.initialEpisodeId);
        if (pos != null) _playEpisodeAt(pos);
      }
    } catch (e) {
      if (!mounted) return;
      if (silent) return;
      setState(() {
        _error = friendlyError(e);
        _loading = false;
      });
    }
  }

  void _scrollToPlayer() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final ctx = _playerKey.currentContext;
      if (ctx != null) {
        Scrollable.ensureVisible(
          ctx,
          duration: const Duration(milliseconds: 240),
          curve: Curves.easeOut,
          alignment: 0.04,
        );
        return;
      }
      // ListView 只构建视口附近的孩子：滚到列表深处时，刚插到列表顶部的播放器
      // 槽位还没建出来（currentContext 为 null），ensureVisible 无从下手 ——
      // 先把列表滚回顶部，槽位建出来后才看得见。
      if (_scroll.hasClients) {
        _scroll.animateTo(
          0,
          duration: const Duration(milliseconds: 240),
          curve: Curves.easeOut,
        );
      }
    });
  }

  void _stopPlayback() {
    _playSeq++;
    _fullscreenMemory.clear();
    final oldTs = _trackSelection;
    _trackSelection = null;
    setState(() {
      _playingDetail = null;
      _playingFile = null;
      _playingEpisode = null;
      _episodeLoading = false;
      _episodeError = null;
    });
    _disposeTrackSelectionLater(oldTs);
    // 收起后刷新剧集列表里的进度显示。
    unawaited(_load(silent: true));
  }

  void _disposeTrackSelectionLater(TrackSelection? ts) {
    if (ts == null) return;
    // 等旧 PlayerPanel 随本帧重建卸载、摘掉监听后再释放。
    WidgetsBinding.instance.addPostFrameCallback((_) => ts.dispose());
  }

  Future<void> _playEpisode(SeriesEpisode ep) async {
    if (_playingEpisode?.id == ep.id &&
        _playingFile != null &&
        !_episodeLoading) {
      _scrollToPlayer();
      return;
    }
    final seq = ++_playSeq;
    // 切集保持全屏：旧面板销毁时别退全屏，新面板接手重新进全屏。
    if (_playingFile != null) _fullscreenMemory.handoff = true;
    // 切集先停旧播放器并清空旧文件/详情：加载期间显示加载占位，
    // 失败分支也不会残留旧 _playingFile 导致状态错位或空解包崩溃。
    final oldTs = _trackSelection;
    _trackSelection = null;
    setState(() {
      _playingEpisode = ep;
      _playingDetail = null;
      _playingFile = null;
      _episodeLoading = true;
      _episodeError = null;
    });
    _disposeTrackSelectionLater(oldTs);
    _scrollToPlayer();
    try {
      // 单集作品（episode）的详情里有可播放文件与续播进度；复用统一详情接口。
      final d = await widget.api.work(ep.id);
      if (!mounted || seq != _playSeq) return;
      final playable = d.files
          .where((f) => f.valid != 0 && f.fileKind == 'video')
          .toList();
      MediaFileRef? file;
      if (ep.fileId > 0) {
        file = playable.where((f) => f.id == ep.fileId).firstOrNull;
      }
      file ??= playable.firstOrNull;
      if (file == null) {
        setState(() {
          _episodeLoading = false;
          _playingEpisode = null;
          _playingDetail = null;
          _playingFile = null;
          _episodeError = '这一集没有可播放的媒体文件';
        });
        _releaseFullscreenAfterSwitch();
        return;
      }
      final ts = TrackSelection(api: widget.api, workId: ep.id);
      _trackSelection = ts;
      unawaited(ts.setFile(file.id, progress: d.progress));
      setState(() {
        _playingDetail = d;
        _playingFile = file;
        _playingEpisode = ep;
        _episodeLoading = false;
      });
      _scrollToPlayer();
    } catch (e) {
      if (!mounted || seq != _playSeq) return;
      setState(() {
        _episodeLoading = false;
        _playingEpisode = null;
        _playingDetail = null;
        _playingFile = null;
        _episodeError = '加载这一集失败：${friendlyError(e)}';
      });
      _releaseFullscreenAfterSwitch();
    }
  }

  /// 切集失败 / 无文件：播放器没了，全屏状态也得放掉（否则停在 OS 全屏里）。
  void _releaseFullscreenAfterSwitch() {
    final wasOs = _fullscreenMemory.os;
    _fullscreenMemory.clear();
    if (wasOs) unawaited(resetShellFullScreen());
  }

  Widget _buildPlayerSlot() {
    final error = _episodeError;
    if (error != null) {
      return Container(
        key: _playerKey,
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        decoration: BoxDecoration(
          color: VelaColors.surface,
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: VelaColors.line),
        ),
        child: Row(
          children: [
            const Icon(Icons.error_outline, size: 16, color: VelaColors.accent),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                error,
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
            TextButton(
              onPressed: () => setState(() {
                _episodeError = null;
                _playingEpisode = null;
              }),
              child: const Text('关闭'),
            ),
          ],
        ),
      );
    }
    final ep = _playingEpisode;
    final d = _playingDetail;
    final file = _playingFile;
    final ts = _trackSelection;
    if (_episodeLoading ||
        ep == null ||
        d == null ||
        file == null ||
        ts == null) {
      return Container(
        key: _playerKey,
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 14),
        decoration: BoxDecoration(
          color: VelaColors.surface,
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: VelaColors.line),
        ),
        child: Row(
          children: [
            const SizedBox(
              width: 16,
              height: 16,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Text(
                '正在载入「${ep == null ? '' : _episodeLabel(ep)}」…',
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
          ],
        ),
      );
    }
    final playable = d.files
        .where((f) => f.valid != 0 && f.fileKind == 'video')
        .toList();
    return Column(
      key: _playerKey,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            const Icon(
              Icons.play_circle_outline,
              size: 18,
              color: VelaColors.accent,
            ),
            const SizedBox(width: 6),
            Expanded(
              child: Text(
                '正在播放 · ${_episodeLabel(ep)}',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(
                  fontSize: 14,
                  fontWeight: FontWeight.w600,
                ),
              ),
            ),
            Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Text(
                  '自动播放下一集',
                  style: TextStyle(fontSize: 11, color: VelaColors.muted),
                ),
                const SizedBox(width: 2),
                SizedBox(
                  width: 42,
                  height: 24,
                  child: FittedBox(
                    fit: BoxFit.contain,
                    child: Switch(
                      value: _autoNext,
                      onChanged: _setAutoNext,
                      materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(width: 4),
            TextButton.icon(
              onPressed: _stopPlayback,
              icon: const Icon(Icons.close, size: 16),
              label: const Text('收起播放器'),
              style: TextButton.styleFrom(
                foregroundColor: VelaColors.muted,
                visualDensity: VisualDensity.compact,
              ),
            ),
          ],
        ),
        const SizedBox(height: 6),
        Builder(
          builder: (context) {
            final series = _detail;
            final prevEp = series == null
                ? null
                : previousEpisodeBefore(series, ep.id);
            final nextEp = series == null
                ? null
                : nextEpisodeAfter(series, ep.id);
            final epCount =
                series?.seasons
                    .expand((s) => s.episodes)
                    .where((e) => e.id > 0)
                    .length ??
                0;
            final panel = PlayerPanel(
              key: ValueKey(file.id),
              api: widget.api,
              workId: d.id,
              fileId: file.id,
              detail: d,
              files: playable,
              trackSelection: ts,
              fullscreenMemory: _fullscreenMemory,
              onEnded: _handleEpisodeEnded,
              episodeNav: epCount > 1,
              onPrevEpisode: prevEp == null
                  ? null
                  : () => _playEpisodeAt(prevEp),
              onNextEpisode: nextEp == null
                  ? null
                  : () => _playEpisodeAt(nextEp),
              episodePicker: series == null
                  ? null
                  : EpisodePickerData(
                      seasons: series.seasons,
                      currentEpisodeId: ep.id,
                      onSelectEpisode: (episode, seasonIndex) =>
                          _playEpisodeAt((
                            episode: episode,
                            seasonIndex: seasonIndex,
                          )),
                    ),
              onSwitchFile: (next) {
                setState(() => _playingFile = next);
                unawaited(ts.setFile(next.id, progress: d.progress));
              },
            );
            return widget.playerBuilder?.call(context, d, file, panel) ?? panel;
          },
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final d = _detail;
    return _loading
        ? const Center(child: CircularProgressIndicator())
        : _error != null
        ? ErrorRetry(message: _error!, onRetry: _load)
        : d == null
        ? const SizedBox.shrink()
        : _buildBody(d);
  }

  Widget _buildBody(SeriesDetail d) {
    final firstEp = d.seasons
        .expand((s) => s.episodes)
        .where((e) => e.id > 0)
        .firstOrNull;
    final seasons = d.seasons;
    final activeIdx = seasons.isEmpty
        ? 0
        : _seasonIdx.clamp(0, seasons.length - 1);
    final active = seasons.isEmpty ? null : seasons[activeIdx];
    return ListView(
      controller: _scroll,
      padding: const EdgeInsets.fromLTRB(24, 12, 24, 40),
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 6,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            TextButton(
              onPressed: () {
                final nav = ShellNavigationScope.maybeOf(context);
                if (nav != null) {
                  nav.goHome();
                } else {
                  Navigator.of(context).popUntil((r) => r.isFirst);
                }
              },
              child: const Text('首页'),
            ),
            if (d.libraryName.isNotEmpty) ...[
              const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
              Text(
                d.libraryName,
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ],
            if (d.categoryPath.isNotEmpty && d.libraryId > 0) ...[
              const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
              InkWell(
                onTap: () => Navigator.of(context).push(
                  velaPageRoute<void>(
                    builder: (_) => FoldersPage(
                      api: widget.api,
                      initialLibraryId: d.libraryId,
                      initialCategory: d.categoryPath,
                    ),
                  ),
                ),
                child: Text(
                  d.categoryLabel.isNotEmpty ? d.categoryLabel : d.categoryPath,
                  style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                ),
              ),
            ],
          ],
        ),
        if (_episodeLoading ||
            _episodeError != null ||
            _playingFile != null) ...[
          const SizedBox(height: 10),
          _buildPlayerSlot(),
        ],
        const SizedBox(height: 10),
        Container(
          decoration: BoxDecoration(
            color: VelaColors.surface,
            borderRadius: BorderRadius.circular(16),
            border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
          ),
          clipBehavior: Clip.antiAlias,
          child: Stack(
            children: [
              if (d.backdropId > 0 || d.posterId > 0)
                Positioned.fill(
                  child: Opacity(
                    opacity: 0.25,
                    child: VelaImage(
                      api: widget.api,
                      url:
                          '/image/${d.backdropId > 0 ? d.backdropId : d.posterId}',
                      width: 1280,
                    ),
                  ),
                ),
              Padding(
                padding: const EdgeInsets.all(20),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    SizedBox(
                      width: 180,
                      height: 270,
                      child: ClipRRect(
                        borderRadius: BorderRadius.circular(6),
                        child: VelaImage(
                          api: widget.api,
                          url: d.posterId > 0 ? '/image/${d.posterId}' : '',
                          width: 600,
                        ),
                      ),
                    ),
                    const SizedBox(width: 22),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Wrap(
                            spacing: 8,
                            runSpacing: 6,
                            children: [
                              const VelaTag('电视剧'),
                              if (d.year > 0) VelaTag('${d.year}'),
                              if (d.rating > 0)
                                VelaTag('★ ${d.rating.toStringAsFixed(1)}'),
                            ],
                          ),
                          const SizedBox(height: 8),
                          Text(
                            d.title,
                            style: const TextStyle(
                              fontSize: 28,
                              fontWeight: FontWeight.w700,
                              height: 1.15,
                            ),
                          ),
                          if (d.originalTitle.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 4),
                              child: Text(
                                d.originalTitle,
                                style: const TextStyle(
                                  fontSize: 13,
                                  color: VelaColors.muted,
                                ),
                              ),
                            ),
                          const SizedBox(height: 8),
                          Text(
                            [
                              if (d.releaseDate.isNotEmpty) d.releaseDate,
                              if (d.endDate.isNotEmpty) '至 ${d.endDate}',
                              if (d.countries.isNotEmpty)
                                d.countries.join(' / '),
                              '${d.seasons.length} 季 · ${d.episodeCount} 集',
                            ].join(' · '),
                            style: const TextStyle(
                              fontSize: 13,
                              color: VelaColors.muted,
                            ),
                          ),
                          if (d.genres.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 8),
                              child: Wrap(
                                spacing: 6,
                                runSpacing: 6,
                                children: [
                                  for (final g in d.genres) VelaTag(g),
                                ],
                              ),
                            ),
                          if (d.synopsis.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 8),
                              child: Text(
                                d.synopsis,
                                maxLines: 4,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 13,
                                  height: 1.6,
                                  color: VelaColors.muted,
                                ),
                              ),
                            ),
                          const SizedBox(height: 12),
                          if (firstEp != null)
                            FilledButton.icon(
                              onPressed: () => _playEpisode(firstEp),
                              icon: const Icon(Icons.play_arrow, size: 18),
                              label: const Text('播放第一集'),
                            ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 14),
        if (seasons.isNotEmpty) ...[
          if (seasons.length > 1) ...[
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: [
                  for (var i = 0; i < seasons.length; i++) ...[
                    if (i > 0) const SizedBox(width: 8),
                    _SeasonTab(
                      label: _seasonLabel(seasons[i]),
                      count: seasons[i].episodes.length,
                      active: i == activeIdx,
                      onTap: () => setState(() => _seasonIdx = i),
                    ),
                  ],
                ],
              ),
            ),
            const SizedBox(height: 12),
          ] else
            SectionTitle(
              _seasonLabel(active!),
              hint: '${active.episodes.length} 集',
            ),
          Container(
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
            ),
            clipBehavior: Clip.antiAlias,
            child: Column(
              children: [
                for (final ep in active!.episodes)
                  _EpisodeRow(
                    api: widget.api,
                    libraryName: d.libraryName,
                    episode: ep,
                    onTap: () => _playEpisode(ep),
                  ),
              ],
            ),
          ),
        ],
      ],
    );
  }
}

String _episodeLabel(SeriesEpisode ep) {
  final title = ep.title.trim();
  if (title.isNotEmpty) return title;
  return ep.episodeNumber > 0 ? '第 ${ep.episodeNumber} 集' : '剧集';
}

String _seasonLabel(SeriesSeason season) {
  final base = season.seasonNumber > 0 ? '第 ${season.seasonNumber} 季' : '特别篇';
  final name = season.name.trim();
  if (name.isEmpty) return base;
  final norm = name.replaceAll(RegExp(r'\s+'), '');
  if (norm == base.replaceAll(' ', '') || norm == '第${season.seasonNumber}季') {
    return base;
  }
  return '$base · $name';
}

class _SeasonTab extends StatelessWidget {
  const _SeasonTab({
    required this.label,
    required this.count,
    required this.active,
    required this.onTap,
  });

  final String label;
  final int count;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      borderRadius: BorderRadius.circular(999),
      onTap: onTap,
      child: Container(
        height: 36,
        padding: const EdgeInsets.symmetric(horizontal: 14),
        decoration: BoxDecoration(
          color: active ? VelaColors.fg : VelaColors.surface,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(color: active ? VelaColors.fg : VelaColors.line),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              label,
              style: TextStyle(
                fontSize: 13,
                fontWeight: active ? FontWeight.w600 : FontWeight.w400,
                color: active ? VelaColors.bg : VelaColors.muted,
              ),
            ),
            const SizedBox(width: 6),
            Text(
              '$count 集',
              style: TextStyle(
                fontSize: 11,
                color: active
                    ? VelaColors.bg.withValues(alpha: 0.7)
                    : VelaColors.dim,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _EpisodeRow extends StatelessWidget {
  const _EpisodeRow({
    required this.api,
    required this.libraryName,
    required this.episode,
    required this.onTap,
  });
  final ApiClient api;
  final String libraryName;
  final SeriesEpisode episode;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final ep = episode;
    final resume = resolvePlaybackResumePosition(
      ep.positionSec,
      ep.progressDuration > 0 ? ep.progressDuration : ep.durationSec,
    );
    final path = ep.relativePath.isNotEmpty
        ? '实际路径：${libraryName.isNotEmpty ? '$libraryName / ' : ''}${ep.relativePath}'
        : '';
    return InkWell(
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        decoration: BoxDecoration(
          color: VelaColors.surface,
          border: Border(
            bottom: BorderSide(color: Colors.white.withValues(alpha: 0.05)),
          ),
        ),
        child: Row(
          children: [
            Container(
              width: 110,
              height: 64,
              decoration: BoxDecoration(
                color: VelaColors.surface2,
                borderRadius: BorderRadius.circular(6),
              ),
              clipBehavior: Clip.antiAlias,
              alignment: Alignment.center,
              child: Stack(
                fit: StackFit.expand,
                children: [
                  if (ep.poster.isNotEmpty)
                    VelaImage(api: api, url: ep.poster, width: 320),
                  Align(
                    alignment: ep.poster.isNotEmpty
                        ? Alignment.bottomLeft
                        : Alignment.center,
                    child: Container(
                      margin: ep.poster.isNotEmpty
                          ? const EdgeInsets.all(3)
                          : null,
                      padding: ep.poster.isNotEmpty
                          ? const EdgeInsets.symmetric(horizontal: 4)
                          : null,
                      color: ep.poster.isNotEmpty
                          ? Colors.black.withValues(alpha: 0.7)
                          : null,
                      child: Text(
                        ep.episodeNumber > 0
                            ? 'E${ep.episodeNumber.toString().padLeft(2, '0')}'
                            : 'EP',
                        style: TextStyle(
                          fontSize: ep.poster.isNotEmpty ? 11 : 14,
                          fontWeight: FontWeight.w600,
                          color: ep.poster.isNotEmpty
                              ? Colors.white
                              : VelaColors.muted,
                        ),
                      ),
                    ),
                  ),
                  if (ep.finished)
                    const Positioned(
                      right: 4,
                      bottom: 4,
                      child: Icon(
                        Icons.check_circle,
                        size: 14,
                        color: VelaColors.accent,
                      ),
                    ),
                ],
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    ep.title.isNotEmpty ? ep.title : '第 ${ep.episodeNumber} 集',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 14,
                      fontWeight: FontWeight.w500,
                    ),
                  ),
                  if (path.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(top: 3),
                      child: Text(
                        path,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 11,
                          color: VelaColors.muted,
                        ),
                      ),
                    ),
                  const SizedBox(height: 3),
                  Text(
                    [
                      if (ep.durationSec > 0) formatDuration(ep.durationSec),
                      if (ep.finished)
                        '已看完'
                      else if (ep.positionSec > 0)
                        '看到 ${formatDuration(ep.positionSec)}',
                    ].join(' · '),
                    style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 8),
            FilledButton(
              onPressed: onTap,
              style: FilledButton.styleFrom(
                padding: const EdgeInsets.symmetric(
                  horizontal: 14,
                  vertical: 8,
                ),
                visualDensity: VisualDensity.compact,
              ),
              child: Text(
                resume != null ? '继续播放' : '播放',
                style: const TextStyle(fontSize: 12),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Position of [episodeId] in the series' seasons (null when not found).
({SeriesEpisode episode, int seasonIndex})? episodePosById(
  SeriesDetail d,
  int episodeId,
) {
  for (var si = 0; si < d.seasons.length; si++) {
    for (final ep in d.seasons[si].episodes) {
      if (ep.id == episodeId) return (episode: ep, seasonIndex: si);
    }
  }
  return null;
}

/// The episode preceding [episodeId] across the series' seasons in order.
({SeriesEpisode episode, int seasonIndex})? previousEpisodeBefore(
  SeriesDetail d,
  int episodeId,
) {
  ({SeriesEpisode episode, int seasonIndex})? prev;
  for (var si = 0; si < d.seasons.length; si++) {
    for (final ep in d.seasons[si].episodes) {
      if (ep.id <= 0) continue;
      if (ep.id == episodeId) return prev;
      prev = (episode: ep, seasonIndex: si);
    }
  }
  return null;
}

/// The episode following [episodeId] across the series' seasons in order.
/// Episodes without an id are skipped; null means last episode / not found.
({SeriesEpisode episode, int seasonIndex})? nextEpisodeAfter(
  SeriesDetail d,
  int episodeId,
) {
  var found = false;
  for (var si = 0; si < d.seasons.length; si++) {
    for (final ep in d.seasons[si].episodes) {
      if (ep.id <= 0) continue;
      if (found) return (episode: ep, seasonIndex: si);
      if (ep.id == episodeId) found = true;
    }
  }
  return null;
}
