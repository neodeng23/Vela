import 'package:flutter_test/flutter_test.dart';
import 'package:vela_desktop/api.dart';

void main() {
  test('isUpstreamUnavailableError 只认 503 + code=115_unavailable', () {
    expect(
      isUpstreamUnavailableError(
        ApiException(503, '115 服务暂时异常，请稍后重试', code: '115_unavailable'),
      ),
      isTrue,
    );
    // 同一个 503 状态码但没带 code（比如 "115 is not configured"）不算。
    expect(isUpstreamUnavailableError(ApiException(503, 'x')), isFalse);
    expect(
      isUpstreamUnavailableError(
        ApiException(502, 'x', code: '115_unavailable'),
      ),
      isFalse,
    );
    expect(isUpstreamUnavailableError(Exception('boom')), isFalse);
  });
}
