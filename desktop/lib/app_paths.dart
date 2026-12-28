import 'dart:io';

import 'package:path/path.dart' as p;

/// Directory containing the running executable (`vela.exe` in Release).
String toolDirectory() => File(Platform.resolvedExecutable).parent.path;

/// All persistent client/server data on Windows lives inside the tool
/// directory: `<exe dir>\vela-data`. Nothing is written to C:\Users\...\AppData.
String toolDataDir() => '${toolDirectory()}${Platform.pathSeparator}vela-data';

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
