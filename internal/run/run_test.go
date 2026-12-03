package run

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AnhTuan2111/nichegraph/internal/runtime"
	"github.com/AnhTuan2111/nichegraph/internal/source/voz"
	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// The Run is tested on a real SQLite file (hypomnema's SQLite ADR), with a fake Source and a fake Runtime (issue #5).

// fakeSource is a Voz with a sitemap of parts and the threads it lists; a thread it does not hold answers ErrGone.
type fakeSource struct {
	mu        sync.Mutex
	parts     [][]voz.Title
	titlesErr error
	threadErr error
	threads   map[int64]voz.Thread
	gone      map[int64]bool
	titleFrom []int
	read      []int64
	checked   []int64
	// onTitles, when set, is called as Titles starts, before it reads anything.
	onTitles func()
}

func (f *fakeSource) Titles(_ context.Context, from int, each func(part, parts int, titles []voz.Title) error) error {
	f.mu.Lock()
	f.titleFrom = append(f.titleFrom, from)
	parts, failure, hook := f.parts, f.titlesErr, f.onTitles
	f.mu.Unlock()

	if hook != nil {
		hook()
	}

	if failure != nil {
		return failure
	}

	if len(parts) == 0 {
		return errors.New("the sitemap index lists no part")
	}

	// As voz.Client does, a from past the last part reads the last part.
	for i := min(from, len(parts)-1); i < len(parts); i++ {
		if err := each(i, len(parts), parts[i]); err != nil {
			return err
		}
	}

	return nil
}

func (f *fakeSource) Thread(_ context.Context, id int64) (voz.Thread, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.read = append(f.read, id)

	if f.threadErr != nil {
		return voz.Thread{}, f.threadErr
	}

	t, ok := f.threads[id]
	if !ok || f.gone[id] {
		return voz.Thread{}, fmt.Errorf("reading thread %d: %w", id, voz.ErrGone)
	}

	return t, nil
}

func (f *fakeSource) Gone(_ context.Context, ids []int64) (map[int64]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.checked = append(f.checked, ids...)

	out := map[int64]bool{}

	for _, id := range ids {
		if f.gone[id] {
			out[id] = true
		}
	}

	return out, nil
}

// add puts a thread in the sitemap's last part and in the forum: its first post, then its replies. The first post
// starts with the title, as voz.Client.Thread gives it.
func (f *fakeSource) add(id int64, title string, posts ...voz.Post) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.parts) == 0 {
		f.parts = [][]voz.Title{nil}
	}

	last := len(f.parts) - 1
	f.parts[last] = append(f.parts[last], voz.Title{ThreadID: id, Title: voz.Fold(title)})

	if len(posts) > 0 {
		posts = slices.Clone(posts)
		posts[0].Text = title + "\n\n" + posts[0].Text
		f.threads[id] = voz.Thread{ID: id, Title: title, Pages: 1, Posts: posts}
	}
}

// fakeRuntime answers the plan with a fixed plan and each extract with what extract returns for the batch's posts.
type fakeRuntime struct {
	plan    runtime.PlanResult
	extract func(posts []runtime.PostInput) map[string]any
	batches int
	// answer is the answer's text, answerErr its failure; prompts keeps the answer prompts and order the calls.
	answer    string
	answerErr error
	prompts   []string
	order     []string
	// holdPlan makes the plan wait until its context ends; planEnded is closed then.
	holdPlan  bool
	planEnded chan struct{}
}

func (*fakeRuntime) Name() string { return "claude-code" }

// Answer gives the answer in two pieces once the prompt is ready.
func (f *fakeRuntime) Answer(_ context.Context, prompt func() (string, error), onText func(string)) (string, error) {
	p, err := prompt()
	if err != nil {
		return "", err
	}

	f.prompts = append(f.prompts, p)
	f.order = append(f.order, "answer")

	if f.answerErr != nil {
		return "", f.answerErr
	}

	text := cmp.Or(f.answer, "Phòng sạch [1].")
	half := len(text) / 2

	onText(text[:half])
	onText(text[half:])

	return text, nil
}

