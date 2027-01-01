import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:vela_desktop/updater/app_version.dart';
import 'package:vela_desktop/updater/update_manifest.dart';
import 'package:vela_desktop/updater/update_service.dart';

const String _repo = 'https://github.com/neodeng23/Vela';
const String _sha =
    '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef';

Map<String, dynamic> _manifestJson({
  String version = '0.0.3',
}) => <String, dynamic>{
  'schema_version': 1,
  'version': version,
  'build': 3,
  'tag': 'v$version',
  'built_at': '2026-12-27T08:30:00Z',
  'release_url': '$_repo/releases/tag/v$version',
  'notes': '测试更新说明',
  'assets': <String, dynamic>{
    'windows-x64': <String, dynamic>{
      'name': 'Vela-$version-windows-x64.zip',
      'url': '$_repo/releases/download/v$version/Vela-$version-windows-x64.zip',
      'size': 12345678,
      'installed_size': 34567890,
      'sha256': _sha,
    },
  },
};

String _sha256Hex(List<int> data) => sha256.convert(data).toString();

List<int> _testBytes([int length = 64 * 1024]) =>
    List<int>.generate(length, (i) => (i * 31 + 7) & 0xff, growable: false);

class TestServer {
  TestServer._(this.server, this.log);

  final HttpServer server;

  /// One entry per request, in arrival order.
  final List<Map<String, Object?>> log;

  int get port => server.port;

  String url(String path) => 'http://127.0.0.1:$port$path';

  Iterable<Map<String, Object?>> wherePath(String path) =>
      log.where((e) => e['path'] == path);

  Future<void> close() => server.close(force: true);
}

Future<TestServer> _startServer(
  Future<void> Function(HttpRequest request, TestServer server) handler,
) async {
  final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
  final log = <Map<String, Object?>>[];
  server.listen((request) async {
    log.add(<String, Object?>{
      'path': request.uri.path,
      'range': request.headers.value(HttpHeaders.rangeHeader),
      'userAgent': request.headers.value(HttpHeaders.userAgentHeader),
      'accept': request.headers.value(HttpHeaders.acceptHeader),
      'cacheControl': request.headers.value(HttpHeaders.cacheControlHeader),
      'acceptEncoding': request.headers.value(HttpHeaders.acceptEncodingHeader),
    });
    try {
      await handler(request, TestServer._(server, log));
    } catch (_) {
      // The client may abort a request mid-stream; ignore server-side writes
      // to a closed socket.
      try {
        await request.response.close();
      } catch (_) {}
    }
  });
  return TestServer._(server, log);
}

int? _rangeStart(HttpRequest request) {
  final raw = request.headers.value(HttpHeaders.rangeHeader);
  if (raw == null) return null;
  final m = RegExp(r'^bytes=(\d+)-$').firstMatch(raw.trim());
  return m == null ? null : int.tryParse(m.group(1)!);
}

