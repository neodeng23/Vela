import 'dart:io';

import 'package:path/path.dart' as p;

/// Directory containing the running executable (`vela.exe` in Release).
/// Windows only — the Android entry point points every path below at an
/// app-private directory via [useAndroidDataDir] before anything reads them.
String toolDirectory() => File(Platform.resolvedExecutable).parent.path;

String? _androidDataDir;

/// Points every path below at an app-private directory on Android (resolved
/// once from path_provider in main_android.dart, before runApp). Windows
/// never calls this.
void useAndroidDataDir(String dir) {
  _androidDataDir = p.normalize(dir);
}

/// Drops the override (tests); Windows never sets one.
void resetDataDirOverride() {
  _androidDataDir = null;
}

/// All persistent client/server data on Windows lives inside the tool
/// directory: `<exe dir>\vela-data`. Nothing is written to C:\Users\...\AppData.
/// On Android it is the app's support directory (private to this app, not
/// cleared by the system).
String toolDataDir() =>
    _androidDataDir ?? '${toolDirectory()}${Platform.pathSeparator}vela-data';

/// Desktop shell config (mode + backend URL) next to the server data.
String desktopConfigPath() =>
    '${toolDataDir()}${Platform.pathSeparator}desktop.json';

/// Trust-on-first-use pins for the backend's self-signed HTTPS certificate
/// (host:port -> SHA-1 fingerprint), kept next to desktop.json.
String tlsPinsPath() =>
    '${toolDataDir()}${Platform.pathSeparator}tls_pins.json';

/// Updater control directory (`<exe dir>\vela-data\updates`, or
/// `<dataDir>\updates` in tests that inject a temporary data directory).
String updatesDirPath({String? dataDir}) =>
    p.join(dataDir ?? toolDataDir(), 'updates');

/// Downloads directory of the updater.
String updatesDownloadsDirPath({String? dataDir}) =>
    p.join(updatesDirPath(dataDir: dataDir), 'downloads');

/// Directory holding the copied helper (`...\updates\run`).
String updatesRunDirPath({String? dataDir}) =>
    p.join(updatesDirPath(dataDir: dataDir), 'run');

String updaterPendingPath({String? dataDir}) =>
    p.join(updatesDirPath(dataDir: dataDir), 'pending.json');

String updaterResultPath({String? dataDir}) =>
    p.join(updatesDirPath(dataDir: dataDir), 'result.json');

String updaterReadyPath({String? dataDir}) =>
    p.join(updatesDirPath(dataDir: dataDir), 'ready.json');

String updaterStartupFailedPath({String? dataDir}) =>
    p.join(updatesDirPath(dataDir: dataDir), 'startup-failed.json');
