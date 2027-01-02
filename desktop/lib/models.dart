/// JSON models mirroring the Go server responses (server/api_*.go).

int asInt(dynamic v) {
  if (v is int) return v;
  if (v is num) return v.toInt();
  if (v is String) return int.tryParse(v) ?? 0;
  return 0;
}

double asDouble(dynamic v) {
  if (v is num) return v.toDouble();
  if (v is String) return double.tryParse(v) ?? 0;
  return 0;
}

String asStr(dynamic v) => v == null ? '' : '$v';

bool asBool(dynamic v) => v == true || v == 1 || v == '1' || v == 'true';

Map<String, dynamic> asMap(dynamic v) =>
    v is Map ? Map<String, dynamic>.from(v) : const <String, dynamic>{};

List<Map<String, dynamic>> asMapList(dynamic v) => (v is List ? v : const [])
    .whereType<Map>()
    .map((e) => Map<String, dynamic>.from(e))
    .toList();

class Library {
  Library({
    required this.id,
    required this.name,
    required this.kind,
    required this.source,
    required this.videoCount,
    required this.matchedCount,
    required this.unmatchedCount,
    this.rootCid = '',
    this.rootPath = '',
    this.scanSettings = const {},
    this.region = '',
    this.nextScheduledAt = '',
  });

  final int id;
  final String name;
  final String kind;
  final String source;
  final int videoCount;
  final int matchedCount;
  final int unmatchedCount;
  final String rootCid;
  final String rootPath;
  final Map<String, dynamic> scanSettings;
  final String region;

  /// 下次定时运行时间（RFC3339 UTC）；定时关闭或没锚点时为空串。
  final String nextScheduledAt;

  int get scanIntervalMinutes => asInt(scanSettings['scan_interval_minutes']);

  factory Library.fromJson(Map<String, dynamic> j) => Library(
    id: asInt(j['id']),
    name: asStr(j['name']),
    kind: asStr(j['kind']),
    source: asStr(j['source']),
    videoCount: asInt(j['video_count']),
    matchedCount: asInt(j['matched_count']),
    unmatchedCount: asInt(j['unmatched_count']),
    rootCid: asStr(j['root_cid']),
    rootPath: asStr(j['root_path']),
    scanSettings: asMap(j['scan_settings']),
    region: asStr(j['region']),
    nextScheduledAt: asStr(j['next_scheduled_at']),
  );
}

class WorkCard {
  WorkCard({
    required this.id,
    required this.kind,
    required this.title,
    required this.year,
    required this.javNumber,
    required this.rating,
    this.ratingSource = '',
    required this.durationSec,
    required this.coverShape,
    required this.posterId,
    required this.poster,
    required this.positionSec,
    required this.progressDuration,
    required this.finished,
    this.episodeCount = 0,
    this.seasonCount = 0,
    this.posterAspect = 0,
  });

  final int id;
  final String kind;
  final String title;
  final int year;
  final String javNumber;
  final double rating;
  final String ratingSource;
  final int durationSec;
  final String coverShape;
  final int posterId;
  final String poster;
  final int positionSec;
  final int progressDuration;
  final bool finished;
  final int episodeCount;
  final int seasonCount;
  final double posterAspect;

  bool get isSeries => kind == 'series';

  factory WorkCard.fromJson(Map<String, dynamic> j) => WorkCard(
    id: asInt(j['id']),
    kind: asStr(j['kind']),
    title: asStr(j['title']),
    year: asInt(j['year']),
    javNumber: asStr(j['jav_number']),
    rating: asDouble(j['rating']),
    ratingSource: asStr(j['rating_source']),
    durationSec: asInt(j['duration_sec']),
    coverShape: asStr(j['cover_shape']),
    posterId: asInt(j['poster_id']),
    poster: asStr(j['poster']),
    positionSec: asInt(j['position_sec']),
    progressDuration: asInt(j['progress_duration']),
    finished: asBool(j['finished']),
    episodeCount: asInt(j['episode_count']),
    seasonCount: asInt(j['season_count']),
    posterAspect: asDouble(j['poster_aspect']),
  );
}

class WorkPage {
  WorkPage({
    required this.items,
    required this.total,
    required this.page,
    required this.limit,
  });

  final List<WorkCard> items;
  final int total;
  final int page;
  final int limit;

  factory WorkPage.fromJson(Map<String, dynamic> j) => WorkPage(
    items: asMapList(j['items']).map(WorkCard.fromJson).toList(),
    total: asInt(j['total']),
    page: asInt(j['page']),
    limit: asInt(j['limit']),
  );
}

