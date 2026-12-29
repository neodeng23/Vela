import 'dart:async';

import 'package:flutter/foundation.dart';

import 'api.dart';
import 'models.dart';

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

  Map<String, dynamic> _status = const {};
  String _phase = '';
  int _done = 0;
  int _total = 0;
  int _imagesDone = 0;
  int _imagesTotal = 0;
  String? _localError;

  Map<String, dynamic> get status => _status;
  bool get busy => _activeRun != null || _active || _serverRunning || _applying;
  bool get applying => _applying;
  String get phase => _applying ? 'applying' : _phase;
  int get done => _done;
  int get total => _total;
  int get imagesDone => _imagesDone;
  int get imagesTotal => _imagesTotal;
  String? get localError => _localError;

  double? get progress {
    if (_applying) return null;
    switch (_phase) {
      case 'downloading_db':
        if (_total > 0) return (_done / _total).clamp(0.0, 1.0).toDouble();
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
  /// it to finish instead of surfacing "同步失败".
  Future<void> runSync() {
    final current = _activeRun;
    if (current != null) return current;
    late Future<void> future;
    future = _run().whenComplete(() {
      if (identical(_activeRun, future)) _activeRun = null;
      if (!_disposed) {
        _stopPollingIfIdle();
        _notify();
      }
    });
    _activeRun = future;
    return future;
  }

  Future<void> _run() async {
    final api = _api;
    if (api == null) {
      _localError = '本地服务未就绪';
      _notify();
      return;
    }
    _localError = null;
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
      if (r['restart_required'] == true) {
        _applying = true;
        _notify();
        final restart = _restartLocalServer;
        if (restart != null) await restart();
      }
    } on ApiException catch (e) {
      if (e.status == 409) {
        await _waitForServerIdle();
      } else {
        await refresh();
        if (asStr(_status['last_result']) != 'error') {
          _localError = e.message;
        }
      }
    } catch (e) {
      _localError = friendlyError(e);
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
