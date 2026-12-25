import 'dart:async';

import 'package:flutter/material.dart';
import 'package:window_manager/window_manager.dart';

import 'api.dart';
import 'config.dart';
import 'pages/home_page.dart';
import 'pages/search_page.dart';
import 'pages/settings_page.dart';
import 'standalone.dart';
import 'theme.dart';
import 'widgets.dart';

/// Closes the bundled server (if we started it) before the window dies.
class _CloseGuard extends WindowListener {
  @override
  void onWindowClose() {
    unawaited(_shutdown());
  }

  Future<void> _shutdown() async {
    await StandaloneServer.stop();
    await windowManager.destroy();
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

class _ShellPageState extends State<ShellPage> {
  final _closeGuard = _CloseGuard();
  ApiClient? _api;
  String? _error;
  String _status = '';
  bool _starting = true;
  int _tab = 0;

  @override
  void initState() {
    super.initState();
    windowManager.addListener(_closeGuard);
    unawaited(windowManager.setPreventClose(true));
    _start();
  }

  @override
  void dispose() {
    windowManager.removeListener(_closeGuard);
    unawaited(windowManager.setPreventClose(false));
    _api?.close();
    super.dispose();
  }

  Future<void> _start() async {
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
      }
      final api = ApiClient(base);
      if (!await api.ping()) {
        api.close();
        throw ApiException(0, '服务器无响应：$base');
      }
      if (!mounted) {
        api.close();
        return;
      }
      setState(() {
        _api = api;
        _starting = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _error = friendlyError(e);
          _starting = false;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_starting || _error != null) {
      return Scaffold(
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
      );
    }
    final api = _api!;
    return Scaffold(
      body: Column(
        children: [
          _TopBar(
            tab: _tab,
            onTab: (i) => setState(() => _tab = i),
            subtitle: widget.config.isStandalone ? '独立模式' : null,
          ),
          Expanded(
            child: IndexedStack(
              index: _tab,
              children: [
                HomePage(api: api),
                SearchPage(api: api),
                SettingsPage(
                  api: api,
                  config: widget.config,
                  onResetConfig: widget.onResetConfig,
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _TopBar extends StatelessWidget {
  const _TopBar({required this.tab, required this.onTab, this.subtitle});

  final int tab;
  final ValueChanged<int>? onTab;
  final String? subtitle;

  static const _tabs = [
    (Icons.home_outlined, '首页'),
    (Icons.search, '搜索'),
    (Icons.settings_outlined, '设置'),
  ];

  @override
  Widget build(BuildContext context) {
    return Container(
      height: 48,
      decoration: const BoxDecoration(
        color: VelaColors.bg,
        border: Border(bottom: BorderSide(color: VelaColors.line)),
      ),
      child: Row(
        children: [
          Expanded(
            child: DragToMoveArea(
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
                  const SizedBox(width: 24),
                  if (onTab != null)
                    for (var i = 0; i < _tabs.length; i++)
                      Padding(
                        padding: const EdgeInsets.only(right: 4),
                        child: InkWell(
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
                                  color: tab == i
                                      ? VelaColors.fg
                                      : VelaColors.muted,
                                ),
                                const SizedBox(width: 6),
                                Text(
                                  _tabs[i].$2,
                                  style: TextStyle(
                                    fontSize: 13,
                                    color: tab == i
                                        ? VelaColors.fg
                                        : VelaColors.muted,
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
                        style: const TextStyle(
                          fontSize: 12,
                          color: VelaColors.dim,
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
          const WindowControls(),
        ],
      ),
    );
  }
}