class ContinueItem {
  ContinueItem({
    required this.workId,
    required this.title,
    required this.kind,
    required this.positionSec,
    required this.durationSec,
    required this.poster,
    required this.updatedAt,
    this.seriesId = 0,
  });

  final int workId;
  final String title;
  final String kind;
  final int positionSec;
  final int durationSec;
  final String poster;
  final String updatedAt;

  /// 剧集单集所属的剧集 work id（非单集为 0）。
  final int seriesId;

  factory ContinueItem.fromJson(Map<String, dynamic> j) => ContinueItem(
    workId: asInt(j['work_id']),
    title: asStr(j['title']),
    kind: asStr(j['kind']),
    positionSec: asInt(j['position_sec']),
    durationSec: asInt(j['duration_sec']),
    poster: asStr(j['poster']),
    updatedAt: asStr(j['updated_at']),
    seriesId: asInt(j['series_id']),
  );
}

class PersonRef {
  PersonRef({
    required this.id,
    required this.name,
    required this.role,
    this.imageId = 0,
  });
  final int id;
  final String name;
  final String role;
  final int imageId;

  factory PersonRef.fromJson(Map<String, dynamic> j) => PersonRef(
    id: asInt(j['person_id']),
    name: asStr(j['name']),
    role: asStr(j['role']),
    imageId: asInt(j['image_id']),
  );
}

/// 作品详情页人员词条分组：演员（除导演/编剧外的角色）、导演、编剧。
/// 同一人有多条 role 行时按 person id 去重（保留第一条）。
({List<PersonRef> cast, List<PersonRef> directors, List<PersonRef> writers})
groupWorkPersons(List<PersonRef> persons) {
  final seen = <int>{};
  final cast = <PersonRef>[];
  final directors = <PersonRef>[];
  final writers = <PersonRef>[];
  for (final p in persons) {
    if (!seen.add(p.id)) continue;
    switch (p.role) {
      case 'director':
        directors.add(p);
      case 'writer':
        writers.add(p);
      default:
        cast.add(p);
    }
  }
  return (cast: cast, directors: directors, writers: writers);
}

class TagRef {
  TagRef({required this.id, required this.name});
  final int id;
  final String name;

  factory TagRef.fromJson(Map<String, dynamic> j) =>
      TagRef(id: asInt(j['id']), name: asStr(j['name']));
}

class ImageRef {
  ImageRef({required this.id, required this.kind, required this.path});
  final int id;
  final String kind;
  final String path;

  factory ImageRef.fromJson(Map<String, dynamic> j) => ImageRef(
    id: asInt(j['id']),
    kind: asStr(j['kind']),
    path: asStr(j['path']),
  );
}

class MediaFileRef {
  MediaFileRef({
    required this.id,
    required this.fileKind,
    required this.relativePath,
    required this.fileName,
    required this.sizeBytes,
    required this.valid,
    this.libraryId = 0,
    this.libraryName = '',
    this.projection = 'flat',
  });

  final int id;
  final int libraryId;
  final String libraryName;
  final String fileKind;
  final String relativePath;
  final String fileName;
  final int sizeBytes;
  final int valid;
  final String projection;

  factory MediaFileRef.fromJson(Map<String, dynamic> j) => MediaFileRef(
    id: asInt(j['id']),
    libraryId: asInt(j['library_id']),
    libraryName: asStr(j['library_name']),
    fileKind: asStr(j['file_kind']),
    relativePath: asStr(j['relative_path']),
    fileName: asStr(j['file_name']),
    sizeBytes: asInt(j['size_bytes']),
    valid: asInt(j['valid']),
    projection: asStr(j['projection']).isEmpty
        ? 'flat'
        : asStr(j['projection']),
  );
}

class ProgressInfo {
  ProgressInfo({
    required this.positionSec,
    required this.durationSec,
    required this.finished,
    this.audioStreamIndex,
    this.subtitleStreamIndex,
  });

  final int positionSec;
  final int durationSec;
  final bool finished;
  final int? audioStreamIndex;
  final int? subtitleStreamIndex;

  factory ProgressInfo.fromJson(Map<String, dynamic> j) => ProgressInfo(
    positionSec: asInt(j['position_sec']),
    durationSec: asInt(j['duration_sec']),
    finished: asBool(j['finished']),
    audioStreamIndex: j['audio_stream_index'] == null
        ? null
        : asInt(j['audio_stream_index']),
    subtitleStreamIndex: j['subtitle_stream_index'] == null
        ? null
        : asInt(j['subtitle_stream_index']),
  );
}

