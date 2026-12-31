import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/models.dart';
import 'package:vela_desktop/platform_shell.dart';
import 'package:vela_desktop/widgets.dart';

/// Touch affordances that stand in for right-click / popup menus on Android
/// (plan §4.3): a long press on a card opens its context menu anchored at
/// the card's centre; the desktop mapping is untouched.
void main() {
  testWidgets(
    'DESKTOP: long press stays the caller\'s, menu on secondary tap',
    (tester) async {
      var longPresses = 0;
      Offset? menuAt;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Center(
              child: SizedBox(
                width: 300,
                height: 520,
                child: PosterCard(
                  api: _NoApi(),
                  item: _card,
                  onTap: () {},
                  onLongPress: () => longPresses++,
                  onSecondaryTapDown: (d) => menuAt = d.globalPosition,
                ),
              ),
            ),
          ),
        ),
      );
      await tester.longPress(find.byType(PosterCard));
      await tester.pump();
      expect(longPresses, 1);
      expect(
        menuAt,
        isNull,
        reason: 'desktop long press must not open the menu',
      );
      await tester.tap(find.byType(PosterCard), buttons: kSecondaryButton);
      await tester.pump();
      expect(menuAt, isNotNull, reason: 'desktop right-click opens the menu');
    },
  );

  testWidgets('ANDROID: long press opens the menu at the card centre', (
    tester,
  ) async {
    useAndroidShell();
    var longPresses = 0;
    Offset? menuAt;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Center(
            child: SizedBox(
              width: 300,
              height: 520,
              child: PosterCard(
                api: _NoApi(),
                item: _card,
                onTap: () {},
                onLongPress: () => longPresses++,
                onSecondaryTapDown: (d) => menuAt = d.globalPosition,
              ),
            ),
          ),
        ),
      ),
    );
    await tester.longPress(find.byType(PosterCard));
    await tester.pump();
    expect(longPresses, 0, reason: 'Android long press belongs to the menu');
    expect(menuAt, isNotNull);
    final rect = tester.getRect(find.byType(PosterCard));
    expect(menuAt, rect.center);
    // Secondary tap is still wired (a mouse plugged into a tablet).
    menuAt = null;
    await tester.tap(find.byType(PosterCard), buttons: kSecondaryButton);
    await tester.pump();
    expect(menuAt, isNotNull);
  });

  testWidgets('ANDROID: a card without a menu keeps its long press', (
    tester,
  ) async {
    useAndroidShell();
    var longPresses = 0;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Center(
            child: SizedBox(
              width: 300,
              height: 520,
              child: PosterCard(
                api: _NoApi(),
                item: _card,
                onTap: () {},
                onLongPress: () => longPresses++,
              ),
            ),
          ),
        ),
      ),
    );
    await tester.longPress(find.byType(PosterCard));
    await tester.pump();
    expect(longPresses, 1);
  });
}

class _NoApi implements ApiClient {
  @override
  dynamic noSuchMethod(Invocation invocation) =>
      invocation.memberName == #imageUrl ? '' : super.noSuchMethod(invocation);
}

final _card = WorkCard.fromJson({
  'id': 1,
  'kind': 'movie',
  'title': 'T',
  'year': 2025,
  'jav_number': '',
  'rating': 0,
  'duration_sec': 3600,
  'cover_shape': 'portrait',
  'poster_id': 0,
  'poster': '',
  'position_sec': 0,
  'progress_duration': 0,
  'finished': false,
});
