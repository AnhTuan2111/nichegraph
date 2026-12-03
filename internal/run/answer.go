package run

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AnhTuan2111/nichegraph/internal/runtime"
	"github.com/AnhTuan2111/nichegraph/internal/source/voz"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// The answer a Run writes before it builds the graph (issue #52, design in #48, items 1 to 5): the best threads for
// the question's own words, read at once, and one call to the model, whose text reaches the window as it is written.

// answerThreads is how many threads the answer reads: the best 4 of the title index (issue #48, item 2).
const answerThreads = 4

// errNoThreads ends the answer's prompt when the title index finds no thread: the answer says so without calling the
// model (issue #48, item 11).
var errNoThreads = errors.New("no thread found for the question")

// answer finds the best threads for the question, has the model answer from them and stores the answer with the
// threads it cites. The Runtime starts at once (Claude Code's process) and gets its prompt once the index is ready
// and the threads are read. It returns the threads it read from Voz, in the answer's order, so the graph step does
// not read them again, and those it asked Voz for in vain, which count against the Run's maxThreads (CodeRabbit on
// #55).
func (w *work) answer(ctx context.Context, indexed <-chan error) ([]voz.Thread, []int64, error) {
	var (
		read    []voz.Thread
		missed  []int64
		sources []AnswerSource
	)

	prompt := func() (string, error) {
		if err := <-indexed; err != nil {
			return "", err
		}

		threads, err := w.answerThreads(ctx, &read, &missed, &sources)
		if err != nil {
			return "", err
		}

		w.publish(Event{Step: StepAnswer, Total: len(sources), Sources: sources})

		return runtime.AnswerPrompt(w.question, threads)
	}

	text, err := w.Runtime.Answer(ctx, prompt, func(piece string) {
		w.publish(Event{Step: StepAnswer, Text: piece})
	})
	if errors.Is(err, errNoThreads) {
		text, err = "", nil
	}

	if err != nil {
		return nil, nil, fmt.Errorf("answering: %w", err)
	}

	rows := make([]db.AddAnswerSourceParams, 0, len(sources))
	for _, s := range sources {
		rows = append(rows, db.AddAnswerSourceParams{
			Number: int64(s.Number), ThreadID: s.ThreadID, Title: s.Title, Link: s.Link, PostedAt: s.PostedAt,
		})
	}

	if err := w.Store.SaveAnswer(ctx, w.runID, strings.TrimSpace(text), w.millis(), rows); err != nil {
		return nil, nil, err
	}

	w.publish(Event{Step: StepAnswered, Done: len(sources), Total: len(sources)})

	return read, missed, nil
}

// answerThreads looks up the question's own words in the title index, records the search, and returns the best
// threads for the prompt, numbered in the order they rank: a thread the Topic holds comes from the store, the others
// are read at once. A thread Voz answers 404 for leaves the title index, as in the graph step; when every thread
// failed for another reason, Voz did not answer.
func (w *work) answerThreads(ctx context.Context, read *[]voz.Thread, missed *[]int64, sources *[]AnswerSource) (
	[]runtime.AnswerThread, error,
) {
	titles, err := w.Store.SearchVozTitlesAny(ctx, strings.Fields(voz.Fold(w.question)), answerThreads)
	if err != nil {
		return nil, err
	}

	known, err := w.knownThreads(ctx)
	if err != nil {
		return nil, err
	}

	held := 0

	for _, t := range titles {
		if _, ok := slices.BinarySearch(known, t.ThreadID); ok {
			held++
		}
	}

	if err := w.Store.AddSearch(ctx, db.AddSearchParams{
		RunID: w.runID, Place: "voz-index", Query: w.question, Found: int64(len(titles)),
		New: int64(len(titles) - held), SearchedAt: w.millis(),
	}); err != nil {
		return nil, fmt.Errorf("recording a search: %w", err)
	}

	if len(titles) == 0 {
		return nil, errNoThreads
	}

	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		failed error
		gone   []int64
		found  = make([]*voz.Thread, len(titles))
		stored = make([]*runtime.AnswerThread, len(titles))
		links  = make([]string, len(titles))
	)

	for i, t := range titles {
		if _, ok := slices.BinarySearch(known, t.ThreadID); ok {
			thread, link, err := w.heldThread(ctx, t.ThreadID)
			if err != nil {
				return nil, err
			}

			stored[i], links[i] = &thread, link

			continue
		}

		wg.Go(func() {
			thread, err := w.Source.Thread(ctx, t.ThreadID)

			mu.Lock()
			defer mu.Unlock()

			switch {
			case errors.Is(err, voz.ErrGone):
				gone = append(gone, t.ThreadID)
			case err != nil:
				failed = cmp.Or(failed, err)
			case len(thread.Posts) > 0:
				found[i] = &thread
			}
		})
	}

	wg.Wait()

	if err := w.evict(ctx, gone); err != nil {
		w.publish(Event{Step: StepAnswer, Message: err.Error()})
	}

	var threads []runtime.AnswerThread

	for i := range titles {
		switch {
		case stored[i] != nil:
			threads = append(threads, *stored[i])
			*sources = append(*sources, AnswerSource{
				Number: len(threads), ThreadID: titles[i].ThreadID, Title: stored[i].Title, Link: links[i],
				PostedAt: stored[i].Started.UnixMilli(),
			})
		case found[i] == nil:
			*missed = append(*missed, titles[i].ThreadID)
		default:
			t := *found[i]
			threads = append(threads, fromVoz(t))
			*read = append(*read, t)
			*sources = append(*sources, AnswerSource{
				Number: len(threads), ThreadID: t.ID, Title: t.Title, Link: t.Posts[0].Link,
				PostedAt: t.Posts[0].CreatedAt.UnixMilli(),
			})
		}
	}

	if len(threads) == 0 && failed != nil {
		return nil, fmt.Errorf("%w: no thread could be read: %w", ErrSourceBusy, failed)
	}

	if len(threads) == 0 {
		return nil, errNoThreads
	}

	return threads, nil
}

// heldThread is a thread the Topic holds, as the answer prompt shows it, with the link to its first post.
func (w *work) heldThread(ctx context.Context, id int64) (runtime.AnswerThread, string, error) {
	posts, err := w.Store.ListThreadPosts(ctx, db.ListThreadPostsParams{TopicID: w.topicID, Prefix: threadPrefix(id)})
	if err != nil {
		return runtime.AnswerThread{}, "", fmt.Errorf("reading thread %d from the store: %w", id, err)
	}

	if len(posts) == 0 {
		return runtime.AnswerThread{}, "", fmt.Errorf("thread %d has no posts in the store", id)
	}

	// The first post starts with the thread's title (internal/source/voz, Thread).
	title, body, _ := strings.Cut(posts[0].Text, "\n")
	texts := []string{strings.TrimSpace(body)}

	for _, p := range posts[1:] {
		texts = append(texts, p.Text)
	}

	return runtime.AnswerThread{
		Title: strings.TrimSpace(title), Started: time.UnixMilli(posts[0].PostedAt), Posts: texts,
	}, posts[0].Link, nil
}

// fromVoz is a thread just read, as the answer prompt shows it.
func fromVoz(t voz.Thread) runtime.AnswerThread {
	texts := make([]string, 0, len(t.Posts))

	for i, p := range t.Posts {
		text := p.Text
		if i == 0 {
			text = strings.TrimSpace(strings.TrimPrefix(text, t.Title)) // the title heads the first post
		}

		texts = append(texts, text)
	}

	return runtime.AnswerThread{Title: t.Title, Started: t.Posts[0].CreatedAt, Posts: texts}
}
