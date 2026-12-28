import 'package:http/http.dart' as http;

import 'voice_track_contract.dart';
import 'voice_track_resolver_io.dart'
    if (dart.library.js_interop) 'voice_track_resolver_web.dart'
    as impl;

export 'voice_track_contract.dart';

/// Chooses the platform-specific resolver (headers on native, blob URL on web).
VoiceTrackResolver createDefaultVoiceTrackResolver({
  required http.Client client,
}) => impl.createDefaultVoiceTrackResolver(client: client);
