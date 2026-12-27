import 'package:flutter/material.dart';

/// 全应用共享的路由观察者：页面被新的 PageRoute 盖住时通知 RouteAware
/// （只关心 PageRoute；对话框等 PopupRoute 不触发，避免弹窗误暂停播放）。
final RouteObserver<PageRoute<dynamic>> velaRouteObserver =
    RouteObserver<PageRoute<dynamic>>();
