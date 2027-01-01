import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/models.dart';
import 'package:vela_desktop/pages/player/episode_picker.dart';
import 'package:vela_desktop/theme.dart';

SeriesSeason _season(int n, List<(int, int)> eps) => SeriesSeason(
  id: n,
  seasonNumber: n,
  name: '',
  episodes: [
    for (final (id, num) in eps)
      SeriesEpisode(id: id, title: '', episodeNumber: num),
  ],
);

Widget _wrap(Widget child) => MaterialApp(
  theme: buildVelaTheme(),
  home: Scaffold(
    body: Center(child: SizedBox(width: 200, height: 320, child: child)),
  ),
);

void main() {
  testWidgets('剧集模式：季 tab 在顶部，可切季，点集号回调对应集与季', (tester) async {
    final seasons = [
      _season(1, [(11, 1), (12, 2), (13, 3)]),
      _season(2, [(21, 1), (22, 2)]),
    ];
    final picked = <(int, int)>[];
    await tester.pumpWidget(
      _wrap(
        EpisodePickerPanel(
          seasons: seasons,
          currentEpisodeId: 12,
          onSelectEpisode: (ep, si) => picked.add((ep.id, si)),
          discCount: 0,
          currentDisc: 0,
          onSelectDisc: null,
        ),
      ),
    );

    expect(find.text('第1季'), findsOneWidget);
    expect(find.text('第2季'), findsOneWidget);
    expect(find.text('1'), findsOneWidget);
    expect(find.text('3'), findsOneWidget);

    await tester.tap(find.text('3'));
    expect(picked.last, (13, 0));

    await tester.tap(find.text('第2季'));
    await tester.pump();
    // 第 2 季只有 2 集：3 不见了。
    expect(find.text('3'), findsNothing);
    await tester.tap(find.text('2'));
    expect(picked.last, (22, 1));
  });

  testWidgets('集数多：季 tab 固定，集号列表独立滚动', (tester) async {
    final seasons = [
      _season(1, [for (var i = 1; i <= 120; i++) (100 + i, i)]),
      _season(2, [(300, 1)]),
    ];
    await tester.pumpWidget(
      _wrap(
        EpisodePickerPanel(
          seasons: seasons,
          currentEpisodeId: 101,
          onSelectEpisode: (_, _) {},
          discCount: 0,
          currentDisc: 0,
          onSelectDisc: null,
        ),
      ),
    );
    expect(find.text('100'), findsNothing, reason: '长列表懒加载，远处集号一开始没建');

    await tester.drag(find.byType(GridView), const Offset(0, -1500));
    await tester.pump();
    expect(find.text('120'), findsOneWidget, reason: '滚下去能看到后面的集号');
    // 滚动后季 tab 仍然固定在顶部。
    expect(find.text('第1季'), findsOneWidget);
    expect(find.text('第2季'), findsOneWidget);
  });

  testWidgets('多碟片模式（无剧集数据）：显示碟号并回调序号', (tester) async {
    final picked = <int>[];
    await tester.pumpWidget(
      _wrap(
        EpisodePickerPanel(
          seasons: const [],
          currentEpisodeId: 0,
          onSelectEpisode: null,
          discCount: 3,
          currentDisc: 1,
          onSelectDisc: picked.add,
        ),
      ),
    );
    expect(find.text('1'), findsOneWidget);
    expect(find.text('2'), findsOneWidget);
    expect(find.text('3'), findsOneWidget);

    await tester.tap(find.text('3'));
    expect(picked, [2]);
  });
}
