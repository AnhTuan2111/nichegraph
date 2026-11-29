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
