import 'package:flutter/material.dart';

import '../api.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'folders_page.dart';
import 'library_page.dart';
import 'work_page.dart';

class CategoryPage extends StatefulWidget {
  const CategoryPage({
    super.key,
    required this.api,
    required this.libraryId,
    required this.categoryPath,
    this.libraryName = '',
  });

  final ApiClient api;
  final int libraryId;
  final String categoryPath;
  final String libraryName;

  @override
  State<CategoryPage> createState() => _CategoryPageState();
}

class _CategoryPageState extends State<CategoryPage> {
  CategoryResult? _data;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final data = await widget.api.category(
        widget.libraryId,
        widget.categoryPath,
      );
      if (!mounted) return;
      setState(() {
        _data = data;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = friendlyError(e);
        _loading = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final cat = _data?.category;
    return Scaffold(
      body: Column(
        children: [
          VelaHeader(
            title: cat?.label.isNotEmpty == true
                ? cat!.label
                : widget.categoryPath,
            subtitle: widget.libraryName.isEmpty ? null : widget.libraryName,
            leading: const VelaBackButton(),
          ),
          Expanded(
            child: _loading
                ? const Center(child: CircularProgressIndicator())
                : _error != null
                ? ErrorRetry(message: _error!, onRetry: _load)
                : _buildBody(),
          ),
        ],
      ),
    );
  }

  Widget _buildBody() {
    final data = _data;
    if (data == null) return const SizedBox.shrink();
    final cat = data.category;
    final series = data.series;
    final movies = data.movies;
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            OutlinedButton.icon(
              onPressed: () => Navigator.of(context).maybePop(),
              icon: const Icon(Icons.arrow_back, size: 15),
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
            const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
            if (widget.libraryId > 0)
              InkWell(
                onTap: () => Navigator.of(context).push(
                  MaterialPageRoute<void>(
                    builder: (_) => LibraryPage(
                      api: widget.api,
                      library: Library(
                        id: widget.libraryId,
                        name: widget.libraryName,
                        kind: '',
                        source: '',
                        videoCount: 0,
                        matchedCount: 0,
                        unmatchedCount: 0,
                      ),
                    ),
                  ),
                ),
                child: Text(
                  widget.libraryName.isEmpty ? '媒体库' : widget.libraryName,
                  style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                ),
              )
            else
              Text(
                widget.libraryName.isEmpty ? '媒体库' : widget.libraryName,
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
            Text(
              cat?.label ?? widget.categoryPath,
              style: const TextStyle(fontSize: 12, color: VelaColors.fg),
            ),
          ],
        ),
        const SizedBox(height: 12),
        Row(
          crossAxisAlignment: CrossAxisAlignment.end,
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    widget.libraryName.isEmpty ? '媒体库' : widget.libraryName,
                    style: const TextStyle(
                      fontSize: 11,
                      letterSpacing: 1.4,
                      color: VelaColors.dim,
                    ),
                  ),
                  const SizedBox(height: 4),
                  Text(
                    cat?.label ?? widget.categoryPath,
                    style: const TextStyle(
                      fontSize: 26,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 4),
                  Text(
                    cat?.kind == 'series'
                        ? '${series.length} 部剧集 · ${cat?.episodeCount ?? 0} 集'
                        : '${cat?.workCount ?? data.total} 部影片',
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ],
              ),
            ),
            OutlinedButton.icon(
              onPressed: () {
                Navigator.of(context).push(
                  MaterialPageRoute<void>(
                    builder: (_) => FoldersPage(
                      api: widget.api,
                      initialLibraryId: widget.libraryId,
                      initialPath: widget.categoryPath,
                      initialWorksMode: false,
                    ),
                  ),
                );
              },
              icon: const Icon(Icons.folder_open, size: 16),
              label: const Text('目录结构'),
              style: OutlinedButton.styleFrom(
                visualDensity: VisualDensity.compact,
              ),
            ),
          ],
        ),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (series.isEmpty && movies.isEmpty)
          const Padding(
            padding: EdgeInsets.all(40),
            child: Center(
              child: Text(
                '这个分类里还没有内容',
                style: TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else ...[
          if (series.isNotEmpty)
            _SeriesGrid(api: widget.api, items: series),
          if (movies.isNotEmpty) ...[
            if (series.isNotEmpty)
              SectionTitle('电影', hint: '${movies.length} 部电影'),
            PosterGrid(
              api: widget.api,
              items: movies,
              shrinkWrap: true,
              padding: EdgeInsets.zero,
              onTap: (w) => _openWork(w.id, w.title),
            ),
          ],
        ],
      ],
    );
  }

  void _openWork(int id, String title, {bool autoplay = false}) {
    Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => WorkDetailPage(
          api: widget.api,
          workId: id,
          title: title,
          autoplay: autoplay,
        ),
      ),
    );
  }
}

