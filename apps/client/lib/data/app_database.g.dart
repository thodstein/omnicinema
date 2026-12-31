// GENERATED CODE - DO NOT MODIFY BY HAND

part of 'app_database.dart';

// ignore_for_file: type=lint
class $WatchProgressTable extends WatchProgress
    with TableInfo<$WatchProgressTable, WatchProgressData> {
  @override
  final GeneratedDatabase attachedDatabase;
  final String? _alias;
  $WatchProgressTable(this.attachedDatabase, [this._alias]);
  static const VerificationMeta _keyMeta = const VerificationMeta('key');
  @override
  late final GeneratedColumn<String> key = GeneratedColumn<String>(
    'key',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _profileTypeMeta = const VerificationMeta(
    'profileType',
  );
  @override
  late final GeneratedColumn<String> profileType = GeneratedColumn<String>(
    'profile_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _mediaIdMeta = const VerificationMeta(
    'mediaId',
  );
  @override
  late final GeneratedColumn<String> mediaId = GeneratedColumn<String>(
    'media_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _episodeKeyMeta = const VerificationMeta(
    'episodeKey',
  );
  @override
  late final GeneratedColumn<String> episodeKey = GeneratedColumn<String>(
    'episode_key',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _titleMeta = const VerificationMeta('title');
  @override
  late final GeneratedColumn<String> title = GeneratedColumn<String>(
    'title',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _mediaTypeMeta = const VerificationMeta(
    'mediaType',
  );
  @override
  late final GeneratedColumn<String> mediaType = GeneratedColumn<String>(
    'media_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _posterUrlMeta = const VerificationMeta(
    'posterUrl',
  );
  @override
  late final GeneratedColumn<String> posterUrl = GeneratedColumn<String>(
    'poster_url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _categoryMeta = const VerificationMeta(
    'category',
  );
  @override
  late final GeneratedColumn<String> category = GeneratedColumn<String>(
    'category',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _imdbIdMeta = const VerificationMeta('imdbId');
  @override
  late final GeneratedColumn<String> imdbId = GeneratedColumn<String>(
    'imdb_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _sourceIdMeta = const VerificationMeta(
    'sourceId',
  );
  @override
  late final GeneratedColumn<String> sourceId = GeneratedColumn<String>(
    'source_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _audioTrackMeta = const VerificationMeta(
    'audioTrack',
  );
  @override
  late final GeneratedColumn<String> audioTrack = GeneratedColumn<String>(
    'audio_track',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _subtitleTrackMeta = const VerificationMeta(
    'subtitleTrack',
  );
  @override
  late final GeneratedColumn<String> subtitleTrack = GeneratedColumn<String>(
    'subtitle_track',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _positionMsMeta = const VerificationMeta(
    'positionMs',
  );
  @override
  late final GeneratedColumn<int> positionMs = GeneratedColumn<int>(
    'position_ms',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(0),
  );
  static const VerificationMeta _durationMsMeta = const VerificationMeta(
    'durationMs',
  );
  @override
  late final GeneratedColumn<int> durationMs = GeneratedColumn<int>(
    'duration_ms',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(0),
  );
  static const VerificationMeta _updatedAtMeta = const VerificationMeta(
    'updatedAt',
  );
  @override
  late final GeneratedColumn<int> updatedAt = GeneratedColumn<int>(
    'updated_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  @override
  List<GeneratedColumn> get $columns => [
    key,
    profileType,
    mediaId,
    episodeKey,
    title,
    mediaType,
    posterUrl,
    category,
    imdbId,
    sourceId,
    audioTrack,
    subtitleTrack,
    positionMs,
    durationMs,
    updatedAt,
  ];
  @override
  String get aliasedName => _alias ?? actualTableName;
  @override
  String get actualTableName => $name;
  static const String $name = 'watch_progress';
  @override
  VerificationContext validateIntegrity(
    Insertable<WatchProgressData> instance, {
    bool isInserting = false,
  }) {
    final context = VerificationContext();
    final data = instance.toColumns(true);
    if (data.containsKey('key')) {
      context.handle(
        _keyMeta,
        key.isAcceptableOrUnknown(data['key']!, _keyMeta),
      );
    } else if (isInserting) {
      context.missing(_keyMeta);
    }
    if (data.containsKey('profile_type')) {
      context.handle(
        _profileTypeMeta,
        profileType.isAcceptableOrUnknown(
          data['profile_type']!,
          _profileTypeMeta,
        ),
      );
    } else if (isInserting) {
      context.missing(_profileTypeMeta);
    }
    if (data.containsKey('media_id')) {
      context.handle(
        _mediaIdMeta,
        mediaId.isAcceptableOrUnknown(data['media_id']!, _mediaIdMeta),
      );
    } else if (isInserting) {
      context.missing(_mediaIdMeta);
    }
    if (data.containsKey('episode_key')) {
      context.handle(
        _episodeKeyMeta,
        episodeKey.isAcceptableOrUnknown(data['episode_key']!, _episodeKeyMeta),
      );
    }
    if (data.containsKey('title')) {
      context.handle(
        _titleMeta,
        title.isAcceptableOrUnknown(data['title']!, _titleMeta),
      );
    } else if (isInserting) {
      context.missing(_titleMeta);
    }
    if (data.containsKey('media_type')) {
      context.handle(
        _mediaTypeMeta,
        mediaType.isAcceptableOrUnknown(data['media_type']!, _mediaTypeMeta),
      );
    }
    if (data.containsKey('poster_url')) {
      context.handle(
        _posterUrlMeta,
        posterUrl.isAcceptableOrUnknown(data['poster_url']!, _posterUrlMeta),
      );
    }
    if (data.containsKey('category')) {
      context.handle(
        _categoryMeta,
        category.isAcceptableOrUnknown(data['category']!, _categoryMeta),
      );
    }
    if (data.containsKey('imdb_id')) {
      context.handle(
        _imdbIdMeta,
        imdbId.isAcceptableOrUnknown(data['imdb_id']!, _imdbIdMeta),
      );
    }
    if (data.containsKey('source_id')) {
      context.handle(
        _sourceIdMeta,
        sourceId.isAcceptableOrUnknown(data['source_id']!, _sourceIdMeta),
      );
    }
    if (data.containsKey('audio_track')) {
      context.handle(
        _audioTrackMeta,
        audioTrack.isAcceptableOrUnknown(data['audio_track']!, _audioTrackMeta),
      );
    }
    if (data.containsKey('subtitle_track')) {
      context.handle(
        _subtitleTrackMeta,
        subtitleTrack.isAcceptableOrUnknown(
          data['subtitle_track']!,
          _subtitleTrackMeta,
        ),
      );
    }
    if (data.containsKey('position_ms')) {
      context.handle(
        _positionMsMeta,
        positionMs.isAcceptableOrUnknown(data['position_ms']!, _positionMsMeta),
      );
    }
    if (data.containsKey('duration_ms')) {
      context.handle(
        _durationMsMeta,
        durationMs.isAcceptableOrUnknown(data['duration_ms']!, _durationMsMeta),
      );
    }
    if (data.containsKey('updated_at')) {
      context.handle(
        _updatedAtMeta,
        updatedAt.isAcceptableOrUnknown(data['updated_at']!, _updatedAtMeta),
      );
    } else if (isInserting) {
      context.missing(_updatedAtMeta);
    }
    return context;
  }

  @override
  Set<GeneratedColumn> get $primaryKey => {key};
  @override
  WatchProgressData map(Map<String, dynamic> data, {String? tablePrefix}) {
    final effectivePrefix = tablePrefix != null ? '$tablePrefix.' : '';
    return WatchProgressData(
      key: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}key'],
      )!,
      profileType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}profile_type'],
      )!,
      mediaId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}media_id'],
      )!,
      episodeKey: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}episode_key'],
      )!,
      title: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}title'],
      )!,
      mediaType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}media_type'],
      )!,
      posterUrl: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}poster_url'],
      )!,
      category: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}category'],
      )!,
      imdbId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}imdb_id'],
      )!,
      sourceId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}source_id'],
      )!,
      audioTrack: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}audio_track'],
      )!,
      subtitleTrack: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}subtitle_track'],
      )!,
      positionMs: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}position_ms'],
      )!,
      durationMs: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}duration_ms'],
      )!,
      updatedAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}updated_at'],
      )!,
    );
  }

  @override
  $WatchProgressTable createAlias(String alias) {
    return $WatchProgressTable(attachedDatabase, alias);
  }
}

class WatchProgressData extends DataClass
    implements Insertable<WatchProgressData> {
  final String key;
  final String profileType;
  final String mediaId;
  final String episodeKey;
  final String title;
  final String mediaType;
  final String posterUrl;
  final String category;
  final String imdbId;
  final String sourceId;
  final String audioTrack;
  final String subtitleTrack;
  final int positionMs;
  final int durationMs;
  final int updatedAt;
  const WatchProgressData({
    required this.key,
    required this.profileType,
    required this.mediaId,
    required this.episodeKey,
    required this.title,
    required this.mediaType,
    required this.posterUrl,
    required this.category,
    required this.imdbId,
    required this.sourceId,
    required this.audioTrack,
    required this.subtitleTrack,
    required this.positionMs,
    required this.durationMs,
    required this.updatedAt,
  });
  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    map['key'] = Variable<String>(key);
    map['profile_type'] = Variable<String>(profileType);
    map['media_id'] = Variable<String>(mediaId);
    map['episode_key'] = Variable<String>(episodeKey);
    map['title'] = Variable<String>(title);
    map['media_type'] = Variable<String>(mediaType);
    map['poster_url'] = Variable<String>(posterUrl);
    map['category'] = Variable<String>(category);
    map['imdb_id'] = Variable<String>(imdbId);
    map['source_id'] = Variable<String>(sourceId);
    map['audio_track'] = Variable<String>(audioTrack);
    map['subtitle_track'] = Variable<String>(subtitleTrack);
    map['position_ms'] = Variable<int>(positionMs);
    map['duration_ms'] = Variable<int>(durationMs);
    map['updated_at'] = Variable<int>(updatedAt);
    return map;
  }

  WatchProgressCompanion toCompanion(bool nullToAbsent) {
    return WatchProgressCompanion(
      key: Value(key),
      profileType: Value(profileType),
      mediaId: Value(mediaId),
      episodeKey: Value(episodeKey),
      title: Value(title),
      mediaType: Value(mediaType),
      posterUrl: Value(posterUrl),
      category: Value(category),
      imdbId: Value(imdbId),
      sourceId: Value(sourceId),
      audioTrack: Value(audioTrack),
      subtitleTrack: Value(subtitleTrack),
      positionMs: Value(positionMs),
      durationMs: Value(durationMs),
      updatedAt: Value(updatedAt),
    );
  }

  factory WatchProgressData.fromJson(
    Map<String, dynamic> json, {
    ValueSerializer? serializer,
  }) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return WatchProgressData(
      key: serializer.fromJson<String>(json['key']),
      profileType: serializer.fromJson<String>(json['profileType']),
      mediaId: serializer.fromJson<String>(json['mediaId']),
      episodeKey: serializer.fromJson<String>(json['episodeKey']),
      title: serializer.fromJson<String>(json['title']),
      mediaType: serializer.fromJson<String>(json['mediaType']),
      posterUrl: serializer.fromJson<String>(json['posterUrl']),
      category: serializer.fromJson<String>(json['category']),
      imdbId: serializer.fromJson<String>(json['imdbId']),
      sourceId: serializer.fromJson<String>(json['sourceId']),
      audioTrack: serializer.fromJson<String>(json['audioTrack']),
      subtitleTrack: serializer.fromJson<String>(json['subtitleTrack']),
      positionMs: serializer.fromJson<int>(json['positionMs']),
      durationMs: serializer.fromJson<int>(json['durationMs']),
      updatedAt: serializer.fromJson<int>(json['updatedAt']),
    );
  }
  @override
  Map<String, dynamic> toJson({ValueSerializer? serializer}) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return <String, dynamic>{
      'key': serializer.toJson<String>(key),
      'profileType': serializer.toJson<String>(profileType),
      'mediaId': serializer.toJson<String>(mediaId),
      'episodeKey': serializer.toJson<String>(episodeKey),
      'title': serializer.toJson<String>(title),
      'mediaType': serializer.toJson<String>(mediaType),
      'posterUrl': serializer.toJson<String>(posterUrl),
      'category': serializer.toJson<String>(category),
      'imdbId': serializer.toJson<String>(imdbId),
      'sourceId': serializer.toJson<String>(sourceId),
      'audioTrack': serializer.toJson<String>(audioTrack),
      'subtitleTrack': serializer.toJson<String>(subtitleTrack),
      'positionMs': serializer.toJson<int>(positionMs),
      'durationMs': serializer.toJson<int>(durationMs),
      'updatedAt': serializer.toJson<int>(updatedAt),
    };
  }

  WatchProgressData copyWith({
    String? key,
    String? profileType,
    String? mediaId,
    String? episodeKey,
    String? title,
    String? mediaType,
    String? posterUrl,
    String? category,
    String? imdbId,
    String? sourceId,
    String? audioTrack,
    String? subtitleTrack,
    int? positionMs,
    int? durationMs,
    int? updatedAt,
  }) => WatchProgressData(
    key: key ?? this.key,
    profileType: profileType ?? this.profileType,
    mediaId: mediaId ?? this.mediaId,
    episodeKey: episodeKey ?? this.episodeKey,
    title: title ?? this.title,
    mediaType: mediaType ?? this.mediaType,
    posterUrl: posterUrl ?? this.posterUrl,
    category: category ?? this.category,
    imdbId: imdbId ?? this.imdbId,
    sourceId: sourceId ?? this.sourceId,
    audioTrack: audioTrack ?? this.audioTrack,
    subtitleTrack: subtitleTrack ?? this.subtitleTrack,
    positionMs: positionMs ?? this.positionMs,
    durationMs: durationMs ?? this.durationMs,
    updatedAt: updatedAt ?? this.updatedAt,
  );
  WatchProgressData copyWithCompanion(WatchProgressCompanion data) {
    return WatchProgressData(
      key: data.key.present ? data.key.value : this.key,
      profileType: data.profileType.present
          ? data.profileType.value
          : this.profileType,
      mediaId: data.mediaId.present ? data.mediaId.value : this.mediaId,
      episodeKey: data.episodeKey.present
          ? data.episodeKey.value
          : this.episodeKey,
      title: data.title.present ? data.title.value : this.title,
      mediaType: data.mediaType.present ? data.mediaType.value : this.mediaType,
      posterUrl: data.posterUrl.present ? data.posterUrl.value : this.posterUrl,
      category: data.category.present ? data.category.value : this.category,
      imdbId: data.imdbId.present ? data.imdbId.value : this.imdbId,
      sourceId: data.sourceId.present ? data.sourceId.value : this.sourceId,
      audioTrack: data.audioTrack.present
          ? data.audioTrack.value
          : this.audioTrack,
      subtitleTrack: data.subtitleTrack.present
          ? data.subtitleTrack.value
          : this.subtitleTrack,
      positionMs: data.positionMs.present
          ? data.positionMs.value
          : this.positionMs,
      durationMs: data.durationMs.present
          ? data.durationMs.value
          : this.durationMs,
      updatedAt: data.updatedAt.present ? data.updatedAt.value : this.updatedAt,
    );
  }

  @override
  String toString() {
    return (StringBuffer('WatchProgressData(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('mediaId: $mediaId, ')
          ..write('episodeKey: $episodeKey, ')
          ..write('title: $title, ')
          ..write('mediaType: $mediaType, ')
          ..write('posterUrl: $posterUrl, ')
          ..write('category: $category, ')
          ..write('imdbId: $imdbId, ')
          ..write('sourceId: $sourceId, ')
          ..write('audioTrack: $audioTrack, ')
          ..write('subtitleTrack: $subtitleTrack, ')
          ..write('positionMs: $positionMs, ')
          ..write('durationMs: $durationMs, ')
          ..write('updatedAt: $updatedAt')
          ..write(')'))
        .toString();
  }

  @override
  int get hashCode => Object.hash(
    key,
    profileType,
    mediaId,
    episodeKey,
    title,
    mediaType,
    posterUrl,
    category,
    imdbId,
    sourceId,
    audioTrack,
    subtitleTrack,
    positionMs,
    durationMs,
    updatedAt,
  );
  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      (other is WatchProgressData &&
          other.key == this.key &&
          other.profileType == this.profileType &&
          other.mediaId == this.mediaId &&
          other.episodeKey == this.episodeKey &&
          other.title == this.title &&
          other.mediaType == this.mediaType &&
          other.posterUrl == this.posterUrl &&
          other.category == this.category &&
          other.imdbId == this.imdbId &&
          other.sourceId == this.sourceId &&
          other.audioTrack == this.audioTrack &&
          other.subtitleTrack == this.subtitleTrack &&
          other.positionMs == this.positionMs &&
          other.durationMs == this.durationMs &&
          other.updatedAt == this.updatedAt);
}

class WatchProgressCompanion extends UpdateCompanion<WatchProgressData> {
  final Value<String> key;
  final Value<String> profileType;
  final Value<String> mediaId;
  final Value<String> episodeKey;
  final Value<String> title;
  final Value<String> mediaType;
  final Value<String> posterUrl;
  final Value<String> category;
  final Value<String> imdbId;
  final Value<String> sourceId;
  final Value<String> audioTrack;
  final Value<String> subtitleTrack;
  final Value<int> positionMs;
  final Value<int> durationMs;
  final Value<int> updatedAt;
  final Value<int> rowid;
  const WatchProgressCompanion({
    this.key = const Value.absent(),
    this.profileType = const Value.absent(),
    this.mediaId = const Value.absent(),
    this.episodeKey = const Value.absent(),
    this.title = const Value.absent(),
    this.mediaType = const Value.absent(),
    this.posterUrl = const Value.absent(),
    this.category = const Value.absent(),
    this.imdbId = const Value.absent(),
    this.sourceId = const Value.absent(),
    this.audioTrack = const Value.absent(),
    this.subtitleTrack = const Value.absent(),
    this.positionMs = const Value.absent(),
    this.durationMs = const Value.absent(),
    this.updatedAt = const Value.absent(),
    this.rowid = const Value.absent(),
  });
  WatchProgressCompanion.insert({
    required String key,
    required String profileType,
    required String mediaId,
    this.episodeKey = const Value.absent(),
    required String title,
    this.mediaType = const Value.absent(),
    this.posterUrl = const Value.absent(),
    this.category = const Value.absent(),
    this.imdbId = const Value.absent(),
    this.sourceId = const Value.absent(),
    this.audioTrack = const Value.absent(),
    this.subtitleTrack = const Value.absent(),
    this.positionMs = const Value.absent(),
    this.durationMs = const Value.absent(),
    required int updatedAt,
    this.rowid = const Value.absent(),
  }) : key = Value(key),
       profileType = Value(profileType),
       mediaId = Value(mediaId),
       title = Value(title),
       updatedAt = Value(updatedAt);
  static Insertable<WatchProgressData> custom({
    Expression<String>? key,
    Expression<String>? profileType,
    Expression<String>? mediaId,
    Expression<String>? episodeKey,
    Expression<String>? title,
    Expression<String>? mediaType,
    Expression<String>? posterUrl,
    Expression<String>? category,
    Expression<String>? imdbId,
    Expression<String>? sourceId,
    Expression<String>? audioTrack,
    Expression<String>? subtitleTrack,
    Expression<int>? positionMs,
    Expression<int>? durationMs,
    Expression<int>? updatedAt,
    Expression<int>? rowid,
  }) {
    return RawValuesInsertable({
      if (key != null) 'key': key,
      if (profileType != null) 'profile_type': profileType,
      if (mediaId != null) 'media_id': mediaId,
      if (episodeKey != null) 'episode_key': episodeKey,
      if (title != null) 'title': title,
      if (mediaType != null) 'media_type': mediaType,
      if (posterUrl != null) 'poster_url': posterUrl,
      if (category != null) 'category': category,
      if (imdbId != null) 'imdb_id': imdbId,
      if (sourceId != null) 'source_id': sourceId,
      if (audioTrack != null) 'audio_track': audioTrack,
      if (subtitleTrack != null) 'subtitle_track': subtitleTrack,
      if (positionMs != null) 'position_ms': positionMs,
      if (durationMs != null) 'duration_ms': durationMs,
      if (updatedAt != null) 'updated_at': updatedAt,
      if (rowid != null) 'rowid': rowid,
    });
  }

  WatchProgressCompanion copyWith({
    Value<String>? key,
    Value<String>? profileType,
    Value<String>? mediaId,
    Value<String>? episodeKey,
    Value<String>? title,
    Value<String>? mediaType,
    Value<String>? posterUrl,
    Value<String>? category,
    Value<String>? imdbId,
    Value<String>? sourceId,
    Value<String>? audioTrack,
    Value<String>? subtitleTrack,
    Value<int>? positionMs,
    Value<int>? durationMs,
    Value<int>? updatedAt,
    Value<int>? rowid,
  }) {
    return WatchProgressCompanion(
      key: key ?? this.key,
      profileType: profileType ?? this.profileType,
      mediaId: mediaId ?? this.mediaId,
      episodeKey: episodeKey ?? this.episodeKey,
      title: title ?? this.title,
      mediaType: mediaType ?? this.mediaType,
      posterUrl: posterUrl ?? this.posterUrl,
      category: category ?? this.category,
      imdbId: imdbId ?? this.imdbId,
      sourceId: sourceId ?? this.sourceId,
      audioTrack: audioTrack ?? this.audioTrack,
      subtitleTrack: subtitleTrack ?? this.subtitleTrack,
      positionMs: positionMs ?? this.positionMs,
      durationMs: durationMs ?? this.durationMs,
      updatedAt: updatedAt ?? this.updatedAt,
      rowid: rowid ?? this.rowid,
    );
  }

  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    if (key.present) {
      map['key'] = Variable<String>(key.value);
    }
    if (profileType.present) {
      map['profile_type'] = Variable<String>(profileType.value);
    }
    if (mediaId.present) {
      map['media_id'] = Variable<String>(mediaId.value);
    }
    if (episodeKey.present) {
      map['episode_key'] = Variable<String>(episodeKey.value);
    }
    if (title.present) {
      map['title'] = Variable<String>(title.value);
    }
    if (mediaType.present) {
      map['media_type'] = Variable<String>(mediaType.value);
    }
    if (posterUrl.present) {
      map['poster_url'] = Variable<String>(posterUrl.value);
    }
    if (category.present) {
      map['category'] = Variable<String>(category.value);
    }
    if (imdbId.present) {
      map['imdb_id'] = Variable<String>(imdbId.value);
    }
    if (sourceId.present) {
      map['source_id'] = Variable<String>(sourceId.value);
    }
    if (audioTrack.present) {
      map['audio_track'] = Variable<String>(audioTrack.value);
    }
    if (subtitleTrack.present) {
      map['subtitle_track'] = Variable<String>(subtitleTrack.value);
    }
    if (positionMs.present) {
      map['position_ms'] = Variable<int>(positionMs.value);
    }
    if (durationMs.present) {
      map['duration_ms'] = Variable<int>(durationMs.value);
    }
    if (updatedAt.present) {
      map['updated_at'] = Variable<int>(updatedAt.value);
    }
    if (rowid.present) {
      map['rowid'] = Variable<int>(rowid.value);
    }
    return map;
  }

  @override
  String toString() {
    return (StringBuffer('WatchProgressCompanion(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('mediaId: $mediaId, ')
          ..write('episodeKey: $episodeKey, ')
          ..write('title: $title, ')
          ..write('mediaType: $mediaType, ')
          ..write('posterUrl: $posterUrl, ')
          ..write('category: $category, ')
          ..write('imdbId: $imdbId, ')
          ..write('sourceId: $sourceId, ')
          ..write('audioTrack: $audioTrack, ')
          ..write('subtitleTrack: $subtitleTrack, ')
          ..write('positionMs: $positionMs, ')
          ..write('durationMs: $durationMs, ')
          ..write('updatedAt: $updatedAt, ')
          ..write('rowid: $rowid')
          ..write(')'))
        .toString();
  }
}

