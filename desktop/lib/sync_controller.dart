import 'dart:async';

import 'package:flutter/foundation.dart';

import 'api.dart';
import 'models.dart';

/// Thrown by the host's `restartLocalServer` when the pulled snapshot must
/// not be applied right now (playback started mid-sync). Distinct from the
/// server's 409 "another sync is running", which the controller waits out:
/// this one is a refusal the user has to see.
class SyncApplyRefused implements Exception {
  SyncApplyRefused(this.message);

  final String message;

  @override
  String toString() => message;
}

/// Owns one standalone sync at a time and keeps its progress state alive
/// across page switches. The server is the source of truth while a sync is
/// running (`/api/sync/status`); this controller polls it and also holds the
/// local "applying the pulled snapshot" phase while the bundled server is
/// restarted.
class SyncController extends ChangeNotifier {
  ApiClient? _api;
  Future<void> Function()? _restartLocalServer;
  Future<void>? _activeRun;
  Timer? _pollTimer;
  bool _refreshing = false;
  bool _disposed = false;
  bool _serverRunning = false;
  bool _applying = false;
  bool _active = false;
  bool _paused = false;
  bool _canceled = false;
  bool _controlBusy = false;
  bool _cancelRequested = false;

  Map<String, dynamic> _status = const {};
  String _phase = '';
  int _done = 0;
  int _total = 0;
  int _imagesDone = 0;
  int _imagesTotal = 0;
  String? _localError;
  String? _controlError;

  Map<String, dynamic> get status => _status;
  bool get busy => _activeRun != null || _active || _serverRunning || _applying;
  bool get applying => _applying;
  String get phase => _applying ? 'applying' : _phase;
  int get done => _done;
  int get total => _total;
  int get imagesDone => _imagesDone;
  int get imagesTotal => _imagesTotal;
  String? get localError => _localError;

  /// 暂停/继续/取消请求失败时的提示；这类错误不进入「同步失败」。
  String? get controlError => _controlError;

  /// 服务端上报的暂停状态；仅当同步确实在服务端运行时有效。
  bool get paused => _serverRunning && !_applying && _paused;

  /// 上一次同步已被取消，直到下一次运行开始前保持为 true。
  bool get canceled => _canceled;

  /// 暂停/继续/取消请求是否正在进行（或取消已受理、正在等 syncRun 收尾）。
  bool get controlBusy => _controlBusy || _cancelRequested;

  /// 当前是否允许暂停 / 继续 / 取消；应用数据（本地重启）阶段一律不允许。
  bool get canPause =>
      _serverRunning &&
      !_applying &&
      !_paused &&
      !_controlBusy &&
      !_cancelRequested &&
      !_canceled;
  bool get canResume =>
      _serverRunning &&
      !_applying &&
      _paused &&
      !_controlBusy &&
      !_cancelRequested &&
      !_canceled;
  bool get canCancel =>
      _serverRunning &&
      !_applying &&
      !_controlBusy &&
      !_cancelRequested &&
      !_canceled;

  double? get progress {
    if (_applying) return null;
    switch (_phase) {
      case 'downloading_db':
        if (_total > 0) return (_done / _total).clamp(0.0, 1.0).toDouble();
        return null;
      case 'checking_images':
        if (_imagesTotal > 0) {
          return (_imagesDone / _imagesTotal).clamp(0.0, 1.0).toDouble();
        }
        return null;
      case 'downloading_images':
        if (_total > 0) return (_done / _total).clamp(0.0, 1.0).toDouble();
        if (_imagesTotal > 0) {
          return (_imagesDone / _imagesTotal).clamp(0.0, 1.0).toDouble();
        }
        return null;
      default:
        return null;
    }
  }

  int? get percent {
    final p = progress;
    return p == null ? null : (p * 100).round();
  }

  void attach(
    ApiClient api, {
    required Future<void> Function() restartLocalServer,
  }) {
    _api = api;
    _restartLocalServer = restartLocalServer;
    unawaited(refresh());
  }

  void detach() {
    _api = null;
    _stopPolling();
  }

  /// Pull the current server state; failures during a server restart are
  /// expected and simply leave the last known state in place.
  Future<void> refresh() async {
    final api = _api;
    if (api == null || _disposed || _refreshing) return;
    _refreshing = true;
    try {
      final st = await api.syncStatus();
      if (!_disposed) _applyStatus(st);
    } catch (_) {
      // Keep the last state while the local server is restarting/unreachable.
    } finally {
      _refreshing = false;
    }
  }

  void _applyStatus(Map<String, dynamic> st) {
    _status = st;
    _serverRunning = st['running'] == true;
    if (_serverRunning || (!_active && !_applying)) {
      _phase = asStr(st['phase']);
      _done = asInt(st['done']);
      _total = asInt(st['total']);
      _imagesDone = asInt(st['images_done']);
      _imagesTotal = asInt(st['images_total']);
    }
    _paused = _serverRunning && !_applying && st['paused'] == true;
    if (_serverRunning || _active || _applying) {
      _ensurePolling();
    } else {
      _stopPolling();
    }
    _notify();
  }

  void _ensurePolling() {
    if (_pollTimer != null || _disposed) return;
    _pollTimer = Timer.periodic(const Duration(milliseconds: 500), (_) {
      unawaited(refresh());
    });
  }