/// Serves [bytes] honoring a `Range: bytes=N-` header (206/416), or a plain
/// 200 when no Range was sent. [ignoreRange] forces a 200 with the full body.
Future<void> _serveBytes(
  HttpRequest request,
  List<int> bytes, {
  bool ignoreRange = false,
}) async {
  final response = request.response;
  final start = ignoreRange ? null : _rangeStart(request);
  if (start != null) {
    if (start >= bytes.length) {
      response.statusCode = HttpStatus.requestedRangeNotSatisfiable;
      response.headers.set(
        HttpHeaders.contentRangeHeader,
        'bytes */${bytes.length}',
      );
      response.contentLength = 0;
      await response.close();
      return;
    }
    response.statusCode = HttpStatus.partialContent;
    response.headers.set(
      HttpHeaders.contentRangeHeader,
      'bytes $start-${bytes.length - 1}/${bytes.length}',
    );
    response.contentLength = bytes.length - start;
    response.add(bytes.sublist(start));
  } else {
    response.statusCode = HttpStatus.ok;
    response.contentLength = bytes.length;
    response.add(bytes);
  }
  await response.close();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  // flutter_test installs a mock HttpClient (always 400) on the binding; these
  // tests talk to a real loopback HttpServer, so restore the real client.
  HttpOverrides.global = null;

  late Directory tmp;

  setUp(() async {
    tmp = await Directory.systemTemp.createTemp('vela_update_service_test_');
  });

  tearDown(() async {
    try {
      await tmp.delete(recursive: true);
    } catch (_) {}
  });

  UpdateService makeService(
    TestServer server, {
    int Function(String path)? freeSpace,
    int marginBytes = 128 * 1024 * 1024,
    Duration responseTimeout = const Duration(seconds: 30),
    Duration readIdleTimeout = const Duration(seconds: 60),
    String manifestPath = '/latest.json',
    UpdatePlatform? platform,
  }) {
    final service = UpdateService(
      manifestUrl: server.url(manifestPath),
      platform: platform,
      downloadsDir: p.join(tmp.path, 'downloads'),
      dataDir: p.join(tmp.path, 'data'),
      freeSpace: freeSpace ?? (_) => 1 << 40,
      marginBytes: marginBytes,
      responseTimeout: responseTimeout,
      readIdleTimeout: readIdleTimeout,
    );
    addTearDown(service.close);
    return service;
  }

  UpdateAsset makeAsset(
    TestServer server,
    List<int> bytes, {
    String name = 'Vela-0.0.3-windows-x64.zip',
    String path = '/download/Vela-0.0.3-windows-x64.zip',
    int? size,
    int installedSize = 1024,
    String? sha256Hex,
  }) {
    return UpdateAsset(
      name: name,
      url: server.url(path),
      size: size ?? bytes.length,
      sha256: sha256Hex ?? _sha256Hex(bytes),
      installedSize: installedSize,
    );
  }

  String finalPath(UpdateAsset asset) =>
      p.join(tmp.path, 'downloads', asset.name);
  String partPath(UpdateAsset asset) =>
      p.join(tmp.path, 'downloads', '${asset.name}.part');

  group('UpdateService.checkForUpdate', () {
    test('发现新版本：available，并带上指定请求头与 UA', () async {
      final server = await _startServer((request, server) async {
        request.response.headers.contentType = ContentType.json;
        request.response.write(jsonEncode(_manifestJson()));
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);

      final result = await service.checkForUpdate(
        const AppVersion(0, 0, 2, build: 2),
      );

      expect(result.status, UpdateCheckStatus.available);
      expect(result.isAvailable, isTrue);
      expect(result.current, const AppVersion(0, 0, 2, build: 2));
      expect(result.manifest, isNotNull);
      expect(result.manifest!.versionText, '0.0.3');
      expect(result.manifest!.build, 3);
      expect(result.manifest!.notes, '测试更新说明');
      expect(server.log, hasLength(1));
      expect(server.log.single['path'], '/latest.json');
      expect(server.log.single['userAgent'], 'Vela/0.0.2');
      expect(server.log.single['accept'], 'application/json');
      expect(server.log.single['cacheControl'], 'no-cache');
    });

    test('已是最新版本：同版本（build 更大也不更新）或当前版本更高', () async {
      final server = await _startServer((request, server) async {
        request.response.write(jsonEncode(_manifestJson()));
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);

      for (final current in const <AppVersion>[
        AppVersion(0, 0, 3),
        AppVersion(0, 0, 3, build: 9),
        AppVersion(0, 0, 4),
        AppVersion(0, 1, 0),
      ]) {
        final result = await service.checkForUpdate(current);
        expect(result.status, UpdateCheckStatus.upToDate, reason: '$current');
        expect(result.isAvailable, isFalse);
        expect(result.manifest, isNull);
        expect(result.current, current);
      }
      expect(server.log, hasLength(4));
      expect(server.log.first['userAgent'], 'Vela/0.0.3');
    });

    test('HTTP 404：抛 UpdateException，文案含状态码', () async {
      final server = await _startServer((request, server) async {
        request.response.statusCode = HttpStatus.notFound;
        request.response.write('not found');
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);

      await expectLater(
        service.checkForUpdate(const AppVersion(0, 0, 2, build: 2)),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('检查更新失败：HTTP 404'),
          ),
        ),
      );
    });

    test('HTTP 500：抛 UpdateException，文案含状态码', () async {
      final server = await _startServer((request, server) async {
        request.response.statusCode = HttpStatus.internalServerError;
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);

      await expectLater(
        service.checkForUpdate(const AppVersion(0, 0, 2)),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('检查更新失败：HTTP 500'),
          ),
        ),
      );
    });

    test('坏 JSON / 非 UTF-8：抛 UpdateException，文案说明清单无效', () async {
      var body = <int>[];
      final server = await _startServer((request, server) async {
        request.response.add(body);
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);

      body = utf8.encode('{not json');
      await expectLater(
        service.checkForUpdate(const AppVersion(0, 0, 2)),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('更新清单无效：更新清单不是合法 JSON'),
          ),
        ),
      );

      body = <int>[0xff, 0xfe, 0xfd];
      await expectLater(
        service.checkForUpdate(const AppVersion(0, 0, 2)),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('更新清单不是合法 UTF-8'),
          ),
        ),
      );
    });

    test('JSON 合法但清单校验失败（built_at 非 UTC）：包装为清单无效', () async {
      final raw = _manifestJson()..['built_at'] = '2026-12-27T08:30:00+08:00';
      final server = await _startServer((request, server) async {
        request.response.write(jsonEncode(raw));
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);

      await expectLater(
        service.checkForUpdate(const AppVersion(0, 0, 2)),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('更新清单无效：清单 built_at 必须是 RFC3339 UTC 时间'),
          ),
        ),
      );
    });

    test('清单合法但缺本平台资产：noPackageForPlatform 结果，不抛错', () async {
      // Server returns a Windows-only manifest; the parser is asked for the
      // Android asset, the way the Android shell does.
      final raw = _manifestJson();
      final server = await _startServer((request, server) async {
        request.response.write(jsonEncode(raw));
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        platform: UpdatePlatform.androidArm64,
      );

      final result = await service.checkForUpdate(const AppVersion(0, 0, 2));
      expect(result.status, UpdateCheckStatus.noPackageForPlatform);
      expect(result.manifest, isNull);
      expect(result.note, contains('android-arm64'));
    });

    test('清单响应超过 256KiB：中止读取并抛 UpdateException', () async {
      final server = await _startServer((request, server) async {
        request.response.write(' ' * (256 * 1024 + 1));
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);

      await expectLater(
        service.checkForUpdate(const AppVersion(0, 0, 2)),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('更新清单超过大小上限'),
          ),
        ),
      );
    });
  });

  group('UpdateService.download 正常下载', () {
    test('200 完整下载：写入最终 zip、校验 SHA、进度到 100%', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final progress = <List<int>>[];

      final file = await service.download(
        asset,
        onProgress: (received, total) => progress.add([received, total]),
      );

      expect(file.path, p.normalize(finalPath(asset)));
      expect(await file.exists(), isTrue);
      expect(await file.readAsBytes(), bytes);
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(progress, isNotEmpty);
      expect(progress.last, [bytes.length, bytes.length]);
      expect(progress.every((p) => p[1] == bytes.length), isTrue);
      expect(server.log, hasLength(1));
      expect(server.log.single['range'], isNull);
      expect(server.log.single['acceptEncoding'], 'identity');
    });
  });

  group('UpdateService.download 续传', () {
    test('预置 .part：带 Range 续传，校验服务器收到的 Range 与 206 拼接结果', () async {
      final bytes = _testBytes();
      const prefix = 1024;
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes.sublist(0, prefix));
      final progress = <List<int>>[];

      final file = await service.download(
        asset,
        onProgress: (received, total) => progress.add([received, total]),
      );

      expect(await file.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(1));
      expect(server.log.single['range'], 'bytes=$prefix-');
      expect(progress.first, [prefix, bytes.length]);
      expect(progress.last, [bytes.length, bytes.length]);
    });

    test('.part 已完整且 SHA 正确：直接复用，不发 HTTP 请求', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes);
      final progress = <List<int>>[];

      final file = await service.download(
        asset,
        onProgress: (received, total) => progress.add([received, total]),
      );

      expect(await file.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log, isEmpty);
      expect(progress, [
        [bytes.length, bytes.length],
      ]);
    });

    test('200 回退：服务器忽略 Range 返回整包时丢弃 .part 并从头写', () async {
      final bytes = _testBytes();
      const prefix = 1024;
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes, ignoreRange: true);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes.sublist(0, prefix));

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(1));
      expect(server.log.single['range'], 'bytes=$prefix-');
    });

    test('416：删除 .part 后从头重新下载，第二次请求不带 Range', () async {
      final bytes = _testBytes();
      const prefix = 1024;
      final server = await _startServer((request, server) async {
        if (request.headers.value(HttpHeaders.rangeHeader) != null) {
          request.response.statusCode = HttpStatus.requestedRangeNotSatisfiable;
          request.response.headers.set(
            HttpHeaders.contentRangeHeader,
            'bytes */${bytes.length}',
          );
          request.response.contentLength = 0;
          await request.response.close();
          return;
        }
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes.sublist(0, prefix));

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(2));
      expect(server.log[0]['range'], 'bytes=$prefix-');
      expect(server.log[1]['range'], isNull);
    });

    test('.part 超长（长于清单 size）：删除后不带 Range 重下', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(<int>[...bytes, 1, 2, 3, 4, 5, 6, 7, 8]);

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(1));
      expect(server.log.single['range'], isNull);
    });

    test('.part 完整但内容损坏：丢弃并从头发送，不发 Range', () async {
      final bytes = _testBytes();
      final corrupt = List<int>.of(bytes)..[0] ^= 0xff;
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(corrupt);

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(1));
      expect(server.log.single['range'], isNull);
    });
  });

  group('UpdateService.download 206 Content-Range 校验', () {
    test('start 与请求不一致：删除 .part 重试，连续 3 次后抛错', () async {
      final bytes = _testBytes();
      const prefix = 1024;
      final server = await _startServer((request, server) async {
        final response = request.response;
        final requested = _rangeStart(request);
        // 第一次请求带 Range 时故意回 start=0；之后不带 Range 时回 start=1。
        final start = requested != null ? 0 : 1;
        response.statusCode = HttpStatus.partialContent;
        response.headers.set(
          HttpHeaders.contentRangeHeader,
          'bytes $start-${bytes.length - 1}/${bytes.length}',
        );
        response.contentLength = bytes.length - start;
        response.add(bytes.sublist(start));
        await response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes.sublist(0, prefix));

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('服务器返回的 Range 与请求不一致'),
          ),
        ),
      );
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(3));
      expect(server.log[0]['range'], 'bytes=$prefix-');
      expect(server.log[1]['range'], isNull);
      expect(server.log[2]['range'], isNull);
    });

    test('total 与清单 size 不一致：删除 .part 重试，连续 3 次后抛错', () async {
      final bytes = _testBytes();
      const prefix = 1024;
      final server = await _startServer((request, server) async {
        final response = request.response;
        final start = _rangeStart(request) ?? 0;
        response.statusCode = HttpStatus.partialContent;
        response.headers.set(
          HttpHeaders.contentRangeHeader,
          'bytes $start-${bytes.length - 1}/${bytes.length + 1}',
        );
        response.contentLength = bytes.length - start;
        response.add(bytes.sublist(start));
        await response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes.sublist(0, prefix));

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('服务器返回的 Range 与请求不一致'),
          ),
        ),
      );
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(3));
      expect(server.log[0]['range'], 'bytes=$prefix-');
      expect(server.log[1]['range'], isNull);
      expect(server.log[2]['range'], isNull);
    });

    test('首次 206 范围错误后重试成功（回退为整包 200）', () async {
      final bytes = _testBytes();
      const prefix = 1024;
      var calls = 0;
      final server = await _startServer((request, server) async {
        calls++;
        if (calls == 1) {
          final start = _rangeStart(request) ?? 0;
          final response = request.response;
          response.statusCode = HttpStatus.partialContent;
          response.headers.set(
            HttpHeaders.contentRangeHeader,
            'bytes $start-${bytes.length - 1}/${bytes.length + 1}',
          );
          response.contentLength = bytes.length - start;
          response.add(bytes.sublist(start));
          await response.close();
          return;
        }
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes.sublist(0, prefix));

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(2));
      expect(server.log[0]['range'], 'bytes=$prefix-');
      expect(server.log[1]['range'], isNull);
    });
  });

  group('UpdateService.download 复用与损坏处理', () {
    test('最终 zip 已存在且大小、SHA 都正确：直接复用，不发请求', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final finalFile = File(finalPath(asset));
      await finalFile.parent.create(recursive: true);
      await finalFile.writeAsBytes(bytes);
      final progress = <List<int>>[];

      final file = await service.download(
        asset,
        onProgress: (received, total) => progress.add([received, total]),
      );

      expect(file.path, p.normalize(finalFile.path));
      expect(await file.readAsBytes(), bytes);
      expect(server.log, isEmpty);
      expect(progress, [
        [bytes.length, bytes.length],
      ]);
    });

    test('最终 zip 已存在但损坏（同长度错内容）：删除并重新下载', () async {
      final bytes = _testBytes();
      final corrupt = List<int>.of(bytes)..[bytes.length - 1] ^= 0xff;
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final finalFile = File(finalPath(asset));
      await finalFile.parent.create(recursive: true);
      await finalFile.writeAsBytes(corrupt);

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(await finalFile.readAsBytes(), bytes);
      expect(server.log, hasLength(1));
      expect(server.log.single['range'], isNull);
    });

    test('最终 zip 已存在但大小错误：删除并重新下载', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final finalFile = File(finalPath(asset));
      await finalFile.parent.create(recursive: true);
      await finalFile.writeAsBytes(bytes.sublist(0, 100));

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(server.log, hasLength(1));
    });

    test('SHA 不符：抛 UpdateException，删除 .part，且不留下最终 zip', () async {
      final bytes = _testBytes();
      final wrongSha = _sha256Hex(List<int>.of(bytes)..[0] ^= 0xff);
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes, sha256Hex: wrongSha);

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('SHA-256 校验失败'),
          ),
        ),
      );
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(await File(finalPath(asset)).exists(), isFalse);
      expect(server.log, hasLength(1));
      expect(server.log.single['range'], isNull);
    });

    test('服务器返回内容比清单 size 长：丢弃并抛错', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        // 清单只声明前一半大小，服务器却返回完整 body。
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes, size: bytes.length ~/ 2);

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('下载数据超过清单声明的大小'),
          ),
        ),
      );
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(await File(finalPath(asset)).exists(), isFalse);
    });
  });

  group('UpdateService.download 取消', () {
    test('流式下载中取消：抛 UpdateCancelledException，保留已写入的 .part', () async {
      final bytes = _testBytes();
      const chunkSize = 16 * 1024;
      final server = await _startServer((request, server) async {
        final response = request.response;
        response.statusCode = HttpStatus.ok;
        response.contentLength = bytes.length;
        for (var offset = 0; offset < bytes.length; offset += chunkSize) {
          final end = offset + chunkSize > bytes.length
              ? bytes.length
              : offset + chunkSize;
          response.add(bytes.sublist(offset, end));
          await response.flush();
          await Future<void>.delayed(const Duration(milliseconds: 120));
        }
        await response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final token = DownloadCancelToken();
      var cancelled = false;
      final progress = <List<int>>[];

      await expectLater(
        service.download(
          asset,
          cancelToken: token,
          onProgress: (received, total) {
            progress.add([received, total]);
            if (!cancelled && received >= chunkSize && received < total) {
              cancelled = true;
              token.cancel();
            }
          },
        ),
        throwsA(isA<UpdateCancelledException>()),
      );

      expect(cancelled, isTrue);
      final part = File(partPath(asset));
      expect(await part.exists(), isTrue);
      final partLen = await part.length();
      expect(partLen, greaterThan(0));
      expect(partLen, lessThan(bytes.length));
      expect(await File(finalPath(asset)).exists(), isFalse);
      // 已写入的 .part 是原始字节的前缀。
      expect(await part.readAsBytes(), bytes.sublist(0, partLen));
      expect(progress.last[0], partLen);
    });

    test('调用前已取消：不发请求、不写 .part，直接抛 UpdateCancelledException', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final token = DownloadCancelToken()..cancel();

      await expectLater(
        service.download(asset, cancelToken: token),
        throwsA(isA<UpdateCancelledException>()),
      );
      expect(server.log, isEmpty);
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(await File(finalPath(asset)).exists(), isFalse);
    });

    test('取消后保留的 .part 可再次续传完成', () async {
      final bytes = _testBytes();
      const chunkSize = 16 * 1024;
      final server = await _startServer((request, server) async {
        final start = _rangeStart(request);
        if (start != null) {
          await _serveBytes(request, bytes);
          return;
        }
        final response = request.response;
        response.statusCode = HttpStatus.ok;
        response.contentLength = bytes.length;
        for (var offset = 0; offset < bytes.length; offset += chunkSize) {
          final end = offset + chunkSize > bytes.length
              ? bytes.length
              : offset + chunkSize;
          response.add(bytes.sublist(offset, end));
          await response.flush();
          await Future<void>.delayed(const Duration(milliseconds: 120));
        }
        await response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);
      final token = DownloadCancelToken();
      var cancelled = false;

      await expectLater(
        service.download(
          asset,
          cancelToken: token,
          onProgress: (received, total) {
            if (!cancelled && received >= chunkSize && received < total) {
              cancelled = true;
              token.cancel();
            }
          },
        ),
        throwsA(isA<UpdateCancelledException>()),
      );
      final part = File(partPath(asset));
      final partialLen = await part.length();
      expect(partialLen, inExclusiveRange(0, bytes.length));

      final resumed = await service.download(asset);

      expect(await resumed.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log, hasLength(2));
      expect(server.log[0]['range'], isNull);
      expect(server.log[1]['range'], 'bytes=$partialLen-');
    });
  });

  group('UpdateService.download 编码与错误响应', () {
    test('非 identity 的 Content-Encoding: gzip：拒绝并抛 UpdateException', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        final response = request.response;
        response.statusCode = HttpStatus.ok;
        response.headers.set(HttpHeaders.contentEncodingHeader, 'gzip');
        response.contentLength = bytes.length;
        response.add(bytes);
        await response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('非 identity 压缩编码'),
          ),
        ),
      );
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(await File(finalPath(asset)).exists(), isFalse);
      expect(server.log, hasLength(1));
      expect(server.log.single['acceptEncoding'], 'identity');
    });

    test('302 重定向后第二跳 500：用稳定 URL 同 Range 重试一次成功', () async {
      final bytes = _testBytes();
      const prefix = 1024;
      final server = await _startServer((request, server) async {
        if (request.uri.path == '/redirect') {
          request.response.statusCode = HttpStatus.found;
          request.response.headers.set(HttpHeaders.locationHeader, '/cdn');
          request.response.contentLength = 0;
          await request.response.close();
          return;
        }
        final cdnCalls = server.wherePath('/cdn').length;
        if (cdnCalls == 1) {
          request.response.statusCode = HttpStatus.internalServerError;
          request.response.write('boom');
          await request.response.close();
          return;
        }
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes, path: '/redirect');
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes.sublist(0, prefix));

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(await part.exists(), isFalse);
      expect(server.log.map((e) => e['path']).toList(), [
        '/redirect',
        '/cdn',
        '/redirect',
        '/cdn',
      ]);
      expect(server.log[0]['range'], 'bytes=$prefix-');
      expect(server.log[1]['range'], 'bytes=$prefix-');
      expect(server.log[2]['range'], 'bytes=$prefix-');
      expect(server.log[3]['range'], 'bytes=$prefix-');
    });

    test('稳定 URL 返回 403：只重试一次，随后抛 UpdateException', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        request.response.statusCode = HttpStatus.forbidden;
        request.response.write('denied');
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('下载失败：HTTP 403'),
          ),
        ),
      );
      expect(server.log, hasLength(2));
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(await File(finalPath(asset)).exists(), isFalse);
    });

    test('稳定 URL 返回 500：只重试一次，随后抛 UpdateException', () async {
      final bytes = _testBytes();
      final server = await _startServer((request, server) async {
        request.response.statusCode = HttpStatus.internalServerError;
        await request.response.close();
      });
      addTearDown(server.close);
      final service = makeService(server);
      final asset = makeAsset(server, bytes);

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('下载失败：HTTP 500'),
          ),
        ),
      );
      expect(server.log, hasLength(2));
    });
  });

  group('UpdateService.download 磁盘空间', () {
    test('空间不足：抛 UpdateException，且不创建 .part、不发请求', () async {
      final bytes = _testBytes(4096);
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      // need = 4096 (zip) + 100 (installed) + 1000 (margin) = 5196
      final service = makeService(
        server,
        marginBytes: 1000,
        freeSpace: (_) => 5195,
      );
      final asset = makeAsset(server, bytes, installedSize: 100);

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('磁盘空间不足'),
          ),
        ),
      );
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(await File(finalPath(asset)).exists(), isFalse);
      expect(server.log, isEmpty);
    });

    test('空间恰好等于需求时允许下载；数据库快照计入需求', () async {
      final bytes = _testBytes(4096);
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final dataDir = Directory(p.join(tmp.path, 'data'));
      await dataDir.create(recursive: true);
      await File(
        p.join(dataDir.path, 'vela.db'),
      ).writeAsBytes(List.filled(500, 1));
      // need = 4096 + 100 + 500 (db) + 1000 (margin) = 5696

      final tooSmall = makeService(
        server,
        marginBytes: 1000,
        freeSpace: (_) => 5695,
      );
      final asset = makeAsset(server, bytes, installedSize: 100);
      await expectLater(
        tooSmall.download(asset),
        throwsA(isA<UpdateException>()),
      );
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(server.log, isEmpty);

      final exact = makeService(
        server,
        marginBytes: 1000,
        freeSpace: (_) => 5696,
      );
      final file = await exact.download(asset);
      expect(await file.readAsBytes(), bytes);
      expect(server.log, hasLength(1));
    });

    test('已有 .part 时只按剩余下载量计算需求', () async {
      final bytes = _testBytes(4096);
      const prefix = 3000;
      final server = await _startServer((request, server) async {
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      // remaining = 1096; need = 1096 + 100 + 1000 = 2196
      final failing = makeService(
        server,
        marginBytes: 1000,
        freeSpace: (_) => 2195,
      );
      final asset = makeAsset(server, bytes, installedSize: 100);
      final part = File(partPath(asset));
      await part.parent.create(recursive: true);
      await part.writeAsBytes(bytes.sublist(0, prefix));

      await expectLater(
        failing.download(asset),
        throwsA(isA<UpdateException>()),
      );
      expect(server.log, isEmpty);
      expect(await part.exists(), isTrue);
      expect(await part.length(), prefix);

      final exact = makeService(
        server,
        marginBytes: 1000,
        freeSpace: (_) => 2196,
      );
      final file = await exact.download(asset);
      expect(await file.readAsBytes(), bytes);
      expect(server.log, hasLength(1));
      expect(server.log.single['range'], 'bytes=$prefix-');
    });
  });

  group('UpdateService 超时', () {
    test('检查更新：服务端不返回响应头时按 responseTimeout 超时', () async {
      final server = await _startServer((request, server) async {
        await Completer<void>().future;
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        responseTimeout: const Duration(milliseconds: 200),
      );

      final stopwatch = Stopwatch()..start();
      await expectLater(
        service.checkForUpdate(const AppVersion(0, 0, 2, build: 2)),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            '检查更新超时，请检查网络后重试',
          ),
        ),
      );
      stopwatch.stop();

      expect(stopwatch.elapsedMilliseconds, greaterThanOrEqualTo(150));
      expect(stopwatch.elapsedMilliseconds, lessThan(5000));
      expect(server.log, hasLength(1));
    });

    test('检查更新：响应体中途停滞时按 readIdleTimeout 超时', () async {
      final server = await _startServer((request, server) async {
        final response = request.response;
        response.headers.contentType = ContentType.json;
        response.contentLength = 1024;
        response.add(utf8.encode('{"schema_version":1'));
        await response.flush();
        await Completer<void>().future;
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        responseTimeout: const Duration(seconds: 5),
        readIdleTimeout: const Duration(milliseconds: 200),
      );

      await expectLater(
        service.checkForUpdate(const AppVersion(0, 0, 2, build: 2)),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            '检查更新超时，请检查网络后重试',
          ),
        ),
      );
      expect(server.log, hasLength(1));
    });

    test('下载：响应头超时重试一次后抛“下载超时”，不留下 .part', () async {
      final bytes = _testBytes(4096);
      final server = await _startServer((request, server) async {
        await Completer<void>().future;
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        responseTimeout: const Duration(milliseconds: 200),
      );
      final asset = makeAsset(server, bytes);

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            '下载超时，请检查网络后重试',
          ),
        ),
      );
      expect(server.log, hasLength(2));
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(await File(finalPath(asset)).exists(), isFalse);
    });

    test('等待响应头期间取消：抛 UpdateCancelledException 而不是等到超时', () async {
      final bytes = _testBytes(4096);
      final server = await _startServer((request, server) async {
        await Completer<void>().future;
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        responseTimeout: const Duration(seconds: 5),
      );
      final asset = makeAsset(server, bytes);
      final token = DownloadCancelToken();

      final future = service.download(asset, cancelToken: token);
      await Future<void>.delayed(const Duration(milliseconds: 100));
      token.cancel();

      await expectLater(future, throwsA(isA<UpdateCancelledException>()));
      expect(server.log, hasLength(1));
      expect(await File(partPath(asset)).exists(), isFalse);
    });

    test('下载：响应体停滞超时后重试从 .part 续传成功', () async {
      final bytes = _testBytes();
      final half = bytes.length ~/ 2;
      final server = await _startServer((request, server) async {
        if (_rangeStart(request) == null) {
          final response = request.response;
          response.statusCode = HttpStatus.ok;
          response.contentLength = bytes.length;
          response.add(bytes.sublist(0, half));
          await response.flush();
          await Completer<void>().future;
        }
        await _serveBytes(request, bytes);
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        readIdleTimeout: const Duration(milliseconds: 200),
      );
      final asset = makeAsset(server, bytes);

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(await File(partPath(asset)).exists(), isFalse);
      expect(server.log, hasLength(2));
      expect(server.log[0]['range'], isNull);
      expect(server.log[1]['range'], matches(RegExp(r'^bytes=[1-9]\d*-$')));
    });

    test('下载：响应体持续停滞时重试一次后抛“下载超时”，保留 .part 供续传', () async {
      final bytes = _testBytes();
      const firstChunk = 16 * 1024;
      final server = await _startServer((request, server) async {
        final response = request.response;
        response.statusCode = HttpStatus.ok;
        response.contentLength = bytes.length;
        response.add(bytes.sublist(0, firstChunk));
        await response.flush();
        await Completer<void>().future;
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        readIdleTimeout: const Duration(milliseconds: 200),
      );
      final asset = makeAsset(server, bytes);

      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            '下载超时，请检查网络后重试',
          ),
        ),
      );
      expect(server.log, hasLength(2));
      final part = File(partPath(asset));
      expect(await part.exists(), isTrue);
      expect(await part.length(), firstChunk);
      expect(await File(finalPath(asset)).exists(), isFalse);
    });

    test('错误响应体停滞时 _drain 也超时，仍按 HTTP 状态码报错', () async {
      final bytes = _testBytes(4096);
      final server = await _startServer((request, server) async {
        final response = request.response;
        response.statusCode = HttpStatus.forbidden;
        response.contentLength = 100;
        response.add(utf8.encode('denied'));
        await response.flush();
        await Completer<void>().future;
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        readIdleTimeout: const Duration(milliseconds: 200),
      );
      final asset = makeAsset(server, bytes);

      final stopwatch = Stopwatch()..start();
      await expectLater(
        service.download(asset),
        throwsA(
          isA<UpdateException>().having(
            (e) => e.message,
            'message',
            contains('下载失败：HTTP 403'),
          ),
        ),
      );
      stopwatch.stop();

      expect(server.log, hasLength(2));
      expect(stopwatch.elapsedMilliseconds, lessThan(5000));
    });

    test('readIdleTimeout 只在块间无数据时触发：持续有数据的下载不因总时长超时', () async {
      final bytes = _testBytes(5 * 16 * 1024);
      const chunk = 16 * 1024;
      final server = await _startServer((request, server) async {
        final response = request.response;
        response.statusCode = HttpStatus.ok;
        response.contentLength = bytes.length;
        for (var offset = 0; offset < bytes.length; offset += chunk) {
          response.add(bytes.sublist(offset, offset + chunk));
          await response.flush();
          await Future<void>.delayed(const Duration(milliseconds: 100));
        }
        await response.close();
      });
      addTearDown(server.close);
      final service = makeService(
        server,
        readIdleTimeout: const Duration(milliseconds: 400),
      );
      final asset = makeAsset(server, bytes);

      final file = await service.download(asset);

      expect(await file.readAsBytes(), bytes);
      expect(server.log, hasLength(1));
    });
  });
}
