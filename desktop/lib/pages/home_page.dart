import 'dart:math';

import 'package:flutter/material.dart';

import '../api.dart';
import '../library_scope.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'folders_page.dart';
import 'series_page.dart';
import 'work_page.dart';

class HomePage extends StatefulWidget {
  const HomePage({super.key, required this.api, required this.scope});

  final ApiClient api;
  final LibraryScope scope;

  @override
  State<HomePage> createState() => _HomePageState();
}

class _HomePageState extends State<HomePage> {
  bool _loading = true;
  String? _error;
  List<ContinueItem> _continue = const [];
  WorkPage? _works;
  WorkDetail? _hero;
  List<LibraryCategory> _categories = const [];
  // 随机模式固定种子：同一次会话里刷新/返回/切库重拉保持同一批影片，
  // 只有点「刷新」才换 seed 换一批（否则返回时整页影片都变了）。
  int _seed = Random().nextInt(99999) + 1;
  Library? get _singleLib {
    final scope = widget.scope;
    if (!scope.filtered || scope.selected.length != 1) return null;
    final id = scope.selected.first;
    return scope.libraries.where((l) => l.id == id).firstOrNull;
  }

  bool get _isMixed => _singleLib?.kind == 'mixed';
  bool get _randomMode {
    final s = _singleLib;
    return s != null && !_isMixed;
  }

  @override
  void initState() {
    super.initState();
    widget.scope.addListener(_onScope);
    _load();
  }

  @override
  void dispose() {
    widget.scope.removeListener(_onScope);
    super.dispose();
  }

  void _onScope() {
    if (!mounted) return;
    // 与旧版一致：scope 变化立即跟随（即使本 tab 当前不可见/被详情页压住），
    // 不再用可见性门控延后，避免隐藏页错过切库。
    setState(() {});
    _load(silent: true);
  }

