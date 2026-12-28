import 'dart:convert';
import 'dart:io';

import 'package:path/path.dart' as p;

/// Writes [data] as JSON through a same-directory temporary file and a
/// rename, so a crash never leaves a half-written control file.
Future<void> writeJsonAtomic(String path, Map<String, dynamic> data) async {
  final file = File(path);
  await file.parent.create(recursive: true);
  final tmp = File(
    p.join(
      file.parent.path,
      '${p.basename(path)}.${pid}.${DateTime.now().microsecondsSinceEpoch}.tmp',
    ),
  );
  try {
    await tmp.writeAsString(
      const JsonEncoder.withIndent('  ').convert(data),
      flush: true,
    );
    try {
      await tmp.rename(path);
    } catch (_) {
      // Windows MoveFileEx replaces an existing file; some filesystems /
      // antivirus filters reject the replace form. Fall back to delete+rename.
      if (await file.exists()) {
        await file.delete();
      }
      await tmp.rename(path);
    }
  } finally {
    if (await tmp.exists()) {
      try {
        await tmp.delete();
      } catch (_) {}
    }
  }
}

/// Reads a JSON object, returning null for a missing, unreadable or malformed
/// file. Callers decide whether a missing control file is an error.
Future<Map<String, dynamic>?> readJsonMap(String path) async {
  try {
    final file = File(path);
    if (!await file.exists()) return null;
    final decoded = jsonDecode(await file.readAsString());
    if (decoded is Map) {
      return decoded.map((key, value) => MapEntry('$key', value));
    }
  } catch (_) {
    // Malformed control file: treat as absent; the updater's log has details.
  }
  return null;
}

Future<void> deleteIfExists(String path) async {
  try {
    final file = File(path);
    if (await file.exists()) await file.delete();
  } catch (_) {
    // Best effort; the updater will retry / report.
  }
}
