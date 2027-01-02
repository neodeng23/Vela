import 'package:flutter/material.dart' show Icons;
import 'package:flutter/widgets.dart';

/// Stable key for top-level tab buttons (`shell-tab-0` .. `shell-tab-4`),
/// shared by both shells and the widget tests.
Key shellTabButtonKey(int index) => ValueKey('shell-tab-$index');

/// Top-level navigation state: which tab is visible and one independent
/// Navigator stack (key + RouteObserver + stack observer) per tab.
///
/// Switching tabs never pops another tab's route stack. Detail pages pushed via
/// `Navigator.of(context).push(...)` land on the enclosing tab's Navigator.
class ShellNavigation extends ChangeNotifier {
  ShellNavigation({int initialTab = homeTabIndex}) : _currentTab = initialTab {
    _visitedTabs.add(initialTab);
    for (var i = 0; i < tabCount; i++) {
      _navKeys.add(GlobalKey<NavigatorState>(debugLabel: 'shell-tab-nav-$i'));
      _routeObservers.add(RouteObserver<PageRoute<dynamic>>());
      _stackObservers.add(_TabStackObserver(this, i));
    }
  }

  static const int tabCount = 5;
  static const int homeTabIndex = 0;
  static const int adminTabIndex = 3;

  /// The five top-level tabs, index = tab id. Shared by both shells so the
  /// order / icon / label live in exactly one place.
  static const shellTabs = [
    (Icons.home_outlined, '首页'),
    (Icons.folder_open, '内容'),
    (Icons.search, '搜索'),
    (Icons.dashboard_customize_outlined, '管理'),
    (Icons.settings_outlined, '设置'),
  ];

  /// Tabs a shell exposes. Android's first release has no in-app admin
  /// (browser-only), so its bars skip tab 3 while keeping tab ids stable.
  static const List<int> allTabs = [0, 1, 2, 3, 4];
  static const List<int> tabsWithoutAdmin = [0, 1, 2, 4];

  int _currentTab;
  int get currentTab => _currentTab;

  final Set<int> _visitedTabs = <int>{};
  bool isVisited(int index) => _visitedTabs.contains(index);

  final List<GlobalKey<NavigatorState>> _navKeys = [];
  final List<RouteObserver<PageRoute<dynamic>>> _routeObservers = [];
  final List<NavigatorObserver> _stackObservers = [];
  final Set<int> _canPopTabs = <int>{};
  bool _disposed = false;

  GlobalKey<NavigatorState> tabNavKey(int index) => _navKeys[index];
  NavigatorState? tabNavigator(int index) => _navKeys[index].currentState;
  RouteObserver<PageRoute<dynamic>> routeObserver(int index) =>
      _routeObservers[index];
  NavigatorObserver stackObserver(int index) => _stackObservers[index];

  bool get canPopCurrent => _canPopTabs.contains(_currentTab);

  /// Switch to top-level tab [index] preserving its route stack. Tapping the
  /// already-selected tab pops that tab's own stack back to its root.
  void selectTab(int index) {
    if (index < 0 || index >= tabCount) return;
    if (index == _currentTab) {
      popToRoot(index);
      return;
    }
    _currentTab = index;
    _visitedTabs.add(index);
    notifyListeners();
  }

  /// Switch to the Home tab, popping Home's stack to HomePage and closing
  /// detail pages left on the tab we came from (e.g. SeriesPage breadcrumb
  /// 「首页」 shouldn't leave the old series page stacked under 内容).
  void goHome() {
    final previous = _currentTab;
    final changed = previous != homeTabIndex;
    _currentTab = homeTabIndex;
    _visitedTabs.add(homeTabIndex);
    if (changed) notifyListeners();
    if (previous != homeTabIndex) popToRoot(previous);
    popToRoot(homeTabIndex);
  }

  void popCurrent() {
    tabNavigator(_currentTab)?.maybePop();
  }

  /// Esc 级联：页面内模式（如内容页/演员页的多选）注册的拦截器先跑，返回
  /// true 表示已消费这次 Esc（例如退出多选）；都不吃时回退到「顶部有返回
  /// 箭头 = 返回」——和点顶部返回箭头一样 pop 当前 tab 的栈。
  final List<bool Function()> _escapeHandlers = <bool Function()>[];

