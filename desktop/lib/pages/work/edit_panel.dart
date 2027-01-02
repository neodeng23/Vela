part of '../work_page.dart';

class _WorkEditPanel extends StatefulWidget {
  const _WorkEditPanel({
    required this.api,
    required this.work,
    required this.onDone,
  });
  final ApiClient api;
  final WorkDetail work;
  final VoidCallback onDone;

  @override
  State<_WorkEditPanel> createState() => _WorkEditPanelState();
}

class _WorkEditPanelState extends State<_WorkEditPanel> {
  late final Map<String, TextEditingController> _c;
  late final Map<String, String> _initial;
  late final List<PersonRef> _initialCast;
  late List<PersonRef> _cast;
  final _actorCtrl = TextEditingController();
  List<Person> _actorResults = const [];
  bool _actorBusy = false;
  Timer? _actorDebounce;
  String _actorMsg = '';
  bool _saving = false;
  String _msg = '';
  String _actionBusy = '';

  /// 这部作品有没有可删的封面图（poster / backdrop / still）——series 的海报挂在
  /// 分集上，自己的 images 为空，删除封面按钮置灰。
  bool get _hasCoverImages => widget.work.images.any(
    (im) => im.kind == 'poster' || im.kind == 'backdrop' || im.kind == 'still',
  );

  @override
  void initState() {
    super.initState();
    final w = widget.work;
    final cast = <PersonRef>[];
    for (final p in w.persons) {
      if (p.role != 'actor' && p.role != 'actress') continue;
      if (cast.any((x) => x.id == p.id)) continue;
      cast.add(p);
    }
    _initialCast = cast;
    _cast = List.of(cast);
    final values = {
      'title': w.title,
      'original_title': w.originalTitle,
      'jav_number': w.javNumber,
      'year': w.year > 0 ? '${w.year}' : '',
      'release_date': w.releaseDate,
      'critic_rating': w.rating > 0 ? '${w.rating}' : '',
      'maker': w.maker,
      'label': w.label,
      'director': w.director,
      'series_name': w.seriesName,
      'release_family': w.releaseFamily,
      'synopsis': w.synopsis,
    };
    _initial = Map.of(values);
    _c = {
      for (final e in values.entries)
        e.key: TextEditingController(text: e.value),
    };
  }

  @override
  void dispose() {
    _actorDebounce?.cancel();
    _actorCtrl.dispose();
    for (final c in _c.values) {
      c.dispose();
    }
    super.dispose();
  }

  void _onActorQuery(String value) {
    _actorDebounce?.cancel();
    final q = value.trim();
    if (q.isEmpty) {
      setState(() => _actorResults = const []);
      return;
    }
    _actorDebounce = Timer(const Duration(milliseconds: 220), () async {
      try {
        final items = await widget.api.searchPersons(q);
        if (!mounted || _actorCtrl.text.trim() != q) return;
        setState(() {
          _actorResults = items
              .where((p) => !_cast.any((c) => c.id == p.id))
              .toList();
        });
      } catch (_) {
        if (mounted) setState(() => _actorResults = const []);
      }
    });
  }

  void _addActor(PersonRef p) {
    setState(() {
      if (!_cast.any((c) => c.id == p.id)) _cast.add(p);
      _actorCtrl.clear();
      _actorResults = const [];
      _actorMsg = '';
    });
  }

  Future<void> _createActor() async {
    final name = _actorCtrl.text.trim();
    if (name.isEmpty || _actorBusy) return;
    setState(() {
      _actorBusy = true;
      _actorMsg = '';
    });
    try {
      final res = await widget.api.createPerson(
        name,
        category: widget.work.kind == 'jav' ? 'japanese_adult' : '',
      );
      if (!mounted) return;
      _addActor(
        PersonRef(
          id: res.person.id,
          name: res.person.name,
          role: widget.work.kind == 'jav' ? 'actress' : 'actor',
        ),
      );
    } catch (e) {
      if (mounted) setState(() => _actorMsg = '新建演员失败：${friendlyError(e)}');
    } finally {
      if (mounted) setState(() => _actorBusy = false);
    }
  }

