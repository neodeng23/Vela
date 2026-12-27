import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api.dart';
import '../models.dart';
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
    this.onRestartLocalServer,
    this.active = true,
  });
  final ApiClient api;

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
  String _tab = 'overview';

  static const _tabs = [
    ('overview', '概览', Icons.dashboard_outlined),
    ('libraries', '媒体库', Icons.video_library_outlined),
    ('unmatched', '未匹配', Icons.error_outline),
    ('duplicates', '重复媒体', Icons.copy_outlined),
    ('organize', '整理', Icons.folder_open_outlined),
    ('invalid', '无效媒体', Icons.broken_image_outlined),
    ('people', '演员', Icons.people_outline),
    ('tags', '标签', Icons.sell_outlined),
    ('jobs', '任务中心', Icons.task_alt),
    ('scrape', '刮削源', Icons.storage_outlined),
    ('account', '115 账号', Icons.account_circle_outlined),
    ('settings', '服务端设置', Icons.settings_outlined),
    ('logs', '日志', Icons.article_outlined),
  ];

  @override
  Widget build(BuildContext context) {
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
                style: TextStyle(fontSize: 22, fontWeight: FontWeight.w700),
              ),
              const SizedBox(height: 10),
              // Wrap (not horizontal scroll): with 13 tabs the last one (日志) was
              // clipped at 1280 logical width with no visible scroll affordance.
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: [
                  for (final t in _tabs)
                    InkWell(
                      onTap: () => setState(() => _tab = t.$1),
                      borderRadius: BorderRadius.circular(999),
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 14,
                          vertical: 8,
                        ),
                        decoration: BoxDecoration(
                          color: _tab == t.$1
                              ? VelaColors.fg
                              : VelaColors.surface,
                          borderRadius: BorderRadius.circular(999),
                          border: Border.all(
                            color: _tab == t.$1
                                ? VelaColors.fg
                                : VelaColors.line,
                          ),
                        ),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Icon(
                              t.$3,
                              size: 15,
                              color: _tab == t.$1
                                  ? VelaColors.bg
                                  : VelaColors.muted,
                            ),
                            const SizedBox(width: 6),
                            Text(
                              t.$2,
                              style: TextStyle(
                                fontSize: 12,
                                color: _tab == t.$1
                                    ? VelaColors.bg
                                    : VelaColors.muted,
                                fontWeight: _tab == t.$1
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
            ],
          ),
        ),
        const Divider(height: 1, color: VelaColors.line),
        Expanded(
          child: switch (_tab) {
            'overview' => _OverviewTab(
              api: widget.api,
              onNavigate: (t) => setState(() => _tab = t),
            ),
            'libraries' => _LibrariesTab(api: widget.api),
            'unmatched' => _UnmatchedTab(api: widget.api),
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
              onRestartLocalServer: widget.onRestartLocalServer,
            ),
            'logs' => _LogsTab(api: widget.api, active: widget.active),
            _ => const SizedBox.shrink(),
          },
        ),
      ],
    );
  }
}
