import 'package:flutter/foundation.dart';

import 'api.dart';
import 'models.dart';

/// Shared library filter for the desktop client. `disabled` stores libraries
/// toggled off; every library is enabled by default. Mirrors the web sidebar:
/// clicking a library icon/checkbox toggles that library, selectOnly enables
/// only one, clear enables all.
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
      disabled.removeWhere((id) => !libs.any((l) => l.id == id));
    } catch (e) {
      error = friendlyError(e);
    } finally {
      loading = false;
      notifyListeners();
    }
  }

  void selectOnly(int id) {
    final next = libraries.where((l) => l.id != id).map((l) => l.id).toSet();
    if (disabled.length == next.length && disabled.containsAll(next)) return;
    disabled
      ..clear()
      ..addAll(next);
    notifyListeners();
  }

  void toggle(int id) {
    if (!disabled.remove(id)) disabled.add(id);
    notifyListeners();
  }

  void clear() {
    if (disabled.isEmpty) return;
    disabled.clear();
    notifyListeners();
  }
}
