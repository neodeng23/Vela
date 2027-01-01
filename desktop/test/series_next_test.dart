import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/models.dart';
import 'package:vela_desktop/pages/series_page.dart';

SeriesDetail _series() => SeriesDetail.fromJson({
  'id': 1,
  'title': 'T',
  'episode_count': 4,
  'seasons': [
    {
      'id': 1,
      'season_number': 1,
      'episodes': [
        {'id': 11, 'title': 'E1', 'episode_number': 1},
        {'id': 0, 'title': 'placeholder', 'episode_number': 0},
        {'id': 12, 'title': 'E2', 'episode_number': 2},
      ],
    },
    {
      'id': 2,
      'season_number': 2,
      'episodes': [
        {'id': 21, 'title': 'S2E1', 'episode_number': 1},
      ],
    },
  ],
});

void main() {
  test('nextEpisodeAfter walks episodes across seasons and skips id 0', () {
    final d = _series();
    final next = nextEpisodeAfter(d, 11);
    expect(next?.episode.id, 12);
    expect(next?.seasonIndex, 0);

    final cross = nextEpisodeAfter(d, 12);
    expect(cross?.episode.id, 21);
    expect(cross?.seasonIndex, 1);

    expect(nextEpisodeAfter(d, 21), isNull);
    expect(nextEpisodeAfter(d, 999), isNull);
  });

  test(
    'previousEpisodeBefore walks episodes across seasons and skips id 0',
    () {
      final d = _series();
      expect(previousEpisodeBefore(d, 11), isNull);
      final prev = previousEpisodeBefore(d, 12);
      expect(prev?.episode.id, 11);
      expect(prev?.seasonIndex, 0);

      final cross = previousEpisodeBefore(d, 21);
      expect(cross?.episode.id, 12);
      expect(cross?.seasonIndex, 0);

      expect(previousEpisodeBefore(d, 999), isNull);
    },
  );

  test('episodePosById finds the episode and its season index', () {
    final d = _series();
    final pos = episodePosById(d, 21);
    expect(pos?.episode.id, 21);
    expect(pos?.seasonIndex, 1);
    expect(episodePosById(d, 999), isNull);
  });
}
