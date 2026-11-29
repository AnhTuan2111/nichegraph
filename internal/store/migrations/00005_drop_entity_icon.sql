-- An Entity's icon now comes from its type (internal/nodetype, the Figma "Graph node" variants), so the icon the
-- model used to name per type is no longer stored.

-- +goose Up
ALTER TABLE entities DROP COLUMN icon;

-- +goose Down
ALTER TABLE entities ADD COLUMN icon TEXT NOT NULL DEFAULT '';
