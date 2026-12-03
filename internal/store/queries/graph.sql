-- A Topic's graph (issue #5). An upsert that changes nothing on conflict still returns the existing row's id, so the
-- Run gets the id whether the item is new or merged; the row keeps the Run that first added it.

-- name: SetPostsChecked :exec
UPDATE topics SET posts_checked_at = ? WHERE id = ?;

-- name: AddSearch :exec
INSERT INTO searches (run_id, place, query, found, new, error, searched_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: ListSearches :many
SELECT * FROM searches
WHERE run_id = ?
ORDER BY id;

-- name: UpsertAuthor :one
INSERT INTO authors (source, name) VALUES (?, ?)
ON CONFLICT (source, name) DO UPDATE SET name = excluded.name
RETURNING id;

-- name: AddPost :one
INSERT INTO posts (topic_id, run_id, source_id, parent_source_id, author_id, text, link, posted_at, is_ad)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (topic_id, source_id) DO UPDATE SET source_id = excluded.source_id
RETURNING id;

-- name: ListPostSourceIDs :many
SELECT source_id FROM posts
WHERE topic_id = ?;

-- name: ListPosts :many
SELECT * FROM posts
WHERE topic_id = ?
ORDER BY id;

-- name: DeleteThreadPosts :exec
-- A thread's Posts share the prefix of their source id, such as "voz:123:".
DELETE FROM posts
WHERE topic_id = ? AND substr(source_id, 1, length(sqlc.arg(prefix))) = sqlc.arg(prefix);

-- name: UpsertEntity :one
-- A merged Entity keeps its first description unless it had none.
INSERT INTO entities (topic_id, run_id, name, norm_name, type, description)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (topic_id, norm_name, type) DO UPDATE SET
    description = CASE WHEN entities.description = '' THEN excluded.description ELSE entities.description END
RETURNING id;

-- name: ListEntities :many
SELECT * FROM entities
WHERE topic_id = ?
ORDER BY id;

-- name: UpsertRelationship :one
INSERT INTO relationships (topic_id, run_id, source_id, target_id, description)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (topic_id, source_id, target_id) DO UPDATE SET
    description = CASE WHEN relationships.description = '' THEN excluded.description ELSE relationships.description END
RETURNING id;

-- name: ListRelationships :many
SELECT * FROM relationships
WHERE topic_id = ?
ORDER BY id;

-- name: UpsertClaim :one
INSERT INTO claims (topic_id, run_id, entity_id, text, norm_text)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (entity_id, norm_text) DO UPDATE SET norm_text = excluded.norm_text
RETURNING id;

-- name: ListClaims :many
-- A Claim's count is the number of distinct Authors behind it (docs/glossary.md).
SELECT c.id, c.entity_id, c.text, c.run_id, COUNT(DISTINCT p.author_id) AS authors
FROM claims c
JOIN claim_posts cp ON cp.claim_id = c.id
JOIN posts p ON p.id = cp.post_id
WHERE c.topic_id = ?
GROUP BY c.id
ORDER BY c.id;

-- name: LinkEntityPost :exec
INSERT INTO entity_posts (entity_id, post_id, run_id) VALUES (?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: LinkRelationshipPost :exec
INSERT INTO relationship_posts (relationship_id, post_id, run_id) VALUES (?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: LinkClaimPost :exec
INSERT INTO claim_posts (claim_id, post_id, run_id) VALUES (?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: DeleteClaimsWithoutPosts :exec
-- After Posts are deleted, an item left with no Post behind it goes too: every item rests on a Post (ADR, decision 4).
DELETE FROM claims
WHERE topic_id = ? AND NOT EXISTS (SELECT 1 FROM claim_posts cp WHERE cp.claim_id = claims.id);

-- name: DeleteRelationshipsWithoutPosts :exec
DELETE FROM relationships
WHERE topic_id = ? AND NOT EXISTS (SELECT 1 FROM relationship_posts rp WHERE rp.relationship_id = relationships.id);

-- name: DeleteEntitiesWithoutPosts :exec
DELETE FROM entities
WHERE topic_id = ? AND NOT EXISTS (SELECT 1 FROM entity_posts ep WHERE ep.entity_id = entities.id);

-- name: DeleteUnusedAuthors :exec
DELETE FROM authors
WHERE NOT EXISTS (SELECT 1 FROM posts p WHERE p.author_id = authors.id);

-- name: ListThreadPosts :many
-- A Voz thread's Posts as the Topic holds them, in the order they were written; the answer uses a thread the Topic
-- already holds instead of reading it again (issue #52).
SELECT source_id, text, link, posted_at
FROM posts
WHERE topic_id = sqlc.arg(topic_id) AND substr(source_id, 1, length(sqlc.arg(prefix))) = sqlc.arg(prefix)
ORDER BY posted_at, id;
