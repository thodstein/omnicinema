import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/core/embedded_hub.dart';

void main() {
  test('embedded Hub replaces only empty or loopback connections', () {
    expect(isLoopbackHubUrl('http://127.0.0.1:12345'), isTrue);
    expect(isLoopbackHubUrl('http://localhost:8080'), isTrue);
    expect(isLoopbackHubUrl('http://[::1]:8080'), isTrue);
    expect(isLoopbackHubUrl('http://192.168.1.10:8080'), isFalse);
    expect(isLoopbackHubUrl('https://hub.example.org'), isFalse);
    expect(isLoopbackHubUrl(''), isFalse);

    expect(
      shouldAutoStartEmbeddedHub(
        hasConnection: false,
        baseUrl: 'https://hub.example.org',
      ),
      isTrue,
    );
    expect(
      shouldAutoStartEmbeddedHub(
        hasConnection: true,
        baseUrl: 'http://127.0.0.1:18093',
      ),
      isTrue,
    );
    expect(
      shouldAutoStartEmbeddedHub(
        hasConnection: true,
        baseUrl: 'https://hub.example.org',
      ),
      isFalse,
    );
  });

  test('embedded provider environment is type-safe and launcher exists', () {
    final env = embeddedProviderEnvironment();
    expect(env, isA<Map<String, String>>());
    for (final entry in env.entries) {
      expect(
        entry.value.trim(),
        isNotEmpty,
        reason: 'Пустое значение переменной окружения ${entry.key}',
      );
    }
    expect(createEmbeddedHubLauncher(), isNotNull);
  });
}
