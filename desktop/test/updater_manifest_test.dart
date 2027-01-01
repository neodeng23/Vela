import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/shell_platform.dart';
import 'package:vela_desktop/updater/app_version.dart';
import 'package:vela_desktop/updater/update_manifest.dart';

const String _repo = 'https://github.com/neodeng23/Vela';
const String _sha =
    '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef';

Map<String, dynamic> validManifest() => <String, dynamic>{
  'schema_version': 1,
  'version': '0.0.3',
  'build': 3,
  'tag': 'v0.0.3',
  'built_at': '2026-12-27T08:30:00Z',
  'release_url': '$_repo/releases/tag/v0.0.3',
  'notes': '本次更新：\n- 修复问题\n- 优化体验',
  'assets': <String, dynamic>{
    'windows-x64': <String, dynamic>{
      'name': 'Vela-0.0.3-windows-x64.zip',
      'url': '$_repo/releases/download/v0.0.3/Vela-0.0.3-windows-x64.zip',
      'size': 12345678,
      'installed_size': 34567890,
      'sha256': _sha,
    },
  },
};

String encode(Map<String, dynamic> m) => jsonEncode(m);

Matcher throwsManifest([String? messagePart]) => throwsA(
  allOf(
    isA<UpdateManifestException>(),
    messagePart == null
        ? anything
        : predicate<UpdateManifestException>(
            (e) => e.message.contains(messagePart),
            'message contains "$messagePart"',
          ),
  ),
);

