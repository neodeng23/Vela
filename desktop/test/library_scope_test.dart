import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/library_scope.dart';
import 'package:vela_desktop/models.dart';

Library _lib(int id) => Library(
  id: id,
  name: 'L$id',
  kind: 'jav',
  source: '115',
  videoCount: 10,
  matchedCount: 9,
  unmatchedCount: 1,
);

void main() {
  test('LibraryScope toggles each library independently', () {
    final scope = LibraryScope(ApiClient('http://127.0.0.1:1'));
    scope.libraries = [_lib(1), _lib(2), _lib(3)];
    expect(scope.isAll, isTrue);
    expect(scope.selected, {1, 2, 3});
    expect(scope.csv, '1,2,3');

    // Toggle off J (id 1); others stay enabled.
    scope.toggle(1);
    expect(scope.contains(1), isFalse);
    expect(scope.contains(2), isTrue);
    expect(scope.selected, {2, 3});
    expect(scope.csv, '2,3');
    expect(scope.filtered, isTrue);

    // Toggle it back on.
    scope.toggle(1);
    expect(scope.isAll, isTrue);

    // Solo select, then all hidden, then reset.
    scope.selectOnly(2);
    expect(scope.selected, {2});
    expect(scope.csv, '2');
    scope.toggle(2);
    expect(scope.isNone, isTrue);
    expect(scope.selected, isEmpty);
    expect(scope.csv, '0');
    scope.clear();
    expect(scope.isAll, isTrue);
    scope.dispose();
  });
}
