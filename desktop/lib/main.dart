import 'dart:io';

import 'package:flutter/material.dart';
import 'package:media_kit/media_kit.dart';
import 'package:window_manager/window_manager.dart';

import 'app_paths.dart';
import 'config.dart';
import 'route_observer.dart';
import 'desktop_state.dart';
import 'pages/setup_page.dart';
import 'shell.dart';
import 'standalone.dart';
import 'theme.dart';
import 'updater/update_handshake.dart';
import 'updater/update_mutex.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  // A manual double-click while the helper is replacing files would race the
  // updater and could start an old half-replaced build. Helper-launched
  // processes are exempt (they carry VELA_UPDATE_LAUNCH).
  final launch = UpdateLaunch.fromEnvironment();
  if (Platform.isWindows &&
      !launch.isHelperLaunched &&
      helperMutexHeld(toolDirectory())) {
    showUpdateInProgressMessage();
    exit(0);
  }
  MediaKit.ensureInitialized();

  await windowManager.ensureInitialized();
  // Remember the last window size/position/maximized state like a normal
  // desktop app (Windows users expect the window to reopen where they left it).
  final savedState = await DesktopStateStore.read();
  Rect? savedBounds;
  bool savedMaximized = false;
  final rawBounds = savedState['window_bounds'];
  if (rawBounds is Map) {
    final x = (rawBounds['x'] as num?)?.toDouble();
    final y = (rawBounds['y'] as num?)?.toDouble();
    final w = (rawBounds['w'] as num?)?.toDouble();
    final h = (rawBounds['h'] as num?)?.toDouble();
    if (x != null && y != null && w != null && h != null) {
      savedBounds = Rect.fromLTWH(x, y, w < 640 ? 640 : w, h < 480 ? 480 : h);
    }
  }
  savedMaximized = savedState['window_maximized'] == true;

  // Windows draws the frame borderless in windows/runner/win32_window.cpp
  // (WM_NCCALCSIZE); Dart only needs to show the window here.
  const options = WindowOptions(
    size: const Size(1280, 800),
    minimumSize: const Size(640, 480),
    center: true,
    backgroundColor: VelaColors.bg,
    skipTaskbar: false,
    titleBarStyle: TitleBarStyle.normal,
    windowButtonVisibility: true,
  );
  windowManager.waitUntilReadyToShow(options, () async {
    final bounds = savedBounds;
    if (bounds != null) {
      try {
        await windowManager.setBounds(bounds);
      } catch (_) {
        // fall back to the centered default size
      }
    }
    await windowManager.show();
    if (savedMaximized) {
      try {
        await windowManager.maximize();
      } catch (_) {
        // ignore
      }
    }
    await windowManager.focus();
  });

  runApp(const VelaRoot());
}

class VelaRoot extends StatefulWidget {
  const VelaRoot({super.key});

  @override
  State<VelaRoot> createState() => _VelaRootState();
}

class _VelaRootState extends State<VelaRoot> {
  AppConfig? _config;
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    _loadConfig();
  }

  Future<void> _loadConfig() async {
    final cfg = await ConfigStore.load();
    if (!mounted) return;
    setState(() {
      _config = cfg;
      _loading = false;
    });
  }

  Future<void> _onReady(AppConfig cfg) async {
    await ConfigStore.save(cfg);
    if (!mounted) return;
    setState(() => _config = cfg);
  }

  Future<void> _onResetConfig() async {
    await StandaloneServer.stop();
    await ConfigStore.clear();
    if (!mounted) return;
    setState(() => _config = null);
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Vela',
      debugShowCheckedModeBanner: false,
      theme: buildVelaTheme(),
      navigatorObservers: [velaRouteObserver],
      home: _loading
          ? const Scaffold(body: Center(child: CircularProgressIndicator()))
          : _config == null
          ? SetupPage(onReady: _onReady)
          : ShellPage(config: _config!, onResetConfig: _onResetConfig),
    );
  }
}
