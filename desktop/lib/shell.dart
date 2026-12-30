import 'dart:async';

import 'package:flutter/material.dart';
import 'package:window_manager/window_manager.dart';

import 'api.dart';
import 'app_shutdown.dart';
import 'config.dart';
import 'desktop_state.dart';
import 'library_scope.dart';
import 'models.dart';
import 'pages/admin_nav.dart';
import 'pages/admin_page.dart';
import 'pages/folders_page.dart';
import 'pages/home_page.dart';
import 'pages/search_page.dart';
import 'pages/settings_page.dart';
import 'shell_navigation.dart';
import 'standalone.dart';
import 'sync_controller.dart';
import 'task_dock.dart';
import 'theme.dart';
import 'updater/update_controller.dart';
import 'updater/update_installer.dart';
import 'updater/update_service.dart';
import 'widgets.dart';

/// Runs the shared graceful-shutdown transaction (and optional sync confirm)
/// before the window dies.
class _CloseGuard extends WindowListener {
  _CloseGuard({
    required this.onConfirm,
    required this.onShutdown,
    this.onError,
  });

  final Future<bool> Function() onConfirm;
  final Future<void> Function() onShutdown;
  final void Function(Object error)? onError;
  bool _closing = false;

  @override
  void onWindowClose() {
    if (_closing) return;
    _closing = true;
    unawaited(_runClose());
  }

  Future<void> _runClose() async {
    try {
      final proceed = await onConfirm();
      if (!proceed) {
        _closing = false;
        return;
      }
      await onShutdown();
      // Let the window close through the normal WM_CLOSE → DestroyWindow →
      // WM_DESTROY path. windowManager.destroy() posts WM_QUIT without
      // destroying the window, so the Flutter engine is torn down after the
      // message loop already stopped and the process hangs for a long time.
      // Releasing preventClose and closing again runs the runner's own
      // shutdown (WM_DESTROY → FlutterWindow::OnDestroy → PostQuitMessage).
      await windowManager.setPreventClose(false);
      await windowManager.close();
    } catch (e) {
      _closing = false;
      try {
        await windowManager.setPreventClose(true);
      } catch (_) {}
      onError?.call(e);
    }
  }
}

/// Main window shell: borderless top bar (brand + tabs + window controls),
/// standalone server bootstrap and the three top-level tabs.
class ShellPage extends StatefulWidget {
  const ShellPage({
    super.key,
    required this.config,
    required this.onResetConfig,
  });

  final AppConfig config;
  final Future<void> Function() onResetConfig;

  @override
  State<ShellPage> createState() => _ShellPageState();
}

class _ShellPageState extends State<ShellPage> with WindowListener {
  late final _CloseGuard _closeGuard;
  late final UpdateController _updateController;
  ApiClient? _api;
  LibraryScope? _scope;
  String _scopeSig = '';
  String? _error;
  String _status = '';
  bool _starting = true;
  bool _sidebarCollapsed = false;
  late final ShellNavigation _shellNav = ShellNavigation();
  late final AdminNavController _adminNav = AdminNavController();
  Future<void>? _closePrepareFuture;
  Timer? _boundsSaveTimer;
  Timer? _autoSyncTimer;
  bool _autoSyncSuspended = false;
  late final SyncController _syncController;
  bool _updateStartupHandled = false;

  @override
  void initState() {
    super.initState();
    _closeGuard = _CloseGuard(
      onConfirm: _confirmClose,
      onShutdown: _prepareClose,
      onError: _onCloseError,
    );
    _updateController = UpdateController();
    _syncController = SyncController();
    _shellNav.addListener(_onShellNavChanged);
    AppShutdown.registerBackgroundStopper(_stopBackgroundForShutdown);
    unawaited(_updateController.initialize());
    windowManager.addListener(_closeGuard);
    windowManager.addListener(this);
    unawaited(windowManager.setPreventClose(true));
    unawaited(_loadUiState());
    _start();
  }

  void _onShellNavChanged() {
    if (mounted) setState(() {});
  }

  String _scopeSignature(LibraryScope scope) {
    if (scope.isNone) return 'none';
    final selected = scope.selected.toList()..sort();
    return selected.join(',');
  }

  // 媒体库选择变化（切库/多选/全不选）：首页/内容/搜索 tab 里已打开的详情页
  // 都属于旧库上下文，统一退回各自根页面，根页面再按新 scope 重载。
  void _onScopeChangedForStacks() {
    final scope = _scope;
    if (scope == null) return;
    final sig = _scopeSignature(scope);
    if (sig == _scopeSig) return;
    _scopeSig = sig;
    for (final tab in const [0, 1, 2]) {
      _shellNav.popToRoot(tab);
    }
  }

  @override
  void dispose() {
    AppShutdown.unregisterBackgroundStopper(_stopBackgroundForShutdown);
    _boundsSaveTimer?.cancel();
    _autoSyncTimer?.cancel();
    _syncController.dispose();
    _shellNav.removeListener(_onShellNavChanged);
    _shellNav.dispose();
    _adminNav.dispose();
    _updateController.dispose();
    windowManager.removeListener(this);
    windowManager.removeListener(_closeGuard);
    unawaited(windowManager.setPreventClose(false));
    _scope?.removeListener(_onScopeChangedForStacks);
    _scope?.dispose();
    _api?.close();
    super.dispose();
  }

