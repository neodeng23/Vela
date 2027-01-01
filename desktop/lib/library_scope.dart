import 'api.dart';
import 'desktop_state.dart';
import 'models.dart';

import 'package:flutter/widgets.dart';

/// Shared library filter for the desktop client. `disabled` stores libraries
/// toggled off; every library is enabled by default. Mirrors the web sidebar:
/// clicking a library icon/checkbox toggles that library, selectOnly enables
/// only one, clear enables all. Persisted to vela-data/desktop_state.json.
class LibraryScope extends ChangeNotifier {
  LibraryScope(this.api);

  final ApiClient api;
  List<Library> libraries = const [];
  final Set<int> disabled = <int>{};
  bool loading = true;
  String? error;

  bool get isAll => disabled.isEmpty;
  bool get filtered => disabled.isNotEmpty;
  bool get isNone =>
      libraries.isNotEmpty && libraries.every((l) => disabled.contains(l.id));

  Set<int> get selected =>
      libraries.where((l) => !disabled.contains(l.id)).map((l) => l.id).toSet();
  String get csv => isNone ? '0' : selected.join(',');

  bool contains(int id) =>
      libraries.any((l) => l.id == id) && !disabled.contains(id);

  Future<void> load() async {
    loading = true;
    error = null;
    notifyListeners();
    try {
      final libs = await api.libraries();
      libraries = libs;
      final state = await DesktopStateStore.read();
      final saved = state['libraryDisabled'];
      if (saved is List) {
        final ids = saved.map((e) => asInt(e)).toSet();
        disabled
          ..clear()
          ..addAll(ids);
      }
      disabled.removeWhere((id) => !libs.any((l) => l.id == id));
    } catch (e) {
      error = friendlyError(e);
    } finally {
      loading = false;
      notifyListeners();
    }
  }

  Future<void> _persist() async {
    await DesktopStateStore.patch({'libraryDisabled': disabled.toList()});
  }

  void selectOnly(int id) {
    if (libraries.isEmpty || !libraries.any((l) => l.id == id)) return;
    final next = libraries.where((l) => l.id != id).map((l) => l.id).toSet();
    if (disabled.length == next.length && disabled.containsAll(next)) return;
    disabled
      ..clear()
      ..addAll(next);
    notifyListeners();
    _persist();
  }

  /// 打开软件时的固定界面：只选「影视」库（kind == 'mixed' 的库；没有就按名字找）。
  /// 找不到这类库就什么都不做（保持已保存的选择）。
  void selectStartupLibrary() {
    Library? target;
    for (final l in libraries) {
      if (l.kind == 'mixed') {
        target = l;
        break;
      }
    }
    if (target == null) {
      for (final l in libraries) {
        if (l.name == '影视') {
          target = l;
          break;
        }
      }
    }
    if (target != null) selectOnly(target.id);
  }

  void toggle(int id) {
    if (!disabled.remove(id)) disabled.add(id);
    notifyListeners();
    _persist();
  }

  void clear() {
    if (disabled.isEmpty) return;
    disabled.clear();
    notifyListeners();
    _persist();
  }

  void selectNone() {
    if (isNone) return;
    disabled
      ..clear()
      ..addAll(libraries.map((l) => l.id));
    notifyListeners();
    _persist();
  }
}

/// Exposes the app-wide [LibraryScope] to every page inside the shell.
class LibraryScopeScope extends InheritedNotifier<LibraryScope> {
  const LibraryScopeScope({
    super.key,
    required LibraryScope scope,
    required super.child,
  }) : super(notifier: scope);

  static LibraryScope? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<LibraryScopeScope>()?.notifier;

  static LibraryScope of(BuildContext context) {
    final scope = maybeOf(context);
    assert(scope != null, 'LibraryScopeScope missing above context');
    return scope!;
  }
}