class _SeriesGrid extends StatelessWidget {
  const _SeriesGrid({required this.api, required this.items});
  final ApiClient api;
  final List<SeriesCard> items;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        const spacing = 14.0;
        final cols = ((constraints.maxWidth + spacing) / (150 + spacing))
            .floor()
            .clamp(2, 12);
        final width = (constraints.maxWidth - spacing * (cols - 1)) / cols;
        return Padding(
          padding: const EdgeInsets.only(top: 16, bottom: 8),
          child: Wrap(
            spacing: spacing,
            runSpacing: 18,
            children: [
              for (final s in items)
                SizedBox(
                  width: width,
                  child: _SeriesCardView(api: api, series: s),
                ),
            ],
          ),
        );
      },
    );
  }
}

class _SeriesCardView extends StatelessWidget {
  const _SeriesCardView({required this.api, required this.series});
  final ApiClient api;
  final SeriesCard series;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: () {
        Navigator.of(context).push(
          MaterialPageRoute<void>(
            builder: (_) =>
                SeriesPage(api: api, seriesId: series.id, title: series.title),
          ),
        );
      },
      borderRadius: BorderRadius.circular(4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          AspectRatio(
            aspectRatio: 2 / 3,
            child: ClipRRect(
              borderRadius: BorderRadius.circular(4),
              child: Stack(
                fit: StackFit.expand,
                children: [
                  VelaImage(
                    api: api,
                    url: series.poster,
                    width: 300,
                    placeholderIcon: Icons.tv_outlined,
                  ),
                  Positioned(
                    left: 6,
                    bottom: 6,
                    child: Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 6,
                        vertical: 2,
                      ),
                      decoration: BoxDecoration(
                        color: Colors.black.withValues(alpha: 0.75),
                        borderRadius: BorderRadius.circular(4),
                      ),
                      child: Text(
                        '${series.seasonCount} 季 · ${series.episodeCount} 集',
                        style: const TextStyle(
                          fontSize: 11,
                          color: VelaColors.fg,
                        ),
                      ),
                    ),
                  ),
                  if (series.rating > 0)
                    Positioned(
                      right: 6,
                      top: 6,
                      child: Tooltip(
                        message:
                            '${ratingSourceLabel(series.ratingSource)} · ${series.rating.toStringAsFixed(1)} / ${ratingScale(series.ratingSource)}',
                        child: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 5,
                          vertical: 2,
                        ),
                        decoration: BoxDecoration(
                          color: Colors.black.withValues(alpha: 0.75),
                          borderRadius: BorderRadius.circular(4),
                        ),
                        child: Text(
                          '★ ${series.rating.toStringAsFixed(1)}',
                          style: const TextStyle(
                            fontSize: 11,
                            color: Colors.amber,
                          ),
                        ),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 6),
          Text(
            series.title,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w500),
          ),
          Text(
            [
              if (series.year > 0) '${series.year}',
              '剧集',
            ].join(' · '),
            style: const TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
        ],
      ),
    );
  }
}

