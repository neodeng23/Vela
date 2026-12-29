import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api.dart';
import '../models.dart';
import '../sync_controller.dart';
import '../theme.dart';
import '../widgets.dart';
import 'entity_page.dart';
import 'library_page.dart';

part 'admin/overview_tab.dart';
part 'admin/libraries_tab.dart';
part 'admin/unmatched_tab.dart';
part 'admin/duplicates_tab.dart';
part 'admin/organize_tab.dart';
part 'admin/invalid_tab.dart';
part 'admin/people_tab.dart';
part 'admin/tags_tab.dart';
part 'admin/jobs_tab.dart';
part 'admin/scrape_tab.dart';
part 'admin/account_tab.dart';
part 'admin/settings_tab.dart';
part 'admin/logs_tab.dart';

class AdminPage extends StatefulWidget {
  const AdminPage({
    super.key,
    required this.api,
    required this.syncController,
    this.onRestartLocalServer,
    this.active = true,
    this.initialTab = 'overview',
    this.initialUnmatchedLibrary = 0,
  });
  final ApiClient api;
  final SyncController syncController;

  /// 直接落到某个管理页（如媒体库页的「未匹配」点进来 → unmatched + 库过滤）。
  final String initialTab;
  final int initialUnmatchedLibrary;

  /// Standalone mode only: stop + respawn the bundled server (applies a pulled
  /// data snapshot). Null in connect mode, which hides the pull section.
  final Future<void> Function()? onRestartLocalServer;

  /// Whether this page is the visible Shell tab. The Shell keeps every page
  /// alive in an IndexedStack, so tabs that poll (日志) need to know when
  /// they are off screen and pause.
  final bool active;

  @override
  State<AdminPage> createState() => _AdminPageState();
}

class _AdminPageState extends State<AdminPage> {
  late String _tab = widget.initialTab;
  late int _unmatchedLib = widget.initialUnmatchedLibrary;

  // 分组导航与网页版管理控制台一致（web/src/pages/Admin.tsx 的 NAV）：首选左栏，
  // 窗口窄（<720）退化成顶部胶囊行。
  static const _nav = <(String, List<(String, String, IconData)>)>[
    ('总览', [('overview', '仪表盘', Icons.dashboard_outlined)]),
    (
      '内容',
      [
        ('libraries', '媒体库', Icons.video_library_outlined),
        ('unmatched', '未匹配', Icons.error_outline),
        ('duplicates', '重复媒体', Icons.copy_outlined),
        ('organize', '整理', Icons.folder_open_outlined),
        ('invalid', '无效媒体', Icons.broken_image_outlined),
        ('people', '演员', Icons.people_outline),
        ('tags', '标签', Icons.sell_outlined),
      ],
    ),
    (
      '任务与刮削',
      [
        ('jobs', '任务中心', Icons.task_alt),
        ('scrape', '刮削源', Icons.storage_outlined),
      ],
    ),
    (
      '系统',
      [
        ('account', '115 账号', Icons.account_circle_outlined),
        ('settings', '服务端设置', Icons.settings_outlined),
        ('logs', '日志', Icons.article_outlined),
      ],
    ),
  ];

  static final List<(String, String, IconData)> _tabs = [
    for (final g in _nav) ...g.$2,
  ];

  Widget _body() {
    return switch (_tab) {
      'overview' => _OverviewTab(
        api: widget.api,
        onNavigate: (t) => setState(() => _tab = t),
      ),
      'libraries' => _LibrariesTab(
        api: widget.api,
        onOpenUnmatched: (libId) => setState(() {
          _tab = 'unmatched';
          _unmatchedLib = libId;
        }),
      ),
      'unmatched' => _UnmatchedTab(
        key: ValueKey('unmatched-$_unmatchedLib'),
        api: widget.api,
        initialLibraryId: _unmatchedLib,
      ),
      'duplicates' => _DuplicatesTab(api: widget.api),
      'organize' => _OrganizeTab(api: widget.api),
      'invalid' => _InvalidTab(api: widget.api),
      'people' => _PeopleTab(api: widget.api),
      'tags' => _TagsTab(api: widget.api),
      'jobs' => _JobsTab(api: widget.api),
      'scrape' => _ScrapeTab(api: widget.api),
      'account' => _AccountTab(api: widget.api),
      'settings' => _SettingsTab(
        api: widget.api,
        syncController: widget.syncController,
        onRestartLocalServer: widget.onRestartLocalServer,
      ),
      'logs' => _LogsTab(api: widget.api, active: widget.active),
      _ => const SizedBox.shrink(),
    };
  }