func (f *fakeRuntime) Run(ctx context.Context, prompt string, schema []byte) ([]byte, error) {
	if strings.Contains(string(schema), `"queries"`) {
		if f.holdPlan {
			<-ctx.Done()
			close(f.planEnded)

			return nil, ctx.Err()
		}

		return json.Marshal(f.plan)
	}

	f.batches++
	f.order = append(f.order, "extract")

	start := strings.Index(prompt, "Posts, as JSON")
	posts := parsePosts(prompt[start:])

	if f.extract == nil {
		return []byte(`{"entities":[],"relationships":[],"claims":[]}`), nil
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

// first is a thread's first post; reply answers parent.
func first(thread int64, author, text string) voz.Post {
	return voz.Post{
		ID: fmt.Sprintf("voz:%d:1", thread), Author: author, Text: text, CreatedAt: time.Unix(1, 0),
		Link: fmt.Sprintf("https://voz.vn/t/%d/#post-1", thread),
	}
}

func reply(thread int64, n int, author, text string) voz.Post {
	return voz.Post{
		ID: fmt.Sprintf("voz:%d:%d", thread, n), ParentID: fmt.Sprintf("voz:%d:1", thread), Author: author, Text: text,
		CreatedAt: time.Unix(int64(n), 0), Link: fmt.Sprintf("https://voz.vn/t/%d/#post-%d", thread, n),
	}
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
		source: &fakeSource{parts: [][]voz.Title{nil}, threads: map[int64]voz.Thread{}},
		rt:     &fakeRuntime{plan: runtime.PlanResult{Queries: []string{"homestay Tam Đảo"}}},
		now:    time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
	}
	f.runner = &Runner{Store: s, Source: f.source, Runtime: f.rt, Now: func() time.Time { return f.now }}

	return f
}

// later moves the clock past indexMaxAge, so the next Run reads the sitemap again and sees threads added since.
func (f *fixture) later() {
	f.now = f.now.Add(indexMaxAge + time.Hour)
}

// homestayGraph is what the model takes from the Tam Đảo posts: one homestay, one place, a relationship and a claim
// two authors back.
func homestayGraph(posts []runtime.PostInput) map[string]any {
	ids := make([]string, 0, len(posts))
	for _, p := range posts {
		ids = append(ids, p.ID)
	}

	return map[string]any{
		"entities": []map[string]any{
			{"name": "Mây Homestay", "type": "homestay", "description": "A homestay", "post_ids": ids},
			{"name": "Tam Đảo", "type": "place", "description": "A hill town", "post_ids": ids[:1]},
			{"name": "Ghost", "type": "place", "description": "", "post_ids": []string{"voz:9:9"}},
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
	f.source.add(100, "Homestay Tam Đảo nào sạch",
		first(100, "author1", "Mây Homestay ở Tam Đảo sạch"), reply(100, 2, "author2", "Đồng ý, phòng sạch"))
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
	assert.Equal(t, "voz:100:2", posts[1].SourceID)
	assert.Equal(t, "voz:100:1", posts[1].ParentSourceID.String)

	entities, err := f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 2, "the entity naming a post outside the batch is dropped")
	assert.Equal(t, "homestay", entities[0].Type)
	assert.Equal(t, runID, entities[0].RunID)

	relationships, err := f.store.ListRelationships(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Len(t, relationships, 1, "the relationship to an unknown entity is dropped")

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	assert.Equal(t, int64(2), claims[0].Authors, "a claim counts its distinct authors")

	searches, err := f.store.ListSearches(t.Context(), runID)
	require.NoError(t, err)
	require.Len(t, searches, 2)
	assert.Equal(t, db.Search{
		ID: searches[0].ID, RunID: runID, Place: "voz-index", Query: "Homestay nào ở Tam Đảo sạch?", Found: 1, New: 1,
		SearchedAt: f.now.UnixMilli(),
	}, searches[0], "the answer's search, with the question's own words")
	assert.Equal(t, db.Search{
		ID: searches[1].ID, RunID: runID, Place: "voz-index", Query: "homestay Tam Đảo", Found: 0, New: 0,
		SearchedAt: f.now.UnixMilli(),
	}, searches[1], "the thread the answer read is not found again")
	assert.Equal(t, []int64{100}, f.source.read, "the answer's thread is read once")

	var steps []Step

	for len(sub) > 0 {
		steps = append(steps, (<-sub).Step)
	}

	assert.Contains(t, steps, StepIndex)
	assert.Contains(t, steps, StepSearch)
	assert.Contains(t, steps, StepRead)
	assert.Less(t, slices.Index(steps, StepAnswered), slices.Index(steps, StepSearch), "the answer comes first")
	assert.Equal(t, StepDone, steps[len(steps)-1])
}

// A second Run skips the threads the Topic has and merges an Entity of the same name instead of adding another.
func TestSecondRunSkipsKnownThreadsAndMergesEntities(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "Homestay Tam Đảo", first(100, "author1", "Mây Homestay ở Tam Đảo"))
	f.rt.extract = homestayGraph

	firstRun, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)

	f.source.add(200, "Review homestay Tam Đảo", first(200, "author3", "Mây Homestay phòng sạch"))
	f.later()

	f.rt.batches = 0

	second, err := f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
	assert.Equal(t, 1, f.rt.batches)
	assert.Equal(t, []int64{100, 200}, f.source.read, "thread 100 is not read again")

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, posts, 2)
	assert.Equal(t, second, posts[1].RunID)

	entities, err := f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 2)
	assert.Equal(t, firstRun, entities[0].RunID, "a merged entity keeps the run that added it")

	// A type the model writes in another form is normalised, and one not in internal/nodetype becomes "other".
	f.source.add(300, "Đi Sapa", first(300, "author4", "Sapa"))
	f.rt.plan = runtime.PlanResult{Queries: []string{"Sapa"}}
	f.later()
	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		return map[string]any{
			"entities": []map[string]any{
				{"name": "Sapa", "type": "Place", "description": "", "post_ids": []string{posts[0].ID}},
				{"name": "Bến xe Mỹ Đình", "type": "bus station", "description": "", "post_ids": []string{posts[0].ID}},
			},
			"relationships": []any{}, "claims": []any{},
		}
	}

	_, err = f.runner.Run(t.Context(), f.topicID, "q3")
	require.NoError(t, err)

	entities, err = f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 4)
	assert.Equal(t, "place", entities[2].Type)
	assert.Equal(t, "other", entities[3].Type)

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	assert.Equal(t, int64(2), claims[0].Authors)
}

