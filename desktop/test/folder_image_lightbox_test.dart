import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/models.dart';
import 'package:vela_desktop/pages/folder_image_lightbox.dart';
import 'package:vela_desktop/theme.dart';

FolderFile _image(int id, String name) => FolderFile(
  fileId: id,
  workId: 0,
  fileName: name,
  title: name,
  kind: 'image',
  relativePath: '相册/$name',
  poster: '/api/files/$id/image',
  coverShape: 'landscape',
  sizeBytes: 123,
  width: 320,
  height: 180,
);

void main() {
  test('FolderFile parses image fields', () {
    final f = FolderFile.fromJson({
      'file_id': 5,
      'work_id': 0,
      'file_name': 'a.png',
      'title': 'a.png',
      'kind': 'image',
      'relative_path': '相册/a.png',
      'poster': '/api/files/5/image',
      'width': 320,
      'height': 180,
      'size_bytes': 123,
    });
    expect(f.isImage, isTrue);
    expect(f.width, 320);
    expect(f.height, 180);
    expect(f.sizeBytes, 123);
    expect(f.coverShape, 'landscape');
  });

  testWidgets('图片灯箱：方向键切同目录图片，右侧有移动/重命名/删除', (tester) async {
    tester.view.physicalSize = const Size(1280, 800);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);
    final api = ApiClient('http://127.0.0.1:1');
    addTearDown(api.close);
    var changed = 0;
    await tester.pumpWidget(
      MaterialApp(
        theme: buildVelaTheme(),
        home: FolderImageLightbox(
          api: api,
          libraryId: 1,
          files: [_image(11, 'a.png'), _image(12, 'b.png')],
          initialFileId: 11,
          onChanged: () => changed++,
        ),
      ),
    );
    await tester.pump();
    expect(find.text('a.png'), findsWidgets);
    expect(find.text('1 / 2'), findsOneWidget);
    expect(find.text('移动'), findsOneWidget);
    expect(find.text('重命名'), findsOneWidget);
    expect(find.text('删除'), findsOneWidget);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pump();
    expect(find.text('b.png'), findsWidgets);
    expect(find.text('2 / 2'), findsOneWidget);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowRight);
    await tester.pump();
    expect(find.text('2 / 2'), findsOneWidget);

    await tester.sendKeyEvent(LogicalKeyboardKey.arrowLeft);
    await tester.pump();
    expect(find.text('a.png'), findsWidgets);
    expect(find.text('1 / 2'), findsOneWidget);
    expect(changed, 0);
  });
}
