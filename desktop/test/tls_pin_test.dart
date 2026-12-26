import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/config.dart';

void main() {
  test('TlsPinStore pins on first use and refuses a changed certificate', () {
    final dir = Directory.systemTemp.createTempSync('vela-tls-pin');
    addTearDown(() => dir.deleteSync(recursive: true));
    final file = File('${dir.path}/tls_pins.json');
    final store = TlsPinStore(file: file);

    // First use: the certificate is accepted and pinned.
    expect(store.trust('mac.local', 7789, 'fp-1'), isTrue);
    // Same certificate again: accepted.
    expect(store.trust('mac.local', 7789, 'fp-1'), isTrue);
    // A different certificate for the same host:port is refused.
    expect(store.trust('mac.local', 7789, 'fp-2'), isFalse);
    // Another host:port has its own pin.
    expect(store.trust('other.local', 7789, 'fp-9'), isTrue);

    // The pin survives a restart (new store instance reads the file back).
    final reloaded = TlsPinStore(file: file);
    expect(reloaded.trust('mac.local', 7789, 'fp-1'), isTrue);
    expect(reloaded.trust('mac.local', 7789, 'fp-2'), isFalse);

    // Clearing re-arms first use (reset connection / reinstalled server).
    reloaded.clear();
    expect(reloaded.trust('mac.local', 7789, 'fp-2'), isTrue);
  });
}
