import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api.dart';
import '../app_paths.dart';
import '../config.dart';
import '../theme.dart';
import '../widgets.dart';

class SettingsPage extends StatelessWidget {
  const SettingsPage({
    super.key,
    required this.api,
    required this.config,
    required this.onResetConfig,
  });

  final ApiClient api;
  final AppConfig config;
  final Future<void> Function() onResetConfig;

  Future<void> _openExternal(BuildContext context, String url) async {
    final ok = await launchUrl(
      Uri.parse(url),
      mode: LaunchMode.externalApplication,
    );
    if (!ok && context.mounted) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('无法打开浏览器：$url')));
    }
  }

  @override
  Widget build(BuildContext context) {
    final base = config.effectiveBase;
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 8, 24, 32),
      children: [
        const SectionTitle('客户端'),
        Container(
          padding: const EdgeInsets.all(16),
          decoration: BoxDecoration(
            color: VelaColors.surface,
            borderRadius: BorderRadius.circular(8),
            border: Border.all(color: VelaColors.line),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              _row('运行模式', config.isStandalone ? '独立模式（本机）' : '连接后端'),
              const SizedBox(height: 8),
              _row('服务器地址', base),
              if (config.isStandalone) ...[
                const SizedBox(height: 8),
                _row('数据目录', toolDataDir()),
                const SizedBox(height: 8),
                _row('依赖文件', 'vela-server.exe、ffmpeg.exe 与 vela.exe 同目录'),
              ],
              const SizedBox(height: 16),
              Wrap(
                spacing: 10,
                runSpacing: 10,
                children: [
                  OutlinedButton(
                    onPressed: onResetConfig,
                    child: const Text('切换模式 / 服务器'),
                  ),
                  OutlinedButton(
                    onPressed: () => _openExternal(context, '$base/admin'),
                    child: const Text('打开管理区（浏览器）'),
                  ),
                  OutlinedButton(
                    onPressed: () => _openExternal(context, '$base/vr'),
                    child: const Text('打开 VR 页（浏览器）'),
                  ),
                ],
              ),
            ],
          ),
        ),
        const SectionTitle('说明'),
        const Text(
          '• 管理区（库、扫描、任务、未匹配、刮削源等）在系统浏览器里打开，桌面端只做浏览与播放。\n'
          '• 连接模式若用 https://<Mac>:7789，浏览器/客户端使用 Mac 的自签证书；VR 入口由系统默认浏览器打开。\n'
          '• 进度每 5 秒及退出时自动保存，续播从上次位置开始。',
          style: TextStyle(fontSize: 13, height: 1.7, color: VelaColors.muted),
        ),
      ],
    );
  }

  Widget _row(String label, String value) {
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 88,
          child: Text(
            label,
            style: const TextStyle(fontSize: 13, color: VelaColors.muted),
          ),
        ),
        Expanded(
          child: SelectableText(
            value,
            style: const TextStyle(fontSize: 13, color: VelaColors.fg),
          ),
        ),
      ],
    );
  }
}