class ScrapeRecordRef {
  ScrapeRecordRef({
    required this.source,
    required this.status,
    required this.scrapedAt,
    this.sourceId = '',
  });
  final String source;
  final String status;
  final String scrapedAt;
  final String sourceId;

  factory ScrapeRecordRef.fromJson(Map<String, dynamic> j) => ScrapeRecordRef(
    source: asStr(j['source']),
    status: asStr(j['status']),
    scrapedAt: asStr(j['scraped_at']),
    sourceId: asStr(j['source_id']),
  );
}

class WorkDetail {
  WorkDetail({
    required this.id,
    required this.kind,
    required this.title,
    required this.originalTitle,
    required this.year,
    required this.releaseDate,
    required this.durationSec,
    required this.synopsis,
    required this.rating,
    required this.javNumber,
    required this.maker,
    required this.label,
    required this.director,
    required this.seriesName,
    required this.releaseFamily,
    required this.coverShape,
    this.region = '',
    this.regionLabel = '',
    required this.persons,
    required this.tags,
    required this.images,
    required this.files,
    required this.progress,
    this.seriesId = 0,
    this.seasonNumber = 0,
    this.episodeNumber = 0,
    this.seriesTitle = '',
    this.categoryPath = '',
    this.categoryLabel = '',
    this.libraryId = 0,
    this.libraryName = '',
    this.libraryKind = '',
    this.climaxCount = 0,
    this.ratingSource = '',
    this.genres = const [],
    this.isFavorite = 0,
    this.isWatched = 0,
    this.userRating = 0,
    this.scrapable = 1,
    this.scrapeRecords = const [],
    this.playCheck = '',
    this.playCheckDetail = const [],
    this.playCheckedAt = '',
  });

  final int id;
  final String kind;
  final String title;
  final String originalTitle;
  final int year;
  final String releaseDate;
  final int durationSec;
  final String synopsis;
  final double rating;
  final String ratingSource;
  final String javNumber;
  final String maker;
  final String label;
  final String director;
  final String seriesName;
  final String releaseFamily;
  final String region;
  final String regionLabel;
  final String coverShape;
  final List<String> genres;
  final List<PersonRef> persons;
  final List<TagRef> tags;
  final List<ImageRef> images;
  final List<MediaFileRef> files;
  final ProgressInfo? progress;
  final int seriesId;
  final int seasonNumber;
  final int episodeNumber;
  final String seriesTitle;
  final String categoryPath;
  final String categoryLabel;
  final int libraryId;
  final String libraryName;
  final String libraryKind;
  final int climaxCount;
  final int isFavorite;
  final int isWatched;
  final int userRating;

  /// 可刮削：1 = 参与库级刮削，0 = 不参与（可在详情页单独切换）。
  final int scrapable;
  final List<ScrapeRecordRef> scrapeRecords;

  /// 播放体检：'' 未查 | checking | ok | bad | error。
  final String playCheck;
  final List<PlayCheckIssue> playCheckDetail;
  final String playCheckedAt;

  int get posterImageId {
    for (final im in images) {
      if (im.kind == 'poster') return im.id;
    }
    return images.isEmpty ? 0 : images.first.id;
  }

  int get backdropImageId {
    for (final im in images) {
      if (im.kind == 'backdrop') return im.id;
    }
    return 0;
  }

