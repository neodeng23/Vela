import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/library_scope.dart';

void main() {
  test('LibraryScope single / multi / clear semantics', () {
    final scope = LibraryScope(ApiClient('http://127.0.0.1:1'));
    expect(scope.isAll, isTrue);
    scope.selectOnly(1);
    expect(scope.selected, {1});
    expect(scope.csv, '1');
    scope.toggle(2);
    expect(scope.selected, {1, 2});
    expect(scope.csv, '1,2');
    scope.selectOnly(3);
    expect(scope.selected, {3});
    scope.toggle(3);
    expect(scope.isAll, isTrue);
    scope.toggle(2);
    scope.clear();
    expect(scope.isAll, isTrue);
    scope.dispose();
  });
}
