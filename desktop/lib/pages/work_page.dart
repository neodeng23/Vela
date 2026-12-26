import 'dart:async';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api.dart';
import '../models.dart';
import '../resume.dart';
import '../theme.dart';
import '../widgets.dart';
import 'folders_page.dart';
import 'entity_page.dart';
import 'library_page.dart';
import 'player_page.dart';
import 'series_page.dart';

class WorkDetailPage extends StatefulWidget {
  const WorkDetailPage({
    super.key,
    required this.api,
    required this.workId,
    required this.title,
  });

  final ApiClient api;
  final int workId;
  final String title;

  @override
  State<WorkDetailPage> createState() => _WorkDetailPageState();
}

class _WorkDetailPageState extends State<WorkDetailPage> {
  final _playerKey = GlobalKey();
  bool _loading = true;
  String? _error;
  WorkDetail? _detail;
  MediaFileRef? _activeFile;
  bool _editing = false;

  @override
  void initState() {
    super.initState();
    _load();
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
      var nextActive = _activeFile;
      if (nextActive != null) {
        final updated = d.files.where((f) => f.id == nextActive!.id).toList();
        nextActive = updated.isEmpty ? null : updated.first;
      }
      setState(() {
        _detail = d;
        _activeFile = nextActive;
        _error = null;
        _loading = false;
      });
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
      final ctx = _playerKey.currentContext;
      if (ctx == null) return;
      Scrollable.ensureVisible(
        ctx,
        duration: const Duration(milliseconds: 240),
        curve: Curves.easeOut,
        alignment: 0.04,
      );
    });
  }

  Future<void> _openVr() async {
    final url = '${widget.api.baseUrl}/vr/${widget.workId}';
    final ok = await launchUrl(
      Uri.parse(url),
      mode: LaunchMode.externalApplication,
    );
    if (!ok && mounted) {
      showSnack(context, '无法打开浏览器：$url');
    }
  }

  void _play(WorkDetail d, MediaFileRef file) {
    if (file.fileKind.isNotEmpty && file.fileKind != 'video') return;
    setState(() {
      _activeFile = file;
      _editing = false;
    });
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
    await Navigator.of(
      context,
    ).push(MaterialPageRoute<void>(builder: (_) => page));
    if (mounted) _load(silent: true);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Column(
        children: [
          VelaHeader(
            title: _detail?.title.isNotEmpty == true
                ? _detail!.title
                : widget.title,
            leading: const VelaBackButton(),
          ),
          Expanded(
            child: _loading
                ? const Center(child: CircularProgressIndicator())
                : _error != null && _detail == null
                ? ErrorRetry(message: _error!, onRetry: _load)
                : _detail == null
                ? const SizedBox.shrink()
                : _buildDetail(_detail!),
          ),
        ],
      ),
    );
  }

  Widget _buildDetail(WorkDetail d) {
    final posterId = d.posterImageId;
    final backdropId = d.backdropImageId;
    final landscape = d.coverShape == 'landscape';
    final posterW = landscape ? 360.0 : 200.0;
    final posterH = landscape ? 240.0 : 300.0;
    final meta = [
      if (d.releaseDate.isNotEmpty) d.releaseDate else if (d.year > 0) '${d.year}',
      if (d.rating > 0) '★ ${d.rating.toStringAsFixed(1)}',
      if (d.durationSec > 0) formatDuration(d.durationSec),
      if (d.maker.isNotEmpty) d.maker,
      if (d.seriesName.isNotEmpty) d.seriesName,
      if (d.director.isNotEmpty) '导演 ${d.director}',
    ].join(' · ');
    final playable = d.files
        .where((f) => f.valid != 0 && f.fileKind == 'video')
        .toList();
    final videos = d.files.where((f) => f.fileKind == 'video').toList();
    final resume = _resumePosition(d);
    final seen = <int>{};
    final persons = d.persons.where((p) => seen.add(p.id)).toList();
    final titleText = d.kind == 'episode' && d.seriesTitle.isNotEmpty
        ? '${d.seriesTitle} · ${d.title}'
        : d.title;

    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 12, 24, 40),
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 6,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            OutlinedButton.icon(
              onPressed: () => Navigator.of(context).maybePop(),
              icon: const Icon(Icons.chevron_left, size: 16),
              label: const Text('返回'),
              style: OutlinedButton.styleFrom(
                visualDensity: VisualDensity.compact,
                padding: const EdgeInsets.symmetric(horizontal: 12),
              ),
            ),
            TextButton(
              onPressed: () => Navigator.of(context).popUntil((r) => r.isFirst),
              child: const Text('首页'),
            ),
            if (d.libraryName.isNotEmpty) ...[
              const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
              if (d.libraryId > 0)
                InkWell(
                  onTap: () => _openLink(
                    LibraryPage(
                      api: widget.api,
                      library: Library(
                        id: d.libraryId,
                        name: d.libraryName,
                        kind: d.libraryKind,
                        source: '',
                        videoCount: 0,
                        matchedCount: 0,
                        unmatchedCount: 0,
                      ),
                    ),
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
                      onPressed: () => setState(() => _activeFile = null),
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
                Center(
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 1100),
                    child: PlayerPanel(
                      key: ValueKey(_activeFile!.id),
                      api: widget.api,
                      workId: d.id,
                      fileId: _activeFile!.id,
                      detail: d,
                      files: d.files
                          .where((f) => f.valid != 0 && f.fileKind == 'video')
                          .toList(),
                      onSwitchFile: (f) => setState(() => _activeFile = f),
                    ),
                  ),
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
                                VelaTag(const {'movie': '电影', 'series': '剧集', 'episode': '单集'}[d.kind] ?? d.kind),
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
                                child: Text(
                                  d.rating > 0 && ratingScale(d.ratingSource) == 5
                                      ? '$meta /5 · JavDB'
                                      : meta,
                                  style: const TextStyle(
                                    fontSize: 13,
                                    color: VelaColors.muted,
                                  ),
                                ),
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
                                        '实际路径  ${(f.libraryName.isNotEmpty ? f.libraryName : d.libraryName).isNotEmpty ? '${f.libraryName.isNotEmpty ? f.libraryName : d.libraryName} / ' : ''}${f.relativePath}',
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
                                onPressed: _openVr,
                                icon: const Icon(
                                  Icons.view_in_ar_outlined,
                                  size: 16,
                                ),
                                label: const Text('在浏览器中打开 VR'),
                              ),
                              if (d.libraryKind != 'mixed')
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
        if (persons.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                const Text(
                  '演员',
                  style: TextStyle(fontSize: 11, color: VelaColors.dim),
                ),
                for (final p in persons)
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
                                      color: Colors.white.withValues(alpha: 0.08),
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
                    onPlay: f.fileKind == 'video' ? () => _play(d, f) : null,
                    onScrape: () => _openScrapeDialog(d),
                    onChanged: () => _load(silent: true),
                  ),
              ],
            ),
          ),
      ],
    );
  }

  Future<void> _openScrapeDialog(WorkDetail d) async {
    await showDialog<void>(
      context: context,
      builder: (dialogContext) => Dialog(
        backgroundColor: VelaColors.surface,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 820, maxHeight: 720),
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(16),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    const Text(
                      '刮削',
                      style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700),
                    ),
                    const Spacer(),
                    IconButton(
                      onPressed: () => Navigator.of(dialogContext).pop(),
                      icon: const Icon(Icons.close, size: 18),
                    ),
                  ],
                ),
                _ScrapePanel(
                  api: widget.api,
                  workId: d.id,
                  kind: d.kind,
                  title: d.title,
                  records: d.scrapeRecords,
                  onDone: () {
                    _load(silent: true);
                    if (dialogContext.mounted) Navigator.of(dialogContext).pop();
                  },
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _MediaSourceRow extends StatefulWidget {
  const _MediaSourceRow({
    required this.api,
    required this.detail,
    required this.file,
    required this.onPlay,
    required this.onChanged,
    this.onScrape,
  });
  final ApiClient api;
  final WorkDetail detail;
  final MediaFileRef file;
  final VoidCallback? onPlay;
  final VoidCallback onChanged;
  final VoidCallback? onScrape;

  @override
  State<_MediaSourceRow> createState() => _MediaSourceRowState();
}

class _MediaSourceRowState extends State<_MediaSourceRow> {
  bool _busy = false;

  @override
  Widget build(BuildContext context) {
    final f = widget.file;
    final libName = f.libraryName.isNotEmpty
        ? f.libraryName
        : widget.detail.libraryName;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        border: Border(
          bottom: BorderSide(color: Colors.white.withValues(alpha: 0.05)),
        ),
      ),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  f.fileName,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 13),
                ),
                const SizedBox(height: 2),
                Text(
                  '实际路径：${libName.isNotEmpty ? '$libName / ' : ''}${f.relativePath} · ${formatBytes(f.sizeBytes)}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          DropdownButton<String>(
            value: const [
              'flat',
              'equirect180',
              'equirect360',
              'stereo_sbs',
              'stereo_tb',
            ].contains(f.projection)
                ? f.projection
                : 'flat',
            dropdownColor: VelaColors.surface2,
            underline: const SizedBox.shrink(),
            style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            items: const [
              DropdownMenuItem(value: 'flat', child: Text('平面')),
              DropdownMenuItem(value: 'equirect180', child: Text('球面 180')),
              DropdownMenuItem(value: 'equirect360', child: Text('球面 360')),
              DropdownMenuItem(value: 'stereo_sbs', child: Text('3D 左右')),
              DropdownMenuItem(value: 'stereo_tb', child: Text('3D 上下')),
            ],
            onChanged: _busy
                ? null
                : (v) async {
                    if (v == null || v == f.projection) return;
                    setState(() => _busy = true);
                    try {
                      await widget.api.patchProjection(f.id, v);
                      widget.onChanged();
                    } catch (e) {
                      if (context.mounted) showSnack(context, friendlyError(e));
                    } finally {
                      if (mounted) setState(() => _busy = false);
                    }
                  },
          ),
          const SizedBox(width: 6),
          if (widget.onPlay != null)
            FilledButton(
              onPressed: widget.onPlay,
              style: FilledButton.styleFrom(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                visualDensity: VisualDensity.compact,
              ),
              child: const Text('播放', style: TextStyle(fontSize: 12)),
            ),
          const SizedBox(width: 6),
          _smallBtn('改名', () async {
            final res = await showDialog<({int? workId, bool workChanged})>(
              context: context,
              builder: (_) => _RenameDialog(api: widget.api, file: f),
            );
            if (res == null || !mounted) return;
            // A rename re-matches on the spot: the file may now belong to
            // another work (or to none) — follow it.
            if (res.workChanged) {
              if (res.workId != null) {
                Navigator.of(context).pushReplacement(
                  MaterialPageRoute<void>(
                    builder: (_) => WorkDetailPage(
                      api: widget.api,
                      workId: res.workId!,
                      title: '',
                    ),
                  ),
                );
              } else {
                Navigator.of(context).pop(true);
              }
              return;
            }
            widget.onChanged();
          }),
          const SizedBox(width: 6),
          _smallBtn('移动到', () async {
            final ok = await showDialog<bool>(
              context: context,
              builder: (_) => _MoveDialog(api: widget.api, file: f),
            );
            if (ok == true) widget.onChanged();
          }),
          if (widget.onScrape != null) ...[
            const SizedBox(width: 6),
            _smallBtn('刮削', () async => widget.onScrape!()),
          ],
          const SizedBox(width: 6),
          _smallBtn('删除', danger: true, () async {
            final res = await showDialog<String>(
              context: context,
              builder: (_) => _DeleteDialog(api: widget.api, file: f),
            );
            if (res == null || !mounted) return;
            // The work goes with its last file — leave the detail page.
            if (res == 'work_deleted') {
              Navigator.of(context).pop(true);
              return;
            }
            widget.onChanged();
          }),
        ],
      ),
    );
  }

  Widget _smallBtn(
    String label,
    Future<void> Function() onTap, {
    bool danger = false,
  }) {
    return OutlinedButton(
      onPressed: _busy ? null : onTap,
      style: OutlinedButton.styleFrom(
        foregroundColor: danger ? Colors.red.shade300 : VelaColors.muted,
        side: BorderSide(color: danger ? Colors.red.shade900 : Colors.white24),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
        visualDensity: VisualDensity.compact,
        minimumSize: const Size(0, 30),
      ),
      child: Text(label, style: const TextStyle(fontSize: 11)),
    );
  }
}

