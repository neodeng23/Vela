-- name: UpdateWorkManual :exec
UPDATE work SET
  title = ?, original_title = ?, year = ?, release_date = ?, synopsis = ?,
  jav_number = ?, maker = ?, label = ?, director = ?, series_name = ?,
  release_family = ?, critic_rating = ?, field_owners = ?, updated_at = ?
WHERE id = ?;

-- name: ListPersonsWithCounts :many
SELECT p.id, p.name, p.kind, p.category, p.image_id, p.birthday, p.height_cm, p.cup, COUNT(DISTINCT wp.work_id) AS work_count
FROM person p
LEFT JOIN work_person wp ON wp.person_id = p.id
WHERE p.merged_into IS NULL
GROUP BY p.id
ORDER BY work_count DESC, p.name
LIMIT ?;

-- name: CountPersonsByCategory :many
SELECT category, COUNT(*) AS count
FROM person
WHERE merged_into IS NULL
GROUP BY category;

-- name: GetPersonByID :one
SELECT * FROM person WHERE id = ? AND merged_into IS NULL;

-- name: GetTagByID :one
SELECT id, name FROM tag WHERE id = ?;

-- name: ListMediaStreamsByFile :many
SELECT * FROM media_stream WHERE media_file_id = ? ORDER BY "index";

-- name: UpdateMediaFileProjection :exec
UPDATE media_file SET projection = ? WHERE id = ?;

-- name: SetImageThumbPath :exec
UPDATE image SET thumb_path = ? WHERE id = ?;

-- name: UpdatePlayTracks :exec
INSERT INTO play_progress (work_id, position_sec, duration_sec, finished, audio_stream_index, subtitle_stream_index, updated_at)
VALUES (?, 0, 0, 0, ?, ?, ?)
ON CONFLICT(work_id) DO UPDATE SET
  audio_stream_index = excluded.audio_stream_index,
  subtitle_stream_index = excluded.subtitle_stream_index,
  updated_at = excluded.updated_at;

-- name: ListSubtitleFilesByWork :many
SELECT * FROM media_file WHERE work_id = ? AND file_kind = 'subtitle' AND valid = 1 ORDER BY file_name;

-- name: DemoteWorkPosters :exec
UPDATE image SET kind = 'still' WHERE work_id = ? AND kind = 'poster';

-- name: SetWorkFieldOwners :exec
UPDATE work SET field_owners = ?, updated_at = ? WHERE id = ?;

-- name: SetImageMidPath :exec
UPDATE image SET mid_path = ? WHERE id = ?;

-- name: ListAllImages :many
SELECT * FROM image ORDER BY id;

-- name: DeleteImageByID :exec
DELETE FROM image WHERE id = ?;

-- name: ListActivePersonsRaw :many
SELECT * FROM person WHERE merged_into IS NULL ORDER BY id;

-- name: ListAllPersonAliases :many
SELECT * FROM person_alias ORDER BY person_id, id;

-- name: ListPersonAliases :many
SELECT alias FROM person_alias WHERE person_id = ? ORDER BY id;

-- name: InsertPersonAlias :exec
INSERT OR IGNORE INTO person_alias (person_id, alias, normalized_alias, source)
VALUES (?, ?, ?, ?);

-- name: UpdateWorkUserDims :exec
UPDATE work SET is_favorite = ?, is_watched = ?, user_rating = ?, climax_count = ?, scrapable = ?, updated_at = ?
WHERE id = ?;

-- name: DeletePersonAliases :exec
DELETE FROM person_alias WHERE person_id = ?;

-- name: UpdatePersonProfile :exec
UPDATE person SET
  kana = ?, romaji = ?, gender = ?, birthday = ?, height_cm = ?, bust_cm = ?, waist_cm = ?,
  hips_cm = ?, cup = ?, birthplace = ?, blood_type = ?, debut_year = ?, updated_at = ?
WHERE id = ?;

-- name: SetPersonMergedInto :exec
UPDATE person SET merged_into = ?, updated_at = ? WHERE id = ?;

-- name: DeleteConflictingAliases :exec
DELETE FROM person_alias WHERE person_alias.person_id = ? AND normalized_alias IN (SELECT pa.normalized_alias FROM person_alias pa WHERE pa.person_id = ?);

-- name: MovePersonAliases :exec
UPDATE person_alias SET person_id = ?, source = ? WHERE person_id = ?;

-- name: MergeWorkPersonRows :exec
INSERT OR IGNORE INTO work_person (work_id, person_id, role, character_name, order_index)
SELECT wp.work_id, ?, wp.role, wp.character_name, wp.order_index FROM work_person wp WHERE wp.person_id = ?;

-- name: DeleteWorkPersonsByPerson :exec
DELETE FROM work_person WHERE person_id = ?;

-- name: MovePersonImages :exec
UPDATE image SET person_id = ? WHERE person_id = ?;

-- name: SetPersonImage :exec
UPDATE person SET image_id = ?, updated_at = ? WHERE id = ?;

