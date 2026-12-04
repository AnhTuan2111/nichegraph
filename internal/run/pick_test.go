package run

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AnhTuan2111/nichegraph/internal/rerank"
	"github.com/AnhTuan2111/nichegraph/internal/runtime"
)

// fakeScorer scores a text 0 when it holds "ThinkPad" and -10 otherwise, or fails with err from call failFrom on
// (from the first when failFrom is 0).
type fakeScorer struct {
	mu       sync.Mutex
	err      error
	failFrom int
	calls    int
	texts    []string
}

func (f *fakeScorer) Score(_ context.Context, _ string, texts []string) ([]float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls++
	if f.err != nil && f.calls > f.failFrom {
		return nil, f.err
	}

	f.texts = append(f.texts, texts...)

	out := make([]float64, len(texts))
	for i, t := range texts {
		out[i] = -10
		if strings.Contains(t, "ThinkPad") {
			out[i] = 0
		}
	}

	return out, nil
}

// pickFixture is a Topic with two threads the graph step reads: one whose replies partly name the ThinkPad, one that
// never does.
func pickFixture(t *testing.T) (*fixture, *[]string) {
	t.Helper()

	f := newFixture(t)
	f.rt.plan = runtime.PlanResult{Queries: []string{"laptop sinh viên"}}
	f.source.add(100, "Laptop sinh viên", first(100, "an", "Cần laptop cho sinh viên"),
		reply(100, 2, "binh", "ThinkPad T14 ngon"), reply(100, 3, "chi", "Thấy bảo trời mưa"),
		reply(100, 4, "dung", "<img src=\"x\"> ThinkPad E14 rẻ"))
	f.source.add(200, "Laptop sinh viên cũ", first(200, "em", "Bán máy cũ"), reply(200, 2, "gia", "Inbox giá"))

	var (
		mu   sync.Mutex
		sent []string
	)

	f.rt.extract = func(posts []runtime.PostInput) map[string]any {
		mu.Lock()
		defer mu.Unlock()

		for _, p := range posts {
			sent = append(sent, p.ID)
		}

		return map[string]any{"entities": []any{}, "relationships": []any{}, "claims": []any{}}
	}

	return f, &sent
}

// Only the replies that score at least keepScore reach the extraction, with their thread's first post; a thread with
// nothing kept is left out (issue #58).
func TestPickKeepsThePostsThatAnswer(t *testing.T) {
	t.Parallel()

	f, sent := pickFixture(t)
	scorer := &fakeScorer{}
	f.runner.Scorer = scorer

	events := NewHub()
	sub := events.Subscribe(t.Context(), f.topicID)
	f.runner.Events = events

	_, err := f.runner.Run(t.Context(), f.topicID, "Laptop sinh viên nào tốt?")
	require.NoError(t, err)

	assert.ElementsMatch(t, []string{"voz:100:1", "voz:100:2", "voz:100:4"}, *sent,
		"the first post heads the kept replies; thread 200 has none")
	assert.Contains(t, scorer.texts, "ThinkPad E14 rẻ", "markup is not scored")

	var last Event

	for len(sub) > 0 {
		if e := <-sub; e.Step == StepPick {
			last = e
		}
	}

	assert.Equal(t, Event{TopicID: f.topicID, RunID: last.RunID, Step: StepPick, Done: 6, Total: 6, Posts: 3}, last)
}

// Without a scorer, every post reaches the extraction, as before issue #58.
func TestPickWithoutScorerKeepsAll(t *testing.T) {
	t.Parallel()

	f, sent := pickFixture(t)

	_, err := f.runner.Run(t.Context(), f.topicID, "Laptop sinh viên nào tốt?")
	require.NoError(t, err)
	assert.Len(t, *sent, 6)
}

// While the model downloads, every post reaches the extraction and the Run reports the download in megabytes.
func TestPickWhileTheModelDownloads(t *testing.T) {
	t.Parallel()

	f, sent := pickFixture(t)
	f.runner.Scorer = &fakeScorer{err: &rerank.NotReadyError{Done: 100 << 20, Total: 660 << 20}}

	events := NewHub()
	sub := events.Subscribe(t.Context(), f.topicID)
	f.runner.Events = events

	_, err := f.runner.Run(t.Context(), f.topicID, "Laptop sinh viên nào tốt?")
	require.NoError(t, err)
	assert.Len(t, *sent, 6)

	var model []Event

	for len(sub) > 0 {
		if e := <-sub; e.Step == StepModel {
			model = append(model, e)
		}
	}

	require.Len(t, model, 1)
	assert.Equal(t, 100, model[0].Done)
	assert.Equal(t, 660, model[0].Total)
}

// A scorer that fails keeps every post and says why; the Run still succeeds.
func TestPickWhenTheScorerFails(t *testing.T) {
	t.Parallel()

	f, sent := pickFixture(t)
	f.runner.Scorer = &fakeScorer{err: errors.New("llama-server stopped as it started")}

	events := NewHub()
	sub := events.Subscribe(t.Context(), f.topicID)
	f.runner.Events = events

	_, err := f.runner.Run(t.Context(), f.topicID, "Laptop sinh viên nào tốt?")
	require.NoError(t, err)
	assert.Len(t, *sent, 6)

	var messages []string

	for len(sub) > 0 {
		if e := <-sub; e.Step == StepPick {
			messages = append(messages, e.Message)
		}
	}

	require.Len(t, messages, 1)
	assert.Contains(t, messages[0], "keeping every post")
}

// A scorer that fails after scoring a first thread keeps every post of every thread, not a mix of filtered and
// unfiltered threads (CodeRabbit on #59).
func TestPickFailingHalfwayKeepsAll(t *testing.T) {
	t.Parallel()

	f, sent := pickFixture(t)
	f.runner.Scorer = &fakeScorer{err: errors.New("asking the local model: 500"), failFrom: 1}

	_, err := f.runner.Run(t.Context(), f.topicID, "Laptop sinh viên nào tốt?")
	require.NoError(t, err)
	assert.Len(t, *sent, 6)
}
