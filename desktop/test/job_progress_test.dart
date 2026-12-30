import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/job_progress.dart';

Map<String, dynamic> job(
  String type,
  String status, {
  Map<String, dynamic>? detail,
  double progress = 0,
}) => <String, dynamic>{
  'id': 1,
  'type': type,
  'status': status,
  'progress': progress,
  'detail': detail,
};

void main() {
  test('scan without total is indeterminate with phase label', () {
    final starting = jobProgressInfo(
      job(
        'scan',
        'running',
        detail: {'phase': 'starting', 'done': 0, 'total': 0},
      ),
    );
    expect(starting.indeterminate, isTrue);
    expect(starting.pct, isNull);
    expect(starting.label, contains('准备扫描'));

    final listing = jobProgressInfo(
      job(
        'scan',
        'running',
        detail: {'phase': 'listing', 'done': 0, 'total': 0},
      ),
    );
    expect(listing.indeterminate, isTrue);
    expect(listing.label, contains('列出文件'));
  });

  test('scan reports real percentages per phase', () {
    final listing = jobProgressInfo(
      job(
        'scan',
        'running',
        detail: {'phase': 'listing', 'done': 1150, 'total': 2300},
      ),
    );
    expect(listing.indeterminate, isFalse);
    expect(listing.pct, 50);
    expect(listing.label, '正在列出文件 1150/2300');
    expect(listing.stageText, '阶段 1/4');

    final listingLocal = jobProgressInfo(
      job(
        'scan',
        'running',
        detail: {'phase': 'listing', 'done': 400, 'total': 0},
      ),
    );
    expect(listingLocal.indeterminate, isTrue);
    expect(listingLocal.label, '正在列出文件（已发现 400 个）');

    final dirs = jobProgressInfo(
      job('scan', 'running', detail: {'phase': 'dirs', 'done': 3, 'total': 12}),
    );
    expect(dirs.indeterminate, isFalse);
    expect(dirs.pct, 25);
    expect(dirs.label, '正在解析目录 3/12');
    expect(dirs.stageText, '阶段 2/4');
    expect(jobProgressBadge(dirs), '阶段 2/4');

    final confirming = jobProgressInfo(
      job(
        'scan',
        'running',
        detail: {'phase': 'confirming', 'done': 2, 'total': 6},
      ),
    );
    expect(confirming.pct, 33);
    expect(confirming.label, '正在确认消失文件 2/6');

    final videos = jobProgressInfo(
      job(
        'scan',
        'running',
        detail: {'phase': 'videos', 'done': 3, 'total': 10},
      ),
    );
    expect(videos.pct, 30);
    expect(videos.label, '处理视频 3/10');
  });

  test('scrape shows 0/N immediately and updates stats', () {
    final started = jobProgressInfo(
      job(
        'scrape',
        'running',
        detail: {'phase': 'scraping', 'done': 0, 'total': 20},
      ),
    );
    expect(started.indeterminate, isFalse);
    expect(started.pct, 0);
    expect(started.label, '正在刮削 0/20');

    final mid = jobProgressInfo(
      job(
        'scrape',
        'running',
        detail: {
          'phase': 'scraping',
          'done': 5,
          'total': 20,
          'ok': 3,
          'not_found': 1,
          'skipped': 1,
          'errors': 0,
        },
      ),
    );
    expect(mid.pct, 25);
    expect(mid.detail, '成功 3 · 未找到 1 · 跳过 1');

    final preparing = jobProgressInfo(
      job('scrape', 'running', detail: {'phase': 'starting'}),
    );
    expect(preparing.indeterminate, isTrue);
    expect(preparing.label, contains('准备刮削'));
  });

  test('organize scan is indeterminate with scanned dir count', () {
    final info = jobProgressInfo(
      job(
        'organize',
        'running',
        detail: {'phase': 'scanning', 'dirs_scanned': 12},
      ),
    );
    expect(info.indeterminate, isTrue);
    expect(info.label, contains('12 个目录'));
  });

  test('finished job uses progress and summary line reports stats', () {
    final done = jobProgressInfo(
      job('scan', 'done', progress: 1, detail: {'new': 2}),
    );
    expect(done.pct, 100);
    expect(done.indeterminate, isFalse);

    expect(
      jobSummaryLine(
        job(
          'scan',
          'running',
          detail: {'phase': 'listing', 'done': 0, 'total': 0},
        ),
      ),
      '正在列出文件…',
    );
    expect(
      jobSummaryLine(
        job(
          'scrape',
          'done',
          detail: {'ok': 4, 'not_found': 1, 'skipped': 0, 'errors': 0},
        ),
      ),
      '成功 4 · 未找到 1 · 跳过 0 · 错误 0',
    );
    expect(isActiveJob(job('scan', 'queued')), isTrue);
    expect(isActiveJob(job('scan', 'done')), isFalse);
  });

  test('finishedJobsBetween reports transitions once only', () {
    final items = [
      {'id': 1, 'status': 'done'},
      {'id': 2, 'status': 'running'},
      {'id': 3, 'status': 'failed'},
    ];
    final finished = finishedJobsBetween({1, 2}, {1, 2}, items);
    expect(finished.map((j) => j['id']).toList(), [1, 3]);
    expect(finishedJobsBetween({1, 2, 3}, {2}, items), isEmpty);
  });

  test('formats elapsed runtime for active and finished jobs', () {
    expect(formatElapsed(0), '0 秒');
    expect(formatElapsed(59), '59 秒');
    expect(formatElapsed(60), '1 分');
    expect(formatElapsed(138), '2 分 18 秒');
    expect(formatElapsed(3660), '1 小时 1 分');
    final start = DateTime.utc(2026, 12, 30, 3);
    expect(
      jobElapsedText({
        'started_at': '2026-12-30T03:00:00Z',
      }, now: start.add(const Duration(seconds: 138))),
      '2 分 18 秒',
    );
    expect(
      jobElapsedText({
        'started_at': '2026-12-30T03:00:00Z',
        'finished_at': '2026-12-30T03:02:18Z',
      }),
      '2 分 18 秒',
    );
    expect(jobElapsedText({}), '');
  });
}
