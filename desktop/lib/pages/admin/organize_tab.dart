part of '../admin_page.dart';

// ─────────────────────────── 整理 ───────────────────────────

class _OrganizeTab extends StatefulWidget {
  const _OrganizeTab({required this.api});
  final ApiClient api;

  @override
  State<_OrganizeTab> createState() => _OrganizeTabState();
}

class _OrganizeTabState extends State<_OrganizeTab> {
  List<Library> _libs = const [];
  bool _libsLoading = true;
  String _msg = '';

  // ── 空文件夹检测
  int _emptyLib = 0;
  int _jobId = 0;
  Map<String, dynamic>? _job;
  Timer? _poll;
  bool _deleting = false;
  final Set<String> _removed = {};

  // ── 批量移动
  int _srcLib = 0;
  int _dstLib = 0;
  final _qCtrl = TextEditingController();
  final List<WorkCard> _works = [];
  int _worksTotal = 0;
  int _worksPage = 1;
  bool _worksLoading = false;
  bool _worksHasMore = false;
  final Set<int> _picked = {};
  bool _moveBusy = false;
  String _moveMsg = '';
  String _dstPath = '';
  final List<({String cid, String name})> _cidStack = [];
  List<Map<String, dynamic>> _dirs = const [];
  bool _browseLoading = false;
  String? _browseErr;
  final _dstFilter = TextEditingController();

  @override
  void initState() {
    super.initState();
    _loadLibs();
  }

  @override
  void dispose() {
    _poll?.cancel();
    _qCtrl.dispose();
    _dstFilter.dispose();
    super.dispose();
  }

