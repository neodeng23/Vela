-- name: GetWork :one
SELECT * FROM work WHERE id = ?;

-- name: UpdateWorkScrape :exec
UPDATE work SET
  tmdb_id = ?, imdb_id = ?, external_ids = ?, title = ?, original_title = ?,
  release_date = ?, year = ?, end_date = ?, duration_sec = ?, synopsis = ?,
  critic_rating = ?, tagline = ?, official_rating = ?, homepage_url = ?,
  production_companies = ?, production_countries = ?, genres = ?, status = ?,
  maker = ?, label = ?, director = ?, series_name = ?,
  field_owners = ?, updated_at = ?
WHERE id = ?;

-- name: UpsertScrapeRecord :exec
INSERT INTO scrape_record (work_id, source, source_id, source_url, status, message, scraped_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(work_id, source) DO UPDATE SET
  source_id = excluded.source_id, source_url = excluded.source_url,
  status = excluded.status, message = excluded.message, scraped_at = excluded.scraped_at;

-- name: ListScrapeRecordsByWork :many
SELECT * FROM scrape_record WHERE work_id = ? ORDER BY source;

-- name: GetSourceCooldown :one
SELECT * FROM source_cooldown WHERE source = ?;

-- name: UpsertSourceCooldown :exec
INSERT INTO source_cooldown (source, reason, until, strikes, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(source) DO UPDATE SET reason = excluded.reason, until = excluded.until,
  strikes = excluded.strikes, updated_at = excluded.updated_at;

-- name: DeleteSourceCooldown :exec
DELETE FROM source_cooldown WHERE source = ?;

-- name: DeleteWorkPersons :exec
DELETE FROM work_person WHERE work_id = ?;

-- name: InsertWorkPerson :exec
INSERT OR IGNORE INTO work_person (work_id, person_id, role, character_name, order_index)
VALUES (?, ?, ?, ?, ?);

-- name: GetPersonByNormalizedName :one
SELECT * FROM person WHERE normalized_name = ?;

-- name: CreatePerson :execresult
INSERT INTO person (name, normalized_name, kind, category, gender, updated_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: DeleteWorkTagsScrape :exec
DELETE FROM work_tag WHERE work_id = ? AND source LIKE 'scrape:%';

-- name: GetTagByNormalizedName :one
SELECT * FROM tag WHERE normalized_name = ?;

-- name: CreateTag :execresult
INSERT INTO tag (name, normalized_name, source) VALUES (?, ?, ?);

-- name: InsertWorkTag :exec
INSERT OR IGNORE INTO work_tag (work_id, tag_id, source) VALUES (?, ?, ?);

-- name: DeleteWorkScrapeImages :exec
DELETE FROM image WHERE work_id = ? AND kind = ? AND (source LIKE 'scrape:%' OR source = 'frame');

-- name: InsertImage :execresult
INSERT INTO image (kind, work_id, path, width, height, source_url, source, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListWorkPersons :many
SELECT wp.person_id, wp.role, wp.character_name, wp.order_index, p.name, p.image_id
FROM work_person wp JOIN person p ON p.id = wp.person_id
WHERE wp.work_id = ? ORDER BY wp.role, wp.order_index, wp.person_id;

-- name: ListWorkTags :many
SELECT t.id, t.name, wt.source FROM work_tag wt JOIN tag t ON t.id = wt.tag_id
WHERE wt.work_id = ? ORDER BY t.name;

-- name: ListWorkImages :many
SELECT * FROM image WHERE work_id = ? ORDER BY id;

-- name: ListMediaFilesByWork :many
SELECT * FROM media_file WHERE work_id = ? AND valid = 1 ORDER BY id;

-- name: ListSourceCooldowns :many
SELECT * FROM source_cooldown ORDER BY source;