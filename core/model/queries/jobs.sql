-- name: InsertJob :execresult
INSERT INTO job (type, library_id, status, progress, detail, created_at, started_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: UpdateJobProgress :execrows
-- Guarded like FinishJob: a late progress callback from a runner that was
-- already declared stuck must not flip the row back to running.
UPDATE job SET status = 'running', progress = ?, detail = ? WHERE id = ? AND status IN ('queued', 'running');

-- name: FinishJob :execrows
-- Only a still-active row may be finalized: a watchdog or cancel may have
-- already given the job its terminal state while the runner was blocked in
-- an uninterruptible syscall, and that verdict must not be overwritten.
UPDATE job SET status = ?, progress = ?, detail = ?, error = ?, finished_at = ? WHERE id = ? AND status IN ('queued', 'running');

-- name: GetJob :one
SELECT * FROM job WHERE id = ?;

-- name: ListJobs :many
SELECT * FROM job ORDER BY id DESC LIMIT ?;

-- name: MarkJobsInterrupted :exec
UPDATE job SET status = 'interrupted', finished_at = ? WHERE status IN ('queued', 'running');

-- name: HasRunningJobForLibrary :one
SELECT COUNT(*) FROM job
WHERE type = ? AND library_id = ? AND status IN ('queued', 'running');
