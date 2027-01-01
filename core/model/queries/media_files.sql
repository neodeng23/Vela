-- name: ListMediaFilesByLibrary :many
SELECT id, library_id, work_id, file_kind, cid, pickcode, parent_cid, mtime_ns, sha1,
       size_bytes, relative_path, file_name, parsed_number, edition, parse_error,
       match_status, episode_range, valid, probed_at, probe_error
FROM media_file
WHERE library_id = ?;

-- name: InsertMediaFile :execresult
INSERT INTO media_file (
  library_id, work_id, file_kind, cid, pickcode, parent_cid, mtime_ns, sha1, size_bytes,
  relative_path, file_name, parsed_number, edition, parse_error, match_status,
  container, video_codec, audio_codec, pixel_format, width, height, bitrate, fps,
  duration_sec, episode_range, probe_error, probed_at, valid, created_at
) VALUES (
  ?, ?, ?, ?, ?, ?, ?, ?, ?,
  ?, ?, ?, ?, ?, ?,
  ?, ?, ?, ?, ?, ?, ?, ?,
  ?, ?, ?, ?, ?, ?
);

-- name: UpdateMediaFileStorage :exec
UPDATE media_file
SET file_kind = ?, pickcode = ?, parent_cid = ?, mtime_ns = ?, sha1 = ?, size_bytes = ?,
    relative_path = ?, file_name = ?, valid = 1
WHERE id = ?;

-- name: UpdateMediaFileParsed :exec
UPDATE media_file
SET parsed_number = ?, edition = ?, parse_error = ?, match_status = ?, work_id = ?, episode_range = ?
WHERE id = ?;

-- name: SetMediaFileProjection :exec
UPDATE media_file SET projection = ? WHERE id = ? AND projection = 'flat';

-- name: UpdateMediaFileProbe :exec
UPDATE media_file
SET container = ?, video_codec = ?, audio_codec = ?, pixel_format = ?, width = ?, height = ?,
    bitrate = ?, fps = ?, duration_sec = ?, probe_error = ?, probed_at = ?
WHERE id = ?;

-- name: AttachMediaFileToWork :exec
UPDATE media_file SET work_id = ?, match_status = 'matched' WHERE id = ?;

-- name: IgnoreMediaFile :exec
UPDATE media_file SET match_status = 'ignored' WHERE id = ?;

-- name: MarkMediaFileInvalid :exec
UPDATE media_file SET valid = 0 WHERE id = ?;

-- name: DeleteFileEpisodes :exec
DELETE FROM file_episode WHERE media_file_id = ?;

-- name: InsertFileEpisode :exec
INSERT OR IGNORE INTO file_episode (media_file_id, episode_work_id) VALUES (?, ?);

-- name: DeleteMediaStreams :exec
DELETE FROM media_stream WHERE media_file_id = ?;

-- name: InsertMediaStream :exec
INSERT INTO media_stream (media_file_id, "index", kind, codec, language, title, channels, is_default, forced)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMediaFile :one
SELECT * FROM media_file WHERE id = ?;

-- name: ListDuplicateMediaFiles :many
SELECT * FROM (
  SELECT mf.id, mf.library_id, mf.work_id, mf.sha1, mf.size_bytes, mf.relative_path, mf.file_name,
         mf.duration_sec, mf.width, mf.height, mf.valid, mf.created_at,
         COALESCE(l.name, '') AS library_name, COALESCE(l.source, '') AS library_source,
         COALESCE(w.title, '') AS work_title, COALESCE(w.kind, '') AS work_kind, COALESCE(w.jav_number, '') AS jav_number,
         CAST(COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) AS INTEGER) AS poster_id,
         COUNT(*) OVER (PARTITION BY mf.sha1) AS dup_count
  FROM media_file mf
  LEFT JOIN library l ON l.id = mf.library_id
  LEFT JOIN work w ON w.id = mf.work_id
  WHERE mf.valid = 1 AND mf.file_kind = 'video' AND mf.sha1 IS NOT NULL AND mf.sha1 != ''
) WHERE dup_count > 1
ORDER BY sha1, (poster_id > 0) DESC, id;
-- name: CountValidMediaFilesByWork :one
SELECT COUNT(*) FROM media_file WHERE work_id = ? AND valid = 1;

-- name: DeleteMediaFilesByWork :exec
DELETE FROM media_file WHERE work_id = ?;

-- name: GetMediaFileByCid :one
SELECT * FROM media_file WHERE cid = ? ORDER BY id LIMIT 1;

-- name: SetMediaFilePlayCheck :exec
UPDATE media_file SET play_check = ?, play_check_detail = ?, play_checked_at = ? WHERE id = ?;

