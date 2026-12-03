-- What the desktop app reads for its screens (issue #14).

-- name: ListSettings :many
SELECT * FROM settings;

-- name: SetSetting :exec
INSERT INTO settings (key, value) VALUES (?, ?)
ON CONFLICT (key) DO UPDATE SET value = excluded.value;

-- name: GraphNodes :many
-- The graph's nodes: each Entity with the number of Posts it rests on, which sizes its label.
SELECT e.id, e.name, e.type, e.description, COUNT(ep.post_id) AS posts
FROM entities e
LEFT JOIN entity_posts ep ON ep.entity_id = e.id
WHERE e.topic_id = ?
GROUP BY e.id
ORDER BY e.id;

-- name: GetEntity :one
SELECT * FROM entities
WHERE id = ?;

-- name: ListEntityClaims :many
-- The node panel's Claims, the most Authors first, each with the Posts behind it.
SELECT c.id, c.text, COUNT(DISTINCT p.author_id) AS authors, CAST(MIN(p.is_ad) AS INTEGER) AS all_ads,
       CAST(group_concat(DISTINCT p.source_id) AS TEXT) AS post_ids
FROM claims c
JOIN claim_posts cp ON cp.claim_id = c.id
JOIN posts p ON p.id = cp.post_id
WHERE c.entity_id = ?
GROUP BY c.id
ORDER BY authors DESC, c.id;

-- name: ListEntityPosts :many
-- The Posts an Entity rests on, its own and those of its Claims (a Claim may rest on a Post the Entity does not; #39),
-- oldest first, with their Author's name.
SELECT p.source_id, p.parent_source_id, a.name AS author, p.text, p.link, p.posted_at, p.is_ad
FROM posts p
JOIN authors a ON a.id = p.author_id
WHERE p.id IN (
    SELECT ep.post_id FROM entity_posts ep WHERE ep.entity_id = sqlc.arg(entity_id)
    UNION
    SELECT cp.post_id FROM claim_posts cp JOIN claims c ON c.id = cp.claim_id WHERE c.entity_id = sqlc.arg(entity_id)
)
ORDER BY p.posted_at, p.id;

-- name: TopicCounts :one
-- The Topic's header: how many Posts it holds and how many Authors wrote them.
SELECT COUNT(*) AS posts, COUNT(DISTINCT author_id) AS authors
FROM posts
WHERE topic_id = ?;

-- name: GraphClaims :many
-- The graph's Claim nodes, hung on their Entity; all_ads is 1 when every Post behind the Claim is flagged.
SELECT c.id, c.entity_id, c.text, COUNT(DISTINCT p.author_id) AS authors, CAST(MIN(p.is_ad) AS INTEGER) AS all_ads
FROM claims c
JOIN claim_posts cp ON cp.claim_id = c.id
JOIN posts p ON p.id = cp.post_id
WHERE c.topic_id = ?
GROUP BY c.id
ORDER BY c.id;
