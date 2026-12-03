-- Voz in place of Reddit (issue #49, design in #48; owner, 2026-12-02). Reddit is no longer read, so the Reddit Posts
-- earlier Runs stored can no longer be checked again (ADR on keeping Posts, decision 4): they are deleted, and with
-- them everything that rested on them, which is every Entity, Relationship and Claim stored so far. A Post is now named
-- by its source ("voz:<thread>:<post>"), an Author is unique within its source, and a search records the place it ran.
-- The Voz title index lives here too: SQL belongs to internal/store and schema changes are migrations
-- (docs/conventions.md, Go). Rebuilding a table follows SQLite's "Making Other Kinds Of Table Schema Changes".

-- +goose Up
DELETE FROM claim_posts;
DELETE FROM relationship_posts;
DELETE FROM entity_posts;
DELETE FROM claims;
DELETE FROM relationships;
DELETE FROM entities;
DELETE FROM posts;
DELETE FROM authors;

DROP TABLE posts;
DROP TABLE authors;

CREATE TABLE authors (
    id     INTEGER NOT NULL PRIMARY KEY,
    source TEXT    NOT NULL CHECK (length(source) > 0),
    name   TEXT    NOT NULL CHECK (length(name) > 0),
    UNIQUE (source, name)
) STRICT;

CREATE TABLE posts (
    id               INTEGER NOT NULL PRIMARY KEY,
    topic_id         INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    run_id           INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    source_id        TEXT    NOT NULL CHECK (source_id GLOB '[a-z]*:*'),
    parent_source_id TEXT,
    author_id        INTEGER NOT NULL REFERENCES authors (id),
    text             TEXT    NOT NULL,
    link             TEXT    NOT NULL,
    posted_at        INTEGER NOT NULL,
    is_ad            INTEGER NOT NULL CHECK (is_ad IN (0, 1)),
    UNIQUE (topic_id, source_id)
) STRICT;

CREATE INDEX posts_run ON posts (run_id);
CREATE INDEX posts_author ON posts (author_id);

ALTER TABLE searches RENAME COLUMN subreddit TO place;

-- Every Topic is checked again from scratch: its Posts are gone.
UPDATE topics SET posts_checked_at = NULL;

-- Every thread Voz's sitemap lists: its title as the URL spells it (no diacritics, words joined by spaces). The rowid
-- is the thread's id, so a thread added again replaces its row instead of adding a second one.
CREATE VIRTUAL TABLE voz_titles USING fts5(title);

-- The one record of the last read of the sitemap: how many parts it had, the newest thread read, and when.
CREATE TABLE voz_sitemap (
    id            INTEGER NOT NULL PRIMARY KEY CHECK (id = 1),
    parts         INTEGER NOT NULL CHECK (parts > 0),
    max_thread_id INTEGER NOT NULL,
    read_at       INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE voz_sitemap;
DROP TABLE voz_titles;

ALTER TABLE searches RENAME COLUMN place TO subreddit;

DELETE FROM claim_posts;
DELETE FROM relationship_posts;
DELETE FROM entity_posts;
DELETE FROM claims;
DELETE FROM relationships;
DELETE FROM entities;
DELETE FROM posts;
DELETE FROM authors;

DROP TABLE posts;
DROP TABLE authors;

CREATE TABLE authors (
    id   INTEGER NOT NULL PRIMARY KEY,
    name TEXT    NOT NULL UNIQUE CHECK (length(name) > 0)
) STRICT;

CREATE TABLE posts (
    id               INTEGER NOT NULL PRIMARY KEY,
    topic_id         INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    run_id           INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    reddit_id        TEXT    NOT NULL CHECK (substr(reddit_id, 1, 3) IN ('t3_', 't1_')),
    parent_reddit_id TEXT,
    author_id        INTEGER NOT NULL REFERENCES authors (id),
    text             TEXT    NOT NULL,
    link             TEXT    NOT NULL,
    posted_at        INTEGER NOT NULL,
    is_ad            INTEGER NOT NULL CHECK (is_ad IN (0, 1)),
    UNIQUE (topic_id, reddit_id)
) STRICT;

CREATE INDEX posts_run ON posts (run_id);
CREATE INDEX posts_author ON posts (author_id);
