import 'dart:io';

import 'package:flutter/material.dart';

import '../api.dart';
import '../file_picker.dart';
import '../library_scope.dart';
import '../tag_filter.dart';
import '../models.dart';
import '../shell_navigation.dart';
import '../theme.dart';
import '../widgets.dart';
import 'work_page.dart';

const personCategoryLabels = <String, String>{
  'domestic': '国内演员',
  'western': '欧美演员',
  'western_adult': '欧美成人演员',
  'japanese_adult': '日本成人演员',
  'other': '其他演员',
};

const _mergeReasonLabels = <String, String>{
  'gfriends_alias': 'Gfriends 别名库命中',
  'similar_name': '名字相似',
  'same_birthday': '同生日',
};

class EntityPage extends StatefulWidget {
  const EntityPage({
    super.key,
    required this.api,
    required this.kind,
    required this.id,
  });

  final ApiClient api;
  final String kind; // person | tag
  final int id;

  @override
  State<EntityPage> createState() => _EntityPageState();
}

class _EntityPageState extends State<EntityPage> {
  Person? _person;
  Tag? _tag;
  WorkPage? _works;
  List<MergeCandidate> _candidates = const [];
  bool _loading = true;
  String? _error;
  String _msg = '';
  int? _mergeBusy;
  int? _dismissBusy;
  bool _profileBusy = false;
  bool _catBusy = false;
  final ScrollController _scrollCtrl = ScrollController();
  bool _loadingMore = false;
  LibraryScope? _scope;
  ShellNavigation? _shellNav;
  bool _started = false;
  final Set<int> _tagFilterIds = <int>{};
  List<Tag> _contentTags = const [];
  bool _selecting = false;
  final Set<int> _selectedIds = <int>{};
  bool _deleting = false;

  @override
  void initState() {
    super.initState();
    _scrollCtrl.addListener(_onScroll);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final nav = ShellNavigationScope.maybeOf(context);
    if (!identical(nav, _shellNav)) {
      _shellNav?.removeEscapeHandler(_onEscape);
      _shellNav = nav;
      nav?.addEscapeHandler(_onEscape);
    }
    final scope = LibraryScopeScope.maybeOf(context);
    final changed = !identical(scope, _scope);
    if (changed) {
      _scope?.removeListener(_onScopeChanged);
      _scope = scope;
      _scope?.addListener(_onScopeChanged);
    }
    if (!_started) {
      _started = true;
      _load();
    } else if (changed) {
      _reloadWorks();
      _loadContentTags();
    }
  }

  // Esc 退出多选模式（Shell 的 Esc 级联先问页面内模式）。
  bool _onEscape() {
    if (!_selecting) return false;
    _toggleSelecting();
    return true;
  }

  @override
  void dispose() {
    _shellNav?.removeEscapeHandler(_onEscape);
    _scope?.removeListener(_onScopeChanged);
    _scrollCtrl.removeListener(_onScroll);
    _scrollCtrl.dispose();
    super.dispose();
  }

  void _onScopeChanged() {
    if (!mounted) return;
    // 切库后选中项可能已不在列表里：退出批量并清空。
    if (_selecting || _selectedIds.isNotEmpty) {
      setState(() {
        _selecting = false;
        _selectedIds.clear();
      });
    }
    _reloadWorks();
    _loadContentTags();
  }

  void _toggleSelecting() {
    setState(() {
      _selecting = !_selecting;
      _selectedIds.clear();
    });
  }

  void _toggleSelectItem(WorkCard item) {
    setState(() {
      if (!_selectedIds.remove(item.id)) _selectedIds.add(item.id);
    });
  }

  // 右键作品 →「多选」：进入批量模式并选中这一部。
  Future<void> _showWorkMenu(WorkCard w, Offset pos) async {
    final action = await showVelaCtxMenu(context, pos, const [
      VelaCtxMenuItem('select', '多选'),
    ]);
    if (!mounted || action != 'select') return;
    setState(() {
      _selecting = true;
      _selectedIds.add(w.id);
    });
  }

