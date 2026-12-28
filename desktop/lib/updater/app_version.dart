import 'package:package_info_plus/package_info_plus.dart';

/// Semantic version with an optional build number.
///
/// Only `major.minor.patch` participates in update comparison; `build` is
/// shown in the UI and used for release/launch consistency checks.
class AppVersion implements Comparable<AppVersion> {
  const AppVersion(this.major, this.minor, this.patch, {this.build = 0});

  final int major;
  final int minor;
  final int patch;
  final int build;

  static final RegExp _pattern = RegExp(r'^(\d+)\.(\d+)\.(\d+)(?:\+(\d+))?$');

  String get version => '$major.$minor.$patch';

  String get full => build > 0 ? '$version+$build' : version;

  String get display => build > 0 ? 'v$version (build $build)' : 'v$version';

  static AppVersion? tryParse(String raw) {
    final m = _pattern.firstMatch(raw.trim());
    if (m == null) return null;
    final major = int.tryParse(m.group(1)!);
    final minor = int.tryParse(m.group(2)!);
    final patch = int.tryParse(m.group(3)!);
    final build = m.group(4) == null ? 0 : int.tryParse(m.group(4)!);
    if (major == null || minor == null || patch == null || build == null) {
      return null;
    }
    if (major < 0 || minor < 0 || patch < 0 || build < 0) return null;
    return AppVersion(major, minor, patch, build: build);
  }

  static AppVersion parse(String raw) {
    final v = tryParse(raw);
    if (v == null) {
      throw FormatException('无法解析版本号：$raw');
    }
    return v;
  }

  @override
  int compareTo(AppVersion other) {
    if (major != other.major) return major.compareTo(other.major);
    if (minor != other.minor) return minor.compareTo(other.minor);
    return patch.compareTo(other.patch);
  }

  bool isNewerThan(AppVersion other) => compareTo(other) > 0;

  @override
  bool operator ==(Object other) =>
      other is AppVersion &&
      other.major == major &&
      other.minor == minor &&
      other.patch == patch &&
      other.build == build;

  @override
  int get hashCode => Object.hash(major, minor, patch, build);

  @override
  String toString() => full;
}

/// Reads the running client's version from the executable's version resource
/// (single source: `pubspec.yaml` -> `Runner.rc` -> exe).
Future<AppVersion> currentAppVersion() async {
  final info = await PackageInfo.fromPlatform();
  final raw = info.buildNumber.isEmpty
      ? info.version
      : '${info.version}+${info.buildNumber}';
  return AppVersion.parse(raw);
}
