import 'dart:io';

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
