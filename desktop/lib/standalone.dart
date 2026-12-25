import 'dart:async';
import 'dart:io';

import 'api.dart';
import 'config.dart';

/// Raised when the bundled server cannot be started in standalone mode.
class StandaloneError implements Exception {
  StandaloneError(this.message);

  final String message;

  @override
  String toString() => message;
}

/// Manages the bundled `vela-server.exe` process for standalone mode.
///
/// The binary and `ffmpeg.exe` are expected next to `vela.exe`
/// (Flutter's Windows Release output folder). Data lives in
/// `%APPDATA%\Vela`; the server log is `vela-server.log` there.
class StandaloneServer {
  static Process? _process;
  static bool _spawnedByUs = false;
  static IOSink? _logSink;

  static bool get running => _spawnedByUs;

  /// Ensures a Vela server answers on 127.0.0.1:7788, spawning the bundled
  /// server when nothing is listening. Returns the base URL.
  static Future<String> ensureStarted({
    void Function(String status)? onStatus,
  }) async {
    const base = AppConfig.standaloneBase;
    final probe = ApiClient(base);
    try {
      if (await probe.ping()) {
        return base;
      }
    } finally {
      probe.close();
    }

    if (_spawnedByUs && _process != null) {
      // Already spawned in this app session; just wait for it to come up.
      return _waitReady(onStatus);
    }

    final sep = Platform.pathSeparator;
    final exeDir = File(Platform.resolvedExecutable).parent.path;
    final serverExe = '$exeDir${sep}vela-server.exe';
    if (!File(serverExe).existsSync()) {
      throw StandaloneError(
        '未找到 vela-server.exe。请把它与 vela.exe 放在同一目录（独立模式随包带 vela-server.exe 和 ffmpeg.exe）。',
      );
    }
    final appData =
        Platform.environment['APPDATA'] ??
        Platform.environment['USERPROFILE'] ??
        Directory.current.path;
    final dataDir = '$appData${sep}Vela';
    await Directory(dataDir).create(recursive: true);
    final logPath = '$dataDir${sep}vela-server.log';
    final logSink = File(logPath).openWrite(mode: FileMode.append);
    _logSink = logSink;

    final env = Map<String, String>.from(Platform.environment);
    final pathKey = env.keys.firstWhere(
      (k) => k.toUpperCase() == 'PATH',
      orElse: () => 'PATH',
    );
    env[pathKey] = '$exeDir;$exeDir${sep}bin;${env[pathKey] ?? ''}';

    onStatus?.call('正在启动本地服务…');
    Process proc;
    try {
      proc = await Process.start(
        serverExe,
        ['--port', '7788', '--data', dataDir],
        workingDirectory: exeDir,
        environment: env,
      );
    } catch (e) {
      await logSink.close();
      _logSink = null;
      throw StandaloneError('启动 vela-server.exe 失败：$e');
    }
    _process = proc;
    _spawnedByUs = true;

    proc.stdout.listen(
      (data) => logSink.add(data),
      onError: (_) {},
      onDone: () {},
    );
    proc.stderr.listen(
      (data) => logSink.add(data),
      onError: (_) {},
      onDone: () {},
    );
    proc.exitCode.then((code) {
      logSink.writeln('\n[vela] server exited with code $code');
      logSink.close();
      if (identical(_process, proc)) {
        _process = null;
        _spawnedByUs = false;
      }
      if (identical(_logSink, logSink)) {
        _logSink = null;
      }
    });

    return _waitReady(onStatus, proc: proc, logPath: logPath);
  }

  static Future<String> _waitReady(
    void Function(String status)? onStatus, {
    Process? proc,
    String? logPath,
  }) async {
    const base = AppConfig.standaloneBase;
    onStatus?.call('等待本地服务就绪…');
    final deadline = DateTime.now().add(const Duration(seconds: 45));
    var exited = false;
    int? exitCode;
    proc?.exitCode.then((code) {
      exited = true;
      exitCode = code;
    });
    final probe = ApiClient(base);
    try {
      while (DateTime.now().isBefore(deadline)) {
        if (exited) {
          throw StandaloneError(
            '本地服务已退出（code $exitCode）。日志：${logPath ?? 'vela-server.log'}',
          );
        }
        if (await probe.ping()) {
          return base;
        }
        await Future<void>.delayed(const Duration(milliseconds: 350));
      }
    } finally {
      probe.close();
    }
    throw StandaloneError('本地服务启动超时。日志：${logPath ?? 'vela-server.log'}');
  }

  /// Stops the server only if this app spawned it.
  static Future<void> stop() async {
    final proc = _process;
    _process = null;
    _spawnedByUs = false;
    if (proc != null) {
      proc.kill();
    }
    try {
      await _logSink?.flush();
    } catch (_) {}
  }
}