  Future<void> _load({bool silent = false}) async {
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final scope = widget.scope;
      final libIds = scope.selected;
      final noLibs = scope.isNone;
      final single = _singleLib;
      final mixed = single != null && single.kind == 'mixed';
      if (mixed) {
        final cats = await widget.api.categories(single.id);
        final cont = await widget.api.continueWatching(libraryIds: {single.id});
        if (!mounted) return;
        setState(() {
          _categories = cats;
          _continue = cont;
          _works = null;
          _hero = null;
          _error = null;
          _loading = false;
        });
        return;
      }
      final random = single != null;
      final worksFuture = widget.api.works(
        libraryIds: libIds,
        noLibraries: noLibs,
        sort: random ? 'random' : 'recent',
        seed: random ? _seed : null,
        limit: random ? 60 : 24,
      );
      final contFuture = widget.api.continueWatching(
        libraryIds: libIds,
        noLibraries: noLibs,
      );
      final works = await worksFuture;
      final cont = await contFuture;
      WorkDetail? hero;
      if (works.items.isNotEmpty) {
        final firstId = works.items.first.id;
        // 静默刷新（例如从详情返回）时榜首没变就沿用已有详情：省一次完整
        // WorkDetail 请求；继续观看列表仍然随本次刷新更新。
        if (silent && _hero?.id == firstId) {
          hero = _hero;
        } else {
          try {
            hero = await widget.api.work(firstId);
          } catch (_) {}
        }
      }
      if (!mounted) return;
      setState(() {
        _works = works;
        _continue = cont;
        _hero = hero;
        _categories = const [];
        _error = null;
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

  void _openWork(int workId, String title) {
    Navigator.of(context)
        .push(
          velaPageRoute<void>(
            builder: (_) =>
                WorkDetailPage(api: widget.api, workId: workId, title: title),
          ),
        )
        .then((_) => _load(silent: true));
  }

  /// 继续观看：剧集单集不进单集详情页，直接打开所属剧集页并续播这一集；
  /// 其它作品进详情页自动开播。
  void _openContinue(ContinueItem c) {
    final Widget page;
    if (c.kind == 'episode' && c.seriesId > 0) {
      page = SeriesPage(
        api: widget.api,
        seriesId: c.seriesId,
        title: c.title,
        initialEpisodeId: c.workId,
      );
    } else {
      page = WorkDetailPage(
        api: widget.api,
        workId: c.workId,
        title: c.title,
        autoplay: true,
      );
    }
    Navigator.of(context)
        .push(velaPageRoute<void>(builder: (_) => page))
        .then((_) => _load(silent: true));
  }

  @override
  Widget build(BuildContext context) {
    if (_loading && _works == null && _categories.isEmpty) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null &&
        _works == null &&
        _categories.isEmpty &&
        _continue.isEmpty) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (_isMixed && _singleLib != null) {
      return _buildMixed(_singleLib!);
    }
    return _buildMain();
  }

  Widget _buildMixed(Library lib) {
    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: ListView(
        padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
        children: [
          const Text(
            '媒体库 · 分类',
            style: TextStyle(
              fontSize: 11,
              letterSpacing: 1.4,
              color: VelaColors.dim,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            lib.name,
            style: const TextStyle(fontSize: 26, fontWeight: FontWeight.w700),
          ),
          const SizedBox(height: 4),
          const Text(
            '按分类浏览电影与电视剧；电视剧已按剧集/季/集归组',
            style: TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
          const SizedBox(height: 14),
          if (_categories.isEmpty)
            Container(
              padding: const EdgeInsets.all(20),
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: Colors.white12),
              ),
              child: const Text(
                '这个库下面还没有按文件夹分类的内容。',
                style: TextStyle(fontSize: 13, color: VelaColors.muted),
              ),
            )
          else
            LayoutBuilder(
              builder: (context, constraints) {
                final cols = constraints.maxWidth >= 900 ? 3 : 2;
                const spacing = 12.0;
                final width =
                    (constraints.maxWidth - spacing * (cols - 1)) / cols;
                return Wrap(
                  spacing: spacing,
                  runSpacing: spacing,
                  children: [
                    for (final c in _categories)
                      SizedBox(
                        width: width,
                        child: _CategoryCard(
                          api: widget.api,
                          category: c,
                          onTap: () {
                            Navigator.of(context).push(
                              velaPageRoute<void>(
                                builder: (_) => FoldersPage(
                                  api: widget.api,
                                  scope: widget.scope,
                                  initialLibraryId: lib.id,
                                  initialCategory: c.path,
                                ),
                              ),
                            );
                          },
                        ),
                      ),
                  ],
                );
              },
            ),
          if (_continue.isNotEmpty) ...[
            SectionTitle('继续观看', hint: '${_continue.length} 部待续播'),
            _ContinueRow(
              api: widget.api,
              items: _continue,
              onTap: _openContinue,
            ),
          ],
        ],
      ),
    );
  }

  Widget _buildMain() {
    final scope = widget.scope;
    final activeLibs = scope.libraries
        .where((l) => scope.contains(l.id))
        .toList();
    final totalVideos = activeLibs.fold<int>(0, (n, l) => n + l.videoCount);
    final matched = activeLibs.fold<int>(0, (n, l) => n + l.matchedCount);
    final unmatched = activeLibs.fold<int>(0, (n, l) => n + l.unmatchedCount);
    final pct = totalVideos > 0 ? (matched * 100 / totalVideos).round() : 0;
    final works = _works;
    final featured = works?.items.isNotEmpty == true
        ? works!.items.first
        : null;
    final hero = _hero;
    final heroUrl = hero != null
        ? (hero.backdropImageId > 0
              ? '/image/${hero.backdropImageId}'
              : hero.posterImageId > 0
              ? '/image/${hero.posterImageId}'
              : '')
        : featured != null
        ? featured.poster
        : '';
    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: CustomScrollView(
        slivers: [
          SliverPadding(
            padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
            sliver: SliverList(
              delegate: SliverChildListDelegate([
                if (featured != null)
                  Container(
                    height: 360,
                    decoration: BoxDecoration(
                      color: VelaColors.surface,
                      borderRadius: BorderRadius.circular(16),
                      border: Border.all(
                        color: Colors.white.withValues(alpha: 0.06),
                      ),
                    ),
                    clipBehavior: Clip.antiAlias,
                    child: Stack(
                      fit: StackFit.expand,
                      children: [
                        if (heroUrl.isNotEmpty)
                          VelaImage(api: widget.api, url: heroUrl, width: 1280),
                        Container(
                          decoration: BoxDecoration(
                            gradient: LinearGradient(
                              begin: Alignment.topCenter,
                              end: Alignment.bottomCenter,
                              colors: [
                                Colors.transparent,
                                VelaColors.bg.withValues(alpha: 0.95),
                              ],
                            ),
                          ),
                        ),
                        Padding(
                          padding: const EdgeInsets.all(24),
                          child: Column(
                            mainAxisAlignment: MainAxisAlignment.end,
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Wrap(
                                spacing: 8,
                                children: [
                                  VelaTag(_randomMode ? '随机推荐' : '最近入库'),
                                  if (hero?.kind.isNotEmpty == true)
                                    Text(
                                      hero!.kind,
                                      style: const TextStyle(
                                        fontSize: 11,
                                        color: Colors.white70,
                                      ),
                                    ),
                                  if (hero?.javNumber.isNotEmpty == true)
                                    Text(
                                      hero!.javNumber,
                                      style: const TextStyle(
                                        fontSize: 11,
                                        color: Colors.white70,
                                      ),
                                    ),
                                ],
                              ),
                              const SizedBox(height: 8),
                              Text(
                                hero?.title ?? featured.title,
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 32,
                                  fontWeight: FontWeight.w700,
                                  height: 1.15,
                                  color: Colors.white,
                                ),
                              ),
                              if (hero != null)
                                Padding(
                                  padding: const EdgeInsets.only(top: 8),
                                  child: Text(
                                    [
                                      if (hero.year > 0) '${hero.year}',
                                      if (hero.rating > 0)
                                        '★ ${hero.rating.toStringAsFixed(1)}',
                                      if (hero.durationSec > 0)
                                        formatDuration(hero.durationSec),
                                      if (hero.maker.isNotEmpty) hero.maker,
                                    ].join(' · '),
                                    style: const TextStyle(
                                      fontSize: 13,
                                      color: Colors.white70,
                                    ),
                                  ),
                                ),
                              if (hero?.synopsis.isNotEmpty == true)
                                Padding(
                                  padding: const EdgeInsets.only(top: 6),
                                  child: Text(
                                    hero!.synopsis,
                                    maxLines: 2,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(
                                      fontSize: 13,
                                      height: 1.5,
                                      color: Colors.white70,
                                    ),
                                  ),
                                ),
                              const SizedBox(height: 14),
                              Wrap(
                                spacing: 10,
                                children: [
                                  FilledButton.icon(
                                    style: FilledButton.styleFrom(
                                      backgroundColor: Colors.white,
                                      foregroundColor: VelaColors.bg,
                                    ),
                                    onPressed: () =>
                                        _openWork(featured.id, featured.title),
                                    icon: const Icon(
                                      Icons.info_outline,
                                      size: 16,
                                    ),
                                    label: const Text('查看详情'),
                                  ),
                                ],
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                  )
                else
                  Container(
                    height: 220,
                    padding: const EdgeInsets.all(24),
                    alignment: Alignment.bottomLeft,
                    decoration: BoxDecoration(
                      color: VelaColors.surface,
                      borderRadius: BorderRadius.circular(16),
                    ),
                    child: const Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          'Vela',
                          style: TextStyle(
                            fontSize: 12,
                            letterSpacing: 2,
                            color: VelaColors.muted,
                          ),
                        ),
                        SizedBox(height: 8),
                        Text(
                          '你的媒体库',
                          style: TextStyle(
                            fontSize: 32,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        SizedBox(height: 6),
                        Text(
                          '汇总 115 网盘与本地目录，自动扫描入库、刮削元数据、支持多音轨/字幕与 WebXR 播放。',
                          style: TextStyle(
                            fontSize: 13,
                            color: VelaColors.muted,
                          ),
                        ),
                      ],
                    ),
                  ),
                const SizedBox(height: 14),
                LayoutBuilder(
                  builder: (context, constraints) {
                    final cols = constraints.maxWidth >= 900 ? 4 : 2;
                    const spacing = 12.0;
                    final width =
                        (constraints.maxWidth - spacing * (cols - 1)) / cols;
                    Widget stat(String label, String value, String sub) =>
                        Container(
                          width: width,
                          padding: const EdgeInsets.all(14),
                          decoration: BoxDecoration(
                            color: VelaColors.surface,
                            borderRadius: BorderRadius.circular(12),
                            border: Border.all(
                              color: Colors.white.withValues(alpha: 0.06),
                            ),
                          ),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                label,
                                style: const TextStyle(
                                  fontSize: 12,
                                  color: VelaColors.muted,
                                ),
                              ),
                              const SizedBox(height: 6),
                              Text(
                                value,
                                style: const TextStyle(
                                  fontSize: 22,
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                              const SizedBox(height: 2),
                              Text(
                                sub,
                                style: const TextStyle(
                                  fontSize: 11,
                                  color: VelaColors.dim,
                                ),
                              ),
                            ],
                          ),
                        );
                    return Wrap(
                      spacing: spacing,
                      runSpacing: spacing,
                      children: [
                        stat(
                          '作品',
                          works != null ? fmtCount(works.total) : '—',
                          '已入库影片 / 条目',
                        ),
                        stat(
                          '媒体库',
                          scope.loading
                              ? '—'
                              : '${activeLibs.length}${scope.filtered ? ' / ${scope.libraries.length}' : ''}',
                          '${fmtCount(totalVideos)} 个视频文件',
                        ),
                        stat('匹配率', scope.loading ? '—' : '$pct%', '已匹配视频比例'),
                        stat(
                          '待处理',
                          scope.loading ? '—' : fmtCount(unmatched),
                          '未匹配文件 · ${fmtCount(matched)} 已匹配',
                        ),
                      ],
                    );
                  },
                ),
                if (_continue.isNotEmpty) ...[
                  SectionTitle('继续观看', hint: '${_continue.length} 部待续播'),
                  _ContinueRow(
                    api: widget.api,
                    items: _continue,
                    onTap: _openContinue,
                  ),
                ],
                SectionTitle(
                  _randomMode ? '影片' : '最近添加',
                  hint: works != null
                      ? (_randomMode
                            ? '共 ${fmtCount(works.total)} 部 · 随机展示 ${works.items.length} 部'
                            : '共 ${fmtCount(works.total)} 部')
                      : null,
                  action: _randomMode
                      ? OutlinedButton.icon(
                          onPressed: () {
                            setState(() => _seed = Random().nextInt(99999) + 1);
                            _load(silent: true);
                          },
                          icon: const Icon(Icons.refresh, size: 14),
                          label: const Text('刷新'),
                          style: OutlinedButton.styleFrom(
                            visualDensity: VisualDensity.compact,
                            padding: const EdgeInsets.symmetric(horizontal: 10),
                          ),
                        )
                      : null,
                ),
              ]),
            ),
          ),
          if (works != null)
            PosterGridSliver(
              api: widget.api,
              items: works.items,
              padding: const EdgeInsets.symmetric(horizontal: 24),
              onTap: (w) {
                if (w.isSeries) {
                  Navigator.of(context).push(
                    velaPageRoute<void>(
                      builder: (_) => SeriesPage(
                        api: widget.api,
                        seriesId: w.id,
                        title: w.title,
                      ),
                    ),
                  );
                } else {
                  _openWork(w.id, w.title);
                }
              },
            ),
          const SliverToBoxAdapter(child: SizedBox(height: 40)),
        ],
      ),
    );
  }
}

class _CategoryCard extends StatelessWidget {
  const _CategoryCard({
    required this.api,
    required this.category,
    required this.onTap,
  });
  final ApiClient api;
  final LibraryCategory category;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = category;
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        height: 150,
        decoration: BoxDecoration(
          color: VelaColors.surface,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
        ),
        clipBehavior: Clip.antiAlias,
        child: Stack(
          fit: StackFit.expand,
          children: [
            if (c.poster.isNotEmpty)
              Opacity(
                opacity: 0.25,
                child: VelaImage(api: api, url: c.poster, width: 480),
              ),
            Container(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: [
                    Colors.transparent,
                    VelaColors.bg.withValues(alpha: 0.9),
                  ],
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      VelaTag(
                        c.kind == 'series'
                            ? '电视剧'
                            : c.kind == 'mixed'
                            ? '混合'
                            : '电影',
                      ),
                      const Spacer(),
                      Icon(
                        c.kind == 'series' ? Icons.tv : Icons.movie_outlined,
                        size: 18,
                        color: VelaColors.muted,
                      ),
                    ],
                  ),
                  const Spacer(),
                  Text(
                    c.label,
                    style: const TextStyle(
                      fontSize: 20,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                  const SizedBox(height: 3),
                  Text(
                    c.kind == 'series'
                        ? '${c.workCount} 部剧集 · ${c.episodeCount} 集'
                        : c.kind == 'mixed'
                        ? '${c.seriesCount} 部剧集 · ${c.episodeCount} 集 + ${c.movieCount} 部电影'
                        : '${c.workCount} 部影片',
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _ContinueRow extends StatelessWidget {
  const _ContinueRow({
    required this.api,
    required this.items,
    required this.onTap,
  });
  final ApiClient api;
  final List<ContinueItem> items;
  final ValueChanged<ContinueItem> onTap;

  // 140 宽 2:3 海报(210) + 6 间距 + 两行标题(13*1.25*2≈32.5) ≈ 249;
  // 225 会把标题第二行截掉一半。
  static const double _rowHeight = 252;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      height: _rowHeight,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        itemCount: items.length,
        separatorBuilder: (_, _) => const SizedBox(width: 12),
        itemBuilder: (context, i) {
          final c = items[i];
          final progress = c.durationSec > 0
              ? (c.positionSec / c.durationSec).clamp(0.0, 1.0)
              : 0.0;
          return SizedBox(
            width: 140,
            child: InkWell(
              onTap: () => onTap(c),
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
                          VelaImage(api: api, url: c.poster, width: 300),
                          Align(
                            alignment: Alignment.bottomCenter,
                            child: LinearProgressIndicator(
                              value: progress,
                              minHeight: 3,
                              backgroundColor: VelaColors.surface2,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    c.title,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(fontSize: 13, height: 1.25),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
  }
}