  Future<void> _deleteSelected() async {
    if (_selectedIds.isEmpty) return;
    final ok = await confirmAction(
      context,
      title: '删除作品',
      message:
          '将删除选中的 ${_selectedIds.length} 部作品的媒体文件。\n115 文件进入回收站，本地文件直接删除且不可恢复。',
      confirmLabel: '删除',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() => _deleting = true);
    var failed = 0;
    final ids = _selectedIds.toList();
    try {
      final res = await widget.api.batchWorks(action: 'delete', workIds: ids);
      final map = asMap(res);
      failed = asInt(map['failed']);
      if (failed == 0 && map['results'] is List) {
        for (final r in asMapList(map['results'])) {
          if (!asBool(r['ok'])) failed++;
        }
      }
    } catch (_) {
      failed = ids.length;
    }
    if (!mounted) return;
    setState(() {
      _deleting = false;
      _selecting = false;
      _selectedIds.clear();
    });
    showSnack(context, failed == 0 ? '已删除' : '删除完成，$failed 部失败');
    _reloadWorks();
  }

  Future<void> _moveSelected() async {
    if (_selectedIds.isEmpty) return;
    final ids = _selectedIds.toList();
    final ok = await showAppDialog<bool>(
      context: context,
      builder: (_) => MoveDialog(
        api: widget.api,
        title: '批量移动',
        sourceLibraryId: 0,
        itemLabel: '选中的 ${ids.length} 部作品的全部媒体文件',
        onMove: (targetLibraryId, targetCid, targetPath, progress) async {
          final res = await widget.api.batchWorks(
            action: 'move',
            workIds: ids,
            targetLibraryId: targetLibraryId,
            targetCid: targetCid,
            targetPath: targetPath,
          );
          final failed = asInt(asMap(res)['failed']);
          if (failed > 0) {
            throw ApiException(0, '$failed 个文件移动失败');
          }
        },
      ),
    );
    if (ok != true || !mounted) return;
    setState(() {
      _selecting = false;
      _selectedIds.clear();
    });
    showSnack(context, '已移动');
    _reloadWorks();
  }

  Future<WorkPage> _fetchWorks(int page) {
    final scope = _scope;
    return widget.api.works(
      personId: widget.kind == 'person' ? widget.id : null,
      tagIds: widget.kind == 'tag' ? {widget.id} : _tagFilterIds,
      libraryIds: scope?.selected ?? const {},
      noLibraries: scope?.isNone ?? false,
      page: page,
      limit: 120,
    );
  }

  Future<void> _reloadWorks() async {
    try {
      final w = await _fetchWorks(1);
      if (!mounted) return;
      setState(() => _works = w);
    } catch (_) {}
  }

  Future<void> _loadContentTags() async {
    if (widget.kind != 'person') return;
    final scope = _scope;
    try {
      final list = await widget.api.tags(
        limit: 500,
        personId: widget.id,
        libraryIds: scope?.selected ?? const {},
        noLibraries: scope?.isNone ?? false,
      );
      if (!mounted) return;
      setState(() {
        _contentTags = list;
        final ids = list.map((t) => t.id).toSet();
        _tagFilterIds.removeWhere((id) => !ids.contains(id));
      });
    } catch (_) {}
  }

  // 滑到底自动加载下一页作品
  void _onScroll() {
    if (!_scrollCtrl.hasClients) return;
    final pos = _scrollCtrl.position;
    if (pos.pixels >= pos.maxScrollExtent - 600) _loadMoreWorks();
  }

