package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// GeminiModel is the model the Gemini Runtime calls: the newest one Google's models page marks "Stable" on 2026-11-29
// (aistudio.google.com/docs/models.md). Preview models may get tighter rate limits, so none is used.
const GeminiModel = "gemini-3.8-flash"

// geminiBaseURL is the Gemini API, as the REST examples of "Structured outputs" call it.
const geminiBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// geminiRevision is the Interactions API revision the official Go SDK sends (google.golang.org/genai v1.79.1,
// interactions/internal/hooks/google_genai_auth.go).
const geminiRevision = "2026-05-20"

// geminiTimeout bounds one request when no Client is given, so a reply that stalls halfway fails the call instead of
// keeping the Run going until the app quits (CodeRabbit on #26); main gives Voz's client a timeout the same way.
const geminiTimeout = 5 * time.Minute

// geminiAttempts bounds the tries of one call that Google answers with a rate limit or an overload, as Voz's retries
// are bounded (internal/source/voz).
const geminiAttempts = 4

var defaultGeminiClient = &http.Client{Timeout: geminiTimeout}

// ErrKeyRefused is returned when Google does not accept the Gemini API key (Figma 06c, "Key không dùng được").
var ErrKeyRefused = errors.New("the Gemini API key was refused")

// Gemini calls the Gemini API's Interactions endpoint with the person's own key from Google AI Studio (issue #4, "The
// call"): one HTTP request per call, with no SDK, since the SDK would bring in gRPC, protobuf and Google Cloud's auth
// for this one request. The request is not stored by Google (store: false).
type Gemini struct {
	// Key is the person's API key; it is sent only in the x-goog-api-key header and never written to an error.
	Key string
	// BaseURL replaces the Gemini API in tests.
	BaseURL string
	// Client is the HTTP client; nil means one with geminiTimeout.
	Client *http.Client
	// Backoff is the wait before the second try; it doubles each try. Zero means two seconds.
	Backoff time.Duration
}

// Name implements Runtime.
func (Gemini) Name() string { return "gemini-api" }

type geminiFormat struct {
	Type     string          `json:"type"`
	MimeType string          `json:"mime_type"`
	Schema   json.RawMessage `json:"schema"`
}

type geminiRequest struct {
	Model             string       `json:"model"`
	Input             string       `json:"input"`
	SystemInstruction string       `json:"system_instruction"`
	ResponseFormat    geminiFormat `json:"response_format"`
	Store             bool         `json:"store"`
}

// geminiError is an error body. Google's error page (docs/api-errors.md) gives `code` as a snake_case string such as
// "quota_exceeded"; a key Google does not know came back on 2026-11-30 in the older Google API shape instead, `code` the
// HTTP status as a number, `status` "INVALID_ARGUMENT" and the reason "API_KEY_INVALID" in `details`, and from
// /interactions wrapped in an array. Both shapes are read.
type geminiError struct {
	Error struct {
		Code    json.RawMessage `json:"code"`
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Details []struct {
			Reason string `json:"reason"`
		} `json:"details"`
	} `json:"error"`
}

// readGeminiError reads an error body in either shape; name is the snake_case code or the status, reason the first
// reason in its details.
func readGeminiError(raw []byte) (name, reason, message string) {
	var e geminiError
	if err := json.Unmarshal(raw, &e); err != nil {
		var list []geminiError
		if json.Unmarshal(raw, &list) != nil || len(list) == 0 {
			return "", "", ""
		}

		e = list[0]
	}

	if err := json.Unmarshal(e.Error.Code, &name); err != nil || name == "" {
		name = e.Error.Status
	}

	for _, d := range e.Error.Details {
		if d.Reason != "" {
			reason = d.Reason

			break
		}
	}

	return name, reason, e.Error.Message
}

// keyRefused says whether an error answer means Google does not accept the key: 401 or 403 (docs/api-errors.md), or
// 400 with the reason API_KEY_INVALID, which is what an unknown key gets.
func keyRefused(status int, reason string) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden ||
		(status == http.StatusBadRequest && reason == "API_KEY_INVALID")
}

// Answer implements Runtime: the Gemini API answers in one piece here, as #48 says of every Runtime but Claude Code.
func (g Gemini) Answer(ctx context.Context, prompt func() (string, error), onText func(string)) (string, error) {
	return answerWhole(ctx, g, prompt, onText)
}