class $BookmarksTable extends Bookmarks
    with TableInfo<$BookmarksTable, Bookmark> {
  @override
  final GeneratedDatabase attachedDatabase;
  final String? _alias;
  $BookmarksTable(this.attachedDatabase, [this._alias]);
  static const VerificationMeta _keyMeta = const VerificationMeta('key');
  @override
  late final GeneratedColumn<String> key = GeneratedColumn<String>(
    'key',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _profileTypeMeta = const VerificationMeta(
    'profileType',
  );
  @override
  late final GeneratedColumn<String> profileType = GeneratedColumn<String>(
    'profile_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _mediaIdMeta = const VerificationMeta(
    'mediaId',
  );
  @override
  late final GeneratedColumn<String> mediaId = GeneratedColumn<String>(
    'media_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _titleMeta = const VerificationMeta('title');
  @override
  late final GeneratedColumn<String> title = GeneratedColumn<String>(
    'title',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _mediaTypeMeta = const VerificationMeta(
    'mediaType',
  );
  @override
  late final GeneratedColumn<String> mediaType = GeneratedColumn<String>(
    'media_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _posterUrlMeta = const VerificationMeta(
    'posterUrl',
  );
  @override
  late final GeneratedColumn<String> posterUrl = GeneratedColumn<String>(
    'poster_url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _categoryMeta = const VerificationMeta(
    'category',
  );
  @override
  late final GeneratedColumn<String> category = GeneratedColumn<String>(
    'category',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _imdbIdMeta = const VerificationMeta('imdbId');
  @override
  late final GeneratedColumn<String> imdbId = GeneratedColumn<String>(
    'imdb_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _yearMeta = const VerificationMeta('year');
  @override
  late final GeneratedColumn<int> year = GeneratedColumn<int>(
    'year',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(0),
  );
  static const VerificationMeta _listTypeMeta = const VerificationMeta(
    'listType',
  );
  @override
  late final GeneratedColumn<String> listType = GeneratedColumn<String>(
    'list_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant('favorite'),
  );
  static const VerificationMeta _statusMeta = const VerificationMeta('status');
  @override
  late final GeneratedColumn<String> status = GeneratedColumn<String>(
    'status',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _createdAtMeta = const VerificationMeta(
    'createdAt',
  );
  @override
  late final GeneratedColumn<int> createdAt = GeneratedColumn<int>(
    'created_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  @override
  List<GeneratedColumn> get $columns => [
    key,
    profileType,
    mediaId,
    title,
    mediaType,
    posterUrl,
    category,
    imdbId,
    year,
    listType,
    status,
    createdAt,
  ];
  @override
  String get aliasedName => _alias ?? actualTableName;
  @override
  String get actualTableName => $name;
  static const String $name = 'bookmarks';
  @override
  VerificationContext validateIntegrity(
    Insertable<Bookmark> instance, {
    bool isInserting = false,
  }) {
    final context = VerificationContext();
    final data = instance.toColumns(true);
    if (data.containsKey('key')) {
      context.handle(
        _keyMeta,
        key.isAcceptableOrUnknown(data['key']!, _keyMeta),
      );
    } else if (isInserting) {
      context.missing(_keyMeta);
    }
    if (data.containsKey('profile_type')) {
      context.handle(
        _profileTypeMeta,
        profileType.isAcceptableOrUnknown(
          data['profile_type']!,
          _profileTypeMeta,
        ),
      );
    } else if (isInserting) {
      context.missing(_profileTypeMeta);
    }
    if (data.containsKey('media_id')) {
      context.handle(
        _mediaIdMeta,
        mediaId.isAcceptableOrUnknown(data['media_id']!, _mediaIdMeta),
      );
    } else if (isInserting) {
      context.missing(_mediaIdMeta);
    }
    if (data.containsKey('title')) {
      context.handle(
        _titleMeta,
        title.isAcceptableOrUnknown(data['title']!, _titleMeta),
      );
    } else if (isInserting) {
      context.missing(_titleMeta);
    }
    if (data.containsKey('media_type')) {
      context.handle(
        _mediaTypeMeta,
        mediaType.isAcceptableOrUnknown(data['media_type']!, _mediaTypeMeta),
      );
    }
    if (data.containsKey('poster_url')) {
      context.handle(
        _posterUrlMeta,
        posterUrl.isAcceptableOrUnknown(data['poster_url']!, _posterUrlMeta),
      );
    }
    if (data.containsKey('category')) {
      context.handle(
        _categoryMeta,
        category.isAcceptableOrUnknown(data['category']!, _categoryMeta),
      );
    }
    if (data.containsKey('imdb_id')) {
      context.handle(
        _imdbIdMeta,
        imdbId.isAcceptableOrUnknown(data['imdb_id']!, _imdbIdMeta),
      );
    }
    if (data.containsKey('year')) {
      context.handle(
        _yearMeta,
        year.isAcceptableOrUnknown(data['year']!, _yearMeta),
      );
    }
    if (data.containsKey('list_type')) {
      context.handle(
        _listTypeMeta,
        listType.isAcceptableOrUnknown(data['list_type']!, _listTypeMeta),
      );
    }
    if (data.containsKey('status')) {
      context.handle(
        _statusMeta,
        status.isAcceptableOrUnknown(data['status']!, _statusMeta),
      );
    }
    if (data.containsKey('created_at')) {
      context.handle(
        _createdAtMeta,
        createdAt.isAcceptableOrUnknown(data['created_at']!, _createdAtMeta),
      );
    } else if (isInserting) {
      context.missing(_createdAtMeta);
    }
    return context;
  }

  @override
  Set<GeneratedColumn> get $primaryKey => {key};
  @override
  Bookmark map(Map<String, dynamic> data, {String? tablePrefix}) {
    final effectivePrefix = tablePrefix != null ? '$tablePrefix.' : '';
    return Bookmark(
      key: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}key'],
      )!,
      profileType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}profile_type'],
      )!,
      mediaId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}media_id'],
      )!,
      title: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}title'],
      )!,
      mediaType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}media_type'],
      )!,
      posterUrl: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}poster_url'],
      )!,
      category: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}category'],
      )!,
      imdbId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}imdb_id'],
      )!,
      year: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}year'],
      )!,
      listType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}list_type'],
      )!,
      status: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}status'],
      )!,
      createdAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}created_at'],
      )!,
    );
  }

  @override
  $BookmarksTable createAlias(String alias) {
    return $BookmarksTable(attachedDatabase, alias);
  }
}

class Bookmark extends DataClass implements Insertable<Bookmark> {
  final String key;
  final String profileType;
  final String mediaId;
  final String title;
  final String mediaType;
  final String posterUrl;
  final String category;
  final String imdbId;
  final int year;
  final String listType;
  final String status;
  final int createdAt;
  const Bookmark({
    required this.key,
    required this.profileType,
    required this.mediaId,
    required this.title,
    required this.mediaType,
    required this.posterUrl,
    required this.category,
    required this.imdbId,
    required this.year,
    required this.listType,
    required this.status,
    required this.createdAt,
  });
  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    map['key'] = Variable<String>(key);
    map['profile_type'] = Variable<String>(profileType);
    map['media_id'] = Variable<String>(mediaId);
    map['title'] = Variable<String>(title);
    map['media_type'] = Variable<String>(mediaType);
    map['poster_url'] = Variable<String>(posterUrl);
    map['category'] = Variable<String>(category);
    map['imdb_id'] = Variable<String>(imdbId);
    map['year'] = Variable<int>(year);
    map['list_type'] = Variable<String>(listType);
    map['status'] = Variable<String>(status);
    map['created_at'] = Variable<int>(createdAt);
    return map;
  }

  BookmarksCompanion toCompanion(bool nullToAbsent) {
    return BookmarksCompanion(
      key: Value(key),
      profileType: Value(profileType),
      mediaId: Value(mediaId),
      title: Value(title),
      mediaType: Value(mediaType),
      posterUrl: Value(posterUrl),
      category: Value(category),
      imdbId: Value(imdbId),
      year: Value(year),
      listType: Value(listType),
      status: Value(status),
      createdAt: Value(createdAt),
    );
  }

  factory Bookmark.fromJson(
    Map<String, dynamic> json, {
    ValueSerializer? serializer,
  }) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return Bookmark(
      key: serializer.fromJson<String>(json['key']),
      profileType: serializer.fromJson<String>(json['profileType']),
      mediaId: serializer.fromJson<String>(json['mediaId']),
      title: serializer.fromJson<String>(json['title']),
      mediaType: serializer.fromJson<String>(json['mediaType']),
      posterUrl: serializer.fromJson<String>(json['posterUrl']),
      category: serializer.fromJson<String>(json['category']),
      imdbId: serializer.fromJson<String>(json['imdbId']),
      year: serializer.fromJson<int>(json['year']),
      listType: serializer.fromJson<String>(json['listType']),
      status: serializer.fromJson<String>(json['status']),
      createdAt: serializer.fromJson<int>(json['createdAt']),
    );
  }
  @override
  Map<String, dynamic> toJson({ValueSerializer? serializer}) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return <String, dynamic>{
      'key': serializer.toJson<String>(key),
      'profileType': serializer.toJson<String>(profileType),
      'mediaId': serializer.toJson<String>(mediaId),
      'title': serializer.toJson<String>(title),
      'mediaType': serializer.toJson<String>(mediaType),
      'posterUrl': serializer.toJson<String>(posterUrl),
      'category': serializer.toJson<String>(category),
      'imdbId': serializer.toJson<String>(imdbId),
      'year': serializer.toJson<int>(year),
      'listType': serializer.toJson<String>(listType),
      'status': serializer.toJson<String>(status),
      'createdAt': serializer.toJson<int>(createdAt),
    };
  }

  Bookmark copyWith({
    String? key,
    String? profileType,
    String? mediaId,
    String? title,
    String? mediaType,
    String? posterUrl,
    String? category,
    String? imdbId,
    int? year,
    String? listType,
    String? status,
    int? createdAt,
  }) => Bookmark(
    key: key ?? this.key,
    profileType: profileType ?? this.profileType,
    mediaId: mediaId ?? this.mediaId,
    title: title ?? this.title,
    mediaType: mediaType ?? this.mediaType,
    posterUrl: posterUrl ?? this.posterUrl,
    category: category ?? this.category,
    imdbId: imdbId ?? this.imdbId,
    year: year ?? this.year,
    listType: listType ?? this.listType,
    status: status ?? this.status,
    createdAt: createdAt ?? this.createdAt,
  );
  Bookmark copyWithCompanion(BookmarksCompanion data) {
    return Bookmark(
      key: data.key.present ? data.key.value : this.key,
      profileType: data.profileType.present
          ? data.profileType.value
          : this.profileType,
      mediaId: data.mediaId.present ? data.mediaId.value : this.mediaId,
      title: data.title.present ? data.title.value : this.title,
      mediaType: data.mediaType.present ? data.mediaType.value : this.mediaType,
      posterUrl: data.posterUrl.present ? data.posterUrl.value : this.posterUrl,
      category: data.category.present ? data.category.value : this.category,
      imdbId: data.imdbId.present ? data.imdbId.value : this.imdbId,
      year: data.year.present ? data.year.value : this.year,
      listType: data.listType.present ? data.listType.value : this.listType,
      status: data.status.present ? data.status.value : this.status,
      createdAt: data.createdAt.present ? data.createdAt.value : this.createdAt,
    );
  }

  @override
  String toString() {
    return (StringBuffer('Bookmark(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('mediaId: $mediaId, ')
          ..write('title: $title, ')
          ..write('mediaType: $mediaType, ')
          ..write('posterUrl: $posterUrl, ')
          ..write('category: $category, ')
          ..write('imdbId: $imdbId, ')
          ..write('year: $year, ')
          ..write('listType: $listType, ')
          ..write('status: $status, ')
          ..write('createdAt: $createdAt')
          ..write(')'))
        .toString();
  }

  @override
  int get hashCode => Object.hash(
    key,
    profileType,
    mediaId,
    title,
    mediaType,
    posterUrl,
    category,
    imdbId,
    year,
    listType,
    status,
    createdAt,
  );
  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      (other is Bookmark &&
          other.key == this.key &&
          other.profileType == this.profileType &&
          other.mediaId == this.mediaId &&
          other.title == this.title &&
          other.mediaType == this.mediaType &&
          other.posterUrl == this.posterUrl &&
          other.category == this.category &&
          other.imdbId == this.imdbId &&
          other.year == this.year &&
          other.listType == this.listType &&
          other.status == this.status &&
          other.createdAt == this.createdAt);
}

class BookmarksCompanion extends UpdateCompanion<Bookmark> {
  final Value<String> key;
  final Value<String> profileType;
  final Value<String> mediaId;
  final Value<String> title;
  final Value<String> mediaType;
  final Value<String> posterUrl;
  final Value<String> category;
  final Value<String> imdbId;
  final Value<int> year;
  final Value<String> listType;
  final Value<String> status;
  final Value<int> createdAt;
  final Value<int> rowid;
  const BookmarksCompanion({
    this.key = const Value.absent(),
    this.profileType = const Value.absent(),
    this.mediaId = const Value.absent(),
    this.title = const Value.absent(),
    this.mediaType = const Value.absent(),
    this.posterUrl = const Value.absent(),
    this.category = const Value.absent(),
    this.imdbId = const Value.absent(),
    this.year = const Value.absent(),
    this.listType = const Value.absent(),
    this.status = const Value.absent(),
    this.createdAt = const Value.absent(),
    this.rowid = const Value.absent(),
  });
  BookmarksCompanion.insert({
    required String key,
    required String profileType,
    required String mediaId,
    required String title,
    this.mediaType = const Value.absent(),
    this.posterUrl = const Value.absent(),
    this.category = const Value.absent(),
    this.imdbId = const Value.absent(),
    this.year = const Value.absent(),
    this.listType = const Value.absent(),
    this.status = const Value.absent(),
    required int createdAt,
    this.rowid = const Value.absent(),
  }) : key = Value(key),
       profileType = Value(profileType),
       mediaId = Value(mediaId),
       title = Value(title),
       createdAt = Value(createdAt);
  static Insertable<Bookmark> custom({
    Expression<String>? key,
    Expression<String>? profileType,
    Expression<String>? mediaId,
    Expression<String>? title,
    Expression<String>? mediaType,
    Expression<String>? posterUrl,
    Expression<String>? category,
    Expression<String>? imdbId,
    Expression<int>? year,
    Expression<String>? listType,
    Expression<String>? status,
    Expression<int>? createdAt,
    Expression<int>? rowid,
  }) {
    return RawValuesInsertable({
      if (key != null) 'key': key,
      if (profileType != null) 'profile_type': profileType,
      if (mediaId != null) 'media_id': mediaId,
      if (title != null) 'title': title,
      if (mediaType != null) 'media_type': mediaType,
      if (posterUrl != null) 'poster_url': posterUrl,
      if (category != null) 'category': category,
      if (imdbId != null) 'imdb_id': imdbId,
      if (year != null) 'year': year,
      if (listType != null) 'list_type': listType,
      if (status != null) 'status': status,
      if (createdAt != null) 'created_at': createdAt,
      if (rowid != null) 'rowid': rowid,
    });
  }

  BookmarksCompanion copyWith({
    Value<String>? key,
    Value<String>? profileType,
    Value<String>? mediaId,
    Value<String>? title,
    Value<String>? mediaType,
    Value<String>? posterUrl,
    Value<String>? category,
    Value<String>? imdbId,
    Value<int>? year,
    Value<String>? listType,
    Value<String>? status,
    Value<int>? createdAt,
    Value<int>? rowid,
  }) {
    return BookmarksCompanion(
      key: key ?? this.key,
      profileType: profileType ?? this.profileType,
      mediaId: mediaId ?? this.mediaId,
      title: title ?? this.title,
      mediaType: mediaType ?? this.mediaType,
      posterUrl: posterUrl ?? this.posterUrl,
      category: category ?? this.category,
      imdbId: imdbId ?? this.imdbId,
      year: year ?? this.year,
      listType: listType ?? this.listType,
      status: status ?? this.status,
      createdAt: createdAt ?? this.createdAt,
      rowid: rowid ?? this.rowid,
    );
  }

  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    if (key.present) {
      map['key'] = Variable<String>(key.value);
    }
    if (profileType.present) {
      map['profile_type'] = Variable<String>(profileType.value);
    }
    if (mediaId.present) {
      map['media_id'] = Variable<String>(mediaId.value);
    }
    if (title.present) {
      map['title'] = Variable<String>(title.value);
    }
    if (mediaType.present) {
      map['media_type'] = Variable<String>(mediaType.value);
    }
    if (posterUrl.present) {
      map['poster_url'] = Variable<String>(posterUrl.value);
    }
    if (category.present) {
      map['category'] = Variable<String>(category.value);
    }
    if (imdbId.present) {
      map['imdb_id'] = Variable<String>(imdbId.value);
    }
    if (year.present) {
      map['year'] = Variable<int>(year.value);
    }
    if (listType.present) {
      map['list_type'] = Variable<String>(listType.value);
    }
    if (status.present) {
      map['status'] = Variable<String>(status.value);
    }
    if (createdAt.present) {
      map['created_at'] = Variable<int>(createdAt.value);
    }
    if (rowid.present) {
      map['rowid'] = Variable<int>(rowid.value);
    }
    return map;
  }

  @override
  String toString() {
    return (StringBuffer('BookmarksCompanion(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('mediaId: $mediaId, ')
          ..write('title: $title, ')
          ..write('mediaType: $mediaType, ')
          ..write('posterUrl: $posterUrl, ')
          ..write('category: $category, ')
          ..write('imdbId: $imdbId, ')
          ..write('year: $year, ')
          ..write('listType: $listType, ')
          ..write('status: $status, ')
          ..write('createdAt: $createdAt, ')
          ..write('rowid: $rowid')
          ..write(')'))
        .toString();
  }
}

class $AppSettingsTable extends AppSettings
    with TableInfo<$AppSettingsTable, AppSetting> {
  @override
  final GeneratedDatabase attachedDatabase;
  final String? _alias;
  $AppSettingsTable(this.attachedDatabase, [this._alias]);
  static const VerificationMeta _keyMeta = const VerificationMeta('key');
  @override
  late final GeneratedColumn<String> key = GeneratedColumn<String>(
    'key',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _profileTypeMeta = const VerificationMeta(
    'profileType',
  );
  @override
  late final GeneratedColumn<String> profileType = GeneratedColumn<String>(
    'profile_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _scopeMeta = const VerificationMeta('scope');
  @override
  late final GeneratedColumn<String> scope = GeneratedColumn<String>(
    'scope',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _nameMeta = const VerificationMeta('name');
  @override
  late final GeneratedColumn<String> name = GeneratedColumn<String>(
    'name',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _valueMeta = const VerificationMeta('value');
  @override
  late final GeneratedColumn<String> value = GeneratedColumn<String>(
    'value',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _updatedAtMeta = const VerificationMeta(
    'updatedAt',
  );
  @override
  late final GeneratedColumn<int> updatedAt = GeneratedColumn<int>(
    'updated_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  @override
  List<GeneratedColumn> get $columns => [
    key,
    profileType,
    scope,
    name,
    value,
    updatedAt,
  ];
  @override
  String get aliasedName => _alias ?? actualTableName;
  @override
  String get actualTableName => $name;
  static const String $name = 'app_settings';
  @override
  VerificationContext validateIntegrity(
    Insertable<AppSetting> instance, {
    bool isInserting = false,
  }) {
    final context = VerificationContext();
    final data = instance.toColumns(true);
    if (data.containsKey('key')) {
      context.handle(
        _keyMeta,
        key.isAcceptableOrUnknown(data['key']!, _keyMeta),
      );
    } else if (isInserting) {
      context.missing(_keyMeta);
    }
    if (data.containsKey('profile_type')) {
      context.handle(
        _profileTypeMeta,
        profileType.isAcceptableOrUnknown(
          data['profile_type']!,
          _profileTypeMeta,
        ),
      );
    } else if (isInserting) {
      context.missing(_profileTypeMeta);
    }
    if (data.containsKey('scope')) {
      context.handle(
        _scopeMeta,
        scope.isAcceptableOrUnknown(data['scope']!, _scopeMeta),
      );
    } else if (isInserting) {
      context.missing(_scopeMeta);
    }
    if (data.containsKey('name')) {
      context.handle(
        _nameMeta,
        name.isAcceptableOrUnknown(data['name']!, _nameMeta),
      );
    } else if (isInserting) {
      context.missing(_nameMeta);
    }
    if (data.containsKey('value')) {
      context.handle(
        _valueMeta,
        value.isAcceptableOrUnknown(data['value']!, _valueMeta),
      );
    } else if (isInserting) {
      context.missing(_valueMeta);
    }
    if (data.containsKey('updated_at')) {
      context.handle(
        _updatedAtMeta,
        updatedAt.isAcceptableOrUnknown(data['updated_at']!, _updatedAtMeta),
      );
    } else if (isInserting) {
      context.missing(_updatedAtMeta);
    }
    return context;
  }

  @override
  Set<GeneratedColumn> get $primaryKey => {key};
  @override
  AppSetting map(Map<String, dynamic> data, {String? tablePrefix}) {
    final effectivePrefix = tablePrefix != null ? '$tablePrefix.' : '';
    return AppSetting(
      key: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}key'],
      )!,
      profileType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}profile_type'],
      )!,
      scope: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}scope'],
      )!,
      name: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}name'],
      )!,
      value: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}value'],
      )!,
      updatedAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}updated_at'],
      )!,
    );
  }

  @override
  $AppSettingsTable createAlias(String alias) {
    return $AppSettingsTable(attachedDatabase, alias);
  }
}

class AppSetting extends DataClass implements Insertable<AppSetting> {
  final String key;
  final String profileType;
  final String scope;
  final String name;
  final String value;
  final int updatedAt;
  const AppSetting({
    required this.key,
    required this.profileType,
    required this.scope,
    required this.name,
    required this.value,
    required this.updatedAt,
  });
  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    map['key'] = Variable<String>(key);
    map['profile_type'] = Variable<String>(profileType);
    map['scope'] = Variable<String>(scope);
    map['name'] = Variable<String>(name);
    map['value'] = Variable<String>(value);
    map['updated_at'] = Variable<int>(updatedAt);
    return map;
  }

  AppSettingsCompanion toCompanion(bool nullToAbsent) {
    return AppSettingsCompanion(
      key: Value(key),
      profileType: Value(profileType),
      scope: Value(scope),
      name: Value(name),
      value: Value(value),
      updatedAt: Value(updatedAt),
    );
  }

  factory AppSetting.fromJson(
    Map<String, dynamic> json, {
    ValueSerializer? serializer,
  }) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return AppSetting(
      key: serializer.fromJson<String>(json['key']),
      profileType: serializer.fromJson<String>(json['profileType']),
      scope: serializer.fromJson<String>(json['scope']),
      name: serializer.fromJson<String>(json['name']),
      value: serializer.fromJson<String>(json['value']),
      updatedAt: serializer.fromJson<int>(json['updatedAt']),
    );
  }
  @override
  Map<String, dynamic> toJson({ValueSerializer? serializer}) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return <String, dynamic>{
      'key': serializer.toJson<String>(key),
      'profileType': serializer.toJson<String>(profileType),
      'scope': serializer.toJson<String>(scope),
      'name': serializer.toJson<String>(name),
      'value': serializer.toJson<String>(value),
      'updatedAt': serializer.toJson<int>(updatedAt),
    };
  }

  AppSetting copyWith({
    String? key,
    String? profileType,
    String? scope,
    String? name,
    String? value,
    int? updatedAt,
  }) => AppSetting(
    key: key ?? this.key,
    profileType: profileType ?? this.profileType,
    scope: scope ?? this.scope,
    name: name ?? this.name,
    value: value ?? this.value,
    updatedAt: updatedAt ?? this.updatedAt,
  );
  AppSetting copyWithCompanion(AppSettingsCompanion data) {
    return AppSetting(
      key: data.key.present ? data.key.value : this.key,
      profileType: data.profileType.present
          ? data.profileType.value
          : this.profileType,
      scope: data.scope.present ? data.scope.value : this.scope,
      name: data.name.present ? data.name.value : this.name,
      value: data.value.present ? data.value.value : this.value,
      updatedAt: data.updatedAt.present ? data.updatedAt.value : this.updatedAt,
    );
  }

  @override
  String toString() {
    return (StringBuffer('AppSetting(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('scope: $scope, ')
          ..write('name: $name, ')
          ..write('value: $value, ')
          ..write('updatedAt: $updatedAt')
          ..write(')'))
        .toString();
  }

  @override
  int get hashCode =>
      Object.hash(key, profileType, scope, name, value, updatedAt);
  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      (other is AppSetting &&
          other.key == this.key &&
          other.profileType == this.profileType &&
          other.scope == this.scope &&
          other.name == this.name &&
          other.value == this.value &&
          other.updatedAt == this.updatedAt);
}

class AppSettingsCompanion extends UpdateCompanion<AppSetting> {
  final Value<String> key;
  final Value<String> profileType;
  final Value<String> scope;
  final Value<String> name;
  final Value<String> value;
  final Value<int> updatedAt;
  final Value<int> rowid;
  const AppSettingsCompanion({
    this.key = const Value.absent(),
    this.profileType = const Value.absent(),
    this.scope = const Value.absent(),
    this.name = const Value.absent(),
    this.value = const Value.absent(),
    this.updatedAt = const Value.absent(),
    this.rowid = const Value.absent(),
  });
  AppSettingsCompanion.insert({
    required String key,
    required String profileType,
    required String scope,
    required String name,
    required String value,
    required int updatedAt,
    this.rowid = const Value.absent(),
  }) : key = Value(key),
       profileType = Value(profileType),
       scope = Value(scope),
       name = Value(name),
       value = Value(value),
       updatedAt = Value(updatedAt);
  static Insertable<AppSetting> custom({
    Expression<String>? key,
    Expression<String>? profileType,
    Expression<String>? scope,
    Expression<String>? name,
    Expression<String>? value,
    Expression<int>? updatedAt,
    Expression<int>? rowid,
  }) {
    return RawValuesInsertable({
      if (key != null) 'key': key,
      if (profileType != null) 'profile_type': profileType,
      if (scope != null) 'scope': scope,
      if (name != null) 'name': name,
      if (value != null) 'value': value,
      if (updatedAt != null) 'updated_at': updatedAt,
      if (rowid != null) 'rowid': rowid,
    });
  }

  AppSettingsCompanion copyWith({
    Value<String>? key,
    Value<String>? profileType,
    Value<String>? scope,
    Value<String>? name,
    Value<String>? value,
    Value<int>? updatedAt,
    Value<int>? rowid,
  }) {
    return AppSettingsCompanion(
      key: key ?? this.key,
      profileType: profileType ?? this.profileType,
      scope: scope ?? this.scope,
      name: name ?? this.name,
      value: value ?? this.value,
      updatedAt: updatedAt ?? this.updatedAt,
      rowid: rowid ?? this.rowid,
    );
  }

  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    if (key.present) {
      map['key'] = Variable<String>(key.value);
    }
    if (profileType.present) {
      map['profile_type'] = Variable<String>(profileType.value);
    }
    if (scope.present) {
      map['scope'] = Variable<String>(scope.value);
    }
    if (name.present) {
      map['name'] = Variable<String>(name.value);
    }
    if (value.present) {
      map['value'] = Variable<String>(value.value);
    }
    if (updatedAt.present) {
      map['updated_at'] = Variable<int>(updatedAt.value);
    }
    if (rowid.present) {
      map['rowid'] = Variable<int>(rowid.value);
    }
    return map;
  }

  @override
  String toString() {
    return (StringBuffer('AppSettingsCompanion(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('scope: $scope, ')
          ..write('name: $name, ')
          ..write('value: $value, ')
          ..write('updatedAt: $updatedAt, ')
          ..write('rowid: $rowid')
          ..write(')'))
        .toString();
  }
}

