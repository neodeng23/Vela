part of '../admin_page.dart';

// ─────────────────────────── Duplicates ───────────────────────────

/// 同一部片子重复组的默认保留项：后加进来的那个文件（created_at 最新，其次 id 最大）。
int latestAddedDuplicateFileId(List<Map<String, dynamic>> files) {
  if (files.isEmpty) return 0;
  var best = files.first;
  for (final f in files.skip(1)) {
    final a = asStr(f['created_at']);
    final b = asStr(best['created_at']);
    if (a.compareTo(b) > 0 || (a == b && asInt(f['id']) > asInt(best['id']))) {
      best = f;
    }
  }
  return asInt(best['id']);
}

/// 「替换」是否可用：正好两个文件、同来源（115/本地）、扩展名相同。
bool canReplaceDuplicateWork(List<Map<String, dynamic>> files) {
  if (files.length != 2) return false;
  String ext(Map<String, dynamic> f) {
    final n = asStr(f['file_name']);
    final i = n.lastIndexOf('.');
    return i > 0 ? n.substring(i).toLowerCase() : '';
  }

  return asStr(files[0]['library_source']) ==
          asStr(files[1]['library_source']) &&
      ext(files[0]) == ext(files[1]);
}

class _DuplicatesTab extends StatefulWidget {
  const _DuplicatesTab({required this.api});
  final ApiClient api;

  @override
  State<_DuplicatesTab> createState() => _DuplicatesTabState();
}

