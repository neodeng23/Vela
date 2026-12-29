import 'package:flutter/material.dart';

/// Grouped admin destinations shared by the Shell left-rail slot and AdminPage.
/// Single source of truth: 4 groups / 13 entries (same as web Admin NAV).
const List<(String, List<(String, String, IconData)>)> kAdminNavGroups =
    <(String, List<(String, String, IconData)>)>[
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

final List<(String, String, IconData)> kAdminFlatTabs = [
  for (final g in kAdminNavGroups) ...g.$2,
];

/// Stable key for a Shell-rendered admin nav item (wide side rail & narrow bar).
Key adminNavItemKey(String tabKey) => ValueKey('admin-nav-$tabKey');

/// Stable key for Shell top-bar tab buttons (`shell-tab-0` .. `shell-tab-4`).
Key shellTabButtonKey(int index) => ValueKey('shell-tab-$index');

/// Single source of truth for the active admin sub-page and entry context.
class AdminNavController extends ChangeNotifier {
  AdminNavController({
    String initialTab = 'overview',
    int initialUnmatchedLibrary = 0,
  }) : _currentTab = initialTab,
       _unmatchedLibraryId = initialUnmatchedLibrary;

  String _currentTab;
  String get currentTab => _currentTab;

  int _unmatchedLibraryId;
  int get unmatchedLibraryId => _unmatchedLibraryId;

  /// The single entry point for switching admin sub-pages.
  ///
  /// Plain navigation to 'unmatched' passes default `unmatchedLibraryId: 0`
  /// which resets any stale library filter to 'all'. Only explicit library
  /// entries (e.g. a library card's "未匹配" action) pass a non-zero libraryId.
  void openTab(String key, {int unmatchedLibraryId = 0}) {
    if (_currentTab == key && _unmatchedLibraryId == unmatchedLibraryId) return;
    _currentTab = key;
    _unmatchedLibraryId = unmatchedLibraryId;
    notifyListeners();
  }

  void reset() => openTab('overview');
}

class AdminNavScope extends InheritedNotifier<AdminNavController> {
  const AdminNavScope({
    super.key,
    required AdminNavController controller,
    required super.child,
  }) : super(notifier: controller);

  /// Lookup without registering a build dependency.
  static AdminNavController? maybeOf(BuildContext context) => context
      .findAncestorWidgetOfExactType<AdminNavScope>()
      ?.notifier;
}
