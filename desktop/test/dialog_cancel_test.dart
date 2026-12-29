import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/widgets.dart';

// Regression: the delete/rename dialogs are pushed as showAppDialog<String>
// (and the rename result type is a record). Their cancel buttons used to
// pop(false) — a bool into a non-bool route. Release builds pop anyway, but
// debug/profile hit Route._debugCheckCanConsumeResult and the dialog never
// closes. Cancel must pop(null), which every result type accepts.
void main() {
  testWidgets('showAppDialog<String> 取消 pop(null) 能关闭', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Builder(
            builder: (context) => Center(
              child: ElevatedButton(
                onPressed: () => showAppDialog<String>(
                  context: context,
                  builder: (ctx) => AlertDialog(
                    title: const Text('删除媒体文件'),
                    actions: [
                      TextButton(
                        onPressed: () => Navigator.of(ctx).pop(null),
                        child: const Text('取消'),
                      ),
                      FilledButton(
                        onPressed: () => Navigator.of(ctx).pop('ok'),
                        child: const Text('确认删除'),
                      ),
                    ],
                  ),
                ),
                child: const Text('打开'),
              ),
            ),
          ),
        ),
      ),
    );
    final barriersBefore = find.byType(ModalBarrier).evaluate().length;
    await tester.tap(find.text('打开'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsOneWidget);
    // The dialog route adds its own barrier on top of the home route's one.
    expect(find.byType(ModalBarrier).evaluate().length, barriersBefore + 1);

    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsNothing);
    expect(find.byType(ModalBarrier).evaluate().length, barriersBefore);
    expect(tester.takeException(), isNull);
  });

  testWidgets('showAppDialog<record> 取消 pop(null) 能关闭', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Builder(
            builder: (context) => Center(
              child: ElevatedButton(
                onPressed: () =>
                    showAppDialog<({int? workId, bool workChanged})>(
                      context: context,
                      builder: (ctx) => AlertDialog(
                        title: const Text('重命名媒体文件'),
                        actions: [
                          TextButton(
                            onPressed: () => Navigator.of(ctx).pop(null),
                            child: const Text('取消'),
                          ),
                        ],
                      ),
                    ),
                child: const Text('打开'),
              ),
            ),
          ),
        ),
      ),
    );
    final barriersBefore = find.byType(ModalBarrier).evaluate().length;
    await tester.tap(find.text('打开'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsOneWidget);
    expect(find.byType(ModalBarrier).evaluate().length, barriersBefore + 1);

    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsNothing);
    expect(find.byType(ModalBarrier).evaluate().length, barriersBefore);
    expect(tester.takeException(), isNull);
  });

  testWidgets('bool 结果 pop(false) 对 String 路由会被断言拦截（锁定根因）', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Builder(
            builder: (context) => Center(
              child: ElevatedButton(
                onPressed: () => showAppDialog<String>(
                  context: context,
                  builder: (ctx) => AlertDialog(
                    actions: [
                      TextButton(
                        onPressed: () => Navigator.of(ctx).pop(false),
                        child: const Text('取消'),
                      ),
                    ],
                  ),
                ),
                child: const Text('打开'),
              ),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('打开'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();
    // The mismatched pop is refused: the dialog is still up and the
    // framework reported the type assertion.
    expect(find.byType(AlertDialog), findsOneWidget);
    expect(tester.takeException(), isA<AssertionError>());
  });
}