  factory WorkDetail.fromJson(Map<String, dynamic> j) {
    final prog = j['progress'];
    return WorkDetail(
      id: asInt(j['id']),
      kind: asStr(j['kind']),
      title: asStr(j['title']),
      originalTitle: asStr(j['original_title']),
      year: asInt(j['year']),
      releaseDate: asStr(j['release_date']),
      durationSec: asInt(j['duration_sec']),
      synopsis: asStr(j['synopsis']),
      rating: asDouble(j['critic_rating']),
      ratingSource: asStr(j['critic_rating_source']),
      javNumber: asStr(j['jav_number']),
      maker: asStr(j['maker']),
      label: asStr(j['label']),
      director: asStr(j['director']),
      seriesName: asStr(j['series_name']),
      releaseFamily: asStr(j['release_family']),
      region: asStr(j['region']),
      regionLabel: asStr(j['region_label']),
      coverShape: asStr(j['cover_shape']),
      genres: j['genres'] is List
          ? (j['genres'] as List).map((e) => '$e').toList()
          : const [],
      persons: asMapList(j['persons']).map(PersonRef.fromJson).toList(),
      tags: asMapList(j['tags']).map(TagRef.fromJson).toList(),
      images: asMapList(j['images']).map(ImageRef.fromJson).toList(),
      files: asMapList(j['files']).map(MediaFileRef.fromJson).toList(),
      progress: prog is Map
          ? ProgressInfo.fromJson(Map<String, dynamic>.from(prog))
          : null,
      seriesId: asInt(j['series_id']),
      seasonNumber: asInt(j['season_number']),
      episodeNumber: asInt(j['episode_number']),
      seriesTitle: asStr(j['series_title']),
      categoryPath: asStr(j['category_path']),
      categoryLabel: asStr(j['category_label']),
      libraryId: asInt(j['library_id']),
      libraryName: asStr(j['library_name']),
      libraryKind: asStr(j['library_kind']),
      climaxCount: asInt(j['climax_count']),
      isFavorite: asInt(j['is_favorite']),
      isWatched: asInt(j['is_watched']),
      userRating: asInt(j['user_rating']),
      scrapable: j['scrapable'] == null ? 1 : asInt(j['scrapable']),
      scrapeRecords: asMapList(
        j['scrape_records'],
      ).map(ScrapeRecordRef.fromJson).toList(),
      playCheck: asStr(j['play_check']),
      playCheckDetail: asMapList(
        j['play_check_detail'],
      ).map(PlayCheckIssue.fromJson).toList(),
      playCheckedAt: asStr(j['play_checked_at']),
    );
  }
}

/// 播放体检的一条问题（服务端 play_check_detail 数组元素）。
class PlayCheckIssue {
  const PlayCheckIssue({required this.code, required this.text});

  final String code;
  final String text;

  factory PlayCheckIssue.fromJson(Map<String, dynamic> j) =>
      PlayCheckIssue(code: asStr(j['code']), text: asStr(j['text']));
}

/// 播放体检状态（GET/POST /api/works/{id}/play-check 的响应）。
class PlayCheckState {
  const PlayCheckState({
    required this.status,
    required this.detail,
    required this.checkedAt,
    this.stage = '',
    this.done = 0,
    this.total = 0,
  });

  final String status;
  final List<PlayCheckIssue> detail;
  final String checkedAt;

  /// 检查中才有：已结束目标数 / 目标总数 / 正在处理的文件的阶段。
  final String stage;
  final int done;
  final int total;

  factory PlayCheckState.fromJson(Map<String, dynamic> j) => PlayCheckState(
    status: asStr(j['play_check']),
    detail: asMapList(
      j['play_check_detail'],
    ).map(PlayCheckIssue.fromJson).toList(),
    checkedAt: asStr(j['play_checked_at']),
    stage: asStr(j['play_check_stage']),
    done: asInt(j['play_check_done']),
    total: asInt(j['play_check_total']),
  );
}

class PlayPlan {
  PlayPlan({
    required this.level,
    required this.protocol,
    required this.src,
    required this.fallbackSrc,
    required this.processing,
    required this.reason,
    this.playCheck = '',
  });

  final int level;
  final String protocol;
  final String src;
  final String fallbackSrc;
  final bool processing;
  final String reason;

  /// 该文件最近一次播放体检的结论（bad 时播放器自动走分轨兼容）。
  final String playCheck;

  factory PlayPlan.fromJson(Map<String, dynamic> j) => PlayPlan(
    level: asInt(j['level']),
    protocol: asStr(j['protocol']),
    src: asStr(j['src']),
    fallbackSrc: asStr(j['fallbackSrc']),
    processing: asBool(j['processing']),
    reason: asStr(j['reason']),
    playCheck: asStr(j['playCheck']),
  );
}

class LibraryCategory {
  LibraryCategory({
    required this.path,
    required this.label,
    required this.kind,
    required this.workCount,
    required this.videoCount,
    this.episodeCount = 0,
    this.seriesCount = 0,
    this.movieCount = 0,
    this.posterId = 0,
    this.poster = '',
  });

  final String path;
  final String label;
  final String kind;
  final int workCount;
  final int videoCount;
  final int episodeCount;
  final int seriesCount;
  final int movieCount;
  final int posterId;
  final String poster;

