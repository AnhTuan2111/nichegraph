package run

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AnhTuan2111/nichegraph/internal/runtime"
)

// The answer is written from the best threads for the question's own words and stored with them before the graph is
// built; its pieces reach the window as they are written, and the graph step does not read its threads again
// (issue #52).
func TestAnswerComesBeforeTheGraph(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "Laptop lập trình 15tr", first(100, "an", "Cần laptop lập trình 15tr"),
		reply(100, 2, "binh", "ThinkPad T14 ngon"))
	f.source.add(200, "Laptop sinh viên", first(200, "chi", "Laptop sinh viên nào bền"))
	f.source.add(300, "Xe ga nữ đi làm", first(300, "dung", "Xe ga nào nhẹ"))
	f.rt.plan = runtime.PlanResult{Queries: []string{"laptop sinh viên"}}
	f.rt.answer = "Nên chọn ThinkPad T14 [1]."

	events := NewHub()
	sub := events.Subscribe(t.Context(), f.topicID)
	f.runner.Events = events

	runID, err := f.runner.Run(t.Context(), f.topicID, "Laptop lập trình cho sinh viên?")
	require.NoError(t, err)

	run, err := f.store.GetRun(t.Context(), runID)
	require.NoError(t, err)
	assert.Equal(t, "Nên chọn ThinkPad T14 [1].", run.Answer.String)
	assert.Equal(t, f.now.UnixMilli(), run.AnsweredAt.Int64)

	sources, err := f.store.ListAnswerSources(t.Context(), runID)
	require.NoError(t, err)
	require.Len(t, sources, 2, "the threads whose titles hold the question's words")
	assert.Equal(t, int64(1), sources[0].Number)
	assert.ElementsMatch(t, []int64{100, 200}, []int64{sources[0].ThreadID, sources[1].ThreadID})
	assert.True(t, strings.HasSuffix(sources[0].Link, "#post-1"), sources[0].Link)

	require.Len(t, f.rt.prompts, 1)
	assert.Contains(t, f.rt.prompts[0], "Laptop lập trình cho sinh viên?")
	assert.Contains(t, f.rt.prompts[0], "ThinkPad T14 ngon")
	assert.NotContains(t, f.rt.prompts[0], "Xe ga", "a thread with none of the words is left out")
	assert.Equal(t, "answer", f.rt.order[0], "the answer is written before any extract")

	slices.Sort(f.source.read)
	assert.Equal(t, []int64{100, 200}, f.source.read, "each thread is read once, for the answer and the graph")

	var (
		pieces   []string
		sent     []AnswerSource
		answer   int
		whenDone int
	)

	for len(sub) > 0 {
		e := <-sub

		switch {
		case e.Step == StepAnswer && e.Text != "":
			pieces = append(pieces, e.Text)
		case e.Step == StepAnswer && len(e.Sources) > 0:
			sent, answer = e.Sources, len(pieces)
		case e.Step == StepAnswered:
			whenDone = len(pieces)
		}
	}

	assert.Equal(t, "Nên chọn ThinkPad T14 [1].", strings.Join(pieces, ""))
	assert.Len(t, sent, 2)
	assert.Zero(t, answer, "the sources reach the window before the text")
	assert.Equal(t, 2, whenDone)
}

// A thread the Topic holds is taken from the store for the answer rather than read again.
func TestAnswerUsesHeldThreads(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "Homestay Tam Đảo", first(100, "an", "Mây Homestay sạch"), reply(100, 2, "binh", "Đồng ý"))

	_, err := f.runner.Run(t.Context(), f.topicID, "Homestay Tam Đảo?")
	require.NoError(t, err)

	f.source.read = nil
	f.later()

	runID, err := f.runner.Run(t.Context(), f.topicID, "Homestay Tam Đảo nào sạch?")
	require.NoError(t, err)
	assert.Empty(t, f.source.read, "the held thread is not read again")

	require.Len(t, f.rt.prompts, 2)
	assert.Contains(t, f.rt.prompts[1], "[1] Homestay Tam Đảo")
	assert.Contains(t, f.rt.prompts[1], "First post: Mây Homestay sạch")
	assert.NotContains(t, f.rt.prompts[1], "First post: Homestay Tam Đảo", "the title is not repeated in the post")
	assert.Contains(t, f.rt.prompts[1], "- Đồng ý")

	sources, err := f.store.ListAnswerSources(t.Context(), runID)
	require.NoError(t, err)
	require.Len(t, sources, 1)
	assert.Equal(t, "Homestay Tam Đảo", sources[0].Title)
	assert.Equal(t, "https://voz.vn/t/100/#post-1", sources[0].Link)
	assert.Equal(t, int64(1000), sources[0].PostedAt, "the first post's time, as the store holds it")
}

