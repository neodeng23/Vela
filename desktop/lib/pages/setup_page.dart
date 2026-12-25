import 'package:flutter/material.dart';

import '../api.dart';
import '../app_paths.dart';
import '../config.dart';
import '../theme.dart';

/// First-run mode selection: connect to a Mac backend or run standalone.
class SetupPage extends StatefulWidget {
  const SetupPage({super.key, required this.onReady});

  final Future<void> Function(AppConfig config) onReady;

  @override
  State<SetupPage> createState() => _SetupPageState();
}

class _SetupPageState extends State<SetupPage> {
  final _urlCtrl = TextEditingController();
  bool _testing = false;
  String? _testMessage;
  bool _testOk = false;
  bool _launching = false;

  @override
  void dispose() {
    _urlCtrl.dispose();
    super.dispose();
  }

  Future<void> _testConnection() async {
    final url = AppConfig.normalizeUrl(_urlCtrl.text);
    if (url.isEmpty) {
      setState(() {
        _testOk = false;
        _testMessage = '请先填写服务器地址';
      });
      return;
    }
    setState(() {
      _testing = true;
      _testMessage = null;
    });
    final api = ApiClient(url);
    final ok = await api.ping();
    api.close();
    if (!mounted) return;
    setState(() {
      _testing = false;
      _testOk = ok;
      _testMessage = ok ? '连接成功' : '连接失败，请检查地址、端口和局域网';
    });
  }

  Future<void> _enterConnect() async {
    final url = AppConfig.normalizeUrl(_urlCtrl.text);
    if (url.isEmpty) {
      setState(() {
        _testOk = false;
        _testMessage = '请先填写服务器地址';
      });
      return;
    }
    setState(() => _launching = true);
    await widget.onReady(AppConfig(mode: AppMode.connect, baseUrl: url));
  }

  Future<void> _enterStandalone() async {
    setState(() => _launching = true);
    await widget.onReady(
      const AppConfig(
        mode: AppMode.standalone,
        baseUrl: AppConfig.standaloneBase,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Center(
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(32),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 1000),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'VELA',
                  style: TextStyle(
                    fontSize: 34,
                    fontWeight: FontWeight.w800,
                    letterSpacing: 6,
                    color: VelaColors.fg,
                  ),
                ),
                const SizedBox(height: 8),
                const Text(
                  '选择运行方式（之后可在「设置」里更改）',
                  style: TextStyle(fontSize: 14, color: VelaColors.muted),
                ),
                const SizedBox(height: 28),
                LayoutBuilder(
                  builder: (context, constraints) {
                    final connect = _ConnectCard(
                      controller: _urlCtrl,
                      testing: _testing,
                      message: _testMessage,
                      ok: _testOk,
                      busy: _launching,
                      onTest: _testConnection,
                      onEnter: _enterConnect,
                    );
                    final standalone = _StandaloneCard(
                      busy: _launching,
                      onEnter: _enterStandalone,
                    );
                    if (constraints.maxWidth >= 760) {
                      return IntrinsicHeight(
                        child: Row(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            Expanded(child: connect),
                            const SizedBox(width: 20),
                            Expanded(child: standalone),
                          ],
                        ),
                      );
                    }
                    return Column(
                      children: [
                        connect,
                        const SizedBox(height: 20),
                        standalone,
                      ],
                    );
                  },
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _ModeCard extends StatelessWidget {
  const _ModeCard({
    required this.title,
    required this.subtitle,
    required this.child,
  });

  final String title;
  final String subtitle;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(22),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: VelaColors.line),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            title,
            style: const TextStyle(
              fontSize: 18,
              fontWeight: FontWeight.w700,
              color: VelaColors.fg,
            ),
          ),
          const SizedBox(height: 6),
          Text(
            subtitle,
            style: const TextStyle(fontSize: 13, color: VelaColors.muted),
          ),
          const SizedBox(height: 18),
          child,
        ],
      ),
    );
  }
}

class _ConnectCard extends StatelessWidget {
  const _ConnectCard({
    required this.controller,
    required this.testing,
    required this.message,
    required this.ok,
    required this.busy,
    required this.onTest,
    required this.onEnter,
  });

  final TextEditingController controller;
  final bool testing;
  final String? message;
  final bool ok;
  final bool busy;
  final VoidCallback onTest;
  final VoidCallback onEnter;

  @override
  Widget build(BuildContext context) {
    return _ModeCard(
      title: '连接后端',
      subtitle: '连接 Mac 上常驻的 Vela 后端（需在同一个局域网）',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          TextField(
            controller: controller,
            enabled: !busy,
            keyboardType: TextInputType.url,
            decoration: const InputDecoration(
              hintText:
                  'http://192.168.31.20:7788 或 https://192.168.31.20:7789',
            ),
            onSubmitted: (_) => onTest(),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              OutlinedButton(
                onPressed: testing || busy ? null : onTest,
                child: Text(testing ? '测试中…' : '测试连接'),
              ),
              const SizedBox(width: 12),
              FilledButton(
                onPressed: busy ? null : onEnter,
                child: const Text('进入 Vela'),
              ),
            ],
          ),
          if (message != null)
            Padding(
              padding: const EdgeInsets.only(top: 10),
              child: Text(
                message!,
                style: TextStyle(
                  fontSize: 12,
                  color: ok ? const Color(0xFF4CAF50) : VelaColors.accent,
                ),
              ),
            ),
        ],
      ),
    );
  }
}

class _StandaloneCard extends StatelessWidget {
  const _StandaloneCard({required this.busy, required this.onEnter});

  final bool busy;
  final VoidCallback onEnter;

  @override
  Widget build(BuildContext context) {
    return _ModeCard(
      title: '独立模式',
      subtitle: '本机运行，数据保存在本机',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            '• 启动随包的 vela-server.exe（127.0.0.1:7788）\n'
            '• 数据保存在 ${toolDataDir()}（与 vela.exe 同目录）\n'
            '• 需要 vela-server.exe 与 ffmpeg.exe 和客户端在同一目录\n'
            '• 管理区用浏览器打开 127.0.0.1:7788/admin',
            style: const TextStyle(
              fontSize: 13,
              height: 1.7,
              color: VelaColors.muted,
            ),
          ),
          const SizedBox(height: 18),
          FilledButton(
            onPressed: busy ? null : onEnter,
            child: const Text('以独立模式启动'),
          ),
        ],
      ),
    );
  }
}
