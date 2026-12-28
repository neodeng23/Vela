import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/updater/update_mutex.dart';

void main() {
  test('mutex name matches the Go helper contract vector', () {
    if (!Platform.isWindows) return;
    // Same vector as updater/winproc_test.go TestMutexNameContractVector.
    const want = r'Local\VelaUpdater-8f49bacaa0ee440635105dc2169613d2';
    for (final input in [
      r'C:\Vela\Vela Test',
      r'C:\Vela\Vela Test\',
      r'c:\vela\vela test',
      r'C:\Vela\.\Vela Test',
    ]) {
      expect(updaterMutexName(input), want, reason: input);
    }
  });
}