// The title index is built from every part on the first Run, left alone for a day, then refreshed from the part read
// last, so a thread in it is never added twice; when Voz does not answer, an old index is searched as it is and a Run
// with no index fails.
func TestIndexIsBuiltOnceThenRefreshedFromItsLastPart(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.rt.plan = runtime.PlanResult{Queries: []string{"xe đạp điện"}} // no title holds it: this test is about the index
	f.source.parts = [][]voz.Title{
		{{ThreadID: 1, Title: "xin review homestay tam dao"}},
		{{ThreadID: 2, Title: "laptop lap trinh"}},
		{{ThreadID: 3, Title: "homestay tam dao gia re"}},
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)

	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
	assert.Equal(t, []int{0}, f.source.titleFrom, "a day has not passed")

	f.source.parts[2] = append(f.source.parts[2], voz.Title{ThreadID: 4, Title: "homestay tam dao view dep"})
	f.source.parts = append(f.source.parts, []voz.Title{{ThreadID: 5, Title: "homestay tam dao cho 9 nguoi"}})
	f.later()

	_, err = f.runner.Run(t.Context(), f.topicID, "q3")
	require.NoError(t, err)
	assert.Equal(t, []int{0, 2}, f.source.titleFrom, "the part read last, then the new one")

	found, err := f.store.SearchVozTitles(t.Context(), []string{"homestay", "tam", "dao"}, 10, nil)
	require.NoError(t, err)

	ids := make([]int64, 0, len(found))
	for _, t := range found {
		ids = append(ids, t.ThreadID)
	}

	assert.ElementsMatch(t, []int64{1, 3, 4, 5}, ids, "each thread once")

	record, built, err := f.store.VozSitemap(t.Context())
	require.NoError(t, err)
	assert.True(t, built)
	assert.Equal(t, int64(4), record.Parts)
	assert.Equal(t, int64(5), record.MaxThreadID)

	// The sitemap now has fewer parts than were read: its last part is read and brings the newest thread
	// (CodeRabbit on #50).
	f.source.parts = [][]voz.Title{
		f.source.parts[0], f.source.parts[1], {{ThreadID: 6, Title: "homestay tam dao moi mo"}},
	}
	f.later()

	_, err = f.runner.Run(t.Context(), f.topicID, "q4")
	require.NoError(t, err)
	assert.Equal(t, []int{0, 2, 3}, f.source.titleFrom)

	found, err = f.store.SearchVozTitles(t.Context(), []string{"moi", "mo"}, 10, nil)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, int64(6), found[0].ThreadID)

	record, _, err = f.store.VozSitemap(t.Context())
	require.NoError(t, err)
	assert.Equal(t, int64(3), record.Parts)
	assert.Equal(t, int64(6), record.MaxThreadID)

	f.source.titlesErr = errors.New("voz did not answer")
	f.later()

	_, err = f.runner.Run(t.Context(), f.topicID, "q5")
	require.NoError(t, err, "the old index is searched")

	fresh := newFixture(t)
	fresh.source.titlesErr = errors.New("voz did not answer")

	runID, err := fresh.runner.Run(t.Context(), fresh.topicID, "q")
	require.ErrorIs(t, err, ErrSourceBusy)

	run, err := fresh.store.GetRun(t.Context(), runID)
	require.NoError(t, err)
	assert.Equal(t, "failed", run.Status)
	assert.Contains(t, run.Error.String, "busy")
}