  Future<void> _loadMoreWorks() async {
    final w = _works;
    if (w == null || _loadingMore || w.items.length >= w.total) return;
    setState(() => _loadingMore = true);
    try {
      final next = await _fetchWorks(w.page + 1);
      if (!mounted) return;
      setState(() {
        _works = WorkPage(
          items: [...w.items, ...next.items],
          total: next.total,
          page: next.page,
          limit: next.limit,
        );
        _loadingMore = false;
      });
    } catch (_) {
      if (mounted) setState(() => _loadingMore = false);
    }
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      if (widget.kind == 'person') {
        final p = await widget.api.person(widget.id);
        final w = await _fetchWorks(1);
        await _loadContentTags();
        List<MergeCandidate> candidates = const [];
        try {
          candidates = await widget.api.mergeCandidates(widget.id);
        } catch (_) {}
        if (!mounted) return;
        setState(() {
          _person = p;
          _works = w;
          _candidates = candidates;
          _loading = false;
        });
      } else {
        final t = await widget.api.tag(widget.id);
        final w = await _fetchWorks(1);
        if (!mounted) return;
        setState(() {
          _tag = t;
          _works = w;
          _loading = false;
        });
      }
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = friendlyError(e);
        _loading = false;
      });
    }
  }

  Future<void> _setCategory(String category) async {
    setState(() {
      _catBusy = true;
      _msg = '';
    });
    try {
      await widget.api.patchPersonCategory(widget.id, category);
      if (!mounted) return;
      setState(() {
        _msg = '已更新演员分类';
        if (_person != null) {
          _person = Person(
            id: _person!.id,
            name: _person!.name,
            kind: _person!.kind,
            category: category,
            imageId: _person!.imageId,
            workCount: _person!.workCount,
          );
        }
      });
    } catch (e) {
      if (mounted) setState(() => _msg = '更新分类失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _catBusy = false);
    }
  }

  Future<void> _merge(Person other) async {
    final ok = await confirmAction(
      context,
      title: '合并演员',
      message:
          '把「${other.name}」合并到当前演员「${_person?.name ?? widget.id}」？\n来源演员会保留墓碑，作品/别名迁到当前演员。',
      confirmLabel: '合并',
    );
    if (!ok || !mounted) return;
    setState(() {
      _mergeBusy = other.id;
      _msg = '';
    });
    try {
      await widget.api.mergePerson(sourceId: other.id, targetId: widget.id);
      if (!mounted) return;
      setState(() => _msg = '已合并「${other.name}」');
      await _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '合并失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _mergeBusy = null);
    }
  }

  Future<void> _dismissCandidate(Person other) async {
    setState(() {
      _dismissBusy = other.id;
      _msg = '';
    });
    try {
      await widget.api.dismissMergeCandidate(
        personId: widget.id,
        otherId: other.id,
      );
      if (!mounted) return;
      setState(() {
        _candidates = _candidates
            .where((c) => c.person.id != other.id)
            .toList();
        _msg = '已标记「${other.name}」不是同一演员，不再提示';
      });
    } catch (e) {
      if (mounted) setState(() => _msg = '标记失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _dismissBusy = null);
    }
  }

  Future<void> _pickAvatar() async {
    final p = _person;
    if (p == null) return;
    final changed = await showAppDialog<bool>(
      context: context,
      builder: (_) => _AvatarDialog(api: widget.api, person: p),
    );
    if (changed == true) {
      if (mounted) setState(() => _msg = '已更新头像');
      await _load();
    }
  }

  Future<void> _scrapeProfile() async {
    setState(() {
      _profileBusy = true;
      _msg = '';
    });
    try {
      final res = await widget.api.scrapePersonProfile(widget.id);
      final m = asMap(res);
      final status = asStr(m['status']);
      final source = asStr(m['source']);
      final n = m['fields'] is List ? (m['fields'] as List).length : 0;
      if (!mounted) return;
      setState(() {
        if (status == 'ok') {
          _msg = '已从 ${source.isEmpty ? '资料源' : source} 更新 $n 项资料';
        } else if (status == 'skipped') {
          _msg = '该演员分类暂无可用的资料源';
        } else if (status == 'not_found') {
          _msg = '资料源没有找到这位演员';
        } else {
          _msg =
              '抓取失败：${asStr(m['error']).isEmpty ? status : asStr(m['error'])}';
        }
      });
      await _load();
    } catch (e) {
      if (mounted) setState(() => _msg = '抓取失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _profileBusy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return _loading
        ? const Center(child: CircularProgressIndicator())
        : _error != null
        ? ErrorRetry(message: _error!, onRetry: _load)
        : _buildBody();
  }

  Widget _buildBody() {
    final person = _person;
    final works = _works;
    final title = widget.kind == 'person'
        ? (person?.name ?? '演员')
        : (_tag?.name ?? '标签');
    return CustomScrollView(
      controller: _scrollCtrl,
      slivers: [
        SliverPadding(
          padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
          sliver: SliverList(
            delegate: SliverChildListDelegate([
              Row(
                crossAxisAlignment: CrossAxisAlignment.center,
                children: [
                  if (person != null)
                    ClipOval(
                      child: SizedBox(
                        width: 64,
                        height: 64,
                        child: person.imageId > 0
                            ? VelaImage(
                                api: widget.api,
                                url: '/image/${person.imageId}',
                                width: 200,
                              )
                            : Container(
                                color: VelaColors.surface2,
                                alignment: Alignment.center,
                                child: Text(
                                  title.isNotEmpty
                                      ? title.substring(0, 1)
                                      : '?',
                                  style: const TextStyle(
                                    fontSize: 20,
                                    fontWeight: FontWeight.w600,
                                    color: VelaColors.muted,
                                  ),
                                ),
                              ),
                      ),
                    ),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          title,
                          style: const TextStyle(
                            fontSize: 22,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        const SizedBox(height: 4),
                        Wrap(
                          spacing: 8,
                          runSpacing: 4,
                          crossAxisAlignment: WrapCrossAlignment.center,
                          children: [
                            if (person != null)
                              VelaTag(
                                personCategoryLabels[person.category] ?? '未分类',
                              ),
                            if (person != null && person.kind.isNotEmpty)
                              VelaTag(person.kind),
                            if (works != null)
                              Text(
                                '共 ${works.total} 部',
                                style: const TextStyle(
                                  fontSize: 12,
                                  color: VelaColors.muted,
                                ),
                              ),
                            if (works != null && works.items.isNotEmpty)
                              OutlinedButton.icon(
                                key: const ValueKey('entity-batch-toggle'),
                                onPressed: _toggleSelecting,
                                icon: Icon(
                                  _selecting ? Icons.close : Icons.checklist,
                                  size: 15,
                                ),
                                label: Text(_selecting ? '退出批量' : '批量选择'),
                                style: OutlinedButton.styleFrom(
                                  visualDensity: VisualDensity.compact,
                                ),
                              ),
                          ],
                        ),
                        if (person != null && person.profileFacts.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(top: 6),
                            child: Text(
                              person.profileFacts.join(' · '),
                              style: const TextStyle(
                                fontSize: 12,
                                color: VelaColors.muted,
                              ),
                            ),
                          ),
                        if (person != null &&
                            person.aliases
                                .where((a) => a.isNotEmpty && a != person.name)
                                .isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(top: 6),
                            child: Wrap(
                              spacing: 6,
                              runSpacing: 4,
                              crossAxisAlignment: WrapCrossAlignment.center,
                              children: [
                                const Text(
                                  '曾用名 / 别名',
                                  style: TextStyle(
                                    fontSize: 11,
                                    color: VelaColors.dim,
                                  ),
                                ),
                                for (final a in person.aliases.where(
                                  (a) => a.isNotEmpty && a != person.name,
                                ))
                                  VelaTag(a),
                              ],
                            ),
                          ),
                      ],
                    ),
                  ),
                  if (person != null) ...[
                    if (person.scrapeProfile) ...[
                      OutlinedButton.icon(
                        onPressed: _profileBusy ? null : _scrapeProfile,
                        icon: _profileBusy
                            ? const SizedBox(
                                width: 13,
                                height: 13,
                                child: CircularProgressIndicator(
                                  strokeWidth: 2,
                                ),
                              )
                            : const Icon(Icons.download_outlined, size: 16),
                        label: Text(_profileBusy ? '抓取中…' : '抓取资料'),
                        style: OutlinedButton.styleFrom(
                          visualDensity: VisualDensity.compact,
                        ),
                      ),
                      const SizedBox(width: 8),
                    ],
                    OutlinedButton.icon(
                      onPressed: _pickAvatar,
                      icon: const Icon(Icons.image_outlined, size: 16),
                      label: const Text('更换头像'),
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                    ),
                    const SizedBox(width: 8),
                    DropdownButton<String>(
                      value: person.category.isEmpty
                          ? 'other'
                          : person.category,
                      dropdownColor: VelaColors.surface2,
                      underline: const SizedBox.shrink(),
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.fg,
                      ),
                      items: [
                        for (final e in personCategoryLabels.entries)
                          DropdownMenuItem(value: e.key, child: Text(e.value)),
                      ],
                      onChanged: _catBusy
                          ? null
                          : (v) {
                              if (v != null) _setCategory(v);
                            },
                    ),
                  ],
                ],
              ),
              if (_msg.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 10),
                  child: Text(
                    _msg,
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
              if (person != null && _candidates.isNotEmpty) ...[
                const SizedBox(height: 16),
                Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: VelaColors.surface,
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(
                      color: Colors.white.withValues(alpha: 0.06),
                    ),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      const Text(
                        '可能重复的演员',
                        style: TextStyle(
                          fontSize: 13,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 2),
                      const Text(
                        '按名字相似或 Gfriends 头像匹配；点「不是同一人」后两边都不再提示。',
                        style: TextStyle(fontSize: 11, color: VelaColors.dim),
                      ),
                      const SizedBox(height: 8),
                      for (final c in _candidates)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 6),
                          child: Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 10,
                              vertical: 8,
                            ),
                            decoration: BoxDecoration(
                              color: VelaColors.bg.withValues(alpha: 0.5),
                              borderRadius: BorderRadius.circular(6),
                              border: Border.all(color: Colors.white10),
                            ),
                            child: Row(
                              children: [
                                InkWell(
                                  onTap: () {
                                    Navigator.of(context).push(
                                      velaPageRoute<void>(
                                        name: 'entity',
                                        builder: (_) => EntityPage(
                                          api: widget.api,
                                          kind: 'person',
                                          id: c.person.id,
                                        ),
                                      ),
                                    );
                                  },
                                  child: Text(
                                    c.person.name,
                                    style: const TextStyle(
                                      fontSize: 12,
                                      fontWeight: FontWeight.w500,
                                    ),
                                  ),
                                ),
                                const SizedBox(width: 10),
                                Expanded(
                                  child: Text(
                                    '${c.person.workCount} 部'
                                    '${c.reasons.map((r) => ' · ${_mergeReasonLabels[r] ?? r}').join()}'
                                    ' · 分数 ${c.score}',
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(
                                      fontSize: 11,
                                      color: VelaColors.muted,
                                    ),
                                  ),
                                ),
                                OutlinedButton(
                                  onPressed:
                                      _dismissBusy == null && _mergeBusy == null
                                      ? () => _dismissCandidate(c.person)
                                      : null,
                                  style: OutlinedButton.styleFrom(
                                    visualDensity: VisualDensity.compact,
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 10,
                                    ),
                                    foregroundColor: VelaColors.dim,
                                  ),
                                  child: Text(
                                    _dismissBusy == c.person.id
                                        ? '处理中…'
                                        : '不是同一人',
                                    style: const TextStyle(fontSize: 11),
                                  ),
                                ),
                                const SizedBox(width: 6),
                                OutlinedButton(
                                  onPressed:
                                      _mergeBusy == null && _dismissBusy == null
                                      ? () => _merge(c.person)
                                      : null,
                                  style: OutlinedButton.styleFrom(
                                    visualDensity: VisualDensity.compact,
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 10,
                                    ),
                                  ),
                                  child: Text(
                                    _mergeBusy == c.person.id
                                        ? '合并中…'
                                        : '合并到当前',
                                    style: const TextStyle(fontSize: 11),
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                    ],
                  ),
                ),
              ],
              if (widget.kind == 'person' && _contentTags.isNotEmpty) ...[
                const SizedBox(height: 10),
                ContentTagBar(
                  tags: _contentTags,
                  selectedIds: _tagFilterIds,
                  onClear: () {
                    if (_tagFilterIds.isEmpty) return;
                    setState(_tagFilterIds.clear);
                    _reloadWorks();
                  },
                  onToggle: (id) {
                    setState(() {
                      if (!_tagFilterIds.remove(id)) _tagFilterIds.add(id);
                    });
                    _reloadWorks();
                  },
                ),
              ],
              if (_selecting) ...[
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  runSpacing: 6,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    Text(
                      '已选 ${_selectedIds.length} 项',
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.muted,
                      ),
                    ),
                    TextButton(
                      onPressed: () => setState(
                        () => _selectedIds.addAll(
                          (works?.items ?? const <WorkCard>[]).map((e) => e.id),
                        ),
                      ),
                      style: TextButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('全选当前'),
                    ),
                    TextButton(
                      onPressed: () => setState(_selectedIds.clear),
                      style: TextButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('清空'),
                    ),
                    OutlinedButton(
                      key: const ValueKey('entity-batch-move'),
                      onPressed: _selectedIds.isEmpty ? null : _moveSelected,
                      style: OutlinedButton.styleFrom(
                        visualDensity: VisualDensity.compact,
                      ),
                      child: const Text('批量移动'),
                    ),
                    FilledButton.icon(
                      key: const ValueKey('entity-batch-delete'),
                      onPressed: _deleting || _selectedIds.isEmpty
                          ? null
                          : _deleteSelected,
                      style: FilledButton.styleFrom(
                        backgroundColor: Colors.red.shade700,
                        visualDensity: VisualDensity.compact,
                      ),
                      icon: const Icon(Icons.delete_outline, size: 15),
                      label: Text(_deleting ? '删除中…' : '删除所选'),
                    ),
                  ],
                ),
              ],
              if (works != null && works.items.isNotEmpty)
                const SizedBox(height: 8),
            ]),
          ),
        ),
        if (works != null && works.items.isNotEmpty)
          PosterGridSliver(
            api: widget.api,
            items: works.items,
            padding: const EdgeInsets.symmetric(horizontal: 24),
            selecting: _selecting,
            selectedIds: _selectedIds,
            onSecondaryTapDown: (w, d) => _showWorkMenu(w, d.globalPosition),
            onTap: (w) {
              if (_selecting) {
                _toggleSelectItem(w);
                return;
              }
              Navigator.of(context).push(
                velaPageRoute<void>(
                  builder: (_) => WorkDetailPage(
                    api: widget.api,
                    workId: w.id,
                    title: w.title,
                  ),
                ),
              );
            },
          ),
        if (works != null && works.items.isEmpty)
          SliverToBoxAdapter(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
              child: Wrap(
                spacing: 10,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  Text(
                    _scope?.filtered == true ? '当前媒体库筛选下没有作品' : '还没有作品',
                    style: const TextStyle(
                      fontSize: 13,
                      color: VelaColors.muted,
                    ),
                  ),
                  if (_scope?.filtered == true)
                    TextButton(
                      onPressed: () => _scope?.clear(),
                      child: const Text('显示全部媒体库'),
                    ),
                ],
              ),
            ),
          ),
        const SliverToBoxAdapter(child: SizedBox(height: 40)),
      ],
    );
  }
}

