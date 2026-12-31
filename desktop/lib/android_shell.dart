import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'api.dart';
import 'config.dart';
import 'library_scope.dart';
import 'pages/admin_nav.dart';
import 'pages/admin_page.dart';
import 'pages/folders_page.dart';
import 'pages/home_page.dart';
import 'pages/search_page.dart';
import 'pages/settings_page.dart';
import 'shell_navigation.dart';
import 'shell_parts.dart';
import 'sync_controller.dart';
import 'task_dock.dart';
import 'theme.dart';
import 'widgets.dart';

/// Android tablet shell. Connect mode only (no bundled server): a compact
/// top bar with back navigation, the shared library rail on wide screens and
/// a bottom navigation bar on narrow ones, plus the hardware/gesture back
/// button mapped to the current tab's stack. Pages and ShellNavigation are
/// the same ones the Windows shell uses.
class AndroidShell extends StatefulWidget {
  const AndroidShell({
    super.key,
    required this.config,
    required this.onResetConfig,
  });

  final AppConfig config;
  final Future<void> Function() onResetConfig;

  @override
  State<AndroidShell> createState() => _AndroidShellState();
}

class _AndroidShellState extends State<AndroidShell> {
  late final ShellNavigation _shellNav = ShellNavigation();
  late final AdminNavController _adminNav = AdminNavController();
  late final SyncController _syncController = SyncController();
  ApiClient? _api;
  LibraryScope? _scope;
  String _scopeSig = '';
  String? _error;
  bool _starting = true;

  @override
  void initState() {
    super.initState();
    _shellNav.addListener(_onNavChanged);
    _start();
  }

  @override
  void dispose() {
    _syncController.dispose();
    _shellNav.removeListener(_onNavChanged);
    _shellNav.dispose();
    _adminNav.dispose();
    _scope?.removeListener(_onScopeChangedForStacks);
    _scope?.dispose();
    _api?.close();
    super.dispose();
  }

  void _onNavChanged() {
    if (mounted) setState(() {});
  }

  String _scopeSignature(LibraryScope scope) {
    if (scope.isNone) return 'none';
    final selected = scope.selected.toList()..sort();
    return selected.join(',');
  }

  // Same rule as the Windows shell: a library selection change pops the
  // browsing tabs back to their roots (the open detail pages belong to the
  // old library context), except an actor/tag page that refetches on its own.
  void _onScopeChangedForStacks() {
    final scope = _scope;
    if (scope == null) return;
    final sig = _scopeSignature(scope);
    if (sig == _scopeSig) return;
    _scopeSig = sig;
    for (final tab in const [0, 1, 2]) {
      if (_shellNav.topRouteNamed(tab, 'entity')) continue;
      _shellNav.popToRoot(tab);
    }
  }

  Future<void> _start() async {
    setState(() {
      _starting = true;
      _error = null;
    });
    try {
      final base = widget.config.effectiveBase;
      final api = ApiClient(base);
      if (!await api.ping()) {
        api.close();
        throw ApiException(0, '服务器无响应：$base');
      }
      final scope = LibraryScope(api);
      await scope.load();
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
    } catch (e) {
      if (mounted) {
        setState(() {
          _error = friendlyError(e);
          _starting = false;
        });
      }
    }
  }

  /// Hardware/gesture back: dismiss an open dialog first, then pop the
  /// current tab's stack; at a root the system handles exit itself.
  Future<bool> _onBack() async {
    if (hasOpenAppDialog) {
      dismissOpenAppDialogs();
      return false;
    }
    if (_shellNav.canPopCurrent) {
      _shellNav.popCurrent();
      return false;
    }
    return true;
  }

  Widget _tabRoot(int i, ApiClient api, LibraryScope scope) {
    return switch (i) {
      0 => HomePage(api: api, scope: scope),
      1 => FoldersPage(api: api, scope: scope),
      2 => SearchPage(api: api, scope: scope),
      3 => AdminPage(
        api: api,
        active: _shellNav.currentTab == ShellNavigation.adminTabIndex,
        syncController: _syncController,
      ),
      4 => SettingsPage(
        api: api,
        config: widget.config,
        onResetConfig: widget.onResetConfig,
        // Stage 4 (online update) is not built for Android yet: no
        // update section, so the Windows installer path is never
        // reachable from this shell. Admin is browser-only here.
        hasAdminTab: false,
      ),
      _ => const SizedBox.shrink(),
    };
  }

