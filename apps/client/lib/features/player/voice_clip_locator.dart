import 'voice_clip_locator_contract.dart';
import 'voice_clip_locator_io.dart'
    if (dart.library.js_interop) 'voice_clip_locator_web.dart'
    as impl;

export 'voice_clip_locator_contract.dart';

/// Chooses the platform-specific locator (file path on native, blob URL on web).
VoiceClipLocator createDefaultVoiceClipLocator() =>
    impl.createDefaultVoiceClipLocator();
