// 全应用文字可选可复制（SelectionArea）的行为测试。
//
// 覆盖真实接线：velaSelectionArea / velaPageRoute / showAppDialog。
// 只模拟剪贴板平台通道；手势、焦点、路由、选区都用真实 Flutter 实现。
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/theme.dart';
import 'package:vela_desktop/widgets.dart';

class _MockClipboard {
  dynamic clipboardData = <String, dynamic>{'text': null};

  Future<Object?> handleMethodCall(MethodCall call) async {
    switch (call.method) {
      case 'Clipboard.getData':
        return clipboardData;
      case 'Clipboard.hasStrings':
        final map = clipboardData as Map<String, dynamic>?;
        final text = map?['text'] as String?;
        return <String, bool>{'value': text != null && text.isNotEmpty};
      case 'Clipboard.setData':
        clipboardData = call.arguments;
    }
    return null;
  }
}

Offset _charPos(RenderParagraph p, int offset) {
  final local = p.getOffsetForCaret(
    TextPosition(offset: offset),
    const Rect.fromLTWH(0, 0, 2, 20),
  );
  return p.localToGlobal(local) + Offset(2, p.preferredLineHeight * 0.6);
}

RenderParagraph _para(WidgetTester tester, String text) {
  return tester.renderObject<RenderParagraph>(
    find.descendant(of: find.text(text), matching: find.byType(RichText)).first,
  );
}

Future<void> _ctrl(WidgetTester tester, LogicalKeyboardKey key) async {
  await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
  await tester.sendKeyDownEvent(key);
  await tester.sendKeyUpEvent(key);
  await tester.pump();
  await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
  await tester.pump();
}

/// 用鼠标从 [text] 的第 [from] 个字符拖到第 [to] 个字符。
Future<void> _dragSelect(
  WidgetTester tester,
  String text,
  int from,
  int to,
) async {
  final p = _para(tester, text);
  final g = await tester.startGesture(
    _charPos(p, from),
    kind: PointerDeviceKind.mouse,
  );
  addTearDown(g.removePointer);
  await tester.pump();
  await g.moveTo(_charPos(p, to));
  await tester.pump();
  await g.up();
  await tester.pump();
}

Future<void> _rightClick(WidgetTester tester, String text, int offset) async {
  final p = _para(tester, text);
  final g = await tester.startGesture(
    _charPos(p, offset),
    kind: PointerDeviceKind.mouse,
    buttons: kSecondaryMouseButton,
  );
  addTearDown(g.removePointer);
  await tester.pump();
  await g.up();
  await tester.pump(const Duration(milliseconds: 200));
}

class _Probe extends StatefulWidget {
  const _Probe();

  @override
  State<_Probe> createState() => _ProbeState();
}

class _ProbeState extends State<_Probe> {
  final counters = <String, int>{};
  double slider = 0.5;
  String? sliderStart;
  final controller = TextEditingController(text: 'field text');

  void bump(String k) => setState(() => counters[k] = (counters[k] ?? 0) + 1);

  @override
  void dispose() {
    controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: SingleChildScrollView(
        padding: const EdgeInsets.all(20),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text('Hello world', key: ValueKey('plain1')),
            const SizedBox(height: 8),
            const Text('Second line 第二行', key: ValueKey('plain2')),
            const SizedBox(height: 8),
            InkWell(
              onTap: () => bump('cardTap'),
              child: const Padding(
                padding: EdgeInsets.symmetric(vertical: 8),
                child: Text('Inside card'),
              ),
            ),
            // 与顶栏 DragToMoveArea 相同的组合：pan 优先于选区拖选。
            GestureDetector(
              behavior: HitTestBehavior.translucent,
              onPanStart: (_) => bump('panStart'),
              onDoubleTap: () => bump('panDoubleTap'),
              child: const SizedBox(
                width: 300,
                height: 40,
                child: Text('Drag bar'),
              ),
            ),
            // 与播放器控件同型的自绘右键处理：右键回调优先，不弹选区菜单。
            GestureDetector(
              behavior: HitTestBehavior.opaque,
              onSecondaryTap: () => bump('secondaryTap'),
              child: const Padding(
                padding: EdgeInsets.symmetric(vertical: 8),
                child: Text('Right click me'),
              ),
            ),
            const SizedBox(height: 8),
            TextField(controller: controller, key: const ValueKey('tf')),
            const SizedBox(height: 8),
            Slider(
              value: slider,
              onChangeStart: (v) => sliderStart = '$v',
              onChanged: (v) => setState(() => slider = v),
            ),
            Text('slider=$slider start=$sliderStart'),
            const SizedBox(height: 8),
            GestureDetector(
              behavior: HitTestBehavior.opaque,
              onTap: () => bump('videoTap'),
              onDoubleTap: () => bump('videoDoubleTap'),
              child: Container(
                width: 400,
                height: 120,
                color: Colors.black12,
                alignment: Alignment.center,
                child: const Text('Video area'),
              ),
            ),
            const SizedBox(height: 8),
            ElevatedButton(
              onPressed: () => bump('button'),
              child: const Text('按钮'),
            ),
            const SizedBox(height: 8),
            Text('counters=$counters'),
          ],
        ),
      ),
    );
  }
}