  factory LibraryCategory.fromJson(Map<String, dynamic> j) => LibraryCategory(
    path: asStr(j['path']),
    label: asStr(j['label']),
    kind: asStr(j['kind']),
    workCount: asInt(j['work_count']),
    videoCount: asInt(j['video_count']),
    episodeCount: asInt(j['episode_count']),
    seriesCount: asInt(j['series_count']),
    movieCount: asInt(j['movie_count']),
    posterId: asInt(j['poster_id']),
    poster: asStr(j['poster']),
  );
}

class SeriesEpisode {
  SeriesEpisode({
    required this.id,
    required this.title,
    required this.episodeNumber,
    this.durationSec = 0,
    this.positionSec = 0,
    this.progressDuration = 0,
    this.finished = false,
    this.fileId = 0,
    this.relativePath = '',
    this.poster = '',
  });

  final int id;
  final String title;
  final int episodeNumber;
  final int durationSec;
  final int positionSec;
  final int progressDuration;
  final bool finished;
  final int fileId;
  final String relativePath;

  /// Episode still URL (scraped from TMDB) when one exists.
  final String poster;

  factory SeriesEpisode.fromJson(Map<String, dynamic> j) => SeriesEpisode(
    id: asInt(j['id']),
    title: asStr(j['title']),
    episodeNumber: asInt(j['episode_number']),
    durationSec: asInt(j['duration_sec']),
    positionSec: asInt(j['position_sec']),
    progressDuration: asInt(j['progress_duration']),
    finished: asBool(j['finished']),
    fileId: asInt(j['file_id']),
    relativePath: asStr(j['relative_path']),
    poster: asStr(j['poster']),
  );
}

class SeriesSeason {
  SeriesSeason({
    required this.id,
    required this.seasonNumber,
    required this.name,
    required this.episodes,
  });

  final int id;
  final int seasonNumber;
  final String name;
  final List<SeriesEpisode> episodes;

  factory SeriesSeason.fromJson(Map<String, dynamic> j) => SeriesSeason(
    id: asInt(j['id']),
    seasonNumber: asInt(j['season_number']),
    name: asStr(j['name']),
    episodes: asMapList(j['episodes']).map(SeriesEpisode.fromJson).toList(),
  );
}

class SeriesDetail {
  SeriesDetail({
    required this.id,
    required this.title,
    required this.originalTitle,
    required this.year,
    required this.releaseDate,
    required this.endDate,
    required this.synopsis,
    required this.rating,
    this.ratingSource = '',
    required this.genres,
    required this.countries,
    required this.tmdbId,
    required this.posterId,
    required this.backdropId,
    required this.libraryId,
    required this.libraryName,
    required this.categoryPath,
    required this.categoryLabel,
    required this.episodeCount,
    required this.seasons,
    required this.scrapeRecords,
  });

  final int id;
  final String title;
  final String originalTitle;
  final int year;
  final String releaseDate;
  final String endDate;
  final String synopsis;
  final double rating;
  final String ratingSource;
  final List<String> genres;
  final List<String> countries;
  final String tmdbId;
  final int posterId;
  final int backdropId;
  final int libraryId;
  final String libraryName;
  final String categoryPath;
  final String categoryLabel;
  final int episodeCount;
  final List<SeriesSeason> seasons;
  final List<ScrapeRecordRef> scrapeRecords;

  factory SeriesDetail.fromJson(Map<String, dynamic> j) {
    List<String> strings(dynamic v) {
      if (v is List) return v.map((e) => '$e').toList();
      return const [];
    }

    return SeriesDetail(
      id: asInt(j['id']),
      title: asStr(j['title']),
      originalTitle: asStr(j['original_title']),
      year: asInt(j['year']),
      releaseDate: asStr(j['release_date']),
      endDate: asStr(j['end_date']),
      synopsis: asStr(j['synopsis']),
      rating: asDouble(j['critic_rating']),
      ratingSource: asStr(j['critic_rating_source']),
      genres: strings(j['genres']),
      countries: strings(j['production_countries']),
      tmdbId: asStr(j['tmdb_id']),
      posterId: asInt(j['poster_id']),
      backdropId: asInt(j['backdrop_id']),
      libraryId: asInt(j['library_id']),
      libraryName: asStr(j['library_name']),
      categoryPath: asStr(j['category_path']),
      categoryLabel: asStr(j['category_label']),
      episodeCount: asInt(j['episode_count']),
      seasons: asMapList(j['seasons']).map(SeriesSeason.fromJson).toList(),
      scrapeRecords: asMapList(
        j['scrape_records'],
      ).map(ScrapeRecordRef.fromJson).toList(),
    );
  }
}

class FolderSegment {
  FolderSegment({required this.name, required this.path});
  final String name;
  final String path;