class _WorkEditPanel extends StatefulWidget {
  const _WorkEditPanel({
    required this.api,
    required this.work,
    required this.onDone,
  });
  final ApiClient api;
  final WorkDetail work;
  final VoidCallback onDone;

  @override
  State<_WorkEditPanel> createState() => _WorkEditPanelState();
}

class _WorkEditPanelState extends State<_WorkEditPanel> {
  late final Map<String, TextEditingController> _c;
  late final Map<String, String> _initial;
  late final List<PersonRef> _initialCast;
  late List<PersonRef> _cast;
  final _actorCtrl = TextEditingController();
  List<Person> _actorResults = const [];
  bool _actorBusy = false;
  Timer? _actorDebounce;
  String _actorMsg = '';
  bool _saving = false;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    final w = widget.work;
    final cast = <PersonRef>[];
    for (final p in w.persons) {
      if (p.role != 'actor' && p.role != 'actress') continue;
      if (cast.any((x) => x.id == p.id)) continue;
      cast.add(p);
    }
    _initialCast = cast;
    _cast = List.of(cast);
    final values = {
      'title': w.title,
      'original_title': w.originalTitle,
      'jav_number': w.javNumber,
      'year': w.year > 0 ? '${w.year}' : '',
      'release_date': w.releaseDate,
      'critic_rating': w.rating > 0 ? '${w.rating}' : '',
      'maker': w.maker,
      'label': w.label,
      'director': w.director,
      'series_name': w.seriesName,
      'release_family': w.releaseFamily,
      'synopsis': w.synopsis,
    };
    _initial = Map.of(values);
    _c = {
      for (final e in values.entries)
        e.key: TextEditingController(text: e.value),
    };
  }

  @override
  void dispose() {
    _actorDebounce?.cancel();
    _actorCtrl.dispose();
    for (final c in _c.values) {
      c.dispose();
    }
    super.dispose();
  }

  void _onActorQuery(String value) {
    _actorDebounce?.cancel();
    final q = value.trim();
    if (q.isEmpty) {
      setState(() => _actorResults = const []);
      return;
    }
    _actorDebounce = Timer(const Duration(milliseconds: 220), () async {
      try {
        final items = await widget.api.searchPersons(q);
        if (!mounted || _actorCtrl.text.trim() != q) return;
        setState(() {
          _actorResults = items
              .where((p) => !_cast.any((c) => c.id == p.id))
              .toList();
        });
      } catch (_) {
        if (mounted) setState(() => _actorResults = const []);
      }
    });
  }

  void _addActor(PersonRef p) {
    setState(() {
      if (!_cast.any((c) => c.id == p.id)) _cast.add(p);
      _actorCtrl.clear();
      _actorResults = const [];
      _actorMsg = '';
    });
  }

  Future<void> _createActor() async {
    final name = _actorCtrl.text.trim();
    if (name.isEmpty || _actorBusy) return;
    setState(() {
      _actorBusy = true;
      _actorMsg = '';
    });
    try {
      final res = await widget.api.createPerson(
        name,
        category: widget.work.kind == 'jav' ? 'japanese_adult' : '',
      );
      if (!mounted) return;
      _addActor(
        PersonRef(
          id: res.person.id,
          name: res.person.name,
          role: widget.work.kind == 'jav' ? 'actress' : 'actor',
        ),
      );
    } catch (e) {
      if (mounted) setState(() => _actorMsg = '新建演员失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _actorBusy = false);
    }
  }

  Future<void> _save() async {
    final body = <String, dynamic>{};
    for (final k in _c.keys) {
      final v = _c[k]!.text;
      if (v == _initial[k]) continue;
      if (k == 'year') {
        body[k] = v.trim().isEmpty ? 0 : int.tryParse(v.trim()) ?? 0;
      } else if (k == 'critic_rating') {
        body[k] = v.trim().isEmpty ? 0 : double.tryParse(v.trim()) ?? 0;
      } else {
        body[k] = v;
      }
    }
    final castIds = _cast.map((c) => c.id).toList();
    final initialIds = _initialCast.map((c) => c.id).toList();
    if (castIds.length != initialIds.length ||
        List.generate(castIds.length, (i) => castIds[i] != initialIds[i]).any((x) => x)) {
      body['person_ids'] = castIds;
    }
    if (body.isEmpty) {
      setState(() => _msg = '没有改动');
      return;
    }
    setState(() {
      _saving = true;
      _msg = '';
    });
    try {
      await widget.api.patchWork(widget.work.id, body);
      widget.onDone();
    } catch (e) {
      if (mounted) setState(() => _msg = friendlyError(e));
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: VelaColors.bg.withValues(alpha: 0.6),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: Colors.white12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          LayoutBuilder(
            builder: (context, constraints) {
              final twoCols = constraints.maxWidth > 720;
              final fields = [
                _field('标题', 'title'),
                _field('原名', 'original_title'),
                _field('番号', 'jav_number'),
                _field('年份', 'year'),
                _field('发行日期（YYYY-MM-DD）', 'release_date'),
                _field('评分（0-10）', 'critic_rating'),
                _field('制作商', 'maker'),
                _field('厂牌', 'label'),
                _field('导演', 'director'),
                _field('系列', 'series_name'),
              ];
              if (!twoCols) return Column(children: fields);
              return Wrap(
                spacing: 12,
                runSpacing: 10,
                children: [
                  for (final f in fields)
                    SizedBox(width: (constraints.maxWidth - 12) / 2, child: f),
                ],
              );
            },
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              const SizedBox(
                width: 120,
                child: Text(
                  '分类 family',
                  style: TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ),
              DropdownButton<String>(
                value: const [
                  '',
                  'censored',
                  'amateur',
                  'uncensored',
                  'fc2',
                  'western',
                ].contains(_c['release_family']!.text)
                    ? _c['release_family']!.text
                    : '',
                dropdownColor: VelaColors.surface2,
                underline: const SizedBox.shrink(),
                items: const [
                  DropdownMenuItem(value: '', child: Text('未设置')),
                  DropdownMenuItem(value: 'censored', child: Text('有码')),
                  DropdownMenuItem(value: 'amateur', child: Text('素人')),
                  DropdownMenuItem(value: 'uncensored', child: Text('无码')),
                  DropdownMenuItem(value: 'fc2', child: Text('FC2')),
                  DropdownMenuItem(value: 'western', child: Text('欧美')),
                ],
                onChanged: (v) => setState(
                  () => _c['release_family']!.text = v ?? '',
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          TextField(
            controller: _c['synopsis'],
            maxLines: 3,
            decoration: const InputDecoration(labelText: '简介'),
          ),
          const SizedBox(height: 10),
          const Text(
            '演员',
            style: TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: [
              for (final p in _cast)
                InputChip(
                  label: Text(p.name, style: const TextStyle(fontSize: 12)),
                  onDeleted: () => setState(
                    () => _cast.removeWhere((x) => x.id == p.id),
                  ),
                  visualDensity: VisualDensity.compact,
                ),
              if (_cast.isEmpty)
                const Padding(
                  padding: EdgeInsets.symmetric(vertical: 4),
                  child: Text(
                    '还没有演员',
                    style: TextStyle(fontSize: 11, color: VelaColors.dim),
                  ),
                ),
            ],
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _actorCtrl,
                  onChanged: (v) {
                    setState(() {});
                    _onActorQuery(v);
                  },
                  onSubmitted: (_) {
                    if (_actorResults.isNotEmpty) {
                      final p = _actorResults.first;
                      _addActor(
                        PersonRef(
                          id: p.id,
                          name: p.name,
                          role: widget.work.kind == 'jav' ? 'actress' : 'actor',
                        ),
                      );
                    } else {
                      _createActor();
                    }
                  },
                  style: const TextStyle(fontSize: 13),
                  decoration: const InputDecoration(
                    isDense: true,
                    hintText: '搜索现有演员，或输入名字新建…',
                  ),
                ),
              ),
              if (_actorCtrl.text.trim().isNotEmpty) ...[
                const SizedBox(width: 8),
                OutlinedButton(
                  onPressed: _actorBusy ? null : _createActor,
                  child: Text(_actorBusy ? '新建中…' : '新建演员'),
                ),
              ],
            ],
          ),
          if (_actorResults.isNotEmpty)
            Container(
              margin: const EdgeInsets.only(top: 6),
              constraints: const BoxConstraints(maxHeight: 180),
              decoration: BoxDecoration(
                color: VelaColors.bg,
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: VelaColors.line),
              ),
              child: ListView(
                shrinkWrap: true,
                children: [
                  for (final p in _actorResults)
                    ListTile(
                      dense: true,
                      visualDensity: VisualDensity.compact,
                      title: Text(p.name, style: const TextStyle(fontSize: 12)),
                      trailing: Text(
                        '${p.workCount} 部',
                        style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                      ),
                      onTap: () => _addActor(
                        PersonRef(
                          id: p.id,
                          name: p.name,
                          role: widget.work.kind == 'jav' ? 'actress' : 'actor',
                        ),
                      ),
                    ),
                ],
              ),
            ),
          if (_actorMsg.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(
                _actorMsg,
                style: TextStyle(fontSize: 12, color: Colors.red.shade300),
              ),
            ),
          const SizedBox(height: 10),
          Row(
            children: [
              FilledButton(
                onPressed: _saving ? null : _save,
                child: Text(_saving ? '保存中…' : '保存字段'),
              ),
              const SizedBox(width: 12),
              const Flexible(
                child: Text(
                  '修改过的字段会标记为用户所有，刮削不会覆盖',
                  style: TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ),
              if (_msg.isNotEmpty) ...[
                const SizedBox(width: 10),
                Text(
                  _msg,
                  style: TextStyle(fontSize: 12, color: Colors.red.shade300),
                ),
              ],
            ],
          ),
        ],
      ),
    );
  }

  Widget _field(String label, String key) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: const TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
          const SizedBox(height: 4),
          TextField(
            controller: _c[key],
            style: const TextStyle(fontSize: 13),
            decoration: const InputDecoration(isDense: true),
          ),
        ],
      ),
    );
  }
}

