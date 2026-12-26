import 'package:flutter/material.dart';

import '../api.dart';
import '../models.dart';
import '../resume.dart';
import '../theme.dart';
import '../widgets.dart';
import 'category_page.dart';
import 'work_page.dart';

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
  bool _loading = true;
  String? _error;
  SeriesDetail? _detail;
  int _seasonIdx = 0;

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
      final d = await widget.api.series(widget.seriesId);
      if (!mounted) return;
      setState(() {
        _detail = d;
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

  Future<void> _openEpisode(SeriesDetail d, SeriesEpisode ep) async {
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => WorkDetailPage(
          api: widget.api,
          workId: ep.id,
          title: ep.title,
          autoplay: true,
          initialFileId: ep.fileId,
        ),
      ),
    );
    if (mounted) _load();
  }

  @override
  Widget build(BuildContext context) {
    final d = _detail;
    return Scaffold(
      body: Column(
        children: [
          VelaHeader(
            title: d?.title.isNotEmpty == true
                ? d!.title
                : (widget.title.isNotEmpty ? widget.title : '剧集'),
            leading: const VelaBackButton(),
          ),
          Expanded(
            child: _loading
                ? const Center(child: CircularProgressIndicator())
                : _error != null
                ? ErrorRetry(message: _error!, onRetry: _load)
                : d == null
                ? const SizedBox.shrink()
                : _buildBody(d),
          ),
        ],
      ),
    );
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
              Text(
                d.libraryName,
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ],
            if (d.categoryPath.isNotEmpty && d.libraryId > 0) ...[
              const Icon(Icons.chevron_right, size: 14, color: VelaColors.dim),
              InkWell(
                onTap: () => Navigator.of(context).push(
                  MaterialPageRoute<void>(
                    builder: (_) => CategoryPage(
                      api: widget.api,
                      libraryId: d.libraryId,
                      categoryPath: d.categoryPath,
                      libraryName: d.libraryName,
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
                      url: '/image/${d.backdropId > 0 ? d.backdropId : d.posterId}',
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
                              onPressed: () => _openEpisode(d, firstEp),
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
                    onTap: () => _openEpisode(d, ep),
                  ),
              ],
            ),
          ),
        ],
      ],
    );
  }
}

String _seasonLabel(SeriesSeason season) {
  final base = season.seasonNumber > 0 ? '第 ${season.seasonNumber} 季' : '特别篇';
  final name = season.name.trim();
  if (name.isEmpty) return base;
  final norm = name.replaceAll(RegExp(r'\s+'), '');
  if (norm == base.replaceAll(' ', '') ||
      norm == '第${season.seasonNumber}季') {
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
              alignment: Alignment.center,
              child: Stack(
                alignment: Alignment.center,
                children: [
                  Text(
                    ep.episodeNumber > 0
                        ? 'E${ep.episodeNumber.toString().padLeft(2, '0')}'
                        : 'EP',
                    style: const TextStyle(
                      fontSize: 14,
                      fontWeight: FontWeight.w600,
                      color: VelaColors.muted,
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
                    ep.title.isNotEmpty
                        ? ep.title
                        : '第 ${ep.episodeNumber} 集',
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
                    style: const TextStyle(
                      fontSize: 11,
                      color: VelaColors.dim,
                    ),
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
