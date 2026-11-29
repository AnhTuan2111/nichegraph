-- name: CreateTopic :one
INSERT INTO topics (title, created_at)
VALUES (?, ?)
RETURNING *;

-- name: GetTopic :one
SELECT * FROM topics
WHERE id = ?;

-- name: ListTopics :many
-- The sidebar lists the newest Topic first (its "recent" list in Figma).
SELECT * FROM topics
ORDER BY created_at DESC, id DESC;

-- name: DeleteTopic :execrows
DELETE FROM topics
WHERE id = ?;
