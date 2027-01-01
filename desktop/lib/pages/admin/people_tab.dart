part of '../admin_page.dart';

// ─────────────────────────── People / Tags ───────────────────────────

const _adultCups = [
  'A',
  'B',
  'C',
  'D',
  'E',
  'F',
  'G',
  'H',
  'I',
  'J',
  'K',
  'L',
  'M',
  'N',
  'O',
  'P',
];

/// 排序方向按钮文案（asc = 从小到大，desc 反向）。
String _adultOrderLabel(String sort, String order) {
  final asc = order == 'asc';
  switch (sort) {
    case 'age':
      return asc ? '年轻→年长' : '年长→年轻';
    case 'cup':
      return asc ? 'A→大' : '大→A';
    case 'height':
      return asc ? '矮→高' : '高→矮';
  }
  return asc ? '升序' : '降序';
}

/// 生日 "YYYY-MM-DD" → 周岁；缺失/格式不对返回 null。
int? _personAge(String birthday) {
  final m = RegExp(r'^(\d{4})-(\d{2})-(\d{2})').firstMatch(birthday);
  if (m == null) return null;
  final y = int.parse(m.group(1)!);
  final mo = int.parse(m.group(2)!);
  final d = int.parse(m.group(3)!);
  final now = DateTime.now();
  var age = now.year - y;
  if (now.month < mo || (now.month == mo && now.day < d)) age--;
  return (age >= 0 && age < 120) ? age : null;
}

/// 演员卡片资料行：身高 · 罩杯 · 年龄（有哪个显示哪个）。
String _personTraits(Person p) {
  final bits = <String>[];
  if (p.heightCm > 0) bits.add('${p.heightCm} cm');
  if (p.cup.isNotEmpty) bits.add('${p.cup} 罩杯');
  final age = _personAge(p.birthday);
  if (age != null) bits.add('$age 岁');
  return bits.join(' · ');
}

class _PeopleTab extends StatefulWidget {
  const _PeopleTab({required this.api});
  final ApiClient api;

  @override
  State<_PeopleTab> createState() => _PeopleTabState();
}

class _PeopleTabState extends State<_PeopleTab> {
  List<Person> _items = const [];
  Map<String, int> _counts = const {};
  bool _loading = true;
  String? _err;
  String _category = '';
  String _text = '';
  String _sort = '';
  String _order = 'asc';
  final Set<String> _cups = <String>{};
  int _loadSeq = 0;

