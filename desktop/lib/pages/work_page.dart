import 'dart:async';

import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/material.dart';

import '../api.dart';
import '../file_picker.dart';
import '../models.dart';
import '../resume.dart';
import '../shell_navigation.dart';
import '../theme.dart';
import '../track_selection.dart';
import '../widgets.dart';
import 'folders_page.dart';
import 'entity_page.dart';
import 'maker_page.dart';
import 'player/episode_picker.dart';
import 'player_page.dart';
import 'series_page.dart';
import 'work/work_scrape_dialog.dart';

part 'work/media_sources.dart';
part 'work/edit_panel.dart';
part 'work/dialogs.dart';
part 'work/user_dims.dart';
part 'work/climax_button.dart';
part 'work/decrack_toggle.dart';

/// 「实际路径  库名 / 相对路径」一行（文件没带库名时回退到作品的库名）。
String _actualPathLabel(MediaFileRef f, WorkDetail d) {
  final libName = f.libraryName.isNotEmpty ? f.libraryName : d.libraryName;
  return '实际路径  ${libName.isNotEmpty ? '$libName / ' : ''}${f.relativePath}';
}

class WorkDetailPage extends StatefulWidget {
  const WorkDetailPage({
    super.key,
    required this.api,
    required this.workId,
    required this.title,
    this.autoplay = false,
    this.playerBuilder,
    this.fullscreenMemory,
  });

  final ApiClient api;
  final int workId;
  final String title;

  /// Only set when moving to the adjacent episode from an active player.
  final bool autoplay;

  /// 上一页切集时传下来的播放器全屏记忆（保持全屏）；不传就本页自己建一个。
  final PlayerFullscreenMemory? fullscreenMemory;

  /// 测试用：自定义内嵌播放器（默认用 [PlayerPanel]）。
  final Widget Function(
    BuildContext context,
    WorkDetail detail,
    MediaFileRef file,
    Widget defaultPlayer,
  )?
  playerBuilder;

  @override
  State<WorkDetailPage> createState() => _WorkDetailPageState();
}

class _WorkDetailPageState extends State<WorkDetailPage> {
  final _playerKey = GlobalKey();
  final ScrollController _scroll = ScrollController();
  late final TrackSelection _trackSelection;
  late final PlayerFullscreenMemory _fullscreenMemory =
      widget.fullscreenMemory ?? PlayerFullscreenMemory();
  bool _loading = true;
  String? _error;
  WorkDetail? _detail;
  SeriesDetail? _seriesDetail;
  MediaFileRef? _activeFile;
  bool _editing = false;
  bool _uploadingCover = false;
  bool _descExpanded = false;
  bool _redirecting = false;
  bool _autoplayConsumed = false;

  @override
  void initState() {
    super.initState();
    _trackSelection = TrackSelection(api: widget.api, workId: widget.workId)
      ..addListener(_onTrackSelectionChanged);
    _load();
  }

  @override
  void dispose() {
    _trackSelection.removeListener(_onTrackSelectionChanged);
    _trackSelection.dispose();
    _scroll.dispose();
    super.dispose();
  }

  void _onTrackSelectionChanged() {
    if (mounted) setState(() {});
  }

