import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:path/path.dart' as p;

import '../app_paths.dart';
import 'app_version.dart';
import 'update_disk.dart';
import 'update_manifest.dart';

const String kLatestManifestUrl =
    'https://github.com/neodeng23/Vela/releases/latest/download/latest.json';
const String kReleasePageUrl = 'https://github.com/neodeng23/Vela/releases';
const int _maxManifestBytes = 256 * 1024;

class UpdateException implements Exception {
  UpdateException(this.message);

  final String message;

  @override
  String toString() => message;
}

class UpdateCancelledException extends UpdateException {
  UpdateCancelledException() : super('已取消下载');
}

enum UpdateCheckStatus {
  available,
  upToDate,

  /// The manifest has no asset for this platform (e.g. an Android build
  /// polling a release that shipped only the Windows zip).
  noPackageForPlatform,
}

class UpdateCheckResult {
  const UpdateCheckResult({
    required this.status,
    required this.current,
    this.manifest,
    this.note,
  });

  final UpdateCheckStatus status;
  final AppVersion current;
  final UpdateManifest? manifest;

  /// Human text for statuses that are not errors but worth saying
  /// (noPackageForPlatform).
  final String? note;

  bool get isAvailable => status == UpdateCheckStatus.available;
}

/// Lets the UI cancel an in-flight download; the partial `.part` file is kept
/// so a later attempt can resume with Range.
class DownloadCancelToken {
  bool _cancelled = false;
  void Function()? _onCancel;

  bool get isCancelled => _cancelled;

  void cancel() {
    if (_cancelled) return;
    _cancelled = true;
    _onCancel?.call();
  }

  void _bind(void Function() callback) {
    _onCancel = callback;
    if (_cancelled) callback();
  }

  void _unbind() {
    _onCancel = null;
  }
}

/// Streaming SHA-256 of a file, hex. Shared by the download path and the
/// pre-install re-verification.
Future<String> sha256File(File file) async {
  final output = _DigestSink();
  final input = sha256.startChunkedConversion(output);
  await for (final chunk in file.openRead()) {
    input.add(chunk);
  }
  input.close();
  final digest = output.value;
  if (digest == null) {
    throw UpdateException('计算更新包 SHA-256 失败');
  }
  return digest.toString();
}

class UpdateService {
  UpdateService({
    String manifestUrl = kLatestManifestUrl,
    String? downloadsDir,
    String? dataDir,
    int Function(String path)? freeSpace,
    int marginBytes = 128 * 1024 * 1024,
    Duration responseTimeout = const Duration(seconds: 30),
    Duration readIdleTimeout = const Duration(seconds: 60),
    HttpClient Function()? manifestClientFactory,
    HttpClient Function()? downloadClientFactory,
    UpdatePlatform? platform,
  }) : _manifestUrl = manifestUrl,
       _platform = platform,
       _downloadsDir = downloadsDir ?? updatesDownloadsDirPath(),
       _dataDir = dataDir ?? toolDataDir(),
       _freeSpace = freeSpace ?? defaultFreeSpaceBytes,
       _marginBytes = marginBytes,
       _responseTimeout = responseTimeout,
       _readIdleTimeout = readIdleTimeout,
       _manifestClient = _makeClient(
         autoUncompress: true,
         factory: manifestClientFactory,
       ),
       _downloadClient = _makeClient(
         autoUncompress: false,
         factory: downloadClientFactory,
       );

  final String _manifestUrl;

  /// Null = the running platform (see updatePlatform).
  final UpdatePlatform? _platform;
  final String _downloadsDir;
  final String _dataDir;
  final int Function(String path) _freeSpace;
  final int _marginBytes;
  final Duration _responseTimeout;
  final Duration _readIdleTimeout;
  final HttpClient _manifestClient;
  final HttpClient _downloadClient;

  static HttpClient _makeClient({
    required bool autoUncompress,
    HttpClient Function()? factory,
  }) {
    final client = factory?.call() ?? HttpClient();
    client.autoUncompress = autoUncompress;
    client.connectionTimeout = const Duration(seconds: 15);
    client.idleTimeout = const Duration(seconds: 30);
    client.findProxy = (uri) => 'DIRECT';
    client.userAgent = 'Vela';
    return client;
  }

