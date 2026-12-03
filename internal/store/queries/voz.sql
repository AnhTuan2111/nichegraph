-- The record of the last read of Voz's sitemap (issue #49). The titles themselves are an FTS5 table, written and
-- searched in internal/store/voz.go.

-- name: GetVozSitemap :one
SELECT * FROM voz_sitemap
WHERE id = 1;

-- name: SetVozSitemap :exec
INSERT INTO voz_sitemap (id, parts, max_thread_id, read_at)
VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    parts = excluded.parts, max_thread_id = excluded.max_thread_id, read_at = excluded.read_at;
