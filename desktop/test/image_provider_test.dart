import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';
import 'package:vela_desktop/app_paths.dart';
import 'package:vela_desktop/config.dart';
import 'package:vela_desktop/widgets.dart';

const String _pngBase64 =
    'iVBORw0KGgoAAAANSUhEUgAAAAQAAAAECAYAAACp8Z5+AAAAAXNSR0IArs4c6QAAAARnQU1BAACxjwv8YQUAAAAJcEhZcwAADsMAAA7DAcdvqGQAAAASSURBVBhXY5BbEPUfGTOQLgAAXnghcR8OtvwAAAAASUVORK5CYII=';

// 自签证书 CN=127.0.0.1（SAN 含 IP 127.0.0.1），仅测试本地随机端口自签 HTTPS 服务使用。
const String _certPem = '''
-----BEGIN CERTIFICATE-----
MIIDGjCCAgKgAwIBAgIUZWlzqMswMmQY7IL3IeYU5Nuc9vcwDQYJKoZIhvcNAQEL
BQAwFDESMBAGA1UEAwwJMTI3LjAuMC4xMB4XDTI2MTIyOTA3NTQ1N1oXDTI2MTIz
MDA3NTQ1N1owFDESMBAGA1UEAwwJMTI3LjAuMC4xMIIBIjANBgkqhkiG9w0BAQEF
AAOCAQ8AMIIBCgKCAQEAqj6K/XHK7Rr2Xt3Ap2ST78STK9vF59zbLqLyO6MqB2rS
sxvw6I+vnOqbVTBQ/F3lyBIWhq2ttg/EYx23unTOQgOPHXtgCFaDGQaeVzLAL3K8
ACoTkaQW/mMYjeVQGFp25tZ+YcaYNFsdjX63/85XMdSUX99DQlfjZtEZUMv4Havd
jYj2OWAiHTSZw5pBHL//puePaokp9rb5piEq58x4B3/0zVtPRQ82fv0HM5F3Ygx8
HoBv9WqSH27YJAxj1S+dKHhxP3xbCUIBU8DsLL7N5FwbhJSghTYOmt7yMO04aT/h
CPLLL9B/tAf8HKcbI72QFmZYBGrBn/T7c2bnpGNVDQIDAQABo2QwYjAdBgNVHQ4E
FgQUx61eC5CZZ7NI6qR/0116FAXJFU4wHwYDVR0jBBgwFoAUx61eC5CZZ7NI6qR/
0116FAXJFU4wDwYDVR0TAQH/BAUwAwEB/zAPBgNVHREECDAGhwR/AAABMA0GCSqG
SIb3DQEBCwUAA4IBAQAX0Mbs/XHLlMKaZlCHIT+C91o5+3+ML8320aCsasob3Z74
W5tqbLUWs+kzITLmiPCcZAOr62RBkNoKB0LpDTcYQNyihEFKqbyck9D/xMUjnPSP
uByXzioJEKBTeeCUTgOjSrZQiEm3y/SGXMedh6D24LeaupnKVAaE0kz+nuWQ6JA8
5wC/nI8axlZN79b7Uqb5OGpQX7mqL7r4ZwrD1ap+7TyAbQj1lDykf8D1yY2H66VY
BPShQYKbpKFHkQXfRAwMWhDFA5nuDRcXSnNE87yotl/Uyl0MRgtLq5sNtpWun48/
MFdHauy0mfNuNQHMuRQNVzMPgnY8tIAc+ni8GlNm
-----END CERTIFICATE-----
''';

