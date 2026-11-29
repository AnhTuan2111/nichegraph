-- A Topic has at most one Run going (CodeRabbit on #13): two Runs writing one Topic's graph at once could each add
-- to an Entity the other added, and undoing one would take the other's Claims with it.

-- +goose Up
CREATE UNIQUE INDEX runs_one_running ON runs (topic_id) WHERE status = 'running';

-- +goose Down
DROP INDEX runs_one_running;
