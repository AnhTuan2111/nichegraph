// Package rerank scores texts against a question with a model running on the person's machine (issue #58): llama.cpp's
// llama-server with bge-reranker-v2-m3, both downloaded on first use and checked against pinned SHA-256 sums. QMD runs
// its local models through llama.cpp the same way (tobi/qmd, src/llm.ts); the choice of model is measured in
// docs/research/2026-12-05-local-models-for-search.md.
package rerank

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	agents "github.com/AnhTuan2111/nichegraph/internal/runtime"
)

const (
	// idle is how long the server stays up with nothing to score; QMD disposes its contexts after 5 minutes idle.
	idle = 5 * time.Minute
	// startTimeout bounds the server's start, loading the 636 MB model included.
	startTimeout = 2 * time.Minute
	// scoreTimeout bounds one request; a thread's posts are scored in one.
	scoreTimeout = 5 * time.Minute
	// contextSize and batchSize let one post pair of up to 2,048 tokens be scored, as measured.
	contextSize = "8192"
	batchSize   = "2048"
)

// ErrUnsupported says no llama.cpp build is pinned for this platform, so no post is scored.
var ErrUnsupported = errors.New("no local model for this platform")

// NotReadyError says the model or llama-server is still being downloaded; Done and Total are bytes.
type NotReadyError struct {
	Done, Total int64
	// Err is why the last download failed, if it did; the next Score tries again.
	Err error
}

func (e *NotReadyError) Error() string {
	if e.Err != nil {
		return "the local model could not be downloaded: " + e.Err.Error()
	}

	return fmt.Sprintf("the local model is downloading, %d of %d bytes", e.Done, e.Total)
}

func (e *NotReadyError) Unwrap() error { return e.Err }

// Local scores with llama-server on 127.0.0.1. The zero value is not usable; call New.
type Local struct {
	dir    string
	client *http.Client
	ctx    context.Context //nolint:containedctx // The app's lifetime: downloads and the server end with it.

	// start runs llama-server for as long as life lasts and returns its address once it answers within ctx; tests
	// replace it.
	start func(ctx, life context.Context, server, model string) (base string, stop func(), err error)

	mu       sync.Mutex
	fetching bool
	fetchErr error
	done     int64
	base     string
	stop     func()
	timer    *time.Timer
}

// New keeps the downloads in dir; ctx is the app's lifetime.
func New(ctx context.Context, dir string, client *http.Client) *Local {
	return &Local{dir: dir, client: client, ctx: ctx, start: startServer}
}

// paths are where the server program and the model live once downloaded.
func (l *Local) paths() (server, modelPath string, ok bool) {
	f, ok := platformServer()
	if !ok {
		return "", "", false
	}

	return filepath.Join(l.dir, serverDir, f.server), filepath.Join(l.dir, model.name), true
}

// ready says whether both files are in place.
func (l *Local) ready() bool {
	server, modelPath, ok := l.paths()
	if !ok {
		return false
	}

	for _, p := range []string{server, modelPath} {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}

	return true
}

// Score gives each text its score against the query, higher for closer, in the order given. While the files are
// downloading it starts the download if needed and returns a *NotReadyError.
func (l *Local) Score(ctx context.Context, query string, texts []string) ([]float64, error) {
	if _, ok := platformServer(); !ok {
		return nil, ErrUnsupported
	}

	if len(texts) == 0 {
		return nil, nil
	}

	if !l.ready() {
		return nil, l.fetch()
	}

	base, err := l.running(ctx)
	if err != nil {
		return nil, err
	}

	return l.rerank(ctx, base, query, texts)
}

// fetch starts the download once and reports how far it is.
func (l *Local) fetch() error {
	f, _ := platformServer()
	total := f.size + model.size

	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.fetching {
		last := l.fetchErr
		l.fetching, l.fetchErr, l.done = true, nil, 0

		go l.download(f)

		if last != nil {
			return &NotReadyError{Total: total, Err: last}
		}
	}

	return &NotReadyError{Done: l.done, Total: total}
}

// download fetches and unpacks the server, then fetches the model, skipping what is already there.
func (l *Local) download(f file) {
	progress := func(n int64) {
		l.mu.Lock()
		l.done += n
		l.mu.Unlock()
	}

	err := l.downloadServer(f, progress)
	if err == nil {
		err = l.downloadModel(progress)
	}

	l.mu.Lock()
	l.fetching, l.fetchErr = false, err
	l.mu.Unlock()
}