Future<void> _touchDoubleTap(WidgetTester tester, String text) async {
  final f = find.text(text);
  await tester.tap(f);
  await tester.pump(const Duration(milliseconds: 80));
  await tester.tap(f);
  await tester.pump(const Duration(milliseconds: 400));
}

/// 与 PlayerPanel._videoSurface() 的安卓分支同构：禁选 + 空手势占位。
class _PlayerSurfaceProbe extends StatelessWidget {
  const _PlayerSurfaceProbe({required this.onTap, required this.onDoubleTap});

  final VoidCallback onTap;
  final VoidCallback onDoubleTap;

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: onTap,
      onDoubleTap: onDoubleTap,
      onLongPress: () {},
      onHorizontalDragStart: (_) {},
      onHorizontalDragUpdate: (_) {},
      onHorizontalDragEnd: (_) {},
      child: const SelectionContainer.disabled(
        child: ColoredBox(
          color: Colors.black,
          child: Center(child: Text('Video overlay text')),
        ),
      ),
    );
  }
}

void main() {
  late _MockClipboard clip;

  setUp(() {
    clip = _MockClipboard();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(
          SystemChannels.platform,
          clip.handleMethodCall,
        );
  });

  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(SystemChannels.platform, null);
  });

  Future<void> pumpProbe(WidgetTester tester) async {
    tester.view.physicalSize = const Size(1200, 1000);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: velaSelectionArea(const _Probe()),
      ),
    );
    await tester.pump();
  }

  String? clipboardText() => (clip.clipboardData as Map)['text'] as String?;

  testWidgets('普通 Text：鼠标拖选 + Ctrl+C 复制', (tester) async {
    await pumpProbe(tester);
    await _dragSelect(tester, 'Hello world', 1, 9);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'ello wor');
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('跨多个 Text 拖选：Ctrl+C 复制连续文本', (tester) async {
    await pumpProbe(tester);
    final first = _para(tester, 'Hello world');
    final second = _para(tester, 'Second line 第二行');
    final g = await tester.startGesture(
      _charPos(first, 6),
      kind: PointerDeviceKind.mouse,
    );
    addTearDown(g.removePointer);
    await tester.pump();
    await g.moveTo(_charPos(second, 6));
    await tester.pump();
    await g.up();
    await tester.pump();
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    final copied = clipboardText();
    expect(copied, isNotNull);
    expect(copied, contains('world'));
    expect(copied, contains('Second'));
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('卡片里的文字：拖选复制且不触发卡片点击', (tester) async {
    await pumpProbe(tester);
    await _dragSelect(tester, 'Inside card', 0, 8);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Inside c');
    final state = tester.state<_ProbeState>(find.byType(_Probe));
    expect(state.counters['cardTap'], isNull);
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('右键菜单：中文「复制」「全选」，点复制写入剪贴板', (tester) async {
    await pumpProbe(tester);
    await _dragSelect(tester, 'Hello world', 1, 9);
    await _rightClick(tester, 'Hello world', 4);
    expect(find.text('复制'), findsOneWidget);
    expect(find.text('全选'), findsOneWidget);
    expect(find.text('Copy'), findsNothing);
    expect(find.text('Select all'), findsNothing);
    await tester.tap(find.text('复制'));
    await tester.pump();
    expect(clipboardText(), 'ello wor');
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('右键菜单：未选中时不弹选区菜单（不再冒出「全选」）；Ctrl+A 仍能全选', (tester) async {
    await pumpProbe(tester);
    await _rightClick(tester, 'Hello world', 4);
    expect(find.text('全选'), findsNothing);
    expect(find.text('复制'), findsNothing);
    // 全选还在：走键盘 Ctrl+A（选中本区域文字）+ Ctrl+C。
    await _ctrl(tester, LogicalKeyboardKey.keyA);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    final copied = clipboardText();
    expect(copied, isNotNull);
    expect(copied, contains('Hello world'));
    expect(copied, contains('Second line 第二行'));
    expect(copied, contains('Inside card'));
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('按钮 / 卡片点击不受影响', (tester) async {
    await pumpProbe(tester);
    await tester.tap(find.text('按钮'));
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(find.text('Inside card'));
    await tester.pump(const Duration(milliseconds: 400));
    final state = tester.state<_ProbeState>(find.byType(_Probe));
    expect(state.counters['button'], 1);
    expect(state.counters['cardTap'], 1);
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('Slider 拖动不受影响', (tester) async {
    await pumpProbe(tester);
    final before = tester.state<_ProbeState>(find.byType(_Probe)).slider;
    await tester.drag(find.byType(Slider), const Offset(120, 0));
    await tester.pump();
    final state = tester.state<_ProbeState>(find.byType(_Probe));
    expect(state.slider, greaterThan(before));
    expect(state.sliderStart, isNotNull);
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('视频区双击不受影响', (tester) async {
    await pumpProbe(tester);
    await tester.tap(find.text('Video area'));
    await tester.pump(const Duration(milliseconds: 80));
    await tester.tap(find.text('Video area'));
    await tester.pump(const Duration(milliseconds: 400));
    final state = tester.state<_ProbeState>(find.byType(_Probe));
    expect(state.counters['videoDoubleTap'], 1);
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('顶栏拖动（pan）与双击仍由手势识别器优先', (tester) async {
    await pumpProbe(tester);
    final pos = tester.getCenter(find.text('Drag bar'));
    final g = await tester.startGesture(pos, kind: PointerDeviceKind.mouse);
    addTearDown(g.removePointer);
    await tester.pump();
    await g.moveBy(const Offset(60, 0));
    await tester.pump();
    await g.up();
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(find.text('Drag bar'));
    await tester.pump(const Duration(milliseconds: 80));
    await tester.tap(find.text('Drag bar'));
    await tester.pump(const Duration(milliseconds: 400));
    final state = tester.state<_ProbeState>(find.byType(_Probe));
    expect(state.counters['panStart'], 1);
    expect(state.counters['panDoubleTap'], 1);
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('自绘右键处理（如播放器 +1/-1 控件）优先且不弹选区菜单', (tester) async {
    await pumpProbe(tester);
    await _rightClick(tester, 'Right click me', 4);
    final state = tester.state<_ProbeState>(find.byType(_Probe));
    expect(state.counters['secondaryTap'], 1);
    expect(find.text('全选'), findsNothing);
    expect(find.text('复制'), findsNothing);
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('TextField：Ctrl+A / Ctrl+C 仍作用于输入框', (tester) async {
    await pumpProbe(tester);
    await tester.tap(find.byKey(const ValueKey('tf')));
    await tester.pump(const Duration(milliseconds: 200));
    await _ctrl(tester, LogicalKeyboardKey.keyA);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    final state = tester.state<_ProbeState>(find.byType(_Probe));
    expect(clipboardText(), 'field text');
    expect(
      state.controller.selection,
      const TextSelection(baseOffset: 0, extentOffset: 10),
    );
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('velaPageRoute：新推入的页面可选，Ctrl+A 只选当前页', (tester) async {
    tester.view.physicalSize = const Size(1200, 1000);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: velaSelectionArea(const _RouteHost()),
      ),
    );
    await tester.pump();
    await tester.tap(find.text('go'));
    await tester.pumpAndSettle();
    expect(find.text('Pushed page text'), findsOneWidget);

    await _dragSelect(tester, 'Pushed page text', 1, 12);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), isNotNull);
    expect(clipboardText(), isNot(contains('Home page text')));
    expect(clipboardText(), contains('ushed page '));

    clip.clipboardData = <String, dynamic>{'text': null};
    await _ctrl(tester, LogicalKeyboardKey.keyA);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Pushed page text');
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('showAppDialog：弹窗文字可选可复制，Ctrl+A 不含底层页面', (tester) async {
    tester.view.physicalSize = const Size(1200, 1000);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: velaSelectionArea(const _DialogHost()),
      ),
    );
    await tester.pump();
    await tester.tap(find.text('打开弹窗'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsOneWidget);

    await _dragSelect(tester, '弹窗内容可以复制', 0, 4);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), '弹窗内容');

    clip.clipboardData = <String, dynamic>{'text': null};
    await _ctrl(tester, LogicalKeyboardKey.keyA);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    // 选区只覆盖弹窗自身（内容 + 按钮文字），不含底层页面。
    expect(clipboardText(), '弹窗内容可以复制关闭');
    expect(clipboardText(), isNot(contains('页面文字')));
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('嵌套选区（浮层/弹窗叠在页面上）：各自独立，内层优先', (tester) async {
    tester.view.physicalSize = const Size(1200, 1000);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: velaSelectionArea(
          Scaffold(
            body: Column(
              children: [
                const Padding(
                  padding: EdgeInsets.all(20),
                  child: Text('Outer detail text'),
                ),
                velaSelectionArea(
                  const Padding(
                    padding: EdgeInsets.all(20),
                    child: Text('Inner player text'),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
    await tester.pump();

    await _dragSelect(tester, 'Inner player text', 0, 6);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Inner ');

    clip.clipboardData = <String, dynamic>{'text': null};
    await _ctrl(tester, LogicalKeyboardKey.keyA);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Inner player text');

    clip.clipboardData = <String, dynamic>{'text': null};
    await _dragSelect(tester, 'Outer detail text', 0, 6);
    await _ctrl(tester, LogicalKeyboardKey.keyA);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Outer detail text');
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('播放器快捷键：选中文字后 Focus(onKeyEvent) 仍先收到按键', (tester) async {
    tester.view.physicalSize = const Size(1200, 1000);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    final pressed = <LogicalKeyboardKey>[];
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: Focus(
          autofocus: true,
          onKeyEvent: (node, event) {
            if (event is! KeyDownEvent) return KeyEventResult.ignored;
            final key = event.logicalKey;
            if (key == LogicalKeyboardKey.space ||
                key == LogicalKeyboardKey.arrowRight) {
              pressed.add(key);
              return KeyEventResult.handled;
            }
            return KeyEventResult.ignored;
          },
          child: velaSelectionArea(
            const Scaffold(body: Center(child: Text('Player panel text'))),
          ),
        ),
      ),
    );
    await tester.pump();

    // 先拖选文字（焦点落到选区），Ctrl+C 仍能复制。
    await _dragSelect(tester, 'Player panel text', 0, 7);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Player ');

    // 播放器快捷键（空格/方向键）仍由上层 Focus 先处理。
    await tester.sendKeyDownEvent(LogicalKeyboardKey.space);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.space);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.arrowRight);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.arrowRight);
    await tester.pump();
    expect(pressed, [LogicalKeyboardKey.space, LogicalKeyboardKey.arrowRight]);
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('根 Overlay 的 OverlayPortal 内容：在 builder 内包选区后可选可复制', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1200, 1000);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: velaSelectionArea(const _OverlayHost()),
      ),
    );
    await tester.pump();
    await tester.tap(find.text('显示浮层'));
    await tester.pumpAndSettle();

    await _dragSelect(tester, 'Portal text', 0, 7);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Portal ');

    clip.clipboardData = <String, dynamic>{'text': null};
    await _ctrl(tester, LogicalKeyboardKey.keyA);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Portal text');
    expect(clipboardText(), isNot(contains('底层页面')));
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('IndexedStack：每个 tab 独立选区，Ctrl+A 不含隐藏 tab', (tester) async {
    tester.view.physicalSize = const Size(1200, 1000);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(theme: buildVelaTheme(), home: const _TabsHost()),
    );
    await tester.pump();

    await _dragSelect(tester, 'Visible tab A', 0, 13);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Visible tab A');

    clip.clipboardData = <String, dynamic>{'text': null};
    await _ctrl(tester, LogicalKeyboardKey.keyA);
    await _ctrl(tester, LogicalKeyboardKey.keyC);
    expect(clipboardText(), 'Visible tab A');
    expect(clipboardText(), isNot(contains('Hidden tab B')));
  }, variant: TargetPlatformVariant.only(TargetPlatform.windows));

  testWidgets('安卓触屏：双击选区文字会弹「复制」菜单（对照）', (tester) async {
    tester.view.physicalSize = const Size(800, 600);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: velaSelectionArea(
          const Scaffold(body: Center(child: Text('Page text'))),
        ),
      ),
    );
    await tester.pump();
    await _touchDoubleTap(tester, 'Page text');
    expect(find.text('复制'), findsOneWidget);
  }, variant: TargetPlatformVariant.only(TargetPlatform.android));

  testWidgets('安卓触屏：播放器画面不吃选区手势——双击不弹「复制 / 全选」', (tester) async {
    tester.view.physicalSize = const Size(800, 600);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    var taps = 0;
    var dbl = 0;
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: velaSelectionArea(
          Scaffold(
            body: Column(
              children: [
                const Text('Page text'),
                Expanded(
                  child: _PlayerSurfaceProbe(
                    onTap: () => taps++,
                    onDoubleTap: () => dbl++,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
    await tester.pump();
    await _touchDoubleTap(tester, 'Video overlay text');
    expect(find.text('复制'), findsNothing);
    expect(find.text('全选'), findsNothing);
    expect(dbl, 1);
    expect(taps, 0);
    // 横向滑动也不选中外层页面文字。
    final g = await tester.startGesture(
      tester.getCenter(find.text('Video overlay text')),
    );
    addTearDown(g.removePointer);
    await g.moveBy(const Offset(120, 0));
    await tester.pump();
    await g.up();
    await tester.pump(const Duration(milliseconds: 200));
    expect(find.text('复制'), findsNothing);
  }, variant: TargetPlatformVariant.only(TargetPlatform.android));
}

class _RouteHost extends StatelessWidget {
  const _RouteHost();

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text('Home page text'),
            ElevatedButton(
              onPressed: () => Navigator.of(context).push(
                velaPageRoute<void>(
                  builder: (_) => const Scaffold(
                    body: Center(child: Text('Pushed page text')),
                  ),
                ),
              ),
              child: const Text('go'),
            ),
          ],
        ),
      ),
    );
  }
}

class _DialogHost extends StatelessWidget {
  const _DialogHost();

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text('页面文字'),
            ElevatedButton(
              onPressed: () => showAppDialog<void>(
                context: context,
                builder: (ctx) => AlertDialog(
                  content: const Text('弹窗内容可以复制'),
                  actions: [
                    TextButton(
                      onPressed: () => Navigator.of(ctx).pop(),
                      child: const Text('关闭'),
                    ),
                  ],
                ),
              ),
              child: const Text('打开弹窗'),
            ),
          ],
        ),
      ),
    );
  }
}

class _OverlayHost extends StatefulWidget {
  const _OverlayHost();

  @override
  State<_OverlayHost> createState() => _OverlayHostState();
}

class _OverlayHostState extends State<_OverlayHost> {
  final _controller = OverlayPortalController();

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Column(
        children: [
          const Text('底层页面'),
          TextButton(onPressed: _controller.show, child: const Text('显示浮层')),
          OverlayPortal(
            controller: _controller,
            overlayLocation: OverlayChildLocation.rootOverlay,
            // 与 player_page 的根 OverlayPortal 同构：Positioned 在外、选区在浮层子树内。
            overlayChildBuilder: (context) => Positioned.fill(
              child: velaSelectionArea(
                const ColoredBox(
                  color: Colors.black54,
                  child: Center(
                    child: Text(
                      'Portal text',
                      style: TextStyle(color: Colors.white, fontSize: 20),
                    ),
                  ),
                ),
              ),
            ),
            child: const SizedBox.shrink(),
          ),
        ],
      ),
    );
  }
}

class _TabsHost extends StatelessWidget {
  const _TabsHost();

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: IndexedStack(
        index: 0,
        children: [
          velaSelectionArea(
            const Padding(
              padding: EdgeInsets.all(20),
              child: Text('Visible tab A'),
            ),
          ),
          velaSelectionArea(
            const Padding(
              padding: EdgeInsets.all(20),
              child: Text('Hidden tab B'),
            ),
          ),
        ],
      ),
    );
  }
}