class $DownloadTasksTable extends DownloadTasks
    with TableInfo<$DownloadTasksTable, DownloadTask> {
  @override
  final GeneratedDatabase attachedDatabase;
  final String? _alias;
  $DownloadTasksTable(this.attachedDatabase, [this._alias]);
  static const VerificationMeta _idMeta = const VerificationMeta('id');
  @override
  late final GeneratedColumn<String> id = GeneratedColumn<String>(
    'id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _profileTypeMeta = const VerificationMeta(
    'profileType',
  );
  @override
  late final GeneratedColumn<String> profileType = GeneratedColumn<String>(
    'profile_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _mediaIdMeta = const VerificationMeta(
    'mediaId',
  );
  @override
  late final GeneratedColumn<String> mediaId = GeneratedColumn<String>(
    'media_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _titleMeta = const VerificationMeta('title');
  @override
  late final GeneratedColumn<String> title = GeneratedColumn<String>(
    'title',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _posterUrlMeta = const VerificationMeta(
    'posterUrl',
  );
  @override
  late final GeneratedColumn<String> posterUrl = GeneratedColumn<String>(
    'poster_url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _sourceLabelMeta = const VerificationMeta(
    'sourceLabel',
  );
  @override
  late final GeneratedColumn<String> sourceLabel = GeneratedColumn<String>(
    'source_label',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _urlMeta = const VerificationMeta('url');
  @override
  late final GeneratedColumn<String> url = GeneratedColumn<String>(
    'url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _filePathMeta = const VerificationMeta(
    'filePath',
  );
  @override
  late final GeneratedColumn<String> filePath = GeneratedColumn<String>(
    'file_path',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _statusMeta = const VerificationMeta('status');
  @override
  late final GeneratedColumn<String> status = GeneratedColumn<String>(
    'status',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant('queued'),
  );
  static const VerificationMeta _errorMeta = const VerificationMeta('error');
  @override
  late final GeneratedColumn<String> error = GeneratedColumn<String>(
    'error',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _totalBytesMeta = const VerificationMeta(
    'totalBytes',
  );
  @override
  late final GeneratedColumn<int> totalBytes = GeneratedColumn<int>(
    'total_bytes',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(0),
  );
  static const VerificationMeta _downloadedBytesMeta = const VerificationMeta(
    'downloadedBytes',
  );
  @override
  late final GeneratedColumn<int> downloadedBytes = GeneratedColumn<int>(
    'downloaded_bytes',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(0),
  );
  static const VerificationMeta _etagMeta = const VerificationMeta('etag');
  @override
  late final GeneratedColumn<String> etag = GeneratedColumn<String>(
    'etag',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _supportsRangeMeta = const VerificationMeta(
    'supportsRange',
  );
  @override
  late final GeneratedColumn<bool> supportsRange = GeneratedColumn<bool>(
    'supports_range',
    aliasedName,
    false,
    type: DriftSqlType.bool,
    requiredDuringInsert: false,
    defaultConstraints: GeneratedColumn.constraintIsAlways(
      'CHECK ("supports_range" IN (0, 1))',
    ),
    defaultValue: const Constant(false),
  );
  static const VerificationMeta _createdAtMeta = const VerificationMeta(
    'createdAt',
  );
  @override
  late final GeneratedColumn<int> createdAt = GeneratedColumn<int>(
    'created_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _updatedAtMeta = const VerificationMeta(
    'updatedAt',
  );
  @override
  late final GeneratedColumn<int> updatedAt = GeneratedColumn<int>(
    'updated_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  @override
  List<GeneratedColumn> get $columns => [
    id,
    profileType,
    mediaId,
    title,
    posterUrl,
    sourceLabel,
    url,
    filePath,
    status,
    error,
    totalBytes,
    downloadedBytes,
    etag,
    supportsRange,
    createdAt,
    updatedAt,
  ];
  @override
  String get aliasedName => _alias ?? actualTableName;
  @override
  String get actualTableName => $name;
  static const String $name = 'download_tasks';
  @override
  VerificationContext validateIntegrity(
    Insertable<DownloadTask> instance, {
    bool isInserting = false,
  }) {
    final context = VerificationContext();
    final data = instance.toColumns(true);
    if (data.containsKey('id')) {
      context.handle(_idMeta, id.isAcceptableOrUnknown(data['id']!, _idMeta));
    } else if (isInserting) {
      context.missing(_idMeta);
    }
    if (data.containsKey('profile_type')) {
      context.handle(
        _profileTypeMeta,
        profileType.isAcceptableOrUnknown(
          data['profile_type']!,
          _profileTypeMeta,
        ),
      );
    } else if (isInserting) {
      context.missing(_profileTypeMeta);
    }
    if (data.containsKey('media_id')) {
      context.handle(
        _mediaIdMeta,
        mediaId.isAcceptableOrUnknown(data['media_id']!, _mediaIdMeta),
      );
    } else if (isInserting) {
      context.missing(_mediaIdMeta);
    }
    if (data.containsKey('title')) {
      context.handle(
        _titleMeta,
        title.isAcceptableOrUnknown(data['title']!, _titleMeta),
      );
    } else if (isInserting) {
      context.missing(_titleMeta);
    }
    if (data.containsKey('poster_url')) {
      context.handle(
        _posterUrlMeta,
        posterUrl.isAcceptableOrUnknown(data['poster_url']!, _posterUrlMeta),
      );
    }
    if (data.containsKey('source_label')) {
      context.handle(
        _sourceLabelMeta,
        sourceLabel.isAcceptableOrUnknown(
          data['source_label']!,
          _sourceLabelMeta,
        ),
      );
    }
    if (data.containsKey('url')) {
      context.handle(
        _urlMeta,
        url.isAcceptableOrUnknown(data['url']!, _urlMeta),
      );
    } else if (isInserting) {
      context.missing(_urlMeta);
    }
    if (data.containsKey('file_path')) {
      context.handle(
        _filePathMeta,
        filePath.isAcceptableOrUnknown(data['file_path']!, _filePathMeta),
      );
    } else if (isInserting) {
      context.missing(_filePathMeta);
    }
    if (data.containsKey('status')) {
      context.handle(
        _statusMeta,
        status.isAcceptableOrUnknown(data['status']!, _statusMeta),
      );
    }
    if (data.containsKey('error')) {
      context.handle(
        _errorMeta,
        error.isAcceptableOrUnknown(data['error']!, _errorMeta),
      );
    }
    if (data.containsKey('total_bytes')) {
      context.handle(
        _totalBytesMeta,
        totalBytes.isAcceptableOrUnknown(data['total_bytes']!, _totalBytesMeta),
      );
    }
    if (data.containsKey('downloaded_bytes')) {
      context.handle(
        _downloadedBytesMeta,
        downloadedBytes.isAcceptableOrUnknown(
          data['downloaded_bytes']!,
          _downloadedBytesMeta,
        ),
      );
    }
    if (data.containsKey('etag')) {
      context.handle(
        _etagMeta,
        etag.isAcceptableOrUnknown(data['etag']!, _etagMeta),
      );
    }
    if (data.containsKey('supports_range')) {
      context.handle(
        _supportsRangeMeta,
        supportsRange.isAcceptableOrUnknown(
          data['supports_range']!,
          _supportsRangeMeta,
        ),
      );
    }
    if (data.containsKey('created_at')) {
      context.handle(
        _createdAtMeta,
        createdAt.isAcceptableOrUnknown(data['created_at']!, _createdAtMeta),
      );
    } else if (isInserting) {
      context.missing(_createdAtMeta);
    }
    if (data.containsKey('updated_at')) {
      context.handle(
        _updatedAtMeta,
        updatedAt.isAcceptableOrUnknown(data['updated_at']!, _updatedAtMeta),
      );
    } else if (isInserting) {
      context.missing(_updatedAtMeta);
    }
    return context;
  }

  @override
  Set<GeneratedColumn> get $primaryKey => {id};
  @override
  DownloadTask map(Map<String, dynamic> data, {String? tablePrefix}) {
    final effectivePrefix = tablePrefix != null ? '$tablePrefix.' : '';
    return DownloadTask(
      id: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}id'],
      )!,
      profileType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}profile_type'],
      )!,
      mediaId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}media_id'],
      )!,
      title: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}title'],
      )!,
      posterUrl: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}poster_url'],
      )!,
      sourceLabel: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}source_label'],
      )!,
      url: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}url'],
      )!,
      filePath: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}file_path'],
      )!,
      status: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}status'],
      )!,
      error: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}error'],
      )!,
      totalBytes: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}total_bytes'],
      )!,
      downloadedBytes: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}downloaded_bytes'],
      )!,
      etag: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}etag'],
      )!,
      supportsRange: attachedDatabase.typeMapping.read(
        DriftSqlType.bool,
        data['${effectivePrefix}supports_range'],
      )!,
      createdAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}created_at'],
      )!,
      updatedAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}updated_at'],
      )!,
    );
  }

  @override
  $DownloadTasksTable createAlias(String alias) {
    return $DownloadTasksTable(attachedDatabase, alias);
  }
}

class DownloadTask extends DataClass implements Insertable<DownloadTask> {
  final String id;
  final String profileType;
  final String mediaId;
  final String title;
  final String posterUrl;
  final String sourceLabel;
  final String url;
  final String filePath;
  final String status;
  final String error;
  final int totalBytes;
  final int downloadedBytes;
  final String etag;
  final bool supportsRange;
  final int createdAt;
  final int updatedAt;
  const DownloadTask({
    required this.id,
    required this.profileType,
    required this.mediaId,
    required this.title,
    required this.posterUrl,
    required this.sourceLabel,
    required this.url,
    required this.filePath,
    required this.status,
    required this.error,
    required this.totalBytes,
    required this.downloadedBytes,
    required this.etag,
    required this.supportsRange,
    required this.createdAt,
    required this.updatedAt,
  });
  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    map['id'] = Variable<String>(id);
    map['profile_type'] = Variable<String>(profileType);
    map['media_id'] = Variable<String>(mediaId);
    map['title'] = Variable<String>(title);
    map['poster_url'] = Variable<String>(posterUrl);
    map['source_label'] = Variable<String>(sourceLabel);
    map['url'] = Variable<String>(url);
    map['file_path'] = Variable<String>(filePath);
    map['status'] = Variable<String>(status);
    map['error'] = Variable<String>(error);
    map['total_bytes'] = Variable<int>(totalBytes);
    map['downloaded_bytes'] = Variable<int>(downloadedBytes);
    map['etag'] = Variable<String>(etag);
    map['supports_range'] = Variable<bool>(supportsRange);
    map['created_at'] = Variable<int>(createdAt);
    map['updated_at'] = Variable<int>(updatedAt);
    return map;
  }

  DownloadTasksCompanion toCompanion(bool nullToAbsent) {
    return DownloadTasksCompanion(
      id: Value(id),
      profileType: Value(profileType),
      mediaId: Value(mediaId),
      title: Value(title),
      posterUrl: Value(posterUrl),
      sourceLabel: Value(sourceLabel),
      url: Value(url),
      filePath: Value(filePath),
      status: Value(status),
      error: Value(error),
      totalBytes: Value(totalBytes),
      downloadedBytes: Value(downloadedBytes),
      etag: Value(etag),
      supportsRange: Value(supportsRange),
      createdAt: Value(createdAt),
      updatedAt: Value(updatedAt),
    );
  }

  factory DownloadTask.fromJson(
    Map<String, dynamic> json, {
    ValueSerializer? serializer,
  }) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return DownloadTask(
      id: serializer.fromJson<String>(json['id']),
      profileType: serializer.fromJson<String>(json['profileType']),
      mediaId: serializer.fromJson<String>(json['mediaId']),
      title: serializer.fromJson<String>(json['title']),
      posterUrl: serializer.fromJson<String>(json['posterUrl']),
      sourceLabel: serializer.fromJson<String>(json['sourceLabel']),
      url: serializer.fromJson<String>(json['url']),
      filePath: serializer.fromJson<String>(json['filePath']),
      status: serializer.fromJson<String>(json['status']),
      error: serializer.fromJson<String>(json['error']),
      totalBytes: serializer.fromJson<int>(json['totalBytes']),
      downloadedBytes: serializer.fromJson<int>(json['downloadedBytes']),
      etag: serializer.fromJson<String>(json['etag']),
      supportsRange: serializer.fromJson<bool>(json['supportsRange']),
      createdAt: serializer.fromJson<int>(json['createdAt']),
      updatedAt: serializer.fromJson<int>(json['updatedAt']),
    );
  }
  @override
  Map<String, dynamic> toJson({ValueSerializer? serializer}) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return <String, dynamic>{
      'id': serializer.toJson<String>(id),
      'profileType': serializer.toJson<String>(profileType),
      'mediaId': serializer.toJson<String>(mediaId),
      'title': serializer.toJson<String>(title),
      'posterUrl': serializer.toJson<String>(posterUrl),
      'sourceLabel': serializer.toJson<String>(sourceLabel),
      'url': serializer.toJson<String>(url),
      'filePath': serializer.toJson<String>(filePath),
      'status': serializer.toJson<String>(status),
      'error': serializer.toJson<String>(error),
      'totalBytes': serializer.toJson<int>(totalBytes),
      'downloadedBytes': serializer.toJson<int>(downloadedBytes),
      'etag': serializer.toJson<String>(etag),
      'supportsRange': serializer.toJson<bool>(supportsRange),
      'createdAt': serializer.toJson<int>(createdAt),
      'updatedAt': serializer.toJson<int>(updatedAt),
    };
  }

  DownloadTask copyWith({
    String? id,
    String? profileType,
    String? mediaId,
    String? title,
    String? posterUrl,
    String? sourceLabel,
    String? url,
    String? filePath,
    String? status,
    String? error,
    int? totalBytes,
    int? downloadedBytes,
    String? etag,
    bool? supportsRange,
    int? createdAt,
    int? updatedAt,
  }) => DownloadTask(
    id: id ?? this.id,
    profileType: profileType ?? this.profileType,
    mediaId: mediaId ?? this.mediaId,
    title: title ?? this.title,
    posterUrl: posterUrl ?? this.posterUrl,
    sourceLabel: sourceLabel ?? this.sourceLabel,
    url: url ?? this.url,
    filePath: filePath ?? this.filePath,
    status: status ?? this.status,
    error: error ?? this.error,
    totalBytes: totalBytes ?? this.totalBytes,
    downloadedBytes: downloadedBytes ?? this.downloadedBytes,
    etag: etag ?? this.etag,
    supportsRange: supportsRange ?? this.supportsRange,
    createdAt: createdAt ?? this.createdAt,
    updatedAt: updatedAt ?? this.updatedAt,
  );
  DownloadTask copyWithCompanion(DownloadTasksCompanion data) {
    return DownloadTask(
      id: data.id.present ? data.id.value : this.id,
      profileType: data.profileType.present
          ? data.profileType.value
          : this.profileType,
      mediaId: data.mediaId.present ? data.mediaId.value : this.mediaId,
      title: data.title.present ? data.title.value : this.title,
      posterUrl: data.posterUrl.present ? data.posterUrl.value : this.posterUrl,
      sourceLabel: data.sourceLabel.present
          ? data.sourceLabel.value
          : this.sourceLabel,
      url: data.url.present ? data.url.value : this.url,
      filePath: data.filePath.present ? data.filePath.value : this.filePath,
      status: data.status.present ? data.status.value : this.status,
      error: data.error.present ? data.error.value : this.error,
      totalBytes: data.totalBytes.present
          ? data.totalBytes.value
          : this.totalBytes,
      downloadedBytes: data.downloadedBytes.present
          ? data.downloadedBytes.value
          : this.downloadedBytes,
      etag: data.etag.present ? data.etag.value : this.etag,
      supportsRange: data.supportsRange.present
          ? data.supportsRange.value
          : this.supportsRange,
      createdAt: data.createdAt.present ? data.createdAt.value : this.createdAt,
      updatedAt: data.updatedAt.present ? data.updatedAt.value : this.updatedAt,
    );
  }

  @override
  String toString() {
    return (StringBuffer('DownloadTask(')
          ..write('id: $id, ')
          ..write('profileType: $profileType, ')
          ..write('mediaId: $mediaId, ')
          ..write('title: $title, ')
          ..write('posterUrl: $posterUrl, ')
          ..write('sourceLabel: $sourceLabel, ')
          ..write('url: $url, ')
          ..write('filePath: $filePath, ')
          ..write('status: $status, ')
          ..write('error: $error, ')
          ..write('totalBytes: $totalBytes, ')
          ..write('downloadedBytes: $downloadedBytes, ')
          ..write('etag: $etag, ')
          ..write('supportsRange: $supportsRange, ')
          ..write('createdAt: $createdAt, ')
          ..write('updatedAt: $updatedAt')
          ..write(')'))
        .toString();
  }

  @override
  int get hashCode => Object.hash(
    id,
    profileType,
    mediaId,
    title,
    posterUrl,
    sourceLabel,
    url,
    filePath,
    status,
    error,
    totalBytes,
    downloadedBytes,
    etag,
    supportsRange,
    createdAt,
    updatedAt,
  );
  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      (other is DownloadTask &&
          other.id == this.id &&
          other.profileType == this.profileType &&
          other.mediaId == this.mediaId &&
          other.title == this.title &&
          other.posterUrl == this.posterUrl &&
          other.sourceLabel == this.sourceLabel &&
          other.url == this.url &&
          other.filePath == this.filePath &&
          other.status == this.status &&
          other.error == this.error &&
          other.totalBytes == this.totalBytes &&
          other.downloadedBytes == this.downloadedBytes &&
          other.etag == this.etag &&
          other.supportsRange == this.supportsRange &&
          other.createdAt == this.createdAt &&
          other.updatedAt == this.updatedAt);
}

class DownloadTasksCompanion extends UpdateCompanion<DownloadTask> {
  final Value<String> id;
  final Value<String> profileType;
  final Value<String> mediaId;
  final Value<String> title;
  final Value<String> posterUrl;
  final Value<String> sourceLabel;
  final Value<String> url;
  final Value<String> filePath;
  final Value<String> status;
  final Value<String> error;
  final Value<int> totalBytes;
  final Value<int> downloadedBytes;
  final Value<String> etag;
  final Value<bool> supportsRange;
  final Value<int> createdAt;
  final Value<int> updatedAt;
  final Value<int> rowid;
  const DownloadTasksCompanion({
    this.id = const Value.absent(),
    this.profileType = const Value.absent(),
    this.mediaId = const Value.absent(),
    this.title = const Value.absent(),
    this.posterUrl = const Value.absent(),
    this.sourceLabel = const Value.absent(),
    this.url = const Value.absent(),
    this.filePath = const Value.absent(),
    this.status = const Value.absent(),
    this.error = const Value.absent(),
    this.totalBytes = const Value.absent(),
    this.downloadedBytes = const Value.absent(),
    this.etag = const Value.absent(),
    this.supportsRange = const Value.absent(),
    this.createdAt = const Value.absent(),
    this.updatedAt = const Value.absent(),
    this.rowid = const Value.absent(),
  });
  DownloadTasksCompanion.insert({
    required String id,
    required String profileType,
    required String mediaId,
    required String title,
    this.posterUrl = const Value.absent(),
    this.sourceLabel = const Value.absent(),
    required String url,
    required String filePath,
    this.status = const Value.absent(),
    this.error = const Value.absent(),
    this.totalBytes = const Value.absent(),
    this.downloadedBytes = const Value.absent(),
    this.etag = const Value.absent(),
    this.supportsRange = const Value.absent(),
    required int createdAt,
    required int updatedAt,
    this.rowid = const Value.absent(),
  }) : id = Value(id),
       profileType = Value(profileType),
       mediaId = Value(mediaId),
       title = Value(title),
       url = Value(url),
       filePath = Value(filePath),
       createdAt = Value(createdAt),
       updatedAt = Value(updatedAt);
  static Insertable<DownloadTask> custom({
    Expression<String>? id,
    Expression<String>? profileType,
    Expression<String>? mediaId,
    Expression<String>? title,
    Expression<String>? posterUrl,
    Expression<String>? sourceLabel,
    Expression<String>? url,
    Expression<String>? filePath,
    Expression<String>? status,
    Expression<String>? error,
    Expression<int>? totalBytes,
    Expression<int>? downloadedBytes,
    Expression<String>? etag,
    Expression<bool>? supportsRange,
    Expression<int>? createdAt,
    Expression<int>? updatedAt,
    Expression<int>? rowid,
  }) {
    return RawValuesInsertable({
      if (id != null) 'id': id,
      if (profileType != null) 'profile_type': profileType,
      if (mediaId != null) 'media_id': mediaId,
      if (title != null) 'title': title,
      if (posterUrl != null) 'poster_url': posterUrl,
      if (sourceLabel != null) 'source_label': sourceLabel,
      if (url != null) 'url': url,
      if (filePath != null) 'file_path': filePath,
      if (status != null) 'status': status,
      if (error != null) 'error': error,
      if (totalBytes != null) 'total_bytes': totalBytes,
      if (downloadedBytes != null) 'downloaded_bytes': downloadedBytes,
      if (etag != null) 'etag': etag,
      if (supportsRange != null) 'supports_range': supportsRange,
      if (createdAt != null) 'created_at': createdAt,
      if (updatedAt != null) 'updated_at': updatedAt,
      if (rowid != null) 'rowid': rowid,
    });
  }

  DownloadTasksCompanion copyWith({
    Value<String>? id,
    Value<String>? profileType,
    Value<String>? mediaId,
    Value<String>? title,
    Value<String>? posterUrl,
    Value<String>? sourceLabel,
    Value<String>? url,
    Value<String>? filePath,
    Value<String>? status,
    Value<String>? error,
    Value<int>? totalBytes,
    Value<int>? downloadedBytes,
    Value<String>? etag,
    Value<bool>? supportsRange,
    Value<int>? createdAt,
    Value<int>? updatedAt,
    Value<int>? rowid,
  }) {
    return DownloadTasksCompanion(
      id: id ?? this.id,
      profileType: profileType ?? this.profileType,
      mediaId: mediaId ?? this.mediaId,
      title: title ?? this.title,
      posterUrl: posterUrl ?? this.posterUrl,
      sourceLabel: sourceLabel ?? this.sourceLabel,
      url: url ?? this.url,
      filePath: filePath ?? this.filePath,
      status: status ?? this.status,
      error: error ?? this.error,
      totalBytes: totalBytes ?? this.totalBytes,
      downloadedBytes: downloadedBytes ?? this.downloadedBytes,
      etag: etag ?? this.etag,
      supportsRange: supportsRange ?? this.supportsRange,
      createdAt: createdAt ?? this.createdAt,
      updatedAt: updatedAt ?? this.updatedAt,
      rowid: rowid ?? this.rowid,
    );
  }

  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    if (id.present) {
      map['id'] = Variable<String>(id.value);
    }
    if (profileType.present) {
      map['profile_type'] = Variable<String>(profileType.value);
    }
    if (mediaId.present) {
      map['media_id'] = Variable<String>(mediaId.value);
    }
    if (title.present) {
      map['title'] = Variable<String>(title.value);
    }
    if (posterUrl.present) {
      map['poster_url'] = Variable<String>(posterUrl.value);
    }
    if (sourceLabel.present) {
      map['source_label'] = Variable<String>(sourceLabel.value);
    }
    if (url.present) {
      map['url'] = Variable<String>(url.value);
    }
    if (filePath.present) {
      map['file_path'] = Variable<String>(filePath.value);
    }
    if (status.present) {
      map['status'] = Variable<String>(status.value);
    }
    if (error.present) {
      map['error'] = Variable<String>(error.value);
    }
    if (totalBytes.present) {
      map['total_bytes'] = Variable<int>(totalBytes.value);
    }
    if (downloadedBytes.present) {
      map['downloaded_bytes'] = Variable<int>(downloadedBytes.value);
    }
    if (etag.present) {
      map['etag'] = Variable<String>(etag.value);
    }
    if (supportsRange.present) {
      map['supports_range'] = Variable<bool>(supportsRange.value);
    }
    if (createdAt.present) {
      map['created_at'] = Variable<int>(createdAt.value);
    }
    if (updatedAt.present) {
      map['updated_at'] = Variable<int>(updatedAt.value);
    }
    if (rowid.present) {
      map['rowid'] = Variable<int>(rowid.value);
    }
    return map;
  }

  @override
  String toString() {
    return (StringBuffer('DownloadTasksCompanion(')
          ..write('id: $id, ')
          ..write('profileType: $profileType, ')
          ..write('mediaId: $mediaId, ')
          ..write('title: $title, ')
          ..write('posterUrl: $posterUrl, ')
          ..write('sourceLabel: $sourceLabel, ')
          ..write('url: $url, ')
          ..write('filePath: $filePath, ')
          ..write('status: $status, ')
          ..write('error: $error, ')
          ..write('totalBytes: $totalBytes, ')
          ..write('downloadedBytes: $downloadedBytes, ')
          ..write('etag: $etag, ')
          ..write('supportsRange: $supportsRange, ')
          ..write('createdAt: $createdAt, ')
          ..write('updatedAt: $updatedAt, ')
          ..write('rowid: $rowid')
          ..write(')'))
        .toString();
  }
}

