/// Hidden Vault 18+ item from `GET /api/v1/vault/adult/catalog`.
class VaultItem {
  const VaultItem({
    required this.id,
    this.mediaType = '',
    this.category = '',
    this.title = '',
    this.sizeBytes = 0,
    this.seeders = 0,
    this.magnetUri = '',
    this.tracker = '',
    this.provider = '',
    this.posterUrl = '',
    this.playUrl = '',
    this.embedUrl = '',
    this.durationSeconds = 0,
  });

  final String id;
  final String mediaType;
  final String category;
  final String title;
  final int sizeBytes;
  final int seeders;
  final String magnetUri;
  final String tracker;
  final String provider;
  final String posterUrl;
  final String playUrl;
  final String embedUrl;
  final int durationSeconds;

  bool get hasDirectPlay =>
      playUrl.startsWith('http://') || playUrl.startsWith('https://');

  bool get hasMagnet => magnetUri.startsWith('magnet:?');

  bool get playable => hasDirectPlay || hasMagnet;

  bool get hasHttpsPoster =>
      posterUrl.startsWith('https://') || posterUrl.startsWith('http://');

  factory VaultItem.fromJson(Map<String, dynamic> json) {
    return VaultItem(
      id: (json['id'] ?? '').toString(),
      mediaType: (json['media_type'] ?? '').toString(),
      category: (json['category'] ?? '').toString(),
      title: (json['title'] ?? '').toString(),
      sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
      seeders: (json['seeders'] as num?)?.toInt() ?? 0,
      magnetUri: (json['magnet_uri'] ?? '').toString(),
      tracker: (json['tracker'] ?? '').toString(),
      provider: (json['provider'] ?? '').toString(),
      posterUrl: (json['poster_url'] ?? '').toString(),
      playUrl: (json['play_url'] ?? '').toString(),
      embedUrl: (json['embed_url'] ?? '').toString(),
      durationSeconds: (json['duration_seconds'] as num?)?.toInt() ?? 0,
    );
  }

  /// Inverse of [VaultItem.fromJson] for the encrypted Vault cache.
  Map<String, dynamic> toJson() {
    return <String, dynamic>{
      'id': id,
      'media_type': mediaType,
      'category': category,
      'title': title,
      'size_bytes': sizeBytes,
      'seeders': seeders,
      'magnet_uri': magnetUri,
      'tracker': tracker,
      'provider': provider,
      'poster_url': posterUrl,
      'play_url': playUrl,
      'embed_url': embedUrl,
      'duration_seconds': durationSeconds,
    };
  }
}
