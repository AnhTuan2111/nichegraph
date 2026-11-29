package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AnhTuan2111/nichegraph/internal/keyring"
	"github.com/AnhTuan2111/nichegraph/internal/run"
	"github.com/AnhTuan2111/nichegraph/internal/runtime"
	"github.com/AnhTuan2111/nichegraph/internal/source/arcticshift"
	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// The service is tested on a real SQLite file with a fake Source and a fake Runtime, as internal/run is (issue #14).

type fakeSource struct{}

func (fakeSource) SearchPosts(context.Context, string, string) ([]arcticshift.Post, error) {
	return []arcticshift.Post{{
		ID: "t3_a", Author: "author1", Text: "Mây Homestay ở Tam Đảo sạch", Link: "https://www.reddit.com/a",
		CreatedAt: time.Unix(10, 0),
	}}, nil
}

func (fakeSource) Comments(context.Context, string) ([]arcticshift.Post, error) {
	return []arcticshift.Post{{
		ID: "t1_b", ParentID: "t3_a", Author: "author2", Text: "Đồng ý, sạch", Link: "https://www.reddit.com/b",
		CreatedAt: time.Unix(20, 0),
	}}, nil
}

func (fakeSource) Gone(context.Context, []string) (map[string]bool, error) {
	return map[string]bool{}, nil
}

// fakeRuntime plans one search and extracts a small graph; release, when set, holds the plan until it is closed.
type fakeRuntime struct {
	release chan struct{}
}

func (fakeRuntime) Name() string { return "claude-code" }

func (f fakeRuntime) Run(ctx context.Context, _ string, schema []byte) ([]byte, error) {
	if strings.Contains(string(schema), `"subreddits"`) {
		if f.release != nil {
			select {
			case <-f.release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}

		return []byte(`{"subreddits":["VietNam"],"queries":["Tam Dao"]}`), nil
	}

	return json.Marshal(map[string]any{
		"entities": []map[string]any{
			{"name": "Mây Homestay", "type": "homestay", "description": "A homestay", "post_ids": []string{"t3_a"}},
			{"name": "Tam Đảo", "type": "place", "description": "A hill town", "post_ids": []string{"t3_a"}},
		},
		"relationships": []map[string]any{
			{"source": "Mây Homestay", "target": "Tam Đảo", "description": "lies in", "post_ids": []string{"t3_a"}},
		},
		"claims": []map[string]any{
			{"entity": "Mây Homestay", "text": "sạch", "post_ids": []string{"t3_a", "t1_b"}},
		},
	})
}

type fixture struct {
	store   *store.Store
	runs    *Runs
	service *Service

	mu     sync.Mutex
	events []run.Event
}

func newFixture(t *testing.T, rt runtime.Runtime) *fixture {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "nichegraph.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	f := &fixture{store: st}

	runs := NewRuns(t.Context(), st, fakeSource{}, func(name string, data any) {
		assert.Equal(t, RunEvent, name)

		f.mu.Lock()
		defer f.mu.Unlock()

		e, ok := data.(run.Event)
		assert.True(t, ok)

		f.events = append(f.events, e)
	}, keyring.Memory{})
	runs.newRuntime = func(string) (runtime.Runtime, error) { return rt, nil }

	f.runs, f.service = runs, NewService(st, runs)

	return f
}

func (f *fixture) lastEvent() run.Event {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.events[len(f.events)-1]
}

func TestStartTopicRunsAndShowsTheGraph(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})
	ctx := t.Context()

	topic, err := f.service.StartTopic(ctx, "  Homestay nào ở Tam Đảo sạch?  ")
	require.NoError(t, err)
	assert.Equal(t, "Homestay nào ở Tam Đảo sạch?", topic.Title)

	f.runs.Wait()
	assert.Equal(t, run.StepDone, f.lastEvent().Step)

	topics, err := f.service.ListTopics(ctx)
	require.NoError(t, err)
	require.Len(t, topics, 1)

	detail, err := f.service.GetTopic(ctx, topic.ID)
	require.NoError(t, err)
	require.Len(t, detail.Runs, 1)
	assert.Equal(t, "succeeded", detail.Runs[0].Status)
	assert.False(t, detail.Going)

	assert.Equal(t, int64(2), detail.Posts)
	assert.Equal(t, int64(2), detail.Authors)

	g, err := f.service.Graph(ctx, topic.ID)
	require.NoError(t, err)
	require.Len(t, g.Nodes, 3, "two entities and the claim")
	require.Len(t, g.Links, 2, "the claim to its entity, and the relationship")
	assert.Equal(t, "house", g.Nodes[0].Icon)
	assert.Equal(t, "red", g.Nodes[0].Color, "the Figma variant Homestay is red")
	assert.Equal(t, "secondary", g.Nodes[0].Shadow)
	assert.Equal(t, int64(2), g.Nodes[0].Posts, "the homestay rests on the post and the claim's comment")
	assert.Equal(t, "claim", g.Nodes[2].Kind)
	assert.Equal(t, int64(2), g.Nodes[2].Authors)
	assert.Equal(t, g.Nodes[0].ID, g.Links[0].Target)

	entity, err := f.service.Entity(ctx, g.Nodes[0].Ref)
	require.NoError(t, err)
	assert.Equal(t, int64(2), entity.Authors)
	assert.Equal(t, int64(2), entity.PostCount)
	assert.Equal(t, int64(20000), entity.Newest)
	require.Len(t, entity.Claims, 1)
	assert.Equal(t, int64(2), entity.Claims[0].Authors)
	assert.False(t, entity.Claims[0].Ad)
	assert.ElementsMatch(t, []string{"t3_a", "t1_b"}, entity.Claims[0].PostIDs)
	require.Len(t, entity.Posts, 2)
	assert.Equal(t, "author1", entity.Posts[0].Author)
	assert.Equal(t, "t3_a", entity.Posts[1].ParentID)

	searches, err := f.service.Searches(ctx, detail.Runs[0].ID)
	require.NoError(t, err)
	require.Len(t, searches, 1)
	assert.Equal(t, int64(1), searches[0].New)
}