  Future<void> _load({bool silent = false}) async {
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final d = await widget.api.work(widget.workId);
      if (!mounted) return;
      // 剧集作品没有自己的媒体源：不管从哪个入口点进来，统一转剧集详情页。
      if (d.kind == 'series') {
        if (_redirecting) return;
        _redirecting = true;
        Navigator.of(context).pushReplacement(
          velaPageRoute<void>(
            builder: (_) => SeriesPage(
              api: widget.api,
              seriesId: d.id,
              title: d.title.isNotEmpty ? d.title : widget.title,
            ),
          ),
        );
        return;
      }
      var nextActive = _activeFile;
      if (nextActive != null) {
        final updated = d.files.where((f) => f.id == nextActive!.id).toList();
        nextActive = updated.isEmpty ? null : updated.first;
      }
      if (nextActive == null && widget.autoplay && !_autoplayConsumed) {
        nextActive = d.files
            .where((f) => f.valid != 0 && f.fileKind == 'video')
            .firstOrNull;
        _autoplayConsumed = true;
      }
      setState(() {
        _detail = d;
        _activeFile = nextActive;
        _error = null;
        _loading = false;
      });
      if (d.kind == 'episode' && d.seriesId > 0) {
        final wantId = d.id;
        unawaited(
          widget.api
              .series(d.seriesId)
              .then((s) {
                if (!mounted || _detail?.id != wantId) return;
                setState(() => _seriesDetail = s);
              })
              .catchError((Object _) {}),
        );
      } else {
        _seriesDetail = null;
      }
      final trackTarget =
          nextActive ??
          d.files
              .where((f) => f.valid != 0 && f.fileKind == 'video')
              .firstOrNull;
      if (trackTarget != null) {
        unawaited(
          _trackSelection.setFile(trackTarget.id, progress: d.progress),
        );
      }
      if (nextActive != null) _scrollToPlayer();
    } catch (e) {
      if (!mounted) return;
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
      // ListView 只构建视口附近的孩子：滚到详情页下方（媒体源/多碟片列表）时，
      // 刚插到顶部的播放器槽位还没建出来（currentContext 为 null），
      // ensureVisible 无从下手 —— 先把列表滚回顶部。
      if (_scroll.hasClients) {
        _scroll.animateTo(
          0,
          duration: const Duration(milliseconds: 240),
          curve: Curves.easeOut,
        );
      }
    });
  }

  void _play(WorkDetail d, MediaFileRef file) {
    if (file.fileKind.isNotEmpty && file.fileKind != 'video') return;
    // 已经在播（换碟/换文件）时保持全屏：旧面板别退全屏。
    if (_activeFile != null) _fullscreenMemory.handoff = true;
    setState(() {
      _activeFile = file;
      _editing = false;
    });
    unawaited(_trackSelection.setFile(file.id, progress: d.progress));
    _scrollToPlayer();
  }

  int? _resumePosition(WorkDetail d) {
    final p = d.progress;
    if (p == null || p.finished) return null;
    return resolvePlaybackResumePosition(
      p.positionSec,
      p.durationSec > 0 ? p.durationSec : d.durationSec,
    );
  }

  Future<void> _openLink(Widget page) async {
    await Navigator.of(context).push(
      velaPageRoute<void>(
        // 演员/标签/片商页用统一路由名，切库时 Shell 据此保留这一页只刷新列表。
        name: page is EntityPage || page is MakerPage ? 'entity' : null,
        builder: (_) => page,
      ),
    );
    if (mounted) _load(silent: true);
  }

  void _openMaker(String name) {
    if (name.isEmpty) return;
    _openLink(MakerPage(api: widget.api, name: name));
  }

  void _openEpisode(SeriesEpisode ep) {
    _fullscreenMemory.handoff = true;
    Navigator.of(context).pushReplacement(
      velaPageRoute<void>(
        builder: (_) => WorkDetailPage(
          api: widget.api,
          workId: ep.id,
          title: ep.title,
          autoplay: true,
          fullscreenMemory: _fullscreenMemory,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return _loading
        ? const Center(child: CircularProgressIndicator())
        : _error != null && _detail == null
        ? ErrorRetry(message: _error!, onRetry: _load)
        : _detail == null
        ? const SizedBox.shrink()
        // 整页统一上限 1400 居中（与 web 详情页一致）：最大化后播放器、
        // 介绍卡、标签、媒体源同宽，不会被 16:9 拉得上下太长。
        : Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 1400),
              child: _buildDetail(_detail!),
            ),
          );
  }

  Widget _buildDetail(WorkDetail d) {
    final posterId = d.posterImageId;
    final backdropId = d.backdropImageId;
    final landscape = d.coverShape == 'landscape';
    final posterW = landscape ? 360.0 : 200.0;
    final posterH = landscape ? 240.0 : 300.0;
    // 元信息三段：片商之前 / 片商（单独渲染成可点，进片商页）/ 片商之后。
    final metaLead = [
      if (d.releaseDate.isNotEmpty)
        d.releaseDate
      else if (d.year > 0)
        '${d.year}',
      if (d.rating > 0) '★ ${d.rating.toStringAsFixed(1)}',
      if (d.durationSec > 0) formatDuration(d.durationSec),
    ];
    final metaTail = [
      if (d.seriesName.isNotEmpty) d.seriesName,
      // 有了导演词条之后就不再重复显示纯文本；没有导演词条（没刮到/没入库）才回退文本。
      if (d.director.isNotEmpty && !d.persons.any((p) => p.role == 'director'))
        '导演 ${d.director}',
    ];
    final meta = [
      ...metaLead,
      if (d.maker.isNotEmpty) d.maker,
      ...metaTail,
    ].join(' · ');
    final playable = d.files
        .where((f) => f.valid != 0 && f.fileKind == 'video')
        .toList();
    final videos = d.files.where((f) => f.fileKind == 'video').toList();
    final series = d.kind == 'episode' && d.seriesId > 0 ? _seriesDetail : null;
    final prevEp = series == null ? null : previousEpisodeBefore(series, d.id);
    final nextEp = series == null ? null : nextEpisodeAfter(series, d.id);
    final epCount =
        series?.seasons
            .expand((s) => s.episodes)
            .where((e) => e.id > 0)
            .length ??
        0;
    final resume = _resumePosition(d);
    final people = groupWorkPersons(d.persons);
    final persons = people.cast;
    final directorPersons = people.directors;
    final writerPersons = people.writers;
    final titleText = d.kind == 'episode' && d.seriesTitle.isNotEmpty
        ? '${d.seriesTitle} · ${d.title}'
        : d.title;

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
              if (d.libraryId > 0)
                InkWell(
                  onTap: () => _openLink(
                    FoldersPage(api: widget.api, initialLibraryId: d.libraryId),
                  ),
                  child: Text(
                    d.libraryName,
                    style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                  ),
                )
              else
                Text(
                  d.libraryName,
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
            ],
            if (d.categoryPath.isNotEmpty && d.libraryId > 0) ...[
              const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
              InkWell(
                onTap: () => _openLink(
                  FoldersPage(
                    api: widget.api,
                    initialLibraryId: d.libraryId,
                    initialCategory: d.categoryPath,
                  ),
                ),
                child: Text(
                  d.categoryLabel.isNotEmpty ? d.categoryLabel : d.categoryPath,
                  style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                ),
              ),
            ],
            if (d.seriesId > 0) ...[
              const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
              InkWell(
                onTap: () => _openLink(
                  SeriesPage(api: widget.api, seriesId: d.seriesId),
                ),
                child: Text(
                  d.seriesTitle.isNotEmpty ? d.seriesTitle : '剧集',
                  style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                ),
              ),
            ],
          ],
        ),
        if (_activeFile != null) ...[
          const SizedBox(height: 10),
          Container(
            key: _playerKey,
            padding: const EdgeInsets.only(top: 8),
            child: Column(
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
                        '正在播放 · ${d.title}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 14,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    TextButton.icon(
                      onPressed: () {
                        _fullscreenMemory.clear();
                        setState(() => _activeFile = null);
                        final first = playable.firstOrNull;
                        if (first != null) {
                          unawaited(
                            _trackSelection.setFile(
                              first.id,
                              progress: d.progress,
                            ),
                          );
                        }
                      },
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
                  builder: (ctx) {
                    final panel = PlayerPanel(
                      key: ValueKey(_activeFile!.id),
                      api: widget.api,
                      workId: d.id,
                      fileId: _activeFile!.id,
                      detail: d,
                      files: d.files
                          .where((f) => f.valid != 0 && f.fileKind == 'video')
                          .toList(),
                      episodeNav: epCount > 1,
                      onPrevEpisode: prevEp == null
                          ? null
                          : () => _openEpisode(prevEp.episode),
                      onNextEpisode: nextEp == null
                          ? null
                          : () => _openEpisode(nextEp.episode),
                      episodePicker: series == null
                          ? null
                          : EpisodePickerData(
                              seasons: series.seasons,
                              currentEpisodeId: d.id,
                              onSelectEpisode: (episode, _) =>
                                  _openEpisode(episode),
                            ),
                      trackSelection: _trackSelection,
                      fullscreenMemory: _fullscreenMemory,
                      onSwitchFile: (f) {
                        _fullscreenMemory.handoff = true;
                        setState(() => _activeFile = f);
                        unawaited(
                          _trackSelection.setFile(f.id, progress: d.progress),
                        );
                      },
                    );
                    return widget.playerBuilder?.call(
                          ctx,
                          d,
                          _activeFile!,
                          panel,
                        ) ??
                        panel;
                  },
                ),
              ],
            ),
          ),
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
              if (backdropId > 0 || posterId > 0)
                Positioned.fill(
                  child: Opacity(
                    opacity: 0.28,
                    child: VelaImage(
                      api: widget.api,
                      url: '/image/${backdropId > 0 ? backdropId : posterId}',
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
                      width: posterW,
                      height: posterH,
                      child: ClipRRect(
                        borderRadius: BorderRadius.circular(6),
                        child: VelaImage(
                          api: widget.api,
                          url: posterId > 0 ? '/image/$posterId' : '',
                          width: 800,
                        ),
                      ),
                    ),
                    const SizedBox(width: 24),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Wrap(
                            spacing: 8,
                            runSpacing: 6,
                            children: [
                              if (d.kind.isNotEmpty && d.kind != 'jav')
                                VelaTag(
                                  const {
                                        'movie': '电影',
                                        'series': '剧集',
                                        'episode': '单集',
                                      }[d.kind] ??
                                      d.kind,
                                ),
                              if (d.javNumber.isNotEmpty)
                                Text(
                                  d.javNumber,
                                  style: const TextStyle(
                                    fontSize: 11,
                                    color: VelaColors.muted,
                                    fontFamily: 'monospace',
                                  ),
                                ),
                              if (d.regionLabel.isNotEmpty)
                                Text(
                                  d.regionLabel,
                                  style: const TextStyle(
                                    fontSize: 11,
                                    color: VelaColors.dim,
                                  ),
                                ),
                            ],
                          ),
                          const SizedBox(height: 8),
                          Text(
                            titleText,
                            style: const TextStyle(
                              fontSize: 28,
                              fontWeight: FontWeight.w700,
                              height: 1.15,
                            ),
                          ),
                          if (d.originalTitle.isNotEmpty &&
                              d.originalTitle != d.title)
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
                          if (meta.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 8),
                              child: Tooltip(
                                message: d.rating > 0
                                    ? '${ratingSourceLabel(d.ratingSource)} · ${d.rating.toStringAsFixed(1)} / ${ratingScale(d.ratingSource)}'
                                    : meta,
                                child: Text.rich(
                                  TextSpan(
                                    style: const TextStyle(
                                      fontSize: 13,
                                      color: VelaColors.muted,
                                    ),
                                    children: [
                                      if (metaLead.isNotEmpty)
                                        TextSpan(
                                          text:
                                              metaLead.join(' · ') +
                                              (d.maker.isNotEmpty ||
                                                      metaTail.isNotEmpty
                                                  ? ' · '
                                                  : ''),
                                        ),
                                      if (d.maker.isNotEmpty)
                                        WidgetSpan(
                                          alignment:
                                              PlaceholderAlignment.baseline,
                                          baseline: TextBaseline.alphabetic,
                                          child: GestureDetector(
                                            key: const ValueKey(
                                              'work-maker-link',
                                            ),
                                            onTap: () => _openMaker(d.maker),
                                            child: MouseRegion(
                                              cursor: SystemMouseCursors.click,
                                              child: Text(
                                                d.maker,
                                                style: const TextStyle(
                                                  fontSize: 13,
                                                  color: VelaColors.fg,
                                                  decoration:
                                                      TextDecoration.underline,
                                                  decorationColor:
                                                      VelaColors.dim,
                                                ),
                                              ),
                                            ),
                                          ),
                                        ),
                                      if (d.maker.isNotEmpty &&
                                          metaTail.isNotEmpty)
                                        const TextSpan(text: ' · '),
                                      if (metaTail.isNotEmpty)
                                        TextSpan(text: metaTail.join(' · ')),
                                      if (d.rating > 0 &&
                                          ratingScale(d.ratingSource) == 5)
                                        const TextSpan(text: ' /5 · JavDB'),
                                    ],
                                  ),
                                ),
                              ),
                            ),
                          if (d.genres.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 8),
                              child: Wrap(
                                spacing: 6,
                                runSpacing: 4,
                                crossAxisAlignment: WrapCrossAlignment.center,
                                children: [
                                  const Text(
                                    '类型',
                                    style: TextStyle(
                                      fontSize: 11,
                                      color: VelaColors.dim,
                                    ),
                                  ),
                                  for (final g in d.genres) VelaTag(g),
                                ],
                              ),
                            ),
                          if (d.synopsis.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 8),
                              child: LayoutBuilder(
                                builder: (context, constraints) {
                                  const style = TextStyle(
                                    fontSize: 13,
                                    height: 1.6,
                                    color: VelaColors.muted,
                                  );
                                  final painter = TextPainter(
                                    text: TextSpan(
                                      text: d.synopsis,
                                      style: style,
                                    ),
                                    maxLines: 4,
                                    textDirection: TextDirection.ltr,
                                    textScaler: MediaQuery.textScalerOf(
                                      context,
                                    ),
                                  )..layout(maxWidth: constraints.maxWidth);
                                  final canExpand = painter.didExceedMaxLines;
                                  final shown = painter
                                      .computeLineMetrics()
                                      .fold<double>(0, (a, m) => a + m.height);
                                  return Column(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: [
                                      if (_descExpanded)
                                        Text(d.synopsis, style: style)
                                      else
                                        SizedBox(
                                          height: shown,
                                          child: Text(
                                            d.synopsis,
                                            maxLines: 4,
                                            overflow: TextOverflow.ellipsis,
                                            style: style,
                                          ),
                                        ),
                                      if (canExpand)
                                        TextButton(
                                          onPressed: () => setState(
                                            () =>
                                                _descExpanded = !_descExpanded,
                                          ),
                                          style: TextButton.styleFrom(
                                            padding: const EdgeInsets.symmetric(
                                              horizontal: 4,
                                            ),
                                            minimumSize: const Size(0, 24),
                                            tapTargetSize: MaterialTapTargetSize
                                                .shrinkWrap,
                                            visualDensity:
                                                VisualDensity.compact,
                                          ),
                                          child: Text(
                                            _descExpanded ? '收起' : '展开全部',
                                            style: const TextStyle(
                                              fontSize: 12,
                                              color: VelaColors.muted,
                                            ),
                                          ),
                                        ),
                                    ],
                                  );
                                },
                              ),
                            ),
                          if (videos.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 10),
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  for (final f in videos)
                                    Padding(
                                      padding: const EdgeInsets.only(bottom: 2),
                                      child: Text(
                                        _actualPathLabel(f, d),
                                        style: const TextStyle(
                                          fontSize: 12,
                                          height: 1.5,
                                          color: VelaColors.dim,
                                        ),
                                      ),
                                    ),
                                ],
                              ),
                            ),
                          const SizedBox(height: 12),
                          Wrap(
                            spacing: 10,
                            runSpacing: 8,
                            children: [
                              if (playable.isNotEmpty)
                                FilledButton.icon(
                                  onPressed: () => _play(d, playable.first),
                                  icon: Icon(
                                    resume != null
                                        ? Icons.history
                                        : Icons.play_arrow,
                                    size: 18,
                                  ),
                                  label: Text(resume != null ? '继续播放' : '播放'),
                                ),
                              OutlinedButton.icon(
                                onPressed: () =>
                                    setState(() => _editing = !_editing),
                                icon: const Icon(Icons.edit_outlined, size: 16),
                                label: Text(_editing ? '取消编辑' : '编辑字段'),
                              ),
                              OutlinedButton.icon(
                                onPressed: _uploadingCover
                                    ? null
                                    : () => _uploadCover(d),
                                icon: const Icon(
                                  Icons.image_outlined,
                                  size: 16,
                                ),
                                label: Text(_uploadingCover ? '上传中…' : '上传封面'),
                              ),
                              _DetailTrackMenu(
                                icon: Icons.subtitles_outlined,
                                label: '字幕',
                                enabled:
                                    _trackSelection
                                        .selectableSubtitles
                                        .isNotEmpty ||
                                    _trackSelection
                                        .unsupportedSubtitles
                                        .isNotEmpty,
                                itemsBuilder: () =>
                                    buildSubtitleMenuItems(_trackSelection),
                                onSelected: (key) {
                                  if (key.startsWith('__disabled')) return;
                                  unawaited(
                                    _trackSelection.selectSubtitle(key),
                                  );
                                },
                              ),
                              _DetailTrackMenu(
                                icon: Icons.audiotrack,
                                label: '音轨',
                                enabled: _trackSelection.audioTracks.length > 1,
                                itemsBuilder: () =>
                                    buildAudioMenuItems(_trackSelection),
                                onSelected: (v) => unawaited(
                                  _trackSelection.selectAudio(
                                    int.tryParse(v) ?? 0,
                                  ),
                                ),
                              ),
                              // 高潮次数是 JAV 指标；影视库(mixed)/剧集一律不显示（web 同规则）
                              if (d.kind == 'jav' && d.libraryKind != 'mixed')
                                _ClimaxButton(
                                  api: widget.api,
                                  workId: d.id,
                                  value: d.climaxCount,
                                  onChanged: () => _load(silent: true),
                                ),
                            ],
                          ),
                          const SizedBox(height: 10),
                          _UserDimsRow(
                            api: widget.api,
                            workId: d.id,
                            isFavorite: d.isFavorite,
                            isWatched: d.isWatched,
                            userRating: d.userRating,
                            scrapable: d.scrapable,
                            hasMp4: d.files.any(
                              (f) =>
                                  f.valid != 0 &&
                                  f.fileKind == 'video' &&
                                  isPlayCheckMp4Name(f.fileName),
                            ),
                            playCheck: d.playCheck,
                            playCheckDetail: d.playCheckDetail,
                            playCheckedAt: d.playCheckedAt,
                            onChanged: () => _load(silent: true),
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
        if (d.kind == 'jav' || d.tags.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 12),
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                const Text(
                  '标签',
                  style: TextStyle(fontSize: 11, color: VelaColors.dim),
                ),
                if (d.kind == 'jav')
                  _DecrackToggle(
                    api: widget.api,
                    workId: d.id,
                    active: d.tags.any((t) => t.name.trim() == '无码破解'),
                    onChanged: () => _load(silent: true),
                  ),
                for (final t in d.tags)
                  if (t.name.trim() != '无码破解')
                    InkWell(
                      onTap: () => _openLink(
                        EntityPage(api: widget.api, kind: 'tag', id: t.id),
                      ),
                      child: VelaTag(t.name),
                    ),
              ],
            ),
          ),
        for (final g in [
          ('演员', persons),
          ('导演', directorPersons),
          ('编剧', writerPersons),
        ])
          if (g.$2.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Wrap(
                spacing: 6,
                runSpacing: 6,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  Text(
                    g.$1,
                    style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                  ),
                  for (final p in g.$2)
                    InkWell(
                      onTap: () => _openLink(
                        EntityPage(api: widget.api, kind: 'person', id: p.id),
                      ),
                      borderRadius: BorderRadius.circular(999),
                      child: Container(
                        padding: const EdgeInsets.fromLTRB(4, 4, 12, 4),
                        decoration: BoxDecoration(
                          color: VelaColors.surface2,
                          borderRadius: BorderRadius.circular(999),
                        ),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            ClipOval(
                              child: SizedBox(
                                width: 40,
                                height: 40,
                                child: p.imageId > 0
                                    ? VelaImage(
                                        api: widget.api,
                                        url: '/image/${p.imageId}',
                                        width: 96,
                                        placeholderIcon: Icons.person_outline,
                                      )
                                    : Container(
                                        color: Colors.white.withValues(
                                          alpha: 0.08,
                                        ),
                                        alignment: Alignment.center,
                                        child: Text(
                                          p.name.isNotEmpty
                                              ? p.name.substring(0, 1)
                                              : '?',
                                          style: const TextStyle(
                                            fontSize: 12,
                                            color: VelaColors.dim,
                                          ),
                                        ),
                                      ),
                              ),
                            ),
                            const SizedBox(width: 8),
                            Text(
                              p.name,
                              style: const TextStyle(
                                fontSize: 13,
                                color: VelaColors.muted,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                ],
              ),
            ),
        if (_editing)
          Padding(
            padding: const EdgeInsets.only(top: 14),
            child: _WorkEditPanel(
              api: widget.api,
              work: d,
              onDone: () {
                if (!mounted) return;
                setState(() => _editing = false);
                _load(silent: true);
              },
            ),
          ),
        SectionTitle('媒体源（${d.files.length}）'),
        if (d.files.isEmpty)
          const Text(
            '没有可播放的媒体文件',
            style: TextStyle(color: VelaColors.muted, fontSize: 13),
          )
        else
          Container(
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
            ),
            clipBehavior: Clip.antiAlias,
            child: Column(
              children: [
                for (final f in d.files)
                  _MediaSourceRow(
                    api: widget.api,
                    detail: d,
                    file: f,
                    onPlay: f.fileKind == 'video' && playable.length > 1
                        ? () => _play(d, f)
                        : null,
                    onScrape: () => _openScrapeDialog(d),
                    onChanged: () => _load(silent: true),
                  ),
              ],
            ),
          ),
      ],
    );
  }

  Future<void> _uploadCover(WorkDetail d) async {
    final path = await pickImageFile();
    if (path == null || !mounted) return;
    setState(() => _uploadingCover = true);
    try {
      await widget.api.uploadWorkCover(d.id, path);
      if (mounted) showSnack(context, '已更新封面');
      await _load(silent: true);
    } catch (e) {
      if (mounted) showSnack(context, '上传封面失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _uploadingCover = false);
    }
  }

  Future<void> _openScrapeDialog(WorkDetail d) async {
    await showWorkScrapeDialog(
      context,
      api: widget.api,
      workId: d.id,
      kind: d.kind,
      title: d.title,
      query: d.javNumber,
      records: d.scrapeRecords,
      onDone: () {
        _load(silent: true);
      },
    );
  }
}

