-- The answer a Run writes before it builds the graph (issue #52, design in #48, items 5 and 12): its text, when it was
-- done, and the Voz threads it cites by number. A Run that has not answered yet, or ran before this migration, has no
-- answer; an empty answer means no thread was found. Words follow docs/glossary.md.

-- +goose Up
ALTER TABLE runs ADD COLUMN answer TEXT;
ALTER TABLE runs ADD COLUMN answered_at INTEGER;

-- The threads an answer cites, numbered from 1 in the order the prompt gave them, with what the page shows of each.
CREATE TABLE answer_sources (
    run_id    INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number    INTEGER NOT NULL CHECK (number > 0),
    thread_id INTEGER NOT NULL,
    title     TEXT    NOT NULL,
    link      TEXT    NOT NULL,
    -- posted_at is when the thread's first post was written, Unix milliseconds.
    posted_at INTEGER NOT NULL,
    PRIMARY KEY (run_id, number)
) STRICT;

-- +goose Down
DROP TABLE answer_sources;
ALTER TABLE runs DROP COLUMN answered_at;
ALTER TABLE runs DROP COLUMN answer;