  void _setUserAgent(AppVersion current) {
    final ua = 'Vela/${current.version}';
    _manifestClient.userAgent = ua;
    _downloadClient.userAgent = ua;
  }

  Future<UpdateCheckResult> checkForUpdate(AppVersion current) async {
    _setUserAgent(current);
    try {
      final body = await _fetchManifest();
      final manifest = parseUpdateManifest(body, platform: _platform);
      if (manifest.version.isNewerThan(current)) {
        return UpdateCheckResult(
          status: UpdateCheckStatus.available,
          current: current,
          manifest: manifest,
        );
      }
      return UpdateCheckResult(
        status: UpdateCheckStatus.upToDate,
        current: current,
      );
    } on UpdateException {
      rethrow;
    } on NoPlatformAssetException catch (e) {
      return UpdateCheckResult(
        status: UpdateCheckStatus.noPackageForPlatform,
        current: current,
        note: e.message,
      );
    } on UpdateManifestException catch (e) {
      throw UpdateException('更新清单无效：${e.message}');
    } catch (e) {
      throw _friendly('检查更新', e);
    }
  }

  Future<String> _fetchManifest() async {
    HttpClientRequest? request;
    try {
      request = await _manifestClient
          .getUrl(Uri.parse(_manifestUrl))
          .timeout(_responseTimeout);
      request.headers.set(HttpHeaders.acceptHeader, 'application/json');
      request.headers.set(HttpHeaders.cacheControlHeader, 'no-cache');
      final response = await request.close().timeout(_responseTimeout);
      if (response.statusCode != HttpStatus.ok) {
        await _drain(response);
        throw UpdateException('检查更新失败：HTTP ${response.statusCode}');
      }
      final builder = BytesBuilder(copy: false);
      await for (final chunk in response.timeout(_readIdleTimeout)) {
        if (builder.length + chunk.length > _maxManifestBytes) {
          throw UpdateException('更新清单超过大小上限');
        }
        builder.add(chunk);
      }
      try {
        return utf8.decode(builder.takeBytes());
      } on FormatException {
        throw UpdateException('更新清单不是合法 UTF-8');
      }
    } catch (e) {
      _abortRequest(request);
      if (e is UpdateException) rethrow;
      throw _friendly('检查更新', e);
    }
  }

