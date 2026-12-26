import 'package:flutter/material.dart';

import '../api.dart';
import '../library_scope.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'library_page.dart';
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
  List<WorkCard> _recent = const [];

  @override
  void initState() {
    super.initState();
    widget.scope.addListener(_onScopeChanged);
    _load();
  }

  @override
  void dispose() {
    widget.scope.removeListener(_onScopeChanged);
    super.dispose();
  }

  void _onScopeChanged() {
    if (!mounted) return;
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
      final contF = widget.api.continueWatching(
        libraryIds: widget.scope.selected,
        noLibraries: widget.scope.isNone,
      );
      final worksF = widget.api.works(
        libraryIds: widget.scope.selected,
        noLibraries: widget.scope.isNone,
        limit: 30,
      );
      final cont = await contF;
      final works = await worksF;
      if (!mounted) return;
      setState(() {
        _continue = cont;
        _recent = works.items;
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

  void _openWork(int workId, String title, {bool autoplay = false}) {
    Navigator.of(context)
        .push(
          MaterialPageRoute<void>(
            builder: (_) => WorkDetailPage(
              api: widget.api,
              workId: workId,
              title: title,
              autoplay: autoplay,
            ),
          ),
        )
        .then((_) => _load(silent: true));
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_error != null && widget.scope.libraries.isEmpty && _recent.isEmpty) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    return RefreshIndicator(
      onRefresh: () => _load(silent: true),
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(24, 8, 24, 32),
        children: [
          if (_continue.isNotEmpty) ...[
            const SectionTitle('继续观看'),
            SizedBox(
              height: 225,
              child: ListView.separated(
                scrollDirection: Axis.horizontal,
                itemCount: _continue.length,
                separatorBuilder: (_, _) => const SizedBox(width: 12),
                itemBuilder: (context, i) {
                  final c = _continue[i];
                  return SizedBox(
                    width: 140,
                    child: _ContinueCard(
                      api: widget.api,
                      item: c,
                      onTap: () => _openWork(c.workId, c.title, autoplay: true),
                    ),
                  );
                },
              ),
            ),
          ],
          if (!widget.scope.isAll)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: Text(
                widget.scope.isNone
                    ? '已隐藏全部媒体库'
                    : '已显示 ${widget.scope.selected.length} 个媒体库：'
                          '${widget.scope.libraries.where((l) => widget.scope.contains(l.id)).map((l) => l.name).join('、')}',
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
          const SectionTitle('媒体库'),
          if (widget.scope.libraries.isEmpty)
            const Text('还没有媒体库', style: TextStyle(color: VelaColors.muted))
          else
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: [
                for (final lib in widget.scope.libraries)
                  _LibraryTile(
                    library: lib,
                    selected: widget.scope.contains(lib.id),
                    onTap: () {
                      Navigator.of(context)
                          .push(
                            MaterialPageRoute<void>(
                              builder: (_) =>
                                  LibraryPage(api: widget.api, library: lib),
                            ),
                          )
                          .then((_) => _load(silent: true));
                    },
                  ),
              ],
            ),
          const SectionTitle('最近添加'),
          if (_recent.isEmpty)
            const Text('还没有内容', style: TextStyle(color: VelaColors.muted))
          else
            PosterGrid(
              api: widget.api,
              items: _recent,
              shrinkWrap: true,
              padding: EdgeInsets.zero,
              onTap: (item) => _openWork(item.id, item.title),
            ),
        ],
      ),
    );
  }
}

class _ContinueCard extends StatelessWidget {
  const _ContinueCard({
    required this.api,
    required this.item,
    required this.onTap,
  });

  final ApiClient api;
  final ContinueItem item;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final poster = item.poster.isEmpty
        ? null
        : api.resolveUri(item.poster, {'w': '300'}).toString();
    final progress = item.durationSec > 0
        ? (item.positionSec / item.durationSec).clamp(0.0, 1.0)
        : 0.0;
    return InkWell(
      onTap: onTap,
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
                  if (poster != null)
                    Image.network(
                      poster,
                      fit: BoxFit.cover,
                      errorBuilder: (_, _, _) =>
                          Container(color: VelaColors.surface2),
                    )
                  else
                    Container(color: VelaColors.surface2),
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
            item.title,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 13, height: 1.25),
          ),
        ],
      ),
    );
  }
}

class _LibraryTile extends StatelessWidget {
  const _LibraryTile({
    required this.library,
    required this.onTap,
    this.selected = false,
  });

  final Library library;
  final VoidCallback onTap;
  final bool selected;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(8),
      child: Container(
        width: 196,
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
        decoration: BoxDecoration(
          color: VelaColors.surface,
          borderRadius: BorderRadius.circular(8),
          border: Border.all(
            color: selected ? VelaColors.accent : VelaColors.line,
          ),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              library.name,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(
                fontSize: 15,
                fontWeight: FontWeight.w600,
                color: VelaColors.fg,
              ),
            ),
            const SizedBox(height: 4),
            Text(
              '${library.videoCount} 部 · ${library.source}',
              style: const TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
          ],
        ),
      ),
    );
  }
}