class _DuplicatesTabState extends State<_DuplicatesTab> {
  String _mode = 'sha1';
  Map<String, dynamic>? _data;
  bool _loading = true;
  String? _err;
  final Map<String, int> _keeps = {};
  String _busy = '';
  String _busyAct = '';
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _err = null;
    });
    try {
      final res = _mode == 'sha1'
          ? await widget.api.duplicates()
          : await widget.api.duplicatesWorks();
      if (!mounted) return;
      setState(() {
        _data = asMap(res);
        _loading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _err = friendlyError(e);
          _loading = false;
        });
      }
    }
  }

  void _switchMode(String mode) {
    if (_mode == mode) return;
    setState(() {
      _mode = mode;
      _data = null;
      _msg = '';
      _busy = '';
    });
    _load();
  }

  String _keyOf(Map<String, dynamic> g) =>
      _mode == 'sha1' ? asStr(g['sha1']) : asStr(g['key']);

  /// 点文件行里的作品名进详情页；返回时 AdminPage 还在栈下，tab/子页原样保留。
  void _openWork(Map<String, dynamic> f) {
    final id = asInt(f['work_id']);
    if (id <= 0) return;
    Navigator.of(context).push<void>(
      velaPageRoute<void>(
        builder: (_) => WorkDetailPage(
          api: widget.api,
          workId: id,
          title: asStr(f['work_title']).isNotEmpty
              ? asStr(f['work_title'])
              : asStr(f['file_name']),
        ),
      ),
    );
  }

  List<Map<String, dynamic>> _groupsOf(Map<String, dynamic>? data) {
    if (data == null) return const [];
    if (_mode == 'multidisc') return asMapList(data['multi_disc_items']);
    return asMapList(data['items']);
  }

  String get _dismissKind => _mode == 'sha1' ? 'media' : 'works';

  Future<void> _dismiss(Map<String, dynamic> g) async {
    final key = _keyOf(g);
    setState(() {
      _busy = key;
      _busyAct = 'dismiss';
      _msg = '';
    });
    try {
      await widget.api.dismissDuplicate(_dismissKind, key);
      if (!mounted) return;
      setState(() {
        _msg = _mode == 'multidisc' ? '已确认多碟片并隐藏该组' : '已标记为不是重复（全部保留），不再提示';
      });
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '操作失败：${friendlyError(e)}');
    } finally {
      if (mounted) {
        setState(() {
          _busy = '';
          _busyAct = '';
        });
      }
    }
  }

  Future<void> _restoreIgnored() async {
    try {
      await widget.api.restoreDuplicates(_dismissKind);
      if (!mounted) return;
      setState(() => _msg = '已恢复显示被忽略的分组');
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '恢复失败：${friendlyError(e)}');
    }
  }

  int _keepOf(Map<String, dynamic> g) {
    final key = _keyOf(g);
    final files = asMapList(g['files']);
    final saved = _keeps[key];
    if (saved != null && files.any((f) => asInt(f['id']) == saved)) {
      return saved;
    }
    if (files.isEmpty) return 0;
    if (_mode == 'works') return latestAddedDuplicateFileId(files);
    return asInt(files.first['id']);
  }

  Future<void> _resolve(Map<String, dynamic> g) async {
    final key = _keyOf(g);
    final keep = _keepOf(g);
    final files = asMapList(g['files']);
    final rest = files
        .where((f) => asInt(f['id']) != keep)
        .map((f) => asInt(f['id']))
        .toList();
    if (keep == 0 || rest.isEmpty) return;
    final title = _mode == 'sha1' ? '删除重复文件' : '删除同一部片子的重复文件';
    final what = _mode == 'sha1'
        ? '同组其余 ${rest.length} 个重复文件'
        : '同一部片子「${asStr(g['title'])}」的其余 ${rest.length} 个文件';
    final ok = await confirmAction(
      context,
      title: title,
      message: '保留文件 #$keep，删除$what？\n115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _busy = key;
      _busyAct = 'resolve';
      _msg = '';
    });
    try {
      final res = _mode == 'sha1'
          ? await widget.api.resolveDuplicates(
              keepFileId: keep,
              deleteFileIds: rest,
            )
          : await widget.api.resolveDuplicatesWorks(
              keepFileId: keep,
              deleteFileIds: rest,
            );
      final map = asMap(res);
      final deleted = asInt(map['deleted']);
      final failed = asInt(map['failed']);
      if (!mounted) return;
      setState(() {
        _msg = failed == 0
            ? '已保留 #$keep，删除 $deleted 个重复文件'
            : '完成：保留 #$keep，删除 $deleted 个，失败 $failed';
      });
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '删除失败：${friendlyError(e)}');
    } finally {
      if (mounted) {
        setState(() {
          _busy = '';
          _busyAct = '';
        });
      }
    }
  }

  Future<void> _replace(Map<String, dynamic> g) async {
    final key = _keyOf(g);
    final keep = _keepOf(g);
    final files = asMapList(g['files']);
    Map<String, dynamic>? keepFile;
    Map<String, dynamic>? other;
    for (final f in files) {
      if (asInt(f['id']) == keep) {
        keepFile = f;
      } else {
        other ??= f;
      }
    }
    final del = other;
    final kept = keepFile;
    if (kept == null || del == null) return;
    final delId = asInt(del['id']);
    final delLib = asStr(del['library_name']);
    final delRel = asStr(del['relative_path']);
    final ok = await confirmAction(
      context,
      title: '替换重复文件',
      message:
          '删除文件 #$delId（$delLib · $delRel），\n'
          '并把保留的文件 #$keep（${asStr(kept['library_name'])} · ${asStr(kept['relative_path'])}）移到它的位置？\n'
          '115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '替换',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _busy = key;
      _busyAct = 'replace';
      _msg = '';
    });
    try {
      final res = await widget.api.replaceWorkDuplicate(
        keepFileId: keep,
        deleteFileId: delId,
      );
      final map = asMap(res);
      if (!mounted) return;
      setState(() {
        _msg =
            '已用 #$keep 替换 #$delId（现位于 $delLib · ${asStr(map['relative_path'])}）';
      });
      _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '替换失败：${friendlyError(e)}');
    } finally {
      if (mounted) {
        setState(() {
          _busy = '';
          _busyAct = '';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final data = _data;
    final groups = _groupsOf(data);
    final ignored = data == null ? 0 : asInt(data['ignored_groups']);
    final multiCount = _mode == 'multidisc'
        ? 0
        : asInt(data?['multi_disc_groups']);
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '重复媒体',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '① 内容相同（SHA1 一致）；② 同一部片子（刮削一致/同作品重复文件）；③ 多碟片（同作品多段文件，不参与去重）。不是重复的分组可点「全部保留」隐藏该组。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
            _modeBtn('内容相同（SHA1）', _mode == 'sha1', () => _switchMode('sha1')),
            _modeBtn('同一部片子（刮削）', _mode == 'works', () => _switchMode('works')),
            _modeBtn(
              '多碟片${multiCount > 0 ? '（$multiCount）' : ''}',
              _mode == 'multidisc',
              () => _switchMode('multidisc'),
            ),
            if (ignored > 0)
              OutlinedButton(
                onPressed: _restoreIgnored,
                style: OutlinedButton.styleFrom(
                  visualDensity: VisualDensity.compact,
                ),
                child: Text('已忽略 $ignored 组 · 恢复显示'),
              ),
          ],
        ),
        if (_msg.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              _msg,
              style: const TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
          ),
        if (data != null &&
            _mode != 'multidisc' &&
            asInt(data['total_groups']) > 0)
          Padding(
            padding: const EdgeInsets.only(top: 12),
            child: Wrap(
              spacing: 10,
              runSpacing: 10,
              children: [
                _miniStat('重复分组', '${asInt(data['total_groups'])}'),
                _miniStat('重复文件', '${asInt(data['total_files'])}'),
                _miniStat('可释放空间', formatBytes(asInt(data['wasted_bytes']))),
              ],
            ),
          ),
        const SizedBox(height: 12),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else if (groups.isEmpty)
          Padding(
            padding: const EdgeInsets.all(32),
            child: Center(
              child: Text(
                _mode == 'sha1'
                    ? '没有发现内容重复的媒体文件'
                    : _mode == 'works'
                    ? '没有发现刮削到同一部片子的重复文件'
                    : '没有发现多碟片/多文件作品',
                style: const TextStyle(color: VelaColors.muted),
              ),
            ),
          )
        else
          for (final g in groups) _groupCard(g),
      ],
    );
  }

  Widget _modeBtn(String label, bool active, VoidCallback onTap) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
        decoration: BoxDecoration(
          color: active ? VelaColors.fg : VelaColors.surface,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(color: active ? VelaColors.fg : VelaColors.line),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            color: active ? VelaColors.bg : VelaColors.muted,
            fontWeight: active ? FontWeight.w600 : FontWeight.w400,
          ),
        ),
      ),
    );
  }

  Widget _miniStat(String label, String value) {
    return Container(
      width: 170,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: const TextStyle(fontSize: 11, color: VelaColors.muted),
          ),
          const SizedBox(height: 4),
          Text(
            value,
            style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w700),
          ),
        ],
      ),
    );
  }

  Widget _groupCard(Map<String, dynamic> g) {
    final key = _keyOf(g);
    final keep = _keepOf(g);
    final files = asMapList(g['files']);
    final count = asInt(g['count']);
    final title = _mode == 'sha1'
        ? '$count 个重复文件'
        : (asStr(g['title']).isNotEmpty ? asStr(g['title']) : '$count 个文件');
    final isMulti = _mode == 'multidisc';
    final meta = _mode == 'sha1'
        ? '${asStr(g['sha1']).substring(0, asStr(g['sha1']).length > 12 ? 12 : asStr(g['sha1']).length)} · 每个 ${formatBytes(asInt(g['size_bytes']))} · 可释放 ${formatBytes(asInt(g['wasted_bytes']))}'
        : isMulti
        ? '同一作品的多碟片/多文件（自动识别，不参与去重）${asStr(g['jav_number']).isNotEmpty ? ' · ${asStr(g['jav_number'])}' : ''} · 共 ${formatBytes(asInt(g['size_bytes']))}'
        : '${asStr(g['reason']) == 'same_work' ? '同一作品多个文件（疑似重复）' : '同一部影片（刮削一致）'}${asStr(g['jav_number']).isNotEmpty ? ' · ${asStr(g['jav_number'])}' : ''} · 可释放 ${formatBytes(asInt(g['wasted_bytes']))}';
    return Container(
      margin: const EdgeInsets.only(bottom: 12),
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              if (_mode == 'sha1')
                VelaTag(
                  asStr(g['sha1']).length > 12
                      ? asStr(g['sha1']).substring(0, 12)
                      : asStr(g['sha1']),
                )
              else
                const Icon(
                  Icons.movie_outlined,
                  size: 16,
                  color: VelaColors.dim,
                ),
              const SizedBox(width: 8),
              Flexible(
                child: Text(
                  title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  meta,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 11, color: VelaColors.muted),
                ),
              ),
              if (isMulti)
                OutlinedButton(
                  onPressed: _busy == key ? null : () => _dismiss(g),
                  style: OutlinedButton.styleFrom(
                    visualDensity: VisualDensity.compact,
                  ),
                  child: Text(
                    _busy == key && _busyAct == 'dismiss' ? '处理中…' : '确认保留全部',
                  ),
                )
              else ...[
                OutlinedButton(
                  onPressed: _busy == key ? null : () => _dismiss(g),
                  style: OutlinedButton.styleFrom(
                    visualDensity: VisualDensity.compact,
                  ),
                  child: Text(
                    _busy == key && _busyAct == 'dismiss' ? '处理中…' : '全部保留',
                  ),
                ),
                if (_mode == 'works' && canReplaceDuplicateWork(files)) ...[
                  const SizedBox(width: 6),
                  OutlinedButton(
                    onPressed: _busy == key ? null : () => _replace(g),
                    style: OutlinedButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                    ),
                    child: Text(
                      _busy == key && _busyAct == 'replace' ? '替换中…' : '替换',
                    ),
                  ),
                ],
                const SizedBox(width: 6),
                OutlinedButton(
                  onPressed: _busy == key ? null : () => _resolve(g),
                  style: OutlinedButton.styleFrom(
                    foregroundColor: Colors.red.shade300,
                    side: BorderSide(color: Colors.red.shade900),
                    visualDensity: VisualDensity.compact,
                  ),
                  child: Text(
                    _busy == key && _busyAct == 'resolve'
                        ? '删除中…'
                        : '删除其余 ${count - 1} 个',
                  ),
                ),
              ],
            ],
          ),
          const SizedBox(height: 8),
          for (final f in files)
            InkWell(
              onTap: isMulti
                  ? null
                  : () => setState(() => _keeps[key] = asInt(f['id'])),
              child: Container(
                margin: const EdgeInsets.only(bottom: 6),
                padding: const EdgeInsets.all(8),
                decoration: BoxDecoration(
                  color: !isMulti && asInt(f['id']) == keep
                      ? VelaColors.accent.withValues(alpha: 0.08)
                      : VelaColors.bg.withValues(alpha: 0.4),
                  borderRadius: BorderRadius.circular(8),
                  border: Border.all(
                    color: !isMulti && asInt(f['id']) == keep
                        ? VelaColors.accent.withValues(alpha: 0.6)
                        : Colors.white.withValues(alpha: 0.06),
                  ),
                ),
                child: Row(
                  children: [
                    if (!isMulti)
                      Icon(
                        asInt(f['id']) == keep
                            ? Icons.radio_button_checked
                            : Icons.radio_button_unchecked,
                        size: 16,
                        color: asInt(f['id']) == keep
                            ? VelaColors.accent
                            : VelaColors.dim,
                      ),
                    const SizedBox(width: 8),
                    if (asInt(f['poster_id']) > 0)
                      ClipRRect(
                        borderRadius: BorderRadius.circular(3),
                        child: SizedBox(
                          width: 36,
                          height: 48,
                          child: VelaImage(
                            api: widget.api,
                            url: '/image/${asInt(f['poster_id'])}',
                            width: 200,
                          ),
                        ),
                      )
                    else
                      Container(
                        width: 36,
                        height: 48,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          color: VelaColors.surface2,
                          borderRadius: BorderRadius.circular(3),
                        ),
                        child: const Text(
                          '无图',
                          style: TextStyle(fontSize: 9, color: VelaColors.dim),
                        ),
                      ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          if (asInt(f['work_id']) > 0)
                            InkWell(
                              onTap: () => _openWork(f),
                              child: Text(
                                asStr(f['work_title']).isNotEmpty
                                    ? asStr(f['work_title'])
                                    : asStr(f['file_name']),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(fontSize: 12),
                              ),
                            )
                          else
                            Text(
                              asStr(f['work_title']).isNotEmpty
                                  ? asStr(f['work_title'])
                                  : asStr(f['file_name']),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(fontSize: 12),
                            ),
                          Text(
                            '${asStr(f['library_name'])}（${asStr(f['library_source'])}） · ${asStr(f['relative_path'])}',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(width: 8),
                    Text(
                      formatBytes(asInt(f['size_bytes'])),
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    ),
                    const SizedBox(width: 8),
                    VelaTag(asInt(f['id']) == keep ? '保留' : '将删除'),
                  ],
                ),
              ),
            ),
        ],
      ),
    );
  }
}
