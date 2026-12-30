import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';

void main() {
  setUpAll(() {
    HttpOverrides.global = null;
  });

  test('任务取消与未匹配单条操作调用对应接口并传正确参数', () async {
    final requests =
        <({String method, String path, Map<String, dynamic> body})>[];
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(() => server.close(force: true));
    server.listen((req) async {
      final raw = req.method == 'GET'
          ? ''
          : await utf8.decoder.bind(req).join();
      final body = raw.isEmpty
          ? <String, dynamic>{}
          : Map<String, dynamic>.from(jsonDecode(raw) as Map);
      requests.add((method: req.method, path: req.uri.path, body: body));
      Object payload = {'ok': true};
      if (req.uri.path == '/api/jobs/5/cancel') {
        payload = {'ok': true, 'job_id': 5};
      } else if (req.uri.path == '/api/unmatched/11/attach') {
        payload = {'ok': true, 'work_id': 7};
      } else if (req.uri.path == '/api/unmatched/11/create') {
        payload = {'ok': true, 'work_id': 99};
      } else if (req.uri.path == '/api/jobs/5/retry') {
        payload = {'ok': true, 'job_id': 77};
      }
      final bytes = utf8.encode(jsonEncode(payload));
      req.response
        ..statusCode = HttpStatus.ok
        ..headers.contentType = ContentType.json
        ..headers.contentLength = bytes.length
        ..add(bytes);
      await req.response.close();
    });
    final api = ApiClient('http://127.0.0.1:${server.port}');
    addTearDown(api.close);

    await api.cancelJob(5);
    expect(await api.retryJob(5), 77);
    expect(await api.unmatchedAttach(11, 7), 7);
    expect(
      await api.unmatchedCreate(
        11,
        kind: 'jav',
        title: 'New Title',
        year: 2025,
        javNumber: 'ABC-123',
        releaseFamily: 'censored',
      ),
      99,
    );
    await api.unmatchedIgnore(11);

    expect(requests.map((r) => '${r.method} ${r.path}').toList(), [
      'POST /api/jobs/5/cancel',
      'POST /api/jobs/5/retry',
      'POST /api/unmatched/11/attach',
      'POST /api/unmatched/11/create',
      'POST /api/unmatched/11/ignore',
    ]);
    expect(requests[2].body, {'work_id': 7});
    expect(requests[3].body, {
      'kind': 'jav',
      'title': 'New Title',
      'year': 2025,
      'jav_number': 'ABC-123',
      'release_family': 'censored',
    });
  });
}
