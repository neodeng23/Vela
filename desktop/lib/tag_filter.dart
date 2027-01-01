import 'package:flutter/material.dart';

import 'models.dart';
import 'theme.dart';

const String decrackTagName = '无码破解';

/// 内容页 / 演员页共用的标签排序：无码破解固定第一个，其余按作品数降序。
List<Tag> sortContentTags(Iterable<Tag> tags) {
  final list = [...tags];
  list.sort((a, b) {
    final pa = a.name == decrackTagName ? 0 : 1;
    final pb = b.name == decrackTagName ? 0 : 1;
    if (pa != pb) return pa - pb;
    return b.workCount.compareTo(a.workCount);
  });
  return list;
}

/// 标签筛选条：两行折叠 + 展开/收起，多选（传 selectedIds）。
class ContentTagBar extends StatelessWidget {
  const ContentTagBar({
    super.key,
    required this.tags,
    required this.selectedIds,
    required this.onToggle,
    required this.onClear,
  });

  final List<Tag> tags;
  final Set<int> selectedIds;
  final ValueChanged<int> onToggle;
  final VoidCallback onClear;

  @override
  Widget build(BuildContext context) {
    final list = sortContentTags(tags);
    return _CollapsibleTagWrap(
      chips: [
        _tagChip('全部标签', selectedIds.isEmpty, onClear),
        for (final t in list)
          _tagChip(
            t.workCount > 0 ? '${t.name} ${t.workCount}' : t.name,
            selectedIds.contains(t.id),
            () => onToggle(t.id),
            accent: t.name == decrackTagName && !selectedIds.contains(t.id),
          ),
      ],
    );
  }
}

/// 片商筛选条：两行折叠 + 展开/收起，单选（一个作品只有一个片商）。
/// 排序沿用服务端给的 work_count 降序；点已选中的片商 = 取消筛选。
class ContentMakerBar extends StatelessWidget {
  const ContentMakerBar({
    super.key,
    required this.makers,
    required this.selected,
    required this.onPick,
  });

  final List<MakerCount> makers;
  final String selected;
  final ValueChanged<String> onPick;

  @override
  Widget build(BuildContext context) {
    return _CollapsibleTagWrap(
      chips: [
        _tagChip('全部片商', selected.isEmpty, () => onPick('')),
        for (final m in makers)
          _tagChip(
            m.workCount > 0 ? '${m.name} ${m.workCount}' : m.name,
            selected == m.name,
            () => onPick(selected == m.name ? '' : m.name),
          ),
      ],
    );
  }
}

Widget _tagChip(
  String label,
  bool active,
  VoidCallback onTap, {
  bool accent = false,
}) {
  return InkWell(
    onTap: onTap,
    borderRadius: BorderRadius.circular(999),
    child: Container(
      padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 5),
      decoration: BoxDecoration(
        color: active ? VelaColors.fg : null,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(
          color: active
              ? VelaColors.fg
              : accent
              ? VelaColors.accent.withValues(alpha: 0.45)
              : VelaColors.line,
        ),
      ),
      child: Text(
        label,
        style: TextStyle(
          fontSize: 12,
          color: active
              ? VelaColors.bg
              : accent
              ? VelaColors.accent
              : VelaColors.muted,
          fontWeight: active ? FontWeight.w600 : FontWeight.w400,
        ),
      ),
    ),
  );
}

class _CollapsibleTagWrap extends StatefulWidget {
  const _CollapsibleTagWrap({required this.chips});

  final List<Widget> chips;

  @override
  State<_CollapsibleTagWrap> createState() => _CollapsibleTagWrapState();
}

class _CollapsibleTagWrapState extends State<_CollapsibleTagWrap> {
  static const double _gap = 6;

  bool _expanded = false;
  bool _overflow = false;
  double? _collapsedHeight;
  double? _lastWidth;
  final GlobalKey _wrapKey = GlobalKey();
  final GlobalKey _firstChipKey = GlobalKey();

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _measure());
  }

  @override
  void didUpdateWidget(covariant _CollapsibleTagWrap oldWidget) {
    super.didUpdateWidget(oldWidget);
    WidgetsBinding.instance.addPostFrameCallback((_) => _measure());
  }

  void _measure() {
    if (!mounted) return;
    final chipBox =
        _firstChipKey.currentContext?.findRenderObject() as RenderBox?;
    final wrapBox = _wrapKey.currentContext?.findRenderObject() as RenderBox?;
    if (chipBox == null || wrapBox == null) return;
    final collapsed = chipBox.size.height * 2 + _gap;
    final overflow = wrapBox.size.height > collapsed + 1;
    if (overflow != _overflow || collapsed != _collapsedHeight) {
      setState(() {
        _overflow = overflow;
        _collapsedHeight = collapsed;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, constraints) {
        // 宽度变了（窗口 resize / 布局变化）才重新测；父级任意 setState 引起的
        // 重建不再每帧调度 post-frame 回调。
        if (constraints.maxWidth != _lastWidth) {
          _lastWidth = constraints.maxWidth;
          WidgetsBinding.instance.addPostFrameCallback((_) => _measure());
        }
        final wrap = Wrap(
          key: _wrapKey,
          spacing: _gap,
          runSpacing: _gap,
          children: [
            for (var i = 0; i < widget.chips.length; i++)
              i == 0
                  ? KeyedSubtree(key: _firstChipKey, child: widget.chips[i])
                  : widget.chips[i],
          ],
        );
        final collapsedHeight = _collapsedHeight;
        final clip = !_expanded && _overflow && collapsedHeight != null;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (clip)
              SizedBox(
                height: collapsedHeight,
                width: double.infinity,
                child: ClipRect(
                  child: OverflowBox(
                    alignment: Alignment.topLeft,
                    minWidth: constraints.maxWidth,
                    maxWidth: constraints.maxWidth,
                    minHeight: 0,
                    maxHeight: double.infinity,
                    child: wrap,
                  ),
                ),
              )
            else
              wrap,
            if (_overflow)
              Padding(
                padding: const EdgeInsets.only(top: 2),
                child: Center(
                  child: Tooltip(
                    message: _expanded ? '收起标签' : '展开全部标签',
                    child: InkWell(
                      onTap: () => setState(() => _expanded = !_expanded),
                      borderRadius: BorderRadius.circular(999),
                      child: Container(
                        height: 24,
                        width: 48,
                        alignment: Alignment.center,
                        decoration: BoxDecoration(
                          borderRadius: BorderRadius.circular(999),
                          border: Border.all(color: VelaColors.line),
                        ),
                        child: Icon(
                          _expanded
                              ? Icons.keyboard_arrow_up
                              : Icons.keyboard_arrow_down,
                          size: 16,
                          color: VelaColors.muted,
                        ),
                      ),
                    ),
                  ),
                ),
              ),
          ],
        );
      },
    );
  }
}
