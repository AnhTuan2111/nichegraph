package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

func threadIDs(titles []store.VozTitle) []int64 {
	ids := make([]int64, 0, len(titles))
	for _, t := range titles {
		ids = append(ids, t.ThreadID)
	}

	return ids
}

// The Voz title index finds a keyword as a phrase first, then as all its words, and has no record until it is built.
func TestVozTitleIndex(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	_, ok, err := s.VozSitemap(t.Context())
	require.NoError(t, err)
	assert.False(t, ok, "a new database has no index yet")

	require.NoError(t, s.AddVozTitles(t.Context(), []store.VozTitle{
		{ThreadID: 175933, Title: "kinh nghiem di tam dao"},
		{ThreadID: 656950, Title: "xin dia chi homestay dep o tam dao"},
		{ThreadID: 882254, Title: "con dao trong tam"},
		{ThreadID: 983154, Title: "xin tu van homestay cho 9 nguoi sach dep gia on tai tam dao"},
		{ThreadID: 874570, Title: "laptop lap trinh 15tr"},
	}))

	found, err := s.SearchVozTitles(t.Context(), []string{"tam", "dao"}, 10, nil)
	require.NoError(t, err)

	ids := threadIDs(found)
	require.Len(t, ids, 4)
	assert.ElementsMatch(t, []int64{175933, 656950, 983154}, ids[:3], "the phrase comes first")
	assert.Equal(t, int64(882254), ids[3], "the words anywhere come after")

	found, err = s.SearchVozTitles(t.Context(), []string{"tam", "dao"}, 2, nil)
	require.NoError(t, err)
	assert.Len(t, found, 2, "the limit holds")

	found, err = s.SearchVozTitles(t.Context(), []string{"homestay", "tam", "dao"}, 10, nil)
	require.NoError(t, err)
	assert.Len(t, found, 2, "every word must be there when the phrase is not")

	found, err = s.SearchVozTitles(t.Context(), []string{`tam"`, "OR", "NEAR(dao)"}, 10, nil)
	require.NoError(t, err, "a word is never read as FTS5 syntax")
	assert.Empty(t, found)

	require.NoError(t, s.SetVozSitemap(t.Context(), db.SetVozSitemapParams{Parts: 17, MaxThreadID: 983154, ReadAt: 5}))

	m, ok, err := s.VozSitemap(t.Context())
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, db.VozSitemap{ID: 1, Parts: 17, MaxThreadID: 983154, ReadAt: 5}, m)

	require.NoError(t, s.ClearVozTitles(t.Context()))

	found, err = s.SearchVozTitles(t.Context(), []string{"laptop"}, 10, nil)
	require.NoError(t, err)
	assert.Empty(t, found)
}

// A thread added again replaces its row, so a refresh that reads a part twice leaves one row per thread; and the
// threads a Topic holds are left out before the limit, so a keyword still brings the threads ranked after them
// (CodeRabbit on #50).
func TestVozTitlesOncePerThreadAndPastTheOnesHeld(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	var titles []store.VozTitle
	for id := int64(1); id <= 6; id++ {
		titles = append(titles, store.VozTitle{ThreadID: id, Title: "laptop lap trinh"})
	}

	require.NoError(t, s.AddVozTitles(t.Context(), titles))
	require.NoError(t, s.AddVozTitles(t.Context(), titles[3:]), "a part read again")
	require.NoError(t, s.AddVozTitles(t.Context(), []store.VozTitle{{ThreadID: 6, Title: "laptop lap trinh 20tr"}}))

	found, err := s.SearchVozTitles(t.Context(), []string{"laptop", "lap", "trinh"}, 10, nil)
	require.NoError(t, err)
	assert.ElementsMatch(t, []int64{1, 2, 3, 4, 5, 6}, threadIDs(found), "one row per thread")

	found, err = s.SearchVozTitles(t.Context(), []string{"20tr"}, 10, nil)
	require.NoError(t, err)
	assert.Equal(t, []int64{6}, threadIDs(found), "the title added last is the one kept")

	found, err = s.SearchVozTitles(t.Context(), []string{"laptop", "lap", "trinh"}, 2, []int64{5, 4})
	require.NoError(t, err)
	assert.Equal(t, []int64{3, 2}, threadIDs(found), "the newest threads not held, after the ones held")

	found, err = s.SearchVozTitles(t.Context(), []string{"lap", "laptop"}, 10, []int64{1, 2, 3})
	require.NoError(t, err)
	assert.ElementsMatch(t, []int64{4, 5, 6}, threadIDs(found), "the words query leaves them out too")
}

