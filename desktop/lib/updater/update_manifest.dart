import 'dart:convert';

import 'package:vela_desktop/shell_platform.dart' show isAndroidShell;

import 'app_version.dart';

class UpdateManifestException implements Exception {
  UpdateManifestException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// The manifest is valid but carries no package for the platform this
/// build runs on. Not a failure: the check succeeds and reports "nothing
/// for this platform" instead of an error.
class NoPlatformAssetException extends UpdateManifestException {
  NoPlatformAssetException(super.message);
}

class UpdateAsset {
  const UpdateAsset({
    required this.name,
    required this.url,
    required this.size,
    required this.sha256,
    required this.installedSize,
  });

  final String name;
  final String url;
  final int size;
  final String sha256;
  final int installedSize;
}

class UpdateManifest {
  const UpdateManifest({
    required this.schemaVersion,
    required this.version,
    required this.build,
    required this.tag,
    required this.builtAt,
    required this.releaseUrl,
    required this.notes,
    required this.platform,
    required this.asset,
  });

  final int schemaVersion;
  final AppVersion version;
  final int build;
  final String tag;
  final DateTime builtAt;
  final String releaseUrl;
  final String notes;

  /// Platform the parsed asset belongs to (the one this build runs on).
  final UpdatePlatform platform;
  final UpdateAsset asset;

  String get versionText => version.version;

  String get builtAtLocalText {
    final t = builtAt.toLocal();
    String two(int n) => n.toString().padLeft(2, '0');
    return '${t.year}-${two(t.month)}-${two(t.day)} '
        '${two(t.hour)}:${two(t.minute)}';
  }
}

const int _maxManifestBytes = 256 * 1024;
const int _maxNotesBytes = 32 * 1024;
const int _maxZipBytes = 512 * 1024 * 1024;
const int _maxInstalledBytes = 2 * 1024 * 1024 * 1024;
const String _repo = 'https://github.com/neodeng23/Vela';

final RegExp _sha256Pattern = RegExp(r'^[0-9a-f]{64}$');
final RegExp _versionPattern = RegExp(r'^\d+\.\d+\.\d+$');

int _requireInt(Map<String, dynamic> map, String key) {
  final v = map[key];
  if (v is! int) {
    throw UpdateManifestException('清单字段 $key 必须是整数');
  }
  return v;
}

String _requireString(Map<String, dynamic> map, String key) {
  final v = map[key];
  if (v is! String) {
    throw UpdateManifestException('清单字段 $key 必须是字符串');
  }
  return v;
}

/// Which release asset this build updates from. Decided once at startup
/// with the shell: the Android entry point selects the APK, Windows keeps
/// the zip. Derived from the same switch as the shell so the two can never
/// disagree.
UpdatePlatform get updatePlatform =>
    isAndroidShell ? UpdatePlatform.androidArm64 : UpdatePlatform.windowsX64;

enum UpdatePlatform {
  windowsX64('windows-x64', 'zip'),
  androidArm64('android-arm64', 'apk');

  const UpdatePlatform(this.assetKey, this.fileExt);

  /// Key under `assets` in latest.json.
  final String assetKey;

  /// Expected file extension of the asset name.
  final String fileExt;

  /// Largest download we accept for this platform (APK has no install-size
  /// claim to check, so the bound is on the package itself).
  int get maxAssetBytes =>
      this == androidArm64 ? 512 * 1024 * 1024 : _maxZipBytes;

