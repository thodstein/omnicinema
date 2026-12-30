import 'package:flutter_test/flutter_test.dart';
import 'package:omnicinema/api/hub_models.dart';

void main() {
  test('StreamOption.fromJson parses playback headers', () {
    final option = StreamOption.fromJson({
      'source_id': 'alloha:1',
      'provider_name': 'alloha_adapter',
      'source_type': 'hls',
      'title': 'Матрица',
      'quality': '1080p',
      'play_url': 'https://cdn.example/master.m3u8',
      'headers': {
        'Origin': 'https://miyagi-as.standoffyc.com',
        'User-Agent': 'Mozilla/5.0',
        'Ignore': '',
        'Bad': null,
      },
      'fallback_urls': [
        'https://mirror.example/master.m3u8',
        ' https://mirror2.example/master.m3u8 ',
        '',
        null,
        'https://mirror.example/master.m3u8',
      ],
      'health_score': 12.5,
    });
    expect(option.headers, {
      'Origin': 'https://miyagi-as.standoffyc.com',
      'User-Agent': 'Mozilla/5.0',
    });
    expect(option.fallbackUrls, [
      'https://mirror.example/master.m3u8',
      'https://mirror2.example/master.m3u8',
    ]);
    expect(option.isDirectHttp, isTrue);
  });

  test('StreamOption.fromJson tolerates missing or invalid headers', () {
    final option = StreamOption.fromJson({
      'source_id': 'kodik:1',
      'source_type': 'hls',
      'title': 'Фильм',
      'quality': '720p',
      'play_url': 'https://cdn.example/x.m3u8',
      'headers': 'not-a-map',
    });
    expect(option.headers, isEmpty);
    expect(option.fallbackUrls, isEmpty);
  });
}
