package run

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AnhTuan2111/nichegraph/internal/runtime"
	"github.com/AnhTuan2111/nichegraph/internal/source/arcticshift"
	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// The Run is tested on a real SQLite file (hypomnema's SQLite ADR), with a fake Source and a fake Runtime (issue #5).

// fakeSource answers searches from a table and comment trees from another; a key missing from searches fails.
type fakeSource struct {
	mu       sync.Mutex
	searches map[string][]arcticshift.Post // "subreddit|query"
	trees    map[string][]arcticshift.Post
	gone     map[string]bool
	asked    []string
	checked  []string
}

func (f *fakeSource) SearchPosts(_ context.Context, subreddit, query string) ([]arcticshift.Post, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	key := subreddit + "|" + query
	f.asked = append(f.asked, key)

	posts, ok := f.searches[key]
	if !ok {
		return nil, fmt.Errorf("searching %s: %w", key, arcticshift.ErrUnavailable)
	}

	return posts, nil
}

func (f *fakeSource) Comments(_ context.Context, postID string) ([]arcticshift.Post, error) {
	return f.trees[postID], nil
}

func (f *fakeSource) Gone(_ context.Context, ids []string) (map[string]bool, error) {
	f.checked = append(f.checked, ids...)

	out := map[string]bool{}
	for _, id := range ids {
		if f.gone[id] {
			out[id] = true
		}
	}

	return out, nil
}

// fakeRuntime answers the plan with a fixed plan and each extract with what extract returns for the batch's posts.
type fakeRuntime struct {
	plan    runtime.PlanResult
	extract func(posts []runtime.PostInput) map[string]any
	batches int
}

func (*fakeRuntime) Name() string { return "claude-code" }

func (f *fakeRuntime) Run(_ context.Context, prompt string, schema []byte) ([]byte, error) {
	if strings.Contains(string(schema), `"subreddits"`) {
		return json.Marshal(f.plan)
	}

	f.batches++

	start := strings.Index(prompt, "Posts, as JSON")
	posts := parsePosts(prompt[start:])

	if f.extract == nil {
		return []byte(`{"types":[],"entities":[],"relationships":[],"claims":[]}`), nil
	}

	return json.Marshal(f.extract(posts))
}

// parsePosts reads the posts JSON array that follows the "Posts" heading of the extract prompt.
func parsePosts(s string) []runtime.PostInput {
	open := strings.Index(s, "[")
	closing := strings.LastIndex(s, "]")

	var posts []runtime.PostInput
	_ = json.Unmarshal([]byte(s[open:closing+1]), &posts)

	return posts
}

func post(id, author, text string) arcticshift.Post {
	return arcticshift.Post{ID: id, Author: author, Text: text, Link: "https://www.reddit.com/" + id,
		CreatedAt: time.Unix(1, 0)}
}

func comment(id, parent, author, text string) arcticshift.Post {
	p := post(id, author, text)
	p.ParentID = parent

	return p
}

type fixture struct {
	store   *store.Store
	topicID int64
	source  *fakeSource
	rt      *fakeRuntime
	runner  *Runner
	now     time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "nichegraph.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	topic, err := s.CreateTopic(t.Context(), db.CreateTopicParams{Title: "Homestay Tam Đảo", CreatedAt: 1})
	require.NoError(t, err)

	f := &fixture{
		store: s, topicID: topic.ID,
		source: &fakeSource{searches: map[string][]arcticshift.Post{}, trees: map[string][]arcticshift.Post{}},
		rt:     &fakeRuntime{plan: runtime.PlanResult{Subreddits: []string{"VietNam"}, Queries: []string{"Tam Dao"}}},
		now:    time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
	}
	f.runner = &Runner{Store: s, Source: f.source, Runtime: f.rt, Now: func() time.Time { return f.now }}

	return f
}

// homestayGraph is what the model takes from the Tam Đảo posts: one homestay, one place, a relationship and a claim
// two authors back.
func homestayGraph(posts []runtime.PostInput) map[string]any {
	ids := make([]string, 0, len(posts))
	for _, p := range posts {
		ids = append(ids, p.ID)
	}

	return map[string]any{
		"types": []map[string]string{{"name": "homestay", "icon": "house"}, {"name": "place", "icon": "map-pin"}},
		"entities": []map[string]any{
			{"name": "Mây Homestay", "type": "homestay", "description": "A homestay", "post_ids": ids},
			{"name": "Tam Đảo", "type": "place", "description": "A hill town", "post_ids": ids[:1]},
			{"name": "Ghost", "type": "place", "description": "", "post_ids": []string{"t3_not_in_batch"}},
		},
		"relationships": []map[string]any{
			{"source": "Mây Homestay", "target": "Tam Đảo", "description": "lies in", "post_ids": ids[:1]},
			{"source": "Mây Homestay", "target": "Nowhere", "description": "unknown", "post_ids": ids[:1]},
		},
		"claims": []map[string]any{
			{"entity": "mây homestay", "text": "Phòng sạch", "post_ids": ids},
		},
	}
}

