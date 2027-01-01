import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/desktop_state.dart';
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

  test('selectStartupLibrary 只选「影视」库（mixed）；没有这种库就不动', () {
    final dir = Directory.systemTemp.createTempSync('vela_scope_startup_');
    final prev = DesktopStateStore.debugPathOverride;
    DesktopStateStore.debugPathOverride =
        '${dir.path}${Platform.pathSeparator}desktop_state.json';
    addTearDown(() {
      DesktopStateStore.debugPathOverride = prev;
      try {
        if (dir.existsSync()) dir.deleteSync(recursive: true);
      } catch (_) {}
    });

    final scope = LibraryScope(ApiClient('http://127.0.0.1:1'));
    scope.libraries = [
      _lib(1),
      Library(
        id: 8,
        name: '影视',
        kind: 'mixed',
        source: '115',
        videoCount: 2702,
        matchedCount: 2702,
        unmatchedCount: 0,
      ),
      _lib(9),
    ];
    scope.selectStartupLibrary();
    expect(scope.selected, {8});
    scope.dispose();

    // 没有 mixed / 影视 库 → 保持原来的选择（默认全选）
    final other = LibraryScope(ApiClient('http://127.0.0.1:1'));
    other.libraries = [_lib(1), _lib(2)];
    other.selectStartupLibrary();
    expect(other.isAll, isTrue);
    other.dispose();
  });
}