  void _stopPolling() {
    _pollTimer?.cancel();
    _pollTimer = null;
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  /// Starts a sync, or joins the one already running. A 409 from the server
  /// means another caller (e.g. an older in-flight request) owns it: wait for
  /// it to finish instead of surfacing "同步失败". Only called from the
  /// settings page's manual 「立即同步」 action.
  Future<void> runSync() {
    final current = _activeRun;
    if (current != null) return current;
    late Future<void> future;
    future = _run().whenComplete(() {
      if (identical(_activeRun, future)) _activeRun = null;
      _cancelRequested = false;
      if (!_disposed) {
        _stopPollingIfIdle();
        _notify();
      }
    });
    _activeRun = future;
    return future;
  }

  /// 暂停当前同步。同步刚好已经结束（409）时只刷新状态，不报「同步失败」。
  Future<void> pause() async {
    final api = _api;
    if (api == null || _controlBusy || !canPause) return;
    _controlBusy = true;
    _controlError = null;
    _notify();
    try {
      await api.syncPause();
      if (_disposed) return;
      _paused = true;
    } on ApiException catch (e) {
      if (e.status == 409) {
        // 同步已经结束：以服务端状态为准，回到空闲即可。
        await refresh();
      } else {
        _controlError = '暂停失败：${e.message}';
      }
    } catch (e) {
      _controlError = '暂停失败：${friendlyError(e)}';
    } finally {
      _controlBusy = false;
      _notify();
    }
  }

  /// 继续已暂停的同步。服务端 /api/sync/resume 幂等返回 200（空闲时也回 200），
  /// 不返回 409；同步刚好结束时下一轮 refresh 会把状态拉回空闲。
  Future<void> resume() async {
    final api = _api;
    if (api == null || _controlBusy || !canResume) return;
    _controlBusy = true;
    _controlError = null;
    _notify();
    try {
      await api.syncResume();
      if (_disposed) return;
      _paused = false;
    } on ApiException catch (e) {
      _controlError = '继续失败：${e.message}';
    } catch (e) {
      _controlError = '继续失败：${friendlyError(e)}';
    } finally {
      _controlBusy = false;
      _notify();
    }
  }

  /// 取消当前同步。服务端受理后 syncRun 会返回 `{"canceled":true}`，
  /// 由 [_run] 收尾：不应用半成品数据库、不重启本地服务、不报错。
  Future<void> cancel() async {
    final api = _api;
    if (api == null || _controlBusy || !canCancel) return;
    final run = _activeRun;
    _controlBusy = true;
    _controlError = null;
    _notify();
    try {
      final canceled = await api.syncCancel();
      if (_disposed) return;
      if (canceled && run != null && identical(_activeRun, run)) {
        // 已受理：等 _run 收到取消响应并收尾，期间不再提供暂停/继续/取消。
        _cancelRequested = true;
      } else {
        // 同步刚好已经结束，或这次运行不归本控制器等待：刷新到最新状态。
        if (canceled && run == null) {
          _canceled = true;
          _paused = false;
        }
        await refresh();
      }
    } on ApiException catch (e) {
      if (e.status == 409) {
        await refresh();
      } else {
        _controlError = '取消失败：${e.message}';
      }
    } catch (e) {
      _controlError = '取消失败：${friendlyError(e)}';
    } finally {
      _controlBusy = false;
      _notify();
    }
  }

  Future<void> _run() async {
    final api = _api;
    if (api == null) {
      _localError = '本地服务未就绪';
      _notify();
      return;
    }
    _localError = null;
    _controlError = null;
    _canceled = false;
    _cancelRequested = false;
    _paused = false;
    _active = true;
    _applying = false;
    _phase = 'pushing';
    _done = 0;
    _total = 0;
    _imagesDone = 0;
    _imagesTotal = 0;
    _notify();
    _ensurePolling();
    try {
      final r = await api.syncRun();
      if (_disposed) return;
      if (r['canceled'] == true) {
        // 取消：服务端已停止本次同步，不应用半成品数据库、不重启本地服务。
        _canceled = true;
        _paused = false;
        return;
      }
      if (r['restart_required'] == true) {
        _applying = true;
        _paused = false;
        _notify();
        final restart = _restartLocalServer;
        if (restart != null) await restart();
      }
    } on SyncApplyRefused catch (e) {
      // The host refused to apply the snapshot (playback is running). Not
      // a server 409 to wait out: the sync is over, nothing was applied,
      // and the user has to be told so.
      _localError = e.message;
    } on ApiException catch (e) {
      if (_cancelRequested) {
        // 取消已受理：服务端结束请求（含连接中断）不算失败。
        _canceled = true;
        _paused = false;
      } else if (e.status == 409) {
        await _waitForServerIdle();
        if (_cancelRequested) {
          _canceled = true;
          _paused = false;
          _localError = null;
        }
      } else {
        await refresh();
        if (asStr(_status['last_result']) != 'error') {
          _localError = e.message;
        }
      }
    } catch (e) {
      if (_cancelRequested) {
        _canceled = true;
        _paused = false;
      } else {
        _localError = friendlyError(e);
      }
    } finally {
      _applying = false;
      _active = false;
      if (!_disposed) {
        await refresh();
        _notify();
      }
    }
  }

  Future<void> _waitForServerIdle() async {
    final deadline = DateTime.now().add(const Duration(minutes: 60));
    while (!_disposed && DateTime.now().isBefore(deadline)) {
      await refresh();
      if (!_serverRunning) return;
      await Future<void>.delayed(const Duration(milliseconds: 500));
    }
    if (!_disposed) _localError = '等待已有同步超时';
  }

  void _stopPollingIfIdle() {
    if (_serverRunning || _active || _applying || _activeRun != null) return;
    _stopPolling();
  }

  @override
  void dispose() {
    _disposed = true;
    _stopPolling();
    super.dispose();
  }
}
