-- A Topic's graph (issue #5): the Posts a Run read and the Entities, Relationships and Claims the model took from them,
-- named after docs/glossary.md, columns after GraphRAG's data_model/schemas.py. Every Post, Entity, Relationship,
-- Claim and link records the Run that added it, so the graph can be read as of a Run, and deleting a Run undoes it
-- (owner, 2026-11-29; Datomic's as-of). What is kept, and for how long, follows
-- docs/decisions/2026-11-29-keep-posts-while-their-topic-exists.md.

-- +goose Up

-- When the Topic's Posts were last read again by id (ADR, decision 4); NULL until the first check.
ALTER TABLE topics ADD COLUMN posts_checked_at INTEGER;

-- Each search a Run made, with what it found or why it failed.
CREATE TABLE searches (
    id          INTEGER NOT NULL PRIMARY KEY,
    run_id      INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    subreddit   TEXT    NOT NULL,
    query       TEXT    NOT NULL,
    found       INTEGER NOT NULL CHECK (found >= 0),
    new         INTEGER NOT NULL CHECK (new >= 0),
    error       TEXT,
    searched_at INTEGER NOT NULL
) STRICT;

CREATE INDEX searches_run ON searches (run_id);

-- A Reddit user, shared by every Topic; one no Post uses is deleted with the Topic (ADR, decision 3).
CREATE TABLE authors (
    id   INTEGER NOT NULL PRIMARY KEY,
    name TEXT    NOT NULL UNIQUE CHECK (length(name) > 0)
) STRICT;

-- A post or a comment (a comment is a Post with a parent), with the columns issue #1 lists.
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

-- One thing people wrote about. The same normalised name and type in a Topic is one Entity (GraphRAG merges entities
-- by title, _group_and_resolve_entities).
CREATE TABLE entities (
    id          INTEGER NOT NULL PRIMARY KEY,
    topic_id    INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    run_id      INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    name        TEXT    NOT NULL CHECK (length(name) > 0),
    norm_name   TEXT    NOT NULL CHECK (length(norm_name) > 0),
    type        TEXT    NOT NULL CHECK (length(type) > 0),
    icon        TEXT    NOT NULL,
    description TEXT    NOT NULL,
    UNIQUE (topic_id, norm_name, type)
) STRICT;

CREATE INDEX entities_run ON entities (run_id);

-- What links two Entities; one per pair in a Topic, as GraphRAG merges relationships by source and target.
CREATE TABLE relationships (
    id          INTEGER NOT NULL PRIMARY KEY,
    topic_id    INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    run_id      INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    source_id   INTEGER NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    target_id   INTEGER NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    description TEXT    NOT NULL,
    UNIQUE (topic_id, source_id, target_id),
    CHECK (source_id <> target_id)
) STRICT;

CREATE INDEX relationships_run ON relationships (run_id);
CREATE INDEX relationships_target ON relationships (target_id);

-- Something someone wrote about an Entity; the same normalised text about one Entity is one Claim, counted by its
-- distinct Authors (docs/glossary.md).
CREATE TABLE claims (
    id        INTEGER NOT NULL PRIMARY KEY,
    topic_id  INTEGER NOT NULL REFERENCES topics (id) ON DELETE CASCADE,
    run_id    INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    entity_id INTEGER NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    text      TEXT    NOT NULL CHECK (length(text) > 0),
    norm_text TEXT    NOT NULL CHECK (length(norm_text) > 0),
    UNIQUE (entity_id, norm_text)
) STRICT;

CREATE INDEX claims_run ON claims (run_id);
CREATE INDEX claims_topic ON claims (topic_id);

-- The Posts behind each Entity, Relationship and Claim: every item rests on at least one Post (vision, principles).
CREATE TABLE entity_posts (
    entity_id INTEGER NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    post_id   INTEGER NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    run_id    INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    PRIMARY KEY (entity_id, post_id)
) STRICT;

CREATE INDEX entity_posts_post ON entity_posts (post_id);
CREATE INDEX entity_posts_run ON entity_posts (run_id);

CREATE TABLE relationship_posts (
    relationship_id INTEGER NOT NULL REFERENCES relationships (id) ON DELETE CASCADE,
    post_id         INTEGER NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    run_id          INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    PRIMARY KEY (relationship_id, post_id)
) STRICT;

CREATE INDEX relationship_posts_post ON relationship_posts (post_id);
CREATE INDEX relationship_posts_run ON relationship_posts (run_id);

CREATE TABLE claim_posts (
    claim_id INTEGER NOT NULL REFERENCES claims (id) ON DELETE CASCADE,
    post_id  INTEGER NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    run_id   INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    PRIMARY KEY (claim_id, post_id)
) STRICT;

CREATE INDEX claim_posts_post ON claim_posts (post_id);
CREATE INDEX claim_posts_run ON claim_posts (run_id);

-- +goose Down
DROP TABLE claim_posts;
DROP TABLE relationship_posts;
DROP TABLE entity_posts;
DROP TABLE claims;
DROP TABLE relationships;
DROP TABLE entities;
DROP TABLE posts;
DROP TABLE authors;
DROP TABLE searches;
ALTER TABLE topics DROP COLUMN posts_checked_at;