// Two Topics that run at once build the shared title index once: the second waits for the first to finish, then
// finds the index fresh (CodeRabbit on #50).
func TestTwoTopicsBuildTheIndexOnce(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.parts = [][]voz.Title{
		{{ThreadID: 1, Title: "homestay tam dao"}}, {{ThreadID: 2, Title: "homestay tam dao re"}},
	}

	var once sync.Once

	entered, release := make(chan struct{}), make(chan struct{})
	f.source.onTitles = func() {
		once.Do(func() {
			close(entered)
			<-release
		})
	}

	other, err := f.store.CreateTopic(t.Context(), db.CreateTopicParams{Title: "Homestay Sapa", CreatedAt: 2})
	require.NoError(t, err)

	hub := NewHub()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	events := hub.Subscribe(ctx, other.ID)
	second := &Runner{
		Store: f.store, Source: f.source, Events: hub, Now: f.runner.Now,
		Runtime: &fakeRuntime{plan: runtime.PlanResult{Queries: []string{"homestay"}}},
	}

	firstDone, secondDone := make(chan error, 1), make(chan error, 1)

	go func() {
		_, err := f.runner.Run(t.Context(), f.topicID, "q1")
		firstDone <- err
	}()

	<-entered // the first Run builds the index and is reading the sitemap

	go func() {
		_, err := second.Run(t.Context(), other.ID, "q2")
		secondDone <- err
	}()

	for planned := false; !planned; {
		select {
		case e := <-events:
			planned = e.Step == StepPlan // the second Run's index step has started
		case <-time.After(10 * time.Second):
			t.Fatal("the second Run did not start")
		}
	}

	close(release)
	require.NoError(t, <-firstDone)
	require.NoError(t, <-secondDone)

	f.source.mu.Lock()
	defer f.source.mu.Unlock()

	assert.Equal(t, []int{0}, f.source.titleFrom, "the sitemap is read once")
}

// Threads that answer 404 when read leave the title index, so the next Run reaches the threads ranked after them
// instead of reading the gone ones again (CodeRabbit on #50).
func TestGoneThreadsLeaveTheIndex(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.rt.plan = runtime.PlanResult{Queries: []string{"laptop lập trình"}}

	for id := int64(1); id <= 3; id++ {
		f.source.add(id, "laptop lập trình", first(id, "a", "x"))
	}

	for id := int64(101); id <= 100+perKeyword; id++ {
		f.source.add(id, "laptop lập trình") // listed, newer, and gone from the forum
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err, "gone threads are not Voz failing")
	assert.Len(t, f.source.read, perKeyword)
	assert.NotContains(t, f.source.read, int64(3))

	f.source.read = nil

	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
	assert.ElementsMatch(t, []int64{1, 2, 3}, f.source.read)

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Len(t, posts, 3)
}