func TestLongTitleIsShortened(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})

	topic, err := f.service.StartTopic(t.Context(), strings.Repeat("á", 200))
	require.NoError(t, err)
	f.runs.Wait()

	assert.Len(t, []rune(topic.Title), maxTitle)
	assert.True(t, strings.HasSuffix(topic.Title, "…"))
}

// While a Run is going, the Topic takes no other question and cannot be deleted; afterwards it can.
func TestOneRunAtATimeAndDeleting(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	f := newFixture(t, fakeRuntime{release: release})
	ctx := t.Context()

	topic, err := f.service.StartTopic(ctx, "q1")
	require.NoError(t, err)
	assert.Equal(t, 1, f.runs.Going())

	require.ErrorIs(t, f.service.Ask(ctx, topic.ID, "q2"), ErrRunGoing)
	require.ErrorIs(t, f.service.DeleteTopic(ctx, topic.ID), ErrRunGoing)

	detail, err := f.service.GetTopic(ctx, topic.ID)
	require.NoError(t, err)
	assert.True(t, detail.Going)

	emptied := make(chan struct{})
	f.runs.OnEmpty(func() { close(emptied) })

	close(release)
	<-emptied
	f.runs.Wait()
	assert.Equal(t, 0, f.runs.Going())

	require.NoError(t, f.service.DeleteTopic(ctx, topic.ID))

	topics, err := f.service.ListTopics(ctx)
	require.NoError(t, err)
	assert.Empty(t, topics)

	posts, err := f.store.ListPosts(ctx, topic.ID)
	require.NoError(t, err)
	assert.Empty(t, posts)
}

func TestEmptyQuestionIsRefused(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})

	_, err := f.service.StartTopic(t.Context(), "   ")
	require.Error(t, err)
}

func TestSettings(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})
	ctx := t.Context()

	got, err := f.service.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, Settings{Runtime: "claude-code", Language: "vi"}, got)

	require.NoError(t, f.service.SaveSettings(ctx, Settings{Runtime: "codex", Language: "en"}))

	got, err = f.service.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, Settings{Runtime: "codex", Language: "en"}, got)

	require.Error(t, f.service.SaveSettings(ctx, Settings{Runtime: "gemini-api", Language: "vi"}))
	require.Error(t, f.service.SaveSettings(ctx, Settings{Runtime: "codex", Language: "fr"}))
}

