import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:media_kit/media_kit.dart';
import 'package:path_provider/path_provider.dart';

import 'android_shell.dart';
import 'app_paths.dart';
import 'config.dart';
import 'platform_shell.dart';
import 'theme.dart';
import 'widgets.dart';

/// Android entry point. Differences from main.dart (Windows):
///   - data dir comes from path_provider (app-private), not <exe dir>\vela-data
///   - no window_manager (it has no Android implementation)
///   - no standalone server, no updater helper handshake
///   - edge-to-edge with a transparent system bar; orientation follows the
///     sensor except while the player forces landscape (platform_shell)
Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  useAndroidShell();
  final support = await getApplicationSupportDirectory();
  useAndroidDataDir(support.path);
  MediaKit.ensureInitialized();
  SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
  SystemChrome.setSystemUIOverlayStyle(
    const SystemUiOverlayStyle(systemNavigationBarColor: Colors.transparent),
  );

  runApp(const VelaAndroidRoot());
}

class VelaAndroidRoot extends StatefulWidget {
  const VelaAndroidRoot({super.key});

  @override
  State<VelaAndroidRoot> createState() => _VelaAndroidRootState();
}

class _VelaAndroidRootState extends State<VelaAndroidRoot> {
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
          ? velaSelectionArea(AndroidSetupPage(onReady: _onReady))
          : AndroidShell(config: _config!, onResetConfig: _onResetConfig),
    );
  }
}