  Future<void> _save() async {
    final body = <String, dynamic>{};
    for (final k in _c.keys) {
      final v = _c[k]!.text;
      if (v == _initial[k]) continue;
      if (k == 'year') {
        body[k] = v.trim().isEmpty ? 0 : int.tryParse(v.trim()) ?? 0;
      } else if (k == 'critic_rating') {
        body[k] = v.trim().isEmpty ? 0 : double.tryParse(v.trim()) ?? 0;
      } else {
        body[k] = v;
      }
    }
    final castIds = _cast.map((c) => c.id).toList();
    final initialIds = _initialCast.map((c) => c.id).toList();
    if (!listEquals(castIds, initialIds)) {
      body['person_ids'] = castIds;
    }
    if (body.isEmpty) {
      setState(() => _msg = '没有改动');
      return;
    }
    setState(() {
      _saving = true;
      _msg = '';
    });
    try {
      await widget.api.patchWork(widget.work.id, body);
      widget.onDone();
    } catch (e) {
      if (mounted) setState(() => _msg = friendlyError(e));
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _clearScrape() async {
    final ok = await confirmAction(
      context,
      title: '删除刮削',
      message:
          '清空「${widget.work.title}」的所有刮削文字信息？\n标题恢复为番号/文件名，演员、标签、刮削记录一并删除，不可恢复。',
      confirmLabel: '删除刮削',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _actionBusy = 'clear';
      _msg = '';
    });
    try {
      await widget.api.clearWorkScrape(widget.work.id);
      widget.onDone();
    } catch (e) {
      if (mounted) setState(() => _msg = friendlyError(e));
    } finally {
      if (mounted) setState(() => _actionBusy = '');
    }
  }

  Future<void> _deleteCover() async {
    final ok = await confirmAction(
      context,
      title: '删除封面',
      message: '删除「${widget.work.title}」的封面和剧照图片？不可恢复。',
      confirmLabel: '删除封面',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() {
      _actionBusy = 'cover';
      _msg = '';
    });
    try {
      await widget.api.deleteWorkCover(widget.work.id);
      widget.onDone();
    } catch (e) {
      if (mounted) setState(() => _msg = friendlyError(e));
    } finally {
      if (mounted) setState(() => _actionBusy = '');
    }
  }

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: VelaColors.bg.withValues(alpha: 0.6),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: Colors.white12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          LayoutBuilder(
            builder: (context, constraints) {
              final twoCols = constraints.maxWidth > 720;
              final fields = [
                _field('标题', 'title'),
                _field('原名', 'original_title'),
                _field('番号', 'jav_number'),
                _field('年份', 'year'),
                _field('发行日期（YYYY-MM-DD）', 'release_date'),
                _field('评分（0-10）', 'critic_rating'),
                _field('制作商', 'maker'),
                _field('厂牌', 'label'),
                _field('导演', 'director'),
                _field('系列', 'series_name'),
              ];
              if (!twoCols) return Column(children: fields);
              return Wrap(
                spacing: 12,
                runSpacing: 10,
                children: [
                  for (final f in fields)
                    SizedBox(width: (constraints.maxWidth - 12) / 2, child: f),
                ],
              );
            },
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              const SizedBox(
                width: 120,
                child: Text(
                  '分类 family',
                  style: TextStyle(fontSize: 12, color: VelaColors.muted),
                ),
              ),
              DropdownButton<String>(
                value:
                    const [
                      '',
                      'censored',
                      'amateur',
                      'uncensored',
                      'fc2',
                      'western',
                    ].contains(_c['release_family']!.text)
                    ? _c['release_family']!.text
                    : '',
                dropdownColor: VelaColors.surface2,
                underline: const SizedBox.shrink(),
                items: const [
                  DropdownMenuItem(value: '', child: Text('未设置')),
                  DropdownMenuItem(value: 'censored', child: Text('有码')),
                  DropdownMenuItem(value: 'amateur', child: Text('素人')),
                  DropdownMenuItem(value: 'uncensored', child: Text('无码')),
                  DropdownMenuItem(value: 'fc2', child: Text('FC2')),
                  DropdownMenuItem(value: 'western', child: Text('欧美')),
                ],
                onChanged: (v) =>
                    setState(() => _c['release_family']!.text = v ?? ''),
              ),
            ],
          ),
          const SizedBox(height: 8),
          TextField(
            controller: _c['synopsis'],
            maxLines: 3,
            decoration: const InputDecoration(labelText: '简介'),
          ),
          const SizedBox(height: 10),
          const Text(
            '演员',
            style: TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: [
              for (final p in _cast)
                InputChip(
                  label: Text(p.name, style: const TextStyle(fontSize: 12)),
                  onDeleted: () =>
                      setState(() => _cast.removeWhere((x) => x.id == p.id)),
                  visualDensity: VisualDensity.compact,
                ),
              if (_cast.isEmpty)
                const Padding(
                  padding: EdgeInsets.symmetric(vertical: 4),
                  child: Text(
                    '还没有演员',
                    style: TextStyle(fontSize: 11, color: VelaColors.dim),
                  ),
                ),
            ],
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _actorCtrl,
                  onChanged: (v) {
                    setState(() {});
                    _onActorQuery(v);
                  },
                  onSubmitted: (_) {
                    if (_actorResults.isNotEmpty) {
                      final p = _actorResults.first;
                      _addActor(
                        PersonRef(
                          id: p.id,
                          name: p.name,
                          role: widget.work.kind == 'jav' ? 'actress' : 'actor',
                        ),
                      );
                    } else {
                      _createActor();
                    }
                  },
                  style: const TextStyle(fontSize: 13),
                  decoration: const InputDecoration(
                    isDense: true,
                    hintText: '搜索现有演员，或输入名字新建…',
                  ),
                ),
              ),
              if (_actorCtrl.text.trim().isNotEmpty) ...[
                const SizedBox(width: 8),
                OutlinedButton(
                  onPressed: _actorBusy ? null : _createActor,
                  child: Text(_actorBusy ? '新建中…' : '新建演员'),
                ),
              ],
            ],
          ),
          if (_actorResults.isNotEmpty)
            Container(
              margin: const EdgeInsets.only(top: 6),
              constraints: const BoxConstraints(maxHeight: 180),
              decoration: BoxDecoration(
                color: VelaColors.bg,
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: VelaColors.line),
              ),
              child: ListView(
                shrinkWrap: true,
                children: [
                  for (final p in _actorResults)
                    ListTile(
                      dense: true,
                      visualDensity: VisualDensity.compact,
                      title: Text(p.name, style: const TextStyle(fontSize: 12)),
                      trailing: Text(
                        '${p.workCount} 部',
                        style: const TextStyle(
                          fontSize: 11,
                          color: VelaColors.dim,
                        ),
                      ),
                      onTap: () => _addActor(
                        PersonRef(
                          id: p.id,
                          name: p.name,
                          role: widget.work.kind == 'jav' ? 'actress' : 'actor',
                        ),
                      ),
                    ),
                ],
              ),
            ),
          if (_actorMsg.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(
                _actorMsg,
                style: TextStyle(fontSize: 12, color: Colors.red.shade300),
              ),
            ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              FilledButton(
                onPressed: _saving || _actionBusy.isNotEmpty ? null : _save,
                child: Text(_saving ? '保存中…' : '保存字段'),
              ),
              OutlinedButton(
                onPressed: _saving || _actionBusy.isNotEmpty
                    ? null
                    : _clearScrape,
                style: OutlinedButton.styleFrom(
                  foregroundColor: Colors.red.shade300,
                  side: BorderSide(
                    color: Colors.red.shade300.withValues(alpha: 0.4),
                  ),
                ),
                child: Text(_actionBusy == 'clear' ? '删除中…' : '删除刮削'),
              ),
              OutlinedButton(
                onPressed: _saving || _actionBusy.isNotEmpty || !_hasCoverImages
                    ? null
                    : _deleteCover,
                style: OutlinedButton.styleFrom(
                  foregroundColor: Colors.red.shade300,
                  side: BorderSide(
                    color: Colors.red.shade300.withValues(alpha: 0.4),
                  ),
                ),
                child: Text(_actionBusy == 'cover' ? '删除中…' : '删除封面'),
              ),
              const Text(
                '修改过的字段会标记为用户所有，刮削不会覆盖',
                style: TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
              if (_msg.isNotEmpty)
                Text(
                  _msg,
                  style: TextStyle(fontSize: 12, color: Colors.red.shade300),
                ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _field(String label, String key) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: const TextStyle(fontSize: 12, color: VelaColors.muted),
          ),
          const SizedBox(height: 4),
          TextField(
            controller: _c[key],
            style: const TextStyle(fontSize: 13),
            decoration: const InputDecoration(isDense: true),
          ),
        ],
      ),
    );
  }
}
