package runtime

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// completed is an Interaction as Google returns it over REST: the question as a user_input step, then the answer in a
// model_output step, here split in two text items as the SDK's tests do.
func completed(answer string) []byte {
	half := len(answer) / 2
	text := func(s string) map[string]string { return map[string]string{"type": "text", "text": s} }
	out, err := json.Marshal(map[string]any{
		"status": "completed",
		"steps": []any{
			map[string]any{"type": "user_input", "content": []any{text("the prompt")}},
			map[string]any{"type": "thought", "signature": "sig"},
			map[string]any{"type": "model_output", "content": []any{text(answer[:half]), text(answer[half:])}},
		},
	})
	if err != nil {
		panic(err)
	}

	return out
}

// gemini returns a Gemini Runtime pointed at a test server that answers with handler.
func gemini(t *testing.T, handler http.HandlerFunc) Gemini {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	return Gemini{Key: "test-key", BaseURL: srv.URL, Client: srv.Client(), Backoff: time.Millisecond}
}

func TestGeminiSendsTheSchemaAndReadsOutputText(t *testing.T) {
	t.Parallel()

	var got map[string]any

	rt := gemini(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/interactions", r.URL.Path)
		assert.Equal(t, "test-key", r.Header.Get("x-goog-api-key"))
		assert.Equal(t, geminiRevision, r.Header.Get("Api-Revision"))

		body, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(body, &got))

		_, _ = w.Write(completed(`{"subreddits":["VietNam"],"queries":["Tam Đảo"]}`))
	})

	plan, err := Plan(t.Context(), rt, "Homestay nào ở Tam Đảo rẻ?")
	require.NoError(t, err)
	assert.Equal(t, []string{"VietNam"}, plan.Subreddits)

	assert.Equal(t, GeminiModel, got["model"])
	assert.Equal(t, false, got["store"])
	assert.Contains(t, got["input"], "Homestay nào ở Tam Đảo rẻ?")

	format, ok := got["response_format"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "application/json", format["mime_type"])
	assert.Contains(t, format["schema"], "properties")
}

func TestGeminiRetriesARateLimitThenAnswers(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	rt := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limit_exceeded","message":"slow down"}}`))

			return
		}

		_, _ = w.Write(completed(`{}`))
	})

	answer, err := rt.Run(t.Context(), "p", []byte(`{}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(answer))
	assert.Equal(t, int32(3), calls.Load())
}

func TestGeminiGivesUpAfterFourOverloads(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	rt := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"service_unavailable","message":"overloaded"}}`))
	})

	_, err := rt.Run(t.Context(), "p", []byte(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "service_unavailable")
	assert.Equal(t, int32(geminiAttempts), calls.Load())
}

func TestGeminiDoesNotRetryTheDailyQuota(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	rt := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"quota_exceeded","message":"daily quota"}}`))
	})

	_, err := rt.Run(t.Context(), "p", []byte(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "quota_exceeded")
	assert.Equal(t, int32(1), calls.Load())
}

func TestGeminiRefusedKeyKeepsTheKeyOutOfTheError(t *testing.T) {
	t.Parallel()

	rt := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"authentication","message":"API key not valid"}}`))
	})

	_, err := rt.Run(t.Context(), "p", []byte(`{}`))
	require.ErrorIs(t, err, ErrKeyRefused)
	assert.NotContains(t, err.Error(), "test-key")
}

func TestGeminiUnfinishedInteractionIsInvalid(t *testing.T) {
	t.Parallel()

	rt := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"incomplete"}`))
	})

	_, err := rt.Run(t.Context(), "p", []byte(`{}`))
	require.ErrorIs(t, err, ErrInvalidAnswer)
}

func TestGeminiCheckKey(t *testing.T) {
	t.Parallel()

	ok := gemini(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/models/"+GeminiModel, r.URL.Path)
		assert.Equal(t, "test-key", r.Header.Get("x-goog-api-key"))
		_, _ = w.Write([]byte(`{"name":"models/` + GeminiModel + `"}`))
	})
	require.NoError(t, ok.CheckKey(t.Context()))

	refused := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})
	require.ErrorIs(t, refused.CheckKey(t.Context()), ErrKeyRefused)

	down := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	err := down.CheckKey(t.Context())
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrKeyRefused)
}

// unknownKey is what Google answered on 2026-11-30 to a made-up key, from /models (an object) and from /interactions
// (the same object in an array).
const unknownKey = `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.",` +
	`"status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo",` +
	`"reason":"API_KEY_INVALID","domain":"googleapis.com"}]}}`

func TestGeminiUnknownKeyIsRefused(t *testing.T) {
	t.Parallel()

	check := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(unknownKey))
	})
	require.ErrorIs(t, check.CheckKey(t.Context()), ErrKeyRefused)

	call := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("[" + unknownKey + "]"))
	})

	_, err := call.Run(t.Context(), "p", []byte(`{}`))
	require.ErrorIs(t, err, ErrKeyRefused)
	assert.Contains(t, err.Error(), "INVALID_ARGUMENT")
	assert.NotContains(t, err.Error(), "test-key")
}

// Another 400, such as a schema Google cannot compile, is not a refused key.
func TestGeminiOtherBadRequestIsNotARefusedKey(t *testing.T) {
	t.Parallel()

	rt := gemini(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_request","message":"schema too complex"}}`))
	})

	_, err := rt.Run(t.Context(), "p", []byte(`{}`))
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrKeyRefused)
	assert.Contains(t, err.Error(), "invalid_request")
}