// When the title index finds no thread for the question, the answer is empty and the model is not called; the graph
// step still runs.
func TestNoThreadMeansAnEmptyAnswer(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "Xe ga nữ đi làm", first(100, "an", "x"))

	runID, err := f.runner.Run(t.Context(), f.topicID, "Homestay Tam Đảo?")
	require.NoError(t, err)

	run, err := f.store.GetRun(t.Context(), runID)
	require.NoError(t, err)
	assert.True(t, run.Answer.Valid)
	assert.Empty(t, run.Answer.String)
	assert.Empty(t, f.rt.prompts, "the model is not called")
	assert.Equal(t, "succeeded", run.Status)
}

// An answer the model fails to write fails the Run, as a failed extract does, before the graph is built.
func TestAnswerFailureFailsTheRun(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "Homestay Tam Đảo", first(100, "an", "x"))
	f.rt.answerErr = errors.New("limit reached")

	runID, err := f.runner.Run(t.Context(), f.topicID, "Homestay Tam Đảo?")
	require.ErrorContains(t, err, "answering: limit reached")
	assert.Zero(t, f.rt.batches, "no graph is built")

	run, err := f.store.GetRun(t.Context(), runID)
	require.NoError(t, err)
	assert.Equal(t, "failed", run.Status)
	assert.False(t, run.Answer.Valid)
}

// When Voz answers none of the answer's threads, the Run fails as Voz busy.
func TestAnswerWithVozDownFailsTheRun(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "Homestay Tam Đảo", first(100, "an", "x"))
	f.source.threadErr = errors.New("voz did not answer")

	_, err := f.runner.Run(t.Context(), f.topicID, "Homestay Tam Đảo?")
	require.ErrorIs(t, err, ErrSourceBusy)
	assert.Empty(t, f.rt.prompts)
}

// When the answer fails, the plan running beside it is cancelled and waited for before the Run ends, so a failed Run
// calls no model any more (CodeRabbit on #55).
func TestAnswerFailureStopsThePlan(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.source.add(100, "Homestay Tam Đảo", first(100, "an", "x"))
	f.rt.answerErr = errors.New("limit reached")
	f.rt.holdPlan = true
	f.rt.planEnded = make(chan struct{})

	_, err := f.runner.Run(t.Context(), f.topicID, "Homestay Tam Đảo?")
	require.ErrorContains(t, err, "limit reached")

	select {
	case <-f.rt.planEnded:
	default:
		t.Fatal("the Run ended while the plan was still running")
	}
}

// A thread the answer asked Voz for in vain counts against the Run's maxThreads, so a Run asks Voz for at most
// maxThreads threads in all (CodeRabbit on #55).
func TestAnswerMissesCountAgainstTheCap(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	f.rt.plan = runtime.PlanResult{Queries: []string{"laptop sinh viên", "laptop văn phòng"}}

	for i := range 4 {
		f.source.add(int64(i+900), fmt.Sprintf("homestay tam đảo %d", i)) // listed, but gone from the forum
	}

	for i := range 30 {
		f.source.add(int64(i+1), fmt.Sprintf("laptop sinh viên %d", i), first(int64(i+1), "a", "x"))
		f.source.add(int64(i+101), fmt.Sprintf("laptop văn phòng %d", i), first(int64(i+101), "b", "y"))
	}

	_, err := f.runner.Run(t.Context(), f.topicID, "Homestay Tam Đảo?")
	require.NoError(t, err)

	read := slices.Clone(f.source.read)
	slices.Sort(read)
	assert.Len(t, slices.Compact(read), maxThreads, "four for the answer, the rest for the graph")
}