class $LocalizationCacheTable extends LocalizationCache
    with TableInfo<$LocalizationCacheTable, LocalizationCacheData> {
  @override
  final GeneratedDatabase attachedDatabase;
  final String? _alias;
  $LocalizationCacheTable(this.attachedDatabase, [this._alias]);
  static const VerificationMeta _cacheKeyMeta = const VerificationMeta(
    'cacheKey',
  );
  @override
  late final GeneratedColumn<String> cacheKey = GeneratedColumn<String>(
    'cache_key',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _imdbIdMeta = const VerificationMeta('imdbId');
  @override
  late final GeneratedColumn<String> imdbId = GeneratedColumn<String>(
    'imdb_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _titleMeta = const VerificationMeta('title');
  @override
  late final GeneratedColumn<String> title = GeneratedColumn<String>(
    'title',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _modeMeta = const VerificationMeta('mode');
  @override
  late final GeneratedColumn<String> mode = GeneratedColumn<String>(
    'mode',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _voiceMeta = const VerificationMeta('voice');
  @override
  late final GeneratedColumn<String> voice = GeneratedColumn<String>(
    'voice',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _speedMeta = const VerificationMeta('speed');
  @override
  late final GeneratedColumn<double> speed = GeneratedColumn<double>(
    'speed',
    aliasedName,
    false,
    type: DriftSqlType.double,
    requiredDuringInsert: false,
    defaultValue: const Constant(1),
  );
  static const VerificationMeta _subtitleUrlMeta = const VerificationMeta(
    'subtitleUrl',
  );
  @override
  late final GeneratedColumn<String> subtitleUrl = GeneratedColumn<String>(
    'subtitle_url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _audioUrlMeta = const VerificationMeta(
    'audioUrl',
  );
  @override
  late final GeneratedColumn<String> audioUrl = GeneratedColumn<String>(
    'audio_url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _voiceManifestUrlMeta = const VerificationMeta(
    'voiceManifestUrl',
  );
  @override
  late final GeneratedColumn<String> voiceManifestUrl = GeneratedColumn<String>(
    'voice_manifest_url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _voiceManifestMeta = const VerificationMeta(
    'voiceManifest',
  );
  @override
  late final GeneratedColumn<String> voiceManifest = GeneratedColumn<String>(
    'voice_manifest',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _voiceFormatMeta = const VerificationMeta(
    'voiceFormat',
  );
  @override
  late final GeneratedColumn<String> voiceFormat = GeneratedColumn<String>(
    'voice_format',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _voiceCuesMeta = const VerificationMeta(
    'voiceCues',
  );
  @override
  late final GeneratedColumn<int> voiceCues = GeneratedColumn<int>(
    'voice_cues',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(0),
  );
  static const VerificationMeta _degradedMeta = const VerificationMeta(
    'degraded',
  );
  @override
  late final GeneratedColumn<bool> degraded = GeneratedColumn<bool>(
    'degraded',
    aliasedName,
    false,
    type: DriftSqlType.bool,
    requiredDuringInsert: false,
    defaultConstraints: GeneratedColumn.constraintIsAlways(
      'CHECK ("degraded" IN (0, 1))',
    ),
    defaultValue: const Constant(false),
  );
  static const VerificationMeta _degradedReasonMeta = const VerificationMeta(
    'degradedReason',
  );
  @override
  late final GeneratedColumn<String> degradedReason = GeneratedColumn<String>(
    'degraded_reason',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _createdAtMeta = const VerificationMeta(
    'createdAt',
  );
  @override
  late final GeneratedColumn<int> createdAt = GeneratedColumn<int>(
    'created_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _updatedAtMeta = const VerificationMeta(
    'updatedAt',
  );
  @override
  late final GeneratedColumn<int> updatedAt = GeneratedColumn<int>(
    'updated_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _lastUsedAtMeta = const VerificationMeta(
    'lastUsedAt',
  );
  @override
  late final GeneratedColumn<int> lastUsedAt = GeneratedColumn<int>(
    'last_used_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _artifactVersionMeta = const VerificationMeta(
    'artifactVersion',
  );
  @override
  late final GeneratedColumn<int> artifactVersion = GeneratedColumn<int>(
    'artifact_version',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(1),
  );
  @override
  List<GeneratedColumn> get $columns => [
    cacheKey,
    imdbId,
    title,
    mode,
    voice,
    speed,
    subtitleUrl,
    audioUrl,
    voiceManifestUrl,
    voiceManifest,
    voiceFormat,
    voiceCues,
    degraded,
    degradedReason,
    createdAt,
    updatedAt,
    lastUsedAt,
    artifactVersion,
  ];
  @override
  String get aliasedName => _alias ?? actualTableName;
  @override
  String get actualTableName => $name;
  static const String $name = 'localization_cache';
  @override
  VerificationContext validateIntegrity(
    Insertable<LocalizationCacheData> instance, {
    bool isInserting = false,
  }) {
    final context = VerificationContext();
    final data = instance.toColumns(true);
    if (data.containsKey('cache_key')) {
      context.handle(
        _cacheKeyMeta,
        cacheKey.isAcceptableOrUnknown(data['cache_key']!, _cacheKeyMeta),
      );
    } else if (isInserting) {
      context.missing(_cacheKeyMeta);
    }
    if (data.containsKey('imdb_id')) {
      context.handle(
        _imdbIdMeta,
        imdbId.isAcceptableOrUnknown(data['imdb_id']!, _imdbIdMeta),
      );
    }
    if (data.containsKey('title')) {
      context.handle(
        _titleMeta,
        title.isAcceptableOrUnknown(data['title']!, _titleMeta),
      );
    }
    if (data.containsKey('mode')) {
      context.handle(
        _modeMeta,
        mode.isAcceptableOrUnknown(data['mode']!, _modeMeta),
      );
    } else if (isInserting) {
      context.missing(_modeMeta);
    }
    if (data.containsKey('voice')) {
      context.handle(
        _voiceMeta,
        voice.isAcceptableOrUnknown(data['voice']!, _voiceMeta),
      );
    }
    if (data.containsKey('speed')) {
      context.handle(
        _speedMeta,
        speed.isAcceptableOrUnknown(data['speed']!, _speedMeta),
      );
    }
    if (data.containsKey('subtitle_url')) {
      context.handle(
        _subtitleUrlMeta,
        subtitleUrl.isAcceptableOrUnknown(
          data['subtitle_url']!,
          _subtitleUrlMeta,
        ),
      );
    }
    if (data.containsKey('audio_url')) {
      context.handle(
        _audioUrlMeta,
        audioUrl.isAcceptableOrUnknown(data['audio_url']!, _audioUrlMeta),
      );
    }
    if (data.containsKey('voice_manifest_url')) {
      context.handle(
        _voiceManifestUrlMeta,
        voiceManifestUrl.isAcceptableOrUnknown(
          data['voice_manifest_url']!,
          _voiceManifestUrlMeta,
        ),
      );
    }
    if (data.containsKey('voice_manifest')) {
      context.handle(
        _voiceManifestMeta,
        voiceManifest.isAcceptableOrUnknown(
          data['voice_manifest']!,
          _voiceManifestMeta,
        ),
      );
    }
    if (data.containsKey('voice_format')) {
      context.handle(
        _voiceFormatMeta,
        voiceFormat.isAcceptableOrUnknown(
          data['voice_format']!,
          _voiceFormatMeta,
        ),
      );
    }
    if (data.containsKey('voice_cues')) {
      context.handle(
        _voiceCuesMeta,
        voiceCues.isAcceptableOrUnknown(data['voice_cues']!, _voiceCuesMeta),
      );
    }
    if (data.containsKey('degraded')) {
      context.handle(
        _degradedMeta,
        degraded.isAcceptableOrUnknown(data['degraded']!, _degradedMeta),
      );
    }
    if (data.containsKey('degraded_reason')) {
      context.handle(
        _degradedReasonMeta,
        degradedReason.isAcceptableOrUnknown(
          data['degraded_reason']!,
          _degradedReasonMeta,
        ),
      );
    }
    if (data.containsKey('created_at')) {
      context.handle(
        _createdAtMeta,
        createdAt.isAcceptableOrUnknown(data['created_at']!, _createdAtMeta),
      );
    } else if (isInserting) {
      context.missing(_createdAtMeta);
    }
    if (data.containsKey('updated_at')) {
      context.handle(
        _updatedAtMeta,
        updatedAt.isAcceptableOrUnknown(data['updated_at']!, _updatedAtMeta),
      );
    } else if (isInserting) {
      context.missing(_updatedAtMeta);
    }
    if (data.containsKey('last_used_at')) {
      context.handle(
        _lastUsedAtMeta,
        lastUsedAt.isAcceptableOrUnknown(
          data['last_used_at']!,
          _lastUsedAtMeta,
        ),
      );
    } else if (isInserting) {
      context.missing(_lastUsedAtMeta);
    }
    if (data.containsKey('artifact_version')) {
      context.handle(
        _artifactVersionMeta,
        artifactVersion.isAcceptableOrUnknown(
          data['artifact_version']!,
          _artifactVersionMeta,
        ),
      );
    }
    return context;
  }

  @override
  Set<GeneratedColumn> get $primaryKey => {cacheKey};
  @override
  LocalizationCacheData map(Map<String, dynamic> data, {String? tablePrefix}) {
    final effectivePrefix = tablePrefix != null ? '$tablePrefix.' : '';
    return LocalizationCacheData(
      cacheKey: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}cache_key'],
      )!,
      imdbId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}imdb_id'],
      )!,
      title: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}title'],
      )!,
      mode: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}mode'],
      )!,
      voice: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}voice'],
      )!,
      speed: attachedDatabase.typeMapping.read(
        DriftSqlType.double,
        data['${effectivePrefix}speed'],
      )!,
      subtitleUrl: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}subtitle_url'],
      )!,
      audioUrl: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}audio_url'],
      )!,
      voiceManifestUrl: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}voice_manifest_url'],
      )!,
      voiceManifest: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}voice_manifest'],
      )!,
      voiceFormat: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}voice_format'],
      )!,
      voiceCues: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}voice_cues'],
      )!,
      degraded: attachedDatabase.typeMapping.read(
        DriftSqlType.bool,
        data['${effectivePrefix}degraded'],
      )!,
      degradedReason: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}degraded_reason'],
      )!,
      createdAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}created_at'],
      )!,
      updatedAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}updated_at'],
      )!,
      lastUsedAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}last_used_at'],
      )!,
      artifactVersion: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}artifact_version'],
      )!,
    );
  }

  @override
  $LocalizationCacheTable createAlias(String alias) {
    return $LocalizationCacheTable(attachedDatabase, alias);
  }
}

class LocalizationCacheData extends DataClass
    implements Insertable<LocalizationCacheData> {
  final String cacheKey;
  final String imdbId;
  final String title;
  final String mode;
  final String voice;
  final double speed;
  final String subtitleUrl;
  final String audioUrl;
  final String voiceManifestUrl;
  final String voiceManifest;
  final String voiceFormat;
  final int voiceCues;
  final bool degraded;
  final String degradedReason;
  final int createdAt;
  final int updatedAt;
  final int lastUsedAt;
  final int artifactVersion;
  const LocalizationCacheData({
    required this.cacheKey,
    required this.imdbId,
    required this.title,
    required this.mode,
    required this.voice,
    required this.speed,
    required this.subtitleUrl,
    required this.audioUrl,
    required this.voiceManifestUrl,
    required this.voiceManifest,
    required this.voiceFormat,
    required this.voiceCues,
    required this.degraded,
    required this.degradedReason,
    required this.createdAt,
    required this.updatedAt,
    required this.lastUsedAt,
    required this.artifactVersion,
  });
  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    map['cache_key'] = Variable<String>(cacheKey);
    map['imdb_id'] = Variable<String>(imdbId);
    map['title'] = Variable<String>(title);
    map['mode'] = Variable<String>(mode);
    map['voice'] = Variable<String>(voice);
    map['speed'] = Variable<double>(speed);
    map['subtitle_url'] = Variable<String>(subtitleUrl);
    map['audio_url'] = Variable<String>(audioUrl);
    map['voice_manifest_url'] = Variable<String>(voiceManifestUrl);
    map['voice_manifest'] = Variable<String>(voiceManifest);
    map['voice_format'] = Variable<String>(voiceFormat);
    map['voice_cues'] = Variable<int>(voiceCues);
    map['degraded'] = Variable<bool>(degraded);
    map['degraded_reason'] = Variable<String>(degradedReason);
    map['created_at'] = Variable<int>(createdAt);
    map['updated_at'] = Variable<int>(updatedAt);
    map['last_used_at'] = Variable<int>(lastUsedAt);
    map['artifact_version'] = Variable<int>(artifactVersion);
    return map;
  }

  LocalizationCacheCompanion toCompanion(bool nullToAbsent) {
    return LocalizationCacheCompanion(
      cacheKey: Value(cacheKey),
      imdbId: Value(imdbId),
      title: Value(title),
      mode: Value(mode),
      voice: Value(voice),
      speed: Value(speed),
      subtitleUrl: Value(subtitleUrl),
      audioUrl: Value(audioUrl),
      voiceManifestUrl: Value(voiceManifestUrl),
      voiceManifest: Value(voiceManifest),
      voiceFormat: Value(voiceFormat),
      voiceCues: Value(voiceCues),
      degraded: Value(degraded),
      degradedReason: Value(degradedReason),
      createdAt: Value(createdAt),
      updatedAt: Value(updatedAt),
      lastUsedAt: Value(lastUsedAt),
      artifactVersion: Value(artifactVersion),
    );
  }

  factory LocalizationCacheData.fromJson(
    Map<String, dynamic> json, {
    ValueSerializer? serializer,
  }) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return LocalizationCacheData(
      cacheKey: serializer.fromJson<String>(json['cacheKey']),
      imdbId: serializer.fromJson<String>(json['imdbId']),
      title: serializer.fromJson<String>(json['title']),
      mode: serializer.fromJson<String>(json['mode']),
      voice: serializer.fromJson<String>(json['voice']),
      speed: serializer.fromJson<double>(json['speed']),
      subtitleUrl: serializer.fromJson<String>(json['subtitleUrl']),
      audioUrl: serializer.fromJson<String>(json['audioUrl']),
      voiceManifestUrl: serializer.fromJson<String>(json['voiceManifestUrl']),
      voiceManifest: serializer.fromJson<String>(json['voiceManifest']),
      voiceFormat: serializer.fromJson<String>(json['voiceFormat']),
      voiceCues: serializer.fromJson<int>(json['voiceCues']),
      degraded: serializer.fromJson<bool>(json['degraded']),
      degradedReason: serializer.fromJson<String>(json['degradedReason']),
      createdAt: serializer.fromJson<int>(json['createdAt']),
      updatedAt: serializer.fromJson<int>(json['updatedAt']),
      lastUsedAt: serializer.fromJson<int>(json['lastUsedAt']),
      artifactVersion: serializer.fromJson<int>(json['artifactVersion']),
    );
  }
  @override
  Map<String, dynamic> toJson({ValueSerializer? serializer}) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return <String, dynamic>{
      'cacheKey': serializer.toJson<String>(cacheKey),
      'imdbId': serializer.toJson<String>(imdbId),
      'title': serializer.toJson<String>(title),
      'mode': serializer.toJson<String>(mode),
      'voice': serializer.toJson<String>(voice),
      'speed': serializer.toJson<double>(speed),
      'subtitleUrl': serializer.toJson<String>(subtitleUrl),
      'audioUrl': serializer.toJson<String>(audioUrl),
      'voiceManifestUrl': serializer.toJson<String>(voiceManifestUrl),
      'voiceManifest': serializer.toJson<String>(voiceManifest),
      'voiceFormat': serializer.toJson<String>(voiceFormat),
      'voiceCues': serializer.toJson<int>(voiceCues),
      'degraded': serializer.toJson<bool>(degraded),
      'degradedReason': serializer.toJson<String>(degradedReason),
      'createdAt': serializer.toJson<int>(createdAt),
      'updatedAt': serializer.toJson<int>(updatedAt),
      'lastUsedAt': serializer.toJson<int>(lastUsedAt),
      'artifactVersion': serializer.toJson<int>(artifactVersion),
    };
  }

  LocalizationCacheData copyWith({
    String? cacheKey,
    String? imdbId,
    String? title,
    String? mode,
    String? voice,
    double? speed,
    String? subtitleUrl,
    String? audioUrl,
    String? voiceManifestUrl,
    String? voiceManifest,
    String? voiceFormat,
    int? voiceCues,
    bool? degraded,
    String? degradedReason,
    int? createdAt,
    int? updatedAt,
    int? lastUsedAt,
    int? artifactVersion,
  }) => LocalizationCacheData(
    cacheKey: cacheKey ?? this.cacheKey,
    imdbId: imdbId ?? this.imdbId,
    title: title ?? this.title,
    mode: mode ?? this.mode,
    voice: voice ?? this.voice,
    speed: speed ?? this.speed,
    subtitleUrl: subtitleUrl ?? this.subtitleUrl,
    audioUrl: audioUrl ?? this.audioUrl,
    voiceManifestUrl: voiceManifestUrl ?? this.voiceManifestUrl,
    voiceManifest: voiceManifest ?? this.voiceManifest,
    voiceFormat: voiceFormat ?? this.voiceFormat,
    voiceCues: voiceCues ?? this.voiceCues,
    degraded: degraded ?? this.degraded,
    degradedReason: degradedReason ?? this.degradedReason,
    createdAt: createdAt ?? this.createdAt,
    updatedAt: updatedAt ?? this.updatedAt,
    lastUsedAt: lastUsedAt ?? this.lastUsedAt,
    artifactVersion: artifactVersion ?? this.artifactVersion,
  );
  LocalizationCacheData copyWithCompanion(LocalizationCacheCompanion data) {
    return LocalizationCacheData(
      cacheKey: data.cacheKey.present ? data.cacheKey.value : this.cacheKey,
      imdbId: data.imdbId.present ? data.imdbId.value : this.imdbId,
      title: data.title.present ? data.title.value : this.title,
      mode: data.mode.present ? data.mode.value : this.mode,
      voice: data.voice.present ? data.voice.value : this.voice,
      speed: data.speed.present ? data.speed.value : this.speed,
      subtitleUrl: data.subtitleUrl.present
          ? data.subtitleUrl.value
          : this.subtitleUrl,
      audioUrl: data.audioUrl.present ? data.audioUrl.value : this.audioUrl,
      voiceManifestUrl: data.voiceManifestUrl.present
          ? data.voiceManifestUrl.value
          : this.voiceManifestUrl,
      voiceManifest: data.voiceManifest.present
          ? data.voiceManifest.value
          : this.voiceManifest,
      voiceFormat: data.voiceFormat.present
          ? data.voiceFormat.value
          : this.voiceFormat,
      voiceCues: data.voiceCues.present ? data.voiceCues.value : this.voiceCues,
      degraded: data.degraded.present ? data.degraded.value : this.degraded,
      degradedReason: data.degradedReason.present
          ? data.degradedReason.value
          : this.degradedReason,
      createdAt: data.createdAt.present ? data.createdAt.value : this.createdAt,
      updatedAt: data.updatedAt.present ? data.updatedAt.value : this.updatedAt,
      lastUsedAt: data.lastUsedAt.present
          ? data.lastUsedAt.value
          : this.lastUsedAt,
      artifactVersion: data.artifactVersion.present
          ? data.artifactVersion.value
          : this.artifactVersion,
    );
  }

  @override
  String toString() {
    return (StringBuffer('LocalizationCacheData(')
          ..write('cacheKey: $cacheKey, ')
          ..write('imdbId: $imdbId, ')
          ..write('title: $title, ')
          ..write('mode: $mode, ')
          ..write('voice: $voice, ')
          ..write('speed: $speed, ')
          ..write('subtitleUrl: $subtitleUrl, ')
          ..write('audioUrl: $audioUrl, ')
          ..write('voiceManifestUrl: $voiceManifestUrl, ')
          ..write('voiceManifest: $voiceManifest, ')
          ..write('voiceFormat: $voiceFormat, ')
          ..write('voiceCues: $voiceCues, ')
          ..write('degraded: $degraded, ')
          ..write('degradedReason: $degradedReason, ')
          ..write('createdAt: $createdAt, ')
          ..write('updatedAt: $updatedAt, ')
          ..write('lastUsedAt: $lastUsedAt, ')
          ..write('artifactVersion: $artifactVersion')
          ..write(')'))
        .toString();
  }

  @override
  int get hashCode => Object.hash(
    cacheKey,
    imdbId,
    title,
    mode,
    voice,
    speed,
    subtitleUrl,
    audioUrl,
    voiceManifestUrl,
    voiceManifest,
    voiceFormat,
    voiceCues,
    degraded,
    degradedReason,
    createdAt,
    updatedAt,
    lastUsedAt,
    artifactVersion,
  );
  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      (other is LocalizationCacheData &&
          other.cacheKey == this.cacheKey &&
          other.imdbId == this.imdbId &&
          other.title == this.title &&
          other.mode == this.mode &&
          other.voice == this.voice &&
          other.speed == this.speed &&
          other.subtitleUrl == this.subtitleUrl &&
          other.audioUrl == this.audioUrl &&
          other.voiceManifestUrl == this.voiceManifestUrl &&
          other.voiceManifest == this.voiceManifest &&
          other.voiceFormat == this.voiceFormat &&
          other.voiceCues == this.voiceCues &&
          other.degraded == this.degraded &&
          other.degradedReason == this.degradedReason &&
          other.createdAt == this.createdAt &&
          other.updatedAt == this.updatedAt &&
          other.lastUsedAt == this.lastUsedAt &&
          other.artifactVersion == this.artifactVersion);
}

class LocalizationCacheCompanion
    extends UpdateCompanion<LocalizationCacheData> {
  final Value<String> cacheKey;
  final Value<String> imdbId;
  final Value<String> title;
  final Value<String> mode;
  final Value<String> voice;
  final Value<double> speed;
  final Value<String> subtitleUrl;
  final Value<String> audioUrl;
  final Value<String> voiceManifestUrl;
  final Value<String> voiceManifest;
  final Value<String> voiceFormat;
  final Value<int> voiceCues;
  final Value<bool> degraded;
  final Value<String> degradedReason;
  final Value<int> createdAt;
  final Value<int> updatedAt;
  final Value<int> lastUsedAt;
  final Value<int> artifactVersion;
  final Value<int> rowid;
  const LocalizationCacheCompanion({
    this.cacheKey = const Value.absent(),
    this.imdbId = const Value.absent(),
    this.title = const Value.absent(),
    this.mode = const Value.absent(),
    this.voice = const Value.absent(),
    this.speed = const Value.absent(),
    this.subtitleUrl = const Value.absent(),
    this.audioUrl = const Value.absent(),
    this.voiceManifestUrl = const Value.absent(),
    this.voiceManifest = const Value.absent(),
    this.voiceFormat = const Value.absent(),
    this.voiceCues = const Value.absent(),
    this.degraded = const Value.absent(),
    this.degradedReason = const Value.absent(),
    this.createdAt = const Value.absent(),
    this.updatedAt = const Value.absent(),
    this.lastUsedAt = const Value.absent(),
    this.artifactVersion = const Value.absent(),
    this.rowid = const Value.absent(),
  });
  LocalizationCacheCompanion.insert({
    required String cacheKey,
    this.imdbId = const Value.absent(),
    this.title = const Value.absent(),
    required String mode,
    this.voice = const Value.absent(),
    this.speed = const Value.absent(),
    this.subtitleUrl = const Value.absent(),
    this.audioUrl = const Value.absent(),
    this.voiceManifestUrl = const Value.absent(),
    this.voiceManifest = const Value.absent(),
    this.voiceFormat = const Value.absent(),
    this.voiceCues = const Value.absent(),
    this.degraded = const Value.absent(),
    this.degradedReason = const Value.absent(),
    required int createdAt,
    required int updatedAt,
    required int lastUsedAt,
    this.artifactVersion = const Value.absent(),
    this.rowid = const Value.absent(),
  }) : cacheKey = Value(cacheKey),
       mode = Value(mode),
       createdAt = Value(createdAt),
       updatedAt = Value(updatedAt),
       lastUsedAt = Value(lastUsedAt);
  static Insertable<LocalizationCacheData> custom({
    Expression<String>? cacheKey,
    Expression<String>? imdbId,
    Expression<String>? title,
    Expression<String>? mode,
    Expression<String>? voice,
    Expression<double>? speed,
    Expression<String>? subtitleUrl,
    Expression<String>? audioUrl,
    Expression<String>? voiceManifestUrl,
    Expression<String>? voiceManifest,
    Expression<String>? voiceFormat,
    Expression<int>? voiceCues,
    Expression<bool>? degraded,
    Expression<String>? degradedReason,
    Expression<int>? createdAt,
    Expression<int>? updatedAt,
    Expression<int>? lastUsedAt,
    Expression<int>? artifactVersion,
    Expression<int>? rowid,
  }) {
    return RawValuesInsertable({
      if (cacheKey != null) 'cache_key': cacheKey,
      if (imdbId != null) 'imdb_id': imdbId,
      if (title != null) 'title': title,
      if (mode != null) 'mode': mode,
      if (voice != null) 'voice': voice,
      if (speed != null) 'speed': speed,
      if (subtitleUrl != null) 'subtitle_url': subtitleUrl,
      if (audioUrl != null) 'audio_url': audioUrl,
      if (voiceManifestUrl != null) 'voice_manifest_url': voiceManifestUrl,
      if (voiceManifest != null) 'voice_manifest': voiceManifest,
      if (voiceFormat != null) 'voice_format': voiceFormat,
      if (voiceCues != null) 'voice_cues': voiceCues,
      if (degraded != null) 'degraded': degraded,
      if (degradedReason != null) 'degraded_reason': degradedReason,
      if (createdAt != null) 'created_at': createdAt,
      if (updatedAt != null) 'updated_at': updatedAt,
      if (lastUsedAt != null) 'last_used_at': lastUsedAt,
      if (artifactVersion != null) 'artifact_version': artifactVersion,
      if (rowid != null) 'rowid': rowid,
    });
  }

  LocalizationCacheCompanion copyWith({
    Value<String>? cacheKey,
    Value<String>? imdbId,
    Value<String>? title,
    Value<String>? mode,
    Value<String>? voice,
    Value<double>? speed,
    Value<String>? subtitleUrl,
    Value<String>? audioUrl,
    Value<String>? voiceManifestUrl,
    Value<String>? voiceManifest,
    Value<String>? voiceFormat,
    Value<int>? voiceCues,
    Value<bool>? degraded,
    Value<String>? degradedReason,
    Value<int>? createdAt,
    Value<int>? updatedAt,
    Value<int>? lastUsedAt,
    Value<int>? artifactVersion,
    Value<int>? rowid,
  }) {
    return LocalizationCacheCompanion(
      cacheKey: cacheKey ?? this.cacheKey,
      imdbId: imdbId ?? this.imdbId,
      title: title ?? this.title,
      mode: mode ?? this.mode,
      voice: voice ?? this.voice,
      speed: speed ?? this.speed,
      subtitleUrl: subtitleUrl ?? this.subtitleUrl,
      audioUrl: audioUrl ?? this.audioUrl,
      voiceManifestUrl: voiceManifestUrl ?? this.voiceManifestUrl,
      voiceManifest: voiceManifest ?? this.voiceManifest,
      voiceFormat: voiceFormat ?? this.voiceFormat,
      voiceCues: voiceCues ?? this.voiceCues,
      degraded: degraded ?? this.degraded,
      degradedReason: degradedReason ?? this.degradedReason,
      createdAt: createdAt ?? this.createdAt,
      updatedAt: updatedAt ?? this.updatedAt,
      lastUsedAt: lastUsedAt ?? this.lastUsedAt,
      artifactVersion: artifactVersion ?? this.artifactVersion,
      rowid: rowid ?? this.rowid,
    );
  }

  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    if (cacheKey.present) {
      map['cache_key'] = Variable<String>(cacheKey.value);
    }
    if (imdbId.present) {
      map['imdb_id'] = Variable<String>(imdbId.value);
    }
    if (title.present) {
      map['title'] = Variable<String>(title.value);
    }
    if (mode.present) {
      map['mode'] = Variable<String>(mode.value);
    }
    if (voice.present) {
      map['voice'] = Variable<String>(voice.value);
    }
    if (speed.present) {
      map['speed'] = Variable<double>(speed.value);
    }
    if (subtitleUrl.present) {
      map['subtitle_url'] = Variable<String>(subtitleUrl.value);
    }
    if (audioUrl.present) {
      map['audio_url'] = Variable<String>(audioUrl.value);
    }
    if (voiceManifestUrl.present) {
      map['voice_manifest_url'] = Variable<String>(voiceManifestUrl.value);
    }
    if (voiceManifest.present) {
      map['voice_manifest'] = Variable<String>(voiceManifest.value);
    }
    if (voiceFormat.present) {
      map['voice_format'] = Variable<String>(voiceFormat.value);
    }
    if (voiceCues.present) {
      map['voice_cues'] = Variable<int>(voiceCues.value);
    }
    if (degraded.present) {
      map['degraded'] = Variable<bool>(degraded.value);
    }
    if (degradedReason.present) {
      map['degraded_reason'] = Variable<String>(degradedReason.value);
    }
    if (createdAt.present) {
      map['created_at'] = Variable<int>(createdAt.value);
    }
    if (updatedAt.present) {
      map['updated_at'] = Variable<int>(updatedAt.value);
    }
    if (lastUsedAt.present) {
      map['last_used_at'] = Variable<int>(lastUsedAt.value);
    }
    if (artifactVersion.present) {
      map['artifact_version'] = Variable<int>(artifactVersion.value);
    }
    if (rowid.present) {
      map['rowid'] = Variable<int>(rowid.value);
    }
    return map;
  }

  @override
  String toString() {
    return (StringBuffer('LocalizationCacheCompanion(')
          ..write('cacheKey: $cacheKey, ')
          ..write('imdbId: $imdbId, ')
          ..write('title: $title, ')
          ..write('mode: $mode, ')
          ..write('voice: $voice, ')
          ..write('speed: $speed, ')
          ..write('subtitleUrl: $subtitleUrl, ')
          ..write('audioUrl: $audioUrl, ')
          ..write('voiceManifestUrl: $voiceManifestUrl, ')
          ..write('voiceManifest: $voiceManifest, ')
          ..write('voiceFormat: $voiceFormat, ')
          ..write('voiceCues: $voiceCues, ')
          ..write('degraded: $degraded, ')
          ..write('degradedReason: $degradedReason, ')
          ..write('createdAt: $createdAt, ')
          ..write('updatedAt: $updatedAt, ')
          ..write('lastUsedAt: $lastUsedAt, ')
          ..write('artifactVersion: $artifactVersion, ')
          ..write('rowid: $rowid')
          ..write(')'))
        .toString();
  }
}

