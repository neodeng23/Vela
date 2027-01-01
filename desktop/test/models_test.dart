import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/models.dart';

void main() {
  test('AppConfig.normalizeUrl adds scheme and trims slashes', () {
    expect(
      AppConfig.normalizeUrl(' 192.168.1.101:7788/ '),
      'http://192.168.1.101:7788',
    );
    expect(
      AppConfig.normalizeUrl('https://mac.local:7789/'),
      'https://mac.local:7789',
    );
    expect(AppConfig.normalizeUrl(''), '');
    const standalone = AppConfig(mode: AppMode.standalone, baseUrl: '');
    expect(standalone.effectiveBase, AppConfig.standaloneBase);
    expect(standalone.isStandalone, isTrue);
  });

  test('WorkDetail parses server JSON shape', () {
    final d = WorkDetail.fromJson({
      'id': 905,
      'kind': 'movie',
      'title': '一战再战',
      'year': 2025,
      'critic_rating': 7.6,
      'jav_number': '',
      'persons': [
        {'person_id': 1, 'name': 'A', 'role': 'actor'},
      ],
      'tags': [
        {'id': 2, 'name': '动作'},
      ],
      'images': [
        {'id': 26, 'kind': 'backdrop', 'path': 'a.jpg'},
        {'id': 27, 'kind': 'poster', 'path': 'p.jpg'},
      ],
      'files': [
        {
          'id': 1044,
          'file_kind': 'video',
          'relative_path': 'x/y.mp4',
          'file_name': 'y.mp4',
          'size_bytes': 123,
          'valid': 1,
        },
      ],
      'progress': {'position_sec': 30, 'duration_sec': 100, 'finished': false},
    });
    expect(d.id, 905);
    expect(d.title, '一战再战');
    expect(d.posterImageId, 27);
    expect(d.persons.single.name, 'A');
    expect(d.tags.single.name, '动作');
    expect(d.files.single.fileName, 'y.mp4');
    expect(d.progress!.positionSec, 30);
    expect(d.progress!.finished, isFalse);
  });

  test('WorkPage and PlayPlan parse', () {
    final page = WorkPage.fromJson({
      'items': [
        {'id': 1, 'title': 'X', 'poster_id': 9, 'year': 2024},
      ],
      'total': 10,
      'page': 1,
      'limit': 60,
    });
    expect(page.items.single.posterId, 9);
    expect(page.total, 10);
    final plan = PlayPlan.fromJson({
      'level': 5,
      'protocol': 'hls',
      'src': '/api/files/1/hls/index.m3u8?w=1920',
      'processing': false,
      'reason': 'transcode',
      'playCheck': 'bad',
    });
    expect(plan.protocol, 'hls');
    expect(plan.level, 5);
    expect(plan.processing, isFalse);
    expect(plan.playCheck, 'bad');
    // 老响应没这个字段 → 空串（不自动分轨）。
    expect(PlayPlan.fromJson({'level': 1}).playCheck, '');
  });

  test(
    'groupWorkPersons splits cast / directors / writers and dedupes by id',
    () {
      PersonRef p(int id, String name, String role) =>
          PersonRef(id: id, name: name, role: role);
      final g = groupWorkPersons([
        p(1, '演员甲', 'actor'),
        p(2, '演员乙', 'actress'),
        p(3, '导演甲', 'director'),
        p(4, '编剧甲', 'writer'),
        p(1, '演员甲', 'actor'),
      ]);
      expect(g.cast.map((e) => e.id).toList(), [1, 2]);
      expect(g.directors.map((e) => e.id).toList(), [3]);
      expect(g.writers.map((e) => e.id).toList(), [4]);
      final empty = groupWorkPersons(const <PersonRef>[]);
      expect(empty.cast, isEmpty);
      expect(empty.directors, isEmpty);
      expect(empty.writers, isEmpty);
    },
  );

  test('ApiClient resolves relative playback and image paths', () {
    final api = ApiClient('http://127.0.0.1:7788/');
    expect(api.baseUrl, 'http://127.0.0.1:7788');
    expect(
      api.resolveUrl('/api/files/1/stream'),
      'http://127.0.0.1:7788/api/files/1/stream',
    );
    expect(
      api.resolveUri('/api/works', {'limit': '5', 'q': 'abc'}).toString(),
      'http://127.0.0.1:7788/api/works?limit=5&q=abc',
    );
    expect(
      api.imageUrl(26, width: 300),
      'http://127.0.0.1:7788/image/26?w=300',
    );
    // An absolute src is preserved as-is.
    expect(
      api.resolveUrl('https://cdn.example/a.m3u8'),
      'https://cdn.example/a.m3u8',
    );
    api.close();
  });
}