-- name: SetPersonImageOverride :exec
UPDATE person SET image_id = ?, image_override_id = ?, updated_at = ? WHERE id = ?;

-- name: SetPersonCategory :exec
UPDATE person SET category = ?, updated_at = ? WHERE id = ?;

-- name: SetPersonOwners :exec
UPDATE person SET field_owners = ?, updated_at = ? WHERE id = ?;

-- name: GetPersonRaw :one
SELECT * FROM person WHERE id = ?;

-- name: InsertPersonAvatar :execresult
INSERT INTO image (kind, person_id, path, width, height, source_url, source, created_at)
VALUES ('avatar', ?, ?, ?, ?, ?, ?, ?);

-- name: ListImagesMissingDimensions :many
SELECT id, path FROM image WHERE width IS NULL OR width <= 0 OR height IS NULL OR height <= 0 ORDER BY id;

-- name: SetImageDimensions :exec
UPDATE image SET width = ?, height = ? WHERE id = ?;

-- name: ListAllPersonWorkContexts :many
SELECT wp.person_id, w.kind AS work_kind, COALESCE(w.production_countries, '') AS production_countries,
       COALESCE(w.release_family, '') AS release_family, COALESCE(l.kind, '') AS library_kind
FROM work_person wp
JOIN work w ON w.id = wp.work_id
LEFT JOIN media_file mf ON mf.work_id = w.id AND mf.valid = 1
LEFT JOIN library l ON l.id = mf.library_id;

-- name: DeleteWorkTag :exec
DELETE FROM work_tag WHERE work_id = ? AND tag_id = ?;

-- name: GetPersonByIdentity :one
SELECT p.* FROM person p
WHERE p.merged_into IS NULL AND (
  p.normalized_name = ?1
  OR p.id IN (SELECT pa.person_id FROM person_alias pa WHERE pa.normalized_alias = ?1)
  OR p.id IN (SELECT m.merged_into FROM person m WHERE m.normalized_name = ?1 AND m.merged_into IS NOT NULL)
  OR p.id IN (SELECT m.merged_into FROM person m JOIN person_alias pa ON pa.person_id = m.id WHERE pa.normalized_alias = ?1 AND m.merged_into IS NOT NULL)
)
ORDER BY CASE WHEN p.normalized_name = ?1 THEN 0 ELSE 1 END, p.id
LIMIT 1;

-- name: ListPersonDismissals :many
SELECT person_a, person_b FROM person_merge_dismissal WHERE person_a = ? OR person_b = ?;

-- name: InsertPersonDismissal :exec
INSERT OR IGNORE INTO person_merge_dismissal (person_a, person_b, created_at) VALUES (?, ?, ?);

-- name: DeletePersonDismissals :exec
DELETE FROM person_merge_dismissal WHERE person_a = ? OR person_b = ?;

-- name: SearchPersons :many
SELECT p.id, p.name, p.kind, p.category, p.image_id, COUNT(DISTINCT wp.work_id) AS work_count
FROM person p
LEFT JOIN work_person wp ON wp.person_id = p.id
WHERE p.merged_into IS NULL AND (
  p.name LIKE ?1
  OR p.normalized_name LIKE ?1
  OR EXISTS (SELECT 1 FROM person_alias pa WHERE pa.person_id = p.id AND (pa.alias LIKE ?1 OR pa.normalized_alias LIKE ?1))
)
GROUP BY p.id
ORDER BY work_count DESC, p.name
LIMIT ?2;

-- name: DeleteWorkCast :exec
DELETE FROM work_person WHERE work_id = ? AND role IN ('actor', 'actress');

-- name: ListDuplicateDismissals :many
SELECT group_key FROM duplicate_dismissal WHERE kind = ?;

-- name: InsertDuplicateDismissal :exec
INSERT OR IGNORE INTO duplicate_dismissal (kind, group_key, created_at) VALUES (?, ?, ?);

-- name: DeleteDuplicateDismissal :exec
DELETE FROM duplicate_dismissal WHERE kind = ? AND group_key = ?;

-- name: DeleteDuplicateDismissalsByKind :exec
DELETE FROM duplicate_dismissal WHERE kind = ?;

-- name: ClearWorkScrapeFields :exec
UPDATE work SET
  title = ?, original_title = NULL, year = NULL, release_date = NULL, end_date = NULL,
  duration_sec = NULL, synopsis = NULL, critic_rating = NULL, tagline = NULL,
  official_rating = NULL, homepage_url = NULL, production_companies = NULL,
  production_countries = NULL, genres = NULL, status = NULL, maker = NULL,
  label = NULL, director = NULL, series_name = NULL, tmdb_id = NULL,
  imdb_id = NULL, external_ids = NULL, field_owners = '{}', updated_at = ?
WHERE id = ?;

-- name: DeleteWorkTags :exec
DELETE FROM work_tag WHERE work_id = ?;

-- name: DeleteScrapeRecordsByWork :exec
DELETE FROM scrape_record WHERE work_id = ?;
