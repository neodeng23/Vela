import 'dart:convert';
import 'dart:ffi';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:ffi/ffi.dart';
import 'package:path/path.dart' as p;

const String _mutexPrefix = r'Local\VelaUpdater-';

/// Must match the Go helper: absolute + clean + lower-case, no symlink
/// resolution, no trailing separator.
String normalizedAppDir(String appDir) {
  var n = p.normalize(p.absolute(appDir));
  while (n.length > 3 && (n.endsWith(r'\') || n.endsWith('/'))) {
    n = n.substring(0, n.length - 1);
  }
  return n.toLowerCase();
}

String updaterMutexName(String appDir) {
  final digest = sha256.convert(utf8.encode(normalizedAppDir(appDir))).bytes;
  final hex = digest
      .take(16)
      .map((b) => b.toRadixString(16).padLeft(2, '0'))
      .join();
  return '$_mutexPrefix$hex';
}

typedef _OpenMutexWNative = IntPtr Function(Uint32, Int32, Pointer<Utf16>);
typedef _OpenMutexWDart = int Function(int, int, Pointer<Utf16>);
typedef _CloseHandleNative = Int32 Function(IntPtr);
typedef _CloseHandleDart = int Function(int);
typedef _MessageBoxWNative = Int32 Function(
  IntPtr,
  Pointer<Utf16>,
  Pointer<Utf16>,
  Uint32,
);
typedef _MessageBoxWDart = int Function(
  int,
  Pointer<Utf16>,
  Pointer<Utf16>,
  int,
);

const int _synchronize = 0x00100000;

/// True while a helper holds the per-install-directory updater mutex.
///
/// The mutex is created by `vela-updater.exe` with `CreateMutexW` and released
/// by Windows if the helper crashes. We only need to probe it here; the
/// helper's own `--plan`/`--recover`/`--rollback` calls hold it.
bool helperMutexHeld(String appDir) {
  if (!Platform.isWindows) return false;
  try {
    final kernel32 = DynamicLibrary.open('kernel32.dll');
    final openMutex = kernel32
        .lookupFunction<_OpenMutexWNative, _OpenMutexWDart>('OpenMutexW');
    final closeHandle = kernel32
        .lookupFunction<_CloseHandleNative, _CloseHandleDart>('CloseHandle');
    final name = updaterMutexName(appDir).toNativeUtf16();
    try {
      final handle = openMutex(_synchronize, 0, name);
      if (handle == 0) return false;
      closeHandle(handle);
      return true;
    } finally {
      malloc.free(name);
    }
  } catch (_) {
    // If the probe itself fails, do not block startup; the helper still
    // protects the actual transaction with its mutex and pending checks.
    return false;
  }
}

/// Native message shown before Flutter creates any window when a manual
/// launch races with an in-progress update.
void showUpdateInProgressMessage() {
  if (!Platform.isWindows) return;
  try {
    final user32 = DynamicLibrary.open('user32.dll');
    final messageBox = user32
        .lookupFunction<_MessageBoxWNative, _MessageBoxWDart>('MessageBoxW');
    final text = '正在更新，请稍候。'.toNativeUtf16();
    final title = 'Vela 正在更新'.toNativeUtf16();
    try {
      messageBox(0, text, title, 0x00000040);
    } finally {
      malloc.free(text);
      malloc.free(title);
    }
  } catch (_) {
    // Best effort; main exits either way.
  }
}
