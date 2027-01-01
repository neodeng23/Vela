part of '../work_page.dart';

class _RenameDialog extends StatefulWidget {
  const _RenameDialog({required this.api, required this.file});
  final ApiClient api;
  final MediaFileRef file;

  @override
  State<_RenameDialog> createState() => _RenameDialogState();
}

class _RenameDialogState extends State<_RenameDialog> {
  late final TextEditingController _ctrl;
  bool _busy = false;
  String _err = '';

  @override
  void initState() {
    super.initState();
    _ctrl = TextEditingController(text: widget.file.fileName);
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final next = _ctrl.text.trim();
    if (next.isEmpty) {
      setState(() => _err = '文件名不能为空');
      return;
    }
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      final res = await widget.api.renameFile(widget.file.id, next);
      if (mounted) Navigator.of(context).pop(res);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: const Text('重命名媒体文件', style: TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 420,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              '${widget.file.relativePath} · 扩展名不可修改',
              style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _ctrl,
              autofocus: true,
              onSubmitted: (_) => _submit(),
              decoration: const InputDecoration(labelText: '文件名'),
            ),
            if (_err.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  _err,
                  style: TextStyle(fontSize: 12, color: Colors.red.shade300),
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(null),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: Text(_busy ? '保存中…' : '确认改名'),
        ),
      ],
    );
  }
}

class _DeleteDialog extends StatefulWidget {
  const _DeleteDialog({required this.api, required this.file});
  final ApiClient api;
  final MediaFileRef file;

  @override
  State<_DeleteDialog> createState() => _DeleteDialogState();
}

class _DeleteDialogState extends State<_DeleteDialog> {
  bool _busy = false;
  String _err = '';

  Future<void> _submit() async {
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      final workDeleted = await widget.api.deleteFile(widget.file.id);
      if (mounted) {
        Navigator.of(context).pop(workDeleted ? 'work_deleted' : 'ok');
      }
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: const Text('删除媒体文件', style: TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 440,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              widget.file.relativePath,
              style: const TextStyle(fontSize: 11, color: VelaColors.muted),
            ),
            const SizedBox(height: 10),
            Text(
              '将删除「${widget.file.fileName}」（${formatBytes(widget.file.sizeBytes)}）。115 文件会进入回收站，本地文件直接删除且不可恢复；这是该作品最后一个文件时，作品记录（含刮削资料、标签、封面）一并删除。',
              style: TextStyle(
                fontSize: 12,
                height: 1.6,
                color: Colors.red.shade200,
              ),
            ),
            if (_err.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                  _err,
                  style: TextStyle(fontSize: 12, color: Colors.red.shade300),
                ),
              ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(null),
          child: const Text('取消'),
        ),
        FilledButton(
          style: FilledButton.styleFrom(backgroundColor: Colors.red.shade700),
          onPressed: _busy ? null : _submit,
          child: Text(_busy ? '删除中…' : '确认删除'),
        ),
      ],
    );
  }
}

class MoveDialog extends StatefulWidget {
  const MoveDialog({
    super.key,
    required this.api,
    required this.sourceLibraryId,
    required this.itemLabel,
    required this.onMove,
    this.title = '移动媒体文件',
  });

  final ApiClient api;
  final int sourceLibraryId;
  final String itemLabel;
  final String title;

  /// Performs the move to (targetLibraryId, targetCid, targetPath). Throwing
  /// keeps the dialog open and shows the error inline. `progress(done, total)`
  /// drives the dialog's progress bar (multi-item moves call it per item).
  final Future<void> Function(
    int targetLibraryId,
    String? targetCid,
    String? targetPath,
    void Function(int done, int total) progress,
  )
  onMove;

  @override
  State<MoveDialog> createState() => _MoveDialogState();
}

class _MoveDialogState extends State<MoveDialog> {
  List<Library> _all = const [];
  int _targetId = 0;
  bool _loadingLibs = true;
  List<Map<String, dynamic>> _dirs = const [];
  bool _browseLoading = false;
  String? _browseErr;
  final List<({String cid, String name})> _cidStack = [];
  String _path = '';
  final _filterCtrl = TextEditingController();
  bool _busy = false;
  String _err = '';
  List<Map<String, dynamic>> _searchItems = const [];
  bool _searchLoading = false;
  String _searchErr = '';
  Timer? _searchDebounce;
  int _searchSeq = 0;
  int _progressDone = 0;
  int _progressTotal = 0;