  factory FolderSegment.fromJson(Map<String, dynamic> j) =>
      FolderSegment(name: asStr(j['name']), path: asStr(j['path']));
}

class FolderDir {
  FolderDir({
    required this.name,
    required this.path,
    required this.count,
    required this.workCount,
    this.unscrapableCount = 0,
    this.cover = '',
    this.coverMode = '',
    this.coverWorkId = 0,
  });

  final String name;
  final String path;
  final int count;
  final int workCount;

  /// Subtree works whose 可刮削 is off (folder menu shows 可刮削 when all are off).
  final int unscrapableCount;
  final String cover;
  final String coverMode;
  final int coverWorkId;

  factory FolderDir.fromJson(Map<String, dynamic> j) => FolderDir(
    name: asStr(j['name']),
    path: asStr(j['path']),
    count: asInt(j['count']),
    workCount: asInt(j['work_count']),
    unscrapableCount: asInt(j['unscrapable_count']),
    cover: asStr(j['cover']),
    coverMode: asStr(j['cover_mode']),
    coverWorkId: asInt(j['cover_work_id']),
  );
}

class FolderFile {
  FolderFile({
    required this.fileId,
    required this.workId,
    required this.fileName,
    required this.title,
    required this.kind,
    required this.relativePath,
    this.posterId = 0,
    this.poster = '',
    this.coverShape = 'portrait',
    this.year = 0,
    this.durationSec = 0,
    this.seriesTitle = '',
    this.episodeNumber = 0,
    this.sizeBytes = 0,
    this.width = 0,
    this.height = 0,
  });

  final int fileId;
  final int workId;
  final String fileName;
  final String title;
  final String kind;
  final String relativePath;
  final int posterId;
  final String poster;
  final String coverShape;
  final int year;
  final int durationSec;
  final String seriesTitle;
  final int episodeNumber;
  final int sizeBytes;
  final int width;
  final int height;

  bool get isImage => kind == 'image';

  String get displayTitle =>
      seriesTitle.isNotEmpty ? '$seriesTitle · $title' : title;

  FolderFile copyWith({
    String? fileName,
    String? title,
    String? relativePath,
  }) => FolderFile(
    fileId: fileId,
    workId: workId,
    fileName: fileName ?? this.fileName,
    title: title ?? this.title,
    kind: kind,
    relativePath: relativePath ?? this.relativePath,
    posterId: posterId,
    poster: poster,
    coverShape: coverShape,
    year: year,
    durationSec: durationSec,
    seriesTitle: seriesTitle,
    episodeNumber: episodeNumber,
    sizeBytes: sizeBytes,
    width: width,
    height: height,
  );

  factory FolderFile.fromJson(Map<String, dynamic> j) => FolderFile(
    fileId: asInt(j['file_id']),
    workId: asInt(j['work_id']),
    fileName: asStr(j['file_name']),
    title: asStr(j['title']),
    kind: asStr(j['kind']),
    relativePath: asStr(j['relative_path']),
    posterId: asInt(j['poster_id']),
    poster: asStr(j['poster']),
    coverShape: asStr(j['cover_shape']).isEmpty
        ? (asStr(j['kind']) == 'image' ? 'landscape' : 'portrait')
        : asStr(j['cover_shape']),
    year: asInt(j['year']),
    durationSec: asInt(j['duration_sec']),
    seriesTitle: asStr(j['series_title']),
    episodeNumber: asInt(j['episode_number']),
    sizeBytes: asInt(j['size_bytes']),
    width: asInt(j['width']),
    height: asInt(j['height']),
  );
}

class FolderBrowse {
  FolderBrowse({
    required this.libraryId,
    required this.libraryName,
    required this.path,
    required this.segments,
    required this.dirs,
    required this.files,
  });

  final int libraryId;
  final String libraryName;
  final String path;
  final List<FolderSegment> segments;
  final List<FolderDir> dirs;
  final List<FolderFile> files;

  factory FolderBrowse.fromJson(Map<String, dynamic> j) => FolderBrowse(
    libraryId: asInt(j['library_id']),
    libraryName: asStr(j['library_name']),
    path: asStr(j['path']),
    segments: asMapList(j['segments']).map(FolderSegment.fromJson).toList(),
    dirs: asMapList(j['dirs']).map(FolderDir.fromJson).toList(),
    files: asMapList(j['files']).map(FolderFile.fromJson).toList(),
  );
}