// A Run the app was closed on is marked failed on start, so its Topic can run again.
func TestRecoverMarksInterruptedRuns(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})
	ctx := t.Context()

	topic, err := f.store.CreateTopic(ctx, db.CreateTopicParams{Title: "t", CreatedAt: 1})
	require.NoError(t, err)

	_, err = f.store.StartRun(ctx, db.StartRunParams{TopicID: topic.ID, Question: "q", Runtime: "codex", StartedAt: 1})
	require.NoError(t, err)

	require.NoError(t, f.runs.Recover(ctx))

	detail, err := f.service.GetTopic(ctx, topic.ID)
	require.NoError(t, err)
	assert.Equal(t, "failed", detail.Runs[0].Status)
	assert.Equal(t, "interrupted", detail.Runs[0].Error)

	require.NoError(t, f.service.Ask(ctx, topic.ID, "again"))
	f.runs.Wait()
}

func TestSetupReportsTheTools(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})
	f.service.setup = func(context.Context) Setup {
		return Setup{ClaudeCode: Tool{Found: true, Path: "claude", Version: "2.1.332"}}
	}

	got := f.service.Setup(t.Context())
	assert.True(t, got.ClaudeCode.Found)
	assert.False(t, got.Codex.Found)
}

func TestNewRuntime(t *testing.T) {
	t.Parallel()

	keys := keyring.Memory{}

	rt, err := NewRuntime("codex", keys)
	require.NoError(t, err)
	assert.Equal(t, "codex", rt.Name())

	_, err = NewRuntime("gemini-api", keys)
	require.ErrorIs(t, err, ErrNoGeminiKey)

	require.NoError(t, keys.Set(GeminiKeyName, "AIza-test"))

	rt, err = NewRuntime("gemini-api", keys)
	require.NoError(t, err)
	assert.Equal(t, runtime.Gemini{Key: "AIza-test"}, rt)
}

// A pasted key is kept only after Google accepts it, and the window sees only its last four characters (issue #4).
func TestSaveGeminiKey(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})
	ctx := t.Context()
	f.service.checkGeminiKey = func(_ context.Context, key string) error {
		if key == "bad-key" {
			return fmt.Errorf("%w (HTTP 401)", runtime.ErrKeyRefused)
		}

		return nil
	}

	got, err := f.service.SaveGeminiKey(ctx, "bad-key")
	require.NoError(t, err)
	assert.Equal(t, GeminiKey{Refused: true}, got)
	assert.Equal(t, GeminiKey{}, f.service.Setup(ctx).Gemini)
	require.Error(t, f.service.SaveSettings(ctx, Settings{Runtime: "gemini-api", Language: "vi"}))

	got, err = f.service.SaveGeminiKey(ctx, "  AIzaSyExample3f9A \n")
	require.NoError(t, err)
	assert.Equal(t, GeminiKey{Saved: true, Last4: "3f9A"}, got)
	assert.Equal(t, GeminiKey{Saved: true, Last4: "3f9A"}, f.service.Setup(ctx).Gemini)
	require.NoError(t, f.service.SaveSettings(ctx, Settings{Runtime: "gemini-api", Language: "vi"}))

	require.NoError(t, f.service.DeleteGeminiKey())
	assert.Equal(t, GeminiKey{}, f.service.Setup(ctx).Gemini)

	_, err = f.service.SaveGeminiKey(ctx, " ")
	require.Error(t, err)
}

// A failure other than a refused key, such as Google being down, is an error and keeps nothing.
func TestSaveGeminiKeyWhenTheCheckFails(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})
	f.service.checkGeminiKey = func(context.Context, string) error { return errors.New("gemini answered 503") }

	_, err := f.service.SaveGeminiKey(t.Context(), "AIzaSyExample3f9A")
	require.Error(t, err)
	assert.False(t, f.service.Setup(t.Context()).Gemini.Saved)
}

// A Run whose start the store refuses still tells the window it failed.
func TestRunThatCannotStartSendsAFailedEvent(t *testing.T) {
	t.Parallel()

	f := newFixture(t, fakeRuntime{})

	require.NoError(t, f.runs.start(9999, "q", "claude-code"), "the topic does not exist, so the run fails to start")
	f.runs.Wait()

	e := f.lastEvent()
	assert.Equal(t, run.StepFailed, e.Step)
	assert.Equal(t, int64(9999), e.TopicID)
	assert.NotEmpty(t, e.Message)
}