// Threads taken out of the index are no longer found; an empty list removes nothing.
func TestRemoveVozTitles(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	require.NoError(t, s.AddVozTitles(t.Context(), []store.VozTitle{
		{ThreadID: 1, Title: "laptop lap trinh"}, {ThreadID: 2, Title: "laptop lap trinh"},
		{ThreadID: 3, Title: "laptop lap trinh"},
	}))
	require.NoError(t, s.RemoveVozTitles(t.Context(), nil))
	require.NoError(t, s.RemoveVozTitles(t.Context(), []int64{3, 1}))

	found, err := s.SearchVozTitles(t.Context(), []string{"laptop"}, 10, nil)
	require.NoError(t, err)
	assert.Equal(t, []int64{2}, threadIDs(found))
}

// One Run at a time builds or refreshes the shared title index; a Run that gives up waiting gets its context's error.
func TestLockVozIndex(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	unlock, err := s.LockVozIndex(t.Context())
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	_, err = s.LockVozIndex(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded, "held by the first Run")

	unlock()

	unlockAgain, err := s.LockVozIndex(t.Context())
	require.NoError(t, err, "free once the first Run is done")
	unlockAgain()
}

// The answer's search takes any of the question's words, ranked by BM25, and leaves out words of one letter.
func TestSearchVozTitlesAny(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	require.NoError(t, s.AddVozTitles(t.Context(), []store.VozTitle{
		{ThreadID: 1, Title: "laptop lap trinh 15tr"},
		{ThreadID: 2, Title: "tu van laptop sinh vien"},
		{ThreadID: 3, Title: "xe ga nu di lam"},
		{ThreadID: 4, Title: "o to cu"},
	}))

	found, err := s.SearchVozTitlesAny(t.Context(), []string{"laptop", "lap", "trinh", "cho", "sinh", "vien", "o"}, 10)
	require.NoError(t, err)
	assert.Equal(t, []int64{1, 2}, threadIDs(found),
		"the title holding most of the words first; one letter matches nothing")

	found, err = s.SearchVozTitlesAny(t.Context(), []string{"laptop", "laptop"}, 1)
	require.NoError(t, err)
	assert.Len(t, found, 1, "the limit holds")

	found, err = s.SearchVozTitlesAny(t.Context(), []string{"o", "a"}, 10)
	require.NoError(t, err)
	assert.Empty(t, found, "no word long enough")
}

// An answer is stored with the threads it cites; an empty answer is stored too.
func TestSaveAnswer(t *testing.T) {
	t.Parallel()

	s, _ := open(t)

	topic, err := s.CreateTopic(t.Context(), db.CreateTopicParams{Title: "Laptop", CreatedAt: 1})
	require.NoError(t, err)

	run, err := s.StartRun(t.Context(), db.StartRunParams{TopicID: topic.ID, Question: "q", Runtime: "claude-code"})
	require.NoError(t, err)

	require.NoError(t, s.SaveAnswer(t.Context(), run.ID, "Nên chọn ThinkPad [1].", 5, []db.AddAnswerSourceParams{
		{Number: 1, ThreadID: 874570, Title: "Laptop lập trình 15tr", Link: "https://voz.vn/t/874570/#post-1", PostedAt: 7},
	}))

	got, err := s.GetRun(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, "Nên chọn ThinkPad [1].", got.Answer.String)
	assert.Equal(t, int64(5), got.AnsweredAt.Int64)

	sources, err := s.ListAnswerSources(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, []db.AnswerSource{{
		RunID: run.ID, Number: 1, ThreadID: 874570, Title: "Laptop lập trình 15tr", Link: "https://voz.vn/t/874570/#post-1",
		PostedAt: 7,
	}}, sources)

	other, err := s.CreateTopic(t.Context(), db.CreateTopicParams{Title: "Xe", CreatedAt: 2})
	require.NoError(t, err)

	empty, err := s.StartRun(t.Context(), db.StartRunParams{TopicID: other.ID, Question: "q", Runtime: "claude-code"})
	require.NoError(t, err)
	require.NoError(t, s.SaveAnswer(t.Context(), empty.ID, "", 6, nil))

	got, err = s.GetRun(t.Context(), empty.ID)
	require.NoError(t, err)
	assert.True(t, got.Answer.Valid, "an empty answer says no thread was found")
}
