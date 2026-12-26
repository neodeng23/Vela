import 'package:flutter/material.dart';

import '../player_prefs.dart';
import '../theme.dart';
import '../widgets.dart';

class SettingsPlaybackPage extends StatefulWidget {
  const SettingsPlaybackPage({super.key});

  @override
  State<SettingsPlaybackPage> createState() => _SettingsPlaybackPageState();
}

class _SettingsPlaybackPageState extends State<SettingsPlaybackPage> {
  int _subtitleSize = PlayerPrefs.defaultSubtitleSize;
  String _subtitleColor = PlayerPrefs.defaultSubtitleColor;
  String _subtitleBackground = PlayerPrefs.defaultSubtitleBackground;
  bool _rememberTracks = PlayerPrefs.defaultRememberTracks;
  String _defaultSubtitleLanguage = PlayerPrefs.defaultSubtitleLanguageValue;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    await PlayerPrefs.ensureLoaded();
    if (!mounted) return;
    setState(() {
      _subtitleSize = PlayerPrefs.subtitleSize;
      _subtitleColor = PlayerPrefs.subtitleColor;
      _subtitleBackground = PlayerPrefs.subtitleBackground;
      _rememberTracks = PlayerPrefs.rememberTracks;
      _defaultSubtitleLanguage = PlayerPrefs.defaultSubtitleLanguage;
    });
  }

  Future<void> _save() async {
    PlayerPrefs.subtitleSize = _subtitleSize;
    PlayerPrefs.subtitleColor = _subtitleColor;
    PlayerPrefs.subtitleBackground = _subtitleBackground;
    PlayerPrefs.rememberTracks = _rememberTracks;
    PlayerPrefs.defaultSubtitleLanguage = _defaultSubtitleLanguage;
    await PlayerPrefs.save();
    if (!mounted) return;
    setState(() => _msg = '已保存到本机（下次进入播放页生效）');
  }

  Future<void> _reset() async {
    await PlayerPrefs.resetAndSave();
    if (!mounted) return;
    setState(() {
      _subtitleSize = PlayerPrefs.defaultSubtitleSize;
      _subtitleColor = PlayerPrefs.defaultSubtitleColor;
      _subtitleBackground = PlayerPrefs.defaultSubtitleBackground;
      _rememberTracks = PlayerPrefs.defaultRememberTracks;
      _defaultSubtitleLanguage = PlayerPrefs.defaultSubtitleLanguageValue;
      _msg = '已恢复默认值';
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Column(
        children: [
          const VelaHeader(title: '播放设置', leading: VelaBackButton()),
          Expanded(
            child: ListView(
              padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
              children: [
                _section('字幕与轨道', [
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('记住音轨 / 字幕选择', style: TextStyle(fontSize: 14)),
                    subtitle: const Text(
                      '按作品记住上次选择的音轨和字幕轨（存服务端 play_progress）',
                      style: TextStyle(fontSize: 12, color: VelaColors.muted),
                    ),
                    value: _rememberTracks,
                    activeTrackColor: VelaColors.accent,
                    onChanged: (v) => setState(() => _rememberTracks = v),
                  ),
                  Row(
                    children: [
                      const Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text('默认字幕语言', style: TextStyle(fontSize: 14)),
                            Text(
                              '没有记住的字幕选择时自动选这一轨',
                              style: TextStyle(
                                fontSize: 12,
                                color: VelaColors.muted,
                              ),
                            ),
                          ],
                        ),
                      ),
                      DropdownButton<String>(
                        value: _defaultSubtitleLanguage,
                        dropdownColor: VelaColors.surface2,
                        underline: const SizedBox.shrink(),
                        items: const [
                          DropdownMenuItem(value: 'zh', child: Text('中文')),
                          DropdownMenuItem(value: 'ja', child: Text('日文')),
                          DropdownMenuItem(value: 'en', child: Text('英文')),
                          DropdownMenuItem(value: 'off', child: Text('不自动选')),
                        ],
                        onChanged: (v) {
                          if (v != null) {
                            setState(() => _defaultSubtitleLanguage = v);
                          }
                        },
                      ),
                    ],
                  ),
                ]),
                _section('字幕外观', [
                  Row(
                    children: [
                      Expanded(
                        child: _dropdown(
                          '字幕字号',
                          _subtitleSize.toString(),
                          {
                            '16': '小（16px）',
                            '22': '中（22px）',
                            '28': '大（28px）',
                          },
                          (v) => setState(
                            () => _subtitleSize = int.parse(v!),
                          ),
                        ),
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: _dropdown(
                          '字幕颜色',
                          _subtitleColor,
                          const {
                            '#ffffff': '白色',
                            '#ffe27a': '黄色',
                            '#7df9ff': '青色',
                          },
                          (v) => setState(() => _subtitleColor = v!),
                        ),
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: _dropdown(
                          '字幕背景',
                          _subtitleBackground,
                          const {
                            'transparent': '透明',
                            'rgba(0,0,0,0.65)': '半透明黑',
                            '#000000': '纯黑',
                          },
                          (v) => setState(() => _subtitleBackground = v!),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                  Container(
                    height: 110,
                    alignment: Alignment.bottomCenter,
                    padding: const EdgeInsets.only(bottom: 10),
                    decoration: BoxDecoration(
                      color: Colors.black,
                      borderRadius: BorderRadius.circular(8),
                    ),
                    child: Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 8,
                        vertical: 2,
                      ),
                      decoration: BoxDecoration(
                        color: _parseColor(_subtitleBackground),
                        borderRadius: BorderRadius.circular(3),
                      ),
                      child: Text(
                        '这是一条字幕预览 · Vela',
                        style: TextStyle(
                          fontSize: _subtitleSize.toDouble().clamp(16, 24),
                          color: _parseColor(_subtitleColor),
                        ),
                      ),
                    ),
                  ),
                ]),
                _section('播放器记忆', [
                  Text(
                    '音量、静音、倍速会自动记忆（本机 vela-data/player_prefs.json）。当前默认：音量 ${(PlayerPrefs.volume * 100).round()}% · ${PlayerPrefs.muted ? '静音' : '有声'} · ${PlayerPrefs.rate}x。',
                    style: const TextStyle(
                      fontSize: 12,
                      height: 1.6,
                      color: VelaColors.muted,
                    ),
                  ),
                ]),
                Row(
                  children: [
                    FilledButton.icon(
                      onPressed: _save,
                      icon: const Icon(Icons.save, size: 16),
                      label: const Text('保存'),
                    ),
                    const SizedBox(width: 10),
                    OutlinedButton.icon(
                      onPressed: _reset,
                      icon: const Icon(Icons.restart_alt, size: 16),
                      label: const Text('恢复默认并保存'),
                    ),
                    if (_msg.isNotEmpty) ...[
                      const SizedBox(width: 12),
                      Text(
                        _msg,
                        style: const TextStyle(
                          fontSize: 12,
                          color: VelaColors.muted,
                        ),
                      ),
                    ],
                  ],
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _section(String title, List<Widget> children) {
    return Container(
      margin: const EdgeInsets.only(bottom: 16),
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            title,
            style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 10),
          ...children,
        ],
      ),
    );
  }

  Widget _dropdown(
    String label,
    String value,
    Map<String, String> options,
    ValueChanged<String?> onChanged,
  ) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: const TextStyle(fontSize: 12, color: VelaColors.muted)),
        const SizedBox(height: 4),
        DropdownButtonFormField<String>(
          initialValue: options.containsKey(value) ? value : options.keys.first,
          decoration: const InputDecoration(isDense: true),
          dropdownColor: VelaColors.surface2,
          items: [
            for (final e in options.entries)
              DropdownMenuItem(value: e.key, child: Text(e.value)),
          ],
          onChanged: onChanged,
        ),
      ],
    );
  }

  Color _parseColor(String value) {
    final v = value.trim();
    if (v == 'transparent') return Colors.transparent;
    if (v.startsWith('rgba')) {
      final parts = v
          .replaceAll('rgba(', '')
          .replaceAll(')', '')
          .split(',');
      if (parts.length == 4) {
        final r = int.tryParse(parts[0].trim()) ?? 0;
        final g = int.tryParse(parts[1].trim()) ?? 0;
        final b = int.tryParse(parts[2].trim()) ?? 0;
        final a = double.tryParse(parts[3].trim()) ?? 0.65;
        return Color.fromRGBO(r, g, b, a);
      }
    }
    if (v.startsWith('#') && v.length == 7) {
      final n = int.tryParse(v.substring(1), radix: 16);
      if (n != null) return Color(0xFF000000 | n);
    }
    return Colors.white;
  }
}
