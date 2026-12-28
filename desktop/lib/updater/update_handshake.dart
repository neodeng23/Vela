import 'dart:io';

import '../app_paths.dart';
import 'update_files.dart';

/// How this client process was launched.
enum UpdateLaunchKind { manual, newVersion, rollback }

class UpdateLaunch {
  const UpdateLaunch._(this.kind, this.token);

  const UpdateLaunch.manual() : this._(UpdateLaunchKind.manual, null);

  const UpdateLaunch.newVersion(String token)
    : this._(UpdateLaunchKind.newVersion, token);

  const UpdateLaunch.rollback() : this._(UpdateLaunchKind.rollback, null);

  final UpdateLaunchKind kind;
  final String? token;

  bool get isNewVersion => kind == UpdateLaunchKind.newVersion;

  bool get isHelperLaunched =>
      kind == UpdateLaunchKind.newVersion || kind == UpdateLaunchKind.rollback;

  /// `VELA_UPDATE_LAUNCH` is set only by the helper:
  /// `new:<token>` for the new build, `rollback` for the restored old build.
  factory UpdateLaunch.fromEnvironment([Map<String, String>? environment]) {
    final env = environment ?? Platform.environment;
    final raw = (env['VELA_UPDATE_LAUNCH'] ?? '').trim();
    if (raw == 'rollback') return const UpdateLaunch.rollback();
    if (raw.startsWith('new:')) {
      final token = raw.substring(4).trim();
      if (token.isNotEmpty) return UpdateLaunch.newVersion(token);
    }
    return const UpdateLaunch.manual();
  }
}

enum UpdateResultStatus {
  starting,
  ok,
  rolledBack,
  notApplied,
  timeout,
  failed;

  bool get isTerminal => this != UpdateResultStatus.starting;

  static UpdateResultStatus? tryParse(String? raw) => switch (raw) {
    'starting' => UpdateResultStatus.starting,
    'ok' => UpdateResultStatus.ok,
    'rolled_back' => UpdateResultStatus.rolledBack,
    'not_applied' => UpdateResultStatus.notApplied,
    'timeout' => UpdateResultStatus.timeout,
    'failed' => UpdateResultStatus.failed,
    _ => null,
  };
}

class UpdateResult {
  const UpdateResult({
    required this.schemaVersion,
    required this.status,
    required this.fromVersion,
    required this.toVersion,
    required this.message,
    required this.logPath,
    required this.startedAt,
    required this.finishedAt,
    required this.acknowledged,
  });

  final int schemaVersion;
  final UpdateResultStatus status;
  final String fromVersion;
  final String toVersion;
  final String message;
  final String logPath;
  final DateTime? startedAt;
  final DateTime? finishedAt;
  final bool acknowledged;

  static UpdateResult? tryParse(Map<String, dynamic>? map) {
    if (map == null ||
        map['schema_version'] is! int ||
        map['schema_version'] != 1) {
      return null;
    }
    final rawStatus = map['status'];
    if (rawStatus is! String) return null;
    final status = UpdateResultStatus.tryParse(rawStatus);
    if (status == null) return null;
    // Control files are read defensively: a wrong-typed optional field falls
    // back to its default instead of throwing out of processStartup().
    String text(Object? value) => value is String ? value : '';
    DateTime? parseTime(Object? value) {
      if (value is! String || value.isEmpty) return null;
      return DateTime.tryParse(value);
    }

    return UpdateResult(
      schemaVersion: 1,
      status: status,
      fromVersion: text(map['from_version']),
      toVersion: text(map['to_version']),
      message: text(map['message']),
      logPath: text(map['log_path']),
      startedAt: parseTime(map['started_at']),
      finishedAt: parseTime(map['finished_at']),
      acknowledged: map['acknowledged'] == true,
    );
  }
}

/// Reads/writes the helper <-> client handshake and result files.
class UpdateHandshake {
  UpdateHandshake({String? dataDir}) : dataDir = dataDir ?? toolDataDir();

  final String dataDir;

  String get updatesDir => updatesDirPath(dataDir: dataDir);

  String get pendingPath => updaterPendingPath(dataDir: dataDir);

  String get resultPath => updaterResultPath(dataDir: dataDir);

  String get readyPath => updaterReadyPath(dataDir: dataDir);

  String get startupFailedPath => updaterStartupFailedPath(dataDir: dataDir);

  Future<void> writeReady({
    required String token,
    required String version,
    required int build,
    required int processId,
    DateTime? at,
  }) {
    return writeJsonAtomic(readyPath, {
      'schema_version': 1,
      'token': token,
      'version': version,
      'build': build,
      'pid': processId,
      'at': (at ?? DateTime.now().toUtc()).toUtc().toIso8601String(),
    });
  }

  Future<void> writeStartupFailed({
    required String token,
    required String message,
    DateTime? at,
  }) {
    return writeJsonAtomic(startupFailedPath, {
      'schema_version': 1,
      'token': token,
      'message': message,
      'at': (at ?? DateTime.now().toUtc()).toUtc().toIso8601String(),
    });
  }

  Future<UpdateResult?> readResult() async {
    return UpdateResult.tryParse(await readJsonMap(resultPath));
  }

  /// Marks a terminal result as shown. The helper writes `acknowledged:false`;
  /// the client flips it once so the next launch does not repeat the dialog.
  Future<bool> acknowledge(UpdateResult result) async {
    final raw = await readJsonMap(resultPath);
    if (raw == null) return false;
    raw['acknowledged'] = true;
    await writeJsonAtomic(resultPath, raw);
    return true;
  }

  Future<bool> pendingExists() => File(pendingPath).exists();

  /// Reads `created_at` from pending.json; null when the file is missing,
  /// malformed or has no valid RFC3339 timestamp.
  Future<DateTime?> readPendingCreatedAt() async {
    final raw = await readJsonMap(pendingPath);
    final value = raw?['created_at'];
    if (value is! String || value.isEmpty) return null;
    return DateTime.tryParse(value);
  }

  Future<void> deletePending() => deleteIfExists(pendingPath);
}