  /// Downloads [asset] into the downloads directory and verifies its size and
  /// SHA-256. Returns the final zip [File].
  Future<File> download(
    UpdateAsset asset, {
    void Function(int received, int total)? onProgress,
    DownloadCancelToken? cancelToken,
  }) async {
    final dir = Directory(_downloadsDir);
    await dir.create(recursive: true);
    final finalFile = File(p.join(_downloadsDir, asset.name));
    final partFile = File('${finalFile.path}.part');

    if (await finalFile.exists()) {
      if (await finalFile.length() == asset.size &&
          await _sha256File(finalFile) == asset.sha256) {
        onProgress?.call(asset.size, asset.size);
        return finalFile;
      }
      await _deleteQuietly(finalFile);
    }

    if (await partFile.exists()) {
      final len = await partFile.length();
      if (len == asset.size) {
        if (await _sha256File(partFile) == asset.sha256) {
          await _replaceFile(partFile, finalFile);
          onProgress?.call(asset.size, asset.size);
          return finalFile;
        }
        await _deleteQuietly(partFile);
      } else if (len > asset.size) {
        await _deleteQuietly(partFile);
      }
    }

    // Disk check before any download bytes are written: remaining download +
    // unpacked program + DB snapshot + 128 MiB margin. A valid complete file
    // was already reused above and skips this check.
    final downloaded = await partFile.exists() ? await partFile.length() : 0;
    final dbBytes = databaseSnapshotBytes(_dataDir);
    final need = requiredDownloadSpaceBytes(
      zipSize: asset.size,
      alreadyDownloaded: downloaded,
      installedSize: asset.installedSize,
      dbSize: dbBytes,
      marginBytes: _marginBytes,
    );
    final free = _freeSpace(_dataDir);
    if (free < need) {
      throw UpdateException(
        '磁盘空间不足：下载并解压至少需要 ${_mb(need)}（剩余下载 ${_mb(asset.size - downloaded)} + 新程序 ${_mb(asset.installedSize)} + 数据库快照 ${_mb(dbBytes)} + 余量 ${_mb(_marginBytes)}），当前可用 ${_mb(free)}。请清理空间后重试。',
      );
    }

    var retryUsed = false;
    var rangeRestarts = 0;

    while (true) {
      if (cancelToken?.isCancelled ?? false) {
        throw UpdateCancelledException();
      }

      var offset = 0;
      if (await partFile.exists()) {
        offset = await partFile.length();
      }
      if (offset > asset.size) {
        await _deleteQuietly(partFile);
        offset = 0;
      }
      if (offset == asset.size) {
        if (await _sha256File(partFile) == asset.sha256) {
          await _replaceFile(partFile, finalFile);
          onProgress?.call(asset.size, asset.size);
          return finalFile;
        }
        await _deleteQuietly(partFile);
        offset = 0;
        rangeRestarts++;
        if (rangeRestarts > 2) {
          throw UpdateException('下载校验失败，已删除损坏文件，请重试');
        }
      }

      HttpClientRequest? request;
      IOSink? sink;
      try {
        request = await _downloadClient
            .getUrl(Uri.parse(asset.url))
            .timeout(_responseTimeout);
        request.headers.set(HttpHeaders.acceptEncodingHeader, 'identity');
        if (offset > 0) {
          request.headers.set(HttpHeaders.rangeHeader, 'bytes=$offset-');
        }
        final currentRequest = request;
        cancelToken?._bind(() {
          try {
            currentRequest.abort();
          } catch (_) {}
        });
        if (cancelToken?.isCancelled ?? false) {
          throw UpdateCancelledException();
        }

        final response = await request.close().timeout(_responseTimeout);
        final encoding = response.headers.value(
          HttpHeaders.contentEncodingHeader,
        );
        if (encoding != null && encoding.toLowerCase() != 'identity') {
          await _drain(response);
          throw UpdateException('下载响应使用了非 identity 压缩编码（$encoding），无法安全续传，请重试');
        }

        final status = response.statusCode;
        if (status == HttpStatus.requestedRangeNotSatisfiable) {
          await _drain(response);
          await _deleteQuietly(partFile);
          rangeRestarts++;
          if (rangeRestarts > 2) {
            throw UpdateException('下载范围无效（HTTP 416），请重试');
          }
          _abortRequest(request);
          continue;
        }
        if (status != HttpStatus.ok && status != HttpStatus.partialContent) {
          await _drain(response);
          if (!retryUsed &&
              (status == 401 ||
                  status == 403 ||
                  status == 410 ||
                  status >= 500)) {
            retryUsed = true;
            _abortRequest(request);
            continue;
          }
          throw UpdateException('下载失败：HTTP $status');
        }

        var writeOffset = offset;
        if (status == HttpStatus.partialContent) {
          final contentRange = response.headers.value(
            HttpHeaders.contentRangeHeader,
          );
          if (!_validContentRange(
            contentRange,
            offset,
            asset.size,
            response.contentLength,
          )) {
            await _drain(response);
            await _deleteQuietly(partFile);
            rangeRestarts++;
            if (rangeRestarts > 2) {
              throw UpdateException('服务器返回的 Range 与请求不一致，请重试');
            }
            _abortRequest(request);
            continue;
          }
        } else if (offset > 0) {
          // Server ignored Range and sent the whole file from byte 0.
          await _deleteQuietly(partFile);
          writeOffset = 0;
        }

        sink = partFile.openWrite(
          mode: writeOffset == 0 ? FileMode.write : FileMode.append,
        );
        final out = sink;
        var received = writeOffset;
        onProgress?.call(received, asset.size);
        await for (final chunk in response.timeout(_readIdleTimeout)) {
          if (cancelToken?.isCancelled ?? false) {
            throw UpdateCancelledException();
          }
          out.add(chunk);
          received += chunk.length;
          if (received > asset.size) {
            await _closeSink(out);
            sink = null;
            await _deleteQuietly(partFile);
            throw UpdateException('下载数据超过清单声明的大小，已丢弃');
          }
          onProgress?.call(received, asset.size);
        }
        await out.flush();
        await out.close();
        sink = null;

        final length = await partFile.length();
        if (length == asset.size) {
          final digest = await _sha256File(partFile);
          if (digest == asset.sha256) {
            await _replaceFile(partFile, finalFile);
            onProgress?.call(asset.size, asset.size);
            return finalFile;
          }
          await _deleteQuietly(partFile);
          throw UpdateException('下载完成但 SHA-256 校验失败，已删除损坏文件，请重试');
        }
        if (!retryUsed) {
          retryUsed = true;
          continue;
        }
        throw UpdateException('下载未完成（$length/${asset.size} 字节），请重试');
      } on UpdateCancelledException {
        rethrow;
      } on UpdateException {
        _abortRequest(request);
        rethrow;
      } catch (e) {
        await _closeSink(sink);
        sink = null;
        _abortRequest(request);
        if (cancelToken?.isCancelled ?? false) {
          throw UpdateCancelledException();
        }
        if (!retryUsed) {
          retryUsed = true;
          continue;
        }
        throw _friendly('下载', e);
      } finally {
        await _closeSink(sink);
        cancelToken?._unbind();
      }
    }
  }

