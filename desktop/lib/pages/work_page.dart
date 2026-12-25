import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../api.dart';
import '../models.dart';
import '../theme.dart';
import '../widgets.dart';
import 'player_page.dart';

/// Work detail + inline player (player opens below the intro, never replaces
/// the intro). Backed by the shared media_kit PlayerPanel.
class WorkDetailPage extends StatefulWidget {
  const WorkDetailPage({
    super.key,
    required this.api,
    required this.workId,
    required this.title,
    this.autoplay = false,
  });

  final ApiClient api;
  final int workId;
  final String title;
  final bool autoplay;

  @override
  State<WorkDetailPage> createState() => _WorkDetailPageState();
}

class _WorkDetailPageState extends State<WorkDetailPage> {
  final _playerKey = GlobalKey();
  bool _loading = true;
  String? _error;
  WorkDetail? _detail;
  MediaFileRef? _activeFile;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load({bool silent = false}) async {
    if (!silent) setState(() => _loading = true);
    try {
      final d = await widget.api.work(widget.workId);
      if (!mounted) return;
      var nextActive = _activeFile;
      if (!silent && widget.autoplay && nextActive == null) {
        final videos = d.files
            .where((f) => f.valid != 0 && f.fileKind == 'video')
            .toList();
        if (videos.isNotEmpty) nextActive = videos.first;
      }
      setState(() {
        _detail = d;
        _activeFile = nextActive;
        _error = null;
        _loading = false;
      });
      if (nextActive != null) _scrollToPlayer();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = friendlyError(e);
        _loading = false;
      });
    }
  }

  void _scrollToPlayer() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final ctx = _playerKey.currentContext;
      if (ctx == null) return;
      Scrollable.ensureVisible(
        ctx,
        duration: const Duration(milliseconds: 260),
        curve: Curves.easeOut,
        alignment: 0.04,
      );
    });
  }

  Future<void> _openVr() async {
    final url = '${widget.api.baseUrl}/vr/${widget.workId}';
    final ok = await launchUrl(
      Uri.parse(url),
      mode: LaunchMode.externalApplication,
    );
    if (!ok && mounted) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('无法打开浏览器：$url')));
    }
  }

  void _play(WorkDetail d, MediaFileRef file) {
    if (file.fileKind.isNotEmpty && file.fileKind != 'video') return;
    setState(() => _activeFile = file);
    _scrollToPlayer();
  }

  void _closePlayer() {
    setState(() => _activeFile = null);
  }

  int _resumeSec(WorkDetail d, MediaFileRef file) {
    final prog = d.progress;
    if (prog == null || prog.finished) return 0;
    return prog.positionSec > 5 ? prog.positionSec : 0;
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Column(
        children: [
          VelaHeader(
            title: _detail?.title ?? widget.title,
            leading: const VelaBackButton(),
          ),
          Expanded(
            child: _loading
                ? const Center(child: CircularProgressIndicator())
                : _error != null && _detail == null
                ? ErrorRetry(message: _error!, onRetry: _load)
                : _detail == null
                ? const SizedBox.shrink()
                : _buildDetail(_detail!),
          ),
        ],
      ),
    );
  }

  Widget _buildDetail(WorkDetail d) {
    final posterId = d.posterImageId;
    final landscape = d.coverShape == 'landscape';
    final posterW = landscape ? 360.0 : 200.0;
    final posterH = landscape ? 240.0 : 300.0;
    final meta = [
      if (d.year > 0) '${d.year}',
      if (d.javNumber.isNotEmpty) d.javNumber,
      if (d.rating > 0) '★ ${d.rating.toStringAsFixed(1)}',
      if (d.durationSec > 0) formatDuration(d.durationSec),
      if (d.releaseDate.isNotEmpty) d.releaseDate,
    ].join(' · ');
    final playable = d.files
        .where((f) => f.valid != 0 && f.fileKind == 'video')
        .toList();
    final hasProgress =
        d.progress != null &&
        !d.progress!.finished &&
        d.progress!.positionSec > 5;
    final seen = <int>{};
    final persons = d.persons.where((p) => seen.add(p.id)).toList();
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 20, 24, 40),
      children: [
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            ClipRRect(
              borderRadius: BorderRadius.circular(4),
              child: SizedBox(
                width: posterW,
                height: posterH,
                child: posterId > 0
                    ? Image.network(
                        widget.api.imageUrl(posterId, width: 480),
                        fit: BoxFit.cover,
                        errorBuilder: (_, _, _) => Container(
                          color: VelaColors.surface2,
                          child: const Icon(
                            Icons.movie_outlined,
                            color: VelaColors.dim,
                            size: 36,
                          ),
                        ),
                      )
                    : Container(
                        color: VelaColors.surface2,
                        child: const Icon(
                          Icons.movie_outlined,
                          color: VelaColors.dim,
                          size: 36,
                        ),
                      ),
              ),
            ),
            const SizedBox(width: 24),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    d.title,
                    style: const TextStyle(
                      fontSize: 24,
                      fontWeight: FontWeight.w700,
                      height: 1.25,
                    ),
                  ),
                  if (d.originalTitle.isNotEmpty && d.originalTitle != d.title)
                    Padding(
                      padding: const EdgeInsets.only(top: 4),
                      child: Text(
                        d.originalTitle,
                        style: const TextStyle(
                          fontSize: 14,
                          color: VelaColors.muted,
                        ),
                      ),
                    ),
                  if (meta.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(top: 10),
                      child: Text(
                        meta,
                        style: const TextStyle(
                          fontSize: 13,
                          color: VelaColors.muted,
                        ),
                      ),
                    ),
                  const SizedBox(height: 10),
                  _infoLines(d),
                  const SizedBox(height: 16),
                  Wrap(
                    spacing: 10,
                    runSpacing: 10,
                    children: [
                      FilledButton.icon(
                        onPressed: playable.isEmpty
                            ? null
                            : () => _play(d, playable.first),
                        icon: const Icon(Icons.play_arrow, size: 20),
                        label: Text(
                          hasProgress
                              ? '继续播放 ${formatDuration(d.progress!.positionSec)}'
                              : '播放',
                        ),
                      ),
                      OutlinedButton.icon(
                        onPressed: _openVr,
                        icon: const Icon(Icons.view_in_ar, size: 18),
                        label: const Text('在浏览器中打开 VR'),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ],
        ),
        if (d.synopsis.isNotEmpty) ...[
          const SectionTitle('简介'),
          Text(
            d.synopsis,
            style: const TextStyle(
              fontSize: 13,
              height: 1.6,
              color: VelaColors.fg,
            ),
          ),
        ],
        if (persons.isNotEmpty) ...[
          const SectionTitle('演员'),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final p in persons)
                Chip(
                  label: Text(p.name, style: const TextStyle(fontSize: 12)),
                  backgroundColor: VelaColors.surface2,
                  side: const BorderSide(color: VelaColors.line),
                  visualDensity: VisualDensity.compact,
                ),
            ],
          ),
        ],
        if (d.tags.isNotEmpty) ...[
          const SectionTitle('标签'),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final t in d.tags)
                Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 10,
                    vertical: 5,
                  ),
                  decoration: BoxDecoration(
                    color: VelaColors.surface,
                    borderRadius: BorderRadius.circular(999),
                    border: Border.all(color: VelaColors.line),
                  ),
                  child: Text(
                    t.name,
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
            ],
          ),
        ],
        if (_activeFile != null) ...[
          const SizedBox(height: 8),
          Container(
            key: _playerKey,
            padding: const EdgeInsets.only(top: 12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    const Icon(
                      Icons.play_circle_outline,
                      size: 18,
                      color: VelaColors.accent,
                    ),
                    const SizedBox(width: 6),
                    Expanded(
                      child: Text(
                        '正在播放 · ${_activeFile!.fileName}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 14,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    TextButton.icon(
                      onPressed: _closePlayer,
                      icon: const Icon(Icons.close, size: 16),
                      label: const Text('收起播放器'),
                      style: TextButton.styleFrom(
                        foregroundColor: VelaColors.muted,
                        visualDensity: VisualDensity.compact,
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                Center(
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 1100),
                    child: PlayerPanel(
                      key: ValueKey(_activeFile!.id),
                      api: widget.api,
                      workId: d.id,
                      fileId: _activeFile!.id,
                      resumeSec: _resumeSec(d, _activeFile!),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
        const SectionTitle('媒体源'),
        if (playable.isEmpty)
          const Text(
            '没有可播放的媒体文件',
            style: TextStyle(color: VelaColors.muted, fontSize: 13),
          )
        else
          for (final f in playable)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: InkWell(
                borderRadius: BorderRadius.circular(6),
                onTap: () => _play(d, f),
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 14,
                    vertical: 12,
                  ),
                  decoration: BoxDecoration(
                    color: VelaColors.surface,
                    borderRadius: BorderRadius.circular(6),
                    border: Border.all(color: VelaColors.line),
                  ),
                  child: Row(
                    children: [
                      const Icon(
                        Icons.play_circle_outline,
                        color: VelaColors.accent,
                        size: 22,
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              f.fileName,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(fontSize: 14),
                            ),
                            const SizedBox(height: 2),
                            Text(
                              [
                                if (f.relativePath.isNotEmpty &&
                                    f.relativePath != f.fileName)
                                  f.relativePath,
                                if (f.sizeBytes > 0) formatBytes(f.sizeBytes),
                              ].join(' · '),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                fontSize: 12,
                                color: VelaColors.muted,
                              ),
                            ),
                          ],
                        ),
                      ),
                      const Icon(
                        Icons.chevron_right,
                        color: VelaColors.dim,
                        size: 20,
                      ),
                    ],
                  ),
                ),
              ),
            ),
      ],
    );
  }

  Widget _infoLines(WorkDetail d) {
    final lines = <String>[
      if (d.maker.isNotEmpty) '制作：${d.maker}',
      if (d.label.isNotEmpty) '厂牌：${d.label}',
      if (d.director.isNotEmpty) '导演：${d.director}',
      if (d.seriesName.isNotEmpty) '系列：${d.seriesName}',
      if (d.releaseFamily.isNotEmpty) '分类：${d.releaseFamily}',
    ];
    if (lines.isEmpty) return const SizedBox.shrink();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        for (final l in lines)
          Padding(
            padding: const EdgeInsets.only(bottom: 2),
            child: Text(
              l,
              style: const TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
          ),
      ],
    );
  }
}