// A keyword whose best threads the Topic read in an earlier Run brings the threads ranked after them
// (CodeRabbit on #50).
func TestSearchBringsThreadsPastTheOnesRead(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.rt.plan = runtime.PlanResult{Queries: []string{"laptop lập trình"}}

	for id := int64(1); id <= perKeyword+5; id++ {
		f.source.add(id, "laptop lập trình", first(id, "a", "x"))
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)
	require.Len(t, f.source.read, perKeyword, "the newest perKeyword threads")
	assert.NotContains(t, f.source.read, int64(5))

	f.source.read = nil

	runID, err := f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
	assert.ElementsMatch(t, []int64{1, 2, 3, 4, 5}, f.source.read)

	searches, err := f.store.ListSearches(t.Context(), runID)
	require.NoError(t, err)
	require.Len(t, searches, 2)
	assert.Equal(t, int64(5), searches[1].Found, "the threads the Topic did not have")
}

// Each keyword brings at most perKeyword threads, and a Run reads at most maxThreads of them; a thread Voz no longer
// has is skipped.
func TestSearchCapsTheThreadsRead(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.rt.plan = runtime.PlanResult{Queries: []string{"laptop lập trình", "laptop sinh viên"}}

	for i := range 30 {
		f.source.add(int64(i+1), fmt.Sprintf("laptop lập trình %d", i), first(int64(i+1), "a", "x"))
		f.source.add(int64(i+101), fmt.Sprintf("laptop sinh viên %d", i), first(int64(i+101), "b", "y"))
	}

	f.source.add(500, "laptop lập trình mới") // listed, but gone from the forum

	runID, err := f.runner.Run(t.Context(), f.topicID, "q")
	require.NoError(t, err)

	searches, err := f.store.ListSearches(t.Context(), runID)
	require.NoError(t, err)
	require.Len(t, searches, 3)
	assert.Equal(t, "q", searches[0].Query, "the answer's search")
	assert.Equal(t, int64(perKeyword), searches[1].Found)
	assert.Equal(t, int64(perKeyword), searches[2].Found)

	assert.Len(t, f.source.read, maxThreads)
	assert.Contains(t, f.source.read, int64(500), "the newest title ranks first among equals")

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Len(t, posts, maxThreads-1, "the gone thread is left out")
}

// A Run fails when not one thread found could be read because Voz did not answer, and succeeds with nothing when the
// threads found are all gone.
func TestRunFailsWhenNoThreadCanBeRead(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "homestay Tam Đảo", first(100, "author1", "x"))
	f.source.add(200, "homestay Tam Đảo đẹp") // listed, but gone from the forum

	f.source.threadErr = fmt.Errorf("reading thread: %w", voz.ErrUnavailable)

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.ErrorIs(t, err, ErrSourceBusy)
	require.ErrorIs(t, err, voz.ErrUnavailable)

	f.source.threadErr = nil
	f.source.gone = map[int64]bool{100: true}

	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err, "gone threads are not Voz failing")

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Empty(t, posts)
}

// A Run whose extract fails keeps nothing of that batch, so a later Run finds its threads again.
func TestFailedExtractLeavesPostsUnstored(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "homestay Tam Đảo", first(100, "author1", "x"))
	f.rt.extract = func([]runtime.PostInput) map[string]any { return map[string]any{"oops": true} }

	_, err := f.runner.Run(t.Context(), f.topicID, "q")
	require.ErrorIs(t, err, runtime.ErrInvalidAnswer)

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Empty(t, posts)
}

