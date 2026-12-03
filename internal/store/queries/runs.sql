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

-- name: GetRun :one
SELECT * FROM runs
WHERE id = ?;

-- name: DeleteRun :execrows
-- Undoes a Run: everything it added goes with it, through ON DELETE CASCADE on each run_id (issue #5). Only the
-- Topic's latest Run can be undone: a later Run may have added Claims and links to an Entity this Run added, and they
-- would go with it (CodeRabbit on #13).
DELETE FROM runs
WHERE runs.id = ? AND runs.status <> 'running'
  AND NOT EXISTS (SELECT 1 FROM runs AS later WHERE later.topic_id = runs.topic_id AND later.id > runs.id);

-- name: FailInterruptedRuns :execrows
-- A Run still running when the program starts was cut off by the program closing; the app marks it failed on start,
-- so the Topic can run again (runs_one_running).
UPDATE runs
SET status = 'failed', error = 'interrupted', finished_at = ?
WHERE status = 'running';

-- name: SetRunAnswer :exec
-- Records the answer a Run wrote, before the Run goes on to the graph (issue #52).
UPDATE runs
SET answer = ?, answered_at = ?
WHERE id = ?;

-- name: AddAnswerSource :exec
INSERT INTO answer_sources (run_id, number, thread_id, title, link, posted_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: ListAnswerSources :many
-- The threads a Run's answer cites, in the order of their numbers.
SELECT * FROM answer_sources
WHERE run_id = ?
ORDER BY number;
