/// A single Android TV home-screen launcher channel entry.
///
/// Published through the `com.thodstein.omnicinema/tv` method channel; the
/// native side turns it into an `android.media.tv` channel row with an app link
/// that opens [deepLink] (`omnicinema://...`) inside OmniCinema.
class TvChannelEntry {
  const TvChannelEntry({
    required this.id,
    required this.name,
    required this.number,
    required this.deepLink,
    this.description = '',
    this.iconUrl = '',
    this.color,
    this.group = '',
  });

  /// Stable channel identifier (stored in `internal_provider_id`).
  final String id;

  /// Channel name shown on the TV home screen.
  final String name;

  /// Channel number shown next to the name.
  final int number;

  /// Deep link opened when the channel's app link is selected, e.g.
  /// `omnicinema://channel/trending`.
  final String deepLink;

  /// Optional channel description.
  final String description;

  /// Optional poster / icon URL for the app link template.
  final String iconUrl;

  /// Optional ARGB accent color for the app link card (e.g. `0xFF7C5CFF`).
  final int? color;

  /// Optional grouping hint for callers (the TV provider has no group column).
  final String group;

  /// Whether the entry has the fields Android TV requires to publish a channel.
  bool get isValid =>
      id.trim().isNotEmpty &&
      name.trim().isNotEmpty &&
      deepLink.trim().isNotEmpty;

  /// Wire representation sent to the native TV bridge.
  Map<String, Object?> toMap() => <String, Object?>{
    'id': id,
    'name': name,
    'number': number,
    'description': description,
    'iconUrl': iconUrl,
    'deepLink': deepLink,
    'color': color,
    'group': group,
  };

  @override
  String toString() => 'TvChannelEntry(id: $id, name: $name, number: $number)';
}
