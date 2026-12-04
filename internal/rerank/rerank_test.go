package rerank

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeServer answers /v1/rerank as llama-server does, scoring a document by its length, or with status.
func fakeServer(t *testing.T, status int, leaveOut bool) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
		}

		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&in)) {
			return
		}

		if status != http.StatusOK {
			w.WriteHeader(status)

			return
		}

		type result struct {
			Index int     `json:"index"`
			Score float64 `json:"relevance_score"`
		}

		var out []result

		for i, d := range in.Documents {
			if leaveOut && i == 0 {
				continue
			}

			out = append(out, result{Index: i, Score: float64(len(d))})
		}

		// llama-server sorts by score; the client puts them back in the documents' order.
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}

		_ = json.NewEncoder(w).Encode(map[string]any{"results": out})
	}))
	t.Cleanup(srv.Close)

	return srv
}

// readyLocal is a Local whose files are in place and whose server is srv.
func readyLocal(t *testing.T, srv *httptest.Server) (*Local, *int) {
	t.Helper()

	l := New(t.Context(), t.TempDir(), srv.Client())

	server, modelPath, ok := l.paths()
	if !ok {
		t.Skip("no llama.cpp build is pinned for this platform")
	}

	for _, p := range []string{server, modelPath} {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
		require.NoError(t, os.WriteFile(p, []byte("x"), 0o600))
	}

	starts := 0
	l.start = func(context.Context, context.Context, string, string) (string, func(), error) {
		starts++

		return srv.URL, func() {}, nil
	}

	return l, &starts
}

// Scores come back in the order of the texts, and the server is started once.
func TestScoreKeepsTheOrder(t *testing.T) {
	t.Parallel()

	l, starts := readyLocal(t, fakeServer(t, http.StatusOK, false))
	defer l.Close()

	scores, err := l.Score(t.Context(), "q", []string{"a", "bbb", "cc"})
	require.NoError(t, err)
	assert.Equal(t, []float64{1, 3, 2}, scores)

	_, err = l.Score(t.Context(), "q", []string{"a"})
	require.NoError(t, err)
	assert.Equal(t, 1, *starts)
}

// A server that fails, or leaves a document unscored, is an error.
func TestScoreErrors(t *testing.T) {
	t.Parallel()

	l, _ := readyLocal(t, fakeServer(t, http.StatusInternalServerError, false))
	_, err := l.Score(t.Context(), "q", []string{"a"})
	require.ErrorContains(t, err, "500")

	l, _ = readyLocal(t, fakeServer(t, http.StatusOK, true))
	_, err = l.Score(t.Context(), "q", []string{"a", "b"})
	require.ErrorContains(t, err, "left out document 0")
}

// A server that does not start is an error, and the next Score tries again.
func TestScoreServerDoesNotStart(t *testing.T) {
	t.Parallel()

	l, _ := readyLocal(t, fakeServer(t, http.StatusOK, false))
	tries := 0
	l.start = func(context.Context, context.Context, string, string) (string, func(), error) {
		tries++

		return "", nil, errors.New("llama-server stopped as it started")
	}

	for range 2 {
		_, err := l.Score(t.Context(), "q", []string{"a"})
		require.ErrorContains(t, err, "stopped as it started")
	}

	assert.Equal(t, 2, tries)
}

// Before the files are there, Score starts the download and says how far it is.
func TestScoreWhileDownloading(t *testing.T) {
	t.Parallel()

	if _, ok := platformServer(); !ok {
		t.Skip("no llama.cpp build is pinned for this platform")
	}

	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	t.Cleanup(func() { close(block); srv.Close() })

	l := New(t.Context(), t.TempDir(), srv.Client())
	_, err := l.Score(t.Context(), "q", []string{"a"})

	var notReady *NotReadyError
	require.ErrorAs(t, err, &notReady)
	assert.Positive(t, notReady.Total)
}

// A download whose SHA-256 is not the pinned one is refused and removed; one that matches is kept.
func TestDownloadChecksum(t *testing.T) {
	t.Parallel()

	body := []byte("model bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)

	sum := sha256.Sum256(body)
	good := file{name: "m", url: srv.URL, sha256: hex.EncodeToString(sum[:]), size: int64(len(body))}
	dir := t.TempDir()

	bad := good
	bad.sha256 = "00"
	err := download(t.Context(), srv.Client(), bad, filepath.Join(dir, "bad"), nil)
	require.ErrorIs(t, err, ErrChecksum)
	assert.NoFileExists(t, filepath.Join(dir, "bad"))
	assert.NoFileExists(t, filepath.Join(dir, "bad.part"))

	var got int64
	require.NoError(t, download(t.Context(), srv.Client(), good, filepath.Join(dir, "good"), func(n int64) { got += n }))
	assert.FileExists(t, filepath.Join(dir, "good"))
	assert.Equal(t, int64(len(body)), got)
}

// An archive entry that would land outside the folder is refused.
func TestUnzipRefusesEscapes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	archive := filepath.Join(dir, "a.zip")

	out, err := os.Create(archive)
	require.NoError(t, err)

	zw := zip.NewWriter(out)
	w, err := zw.Create("../evil.txt")
	require.NoError(t, err)
	_, _ = w.Write([]byte("x"))
	require.NoError(t, zw.Close())
	require.NoError(t, out.Close())

	err = unpack(archive, filepath.Join(dir, "into"))
	require.ErrorContains(t, err, "leaves the folder")
	assert.NoFileExists(t, filepath.Join(dir, "evil.txt"))
}
