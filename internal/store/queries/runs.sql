-- name: StartRun :one
INSERT INTO runs (topic_id, question, runtime, status, started_at)
VALUES (?, ?, ?, 'running', ?)
RETURNING *;

-- name: FinishRun :execrows
-- Ends a running Run. Error is set when, and only when, the status is failed (a CHECK in the migration).
UPDATE runs
SET status = ?, error = ?, finished_at = ?
WHERE id = ? AND status = 'running';

-- name: ListRuns :many
-- The Runs panel shows the newest Run first (screen 05 in Figma).
SELECT * FROM runs
WHERE topic_id = ?
ORDER BY started_at DESC, id DESC;