void main() {
  group('parseUpdateManifest 合法清单', () {
    test('解析全部字段与资产', () {
      final m = parseUpdateManifest(encode(validManifest()));
      expect(m.schemaVersion, 1);
      expect(m.version, const AppVersion(0, 0, 3));
      expect(m.versionText, '0.0.3');
      expect(m.build, 3);
      expect(m.tag, 'v0.0.3');
      expect(m.builtAt, DateTime.utc(2026, 12, 27, 8, 30));
      expect(m.builtAt.isUtc, isTrue);
      expect(m.releaseUrl, '$_repo/releases/tag/v0.0.3');
      expect(m.notes, '本次更新：\n- 修复问题\n- 优化体验');
      expect(m.asset.name, 'Vela-0.0.3-windows-x64.zip');
      expect(
        m.asset.url,
        '$_repo/releases/download/v0.0.3/Vela-0.0.3-windows-x64.zip',
      );
      expect(m.asset.size, 12345678);
      expect(m.asset.installedSize, 34567890);
      expect(m.asset.sha256, _sha);
      final local = m.builtAt.toLocal();
      String two(int n) => n.toString().padLeft(2, '0');
      expect(
        m.builtAtLocalText,
        '${local.year}-${two(local.month)}-${two(local.day)} '
        '${two(local.hour)}:${two(local.minute)}',
      );
    });

    test('未知字段被忽略（根、资产、windows-x64 内）', () {
      final raw = validManifest();
      raw['future_field'] = {'a': 1};
      final assets = raw['assets'] as Map<String, dynamic>;
      assets['linux-x64'] = {'whatever': true};
      (assets['windows-x64'] as Map<String, dynamic>)['extra'] = 'ignored';
      final m = parseUpdateManifest(encode(raw));
      expect(m.versionText, '0.0.3');
      expect(m.asset.name, 'Vela-0.0.3-windows-x64.zip');
    });

    test('notes 可为空字符串', () {
      final raw = validManifest()..['notes'] = '';
      expect(parseUpdateManifest(encode(raw)).notes, isEmpty);
    });

    test('build 可为 0，资产 size 可为 1，installed_size 可为 1', () {
      final raw = validManifest()..['build'] = 0;
      final win =
          (raw['assets'] as Map<String, dynamic>)['windows-x64']
              as Map<String, dynamic>;
      win['size'] = 1;
      win['installed_size'] = 1;
      final m = parseUpdateManifest(encode(raw));
      expect(m.build, 0);
      expect(m.asset.size, 1);
      expect(m.asset.installedSize, 1);
    });

    test('built_at 支持带毫秒的 UTC RFC3339 形式', () {
      final raw = validManifest()..['built_at'] = '2026-12-27T08:30:00.123Z';
      final m = parseUpdateManifest(encode(raw));
      expect(m.builtAt.isUtc, isTrue);
      expect(m.builtAt.millisecond, 123);
    });

    test('资产名与版本严格匹配规则 Vela-<version>-windows-x64.zip', () {
      final raw = validManifest();
      final win =
          (raw['assets'] as Map<String, dynamic>)['windows-x64']
              as Map<String, dynamic>;
      win['name'] = 'Vela-0.0.3-windows-x64.zip';
      expect(
        parseUpdateManifest(encode(raw)).asset.name,
        'Vela-0.0.3-windows-x64.zip',
      );
      for (final bad in <String>[
        'Vela-0.0.4-windows-x64.zip',
        'Vela-0.0.3-windows-arm64.zip',
        'Vela-0.0.3-windows-x64.ZIP',
        'vela-0.0.3-windows-x64.zip',
        'Vela-0.0.3-windows-x64.zip.bak',
        'Vela-0.0.3-windows-x64',
        'Vela-0.0.3-windows-x64.zip/../evil',
      ]) {
        win['name'] = bad;
        win['url'] = '$_repo/releases/download/v0.0.3/$bad';
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('资产名'),
          reason: 'name=$bad',
        );
      }
    });
  });

  group('parseUpdateManifest 非法清单', () {
    test('非法 JSON / 根不是对象 / 超大小', () {
      expect(
        () => parseUpdateManifest('not json'),
        throwsManifest('不是合法 JSON'),
      );
      expect(() => parseUpdateManifest(''), throwsManifest('不是合法 JSON'));
      expect(() => parseUpdateManifest('[]'), throwsManifest('根节点必须是对象'));
      expect(() => parseUpdateManifest('"x"'), throwsManifest('根节点必须是对象'));
      expect(() => parseUpdateManifest('1'), throwsManifest('根节点必须是对象'));
      final huge = ' ' * (256 * 1024 + 1);
      expect(() => parseUpdateManifest(huge), throwsManifest('超过大小上限'));
    });

    test('schema_version 必须为 1', () {
      for (final bad in <Object?>[null, 0, 2, '1', 1.0, true]) {
        final raw = validManifest()..['schema_version'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('schema_version'),
          reason: '$bad',
        );
      }
    });

    test('version 字段格式非法', () {
      for (final bad in <Object?>[
        null,
        3,
        '',
        'v0.0.3',
        '0.0.3+3',
        '0.0',
        '0.0.3.4',
        '0.0.3-rc1',
        'a.b.c',
      ]) {
        final raw = validManifest()..['version'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest(),
          reason: 'version=$bad',
        );
      }
    });

    test('build 非整数或为负', () {
      for (final bad in <Object?>[null, '3', 3.0, -1, true]) {
        final raw = validManifest()..['build'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('build'),
          reason: 'build=$bad',
        );
      }
    });

    test('tag 必须为 v<version>', () {
      for (final bad in <Object?>[
        null,
        3,
        '',
        '0.0.3',
        'v0.0.4',
        'v0.0.3 ',
        'V0.0.3',
        'v0.0.3+3',
      ]) {
        final raw = validManifest()..['tag'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('tag'),
          reason: 'tag=$bad',
        );
      }
    });

    test('built_at 必须为 UTC RFC3339，非 UTC 或非时间拒绝', () {
      for (final bad in <Object?>[
        null,
        123,
        '',
        '2026-12-27 08:30:00',
        '2026-12-27T08:30:00',
        '2026-12-27T08:30:00+08:00',
        '2026-12-27T08:30:00-05:00',
        '2026-12-27T08:30:00+00:00',
        '2026-12-27',
        'not-a-date',
      ]) {
        final raw = validManifest()..['built_at'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('built_at'),
          reason: 'built_at=$bad',
        );
      }
    });

    test('release_url 必须指向本仓库 Release 页面', () {
      for (final bad in <Object?>[
        null,
        1,
        '',
        'https://evil.example/releases/tag/v0.0.3',
        'https://github.com/other/Vela/releases/tag/v0.0.3',
        'https://github.com/neodeng23/Vela/releases/download/v0.0.3',
        'http://github.com/neodeng23/Vela/releases/tag/v0.0.3',
        'https://github.com/neodeng23/Vela/releases',
      ]) {
        final raw = validManifest()..['release_url'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('release_url'),
          reason: 'release_url=$bad',
        );
      }
    });

    test('notes 非字符串或超过 32KiB', () {
      for (final bad in <Object?>[null, 1, true]) {
        final raw = validManifest()..['notes'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('notes'),
          reason: 'notes=$bad',
        );
      }
      // 32KiB 边界以内合法。
      final raw = validManifest()..['notes'] = 'a' * (32 * 1024);
      expect(parseUpdateManifest(encode(raw)).notes.length, 32 * 1024);
      // 单字节字符超 1 字节即拒绝（UTF-8 字节数计算）。
      raw['notes'] = 'a' * (32 * 1024 + 1);
      expect(
        () => parseUpdateManifest(encode(raw)),
        throwsManifest('更新说明超过大小上限'),
      );
      // 多字节字符按 UTF-8 字节计：10923 个汉字 = 32769 字节 > 32KiB。
      raw['notes'] = '更' * 10923;
      expect(
        () => parseUpdateManifest(encode(raw)),
        throwsManifest('更新说明超过大小上限'),
      );
      raw['notes'] = '更' * 10922;
      expect(parseUpdateManifest(encode(raw)).notes.length, 10922);
    });

    test('缺少 assets 或 windows-x64', () {
      final noAssets = validManifest()..remove('assets');
      expect(
        () => parseUpdateManifest(encode(noAssets)),
        throwsManifest('缺少 assets'),
      );
      for (final bad in <Object?>[null, 'x', 1]) {
        final raw = validManifest()..['assets'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('缺少 assets'),
          reason: '$bad',
        );
      }
      final noWin = validManifest();
      (noWin['assets'] as Map<String, dynamic>).remove('windows-x64');
      expect(
        () => parseUpdateManifest(encode(noWin)),
        throwsManifest('windows-x64'),
      );
      final linuxOnly = validManifest();
      final win = (linuxOnly['assets'] as Map<String, dynamic>).remove(
        'windows-x64',
      );
      (linuxOnly['assets'] as Map<String, dynamic>)['linux-x64'] = win;
      expect(
        () => parseUpdateManifest(encode(linuxOnly)),
        throwsManifest('windows-x64'),
      );
    });

    test('资产 name 非法：空、路径分隔符、上跳、盘符冒号', () {
      final raw = validManifest();
      final win =
          (raw['assets'] as Map<String, dynamic>)['windows-x64']
              as Map<String, dynamic>;
      for (final bad in <Object?>[null, 1, true]) {
        win['name'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('清单字段 name 必须是字符串'),
          reason: 'name=$bad',
        );
      }
      for (final bad in <String>[
        '',
        'a/b.zip',
        r'a\b.zip',
        '..',
        'Vela-..-windows-x64.zip',
        'C:Vela-0.0.3-windows-x64.zip',
      ]) {
        win['name'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('资产名非法'),
          reason: 'name=$bad',
        );
      }
    });

    test('资产 URL 必须为版本钉死的本仓库 https 地址并以资产名结尾', () {
      final raw = validManifest();
      final win =
          (raw['assets'] as Map<String, dynamic>)['windows-x64']
              as Map<String, dynamic>;
      for (final bad in <Object?>[
        null,
        1,
        '',
        'http://github.com/neodeng23/Vela/releases/download/v0.0.3/Vela-0.0.3-windows-x64.zip',
        'https://evil.example/neodeng23/Vela/releases/download/v0.0.3/Vela-0.0.3-windows-x64.zip',
        'https://github.com/other/Vela/releases/download/v0.0.3/Vela-0.0.3-windows-x64.zip',
        'https://github.com/neodeng23/Vela/releases/download/v0.0.4/Vela-0.0.3-windows-x64.zip',
        'https://github.com/neodeng23/Vela/releases/download/v0.0.3/Other.zip',
        'https://github.com/neodeng23/Vela/releases/download/v0.0.3/Vela-0.0.3-windows-x64.zip?x=1',
        'https://github.com/neodeng23/Vela/releases/download/v0.0.3/Vela-0.0.3-windows-x64.zip/extra',
      ]) {
        win['url'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest(),
          reason: 'url=$bad',
        );
      }
    });

    test('资产 size 必须在 (0, 512MiB]', () {
      final raw = validManifest();
      final win =
          (raw['assets'] as Map<String, dynamic>)['windows-x64']
              as Map<String, dynamic>;
      for (final bad in <Object?>[
        null,
        '123',
        12.0,
        0,
        -1,
        512 * 1024 * 1024 + 1,
      ]) {
        win['size'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('size'),
          reason: 'size=$bad',
        );
      }
      win['size'] = 512 * 1024 * 1024;
      expect(parseUpdateManifest(encode(raw)).asset.size, 512 * 1024 * 1024);
    });

    test('资产 installed_size 必须在 (0, 2GiB]', () {
      final raw = validManifest();
      final win =
          (raw['assets'] as Map<String, dynamic>)['windows-x64']
              as Map<String, dynamic>;
      for (final bad in <Object?>[
        null,
        '123',
        12.0,
        0,
        -1,
        2 * 1024 * 1024 * 1024 + 1,
      ]) {
        win['installed_size'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('installed_size'),
          reason: 'installed_size=$bad',
        );
      }
      win['installed_size'] = 2 * 1024 * 1024 * 1024;
      expect(
        parseUpdateManifest(encode(raw)).asset.installedSize,
        2 * 1024 * 1024 * 1024,
      );
    });

    test('sha256 必须是 64 位小写 hex', () {
      final raw = validManifest();
      final win =
          (raw['assets'] as Map<String, dynamic>)['windows-x64']
              as Map<String, dynamic>;
      for (final bad in <Object?>[
        null,
        1,
        '',
        _sha.toUpperCase(),
        _sha.substring(0, 63),
        '${_sha}0',
        'g' * 64,
        ' ${_sha.substring(0, 63)}',
        '0x${_sha.substring(0, 62)}',
      ]) {
        win['sha256'] = bad;
        expect(
          () => parseUpdateManifest(encode(raw)),
          throwsManifest('sha256'),
          reason: 'sha256=$bad',
        );
      }
      win['sha256'] = '0' * 64;
      expect(parseUpdateManifest(encode(raw)).asset.sha256, '0' * 64);
    });
  });

  group('parseUpdateManifest 按平台取资产', () {
    Map<String, dynamic> withAndroid() {
      final raw = validManifest();
      (raw['assets']
          as Map<String, dynamic>)['android-arm64'] = <String, dynamic>{
        'name': 'Vela-0.0.3-android-arm64.apk',
        'url': '$_repo/releases/download/v0.0.3/Vela-0.0.3-android-arm64.apk',
        'size': 32000000,
        'sha256': _sha,
      };
      return raw;
    }

    test('Windows 仍取 windows-x64，行为不变', () {
      final m = parseUpdateManifest(
        encode(withAndroid()),
        platform: UpdatePlatform.windowsX64,
      );
      expect(m.platform, UpdatePlatform.windowsX64);
      expect(m.asset.name, 'Vela-0.0.3-windows-x64.zip');
      expect(m.asset.installedSize, 34567890);
    });

    test('Android 取 android-arm64；无 installed_size 也合法（= size）', () {
      final m = parseUpdateManifest(
        encode(withAndroid()),
        platform: UpdatePlatform.androidArm64,
      );
      expect(m.platform, UpdatePlatform.androidArm64);
      expect(m.asset.name, 'Vela-0.0.3-android-arm64.apk');
      expect(
        m.asset.url,
        '$_repo/releases/download/v0.0.3/Vela-0.0.3-android-arm64.apk',
      );
      expect(m.asset.size, 32000000);
      expect(m.asset.installedSize, 32000000);
      expect(m.asset.sha256, _sha);
    });

    test('Android 清单缺 android-arm64 → 本平台暂无更新包，不是「缺 windows」', () {
      expect(
        () => parseUpdateManifest(
          encode(validManifest()),
          platform: UpdatePlatform.androidArm64,
        ),
        throwsA(
          isA<UpdateManifestException>()
              .having((e) => e.message, 'message', contains('android-arm64'))
              .having(
                (e) => e.message,
                'message',
                isNot(contains('windows-x64')),
              ),
        ),
      );
    });

    test('Android 资产名必须是 .apk；.zip 或 windows 名都被拒', () {
      for (final bad in [
        'Vela-0.0.3-android-arm64.zip',
        'Vela-0.0.3-windows-x64.zip',
        'Vela-0.0.3-android-arm64.apk.bak',
      ]) {
        final raw = withAndroid();
        ((raw['assets'] as Map)['android-arm64'] as Map)['name'] = bad;
        expect(
          () => parseUpdateManifest(
            encode(raw),
            platform: UpdatePlatform.androidArm64,
          ),
          throwsManifest('资产名'),
          reason: bad,
        );
      }
    });

    test('Android 资产 URL 必须钉死版本目录且以 .apk 结尾', () {
      final raw = withAndroid();
      ((raw['assets'] as Map)['android-arm64'] as Map)['url'] =
          '$_repo/releases/download/v0.0.3/Vela-0.0.3-android-arm64.zip';
      expect(
        () => parseUpdateManifest(
          encode(raw),
          platform: UpdatePlatform.androidArm64,
        ),
        throwsManifest('URL'),
      );
    });

    test('Android 资产 size 上限 512 MiB', () {
      final raw = withAndroid();
      ((raw['assets'] as Map)['android-arm64'] as Map)['size'] =
          512 * 1024 * 1024 + 1;
      expect(
        () => parseUpdateManifest(
          encode(raw),
          platform: UpdatePlatform.androidArm64,
        ),
        throwsManifest('size'),
      );
    });

    test('默认平台 = 当前 shell；切到 Android 后默认取 APK', () {
      resetShellPlatform();
      expect(updatePlatform, UpdatePlatform.windowsX64);
      useAndroidShell();
      try {
        expect(updatePlatform, UpdatePlatform.androidArm64);
        expect(
          parseUpdateManifest(encode(withAndroid())).asset.name,
          'Vela-0.0.3-android-arm64.apk',
        );
      } finally {
        resetShellPlatform();
      }
    });
  });
}