func TestRunBuildsTheGraph(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_a", "author1", "Mây Homestay ở Tam Đảo sạch")}
	f.source.trees["t3_a"] = []arcticshift.Post{comment("t1_b", "t3_a", "author2", "Đồng ý, phòng sạch")}
	f.rt.extract = homestayGraph

	events := NewHub()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	sub := events.Subscribe(ctx, f.topicID)
	f.runner.Events = events

	runID, err := f.runner.Run(t.Context(), f.topicID, "Homestay nào ở Tam Đảo sạch?")
	require.NoError(t, err)

	run, err := f.store.GetRun(t.Context(), runID)
	require.NoError(t, err)
	assert.Equal(t, "succeeded", run.Status)

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, posts, 2)
	assert.Equal(t, "t1_b", posts[1].RedditID)
	assert.Equal(t, "t3_a", posts[1].ParentRedditID.String)

	entities, err := f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 2, "the entity naming a post outside the batch is dropped")
	assert.Equal(t, "house", entities[0].Icon)
	assert.Equal(t, runID, entities[0].RunID)

	relationships, err := f.store.ListRelationships(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Len(t, relationships, 1, "the relationship to an unknown entity is dropped")

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	assert.Equal(t, int64(2), claims[0].Authors, "a claim counts its distinct authors")

	var steps []Step

	for len(sub) > 0 {
		steps = append(steps, (<-sub).Step)
	}

	assert.Contains(t, steps, StepSearch)
	assert.Equal(t, StepDone, steps[len(steps)-1])
}

// A second Run skips the Posts the Topic has and merges an Entity of the same name instead of adding another.
func TestSecondRunSkipsKnownPostsAndMergesEntities(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_a", "author1", "Mây Homestay ở Tam Đảo")}
	f.rt.extract = homestayGraph

	first, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)

	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{
		post("t3_a", "author1", "Mây Homestay ở Tam Đảo"), post("t3_c", "author3", "Mây Homestay phòng sạch"),
	}
	f.rt.batches = 0

	second, err := f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
	assert.Equal(t, 1, f.rt.batches)

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, posts, 2)
	assert.Equal(t, second, posts[1].RunID)

	entities, err := f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 2)
	assert.Equal(t, first, entities[0].RunID, "a merged entity keeps the run that added it")

	// A later batch that uses a known type without listing it still gives the type's icon.
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_d", "author4", "Sapa")}
	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		return map[string]any{
			"types": []any{},
			"entities": []map[string]any{
				{"name": "Sapa", "type": "place", "description": "", "post_ids": []string{posts[0].ID}},
			},
			"relationships": []any{}, "claims": []any{},
		}
	}

	_, err = f.runner.Run(t.Context(), f.topicID, "q3")
	require.NoError(t, err)

	entities, err = f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 3)
	assert.Equal(t, "map-pin", entities[2].Icon)

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	assert.Equal(t, int64(2), claims[0].Authors)
}

