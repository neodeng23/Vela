import 'dart:async';

import 'package:flutter/foundation.dart';

import 'json_file_store.dart';
import 'player_prefs.dart';
import 'standalone.dart';

/// 全客户端唯一的优雅停机事务：关窗、在线更新关窗、切换模式、重启本地服务共用。
///
/// 严格顺序：① 落播放进度与播放偏好（server 与播放器仍在时）→ 停后台轮询/定时器 →
/// ② `JsonFileStore.flushAll()` 落盘 JSON 状态 → ③ 优雅停本地 server。
class AppShutdown {
  AppShutdown._();

  static final Set<Future<void> Function()> _progressFlushers = {};
  static final Set<FutureOr<void> Function()> _backgroundStoppers = {};
  static Future<void>? _inFlight;

  static void registerProgressFlusher(Future<void> Function() flusher) {
    _progressFlushers.add(flusher);
  }

  static void unregisterProgressFlusher(Future<void> Function() flusher) {
    _progressFlushers.remove(flusher);
  }

  static void registerBackgroundStopper(FutureOr<void> Function() stopper) {
    _backgroundStoppers.add(stopper);
  }

  static void unregisterBackgroundStopper(FutureOr<void> Function() stopper) {
    _backgroundStoppers.remove(stopper);
  }

  /// 并发执行所有已注册的进度保存回调与 [PlayerPrefs.save]；单项失败不影响其余，
  /// 整体最多等 1.5s，绝不卡死关窗。
  static Future<void> flushPlayback() async {
    final tasks = <Future<void>>[
      for (final flusher in List<Future<void> Function()>.of(_progressFlushers))
        _runSafely(flusher),
      _runSafely(PlayerPrefs.save),
    ];
    try {
      await Future.wait(
        tasks,
      ).timeout(const Duration(milliseconds: 1500), onTimeout: () => <void>[]);
    } catch (e) {
      debugPrint('AppShutdown.flushPlayback failed: $e');
    }
  }

  /// 执行一次完整停机事务；仅对「正在进行中」的那一轮并发去重，完成后复位，
  /// 因此后续重启过 server 再关窗仍会执行新一轮停机。
  static Future<void> stopLocalServer() {
    final running = _inFlight;
    if (running != null) return running;
    final future = _runStopLocalServer();
    _inFlight = future;
    return future;
  }

  static Future<void> _runStopLocalServer() async {
    try {
      await flushPlayback();
      final stops = <Future<void>>[
        for (final stopper in List<FutureOr<void> Function()>.of(
          _backgroundStoppers,
        ))
          _runStopperSafely(stopper),
      ];
      await Future.wait(stops);
      await _flushJsonAndStopServer();
    } finally {
      _inFlight = null;
    }
  }

  /// In-app manual-sync apply: flush playback/JSON and stop the bundled
  /// server without detaching background controllers or closing the window.
  static Future<void> stopLocalServerForRestart() async {
    await flushPlayback();
    await _flushJsonAndStopServer();
  }

  static Future<void> _flushJsonAndStopServer() async {
    try {
      await JsonFileStore.flushAll();
    } catch (e) {
      debugPrint('AppShutdown flushAll failed: $e');
    }
    await StandaloneServer.stop();
  }

  static Future<void> _runSafely(Future<void> Function() fn) async {
    try {
      await fn();
    } catch (e) {
      debugPrint('AppShutdown progress flusher failed: $e');
    }
  }

  static Future<void> _runStopperSafely(FutureOr<void> Function() fn) async {
    try {
      await fn();
    } catch (e) {
      debugPrint('AppShutdown background stopper failed: $e');
    }
  }
}