// Threads read again after 48 hours are deleted when Voz answers 404 for them, with what rests on them alone.
func TestCheckDeletesGoneThreads(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "homestay Tam Đảo", first(100, "author1", "Mây Homestay ở Tam Đảo"))
	f.source.add(200, "homestay Tam Đảo đẹp", first(200, "author3", "Mây Homestay"))
	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		return map[string]any{
			"entities": []map[string]any{
				{"name": "Mây Homestay", "type": "homestay", "description": "", "post_ids": []string{"voz:100:1", "voz:200:1"}},
				{"name": "Tam Đảo", "type": "place", "description": "", "post_ids": []string{"voz:100:1"}},
			},
			"relationships": []any{},
			"claims": []map[string]any{
				{"entity": "Tam Đảo", "text": "lạnh", "post_ids": []string{"voz:100:1"}},
			},
		}
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)
	assert.Empty(t, f.source.checked, "a topic with no posts has nothing to check")

	f.source.gone = map[int64]bool{100: true}

	f.now = f.now.Add(47 * time.Hour)
	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
	assert.Empty(t, f.source.checked, "checked less than 48 hours ago")

	f.now = f.now.Add(2 * time.Hour)
	f.source.read = nil
	_, err = f.runner.Run(t.Context(), f.topicID, "q3")
	require.NoError(t, err)
	assert.Equal(t, []int64{100, 200}, f.source.checked)
	assert.Empty(t, f.source.read, "the gone thread left the title index, so the search does not find it again")

	posts, err := f.store.ListPosts(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, posts, 1)
	assert.Equal(t, "voz:200:1", posts[0].SourceID)

	found, err := f.store.SearchVozTitles(t.Context(), []string{"homestay", "tam", "dao"}, 10, nil)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, int64(200), found[0].ThreadID)

	entities, err := f.store.ListEntities(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, entities, 1, "Tam Đảo rested on the deleted thread alone")
	assert.Equal(t, "Mây Homestay", entities[0].Name)

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	assert.Empty(t, claims)
}

// Deleting a Run undoes it: what it added goes, what an earlier Run added stays.
func TestDeletingARunUndoesIt(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "homestay Tam Đảo", first(100, "author1", "Mây Homestay ở Tam Đảo"))
	f.rt.extract = homestayGraph

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)

	f.source.add(200, "homestay Tam Đảo sạch", first(200, "author3", "Mây Homestay phòng sạch"))
	f.later()

	second, err := f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)

	claims, err := f.store.ListClaims(t.Context(), f.topicID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	assert.Equal(t, int64(2), claims[0].Authors)

	runs, err := f.store.ListRuns(t.Context(), f.topicID)
	require.NoError(t, err)

	n, err := f.store.DeleteRun(t.Context(), runs[1].ID)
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

	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)
}

// longThread is a thread whose three replies fill a batch and a half each.
func longThread(f *fixture) {
	posts := []voz.Post{first(100, "author1", "Tam Đảo")}
	for i := range 3 {
		posts = append(posts, reply(100, i+2, "author2", strings.Repeat("y", batchChars/2)))
	}

	f.source.add(100, "homestay Tam Đảo", posts...)
}

// A long thread's first post heads each part but is stored and counted once.
func TestLongThreadPostCountedOnce(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	longThread(f)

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

	short := thread{post: first(1, "a", "short")}
	long := thread{post: first(2, "a", strings.Repeat("x", 100))}

	for i := range 3 {
		long.comments = append(long.comments, reply(2, i+2, "a", strings.Repeat("y", batchChars/2)))
	}

	got := batches([]thread{short, long})
	require.Len(t, got, 4)
	assert.Equal(t, "voz:1:1", got[0].posts[0].ID)
	assert.False(t, got[0].continues)

	for _, b := range got[1:] {
		assert.Equal(t, "voz:2:1", b.posts[0].ID, "each part of a long thread starts with its first post")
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
	longThread(f)

	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		if posts[len(posts)-1].ID == "voz:100:4" {
			return map[string]any{"oops": true} // the last part's answer is invalid
		}

		return map[string]any{"entities": []map[string]any{
			{"name": "Tam Đảo", "type": "place", "description": "", "post_ids": []string{"voz:100:1"}},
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
	f.source.add(100, "homestay Tam Đảo", first(100, "author1", "Tam Đảo"))
	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		return map[string]any{"entities": []map[string]any{
			{"name": "Tam Đảo", "type": "place", "description": "", "post_ids": []string{"voz:100:1"}},
		}, "relationships": []any{}, "claims": []any{}}
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "q1")
	require.NoError(t, err)

	f.source.add(200, "homestay Tam Đảo lạnh", first(200, "author2", "Tam Đảo lạnh"))
	f.later()
	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		return map[string]any{"entities": []any{}, "relationships": []any{}, "claims": []map[string]any{
			{"entity": "Tam Đảo", "text": "lạnh", "post_ids": []string{"voz:200:1"}},
		}}
	}

	_, err = f.runner.Run(t.Context(), f.topicID, "q2")
	require.NoError(t, err)

	f.source.gone = map[int64]bool{100: true}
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
