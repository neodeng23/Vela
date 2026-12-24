-- name: InsertJob :execresult
INSERT INTO job (type, library_id, status, progress, detail, created_at, started_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: UpdateJobProgress :exec
UPDATE job SET status = 'running', progress = ?, detail = ? WHERE id = ?;

-- name: FinishJob :exec
UPDATE job SET status = ?, progress = ?, detail = ?, error = ?, finished_at = ? WHERE id = ?;

-- name: GetJob :one
SELECT * FROM job WHERE id = ?;

-- name: ListJobs :many
SELECT * FROM job ORDER BY id DESC LIMIT ?;

-- name: MarkJobsInterrupted :exec
UPDATE job SET status = 'interrupted', finished_at = ? WHERE status IN ('queued', 'running');

-- name: HasRunningScanForLibrary :one
SELECT COUNT(*) FROM job
WHERE type = 'scan' AND library_id = ? AND status IN ('queued', 'running');