class $LocalizationClipsTable extends LocalizationClips
    with TableInfo<$LocalizationClipsTable, LocalizationClip> {
  @override
  final GeneratedDatabase attachedDatabase;
  final String? _alias;
  $LocalizationClipsTable(this.attachedDatabase, [this._alias]);
  static const VerificationMeta _cacheKeyMeta = const VerificationMeta(
    'cacheKey',
  );
  @override
  late final GeneratedColumn<String> cacheKey = GeneratedColumn<String>(
    'cache_key',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _clipNameMeta = const VerificationMeta(
    'clipName',
  );
  @override
  late final GeneratedColumn<String> clipName = GeneratedColumn<String>(
    'clip_name',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _localPathMeta = const VerificationMeta(
    'localPath',
  );
  @override
  late final GeneratedColumn<String> localPath = GeneratedColumn<String>(
    'local_path',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _dataMeta = const VerificationMeta('data');
  @override
  late final GeneratedColumn<Uint8List> data = GeneratedColumn<Uint8List>(
    'data',
    aliasedName,
    true,
    type: DriftSqlType.blob,
    requiredDuringInsert: false,
  );
  static const VerificationMeta _sizeBytesMeta = const VerificationMeta(
    'sizeBytes',
  );
  @override
  late final GeneratedColumn<int> sizeBytes = GeneratedColumn<int>(
    'size_bytes',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(0),
  );
  static const VerificationMeta _updatedAtMeta = const VerificationMeta(
    'updatedAt',
  );
  @override
  late final GeneratedColumn<int> updatedAt = GeneratedColumn<int>(
    'updated_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  @override
  List<GeneratedColumn> get $columns => [
    cacheKey,
    clipName,
    localPath,
    data,
    sizeBytes,
    updatedAt,
  ];
  @override
  String get aliasedName => _alias ?? actualTableName;
  @override
  String get actualTableName => $name;
  static const String $name = 'localization_clips';
  @override
  VerificationContext validateIntegrity(
    Insertable<LocalizationClip> instance, {
    bool isInserting = false,
  }) {
    final context = VerificationContext();
    final data = instance.toColumns(true);
    if (data.containsKey('cache_key')) {
      context.handle(
        _cacheKeyMeta,
        cacheKey.isAcceptableOrUnknown(data['cache_key']!, _cacheKeyMeta),
      );
    } else if (isInserting) {
      context.missing(_cacheKeyMeta);
    }
    if (data.containsKey('clip_name')) {
      context.handle(
        _clipNameMeta,
        clipName.isAcceptableOrUnknown(data['clip_name']!, _clipNameMeta),
      );
    } else if (isInserting) {
      context.missing(_clipNameMeta);
    }
    if (data.containsKey('local_path')) {
      context.handle(
        _localPathMeta,
        localPath.isAcceptableOrUnknown(data['local_path']!, _localPathMeta),
      );
    }
    if (data.containsKey('data')) {
      context.handle(
        _dataMeta,
        this.data.isAcceptableOrUnknown(data['data']!, _dataMeta),
      );
    }
    if (data.containsKey('size_bytes')) {
      context.handle(
        _sizeBytesMeta,
        sizeBytes.isAcceptableOrUnknown(data['size_bytes']!, _sizeBytesMeta),
      );
    }
    if (data.containsKey('updated_at')) {
      context.handle(
        _updatedAtMeta,
        updatedAt.isAcceptableOrUnknown(data['updated_at']!, _updatedAtMeta),
      );
    } else if (isInserting) {
      context.missing(_updatedAtMeta);
    }
    return context;
  }

  @override
  Set<GeneratedColumn> get $primaryKey => {cacheKey, clipName};
  @override
  LocalizationClip map(Map<String, dynamic> data, {String? tablePrefix}) {
    final effectivePrefix = tablePrefix != null ? '$tablePrefix.' : '';
    return LocalizationClip(
      cacheKey: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}cache_key'],
      )!,
      clipName: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}clip_name'],
      )!,
      localPath: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}local_path'],
      )!,
      data: attachedDatabase.typeMapping.read(
        DriftSqlType.blob,
        data['${effectivePrefix}data'],
      ),
      sizeBytes: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}size_bytes'],
      )!,
      updatedAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}updated_at'],
      )!,
    );
  }

  @override
  $LocalizationClipsTable createAlias(String alias) {
    return $LocalizationClipsTable(attachedDatabase, alias);
  }
}

class LocalizationClip extends DataClass
    implements Insertable<LocalizationClip> {
  final String cacheKey;
  final String clipName;
  final String localPath;
  final Uint8List? data;
  final int sizeBytes;
  final int updatedAt;
  const LocalizationClip({
    required this.cacheKey,
    required this.clipName,
    required this.localPath,
    this.data,
    required this.sizeBytes,
    required this.updatedAt,
  });
  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    map['cache_key'] = Variable<String>(cacheKey);
    map['clip_name'] = Variable<String>(clipName);
    map['local_path'] = Variable<String>(localPath);
    if (!nullToAbsent || data != null) {
      map['data'] = Variable<Uint8List>(data);
    }
    map['size_bytes'] = Variable<int>(sizeBytes);
    map['updated_at'] = Variable<int>(updatedAt);
    return map;
  }

  LocalizationClipsCompanion toCompanion(bool nullToAbsent) {
    return LocalizationClipsCompanion(
      cacheKey: Value(cacheKey),
      clipName: Value(clipName),
      localPath: Value(localPath),
      data: data == null && nullToAbsent ? const Value.absent() : Value(data),
      sizeBytes: Value(sizeBytes),
      updatedAt: Value(updatedAt),
    );
  }

  factory LocalizationClip.fromJson(
    Map<String, dynamic> json, {
    ValueSerializer? serializer,
  }) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return LocalizationClip(
      cacheKey: serializer.fromJson<String>(json['cacheKey']),
      clipName: serializer.fromJson<String>(json['clipName']),
      localPath: serializer.fromJson<String>(json['localPath']),
      data: serializer.fromJson<Uint8List?>(json['data']),
      sizeBytes: serializer.fromJson<int>(json['sizeBytes']),
      updatedAt: serializer.fromJson<int>(json['updatedAt']),
    );
  }
  @override
  Map<String, dynamic> toJson({ValueSerializer? serializer}) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return <String, dynamic>{
      'cacheKey': serializer.toJson<String>(cacheKey),
      'clipName': serializer.toJson<String>(clipName),
      'localPath': serializer.toJson<String>(localPath),
      'data': serializer.toJson<Uint8List?>(data),
      'sizeBytes': serializer.toJson<int>(sizeBytes),
      'updatedAt': serializer.toJson<int>(updatedAt),
    };
  }

  LocalizationClip copyWith({
    String? cacheKey,
    String? clipName,
    String? localPath,
    Value<Uint8List?> data = const Value.absent(),
    int? sizeBytes,
    int? updatedAt,
  }) => LocalizationClip(
    cacheKey: cacheKey ?? this.cacheKey,
    clipName: clipName ?? this.clipName,
    localPath: localPath ?? this.localPath,
    data: data.present ? data.value : this.data,
    sizeBytes: sizeBytes ?? this.sizeBytes,
    updatedAt: updatedAt ?? this.updatedAt,
  );
  LocalizationClip copyWithCompanion(LocalizationClipsCompanion data) {
    return LocalizationClip(
      cacheKey: data.cacheKey.present ? data.cacheKey.value : this.cacheKey,
      clipName: data.clipName.present ? data.clipName.value : this.clipName,
      localPath: data.localPath.present ? data.localPath.value : this.localPath,
      data: data.data.present ? data.data.value : this.data,
      sizeBytes: data.sizeBytes.present ? data.sizeBytes.value : this.sizeBytes,
      updatedAt: data.updatedAt.present ? data.updatedAt.value : this.updatedAt,
    );
  }

  @override
  String toString() {
    return (StringBuffer('LocalizationClip(')
          ..write('cacheKey: $cacheKey, ')
          ..write('clipName: $clipName, ')
          ..write('localPath: $localPath, ')
          ..write('data: $data, ')
          ..write('sizeBytes: $sizeBytes, ')
          ..write('updatedAt: $updatedAt')
          ..write(')'))
        .toString();
  }

  @override
  int get hashCode => Object.hash(
    cacheKey,
    clipName,
    localPath,
    $driftBlobEquality.hash(data),
    sizeBytes,
    updatedAt,
  );
  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      (other is LocalizationClip &&
          other.cacheKey == this.cacheKey &&
          other.clipName == this.clipName &&
          other.localPath == this.localPath &&
          $driftBlobEquality.equals(other.data, this.data) &&
          other.sizeBytes == this.sizeBytes &&
          other.updatedAt == this.updatedAt);
}

class LocalizationClipsCompanion extends UpdateCompanion<LocalizationClip> {
  final Value<String> cacheKey;
  final Value<String> clipName;
  final Value<String> localPath;
  final Value<Uint8List?> data;
  final Value<int> sizeBytes;
  final Value<int> updatedAt;
  final Value<int> rowid;
  const LocalizationClipsCompanion({
    this.cacheKey = const Value.absent(),
    this.clipName = const Value.absent(),
    this.localPath = const Value.absent(),
    this.data = const Value.absent(),
    this.sizeBytes = const Value.absent(),
    this.updatedAt = const Value.absent(),
    this.rowid = const Value.absent(),
  });
  LocalizationClipsCompanion.insert({
    required String cacheKey,
    required String clipName,
    this.localPath = const Value.absent(),
    this.data = const Value.absent(),
    this.sizeBytes = const Value.absent(),
    required int updatedAt,
    this.rowid = const Value.absent(),
  }) : cacheKey = Value(cacheKey),
       clipName = Value(clipName),
       updatedAt = Value(updatedAt);
  static Insertable<LocalizationClip> custom({
    Expression<String>? cacheKey,
    Expression<String>? clipName,
    Expression<String>? localPath,
    Expression<Uint8List>? data,
    Expression<int>? sizeBytes,
    Expression<int>? updatedAt,
    Expression<int>? rowid,
  }) {
    return RawValuesInsertable({
      if (cacheKey != null) 'cache_key': cacheKey,
      if (clipName != null) 'clip_name': clipName,
      if (localPath != null) 'local_path': localPath,
      if (data != null) 'data': data,
      if (sizeBytes != null) 'size_bytes': sizeBytes,
      if (updatedAt != null) 'updated_at': updatedAt,
      if (rowid != null) 'rowid': rowid,
    });
  }

  LocalizationClipsCompanion copyWith({
    Value<String>? cacheKey,
    Value<String>? clipName,
    Value<String>? localPath,
    Value<Uint8List?>? data,
    Value<int>? sizeBytes,
    Value<int>? updatedAt,
    Value<int>? rowid,
  }) {
    return LocalizationClipsCompanion(
      cacheKey: cacheKey ?? this.cacheKey,
      clipName: clipName ?? this.clipName,
      localPath: localPath ?? this.localPath,
      data: data ?? this.data,
      sizeBytes: sizeBytes ?? this.sizeBytes,
      updatedAt: updatedAt ?? this.updatedAt,
      rowid: rowid ?? this.rowid,
    );
  }

  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    if (cacheKey.present) {
      map['cache_key'] = Variable<String>(cacheKey.value);
    }
    if (clipName.present) {
      map['clip_name'] = Variable<String>(clipName.value);
    }
    if (localPath.present) {
      map['local_path'] = Variable<String>(localPath.value);
    }
    if (data.present) {
      map['data'] = Variable<Uint8List>(data.value);
    }
    if (sizeBytes.present) {
      map['size_bytes'] = Variable<int>(sizeBytes.value);
    }
    if (updatedAt.present) {
      map['updated_at'] = Variable<int>(updatedAt.value);
    }
    if (rowid.present) {
      map['rowid'] = Variable<int>(rowid.value);
    }
    return map;
  }

  @override
  String toString() {
    return (StringBuffer('LocalizationClipsCompanion(')
          ..write('cacheKey: $cacheKey, ')
          ..write('clipName: $clipName, ')
          ..write('localPath: $localPath, ')
          ..write('data: $data, ')
          ..write('sizeBytes: $sizeBytes, ')
          ..write('updatedAt: $updatedAt, ')
          ..write('rowid: $rowid')
          ..write(')'))
        .toString();
  }
}

class $CollectionsTable extends Collections
    with TableInfo<$CollectionsTable, CollectionRow> {
  @override
  final GeneratedDatabase attachedDatabase;
  final String? _alias;
  $CollectionsTable(this.attachedDatabase, [this._alias]);
  static const VerificationMeta _keyMeta = const VerificationMeta('key');
  @override
  late final GeneratedColumn<String> key = GeneratedColumn<String>(
    'key',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _profileTypeMeta = const VerificationMeta(
    'profileType',
  );
  @override
  late final GeneratedColumn<String> profileType = GeneratedColumn<String>(
    'profile_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _idMeta = const VerificationMeta('id');
  @override
  late final GeneratedColumn<String> id = GeneratedColumn<String>(
    'id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _nameMeta = const VerificationMeta('name');
  @override
  late final GeneratedColumn<String> name = GeneratedColumn<String>(
    'name',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _createdAtMeta = const VerificationMeta(
    'createdAt',
  );
  @override
  late final GeneratedColumn<int> createdAt = GeneratedColumn<int>(
    'created_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _updatedAtMeta = const VerificationMeta(
    'updatedAt',
  );
  @override
  late final GeneratedColumn<int> updatedAt = GeneratedColumn<int>(
    'updated_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  @override
  List<GeneratedColumn> get $columns => [
    key,
    profileType,
    id,
    name,
    createdAt,
    updatedAt,
  ];
  @override
  String get aliasedName => _alias ?? actualTableName;
  @override
  String get actualTableName => $name;
  static const String $name = 'collections';
  @override
  VerificationContext validateIntegrity(
    Insertable<CollectionRow> instance, {
    bool isInserting = false,
  }) {
    final context = VerificationContext();
    final data = instance.toColumns(true);
    if (data.containsKey('key')) {
      context.handle(
        _keyMeta,
        key.isAcceptableOrUnknown(data['key']!, _keyMeta),
      );
    } else if (isInserting) {
      context.missing(_keyMeta);
    }
    if (data.containsKey('profile_type')) {
      context.handle(
        _profileTypeMeta,
        profileType.isAcceptableOrUnknown(
          data['profile_type']!,
          _profileTypeMeta,
        ),
      );
    } else if (isInserting) {
      context.missing(_profileTypeMeta);
    }
    if (data.containsKey('id')) {
      context.handle(_idMeta, id.isAcceptableOrUnknown(data['id']!, _idMeta));
    } else if (isInserting) {
      context.missing(_idMeta);
    }
    if (data.containsKey('name')) {
      context.handle(
        _nameMeta,
        name.isAcceptableOrUnknown(data['name']!, _nameMeta),
      );
    } else if (isInserting) {
      context.missing(_nameMeta);
    }
    if (data.containsKey('created_at')) {
      context.handle(
        _createdAtMeta,
        createdAt.isAcceptableOrUnknown(data['created_at']!, _createdAtMeta),
      );
    } else if (isInserting) {
      context.missing(_createdAtMeta);
    }
    if (data.containsKey('updated_at')) {
      context.handle(
        _updatedAtMeta,
        updatedAt.isAcceptableOrUnknown(data['updated_at']!, _updatedAtMeta),
      );
    } else if (isInserting) {
      context.missing(_updatedAtMeta);
    }
    return context;
  }

  @override
  Set<GeneratedColumn> get $primaryKey => {key};
  @override
  CollectionRow map(Map<String, dynamic> data, {String? tablePrefix}) {
    final effectivePrefix = tablePrefix != null ? '$tablePrefix.' : '';
    return CollectionRow(
      key: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}key'],
      )!,
      profileType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}profile_type'],
      )!,
      id: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}id'],
      )!,
      name: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}name'],
      )!,
      createdAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}created_at'],
      )!,
      updatedAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}updated_at'],
      )!,
    );
  }

  @override
  $CollectionsTable createAlias(String alias) {
    return $CollectionsTable(attachedDatabase, alias);
  }
}

class CollectionRow extends DataClass implements Insertable<CollectionRow> {
  final String key;
  final String profileType;
  final String id;
  final String name;
  final int createdAt;
  final int updatedAt;
  const CollectionRow({
    required this.key,
    required this.profileType,
    required this.id,
    required this.name,
    required this.createdAt,
    required this.updatedAt,
  });
  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    map['key'] = Variable<String>(key);
    map['profile_type'] = Variable<String>(profileType);
    map['id'] = Variable<String>(id);
    map['name'] = Variable<String>(name);
    map['created_at'] = Variable<int>(createdAt);
    map['updated_at'] = Variable<int>(updatedAt);
    return map;
  }

  CollectionsCompanion toCompanion(bool nullToAbsent) {
    return CollectionsCompanion(
      key: Value(key),
      profileType: Value(profileType),
      id: Value(id),
      name: Value(name),
      createdAt: Value(createdAt),
      updatedAt: Value(updatedAt),
    );
  }

  factory CollectionRow.fromJson(
    Map<String, dynamic> json, {
    ValueSerializer? serializer,
  }) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return CollectionRow(
      key: serializer.fromJson<String>(json['key']),
      profileType: serializer.fromJson<String>(json['profileType']),
      id: serializer.fromJson<String>(json['id']),
      name: serializer.fromJson<String>(json['name']),
      createdAt: serializer.fromJson<int>(json['createdAt']),
      updatedAt: serializer.fromJson<int>(json['updatedAt']),
    );
  }
  @override
  Map<String, dynamic> toJson({ValueSerializer? serializer}) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return <String, dynamic>{
      'key': serializer.toJson<String>(key),
      'profileType': serializer.toJson<String>(profileType),
      'id': serializer.toJson<String>(id),
      'name': serializer.toJson<String>(name),
      'createdAt': serializer.toJson<int>(createdAt),
      'updatedAt': serializer.toJson<int>(updatedAt),
    };
  }

  CollectionRow copyWith({
    String? key,
    String? profileType,
    String? id,
    String? name,
    int? createdAt,
    int? updatedAt,
  }) => CollectionRow(
    key: key ?? this.key,
    profileType: profileType ?? this.profileType,
    id: id ?? this.id,
    name: name ?? this.name,
    createdAt: createdAt ?? this.createdAt,
    updatedAt: updatedAt ?? this.updatedAt,
  );
  CollectionRow copyWithCompanion(CollectionsCompanion data) {
    return CollectionRow(
      key: data.key.present ? data.key.value : this.key,
      profileType: data.profileType.present
          ? data.profileType.value
          : this.profileType,
      id: data.id.present ? data.id.value : this.id,
      name: data.name.present ? data.name.value : this.name,
      createdAt: data.createdAt.present ? data.createdAt.value : this.createdAt,
      updatedAt: data.updatedAt.present ? data.updatedAt.value : this.updatedAt,
    );
  }

  @override
  String toString() {
    return (StringBuffer('CollectionRow(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('id: $id, ')
          ..write('name: $name, ')
          ..write('createdAt: $createdAt, ')
          ..write('updatedAt: $updatedAt')
          ..write(')'))
        .toString();
  }

  @override
  int get hashCode =>
      Object.hash(key, profileType, id, name, createdAt, updatedAt);
  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      (other is CollectionRow &&
          other.key == this.key &&
          other.profileType == this.profileType &&
          other.id == this.id &&
          other.name == this.name &&
          other.createdAt == this.createdAt &&
          other.updatedAt == this.updatedAt);
}

class CollectionsCompanion extends UpdateCompanion<CollectionRow> {
  final Value<String> key;
  final Value<String> profileType;
  final Value<String> id;
  final Value<String> name;
  final Value<int> createdAt;
  final Value<int> updatedAt;
  final Value<int> rowid;
  const CollectionsCompanion({
    this.key = const Value.absent(),
    this.profileType = const Value.absent(),
    this.id = const Value.absent(),
    this.name = const Value.absent(),
    this.createdAt = const Value.absent(),
    this.updatedAt = const Value.absent(),
    this.rowid = const Value.absent(),
  });
  CollectionsCompanion.insert({
    required String key,
    required String profileType,
    required String id,
    required String name,
    required int createdAt,
    required int updatedAt,
    this.rowid = const Value.absent(),
  }) : key = Value(key),
       profileType = Value(profileType),
       id = Value(id),
       name = Value(name),
       createdAt = Value(createdAt),
       updatedAt = Value(updatedAt);
  static Insertable<CollectionRow> custom({
    Expression<String>? key,
    Expression<String>? profileType,
    Expression<String>? id,
    Expression<String>? name,
    Expression<int>? createdAt,
    Expression<int>? updatedAt,
    Expression<int>? rowid,
  }) {
    return RawValuesInsertable({
      if (key != null) 'key': key,
      if (profileType != null) 'profile_type': profileType,
      if (id != null) 'id': id,
      if (name != null) 'name': name,
      if (createdAt != null) 'created_at': createdAt,
      if (updatedAt != null) 'updated_at': updatedAt,
      if (rowid != null) 'rowid': rowid,
    });
  }

  CollectionsCompanion copyWith({
    Value<String>? key,
    Value<String>? profileType,
    Value<String>? id,
    Value<String>? name,
    Value<int>? createdAt,
    Value<int>? updatedAt,
    Value<int>? rowid,
  }) {
    return CollectionsCompanion(
      key: key ?? this.key,
      profileType: profileType ?? this.profileType,
      id: id ?? this.id,
      name: name ?? this.name,
      createdAt: createdAt ?? this.createdAt,
      updatedAt: updatedAt ?? this.updatedAt,
      rowid: rowid ?? this.rowid,
    );
  }

  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    if (key.present) {
      map['key'] = Variable<String>(key.value);
    }
    if (profileType.present) {
      map['profile_type'] = Variable<String>(profileType.value);
    }
    if (id.present) {
      map['id'] = Variable<String>(id.value);
    }
    if (name.present) {
      map['name'] = Variable<String>(name.value);
    }
    if (createdAt.present) {
      map['created_at'] = Variable<int>(createdAt.value);
    }
    if (updatedAt.present) {
      map['updated_at'] = Variable<int>(updatedAt.value);
    }
    if (rowid.present) {
      map['rowid'] = Variable<int>(rowid.value);
    }
    return map;
  }

  @override
  String toString() {
    return (StringBuffer('CollectionsCompanion(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('id: $id, ')
          ..write('name: $name, ')
          ..write('createdAt: $createdAt, ')
          ..write('updatedAt: $updatedAt, ')
          ..write('rowid: $rowid')
          ..write(')'))
        .toString();
  }
}