  // ---- 记住窗口位置/大小/最大化（下次启动 main() 恢复） ----

  void _scheduleBoundsSave() {
    _boundsSaveTimer?.cancel();
    _boundsSaveTimer = Timer(
      const Duration(milliseconds: 400),
      () => unawaited(_saveWindowBounds()),
    );
  }

  Future<void> _saveWindowBounds() async {
    try {
      if (await windowManager.isMaximized() ||
          await windowManager.isFullScreen()) {
        return;
      }
      final b = await windowManager.getBounds();
      await DesktopStateStore.patch({
        'window_bounds': {'x': b.left, 'y': b.top, 'w': b.width, 'h': b.height},
        'window_maximized': false,
      });
    } catch (_) {
      // best-effort
    }
  }

  Future<void> _saveMaximized(bool maximized) async {
    try {
      await DesktopStateStore.patch({'window_maximized': maximized});
    } catch (_) {
      // best-effort
    }
  }

  @override
  void onWindowResize() => _scheduleBoundsSave();

  @override
  void onWindowMove() => _scheduleBoundsSave();

  @override
  void onWindowMaximize() => unawaited(_saveMaximized(true));

  @override
  void onWindowUnmaximize() {
    unawaited(_saveMaximized(false));
    _scheduleBoundsSave();
  }

  Future<void> _loadUiState() async {
    final state = await DesktopStateStore.read();
    if (!mounted) return;
    final collapsed = state['sidebar_collapsed'] == true;
    if (collapsed != _sidebarCollapsed) {
      setState(() => _sidebarCollapsed = collapsed);
    }
  }

  Future<void> _start() async {
    _updateStartupHandled = false;
    final launch = _updateController.launch;
    setState(() {
      _starting = true;
      _error = null;
      _status = '';
    });
    try {
      final base = widget.config.effectiveBase;
      if (widget.config.isStandalone) {
        await StandaloneServer.ensureStarted(
          onStatus: (s) {
            if (mounted) setState(() => _status = s);
          },
        );
        if (launch.isNewVersion && !StandaloneServer.ownsServer) {
          throw StandaloneError(
            '更新启动时复用了其他 Vela 实例的本地服务（7788 已被占用），无法确认新版本已就绪。',
          );
        }
      }
      final api = ApiClient(base);
      if (!await api.ping()) {
        api.close();
        throw ApiException(0, '服务器无响应：$base');
      }
      final scope = LibraryScope(api);
      await scope.load();
      if (launch.isNewVersion) {
        await _updateController.writeReadyForLaunch();
      }
      if (!mounted) {
        scope.dispose();
        api.close();
        return;
      }
      setState(() {
        _api = api;
        _scope = scope;
        _starting = false;
      });
      _scopeSig = _scopeSignature(scope);
      scope.addListener(_onScopeChangedForStacks);
      if (widget.config.isStandalone) {
        _syncController.attach(api, restartLocalServer: _restartLocalServer);
        _scheduleAutoSync();
      }
      unawaited(_processUpdateStartup());
    } catch (e) {
      if (launch.isNewVersion) {
        await _updateController.writeStartupFailedForLaunch(friendlyError(e));
      }
      if (mounted) {
        setState(() {
          _error = friendlyError(e);
          _starting = false;
        });
      }
    }
  }

  /// Standalone only: stop the bundled server, wait for the port to close,
  /// respawn it (which applies a freshly pulled snapshot) and reload the app.
  Future<void> _restartLocalServer() async {
    await AppShutdown.stopLocalServer();
    _autoSyncSuspended = false;
    final probe = ApiClient(AppConfig.standaloneBase);
    try {
      for (var i = 0; i < 80; i++) {
        if (!await probe.ping()) break;
        await Future<void>.delayed(const Duration(milliseconds: 100));
      }
    } finally {
      probe.close();
    }
    if (!mounted) return;
    _scope?.dispose();
    _api?.close();
    _api = null;
    _scope = null;
    _shellNav.resetStacks();
    _adminNav.reset();
    await _start();
  }

  void _scheduleAutoSync() {
    if (_autoSyncSuspended) return;
    _autoSyncTimer?.cancel();
    _autoSyncTimer = Timer.periodic(
      const Duration(minutes: 1),
      (_) => unawaited(_tryAutoSync()),
    );
    unawaited(_tryAutoSync());
  }

  bool _syncedRecently(String lastSyncAt) {
    final t = DateTime.tryParse(lastSyncAt);
    if (t == null) return false;
    return DateTime.now().toUtc().difference(t.toUtc()).inMinutes.abs() < 10;
  }

  /// Standalone 启动后：已配置主后端地址、能 ping 通且短时间内没同步过
  /// 就自动双向同步一次（完成后重启本地服务应用新数据）；不通则每分钟重试。
  Future<void> _tryAutoSync() async {
    final api = _api;
    if (api == null ||
        _autoSyncSuspended ||
        !mounted ||
        _syncController.busy ||
        _syncController.suppressAutoSync) {
      return;
    }
    ApiClient? probe;
    try {
      final st = await api.syncStatus();
      if (_autoSyncSuspended ||
          !mounted ||
          _syncController.busy ||
          _syncController.suppressAutoSync) {
        return;
      }
      final base = asStr(st['base_url']);
      if (base.isEmpty || st['running'] == true) return;
      if (_syncedRecently(asStr(st['last_sync_at']))) return;
      probe = ApiClient(base);
      if (!await probe.ping()) return;
      if (_autoSyncSuspended ||
          !mounted ||
          _syncController.busy ||
          _syncController.suppressAutoSync) {
        return;
      }
      await _syncController.runSync(manual: false);
    } catch (_) {
      // 连不上/同步失败：保持静默，下一分钟再试；设置页可手动同步看错误。
    } finally {
      probe?.close();
    }
  }

