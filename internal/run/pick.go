package run

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/AnhTuan2111/nichegraph/internal/rerank"
)

// The posts that reach the extraction are those a model running on the machine scores close to the question (issue
// #58): what does not help answer it adds nothing to the graph. Learned from QMD, which reranks with a local model
// before answering, and Perplexica, which drops results under a similarity threshold
// (docs/research/2026-12-05-local-models-for-search.md).

// Scorer gives each text its score against the question, higher for closer; *rerank.Local is the real one. A
// *rerank.NotReadyError says the model is still downloading.
type Scorer interface {
	Score(ctx context.Context, question string, texts []string) ([]float64, error)
}

const (
	// keepScore is the lowest score a post needs: bge-reranker-v2-m3's raw score under llama.cpp b12887 for the least
	// scored useful post among 120 graded by hand, which kept 74 of them (issue #58, docs/research of 2026-12-05).
	keepScore = -8.32
	// scoreChars is how much of a post is scored: about 700 tokens, so a pair fits the server's batch of 2,048.
	scoreChars = 2000
)

// markup is what the Voz client leaves of a post's HTML, an image's tag mostly; it is not scored.
var markup = regexp.MustCompile(`<[^>]+>`)

// pick keeps, in each thread, the replies that score at least keepScore, with the thread's first post so the model
// knows what they reply to; a thread whose first post and replies all score lower is left out. With no Scorer, or one
// that is not ready or fails on any thread, every post of every thread is kept and the event says why: the Run never
// extracts a mix of filtered and unfiltered threads (CodeRabbit on #59).
func (w *work) pick(ctx context.Context, threads []thread) []thread {
	total := 0
	for _, t := range threads {
		total += 1 + len(t.comments)
	}

	if w.Scorer == nil {
		return threads
	}

	var out []thread

	done, kept := 0, 0

	for _, t := range threads {
		texts := []string{scoreText(t.post.Text)}
		for _, c := range t.comments {
			texts = append(texts, scoreText(c.Text))
		}

		scores, err := w.Scorer.Score(ctx, w.question, texts)
		if err != nil {
			w.notPicked(err, total)

			return threads
		}

		picked := thread{post: t.post}

		for j, c := range t.comments {
			if scores[j+1] >= keepScore {
				picked.comments = append(picked.comments, c)
			}
		}

		done += len(texts)

		if scores[0] >= keepScore || len(picked.comments) > 0 {
			out = append(out, picked)
			kept += 1 + len(picked.comments)
		}

		w.publish(Event{Step: StepPick, Done: done, Total: total, Posts: kept})
	}

	return out
}

// notPicked reports why the posts go to the extraction unfiltered: the model downloading, with its progress in
// megabytes, or the error.
func (w *work) notPicked(err error, total int) {
	var notReady *rerank.NotReadyError

	switch {
	case errors.Is(err, rerank.ErrUnsupported):
		w.publish(Event{Step: StepPick, Total: total, Posts: total, Message: err.Error()})
	case errors.As(err, &notReady) && notReady.Err == nil:
		w.publish(Event{Step: StepModel, Done: int(notReady.Done >> 20), Total: int(notReady.Total >> 20)})
	default:
		w.publish(Event{Step: StepPick, Total: total, Posts: total, Message: "keeping every post: " + err.Error()})
	}
}

// scoreText is a post as the model scores it: without markup, on one line, at most scoreChars characters.
func scoreText(text string) string {
	return cut(strings.Join(strings.Fields(markup.ReplaceAllString(text, " ")), " "), scoreChars)
}

// cut keeps at most n characters of s.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}

	return s
}