class $CollectionItemsTable extends CollectionItems
    with TableInfo<$CollectionItemsTable, CollectionItemRow> {
  @override
  final GeneratedDatabase attachedDatabase;
  final String? _alias;
  $CollectionItemsTable(this.attachedDatabase, [this._alias]);
  static const VerificationMeta _keyMeta = const VerificationMeta('key');
  @override
  late final GeneratedColumn<String> key = GeneratedColumn<String>(
    'key',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _profileTypeMeta = const VerificationMeta(
    'profileType',
  );
  @override
  late final GeneratedColumn<String> profileType = GeneratedColumn<String>(
    'profile_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _collectionIdMeta = const VerificationMeta(
    'collectionId',
  );
  @override
  late final GeneratedColumn<String> collectionId = GeneratedColumn<String>(
    'collection_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _mediaIdMeta = const VerificationMeta(
    'mediaId',
  );
  @override
  late final GeneratedColumn<String> mediaId = GeneratedColumn<String>(
    'media_id',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _titleMeta = const VerificationMeta('title');
  @override
  late final GeneratedColumn<String> title = GeneratedColumn<String>(
    'title',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: true,
  );
  static const VerificationMeta _mediaTypeMeta = const VerificationMeta(
    'mediaType',
  );
  @override
  late final GeneratedColumn<String> mediaType = GeneratedColumn<String>(
    'media_type',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _posterUrlMeta = const VerificationMeta(
    'posterUrl',
  );
  @override
  late final GeneratedColumn<String> posterUrl = GeneratedColumn<String>(
    'poster_url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _backdropUrlMeta = const VerificationMeta(
    'backdropUrl',
  );
  @override
  late final GeneratedColumn<String> backdropUrl = GeneratedColumn<String>(
    'backdrop_url',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant(''),
  );
  static const VerificationMeta _yearMeta = const VerificationMeta('year');
  @override
  late final GeneratedColumn<int> year = GeneratedColumn<int>(
    'year',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: false,
    defaultValue: const Constant(0),
  );
  static const VerificationMeta _mediaJsonMeta = const VerificationMeta(
    'mediaJson',
  );
  @override
  late final GeneratedColumn<String> mediaJson = GeneratedColumn<String>(
    'media_json',
    aliasedName,
    false,
    type: DriftSqlType.string,
    requiredDuringInsert: false,
    defaultValue: const Constant('{}'),
  );
  static const VerificationMeta _addedAtMeta = const VerificationMeta(
    'addedAt',
  );
  @override
  late final GeneratedColumn<int> addedAt = GeneratedColumn<int>(
    'added_at',
    aliasedName,
    false,
    type: DriftSqlType.int,
    requiredDuringInsert: true,
  );
  @override
  List<GeneratedColumn> get $columns => [
    key,
    profileType,
    collectionId,
    mediaId,
    title,
    mediaType,
    posterUrl,
    backdropUrl,
    year,
    mediaJson,
    addedAt,
  ];
  @override
  String get aliasedName => _alias ?? actualTableName;
  @override
  String get actualTableName => $name;
  static const String $name = 'collection_items';
  @override
  VerificationContext validateIntegrity(
    Insertable<CollectionItemRow> instance, {
    bool isInserting = false,
  }) {
    final context = VerificationContext();
    final data = instance.toColumns(true);
    if (data.containsKey('key')) {
      context.handle(
        _keyMeta,
        key.isAcceptableOrUnknown(data['key']!, _keyMeta),
      );
    } else if (isInserting) {
      context.missing(_keyMeta);
    }
    if (data.containsKey('profile_type')) {
      context.handle(
        _profileTypeMeta,
        profileType.isAcceptableOrUnknown(
          data['profile_type']!,
          _profileTypeMeta,
        ),
      );
    } else if (isInserting) {
      context.missing(_profileTypeMeta);
    }
    if (data.containsKey('collection_id')) {
      context.handle(
        _collectionIdMeta,
        collectionId.isAcceptableOrUnknown(
          data['collection_id']!,
          _collectionIdMeta,
        ),
      );
    } else if (isInserting) {
      context.missing(_collectionIdMeta);
    }
    if (data.containsKey('media_id')) {
      context.handle(
        _mediaIdMeta,
        mediaId.isAcceptableOrUnknown(data['media_id']!, _mediaIdMeta),
      );
    } else if (isInserting) {
      context.missing(_mediaIdMeta);
    }
    if (data.containsKey('title')) {
      context.handle(
        _titleMeta,
        title.isAcceptableOrUnknown(data['title']!, _titleMeta),
      );
    } else if (isInserting) {
      context.missing(_titleMeta);
    }
    if (data.containsKey('media_type')) {
      context.handle(
        _mediaTypeMeta,
        mediaType.isAcceptableOrUnknown(data['media_type']!, _mediaTypeMeta),
      );
    }
    if (data.containsKey('poster_url')) {
      context.handle(
        _posterUrlMeta,
        posterUrl.isAcceptableOrUnknown(data['poster_url']!, _posterUrlMeta),
      );
    }
    if (data.containsKey('backdrop_url')) {
      context.handle(
        _backdropUrlMeta,
        backdropUrl.isAcceptableOrUnknown(
          data['backdrop_url']!,
          _backdropUrlMeta,
        ),
      );
    }
    if (data.containsKey('year')) {
      context.handle(
        _yearMeta,
        year.isAcceptableOrUnknown(data['year']!, _yearMeta),
      );
    }
    if (data.containsKey('media_json')) {
      context.handle(
        _mediaJsonMeta,
        mediaJson.isAcceptableOrUnknown(data['media_json']!, _mediaJsonMeta),
      );
    }
    if (data.containsKey('added_at')) {
      context.handle(
        _addedAtMeta,
        addedAt.isAcceptableOrUnknown(data['added_at']!, _addedAtMeta),
      );
    } else if (isInserting) {
      context.missing(_addedAtMeta);
    }
    return context;
  }

  @override
  Set<GeneratedColumn> get $primaryKey => {key};
  @override
  CollectionItemRow map(Map<String, dynamic> data, {String? tablePrefix}) {
    final effectivePrefix = tablePrefix != null ? '$tablePrefix.' : '';
    return CollectionItemRow(
      key: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}key'],
      )!,
      profileType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}profile_type'],
      )!,
      collectionId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}collection_id'],
      )!,
      mediaId: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}media_id'],
      )!,
      title: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}title'],
      )!,
      mediaType: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}media_type'],
      )!,
      posterUrl: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}poster_url'],
      )!,
      backdropUrl: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}backdrop_url'],
      )!,
      year: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}year'],
      )!,
      mediaJson: attachedDatabase.typeMapping.read(
        DriftSqlType.string,
        data['${effectivePrefix}media_json'],
      )!,
      addedAt: attachedDatabase.typeMapping.read(
        DriftSqlType.int,
        data['${effectivePrefix}added_at'],
      )!,
    );
  }

  @override
  $CollectionItemsTable createAlias(String alias) {
    return $CollectionItemsTable(attachedDatabase, alias);
  }
}

class CollectionItemRow extends DataClass
    implements Insertable<CollectionItemRow> {
  final String key;
  final String profileType;
  final String collectionId;
  final String mediaId;
  final String title;
  final String mediaType;
  final String posterUrl;
  final String backdropUrl;
  final int year;
  final String mediaJson;
  final int addedAt;
  const CollectionItemRow({
    required this.key,
    required this.profileType,
    required this.collectionId,
    required this.mediaId,
    required this.title,
    required this.mediaType,
    required this.posterUrl,
    required this.backdropUrl,
    required this.year,
    required this.mediaJson,
    required this.addedAt,
  });
  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    map['key'] = Variable<String>(key);
    map['profile_type'] = Variable<String>(profileType);
    map['collection_id'] = Variable<String>(collectionId);
    map['media_id'] = Variable<String>(mediaId);
    map['title'] = Variable<String>(title);
    map['media_type'] = Variable<String>(mediaType);
    map['poster_url'] = Variable<String>(posterUrl);
    map['backdrop_url'] = Variable<String>(backdropUrl);
    map['year'] = Variable<int>(year);
    map['media_json'] = Variable<String>(mediaJson);
    map['added_at'] = Variable<int>(addedAt);
    return map;
  }

  CollectionItemsCompanion toCompanion(bool nullToAbsent) {
    return CollectionItemsCompanion(
      key: Value(key),
      profileType: Value(profileType),
      collectionId: Value(collectionId),
      mediaId: Value(mediaId),
      title: Value(title),
      mediaType: Value(mediaType),
      posterUrl: Value(posterUrl),
      backdropUrl: Value(backdropUrl),
      year: Value(year),
      mediaJson: Value(mediaJson),
      addedAt: Value(addedAt),
    );
  }

  factory CollectionItemRow.fromJson(
    Map<String, dynamic> json, {
    ValueSerializer? serializer,
  }) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return CollectionItemRow(
      key: serializer.fromJson<String>(json['key']),
      profileType: serializer.fromJson<String>(json['profileType']),
      collectionId: serializer.fromJson<String>(json['collectionId']),
      mediaId: serializer.fromJson<String>(json['mediaId']),
      title: serializer.fromJson<String>(json['title']),
      mediaType: serializer.fromJson<String>(json['mediaType']),
      posterUrl: serializer.fromJson<String>(json['posterUrl']),
      backdropUrl: serializer.fromJson<String>(json['backdropUrl']),
      year: serializer.fromJson<int>(json['year']),
      mediaJson: serializer.fromJson<String>(json['mediaJson']),
      addedAt: serializer.fromJson<int>(json['addedAt']),
    );
  }
  @override
  Map<String, dynamic> toJson({ValueSerializer? serializer}) {
    serializer ??= driftRuntimeOptions.defaultSerializer;
    return <String, dynamic>{
      'key': serializer.toJson<String>(key),
      'profileType': serializer.toJson<String>(profileType),
      'collectionId': serializer.toJson<String>(collectionId),
      'mediaId': serializer.toJson<String>(mediaId),
      'title': serializer.toJson<String>(title),
      'mediaType': serializer.toJson<String>(mediaType),
      'posterUrl': serializer.toJson<String>(posterUrl),
      'backdropUrl': serializer.toJson<String>(backdropUrl),
      'year': serializer.toJson<int>(year),
      'mediaJson': serializer.toJson<String>(mediaJson),
      'addedAt': serializer.toJson<int>(addedAt),
    };
  }

  CollectionItemRow copyWith({
    String? key,
    String? profileType,
    String? collectionId,
    String? mediaId,
    String? title,
    String? mediaType,
    String? posterUrl,
    String? backdropUrl,
    int? year,
    String? mediaJson,
    int? addedAt,
  }) => CollectionItemRow(
    key: key ?? this.key,
    profileType: profileType ?? this.profileType,
    collectionId: collectionId ?? this.collectionId,
    mediaId: mediaId ?? this.mediaId,
    title: title ?? this.title,
    mediaType: mediaType ?? this.mediaType,
    posterUrl: posterUrl ?? this.posterUrl,
    backdropUrl: backdropUrl ?? this.backdropUrl,
    year: year ?? this.year,
    mediaJson: mediaJson ?? this.mediaJson,
    addedAt: addedAt ?? this.addedAt,
  );
  CollectionItemRow copyWithCompanion(CollectionItemsCompanion data) {
    return CollectionItemRow(
      key: data.key.present ? data.key.value : this.key,
      profileType: data.profileType.present
          ? data.profileType.value
          : this.profileType,
      collectionId: data.collectionId.present
          ? data.collectionId.value
          : this.collectionId,
      mediaId: data.mediaId.present ? data.mediaId.value : this.mediaId,
      title: data.title.present ? data.title.value : this.title,
      mediaType: data.mediaType.present ? data.mediaType.value : this.mediaType,
      posterUrl: data.posterUrl.present ? data.posterUrl.value : this.posterUrl,
      backdropUrl: data.backdropUrl.present
          ? data.backdropUrl.value
          : this.backdropUrl,
      year: data.year.present ? data.year.value : this.year,
      mediaJson: data.mediaJson.present ? data.mediaJson.value : this.mediaJson,
      addedAt: data.addedAt.present ? data.addedAt.value : this.addedAt,
    );
  }

  @override
  String toString() {
    return (StringBuffer('CollectionItemRow(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('collectionId: $collectionId, ')
          ..write('mediaId: $mediaId, ')
          ..write('title: $title, ')
          ..write('mediaType: $mediaType, ')
          ..write('posterUrl: $posterUrl, ')
          ..write('backdropUrl: $backdropUrl, ')
          ..write('year: $year, ')
          ..write('mediaJson: $mediaJson, ')
          ..write('addedAt: $addedAt')
          ..write(')'))
        .toString();
  }

  @override
  int get hashCode => Object.hash(
    key,
    profileType,
    collectionId,
    mediaId,
    title,
    mediaType,
    posterUrl,
    backdropUrl,
    year,
    mediaJson,
    addedAt,
  );
  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      (other is CollectionItemRow &&
          other.key == this.key &&
          other.profileType == this.profileType &&
          other.collectionId == this.collectionId &&
          other.mediaId == this.mediaId &&
          other.title == this.title &&
          other.mediaType == this.mediaType &&
          other.posterUrl == this.posterUrl &&
          other.backdropUrl == this.backdropUrl &&
          other.year == this.year &&
          other.mediaJson == this.mediaJson &&
          other.addedAt == this.addedAt);
}

class CollectionItemsCompanion extends UpdateCompanion<CollectionItemRow> {
  final Value<String> key;
  final Value<String> profileType;
  final Value<String> collectionId;
  final Value<String> mediaId;
  final Value<String> title;
  final Value<String> mediaType;
  final Value<String> posterUrl;
  final Value<String> backdropUrl;
  final Value<int> year;
  final Value<String> mediaJson;
  final Value<int> addedAt;
  final Value<int> rowid;
  const CollectionItemsCompanion({
    this.key = const Value.absent(),
    this.profileType = const Value.absent(),
    this.collectionId = const Value.absent(),
    this.mediaId = const Value.absent(),
    this.title = const Value.absent(),
    this.mediaType = const Value.absent(),
    this.posterUrl = const Value.absent(),
    this.backdropUrl = const Value.absent(),
    this.year = const Value.absent(),
    this.mediaJson = const Value.absent(),
    this.addedAt = const Value.absent(),
    this.rowid = const Value.absent(),
  });
  CollectionItemsCompanion.insert({
    required String key,
    required String profileType,
    required String collectionId,
    required String mediaId,
    required String title,
    this.mediaType = const Value.absent(),
    this.posterUrl = const Value.absent(),
    this.backdropUrl = const Value.absent(),
    this.year = const Value.absent(),
    this.mediaJson = const Value.absent(),
    required int addedAt,
    this.rowid = const Value.absent(),
  }) : key = Value(key),
       profileType = Value(profileType),
       collectionId = Value(collectionId),
       mediaId = Value(mediaId),
       title = Value(title),
       addedAt = Value(addedAt);
  static Insertable<CollectionItemRow> custom({
    Expression<String>? key,
    Expression<String>? profileType,
    Expression<String>? collectionId,
    Expression<String>? mediaId,
    Expression<String>? title,
    Expression<String>? mediaType,
    Expression<String>? posterUrl,
    Expression<String>? backdropUrl,
    Expression<int>? year,
    Expression<String>? mediaJson,
    Expression<int>? addedAt,
    Expression<int>? rowid,
  }) {
    return RawValuesInsertable({
      if (key != null) 'key': key,
      if (profileType != null) 'profile_type': profileType,
      if (collectionId != null) 'collection_id': collectionId,
      if (mediaId != null) 'media_id': mediaId,
      if (title != null) 'title': title,
      if (mediaType != null) 'media_type': mediaType,
      if (posterUrl != null) 'poster_url': posterUrl,
      if (backdropUrl != null) 'backdrop_url': backdropUrl,
      if (year != null) 'year': year,
      if (mediaJson != null) 'media_json': mediaJson,
      if (addedAt != null) 'added_at': addedAt,
      if (rowid != null) 'rowid': rowid,
    });
  }

  CollectionItemsCompanion copyWith({
    Value<String>? key,
    Value<String>? profileType,
    Value<String>? collectionId,
    Value<String>? mediaId,
    Value<String>? title,
    Value<String>? mediaType,
    Value<String>? posterUrl,
    Value<String>? backdropUrl,
    Value<int>? year,
    Value<String>? mediaJson,
    Value<int>? addedAt,
    Value<int>? rowid,
  }) {
    return CollectionItemsCompanion(
      key: key ?? this.key,
      profileType: profileType ?? this.profileType,
      collectionId: collectionId ?? this.collectionId,
      mediaId: mediaId ?? this.mediaId,
      title: title ?? this.title,
      mediaType: mediaType ?? this.mediaType,
      posterUrl: posterUrl ?? this.posterUrl,
      backdropUrl: backdropUrl ?? this.backdropUrl,
      year: year ?? this.year,
      mediaJson: mediaJson ?? this.mediaJson,
      addedAt: addedAt ?? this.addedAt,
      rowid: rowid ?? this.rowid,
    );
  }

  @override
  Map<String, Expression> toColumns(bool nullToAbsent) {
    final map = <String, Expression>{};
    if (key.present) {
      map['key'] = Variable<String>(key.value);
    }
    if (profileType.present) {
      map['profile_type'] = Variable<String>(profileType.value);
    }
    if (collectionId.present) {
      map['collection_id'] = Variable<String>(collectionId.value);
    }
    if (mediaId.present) {
      map['media_id'] = Variable<String>(mediaId.value);
    }
    if (title.present) {
      map['title'] = Variable<String>(title.value);
    }
    if (mediaType.present) {
      map['media_type'] = Variable<String>(mediaType.value);
    }
    if (posterUrl.present) {
      map['poster_url'] = Variable<String>(posterUrl.value);
    }
    if (backdropUrl.present) {
      map['backdrop_url'] = Variable<String>(backdropUrl.value);
    }
    if (year.present) {
      map['year'] = Variable<int>(year.value);
    }
    if (mediaJson.present) {
      map['media_json'] = Variable<String>(mediaJson.value);
    }
    if (addedAt.present) {
      map['added_at'] = Variable<int>(addedAt.value);
    }
    if (rowid.present) {
      map['rowid'] = Variable<int>(rowid.value);
    }
    return map;
  }

  @override
  String toString() {
    return (StringBuffer('CollectionItemsCompanion(')
          ..write('key: $key, ')
          ..write('profileType: $profileType, ')
          ..write('collectionId: $collectionId, ')
          ..write('mediaId: $mediaId, ')
          ..write('title: $title, ')
          ..write('mediaType: $mediaType, ')
          ..write('posterUrl: $posterUrl, ')
          ..write('backdropUrl: $backdropUrl, ')
          ..write('year: $year, ')
          ..write('mediaJson: $mediaJson, ')
          ..write('addedAt: $addedAt, ')
          ..write('rowid: $rowid')
          ..write(')'))
        .toString();
  }
}

abstract class _$AppDatabase extends GeneratedDatabase {
  _$AppDatabase(QueryExecutor e) : super(e);
  $AppDatabaseManager get managers => $AppDatabaseManager(this);
  late final $WatchProgressTable watchProgress = $WatchProgressTable(this);
  late final $BookmarksTable bookmarks = $BookmarksTable(this);
  late final $AppSettingsTable appSettings = $AppSettingsTable(this);
  late final $DownloadTasksTable downloadTasks = $DownloadTasksTable(this);
  late final $LocalizationCacheTable localizationCache =
      $LocalizationCacheTable(this);
  late final $LocalizationClipsTable localizationClips =
      $LocalizationClipsTable(this);
  late final $CollectionsTable collections = $CollectionsTable(this);
  late final $CollectionItemsTable collectionItems = $CollectionItemsTable(
    this,
  );
  @override
  Iterable<TableInfo<Table, Object?>> get allTables =>
      allSchemaEntities.whereType<TableInfo<Table, Object?>>();
  @override
  List<DatabaseSchemaEntity> get allSchemaEntities => [
    watchProgress,
    bookmarks,
    appSettings,
    downloadTasks,
    localizationCache,
    localizationClips,
    collections,
    collectionItems,
  ];
}

typedef $$WatchProgressTableCreateCompanionBuilder =
    WatchProgressCompanion Function({
      required String key,
      required String profileType,
      required String mediaId,
      Value<String> episodeKey,
      required String title,
      Value<String> mediaType,
      Value<String> posterUrl,
      Value<String> category,
      Value<String> imdbId,
      Value<String> sourceId,
      Value<String> audioTrack,
      Value<String> subtitleTrack,
      Value<int> positionMs,
      Value<int> durationMs,
      required int updatedAt,
      Value<int> rowid,
    });
typedef $$WatchProgressTableUpdateCompanionBuilder =
    WatchProgressCompanion Function({
      Value<String> key,
      Value<String> profileType,
      Value<String> mediaId,
      Value<String> episodeKey,
      Value<String> title,
      Value<String> mediaType,
      Value<String> posterUrl,
      Value<String> category,
      Value<String> imdbId,
      Value<String> sourceId,
      Value<String> audioTrack,
      Value<String> subtitleTrack,
      Value<int> positionMs,
      Value<int> durationMs,
      Value<int> updatedAt,
      Value<int> rowid,
    });

