import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/app_paths.dart';

void main() {
  test('tool data dir lives beside the executable', () {
    final exeDir = File(Platform.resolvedExecutable).parent.path;
    final sep = Platform.pathSeparator;
    expect(toolDirectory(), exeDir);
    expect(toolDataDir(), '$exeDir${sep}vela-data');
    expect(desktopConfigPath(), '$exeDir${sep}vela-data${sep}desktop.json');
  });
}
