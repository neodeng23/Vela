import 'package:flutter/material.dart';

/// 返回 [context] 所在 Navigator 自己的业务 PageRoute 观察者（若未挂则为 null）。
///
/// 每个 Navigator 持有独立的 RouteObserver 实例，订阅方只订阅宿主 Navigator
/// 上的那个实例，绝不跨 Navigator 共享 observer。
RouteObserver<PageRoute<dynamic>>? pageRouteObserverOf(BuildContext context) {
  final nav = Navigator.maybeOf(context);
  if (nav == null) return null;
  for (final o in nav.widget.observers) {
    if (o is RouteObserver<PageRoute<dynamic>>) return o;
  }
  return null;
}