const String _keyPem = '''
-----BEGIN PRIVATE KEY-----
MIIEvgIBADANBgkqhkiG9w0BAQEFAASCBKgwggSkAgEAAoIBAQCqPor9ccrtGvZe
3cCnZJPvxJMr28Xn3NsuovI7oyoHatKzG/Doj6+c6ptVMFD8XeXIEhaGra22D8Rj
Hbe6dM5CA48de2AIVoMZBp5XMsAvcrwAKhORpBb+YxiN5VAYWnbm1n5hxpg0Wx2N
frf/zlcx1JRf30NCV+Nm0RlQy/gdq92NiPY5YCIdNJnDmkEcv/+m549qiSn2tvmm
ISrnzHgHf/TNW09FDzZ+/QczkXdiDHwegG/1apIfbtgkDGPVL50oeHE/fFsJQgFT
wOwsvs3kXBuElKCFNg6a3vIw7ThpP+EI8ssv0H+0B/wcpxsjvZAWZlgEasGf9Ptz
ZuekY1UNAgMBAAECggEAP8CYD/zy/wOfyzrDkGvrslgsvLnaTM+6DKbci1S4wnpQ
WN5Xwt875kk8zhP/3+HR0LBlWx3i9VDGPE++o8ZmDvaCO4oeFkE/arm9xe2tZpdS
q8UV+u415iF56nk7G0OVTzB3t2nFSaXtVTVk9hhxMqnmvlg/ObLr527aShV33rQH
MWD9EiTXpX+bdlB3Z5k/FFppC3l8klIiPS+1rArxJ6IIUW2OvgRUAwhTdWF0df3M
/Mm5+3ZoDAVRHXkJEC3GBP0GiZZuUQhgiJpQeA2lrZxrG+mErX5EZUPG65DgxKDp
CptjfiiyDg7Rux1Uku9O+PUsZDq9ZdaH8cL/sK8mCQKBgQDSNHdakSHOrtISL8D3
kWw3jgINilGk7WUOKgsL8Yh5SL1Nn9sJaPRYKApXGznhT7pBm6zgPVmpa5NCWjvp
m2OdU6Ua+Qc4vxgksWjKnfFldZdBrXB3t+9OwP5ZDCUEGatd9jk15B5BcahhuDcx
OvFx0Qiqc20KjAhNzOJHz6BvpwKBgQDPVWUoDEdR15RxXDBufZKB1mn9EXzi0GE0
vS1PjXfomrgOOMSYRRfdMupb1fL4MTcjo9KtWg6T2gAfszgS0e+mmIXcGY1QcUXd
CorF+A0KWhfwA3IthutPw22FOiWkg00FTM0BPczRxJtldzO6wg62Gm4VHJbOSprm
mehPQ71MKwKBgQDGmbl2gQ6+9t8VPbcEcIodBvebkWbH+17x/fkH5MD7TiVE1Nae
0mGhdNsoJ1oNLUWdvRadmnk/H5s3Iofek+iO+TtR+5y+GZYW/OM0I/uxz2MEM3jC
M69O6fqlaVsDv7jwArVU3F1Vmavr/59tzPHXhha47GtGfr1NvFjCXkGHmwKBgQCv
1i+VOFygF2IohdP5UPwYq1x2KQeuYKWgEbTE3CjOl7DzNsfcj/R+P7ksq5WFUk/+
JOj+5fqo/+DNAbTTmUJTGtWj5fPIPljO7yrkXMvKdMAKaRHDdMJKgmZ27+qOzGBc
11ah7+SuHrzf36l6gSvy2xVzSCzJxdH7Mpon5z46wwKBgFlZPNx2CA2jfkN01JMa
1IgFyXL+xN14QKbhk6uSdqG/Vri5Qyx436JLZaMTKkbxfkEfiJJAj3hwxOf1ohIb
6jW3FOkZr46QHTNiTGX1gc1REKtP/otgCX+msZZvql7t6d4tkjnDcDR+aYI5t93t
uLxHeDo77In+gSTvfVTL3ZqT
-----END PRIVATE KEY-----
''';

final Uint8List _pngBytes = base64Decode(_pngBase64);

Future<void> _handleRequest(HttpRequest req, List<String> imageRequests) async {
  final path = req.uri.path;
  try {
    if (path == '/api/libraries') {
      req.response.headers.contentType = ContentType.json;
      req.response.write('{"items":[]}');
      return;
    }
    if (path.startsWith('/image/')) {
      imageRequests.add(req.uri.toString());
    }
    if (path == '/image/404') {
      req.response.statusCode = HttpStatus.notFound;
      req.response.write('not found');
    } else if (path.startsWith('/image/')) {
      req.response.headers.contentType = ContentType('image', 'png');
      req.response.add(_pngBytes);
    } else {
      req.response.statusCode = HttpStatus.notFound;
    }
  } finally {
    await req.response.close();
  }
}

void _serve(HttpServer server, List<String> imageRequests) {
  unawaited(() async {
    try {
      await for (final req in server) {
        unawaited(_handleRequest(req, imageRequests));
      }
    } catch (_) {
      // server closed in tearDown
    }
  }());
}

