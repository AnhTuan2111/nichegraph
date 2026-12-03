package store_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// Tests open a real file in a temporary directory (issue #2), as hypomnema's internal/shared/sqlite tests do.
func open(t *testing.T) (*store.Store, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "data", "nichegraph.db")

	s, err := store.Open(t.Context(), path)
	require.NoError(t, err)

	t.Cleanup(func() { _ = s.Close() })

	return s, path
}

// A new database is in WAL mode, private to its owner, and already migrated.
func TestOpenCreatesAPrivateMigratedDatabase(t *testing.T) {
	t.Parallel()

	s, path := open(t)

	topics, err := s.ListTopics(t.Context())
	require.NoError(t, err)
	assert.Empty(t, topics)

	_, err = os.Stat(path + "-wal")
	require.NoError(t, err, "WAL mode keeps a -wal file beside the database")

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

		dir, err := os.Stat(filepath.Dir(path))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), dir.Mode().Perm())
	}
}

// A new database in a folder that already exists leaves that folder's permissions alone: -db may name the person's
// Documents.
func TestOpenKeepsAnExistingFolderAsItIs(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits do not apply on Windows")
	}

	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o755)) //nolint:gosec // The folder is shared on purpose, like a home folder.

	path := filepath.Join(dir, "nichegraph.db")

	s, err := store.Open(t.Context(), path)
	require.NoError(t, err)
	require.NoError(t, s.Close())

	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())

	file, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), file.Mode().Perm())
}

// Reopening keeps the data and applies no migration twice: the file is the state.
func TestOpenReopensTheSameData(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "nichegraph.db")

	s, err := store.Open(t.Context(), path)
	require.NoError(t, err)

	_, err = s.CreateTopic(t.Context(), db.CreateTopicParams{Title: "Homestay Tam Đảo", CreatedAt: 1})
	require.NoError(t, err)
	require.NoError(t, s.Close())

	s, err = store.Open(t.Context(), path)
	require.NoError(t, err)

	t.Cleanup(func() { _ = s.Close() })

	topics, err := s.ListTopics(t.Context())
	require.NoError(t, err)
	require.Len(t, topics, 1)
	assert.Equal(t, "Homestay Tam Đảo", topics[0].Title)
}

// A relative path would depend on the directory the program was started from; it is refused.
func TestOpenRefusesARelativePath(t *testing.T) {
	t.Parallel()

	_, err := store.Open(t.Context(), "nichegraph.db")
	require.ErrorContains(t, err, "must be absolute")
}

// A database other users can read is refused instead of quietly tightened, since it may already have leaked.
func TestOpenRefusesADatabaseOthersCanRead(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits do not apply on Windows")
	}

	path := filepath.Join(t.TempDir(), "nichegraph.db")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	require.NoError(t, os.Chmod(path, 0o644)) //nolint:gosec // The test makes the file readable by others on purpose.

	_, err := store.Open(t.Context(), path)
	require.ErrorContains(t, err, "must be 0600")
}

// The sidebar lists the newest Topic first.
func TestListTopicsNewestFirst(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	for i, title := range []string{"Homestay Tam Đảo", "Quán cà phê Hà Nội"} {
		_, err := s.CreateTopic(t.Context(), db.CreateTopicParams{Title: title, CreatedAt: int64(i + 1)})
		require.NoError(t, err)
	}

	topics, err := s.ListTopics(t.Context())
	require.NoError(t, err)
	require.Len(t, topics, 2)
	assert.Equal(t, "Quán cà phê Hà Nội", topics[0].Title)
	assert.Equal(t, "Homestay Tam Đảo", topics[1].Title)
}

// A Run starts running, ends once, and only a failed Run keeps an error.
func TestRunStartsAndFinishesOnce(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	topic, err := s.CreateTopic(t.Context(), db.CreateTopicParams{Title: "Homestay Tam Đảo", CreatedAt: 1})
	require.NoError(t, err)

	run, err := s.StartRun(t.Context(), db.StartRunParams{
		TopicID: topic.ID, Question: "Homestay nào ở Tam Đảo rẻ mà được khen?", Runtime: "claude-code", StartedAt: 2,
	})
	require.NoError(t, err)
	assert.Equal(t, "running", run.Status)
	assert.False(t, run.FinishedAt.Valid)

	finish := db.FinishRunParams{
		Status:     "failed",
		Error:      sql.NullString{String: "voz is busy", Valid: true},
		FinishedAt: sql.NullInt64{Int64: 3, Valid: true},
		ID:         run.ID,
	}

	n, err := s.FinishRun(t.Context(), finish)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	n, err = s.FinishRun(t.Context(), finish)
	require.NoError(t, err)
	assert.Equal(t, int64(0), n, "a Run that has ended is not ended again")

	runs, err := s.ListRuns(t.Context(), topic.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, "failed", runs[0].Status)
	assert.Equal(t, "voz is busy", runs[0].Error.String)
}

