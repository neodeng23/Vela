import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/models.dart';
import 'package:vela_desktop/pages/player/media_info.dart';
import 'package:vela_desktop/theme.dart';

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

Map<String, dynamic> _sampleTrack({
  required int id,
  required String type,
  required String codec,
}) => {
  'id': id,
  'type': type,
  'codec': codec,
  'codec-desc': '$codec desc',
  'lang': 'chi',
  'selected': true,
};

void main() {
  test('buildMediaInfoText 汇总文件 / 轨道 / 全部属性', () {
    final text = buildMediaInfoText(
      file: MediaFileRef(
        id: 1,
        fileKind: 'video',
        relativePath: '欧美电影/某片.mkv',
        fileName: '某片.mkv',
        sizeBytes: 1073741824,
        valid: 1,
      ),
      duration: const Duration(seconds: 3661),
      tracks: [
        _sampleTrack(id: 1, type: 'video', codec: 'hevc'),
        _sampleTrack(id: 2, type: 'audio', codec: 'ac3'),
        _sampleTrack(id: 3, type: 'sub', codec: 'hdmv_pgs_subtitle'),
      ],
      videoParams: const {'w': 1920, 'h': 1040, 'aspect': 1.85},
      audioParams: const {'samplerate': 48000, 'channel-count': 6},
      props: const {
        'file-format': 'matroska,webm',
        'hwdec-current': 'd3d11va',
        'mpv-version': 'mpv 0.36.0',
      },
      rawProps: const {
        'width': '1920',
        'height': '1040',
        'pixelformat': 'yuv420p10le',
      },
    );
    expect(text, contains('文件名：某片.mkv'));
    expect(text, contains('路径：欧美电影/某片.mkv'));
    expect(text, contains('大小：1.00 GB（1,073,741,824 字节）'));
    expect(text, contains('时长：1:01:01'));
    expect(text, contains('容器格式：matroska,webm'));
    expect(text, contains('硬件解码：d3d11va'));
    expect(text, contains('【视频轨】共 1 条'));
    expect(text, contains('【音频轨】共 1 条'));
    expect(text, contains('【字幕轨】共 1 条'));
    expect(text, contains('aspect：1.85'));
    expect(text, contains('samplerate：48000'));
    expect(text, contains('【mpv 全部属性（3 项）】'));
    expect(text, contains('pixelformat = yuv420p10le'));
  });

  test('buildMediaInfoText 空数据也给出提示而不是崩', () {
    final text = buildMediaInfoText(
      file: null,
      duration: Duration.zero,
      tracks: const [],
      videoParams: const {},
      audioParams: const {},
      props: const {},
      rawProps: const {},
    );
    expect(text, contains('【文件】'));
    expect(text, contains('【视频轨】无'));
    expect(text, contains('没有拿到播放器属性'));
  });

  testWidgets('MediaInfoDialog：显示报告，点「复制全部」写入剪贴板', (tester) async {
    final clip = _MockClipboard();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(
          SystemChannels.platform,
          clip.handleMethodCall,
        );
    addTearDown(() {
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(SystemChannels.platform, null);
    });
    final report = MediaInfoReport(title: '属性 — 某片.mkv', text: '行一\n行二');
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: Scaffold(
          body: Builder(
            builder: (ctx) => ElevatedButton(
              onPressed: () => showDialog<void>(
                context: ctx,
                builder: (_) => MediaInfoDialog(report: report),
              ),
              child: const Text('开着属性'),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('开着属性'));
    await tester.pumpAndSettle();
    expect(find.text('属性 — 某片.mkv'), findsOneWidget);
    expect(find.textContaining('行一'), findsOneWidget);
    await tester.tap(find.text('复制全部'));
    await tester.pump();
    expect((clip.clipboardData as Map)['text'], '行一\n行二');
  });
}
