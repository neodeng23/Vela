import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/desktop_state.dart';
import 'package:vela_desktop/json_file_store.dart';
import 'package:vela_desktop/player_prefs.dart';

void main() {
  Future<Directory> makeTempDir() async {
    final dir = await Directory.systemTemp.createTemp('vela-json-store-');
    addTearDown(() async {
      await JsonFileStore.flushAll();
      JsonFileStore.debugResetInstancesForTesting();
      PlayerPrefs.resetForTesting();
      PlayerPrefs.debugPathOverride = null;
      DesktopStateStore.debugPathOverride = null;
      if (await dir.exists()) {
        await dir.delete(recursive: true);
      }
    });
    return dir;
  }

  String joinPath(FileSystemEntity dir, String name) =>
      '${dir.path}${Platform.pathSeparator}$name';

  test(
    '100 concurrent patch calls do not lose keys and leave no .tmp',
    () async {
      final dir = await makeTempDir();
      final path = joinPath(dir, 'state.json');
      await File(path).writeAsString('{"initial": true}');
      final store = JsonFileStore(path);

      final first = await store.read();
      expect(first, {'initial': true});

      await Future.wait([
        for (var i = 0; i < 100; i++) store.patch({'k$i': i}),
      ]);

      final mem = await store.read();
      expect(mem.length, 101);
      expect(mem['initial'], isTrue);
      for (var i = 0; i < 100; i++) {
        expect(mem['k$i'], i);
      }

      final onDisk =
          jsonDecode(await File(path).readAsString()) as Map<String, dynamic>;
      expect(onDisk.length, 101);
      expect(onDisk['initial'], isTrue);
      for (var i = 0; i < 100; i++) {
        expect(onDisk['k$i'], i);
      }

      final tmpFiles = dir.listSync().whereType<File>().where(
        (f) => f.path.endsWith('.tmp'),
      );
      expect(tmpFiles, isEmpty);
    },
  );

  test('concurrent patch without preloading preserves existing keys', () async {
    final dir = await makeTempDir();
    final path = joinPath(dir, 'fresh.json');
    await File(path).writeAsString('{"base": 1}');
    final store = JsonFileStore(path);

    await Future.wait([
      for (var i = 0; i < 50; i++) store.patch({'k$i': i}),
    ]);

    final mem = await store.read();
    expect(mem['base'], 1);
    expect(mem.length, 51);

    final onDisk =
        jsonDecode(await File(path).readAsString()) as Map<String, dynamic>;
    expect(onDisk['base'], 1);
    expect(onDisk.length, 51);
    for (var i = 0; i < 50; i++) {
      expect(onDisk['k$i'], i);
    }
  });

  test(
    'atomic write produces complete JSON every round and no .tmp residue',
    () async {
      final dir = await makeTempDir();
      final path = joinPath(dir, 'atomic.json');
      final store = JsonFileStore(path);

      for (var round = 1; round <= 12; round++) {
        final expected = <String, dynamic>{
          'round': round,
          'items': List<int>.generate(round * 97, (i) => i * round),
          'blob': 'x' * (round * 137),
        };
        await store.replace(expected);
        final raw = await File(path).readAsString();
        final decoded = jsonDecode(raw) as Map<String, dynamic>;
        expect(decoded['round'], round);
        expect(decoded['blob'], expected['blob']);
        expect((decoded['items'] as List).length, round * 97);

        final tmpFiles = dir.listSync().whereType<File>().where(
          (f) => f.path.endsWith('.tmp'),
        );
        expect(tmpFiles, isEmpty);
      }
    },
  );

  test(
    'corrupt JSON is backed up to .corrupt file and not overwritten',
    () async {
      final dir = await makeTempDir();
      final path = joinPath(dir, 'broken.json');
      final file = File(path);
      await file.writeAsString('{"a": 1}');
      await file.writeAsString('{"a":');

      final store = JsonFileStore(path);
      final loaded = await store.read();
      expect(loaded, isEmpty);

      final backups = dir
          .listSync()
          .whereType<File>()
          .where((f) => f.path.contains('.corrupt.'))
          .toList();
      expect(backups, hasLength(1));
      expect(await backups.single.readAsString(), '{"a":');

      await store.patch({'b': 2});
      expect(jsonDecode(await file.readAsString()), {'b': 2});
      expect(await backups.single.exists(), isTrue);
      expect(await backups.single.readAsString(), '{"a":');
    },
  );

  test(
    'failed write surfaces error to caller without poisoning later writes',
    () async {
      final dir = await makeTempDir();
      final blocker = File(joinPath(dir, 'blocker'));
      await blocker.writeAsString('not a directory');
      final path = joinPath(blocker, 'nested.json');
      final store = JsonFileStore(path);

      await expectLater(
        store.patch({'a': 1}),
        throwsA(isA<FileSystemException>()),
      );

      await blocker.delete();
      await store.patch({'b': 2});
      final onDisk =
          jsonDecode(await File(path).readAsString()) as Map<String, dynamic>;
      expect(onDisk['b'], 2);
    },
  );

  test(
    'clear() deletes in queue order and later patch recreates file',
    () async {
      final dir = await makeTempDir();
      final path = joinPath(dir, 'clear.json');
      final store = JsonFileStore(path);

      await store.patch({'a': 1});
      final beforeClear = store.patch({'b': 2});
      final clearing = store.clear();
      await Future.wait([beforeClear, clearing]);

      expect(await File(path).exists(), isFalse);
      expect(await store.read(), isEmpty);

      await store.patch({'c': 3});
      expect(jsonDecode(await File(path).readAsString()), {'c': 3});
      await store.flush();
    },
  );

  test('DesktopStateStore reads and patches through JsonFileStore', () async {
    final dir = await makeTempDir();
    DesktopStateStore.debugPathOverride = joinPath(dir, 'desktop_state.json');

    await DesktopStateStore.patch({'window_w': 1280});
    await DesktopStateStore.patch({'window_h': 720});
    expect(await DesktopStateStore.read(), {'window_w': 1280, 'window_h': 720});
  });

  test(
    'PlayerPrefs concurrent ensureLoaded shares one Future without race',
    () async {
      final dir = await makeTempDir();
      final path = joinPath(dir, 'prefs.json');
      await File(path).writeAsString('{"subtitleSize": 28, "volume": 0.5}');

      PlayerPrefs.debugPathOverride = path;
      PlayerPrefs.resetForTesting();

      var f1Done = false;
      final raw1 = PlayerPrefs.ensureLoaded();
      final f1 = raw1.then<void>((_) {
        f1Done = true;
      });
      final raw2 = PlayerPrefs.ensureLoaded();

      expect(identical(raw1, raw2), isTrue);
      expect(identical(raw1, PlayerPrefs.ensureLoaded()), isTrue);

      await raw2;
      expect(f1Done, isTrue);
      expect(PlayerPrefs.subtitleSize, 28);
      expect(PlayerPrefs.volume, 0.5);
      await f1;

      final zeroPath = joinPath(dir, 'prefs_zero.json');
      await File(zeroPath).writeAsString('{"volume": 0}');
      PlayerPrefs.debugPathOverride = zeroPath;
      PlayerPrefs.resetForTesting();
      await PlayerPrefs.ensureLoaded();
      expect(PlayerPrefs.volume, PlayerPrefs.defaultVolume);
    },
  );

  test(
    'PlayerPrefs in-flight user edits are not overwritten by slow disk load',
    () async {
      final dir = await makeTempDir();
      final path = joinPath(dir, 'prefs_slow.json');
      await File(
        path,
      ).writeAsString('{"subtitleSize": 28, "rate": 1.75, "muted": true}');

      PlayerPrefs.debugPathOverride = path;
      PlayerPrefs.resetForTesting();

      final loadFuture = PlayerPrefs.ensureLoaded();
      // Set while the disk read is still in flight.
      PlayerPrefs.subtitleSize = 40;
      await loadFuture;

      expect(PlayerPrefs.subtitleSize, 40);
      expect(PlayerPrefs.rate, 1.75);
      expect(PlayerPrefs.muted, isTrue);
    },
  );

  test(
    'PlayerPrefs concurrent save() calls persist the latest snapshot',
    () async {
      final dir = await makeTempDir();
      final path = joinPath(dir, 'prefs_save.json');
      PlayerPrefs.debugPathOverride = path;
      PlayerPrefs.resetForTesting();

      final pending = <Future<void>>[];
      for (var i = 1; i <= 20; i++) {
        PlayerPrefs.volume = 0.2 + i * 0.01;
        PlayerPrefs.muted = i.isEven;
        PlayerPrefs.rate = 1.0 + i * 0.05;
        PlayerPrefs.subtitleSize = 20 + i;
        PlayerPrefs.subtitleColor = '#0000$i';
        PlayerPrefs.subtitleBackground = 'rgba(0,0,0,$i)';
        PlayerPrefs.rememberTracks = i.isOdd;
        PlayerPrefs.defaultSubtitleLanguage = i.isEven ? 'en' : 'zh';
        pending.add(PlayerPrefs.save());
      }
      PlayerPrefs.subtitleSize = 99;
      await PlayerPrefs.save();
      await Future.wait(pending);
      await JsonFileStore(path).flush();

      final onDisk =
          jsonDecode(await File(path).readAsString()) as Map<String, dynamic>;
      expect(onDisk['volume'], closeTo(PlayerPrefs.volume, 1e-12));
      expect(onDisk['muted'], PlayerPrefs.muted);
      expect(onDisk['rate'], closeTo(PlayerPrefs.rate, 1e-12));
      expect(onDisk['subtitleSize'], 99);
      expect(onDisk['subtitleColor'], PlayerPrefs.subtitleColor);
      expect(onDisk['subtitleBackground'], PlayerPrefs.subtitleBackground);
      expect(onDisk['rememberTracks'], PlayerPrefs.rememberTracks);
      expect(
        onDisk['defaultSubtitleLanguage'],
        PlayerPrefs.defaultSubtitleLanguage,
      );
    },
  );
}
