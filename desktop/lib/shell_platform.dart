/// Which shell this build runs as. Set once at startup (main_android.dart
/// calls [useAndroidShell] before runApp); Windows never calls it. Lives in
/// its own file with no imports so pure-Dart code (the updater) can read it
/// without pulling in Flutter or window_manager.
library;

bool _android = false;

void useAndroidShell() {
  _android = true;
}

bool get isAndroidShell => _android;

/// Only for tests that need to exercise both branches in one isolate.
void resetShellPlatform() {
  _android = false;
}
