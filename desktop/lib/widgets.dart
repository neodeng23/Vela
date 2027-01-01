import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;
import 'dart:ui' show ImageFilter;

import 'package:flutter/foundation.dart'
    show SynchronousFuture, immutable, protected;
import 'package:flutter/material.dart';

import 'api.dart';
import 'models.dart';
import 'platform_shell.dart';
export 'platform_shell.dart' show WindowControls, isAndroidShell;
import 'theme.dart';

/// Maps a card's long-press / secondary-tap affordances onto the current
/// platform. Touch has no right button, so on Android a long press fires
/// [onSecondaryTapDown] with the widget's centre as the anchor (the menu
/// is positioned from `details.globalPosition`). Desktop keeps long-press
/// for the caller (multi-select) and the menu on right-click. Cards that
/// have no menu keep their plain long-press on both.
(VoidCallback?, GestureTapDownCallback?) longPressAsContextMenu(
  BuildContext context, {
  required VoidCallback? onLongPress,
  required GestureTapDownCallback? onSecondaryTapDown,
}) {
  if (!isAndroidShell || onSecondaryTapDown == null) {
    return (onLongPress, onSecondaryTapDown);
  }
  return (
    () {
      final box = context.findRenderObject() as RenderBox?;
      if (box == null) return;
      onSecondaryTapDown(
        TapDownDetails(
          globalPosition: box.localToGlobal(box.size.center(Offset.zero)),
        ),
      );
    },
    onSecondaryTapDown,
  );
}

/// Single platform-wide size format: always xx.xx + unit, 1024-based.
String formatBytes(int bytes) {
  if (bytes < 0) return '0.00 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  var value = bytes.toDouble();
  var idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx++;
  }
  return '${value.toStringAsFixed(2)} ${units[idx]}';
}

String formatDuration(int seconds) {
  if (seconds <= 0) return '';
  final h = seconds ~/ 3600;
  final m = (seconds % 3600) ~/ 60;
  final s = seconds % 60;
  String two(int v) => v.toString().padLeft(2, '0');
  return h > 0 ? '$h:${two(m)}:${two(s)}' : '${two(m)}:${two(s)}';
}

/// 应用顶栏高度（Shell 顶栏、对话框遮罩起点、窗口全屏起点共用）。
const double velaTopBarHeight = 48;

/// 全应用文字选区：子树里的普通 [Text] 都能鼠标拖选、Ctrl+C、右键复制。
/// [SelectionArea] 需要 [Overlay] 祖先，必须包在路由/对话框内容外层，不能包在
/// Navigator 之上；每个页面路由用 [velaPageRoute] 自动包一层。
Widget velaSelectionArea(Widget child) {
  return SelectionArea(
    contextMenuBuilder: _velaSelectionContextMenu,
    child: child,
  );
}

/// 卡片自带右键菜单（[showCtxMenu]）弹出时，要压掉 [SelectionArea] 同一时刻
/// 弹的文字选区菜单（只有「全选」），否则卡片上右击会同时冒出两个菜单。
int _selectionMenuSuppressUntilMs = 0;

/// 卡片右键菜单弹出前调用：短时间内不让文字选区菜单显示。
void suppressSelectionContextMenu() {
  _selectionMenuSuppressUntilMs = DateTime.now().millisecondsSinceEpoch + 1000;
}

/// 右键菜单项：value 由调用方定义；danger 用警告色显示。
class VelaCtxMenuItem {
  const VelaCtxMenuItem(this.value, this.label, {this.danger = false});
  final String value;
  final String label;
  final bool danger;
}