// Searching stops after maxDrySearches in a row that found nothing new, and never goes past maxSearches.
func TestSearchStopsWhenNothingNewComes(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	queries := make([]string, 10)
	for i := range queries {
		queries[i] = fmt.Sprintf("q%d", i)
	}

	f.rt.plan = runtime.PlanResult{Subreddits: []string{"sa", "sb", "sc"}, Queries: queries}
	f.source.searches["sa|q0"] = []arcticshift.Post{post("t3_a", "author1", "x")}

	for _, q := range queries {
		for _, s := range f.rt.plan.Subreddits {
			if _, ok := f.source.searches[s+"|"+q]; !ok {
				f.source.searches[s+"|"+q] = nil
			}
		}
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q")
	require.NoError(t, err)
	assert.Len(t, f.source.asked, 1+maxDrySearches)

	f2 := newFixture(t)
	f2.rt.plan = f.rt.plan

	n := 0
	for _, q := range queries {
		for _, s := range f.rt.plan.Subreddits {
			n++
			f2.source.searches[s+"|"+q] = []arcticshift.Post{post(fmt.Sprintf("t3_%d", n), "author1", "x")}
		}
	}

	_, err = f2.runner.Run(t.Context(), f2.topicID, "q")
	require.NoError(t, err)
	assert.Len(t, f2.source.asked, maxSearches)
}

// A failed search is recorded and skipped; when every search fails, the Run fails.
func TestFailedSearches(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.rt.plan = runtime.PlanResult{Subreddits: []string{"VietNam", "hanoi"}, Queries: []string{"Tam Dao"}}
	f.source.searches["hanoi|Tam Dao"] = []arcticshift.Post{post("t3_a", "author1", "x")}

	runID, err := f.runner.Run(t.Context(), f.topicID, "q")
	require.NoError(t, err)

	searches, err := f.store.ListSearches(t.Context(), runID)
	require.NoError(t, err)
	require.Len(t, searches, 2)
	assert.Contains(t, searches[0].Error.String, "busy")
	assert.False(t, searches[1].Error.Valid)

	busy := newFixture(t)

	runID, err = busy.runner.Run(t.Context(), busy.topicID, "q")
	require.ErrorIs(t, err, ErrSourceBusy)

	run, err := busy.store.GetRun(t.Context(), runID)
	require.NoError(t, err)
	assert.Equal(t, "failed", run.Status)
	assert.Contains(t, run.Error.String, "arctic shift is busy")
}

// A Run whose extract fails keeps nothing of that batch, so a later Run finds its Posts again.
func TestFailedExtractLeavesPostsUnstored(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_a", "author1", "x")}
	f.rt.extract = func([]runtime.PostInput) map[string]any { return map[string]any{"oops": true} }

	_, err := f.runner.Run(t.Context(), f.topicID, "q")
	require.ErrorIs(t, err, runtime.ErrInvalidAnswer)

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Empty(t, posts)
}

// Posts read again after 48 hours are deleted when Reddit no longer shows them, with what rests on them alone.
func TestCheckDeletesPostsGoneFromReddit(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{
		post("t3_a", "author1", "Mây Homestay ở Tam Đảo"), post("t3_c", "author3", "Mây Homestay"),
	}
	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		return map[string]any{
			"types": []any{},
			"entities": []map[string]any{
				{"name": "Mây Homestay", "type": "homestay", "description": "", "post_ids": []string{"t3_a", "t3_c"}},
				{"name": "Tam Đảo", "type": "place", "description": "", "post_ids": []string{"t3_a"}},
			},
			"relationships": []any{},
			"claims": []map[string]any{
				{"entity": "Tam Đảo", "text": "lạnh", "post_ids": []string{"t3_a"}},
			},
		}
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)
	assert.Empty(t, f.source.checked, "a topic with no posts has nothing to check")

	f.source.gone = map[string]bool{"t3_a": true}
	f.source.searches["VietNam|Tam Dao"] = nil

	f.now = f.now.Add(47 * time.Hour)
	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
	assert.Empty(t, f.source.checked, "checked less than 48 hours ago")

	f.now = f.now.Add(2 * time.Hour)
	_, err = f.runner.Run(t.Context(), f.topicID, "q3")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"t3_a", "t3_c"}, f.source.checked)

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, posts, 1)

	entities, err := f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 1, "Tam Đảo rested on the deleted post alone")
	assert.Equal(t, "Mây Homestay", entities[0].Name)

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Empty(t, claims)
}

// Deleting a Run undoes it: what it added goes, what an earlier Run added stays.
func TestDeletingARunUndoesIt(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_a", "author1", "Mây Homestay ở Tam Đảo")}
	f.rt.extract = homestayGraph

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)

	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_c", "author3", "Mây Homestay phòng sạch")}

	second, err := f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	assert.Equal(t, int64(2), claims[0].Authors)

	first, err := f.store.ListRuns(t.Context(), f.topicID)
	require.NoError(t, err)

	n, err := f.store.DeleteRun(t.Context(), first[1].ID)
	require.NoError(t, err)
	assert.Equal(t, int64(0), n, "only the latest run can be undone")

	n, err = f.store.DeleteRun(t.Context(), second)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Len(t, posts, 1)

	claims, err = f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	assert.Equal(t, int64(1), claims[0].Authors, "the second run's post no longer backs the claim")
}

// A Topic has one Run going at a time; a Run cut off by the program closing is marked failed so the Topic runs again.
func TestOneRunAtATime(t *testing.T) {
	t.Parallel()

	f := newFixture(t)

	going, err := f.store.StartRun(t.Context(), db.StartRunParams{
		TopicID: f.topicID, Question: "q0", Runtime: "claude-code", StartedAt: 1,
	})
	require.NoError(t, err)

	_, err = f.runner.Run(t.Context(), f.topicID, "q1")
	require.ErrorIs(t, err, ErrRunGoing)

	n, err := f.store.FailInterruptedRuns(t.Context(), store.NullInt64(2))
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	run, err := f.store.GetRun(t.Context(), going.ID)
	require.NoError(t, err)
	assert.Equal(t, "interrupted", run.Error.String)

	f.source.searches["VietNam|Tam Dao"] = nil
	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
}

