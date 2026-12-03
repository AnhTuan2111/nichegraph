package store

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Migration 00005 turns the types the model used to make up into keys of internal/nodetype: a type that is a key stays,
// another takes the key whose icon the model chose for it, and the rest become "other" (issue #21).
func TestMigrationMapsOldTypesByTheirIcon(t *testing.T) {
	t.Parallel()

	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	require.NoError(t, err)

	t.Cleanup(func() { _ = conn.Close() })

	sub, err := fs.Sub(migrations, "migrations")
	require.NoError(t, err)

	p, err := goose.NewProvider(goose.DialectSQLite3, conn, sub)
	require.NoError(t, err)

	_, err = p.UpTo(t.Context(), 4)
	require.NoError(t, err)

	_, err = conn.ExecContext(t.Context(), `
		INSERT INTO topics (id, title, created_at) VALUES (1, 'Homestay Tam Đảo', 0);
		INSERT INTO runs (id, topic_id, question, runtime, status, started_at, finished_at)
		VALUES (1, 1, 'q', 'claude-code', 'succeeded', 0, 1);
		INSERT INTO entities (topic_id, run_id, name, norm_name, type, icon, description) VALUES
			(1, 1, 'Tam Đảo', 'tam đảo', 'place', '', ''),
			(1, 1, 'Vườn quốc gia', 'vườn quốc gia', 'park', 'tree', ''),
			(1, 1, 'Bến xe', 'bến xe', 'bus-station', 'bus', ''),
			(1, 1, 'Trang web', 'trang web', 'site', 'browser', ''),
			(1, 1, 'Rừng thông', 'rừng thông', 'tree', 'tree', ''),
			(1, 1, 'Rừng Thông', 'rừng thông', 'park', 'tree', '');`)
	require.NoError(t, err)

	_, err = p.UpTo(t.Context(), 5)
	require.NoError(t, err)

	rows, err := conn.QueryContext(t.Context(), `SELECT name, type FROM entities ORDER BY id`)
	require.NoError(t, err)

	defer func() { _ = rows.Close() }()

	got := map[string]string{}

	for rows.Next() {
		var name, typ string
		require.NoError(t, rows.Scan(&name, &typ))
		got[name] = typ
	}

	require.NoError(t, rows.Err())
	// "Rừng Thông" would clash with "Rừng thông" as a "tree" of the same name, so it keeps "park", which is not a key and
	// is drawn as "other", as the migration's header says.
	assert.Equal(t, map[string]string{
		"Tam Đảo": "place", "Vườn quốc gia": "tree", "Bến xe": "route", "Trang web": "other",
		"Rừng thông": "tree", "Rừng Thông": "park",
	}, got)
}