class _ScrapePanel extends StatefulWidget {
  const _ScrapePanel({
    required this.api,
    required this.workId,
    required this.kind,
    required this.title,
    required this.records,
    required this.onDone,
  });
  final ApiClient api;
  final int workId;
  final String kind;
  final String title;
  final List<ScrapeRecordRef> records;
  final VoidCallback onDone;

  @override
  State<_ScrapePanel> createState() => _ScrapePanelState();
}

class _ScrapePanelState extends State<_ScrapePanel> {
  List<dynamic> _sources = const [];
  String _source = '';
  final _urlCtrl = TextEditingController();
  String _msg = '';
  String _busy = '';
  Map<String, dynamic>? _preview;
  final Map<String, bool> _checked = {};

  @override
  void initState() {
    super.initState();
    _loadSources();
  }

  @override
  void dispose() {
    _urlCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadSources() async {
    try {
      final res = await widget.api.scrapeSources();
      if (!mounted) return;
      setState(() {
        _sources = (res is Map && res['items'] is List)
            ? res['items'] as List
            : const [];
      });
    } catch (_) {}
  }

  Future<void> _run({required bool useUrl}) async {
    setState(() {
      _busy = 'apply';
      _msg = '刮削中…';
    });
    try {
      final res = await widget.api.scrapeWork(
        widget.workId,
        url: useUrl ? _urlCtrl.text.trim() : '',
      );
      if (!mounted) return;
      final m = asMap(res);
      final status = asStr(m['status']);
      final sources = asMapList(m['sources'])
          .map((s) => '${asStr(s['source'])}: ${asStr(s['status'])}${asStr(s['error']).isNotEmpty ? '（${asStr(s['error'])}）' : ''}')
          .join('；');
      setState(() {
        if (status == 'ok') {
          final n = (m['fields'] is List) ? (m['fields'] as List).length : 0;
          _msg = '完成：已应用 $n 个字段${sources.isNotEmpty ? ' · $sources' : ''}';
        } else {
          _msg = '未生效：${status.isEmpty ? '未知状态' : status}${sources.isNotEmpty ? ' · $sources' : ''}';
        }
      });
      if (status == 'ok') widget.onDone();
    } catch (e) {
      if (mounted) setState(() => _msg = '失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = '');
    }
  }

  Future<void> _previewRun() async {
    setState(() {
      _busy = 'preview';
      _msg = '预览中…';
    });
    try {
      final res = await widget.api.scrapePreview(
        widget.workId,
        source: _source,
        url: _urlCtrl.text.trim(),
      );
      if (!mounted) return;
      final p = asMap(res);
      setState(() {
        _preview = p;
        _checked.clear();
        for (final f in asMapList(p['fields'])) {
          final key = asStr(f['key']);
          if (asBool(f['changed'])) _checked[key] = true;
        }
        _msg = asStr(p['status']) == 'ok'
            ? '预览完成：${asMapList(p['fields']).length} 个字段'
            : asStr(p['message']).isNotEmpty
            ? asStr(p['message'])
            : '预览状态：${asStr(p['status'])}';
      });
    } catch (e) {
      if (mounted) setState(() => _msg = '预览失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = '');
    }
  }

  Future<void> _applyPreview() async {
    final p = _preview;
    if (p == null || asStr(p['token']).isEmpty) return;
    final fields = <String>[];
    for (final f in asMapList(p['fields'])) {
      final key = asStr(f['key']);
      if (_checked[key] == true) fields.add(key);
    }
    if (fields.isEmpty) {
      setState(() => _msg = '至少勾选一个字段');
      return;
    }
    setState(() {
      _busy = 'apply';
      _msg = '应用中…';
    });
    try {
      final res = await widget.api.scrapeApply(
        widget.workId,
        asStr(p['token']),
        fields,
      );
      if (!mounted) return;
      final count = res is Map && res['fields'] is List
          ? (res['fields'] as List).length
          : fields.length;
      setState(() => _msg = '已应用 $count 个字段');
      widget.onDone();
    } catch (e) {
      if (mounted) setState(() => _msg = '应用失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = '');
    }
  }

  Future<void> _openManual() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (_) => ManualScrapeDialog(
        api: widget.api,
        workId: widget.workId,
        kind: widget.kind,
        initialQuery: widget.title,
      ),
    );
    if (ok == true && mounted) {
      setState(() => _msg = '已按所选条目刮削');
      widget.onDone();
    }
  }

  @override
  Widget build(BuildContext context) {
    final previewFields = _preview == null
        ? const <Map<String, dynamic>>[]
        : asMapList(_preview!['fields']);
    final previewSources = _preview == null
        ? const <Map<String, dynamic>>[]
        : asMapList(_preview!['sources']);
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Wrap(
            spacing: 8,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              const Text(
                '刮削记录',
                style: TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
              for (final r in widget.records)
                VelaTag('${r.source}: ${r.status}'),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              if (widget.kind == 'movie' || widget.kind == 'series')
                FilledButton(
                  onPressed: _busy.isNotEmpty ? null : _openManual,
                  style: FilledButton.styleFrom(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 8,
                    ),
                    visualDensity: VisualDensity.compact,
                  ),
                  child: const Text('按名称手动刮削…'),
                ),
              DropdownButton<String>(
                value: _source,
                dropdownColor: VelaColors.surface2,
                underline: const SizedBox.shrink(),
                style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                items: [
                  const DropdownMenuItem(value: '', child: Text('自动路由')),
                  for (final s in _sources)
                    DropdownMenuItem(
                      value: asStr(s['name']),
                      child: Text(asStr(s['name'])),
                    ),
                ],
                onChanged: (v) => setState(() => _source = v ?? ''),
              ),
              SizedBox(
                width: 280,
                child: TextField(
                  controller: _urlCtrl,
                  style: const TextStyle(fontSize: 12),
                  decoration: const InputDecoration(
                    isDense: true,
                    hintText: 'JavDB / JavBus 作品页 URL（可选）',
                  ),
                ),
              ),
              FilledButton(
                onPressed: _busy.isNotEmpty ? null : _previewRun,
                style: FilledButton.styleFrom(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 8,
                  ),
                  visualDensity: VisualDensity.compact,
                ),
                child: Text(_busy == 'preview' ? '预览中…' : '预览字段'),
              ),
              OutlinedButton(
                onPressed: _busy.isNotEmpty || _urlCtrl.text.trim().isEmpty
                    ? null
                    : () => _run(useUrl: true),
                child: const Text('链接刮削'),
              ),
              OutlinedButton(
                onPressed: _busy.isNotEmpty ? null : () => _run(useUrl: false),
                child: const Text('重新刮削'),
              ),
              if (_msg.isNotEmpty)
                Text(
                  _msg,
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
            ],
          ),
          if (_preview != null) ...[
            const SizedBox(height: 12),
            Container(
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(
                color: VelaColors.bg.withValues(alpha: 0.6),
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: Colors.white12),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Wrap(
                    spacing: 8,
                    runSpacing: 4,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      const Text(
                        '手动刮削预览',
                        style: TextStyle(
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      for (final s in previewSources)
                        VelaTag('${asStr(s['source'])}: ${asStr(s['status'])}'),
                      if (asStr(_preview!['token']).isNotEmpty) ...[
                        TextButton(
                          onPressed: () => setState(() {
                            _checked.clear();
                            for (final f in previewFields) {
                              _checked[asStr(f['key'])] = asBool(f['changed']);
                            }
                          }),
                          child: const Text('只勾变更'),
                        ),
                        TextButton(
                          onPressed: () => setState(() {
                            for (final f in previewFields) {
                              _checked[asStr(f['key'])] = true;
                            }
                          }),
                          child: const Text('全选'),
                        ),
                        FilledButton(
                          onPressed: _busy.isNotEmpty ? null : _applyPreview,
                          child: Text(
                            '应用勾选（${previewFields.where((f) => _checked[asStr(f['key'])] == true).length}）',
                          ),
                        ),
                      ],
                    ],
                  ),
                  if (previewFields.isEmpty)
                    Text(
                      asStr(_preview!['message']).isNotEmpty
                          ? asStr(_preview!['message'])
                          : '没有可预览的字段',
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.muted,
                      ),
                    )
                  else
                    ConstrainedBox(
                      constraints: const BoxConstraints(maxHeight: 320),
                      child: SingleChildScrollView(
                        child: Column(
                          children: [
                            for (final f in previewFields)
                              InkWell(
                                onTap: () => setState(() {
                                  final k = asStr(f['key']);
                                  _checked[k] = !(_checked[k] == true);
                                }),
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    vertical: 4,
                                  ),
                                  child: Row(
                                    children: [
                                      Checkbox(
                                        value:
                                            _checked[asStr(f['key'])] == true,
                                        onChanged: (v) => setState(() {
                                          _checked[asStr(f['key'])] =
                                              v == true;
                                        }),
                                        visualDensity: VisualDensity.compact,
                                      ),
                                      SizedBox(
                                        width: 110,
                                        child: Text(
                                          asStr(f['key']),
                                          style: const TextStyle(
                                            fontSize: 11,
                                            color: VelaColors.muted,
                                          ),
                                        ),
                                      ),
                                      Expanded(
                                        child: Text(
                                          _fmtPreview(f['current']),
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: const TextStyle(
                                            fontSize: 11,
                                            color: VelaColors.dim,
                                            decoration:
                                                TextDecoration.lineThrough,
                                          ),
                                        ),
                                      ),
                                      const Padding(
                                        padding: EdgeInsets.symmetric(
                                          horizontal: 6,
                                        ),
                                        child: Text('→'),
                                      ),
                                      Expanded(
                                        child: Text(
                                          _fmtPreview(f['proposed']),
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: TextStyle(
                                            fontSize: 11,
                                            color: asBool(f['changed'])
                                                ? VelaColors.fg
                                                : VelaColors.muted,
                                          ),
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                          ],
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }

  String _fmtPreview(dynamic v) {
    if (v == null || '$v'.isEmpty) return '（空）';
    if (v is List) {
      return v.isEmpty ? '（空）' : v.map((e) => '$e').join('、');
    }
    if (v is Map) return '$v';
    return '$v';
  }
}

class _RenameDialog extends StatefulWidget {
  const _RenameDialog({required this.api, required this.file});
  final ApiClient api;
  final MediaFileRef file;

  @override
  State<_RenameDialog> createState() => _RenameDialogState();
}

class _RenameDialogState extends State<_RenameDialog> {
  late final TextEditingController _ctrl;
  bool _busy = false;
  String _err = '';

  @override
  void initState() {
    super.initState();
    _ctrl = TextEditingController(text: widget.file.fileName);
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final next = _ctrl.text.trim();
    if (next.isEmpty) {
      setState(() => _err = '文件名不能为空');
      return;
    }
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      final res = await widget.api.renameFile(widget.file.id, next);
      if (mounted) Navigator.of(context).pop(res);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: const Text('重命名媒体文件', style: TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 420,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '${widget.file.relativePath} · 扩展名不可修改',
              style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _ctrl,
              autofocus: true,
              onSubmitted: (_) => _submit(),
              decoration: const InputDecoration(labelText: '文件名'),
            ),
            if (_err.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  _err,
                  style: TextStyle(fontSize: 12, color: Colors.red.shade300),
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: Text(_busy ? '保存中…' : '确认改名'),
        ),
      ],
    );
  }
}

class _DeleteDialog extends StatefulWidget {
  const _DeleteDialog({required this.api, required this.file});
  final ApiClient api;
  final MediaFileRef file;

  @override
  State<_DeleteDialog> createState() => _DeleteDialogState();
}

class _DeleteDialogState extends State<_DeleteDialog> {
  bool _busy = false;
  String _err = '';

  Future<void> _submit() async {
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      final workDeleted = await widget.api.deleteFile(widget.file.id);
      if (mounted) {
        Navigator.of(context).pop(workDeleted ? 'work_deleted' : 'ok');
      }
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: const Text('删除媒体文件', style: TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 440,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              widget.file.relativePath,
              style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            Text(
              '将删除「${widget.file.fileName}」（${formatBytes(widget.file.sizeBytes)}）。115 文件会进入回收站，本地文件直接删除且不可恢复；这是该作品最后一个文件时，作品记录（含刮削资料、标签、封面）一并删除。',
              style: TextStyle(
                fontSize: 12,
                height: 1.6,
                color: Colors.red.shade200,
              ),
            ),
            if (_err.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  _err,
                  style: TextStyle(fontSize: 12, color: Colors.red.shade300),
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          style: FilledButton.styleFrom(backgroundColor: Colors.red.shade700),
          onPressed: _busy ? null : _submit,
          child: Text(_busy ? '删除中…' : '确认删除'),
        ),
      ],
    );
  }
}

class _MoveDialog extends StatefulWidget {
  const _MoveDialog({required this.api, required this.file});
  final ApiClient api;
  final MediaFileRef file;

  @override
  State<_MoveDialog> createState() => _MoveDialogState();
}

class _MoveDialogState extends State<_MoveDialog> {
  List<Library> _all = const [];
  int _targetId = 0;
  bool _loadingLibs = true;
  List<Map<String, dynamic>> _dirs = const [];
  bool _browseLoading = false;
  String? _browseErr;
  final List<({String cid, String name})> _cidStack = [];
  String _path = '';
  final _filterCtrl = TextEditingController();
  bool _busy = false;
  String _err = '';

  @override
  void initState() {
    super.initState();
    _targetId = widget.file.libraryId;
    _loadLibs();
  }

  @override
  void dispose() {
    _filterCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadLibs() async {
    try {
      final libs = await widget.api.libraries();
      if (!mounted) return;
      setState(() {
        _all = libs;
        _loadingLibs = false;
      });
      _resetTarget();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loadingLibs = false;
        _err = friendlyError(e);
      });
    }
  }

  Library? get _target {
    for (final l in _all) {
      if (l.id == _targetId) return l;
    }
    return null;
  }

  void _resetTarget() {
    final t = _target;
    _cidStack.clear();
    _path = '';
    _dirs = const [];
    if (t != null && t.source == '115' && t.rootCid.isNotEmpty) {
      _cidStack.add((cid: t.rootCid, name: t.name));
      _browse();
    } else if (t != null) {
      _browse();
    }
  }

  Future<void> _browse() async {
    final t = _target;
    if (t == null) return;
    setState(() {
      _browseLoading = true;
      _browseErr = null;
    });
    try {
      dynamic res;
      if (t.source == '115') {
        final cid = _cidStack.isEmpty ? '' : _cidStack.last.cid;
        if (cid.isEmpty) {
          setState(() {
            _browseLoading = false;
            _dirs = const [];
          });
          return;
        }
        res = await widget.api.browse115(cid);
      } else {
        res = await widget.api.browseFs(t.id, _path);
      }
      if (!mounted) return;
      final map = asMap(res);
      final raw = map['dirs'];
      final dirs = <Map<String, dynamic>>[];
      if (raw is List) {
        for (final d in raw) {
          if (d is Map) {
            dirs.add({
              'key': t.source == '115' ? asStr(d['id']) : asStr(d),
              'name': t.source == '115' ? asStr(d['name']) : asStr(d),
            });
          } else {
            dirs.add({'key': asStr(d), 'name': asStr(d)});
          }
        }
      }
      setState(() {
        _dirs = dirs;
        _browseLoading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _browseErr = friendlyError(e);
        _browseLoading = false;
      });
    }
  }

  Future<void> _createFolder() async {
    final name = _filterCtrl.text.trim();
    final t = _target;
    if (name.isEmpty || t == null) return;
    try {
      await widget.api.createFolder(
        libraryId: t.id,
        parentCid: t.source == '115'
            ? (_cidStack.isEmpty ? null : _cidStack.last.cid)
            : null,
        parentPath: t.source == '115' ? null : _path,
        name: name,
      );
      _filterCtrl.clear();
      await _browse();
    } catch (e) {
      if (mounted) setState(() => _err = '新建文件夹失败：${friendlyError(e)}');
    }
  }

  List<Map<String, dynamic>> get _visibleDirs {
    final q = _filterCtrl.text.trim().toLowerCase();
    if (q.isEmpty) return _dirs;
    return _dirs.where((d) => asStr(d['name']).toLowerCase().contains(q)).toList();
  }

  Future<void> _submit() async {
    final t = _target;
    if (t == null) {
      setState(() => _err = '请选择目标媒体库');
      return;
    }
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      if (t.source == '115') {
        if (_cidStack.isEmpty) throw ApiException(0, '115 媒体库缺少 root_cid');
        await widget.api.moveFile(
          widget.file.id,
          targetLibraryId: t.id,
          targetCid: _cidStack.last.cid,
        );
      } else {
        await widget.api.moveFile(
          widget.file.id,
          targetLibraryId: t.id,
          targetPath: _path,
        );
      }
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final sourceLib = _all
        .where((l) => l.id == widget.file.libraryId)
        .firstOrNull;
    final targets = sourceLib == null
        ? _all
        : _all.where((l) => l.source == sourceLib.source).toList();
    final t = _target;
    final crumbs = t == null
        ? <({String cid, String name})>[]
        : t.source == '115'
        ? _cidStack
        : [
            (cid: '', name: t.name),
            ..._path
                .split('/')
                .where((e) => e.isNotEmpty)
                .toList()
                .asMap()
                .entries
                .map((e) => (cid: e.value, name: e.value)),
          ];
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: const Text('移动媒体文件', style: TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 560,
        child: _loadingLibs
            ? const Padding(
                padding: EdgeInsets.all(24),
                child: Center(child: CircularProgressIndicator()),
              )
            : Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '${widget.file.fileName} · ${formatBytes(widget.file.sizeBytes)}',
                    style: const TextStyle(
                      fontSize: 11,
                      color: VelaColors.muted,
                    ),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<int>(
                    initialValue: _targetId == 0 ? null : _targetId,
                    decoration: const InputDecoration(labelText: '目标媒体库'),
                    dropdownColor: VelaColors.surface2,
                    items: [
                      for (final l in targets)
                        DropdownMenuItem(
                          value: l.id,
                          child: Text('${l.name}（${l.source}）'),
                        ),
                    ],
                    onChanged: (v) {
                      if (v == null) return;
                      setState(() => _targetId = v);
                      _resetTarget();
                    },
                  ),
                  if (t != null) ...[
                    const SizedBox(height: 10),
                    Container(
                      padding: const EdgeInsets.all(10),
                      decoration: BoxDecoration(
                        color: VelaColors.bg.withValues(alpha: 0.7),
                        borderRadius: BorderRadius.circular(8),
                        border: Border.all(color: Colors.white12),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Wrap(
                            spacing: 4,
                            runSpacing: 4,
                            crossAxisAlignment: WrapCrossAlignment.center,
                            children: [
                              for (var i = 0; i < crumbs.length; i++) ...[
                                if (i > 0)
                                  const Icon(
                                    Icons.chevron_right,
                                    size: 13,
                                    color: VelaColors.dim,
                                  ),
                                InkWell(
                                  onTap: () {
                                    if (t.source == '115') {
                                      setState(
                                        () => _cidStack.removeRange(
                                          i + 1,
                                          _cidStack.length,
                                        ),
                                      );
                                    } else if (i == 0) {
                                      setState(() => _path = '');
                                    } else {
                                      final parts = _path.split('/');
                                      setState(
                                        () => _path = parts.take(i).join('/'),
                                      );
                                    }
                                    _browse();
                                  },
                                  child: Text(
                                    crumbs[i].name,
                                    style: TextStyle(
                                      fontSize: 11,
                                      color: i == crumbs.length - 1
                                          ? VelaColors.fg
                                          : VelaColors.muted,
                                    ),
                                  ),
                                ),
                              ],
                              if (t.source == '115' && t.rootCid.isEmpty)
                                Text(
                                  '该库没有 root_cid',
                                  style: TextStyle(
                                    fontSize: 11,
                                    color: Colors.red.shade300,
                                  ),
                                ),
                            ],
                          ),
                          const SizedBox(height: 6),
                          Container(
                            height: 180,
                            decoration: BoxDecoration(
                              color: VelaColors.surface,
                              borderRadius: BorderRadius.circular(6),
                              border: Border.all(color: Colors.white10),
                            ),
                            child: _browseLoading
                                ? const Center(
                                    child: SizedBox(
                                      width: 18,
                                      height: 18,
                                      child: CircularProgressIndicator(
                                        strokeWidth: 2,
                                      ),
                                    ),
                                  )
                                : _browseErr != null
                                ? Center(
                                    child: Text(
                                      _browseErr!,
                                      style: TextStyle(
                                        fontSize: 12,
                                        color: Colors.red.shade300,
                                      ),
                                    ),
                                  )
                                : _visibleDirs.isEmpty
                                ? Center(
                                    child: Text(
                                      _filterCtrl.text.trim().isEmpty
                                          ? '当前文件夹内没有子文件夹'
                                          : '没有匹配「${_filterCtrl.text.trim()}」的文件夹，可点右侧新建',
                                      style: const TextStyle(
                                        fontSize: 12,
                                        color: VelaColors.dim,
                                      ),
                                    ),
                                  )
                                : ListView(
                                    children: [
                                      for (final d in _visibleDirs)
                                        ListTile(
                                          dense: true,
                                          leading: const Icon(
                                            Icons.folder,
                                            size: 18,
                                            color: Colors.amber,
                                          ),
                                          title: Text(
                                            asStr(d['name']),
                                            style: const TextStyle(
                                              fontSize: 12,
                                            ),
                                          ),
                                          onTap: () {
                                            _filterCtrl.clear();
                                            if (t.source == '115') {
                                              setState(
                                                () => _cidStack.add(
                                                  (
                                                    cid: asStr(d['key']),
                                                    name: asStr(d['name']),
                                                  ),
                                                ),
                                              );
                                            } else {
                                              setState(
                                                () => _path = _path.isEmpty
                                                    ? asStr(d['name'])
                                                    : '$_path/${asStr(d['name'])}',
                                              );
                                            }
                                            _browse();
                                          },
                                        ),
                                    ],
                                  ),
                          ),
                          const SizedBox(height: 6),
                          Row(
                            children: [
                              Expanded(
                                child: TextField(
                                  controller: _filterCtrl,
                                  style: const TextStyle(fontSize: 12),
                                  decoration: const InputDecoration(
                                    isDense: true,
                                    prefixIcon: Icon(Icons.search, size: 15),
                                    hintText: '搜索文件夹，或输入名称新建…',
                                  ),
                                  onChanged: (_) => setState(() {}),
                                  onSubmitted: (_) {
                                    final q = _filterCtrl.text.trim().toLowerCase();
                                    final exact = _dirs.where((d) => asStr(d['name']).toLowerCase() == q).firstOrNull;
                                    if (exact != null) {
                                      _filterCtrl.clear();
                                      if (t.source == '115') {
                                        setState(() => _cidStack.add((cid: asStr(exact['key']), name: asStr(exact['name']))));
                                      } else {
                                        setState(() => _path = _path.isEmpty ? asStr(exact['name']) : '$_path/${asStr(exact['name'])}');
                                      }
                                      _browse();
                                    } else {
                                      _createFolder();
                                    }
                                  },
                                ),
                              ),
                              const SizedBox(width: 6),
                              OutlinedButton(
                                onPressed: _filterCtrl.text.trim().isEmpty ? null : _createFolder,
                                child: const Text('新建'),
                              ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ],
                  if (_err.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(top: 8),
                      child: Text(
                        _err,
                        style: TextStyle(
                          fontSize: 12,
                          color: Colors.red.shade300,
                        ),
                      ),
                    ),
                ],
              ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _busy || t == null ? null : _submit,
          child: Text(_busy ? '移动中…' : '移动到此处'),
        ),
      ],
    );
  }
}

class ManualScrapeDialog extends StatefulWidget {
  const ManualScrapeDialog({
    required this.api,
    required this.workId,
    required this.kind,
    required this.initialQuery,
  });

  final ApiClient api;
  final int workId;
  final String kind;
  final String initialQuery;

  @override
  State<ManualScrapeDialog> createState() => ManualScrapeDialogState();
}

class ManualScrapeDialogState extends State<ManualScrapeDialog> {
  late final TextEditingController _ctrl;
  List<Map<String, dynamic>> _items = const [];
  bool _busy = false;
  String _picking = '';
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _ctrl = TextEditingController(text: widget.initialQuery.trim());
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _search() async {
    final q = _ctrl.text.trim();
    if (q.isEmpty) {
      setState(() => _msg = '请输入片名或剧名');
      return;
    }
    setState(() {
      _busy = true;
      _msg = '搜索中…';
      _items = const [];
    });
    try {
      final res = await widget.api.scrapeSearch(widget.workId, q);
      if (!mounted) return;
      final m = asMap(res);
      final items = asMapList(m['items']);
      final failed = asMapList(
        m['sources'],
      ).where((s) => asStr(s['status']) != 'ok').toList();
      setState(() {
        _items = items;
        _msg = items.isNotEmpty
            ? '找到 ${items.length} 个候选，点击选择'
            : failed.isNotEmpty
            ? '没有结果（${failed.map((s) => '${asStr(s['source'])}: ${asStr(s['status'])}').join('；')}）'
            : '没有找到匹配的结果';
      });
    } catch (e) {
      if (mounted) setState(() => _msg = '搜索失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pick(Map<String, dynamic> c) async {
    final source = asStr(c['source']);
    final id = asStr(c['id']);
    setState(() {
      _picking = '$source:$id';
      _msg = '刮削中…';
    });
    try {
      await widget.api.scrapeCandidate(widget.workId, source, id);
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) {
        setState(() {
          _picking = '';
          _msg = '刮削失败：${friendlyError(e)}';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: Text(
        widget.kind == 'series' ? '手动刮削剧集' : '手动刮削电影',
        style: const TextStyle(fontSize: 16),
      ),
      content: SizedBox(
        width: 560,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              '输入剧名 / 片名搜索，选一个匹配的条目',
              style: TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _ctrl,
                    autofocus: true,
                    onSubmitted: (_) {
                      if (!_busy) _search();
                    },
                    decoration: const InputDecoration(
                      isDense: true,
                      hintText: '片名 / 剧名',
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                FilledButton(
                  onPressed: _busy ? null : _search,
                  child: Text(_busy ? '搜索中…' : '搜索'),
                ),
              ],
            ),
            if (_msg.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  _msg,
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ),
            if (_items.isNotEmpty)
              ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 380),
                child: SingleChildScrollView(
                  child: Column(
                    children: [
                      for (final c in _items)
                        InkWell(
                          onTap: _picking.isNotEmpty ? null : () => _pick(c),
                          child: Padding(
                            padding: const EdgeInsets.symmetric(vertical: 6),
                            child: Row(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                _ManualCandidatePoster(
                                  url: asStr(c['poster_url']),
                                ),
                                const SizedBox(width: 10),
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment:
                                        CrossAxisAlignment.start,
                                    children: [
                                      Row(
                                        children: [
                                          Expanded(
                                            child: Text(
                                              asStr(c['title']),
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: const TextStyle(
                                                fontSize: 13,
                                                fontWeight: FontWeight.w600,
                                              ),
                                            ),
                                          ),
                                          if (asInt(c['year']) > 0)
                                            Padding(
                                              padding: const EdgeInsets.only(
                                                left: 6,
                                              ),
                                              child: Text(
                                                '${asInt(c['year'])}',
                                                style: const TextStyle(
                                                  fontSize: 12,
                                                  color: VelaColors.muted,
                                                ),
                                              ),
                                            ),
                                          const SizedBox(width: 6),
                                          VelaTag(asStr(c['source'])),
                                          if (_picking ==
                                              '${asStr(c['source'])}:${asStr(c['id'])}')
                                            const Padding(
                                              padding: EdgeInsets.only(
                                                left: 6,
                                              ),
                                              child: SizedBox(
                                                width: 12,
                                                height: 12,
                                                child:
                                                    CircularProgressIndicator(
                                                      strokeWidth: 2,
                                                    ),
                                              ),
                                            ),
                                        ],
                                      ),
                                      if (asStr(c['overview']).isNotEmpty)
                                        Padding(
                                          padding: const EdgeInsets.only(
                                            top: 2,
                                          ),
                                          child: Text(
                                            asStr(c['overview']),
                                            maxLines: 2,
                                            overflow: TextOverflow.ellipsis,
                                            style: const TextStyle(
                                              fontSize: 11,
                                              color: VelaColors.muted,
                                              height: 1.3,
                                            ),
                                          ),
                                        ),
                                    ],
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
      ],
    );
  }
}

class _ManualCandidatePoster extends StatelessWidget {
  const _ManualCandidatePoster({required this.url});
  final String url;

  @override
  Widget build(BuildContext context) {
    const placeholder = SizedBox(
      width: 44,
      height: 62,
      child: DecoratedBox(
        decoration: BoxDecoration(color: VelaColors.surface2),
      ),
    );
    if (url.isEmpty) return placeholder;
    return ClipRRect(
      borderRadius: BorderRadius.circular(4),
      child: Image.network(
        url,
        width: 44,
        height: 62,
        fit: BoxFit.cover,
        errorBuilder: (_, _, _) => placeholder,
      ),
    );
  }
}

/// 用户维度：收藏 / 已看 / 我的评分（5 颗星，点击评分、再点同一颗取消）。
class _UserDimsRow extends StatefulWidget {
  const _UserDimsRow({
    required this.api,
    required this.workId,
    required this.isFavorite,
    required this.isWatched,
    required this.userRating,
    required this.onChanged,
  });

  final ApiClient api;
  final int workId;
  final int isFavorite;
  final int isWatched;
  final int userRating;
  final VoidCallback onChanged;

  @override
  State<_UserDimsRow> createState() => _UserDimsRowState();
}

class _UserDimsRowState extends State<_UserDimsRow> {
  bool _busy = false;

  Future<void> _patch(Map<String, dynamic> body) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.api.patchWork(widget.workId, body);
      widget.onChanged();
    } catch (_) {
      // keep previous state on failure
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _chip(String label, bool on, VoidCallback onTap, {Color? color}) {
    return InkWell(
      onTap: _busy ? null : onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
        decoration: BoxDecoration(
          color: on ? (color ?? VelaColors.accent).withValues(alpha: 0.12) : null,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: on
                ? (color ?? VelaColors.accent).withValues(alpha: 0.5)
                : VelaColors.line,
          ),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            color: on ? (color ?? VelaColors.accent) : VelaColors.muted,
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final fav = widget.isFavorite != 0;
    final watched = widget.isWatched != 0;
    final rating = widget.userRating;
    return Wrap(
      spacing: 8,
      runSpacing: 6,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        _chip(
          fav ? '★ 已收藏' : '☆ 收藏',
          fav,
          () => _patch({'is_favorite': !fav}),
          color: Colors.amber,
        ),
        _chip(
          watched ? '✓ 已看' : '标记已看',
          watched,
          () => _patch({'is_watched': !watched}),
          color: const Color(0xFF34D399),
        ),
        Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text(
              '我的评分',
              style: TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
            const SizedBox(width: 4),
            Tooltip(
              message: '点击星星评分，再点同一颗星取消',
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  for (var n = 1; n <= 5; n++)
                    InkWell(
                      onTap: _busy
                          ? null
                          : () => _patch({'user_rating': rating == n ? 0 : n}),
                      borderRadius: BorderRadius.circular(999),
                      child: Padding(
                        padding: const EdgeInsets.all(2),
                        child: Icon(
                          Icons.star,
                          size: 18,
                          color: n <= rating ? Colors.amber : VelaColors.dim,
                        ),
                      ),
                    ),
                ],
              ),
            ),
            if (rating > 0)
              Text(
                '$rating 星',
                style: const TextStyle(fontSize: 11, color: VelaColors.dim),
              ),
          ],
        ),
      ],
    );
  }
}

/// 高潮次数按键（对照 SakuraMedia/Peach）：左键 +1，右键 -1，范围 0-10。
class _ClimaxButton extends StatefulWidget {
  const _ClimaxButton({
    required this.api,
    required this.workId,
    required this.value,
    required this.onChanged,
  });

  final ApiClient api;
  final int workId;
  final int value;
  final VoidCallback onChanged;

  @override
  State<_ClimaxButton> createState() => _ClimaxButtonState();
}

class _ClimaxButtonState extends State<_ClimaxButton> {
  bool _busy = false;

  Future<void> _bump(int delta) async {
    if (_busy) return;
    final next = (widget.value + delta).clamp(0, 10);
    if (next == widget.value) return;
    setState(() => _busy = true);
    try {
      await widget.api.patchWork(widget.workId, {'climax_count': next});
      widget.onChanged();
    } catch (_) {
      // 保存失败保持原值
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: '左键 +1 · 右键 -1',
      child: GestureDetector(
        onTap: () => _bump(1),
        onSecondaryTap: () => _bump(-1),
        child: Container(
          height: 36,
          padding: const EdgeInsets.symmetric(horizontal: 12),
          decoration: BoxDecoration(
            color: VelaColors.accent.withValues(alpha: 0.12),
            borderRadius: BorderRadius.circular(999),
            border: Border.all(color: VelaColors.accent.withValues(alpha: 0.35)),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Text('高潮次数', style: TextStyle(fontSize: 12)),
              const SizedBox(width: 6),
              Text(
                '${widget.value}',
                style: const TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w700,
                  color: VelaColors.accent,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// 无码破解标签开关：点击在 enable / disable 之间切换（固定在最左边）。
class _DecrackToggle extends StatefulWidget {
  const _DecrackToggle({
    required this.api,
    required this.workId,
    required this.active,
    required this.onChanged,
  });

  final ApiClient api;
  final int workId;
  final bool active;
  final VoidCallback onChanged;

  @override
  State<_DecrackToggle> createState() => _DecrackToggleState();
}

class _DecrackToggleState extends State<_DecrackToggle> {
  bool _busy = false;

  Future<void> _toggle() async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await widget.api.mutateWorkTag(
        widget.workId,
        tag: '无码破解',
        add: !widget.active,
      );
      widget.onChanged();
    } catch (_) {
      // 失败保持原状态
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final active = widget.active;
    return InkWell(
      onTap: _toggle,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: active ? VelaColors.accent.withValues(alpha: 0.15) : null,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: active
                ? VelaColors.accent.withValues(alpha: 0.6)
                : VelaColors.line,
          ),
        ),
        child: Text(
          '无码破解',
          style: TextStyle(
            fontSize: 12,
            color: active ? VelaColors.accent : VelaColors.dim,
          ),
        ),
      ),
    );
  }
}
