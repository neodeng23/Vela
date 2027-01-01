import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/pages/admin_page.dart';

void main() {
  group('latestAddedDuplicateFileId', () {
    test('picks the file added later (created_at), order independent', () {
      expect(
        latestAddedDuplicateFileId([
          {'id': 8245, 'created_at': '2026-12-24T08:23:39Z'},
          {'id': 27106, 'created_at': '2026-12-30T16:17:31Z'},
        ]),
        27106,
      );
      expect(
        latestAddedDuplicateFileId([
          {'id': 27106, 'created_at': '2026-12-30T16:17:31Z'},
          {'id': 8245, 'created_at': '2026-12-24T08:23:39Z'},
        ]),
        27106,
      );
    });
    test('ties break by id, missing created_at tolerated, empty = 0', () {
      expect(
        latestAddedDuplicateFileId([
          {'id': 3, 'created_at': 'x'},
          {'id': 4, 'created_at': 'x'},
        ]),
        4,
      );
      expect(
        latestAddedDuplicateFileId([
          {'id': 3},
          {'id': 4},
        ]),
        4,
      );
      expect(latestAddedDuplicateFileId(const <Map<String, dynamic>>[]), 0);
    });
  });

  group('canReplaceDuplicateWork', () {
    test(
      'allows two-file groups from the same source with the same extension',
      () {
        expect(
          canReplaceDuplicateWork([
            {'id': 1, 'library_source': '115', 'file_name': 'JUY-300.mp4'},
            {'id': 2, 'library_source': '115', 'file_name': 'JUY-300-LTX.mp4'},
          ]),
          isTrue,
        );
      },
    );
    test('rejects other counts, mixed sources and mixed extensions', () {
      expect(
        canReplaceDuplicateWork([
          {'id': 1, 'library_source': '115', 'file_name': 'a.mp4'},
          {'id': 2, 'library_source': '115', 'file_name': 'b.mp4'},
          {'id': 3, 'library_source': '115', 'file_name': 'c.mp4'},
        ]),
        isFalse,
      );
      expect(
        canReplaceDuplicateWork([
          {'id': 1, 'library_source': '115', 'file_name': 'a.mp4'},
          {'id': 2, 'library_source': 'local', 'file_name': 'b.mp4'},
        ]),
        isFalse,
      );
      expect(
        canReplaceDuplicateWork([
          {'id': 1, 'library_source': '115', 'file_name': 'a.mp4'},
          {'id': 2, 'library_source': '115', 'file_name': 'b.mkv'},
        ]),
        isFalse,
      );
      expect(canReplaceDuplicateWork(const <Map<String, dynamic>>[]), isFalse);
    });
  });
}
