-- name: ListLibrariesWithStats :many
SELECT l.id, l.name, l.kind, l.source, l.root_cid, l.root_path, l.scan_settings, l.visibility, l.region, l.created_at,
  (SELECT COUNT(*) FROM media_file mf WHERE mf.library_id = l.id AND mf.valid = 1 AND mf.file_kind = 'video') AS video_count,
  (SELECT COUNT(*) FROM media_file mf WHERE mf.library_id = l.id AND mf.valid = 1 AND mf.file_kind = 'video' AND mf.match_status = 'matched') AS matched_count,
  (SELECT COUNT(*) FROM media_file mf WHERE mf.library_id = l.id AND mf.valid = 1 AND mf.file_kind = 'video' AND mf.match_status = 'unmatched') AS unmatched_count
FROM library l
ORDER BY CASE WHEN l.kind = 'mixed' THEN 0 ELSE 1 END, l.id;

-- name: ListUnmatched :many
SELECT mf.id, mf.library_id, l.name AS library_name, mf.relative_path, mf.file_name,
       mf.size_bytes, mf.parsed_number, mf.parse_error
FROM media_file mf
JOIN library l ON l.id = mf.library_id
WHERE mf.valid = 1 AND mf.file_kind = 'video' AND mf.match_status = 'unmatched'
ORDER BY l.name, mf.relative_path
LIMIT ? OFFSET ?;

-- name: ListUnmatchedByLibrary :many
SELECT mf.id, mf.library_id, l.name AS library_name, mf.relative_path, mf.file_name,
       mf.size_bytes, mf.parsed_number, mf.parse_error
FROM media_file mf
JOIN library l ON l.id = mf.library_id
WHERE mf.valid = 1 AND mf.file_kind = 'video' AND mf.match_status = 'unmatched'
  AND mf.library_id = ?
ORDER BY l.name, mf.relative_path
LIMIT ? OFFSET ?;
