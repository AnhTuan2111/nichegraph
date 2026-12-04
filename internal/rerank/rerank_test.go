package rerank

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
	"time"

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
	l.start = func(context.Context, context.Context, string, string) (*child, error) {
		starts++

		return &child{base: srv.URL, stop: func() {}, exited: make(chan struct{})}, nil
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
	l.start = func(context.Context, context.Context, string, string) (*child, error) {
		tries++

		return nil, errors.New("llama-server stopped as it started")
	}

	for range 2 {
		_, err := l.Score(t.Context(), "q", []string{"a"})
		require.ErrorContains(t, err, "stopped as it started")
	}

	assert.Equal(t, 2, tries)
}

// Before the files are there, Score starts the download and says how far it is; a failed download is reported on the
// next Score, which tries again. The download goes to a test server: the pinned URLs are swapped for its own, so the
// test runs alone (no t.Parallel).
func TestScoreWhileDownloading(t *testing.T) {
	f, ok := platformServer()
	if !ok {
		t.Skip("no llama.cpp build is pinned for this platform")
	}

	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))

	key := goruntime.GOOS + "/" + goruntime.GOARCH
	savedModel := model
	swapped := f
	swapped.url = srv.URL + "/server"
	servers[key], model.url = swapped, srv.URL+"/model"

	t.Cleanup(func() {
		servers[key], model = f, savedModel

		srv.Close()
	})

	l := New(t.Context(), t.TempDir(), srv.Client())
	_, err := l.Score(t.Context(), "q", []string{"a"})

	var notReady *NotReadyError
	require.ErrorAs(t, err, &notReady)
	require.NoError(t, notReady.Err)
	assert.Equal(t, f.size+savedModel.size, notReady.Total)

	close(block) // the test server answers with nothing, so the server's checksum fails

	require.Eventually(t, func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()

		return !l.fetching
	}, 10*time.Second, 10*time.Millisecond)

	_, err = l.Score(t.Context(), "q", []string{"a"})
	require.ErrorAs(t, err, &notReady)
	require.ErrorIs(t, notReady.Err, ErrChecksum, "the failure is reported once, and a new download starts")

	require.Eventually(t, func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()

		return !l.fetching
	}, 10*time.Second, 10*time.Millisecond)
}

// A download that stops sending is given up after stall, not left to hang.
func TestDownloadStall(t *testing.T) {
	saved := stall
	stall = 100 * time.Millisecond

	t.Cleanup(func() { stall = saved })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("x"))

		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}

		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	// A deadline of its own ends the test even if the watchdog does not; the watchdog cancels, the deadline would
	// expire, so the error tells them apart (CodeRabbit on #59).
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	start := time.Now()
	f := file{name: "m", url: srv.URL, size: 100}
	err := download(ctx, srv.Client(), f, filepath.Join(t.TempDir(), "m"), nil)
	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(start), 2*time.Second)
}

// A server that has ended is not asked: the next Score starts another.
func TestScoreRestartsAnEndedServer(t *testing.T) {
	t.Parallel()

	srv := fakeServer(t, http.StatusOK, false)
	l, starts := readyLocal(t, srv)
	ended := make(chan struct{})
	close(ended)

	first := true
	l.start = func(context.Context, context.Context, string, string) (*child, error) {
		*starts++
		if first {
			first = false

			return &child{base: srv.URL, stop: func() {}, exited: ended}, nil
		}

		return &child{base: srv.URL, stop: func() {}, exited: make(chan struct{})}, nil
	}

	_, err := l.Score(t.Context(), "q", []string{"a"})
	require.ErrorContains(t, err, "llama-server stopped")

	scores, err := l.Score(t.Context(), "q", []string{"a"})
	require.NoError(t, err)
	assert.Equal(t, []float64{1}, scores)
	assert.Equal(t, 2, *starts)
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

	left, err := filepath.Glob(filepath.Join(dir, "bad*.part"))
	require.NoError(t, err)
	assert.Empty(t, left, "the partial download is removed")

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

// A server slower than scoreTimeout is an error, which the Run takes as "keep every post" (TestPickWhenTheScorerFails
// in internal/run).
func TestScoreTimesOut(t *testing.T) {
	saved := scoreTimeout
	scoreTimeout = 100 * time.Millisecond

	t.Cleanup(func() { scoreTimeout = saved })

	// The body is read first, so the server notices when the client gives up.
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	l, _ := readyLocal(t, srv)

	start := time.Now()
	_, err := l.Score(t.Context(), "q", []string{"a"})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
}
