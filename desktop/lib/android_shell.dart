import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';

import 'api.dart';
import 'config.dart';
import 'library_scope.dart';
import 'pages/folders_page.dart';
import 'pages/home_page.dart';
import 'pages/search_page.dart';
import 'pages/settings_page.dart';
import 'shell_navigation.dart';
import 'shell_parts.dart';
import 'task_dock.dart';
import 'updater/update_controller.dart';
import 'updater/update_installer.dart';
import 'theme.dart';
import 'widgets.dart';

/// Android tablet shell, connect mode only (no bundled server).
///
/// Two layouts (plan §4.1): ≥ 900dp keeps the shared library rail on the
/// left with the tabs in the top bar; < 900dp drops the rail for a top
/// library strip and moves the tabs to a bottom navigation bar. The admin
/// tab is not exposed in the first release (browser-only); `ShellNavigation`
/// still has five tab ids so the shared pages keep working unchanged.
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
  ApiClient? _api;
  LibraryScope? _scope;
  String _scopeSig = '';
  String? _error;
  bool _starting = true;
  // 顶栏图标可把左侧媒体库栏整个隐藏（宽屏布局）；窄屏没有左侧栏，无此按钮。
  bool _railHidden = false;
  // Online update (stage 4). The controller picks the APK installer by
  // itself from the shell switch; the host carries real no-op semantics
  // because the Android installer never consumes them (the system
  // replaces the package, this process does not close itself).
  late final UpdateController _updateController = UpdateController();
  static final UpdateInstallHost _updateHost = UpdateInstallHost(
    mode: 'connect',
    prepareForUpdate: () async => true,
    closeWindow: () async {},
    isSyncRunning: () async => false,
  );

  @override
  void initState() {
    super.initState();
    _shellNav.addListener(_onNavChanged);
    unawaited(_updateController.initialize());
    _start();
  }

  @override
  void dispose() {
    _shellNav.removeListener(_onNavChanged);
    _shellNav.dispose();
    _updateController.dispose();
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
      // 打开软件固定停在「首页 + 只选影视库」，不跟随上次的库选择。
      scope.selectStartupLibrary();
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

  /// Admin is browser-only on Android: the task dock and the settings page
  /// both land on `<base>/admin` in the system browser.
  Future<void> _openAdminInBrowser() async {
    final ok = await launchUrl(
      Uri.parse('${widget.config.effectiveBase}/admin'),
      mode: LaunchMode.externalApplication,
    );
    if (!ok && mounted) {
      showSnack(context, '无法打开浏览器');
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
      // No in-app admin on Android; tab 3 is never selected here.
      4 => SettingsPage(
        api: api,
        config: widget.config,
        onResetConfig: widget.onResetConfig,
        updateController: _updateController,
        updateHost: _updateHost,
        // No in-app admin on Android; tab 3 is never selected here.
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
        child: Focus(
          canRequestFocus: false,
          onKeyEvent: _onShellKeyEvent,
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
                          // Tabs live in the top bar only when there is no
                          // bottom navigation (wide layout).
                          showTabs: !_isNarrow(context),
                          onTab: _shellNav.selectTab,
                          railHidden: _railHidden,
                          onToggleRail: _isNarrow(context)
                              ? null
                              : () =>
                                    setState(() => _railHidden = !_railHidden),
                        ),
                      ),
                      Expanded(
                        child: LayoutBuilder(
                          builder: (context, constraints) {
                            // Same breakpoint as the top bar / bottom bar
                            // decision (_isNarrow).
                            final narrow = _isNarrow(context);
                            if (!narrow) {
                              return Row(
                                children: [
                                  // 顶栏图标可把左侧媒体库栏整个隐藏（不是折叠成
                                  // 窄图标栏）：隐藏后内容区占满全宽。
                                  if (!_railHidden) ...[
                                    velaSelectionArea(
                                      KeyedSubtree(
                                        key: const ValueKey(
                                          'library-side-rail',
                                        ),
                                        child: SideLibraryRail(
                                          scope: scope,
                                          expanded: true,
                                        ),
                                      ),
                                    ),
                                    const VerticalDivider(
                                      width: 1,
                                      thickness: 1,
                                      color: VelaColors.line,
                                    ),
                                  ],
                                  Expanded(child: _tabStacks(api, scope)),
                                ],
                              );
                            }
                            return Column(
                              children: [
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
                      onOpenTasks: _openAdminInBrowser,
                      onJobFinished: () => unawaited(scope.load()),
                    ),
                  ),
                ],
              ),
              bottomNavigationBar: _isNarrow(context)
                  ? ShellBottomNav(
                      tab: _shellNav.currentTab,
                      tabs: ShellNavigation.tabsWithoutAdmin,
                      onTab: _shellNav.selectTab,
                    )
                  : null,
            ),
          ),
        ),
      ),
    );
  }

  /// Esc = 返回：先让页面内模式（多选）拦，再回退到「顶部有返回箭头 =
  /// 返回」（弹窗开着时先关弹窗，与顶部返回箭头一致）。
  KeyEventResult _onShellKeyEvent(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    if (event.logicalKey != LogicalKeyboardKey.escape) {
      return KeyEventResult.ignored;
    }
    if (hasOpenAppDialog) {
      dismissOpenAppDialogs();
      return KeyEventResult.handled;
    }
    return _shellNav.handleEscape()
        ? KeyEventResult.handled
        : KeyEventResult.ignored;
  }

  /// Wide = the rail is on the side and the tabs sit in the top bar;
  /// narrow = rail on top, tabs at the bottom. Threshold mirrors the
  /// Windows shell's 900dp rail breakpoint.
  bool _isNarrow(BuildContext context) =>
      MediaQuery.sizeOf(context).width < 900;
}

/// Compact top bar: brand, back (when the stack can pop), and the tab strip
/// on wide layouts. No window chrome.
class _AndroidTopBar extends StatelessWidget {
  const _AndroidTopBar({
    required this.tab,
    required this.canPop,
    required this.onBack,
    required this.showTabs,
    required this.onTab,
    required this.railHidden,
    this.onToggleRail,
  });

  final int tab;
  final bool canPop;
  final Future<bool> Function() onBack;
  final bool showTabs;
  final ValueChanged<int> onTab;
  final bool railHidden;

  /// 宽屏才有左侧媒体库栏；窄屏传 null（不显示按钮）。
  final VoidCallback? onToggleRail;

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
          if (onToggleRail != null)
            IconButton(
              key: const ValueKey('android-rail-toggle'),
              onPressed: onToggleRail,
              icon: const Icon(
                Icons.view_sidebar,
                size: 20,
                color: VelaColors.muted,
              ),
              tooltip: railHidden ? '显示媒体库' : '隐藏媒体库',
              visualDensity: VisualDensity.compact,
              constraints: const BoxConstraints.tightFor(width: 36, height: 36),
              padding: EdgeInsets.zero,
            ),
          const Text(
            'VELA',
            style: TextStyle(
              fontSize: 15,
              fontWeight: FontWeight.w800,
              letterSpacing: 2.5,
              color: VelaColors.fg,
            ),
          ),
          const SizedBox(width: 20),
          if (showTabs)
            ShellTabBar(
              tab: tab,
              tabs: ShellNavigation.tabsWithoutAdmin,
              onTab: onTab,
            ),
        ],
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
    // The address may have been edited while ping was in flight; only
    // publish the result if it is still the one we tested.
    if (!mounted || AppConfig.normalizeUrl(_urlCtrl.text) != url) return;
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
                      if (_ok || _message != null || _testing) {
                        setState(() {
                          _ok = false;
                          _message = null;
                          _testing = false;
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