class FolderCoverCandidate {
  FolderCoverCandidate({
    required this.workId,
    required this.title,
    required this.kind,
    required this.posterId,
    required this.poster,
    this.year = 0,
  });
  final int workId;
  final String title;
  final String kind;
  final int posterId;
  final String poster;
  final int year;

  factory FolderCoverCandidate.fromJson(Map<String, dynamic> j) =>
      FolderCoverCandidate(
        workId: asInt(j['work_id']),
        title: asStr(j['title']),
        kind: asStr(j['kind']),
        posterId: asInt(j['poster_id']),
        poster: asStr(j['poster']),
        year: asInt(j['year']),
      );
}

class Person {
  Person({
    required this.id,
    required this.name,
    this.kind = '',
    this.category = '',
    this.imageId = 0,
    this.workCount = 0,
    this.birthday = '',
    this.heightCm = 0,
    this.bustCm = 0,
    this.waistCm = 0,
    this.hipsCm = 0,
    this.cup = '',
    this.birthplace = '',
    this.debutYear = 0,
    this.kana = '',
    this.romaji = '',
    this.bloodType = '',
    this.aliases = const [],
    this.scrapeProfile = false,
  });

  final int id;
  final String name;
  final String kind;
  final String category;
  final int imageId;
  final int workCount;
  final String birthday;
  final int heightCm;
  final int bustCm;
  final int waistCm;
  final int hipsCm;
  final String cup;
  final String birthplace;
  final int debutYear;
  final String kana;
  final String romaji;
  final String bloodType;
  final List<String> aliases;
  final bool scrapeProfile;

  /// Profile facts line (web Entity page parity): 生日 · 身高 · 三围 · 罩杯 · 出生地 · 出道年.
  List<String> get profileFacts => [
    if (birthday.isNotEmpty) '生日 $birthday',
    if (heightCm > 0) '$heightCm cm',
    if (bustCm > 0 && waistCm > 0 && hipsCm > 0) '三围 $bustCm-$waistCm-$hipsCm',
    if (cup.isNotEmpty) '$cup 罩杯',
    if (birthplace.isNotEmpty) birthplace,
    if (debutYear > 0) '$debutYear 年出道',
    if (kana.isNotEmpty) kana,
    if (romaji.isNotEmpty) romaji,
    if (bloodType.isNotEmpty) '$bloodType 型血',
  ];

  factory Person.fromJson(Map<String, dynamic> j) => Person(
    id: asInt(j['id']),
    name: asStr(j['name']),
    kind: asStr(j['kind']),
    category: asStr(j['category']),
    imageId: asInt(j['image_id']),
    workCount: asInt(j['work_count']),
    birthday: asStr(j['birthday']),
    heightCm: asInt(j['height_cm']),
    bustCm: asInt(j['bust_cm']),
    waistCm: asInt(j['waist_cm']),
    hipsCm: asInt(j['hips_cm']),
    cup: asStr(j['cup']),
    birthplace: asStr(j['birthplace']),
    debutYear: asInt(j['debut_year']),
    kana: asStr(j['kana']),
    romaji: asStr(j['romaji']),
    bloodType: asStr(j['blood_type']),
    aliases: (j['aliases'] is List)
        ? (j['aliases'] as List).map((e) => '$e').toList()
        : const [],
    scrapeProfile: j['scrape_profile'] == true,
  );
}

/// GET /api/makers 的一行：片商名 + 当前筛选范围内的作品数。
class MakerCount {
  MakerCount({required this.name, this.workCount = 0});
  final String name;
  final int workCount;

  factory MakerCount.fromJson(Map<String, dynamic> j) =>
      MakerCount(name: asStr(j['name']), workCount: asInt(j['work_count']));
}

class Tag {
  Tag({required this.id, required this.name, this.workCount = 0});
  final int id;
  final String name;
  final int workCount;

  factory Tag.fromJson(Map<String, dynamic> j) => Tag(
    id: asInt(j['id']),
    name: asStr(j['name']),
    workCount: asInt(j['work_count']),
  );
}

class MergeCandidate {
  MergeCandidate({
    required this.person,
    required this.score,
    required this.reasons,
  });
  final Person person;
  final int score;
  final List<String> reasons;

  factory MergeCandidate.fromJson(Map<String, dynamic> j) => MergeCandidate(
    person: Person.fromJson(asMap(j['person'])),
    score: asInt(j['score']),
    reasons: (j['reasons'] is List)
        ? (j['reasons'] as List).map((e) => '$e').toList()
        : const [],
  );
}

