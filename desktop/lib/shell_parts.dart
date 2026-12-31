import 'package:flutter/material.dart';

import 'library_scope.dart';
import 'pages/admin_nav.dart';
import 'shell_navigation.dart';
import 'theme.dart';

/// Shell chrome shared by the Windows window and the Android shell: the
/// left/top library rails and the admin rails. Nothing here touches
/// window_manager — platform differences stay in `platform_shell.dart`.

String libraryGlyph(String name) {
  final t = name.trim();
  return t.runes.length <= 3 ? t : String.fromCharCode(t.runes.first);
}

class RailButton extends StatelessWidget {
  const RailButton({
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
    final glyph = libraryGlyph(l.name);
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

class SideLibraryRail extends StatefulWidget {
  const SideLibraryRail({
    required this.scope,
    required this.expanded,
    this.onToggleExpand,
  });

  final LibraryScope scope;
  final bool expanded;

  /// Null on platforms without a collapsible rail (Android): the collapse
  /// button is then not rendered at all instead of being a dead control.
  final VoidCallback? onToggleExpand;

  @override
  State<SideLibraryRail> createState() => SideLibraryRailState();
}

class SideLibraryRailState extends State<SideLibraryRail> {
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
              if (widget.onToggleExpand != null) ...[
                RailButton(
                  expanded: expanded,
                  height: 40,
                  onTap: widget.onToggleExpand!,
                  background: VelaColors.surface,
                  borderColor: VelaColors.line,
                  child: Padding(
                    padding: EdgeInsets.symmetric(
                      horizontal: expanded ? 12 : 0,
                    ),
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
              ],
              Container(
                height: 1,
                margin: EdgeInsets.symmetric(horizontal: expanded ? 0 : 6),
                color: VelaColors.line,
              ),
              const SizedBox(height: 8),
              // 两个按键常驻（不按条件消失）：双击媒体库时第一下会改状态，若按键随
              // 状态出现/消失，下面的列表会整体位移，双击的第二下就点到别的行。
              // 不可用时置灰禁用（onTap: null）。
              RailButton(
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
              RailButton(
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
                        final glyph = libraryGlyph(l.name);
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
                          child: RailButton(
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

class LibraryRail extends StatelessWidget {
  const LibraryRail({required this.scope});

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
                RailChip(label: '全部', active: scope.isAll, onName: scope.clear),
                for (final l in scope.libraries) ...[
                  const SizedBox(width: 6),
                  RailChip(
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

class RailChip extends StatelessWidget {
  const RailChip({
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

class SideAdminRail extends StatelessWidget {
  const SideAdminRail();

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

class TopAdminRail extends StatelessWidget {
  const TopAdminRail();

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

/// Horizontal tab strip for a shell's top bar (Windows always; Android on
/// wide screens). Renders only [tabs] — Android omits the admin tab — while
/// keeping `shellTabButtonKey(tabId)` stable.
class ShellTabBar extends StatelessWidget {
  const ShellTabBar({
    super.key,
    required this.tab,
    required this.tabs,
    required this.onTab,
  });

  final int tab;
  final List<int> tabs;
  final ValueChanged<int> onTab;

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        for (final i in tabs)
          Padding(
            padding: const EdgeInsets.only(right: 4),
            child: InkWell(
              key: shellTabButtonKey(i),
              borderRadius: BorderRadius.circular(6),
              onTap: () => onTab(i),
              child: Container(
                padding: const EdgeInsets.symmetric(
                  horizontal: 12,
                  vertical: 8,
                ),
                decoration: BoxDecoration(
                  color: tab == i ? VelaColors.surface2 : Colors.transparent,
                  borderRadius: BorderRadius.circular(6),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(
                      ShellNavigation.shellTabs[i].$1,
                      size: 17,
                      color: tab == i ? VelaColors.fg : VelaColors.muted,
                    ),
                    const SizedBox(width: 6),
                    Text(
                      ShellNavigation.shellTabs[i].$2,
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
      ],
    );
  }
}

/// Bottom navigation for narrow Android screens. Same tabs as the top bar
/// on wide screens; `shellTabButtonKey` is shared so tests address either.
class ShellBottomNav extends StatelessWidget {
  const ShellBottomNav({
    super.key,
    required this.tab,
    required this.tabs,
    required this.onTab,
  });

  final int tab;
  final List<int> tabs;
  final ValueChanged<int> onTab;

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
              for (final i in tabs)
                Expanded(
                  child: InkWell(
                    key: shellTabButtonKey(i),
                    onTap: () => onTab(i),
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        Icon(
                          ShellNavigation.shellTabs[i].$1,
                          size: 22,
                          color: tab == i ? VelaColors.fg : VelaColors.muted,
                        ),
                        const SizedBox(height: 2),
                        Text(
                          ShellNavigation.shellTabs[i].$2,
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