/// 即时弹出的右键菜单（无 300ms 生长动画）。返回选中项 value；点空白关闭返回 null。
Future<String?> showVelaCtxMenu(
  BuildContext context,
  Offset globalPos,
  List<VelaCtxMenuItem> items,
) async {
  final overlayBox =
      Overlay.of(context, rootOverlay: true).context.findRenderObject()
          as RenderBox?;
  if (overlayBox == null) return null;
  final local = overlayBox.globalToLocal(globalPos);
  // 压掉 SelectionArea 同时弹的文字选区菜单（只有「全选」）。
  suppressSelectionContextMenu();
  const itemHeight = 32.0;
  const menuWidth = 132.0;
  final menuHeight = items.length * itemHeight;
  // 贴边别溢出：右边放不下往左收，下边放不下往上翻。
  final left =
      (local.dx + menuWidth > overlayBox.size.width
              ? overlayBox.size.width - menuWidth
              : local.dx)
          .clamp(0.0, overlayBox.size.width - menuWidth)
          .toDouble();
  final top =
      (local.dy + menuHeight > overlayBox.size.height
              ? local.dy - menuHeight
              : local.dy)
          .clamp(0.0, overlayBox.size.height - menuHeight)
          .toDouble();
  const dangerColor = Color(0xFFFF8A80);
  return showGeneralDialog<String>(
    context: context,
    useRootNavigator: true,
    barrierDismissible: true,
    barrierLabel: '关闭菜单',
    barrierColor: Colors.transparent,
    transitionDuration: Duration.zero,
    pageBuilder: (dialogContext, _, __) => Stack(
      children: [
        Positioned(
          left: left,
          top: top,
          child: Material(
            color: VelaColors.surface2,
            elevation: 6,
            borderRadius: BorderRadius.circular(6),
            child: Container(
              width: menuWidth,
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(6),
                border: Border.all(color: VelaColors.border),
              ),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  for (final it in items)
                    InkWell(
                      onTap: () => Navigator.of(dialogContext).pop(it.value),
                      child: SizedBox(
                        height: itemHeight,
                        child: Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 12),
                          child: Align(
                            alignment: Alignment.centerLeft,
                            child: Text(
                              it.label,
                              style: TextStyle(
                                fontSize: 13,
                                color: it.danger ? dangerColor : VelaColors.fg,
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        ),
      ],
    ),
  );
}

/// 选区右键菜单：Flutter 默认按钮文案是英文 Copy / Select all，这里统一中文。
Widget _velaSelectionContextMenu(
  BuildContext context,
  SelectableRegionState selectableRegionState,
) {
  final items = selectableRegionState.contextMenuButtonItems;
  // 没选中文字时右击，Flutter 只给一项「全选」——这不是用户要的选区菜单（还会
  // 跟卡片右键菜单打架 / 在空白处冒出来），直接不弹；有选区才给「复制 / 全选」。
  final hasSelection = items.any(
    (item) => item.type == ContextMenuButtonType.copy,
  );
  if (!hasSelection) return const SizedBox.shrink();
  if (DateTime.now().millisecondsSinceEpoch < _selectionMenuSuppressUntilMs) {
    return const SizedBox.shrink();
  }
  return AdaptiveTextSelectionToolbar.buttonItems(
    anchors: selectableRegionState.contextMenuAnchors,
    buttonItems: [
      for (final item in items)
        switch (item.type) {
          ContextMenuButtonType.copy => item.copyWith(label: '复制'),
          ContextMenuButtonType.selectAll => item.copyWith(label: '全选'),
          _ => item,
        },
    ],
  );
}

/// 应用内页面路由：路由内容包一层 [velaSelectionArea]，整页文字可选可复制。
/// 每个路由独立一个选区，Ctrl+A 只选当前页面，不会带上被盖住的下层页面。
/// [name] 写入 RouteSettings.name（如 'entity' 标记演员/标签页，切库时保留不弹）。
Route<T> velaPageRoute<T>({required WidgetBuilder builder, String? name}) {
  return MaterialPageRoute<T>(
    settings: name == null ? null : RouteSettings(name: name),
    builder: (context) => velaSelectionArea(builder(context)),
  );
}

class VelaBackButton extends StatelessWidget {
  const VelaBackButton({super.key, this.onPressed});

  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    return IconButton(
      icon: const Icon(Icons.arrow_back, size: 20, color: VelaColors.fg),
      tooltip: '返回',
      visualDensity: VisualDensity.compact,
      constraints: const BoxConstraints.tightFor(width: 36, height: 36),
      padding: EdgeInsets.zero,
      onPressed: onPressed ?? () => Navigator.of(context).pop(),
    );
  }
}

class PosterCard extends StatelessWidget {
  const PosterCard({
    super.key,
    required this.api,
    required this.item,
    required this.onTap,
    this.shape,
    this.onLongPress,
    this.onSecondaryTapDown,
    this.selecting = false,
    this.selected = false,
  });

  final ApiClient api;
  final WorkCard item;
  final VoidCallback onTap;
  final String? shape;
  final VoidCallback? onLongPress;
  final GestureTapDownCallback? onSecondaryTapDown;
  final bool selecting;
  final bool selected;

  @override
  Widget build(BuildContext context) {
    final meta = [
      if (item.year > 0) '${item.year}',
      if (item.javNumber.isNotEmpty) item.javNumber,
    ].join(' · ');
    final frameShape = shape ?? item.coverShape;
    final frameAspect = frameShape == 'landscape' ? 3 / 2 : 2 / 3;
    final aspect = item.posterAspect;
    final contain =
        aspect > 0 &&
        (aspect / frameAspect > 1.35 || frameAspect / aspect > 1.35);
    final imgUrl = item.posterId > 0
        ? api.imageUrl(item.posterId, width: 300)
        : '';
    // Touch has no secondary button: a long press opens the same context
    // menu, anchored at the card's centre. Desktop keeps long-press for
    // the caller (multi-select) and the menu on right-click.
    final (longPress, secondary) = longPressAsContextMenu(
      context,
      onLongPress: onLongPress,
      onSecondaryTapDown: onSecondaryTapDown,
    );
    return InkWell(
      onTap: onTap,
      onLongPress: longPress,
      onSecondaryTapDown: secondary,
      borderRadius: BorderRadius.circular(4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          AspectRatio(
            aspectRatio: frameAspect,
            child: ClipRRect(
              borderRadius: BorderRadius.circular(4),
              child: Stack(
                fit: StackFit.expand,
                children: [
                  if (item.posterId > 0) ...[
                    if (contain)
                      ImageFiltered(
                        imageFilter: ImageFilter.blur(sigmaX: 18, sigmaY: 18),
                        child: Opacity(
                          opacity: 0.55,
                          child: Image(
                            image: VelaImageProvider(
                              imgUrl,
                              client: api.imageHttpClient,
                            ),
                            fit: BoxFit.cover,
                            filterQuality: FilterQuality.low,
                            errorBuilder: (_, _, _) => const SizedBox.shrink(),
                          ),
                        ),
                      ),
                    Image(
                      image: VelaImageProvider(
                        imgUrl,
                        client: api.imageHttpClient,
                      ),
                      fit: contain ? BoxFit.contain : BoxFit.cover,
                      width: double.infinity,
                      filterQuality: FilterQuality.medium,
                      errorBuilder: (_, _, _) => const _PosterPlaceholder(),
                    ),
                    if (item.rating > 0)
                      Positioned(
                        top: 4,
                        right: 4,
                        child: Tooltip(
                          message:
                              '${ratingSourceLabel(item.ratingSource)} · ${item.rating.toStringAsFixed(1)} / ${ratingScale(item.ratingSource)}',
                          child: Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 5,
                              vertical: 2,
                            ),
                            decoration: BoxDecoration(
                              color: Colors.black.withValues(alpha: 0.75),
                              borderRadius: BorderRadius.circular(4),
                            ),
                            child: Row(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                const Icon(
                                  Icons.star,
                                  size: 10,
                                  color: Colors.amber,
                                ),
                                const SizedBox(width: 2),
                                Text(
                                  item.rating.toStringAsFixed(1),
                                  style: const TextStyle(
                                    fontSize: 11,
                                    color: Colors.amber,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ),
                  ] else
                    const _PosterPlaceholder(),
                  if (selecting) ...[
                    if (selected)
                      Positioned.fill(
                        child: IgnorePointer(
                          child: DecoratedBox(
                            decoration: BoxDecoration(
                              color: VelaColors.accent.withValues(alpha: 0.18),
                              border: Border.all(
                                color: VelaColors.accent,
                                width: 2,
                              ),
                              borderRadius: BorderRadius.circular(4),
                            ),
                          ),
                        ),
                      ),
                    Positioned(
                      left: 6,
                      top: 6,
                      child: Icon(
                        selected ? Icons.check_circle : Icons.circle_outlined,
                        size: 22,
                        color: selected
                            ? VelaColors.accent
                            : Colors.white.withValues(alpha: 0.9),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
          const SizedBox(height: 6),
          Text(
            item.title,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(
              fontSize: 13,
              height: 1.25,
              color: VelaColors.fg,
            ),
          ),
          if (meta.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 2),
              child: Text(
                meta,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
        ],
      ),
    );
  }
}

class _PosterPlaceholder extends StatelessWidget {
  const _PosterPlaceholder();

  @override
  Widget build(BuildContext context) {
    return Container(
      color: VelaColors.surface2,
      alignment: Alignment.center,
      child: const Icon(Icons.movie_outlined, color: VelaColors.dim, size: 28),
    );
  }
}

/// Responsive poster grid as a sliver: rows are built on demand, so pages that
/// append pages on scroll don't mount every loaded card at once. Pages compose
/// it inside a [CustomScrollView] (usually after a SliverList of header /
/// filter widgets).
class PosterGridSliver extends StatelessWidget {
  const PosterGridSliver({
    super.key,
    required this.api,
    required this.items,
    required this.onTap,
    this.padding = EdgeInsets.zero,
    this.onLongPress,
    this.onSecondaryTapDown,
    this.selecting = false,
    this.selectedIds = const <int>{},
  });

  final ApiClient api;
  final List<WorkCard> items;
  final void Function(WorkCard item) onTap;
  final EdgeInsets padding;
  final void Function(WorkCard item)? onLongPress;
  final void Function(WorkCard item, TapDownDetails details)?
  onSecondaryTapDown;
  final bool selecting;
  final Set<int> selectedIds;

  @override
  Widget build(BuildContext context) {
    return SliverLayoutBuilder(
      builder: (context, constraints) {
        const spacing = 14.0;
        final usable = constraints.crossAxisExtent - padding.horizontal;
        final cols = ((usable + spacing) / (215 + spacing)).floor().clamp(
          2,
          12,
        );
        var landscape = 0;
        var portrait = 0;
        for (final w in items) {
          if (w.coverShape == 'landscape') {
            landscape++;
          } else {
            portrait++;
          }
        }
        final gridShape = landscape > portrait ? 'landscape' : 'portrait';
        final rowCount = (items.length + cols - 1) ~/ cols;
        Widget rowAt(int index) {
          final start = index * cols;
          final chunk = items.sublist(
            start,
            start + cols > items.length ? items.length : start + cols,
          );
          return Padding(
            padding: const EdgeInsets.only(bottom: 18),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                for (var c = 0; c < cols; c++) ...[
                  if (c > 0) const SizedBox(width: spacing),
                  Expanded(
                    child: c < chunk.length
                        ? PosterCard(
                            api: api,
                            item: chunk[c],
                            shape: gridShape,
                            selecting: selecting,
                            selected: selectedIds.contains(chunk[c].id),
                            onTap: () => onTap(chunk[c]),
                            onLongPress: onLongPress == null
                                ? null
                                : () => onLongPress!(chunk[c]),
                            onSecondaryTapDown: onSecondaryTapDown == null
                                ? null
                                : (d) => onSecondaryTapDown!(chunk[c], d),
                          )
                        : const SizedBox.shrink(),
                  ),
                ],
              ],
            ),
          );
        }

        return SliverPadding(
          padding: padding,
          sliver: SliverList(
            delegate: SliverChildBuilderDelegate(
              (context, i) => rowAt(i),
              childCount: rowCount,
            ),
          ),
        );
      },
    );
  }
}

class ErrorRetry extends StatelessWidget {
  const ErrorRetry({super.key, required this.message, required this.onRetry});

  final String message;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Icon(Icons.error_outline, size: 36, color: VelaColors.muted),
            const SizedBox(height: 12),
            Text(
              message,
              textAlign: TextAlign.center,
              style: const TextStyle(color: VelaColors.muted, fontSize: 13),
            ),
            const SizedBox(height: 16),
            OutlinedButton(onPressed: onRetry, child: const Text('重试')),
          ],
        ),
      ),
    );
  }
}

class SectionTitle extends StatelessWidget {
  const SectionTitle(this.text, {super.key, this.hint, this.action});

  final String text;
  final String? hint;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(0, 20, 0, 10),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.center,
        children: [
          Text(
            text,
            style: const TextStyle(
              fontSize: 17,
              fontWeight: FontWeight.w700,
              color: VelaColors.fg,
            ),
          ),
          if (hint != null && hint!.isNotEmpty) ...[
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                hint!,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(fontSize: 12, color: VelaColors.muted),
              ),
            ),
          ] else
            const Spacer(),
          if (action != null) action!,
        ],
      ),
    );
  }
}

/// Loads images through the [HttpClient] shared with [ApiClient], so self-signed
/// HTTPS endpoints trusted via TOFU / [ApiClient] pin logic load identically to API calls.
@immutable
class VelaImageProvider extends ImageProvider<VelaImageProvider> {
  const VelaImageProvider(this.url, {required this.client});

  final String url;
  final HttpClient client;

  @override
  Future<VelaImageProvider> obtainKey(ImageConfiguration configuration) {
    return SynchronousFuture<VelaImageProvider>(this);
  }

  @override
  @protected
  ImageStreamCompleter loadImage(
    VelaImageProvider key,
    ImageDecoderCallback decode,
  ) {
    return MultiFrameImageStreamCompleter(
      codec: _fetchAndDecode(key, decode),
      scale: 1.0,
      debugLabel: key.url,
    );
  }

  Future<ui.Codec> _fetchAndDecode(
    VelaImageProvider key,
    ImageDecoderCallback decode,
  ) async {
    if (key.url.isEmpty) {
      throw ArgumentError.value(key.url, 'url', 'empty image url');
    }
    final uri = Uri.tryParse(key.url);
    if (uri == null || (uri.scheme != 'http' && uri.scheme != 'https')) {
      throw ArgumentError.value(key.url, 'url', 'invalid image url');
    }
    final req = await key.client.getUrl(uri);
    final resp = await req.close();
    if (resp.statusCode != HttpStatus.ok) {
      await resp.drain<void>();
      throw HttpException('HTTP ${resp.statusCode}', uri: uri);
    }
    final builder = BytesBuilder(copy: false);
    await for (final chunk in resp) {
      builder.add(chunk);
    }
    final bytes = builder.takeBytes();
    return decode(await ui.ImmutableBuffer.fromUint8List(bytes));
  }

  @override
  bool operator ==(Object other) {
    return other is VelaImageProvider && other.url == url;
  }

  @override
  int get hashCode => url.hashCode;

  @override
  String toString() => 'VelaImageProvider("$url")';
}

class VelaImage extends StatelessWidget {
  const VelaImage({
    super.key,
    required this.api,
    required this.url,
    this.width,
    this.fit = BoxFit.cover,
    this.placeholderIcon = Icons.movie_outlined,
  });

  final ApiClient api;
  final String url;
  final int? width;
  final BoxFit fit;
  final IconData placeholderIcon;

  @override
  Widget build(BuildContext context) {
    if (url.isEmpty) {
      return Container(
        color: VelaColors.surface2,
        alignment: Alignment.center,
        child: Icon(placeholderIcon, color: VelaColors.dim, size: 28),
      );
    }
    return Image(
      image: VelaImageProvider(
        api.urlForPath(url, width: width),
        client: api.imageHttpClient,
      ),
      fit: fit,
      width: double.infinity,
      height: double.infinity,
      filterQuality: FilterQuality.medium,
      errorBuilder: (_, _, _) => Container(
        color: VelaColors.surface2,
        alignment: Alignment.center,
        child: Icon(placeholderIcon, color: VelaColors.dim, size: 28),
      ),
    );
  }
}

final Set<Route<dynamic>> _openInsetDialogRoutes = <Route<dynamic>>{};

/// 当前根 Navigator 上是否有通过 [showAppDialog] 打开的应用内弹窗。
bool get hasOpenAppDialog => _openInsetDialogRoutes.isNotEmpty;

/// 关闭所有应用内弹窗（不传结果 = 取消语义），供 Shell 顶栏返回/切 tab 调用，
/// 避免弹窗遮罩只盖顶栏以下时，顶栏点击把弹窗下层页面 pop 掉而让弹窗悬在别的页上。
void dismissOpenAppDialogs() {
  final routes = _openInsetDialogRoutes.toList().reversed.toList();
  for (final r in routes) {
    if (!r.isActive) continue;
    final nav = r.navigator;
    if (nav == null || !nav.mounted) continue;
    if (r.isCurrent) {
      nav.pop();
    } else {
      nav.removeRoute(r);
    }
  }
}

/// 应用内对话框：遮罩与内容只覆盖顶栏（VelaHeader.height）以下区域。
/// 系统 showDialog 的根遮罩会盖住整窗，弹窗打开时点不到标题栏的最小化/
/// 关闭；这里让标题栏保持在弹窗之上、始终可点可拖。
Future<T?> showAppDialog<T>({
  required BuildContext context,
  required WidgetBuilder builder,
  bool barrierDismissible = true,
}) async {
  final navigator = Navigator.of(context, rootNavigator: true);
  final route = _InsetDialogRoute<T>(
    builder: builder,
    dismissible: barrierDismissible,
  );
  _openInsetDialogRoutes.add(route);
  try {
    return await navigator.push<T>(route);
  } finally {
    _openInsetDialogRoutes.remove(route);
  }
}

class _InsetDialogRoute<T> extends PopupRoute<T> {
  _InsetDialogRoute({required this.builder, required this.dismissible});

  final WidgetBuilder builder;
  final bool dismissible;

  @override
  Color? get barrierColor => null;

  @override
  bool get barrierDismissible => false;

  @override
  String? get barrierLabel => null;

  @override
  Duration get transitionDuration => const Duration(milliseconds: 140);

  // 默认的 ModalBarrier 会吞掉整窗点击（连透明色也会），这里整块让掉：
  // 真正的遮罩在 _InsetDialogHost 里，只铺顶栏以下。
  @override
  Widget buildModalBarrier() => const SizedBox.shrink();

  @override
  Widget buildPage(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
  ) {
    return _InsetDialogHost(builder: builder, barrierDismissible: dismissible);
  }

  @override
  Widget buildTransitions(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
    Widget child,
  ) {
    return FadeTransition(opacity: animation, child: child);
  }
}

class _InsetDialogHost extends StatelessWidget {
  const _InsetDialogHost({
    required this.builder,
    required this.barrierDismissible,
  });

  final WidgetBuilder builder;
  final bool barrierDismissible;

  @override
  Widget build(BuildContext context) {
    final top = velaTopBarHeight;
    final label = MaterialLocalizations.of(context).modalBarrierDismissLabel;
    return Stack(
      children: [
        Positioned(
          left: 0,
          right: 0,
          top: top,
          bottom: 0,
          child: ModalBarrier(
            dismissible: barrierDismissible,
            color: Colors.black54,
            semanticsLabel: label,
          ),
        ),
        Positioned(
          left: 0,
          right: 0,
          top: top,
          bottom: 0,
          child: Builder(
            builder: (ctx) => Center(child: velaSelectionArea(builder(ctx))),
          ),
        ),
      ],
    );
  }
}

Future<bool> confirmAction(
  BuildContext context, {
  required String title,
  required String message,
  String confirmLabel = '确认',
  bool destructive = false,
}) async {
  final res = await showAppDialog<bool>(
    context: context,
    builder: (ctx) => AlertDialog(
      backgroundColor: VelaColors.surface,
      title: Text(title, style: const TextStyle(fontSize: 16)),
      content: Text(
        message,
        style: const TextStyle(
          fontSize: 13,
          color: VelaColors.muted,
          height: 1.6,
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(ctx).pop(false),
          child: const Text('取消', style: TextStyle(color: VelaColors.muted)),
        ),
        FilledButton(
          style: FilledButton.styleFrom(
            backgroundColor: destructive
                ? Colors.red.shade700
                : VelaColors.accent,
          ),
          onPressed: () => Navigator.of(ctx).pop(true),
          child: Text(confirmLabel),
        ),
      ],
    ),
  );
  return res == true;
}

void showSnack(BuildContext context, String message) {
  if (!context.mounted) return;
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(message)));
}

String fmtCount(int n) {
  if (n >= 10000) {
    final s = (n / 10000).toStringAsFixed(1);
    return '${s.endsWith('.0') ? s.substring(0, s.length - 2) : s} 万';
  }
  return n.toString();
}

class VelaTag extends StatelessWidget {
  const VelaTag(this.text, {super.key, this.onTap});
  final String text;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final child = Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
      decoration: BoxDecoration(
        color: VelaColors.surface2,
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        text,
        style: const TextStyle(fontSize: 12, color: VelaColors.muted),
      ),
    );
    if (onTap == null) return child;
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(999),
      child: child,
    );
  }
}
