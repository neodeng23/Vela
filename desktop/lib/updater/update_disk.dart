import 'dart:ffi';
import 'dart:io';

import 'package:ffi/ffi.dart';
import 'package:path/path.dart' as p;

typedef _GetDiskFreeSpaceExNative =
    Int32 Function(
      Pointer<Utf16>,
      Pointer<Uint64>,
      Pointer<Uint64>,
      Pointer<Uint64>,
    );
typedef _GetDiskFreeSpaceExDart =
    int Function(
      Pointer<Utf16>,
      Pointer<Uint64>,
      Pointer<Uint64>,
      Pointer<Uint64>,
    );

const int _defaultMarginBytes = 128 * 1024 * 1024;

/// Bytes available to the current user on the volume containing [path].
///
/// Windows uses kernel32!GetDiskFreeSpaceExW; other platforms (used only by
/// unit tests on non-Windows) report a large value.
int defaultFreeSpaceBytes(String path) {
  if (!Platform.isWindows) return 1 << 40;
  var existing = p.normalize(p.absolute(path));
  while (!Directory(existing).existsSync() && !File(existing).existsSync()) {
    final parent = p.dirname(existing);
    if (parent == existing) break;
    existing = parent;
  }
  final kernel32 = DynamicLibrary.open('kernel32.dll');
  final getFree = kernel32
      .lookupFunction<_GetDiskFreeSpaceExNative, _GetDiskFreeSpaceExDart>(
        'GetDiskFreeSpaceExW',
      );
  final name = existing.toNativeUtf16();
  final free = calloc<Uint64>();
  final total = calloc<Uint64>();
  final totalFree = calloc<Uint64>();
  try {
    final ok = getFree(name, free, total, totalFree);
    if (ok == 0) return 0;
    return free.value;
  } finally {
    malloc.free(name);
    calloc.free(free);
    calloc.free(total);
    calloc.free(totalFree);
  }
}

/// Actual size of vela.db + -wal + -shm under [dataDir] (0 for missing files).
int databaseSnapshotBytes(String dataDir) {
  var total = 0;
  for (final name in const ['vela.db', 'vela.db-wal', 'vela.db-shm']) {
    try {
      final f = File(p.join(dataDir, name));
      if (f.existsSync()) total += f.lengthSync();
    } catch (_) {
      // Missing/unreadable file contributes 0; the helper re-checks on disk.
    }
  }
  return total;
}

/// Free space needed before downloading: remaining download bytes + unpacked
/// program size + DB snapshot + 128 MiB margin. The zip is not on disk yet for
/// the missing part; an existing `.part` is already deducted from remaining.
int requiredDownloadSpaceBytes({
  required int zipSize,
  required int alreadyDownloaded,
  required int installedSize,
  required int dbSize,
  int marginBytes = _defaultMarginBytes,
}) {
  final remaining = zipSize > alreadyDownloaded
      ? zipSize - alreadyDownloaded
      : 0;
  return remaining + installedSize + dbSize + marginBytes;
}
