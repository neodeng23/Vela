import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'models.dart';

/// Error returned by the Vela server (or a transport failure wrapped by it).
class ApiException implements Exception {
  ApiException(this.status, this.message);

  final int status;
  final String message;

  @override
  String toString() => message;
}

String friendlyError(Object e) {
  if (e is ApiException) return e.message;
  if (e is SocketException) return '无法连接服务器：${e.message}';
  if (e is TimeoutException) return '连接超时';
  if (e is HandshakeException) return 'HTTPS 握手失败：${e.message}';
  if (e is HttpException) return 'HTTP 错误：${e.message}';
  return '$e';
}

/// Thin HTTP/JSON client for the Go server. Uses dart:io directly so the
/// desktop has no extra dependency and can talk plain HTTP (LAN/standalone)
/// or HTTPS with the server's self-signed CA.
class ApiClient {
  ApiClient(String baseUrl) : baseUrl = baseUrl.replaceAll(RegExp(r'/+$'), '') {
    _http.connectionTimeout = const Duration(seconds: 8);
    // The server's HTTPS listener uses a self-signed CA (for /vr WebXR);
    // connection mode talks to the user's own Mac on the LAN.
    _http.badCertificateCallback = (cert, host, port) => true;
  }

  final String baseUrl;
  final HttpClient _http = HttpClient();

  Uri resolveUri(String path, [Map<String, String>? query]) {
    final uri = Uri.parse(
      path.startsWith('http://') || path.startsWith('https://')
          ? path
          : '$baseUrl$path',
    );
    if (query == null || query.isEmpty) return uri;
    return uri.replace(queryParameters: {...uri.queryParameters, ...query});
  }

  String resolveUrl(String path) => resolveUri(path).toString();

  String imageUrl(int id, {int? width}) {
    if (width == null || width <= 0) return '$baseUrl/image/$id';
    return '$baseUrl/image/$id?w=$width';
  }

  Future<dynamic> _request(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
  }) async {
    final req = await _http
        .openUrl(method, resolveUri(path, query))
        .timeout(const Duration(seconds: 10));
    req.headers.set('Accept', 'application/json');
    if (body != null) {
      req.headers.contentType = ContentType.json;
      req.write(jsonEncode(body));
    }
    final resp = await req.close().timeout(const Duration(seconds: 40));
    final text = await resp.transform(utf8.decoder).join();
    dynamic decoded;
    if (text.isNotEmpty) {
      try {
        decoded = jsonDecode(text);
      } catch (_) {
        decoded = null;
      }
    }
    if (resp.statusCode < 200 || resp.statusCode >= 300) {
      final msg = decoded is Map && decoded['error'] != null
          ? decoded['error'].toString()
          : 'HTTP ${resp.statusCode}';
      throw ApiException(resp.statusCode, msg);
    }
    return decoded;
  }

  Future<List<Library>> libraries() async {
    final j = await _request('GET', '/api/libraries');
    final items = j is Map && j['items'] is List
        ? j['items'] as List
        : const [];
    return items
        .whereType<Map>()
        .map((e) => Library.fromJson(Map<String, dynamic>.from(e)))
        .toList();
  }

  Future<WorkPage> works({
    Set<int> libraryIds = const {},
    bool noLibraries = false,
    String? q,
    String sort = 'recent',
    int page = 1,
    int limit = 60,
  }) async {
    final query = <String, String>{
      'sort': sort,
      'page': '$page',
      'limit': '$limit',
    };
    if (noLibraries) {
      query['library'] = '0';
    } else if (libraryIds.isNotEmpty) {
      query['library'] = libraryIds.join(',');
    }
    if (q != null && q.trim().isNotEmpty) query['q'] = q.trim();
    final j = await _request('GET', '/api/works', query: query);
    return WorkPage.fromJson(asMap(j));
  }

  Future<WorkDetail> work(int id) async {
    final j = await _request('GET', '/api/works/$id');
    return WorkDetail.fromJson(asMap(j));
  }

  Future<List<ContinueItem>> continueWatching({
    Set<int> libraryIds = const {},
    bool noLibraries = false,
  }) async {
    final j = await _request(
      'GET',
      '/api/continue',
      query: noLibraries
          ? {'library': '0'}
          : (libraryIds.isEmpty ? null : {'library': libraryIds.join(',')}),
    );
    final items = j is Map && j['items'] is List
        ? j['items'] as List
        : const [];
    return items
        .whereType<Map>()
        .map((e) => ContinueItem.fromJson(Map<String, dynamic>.from(e)))
        .toList();
  }

  Future<void> saveProgress(
    int workId, {
    int? mediaFileId,
    required int positionSec,
    required int durationSec,
    required bool finished,
  }) async {
    await _request(
      'PUT',
      '/api/progress/$workId',
      body: {
        if (mediaFileId != null && mediaFileId > 0)
          'media_file_id': mediaFileId,
        'position_sec': positionSec,
        'duration_sec': durationSec,
        'finished': finished,
      },
    );
  }

  Future<PlayPlan> plan(int fileId, {String? decode}) async {
    final query = <String, String>{};
    if (decode != null && decode.isNotEmpty) query['decode'] = decode;
    final j = await _request('GET', '/api/files/$fileId/plan', query: query);
    return PlayPlan.fromJson(asMap(j));
  }

  /// GET /api/libraries without throwing: used to probe that a server is up.
  Future<bool> ping() async {
    try {
      final j = await _request('GET', '/api/libraries');
      return j is Map && j['items'] is List;
    } catch (_) {
      return false;
    }
  }

  void close() => _http.close(force: true);
}
