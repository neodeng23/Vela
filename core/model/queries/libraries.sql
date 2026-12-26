-- name: ListLibraries :many
SELECT * FROM library ORDER BY id;

-- name: GetLibrary :one
SELECT * FROM library WHERE id = ?;

-- name: GetLibraryByName :one
SELECT * FROM library WHERE name = ?;

-- name: CreateLibrary :execresult
INSERT INTO library (name, kind, source, root_cid, root_path, scan_settings, visibility, region, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateLibraryScanSettings :exec
UPDATE library SET scan_settings = ?, visibility = ?, region = ? WHERE id = ?;
