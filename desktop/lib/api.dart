import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'config.dart';
import 'models.dart';
import 'task_wake.dart';

/// Error returned by the Vela server (or a transport failure wrapped by it).
class ApiException implements Exception {
  ApiException(this.status, this.message, {this.code});

  final int status;
  final String message;

  /// 服务端错误响应里的机器可读 code（如 115_unavailable）。
  final String? code;

  @override
  String toString() => message;
}

/// 115 服务暂时异常：服务端回 503 + code=115_unavailable，客户端弹窗并自动重试。
bool isUpstreamUnavailableError(Object e) =>
    e is ApiException && e.status == 503 && e.code == '115_unavailable';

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
    // connection mode talks to the user's own Mac on the LAN. Trust on first
    // use: the first certificate for a host:port is pinned, a later different
    // one is refused (see TlsPinStore).
    _http.badCertificateCallback = (cert, host, port) {
      final ok = TlsPinStore.instance.trust(
        host,
        port,
        _hexFingerprint(cert.sha1),
      );
      if (!ok) _tlsPinMismatch = '$host:$port';
      return ok;
    };
  }

  String? _tlsPinMismatch;

  static String _hexFingerprint(List<int> bytes) {
    final b = StringBuffer();
    for (final v in bytes) {
      b.write(v.toRadixString(16).padLeft(2, '0'));
    }
    return b.toString();
  }

  final String baseUrl;
  final HttpClient _http = HttpClient();

  /// 供图片 provider 复用同一 HttpClient（TOFU pin 回调与连接池）。
  HttpClient get imageHttpClient => _http;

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

  String urlForPath(String path, {int? width}) {
    if (path.isEmpty) return '';
    final full = resolveUrl(path);
    if (width == null || width <= 0) return full;
    final sep = full.contains('?') ? '&' : '?';
    return '$full${sep}w=$width';
  }

  Future<dynamic> _decodeResponse(HttpClientResponse resp, String text) async {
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
      final code = decoded is Map && decoded['code'] != null
          ? decoded['code'].toString()
          : null;
      throw ApiException(resp.statusCode, msg, code: code);
    }
    return decoded;
  }

  Future<dynamic> _request(
    String method,
    String path, {
    Map<String, String>? query,
    Object? body,
    Duration? timeout,
  }) async {
    try {
      final req = await _http
          .openUrl(method, resolveUri(path, query))
          .timeout(const Duration(seconds: 10));
      req.headers.set('Accept', 'application/json');
      if (body != null) {
        req.headers.contentType = ContentType.json;
        req.write(jsonEncode(body));
      }
      // timeout == Duration.zero 表示不设总超时（同步可能因暂停长时间挂起）。
      final pending = req.close();
      final resp = timeout == Duration.zero
          ? await pending
          : await pending.timeout(timeout ?? const Duration(seconds: 40));
      final text = await resp.transform(utf8.decoder).join();
      // 一次成功的响应说明这次 TLS 握手是正常的：清掉之前失败时留下的
      // pin 失配标记，免得之后的其它握手错误被误报成「证书和首次不一致」。
      _tlsPinMismatch = null;
      return await _decodeResponse(resp, text);
    } on HandshakeException catch (e) {
      throw _tlsError(e);
    }
  }

  Object _tlsError(HandshakeException e) {
    final host = _tlsPinMismatch;
    if (host != null) {
      return ApiException(
        0,
        '服务器证书与首次连接时不一致（$host）：可能是中间人攻击，或服务器重装了证书。'
        '确认服务器无误后，请在启动页「重置连接」再重新连接。',
      );
    }
    return e;
  }

  Future<dynamic> _multipart(
    String method,
    String path, {
    Map<String, String> fields = const {},
    String fileField = 'file',
    required String filePath,
    String? fileName,
  }) async {
    final boundary =
        '----vela${DateTime.now().microsecondsSinceEpoch}${DateTime.now().hashCode}';
    final bytes = await File(filePath).readAsBytes();
    final name = fileName ?? filePath.split(RegExp(r'[\\/]')).last;
    final lower = name.toLowerCase();
    final contentType = lower.endsWith('.png')
        ? 'image/png'
        : lower.endsWith('.webp')
        ? 'image/webp'
        : lower.endsWith('.gif')
        ? 'image/gif'
        : 'image/jpeg';
    final b = BytesBuilder();
    void write(String s) => b.add(utf8.encode(s));
    for (final e in fields.entries) {
      write('--$boundary\r\n');
      write('Content-Disposition: form-data; name="${e.key}"\r\n\r\n');
      write('${e.value}\r\n');
    }
    write('--$boundary\r\n');
    write(
      'Content-Disposition: form-data; name="$fileField"; filename="$name"\r\n',
    );
    write('Content-Type: $contentType\r\n\r\n');
    b.add(bytes);
    write('\r\n--$boundary--\r\n');
    try {
      final req = await _http
          .openUrl(method, resolveUri(path))
          .timeout(const Duration(seconds: 15));
      req.headers.set('Accept', 'application/json');
      req.headers.set(
        'Content-Type',
        'multipart/form-data; boundary=$boundary',
      );
      req.add(b.takeBytes());
      final resp = await req.close().timeout(const Duration(seconds: 90));
      final text = await resp.transform(utf8.decoder).join();
      return await _decodeResponse(resp, text);
    } on HandshakeException catch (e) {
      throw _tlsError(e);
    }
  }

  Future<dynamic> get(String path, {Map<String, String>? query}) =>
      _request('GET', path, query: query);
  Future<dynamic> post(String path, {Object? body}) =>
      _request('POST', path, body: body ?? const {});
  Future<dynamic> put(String path, {Object? body}) =>
      _request('PUT', path, body: body ?? const {});
  Future<dynamic> patch(String path, {Object? body}) =>
      _request('PATCH', path, body: body ?? const {});
  Future<dynamic> delete(String path, {Map<String, String>? query}) =>
      _request('DELETE', path, query: query);

  Future<List<Library>> libraries() async {
    final j = await _request('GET', '/api/libraries');
    return asMapList(
      j is Map ? j['items'] : null,
    ).map(Library.fromJson).toList();
  }

  Future<WorkPage> works({
    Set<int> libraryIds = const {},
    bool noLibraries = false,
    String? q,
    String sort = 'recent',
    int page = 1,
    int limit = 60,
    int? personId,
    Set<int> tagIds = const {},
    int? seed,
    String order = '',
    String? category,
    String favorite = '',
    String watched = '',
    String playCheck = '',
    String maker = '',
  }) async {
    final query = <String, String>{
      'sort': sort,
      'page': '$page',
      'limit': '$limit',
    };
    if (seed != null && seed > 0) query['seed'] = '$seed';
    if (order.isNotEmpty) query['order'] = order;
    if (noLibraries) {
      query['library'] = '0';
    } else if (libraryIds.isNotEmpty) {
      query['library'] = libraryIds.join(',');
    }
    if (q != null && q.trim().isNotEmpty) query['q'] = q.trim();
    if (personId != null && personId > 0) query['person_id'] = '$personId';
    if (tagIds.isNotEmpty) query['tag_ids'] = tagIds.join(',');
    if (category != null && category.isNotEmpty) query['category'] = category;
    if (favorite.isNotEmpty) query['favorite'] = favorite;
    if (watched.isNotEmpty) query['watched'] = watched;
    if (playCheck.isNotEmpty) query['play_check'] = playCheck;
    if (maker.isNotEmpty) query['maker'] = maker;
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
    return asMapList(
      j is Map ? j['items'] : null,
    ).map(ContinueItem.fromJson).toList();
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

  Future<void> saveTrackPrefs(
    int workId, {
    required int audioOrdinal,
    int? subtitleOrdinal,
  }) async {
    await _request(
      'PUT',
      '/api/progress/$workId/tracks',
      body: {
        'audio_stream_index': audioOrdinal,
        'subtitle_stream_index': subtitleOrdinal,
      },
    );
  }

  Future<PlayPlan> plan(
    int fileId, {
    String? decode,
    int? audio,
    bool forceTranscode = false,
    bool native = false,
  }) async {
    final query = <String, String>{};
    if (decode != null && decode.isNotEmpty) query['decode'] = decode;
    if (audio != null && audio > 0) query['audio'] = '$audio';
    if (forceTranscode) query['force'] = 'transcode';
    if (native) query['native'] = '1';
    final j = await _request('GET', '/api/files/$fileId/plan', query: query);
    return PlayPlan.fromJson(asMap(j));
  }

  Future<TracksInfo> tracks(int fileId) async {
    final j = await _request('GET', '/api/files/$fileId/tracks');
    return TracksInfo.fromJson(asMap(j));
  }

  Future<List<LibraryCategory>> categories(int libraryId) async {
    final j = await _request('GET', '/api/libraries/$libraryId/categories');
    return asMapList(
      j is Map ? j['items'] : null,
    ).map(LibraryCategory.fromJson).toList();
  }

  Future<SeriesDetail> series(int id) async {
    final j = await _request('GET', '/api/series/$id');
    return SeriesDetail.fromJson(asMap(j));
  }

  Future<FolderBrowse> folders(int libraryId, {String path = ''}) async {
    final j = await _request(
      'GET',
      '/api/libraries/$libraryId/folders',
      query: {'path': path},
    );
    return FolderBrowse.fromJson(asMap(j));
  }

  Future<List<FolderCoverCandidate>> folderCoverCandidates(
    int libraryId,
    String path,
  ) async {
    final j = await _request(
      'GET',
      '/api/libraries/$libraryId/folders/media',
      query: {'path': path},
    );
    return asMapList(
      j is Map ? j['items'] : null,
    ).map(FolderCoverCandidate.fromJson).toList();
  }

  /// 一次性地把 [path] 下（所有层级）的作品设为可刮削 / 不可刮削，返回影响作品数。
  Future<int> folderScrapable(
    int libraryId,
    String path,
    bool scrapable,
  ) async {
    final j = await _request(
      'POST',
      '/api/libraries/$libraryId/folder-scrapable',
      body: {'path': path, 'scrapable': scrapable},
    );
    return asInt(asMap(j)['works']);
  }

  Future<void> setFolderCoverWork(
    int libraryId,
    String path,
    int workId,
  ) async {
    await _request(
      'PUT',
      '/api/libraries/$libraryId/folder-cover',
      body: {'path': path, 'work_id': workId},
    );
  }

  Future<void> uploadFolderCover(
    int libraryId,
    String path,
    String filePath,
  ) async {
    await _multipart(
      'POST',
      '/api/libraries/$libraryId/folder-cover',
      fields: {'path': path},
      filePath: filePath,
    );
  }

  Future<void> deleteFolderCover(int libraryId, String path) async {
    await _request(
      'DELETE',
      '/api/libraries/$libraryId/folder-cover',
      query: {'path': path},
    );
  }

  Future<Person> person(int id) async {
    final j = await _request('GET', '/api/persons/$id');
    return Person.fromJson(asMap(j));
  }

  Future<({List<Person> items, Map<String, int> categories})> persons({
    String category = '',
    int limit = 2000,
    String sort = '',
    String order = '',
    List<String> cups = const [],
  }) async {
    final query = <String, String>{'limit': '$limit'};
    if (category.isNotEmpty) query['category'] = category;
    if (sort.isNotEmpty) {
      query['sort'] = sort;
      if (order.isNotEmpty) query['order'] = order;
    }
    if (cups.isNotEmpty) query['cup'] = cups.join(',');
    final j = await _request('GET', '/api/persons', query: query);
    final map = asMap(j);
    final cats = <String, int>{};
    final rawCats = asMap(map['categories']);
    for (final e in rawCats.entries) {
      cats[e.key] = asInt(e.value);
    }
    return (
      items: asMapList(map['items']).map(Person.fromJson).toList(),
      categories: cats,
    );
  }

  Future<void> patchPersonCategory(int id, String category) async {
    await _request('PATCH', '/api/persons/$id', body: {'category': category});
  }

  Future<List<MergeCandidate>> mergeCandidates(int id) async {
    final j = await _request('GET', '/api/persons/$id/merge-candidates');
    return asMapList(
      j is Map ? j['items'] : null,
    ).map(MergeCandidate.fromJson).toList();
  }

  Future<void> dismissMergeCandidate({
    required int personId,
    required int otherId,
  }) async {
    await _request(
      'POST',
      '/api/persons/$personId/merge-candidates/dismiss',
      body: {'other_id': otherId},
    );
  }

  Future<void> mergePerson({
    required int sourceId,
    required int targetId,
  }) async {
    await _request(
      'POST',
      '/api/persons/merge',
      body: {'source_id': sourceId, 'target_id': targetId},
    );
  }

  Future<List<GfriendsItem>> gfriends(int id) async {
    final j = await _request('GET', '/api/persons/$id/gfriends');
    return asMapList(
      j is Map ? j['items'] : null,
    ).map(GfriendsItem.fromJson).toList();
  }

  Future<void> setAvatarUrl(
    int personId,
    String url, {
    Map<String, double>? crop,
    String source = 'url',
    String category = '',
    String file = '',
  }) async {
    await _request(
      'POST',
      '/api/persons/$personId/avatar',
      body: {
        'url': url,
        if (crop != null) 'crop': crop,
        'source': source,
        if (category.isNotEmpty) 'category': category,
        if (file.isNotEmpty) 'file': file,
      },
    );
  }

  Future<void> uploadAvatar(
    int personId,
    String filePath, {
    Map<String, double>? crop,
  }) async {
    await _multipart(
      'POST',
      '/api/persons/$personId/avatar',
      fields: {'source': 'upload', if (crop != null) 'crop': jsonEncode(crop)},
      filePath: filePath,
    );
  }

  /// Uploads a custom cover image for a work (multipart field "file").
  Future<void> uploadWorkCover(int workId, String filePath) async {
    await _multipart('POST', '/api/works/$workId/cover', filePath: filePath);
  }

  Future<Tag> tag(int id) async {
    final j = await _request('GET', '/api/tags/$id');
    return Tag.fromJson(asMap(j));
  }

  Future<List<Tag>> tags({
    int limit = 500,
    Set<int> libraryIds = const {},
    bool noLibraries = false,
    int? personId,
    String category = '',
    String favorite = '',
    String watched = '',
    String playCheck = '',
    String maker = '',
  }) async {
    final j = await _request(
      'GET',
      '/api/tags',
      query: {
        'limit': '$limit',
        if (noLibraries)
          'library': '0'
        else if (libraryIds.isNotEmpty)
          'library': libraryIds.join(','),
        if (personId != null && personId > 0) 'person_id': '$personId',
        if (category.isNotEmpty) 'category': category,
        if (favorite.isNotEmpty) 'favorite': favorite,
        if (watched.isNotEmpty) 'watched': watched,
        if (playCheck.isNotEmpty) 'play_check': playCheck,
        if (maker.isNotEmpty) 'maker': maker,
      },
    );
    return asMapList(j is Map ? j['items'] : null).map(Tag.fromJson).toList();
  }

  /// 片商筛选项：当前筛选范围（媒体库/分类/收藏/已看/标签）下每个片商的作品数
  /// （服务端排除片商维度自身，选了片商也不会把其它片商藏掉）。
  Future<List<MakerCount>> makers({
    int limit = 500,
    Set<int> libraryIds = const {},
    bool noLibraries = false,
    Set<int> tagIds = const {},
    String category = '',
    String favorite = '',
    String watched = '',
    String playCheck = '',
  }) async {
    final j = await _request(
      'GET',
      '/api/makers',
      query: {
        'limit': '$limit',
        if (noLibraries)
          'library': '0'
        else if (libraryIds.isNotEmpty)
          'library': libraryIds.join(','),
        if (tagIds.isNotEmpty) 'tag_ids': tagIds.join(','),
        if (category.isNotEmpty) 'category': category,
        if (favorite.isNotEmpty) 'favorite': favorite,
        if (watched.isNotEmpty) 'watched': watched,
        if (playCheck.isNotEmpty) 'play_check': playCheck,
      },
    );
    return asMapList(
      j is Map ? j['items'] : null,
    ).map(MakerCount.fromJson).toList();
  }

  /// 单条标签增删：给作品挂上 / 解除某个标签（标签不存在时服务端自动新建）。
  Future<void> mutateWorkTag(
    int workId, {
    required String tag,
    required bool add,
  }) async {
    await _request(
      'POST',
      '/api/works/$workId/tags',
      body: {'operation': add ? 'add' : 'remove', 'tag': tag},
    );
  }

  Future<({Person person, bool existing})> createPerson(
    String name, {
    String category = '',
  }) async {
    final j = await _request(
      'POST',
      '/api/persons',
      body: {'name': name, 'category': category},
    );
    final map = asMap(j);
    return (
      person: Person.fromJson(asMap(map['person'])),
      existing: map['existing'] == true,
    );
  }

  Future<List<Person>> searchPersons(String q, {int limit = 20}) async {
    final j = await _request(
      'GET',
      '/api/persons',
      query: {'q': q, 'limit': '$limit'},
    );
    return asMapList(asMap(j)['items']).map(Person.fromJson).toList();
  }

  Future<({bool is115, double bytesPerSec})> streamStats(int fileId) async {
    final j = asMap(await _request('GET', '/api/files/$fileId/stream-stats'));
    return (
      is115: j['is_115'] == true,
      bytesPerSec: (j['bytes_per_sec'] as num?)?.toDouble() ?? 0,
    );
  }

  Future<void> patchWork(int id, Map<String, dynamic> body) async {
    await _request('PATCH', '/api/works/$id', body: body);
  }

  /// 删除这部作品的所有刮削文字信息（回到未刮削，标题回番号/文件名）。
  Future<void> clearWorkScrape(int id) async {
    await _request('POST', '/api/works/$id/scrape/clear');
  }

  /// 删除这部作品的封面/剧照图片（poster + backdrop + still）。
  Future<void> deleteWorkCover(int id) async {
    await _request('DELETE', '/api/works/$id/cover');
  }

  /// 开始（或重新开始）播放体检：服务端把文件置 checking 并在后台检查。
  Future<PlayCheckState> startPlayCheck(int workId) async {
    final j = await _request('POST', '/api/works/$workId/play-check');
    return PlayCheckState.fromJson(asMap(j));
  }

  /// 播放体检的轻量状态（检查中轮询用）。
  Future<PlayCheckState> playCheck(int workId) async {
    final j = await _request('GET', '/api/works/$workId/play-check');
    return PlayCheckState.fromJson(asMap(j));
  }

  Future<dynamic> scrapeWork(int id, {String url = ''}) async {
    return _request(
      'POST',
      '/api/works/$id/scrape',
      body: url.isEmpty ? const {} : {'url': url},
    );
  }

  Future<dynamic> scrapePreview(
    int id, {
    String source = '',
    String url = '',
  }) async {
    return _request(
      'POST',
      '/api/works/$id/scrape/preview',
      body: {
        if (source.isNotEmpty) 'source': source,
        if (url.isNotEmpty) 'url': url,
      },
    );
  }

  Future<dynamic> scrapeApply(int id, String token, List<String> fields) async {
    return _request(
      'POST',
      '/api/works/$id/scrape/apply',
      body: {'token': token, 'fields': fields},
    );
  }

  /// Link-scrapable sources for this work's kind with their own-site URLs.
  Future<dynamic> scrapeLinks(int id) async =>
      _request('GET', '/api/works/$id/scrape/links');

  Future<dynamic> scrapeSearch(int id, String query) async {
    return _request(
      'POST',
      '/api/works/$id/scrape/search',
      body: {'query': query},
    );
  }

  Future<dynamic> scrapeCandidate(
    int id,
    String source,
    String candidateId,
  ) async {
    return _request(
      'POST',
      '/api/works/$id/scrape/candidate',
      body: {'source': source, 'id': candidateId},
    );
  }

  Future<void> patchProjection(int fileId, String projection) async {
    await _request(
      'PATCH',
      '/api/files/$fileId/projection',
      body: {'projection': projection},
    );
  }

  /// Renames a media file. The server re-parses and re-matches the file on
  /// the spot: returns the work it belongs to now (null = unmatched) and
  /// whether that differs from the work it belonged to before.
  Future<({int? workId, bool workChanged})> renameFile(
    int fileId,
    String name,
  ) async {
    final res = await _request(
      'POST',
      '/api/files/$fileId/rename',
      body: {'name': name},
    );
    final m = res is Map ? res : const {};
    return (
      workId: (m['work_id'] as num?)?.toInt(),
      workChanged: m['work_changed'] == true,
    );
  }

  Future<void> moveFile(
    int fileId, {
    required int targetLibraryId,
    String? targetCid,
    String? targetPath,
  }) async {
    await _request(
      'POST',
      '/api/files/$fileId/move',
      body: {
        'target_library_id': targetLibraryId,
        if (targetCid != null) 'target_cid': targetCid,
        if (targetPath != null) 'target_path': targetPath,
      },
    );
  }

  /// Deletes a media file. Returns true when its work was deleted with it
  /// (the file was the work's last valid file).
  Future<bool> deleteFile(int fileId) async {
    final res = await _request('DELETE', '/api/files/$fileId');
    return res is Map && res['work_deleted'] == true;
  }

  Future<dynamic> browse115(String cid) async {
    return _request('GET', '/api/115/browse', query: {'cid': cid});
  }

  Future<dynamic> browseFs(int libraryId, String path) async {
    return _request(
      'GET',
      '/api/fs/browse',
      query: {'library_id': '$libraryId', 'path': path},
    );
  }

  /// 全库搜索文件夹（移动弹窗的搜索框用）：[{name, path, cid, count}]。
  Future<List<Map<String, dynamic>>> searchFolders(
    int libraryId,
    String q,
  ) async {
    final res = await _request(
      'GET',
      '/api/libraries/$libraryId/folders/search',
      query: {'q': q},
    );
    return asMapList(asMap(res)['items']);
  }

  /// 115 目录的名字 + 祖先链（root 在前，末尾是自身）—— 跳到搜索结果目录后重建面包屑。
  Future<List<({String cid, String name})>> categoryPath115(String cid) async {
    final res = asMap(
      await _request('GET', '/api/115/category-path', query: {'cid': cid}),
    );
    final chain = <({String cid, String name})>[];
    for (final a in asMapList(res['ancestors'])) {
      chain.add((cid: asStr(a['cid']), name: asStr(a['name'])));
    }
    chain.add((cid: cid, name: asStr(res['name'])));
    return chain;
  }

  Future<dynamic> createFolder({
    required int libraryId,
    String? parentCid,
    String? parentPath,
    required String name,
  }) async {
    return _request(
      'POST',
      '/api/folders',
      body: {
        'library_id': libraryId,
        if (parentCid != null) 'parent_cid': parentCid,
        if (parentPath != null) 'parent_path': parentPath,
        'name': name,
      },
    );
  }

  /// Deletes one folder (and everything below it) in a library.
  Future<dynamic> deleteFolder(int libraryId, String path) => _request(
    'POST',
    '/api/libraries/$libraryId/folders/delete',
    body: {'path': path},
  );

  /// Moves a folder into a target library folder (115 target_cid / local target_path).
  Future<dynamic> moveFolder(
    int libraryId,
    String path, {
    required int targetLibraryId,
    String? targetCid,
    String? targetPath,
  }) => _request(
    'POST',
    '/api/libraries/$libraryId/folders/move',
    body: {
      'path': path,
      'target_library_id': targetLibraryId,
      if (targetCid != null) 'target_cid': targetCid,
      if (targetPath != null) 'target_path': targetPath,
    },
  );

  /// 截帧封面：给媒体文件所属作品（仅当前没有封面时）截帧做封面。
  Future<Map<String, dynamic>> frameCoverFile(int fileId) async {
    final j = await _request('POST', '/api/files/$fileId/frame-cover');
    return asMap(j);
  }

  /// 截帧封面：给文件夹内（含子目录）所有没有封面的媒体截帧做封面。
  Future<Map<String, dynamic>> frameCoverFolder(
    int libraryId,
    String path,
  ) async {
    final j = await _request(
      'POST',
      '/api/libraries/$libraryId/folders/frame-cover',
      body: {'path': path},
    );
    return asMap(j);
  }

  Future<dynamic> batchWorks({
    required String action,
    required List<int> workIds,
    int? targetLibraryId,
    String? targetCid,
    String? targetPath,
    String? tag,
    String? tagOperation,
    bool? watched,
  }) async {
    return _request(
      'POST',
      '/api/works/batch',
      body: {
        'action': action,
        'work_ids': workIds,
        if (targetLibraryId != null) 'target_library_id': targetLibraryId,
        if (targetCid != null) 'target_cid': targetCid,
        if (targetPath != null) 'target_path': targetPath,
        if (tag != null) 'tag': tag,
        if (tagOperation != null) 'tag_operation': tagOperation,
        if (watched != null) 'watched': watched,
      },
    );
  }

  Future<Library> createLibrary(Map<String, dynamic> body) async {
    final j = await _request('POST', '/api/libraries', body: body);
    return Library.fromJson(asMap(j));
  }

  Future<void> patchLibrary(int id, Map<String, dynamic> body) async {
    await _request('PATCH', '/api/libraries/$id', body: body);
  }

  Future<int> scanLibrary(int id, {bool skipProbe = false}) async {
    final j = await _request(
      'POST',
      '/api/libraries/$id/scan',
      body: {if (skipProbe) 'skip_probe': true},
    );
    final jobId = asInt(asMap(j)['job_id']);
    jobsWake.add(null);
    return jobId;
  }

  Future<int> scrapeLibrary(
    int id, {
    int limit = 0,
    bool all = false,
    String kind = '',
  }) async {
    final j = await _request(
      'POST',
      '/api/libraries/$id/scrape',
      body: {
        if (limit > 0) 'limit': limit,
        if (all) 'all': true,
        if (kind.isNotEmpty) 'kind': kind,
      },
    );
    final jobId = asInt(asMap(j)['job_id']);
    jobsWake.add(null);
    return jobId;
  }

  Future<dynamic> jobs({int limit = 50}) =>
      _request('GET', '/api/jobs', query: {'limit': '$limit'});

  Future<dynamic> job(int id) => _request('GET', '/api/jobs/$id');

  /// Cancels a running job started by this server process (409 otherwise).
  Future<dynamic> cancelJob(int id) => _request('POST', '/api/jobs/$id/cancel');

  /// Starts a new job from a failed/interrupted scan or scrape job.
  Future<int> retryJob(int id) async {
    final j = await _request('POST', '/api/jobs/$id/retry');
    final jobId = asInt(asMap(j)['job_id']);
    jobsWake.add(null);
    return jobId;
  }

  Future<dynamic> unmatched({int limit = 500}) =>
      _request('GET', '/api/unmatched', query: {'limit': '$limit'});

  /// Manually attaches one unmatched file to an existing work.
  Future<int> unmatchedAttach(int id, int workId) async {
    final j = await _request(
      'POST',
      '/api/unmatched/$id/attach',
      body: {'work_id': workId},
    );
    return asInt(asMap(j)['work_id']);
  }

  /// Creates a new work and attaches one unmatched file to it.
  Future<int> unmatchedCreate(
    int id, {
    required String kind,
    required String title,
    int year = 0,
    String javNumber = '',
    String releaseFamily = '',
  }) async {
    final j = await _request(
      'POST',
      '/api/unmatched/$id/create',
      body: {
        'kind': kind,
        'title': title,
        'year': year,
        'jav_number': kind == 'jav' ? javNumber : '',
        'release_family': kind == 'jav' ? releaseFamily : '',
      },
    );
    return asInt(asMap(j)['work_id']);
  }

  /// Marks one unmatched file ignored (leaves the unmatched pool; file untouched).
  Future<dynamic> unmatchedIgnore(int id) =>
      _request('POST', '/api/unmatched/$id/ignore');

  /// 批量忽略未匹配文件（离开未匹配池，文件本身不动），返回实际忽略数。
  Future<int> unmatchedIgnoreBatch(List<int> ids) async {
    final j = await _request(
      'POST',
      '/api/unmatched/ignore',
      body: {'ids': ids},
    );
    return asInt(asMap(j)['ignored']);
  }

  Future<dynamic> duplicates() => _request('GET', '/api/duplicates/media');

  Future<dynamic> duplicatesWorks() => _request('GET', '/api/duplicates/works');

  Future<void> dismissDuplicate(String kind, String key) async {
    await _request(
      'POST',
      '/api/duplicates/dismiss',
      body: {'kind': kind, 'key': key},
    );
  }

  Future<void> restoreDuplicates(String kind) async {
    await _request('DELETE', '/api/duplicates/dismiss', query: {'kind': kind});
  }

  Future<dynamic> resolveDuplicatesWorks({
    required int keepFileId,
    required List<int> deleteFileIds,
  }) async {
    return _request(
      'POST',
      '/api/duplicates/works/resolve',
      body: {'keep_file_id': keepFileId, 'delete_file_ids': deleteFileIds},
    );
  }

  /// 同一部片子的两文件重复组：删掉 deleteFileId，把 keepFileId 移到它的位置。
  Future<dynamic> replaceWorkDuplicate({
    required int keepFileId,
    required int deleteFileId,
  }) async {
    return _request(
      'POST',
      '/api/duplicates/works/replace',
      body: {'keep_file_id': keepFileId, 'delete_file_id': deleteFileId},
    );
  }

  Future<int> checkEmptyFolders(int libraryId) async {
    final j = await _request(
      'POST',
      '/api/libraries/$libraryId/empty-folders/check',
    );
    final jobId = asInt(asMap(j)['job_id']);
    jobsWake.add(null);
    return jobId;
  }

  Future<dynamic> deleteEmptyFolders(
    int libraryId,
    List<Map<String, dynamic>> items,
  ) async {
    return _request(
      'POST',
      '/api/libraries/$libraryId/empty-folders/delete',
      body: {'items': items},
    );
  }

  Future<dynamic> scrapePersonProfile(int personId) async {
    return _request('POST', '/api/persons/$personId/scrape-profile');
  }

  Future<dynamic> resolveDuplicates({
    required int keepFileId,
    required List<int> deleteFileIds,
  }) async {
    return _request(
      'POST',
      '/api/duplicates/media/resolve',
      body: {'keep_file_id': keepFileId, 'delete_file_ids': deleteFileIds},
    );
  }

  Future<dynamic> scrapeSources() => _request('GET', '/api/scrape/sources');

  Future<void> clearCooldown(String source) async {
    await _request('DELETE', '/api/scrape/sources/$source/cooldown');
  }

  Future<dynamic> scrapeRouting() => _request('GET', '/api/scrape/routing');

  Future<void> putScrapeRouting(Object body) async {
    await _request('PUT', '/api/scrape/routing', body: body);
  }

  Future<dynamic> status115() => _request('GET', '/api/115/status');

  Future<dynamic> startQr() => _request('GET', '/api/115/qr');

  Future<dynamic> pollQr(String uid) =>
      _request('POST', '/api/115/qr/poll', body: {'uid': uid});

  Future<dynamic> cleanupImages() =>
      _request('POST', '/api/images/cleanup', body: const {});

  Future<Map<String, dynamic>> logs({int lines = 300}) async {
    final j = await _request('GET', '/api/logs', query: {'lines': '$lines'});
    return asMap(j);
  }

  Future<Map<String, dynamic>> invalidMedia({int limit = 300}) async {
    final j = await _request(
      'GET',
      '/api/media/invalid',
      query: {'limit': '$limit'},
    );
    return asMap(j);
  }

  Future<int> cleanupInvalidMedia() async {
    final j = await _request(
      'POST',
      '/api/media/invalid/cleanup',
      body: const {},
    );
    return asInt(asMap(j)['deleted']);
  }

  Future<List<Map<String, dynamic>>> settings() async {
    final j = await _request('GET', '/api/settings');
    return asMapList(j is Map ? j['items'] : null);
  }

  Future<void> putSetting(String key, String value) async {
    await _request('PUT', '/api/settings', body: {'key': key, 'value': value});
  }

  /// Derived-cache usage on the server (plan §8.2). Both caches are
  /// regenerated on demand; user data is never under these roots.
  Future<
    ({
      int playbackBytes,
      int playbackFiles,
      int imageThumbsBytes,
      int imageThumbFiles,
      int maxBytes,
      int imageThumbsMaxBytes,
    })
  >
  cacheStats() async {
    final j = asMap(await _request('GET', '/api/cache/stats'));
    return (
      playbackBytes: asInt(j['playback_bytes']),
      playbackFiles: asInt(j['playback_files']),
      imageThumbsBytes: asInt(j['image_thumbs_bytes']),
      imageThumbFiles: asInt(j['image_thumb_files']),
      maxBytes: asInt(j['max_bytes']),
      imageThumbsMaxBytes: asInt(j['image_thumbs_max_bytes']),
    );
  }

  /// Empties one derived cache on the server (`playback` | `image_thumbs`).
  /// Files still being written are skipped, not an error.
  Future<
    ({
      String target,
      int removedFiles,
      int skippedFiles,
      int freedBytes,
      int remainingBytes,
    })
  >
  cacheClean(String target) async {
    final j = asMap(
      await _request('POST', '/api/cache/clean', body: {'target': target}),
    );
    return (
      target: j['target'] as String? ?? target,
      removedFiles: asInt(j['removed_files']),
      skippedFiles: asInt(j['skipped_files']),
      freedBytes: asInt(j['freed_bytes']),
      remainingBytes: asInt(j['remaining_bytes']),
    );
  }

  /// 试一下某个设置值是否真的可用（不保存）。
  Future<Map<String, dynamic>> testSetting(String key, String value) async {
    final j = await _request(
      'POST',
      '/api/settings/test',
      body: {'key': key, 'value': value},
    );
    return asMap(j);
  }

  Future<Map<String, dynamic>> syncStatus() async {
    final j = await _request('GET', '/api/sync/status');
    return asMap(j);
  }

  Future<void> syncConfig(String baseUrl) async {
    await _request('PUT', '/api/sync/config', body: {'base_url': baseUrl});
  }

  /// 双向同步：先推送本机用户数据（观看进度/收藏/评分等）到主后端合并，
  /// 再拉取数据库快照与新增/变更的图片；返回后需重启本地服务应用。
  /// 运行期间可能因暂停长时间挂起，故不设总超时；取消时返回
  /// `{"ok":false,"canceled":true}`。
  Future<Map<String, dynamic>> syncRun() async {
    final j = await _request('POST', '/api/sync/run', timeout: Duration.zero);
    return asMap(j);
  }

  /// 暂停正在运行的同步；空闲时服务端返回 409。
  Future<void> syncPause() async {
    await _request('POST', '/api/sync/pause');
  }

  /// 继续已暂停的同步；空闲时也幂等成功。
  Future<void> syncResume() async {
    await _request('POST', '/api/sync/resume');
  }

  /// 取消当前同步；返回服务端是否确实取消了一个正在运行的同步。
  Future<bool> syncCancel() async {
    final j = await _request('POST', '/api/sync/cancel');
    return asMap(j)['canceled'] == true;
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