  bool get _adultMode =>
      _category == 'western_adult' || _category == 'japanese_adult';

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    final seq = ++_loadSeq;
    setState(() {
      _loading = true;
      _err = null;
    });
    try {
      final res = await widget.api.persons(
        category: _category,
        sort: _adultMode ? _sort : '',
        order: _order,
        cups: _adultMode ? (_cups.toList()..sort()) : const [],
      );
      if (!mounted || seq != _loadSeq) return;
      setState(() {
        _items = res.items;
        _counts = res.categories;
        _loading = false;
      });
    } catch (e) {
      if (mounted && seq == _loadSeq) {
        setState(() {
          _err = friendlyError(e);
          _loading = false;
        });
      }
    }
  }

  Widget _filterChip(
    String label, {
    required bool active,
    required VoidCallback onTap,
    bool compact = false,
  }) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(compact ? 6 : 999),
      child: Container(
        padding: EdgeInsets.symmetric(
          horizontal: compact ? 7 : 10,
          vertical: compact ? 4 : 5,
        ),
        decoration: BoxDecoration(
          color: active ? VelaColors.fg : Colors.transparent,
          borderRadius: BorderRadius.circular(compact ? 6 : 999),
          border: Border.all(color: active ? VelaColors.fg : Colors.white12),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: compact ? 11 : 12,
            color: active ? VelaColors.bg : VelaColors.muted,
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    // 「导演」是伪分类（与上面的分类重叠），不计入全部总数
    final total = _counts.entries
        .where((e) => e.key != 'director')
        .fold<int>(0, (n, e) => n + e.value);
    final needle = _text.trim().toLowerCase();
    final items = _items
        .where((p) => needle.isEmpty || p.name.toLowerCase().contains(needle))
        .toList();
    const categories = [
      ('', '全部'),
      ('domestic', '国内演员'),
      ('western', '欧美演员'),
      ('western_adult', '欧美成人演员'),
      ('japanese_adult', '日本成人演员'),
      ('other', '其他演员'),
      // 伪分类：有导演署名的全部人员（跨演员分类）
      ('director', '导演'),
    ];
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 40),
      children: [
        Row(
          children: [
            const Text(
              '演员',
              style: TextStyle(fontSize: 20, fontWeight: FontWeight.w700),
            ),
            const Spacer(),
            OutlinedButton.icon(
              onPressed: () async {
                final merged = await showAppDialog<bool>(
                  context: context,
                  builder: (_) => _PersonMergeDialog(api: widget.api),
                );
                if (!mounted) return;
                if (merged == true) _load();
              },
              icon: const Icon(Icons.merge_type, size: 15),
              label: const Text('合并演员'),
              style: OutlinedButton.styleFrom(
                visualDensity: VisualDensity.compact,
              ),
            ),
          ],
        ),
        const SizedBox(height: 2),
        const Text(
          '按演员类型分组查看；点进演员页可合并重复演员、改分类、更换头像（Gfriends / 本地上传 / 图片地址）。合并演员：选一个主名，把同名不同人的演员并进去（旧名会记为曾用名，之后自动归类）。',
          style: TextStyle(fontSize: 12, color: VelaColors.muted),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: [
            for (final c in categories)
              InkWell(
                onTap: () {
                  setState(() => _category = c.$1);
                  _load();
                },
                borderRadius: BorderRadius.circular(999),
                child: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  decoration: BoxDecoration(
                    color: _category == c.$1
                        ? VelaColors.fg
                        : Colors.transparent,
                    borderRadius: BorderRadius.circular(999),
                    border: Border.all(
                      color: _category == c.$1 ? VelaColors.fg : Colors.white12,
                    ),
                  ),
                  child: Text(
                    '${c.$2} ${c.$1.isEmpty ? total : (_counts[c.$1] ?? 0)}',
                    style: TextStyle(
                      fontSize: 12,
                      color: _category == c.$1
                          ? VelaColors.bg
                          : VelaColors.muted,
                    ),
                  ),
                ),
              ),
          ],
        ),
        const SizedBox(height: 8),
        SizedBox(
          width: 280,
          child: TextField(
            onChanged: (v) => setState(() => _text = v),
            style: const TextStyle(fontSize: 12),
            decoration: const InputDecoration(
              isDense: true,
              hintText: '筛选演员名…',
              prefixIcon: Icon(Icons.search, size: 16),
            ),
          ),
        ),
        const SizedBox(height: 10),
        if (_adultMode) ...[
          Wrap(
            spacing: 6,
            runSpacing: 6,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              const Text(
                '排序',
                style: TextStyle(fontSize: 11, color: VelaColors.dim),
              ),
              for (final s in const [
                ('', '作品数'),
                ('age', '年龄'),
                ('cup', '罩杯'),
                ('height', '身高'),
              ])
                _filterChip(
                  s.$2,
                  active: _sort == s.$1,
                  onTap: () {
                    if (_sort == s.$1) return;
                    setState(() => _sort = s.$1);
                    _load();
                  },
                ),
              if (_sort.isNotEmpty)
                _filterChip(
                  _adultOrderLabel(_sort, _order),
                  active: false,
                  onTap: () {
                    setState(() => _order = _order == 'asc' ? 'desc' : 'asc');
                    _load();
                  },
                ),
            ],
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: 4,
            runSpacing: 4,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              const Text(
                '罩杯',
                style: TextStyle(fontSize: 11, color: VelaColors.dim),
              ),
              for (final c in _adultCups)
                _filterChip(
                  c,
                  compact: true,
                  active: _cups.contains(c),
                  onTap: () {
                    setState(() {
                      if (!_cups.remove(c)) _cups.add(c);
                    });
                    _load();
                  },
                ),
              if (_cups.isNotEmpty)
                _filterChip(
                  '清除',
                  compact: true,
                  active: false,
                  onTap: () {
                    setState(_cups.clear);
                    _load();
                  },
                ),
            ],
          ),
        ],
        const SizedBox(height: 10),
        if (_loading)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(child: CircularProgressIndicator()),
          )
        else if (_err != null)
          ErrorRetry(message: _err!, onRetry: _load)
        else if (items.isEmpty)
          const Padding(
            padding: EdgeInsets.all(32),
            child: Center(
              child: Text('没有演员', style: TextStyle(color: VelaColors.muted)),
            ),
          )
        else
          LayoutBuilder(
            builder: (context, constraints) {
              final cols = (constraints.maxWidth / 200).floor().clamp(2, 6);
              const spacing = 10.0;
              final width =
                  (constraints.maxWidth - spacing * (cols - 1)) / cols;
              return Wrap(
                spacing: spacing,
                runSpacing: spacing,
                children: [
                  for (final p in items)
                    SizedBox(
                      width: width,
                      child: InkWell(
                        onTap: () => Navigator.of(context).push(
                          velaPageRoute<void>(
                            name: 'entity',
                            builder: (_) => EntityPage(
                              api: widget.api,
                              kind: 'person',
                              id: p.id,
                            ),
                          ),
                        ),
                        borderRadius: BorderRadius.circular(10),
                        child: Container(
                          padding: const EdgeInsets.all(10),
                          decoration: BoxDecoration(
                            color: VelaColors.surface,
                            borderRadius: BorderRadius.circular(10),
                            border: Border.all(
                              color: Colors.white.withValues(alpha: 0.06),
                            ),
                          ),
                          child: Row(
                            children: [
                              ClipOval(
                                child: SizedBox(
                                  width: 42,
                                  height: 42,
                                  child: p.imageId > 0
                                      ? VelaImage(
                                          api: widget.api,
                                          url: '/image/${p.imageId}',
                                          width: 200,
                                        )
                                      : Container(
                                          color: VelaColors.surface2,
                                          alignment: Alignment.center,
                                          child: Text(
                                            p.name.isNotEmpty
                                                ? p.name.substring(0, 1)
                                                : '?',
                                            style: const TextStyle(
                                              fontSize: 13,
                                              fontWeight: FontWeight.w600,
                                              color: VelaColors.muted,
                                            ),
                                          ),
                                        ),
                                ),
                              ),
                              const SizedBox(width: 8),
                              Expanded(
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(
                                      p.name,
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: const TextStyle(
                                        fontSize: 12,
                                        fontWeight: FontWeight.w500,
                                      ),
                                    ),
                                    Text(
                                      '${p.workCount} 部作品${_adultMode && _personTraits(p).isNotEmpty ? ' · ${_personTraits(p)}' : ''}',
                                      maxLines: 1,
                                      overflow: TextOverflow.ellipsis,
                                      style: const TextStyle(
                                        fontSize: 11,
                                        color: VelaColors.muted,
                                      ),
                                    ),
                                    Text(
                                      personCategoryLabels[p.category] ?? '未分类',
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
                    ),
                ],
              );
            },
          ),
      ],
    );
  }
}

class _PersonMergeDialog extends StatefulWidget {
  const _PersonMergeDialog({required this.api});
  final ApiClient api;

  @override
  State<_PersonMergeDialog> createState() => _PersonMergeDialogState();
}

class _PersonMergeDialogState extends State<_PersonMergeDialog> {
  List<Person> _all = const [];
  Person? _target;
  Person? _source;
  String _active = 'target';
  final _ctrl = TextEditingController();
  bool _loading = true;
  bool _busy = false;
  String _msg = '';

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final res = await widget.api.persons(limit: 2000);
      if (!mounted) return;
      setState(() {
        _all = res.items;
        _loading = false;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _loading = false;
          _msg = '加载演员失败：${friendlyError(e)}';
        });
      }
    }
  }

  List<Person> get _items {
    final q = _ctrl.text.trim().toLowerCase();
    return _all.where((p) {
      if (p.id == _target?.id || p.id == _source?.id) return false;
      if (q.isEmpty) return true;
      if (p.name.toLowerCase().contains(q)) return true;
      return p.aliases.any((a) => a.toLowerCase().contains(q));
    }).toList();
  }

  void _pick(Person p) {
    setState(() {
      if (_active == 'target') {
        _target = p;
        _active = 'source';
      } else {
        _source = p;
        _active = 'target';
      }
      _ctrl.clear();
    });
  }

  Future<void> _merge() async {
    final target = _target;
    final source = _source;
    if (target == null || source == null) return;
    final ok = await confirmAction(
      context,
      title: '合并演员',
      message:
          '把「${source.name}」合并到「${target.name}」？\n「${source.name}」的作品与别名会并入「${target.name}」，旧名会记成曾用名；之后刮削/导入遇到旧名会自动归到「${target.name}」。',
      confirmLabel: '合并',
    );
    if (!ok || !mounted) return;
    setState(() {
      _busy = true;
      _msg = '';
    });
    try {
      await widget.api.mergePerson(sourceId: source.id, targetId: target.id);
      if (mounted) Navigator.of(context).pop(true);
    } catch (e) {
      if (mounted) {
        setState(() {
          _busy = false;
          _msg = '合并失败：${friendlyError(e)}';
        });
      }
    }
  }

  Widget _slot(String label, Person? p, String which) {
    final active = _active == which;
    return InkWell(
      onTap: () => setState(() => _active = which),
      borderRadius: BorderRadius.circular(10),
      child: Container(
        padding: const EdgeInsets.all(10),
        decoration: BoxDecoration(
          color: active
              ? VelaColors.accent.withValues(alpha: 0.06)
              : VelaColors.bg.withValues(alpha: 0.6),
          borderRadius: BorderRadius.circular(10),
          border: Border.all(
            color: active
                ? VelaColors.accent.withValues(alpha: 0.6)
                : Colors.white12,
          ),
        ),
        child: Row(
          children: [
            Text(
              label,
              style: const TextStyle(fontSize: 11, color: VelaColors.dim),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: p == null
                  ? Text(
                      active ? '在下面列表里点选一位演员' : '点击后从列表选择',
                      style: const TextStyle(
                        fontSize: 12,
                        color: VelaColors.dim,
                      ),
                    )
                  : Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          p.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontSize: 13,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        Text(
                          '${p.workCount} 部 · ${personCategoryLabels[p.category] ?? '未分类'}',
                          style: const TextStyle(
                            fontSize: 11,
                            color: VelaColors.muted,
                          ),
                        ),
                      ],
                    ),
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final items = _items;
    return Dialog(
      backgroundColor: VelaColors.surface,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 640, maxHeight: 640),
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text(
                '合并演员',
                style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700),
              ),
              const SizedBox(height: 2),
              const Text(
                '选择保留的主名（主演员）和要被并入的演员；合并后旧名作为曾用名保留',
                style: TextStyle(fontSize: 11, color: VelaColors.muted),
              ),
              const SizedBox(height: 10),
              Row(
                children: [
                  Expanded(child: _slot('主演员（保留）', _target, 'target')),
                  const Padding(
                    padding: EdgeInsets.symmetric(horizontal: 8),
                    child: Icon(
                      Icons.compare_arrows,
                      size: 16,
                      color: VelaColors.dim,
                    ),
                  ),
                  Expanded(child: _slot('并入（合并后消失）', _source, 'source')),
                ],
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _ctrl,
                autofocus: true,
                style: const TextStyle(fontSize: 12),
                decoration: InputDecoration(
                  isDense: true,
                  prefixIcon: const Icon(Icons.search, size: 16),
                  hintText:
                      '搜索演员名或别名，为「${_active == 'target' ? '主演员' : '并入演员'}」选人…',
                ),
                onChanged: (_) => setState(() {}),
              ),
              const SizedBox(height: 8),
              Container(
                constraints: const BoxConstraints(maxHeight: 280),
                decoration: BoxDecoration(
                  color: VelaColors.bg.withValues(alpha: 0.6),
                  borderRadius: BorderRadius.circular(8),
                  border: Border.all(color: Colors.white12),
                ),
                child: _loading
                    ? const Padding(
                        padding: EdgeInsets.all(24),
                        child: Center(child: CircularProgressIndicator()),
                      )
                    : items.isEmpty
                    ? const Padding(
                        padding: EdgeInsets.all(16),
                        child: Text(
                          '没有匹配的演员',
                          style: TextStyle(color: VelaColors.dim),
                        ),
                      )
                    : ListView(
                        shrinkWrap: true,
                        children: [
                          for (final p in items.take(300))
                            InkWell(
                              onTap: () => _pick(p),
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 10,
                                  vertical: 6,
                                ),
                                child: Row(
                                  children: [
                                    Expanded(
                                      child: Column(
                                        crossAxisAlignment:
                                            CrossAxisAlignment.start,
                                        children: [
                                          Text(
                                            p.name,
                                            maxLines: 1,
                                            overflow: TextOverflow.ellipsis,
                                            style: const TextStyle(
                                              fontSize: 12,
                                            ),
                                          ),
                                          if (p.aliases.isNotEmpty)
                                            Text(
                                              p.aliases.take(3).join(' / '),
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
                                    Text(
                                      '${p.workCount} 部',
                                      style: const TextStyle(
                                        fontSize: 11,
                                        color: VelaColors.muted,
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                        ],
                      ),
              ),
              if (_msg.isNotEmpty)
                Padding(
                  padding: const EdgeInsets.only(top: 8),
                  child: Text(
                    _msg,
                    style: const TextStyle(
                      fontSize: 12,
                      color: VelaColors.muted,
                    ),
                  ),
                ),
              const SizedBox(height: 10),
              Row(
                mainAxisAlignment: MainAxisAlignment.end,
                children: [
                  OutlinedButton(
                    onPressed: () => Navigator.of(context).pop(),
                    child: const Text('关闭'),
                  ),
                  const SizedBox(width: 8),
                  FilledButton(
                    onPressed: _busy || _target == null || _source == null
                        ? null
                        : _merge,
                    child: Text(_busy ? '合并中…' : '确认合并'),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}
