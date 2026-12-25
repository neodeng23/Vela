-- name: UpdateWorkManual :exec
UPDATE work SET
  title = ?, original_title = ?, year = ?, release_date = ?, synopsis = ?,
  jav_number = ?, maker = ?, label = ?, director = ?, series_name = ?,
  release_family = ?, critic_rating = ?, field_owners = ?, updated_at = ?
WHERE id = ?;

-- name: ListPersonsWithCounts :many
SELECT p.id, p.name, p.kind, p.image_id, COUNT(DISTINCT wp.work_id) AS work_count
FROM person p
LEFT JOIN work_person wp ON wp.person_id = p.id
WHERE p.merged_into IS NULL
GROUP BY p.id
ORDER BY work_count DESC, p.name
LIMIT ?;

-- name: GetPersonByID :one
SELECT id, name, kind, image_id FROM person WHERE id = ? AND merged_into IS NULL;

-- name: ListTagsWithCounts :many
SELECT t.id, t.name, COUNT(DISTINCT wt.work_id) AS work_count
FROM tag t
LEFT JOIN work_tag wt ON wt.tag_id = t.id
GROUP BY t.id
ORDER BY work_count DESC, t.name
LIMIT ?;

-- name: GetTagByID :one
SELECT id, name FROM tag WHERE id = ?;

-- name: ListMediaStreamsByFile :many
SELECT * FROM media_stream WHERE media_file_id = ? ORDER BY "index";

-- name: UpdateMediaFileProjection :exec
UPDATE media_file SET projection = ? WHERE id = ?;

-- name: SetImageThumbPath :exec
UPDATE image SET thumb_path = ? WHERE id = ?;
