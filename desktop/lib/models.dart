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

class Library {
  Library({
    required this.id,
    required this.name,
    required this.kind,
    required this.source,
    required this.videoCount,
    required this.matchedCount,
    required this.unmatchedCount,
  });

  final int id;
  final String name;
  final String kind;
  final String source;
  final int videoCount;
  final int matchedCount;
  final int unmatchedCount;

  factory Library.fromJson(Map<String, dynamic> j) => Library(
    id: asInt(j['id']),
    name: asStr(j['name']),
    kind: asStr(j['kind']),
    source: asStr(j['source']),
    videoCount: asInt(j['video_count']),
    matchedCount: asInt(j['matched_count']),
    unmatchedCount: asInt(j['unmatched_count']),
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
    required this.durationSec,
    required this.coverShape,
    required this.posterId,
    required this.poster,
    required this.positionSec,
    required this.progressDuration,
    required this.finished,
  });

  final int id;
  final String kind;
  final String title;
  final int year;
  final String javNumber;
  final double rating;
  final int durationSec;
  final String coverShape;
  final int posterId;
  final String poster;
  final int positionSec;
  final int progressDuration;
  final bool finished;

  factory WorkCard.fromJson(Map<String, dynamic> j) => WorkCard(
    id: asInt(j['id']),
    kind: asStr(j['kind']),
    title: asStr(j['title']),
    year: asInt(j['year']),
    javNumber: asStr(j['jav_number']),
    rating: asDouble(j['rating']),
    durationSec: asInt(j['duration_sec']),
    coverShape: asStr(j['cover_shape']),
    posterId: asInt(j['poster_id']),
    poster: asStr(j['poster']),
    positionSec: asInt(j['position_sec']),
    progressDuration: asInt(j['progress_duration']),
    finished: asBool(j['finished']),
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
    items: (j['items'] as List? ?? const [])
        .whereType<Map>()
        .map((e) => WorkCard.fromJson(Map<String, dynamic>.from(e)))
        .toList(),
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
  });

  final int workId;
  final String title;
  final String kind;
  final int positionSec;
  final int durationSec;
  final String poster;
  final String updatedAt;

  factory ContinueItem.fromJson(Map<String, dynamic> j) => ContinueItem(
    workId: asInt(j['work_id']),
    title: asStr(j['title']),
    kind: asStr(j['kind']),
    positionSec: asInt(j['position_sec']),
    durationSec: asInt(j['duration_sec']),
    poster: asStr(j['poster']),
    updatedAt: asStr(j['updated_at']),
  );
}

class PersonRef {
  PersonRef({required this.id, required this.name, required this.role});
  final int id;
  final String name;
  final String role;

  factory PersonRef.fromJson(Map<String, dynamic> j) => PersonRef(
    id: asInt(j['person_id']),
    name: asStr(j['name']),
    role: asStr(j['role']),
  );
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
  });

  final int id;
  final String fileKind;
  final String relativePath;
  final String fileName;
  final int sizeBytes;
  final int valid;

  factory MediaFileRef.fromJson(Map<String, dynamic> j) => MediaFileRef(
    id: asInt(j['id']),
    fileKind: asStr(j['file_kind']),
    relativePath: asStr(j['relative_path']),
    fileName: asStr(j['file_name']),
    sizeBytes: asInt(j['size_bytes']),
    valid: asInt(j['valid']),
  );
}

class ProgressInfo {
  ProgressInfo({
    required this.positionSec,
    required this.durationSec,
    required this.finished,
  });

  final int positionSec;
  final int durationSec;
  final bool finished;

  factory ProgressInfo.fromJson(Map<String, dynamic> j) => ProgressInfo(
    positionSec: asInt(j['position_sec']),
    durationSec: asInt(j['duration_sec']),
    finished: asBool(j['finished']),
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
    required this.persons,
    required this.tags,
    required this.images,
    required this.files,
    required this.progress,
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
  final String javNumber;
  final String maker;
  final String label;
  final String director;
  final String seriesName;
  final String releaseFamily;
  final String coverShape;
  final List<PersonRef> persons;
  final List<TagRef> tags;
  final List<ImageRef> images;
  final List<MediaFileRef> files;
  final ProgressInfo? progress;

  int get posterImageId {
    for (final im in images) {
      if (im.kind == 'poster') return im.id;
    }
    return images.isEmpty ? 0 : images.first.id;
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
      javNumber: asStr(j['jav_number']),
      maker: asStr(j['maker']),
      label: asStr(j['label']),
      director: asStr(j['director']),
      seriesName: asStr(j['series_name']),
      releaseFamily: asStr(j['release_family']),
      coverShape: asStr(j['cover_shape']),
      persons: (j['persons'] as List? ?? const [])
          .whereType<Map>()
          .map((e) => PersonRef.fromJson(Map<String, dynamic>.from(e)))
          .toList(),
      tags: (j['tags'] as List? ?? const [])
          .whereType<Map>()
          .map((e) => TagRef.fromJson(Map<String, dynamic>.from(e)))
          .toList(),
      images: (j['images'] as List? ?? const [])
          .whereType<Map>()
          .map((e) => ImageRef.fromJson(Map<String, dynamic>.from(e)))
          .toList(),
      files: (j['files'] as List? ?? const [])
          .whereType<Map>()
          .map((e) => MediaFileRef.fromJson(Map<String, dynamic>.from(e)))
          .toList(),
      progress: prog is Map
          ? ProgressInfo.fromJson(Map<String, dynamic>.from(prog))
          : null,
    );
  }
}

class PlayPlan {
  PlayPlan({
    required this.level,
    required this.protocol,
    required this.src,
    required this.fallbackSrc,
    required this.processing,
    required this.reason,
  });

  final int level;
  final String protocol;
  final String src;
  final String fallbackSrc;
  final bool processing;
  final String reason;

  factory PlayPlan.fromJson(Map<String, dynamic> j) => PlayPlan(
    level: asInt(j['level']),
    protocol: asStr(j['protocol']),
    src: asStr(j['src']),
    fallbackSrc: asStr(j['fallbackSrc']),
    processing: asBool(j['processing']),
    reason: asStr(j['reason']),
  );
}
