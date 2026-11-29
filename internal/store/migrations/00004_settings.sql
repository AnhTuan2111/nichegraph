-- The app's settings (issue #14): the Runtime and the language chosen on the Settings screen, one row per key.

-- +goose Up
CREATE TABLE settings (
    key   TEXT NOT NULL PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;

-- +goose Down
DROP TABLE settings;
