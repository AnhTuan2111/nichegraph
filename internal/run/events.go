package run

import (
	"context"
	"sync"
)

// Step is the part of a Run an Event belongs to, in the order issue #5 lists them, with Voz's steps (issue #49).
type Step string

// The steps of a Run. StepIndex reads Voz's thread list while StepPlan runs; StepAnswer gives the threads the answer
// reads, then the answer as it is written, and StepAnswered says it is stored (issue #52); StepSearch looks up each
// keyword of the plan in the thread list; StepRead reads the threads found; StepPick keeps the posts that help answer
// the question, and StepModel reports, in megabytes, the download of the model that scores them (issue #58).
const (
	StepCheck    Step = "check"
	StepPlan     Step = "plan"
	StepIndex    Step = "index"
	StepAnswer   Step = "answer"
	StepAnswered Step = "answered"
	StepSearch   Step = "search"
	StepRead     Step = "read"
	StepPick     Step = "pick"
	StepModel    Step = "model"
	StepExtract  Step = "extract"
	StepDone     Step = "done"
	StepFailed   Step = "failed"
)

// AnswerSource is a thread the answer cites, by its number in the answer.
type AnswerSource struct {
	Number   int    `json:"number"`
	ThreadID int64  `json:"thread_id"`
	Title    string `json:"title"`
	Link     string `json:"link"`
	// PostedAt is when the thread's first post was written, Unix milliseconds.
	PostedAt int64 `json:"posted_at"`
}

// Event is one piece of a Run's progress: the step, how far it is (Done of Total, when it counts), and a short
// message for the log. The page shows it in #6.
type Event struct {
	TopicID int64  `json:"topic_id"`
	RunID   int64  `json:"run_id"`
	Step    Step   `json:"step"`
	Done    int    `json:"done,omitempty"`
	Total   int    `json:"total,omitempty"`
	Posts   int    `json:"posts,omitempty"`
	Message string `json:"message,omitempty"`
	// Text is a piece of the answer, in StepAnswer events.
	Text string `json:"text,omitempty"`
	// Sources are the threads the answer reads, in the first StepAnswer event.
	Sources []AnswerSource `json:"sources,omitempty"`
}

// Hub fans a Run's events out to whoever watches its Topic, in the same process (issue #1, "The program": no outside
// broker). As hypomnema's orchestration notifier (internal/controlplane/orchestration/events.go at 1de3b40), a
// subscription ends with its context and a slow reader never blocks the Run: an event its buffer cannot hold is
// dropped for that reader.
type Hub struct {
	mu   sync.Mutex
	subs map[int64]map[chan Event]struct{}
}

// NewHub returns a Hub with no subscribers.
func NewHub() *Hub {
	return &Hub{subs: map[int64]map[chan Event]struct{}{}}
}

// subscriberBuffer is how many events a reader may fall behind before events are dropped for it.
const subscriberBuffer = 64

// Subscribe returns the events of the Topic's Runs until ctx ends, when the channel is closed.
func (h *Hub) Subscribe(ctx context.Context, topicID int64) <-chan Event {
	c := make(chan Event, subscriberBuffer)

	h.mu.Lock()
	if h.subs[topicID] == nil {
		h.subs[topicID] = map[chan Event]struct{}{}
	}

	h.subs[topicID][c] = struct{}{}
	h.mu.Unlock()

	go func() {
		<-ctx.Done()
		h.mu.Lock()
		delete(h.subs[topicID], c)

		if len(h.subs[topicID]) == 0 {
			delete(h.subs, topicID)
		}

		close(c)
		h.mu.Unlock()
	}()

	return c
}

// Publish sends e to every subscriber of its Topic without waiting for any of them.
func (h *Hub) Publish(e Event) {
	if h == nil {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for c := range h.subs[e.TopicID] {
		select {
		case c <- e:
		default:
			// The reader is behind; it misses this event rather than slowing the Run.
		}
	}
}
