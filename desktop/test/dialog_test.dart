import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/widgets.dart';

void main() {
  testWidgets('showAppDialog 遮罩从顶栏下方开始并正常关闭', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Builder(
            builder: (context) => Center(
              child: ElevatedButton(
                onPressed: () => showAppDialog<void>(
                  context: context,
                  builder: (ctx) => AlertDialog(
                    content: const Text('弹窗内容'),
                    actions: [
                      TextButton(
                        onPressed: () => Navigator.of(ctx).pop(),
                        child: const Text('好的'),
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
    expect(find.byType(AlertDialog), findsOneWidget);
    final barrier = find.byWidgetPredicate(
      (w) => w is ModalBarrier && w.color != null,
    );
    expect(barrier, findsOneWidget);
    expect(tester.getRect(barrier).top, VelaHeader.height);
    await tester.tap(find.text('好的'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsNothing);
  });
}
