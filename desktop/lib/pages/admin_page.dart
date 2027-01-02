import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api.dart';
import '../job_progress.dart';
import '../library_scope.dart';
import '../models.dart';
import '../shell_navigation.dart';
import '../sync_controller.dart';
import '../theme.dart';
import '../playback_activity.dart';
import '../widgets.dart';
import 'admin_nav.dart';
import 'entity_page.dart';
import 'folders_page.dart';
import 'work_page.dart';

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
  AdminNavController? _ownedNav;
  AdminNavController? _nav;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final external = AdminNavScope.maybeOf(context);
    final next =
        external ??
        (_ownedNav ??= AdminNavController(
          initialTab: widget.initialTab,
          initialUnmatchedLibrary: widget.initialUnmatchedLibrary,
        ));
    if (!identical(_nav, next)) {
      _nav?.removeListener(_onNavChanged);
      _nav = next;
      _nav!.addListener(_onNavChanged);
    }
  }

  void _onNavChanged() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    _nav?.removeListener(_onNavChanged);
    _ownedNav?.dispose();
    super.dispose();
  }

  Widget _body() {
    final nav = _nav!;
    final effectiveActive =
        widget.active &&
        TabVisibilityScope.isVisibleOf(context) &&
        (ModalRoute.of(context)?.isCurrent ?? true);
    return switch (nav.currentTab) {
      'overview' => _OverviewTab(
        api: widget.api,
        onNavigate: (t) => nav.openTab(t),
      ),
      'libraries' => _LibrariesTab(
        api: widget.api,
        onOpenUnmatched: (libId) =>
            nav.openTab('unmatched', unmatchedLibraryId: libId),
      ),
      'unmatched' => _UnmatchedTab(
        key: ValueKey('unmatched-${nav.unmatchedLibraryId}'),
        api: widget.api,
        initialLibraryId: nav.unmatchedLibraryId,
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
      'logs' => _LogsTab(api: widget.api, active: effectiveActive),
      _ => const SizedBox.shrink(),
    };
  }

  @override
  Widget build(BuildContext context) => _body();
}
