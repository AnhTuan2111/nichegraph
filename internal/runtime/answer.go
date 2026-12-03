package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// The answer a Run writes before it builds the graph (issue #52, design in #48, item 4): from the threads found for
// the question, what people said, point by point, each point citing its threads by number. Claude Code writes it
// piece by piece; Codex and Gemini give it whole, as #48 says.

// AnswerThread is one Voz thread as the answer prompt shows it.
type AnswerThread struct {
	Title string
	// Started is when the first post was written.
	Started time.Time
	// Posts are the thread's texts in page order, the first post first and without the title.
	Posts []string
}

const (
	// answerOpening caps the first post in the prompt, answerReply each reply and answerThread a whole thread; at most
	// answerReplies replies are shown, half from the start and half from the end. The sizes are those of the quick
	// answer measured on 2026-12-02 (.tmp/sources/fast_answer.py, read_voz), which showed the eight replies with the
	// most reactions; the Voz client does not read reactions, and the last pages hold a long thread's current answers
	// (docs/research/2026-12-02-reading-voz.md, "Reading a thread").
	answerOpening = 500
	answerReply   = 280
	answerThread  = 2200
	answerReplies = 8
)

// AnswerPrompt fills the answer prompt with the question and the threads, numbered from 1 in the order given.
func AnswerPrompt(question string, threads []AnswerThread) (string, error) {
	var b strings.Builder

	for i, t := range threads {
		if i > 0 {
			b.WriteString("\n\n")
		}

		b.WriteString(threadText(i+1, t))
	}

	return fill("answer.md", map[string]string{"{{QUESTION}}": question, "{{THREADS}}": b.String()})
}

// threadText is one thread as the answer prompt shows it, at most answerThread characters.
func threadText(n int, t AnswerThread) string {
	var b strings.Builder

	fmt.Fprintf(&b, "[%d] %s", n, t.Title)

	if !t.Started.IsZero() {
		fmt.Fprintf(&b, " (%s)", t.Started.Format(time.DateOnly))
	}

	if len(t.Posts) > 0 {
		b.WriteString("\nFirst post: " + cut(t.Posts[0], answerOpening))
	}

	for _, r := range pickReplies(t.Posts[min(1, len(t.Posts)):]) {
		b.WriteString("\n- " + cut(r, answerReply))
	}

	return limit(b.String(), answerThread)
}

// pickReplies keeps every reply when there are answerReplies or fewer, otherwise the first and the last halves.
func pickReplies(replies []string) []string {
	if len(replies) <= answerReplies {
		return replies
	}

	half := answerReplies / 2

	return append(append([]string(nil), replies[:half]...), replies[len(replies)-half:]...)
}

// cut keeps at most n characters of s, on one line.
func cut(s string, n int) string {
	return limit(strings.Join(strings.Fields(s), " "), n)
}

// limit keeps at most n characters of s.
func limit(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}

	return s
}

// answerSchema is what a Runtime that does not stream answers: the whole text in one JSON field.
var answerSchema = []byte(`{"type":"object","additionalProperties":false,"required":["answer"],` +
	`"properties":{"answer":{"type":"string"}}}`)

// answerWhole is the answer of a Runtime that does not stream: once the prompt is ready, one JSON call, and the text
// given to onText at once.
func answerWhole(ctx context.Context, rt Runtime, prompt func() (string, error), onText func(string)) (string, error) {
	p, err := prompt()
	if err != nil {
		return "", err
	}

	out, err := rt.Run(ctx, p, answerSchema)
	if err != nil {
		return "", fmt.Errorf("answering: %w", err)
	}

	if err := validate("answer.schema.json", answerSchema, out); err != nil {
		return "", fmt.Errorf("answering: %w", err)
	}

	var a struct {
		Answer string `json:"answer"`
	}

	if err := json.Unmarshal(out, &a); err != nil {
		return "", fmt.Errorf("%w: answering: %w", ErrInvalidAnswer, err)
	}

	onText(a.Answer)

	return a.Answer, nil
}