// A long thread's post heads each part but is stored and counted once.
func TestLongThreadPostCountedOnce(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_a", "author1", "Tam Đảo")}

	for i := range 3 {
		f.source.trees["t3_a"] = append(f.source.trees["t3_a"],
			comment(fmt.Sprintf("t1_%d", i), "t3_a", "author2", strings.Repeat("y", batchChars/2)))
	}

	events := NewHub()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	sub := events.Subscribe(ctx, f.topicID)
	f.runner.Events = events

	_, err := f.runner.Run(t.Context(), f.topicID, "q")
	require.NoError(t, err)

	var last Event
	for len(sub) > 0 {
		last = <-sub
	}

	assert.Equal(t, StepDone, last.Step)
	assert.Equal(t, 4, last.Posts)
}

func TestBatchesKeepThreadsTogether(t *testing.T) {
	t.Parallel()

	short := thread{post: post("t3_a", "a", "short")}
	long := thread{post: post("t3_b", "a", strings.Repeat("x", 100))}

	for i := range 3 {
		long.comments = append(long.comments,
			comment(fmt.Sprintf("t1_%d", i), "t3_b", "a", strings.Repeat("y", batchChars/2)))
	}

	got := batches([]thread{short, long})
	require.Len(t, got, 4)
	assert.Equal(t, "t3_a", got[0].posts[0].ID)
	assert.False(t, got[0].continues)

	for _, b := range got[1:] {
		assert.Equal(t, "t3_b", b.posts[0].ID, "each part of a long thread starts with its post")
	}

	assert.True(t, got[1].continues)
	assert.True(t, got[2].continues)
	assert.False(t, got[3].continues, "the thread's last part")
}

// A long thread is stored only when all its parts were extracted: a part that fails leaves none of it stored, so the
// next Run finds the thread again (CodeRabbit on #13).
func TestLongThreadIsStoredWhole(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_a", "author1", "Tam Đảo")}

	for i := range 3 {
		f.source.trees["t3_a"] = append(f.source.trees["t3_a"],
			comment(fmt.Sprintf("t1_%d", i), "t3_a", "author2", strings.Repeat("y", batchChars/2)))
	}

	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		if posts[len(posts)-1].ID == "t1_2" {
			return map[string]any{"oops": true} // the last part's answer is invalid
		}

		return map[string]any{"types": []any{}, "entities": []map[string]any{
			{"name": "Tam Đảo", "type": "place", "description": "", "post_ids": []string{"t3_a"}},
		}, "relationships": []any{}, "claims": []any{}}
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q")
	require.ErrorIs(t, err, runtime.ErrInvalidAnswer)

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Empty(t, posts)

	entities, err := f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Empty(t, entities)
}

// An Entity a later Post's Claim is about outlives its first Post: the Claim's Post backs the Entity too.
func TestEntityKeptByALaterClaim(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_a", "author1", "Tam Đảo")}
	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		return map[string]any{"types": []any{}, "entities": []map[string]any{
			{"name": "Tam Đảo", "type": "place", "description": "", "post_ids": []string{"t3_a"}},
		}, "relationships": []any{}, "claims": []any{}}
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)

	f.source.searches["VietNam|Tam Dao"] = []arcticshift.Post{post("t3_b", "author2", "Tam Đảo lạnh")}
	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		return map[string]any{"types": []any{}, "entities": []any{}, "relationships": []any{}, "claims": []map[string]any{
			{"entity": "Tam Đảo", "text": "lạnh", "post_ids": []string{"t3_b"}},
		}}
	}

	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)

	f.source.gone = map[string]bool{"t3_a": true}
	f.source.searches["VietNam|Tam Dao"] = nil
	f.now = f.now.Add(49 * time.Hour)

	_, err = f.runner.Run(t.Context(), f.topicID, "q3")
	require.NoError(t, err)

	entities, err := f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 1)

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	assert.Equal(t, "lạnh", claims[0].Text)
}

func TestIsAd(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{
		"Phòng đẹp, ib mình nhé":      true,
		"Liên hệ 0912 345 678":        true,
		"call +84.912.345.678":        true,
		"Zalo: anh Tuấn":              true,
		"Mình ở đây 3 đêm, rất sạch":  false,
		"the admin dms are slow":      false,
		"năm 2026 giá 500000 một đêm": false,
		"Ibis hotel near the lake":    false,
	} {
		assert.Equal(t, want, isAd(text), text)
	}
}

func TestHubDropsForSlowReaders(t *testing.T) {
	t.Parallel()

	h := NewHub()
	ctx, cancel := context.WithCancel(t.Context())

	c := h.Subscribe(ctx, 1)

	for range subscriberBuffer + 10 {
		h.Publish(Event{TopicID: 1})
	}

	h.Publish(Event{TopicID: 2})
	assert.Len(t, c, subscriberBuffer)

	cancel()

	// Drain until the hub closes the channel when the subscription's context ends.
	for range c {
	}

	_, open := <-c
	assert.False(t, open)
}