  @override
  void initState() {
    super.initState();
    _targetId = widget.sourceLibraryId;
    _loadLibs();
  }

  @override
  void dispose() {
    _searchDebounce?.cancel();
    _filterCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadLibs() async {
    try {
      final libs = await widget.api.libraries();
      if (!mounted) return;
      setState(() {
        _all = libs;
        _loadingLibs = false;
        _targetId = _defaultTargetId(libs);
      });
      _resetTarget();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loadingLibs = false;
        _err = friendlyError(e);
      });
    }
  }

  Library? get _target {
    for (final l in _all) {
      if (l.id == _targetId) return l;
    }
    return null;
  }

  /// 默认目标库：优先 J（归档的常驻目标库），没有 J（或来源不同源）就沿用来源库。
  int _defaultTargetId(List<Library> libs) {
    final sourceLib = libs
        .where((l) => l.id == widget.sourceLibraryId)
        .firstOrNull;
    final targets = sourceLib == null
        ? libs
        : libs.where((l) => l.source == sourceLib.source).toList();
    for (final l in targets) {
      if (l.name == 'J') return l.id;
    }
    return widget.sourceLibraryId;
  }

  void _resetTarget() {
    final t = _target;
    _cidStack.clear();
    _path = '';
    _dirs = const [];
    _searchDebounce?.cancel();
    _searchSeq++;
    _filterCtrl.clear();
    _searchItems = const [];
    _searchLoading = false;
    _searchErr = '';
    if (t != null && t.source == '115' && t.rootCid.isNotEmpty) {
      _cidStack.add((cid: t.rootCid, name: t.name));
      _browse();
    } else if (t != null) {
      _browse();
    }
  }

  Future<void> _browse() async {
    final t = _target;
    if (t == null) return;
    setState(() {
      _browseLoading = true;
      _browseErr = null;
    });
    try {
      dynamic res;
      if (t.source == '115') {
        final cid = _cidStack.isEmpty ? '' : _cidStack.last.cid;
        if (cid.isEmpty) {
          setState(() {
            _browseLoading = false;
            _dirs = const [];
          });
          return;
        }
        res = await widget.api.browse115(cid);
      } else {
        res = await widget.api.browseFs(t.id, _path);
      }
      if (!mounted) return;
      final map = asMap(res);
      final raw = map['dirs'];
      final dirs = <Map<String, dynamic>>[];
      if (raw is List) {
        for (final d in raw) {
          if (d is Map) {
            dirs.add({
              'key': t.source == '115' ? asStr(d['id']) : asStr(d),
              'name': t.source == '115' ? asStr(d['name']) : asStr(d),
            });
          } else {
            dirs.add({'key': asStr(d), 'name': asStr(d)});
          }
        }
      }
      setState(() {
        _dirs = dirs;
        _browseLoading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _browseErr = friendlyError(e);
        _browseLoading = false;
      });
    }
  }

  Future<void> _createFolder() async {
    final name = _filterCtrl.text.trim();
    final t = _target;
    if (name.isEmpty || t == null) return;
    try {
      await widget.api.createFolder(
        libraryId: t.id,
        parentCid: t.source == '115'
            ? (_cidStack.isEmpty ? null : _cidStack.last.cid)
            : null,
        parentPath: t.source == '115' ? null : _path,
        name: name,
      );
      _searchDebounce?.cancel();
      _searchSeq++;
      _filterCtrl.clear();
      if (mounted) {
        setState(() {
          _searchItems = const [];
          _searchLoading = false;
          _searchErr = '';
        });
      }
      await _browse();
    } catch (e) {
      if (mounted) setState(() => _err = '新建文件夹失败：${friendlyError(e)}');
    }
  }

  void _scheduleFolderSearch(String q) {
    _searchDebounce?.cancel();
    if (q.isEmpty) {
      _searchSeq++;
      setState(() {
        _searchItems = const [];
        _searchLoading = false;
        _searchErr = '';
      });
      return;
    }
    _searchDebounce = Timer(const Duration(milliseconds: 280), () {
      _runFolderSearch(q);
    });
  }

  /// 搜索框非空时全库搜文件夹（不是只过滤当前层级）。
  Future<void> _runFolderSearch(String q) async {
    final t = _target;
    if (t == null) return;
    final seq = ++_searchSeq;
    setState(() {
      _searchLoading = true;
      _searchErr = '';
    });
    try {
      final items = await widget.api.searchFolders(t.id, q);
      if (!mounted || seq != _searchSeq) return;
      setState(() {
        _searchItems = items;
        _searchLoading = false;
      });
    } catch (e) {
      if (!mounted || seq != _searchSeq) return;
      setState(() {
        _searchErr = friendlyError(e);
        _searchLoading = false;
      });
    }
  }

  /// 跳到全库搜索结果里的文件夹（115 需要先取回祖先链重建面包屑）。
  Future<void> _jumpToSearchHit(Map<String, dynamic> hit) async {
    final t = _target;
    if (t == null) return;
    _searchDebounce?.cancel();
    _searchSeq++;
    _filterCtrl.clear();
    setState(() {
      _searchItems = const [];
      _searchLoading = false;
      _searchErr = '';
    });
    if (t.source != '115') {
      setState(() => _path = asStr(hit['path']));
      _browse();
      return;
    }
    final cid = asStr(hit['cid']);
    if (cid.isEmpty) {
      setState(() => _err = '该文件夹没有 115 cid，无法进入');
      return;
    }
    setState(() => _browseLoading = true);
    try {
      final chain = await widget.api.categoryPath115(cid);
      if (!mounted) return;
      var start = 0;
      for (var i = 0; i < chain.length; i++) {
        if (chain[i].cid == t.rootCid) {
          start = i;
          break;
        }
      }
      setState(() {
        _cidStack
          ..clear()
          ..addAll(chain.sublist(start));
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _browseLoading = false;
        _err = '进入文件夹失败：${friendlyError(e)}';
      });
      return;
    }
    _browse();
  }

  Widget _buildBrowserPanel(Library t) {
    final query = _filterCtrl.text.trim();
    if (query.isNotEmpty) {
      if (_searchLoading) {
        return const Center(
          child: SizedBox(
            width: 18,
            height: 18,
            child: CircularProgressIndicator(strokeWidth: 2),
          ),
        );
      }
      if (_searchErr.isNotEmpty) {
        return Center(
          child: Text(
            _searchErr,
            style: TextStyle(fontSize: 12, color: Colors.red.shade300),
          ),
        );
      }
      if (_searchItems.isEmpty) {
        return Center(
          child: Text(
            '全库没有匹配「$query」的文件夹，可点右侧新建',
            style: const TextStyle(fontSize: 12, color: VelaColors.dim),
          ),
        );
      }
      return Material(
        color: Colors.transparent,
        child: ListView(
          children: [
            for (final hit in _searchItems)
              ListTile(
                dense: true,
                leading: const Icon(
                  Icons.folder,
                  size: 18,
                  color: Colors.amber,
                ),
                title: Text(
                  asStr(hit['name']),
                  style: const TextStyle(fontSize: 12),
                ),
                subtitle: Text(
                  asStr(hit['path']),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 11, color: VelaColors.dim),
                ),
                trailing: Text(
                  '${asInt(hit['count'])} 个文件',
                  style: const TextStyle(fontSize: 11, color: VelaColors.muted),
                ),
                onTap: () => _jumpToSearchHit(hit),
              ),
          ],
        ),
      );
    }
    if (_browseLoading) {
      return const Center(
        child: SizedBox(
          width: 18,
          height: 18,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      );
    }
    if (_browseErr != null) {
      return Center(
        child: Text(
          _browseErr!,
          style: TextStyle(fontSize: 12, color: Colors.red.shade300),
        ),
      );
    }
    if (_dirs.isEmpty) {
      return const Center(
        child: Text(
          '当前文件夹内没有子文件夹',
          style: TextStyle(fontSize: 12, color: VelaColors.dim),
        ),
      );
    }
    return Material(
      color: Colors.transparent,
      child: ListView(
        children: [
          for (final d in _dirs)
            ListTile(
              dense: true,
              leading: const Icon(Icons.folder, size: 18, color: Colors.amber),
              title: Text(
                asStr(d['name']),
                style: const TextStyle(fontSize: 12),
              ),
              onTap: () {
                _filterCtrl.clear();
                if (t.source == '115') {
                  setState(
                    () => _cidStack.add((
                      cid: asStr(d['key']),
                      name: asStr(d['name']),
                    )),
                  );
                } else {
                  setState(
                    () => _path = _path.isEmpty
                        ? asStr(d['name'])
                        : '$_path/${asStr(d['name'])}',
                  );
                }
                _browse();
              },
            ),
        ],
      ),
    );
  }

  Future<void> _submit() async {
    final t = _target;
    if (t == null) {
      setState(() => _err = '请选择目标媒体库');
      return;
    }
    setState(() {
      _busy = true;
      _err = '';
      _progressDone = 0;
      _progressTotal = 0;
    });
    void onProgress(int done, int total) {
      if (!mounted) return;
      setState(() {
        _progressDone = done;
        _progressTotal = total;
      });
    }

    try {
      if (t.source == '115') {
        if (_cidStack.isEmpty) throw ApiException(0, '115 媒体库缺少 root_cid');
        await widget.onMove(t.id, _cidStack.last.cid, null, onProgress);
      } else {
        await widget.onMove(t.id, null, _path, onProgress);
      }
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final sourceLib = _all
        .where((l) => l.id == widget.sourceLibraryId)
        .firstOrNull;
    final targets = sourceLib == null
        ? _all
        : _all.where((l) => l.source == sourceLib.source).toList();
    final t = _target;
    final crumbs = t == null
        ? <({String cid, String name})>[]
        : t.source == '115'
        ? _cidStack
        : [
            (cid: '', name: t.name),
            ..._path
                .split('/')
                .where((e) => e.isNotEmpty)
                .toList()
                .asMap()
                .entries
                .map((e) => (cid: e.value, name: e.value)),
          ];
    return AlertDialog(
      backgroundColor: VelaColors.surface,
      title: Text(widget.title, style: const TextStyle(fontSize: 16)),
      content: SizedBox(
        width: 560,
        child: _loadingLibs
            ? const Padding(
                padding: EdgeInsets.all(24),
                child: Center(child: CircularProgressIndicator()),
              )
            : Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    widget.itemLabel,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 11,
                      color: VelaColors.muted,
                    ),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<int>(
                    initialValue: _targetId == 0 ? null : _targetId,
                    decoration: const InputDecoration(labelText: '目标媒体库'),
                    dropdownColor: VelaColors.surface2,
                    items: [
                      for (final l in targets)
                        DropdownMenuItem(
                          value: l.id,
                          child: Text('${l.name}（${l.source}）'),
                        ),
                    ],
                    onChanged: (v) {
                      if (v == null) return;
                      setState(() => _targetId = v);
                      _resetTarget();
                    },
                  ),
                  if (t != null) ...[
                    const SizedBox(height: 10),
                    Container(
                      padding: const EdgeInsets.all(10),
                      decoration: BoxDecoration(
                        color: VelaColors.bg.withValues(alpha: 0.7),
                        borderRadius: BorderRadius.circular(8),
                        border: Border.all(color: Colors.white12),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Wrap(
                            spacing: 4,
                            runSpacing: 4,
                            crossAxisAlignment: WrapCrossAlignment.center,
                            children: [
                              for (var i = 0; i < crumbs.length; i++) ...[
                                if (i > 0)
                                  const Icon(
                                    Icons.chevron_right,
                                    size: 13,
                                    color: VelaColors.dim,
                                  ),
                                InkWell(
                                  onTap: () {
                                    if (t.source == '115') {
                                      setState(
                                        () => _cidStack.removeRange(
                                          i + 1,
                                          _cidStack.length,
                                        ),
                                      );
                                    } else if (i == 0) {
                                      setState(() => _path = '');
                                    } else {
                                      final parts = _path.split('/');
                                      setState(
                                        () => _path = parts.take(i).join('/'),
                                      );
                                    }
                                    _browse();
                                  },
                                  child: Text(
                                    crumbs[i].name,
                                    style: TextStyle(
                                      fontSize: 11,
                                      color: i == crumbs.length - 1
                                          ? VelaColors.fg
                                          : VelaColors.muted,
                                    ),
                                  ),
                                ),
                              ],
                              if (t.source == '115' && t.rootCid.isEmpty)
                                Text(
                                  '该库没有 root_cid',
                                  style: TextStyle(
                                    fontSize: 11,
                                    color: Colors.red.shade300,
                                  ),
                                ),
                            ],
                          ),
                          const SizedBox(height: 6),
                          Container(
                            height: 180,
                            decoration: BoxDecoration(
                              color: VelaColors.surface,
                              borderRadius: BorderRadius.circular(6),
                              border: Border.all(color: Colors.white10),
                            ),
                            child: _buildBrowserPanel(t),
                          ),
                          const SizedBox(height: 6),
                          Row(
                            children: [
                              Expanded(
                                child: TextField(
                                  controller: _filterCtrl,
                                  style: const TextStyle(fontSize: 12),
                                  decoration: const InputDecoration(
                                    isDense: true,
                                    prefixIcon: Icon(Icons.search, size: 15),
                                    hintText: '搜索全库文件夹，或输入名称新建…',
                                  ),
                                  onChanged: (v) {
                                    setState(() {});
                                    _scheduleFolderSearch(v.trim());
                                  },
                                  onSubmitted: (_) {
                                    final q = _filterCtrl.text
                                        .trim()
                                        .toLowerCase();
                                    // 搜索态：全库结果里同名命中就直接跳进去。
                                    if (q.isNotEmpty) {
                                      final hit = _searchItems
                                          .where(
                                            (h) =>
                                                asStr(
                                                  h['name'],
                                                ).toLowerCase() ==
                                                q,
                                          )
                                          .firstOrNull;
                                      if (hit != null) {
                                        _jumpToSearchHit(hit);
                                        return;
                                      }
                                    }
                                    final exact = _dirs
                                        .where(
                                          (d) =>
                                              asStr(d['name']).toLowerCase() ==
                                              q,
                                        )
                                        .firstOrNull;
                                    if (exact != null) {
                                      _filterCtrl.clear();
                                      if (t.source == '115') {
                                        setState(
                                          () => _cidStack.add((
                                            cid: asStr(exact['key']),
                                            name: asStr(exact['name']),
                                          )),
                                        );
                                      } else {
                                        setState(
                                          () => _path = _path.isEmpty
                                              ? asStr(exact['name'])
                                              : '$_path/${asStr(exact['name'])}',
                                        );
                                      }
                                      _browse();
                                    } else {
                                      _createFolder();
                                    }
                                  },
                                ),
                              ),
                              const SizedBox(width: 6),
                              OutlinedButton(
                                onPressed: _filterCtrl.text.trim().isEmpty
                                    ? null
                                    : _createFolder,
                                child: const Text('新建'),
                              ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ],
                  if (_err.isNotEmpty)
                    Padding(
                      padding: const EdgeInsets.only(top: 8),
                      child: Text(
                        _err,
                        style: TextStyle(
                          fontSize: 12,
                          color: Colors.red.shade300,
                        ),
                      ),
                    ),
                  if (_busy) ...[
                    const SizedBox(height: 10),
                    ClipRRect(
                      borderRadius: BorderRadius.circular(4),
                      child: LinearProgressIndicator(
                        value: _progressTotal > 0
                            ? _progressDone / _progressTotal
                            : null,
                        minHeight: 4,
                      ),
                    ),
                    if (_progressTotal > 0)
                      Padding(
                        padding: const EdgeInsets.only(top: 6),
                        child: Text(
                          '已移动 $_progressDone / $_progressTotal',
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.muted,
                          ),
                        ),
                      ),
                  ],
                ],
              ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(false),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: _busy || t == null ? null : _submit,
          child: Text(
            _busy
                ? (_progressTotal > 0
                      ? '移动中… $_progressDone/$_progressTotal'
                      : '移动中…')
                : '移动到此处',
          ),
        ),
      ],
    );
  }
}