class $$WatchProgressTableFilterComposer
    extends Composer<_$AppDatabase, $WatchProgressTable> {
  $$WatchProgressTableFilterComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnFilters<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mediaId => $composableBuilder(
    column: $table.mediaId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get episodeKey => $composableBuilder(
    column: $table.episodeKey,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mediaType => $composableBuilder(
    column: $table.mediaType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get posterUrl => $composableBuilder(
    column: $table.posterUrl,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get category => $composableBuilder(
    column: $table.category,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get imdbId => $composableBuilder(
    column: $table.imdbId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get sourceId => $composableBuilder(
    column: $table.sourceId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get audioTrack => $composableBuilder(
    column: $table.audioTrack,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get subtitleTrack => $composableBuilder(
    column: $table.subtitleTrack,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get positionMs => $composableBuilder(
    column: $table.positionMs,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get durationMs => $composableBuilder(
    column: $table.durationMs,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnFilters(column),
  );
}

class $$WatchProgressTableOrderingComposer
    extends Composer<_$AppDatabase, $WatchProgressTable> {
  $$WatchProgressTableOrderingComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnOrderings<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mediaId => $composableBuilder(
    column: $table.mediaId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get episodeKey => $composableBuilder(
    column: $table.episodeKey,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mediaType => $composableBuilder(
    column: $table.mediaType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get posterUrl => $composableBuilder(
    column: $table.posterUrl,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get category => $composableBuilder(
    column: $table.category,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get imdbId => $composableBuilder(
    column: $table.imdbId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get sourceId => $composableBuilder(
    column: $table.sourceId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get audioTrack => $composableBuilder(
    column: $table.audioTrack,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get subtitleTrack => $composableBuilder(
    column: $table.subtitleTrack,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get positionMs => $composableBuilder(
    column: $table.positionMs,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get durationMs => $composableBuilder(
    column: $table.durationMs,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnOrderings(column),
  );
}

class $$WatchProgressTableAnnotationComposer
    extends Composer<_$AppDatabase, $WatchProgressTable> {
  $$WatchProgressTableAnnotationComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  GeneratedColumn<String> get key =>
      $composableBuilder(column: $table.key, builder: (column) => column);

  GeneratedColumn<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => column,
  );

  GeneratedColumn<String> get mediaId =>
      $composableBuilder(column: $table.mediaId, builder: (column) => column);

  GeneratedColumn<String> get episodeKey => $composableBuilder(
    column: $table.episodeKey,
    builder: (column) => column,
  );

  GeneratedColumn<String> get title =>
      $composableBuilder(column: $table.title, builder: (column) => column);

  GeneratedColumn<String> get mediaType =>
      $composableBuilder(column: $table.mediaType, builder: (column) => column);

  GeneratedColumn<String> get posterUrl =>
      $composableBuilder(column: $table.posterUrl, builder: (column) => column);

  GeneratedColumn<String> get category =>
      $composableBuilder(column: $table.category, builder: (column) => column);

  GeneratedColumn<String> get imdbId =>
      $composableBuilder(column: $table.imdbId, builder: (column) => column);

  GeneratedColumn<String> get sourceId =>
      $composableBuilder(column: $table.sourceId, builder: (column) => column);

  GeneratedColumn<String> get audioTrack => $composableBuilder(
    column: $table.audioTrack,
    builder: (column) => column,
  );

  GeneratedColumn<String> get subtitleTrack => $composableBuilder(
    column: $table.subtitleTrack,
    builder: (column) => column,
  );

  GeneratedColumn<int> get positionMs => $composableBuilder(
    column: $table.positionMs,
    builder: (column) => column,
  );

  GeneratedColumn<int> get durationMs => $composableBuilder(
    column: $table.durationMs,
    builder: (column) => column,
  );

  GeneratedColumn<int> get updatedAt =>
      $composableBuilder(column: $table.updatedAt, builder: (column) => column);
}

class $$WatchProgressTableTableManager
    extends
        RootTableManager<
          _$AppDatabase,
          $WatchProgressTable,
          WatchProgressData,
          $$WatchProgressTableFilterComposer,
          $$WatchProgressTableOrderingComposer,
          $$WatchProgressTableAnnotationComposer,
          $$WatchProgressTableCreateCompanionBuilder,
          $$WatchProgressTableUpdateCompanionBuilder,
          (
            WatchProgressData,
            BaseReferences<
              _$AppDatabase,
              $WatchProgressTable,
              WatchProgressData
            >,
          ),
          WatchProgressData,
          PrefetchHooks Function()
        > {
  $$WatchProgressTableTableManager(_$AppDatabase db, $WatchProgressTable table)
    : super(
        TableManagerState(
          db: db,
          table: table,
          createFilteringComposer: () =>
              $$WatchProgressTableFilterComposer($db: db, $table: table),
          createOrderingComposer: () =>
              $$WatchProgressTableOrderingComposer($db: db, $table: table),
          createComputedFieldComposer: () =>
              $$WatchProgressTableAnnotationComposer($db: db, $table: table),
          updateCompanionCallback:
              ({
                Value<String> key = const Value.absent(),
                Value<String> profileType = const Value.absent(),
                Value<String> mediaId = const Value.absent(),
                Value<String> episodeKey = const Value.absent(),
                Value<String> title = const Value.absent(),
                Value<String> mediaType = const Value.absent(),
                Value<String> posterUrl = const Value.absent(),
                Value<String> category = const Value.absent(),
                Value<String> imdbId = const Value.absent(),
                Value<String> sourceId = const Value.absent(),
                Value<String> audioTrack = const Value.absent(),
                Value<String> subtitleTrack = const Value.absent(),
                Value<int> positionMs = const Value.absent(),
                Value<int> durationMs = const Value.absent(),
                Value<int> updatedAt = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => WatchProgressCompanion(
                key: key,
                profileType: profileType,
                mediaId: mediaId,
                episodeKey: episodeKey,
                title: title,
                mediaType: mediaType,
                posterUrl: posterUrl,
                category: category,
                imdbId: imdbId,
                sourceId: sourceId,
                audioTrack: audioTrack,
                subtitleTrack: subtitleTrack,
                positionMs: positionMs,
                durationMs: durationMs,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          createCompanionCallback:
              ({
                required String key,
                required String profileType,
                required String mediaId,
                Value<String> episodeKey = const Value.absent(),
                required String title,
                Value<String> mediaType = const Value.absent(),
                Value<String> posterUrl = const Value.absent(),
                Value<String> category = const Value.absent(),
                Value<String> imdbId = const Value.absent(),
                Value<String> sourceId = const Value.absent(),
                Value<String> audioTrack = const Value.absent(),
                Value<String> subtitleTrack = const Value.absent(),
                Value<int> positionMs = const Value.absent(),
                Value<int> durationMs = const Value.absent(),
                required int updatedAt,
                Value<int> rowid = const Value.absent(),
              }) => WatchProgressCompanion.insert(
                key: key,
                profileType: profileType,
                mediaId: mediaId,
                episodeKey: episodeKey,
                title: title,
                mediaType: mediaType,
                posterUrl: posterUrl,
                category: category,
                imdbId: imdbId,
                sourceId: sourceId,
                audioTrack: audioTrack,
                subtitleTrack: subtitleTrack,
                positionMs: positionMs,
                durationMs: durationMs,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          withReferenceMapper: (p0) => p0
              .map(
                (e) => (
                  e.readTable<$WatchProgressTable, WatchProgressData>(table),
                  BaseReferences<
                    _$AppDatabase,
                    $WatchProgressTable,
                    WatchProgressData
                  >(db, table, e),
                ),
              )
              .toList(),
          prefetchHooksCallback: null,
        ),
      );
}

typedef $$WatchProgressTableProcessedTableManager =
    ProcessedTableManager<
      _$AppDatabase,
      $WatchProgressTable,
      WatchProgressData,
      $$WatchProgressTableFilterComposer,
      $$WatchProgressTableOrderingComposer,
      $$WatchProgressTableAnnotationComposer,
      $$WatchProgressTableCreateCompanionBuilder,
      $$WatchProgressTableUpdateCompanionBuilder,
      (
        WatchProgressData,
        BaseReferences<_$AppDatabase, $WatchProgressTable, WatchProgressData>,
      ),
      WatchProgressData,
      PrefetchHooks Function()
    >;
typedef $$BookmarksTableCreateCompanionBuilder = BookmarksCompanion Function({
  required String key,
  required String profileType,
  required String mediaId,
  required String title,
  Value<String> mediaType,
  Value<String> posterUrl,
  Value<String> category,
  Value<String> imdbId,
  Value<int> year,
  Value<String> listType,
  Value<String> status,
  required int createdAt,
  Value<int> rowid,
});
typedef $$BookmarksTableUpdateCompanionBuilder = BookmarksCompanion Function({
  Value<String> key,
  Value<String> profileType,
  Value<String> mediaId,
  Value<String> title,
  Value<String> mediaType,
  Value<String> posterUrl,
  Value<String> category,
  Value<String> imdbId,
  Value<int> year,
  Value<String> listType,
  Value<String> status,
  Value<int> createdAt,
  Value<int> rowid,
});

class $$BookmarksTableFilterComposer
    extends Composer<_$AppDatabase, $BookmarksTable> {
  $$BookmarksTableFilterComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnFilters<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mediaId => $composableBuilder(
    column: $table.mediaId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mediaType => $composableBuilder(
    column: $table.mediaType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get posterUrl => $composableBuilder(
    column: $table.posterUrl,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get category => $composableBuilder(
    column: $table.category,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get imdbId => $composableBuilder(
    column: $table.imdbId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get year => $composableBuilder(
    column: $table.year,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get listType => $composableBuilder(
    column: $table.listType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get status => $composableBuilder(
    column: $table.status,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get createdAt => $composableBuilder(
    column: $table.createdAt,
    builder: (column) => ColumnFilters(column),
  );
}

class $$BookmarksTableOrderingComposer
    extends Composer<_$AppDatabase, $BookmarksTable> {
  $$BookmarksTableOrderingComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnOrderings<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mediaId => $composableBuilder(
    column: $table.mediaId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mediaType => $composableBuilder(
    column: $table.mediaType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get posterUrl => $composableBuilder(
    column: $table.posterUrl,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get category => $composableBuilder(
    column: $table.category,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get imdbId => $composableBuilder(
    column: $table.imdbId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get year => $composableBuilder(
    column: $table.year,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get listType => $composableBuilder(
    column: $table.listType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get status => $composableBuilder(
    column: $table.status,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get createdAt => $composableBuilder(
    column: $table.createdAt,
    builder: (column) => ColumnOrderings(column),
  );
}

class $$BookmarksTableAnnotationComposer
    extends Composer<_$AppDatabase, $BookmarksTable> {
  $$BookmarksTableAnnotationComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  GeneratedColumn<String> get key =>
      $composableBuilder(column: $table.key, builder: (column) => column);

  GeneratedColumn<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => column,
  );

  GeneratedColumn<String> get mediaId =>
      $composableBuilder(column: $table.mediaId, builder: (column) => column);

  GeneratedColumn<String> get title =>
      $composableBuilder(column: $table.title, builder: (column) => column);

  GeneratedColumn<String> get mediaType =>
      $composableBuilder(column: $table.mediaType, builder: (column) => column);

  GeneratedColumn<String> get posterUrl =>
      $composableBuilder(column: $table.posterUrl, builder: (column) => column);

  GeneratedColumn<String> get category =>
      $composableBuilder(column: $table.category, builder: (column) => column);

  GeneratedColumn<String> get imdbId =>
      $composableBuilder(column: $table.imdbId, builder: (column) => column);

  GeneratedColumn<int> get year =>
      $composableBuilder(column: $table.year, builder: (column) => column);

  GeneratedColumn<String> get listType =>
      $composableBuilder(column: $table.listType, builder: (column) => column);

  GeneratedColumn<String> get status =>
      $composableBuilder(column: $table.status, builder: (column) => column);

  GeneratedColumn<int> get createdAt =>
      $composableBuilder(column: $table.createdAt, builder: (column) => column);
}

class $$BookmarksTableTableManager
    extends
        RootTableManager<
          _$AppDatabase,
          $BookmarksTable,
          Bookmark,
          $$BookmarksTableFilterComposer,
          $$BookmarksTableOrderingComposer,
          $$BookmarksTableAnnotationComposer,
          $$BookmarksTableCreateCompanionBuilder,
          $$BookmarksTableUpdateCompanionBuilder,
          (Bookmark, BaseReferences<_$AppDatabase, $BookmarksTable, Bookmark>),
          Bookmark,
          PrefetchHooks Function()
        > {
  $$BookmarksTableTableManager(_$AppDatabase db, $BookmarksTable table)
    : super(
        TableManagerState(
          db: db,
          table: table,
          createFilteringComposer: () =>
              $$BookmarksTableFilterComposer($db: db, $table: table),
          createOrderingComposer: () =>
              $$BookmarksTableOrderingComposer($db: db, $table: table),
          createComputedFieldComposer: () =>
              $$BookmarksTableAnnotationComposer($db: db, $table: table),
          updateCompanionCallback:
              ({
                Value<String> key = const Value.absent(),
                Value<String> profileType = const Value.absent(),
                Value<String> mediaId = const Value.absent(),
                Value<String> title = const Value.absent(),
                Value<String> mediaType = const Value.absent(),
                Value<String> posterUrl = const Value.absent(),
                Value<String> category = const Value.absent(),
                Value<String> imdbId = const Value.absent(),
                Value<int> year = const Value.absent(),
                Value<String> listType = const Value.absent(),
                Value<String> status = const Value.absent(),
                Value<int> createdAt = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => BookmarksCompanion(
                key: key,
                profileType: profileType,
                mediaId: mediaId,
                title: title,
                mediaType: mediaType,
                posterUrl: posterUrl,
                category: category,
                imdbId: imdbId,
                year: year,
                listType: listType,
                status: status,
                createdAt: createdAt,
                rowid: rowid,
              ),
          createCompanionCallback:
              ({
                required String key,
                required String profileType,
                required String mediaId,
                required String title,
                Value<String> mediaType = const Value.absent(),
                Value<String> posterUrl = const Value.absent(),
                Value<String> category = const Value.absent(),
                Value<String> imdbId = const Value.absent(),
                Value<int> year = const Value.absent(),
                Value<String> listType = const Value.absent(),
                Value<String> status = const Value.absent(),
                required int createdAt,
                Value<int> rowid = const Value.absent(),
              }) => BookmarksCompanion.insert(
                key: key,
                profileType: profileType,
                mediaId: mediaId,
                title: title,
                mediaType: mediaType,
                posterUrl: posterUrl,
                category: category,
                imdbId: imdbId,
                year: year,
                listType: listType,
                status: status,
                createdAt: createdAt,
                rowid: rowid,
              ),
          withReferenceMapper: (p0) => p0
              .map(
                (e) => (
                  e.readTable<$BookmarksTable, Bookmark>(table),
                  BaseReferences<_$AppDatabase, $BookmarksTable, Bookmark>(
                    db,
                    table,
                    e,
                  ),
                ),
              )
              .toList(),
          prefetchHooksCallback: null,
        ),
      );
}

typedef $$BookmarksTableProcessedTableManager =
    ProcessedTableManager<
      _$AppDatabase,
      $BookmarksTable,
      Bookmark,
      $$BookmarksTableFilterComposer,
      $$BookmarksTableOrderingComposer,
      $$BookmarksTableAnnotationComposer,
      $$BookmarksTableCreateCompanionBuilder,
      $$BookmarksTableUpdateCompanionBuilder,
      (Bookmark, BaseReferences<_$AppDatabase, $BookmarksTable, Bookmark>),
      Bookmark,
      PrefetchHooks Function()
    >;
typedef $$AppSettingsTableCreateCompanionBuilder =
    AppSettingsCompanion Function({
      required String key,
      required String profileType,
      required String scope,
      required String name,
      required String value,
      required int updatedAt,
      Value<int> rowid,
    });
typedef $$AppSettingsTableUpdateCompanionBuilder =
    AppSettingsCompanion Function({
      Value<String> key,
      Value<String> profileType,
      Value<String> scope,
      Value<String> name,
      Value<String> value,
      Value<int> updatedAt,
      Value<int> rowid,
    });

class $$AppSettingsTableFilterComposer
    extends Composer<_$AppDatabase, $AppSettingsTable> {
  $$AppSettingsTableFilterComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnFilters<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get scope => $composableBuilder(
    column: $table.scope,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get name => $composableBuilder(
    column: $table.name,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get value => $composableBuilder(
    column: $table.value,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnFilters(column),
  );
}

class $$AppSettingsTableOrderingComposer
    extends Composer<_$AppDatabase, $AppSettingsTable> {
  $$AppSettingsTableOrderingComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnOrderings<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get scope => $composableBuilder(
    column: $table.scope,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get name => $composableBuilder(
    column: $table.name,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get value => $composableBuilder(
    column: $table.value,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnOrderings(column),
  );
}

class $$AppSettingsTableAnnotationComposer
    extends Composer<_$AppDatabase, $AppSettingsTable> {
  $$AppSettingsTableAnnotationComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  GeneratedColumn<String> get key =>
      $composableBuilder(column: $table.key, builder: (column) => column);

  GeneratedColumn<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => column,
  );

  GeneratedColumn<String> get scope =>
      $composableBuilder(column: $table.scope, builder: (column) => column);

  GeneratedColumn<String> get name =>
      $composableBuilder(column: $table.name, builder: (column) => column);

  GeneratedColumn<String> get value =>
      $composableBuilder(column: $table.value, builder: (column) => column);

  GeneratedColumn<int> get updatedAt =>
      $composableBuilder(column: $table.updatedAt, builder: (column) => column);
}

class $$AppSettingsTableTableManager
    extends
        RootTableManager<
          _$AppDatabase,
          $AppSettingsTable,
          AppSetting,
          $$AppSettingsTableFilterComposer,
          $$AppSettingsTableOrderingComposer,
          $$AppSettingsTableAnnotationComposer,
          $$AppSettingsTableCreateCompanionBuilder,
          $$AppSettingsTableUpdateCompanionBuilder,
          (
            AppSetting,
            BaseReferences<_$AppDatabase, $AppSettingsTable, AppSetting>,
          ),
          AppSetting,
          PrefetchHooks Function()
        > {
  $$AppSettingsTableTableManager(_$AppDatabase db, $AppSettingsTable table)
    : super(
        TableManagerState(
          db: db,
          table: table,
          createFilteringComposer: () =>
              $$AppSettingsTableFilterComposer($db: db, $table: table),
          createOrderingComposer: () =>
              $$AppSettingsTableOrderingComposer($db: db, $table: table),
          createComputedFieldComposer: () =>
              $$AppSettingsTableAnnotationComposer($db: db, $table: table),
          updateCompanionCallback:
              ({
                Value<String> key = const Value.absent(),
                Value<String> profileType = const Value.absent(),
                Value<String> scope = const Value.absent(),
                Value<String> name = const Value.absent(),
                Value<String> value = const Value.absent(),
                Value<int> updatedAt = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => AppSettingsCompanion(
                key: key,
                profileType: profileType,
                scope: scope,
                name: name,
                value: value,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          createCompanionCallback:
              ({
                required String key,
                required String profileType,
                required String scope,
                required String name,
                required String value,
                required int updatedAt,
                Value<int> rowid = const Value.absent(),
              }) => AppSettingsCompanion.insert(
                key: key,
                profileType: profileType,
                scope: scope,
                name: name,
                value: value,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          withReferenceMapper: (p0) => p0
              .map(
                (e) => (
                  e.readTable<$AppSettingsTable, AppSetting>(table),
                  BaseReferences<_$AppDatabase, $AppSettingsTable, AppSetting>(
                    db,
                    table,
                    e,
                  ),
                ),
              )
              .toList(),
          prefetchHooksCallback: null,
        ),
      );
}

typedef $$AppSettingsTableProcessedTableManager =
    ProcessedTableManager<
      _$AppDatabase,
      $AppSettingsTable,
      AppSetting,
      $$AppSettingsTableFilterComposer,
      $$AppSettingsTableOrderingComposer,
      $$AppSettingsTableAnnotationComposer,
      $$AppSettingsTableCreateCompanionBuilder,
      $$AppSettingsTableUpdateCompanionBuilder,
      (
        AppSetting,
        BaseReferences<_$AppDatabase, $AppSettingsTable, AppSetting>,
      ),
      AppSetting,
      PrefetchHooks Function()
    >;
typedef $$DownloadTasksTableCreateCompanionBuilder =
    DownloadTasksCompanion Function({
      required String id,
      required String profileType,
      required String mediaId,
      required String title,
      Value<String> posterUrl,
      Value<String> sourceLabel,
      required String url,
      required String filePath,
      Value<String> status,
      Value<String> error,
      Value<int> totalBytes,
      Value<int> downloadedBytes,
      Value<String> etag,
      Value<bool> supportsRange,
      required int createdAt,
      required int updatedAt,
      Value<int> rowid,
    });
typedef $$DownloadTasksTableUpdateCompanionBuilder =
    DownloadTasksCompanion Function({
      Value<String> id,
      Value<String> profileType,
      Value<String> mediaId,
      Value<String> title,
      Value<String> posterUrl,
      Value<String> sourceLabel,
      Value<String> url,
      Value<String> filePath,
      Value<String> status,
      Value<String> error,
      Value<int> totalBytes,
      Value<int> downloadedBytes,
      Value<String> etag,
      Value<bool> supportsRange,
      Value<int> createdAt,
      Value<int> updatedAt,
      Value<int> rowid,
    });

class $$DownloadTasksTableFilterComposer
    extends Composer<_$AppDatabase, $DownloadTasksTable> {
  $$DownloadTasksTableFilterComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnFilters<String> get id => $composableBuilder(
    column: $table.id,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mediaId => $composableBuilder(
    column: $table.mediaId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get posterUrl => $composableBuilder(
    column: $table.posterUrl,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get sourceLabel => $composableBuilder(
    column: $table.sourceLabel,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get url => $composableBuilder(
    column: $table.url,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get filePath => $composableBuilder(
    column: $table.filePath,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get status => $composableBuilder(
    column: $table.status,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get error => $composableBuilder(
    column: $table.error,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get totalBytes => $composableBuilder(
    column: $table.totalBytes,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get downloadedBytes => $composableBuilder(
    column: $table.downloadedBytes,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get etag => $composableBuilder(
    column: $table.etag,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<bool> get supportsRange => $composableBuilder(
    column: $table.supportsRange,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get createdAt => $composableBuilder(
    column: $table.createdAt,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnFilters(column),
  );
}

class $$DownloadTasksTableOrderingComposer
    extends Composer<_$AppDatabase, $DownloadTasksTable> {
  $$DownloadTasksTableOrderingComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnOrderings<String> get id => $composableBuilder(
    column: $table.id,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mediaId => $composableBuilder(
    column: $table.mediaId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get posterUrl => $composableBuilder(
    column: $table.posterUrl,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get sourceLabel => $composableBuilder(
    column: $table.sourceLabel,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get url => $composableBuilder(
    column: $table.url,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get filePath => $composableBuilder(
    column: $table.filePath,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get status => $composableBuilder(
    column: $table.status,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get error => $composableBuilder(
    column: $table.error,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get totalBytes => $composableBuilder(
    column: $table.totalBytes,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get downloadedBytes => $composableBuilder(
    column: $table.downloadedBytes,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get etag => $composableBuilder(
    column: $table.etag,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<bool> get supportsRange => $composableBuilder(
    column: $table.supportsRange,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get createdAt => $composableBuilder(
    column: $table.createdAt,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnOrderings(column),
  );
}

class $$DownloadTasksTableAnnotationComposer
    extends Composer<_$AppDatabase, $DownloadTasksTable> {
  $$DownloadTasksTableAnnotationComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  GeneratedColumn<String> get id =>
      $composableBuilder(column: $table.id, builder: (column) => column);

  GeneratedColumn<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => column,
  );

  GeneratedColumn<String> get mediaId =>
      $composableBuilder(column: $table.mediaId, builder: (column) => column);

  GeneratedColumn<String> get title =>
      $composableBuilder(column: $table.title, builder: (column) => column);

  GeneratedColumn<String> get posterUrl =>
      $composableBuilder(column: $table.posterUrl, builder: (column) => column);

  GeneratedColumn<String> get sourceLabel => $composableBuilder(
    column: $table.sourceLabel,
    builder: (column) => column,
  );

  GeneratedColumn<String> get url =>
      $composableBuilder(column: $table.url, builder: (column) => column);

  GeneratedColumn<String> get filePath =>
      $composableBuilder(column: $table.filePath, builder: (column) => column);

  GeneratedColumn<String> get status =>
      $composableBuilder(column: $table.status, builder: (column) => column);

  GeneratedColumn<String> get error =>
      $composableBuilder(column: $table.error, builder: (column) => column);

  GeneratedColumn<int> get totalBytes => $composableBuilder(
    column: $table.totalBytes,
    builder: (column) => column,
  );

  GeneratedColumn<int> get downloadedBytes => $composableBuilder(
    column: $table.downloadedBytes,
    builder: (column) => column,
  );

  GeneratedColumn<String> get etag =>
      $composableBuilder(column: $table.etag, builder: (column) => column);

  GeneratedColumn<bool> get supportsRange => $composableBuilder(
    column: $table.supportsRange,
    builder: (column) => column,
  );

  GeneratedColumn<int> get createdAt =>
      $composableBuilder(column: $table.createdAt, builder: (column) => column);

  GeneratedColumn<int> get updatedAt =>
      $composableBuilder(column: $table.updatedAt, builder: (column) => column);
}

class $$DownloadTasksTableTableManager
    extends
        RootTableManager<
          _$AppDatabase,
          $DownloadTasksTable,
          DownloadTask,
          $$DownloadTasksTableFilterComposer,
          $$DownloadTasksTableOrderingComposer,
          $$DownloadTasksTableAnnotationComposer,
          $$DownloadTasksTableCreateCompanionBuilder,
          $$DownloadTasksTableUpdateCompanionBuilder,
          (
            DownloadTask,
            BaseReferences<_$AppDatabase, $DownloadTasksTable, DownloadTask>,
          ),
          DownloadTask,
          PrefetchHooks Function()
        > {
  $$DownloadTasksTableTableManager(_$AppDatabase db, $DownloadTasksTable table)
    : super(
        TableManagerState(
          db: db,
          table: table,
          createFilteringComposer: () =>
              $$DownloadTasksTableFilterComposer($db: db, $table: table),
          createOrderingComposer: () =>
              $$DownloadTasksTableOrderingComposer($db: db, $table: table),
          createComputedFieldComposer: () =>
              $$DownloadTasksTableAnnotationComposer($db: db, $table: table),
          updateCompanionCallback:
              ({
                Value<String> id = const Value.absent(),
                Value<String> profileType = const Value.absent(),
                Value<String> mediaId = const Value.absent(),
                Value<String> title = const Value.absent(),
                Value<String> posterUrl = const Value.absent(),
                Value<String> sourceLabel = const Value.absent(),
                Value<String> url = const Value.absent(),
                Value<String> filePath = const Value.absent(),
                Value<String> status = const Value.absent(),
                Value<String> error = const Value.absent(),
                Value<int> totalBytes = const Value.absent(),
                Value<int> downloadedBytes = const Value.absent(),
                Value<String> etag = const Value.absent(),
                Value<bool> supportsRange = const Value.absent(),
                Value<int> createdAt = const Value.absent(),
                Value<int> updatedAt = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => DownloadTasksCompanion(
                id: id,
                profileType: profileType,
                mediaId: mediaId,
                title: title,
                posterUrl: posterUrl,
                sourceLabel: sourceLabel,
                url: url,
                filePath: filePath,
                status: status,
                error: error,
                totalBytes: totalBytes,
                downloadedBytes: downloadedBytes,
                etag: etag,
                supportsRange: supportsRange,
                createdAt: createdAt,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          createCompanionCallback:
              ({
                required String id,
                required String profileType,
                required String mediaId,
                required String title,
                Value<String> posterUrl = const Value.absent(),
                Value<String> sourceLabel = const Value.absent(),
                required String url,
                required String filePath,
                Value<String> status = const Value.absent(),
                Value<String> error = const Value.absent(),
                Value<int> totalBytes = const Value.absent(),
                Value<int> downloadedBytes = const Value.absent(),
                Value<String> etag = const Value.absent(),
                Value<bool> supportsRange = const Value.absent(),
                required int createdAt,
                required int updatedAt,
                Value<int> rowid = const Value.absent(),
              }) => DownloadTasksCompanion.insert(
                id: id,
                profileType: profileType,
                mediaId: mediaId,
                title: title,
                posterUrl: posterUrl,
                sourceLabel: sourceLabel,
                url: url,
                filePath: filePath,
                status: status,
                error: error,
                totalBytes: totalBytes,
                downloadedBytes: downloadedBytes,
                etag: etag,
                supportsRange: supportsRange,
                createdAt: createdAt,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          withReferenceMapper: (p0) => p0
              .map(
                (e) => (
                  e.readTable<$DownloadTasksTable, DownloadTask>(table),
                  BaseReferences<
                    _$AppDatabase,
                    $DownloadTasksTable,
                    DownloadTask
                  >(db, table, e),
                ),
              )
              .toList(),
          prefetchHooksCallback: null,
        ),
      );
}

typedef $$DownloadTasksTableProcessedTableManager =
    ProcessedTableManager<
      _$AppDatabase,
      $DownloadTasksTable,
      DownloadTask,
      $$DownloadTasksTableFilterComposer,
      $$DownloadTasksTableOrderingComposer,
      $$DownloadTasksTableAnnotationComposer,
      $$DownloadTasksTableCreateCompanionBuilder,
      $$DownloadTasksTableUpdateCompanionBuilder,
      (
        DownloadTask,
        BaseReferences<_$AppDatabase, $DownloadTasksTable, DownloadTask>,
      ),
      DownloadTask,
      PrefetchHooks Function()
    >;
typedef $$LocalizationCacheTableCreateCompanionBuilder =
    LocalizationCacheCompanion Function({
      required String cacheKey,
      Value<String> imdbId,
      Value<String> title,
      required String mode,
      Value<String> voice,
      Value<double> speed,
      Value<String> subtitleUrl,
      Value<String> audioUrl,
      Value<String> voiceManifestUrl,
      Value<String> voiceManifest,
      Value<String> voiceFormat,
      Value<int> voiceCues,
      Value<bool> degraded,
      Value<String> degradedReason,
      required int createdAt,
      required int updatedAt,
      required int lastUsedAt,
      Value<int> artifactVersion,
      Value<int> rowid,
    });
typedef $$LocalizationCacheTableUpdateCompanionBuilder =
    LocalizationCacheCompanion Function({
      Value<String> cacheKey,
      Value<String> imdbId,
      Value<String> title,
      Value<String> mode,
      Value<String> voice,
      Value<double> speed,
      Value<String> subtitleUrl,
      Value<String> audioUrl,
      Value<String> voiceManifestUrl,
      Value<String> voiceManifest,
      Value<String> voiceFormat,
      Value<int> voiceCues,
      Value<bool> degraded,
      Value<String> degradedReason,
      Value<int> createdAt,
      Value<int> updatedAt,
      Value<int> lastUsedAt,
      Value<int> artifactVersion,
      Value<int> rowid,
    });

class $$LocalizationCacheTableFilterComposer
    extends Composer<_$AppDatabase, $LocalizationCacheTable> {
  $$LocalizationCacheTableFilterComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnFilters<String> get cacheKey => $composableBuilder(
    column: $table.cacheKey,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get imdbId => $composableBuilder(
    column: $table.imdbId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mode => $composableBuilder(
    column: $table.mode,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get voice => $composableBuilder(
    column: $table.voice,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<double> get speed => $composableBuilder(
    column: $table.speed,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get subtitleUrl => $composableBuilder(
    column: $table.subtitleUrl,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get audioUrl => $composableBuilder(
    column: $table.audioUrl,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get voiceManifestUrl => $composableBuilder(
    column: $table.voiceManifestUrl,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get voiceManifest => $composableBuilder(
    column: $table.voiceManifest,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get voiceFormat => $composableBuilder(
    column: $table.voiceFormat,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get voiceCues => $composableBuilder(
    column: $table.voiceCues,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<bool> get degraded => $composableBuilder(
    column: $table.degraded,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get degradedReason => $composableBuilder(
    column: $table.degradedReason,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get createdAt => $composableBuilder(
    column: $table.createdAt,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get lastUsedAt => $composableBuilder(
    column: $table.lastUsedAt,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get artifactVersion => $composableBuilder(
    column: $table.artifactVersion,
    builder: (column) => ColumnFilters(column),
  );
}

class $$LocalizationCacheTableOrderingComposer
    extends Composer<_$AppDatabase, $LocalizationCacheTable> {
  $$LocalizationCacheTableOrderingComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnOrderings<String> get cacheKey => $composableBuilder(
    column: $table.cacheKey,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get imdbId => $composableBuilder(
    column: $table.imdbId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mode => $composableBuilder(
    column: $table.mode,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get voice => $composableBuilder(
    column: $table.voice,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<double> get speed => $composableBuilder(
    column: $table.speed,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get subtitleUrl => $composableBuilder(
    column: $table.subtitleUrl,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get audioUrl => $composableBuilder(
    column: $table.audioUrl,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get voiceManifestUrl => $composableBuilder(
    column: $table.voiceManifestUrl,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get voiceManifest => $composableBuilder(
    column: $table.voiceManifest,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get voiceFormat => $composableBuilder(
    column: $table.voiceFormat,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get voiceCues => $composableBuilder(
    column: $table.voiceCues,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<bool> get degraded => $composableBuilder(
    column: $table.degraded,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get degradedReason => $composableBuilder(
    column: $table.degradedReason,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get createdAt => $composableBuilder(
    column: $table.createdAt,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get lastUsedAt => $composableBuilder(
    column: $table.lastUsedAt,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get artifactVersion => $composableBuilder(
    column: $table.artifactVersion,
    builder: (column) => ColumnOrderings(column),
  );
}

class $$LocalizationCacheTableAnnotationComposer
    extends Composer<_$AppDatabase, $LocalizationCacheTable> {
  $$LocalizationCacheTableAnnotationComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  GeneratedColumn<String> get cacheKey =>
      $composableBuilder(column: $table.cacheKey, builder: (column) => column);

  GeneratedColumn<String> get imdbId =>
      $composableBuilder(column: $table.imdbId, builder: (column) => column);

  GeneratedColumn<String> get title =>
      $composableBuilder(column: $table.title, builder: (column) => column);

  GeneratedColumn<String> get mode =>
      $composableBuilder(column: $table.mode, builder: (column) => column);

  GeneratedColumn<String> get voice =>
      $composableBuilder(column: $table.voice, builder: (column) => column);

  GeneratedColumn<double> get speed =>
      $composableBuilder(column: $table.speed, builder: (column) => column);

  GeneratedColumn<String> get subtitleUrl => $composableBuilder(
    column: $table.subtitleUrl,
    builder: (column) => column,
  );

  GeneratedColumn<String> get audioUrl =>
      $composableBuilder(column: $table.audioUrl, builder: (column) => column);

  GeneratedColumn<String> get voiceManifestUrl => $composableBuilder(
    column: $table.voiceManifestUrl,
    builder: (column) => column,
  );

  GeneratedColumn<String> get voiceManifest => $composableBuilder(
    column: $table.voiceManifest,
    builder: (column) => column,
  );

  GeneratedColumn<String> get voiceFormat => $composableBuilder(
    column: $table.voiceFormat,
    builder: (column) => column,
  );

  GeneratedColumn<int> get voiceCues =>
      $composableBuilder(column: $table.voiceCues, builder: (column) => column);

  GeneratedColumn<bool> get degraded =>
      $composableBuilder(column: $table.degraded, builder: (column) => column);

  GeneratedColumn<String> get degradedReason => $composableBuilder(
    column: $table.degradedReason,
    builder: (column) => column,
  );

  GeneratedColumn<int> get createdAt =>
      $composableBuilder(column: $table.createdAt, builder: (column) => column);

  GeneratedColumn<int> get updatedAt =>
      $composableBuilder(column: $table.updatedAt, builder: (column) => column);

  GeneratedColumn<int> get lastUsedAt => $composableBuilder(
    column: $table.lastUsedAt,
    builder: (column) => column,
  );

  GeneratedColumn<int> get artifactVersion => $composableBuilder(
    column: $table.artifactVersion,
    builder: (column) => column,
  );
}

class $$LocalizationCacheTableTableManager
    extends
        RootTableManager<
          _$AppDatabase,
          $LocalizationCacheTable,
          LocalizationCacheData,
          $$LocalizationCacheTableFilterComposer,
          $$LocalizationCacheTableOrderingComposer,
          $$LocalizationCacheTableAnnotationComposer,
          $$LocalizationCacheTableCreateCompanionBuilder,
          $$LocalizationCacheTableUpdateCompanionBuilder,
          (
            LocalizationCacheData,
            BaseReferences<
              _$AppDatabase,
              $LocalizationCacheTable,
              LocalizationCacheData
            >,
          ),
          LocalizationCacheData,
          PrefetchHooks Function()
        > {
  $$LocalizationCacheTableTableManager(
    _$AppDatabase db,
    $LocalizationCacheTable table,
  ) : super(
        TableManagerState(
          db: db,
          table: table,
          createFilteringComposer: () =>
              $$LocalizationCacheTableFilterComposer($db: db, $table: table),
          createOrderingComposer: () =>
              $$LocalizationCacheTableOrderingComposer($db: db, $table: table),
          createComputedFieldComposer: () =>
              $$LocalizationCacheTableAnnotationComposer(
                $db: db,
                $table: table,
              ),
          updateCompanionCallback:
              ({
                Value<String> cacheKey = const Value.absent(),
                Value<String> imdbId = const Value.absent(),
                Value<String> title = const Value.absent(),
                Value<String> mode = const Value.absent(),
                Value<String> voice = const Value.absent(),
                Value<double> speed = const Value.absent(),
                Value<String> subtitleUrl = const Value.absent(),
                Value<String> audioUrl = const Value.absent(),
                Value<String> voiceManifestUrl = const Value.absent(),
                Value<String> voiceManifest = const Value.absent(),
                Value<String> voiceFormat = const Value.absent(),
                Value<int> voiceCues = const Value.absent(),
                Value<bool> degraded = const Value.absent(),
                Value<String> degradedReason = const Value.absent(),
                Value<int> createdAt = const Value.absent(),
                Value<int> updatedAt = const Value.absent(),
                Value<int> lastUsedAt = const Value.absent(),
                Value<int> artifactVersion = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => LocalizationCacheCompanion(
                cacheKey: cacheKey,
                imdbId: imdbId,
                title: title,
                mode: mode,
                voice: voice,
                speed: speed,
                subtitleUrl: subtitleUrl,
                audioUrl: audioUrl,
                voiceManifestUrl: voiceManifestUrl,
                voiceManifest: voiceManifest,
                voiceFormat: voiceFormat,
                voiceCues: voiceCues,
                degraded: degraded,
                degradedReason: degradedReason,
                createdAt: createdAt,
                updatedAt: updatedAt,
                lastUsedAt: lastUsedAt,
                artifactVersion: artifactVersion,
                rowid: rowid,
              ),
          createCompanionCallback:
              ({
                required String cacheKey,
                Value<String> imdbId = const Value.absent(),
                Value<String> title = const Value.absent(),
                required String mode,
                Value<String> voice = const Value.absent(),
                Value<double> speed = const Value.absent(),
                Value<String> subtitleUrl = const Value.absent(),
                Value<String> audioUrl = const Value.absent(),
                Value<String> voiceManifestUrl = const Value.absent(),
                Value<String> voiceManifest = const Value.absent(),
                Value<String> voiceFormat = const Value.absent(),
                Value<int> voiceCues = const Value.absent(),
                Value<bool> degraded = const Value.absent(),
                Value<String> degradedReason = const Value.absent(),
                required int createdAt,
                required int updatedAt,
                required int lastUsedAt,
                Value<int> artifactVersion = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => LocalizationCacheCompanion.insert(
                cacheKey: cacheKey,
                imdbId: imdbId,
                title: title,
                mode: mode,
                voice: voice,
                speed: speed,
                subtitleUrl: subtitleUrl,
                audioUrl: audioUrl,
                voiceManifestUrl: voiceManifestUrl,
                voiceManifest: voiceManifest,
                voiceFormat: voiceFormat,
                voiceCues: voiceCues,
                degraded: degraded,
                degradedReason: degradedReason,
                createdAt: createdAt,
                updatedAt: updatedAt,
                lastUsedAt: lastUsedAt,
                artifactVersion: artifactVersion,
                rowid: rowid,
              ),
          withReferenceMapper: (p0) => p0
              .map(
                (e) => (
                  e.readTable<$LocalizationCacheTable, LocalizationCacheData>(
                    table,
                  ),
                  BaseReferences<
                    _$AppDatabase,
                    $LocalizationCacheTable,
                    LocalizationCacheData
                  >(db, table, e),
                ),
              )
              .toList(),
          prefetchHooksCallback: null,
        ),
      );
}

typedef $$LocalizationCacheTableProcessedTableManager =
    ProcessedTableManager<
      _$AppDatabase,
      $LocalizationCacheTable,
      LocalizationCacheData,
      $$LocalizationCacheTableFilterComposer,
      $$LocalizationCacheTableOrderingComposer,
      $$LocalizationCacheTableAnnotationComposer,
      $$LocalizationCacheTableCreateCompanionBuilder,
      $$LocalizationCacheTableUpdateCompanionBuilder,
      (
        LocalizationCacheData,
        BaseReferences<
          _$AppDatabase,
          $LocalizationCacheTable,
          LocalizationCacheData
        >,
      ),
      LocalizationCacheData,
      PrefetchHooks Function()
    >;
typedef $$LocalizationClipsTableCreateCompanionBuilder =
    LocalizationClipsCompanion Function({
      required String cacheKey,
      required String clipName,
      Value<String> localPath,
      Value<Uint8List?> data,
      Value<int> sizeBytes,
      required int updatedAt,
      Value<int> rowid,
    });
typedef $$LocalizationClipsTableUpdateCompanionBuilder =
    LocalizationClipsCompanion Function({
      Value<String> cacheKey,
      Value<String> clipName,
      Value<String> localPath,
      Value<Uint8List?> data,
      Value<int> sizeBytes,
      Value<int> updatedAt,
      Value<int> rowid,
    });

class $$LocalizationClipsTableFilterComposer
    extends Composer<_$AppDatabase, $LocalizationClipsTable> {
  $$LocalizationClipsTableFilterComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnFilters<String> get cacheKey => $composableBuilder(
    column: $table.cacheKey,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get clipName => $composableBuilder(
    column: $table.clipName,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get localPath => $composableBuilder(
    column: $table.localPath,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<Uint8List> get data => $composableBuilder(
    column: $table.data,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get sizeBytes => $composableBuilder(
    column: $table.sizeBytes,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnFilters(column),
  );
}

class $$LocalizationClipsTableOrderingComposer
    extends Composer<_$AppDatabase, $LocalizationClipsTable> {
  $$LocalizationClipsTableOrderingComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnOrderings<String> get cacheKey => $composableBuilder(
    column: $table.cacheKey,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get clipName => $composableBuilder(
    column: $table.clipName,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get localPath => $composableBuilder(
    column: $table.localPath,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<Uint8List> get data => $composableBuilder(
    column: $table.data,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get sizeBytes => $composableBuilder(
    column: $table.sizeBytes,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnOrderings(column),
  );
}

class $$LocalizationClipsTableAnnotationComposer
    extends Composer<_$AppDatabase, $LocalizationClipsTable> {
  $$LocalizationClipsTableAnnotationComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  GeneratedColumn<String> get cacheKey =>
      $composableBuilder(column: $table.cacheKey, builder: (column) => column);

  GeneratedColumn<String> get clipName =>
      $composableBuilder(column: $table.clipName, builder: (column) => column);

  GeneratedColumn<String> get localPath =>
      $composableBuilder(column: $table.localPath, builder: (column) => column);

  GeneratedColumn<Uint8List> get data =>
      $composableBuilder(column: $table.data, builder: (column) => column);

  GeneratedColumn<int> get sizeBytes =>
      $composableBuilder(column: $table.sizeBytes, builder: (column) => column);

  GeneratedColumn<int> get updatedAt =>
      $composableBuilder(column: $table.updatedAt, builder: (column) => column);
}

class $$LocalizationClipsTableTableManager
    extends
        RootTableManager<
          _$AppDatabase,
          $LocalizationClipsTable,
          LocalizationClip,
          $$LocalizationClipsTableFilterComposer,
          $$LocalizationClipsTableOrderingComposer,
          $$LocalizationClipsTableAnnotationComposer,
          $$LocalizationClipsTableCreateCompanionBuilder,
          $$LocalizationClipsTableUpdateCompanionBuilder,
          (
            LocalizationClip,
            BaseReferences<
              _$AppDatabase,
              $LocalizationClipsTable,
              LocalizationClip
            >,
          ),
          LocalizationClip,
          PrefetchHooks Function()
        > {
  $$LocalizationClipsTableTableManager(
    _$AppDatabase db,
    $LocalizationClipsTable table,
  ) : super(
        TableManagerState(
          db: db,
          table: table,
          createFilteringComposer: () =>
              $$LocalizationClipsTableFilterComposer($db: db, $table: table),
          createOrderingComposer: () =>
              $$LocalizationClipsTableOrderingComposer($db: db, $table: table),
          createComputedFieldComposer: () =>
              $$LocalizationClipsTableAnnotationComposer(
                $db: db,
                $table: table,
              ),
          updateCompanionCallback:
              ({
                Value<String> cacheKey = const Value.absent(),
                Value<String> clipName = const Value.absent(),
                Value<String> localPath = const Value.absent(),
                Value<Uint8List?> data = const Value.absent(),
                Value<int> sizeBytes = const Value.absent(),
                Value<int> updatedAt = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => LocalizationClipsCompanion(
                cacheKey: cacheKey,
                clipName: clipName,
                localPath: localPath,
                data: data,
                sizeBytes: sizeBytes,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          createCompanionCallback:
              ({
                required String cacheKey,
                required String clipName,
                Value<String> localPath = const Value.absent(),
                Value<Uint8List?> data = const Value.absent(),
                Value<int> sizeBytes = const Value.absent(),
                required int updatedAt,
                Value<int> rowid = const Value.absent(),
              }) => LocalizationClipsCompanion.insert(
                cacheKey: cacheKey,
                clipName: clipName,
                localPath: localPath,
                data: data,
                sizeBytes: sizeBytes,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          withReferenceMapper: (p0) => p0
              .map(
                (e) => (
                  e.readTable<$LocalizationClipsTable, LocalizationClip>(table),
                  BaseReferences<
                    _$AppDatabase,
                    $LocalizationClipsTable,
                    LocalizationClip
                  >(db, table, e),
                ),
              )
              .toList(),
          prefetchHooksCallback: null,
        ),
      );
}

typedef $$LocalizationClipsTableProcessedTableManager =
    ProcessedTableManager<
      _$AppDatabase,
      $LocalizationClipsTable,
      LocalizationClip,
      $$LocalizationClipsTableFilterComposer,
      $$LocalizationClipsTableOrderingComposer,
      $$LocalizationClipsTableAnnotationComposer,
      $$LocalizationClipsTableCreateCompanionBuilder,
      $$LocalizationClipsTableUpdateCompanionBuilder,
      (
        LocalizationClip,
        BaseReferences<
          _$AppDatabase,
          $LocalizationClipsTable,
          LocalizationClip
        >,
      ),
      LocalizationClip,
      PrefetchHooks Function()
    >;
typedef $$CollectionsTableCreateCompanionBuilder =
    CollectionsCompanion Function({
      required String key,
      required String profileType,
      required String id,
      required String name,
      required int createdAt,
      required int updatedAt,
      Value<int> rowid,
    });
typedef $$CollectionsTableUpdateCompanionBuilder =
    CollectionsCompanion Function({
      Value<String> key,
      Value<String> profileType,
      Value<String> id,
      Value<String> name,
      Value<int> createdAt,
      Value<int> updatedAt,
      Value<int> rowid,
    });

class $$CollectionsTableFilterComposer
    extends Composer<_$AppDatabase, $CollectionsTable> {
  $$CollectionsTableFilterComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnFilters<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get id => $composableBuilder(
    column: $table.id,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get name => $composableBuilder(
    column: $table.name,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get createdAt => $composableBuilder(
    column: $table.createdAt,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnFilters(column),
  );
}

class $$CollectionsTableOrderingComposer
    extends Composer<_$AppDatabase, $CollectionsTable> {
  $$CollectionsTableOrderingComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnOrderings<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get id => $composableBuilder(
    column: $table.id,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get name => $composableBuilder(
    column: $table.name,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get createdAt => $composableBuilder(
    column: $table.createdAt,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get updatedAt => $composableBuilder(
    column: $table.updatedAt,
    builder: (column) => ColumnOrderings(column),
  );
}

class $$CollectionsTableAnnotationComposer
    extends Composer<_$AppDatabase, $CollectionsTable> {
  $$CollectionsTableAnnotationComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  GeneratedColumn<String> get key =>
      $composableBuilder(column: $table.key, builder: (column) => column);

  GeneratedColumn<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => column,
  );

  GeneratedColumn<String> get id =>
      $composableBuilder(column: $table.id, builder: (column) => column);

  GeneratedColumn<String> get name =>
      $composableBuilder(column: $table.name, builder: (column) => column);

  GeneratedColumn<int> get createdAt =>
      $composableBuilder(column: $table.createdAt, builder: (column) => column);

  GeneratedColumn<int> get updatedAt =>
      $composableBuilder(column: $table.updatedAt, builder: (column) => column);
}

class $$CollectionsTableTableManager
    extends
        RootTableManager<
          _$AppDatabase,
          $CollectionsTable,
          CollectionRow,
          $$CollectionsTableFilterComposer,
          $$CollectionsTableOrderingComposer,
          $$CollectionsTableAnnotationComposer,
          $$CollectionsTableCreateCompanionBuilder,
          $$CollectionsTableUpdateCompanionBuilder,
          (
            CollectionRow,
            BaseReferences<_$AppDatabase, $CollectionsTable, CollectionRow>,
          ),
          CollectionRow,
          PrefetchHooks Function()
        > {
  $$CollectionsTableTableManager(_$AppDatabase db, $CollectionsTable table)
    : super(
        TableManagerState(
          db: db,
          table: table,
          createFilteringComposer: () =>
              $$CollectionsTableFilterComposer($db: db, $table: table),
          createOrderingComposer: () =>
              $$CollectionsTableOrderingComposer($db: db, $table: table),
          createComputedFieldComposer: () =>
              $$CollectionsTableAnnotationComposer($db: db, $table: table),
          updateCompanionCallback:
              ({
                Value<String> key = const Value.absent(),
                Value<String> profileType = const Value.absent(),
                Value<String> id = const Value.absent(),
                Value<String> name = const Value.absent(),
                Value<int> createdAt = const Value.absent(),
                Value<int> updatedAt = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => CollectionsCompanion(
                key: key,
                profileType: profileType,
                id: id,
                name: name,
                createdAt: createdAt,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          createCompanionCallback:
              ({
                required String key,
                required String profileType,
                required String id,
                required String name,
                required int createdAt,
                required int updatedAt,
                Value<int> rowid = const Value.absent(),
              }) => CollectionsCompanion.insert(
                key: key,
                profileType: profileType,
                id: id,
                name: name,
                createdAt: createdAt,
                updatedAt: updatedAt,
                rowid: rowid,
              ),
          withReferenceMapper: (p0) => p0
              .map(
                (e) => (
                  e.readTable<$CollectionsTable, CollectionRow>(table),
                  BaseReferences<
                    _$AppDatabase,
                    $CollectionsTable,
                    CollectionRow
                  >(db, table, e),
                ),
              )
              .toList(),
          prefetchHooksCallback: null,
        ),
      );
}

typedef $$CollectionsTableProcessedTableManager =
    ProcessedTableManager<
      _$AppDatabase,
      $CollectionsTable,
      CollectionRow,
      $$CollectionsTableFilterComposer,
      $$CollectionsTableOrderingComposer,
      $$CollectionsTableAnnotationComposer,
      $$CollectionsTableCreateCompanionBuilder,
      $$CollectionsTableUpdateCompanionBuilder,
      (
        CollectionRow,
        BaseReferences<_$AppDatabase, $CollectionsTable, CollectionRow>,
      ),
      CollectionRow,
      PrefetchHooks Function()
    >;
typedef $$CollectionItemsTableCreateCompanionBuilder =
    CollectionItemsCompanion Function({
      required String key,
      required String profileType,
      required String collectionId,
      required String mediaId,
      required String title,
      Value<String> mediaType,
      Value<String> posterUrl,
      Value<String> backdropUrl,
      Value<int> year,
      Value<String> mediaJson,
      required int addedAt,
      Value<int> rowid,
    });
typedef $$CollectionItemsTableUpdateCompanionBuilder =
    CollectionItemsCompanion Function({
      Value<String> key,
      Value<String> profileType,
      Value<String> collectionId,
      Value<String> mediaId,
      Value<String> title,
      Value<String> mediaType,
      Value<String> posterUrl,
      Value<String> backdropUrl,
      Value<int> year,
      Value<String> mediaJson,
      Value<int> addedAt,
      Value<int> rowid,
    });

class $$CollectionItemsTableFilterComposer
    extends Composer<_$AppDatabase, $CollectionItemsTable> {
  $$CollectionItemsTableFilterComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnFilters<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get collectionId => $composableBuilder(
    column: $table.collectionId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mediaId => $composableBuilder(
    column: $table.mediaId,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mediaType => $composableBuilder(
    column: $table.mediaType,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get posterUrl => $composableBuilder(
    column: $table.posterUrl,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get backdropUrl => $composableBuilder(
    column: $table.backdropUrl,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get year => $composableBuilder(
    column: $table.year,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<String> get mediaJson => $composableBuilder(
    column: $table.mediaJson,
    builder: (column) => ColumnFilters(column),
  );

  ColumnFilters<int> get addedAt => $composableBuilder(
    column: $table.addedAt,
    builder: (column) => ColumnFilters(column),
  );
}

class $$CollectionItemsTableOrderingComposer
    extends Composer<_$AppDatabase, $CollectionItemsTable> {
  $$CollectionItemsTableOrderingComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  ColumnOrderings<String> get key => $composableBuilder(
    column: $table.key,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get collectionId => $composableBuilder(
    column: $table.collectionId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mediaId => $composableBuilder(
    column: $table.mediaId,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get title => $composableBuilder(
    column: $table.title,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mediaType => $composableBuilder(
    column: $table.mediaType,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get posterUrl => $composableBuilder(
    column: $table.posterUrl,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get backdropUrl => $composableBuilder(
    column: $table.backdropUrl,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get year => $composableBuilder(
    column: $table.year,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<String> get mediaJson => $composableBuilder(
    column: $table.mediaJson,
    builder: (column) => ColumnOrderings(column),
  );

  ColumnOrderings<int> get addedAt => $composableBuilder(
    column: $table.addedAt,
    builder: (column) => ColumnOrderings(column),
  );
}

class $$CollectionItemsTableAnnotationComposer
    extends Composer<_$AppDatabase, $CollectionItemsTable> {
  $$CollectionItemsTableAnnotationComposer({
    required super.$db,
    required super.$table,
    super.joinBuilder,
    super.$addJoinBuilderToRootComposer,
    super.$removeJoinBuilderFromRootComposer,
  });
  GeneratedColumn<String> get key =>
      $composableBuilder(column: $table.key, builder: (column) => column);

  GeneratedColumn<String> get profileType => $composableBuilder(
    column: $table.profileType,
    builder: (column) => column,
  );

  GeneratedColumn<String> get collectionId => $composableBuilder(
    column: $table.collectionId,
    builder: (column) => column,
  );

  GeneratedColumn<String> get mediaId =>
      $composableBuilder(column: $table.mediaId, builder: (column) => column);

  GeneratedColumn<String> get title =>
      $composableBuilder(column: $table.title, builder: (column) => column);

  GeneratedColumn<String> get mediaType =>
      $composableBuilder(column: $table.mediaType, builder: (column) => column);

  GeneratedColumn<String> get posterUrl =>
      $composableBuilder(column: $table.posterUrl, builder: (column) => column);

  GeneratedColumn<String> get backdropUrl => $composableBuilder(
    column: $table.backdropUrl,
    builder: (column) => column,
  );

  GeneratedColumn<int> get year =>
      $composableBuilder(column: $table.year, builder: (column) => column);

  GeneratedColumn<String> get mediaJson =>
      $composableBuilder(column: $table.mediaJson, builder: (column) => column);

  GeneratedColumn<int> get addedAt =>
      $composableBuilder(column: $table.addedAt, builder: (column) => column);
}

class $$CollectionItemsTableTableManager
    extends
        RootTableManager<
          _$AppDatabase,
          $CollectionItemsTable,
          CollectionItemRow,
          $$CollectionItemsTableFilterComposer,
          $$CollectionItemsTableOrderingComposer,
          $$CollectionItemsTableAnnotationComposer,
          $$CollectionItemsTableCreateCompanionBuilder,
          $$CollectionItemsTableUpdateCompanionBuilder,
          (
            CollectionItemRow,
            BaseReferences<
              _$AppDatabase,
              $CollectionItemsTable,
              CollectionItemRow
            >,
          ),
          CollectionItemRow,
          PrefetchHooks Function()
        > {
  $$CollectionItemsTableTableManager(
    _$AppDatabase db,
    $CollectionItemsTable table,
  ) : super(
        TableManagerState(
          db: db,
          table: table,
          createFilteringComposer: () =>
              $$CollectionItemsTableFilterComposer($db: db, $table: table),
          createOrderingComposer: () =>
              $$CollectionItemsTableOrderingComposer($db: db, $table: table),
          createComputedFieldComposer: () =>
              $$CollectionItemsTableAnnotationComposer($db: db, $table: table),
          updateCompanionCallback:
              ({
                Value<String> key = const Value.absent(),
                Value<String> profileType = const Value.absent(),
                Value<String> collectionId = const Value.absent(),
                Value<String> mediaId = const Value.absent(),
                Value<String> title = const Value.absent(),
                Value<String> mediaType = const Value.absent(),
                Value<String> posterUrl = const Value.absent(),
                Value<String> backdropUrl = const Value.absent(),
                Value<int> year = const Value.absent(),
                Value<String> mediaJson = const Value.absent(),
                Value<int> addedAt = const Value.absent(),
                Value<int> rowid = const Value.absent(),
              }) => CollectionItemsCompanion(
                key: key,
                profileType: profileType,
                collectionId: collectionId,
                mediaId: mediaId,
                title: title,
                mediaType: mediaType,
                posterUrl: posterUrl,
                backdropUrl: backdropUrl,
                year: year,
                mediaJson: mediaJson,
                addedAt: addedAt,
                rowid: rowid,
              ),
          createCompanionCallback:
              ({
                required String key,
                required String profileType,
                required String collectionId,
                required String mediaId,
                required String title,
                Value<String> mediaType = const Value.absent(),
                Value<String> posterUrl = const Value.absent(),
                Value<String> backdropUrl = const Value.absent(),
                Value<int> year = const Value.absent(),
                Value<String> mediaJson = const Value.absent(),
                required int addedAt,
                Value<int> rowid = const Value.absent(),
              }) => CollectionItemsCompanion.insert(
                key: key,
                profileType: profileType,
                collectionId: collectionId,
                mediaId: mediaId,
                title: title,
                mediaType: mediaType,
                posterUrl: posterUrl,
                backdropUrl: backdropUrl,
                year: year,
                mediaJson: mediaJson,
                addedAt: addedAt,
                rowid: rowid,
              ),
          withReferenceMapper: (p0) => p0
              .map(
                (e) => (
                  e.readTable<$CollectionItemsTable, CollectionItemRow>(table),
                  BaseReferences<
                    _$AppDatabase,
                    $CollectionItemsTable,
                    CollectionItemRow
                  >(db, table, e),
                ),
              )
              .toList(),
          prefetchHooksCallback: null,
        ),
      );
}

typedef $$CollectionItemsTableProcessedTableManager =
    ProcessedTableManager<
      _$AppDatabase,
      $CollectionItemsTable,
      CollectionItemRow,
      $$CollectionItemsTableFilterComposer,
      $$CollectionItemsTableOrderingComposer,
      $$CollectionItemsTableAnnotationComposer,
      $$CollectionItemsTableCreateCompanionBuilder,
      $$CollectionItemsTableUpdateCompanionBuilder,
      (
        CollectionItemRow,
        BaseReferences<_$AppDatabase, $CollectionItemsTable, CollectionItemRow>,
      ),
      CollectionItemRow,
      PrefetchHooks Function()
    >;

class $AppDatabaseManager {
  final _$AppDatabase _db;
  $AppDatabaseManager(this._db);
  $$WatchProgressTableTableManager get watchProgress =>
      $$WatchProgressTableTableManager(_db, _db.watchProgress);
  $$BookmarksTableTableManager get bookmarks =>
      $$BookmarksTableTableManager(_db, _db.bookmarks);
  $$AppSettingsTableTableManager get appSettings =>
      $$AppSettingsTableTableManager(_db, _db.appSettings);
  $$DownloadTasksTableTableManager get downloadTasks =>
      $$DownloadTasksTableTableManager(_db, _db.downloadTasks);
  $$LocalizationCacheTableTableManager get localizationCache =>
      $$LocalizationCacheTableTableManager(_db, _db.localizationCache);
  $$LocalizationClipsTableTableManager get localizationClips =>
      $$LocalizationClipsTableTableManager(_db, _db.localizationClips);
  $$CollectionsTableTableManager get collections =>
      $$CollectionsTableTableManager(_db, _db.collections);
  $$CollectionItemsTableTableManager get collectionItems =>
      $$CollectionItemsTableTableManager(_db, _db.collectionItems);
}