Future<void> _pumpUntilFound(
  WidgetTester tester,
  Finder finder, {
  Duration timeout = const Duration(seconds: 15),
}) async {
  final deadline = DateTime.now().add(timeout);
  await tester.pump();
  while (finder.evaluate().isEmpty) {
    if (DateTime.now().isAfter(deadline)) break;
    await Future<void>.delayed(const Duration(milliseconds: 50));
    await tester.pump(const Duration(milliseconds: 50));
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late HttpOverrides? previousOverrides;
  setUp(() {
    // flutter_test 默认把 HttpOverrides.global 设为全返回 400 的 mock；
    // 这里临时置 null 让 ApiClient 的 HttpClient 走真实本地 socket，tearDown 原样恢复。
    previousOverrides = HttpOverrides.current;
    HttpOverrides.global = null;
  });
  tearDown(() {
    HttpOverrides.global = previousOverrides;
  });

  testWidgets('HTTP 图片经 ApiClient 共享 HttpClient 成功加载', (tester) async {
    const errorKey = ValueKey<String>('image_error');
    await tester.runAsync(() async {
      await () async {
        final imageRequests = <String>[];
        final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
        addTearDown(() => unawaited(server.close(force: true)));
        _serve(server, imageRequests);
        final base = 'http://127.0.0.1:${server.port}';
        final api = ApiClient(base);
        addTearDown(api.close);
        final imageUrl = '$base/image/1?w=300';

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: Center(
                child: SizedBox(
                  width: 100,
                  height: 100,
                  child: Image(
                    image: VelaImageProvider(
                      imageUrl,
                      client: api.imageHttpClient,
                    ),
                    fit: BoxFit.cover,
                    errorBuilder: (_, _, _) =>
                        const Icon(Icons.broken_image, key: errorKey),
                  ),
                ),
              ),
            ),
          ),
        );
        final context = tester.element(find.byType(Scaffold));
        Object? precacheError;
        await precacheImage(
          VelaImageProvider(imageUrl, client: api.imageHttpClient),
          context,
          onError: (e, _) => precacheError = e,
        );
        await _pumpUntilFound(tester, find.byType(RawImage));

        expect(tester.takeException(), isNull);
        expect(precacheError, isNull);
        expect(find.byKey(errorKey), findsNothing);
        expect(find.byType(RawImage), findsOneWidget);
        expect(
          imageRequests.where((u) => u.startsWith('/image/1')).toList(),
          isNotEmpty,
        );
        // ignore: avoid_print
        print(
          'P0-1 METRICS httpImageRequests=${imageRequests.length} $imageRequests',
        );
      }().timeout(const Duration(seconds: 30));
    });
  }, timeout: const Timeout(Duration(seconds: 45)));

  testWidgets('自签 HTTPS 图片经共享 TOFU HttpClient 成功到达服务端', (tester) async {
    // 保护真实 tls_pins.json（随机端口不会与旧 pin 冲突，仍做字节级备份恢复）。
    final pinFile = File(tlsPinsPath());
    final hadPinFile = pinFile.existsSync();
    final pinBackup = hadPinFile ? pinFile.readAsBytesSync() : null;
    addTearDown(() {
      TlsPinStore.instance.clear();
      if (hadPinFile) {
        pinFile.parent.createSync(recursive: true);
        pinFile.writeAsBytesSync(pinBackup!, flush: true);
      }
    });

    await tester.runAsync(() async {
      await () async {
        final serverCtx = SecurityContext()
          ..useCertificateChainBytes(utf8.encode(_certPem))
          ..usePrivateKeyBytes(utf8.encode(_keyPem));
        final server = await HttpServer.bindSecure(
          InternetAddress.loopbackIPv4,
          0,
          serverCtx,
        );
        addTearDown(() => unawaited(server.close(force: true)));
        final imageRequests = <String>[];
        _serve(server, imageRequests);
        final base = 'https://127.0.0.1:${server.port}';
        final api = ApiClient(base);
        addTearDown(api.close);

        // 先确认共享 client 对自签 HTTPS 的 TOFU 信任本身可用。
        expect(await api.ping(), isTrue);

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: Center(
                child: SizedBox(
                  width: 200,
                  height: 200,
                  child: VelaImage(api: api, url: '/image/1', width: 200),
                ),
              ),
            ),
          ),
        );
        final context = tester.element(find.byType(Scaffold));
        // VelaImage 走 /image/1；precacheImage 用不同 URL /image/2 独立验证 provider 直连。
        Object? precacheError;
        await precacheImage(
          VelaImageProvider(
            api.imageUrl(2, width: 200),
            client: api.imageHttpClient,
          ),
          context,
          onError: (e, _) => precacheError = e,
        );
        await _pumpUntilFound(tester, find.byType(RawImage));

        expect(tester.takeException(), isNull);
        expect(precacheError, isNull);
        expect(find.byIcon(Icons.movie_outlined), findsNothing);
        expect(find.byType(RawImage), findsOneWidget);
        expect(imageRequests, isNotEmpty);

        // 确认 TOFU pin 确实落到了 127.0.0.1:<随机端口> 上。
        final pins = jsonDecode(pinFile.readAsStringSync()) as Map;
        expect(pins.containsKey('127.0.0.1:${server.port}'), isTrue);

        // ignore: avoid_print
        print(
          'P0-1 METRICS selfSignedHttpsImageRequests=${imageRequests.length} $imageRequests',
        );
      }().timeout(const Duration(seconds: 30));
    });
  }, timeout: const Timeout(Duration(seconds: 45)));

  testWidgets('非 200 响应报错进入 errorBuilder 且无未捕获异常', (tester) async {
    await tester.runAsync(() async {
      await () async {
        final imageRequests = <String>[];
        final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
        addTearDown(() => unawaited(server.close(force: true)));
        _serve(server, imageRequests);
        final api = ApiClient('http://127.0.0.1:${server.port}');
        addTearDown(api.close);

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: Center(
                child: SizedBox(
                  width: 200,
                  height: 200,
                  child: VelaImage(api: api, url: '/image/404', width: 200),
                ),
              ),
            ),
          ),
        );
        await _pumpUntilFound(tester, find.byIcon(Icons.movie_outlined));

        expect(
          imageRequests.where((u) => u.startsWith('/image/404')),
          isNotEmpty,
        );
        expect(find.byIcon(Icons.movie_outlined), findsOneWidget);
        expect(tester.takeException(), isNull);
      }().timeout(const Duration(seconds: 30));
    });
    await tester.pump();
    expect(tester.takeException(), isNull);
  }, timeout: const Timeout(Duration(seconds: 45)));
}
