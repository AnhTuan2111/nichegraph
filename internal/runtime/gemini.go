package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// geminiAttempts bounds the tries of one call that Google answers with a rate limit or an overload, as Arctic Shift's
// retries are bounded (internal/source/arcticshift).
const geminiAttempts = 4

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
	// Client is the HTTP client; nil means http.DefaultClient.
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

type geminiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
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
		var e geminiError

		_ = json.Unmarshal(raw, &e)
		code := e.Error.Code
		retry := resp.StatusCode == http.StatusServiceUnavailable ||
			(resp.StatusCode == http.StatusTooManyRequests && code != "quota_exceeded")

		err := fmt.Errorf("gemini answered %d %s: %s", resp.StatusCode, code, e.Error.Message)
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			err = fmt.Errorf("%w: %w", ErrKeyRefused, err)
		}

		return nil, retry, err
	}

	var out struct {
		Status     string  `json:"status"`
		OutputText *string `json:"output_text"`
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, false, fmt.Errorf("%w: Gemini's answer is not JSON: %w", ErrInvalidAnswer, err)
	}

	if out.Status != "completed" || out.OutputText == nil {
		return nil, false, fmt.Errorf("%w: Gemini ended with status %q and no text", ErrInvalidAnswer, out.Status)
	}

	return []byte(*out.OutputText), false, nil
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

	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		// docs/api-errors.md: 401 "API key missing, invalid or expired", 403 the key lacks permission.
		return fmt.Errorf("%w (HTTP %d)", ErrKeyRefused, resp.StatusCode)
	default:
		return fmt.Errorf("gemini answered %d while checking the key", resp.StatusCode)
	}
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

	return http.DefaultClient
}
