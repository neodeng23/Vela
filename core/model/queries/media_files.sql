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

-- name: UpdateMediaFileProbe :exec
UPDATE media_file
SET container = ?, video_codec = ?, audio_codec = ?, pixel_format = ?, width = ?, height = ?,
    bitrate = ?, fps = ?, duration_sec = ?, probe_error = ?, probed_at = ?
WHERE id = ?;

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