  void addEscapeHandler(bool Function() handler) {
    _escapeHandlers.add(handler);
  }

  void removeEscapeHandler(bool Function() handler) {
    _escapeHandlers.remove(handler);
  }

  bool handleEscape() {
    for (final h in _escapeHandlers.reversed.toList()) {
      if (h()) return true;
    }
    if (canPopCurrent) {
      popCurrent();
      return true;
    }
    return false;
  }

  void popToRoot(int index) {
    tabNavigator(index)?.popUntil((r) => r.isFirst);
  }

  /// 该 tab 页面栈栈顶路由的 RouteSettings.name（未命名返回 null）。
  String? topRouteName(int index) {
    final obs = _stackObservers[index];
    if (obs is _TabStackObserver) return obs.topRoute?.settings.name;
    return null;
  }

  bool topRouteNamed(int index, String name) => topRouteName(index) == name;

  /// Replace per-tab keys/observers and drop all stacks (local server restart).
  void resetStacks({int initialTab = homeTabIndex}) {
    for (var i = 0; i < tabCount; i++) {
      _navKeys[i] = GlobalKey<NavigatorState>(debugLabel: 'shell-tab-nav-$i');
      _routeObservers[i] = RouteObserver<PageRoute<dynamic>>();
      _stackObservers[i] = _TabStackObserver(this, i);
    }
    _canPopTabs.clear();
    _visitedTabs
      ..clear()
      ..add(initialTab);
    _currentTab = initialTab;
    notifyListeners();
  }

  void _scheduleStackCheck(int index) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (_disposed) return;
      final can = tabNavigator(index)?.canPop() ?? false;
      final had = _canPopTabs.contains(index);
      if (can == had) return;
      if (can) {
        _canPopTabs.add(index);
      } else {
        _canPopTabs.remove(index);
      }
      if (index == _currentTab) notifyListeners();
    });
  }

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }
}

class _TabStackObserver extends NavigatorObserver {
  _TabStackObserver(this.owner, this.index);

  final ShellNavigation owner;
  final int index;
  final List<Route<dynamic>> _routes = <Route<dynamic>>[];

  Route<dynamic>? get topRoute => _routes.isEmpty ? null : _routes.last;

  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _routes.add(route);
    owner._scheduleStackCheck(index);
  }

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _routes.remove(route);
    owner._scheduleStackCheck(index);
  }

  @override
  void didRemove(Route<dynamic> route, Route<dynamic>? previousRoute) {
    _routes.remove(route);
    owner._scheduleStackCheck(index);
  }

  @override
  void didReplace({Route<dynamic>? newRoute, Route<dynamic>? oldRoute}) {
    final at = oldRoute == null ? -1 : _routes.indexOf(oldRoute);
    if (newRoute != null) {
      if (at >= 0) {
        _routes[at] = newRoute;
      } else {
        _routes.add(newRoute);
      }
    } else if (at >= 0) {
      _routes.removeAt(at);
    }
    owner._scheduleStackCheck(index);
  }
}

/// Exposes [ShellNavigation] to detail pages pushed inside a tab's Navigator
/// (e.g. the breadcrumb "首页" button calls `goHome()`).
class ShellNavigationScope extends InheritedNotifier<ShellNavigation> {
  const ShellNavigationScope({
    super.key,
    required ShellNavigation navigation,
    required super.child,
  }) : super(notifier: navigation);

  /// Lookup without registering a build dependency (for tap handlers).
  static ShellNavigation? maybeOf(BuildContext context) =>
      context.findAncestorWidgetOfExactType<ShellNavigationScope>()?.notifier;
}

/// Tells a tab subtree whether its top-level tab is currently visible.
/// Wraps each tab's Navigator so pushed routes inherit it too.
class TabVisibilityScope extends InheritedWidget {
  const TabVisibilityScope({
    super.key,
    required this.visible,
    required super.child,
  });

  final bool visible;

  /// Registers a dependency so `didChangeDependencies` fires on visibility flip.
  static bool isVisibleOf(BuildContext context) =>
      context
          .dependOnInheritedWidgetOfExactType<TabVisibilityScope>()
          ?.visible ??
      true;

  @override
  bool updateShouldNotify(TabVisibilityScope oldWidget) =>
      visible != oldWidget.visible;
}
