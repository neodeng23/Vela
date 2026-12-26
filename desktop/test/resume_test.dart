import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/resume.dart';

void main() {
  test('does not prompt for short positions', () {
    expect(resolvePlaybackResumePosition(0, 3000), isNull);
    expect(resolvePlaybackResumePosition(10, 3000), isNull);
    expect(resolvePlaybackResumePosition(11, 3000), 11);
  });

  test('does not prompt near the end', () {
    expect(resolvePlaybackResumePosition(100, 130), isNull);
    expect(resolvePlaybackResumePosition(100, 131), 100);
  });

  test('ignores duration when unknown', () {
    expect(resolvePlaybackResumePosition(100, 0), 100);
  });
}