// Migration 00006 replaces Reddit with Voz (issue #49): the Reddit Posts can no longer be checked again, so they go with
// everything that rested on them; Topics and Runs stay, and a search keeps its place under the new column name.
func TestMigrationDropsRedditPosts(t *testing.T) {
	t.Parallel()

	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	require.NoError(t, err)

	t.Cleanup(func() { _ = conn.Close() })

	sub, err := fs.Sub(migrations, "migrations")
	require.NoError(t, err)

	p, err := goose.NewProvider(goose.DialectSQLite3, conn, sub)
	require.NoError(t, err)

	_, err = p.UpTo(t.Context(), 5)
	require.NoError(t, err)

	_, err = conn.ExecContext(t.Context(), `
		INSERT INTO topics (id, title, created_at, posts_checked_at) VALUES (1, 'Homestay Tam Đảo', 0, 5);
		INSERT INTO runs (id, topic_id, question, runtime, status, started_at, finished_at)
		VALUES (1, 1, 'q', 'claude-code', 'succeeded', 0, 1);
		INSERT INTO searches (run_id, subreddit, query, found, new, searched_at) VALUES (1, 'VietNam', 'Tam Dao', 3, 3, 0);
		INSERT INTO authors (id, name) VALUES (1, 'user_a');
		INSERT INTO posts (id, topic_id, run_id, reddit_id, author_id, text, link, posted_at, is_ad)
		VALUES (1, 1, 1, 't3_abc', 1, 'text', 'https://www.reddit.com/abc', 0, 0);
		INSERT INTO entities (id, topic_id, run_id, name, norm_name, type, description)
		VALUES (1, 1, 1, 'Tam Đảo', 'tam đảo', 'place', '');
		INSERT INTO entity_posts (entity_id, post_id, run_id) VALUES (1, 1, 1);
		INSERT INTO claims (id, topic_id, run_id, entity_id, text, norm_text) VALUES (1, 1, 1, 1, 'mát', 'mát');
		INSERT INTO claim_posts (claim_id, post_id, run_id) VALUES (1, 1, 1);`)
	require.NoError(t, err)

	_, err = p.UpTo(t.Context(), 6)
	require.NoError(t, err)

	for table, want := range map[string]int{
		"topics": 1, "runs": 1, "searches": 1, "authors": 0, "posts": 0, "entities": 0, "claims": 0,
		"entity_posts": 0, "claim_posts": 0, "voz_titles": 0, "voz_sitemap": 0,
	} {
		var n int
		require.NoError(t, conn.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM "+table).Scan(&n))
		assert.Equal(t, want, n, table)
	}

	var place string
	require.NoError(t, conn.QueryRowContext(t.Context(), "SELECT place FROM searches").Scan(&place))
	assert.Equal(t, "VietNam", place)

	var checked sql.NullInt64
	require.NoError(t, conn.QueryRowContext(t.Context(), "SELECT posts_checked_at FROM topics").Scan(&checked))
	assert.False(t, checked.Valid, "every Topic is checked again from scratch")

	_, err = p.DownTo(t.Context(), 5)
	require.NoError(t, err, "the migration can be rolled back")
}

// Migration 00007 adds the answer a Run writes (issue #52): a Run of before has none, and going down removes the
// answer and its sources with them.
func TestMigrationAddsTheAnswer(t *testing.T) {
	t.Parallel()

	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	require.NoError(t, err)

	t.Cleanup(func() { _ = conn.Close() })

	sub, err := fs.Sub(migrations, "migrations")
	require.NoError(t, err)

	p, err := goose.NewProvider(goose.DialectSQLite3, conn, sub)
	require.NoError(t, err)

	_, err = p.UpTo(t.Context(), 6)
	require.NoError(t, err)

	_, err = conn.ExecContext(t.Context(), `
		INSERT INTO topics (id, title, created_at) VALUES (1, 'Laptop', 0);
		INSERT INTO runs (id, topic_id, question, runtime, status, started_at)
		VALUES (1, 1, 'q', 'claude-code', 'running', 0);`)
	require.NoError(t, err)

	_, err = p.UpTo(t.Context(), 7)
	require.NoError(t, err)

	var answer sql.NullString
	require.NoError(t, conn.QueryRowContext(t.Context(), "SELECT answer FROM runs WHERE id = 1").Scan(&answer))
	assert.False(t, answer.Valid, "a Run of before has no answer")

	_, err = conn.ExecContext(t.Context(), `
		UPDATE runs SET answer = 'Nên chọn ThinkPad [1].', answered_at = 2 WHERE id = 1;
		INSERT INTO answer_sources (run_id, number, thread_id, title, link, posted_at)
		VALUES (1, 1, 874570, 'Laptop', 'https://voz.vn/t/874570/', 1);`)
	require.NoError(t, err)

	_, err = conn.ExecContext(t.Context(), `INSERT INTO answer_sources (run_id, number, thread_id, title, link, posted_at)
		VALUES (1, 0, 1, 't', 'l', 1)`)
	require.Error(t, err, "sources are numbered from 1")

	_, err = p.DownTo(t.Context(), 6)
	require.NoError(t, err)

	var n int
	require.NoError(t, conn.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM runs").Scan(&n))
	assert.Equal(t, 1, n)

	_, err = conn.ExecContext(t.Context(), "SELECT answer FROM runs")
	require.Error(t, err, "the column is gone")
}