  // ---- 在线更新：同步互斥、关窗与启动结果 ----

  Future<bool> _isSyncRunning() async {
    if (_syncController.busy) return true;
    final api = _api;
    if (api == null) return false;
    try {
      final st = await api.syncStatus();
      return st['running'] == true;
    } catch (_) {
      // 查询失败时不在这里拦截；真正安装前 prepareForUpdate 会再查一次并报错。
      return false;
    }
  }

  /// Suspends auto-sync and refuses to start while a sync is running. Never
  /// interrupts an in-flight sync. Returns false when an auto-sync is in
  /// flight or the server reports a running sync (and restores auto-sync);
  /// throws when the sync state cannot be read.
  Future<bool> _prepareForUpdate() async {
    _autoSyncTimer?.cancel();
    _autoSyncTimer = null;
    _autoSyncSuspended = true;
    if (_syncController.busy) {
      _restoreAutoSync();
      return false;
    }
    final api = _api;
    if (api == null) {
      _restoreAutoSync();
      return false;
    }
    try {
      final st = await api.syncStatus();
      if (st['running'] == true || _syncController.busy) {
        _restoreAutoSync();
        return false;
      }
      return true;
    } catch (e) {
      _restoreAutoSync();
      throw UpdateException('无法确认同步状态：${friendlyError(e)}');
    }
  }

  void _restoreAutoSync() {
    _autoSyncSuspended = false;
    if (mounted && widget.config.isStandalone) _scheduleAutoSync();
  }

  void _onCloseError(Object error) {
    if (!mounted) return;
    _updateController.notifyCloseFailed(error);
    _restoreAutoSync();
    showSnack(context, '关闭窗口失败：${friendlyError(error)}');
  }

  Future<bool> _confirmClose() async {
    if (!_syncController.busy || !mounted) return true;
    final result = await showAppDialog<bool>(
      context: context,
      barrierDismissible: false,
      builder: (ctx) => AlertDialog(
        backgroundColor: VelaColors.surface,
        title: const Text('正在同步数据'),
        content: const Text('本地服务正在同步数据。立即关闭将停止同步并退出客户端。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(false),
            child: const Text('继续同步'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(ctx).pop(true),
            child: const Text('关闭并停止'),
          ),
        ],
      ),
    );
    return result ?? false;
  }

  Future<void> _prepareClose() {
    return _closePrepareFuture ??= AppShutdown.stopLocalServer();
  }

  Future<void> _closeWindowNow() async {
    await _prepareClose();
    await windowManager.setPreventClose(false);
    await windowManager.close();
  }

  Future<void> _stopBackgroundForShutdown() async {
    _autoSyncTimer?.cancel();
    _autoSyncTimer = null;
    _boundsSaveTimer?.cancel();
    _boundsSaveTimer = null;
    _autoSyncSuspended = true;
    _syncController.detach();
    try {
      await _saveWindowBounds();
    } catch (_) {}
  }