class GfriendsItem {
  GfriendsItem({
    required this.category,
    required this.file,
    required this.display,
    required this.url,
  });
  final String category;
  final String file;
  final String display;
  final String url;

  factory GfriendsItem.fromJson(Map<String, dynamic> j) => GfriendsItem(
    category: asStr(j['category']),
    file: asStr(j['file']),
    display: asStr(j['display']),
    url: asStr(j['url']),
  );
}

class AudioTrackInfo {
  AudioTrackInfo({
    required this.ordinal,
    required this.index,
    required this.codec,
    this.language = '',
    this.title = '',
    this.channels = 0,
    this.isDefault = false,
  });
  final int ordinal;
  final int index;
  final String codec;
  final String language;
  final String title;
  final int channels;
  final bool isDefault;

  String get label => [
    if (language.isNotEmpty) language,
    if (title.isNotEmpty) title,
    if (codec.isNotEmpty) codec,
    if (channels > 0) '$channels 声道',
  ].join(' · ');

  factory AudioTrackInfo.fromJson(Map<String, dynamic> j) => AudioTrackInfo(
    ordinal: asInt(j['ordinal']),
    index: asInt(j['index']),
    codec: asStr(j['codec']),
    language: asStr(j['language']),
    title: asStr(j['title']),
    channels: asInt(j['channels']),
    isDefault: asBool(j['default']),
  );
}

class SubtitleTrackInfo {
  SubtitleTrackInfo({
    required this.key,
    required this.source,
    required this.ordinal,
    required this.codec,
    this.index = 0,
    this.language = '',
    this.title = '',
    this.fileName = '',
    this.isDefault = false,
    this.convertible = false,
    this.chunked = false,
    this.bitmap = false,
    this.burnable = false,
    this.url = '',
  });
  final String key;
  final String source;
  final int ordinal;
  final int index;
  final String codec;
  final String language;
  final String title;
  final String fileName;
  final bool isDefault;
  final bool convertible;
  final bool chunked;
  final bool bitmap;
  final bool burnable;
  final String url;

  String get label => title.isNotEmpty
      ? title
      : fileName.isNotEmpty
      ? fileName
      : language.isNotEmpty
      ? language
      : codec;

  bool get isBitmap {
    final c = codec.toLowerCase();
    return c.contains('pgs') ||
        c.contains('dvd_sub') ||
        c.contains('dvb_sub') ||
        c.contains('xsub');
  }

  factory SubtitleTrackInfo.fromJson(Map<String, dynamic> j) =>
      SubtitleTrackInfo(
        key: asStr(j['key']),
        source: asStr(j['source']),
        ordinal: asInt(j['ordinal']),
        index: asInt(j['index']),
        codec: asStr(j['codec']),
        language: asStr(j['language']),
        title: asStr(j['title']),
        fileName: asStr(j['file_name']),
        isDefault: asBool(j['default']),
        convertible: asBool(j['convertible']),
        chunked: asBool(j['chunked']),
        bitmap: asBool(j['bitmap']),
        burnable: asBool(j['burnable']),
        url: asStr(j['url']),
      );
}

class TracksInfo {
  TracksInfo({required this.audio, required this.subtitles});
  final List<AudioTrackInfo> audio;
  final List<SubtitleTrackInfo> subtitles;

  factory TracksInfo.fromJson(Map<String, dynamic> j) => TracksInfo(
    audio: asMapList(j['audio']).map(AudioTrackInfo.fromJson).toList(),
    subtitles: asMapList(
      j['subtitles'],
    ).map(SubtitleTrackInfo.fromJson).toList(),
  );
}

/// Human-readable source of a work's critic_rating (field_owners) — web parity.
String ratingSourceLabel(String source) {
  if (source.isEmpty) return '评分来源未知';
  if (source == 'user') return '手动设置的评分';
  if (source == 'scrape:tmdb') return 'TMDB 用户评分（10 分制）';
  if (source == 'scrape:javdb') return 'JavDB 用户评分（5 分制）';
  if (source == 'scrape:dmm') return 'DMM 评分';
  if (source == 'scrape:r18dev') return 'r18.dev 评分';
  if (source.startsWith('import:')) {
    return '导入自 ${source.substring('import:'.length)}';
  }
  if (source.startsWith('scrape:')) {
    return '刮削自 ${source.substring('scrape:'.length)}';
  }
  return source;
}

/// JavDB scores are 5-point; TMDB is 10-point.
int ratingScale(String source) => source == 'scrape:javdb' ? 5 : 10;