  Widget _tabStacks(ApiClient api, LibraryScope scope) {
    return IndexedStack(
      index: _shellNav.currentTab,
      children: [
        for (var i = 0; i < ShellNavigation.tabCount; i++)
          _shellNav.isVisited(i)
              ? TabVisibilityScope(
                  visible: _shellNav.currentTab == i,
                  child: TickerMode(
                    enabled: _shellNav.currentTab == i,
                    child: Navigator(
                      key: _shellNav.tabNavKey(i),
                      observers: [
                        _shellNav.routeObserver(i),
                        _shellNav.stackObserver(i),
                      ],
                      onGenerateRoute: (settings) => MaterialPageRoute<void>(
                        settings: settings,
                        builder: (_) =>
                            velaSelectionArea(_tabRoot(i, api, scope)),
                      ),
                    ),
                  ),
                )
              : const SizedBox.shrink(),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    if (_starting || _error != null) {
      return Scaffold(
        body: SafeArea(
          child: Center(
            child: _error != null
                ? Padding(
                    padding: const EdgeInsets.all(32),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const Icon(
                          Icons.cloud_off,
                          size: 40,
                          color: VelaColors.muted,
                        ),
                        const SizedBox(height: 12),
                        Text(
                          _error!,
                          textAlign: TextAlign.center,
                          style: const TextStyle(
                            color: VelaColors.muted,
                            fontSize: 13,
                          ),
                        ),
                        const SizedBox(height: 16),
                        Wrap(
                          spacing: 12,
                          alignment: WrapAlignment.center,
                          children: [
                            FilledButton(
                              onPressed: _start,
                              child: const Text('重试'),
                            ),
                            OutlinedButton(
                              onPressed: widget.onResetConfig,
                              child: const Text('更换服务器'),
                            ),
                          ],
                        ),
                      ],
                    ),
                  )
                : Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const CircularProgressIndicator(),
                      const SizedBox(height: 16),
                      Text(
                        '正在连接 ${widget.config.effectiveBase} …',
                        style: const TextStyle(
                          color: VelaColors.muted,
                          fontSize: 13,
                        ),
                      ),
                    ],
                  ),
          ),
        ),
      );
    }
    final api = _api!;
    final scope = _scope!;
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) async {
        if (didPop) return;
        final exit = await _onBack();
        // Root of the tab stack: let the system finish the back gesture
        // (moves the app to background / finishes the activity). Calling
        // Navigator.maybePop() here would re-enter this callback on the same
        // doNotPop route and spin forever.
        if (exit && mounted) unawaited(SystemNavigator.pop());
      },
      child: ShellNavigationScope(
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
                      SafeArea(
                        bottom: false,
                        child: _AndroidTopBar(
                          tab: _shellNav.currentTab,
                          canPop: _shellNav.canPopCurrent,
                          onBack: _onBack,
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
                                    const SideAdminRail()
                                  else
                                    KeyedSubtree(
                                      key: const ValueKey('library-side-rail'),
                                      child: velaSelectionArea(
                                        SideLibraryRail(
                                          scope: scope,
                                          expanded: true,
                                          // No collapse on Android: wide
                                          // screens keep the rail fixed.
                                        ),
                                      ),
                                    ),
                                  const VerticalDivider(
                                    width: 1,
                                    thickness: 1,
                                    color: VelaColors.line,
                                  ),
                                  Expanded(child: _tabStacks(api, scope)),
                                ],
                              );
                            }
                            return Column(
                              children: [
                                if (_shellNav.currentTab ==
                                    ShellNavigation.adminTabIndex)
                                  velaSelectionArea(const TopAdminRail())
                                else
                                  velaSelectionArea(
                                    KeyedSubtree(
                                      key: const ValueKey('library-top-rail'),
                                      child: LibraryRail(scope: scope),
                                    ),
                                  ),
                                const Divider(
                                  height: 1,
                                  color: VelaColors.line,
                                ),
                                Expanded(child: _tabStacks(api, scope)),
                              ],
                            );
                          },
                        ),
                      ),
                    ],
                  ),
                  Positioned(
                    right: 16,
                    bottom: 88,
                    child: TaskDock(
                      api: api,
                      onOpenTasks: () {
                        _adminNav.openTab('jobs');
                        _shellNav.selectTab(ShellNavigation.adminTabIndex);
                      },
                      onJobFinished: () => unawaited(scope.load()),
                    ),
                  ),
                ],
              ),
              bottomNavigationBar: _BottomNav(
                tab: _shellNav.currentTab,
                onTab: _shellNav.selectTab,
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Compact top bar: back (when the stack can pop) + brand. No window chrome.
class _AndroidTopBar extends StatelessWidget {
  const _AndroidTopBar({
    required this.tab,
    required this.canPop,
    required this.onBack,
  });

  final int tab;
  final bool canPop;
  final Future<bool> Function() onBack;

  @override
  Widget build(BuildContext context) {
    return Container(
      height: velaTopBarHeight,
      padding: const EdgeInsets.symmetric(horizontal: 12),
      decoration: const BoxDecoration(
        color: VelaColors.bg,
        border: Border(bottom: BorderSide(color: VelaColors.line)),
      ),
      child: Row(
        children: [
          if (canPop)
            VelaBackButton(onPressed: () => unawaited(onBack()))
          else
            const SizedBox(width: 40),
          const Text(
            'VELA',
            style: TextStyle(
              fontSize: 15,
              fontWeight: FontWeight.w800,
              letterSpacing: 2.5,
              color: VelaColors.fg,
            ),
          ),
        ],
      ),
    );
  }
}

/// Bottom navigation for narrow screens; mirrors the Windows top-bar tabs.
class _BottomNav extends StatelessWidget {
  const _BottomNav({required this.tab, required this.onTab});

  final int tab;
  final ValueChanged<int> onTab;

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
      decoration: const BoxDecoration(
        color: VelaColors.bg,
        border: Border(top: BorderSide(color: VelaColors.line)),
      ),
      child: SafeArea(
        top: false,
        child: SizedBox(
          height: 56,
          child: Row(
            children: [
              for (var i = 0; i < _tabs.length; i++)
                Expanded(
                  child: InkWell(
                    key: shellTabButtonKey(i),
                    onTap: () => onTab(i),
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        Icon(
                          _tabs[i].$1,
                          size: 22,
                          color: tab == i ? VelaColors.fg : VelaColors.muted,
                        ),
                        const SizedBox(height: 2),
                        Text(
                          _tabs[i].$2,
                          style: TextStyle(
                            fontSize: 11,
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
            ],
          ),
        ),
      ),
    );
  }
}

/// First-run page: server address only (connect mode is the only mode on Android).
class AndroidSetupPage extends StatefulWidget {
  const AndroidSetupPage({super.key, required this.onReady});

  final Future<void> Function(AppConfig config) onReady;

  @override
  State<AndroidSetupPage> createState() => _AndroidSetupPageState();
}

class _AndroidSetupPageState extends State<AndroidSetupPage> {
  final _urlCtrl = TextEditingController();
  bool _testing = false;
  String? _message;
  bool _ok = false;

  @override
  void dispose() {
    _urlCtrl.dispose();
    super.dispose();
  }

  Future<void> _test() async {
    final url = AppConfig.normalizeUrl(_urlCtrl.text);
    if (url.isEmpty) {
      setState(() {
        _ok = false;
        _message = '请先填写服务器地址';
      });
      return;
    }
    setState(() {
      _testing = true;
      _message = null;
    });
    final api = ApiClient(url);
    final ok = await api.ping();
    api.close();
    if (!mounted) return;
    setState(() {
      _testing = false;
      _ok = ok;
      _message = ok ? '连接成功' : '连接失败，请检查地址、端口和局域网';
    });
  }

  Future<void> _enter() async {
    final url = AppConfig.normalizeUrl(_urlCtrl.text);
    if (url.isEmpty) {
      setState(() {
        _ok = false;
        _message = '请先填写服务器地址';
      });
      return;
    }
    await widget.onReady(AppConfig(mode: AppMode.connect, baseUrl: url));
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 520),
            child: Padding(
              padding: const EdgeInsets.all(32),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text(
                    'VELA',
                    style: TextStyle(
                      fontSize: 28,
                      fontWeight: FontWeight.w800,
                      letterSpacing: 4,
                      color: VelaColors.fg,
                    ),
                  ),
                  const SizedBox(height: 8),
                  const Text(
                    '连接 Vela 服务器',
                    style: TextStyle(fontSize: 16, color: VelaColors.fg),
                  ),
                  const SizedBox(height: 24),
                  const Text(
                    '服务器地址',
                    style: TextStyle(fontSize: 13, color: VelaColors.muted),
                  ),
                  const SizedBox(height: 8),
                  TextField(
                    controller: _urlCtrl,
                    keyboardType: TextInputType.url,
                    autocorrect: false,
                    style: const TextStyle(color: VelaColors.fg, fontSize: 14),
                    decoration: const InputDecoration(
                      hintText: 'http://192.168.1.10:7788',
                    ),
                    // A tested address must not stay "tested" once edited.
                    onChanged: (_) {
                      if (_ok || _message != null) {
                        setState(() {
                          _ok = false;
                          _message = null;
                        });
                      }
                    },
                    onSubmitted: (_) => _test(),
                  ),
                  const SizedBox(height: 16),
                  Wrap(
                    spacing: 12,
                    runSpacing: 12,
                    children: [
                      OutlinedButton(
                        onPressed: _testing ? null : _test,
                        child: Text(_testing ? '测试中…' : '测试连接'),
                      ),
                      FilledButton(
                        style: FilledButton.styleFrom(
                          backgroundColor: VelaColors.accent,
                        ),
                        onPressed: _ok ? _enter : null,
                        child: const Text('进入'),
                      ),
                    ],
                  ),
                  if (_message != null) ...[
                    const SizedBox(height: 12),
                    Text(
                      _message!,
                      style: TextStyle(
                        fontSize: 13,
                        color: _ok ? VelaColors.fg : VelaColors.accent,
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
