import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/updater/app_version.dart';

void main() {
  group('AppVersion 解析', () {
    test('解析带 build 的版本 0.0.2+2', () {
      final v = AppVersion.tryParse('0.0.2+2');
      expect(v, isNotNull);
      expect(v!.major, 0);
      expect(v.minor, 0);
      expect(v.patch, 2);
      expect(v.build, 2);
      expect(v.version, '0.0.2');
      expect(v.full, '0.0.2+2');
      expect(v.display, 'v0.0.2 (build 2)');
      expect(v.toString(), '0.0.2+2');
    });

    test('解析不带 build 的版本，build 默认为 0', () {
      final v = AppVersion.tryParse('1.2.3');
      expect(v, isNotNull);
      expect(v!.build, 0);
      expect(v.version, '1.2.3');
      expect(v.full, '1.2.3');
      expect(v.display, 'v1.2.3');
      expect(v.toString(), '1.2.3');
    });

    test('解析时忽略首尾空白', () {
      expect(
        AppVersion.tryParse('  0.0.2+2  '),
        const AppVersion(0, 0, 2, build: 2),
      );
    });

    test('parse 对合法输入返回版本，对非法输入抛 FormatException', () {
      expect(AppVersion.parse('0.0.2+2'), const AppVersion(0, 0, 2, build: 2));
      expect(() => AppVersion.parse('bad'), throwsFormatException);
    });

    test('非法输入返回 null：缺段、非数字、负号、空串、多后缀', () {
      for (final raw in <String>[
        '',
        '1',
        '1.2',
        '1.2.3.4',
        'v1.2.3',
        '1.2.3+',
        '1.2.3+build',
        '1.2.3-rc1',
        '1.2.3+4+5',
        'a.b.c',
        '-1.2.3',
        '1.-2.3',
        '1.2.3 4',
        '1.2.3+4 5',
        '1.2. 3',
      ]) {
        expect(AppVersion.tryParse(raw), isNull, reason: '输入 "$raw" 应非法');
      }
    });

    test('整数溢出导致的非法大数返回 null', () {
      expect(AppVersion.tryParse('999999999999999999999999.0.0'), isNull);
      expect(AppVersion.tryParse('0.0.1+999999999999999999999999'), isNull);
    });
  });

  group('AppVersion 比较', () {
    test('三段比较忽略 build', () {
      const a = AppVersion(0, 0, 2, build: 3);
      const b = AppVersion(0, 0, 2, build: 2);
      expect(a.compareTo(b), 0);
      expect(b.compareTo(a), 0);
      expect(a.isNewerThan(b), isFalse);
      expect(b.isNewerThan(a), isFalse);
    });

    test('major / minor / patch 依次决定大小', () {
      expect(
        const AppVersion(1, 0, 0).compareTo(const AppVersion(0, 9, 9)),
        greaterThan(0),
      );
      expect(
        const AppVersion(0, 1, 0).compareTo(const AppVersion(0, 0, 9)),
        greaterThan(0),
      );
      expect(
        const AppVersion(0, 0, 2).compareTo(const AppVersion(0, 0, 1)),
        greaterThan(0),
      );
      expect(
        const AppVersion(0, 0, 1).compareTo(const AppVersion(0, 0, 2)),
        lessThan(0),
      );
      expect(
        const AppVersion(0, 10, 0).compareTo(const AppVersion(0, 9, 0)),
        greaterThan(0),
      );
      expect(const AppVersion(1, 2, 3).compareTo(const AppVersion(1, 2, 3)), 0);
    });

    test('isNewerThan 仅在版本段更大时为真', () {
      const current = AppVersion(0, 0, 2, build: 2);
      expect(const AppVersion(0, 0, 3).isNewerThan(current), isTrue);
      expect(const AppVersion(0, 0, 2, build: 3).isNewerThan(current), isFalse);
      expect(const AppVersion(0, 0, 2).isNewerThan(current), isFalse);
      expect(const AppVersion(0, 0, 1).isNewerThan(current), isFalse);
    });

    test('== 与 hashCode 包含 build，与 compareTo 语义区分', () {
      const a = AppVersion(0, 0, 2, build: 3);
      const b = AppVersion(0, 0, 2, build: 2);
      const c = AppVersion(0, 0, 2, build: 3);
      expect(a == b, isFalse);
      expect(a == c, isTrue);
      expect(a.hashCode, c.hashCode);
      expect(a.hashCode == b.hashCode, isFalse);
      expect(a == const AppVersion(0, 0, 2), isFalse);
      expect(a == '0.0.2+3', isFalse);
    });
  });
}
