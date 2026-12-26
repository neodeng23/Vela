-- name: GetWorkByJAVNumber :one
SELECT * FROM work WHERE jav_number = ?;

-- name: GetWorkByTmdbID :one
SELECT * FROM work WHERE tmdb_id = ? LIMIT 1;

-- name: FindWorkByKindTitleYear :one
SELECT * FROM work
WHERE kind = ? AND title = ? AND COALESCE(year, 0) = ?
ORDER BY id LIMIT 1;

-- name: FindWorkByKindTitle :one
SELECT * FROM work WHERE kind = ? AND title = ? ORDER BY id LIMIT 1;

-- name: FindWesternWorkByTitle :one
SELECT * FROM work WHERE kind = 'jav' AND release_family = 'western' AND title = ? ORDER BY id LIMIT 1;

-- name: CreateWork :execresult
INSERT INTO work (kind, jav_number, title, year, release_family, is_decoded, created_at, updated_at, region)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: SetWorkRegion :exec
UPDATE work SET region = ? WHERE id = ? AND COALESCE(region, '') = '';

-- name: CreateEpisodeWork :execresult
INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at)
VALUES ('episode', ?, ?, ?, ?, ?, ?);

-- name: GetEpisodeWork :one
SELECT * FROM work
WHERE kind = 'episode' AND series_id = ? AND season_id = ? AND episode_number = ?
LIMIT 1;

-- name: GetSeason :one
SELECT * FROM season WHERE series_id = ? AND season_number = ?;

-- name: CreateSeason :execresult
INSERT INTO season (series_id, season_number) VALUES (?, ?);

-- name: UpdateSeasonMeta :exec
UPDATE season SET name = ?, overview = ?, air_date = ?, episode_count = ?
WHERE series_id = ? AND season_number = ?;

-- name: UpdateEpisodeScrape :exec
UPDATE work SET title = ?, air_date = ?, synopsis = ?, duration_sec = ?, field_owners = ?, updated_at = ?
WHERE id = ? AND kind = 'episode';

-- name: ListSeriesValidMediaFiles :many
SELECT mf.* FROM media_file mf
JOIN work ew ON ew.id = mf.work_id
WHERE ew.series_id = ? AND ew.kind = 'episode' AND mf.valid = 1
ORDER BY mf.id;

-- name: ListEpisodesBySeries :many
SELECT id FROM work WHERE series_id = ? ORDER BY id;

-- name: DeleteWork :exec
DELETE FROM work WHERE id = ?;