  Widget _navItem((String, String, IconData) t) {
    final active = _tab == t.$1;
    return Padding(
      padding: const EdgeInsets.only(bottom: 2),
      child: InkWell(
        onTap: () => setState(() => _tab = t.$1),
        borderRadius: BorderRadius.circular(8),
        child: Container(
          height: 36,
          padding: const EdgeInsets.symmetric(horizontal: 10),
          decoration: BoxDecoration(
            color: active ? VelaColors.fg.withValues(alpha: 0.08) : null,
            borderRadius: BorderRadius.circular(8),
          ),
          child: Row(
            children: [
              Icon(
                t.$3,
                size: 17,
                color: active ? VelaColors.accent : VelaColors.muted,
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  t.$2,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 13,
                    fontWeight: active ? FontWeight.w600 : FontWeight.w400,
                    color: active ? VelaColors.fg : VelaColors.muted,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _pill((String, String, IconData) t) {
    final active = _tab == t.$1;
    return InkWell(
      onTap: () => setState(() => _tab = t.$1),
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
        decoration: BoxDecoration(
          color: active ? VelaColors.fg : VelaColors.surface,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(color: active ? VelaColors.fg : VelaColors.line),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              t.$3,
              size: 15,
              color: active ? VelaColors.bg : VelaColors.muted,
            ),
            const SizedBox(width: 6),
            Text(
              t.$2,
              style: TextStyle(
                fontSize: 12,
                color: active ? VelaColors.bg : VelaColors.muted,
                fontWeight: active ? FontWeight.w600 : FontWeight.w400,
              ),
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        if (constraints.maxWidth < 720) {
          return Column(
            children: [
              Container(
                padding: const EdgeInsets.fromLTRB(24, 14, 24, 10),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Text(
                      'VELA ADMIN',
                      style: TextStyle(
                        fontSize: 10,
                        letterSpacing: 2,
                        color: VelaColors.dim,
                      ),
                    ),
                    const SizedBox(height: 2),
                    const Text(
                      '管理控制台',
                      style: TextStyle(
                        fontSize: 22,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                    const SizedBox(height: 10),
                    Wrap(
                      spacing: 6,
                      runSpacing: 6,
                      children: [for (final t in _tabs) _pill(t)],
                    ),
                  ],
                ),
              ),
              const Divider(height: 1, color: VelaColors.line),
              Expanded(child: _body()),
            ],
          );
        }
        return Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            SizedBox(
              width: 208,
              child: ListView(
                padding: const EdgeInsets.fromLTRB(16, 16, 12, 16),
                children: [
                  const Padding(
                    padding: EdgeInsets.symmetric(horizontal: 10),
                    child: Text(
                      'VELA ADMIN',
                      style: TextStyle(
                        fontSize: 10,
                        letterSpacing: 2,
                        color: VelaColors.dim,
                      ),
                    ),
                  ),
                  const Padding(
                    padding: EdgeInsets.fromLTRB(10, 2, 10, 4),
                    child: Text(
                      '管理控制台',
                      style: TextStyle(
                        fontSize: 20,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                  for (final g in _nav) ...[
                    Padding(
                      padding: const EdgeInsets.fromLTRB(10, 14, 10, 6),
                      child: Text(
                        g.$1,
                        style: const TextStyle(
                          fontSize: 10,
                          letterSpacing: 1.4,
                          fontWeight: FontWeight.w600,
                          color: VelaColors.dim,
                        ),
                      ),
                    ),
                    for (final t in g.$2) _navItem(t),
                  ],
                ],
              ),
            ),
            const VerticalDivider(
              width: 1,
              thickness: 1,
              color: VelaColors.line,
            ),
            Expanded(child: _body()),
          ],
        );
      },
    );
  }
}
