package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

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

	found, err := s.SearchVozTitles(t.Context(), []string{"tam", "dao"}, 10)
	require.NoError(t, err)

	ids := make([]int64, 0, len(found))
	for _, f := range found {
		ids = append(ids, f.ThreadID)
	}

	require.Len(t, ids, 4)
	assert.ElementsMatch(t, []int64{175933, 656950, 983154}, ids[:3], "the phrase comes first")
	assert.Equal(t, int64(882254), ids[3], "the words anywhere come after")

	found, err = s.SearchVozTitles(t.Context(), []string{"tam", "dao"}, 2)
	require.NoError(t, err)
	assert.Len(t, found, 2, "the limit holds")

	found, err = s.SearchVozTitles(t.Context(), []string{"homestay", "tam", "dao"}, 10)
	require.NoError(t, err)
	assert.Len(t, found, 2, "every word must be there when the phrase is not")

	found, err = s.SearchVozTitles(t.Context(), []string{`tam"`, "OR", "NEAR(dao)"}, 10)
	require.NoError(t, err, "a word is never read as FTS5 syntax")
	assert.Empty(t, found)

	require.NoError(t, s.SetVozSitemap(t.Context(), db.SetVozSitemapParams{Parts: 17, MaxThreadID: 983154, ReadAt: 5}))

	m, ok, err := s.VozSitemap(t.Context())
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, db.VozSitemap{ID: 1, Parts: 17, MaxThreadID: 983154, ReadAt: 5}, m)

	require.NoError(t, s.ClearVozTitles(t.Context()))

	found, err = s.SearchVozTitles(t.Context(), []string{"laptop"}, 10)
	require.NoError(t, err)
	assert.Empty(t, found)
}