func (l *Local) downloadServer(f file, progress func(int64)) error {
	final := filepath.Join(l.dir, serverDir)
	if _, err := os.Stat(filepath.Join(final, f.server)); err == nil {
		progress(f.size)

		return nil
	}

	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return fmt.Errorf("creating %s: %w", l.dir, err)
	}

	archive := filepath.Join(l.dir, f.name)
	if err := download(l.ctx, l.client, f, archive, progress); err != nil {
		return err
	}

	defer func() { _ = os.Remove(archive) }()

	// The archive is unpacked beside the final folder and moved in whole, so a half-unpacked build is never run.
	staging := final + ".unpack"
	_ = os.RemoveAll(staging)

	if err := unpack(archive, staging); err != nil {
		_ = os.RemoveAll(staging)

		return err
	}

	defer func() { _ = os.RemoveAll(staging) }()

	_ = os.RemoveAll(final)

	if err := os.Rename(filepath.Join(staging, f.root), final); err != nil {
		return fmt.Errorf("keeping llama.cpp: %w", err)
	}

	return nil
}

func (l *Local) downloadModel(progress func(int64)) error {
	path := filepath.Join(l.dir, model.name)
	if _, err := os.Stat(path); err == nil {
		progress(model.size)

		return nil
	}

	return download(l.ctx, l.client, model, path, progress)
}

// running starts the server if it is not up and pushes back its idle stop.
func (l *Local) running(ctx context.Context) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.base == "" {
		server, modelPath, _ := l.paths()

		startCtx, cancel := context.WithTimeout(ctx, startTimeout)
		defer cancel()

		base, stop, err := l.start(startCtx, l.ctx, server, modelPath)
		if err != nil {
			return "", err
		}

		l.base, l.stop = base, stop
	}

	if l.timer != nil {
		l.timer.Stop()
	}

	l.timer = time.AfterFunc(idle, l.Close)

	return l.base, nil
}

// Close stops the server; the next Score starts it again.
func (l *Local) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}

	if l.stop != nil {
		l.stop()
	}

	l.base, l.stop = "", nil
}

// rerank asks the server for the scores: llama-server's /v1/rerank takes the query and the documents and returns a
// score by document index.
func (l *Local) rerank(ctx context.Context, base, query string, texts []string) ([]float64, error) {
	body, err := json.Marshal(map[string]any{"query": query, "documents": texts, "top_n": len(texts)})
	if err != nil {
		return nil, fmt.Errorf("encoding the rerank request: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, scoreTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/rerank", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("asking the local model: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := l.client.Do(req)
	if err != nil {
		l.Close() // a server that does not answer is started again next time

		return nil, fmt.Errorf("asking the local model: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("asking the local model: %s", resp.Status)
	}

	var out struct {
		Results []struct {
			Index int     `json:"index"`
			Score float64 `json:"relevance_score"`
		} `json:"results"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("reading the local model's scores: %w", err)
	}

	scores := make([]float64, len(texts))
	seen := make([]bool, len(texts))

	for _, r := range out.Results {
		if r.Index < 0 || r.Index >= len(texts) || seen[r.Index] {
			return nil, fmt.Errorf("the local model scored document %d of %d", r.Index, len(texts))
		}

		scores[r.Index], seen[r.Index] = r.Score, true
	}

	for i, ok := range seen {
		if !ok {
			return nil, fmt.Errorf("the local model left out document %d of %d", i, len(texts))
		}
	}

	return scores, nil
}

// startServer runs llama-server on a free port of 127.0.0.1, with no console window, until life ends, and waits for
// its /health.
func startServer(ctx, life context.Context, server, modelPath string) (string, func(), error) {
	port, err := freePort(ctx)
	if err != nil {
		return "", nil, err
	}

	cmd := exec.CommandContext(life, server, //nolint:gosec // The app's own download, checked by its SHA-256.
		"-m", modelPath, "--reranking", "--host", "127.0.0.1", "--port", strconv.Itoa(port),
		"-c", contextSize, "-b", batchSize, "-ub", batchSize, "--no-webui")
	agents.HideConsole(cmd)
	beforeStart(cmd)
	cmd.Dir = filepath.Dir(server)

	if err := cmd.Start(); err != nil {
		return "", nil, fmt.Errorf("starting llama-server: %w", err)
	}

	if err := bindToApp(cmd); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()

		return "", nil, err
	}

	exited := make(chan struct{})

	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	stop := func() {
		_ = cmd.Process.Kill()
		<-exited
	}

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if err := waitHealthy(ctx, base, exited); err != nil {
		stop()

		return "", nil, err
	}

	return base, stop, nil
}

// waitHealthy polls /health until the server answers 200, it exits, or ctx ends.
func waitHealthy(ctx context.Context, base string, exited <-chan struct{}) error {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
		if err != nil {
			return fmt.Errorf("checking llama-server: %w", err)
		}

		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("llama-server did not start: %w", ctx.Err())
		case <-exited:
			return errors.New("llama-server stopped as it started")
		case <-tick.C:
		}
	}
}

// freePort asks the system for a port no one listens on.
func freePort(ctx context.Context) (int, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("finding a free port: %w", err)
	}

	defer func() { _ = ln.Close() }()

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("finding a free port: not a TCP address")
	}

	return addr.Port, nil
}
