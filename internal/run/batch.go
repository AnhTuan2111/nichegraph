package run

import (
	"unicode/utf8"

	"github.com/AnhTuan2111/nichegraph/internal/source/arcticshift"
)

const (
	// batchTokens is about how much text one extract call carries. GraphRAG cuts text into chunks of 1,200 tokens by
	// default (graphrag/config/defaults.py) and its paper found smaller chunks yield more entities at the cost of more
	// calls; 2,400 is the largest size the paper compared, chosen because each call to an agent CLI carries a fixed
	// cost (issue #5). To be tuned on real Runs.
	batchTokens = 2400
	// charsPerToken turns characters into tokens without a tokenizer; Vietnamese takes more tokens per character than
	// English, so 3 errs toward smaller batches.
	charsPerToken = 3
	batchChars    = batchTokens * charsPerToken
)

// thread is a post with the comments under it, in the order they were read.
type thread struct {
	post     arcticshift.Post
	comments []arcticshift.Post
}

// batch is the Posts of one extract call. continues is true when the next batch holds more of the same long thread:
// the Run stores a thread's parts together, so a part that fails leaves none of the thread stored (CodeRabbit on #13).
type batch struct {
	posts     []arcticshift.Post
	continues bool
}

// batches packs threads into extract batches of about batchChars. A thread is never split while it fits in one batch;
// a longer one is split between comments, with its post first in every part, so the model always reads what the
// comments answer.
func batches(threads []thread) []batch {
	var (
		out     []batch
		current []arcticshift.Post
		size    int
	)

	flush := func() {
		if len(current) > 0 {
			out = append(out, batch{posts: current})
		}

		current, size = nil, 0
	}

	for _, t := range threads {
		whole := length(t.post)
		for _, c := range t.comments {
			whole += length(c)
		}

		if whole <= batchChars {
			if size+whole > batchChars {
				flush()
			}

			current = append(current, t.post)
			current = append(current, t.comments...)
			size += whole

			continue
		}

		// Too long for one batch: it gets batches of its own, the post first in each.
		flush()

		current, size = []arcticshift.Post{t.post}, length(t.post)

		for _, c := range t.comments {
			if size+length(c) > batchChars && len(current) > 1 {
				flush()
				out[len(out)-1].continues = true

				current, size = []arcticshift.Post{t.post}, length(t.post)
			}

			current = append(current, c)
			size += length(c)
		}

		flush()
	}

	flush()

	return out
}

func length(p arcticshift.Post) int {
	return utf8.RuneCountInString(p.Text)
}