  Future<void> _drain(HttpClientResponse response) async {
    try {
      await response.timeout(_readIdleTimeout).drain<void>();
    } catch (_) {}
  }

  void _abortRequest(HttpClientRequest? request) {
    if (request == null) return;
    try {
      request.abort();
    } catch (_) {}
  }

  Future<void> _closeSink(IOSink? sink) async {
    if (sink == null) return;
    try {
      await sink.flush();
    } catch (_) {}
    try {
      await sink.close();
    } catch (_) {}
  }

  Future<void> _deleteQuietly(File file) async {
    try {
      if (await file.exists()) await file.delete();
    } catch (_) {}
  }

  Future<void> _replaceFile(File part, File target) async {
    try {
      if (await target.exists()) await target.delete();
      await part.rename(target.path);
    } catch (e) {
      throw UpdateException('保存更新包失败：$e');
    }
  }

  Future<String> _sha256File(File file) => sha256File(file);

  UpdateException _friendly(String action, Object error) {
    if (error is UpdateException) return error;
    if (error is HandshakeException || error is TlsException) {
      return UpdateException('$action失败：HTTPS 证书校验失败');
    }
    if (error is TimeoutException) {
      return UpdateException('$action超时，请检查网络后重试');
    }
    if (error is SocketException) {
      return UpdateException('$action失败：无法连接网络（${error.message}）');
    }
    if (error is HttpException) {
      return UpdateException('$action失败：${error.message}');
    }
    return UpdateException('$action失败：$error');
  }

  void close() {
    _manifestClient.close(force: true);
    _downloadClient.close(force: true);
  }
}

class _DigestSink implements Sink<Digest> {
  Digest? value;

  @override
  void add(Digest data) {
    value = data;
  }

  @override
  void close() {}
}

bool _validContentRange(
  String? header,
  int requestedOffset,
  int expectedTotal,
  int contentLength,
) {
  if (header == null) return false;
  final m = RegExp(r'^bytes (\d+)-(\d+)/(\d+)$').firstMatch(header.trim());
  if (m == null) return false;
  final start = int.tryParse(m.group(1)!);
  final end = int.tryParse(m.group(2)!);
  final total = int.tryParse(m.group(3)!);
  if (start == null || end == null || total == null) return false;
  if (start != requestedOffset || total != expectedTotal) return false;
  if (end < start || end >= total) return false;
  if (contentLength >= 0 && end - start + 1 != contentLength) return false;
  return true;
}

String _mb(int bytes) {
  final mib = bytes / (1024 * 1024);
  return '${mib.toStringAsFixed(1)} MiB';
}