/// 详情卡片上的轨道菜单按钮：与播放器控制条共用同一套菜单项与选择状态。
class _DetailTrackMenu extends StatelessWidget {
  const _DetailTrackMenu({
    required this.icon,
    required this.label,
    required this.enabled,
    required this.itemsBuilder,
    required this.onSelected,
  });

  final IconData icon;
  final String label;
  final bool enabled;
  final List<PopupMenuEntry<String>> Function() itemsBuilder;
  final ValueChanged<String> onSelected;

  Future<void> _open(BuildContext context) async {
    final box = context.findRenderObject() as RenderBox?;
    final overlayBox =
        Overlay.of(context, rootOverlay: true).context.findRenderObject()
            as RenderBox?;
    if (box == null || !box.hasSize || overlayBox == null) return;
    final position = RelativeRect.fromRect(
      Rect.fromPoints(
        box.localToGlobal(Offset.zero, ancestor: overlayBox),
        box.localToGlobal(
          box.size.bottomRight(Offset.zero),
          ancestor: overlayBox,
        ),
      ),
      Offset.zero & overlayBox.size,
    );
    final value = await showMenu<String>(
      context: context,
      position: position,
      items: itemsBuilder(),
      useRootNavigator: true,
    );
    if (value == null) return;
    onSelected(value);
  }

  @override
  Widget build(BuildContext context) {
    return OutlinedButton.icon(
      onPressed: enabled ? () => _open(context) : null,
      icon: Icon(icon, size: 16),
      label: Text(label),
    );
  }
}
