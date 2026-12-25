import 'package:flutter/material.dart';
import 'package:media_kit/media_kit.dart';
import 'package:window_manager/window_manager.dart';

import 'config.dart';
import 'pages/setup_page.dart';
import 'shell.dart';
import 'standalone.dart';
import 'theme.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  MediaKit.ensureInitialized();

  await windowManager.ensureInitialized();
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
    await windowManager.show();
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
      home: _loading
          ? const Scaffold(body: Center(child: CircularProgressIndicator()))
          : _config == null
          ? SetupPage(onReady: _onReady)
          : ShellPage(config: _config!, onResetConfig: _onResetConfig),
    );
  }
}
