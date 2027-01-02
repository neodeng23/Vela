import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/pages/player_page.dart';

void main() {
  bool take({
    bool fullscreen = false,
    bool windowFullscreen = false,
    bool focusInPlayer = false,
    bool opened = true,
    bool foreground = true,
    bool typing = false,
  }) => shouldTakeGlobalPlayerKey(
    fullscreen: fullscreen,
    windowFullscreen: windowFullscreen,
    focusInPlayer: focusInPlayer,
    opened: opened,
    foreground: foreground,
    typing: typing,
  );

  test('非全屏、焦点不在播放器上时也接管方向键（玩家在页面上）', () {
    expect(take(), isTrue);
  });

  test('全屏 / 窗口全屏：交给全屏层自己的 Focus 处理', () {
    expect(take(fullscreen: true), isFalse);
    expect(take(windowFullscreen: true), isFalse);
  });

  test('焦点已在播放器子树：走 Focus.onKeyEvent，不重复处理', () {
    expect(take(focusInPlayer: true), isFalse);
  });

  test('还没开播 / 页面被盖住 / 在输入框打字：都不抢键', () {
    expect(take(opened: false), isFalse);
    expect(take(foreground: false), isFalse);
    expect(take(typing: true), isFalse);
  });
}