class SeriesPage extends StatefulWidget {
  const SeriesPage({
    super.key,
    required this.api,
    required this.seriesId,
    this.title = '',
  });

  final ApiClient api;
  final int seriesId;
  final String title;

  @override
  State<SeriesPage> createState() => _SeriesPageState();
}

class _SeriesPageState extends State<SeriesPage> {
  SeriesDetail? _series;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final s = await widget.api.series(widget.seriesId);
      if (!mounted) return;
      setState(() {
        _series = s;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = friendlyError(e);
        _loading = false;
      });
    }
  }

  Future<void> _openScrapeDialog() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (_) => ManualScrapeDialog(
        api: widget.api,
        workId: widget.seriesId,
        kind: 'series',
        initialQuery: _series?.title.isNotEmpty == true
            ? _series!.title
            : widget.title,
      ),
    );
    if (ok == true) await _load();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Column(
        children: [
          VelaHeader(
            title: _series?.title.isNotEmpty == true
                ? _series!.title
                : widget.title,
            leading: const VelaBackButton(),
          ),
          Expanded(
            child: _loading
                ? const Center(child: CircularProgressIndicator())
                : _error != null
                ? ErrorRetry(message: _error!, onRetry: _load)
                : _buildBody(),
          ),
        ],
      ),
    );
  }

  Widget _buildBody() {
    final s = _series;
    if (s == null) return const SizedBox.shrink();
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            OutlinedButton.icon(
              onPressed: () => Navigator.of(context).maybePop(),
              icon: const Icon(Icons.arrow_back, size: 15),
              label: const Text('返回'),
              style: OutlinedButton.styleFrom(
                visualDensity: VisualDensity.compact,
              ),
            ),
            TextButton(
              onPressed: () => Navigator.of(context).popUntil((r) => r.isFirst),
              child: const Text('首页'),
            ),
            if (s.libraryName.isNotEmpty) ...[
              const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
              if (s.libraryId > 0)
                InkWell(
                  onTap: () => Navigator.of(context).push(
                    MaterialPageRoute<void>(
                      builder: (_) => LibraryPage(
                        api: widget.api,
                        library: Library(
                          id: s.libraryId,
                          name: s.libraryName,
                          kind: 'mixed',
                          source: '',
                          videoCount: 0,
                          matchedCount: 0,
                          unmatchedCount: 0,
                        ),
                      ),
                    ),
                  ),
                  child: Text(
                    s.libraryName,
                    style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                  ),
                )
              else
                Text(
                  s.libraryName,
                  style: const TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
            ],
            if (s.categoryPath.isNotEmpty && s.libraryId > 0) ...[
              const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
              InkWell(
                onTap: () {
                  Navigator.of(context).push(
                    MaterialPageRoute<void>(
                      builder: (_) => CategoryPage(
                        api: widget.api,
                        libraryId: s.libraryId,
                        categoryPath: s.categoryPath,
                        libraryName: s.libraryName,
                      ),
                    ),
                  );
                },
                child: Text(
                  s.categoryLabel.isNotEmpty
                      ? s.categoryLabel
                      : s.categoryPath,
                  style: const TextStyle(fontSize: 12, color: VelaColors.fg),
                ),
              ),
            ],
          ],
        ),
        const SizedBox(height: 12),
        Container(
          decoration: BoxDecoration(
            color: VelaColors.surface,
            borderRadius: BorderRadius.circular(16),
            border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
          ),
          clipBehavior: Clip.antiAlias,
          child: Stack(
            children: [
              if (s.backdropId > 0)
                Positioned.fill(
                  child: Opacity(
                    opacity: 0.25,
                    child: VelaImage(
                      api: widget.api,
                      url: '/image/${s.backdropId}',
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
                      width: 160,
                      child: AspectRatio(
                        aspectRatio: 2 / 3,
                        child: ClipRRect(
                          borderRadius: BorderRadius.circular(6),
                          child: VelaImage(
                            api: widget.api,
                            url: s.posterId > 0
                                ? '/image/${s.posterId}'
                                : '',
                            width: 800,
                            placeholderIcon: Icons.tv_outlined,
                          ),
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
                            crossAxisAlignment: WrapCrossAlignment.center,
                            children: [
                              VelaTag('剧集'),
                              if (s.categoryLabel.isNotEmpty)
                                Text(
                                  s.categoryLabel,
                                  style: const TextStyle(
                                    fontSize: 11,
                                    color: VelaColors.muted,
                                  ),
                                ),
                              if (s.tmdbId.isNotEmpty)
                                Text(
                                  s.tmdbId,
                                  style: const TextStyle(
                                    fontSize: 11,
                                    color: VelaColors.dim,
                                    fontFamily: 'monospace',
                                  ),
                                ),
                            ],
                          ),
                          const SizedBox(height: 8),
                          Text(
                            s.title,
                            style: const TextStyle(
                              fontSize: 28,
                              fontWeight: FontWeight.w700,
                              height: 1.15,
                            ),
                          ),
                          if (s.originalTitle.isNotEmpty &&
                              s.originalTitle != s.title)
                            Padding(
                              padding: const EdgeInsets.only(top: 4),
                              child: Text(
                                s.originalTitle,
                                style: const TextStyle(
                                  fontSize: 13,
                                  color: VelaColors.muted,
                                ),
                              ),
                            ),
                          const SizedBox(height: 10),
                          Wrap(
                            spacing: 12,
                            runSpacing: 4,
                            children: [
                              if (s.releaseDate.isNotEmpty)
                                Text(
                                  s.releaseDate,
                                  style: const TextStyle(
                                    fontSize: 13,
                                    color: VelaColors.muted,
                                  ),
                                )
                              else if (s.year > 0)
                                Text(
                                  '${s.year}',
                                  style: const TextStyle(
                                    fontSize: 13,
                                    color: VelaColors.muted,
                                  ),
                                ),
                              if (s.rating > 0)
                                Tooltip(
                                  message:
                                      '${ratingSourceLabel(s.ratingSource)} · ${s.rating.toStringAsFixed(1)} / ${ratingScale(s.ratingSource)}',
                                  child: Text(
                                    '★ ${s.rating.toStringAsFixed(1)}',
                                    style: const TextStyle(
                                      fontSize: 13,
                                      color: Colors.amber,
                                    ),
                                  ),
                                ),
                              Text(
                                '${s.seasons.length} 季 · ${s.episodeCount} 集',
                                style: const TextStyle(
                                  fontSize: 13,
                                  color: VelaColors.muted,
                                ),
                              ),
                              if (s.countries.isNotEmpty)
                                Text(
                                  s.countries.join(' / '),
                                  style: const TextStyle(
                                    fontSize: 13,
                                    color: VelaColors.muted,
                                  ),
                                ),
                            ],
                          ),
                          if (s.genres.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 10),
                              child: Wrap(
                                spacing: 6,
                                runSpacing: 6,
                                children: [
                                  for (final g in s.genres) VelaTag(g),
                                ],
                              ),
                            ),
                          if (s.synopsis.isNotEmpty)
                            Padding(
                              padding: const EdgeInsets.only(top: 10),
                              child: Text(
                                s.synopsis,
                                maxLines: 4,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 13,
                                  height: 1.6,
                                  color: VelaColors.muted,
                                ),
                              ),
                            ),
                          const SizedBox(height: 14),
                          Row(
                            children: [
                              OutlinedButton.icon(
                                onPressed: _openScrapeDialog,
                                icon: const Icon(Icons.refresh, size: 16),
                                label: const Text('刮削'),
                              ),
                            ],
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
        if (s.seasons.isEmpty)
          const Padding(
            padding: EdgeInsets.all(40),
            child: Center(
              child: Text(
                '还没有剧集',
                style: TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else
          for (final season in s.seasons) ...[
            SectionTitle(
              season.seasonNumber > 0
                  ? '第 ${season.seasonNumber} 季${season.name.isNotEmpty ? ' · ${season.name}' : ''}'
                  : '特别篇${season.name.isNotEmpty ? ' · ${season.name}' : ''}',
              hint: '${season.episodes.length} 集',
            ),
            Wrap(
              spacing: 12,
              runSpacing: 10,
              children: [
                for (final ep in season.episodes)
                  SizedBox(
                    width: 420,
                    child: _EpisodeTile(
                      api: widget.api,
                      series: s,
                      episode: ep,
                    ),
                  ),
              ],
            ),
          ],
      ],
    );
  }
}

class _EpisodeTile extends StatelessWidget {
  const _EpisodeTile({
    required this.api,
    required this.series,
    required this.episode,
  });
  final ApiClient api;
  final SeriesDetail series;
  final SeriesEpisode episode;

  @override
  Widget build(BuildContext context) {
    final ep = episode;
    final pct = ep.positionSec > 0 && ep.progressDuration > 0
        ? (ep.positionSec / ep.progressDuration).clamp(0.0, 1.0)
        : 0.0;
    return InkWell(
      onTap: () {
        Navigator.of(context).push(
          MaterialPageRoute<void>(
            builder: (_) => WorkDetailPage(
              api: api,
              workId: ep.id,
              title: ep.title.isNotEmpty ? ep.title : series.title,
            ),
          ),
        );
      },
      borderRadius: BorderRadius.circular(10),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        decoration: BoxDecoration(
          color: VelaColors.surface,
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
        ),
        child: Row(
          children: [
            Container(
              width: 46,
              height: 34,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                color: VelaColors.surface2,
                borderRadius: BorderRadius.circular(6),
              ),
              child: Text(
                ep.episodeNumber > 0
                    ? 'E${ep.episodeNumber.toString().padLeft(2, '0')}'
                    : '—',
                style: const TextStyle(
                  fontSize: 11,
                  fontWeight: FontWeight.w600,
                  color: VelaColors.muted,
                ),
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    ep.title.isNotEmpty ? ep.title : '第 ${ep.episodeNumber} 集',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 13,
                      fontWeight: FontWeight.w500,
                    ),
                  ),
                  const SizedBox(height: 2),
                  Wrap(
                    spacing: 8,
                    children: [
                      if (ep.durationSec > 0)
                        Text(
                          formatDuration(ep.durationSec),
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.dim,
                          ),
                        ),
                      if (ep.finished)
                        const Text(
                          '已看完',
                          style: TextStyle(
                            fontSize: 11,
                            color: VelaColors.dim,
                          ),
                        )
                      else if (ep.positionSec > 0)
                        Text(
                          '看到 ${formatDuration(ep.positionSec)}',
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.dim,
                          ),
                        ),
                    ],
                  ),
                  if (ep.relativePath.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(top: 2),
                      child: Text(
                        '实际路径：${series.libraryName.isNotEmpty ? '${series.libraryName} / ' : ''}${ep.relativePath}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 11,
                          color: VelaColors.dim,
                        ),
                      ),
                    ),
                  if (pct > 0)
                    Padding(
                      padding: const EdgeInsets.only(top: 6),
                      child: ClipRRect(
                        borderRadius: BorderRadius.circular(99),
                        child: LinearProgressIndicator(
                          value: pct,
                          minHeight: 3,
                          backgroundColor: Colors.white.withValues(alpha: 0.1),
                        ),
                      ),
                    ),
                ],
              ),
            ),
            const SizedBox(width: 8),
            const Icon(Icons.play_circle_fill, color: VelaColors.accent),
          ],
        ),
      ),
    );
  }
}