// The table refuses what the Run's states do not allow: an unknown Runtime, a success with an error.
func TestRunsRefuseInvalidRows(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	topic, err := s.CreateTopic(t.Context(), db.CreateTopicParams{Title: "Homestay Tam Đảo", CreatedAt: 1})
	require.NoError(t, err)

	_, err = s.StartRun(t.Context(), db.StartRunParams{
		TopicID: topic.ID, Question: "Homestay nào rẻ?", Runtime: "opus", StartedAt: 2,
	})
	require.Error(t, err, "only the three Runtimes are allowed")

	run, err := s.StartRun(t.Context(), db.StartRunParams{
		TopicID: topic.ID, Question: "Homestay nào rẻ?", Runtime: "codex", StartedAt: 2,
	})
	require.NoError(t, err)

	_, err = s.FinishRun(t.Context(), db.FinishRunParams{
		Status:     "succeeded",
		Error:      sql.NullString{String: "should not be here", Valid: true},
		FinishedAt: sql.NullInt64{Int64: 3, Valid: true},
		ID:         run.ID,
	})
	require.Error(t, err, "a succeeded Run has no error")

	_, err = s.StartRun(t.Context(), db.StartRunParams{
		TopicID: topic.ID + 1, Question: "Homestay nào rẻ?", Runtime: "codex", StartedAt: 2,
	})
	require.Error(t, err, "a Run belongs to a Topic that exists")
}

// Deleting a Topic deletes its Runs with it.
func TestDeleteTopicDeletesItsRuns(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	topic, err := s.CreateTopic(t.Context(), db.CreateTopicParams{Title: "Homestay Tam Đảo", CreatedAt: 1})
	require.NoError(t, err)

	_, err = s.StartRun(t.Context(), db.StartRunParams{
		TopicID: topic.ID, Question: "Homestay nào rẻ?", Runtime: "gemini-api", StartedAt: 2,
	})
	require.NoError(t, err)

	n, err := s.DeleteTopic(t.Context(), topic.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	runs, err := s.ListRuns(t.Context(), topic.ID)
	require.NoError(t, err)
	assert.Empty(t, runs)

	_, err = s.GetTopic(t.Context(), topic.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
}

// The node panel's Posts are the Entity's own and its Claims': a Claim may rest on a Post the Entity was never linked to,
// as data stored by earlier versions has, and the panel must still show it (#39).
func TestListEntityPostsHoldsItsClaimsPosts(t *testing.T) {
	t.Parallel()

	s, _ := open(t)
	ctx := t.Context()

	topic, err := s.CreateTopic(ctx, db.CreateTopicParams{Title: "Tam Đảo", CreatedAt: 1})
	require.NoError(t, err)

	run, err := s.StartRun(ctx, db.StartRunParams{TopicID: topic.ID, Question: "q", Runtime: "claude-code", StartedAt: 2})
	require.NoError(t, err)

	author, err := s.UpsertAuthor(ctx, db.UpsertAuthorParams{Source: "voz", Name: "u1"})
	require.NoError(t, err)

	post := func(id string, at int64) int64 {
		p, err := s.AddPost(ctx, db.AddPostParams{
			TopicID: topic.ID, RunID: run.ID, SourceID: id, AuthorID: author, Text: id, Link: "https://voz.vn/t/" + id,
			PostedAt: at,
		})
		require.NoError(t, err)

		return p
	}
	own, claimOnly := post("voz:1:10", 10), post("voz:1:20", 20)
	post("voz:2:30", 30) // a Post of the Topic about something else

	entity, err := s.UpsertEntity(ctx, db.UpsertEntityParams{
		TopicID: topic.ID, RunID: run.ID, Name: "Sapa", NormName: "sapa", Type: "place",
	})
	require.NoError(t, err)
	require.NoError(t, s.LinkEntityPost(ctx, db.LinkEntityPostParams{EntityID: entity, PostID: own, RunID: run.ID}))

	claim, err := s.UpsertClaim(ctx, db.UpsertClaimParams{
		TopicID: topic.ID, RunID: run.ID, EntityID: entity, Text: "3 ngày là đủ", NormText: "3 ngày là đủ",
	})
	require.NoError(t, err)
	require.NoError(t, s.LinkClaimPost(ctx, db.LinkClaimPostParams{ClaimID: claim, PostID: own, RunID: run.ID}))
	require.NoError(t, s.LinkClaimPost(ctx, db.LinkClaimPostParams{ClaimID: claim, PostID: claimOnly, RunID: run.ID}))

	rows, err := s.ListEntityPosts(ctx, entity)
	require.NoError(t, err)

	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.SourceID)
	}

	assert.Equal(t, []string{"voz:1:10", "voz:1:20"}, ids, "its own and its Claim's, oldest first, once each")
}
