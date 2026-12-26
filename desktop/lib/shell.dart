import 'dart:async';

import 'package:flutter/material.dart';
import 'package:window_manager/window_manager.dart';

import 'api.dart';
import 'config.dart';
import 'library_scope.dart';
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
  LibraryScope? _scope;
  String? _error;
  String _status = '';
  bool _starting = true;
  bool _sidebarCollapsed = false;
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
    _scope?.dispose();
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
    final scope = _scope!;
    final pages = IndexedStack(
      index: _tab,
      children: [
        HomePage(api: api, scope: scope),
        SearchPage(api: api, scope: scope),
        SettingsPage(
          api: api,
          config: widget.config,
          onResetConfig: widget.onResetConfig,
        ),
      ],
    );
    return Scaffold(
      body: Column(
        children: [
          _TopBar(
            tab: _tab,
            onTab: (i) => setState(() => _tab = i),
            subtitle: widget.config.isStandalone ? '独立模式' : null,
          ),
          Expanded(
            child: LayoutBuilder(
              builder: (context, constraints) {
                if (constraints.maxWidth >= 900) {
                  return Row(
                    children: [
                      if (_sidebarCollapsed)
                        SizedBox(
                          width: 52,
                          child: _CollapsedLibraryRail(
                            scope: scope,
                            onExpand: () =>
                                setState(() => _sidebarCollapsed = false),
                          ),
                        )
                      else
                        SizedBox(
                          width: 210,
                          child: _LibrarySidebar(
                            scope: scope,
                            onCollapse: () =>
                                setState(() => _sidebarCollapsed = true),
                          ),
                        ),
                      const VerticalDivider(
                        width: 1,
                        thickness: 1,
                        color: VelaColors.line,
                      ),
                      Expanded(child: pages),
                    ],
                  );
                }
                return Column(
                  children: [
                    _LibraryRail(scope: scope),
                    const Divider(height: 1, color: VelaColors.line),
                    Expanded(child: pages),
                  ],
                );
              },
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

String _libraryGlyph(String name) {
  final t = name.trim();
  return t.runes.length <= 3 ? t : String.fromCharCode(t.runes.first);
}

class _CollapsedLibraryRail extends StatelessWidget {
  const _CollapsedLibraryRail({required this.scope, required this.onExpand});

  final LibraryScope scope;
  final VoidCallback onExpand;

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: scope,
      builder: (context, _) {
        return ListView(
          padding: const EdgeInsets.only(top: 12, bottom: 16),
          children: [
            Center(
              child: Tooltip(
                message: '展开媒体库栏',
                child: InkWell(
                  borderRadius: BorderRadius.circular(10),
                  onTap: onExpand,
                  child: Container(
                    width: 40,
                    height: 40,
                    decoration: BoxDecoration(
                      color: VelaColors.surface,
                      borderRadius: BorderRadius.circular(10),
                      border: Border.all(color: VelaColors.line),
                    ),
                    child: const Icon(
                      Icons.keyboard_double_arrow_right,
                      size: 18,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
              ),
            ),
            const SizedBox(height: 8),
            Center(
              child: Container(width: 28, height: 1, color: VelaColors.line),
            ),
            const SizedBox(height: 8),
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
                  child: Center(
                    child: Tooltip(
                      message:
                          '${l.name} · ${l.videoCount} 个视频（'
                          '${scope.contains(l.id) ? '已显示，点击隐藏' : '已隐藏，点击显示'}）',
                      child: InkWell(
                        borderRadius: BorderRadius.circular(10),
                        onTap: () => scope.toggle(l.id),
                        child: Container(
                          width: 40,
                          height: 40,
                          decoration: BoxDecoration(
                            color: scope.contains(l.id)
                                ? VelaColors.accent.withValues(alpha: 0.16)
                                : VelaColors.surface.withValues(alpha: 0.5),
                            borderRadius: BorderRadius.circular(10),
                            border: Border.all(
                              color: scope.contains(l.id)
                                  ? VelaColors.accent.withValues(alpha: 0.6)
                                  : VelaColors.line,
                            ),
                          ),
                          child: Stack(
                            alignment: Alignment.center,
                            children: [
                              Text(
                                _libraryGlyph(l.name),
                                style: TextStyle(
                                  fontSize:
                                      _libraryGlyph(l.name).runes.length >= 3
                                      ? 9
                                      : _libraryGlyph(l.name).runes.length == 2
                                      ? 11
                                      : 13,
                                  fontWeight: FontWeight.w600,
                                  color: scope.contains(l.id)
                                      ? VelaColors.fg
                                      : VelaColors.dim,
                                ),
                              ),
                              if (scope.contains(l.id))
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
                      ),
                    ),
                  ),
                ),
          ],
        );
      },
    );
  }
}

class _LibrarySidebar extends StatelessWidget {
  const _LibrarySidebar({required this.scope, this.onCollapse});

  final LibraryScope scope;
  final VoidCallback? onCollapse;

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: scope,
      builder: (context, _) {
        final total = scope.libraries.fold<int>(0, (n, l) => n + l.videoCount);
        return Container(
          color: VelaColors.bg,
          child: ListView(
            padding: const EdgeInsets.fromLTRB(10, 12, 10, 16),
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(8, 0, 4, 8),
                child: Row(
                  children: [
                    const Text(
                      '媒体库',
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w700,
                        letterSpacing: 1.2,
                        color: VelaColors.dim,
                      ),
                    ),
                    const Spacer(),
                    if (!scope.isAll)
                      InkWell(
                        onTap: scope.clear,
                        borderRadius: BorderRadius.circular(4),
                        child: const Padding(
                          padding: EdgeInsets.symmetric(
                            horizontal: 6,
                            vertical: 2,
                          ),
                          child: Text(
                            '全部',
                            style: TextStyle(
                              fontSize: 11,
                              color: VelaColors.muted,
                            ),
                          ),
                        ),
                      ),
                    if (onCollapse != null)
                      Tooltip(
                        message: '收起媒体库栏',
                        child: InkWell(
                          borderRadius: BorderRadius.circular(4),
                          onTap: onCollapse,
                          child: const Padding(
                            padding: EdgeInsets.all(4),
                            child: Icon(
                              Icons.keyboard_double_arrow_left,
                              size: 15,
                              color: VelaColors.muted,
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
              ),
              _SidebarAllRow(scope: scope),
              const SizedBox(height: 4),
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
                    padding: const EdgeInsets.only(bottom: 2),
                    child: Container(
                      decoration: BoxDecoration(
                        color: scope.contains(l.id)
                            ? VelaColors.surface2
                            : Colors.transparent,
                        borderRadius: BorderRadius.circular(6),
                      ),
                      child: Row(
                        children: [
                          SizedBox(
                            width: 28,
                            height: 30,
                            child: Checkbox(
                              value: scope.contains(l.id),
                              onChanged: (_) => scope.toggle(l.id),
                              visualDensity: VisualDensity.compact,
                              materialTapTargetSize:
                                  MaterialTapTargetSize.shrinkWrap,
                              activeColor: VelaColors.accent,
                              side: const BorderSide(color: VelaColors.dim),
                            ),
                          ),
                          Expanded(
                            child: InkWell(
                              borderRadius: BorderRadius.circular(4),
                              onTap: () => scope.selectOnly(l.id),
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  vertical: 7,
                                ),
                                child: Text(
                                  l.name,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: TextStyle(
                                    fontSize: 13,
                                    color: scope.contains(l.id)
                                        ? VelaColors.fg
                                        : VelaColors.muted,
                                    fontWeight: scope.contains(l.id)
                                        ? FontWeight.w600
                                        : FontWeight.w400,
                                  ),
                                ),
                              ),
                            ),
                          ),
                          Padding(
                            padding: const EdgeInsets.only(right: 6),
                            child: Text(
                              '${l.videoCount}',
                              style: const TextStyle(
                                fontSize: 11,
                                color: VelaColors.dim,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
              const SizedBox(height: 10),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 8),
                child: Text(
                  scope.libraries.isEmpty
                      ? ''
                      : '点名称单库切换 · 勾选框逐个开关 · 共 $total 个视频',
                  style: const TextStyle(
                    fontSize: 10,
                    height: 1.45,
                    color: VelaColors.dim,
                  ),
                ),
              ),
            ],
          ),
        );
      },
    );
  }
}

class _SidebarAllRow extends StatelessWidget {
  const _SidebarAllRow({required this.scope});

  final LibraryScope scope;

  @override
  Widget build(BuildContext context) {
    final active = scope.isAll;
    return InkWell(
      borderRadius: BorderRadius.circular(6),
      onTap: scope.clear,
      child: Container(
        height: 34,
        padding: const EdgeInsets.symmetric(horizontal: 8),
        decoration: BoxDecoration(
          color: active ? VelaColors.surface2 : Colors.transparent,
          borderRadius: BorderRadius.circular(6),
        ),
        child: Row(
          children: [
            Icon(
              Icons.video_library_outlined,
              size: 15,
              color: active ? VelaColors.accent : VelaColors.muted,
            ),
            const SizedBox(width: 7),
            Expanded(
              child: Text(
                '全部媒体库',
                style: TextStyle(
                  fontSize: 13,
                  color: active ? VelaColors.fg : VelaColors.muted,
                  fontWeight: active ? FontWeight.w600 : FontWeight.w400,
                ),
              ),
            ),
            Text(
              '${scope.libraries.length}',
              style: const TextStyle(fontSize: 11, color: VelaColors.dim),
            ),
          ],
        ),
      ),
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
