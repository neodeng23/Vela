import 'package:flutter/widgets.dart';

/// Top-level shell navigation state: which tab is visible and one independent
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

  void popToRoot(int index) {
    tabNavigator(index)?.popUntil((r) => r.isFirst);
  }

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

  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) =>
      owner._scheduleStackCheck(index);

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) =>
      owner._scheduleStackCheck(index);

  @override
  void didRemove(Route<dynamic> route, Route<dynamic>? previousRoute) =>
      owner._scheduleStackCheck(index);

  @override
  void didReplace({Route<dynamic>? newRoute, Route<dynamic>? oldRoute}) =>
      owner._scheduleStackCheck(index);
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