  Future<void> _loadLibs() async {
    try {
      final libs = await widget.api.libraries();
      if (!mounted) return;
      setState(() {
        _libs = libs;
        _libsLoading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _libsLoading = false;
          _msg = '加载媒体库失败：${friendlyError(e)}';
        });
      }
    }
  }

  Library? _lib(int id) => _libs.where((l) => l.id == id).firstOrNull;

  // ── 空文件夹 ──
  Future<void> _startCheck() async {
    if (_emptyLib == 0) {
      setState(() => _msg = '先选择要检测的媒体库');
      return;
    }
    setState(() {
      _msg = '';
      _job = null;
      _removed.clear();
    });
    try {
      final jobId = await widget.api.checkEmptyFolders(_emptyLib);
      if (!mounted) return;
      setState(() => _jobId = jobId);
      _poll?.cancel();
      _poll = Timer.periodic(const Duration(milliseconds: 1500), (_) async {
        if (!mounted || !TabVisibilityScope.isVisibleOf(context)) return;
        if (!(ModalRoute.of(context)?.isCurrent ?? true)) return;
        try {
          final j = asMap(await widget.api.job(jobId));
          if (!mounted) return;
          setState(() => _job = j);
          final st = asStr(j['status']);
          if (st != 'queued' && st != 'running') {
            _poll?.cancel();
          }
        } catch (_) {
          // keep polling; transient errors
        }
      });
    } catch (e) {
      if (mounted) setState(() => _msg = '启动检测失败：${friendlyError(e)}');
    }
  }

  List<Map<String, dynamic>> get _empties {
    final det = asMap(_job?['detail']);
    return asMapList(det['empty_folders'])
        .where((f) => !_removed.contains(asStr(f['path'])))
        .toList();
  }

  bool get _jobRunning {
    final st = asStr(_job?['status']);
    return _job == null || st == 'queued' || st == 'running';
  }

  Future<void> _deleteFolders(List<Map<String, dynamic>> items) async {
    if (items.isEmpty) return;
    final src = _lib(_emptyLib)?.source ?? '';
    final ok = await confirmAction(
      context,
      title: '删除空文件夹',
      message:
          '删除 ${items.length} 个空文件夹？\n${src == '115' ? '115 上会进入回收站。' : '本地磁盘上直接删除文件夹（不可恢复）。'}',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() => _deleting = true);
    try {
      final res = asMap(
        await widget.api.deleteEmptyFolders(
          _emptyLib,
          items
              .map(
                (f) => {
                  'path': asStr(f['path']),
                  if (asStr(f['cid']).isNotEmpty) 'cid': asStr(f['cid']),
                  if (asStr(f['parent_cid']).isNotEmpty)
                    'parent_cid': asStr(f['parent_cid']),
                },
              )
              .toList(),
        ),
      );
      if (!mounted) return;
      final results = asMapList(res['results']);
      for (final r in results) {
        if (asBool(res['ok']) || r['ok'] == true) {
          _removed.add(asStr(r['path']));
        }
      }
      final deleted = asInt(res['deleted']);
      final failed = asInt(res['failed']);
      if (mounted) {
        setState(() {
          _msg = failed == 0
              ? '已删除 $deleted 个空文件夹'
              : '已删除 $deleted 个，失败 $failed';
        });
      }
    } catch (e) {
      if (mounted) setState(() => _msg = '删除失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _deleting = false);
    }
  }

  // ── 批量移动 ──
  Future<void> _loadWorks({bool reset = false}) async {
    if (_srcLib == 0) return;
    if (reset) {
      setState(() {
        _worksLoading = true;
        _worksPage = 1;
      });
    } else {
      if (_worksLoading || !_worksHasMore) return;
      setState(() => _worksLoading = true);
    }
    try {
      final page = reset ? 1 : _worksPage + 1;
      final data = await widget.api.works(
        libraryIds: {_srcLib},
        q: _qCtrl.text,
        sort: 'recent',
        page: page,
        limit: 120,
      );
      if (!mounted) return;
      setState(() {
        if (reset) _works.clear();
        _works.addAll(data.items);
        _worksTotal = data.total;
        _worksPage = page;
        _worksHasMore = _works.length < data.total;
        _worksLoading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _worksLoading = false;
          _moveMsg = '加载作品失败：${friendlyError(e)}';
        });
      }
    }
  }

  void _pickSrc(int id) {
    setState(() {
      _srcLib = id;
      _picked.clear();
      _works.clear();
      _worksTotal = 0;
      _worksHasMore = false;
      _moveMsg = '';
      if (_dstLib != 0 && _lib(_dstLib)?.source != _lib(id)?.source) {
        _dstLib = 0;
      }
    });
    _loadWorks(reset: true);
  }

  void _pickDst(int id) {
    setState(() {
      _dstLib = id;
      _dstPath = '';
      _cidStack.clear();
      _dirs = const [];
      _browseErr = null;
      _dstFilter.clear();
    });
    final lib = _lib(id);
    if (lib != null && lib.source == '115' && lib.rootCid.isNotEmpty) {
      _cidStack.add((cid: lib.rootCid, name: lib.name));
    }
    _browseDst();
  }

  Future<void> _browseDst() async {
    final lib = _lib(_dstLib);
    if (lib == null) return;
    setState(() {
      _browseLoading = true;
      _browseErr = null;
    });
    try {
      dynamic res;
      if (lib.source == '115') {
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
        res = await widget.api.browseFs(lib.id, _dstPath);
      }
      if (!mounted) return;
      final raw = asMap(res)['dirs'];
      final dirs = <Map<String, dynamic>>[];
      if (raw is List) {
        for (final d in raw) {
          if (d is Map) {
            dirs.add({
              'key': lib.source == '115' ? asStr(d['id']) : asStr(d),
              'name': lib.source == '115' ? asStr(d['name']) : asStr(d),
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
      if (mounted) {
        setState(() {
          _browseErr = friendlyError(e);
          _browseLoading = false;
        });
      }
    }
  }

  List<Map<String, dynamic>> get _visibleDirs {
    final q = _dstFilter.text.trim().toLowerCase();
    if (q.isEmpty) return _dirs;
    return _dirs
        .where((d) => asStr(d['name']).toLowerCase().contains(q))
        .toList();
  }

  Future<void> _enterDir(Map<String, dynamic> d) async {
    final lib = _lib(_dstLib);
    if (lib == null) return;
    _dstFilter.clear();
    if (lib.source == '115') {
      setState(
        () => _cidStack.add((cid: asStr(d['key']), name: asStr(d['name']))),
      );
    } else {
      setState(
        () => _dstPath = _dstPath.isEmpty
            ? asStr(d['name'])
            : '$_dstPath/${asStr(d['name'])}',
      );
    }
    await _browseDst();
  }

  Future<void> _createDstFolder() async {
    final lib = _lib(_dstLib);
    final name = _dstFilter.text.trim();
    if (lib == null || name.isEmpty) return;
    try {
      await widget.api.createFolder(
        libraryId: lib.id,
        parentCid: lib.source == '115'
            ? (_cidStack.isEmpty ? null : _cidStack.last.cid)
            : null,
        parentPath: lib.source == '115' ? null : _dstPath,
        name: name,
      );
      if (!mounted) return;
      _dstFilter.clear();
      await _browseDst();
    } catch (e) {
      if (mounted) setState(() => _moveMsg = '新建文件夹失败：${friendlyError(e)}');
    }
  }

  Future<void> _doMove() async {
    final dst = _lib(_dstLib);
    if (dst == null) {
      setState(() => _moveMsg = '先选择目标媒体库');
      return;
    }
    if (_picked.isEmpty) {
      setState(() => _moveMsg = '先勾选要移动的作品');
      return;
    }
    final is115 = dst.source == '115';
    if (is115 && (_cidStack.isEmpty || _cidStack.last.cid.isEmpty)) {
      setState(() => _moveMsg = '目标 115 媒体库缺少 root_cid');
      return;
    }
    final target = is115
        ? _cidStack.map((c) => c.name).join(' / ')
        : '${dst.name}${_dstPath.isEmpty ? '' : ' / $_dstPath'}';
    final ok = await confirmAction(
      context,
      title: '批量移动',
      message: '把选中的 ${_picked.length} 部作品的全部文件移动到「$target」？',
      confirmLabel: '移动',
    );
    if (!ok || !mounted) return;
    setState(() {
      _moveBusy = true;
      _moveMsg = '移动中…';
    });
    try {
      final res = asMap(
        await widget.api.batchWorks(
          action: 'move',
          workIds: _picked.toList(),
          targetLibraryId: _dstLib,
          targetCid: is115 ? _cidStack.last.cid : null,
          targetPath: is115 ? null : _dstPath,
        ),
      );
      final total = asInt(res['total']);
      final failed = asInt(res['failed']);
      if (!mounted) return;
      setState(() {
        _moveMsg = failed == 0
            ? '完成：$total 个文件全部移动成功'
            : '完成：成功 ${total - failed} / $total，失败 $failed';
      });
      if (failed == 0) {
        setState(() => _picked.clear());
        await _loadWorks(reset: true);
      }
    } catch (e) {
      if (mounted) setState(() => _moveMsg = '移动失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _moveBusy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_libsLoading) {
      return const Center(child: CircularProgressIndicator());
    }
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        const Text(
          '整理',
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 2),
        const Text(
          '库内整理工具：检测并删除空文件夹、批量移动作品到指定媒体库/文件夹。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        if (_msg.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              _msg,
              style: const TextStyle(fontSize: 12, color: VelaColors.muted),
            ),
          ),
        const SizedBox(height: 16),
        _sectionTitle('空文件夹'),
        Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: VelaColors.surface,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Wrap(
                spacing: 10,
                runSpacing: 8,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  _libDropdown(
                    value: _emptyLib,
                    hint: '选择媒体库…',
                    items: _libs,
                    onChanged: (id) {
                      setState(() {
                        _emptyLib = id;
                        _jobId = 0;
                        _job = null;
                        _removed.clear();
                        _msg = '';
                      });
                      _poll?.cancel();
                    },
                  ),
                  OutlinedButton.icon(
                    onPressed: _emptyLib == 0 || (_jobId > 0 && _jobRunning)
                        ? null
                        : _startCheck,
                    icon: _jobId > 0 && _jobRunning
                        ? const SizedBox(
                            width: 13,
                            height: 13,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : const Icon(Icons.search, size: 15),
                    label: Text(_jobId > 0 && _jobRunning ? '检测中…' : '检测空文件夹'),
                    style: OutlinedButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                    ),
                  ),
                  if (_job != null && _jobRunning)
                    Text(
                      '已扫描 ${asInt(asMap(_job!['detail'])['dirs_scanned'])} 个文件夹…（115 库按接口节流逐个列目录，可能较慢；可在任务中心取消）',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    )
                  else if (_job != null)
                    Text(
                      asStr(_job!['status']) == 'failed' ||
                              asStr(_job!['status']) == 'canceled'
                          ? '检测${asStr(_job!['status']) == 'canceled' ? '已取消' : '失败'}${asStr(_job!['error']).isNotEmpty ? '：${asStr(_job!['error'])}' : ''}'
                          : '扫描 ${asInt(asMap(_job!['detail'])['dirs_scanned'])} 个文件夹，发现 ${asMapList(asMap(_job!['detail'])['empty_folders']).length} 个空文件夹',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    ),
                ],
              ),
              if (_job != null && !_jobRunning && _empties.isNotEmpty) ...[
                const SizedBox(height: 10),
                Row(
                  children: [
                    Text(
                      '共 ${_empties.length} 个空文件夹（已按从深到浅排序）',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    ),
                    const Spacer(),
                    OutlinedButton(
                      onPressed: _deleting
                          ? null
                          : () => _deleteFolders(_empties),
                      style: OutlinedButton.styleFrom(
                        foregroundColor: Colors.red.shade300,
                        side: BorderSide(color: Colors.red.shade900),
                        visualDensity: VisualDensity.compact,
                      ),
                      child: Text(
                        _deleting ? '删除中…' : '删除全部 ${_empties.length} 个',
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                Container(
                  constraints: const BoxConstraints(maxHeight: 260),
                  decoration: BoxDecoration(
                    color: VelaColors.bg.withValues(alpha: 0.6),
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(
                      color: Colors.white.withValues(alpha: 0.06),
                    ),
                  ),
                  child: ListView(
                    shrinkWrap: true,
                    children: [
                      for (final f in _empties)
                        Padding(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 10,
                            vertical: 5,
                          ),
                          child: Row(
                            children: [
                              const Icon(
                                Icons.delete_outline,
                                size: 15,
                                color: Colors.amber,
                              ),
                              const SizedBox(width: 6),
                              Expanded(
                                child: Text(
                                  asStr(f['path']),
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 11,
                                    color: VelaColors.muted,
                                    fontFamily: 'monospace',
                                  ),
                                ),
                              ),
                              TextButton(
                                onPressed: _deleting
                                    ? null
                                    : () => _deleteFolders([f]),
                                child: Text(
                                  '删除',
                                  style: TextStyle(
                                    fontSize: 11,
                                    color: Colors.red.shade300,
                                  ),
                                ),
                              ),
                            ],
                          ),
                        ),
                    ],
                  ),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 20),
        _sectionTitle('批量移动'),
        Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: VelaColors.surface,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: Colors.white.withValues(alpha: 0.06)),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Wrap(
                spacing: 10,
                runSpacing: 8,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  _libDropdown(
                    value: _srcLib,
                    hint: '来源媒体库…',
                    items: _libs,
                    onChanged: _pickSrc,
                  ),
                  SizedBox(
                    width: 220,
                    child: TextField(
                      controller: _qCtrl,
                      style: const TextStyle(fontSize: 12),
                      decoration: const InputDecoration(
                        isDense: true,
                        prefixIcon: Icon(Icons.search, size: 15),
                        hintText: '搜索片名 / 番号…',
                      ),
                      onSubmitted: (_) => _loadWorks(reset: true),
                    ),
                  ),
                  _libDropdown(
                    value: _dstLib,
                    hint: '目标媒体库…',
                    items: _srcLib == 0
                        ? _libs
                        : _libs
                              .where((l) => l.source == _lib(_srcLib)?.source)
                              .toList(),
                    onChanged: _pickDst,
                  ),
                ],
              ),
              if (_lib(_dstLib) != null) ...[
                const SizedBox(height: 10),
                Container(
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: VelaColors.bg.withValues(alpha: 0.7),
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(
                      color: Colors.white.withValues(alpha: 0.06),
                    ),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Wrap(
                        spacing: 4,
                        runSpacing: 4,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: [
                          if (_lib(_dstLib)!.source == '115')
                            for (var i = 0; i < _cidStack.length; i++)
                              InkWell(
                                onTap: () {
                                  setState(() {
                                    _cidStack.removeRange(
                                      i + 1,
                                      _cidStack.length,
                                    );
                                    _dstFilter.clear();
                                  });
                                  _browseDst();
                                },
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 6,
                                    vertical: 3,
                                  ),
                                  child: Text(
                                    _cidStack[i].name,
                                    style: TextStyle(
                                      fontSize: 12,
                                      color: i == _cidStack.length - 1
                                          ? VelaColors.fg
                                          : VelaColors.muted,
                                    ),
                                  ),
                                ),
                              )
                          else ...[
                            InkWell(
                              onTap: () {
                                setState(() {
                                  _dstPath = '';
                                  _dstFilter.clear();
                                });
                                _browseDst();
                              },
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 6,
                                  vertical: 3,
                                ),
                                child: Text(
                                  _lib(_dstLib)!.name,
                                  style: const TextStyle(
                                    fontSize: 12,
                                    color: VelaColors.muted,
                                  ),
                                ),
                              ),
                            ),
                            for (
                              var i = 0;
                              i <
                                  _dstPath
                                      .split('/')
                                      .where((s) => s.isNotEmpty)
                                      .length;
                              i++
                            ) ...[
                              const Icon(
                                Icons.chevron_right,
                                size: 13,
                                color: VelaColors.dim,
                              ),
                              InkWell(
                                onTap: () {
                                  setState(() {
                                    _dstPath = _dstPath
                                        .split('/')
                                        .where((s) => s.isNotEmpty)
                                        .take(i + 1)
                                        .join('/');
                                    _dstFilter.clear();
                                  });
                                  _browseDst();
                                },
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 6,
                                    vertical: 3,
                                  ),
                                  child: Text(
                                    _dstPath
                                        .split('/')
                                        .where((s) => s.isNotEmpty)
                                        .elementAt(i),
                                    style: const TextStyle(
                                      fontSize: 12,
                                      color: VelaColors.muted,
                                    ),
                                  ),
                                ),
                              ),
                            ],
                          ],
                          const SizedBox(width: 8),
                          Text(
                            '目标位置：${_lib(_dstLib)!.source == '115' ? _cidStack.map((c) => c.name).join(' / ') : '${_lib(_dstLib)!.name}${_dstPath.isEmpty ? '' : ' / $_dstPath'}'}',
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 6),
                      Container(
                        height: 150,
                        decoration: BoxDecoration(
                          color: VelaColors.surface,
                          borderRadius: BorderRadius.circular(6),
                          border: Border.all(color: Colors.white10),
                        ),
                        child: _browseLoading
                            ? const Center(
                                child: SizedBox(
                                  width: 18,
                                  height: 18,
                                  child: CircularProgressIndicator(
                                    strokeWidth: 2,
                                  ),
                                ),
                              )
                            : _browseErr != null
                            ? Center(
                                child: Text(
                                  _browseErr!,
                                  style: TextStyle(
                                    fontSize: 12,
                                    color: Colors.red.shade300,
                                  ),
                                ),
                              )
                            : _visibleDirs.isEmpty
                            ? Center(
                                child: Text(
                                  _dstFilter.text.trim().isEmpty
                                      ? '当前文件夹内没有子文件夹'
                                      : '没有匹配「${_dstFilter.text.trim()}」的文件夹，可点右侧新建',
                                  style: const TextStyle(
                                    fontSize: 12,
                                    color: VelaColors.dim,
                                  ),
                                ),
                              )
                            : ListView(
                                children: [
                                  for (final d in _visibleDirs)
                                    ListTile(
                                      dense: true,
                                      leading: const Icon(
                                        Icons.folder,
                                        size: 18,
                                        color: Colors.amber,
                                      ),
                                      title: Text(
                                        asStr(d['name']),
                                        style: const TextStyle(fontSize: 12),
                                      ),
                                      onTap: () => _enterDir(d),
                                    ),
                                ],
                              ),
                      ),
                      const SizedBox(height: 6),
                      Row(
                        children: [
                          Expanded(
                            child: TextField(
                              controller: _dstFilter,
                              style: const TextStyle(fontSize: 12),
                              decoration: const InputDecoration(
                                isDense: true,
                                prefixIcon: Icon(Icons.search, size: 15),
                                hintText: '筛选文件夹，或输入名称新建…',
                              ),
                              onChanged: (_) => setState(() {}),
                              onSubmitted: (_) {
                                final q = _dstFilter.text.trim().toLowerCase();
                                final exact = _dirs
                                    .where(
                                      (d) =>
                                          asStr(d['name']).toLowerCase() == q,
                                    )
                                    .firstOrNull;
                                if (exact != null) {
                                  _enterDir(exact);
                                } else {
                                  _createDstFolder();
                                }
                              },
                            ),
                          ),
                          const SizedBox(width: 6),
                          OutlinedButton(
                            onPressed: _dstFilter.text.trim().isEmpty
                                ? null
                                : _createDstFolder,
                            child: const Text('新建'),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
              ],
              if (_srcLib > 0) ...[
                const SizedBox(height: 10),
                Row(
                  children: [
                    Text(
                      '已选 ${_picked.length} 部 / 共 $_worksTotal 部',
                      style: const TextStyle(
                        fontSize: 11,
                        color: VelaColors.muted,
                      ),
                    ),
                    const SizedBox(width: 8),
                    TextButton(
                      onPressed: () {
                        setState(() {
                          if (_picked.length == _works.length &&
                              _works.isNotEmpty) {
                            _picked.clear();
                          } else {
                            _picked
                              ..clear()
                              ..addAll(_works.map((w) => w.id));
                          }
                        });
                      },
                      child: Text(
                        _picked.length == _works.length && _works.isNotEmpty
                            ? '取消全选'
                            : '全选本页',
                        style: const TextStyle(fontSize: 11),
                      ),
                    ),
                    const Spacer(),
                    if (_moveMsg.isNotEmpty)
                      Padding(
                        padding: const EdgeInsets.only(right: 10),
                        child: Text(
                          _moveMsg,
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.muted,
                          ),
                        ),
                      ),
                    FilledButton.icon(
                      onPressed:
                          _moveBusy || _picked.isEmpty || _lib(_dstLib) == null
                          ? null
                          : _doMove,
                      icon: _moveBusy
                          ? const SizedBox(
                              width: 13,
                              height: 13,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(Icons.drive_file_move_outline, size: 15),
                      label: Text(
                        _moveBusy ? '移动中…' : '移动选中（${_picked.length}）',
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 6),
                Container(
                  constraints: const BoxConstraints(maxHeight: 320),
                  decoration: BoxDecoration(
                    color: VelaColors.bg.withValues(alpha: 0.6),
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(
                      color: Colors.white.withValues(alpha: 0.06),
                    ),
                  ),
                  child: _worksLoading && _works.isEmpty
                      ? const Padding(
                          padding: EdgeInsets.all(24),
                          child: Center(child: CircularProgressIndicator()),
                        )
                      : _works.isEmpty
                      ? const Padding(
                          padding: EdgeInsets.all(24),
                          child: Center(
                            child: Text(
                              '没有作品',
                              style: TextStyle(color: VelaColors.muted),
                            ),
                          ),
                        )
                      : ListView(
                          shrinkWrap: true,
                          children: [
                            for (final w in _works)
                              InkWell(
                                onTap: () => setState(() {
                                  if (!_picked.remove(w.id)) _picked.add(w.id);
                                }),
                                child: Padding(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                    vertical: 6,
                                  ),
                                  child: Row(
                                    children: [
                                      Icon(
                                        _picked.contains(w.id)
                                            ? Icons.check_box
                                            : Icons.check_box_outline_blank,
                                        size: 17,
                                        color: _picked.contains(w.id)
                                            ? VelaColors.accent
                                            : VelaColors.dim,
                                      ),
                                      const SizedBox(width: 8),
                                      if (w.poster.isNotEmpty)
                                        ClipRRect(
                                          borderRadius: BorderRadius.circular(
                                            3,
                                          ),
                                          child: SizedBox(
                                            width: 28,
                                            height: 38,
                                            child: VelaImage(
                                              api: widget.api,
                                              url: w.poster,
                                              width: 120,
                                            ),
                                          ),
                                        )
                                      else
                                        Container(
                                          width: 28,
                                          height: 38,
                                          decoration: BoxDecoration(
                                            color: VelaColors.surface2,
                                            borderRadius: BorderRadius.circular(
                                              3,
                                            ),
                                          ),
                                        ),
                                      const SizedBox(width: 8),
                                      Expanded(
                                        child: Column(
                                          crossAxisAlignment:
                                              CrossAxisAlignment.start,
                                          children: [
                                            Text(
                                              w.title,
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: const TextStyle(
                                                fontSize: 12,
                                              ),
                                            ),
                                            Text(
                                              [
                                                if (w.javNumber.isNotEmpty)
                                                  w.javNumber,
                                                if (w.year > 0) '${w.year}',
                                                if (w.kind == 'series') '剧集',
                                              ].join(' · '),
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: const TextStyle(
                                                fontSize: 10,
                                                color: VelaColors.dim,
                                              ),
                                            ),
                                          ],
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                            if (_worksHasMore)
                              Padding(
                                padding: const EdgeInsets.all(8),
                                child: Center(
                                  child: OutlinedButton(
                                    onPressed: _worksLoading
                                        ? null
                                        : () => _loadWorks(),
                                    child: Text(
                                      _worksLoading ? '加载中…' : '加载更多',
                                    ),
                                  ),
                                ),
                              ),
                          ],
                        ),
                ),
              ],
            ],
          ),
        ),
      ],
    );
  }

  Widget _sectionTitle(String text) => Padding(
    padding: const EdgeInsets.only(bottom: 8),
    child: Text(
      text,
      style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
    ),
  );

  Widget _libDropdown({
    required int value,
    required String hint,
    required List<Library> items,
    required ValueChanged<int> onChanged,
  }) {
    return Container(
      height: 34,
      padding: const EdgeInsets.symmetric(horizontal: 10),
      decoration: BoxDecoration(
        color: VelaColors.surface,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: VelaColors.line),
      ),
      child: DropdownButtonHideUnderline(
        child: DropdownButton<int>(
          value: value,
          isDense: true,
          dropdownColor: VelaColors.surface,
          style: const TextStyle(fontSize: 12, color: VelaColors.fg),
          iconSize: 16,
          items: [
            DropdownMenuItem(value: 0, child: Text(hint)),
            for (final l in items)
              DropdownMenuItem(
                value: l.id,
                child: Text('${l.name}（${l.source} · ${l.videoCount}）'),
              ),
          ],
          onChanged: (v) => onChanged(v ?? 0),
        ),
      ),
    );
  }
}