  /// `installed_size` is only meaningful for the zip (unpacked layout the
  /// disk check needs); the APK is installed by the system.
  bool get needsInstalledSize => this == windowsX64;
}

UpdateManifest parseUpdateManifest(String body, {UpdatePlatform? platform}) {
  final target = platform ?? updatePlatform;
  if (utf8.encode(body).length > _maxManifestBytes) {
    throw UpdateManifestException('更新清单超过大小上限');
  }
  dynamic decoded;
  try {
    decoded = jsonDecode(body);
  } on FormatException {
    throw UpdateManifestException('更新清单不是合法 JSON');
  }
  if (decoded is! Map) {
    throw UpdateManifestException('更新清单根节点必须是对象');
  }
  final map = decoded.map((key, value) => MapEntry('$key', value));

  if (map['schema_version'] is! int || map['schema_version'] != 1) {
    throw UpdateManifestException('不支持的更新清单 schema_version');
  }

  final versionText = _requireString(map, 'version');
  if (!_versionPattern.hasMatch(versionText)) {
    throw UpdateManifestException('清单 version 格式非法');
  }
  final version = AppVersion.tryParse(versionText);
  if (version == null) {
    throw UpdateManifestException('清单 version 格式非法');
  }

  final build = _requireInt(map, 'build');
  if (build < 0) {
    throw UpdateManifestException('清单 build 不能为负数');
  }

  final tag = _requireString(map, 'tag');
  if (tag != 'v$versionText') {
    throw UpdateManifestException('清单 tag 与 version 不一致');
  }

  final builtAtText = _requireString(map, 'built_at');
  final builtAt = DateTime.tryParse(builtAtText);
  // DateTime.tryParse normalizes `+08:00`/`-05:00` forms to UTC, so isUtc alone
  // would accept non-UTC offsets; require the explicit `Z` UTC designator.
  if (builtAt == null || !builtAt.isUtc || !builtAtText.endsWith('Z')) {
    throw UpdateManifestException('清单 built_at 必须是 RFC3339 UTC 时间');
  }

  final releaseUrl = _requireString(map, 'release_url');
  if (!releaseUrl.startsWith('$_repo/releases/tag/')) {
    throw UpdateManifestException('清单 release_url 不是本仓库的 Release 页面');
  }

  final notes = _requireString(map, 'notes');
  if (utf8.encode(notes).length > _maxNotesBytes) {
    throw UpdateManifestException('更新说明超过大小上限');
  }

  final assetsRaw = map['assets'];
  if (assetsRaw is! Map) {
    throw UpdateManifestException('清单缺少 assets 对象');
  }
  final assets = assetsRaw.map((key, value) => MapEntry('$key', value));
  final platRaw = assets[target.assetKey];
  if (platRaw is! Map) {
    throw NoPlatformAssetException('本平台（${target.assetKey}）暂无更新包');
  }
  final plat = platRaw.map((key, value) => MapEntry('$key', value));

  final name = _requireString(plat, 'name');
  if (name.isEmpty ||
      name.contains('/') ||
      name.contains('\\') ||
      name.contains('..') ||
      name.contains(':')) {
    throw UpdateManifestException('清单资产名非法');
  }
  if (name != 'Vela-$versionText-${target.assetKey}.${target.fileExt}') {
    throw UpdateManifestException('清单资产名与版本不一致');
  }

  final url = _requireString(plat, 'url');
  final prefix = '$_repo/releases/download/v$versionText/';
  if (!url.startsWith(prefix) || !url.endsWith('/$name')) {
    throw UpdateManifestException('清单资产 URL 不是版本钉死的本仓库地址');
  }
  final uri = Uri.tryParse(url);
  if (uri == null || uri.scheme != 'https' || uri.host != 'github.com') {
    throw UpdateManifestException('清单资产 URL 非法');
  }

  final size = _requireInt(plat, 'size');
  if (size <= 0 || size > target.maxAssetBytes) {
    throw UpdateManifestException('清单资产 size 超出合理范围');
  }
  // installed_size is required where it is checked (Windows disk gate) and
  // optional where it means nothing (the system installs the APK).
  final installedSize = target.needsInstalledSize
      ? _requireInt(plat, 'installed_size')
      : size;
  if (installedSize <= 0 || installedSize > _maxInstalledBytes) {
    throw UpdateManifestException('清单 installed_size 超出合理范围');
  }
  final sha256 = _requireString(plat, 'sha256');
  if (!_sha256Pattern.hasMatch(sha256)) {
    throw UpdateManifestException('清单 sha256 必须是 64 位小写 hex');
  }

  return UpdateManifest(
    schemaVersion: 1,
    version: version,
    build: build,
    tag: tag,
    builtAt: builtAt,
    releaseUrl: releaseUrl,
    notes: notes,
    platform: target,
    asset: UpdateAsset(
      name: name,
      url: url,
      size: size,
      sha256: sha256,
      installedSize: installedSize,
    ),
  );
}