  Future<void> _processUpdateStartup() async {
    if (_updateStartupHandled) return;
    _updateStartupHandled = true;
    UpdateStartupNotice? notice;
    try {
      notice = await _updateController.processStartup();
    } catch (_) {
      return;
    }
    if (notice == null || !mounted) return;
    final n = notice;
    if (!notice.useDialog) {
      showSnack(context, '${n.title}：${n.message}');
      return;
    }
    await showAppDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        backgroundColor: VelaColors.surface,
        title: Text(n.title, style: const TextStyle(fontSize: 16)),
        content: Text(
          n.message,
          style: const TextStyle(
            fontSize: 13,
            color: VelaColors.muted,
            height: 1.6,
          ),
        ),
        actions: [
          FilledButton(
            style: FilledButton.styleFrom(backgroundColor: VelaColors.accent),
            onPressed: () => Navigator.of(ctx).pop(),
            child: const Text('知道了'),
          ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    if (_starting || _error != null) {
      return velaSelectionArea(
        Scaffold(
          body: Column(
            children: [
              _TopBar(
                tab: 0,
                onTab: null,
                subtitle: widget.config.isStandalone
                    ? '独立模式'
                    : widget.config.baseUrl,
              ),
              Expanded(
                child: _error != null
                    ? Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          const Icon(
                            Icons.cloud_off,
                            size: 40,
                            color: VelaColors.muted,
                          ),
                          const SizedBox(height: 12),
                          Padding(
                            padding: const EdgeInsets.symmetric(horizontal: 40),
                            child: Text(
                              _error!,
                              textAlign: TextAlign.center,
                              style: const TextStyle(
                                color: VelaColors.muted,
                                fontSize: 13,
                              ),
                            ),
                          ),
                          const SizedBox(height: 16),
                          Row(
                            mainAxisAlignment: MainAxisAlignment.center,
                            children: [
                              FilledButton(
                                onPressed: _start,
                                child: const Text('重试'),
                              ),
                              const SizedBox(width: 12),
                              OutlinedButton(
                                onPressed: widget.onResetConfig,
                                child: const Text('更换模式 / 服务器'),
                              ),
                            ],
                          ),
                        ],
                      )
                    : Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          const CircularProgressIndicator(),
                          const SizedBox(height: 16),
                          Text(
                            _status.isEmpty ? '正在连接服务器…' : _status,
                            style: const TextStyle(
                              color: VelaColors.muted,
                              fontSize: 13,
                            ),
                          ),
                        ],
                      ),
              ),
            ],
          ),
        ),
      );
    }
    final api = _api!;
    final scope = _scope!;
    final updateHost = UpdateInstallHost(
      mode: widget.config.isStandalone ? 'standalone' : 'connect',
      prepareForUpdate: _prepareForUpdate,
      restoreAutoSync: () async => _restoreAutoSync(),
      closeWindow: () => _closeWindowNow(),
      isSyncRunning: _isSyncRunning,
    );
    return ShellNavigationScope(
      navigation: _shellNav,
      child: AdminNavScope(
        controller: _adminNav,
        child: LibraryScopeScope(
          scope: scope,
          child: Scaffold(
            body: Stack(
              children: [
                Column(
                  children: [
                    velaSelectionArea(
                      _TopBar(
                        tab: _shellNav.currentTab,
                        canPop: _shellNav.canPopCurrent,
                        onBack: () {
                          if (hasOpenAppDialog) {
                            dismissOpenAppDialogs();
                          } else {
                            _shellNav.popCurrent();
                          }
                        },
                        onTab: (i) {
                          if (hasOpenAppDialog) {
                            dismissOpenAppDialogs();
                            // 弹窗开着时点当前 tab 只关弹窗，不触发 selectTab 的「回根」。
                            if (i == _shellNav.currentTab) return;
                          }
                          _shellNav.selectTab(i);
                        },
                        subtitle: widget.config.isStandalone ? '独立模式' : null,
                      ),
                    ),
                    Expanded(
                      child: LayoutBuilder(
                        builder: (context, constraints) {
                          if (constraints.maxWidth >= 900) {
                            return Row(
                              children: [
                                if (_shellNav.currentTab ==
                                    ShellNavigation.adminTabIndex)
                                  const _SideAdminRail()
                                else
                                  KeyedSubtree(
                                    key: const ValueKey('library-side-rail'),
                                    child: AnimatedSize(
                                      duration: const Duration(
                                        milliseconds: 200,
                                      ),
                                      alignment: Alignment.topLeft,
                                      child: velaSelectionArea(
                                        _SideLibraryRail(
                                          scope: scope,
                                          expanded: !_sidebarCollapsed,
                                          onToggleExpand: () {
                                            setState(
                                              () => _sidebarCollapsed =
                                                  !_sidebarCollapsed,
                                            );
                                            unawaited(
                                              DesktopStateStore.patch({
                                                'sidebar_collapsed':
                                                    _sidebarCollapsed,
                                              }),
                                            );
                                          },
                                        ),
                                      ),
                                    ),
                                  ),
                                const VerticalDivider(
                                  width: 1,
                                  thickness: 1,
                                  color: VelaColors.line,
                                ),
                                Expanded(
                                  child: _buildTabStacks(
                                    api,
                                    scope,
                                    updateHost,
                                  ),
                                ),
                              ],
                            );
                          }
                          return Column(
                            children: [
                              if (_shellNav.currentTab ==
                                  ShellNavigation.adminTabIndex)
                                velaSelectionArea(const _TopAdminRail())
                              else
                                velaSelectionArea(
                                  KeyedSubtree(
                                    key: const ValueKey('library-top-rail'),
                                    child: _LibraryRail(scope: scope),
                                  ),
                                ),
                              const Divider(height: 1, color: VelaColors.line),
                              Expanded(
                                child: _buildTabStacks(api, scope, updateHost),
                              ),
                            ],
                          );
                        },
                      ),
                    ),
                  ],
                ),
                Positioned(
                  right: 16,
                  bottom: 16,
                  child: TaskDock(
                    api: api,
                    onOpenTasks: () {
                      _adminNav.openTab('jobs');
                      _shellNav.selectTab(ShellNavigation.adminTabIndex);
                    },
                    onJobFinished: () {
                      final scope = _scope;
                      if (scope != null) unawaited(scope.load());
                    },
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _buildTabStacks(
    ApiClient api,
    LibraryScope scope,
    UpdateInstallHost updateHost,
  ) {
    return IndexedStack(
      index: _shellNav.currentTab,
      children: [
        for (var i = 0; i < ShellNavigation.tabCount; i++)
          _shellNav.isVisited(i)
              ? _buildTabSlot(i, api, scope, updateHost)
              : const SizedBox.shrink(),
      ],
    );
  }

  Widget _buildTabRoot(
    int i,
    ApiClient api,
    LibraryScope scope,
    UpdateInstallHost updateHost,
  ) {
    return switch (i) {
      0 => HomePage(api: api, scope: scope),
      1 => FoldersPage(api: api, scope: scope),
      2 => SearchPage(api: api, scope: scope),
      3 => AdminPage(
        api: api,
        active: _shellNav.currentTab == ShellNavigation.adminTabIndex,
        syncController: _syncController,
        onRestartLocalServer: widget.config.isStandalone
            ? _restartLocalServer
            : null,
      ),
      4 => SettingsPage(
        api: api,
        config: widget.config,
        onResetConfig: widget.onResetConfig,
        updateController: _updateController,
        updateHost: updateHost,
      ),
      _ => const SizedBox.shrink(),
    };
  }

  Widget _buildTabSlot(
    int i,
    ApiClient api,
    LibraryScope scope,
    UpdateInstallHost updateHost,
  ) {
    final visible = _shellNav.currentTab == i;
    return TabVisibilityScope(
      visible: visible,
      child: TickerMode(
        enabled: visible,
        child: Navigator(
          key: _shellNav.tabNavKey(i),
          observers: [_shellNav.routeObserver(i), _shellNav.stackObserver(i)],
          onGenerateRoute: (settings) => MaterialPageRoute<void>(
            settings: settings,
            builder: (_) => velaSelectionArea(
              _buildTabRoot(i, _api ?? api, _scope ?? scope, updateHost),
            ),
          ),
        ),
      ),
    );
  }
}

class _TopBar extends StatelessWidget {
  const _TopBar({
    required this.tab,
    required this.onTab,
    this.subtitle,
    this.canPop = false,
    this.onBack,
  });

  final int tab;
  final ValueChanged<int>? onTab;
  final String? subtitle;
  final bool canPop;
  final VoidCallback? onBack;

  static const _tabs = [
    (Icons.home_outlined, '首页'),
    (Icons.folder_open, '内容'),
    (Icons.search, '搜索'),
    (Icons.dashboard_customize_outlined, '管理'),
    (Icons.settings_outlined, '设置'),
  ];

  @override
  Widget build(BuildContext context) {
    return Container(
      height: velaTopBarHeight,
      decoration: const BoxDecoration(
        color: VelaColors.bg,
        border: Border(bottom: BorderSide(color: VelaColors.line)),
      ),
      child: Row(
        children: [
          const SizedBox(width: 16),
          const Text(
            'VELA',
            style: TextStyle(
              fontSize: 15,
              fontWeight: FontWeight.w800,
              letterSpacing: 2.5,
              color: VelaColors.fg,
            ),
          ),
          SizedBox(width: canPop ? 6 : 24),
          if (canPop) VelaBackButton(onPressed: onBack),
          SizedBox(width: canPop ? 4 : 0),
          if (onTab != null)
            for (var i = 0; i < _tabs.length; i++)
              Padding(
                padding: const EdgeInsets.only(right: 4),
                child: InkWell(
                  key: shellTabButtonKey(i),
                  borderRadius: BorderRadius.circular(6),
                  onTap: () => onTab!(i),
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 8,
                    ),
                    decoration: BoxDecoration(
                      color: tab == i
                          ? VelaColors.surface2
                          : Colors.transparent,
                      borderRadius: BorderRadius.circular(6),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(
                          _tabs[i].$1,
                          size: 17,
                          color: tab == i ? VelaColors.fg : VelaColors.muted,
                        ),
                        const SizedBox(width: 6),
                        Text(
                          _tabs[i].$2,
                          style: TextStyle(
                            fontSize: 13,
                            color: tab == i ? VelaColors.fg : VelaColors.muted,
                            fontWeight: tab == i
                                ? FontWeight.w600
                                : FontWeight.w400,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
          if (subtitle != null)
            Padding(
              padding: const EdgeInsets.only(left: 8),
              child: Text(
                subtitle!,
                style: const TextStyle(fontSize: 12, color: VelaColors.dim),
              ),
            ),
          // 仅空白区域承接窗口拖动/双击最大化：DragToMoveArea 带 onDoubleTap，
          // 放按钮的子级会让单击等待双击超时（约 300ms）才触发。
          const Expanded(child: DragToMoveArea(child: SizedBox.expand())),
          const WindowControls(),
        ],
      ),
    );
  }
}

String _libraryGlyph(String name) {
  final t = name.trim();
  return t.runes.length <= 3 ? t : String.fromCharCode(t.runes.first);
}

class _RailButton extends StatelessWidget {
  const _RailButton({
    required this.expanded,
    required this.height,
    required this.onTap,
    required this.child,
    this.background,
    this.borderColor,
  });

  final bool expanded;
  final double height;

  /// null = 禁用态（置灰不可点），位置仍占着——不随状态出现/消失，避免布局跳动。
  final VoidCallback? onTap;
  final Widget child;
  final Color? background;
  final Color? borderColor;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      borderRadius: BorderRadius.circular(10),
      onTap: onTap,
      child: Opacity(
        opacity: onTap == null ? 0.35 : 1,
        child: Container(
          width: expanded ? double.infinity : 40,
          height: height,
          decoration: BoxDecoration(
            color: background,
            borderRadius: BorderRadius.circular(10),
            border: Border.all(color: borderColor ?? VelaColors.line),
          ),
          child: child,
        ),
      ),
    );
  }
}

double _measureRailText(String text, TextStyle style, TextScaler scaler) {
  final painter = TextPainter(
    text: TextSpan(text: text, style: style),
    textDirection: TextDirection.ltr,
    maxLines: 1,
    textScaler: scaler,
  )..layout();
  return painter.width.ceilToDouble();
}

double _railExpandedWidth(BuildContext context, LibraryScope scope) {
  final scaler = MediaQuery.textScalerOf(context);
  double content =
      24 +
      16 +
      8 +
      _measureRailText(
        '收起媒体库',
        const TextStyle(fontSize: 12, fontWeight: FontWeight.w500),
        scaler,
      );
  if (scope.filtered) {
    final reset =
        24 +
        15 +
        6 +
        _measureRailText('全部显示', const TextStyle(fontSize: 11), scaler);
    if (reset > content) content = reset;
  }
  if (!scope.isNone) {
    final none =
        24 +
        15 +
        6 +
        _measureRailText('全不选', const TextStyle(fontSize: 11), scaler);
    if (none > content) content = none;
  }
  for (final l in scope.libraries) {
    final glyph = _libraryGlyph(l.name);
    double row =
        24 +
        24 +
        _measureRailText(
          '${l.videoCount}',
          const TextStyle(fontSize: 11),
          scaler,
        ) +
        8;
    if (glyph != l.name.trim()) {
      row +=
          8 +
          _measureRailText(
            l.name,
            const TextStyle(fontSize: 13, fontWeight: FontWeight.w500),
            scaler,
          );
    }
    if (row > content) content = row;
  }
  return content.clamp(96, 220).toDouble();
}

class _SideLibraryRail extends StatefulWidget {
  const _SideLibraryRail({
    required this.scope,
    required this.expanded,
    required this.onToggleExpand,
  });

  final LibraryScope scope;
  final bool expanded;
  final VoidCallback onToggleExpand;

  @override
  State<_SideLibraryRail> createState() => _SideLibraryRailState();
}

class _SideLibraryRailState extends State<_SideLibraryRail> {
  int? _lastTapId;
  DateTime? _lastTapAt;

  // 展开宽度要量 8 个库的字宽（TextPainter），输入没变就不重量——Shell 任何
  // setState（切 tab 等）都会重建这棵树，不必每次都算。
  Object? _widthKey;
  double _width = 0;

  double _expandedWidth(BuildContext context, LibraryScope scope) {
    final scaler = MediaQuery.textScalerOf(context);
    final key = Object.hash(
      scaler.scale(14),
      scope.filtered,
      scope.isNone,
      scope.libraries.length,
      Object.hashAll(
        scope.libraries.map((l) => Object.hash(l.id, l.name, l.videoCount)),
      ),
    );
    if (_widthKey == key) return _width;
    _widthKey = key;
    _width = _railExpandedWidth(context, scope);
    return _width;
  }

  // 单击切换该库显示/隐藏；400ms 内双击同一个库 = 只看这个库（单选）。
  void _handleLibraryTap(int id) {
    final now = DateTime.now();
    final isDouble =
        _lastTapId == id &&
        _lastTapAt != null &&
        now.difference(_lastTapAt!) < const Duration(milliseconds: 400);
    if (isDouble) {
      _lastTapId = null;
      _lastTapAt = null;
      widget.scope.selectOnly(id);
      return;
    }
    _lastTapId = id;
    _lastTapAt = now;
    widget.scope.toggle(id);
  }

  @override
  Widget build(BuildContext context) {
    final scope = widget.scope;
    final expanded = widget.expanded;
    return AnimatedBuilder(
      animation: scope,
      builder: (context, _) {
        final width = expanded ? _expandedWidth(context, scope) : 48.0;
        return SizedBox(
          width: width,
          child: ListView(
            padding: expanded
                ? const EdgeInsets.only(top: 12, bottom: 16)
                : const EdgeInsets.fromLTRB(4, 12, 4, 16),
            children: [
              _RailButton(
                expanded: expanded,
                height: 40,
                onTap: widget.onToggleExpand,
                background: VelaColors.surface,
                borderColor: VelaColors.line,
                child: Padding(
                  padding: EdgeInsets.symmetric(horizontal: expanded ? 12 : 0),
                  child: Row(
                    mainAxisAlignment: expanded
                        ? MainAxisAlignment.start
                        : MainAxisAlignment.center,
                    children: [
                      Icon(
                        expanded ? Icons.chevron_left : Icons.chevron_right,
                        size: expanded ? 16 : 18,
                        color: VelaColors.muted,
                      ),
                      if (expanded) ...[
                        const SizedBox(width: 8),
                        const Expanded(
                          child: Text(
                            '收起媒体库',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: 12,
                              fontWeight: FontWeight.w500,
                              color: VelaColors.muted,
                            ),
                          ),
                        ),
                      ],
                    ],
                  ),
                ),
              ),
              const SizedBox(height: 8),
              Container(
                height: 1,
                margin: EdgeInsets.symmetric(horizontal: expanded ? 0 : 6),
                color: VelaColors.line,
              ),
              const SizedBox(height: 8),
              // 两个按键常驻（不按条件消失）：双击媒体库时第一下会改状态，若按键随
              // 状态出现/消失，下面的列表会整体位移，双击的第二下就点到别的行。
              // 不可用时置灰禁用（onTap: null）。
              _RailButton(
                expanded: expanded,
                height: 32,
                onTap: scope.filtered ? scope.clear : null,
                background: VelaColors.surface.withValues(alpha: 0.5),
                borderColor: VelaColors.line,
                child: Row(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    const Icon(
                      Icons.restart_alt,
                      size: 15,
                      color: VelaColors.dim,
                    ),
                    if (expanded) ...[
                      const SizedBox(width: 6),
                      const Text(
                        '全部显示',
                        style: TextStyle(fontSize: 11, color: VelaColors.dim),
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(height: 6),
              _RailButton(
                expanded: expanded,
                height: 32,
                onTap: scope.isNone ? null : scope.selectNone,
                background: VelaColors.surface.withValues(alpha: 0.5),
                borderColor: VelaColors.line,
                child: Row(
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    const Icon(
                      Icons.check_box_outline_blank,
                      size: 15,
                      color: VelaColors.dim,
                    ),
                    if (expanded) ...[
                      const SizedBox(width: 6),
                      const Text(
                        '全不选',
                        style: TextStyle(fontSize: 11, color: VelaColors.dim),
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(height: 6),
              if (scope.loading)
                const Padding(
                  padding: EdgeInsets.all(12),
                  child: Center(
                    child: SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    ),
                  ),
                )
              else
                for (final l in scope.libraries)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 6),
                    child: AnimatedBuilder(
                      animation: scope,
                      builder: (context, _) {
                        final enabled = scope.contains(l.id);
                        final glyph = _libraryGlyph(l.name);
                        final fontSize = glyph.runes.length >= 3
                            ? 9.0
                            : glyph.runes.length == 2
                            ? 11.0
                            : 13.0;
                        final fg = enabled ? VelaColors.fg : VelaColors.dim;
                        final row = Row(
                          // Collapsed rail buttons are 40px squares; the Row must
                          // shrink/centre the glyph (max + start left-aligned it
                          // flush against the border). Expanded rows use
                          // Expanded/Spacer so start has no effect there.
                          mainAxisAlignment: expanded
                              ? MainAxisAlignment.start
                              : MainAxisAlignment.center,
                          children: [
                            SizedBox(
                              width: expanded ? 24 : null,
                              child: Align(
                                alignment: expanded
                                    ? Alignment.centerLeft
                                    : Alignment.center,
                                child: Text(
                                  glyph,
                                  maxLines: 1,
                                  softWrap: false,
                                  style: TextStyle(
                                    fontSize: fontSize,
                                    fontWeight: FontWeight.w600,
                                    color: fg,
                                  ),
                                ),
                              ),
                            ),
                            if (expanded) ...[
                              if (glyph != l.name.trim())
                                Expanded(
                                  child: Padding(
                                    padding: const EdgeInsets.only(left: 8),
                                    child: Text(
                                      l.name,
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: TextStyle(
                                        fontSize: 13,
                                        fontWeight: FontWeight.w500,
                                        color: fg,
                                      ),
                                    ),
                                  ),
                                )
                              else
                                const Spacer(),
                              Text(
                                '${l.videoCount}',
                                style: const TextStyle(
                                  fontSize: 11,
                                  color: VelaColors.dim,
                                ),
                              ),
                            ],
                          ],
                        );
                        return Opacity(
                          opacity: enabled ? 1 : 0.55,
                          child: _RailButton(
                            expanded: expanded,
                            height: 40,
                            onTap: () => _handleLibraryTap(l.id),
                            background: enabled
                                ? VelaColors.accent.withValues(alpha: 0.16)
                                : VelaColors.surface.withValues(alpha: 0.5),
                            borderColor: enabled
                                ? VelaColors.accent.withValues(alpha: 0.6)
                                : VelaColors.line,
                            child: Stack(
                              clipBehavior: Clip.none,
                              alignment: expanded
                                  ? Alignment.centerLeft
                                  : Alignment.center,
                              children: [
                                Padding(
                                  padding: EdgeInsets.symmetric(
                                    horizontal: expanded ? 12 : 0,
                                  ),
                                  child: row,
                                ),
                                if (enabled)
                                  Positioned(
                                    right: 4,
                                    top: 4,
                                    child: Container(
                                      width: 6,
                                      height: 6,
                                      decoration: const BoxDecoration(
                                        color: VelaColors.accent,
                                        shape: BoxShape.circle,
                                      ),
                                    ),
                                  ),
                              ],
                            ),
                          ),
                        );
                      },
                    ),
                  ),
            ],
          ),
        );
      },
    );
  }
}

class _LibraryRail extends StatelessWidget {
  const _LibraryRail({required this.scope});

  final LibraryScope scope;

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: scope,
      builder: (context, _) {
        return Container(
          height: 46,
          color: VelaColors.bg,
          child: SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 7),
            child: Row(
              children: [
                _RailChip(
                  label: '全部',
                  active: scope.isAll,
                  onName: scope.clear,
                ),
                for (final l in scope.libraries) ...[
                  const SizedBox(width: 6),
                  _RailChip(
                    label: l.name,
                    active: scope.contains(l.id),
                    onToggle: () => scope.toggle(l.id),
                    onName: () => scope.selectOnly(l.id),
                  ),
                ],
              ],
            ),
          ),
        );
      },
    );
  }
}

class _RailChip extends StatelessWidget {
  const _RailChip({
    required this.label,
    required this.active,
    required this.onName,
    this.onToggle,
  });

  final String label;
  final bool active;
  final VoidCallback onName;
  final VoidCallback? onToggle;

  @override
  Widget build(BuildContext context) {
    return Container(
      height: 30,
      padding: const EdgeInsets.only(right: 10),
      decoration: BoxDecoration(
        color: active ? VelaColors.fg : VelaColors.surface,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: active ? VelaColors.fg : VelaColors.line),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (onToggle != null)
            SizedBox(
              width: 28,
              height: 28,
              child: Checkbox(
                value: active,
                onChanged: (_) => onToggle!(),
                visualDensity: VisualDensity.compact,
                materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                activeColor: VelaColors.accent,
              ),
            ),
          InkWell(
            onTap: onName,
            borderRadius: BorderRadius.circular(999),
            child: Padding(
              padding: EdgeInsets.only(
                left: onToggle == null ? 10 : 0,
                top: 4,
                bottom: 4,
              ),
              child: Text(
                label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: 12,
                  color: active ? VelaColors.bg : VelaColors.muted,
                  fontWeight: active ? FontWeight.w600 : FontWeight.w400,
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _SideAdminRail extends StatelessWidget {
  const _SideAdminRail();

  @override
  Widget build(BuildContext context) {
    final ctrl = AdminNavScope.maybeOf(context);
    if (ctrl == null) return const SizedBox.shrink();
    return Container(
      key: const ValueKey('admin-side-rail'),
      width: 200,
      color: VelaColors.bg,
      child: ListenableBuilder(
        listenable: ctrl,
        builder: (context, _) {
          final children = <Widget>[];
          for (var i = 0; i < kAdminNavGroups.length; i++) {
            final group = kAdminNavGroups[i];
            if (i > 0) children.add(const SizedBox(height: 10));
            children.add(
              Padding(
                padding: const EdgeInsets.fromLTRB(10, 0, 10, 6),
                child: Text(
                  group.$1,
                  style: const TextStyle(
                    fontSize: 11,
                    color: VelaColors.dim,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            );
            for (final item in group.$2) {
              final active = ctrl.currentTab == item.$1;
              children.add(
                Padding(
                  padding: const EdgeInsets.only(bottom: 2),
                  child: InkWell(
                    key: adminNavItemKey(item.$1),
                    onTap: () {
                      ctrl.openTab(item.$1);
                      // 管理 tab 内可能已 push 库浏览/演员详情盖在 AdminPage 上：
                      // 点左栏菜单同时把管理栈退回根，菜单切换才看得见。
                      ShellNavigationScope.maybeOf(
                        context,
                      )?.popToRoot(ShellNavigation.adminTabIndex);
                    },
                    borderRadius: BorderRadius.circular(8),
                    child: Container(
                      height: 36,
                      padding: const EdgeInsets.symmetric(horizontal: 10),
                      decoration: BoxDecoration(
                        color: active
                            ? VelaColors.fg.withValues(alpha: 0.08)
                            : null,
                        borderRadius: BorderRadius.circular(8),
                      ),
                      child: Row(
                        children: [
                          Icon(
                            item.$3,
                            size: 17,
                            color: active
                                ? VelaColors.accent
                                : VelaColors.muted,
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Text(
                              item.$2,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                fontSize: 13,
                                fontWeight: active
                                    ? FontWeight.w600
                                    : FontWeight.w400,
                                color: active
                                    ? VelaColors.fg
                                    : VelaColors.muted,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              );
            }
          }
          return ListView(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 12),
            children: children,
          );
        },
      ),
    );
  }
}

class _TopAdminRail extends StatelessWidget {
  const _TopAdminRail();

  @override
  Widget build(BuildContext context) {
    final ctrl = AdminNavScope.maybeOf(context);
    if (ctrl == null) return const SizedBox.shrink();
    return Container(
      key: const ValueKey('admin-top-rail'),
      height: 46,
      color: VelaColors.bg,
      child: ListenableBuilder(
        listenable: ctrl,
        builder: (context, _) {
          return SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 7),
            child: Row(
              children: [
                for (final t in kAdminFlatTabs)
                  Padding(
                    padding: const EdgeInsets.only(right: 6),
                    child: InkWell(
                      key: adminNavItemKey(t.$1),
                      onTap: () {
                        ctrl.openTab(t.$1);
                        ShellNavigationScope.maybeOf(
                          context,
                        )?.popToRoot(ShellNavigation.adminTabIndex);
                      },
                      borderRadius: BorderRadius.circular(999),
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 12,
                          vertical: 6,
                        ),
                        decoration: BoxDecoration(
                          color: ctrl.currentTab == t.$1
                              ? VelaColors.fg
                              : VelaColors.surface,
                          borderRadius: BorderRadius.circular(999),
                          border: Border.all(
                            color: ctrl.currentTab == t.$1
                                ? VelaColors.fg
                                : VelaColors.line,
                          ),
                        ),
                        child: Text(
                          t.$2,
                          maxLines: 1,
                          style: TextStyle(
                            fontSize: 12,
                            color: ctrl.currentTab == t.$1
                                ? VelaColors.bg
                                : VelaColors.muted,
                          ),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          );
        },
      ),
    );
  }
}