class _AvatarDialog extends StatefulWidget {
  const _AvatarDialog({required this.api, required this.person});
  final ApiClient api;
  final Person person;

  @override
  State<_AvatarDialog> createState() => _AvatarDialogState();
}

class _AvatarDialogState extends State<_AvatarDialog> {
  List<GfriendsItem> _gfriends = const [];
  bool _loading = true;
  bool _busy = false;
  String _err = '';
  final _urlCtrl = TextEditingController();
  String _localFile = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _urlCtrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final items = await widget.api.gfriends(widget.person.id);
      if (!mounted) return;
      setState(() {
        _gfriends = items;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
      });
    }
  }

  Future<void> _submitUrl(
    String url, {
    String source = 'url',
    String category = '',
    String file = '',
  }) async {
    if (!url.startsWith('http://') && !url.startsWith('https://')) {
      setState(() => _err = '请输入 http(s) 图片地址');
      return;
    }
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      await widget.api.setAvatarUrl(
        widget.person.id,
        url,
        source: source,
        category: category,
        file: file,
      );
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pickFile() async {
    final path = await pickImageFile();
    if (path != null && mounted) setState(() => _localFile = path);
  }

  Future<void> _submitFile() async {
    if (_localFile.isEmpty) return;
    setState(() {
      _busy = true;
      _err = '';
    });
    try {
      await widget.api.uploadAvatar(widget.person.id, _localFile);
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) setState(() => _err = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Dialog(
      backgroundColor: VelaColors.surface,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 720, maxHeight: 720),
        child: Padding(
          padding: const EdgeInsets.all(20),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        const Text(
                          '更换头像',
                          style: TextStyle(
                            fontSize: 16,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        Text(
                          '为「${widget.person.name}」选择 Gfriends 候选，或上传/输入图片',
                          style: const TextStyle(
                            fontSize: 12,
                            color: VelaColors.muted,
                          ),
                        ),
                      ],
                    ),
                  ),
                  IconButton(
                    onPressed: () => Navigator.of(context).pop(false),
                    icon: const Icon(Icons.close, size: 18),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Expanded(
                child: ListView(
                  children: [
                    const Text(
                      'Gfriends 候选',
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    const SizedBox(height: 8),
                    if (_loading)
                      const Padding(
                        padding: EdgeInsets.all(20),
                        child: Center(child: CircularProgressIndicator()),
                      )
                    else if (_gfriends.isEmpty)
                      const Text(
                        'Gfriends 没有匹配的头像，下面的自定义入口可以直接上传或输入图片。',
                        style: TextStyle(fontSize: 12, color: VelaColors.dim),
                      )
                    else
                      SizedBox(
                        height: 210,
                        child: GridView.builder(
                          scrollDirection: Axis.horizontal,
                          gridDelegate:
                              const SliverGridDelegateWithFixedCrossAxisCount(
                                crossAxisCount: 1,
                                mainAxisSpacing: 8,
                                childAspectRatio: 0.78,
                              ),
                          itemCount: _gfriends.length > 18
                              ? 18
                              : _gfriends.length,
                          itemBuilder: (context, i) {
                            final g = _gfriends[i];
                            return InkWell(
                              onTap: _busy
                                  ? null
                                  : () => _submitUrl(
                                      g.url,
                                      source: 'gfriends',
                                      category: g.category,
                                      file: g.file,
                                    ),
                              borderRadius: BorderRadius.circular(8),
                              child: Container(
                                width: 120,
                                decoration: BoxDecoration(
                                  color: VelaColors.bg,
                                  borderRadius: BorderRadius.circular(8),
                                  border: Border.all(color: Colors.white12),
                                ),
                                clipBehavior: Clip.antiAlias,
                                child: Column(
                                  crossAxisAlignment:
                                      CrossAxisAlignment.stretch,
                                  children: [
                                    Expanded(
                                      child: Image(
                                        image: VelaImageProvider(
                                          g.url,
                                          client: widget.api.imageHttpClient,
                                        ),
                                        fit: BoxFit.cover,
                                        errorBuilder: (_, _, _) => Container(
                                          color: VelaColors.surface2,
                                          child: const Icon(
                                            Icons.person_outline,
                                            color: VelaColors.dim,
                                          ),
                                        ),
                                      ),
                                    ),
                                    Padding(
                                      padding: const EdgeInsets.all(4),
                                      child: Text(
                                        g.display,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: const TextStyle(
                                          fontSize: 10,
                                          color: VelaColors.muted,
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            );
                          },
                        ),
                      ),
                    const Divider(height: 28),
                    const Text(
                      '自定义头像',
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    const SizedBox(height: 8),
                    Row(
                      children: [
                        FilledButton.icon(
                          onPressed: _busy ? null : _pickFile,
                          icon: const Icon(Icons.upload, size: 15),
                          label: const Text('上传本地图片'),
                        ),
                        const SizedBox(width: 10),
                        Expanded(
                          child: Text(
                            _localFile.isEmpty
                                ? 'JPG / PNG / WebP 等，≤ 16 MB；输出 512×512 方图'
                                : _localFile,
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(
                              fontSize: 11,
                              color: VelaColors.dim,
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        FilledButton(
                          onPressed: _busy || _localFile.isEmpty
                              ? null
                              : _submitFile,
                          child: Text(_busy ? '保存中…' : '设为头像'),
                        ),
                      ],
                    ),
                    const SizedBox(height: 14),
                    Row(
                      children: [
                        Expanded(
                          child: TextField(
                            controller: _urlCtrl,
                            decoration: const InputDecoration(
                              hintText: '或粘贴 http(s) 图片地址',
                              prefixIcon: Icon(Icons.link, size: 18),
                            ),
                            onSubmitted: (v) => _submitUrl(v.trim()),
                          ),
                        ),
                        const SizedBox(width: 8),
                        OutlinedButton(
                          onPressed: _busy
                              ? null
                              : () => _submitUrl(_urlCtrl.text.trim()),
                          child: const Text('使用地址'),
                        ),
                      ],
                    ),
                    if (_localFile.isNotEmpty)
                      Padding(
                        padding: const EdgeInsets.only(top: 12),
                        child: ClipRRect(
                          borderRadius: BorderRadius.circular(8),
                          child: Image.file(
                            File(_localFile),
                            height: 140,
                            fit: BoxFit.cover,
                          ),
                        ),
                      ),
                  ],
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
      ),
    );
  }
}
