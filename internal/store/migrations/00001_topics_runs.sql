-- Topics and their Runs (issue #2). The Graph's tables come with the Run (issue #1, step 5). Times are Unix
-- milliseconds passed in by the caller. Words follow docs/glossary.md.

-- +goose Up
CREATE TABLE topics (
    id         INTEGER NOT NULL PRIMARY KEY,
    title      TEXT    NOT NULL CHECK (length(title) > 0),
    created_at INTEGER NOT NULL
) STRICT;

-- A Run is running until it ends; only a failed Run carries an error (screens 07 and 08 in Figma).
CREATE TABLE runs (
    id          INTEGER NOT NULL PRIMARY KEY,
    topic_id    INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    question    TEXT    NOT NULL CHECK (length(question) > 0),
    runtime     TEXT    NOT NULL CHECK (runtime IN ('claude-code', 'codex', 'gemini-api')),
    status      TEXT    NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    error       TEXT,
    started_at  INTEGER NOT NULL,
    finished_at INTEGER,
    CHECK ((status = 'running') = (finished_at IS NULL)),
    CHECK ((status = 'failed') = (error IS NOT NULL))
) STRICT;

CREATE INDEX runs_topic_started ON runs (topic_id, started_at);

-- +goose Down
DROP TABLE runs;
DROP TABLE topics;
