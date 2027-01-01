import 'package:flutter/material.dart';

import '../../models.dart';
import '../../theme.dart';

/// 选集面板的数据：剧集的季/集列表 + 当前所在集 + 选中回调。
class EpisodePickerData {
  const EpisodePickerData({
    required this.seasons,
    required this.currentEpisodeId,
    required this.onSelectEpisode,
  });

  final List<SeriesSeason> seasons;
  final int currentEpisodeId;
  final void Function(SeriesEpisode episode, int seasonIndex) onSelectEpisode;
}

/// 播放器右侧的选集面板（剧集：季 tab + 集号；多碟片：碟号）。
///
/// 贴播放画面右侧，宽度由外层给定（约画面 1/5）；季 tab 固定在顶部，
/// 下面的号码网格独立滚动。
class EpisodePickerPanel extends StatefulWidget {
  const EpisodePickerPanel({
    super.key,
    required this.seasons,
    required this.currentEpisodeId,
    required this.onSelectEpisode,
    required this.discCount,
    required this.currentDisc,
    required this.onSelectDisc,
  });

  final List<SeriesSeason> seasons;
  final int currentEpisodeId;
  final void Function(SeriesEpisode episode, int seasonIndex)?
  onSelectEpisode;

  /// 多碟片（非剧集）：碟数、当前碟（0 起）、切碟回调。
  final int discCount;
  final int currentDisc;
  final void Function(int index)? onSelectDisc;

  @override
  State<EpisodePickerPanel> createState() => _EpisodePickerPanelState();
}

class _EpisodePickerPanelState extends State<EpisodePickerPanel> {
  late int _seasonIdx = _currentSeason();

  int _currentSeason() {
    for (var si = 0; si < widget.seasons.length; si++) {
      if (widget.seasons[si].episodes.any(
        (e) => e.id > 0 && e.id == widget.currentEpisodeId,
      )) {
        return si;
      }
    }
    return 0;
  }

  @override
  void didUpdateWidget(covariant EpisodePickerPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.currentEpisodeId != widget.currentEpisodeId) {
      _seasonIdx = _currentSeason();
    }
    if (_seasonIdx >= widget.seasons.length) _seasonIdx = 0;
  }

  bool get _hasEpisodes =>
      widget.seasons.any((s) => s.episodes.any((e) => e.id > 0));

  String _seasonLabel(SeriesSeason season) =>
      season.seasonNumber > 0 ? '第${season.seasonNumber}季' : '特别篇';

  @override
  Widget build(BuildContext context) {
    final seasons = widget.seasons;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: Colors.black.withValues(alpha: 0.62),
        border: Border(
          left: BorderSide(color: Colors.white.withValues(alpha: 0.10)),
        ),
      ),
      child: Column(
        children: [
          if (_hasEpisodes && seasons.length > 1) _seasonTabs(seasons),
          Expanded(
            child: _hasEpisodes
                ? _episodeGrid(seasons[_seasonIdx])
                : _discGrid(),
          ),
        ],
      ),
    );
  }

  Widget _seasonTabs(List<SeriesSeason> seasons) {
    return Container(
      height: 34,
      decoration: BoxDecoration(
        border: Border(
          bottom: BorderSide(color: Colors.white.withValues(alpha: 0.10)),
        ),
      ),
      child: SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 5),
        child: Row(
          children: [
            for (var i = 0; i < seasons.length; i++) ...[
              if (i > 0) const SizedBox(width: 4),
              _tab(
                _seasonLabel(seasons[i]),
                i == _seasonIdx,
                () => setState(() => _seasonIdx = i),
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _tab(String label, bool active, VoidCallback onTap) {
    return GestureDetector(
      onTap: onTap,
      behavior: HitTestBehavior.opaque,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
        decoration: BoxDecoration(
          color: active
              ? VelaColors.accent
              : Colors.white.withValues(alpha: 0.08),
          borderRadius: BorderRadius.circular(4),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            fontWeight: active ? FontWeight.w600 : FontWeight.w400,
            color: active ? Colors.white : Colors.white70,
          ),
        ),
      ),
    );
  }

  Widget _episodeGrid(SeriesSeason season) {
    final eps = season.episodes.where((e) => e.id > 0).toList();
    return GridView.builder(
      // 换季时重建网格，滚动位置回到顶部。
      key: ValueKey('eps-${season.id}-${season.seasonNumber}'),
      padding: const EdgeInsets.fromLTRB(6, 6, 6, 96),
      gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
        maxCrossAxisExtent: 52,
        mainAxisSpacing: 4,
        crossAxisSpacing: 4,
        childAspectRatio: 1.25,
      ),
      itemCount: eps.length,
      itemBuilder: (context, i) {
        final ep = eps[i];
        final n = ep.episodeNumber > 0 ? ep.episodeNumber : i + 1;
        return _cell(
          '$n',
          ep.id == widget.currentEpisodeId,
          () => widget.onSelectEpisode?.call(ep, _seasonIdx),
        );
      },
    );
  }

  Widget _discGrid() {
    return GridView.builder(
      padding: const EdgeInsets.fromLTRB(6, 6, 6, 96),
      gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
        maxCrossAxisExtent: 52,
        mainAxisSpacing: 4,
        crossAxisSpacing: 4,
        childAspectRatio: 1.25,
      ),
      itemCount: widget.discCount,
      itemBuilder: (context, i) => _cell(
        '${i + 1}',
        i == widget.currentDisc,
        () => widget.onSelectDisc?.call(i),
      ),
    );
  }

  Widget _cell(String label, bool active, VoidCallback onTap) {
    return GestureDetector(
      onTap: onTap,
      behavior: HitTestBehavior.opaque,
      child: Container(
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: active
              ? VelaColors.accent
              : Colors.white.withValues(alpha: 0.10),
          borderRadius: BorderRadius.circular(4),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            fontWeight: active ? FontWeight.w600 : FontWeight.w400,
            color: active ? Colors.white : Colors.white70,
            fontFeatures: const [FontFeature.tabularFigures()],
          ),
        ),
      ),
    );
  }
}