// Run implements Runtime.
func (g Gemini) Run(ctx context.Context, prompt string, schema []byte) ([]byte, error) {
	body, err := json.Marshal(geminiRequest{
		Model:             GeminiModel,
		Input:             prompt,
		SystemInstruction: systemPrompt,
		ResponseFormat:    geminiFormat{Type: "text", MimeType: "application/json", Schema: schema},
		Store:             false,
	})
	if err != nil {
		return nil, fmt.Errorf("encoding the request: %w", err)
	}

	wait := g.Backoff
	if wait == 0 {
		wait = 2 * time.Second
	}

	for attempt := 1; ; attempt++ {
		answer, retry, err := g.interact(ctx, body)
		if err == nil {
			return answer, nil
		}

		if !retry || attempt == geminiAttempts {
			return nil, err
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting to call Gemini again: %w", ctx.Err())
		case <-time.After(wait):
		}

		wait *= 2
	}
}

// interact sends one request; retry says whether Google asked to try again later (docs/api-errors.md: 429
// rate_limit_exceeded and too_many_requests, 503 service_unavailable). The daily quota (429 quota_exceeded) is not
// retried, since it resets only at midnight Pacific time.
func (g Gemini) interact(ctx context.Context, body []byte) ([]byte, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.base()+"/interactions", bytes.NewReader(body))
	if err != nil {
		return nil, false, fmt.Errorf("building the request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Api-Revision", geminiRevision)
	req.Header.Set("x-goog-api-key", g.Key)

	resp, err := g.client().Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("calling Gemini: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, false, fmt.Errorf("reading Gemini's answer: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		name, reason, message := readGeminiError(raw)
		retry := resp.StatusCode == http.StatusServiceUnavailable ||
			(resp.StatusCode == http.StatusTooManyRequests && name != "quota_exceeded")

		err := fmt.Errorf("gemini answered %d %s: %s", resp.StatusCode, name, message)
		if keyRefused(resp.StatusCode, reason) {
			err = fmt.Errorf("%w: %w", ErrKeyRefused, err)
		}

		return nil, retry, err
	}

	var out geminiInteraction
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, false, fmt.Errorf("%w: Gemini's answer is not JSON: %w", ErrInvalidAnswer, err)
	}

	text := out.text()
	if out.Status != "completed" || text == "" {
		return nil, false, fmt.Errorf("%w: Gemini ended with status %q and no text", ErrInvalidAnswer, out.Status)
	}

	return []byte(text), false, nil
}

// geminiInteraction is the part of an Interaction the Runtime reads. The answer is in `steps`: the official SDK's
// `output_text` is not sent by Google but built by the SDK after decoding (`interaction.go`: "this is added by the
// SDK"), CodeRabbit on #26.
type geminiInteraction struct {
	Status string `json:"status"`
	Steps  []struct {
		Type    string `json:"type"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"steps"`
}

// text joins the text of the model_output steps after the last user_input step, as the SDK's outputTextFromSteps
// does for a call without tools (interactions/models/interactions/interaction_outputs.go).
func (i geminiInteraction) text() string {
	start := 0

	for idx, s := range i.Steps {
		if s.Type == "user_input" {
			start = idx + 1
		}
	}

	var sb strings.Builder

	for _, s := range i.Steps[start:] {
		if s.Type != "model_output" {
			continue
		}

		for _, c := range s.Content {
			if c.Type == "text" {
				sb.WriteString(c.Text)
			}
		}
	}

	return sb.String()
}

// CheckKey asks Google about the model with the key, as gh checks a pasted token before storing it; a key Google does
// not accept returns ErrKeyRefused.
func (g Gemini) CheckKey(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.base()+"/models/"+GeminiModel, nil)
	if err != nil {
		return fmt.Errorf("building the request: %w", err)
	}

	req.Header.Set("x-goog-api-key", g.Key)

	resp, err := g.client().Do(req)
	if err != nil {
		return fmt.Errorf("calling Gemini: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusOK {
		return nil
	}

	raw, _ := io.ReadAll(resp.Body)
	name, reason, message := readGeminiError(raw)

	if keyRefused(resp.StatusCode, reason) {
		return fmt.Errorf("%w (HTTP %d %s)", ErrKeyRefused, resp.StatusCode, name)
	}

	return fmt.Errorf("gemini answered %d %s while checking the key: %s", resp.StatusCode, name, message)
}

func (g Gemini) base() string {
	if g.BaseURL != "" {
		return g.BaseURL
	}

	return geminiBaseURL
}

func (g Gemini) client() *http.Client {
	if g.Client != nil {
		return g.Client
	}

	return defaultGeminiClient
}
