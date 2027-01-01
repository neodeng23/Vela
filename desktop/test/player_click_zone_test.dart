import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/pages/player_page.dart';

void main() {
  test('单击画面：进度条上方主体区切换暂停，底部控件区（含上方一小条）不切换', () {
    const height = 600.0;
    // 画面主体 → 切换播放/暂停
    expect(isPlayerToggleZone(0, height), isTrue);
    expect(isPlayerToggleZone(100, height), isTrue);
    expect(
      isPlayerToggleZone(height - kPlayerControlsDeadZone - 0.5, height),
      isTrue,
    );
    // 控件区边界及以下（进度条 + 上方一点点 + 下方按钮行）→ 不切换
    expect(
      isPlayerToggleZone(height - kPlayerControlsDeadZone, height),
      isFalse,
    );
    expect(isPlayerToggleZone(height - 60, height), isFalse);
    expect(isPlayerToggleZone(height - 1, height), isFalse);
  });

  test('分轨兼容触发：体检 bad 自动走，手动选择优先', () {
    expect(shouldUseSplitAudio('bad'), isTrue);
    expect(shouldUseSplitAudio('ok'), isFalse);
    expect(shouldUseSplitAudio(''), isFalse);
    // 手动切回普通 → 即便体检是 bad 也不分轨
    expect(shouldUseSplitAudio('bad', override: false), isFalse);
    // 手动强制分轨 → 没体检过也可以
    expect(shouldUseSplitAudio('', override: true), isTrue);
    expect(shouldUseSplitAudio('ok', override: true), isTrue);
  });
}
