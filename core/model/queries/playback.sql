-- name: UpsertPlayProgress :exec
INSERT INTO play_progress (work_id, media_file_id, position_sec, duration_sec, finished, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(work_id) DO UPDATE SET
  media_file_id = excluded.media_file_id,
  position_sec = excluded.position_sec,
  duration_sec = excluded.duration_sec,
  finished = excluded.finished,
  updated_at = excluded.updated_at;

-- name: GetPlayProgress :one
SELECT * FROM play_progress WHERE work_id = ?;

-- name: ListContinueWatching :many
SELECT p.work_id, p.position_sec, p.duration_sec, p.finished, p.updated_at, w.title, w.kind,
  CAST(COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) AS INTEGER) AS poster_id
FROM play_progress p JOIN work w ON w.id = p.work_id
WHERE p.finished = 0 AND p.position_sec > 5
  AND (CAST(sqlc.arg(library_csv) AS TEXT) = '' OR EXISTS (
    SELECT 1 FROM media_file mf
    WHERE mf.work_id = w.id AND mf.valid = 1
      AND instr(',' || CAST(sqlc.arg(library_csv) AS TEXT) || ',', ',' || mf.library_id || ',') > 0
  ))
ORDER BY p.updated_at DESC LIMIT sqlc.arg(limit);

-- name: UpdateMediaFileLocation :exec
UPDATE media_file SET library_id = ?, parent_cid = ?, relative_path = ?, file_name = ? WHERE id = ?;

-- name: GetImage :one
SELECT * FROM image WHERE id = ?;
