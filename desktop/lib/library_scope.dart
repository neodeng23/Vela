import 'package:flutter/foundation.dart';

import 'api.dart';
import 'models.dart';

/// Shared library filter for the desktop client: single via selectOnly,
/// multi via toggle, empty = all libraries. Mirrors the web sidebar.
class LibraryScope extends ChangeNotifier {
  LibraryScope(this.api);

  final ApiClient api;
  List<Library> libraries = const [];
  final Set<int> selected = <int>{};
  bool loading = true;
  String? error;

  bool get isAll => selected.isEmpty;
  String get csv => selected.join(',');

  bool contains(int id) => selected.contains(id);

  Future<void> load() async {
    loading = true;
    error = null;
    notifyListeners();
    try {
      final libs = await api.libraries();
      libraries = libs;
      selected.removeWhere((id) => !libs.any((l) => l.id == id));
    } catch (e) {
      error = friendlyError(e);
    } finally {
      loading = false;
      notifyListeners();
    }
  }

  void selectOnly(int id) {
    if (selected.length == 1 && selected.first == id) return;
    selected
      ..clear()
      ..add(id);
    notifyListeners();
  }

  void toggle(int id) {
    if (!selected.remove(id)) selected.add(id);
    notifyListeners();
  }

  void clear() {
    if (selected.isEmpty) return;
    selected.clear();
    notifyListeners();
  }
}
