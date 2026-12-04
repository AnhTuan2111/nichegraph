// Package rerank scores texts against a question with a model running on the person's machine (issue #58): llama.cpp's
// llama-server with bge-reranker-v2-m3, both downloaded on first use and checked against pinned SHA-256 sums. QMD runs
// its local models through llama.cpp the same way (tobi/qmd, src/llm.ts); the choice of model is measured in
// docs/research/2026-12-05-local-models-for-search.md.
package rerank

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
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
	// contextSize and batchSize let one post pair of up to 2,048 tokens be scored, as measured.
	contextSize = "8192"
	batchSize   = "2048"
)

// scoreTimeout bounds one request; a thread's posts are scored in one.
var scoreTimeout = 5 * time.Minute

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

	// start runs llama-server for as long as life lasts and returns it once it answers within ctx; tests replace it.
	start func(ctx, life context.Context, server, model string) (*child, error)

	mu       sync.Mutex
	fetching bool
	fetchErr error
	done     int64
	server   *child
	timer    *time.Timer
	// gen counts the servers started and the idle timers set, so a stale timer or a request that failed on an earlier
	// server never stops the current one (CodeRabbit on #59).
	gen      int
	timerGen int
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

	server, gen, err := l.running(ctx)
	if err != nil {
		return nil, err
	}

	// The address is trusted only while the process that answered on it lives: once it ends, another program may
	// listen there (CodeRabbit on #59).
	select {
	case <-server.exited:
		l.closeGen(gen)

		return nil, errors.New("llama-server stopped")
	default:
	}

	scores, err := l.rerank(ctx, server.base, query, texts)
	if err != nil {
		l.closeGen(gen) // a server that does not answer is started again next time
	}

	return scores, err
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
	// A new folder of a random name, created for this unpack alone (CodeRabbit on #59).
	staging, err := os.MkdirTemp(l.dir, serverDir+".*.unpack")
	if err != nil {
		return fmt.Errorf("unpacking llama.cpp: %w", err)
	}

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

// running starts the server if it is not up and pushes back its idle stop; it returns the server and its generation.
func (l *Local) running(ctx context.Context) (*child, int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.server == nil {
		server, modelPath, _ := l.paths()

		startCtx, cancel := context.WithTimeout(ctx, startTimeout)
		defer cancel()

		started, err := l.start(startCtx, l.ctx, server, modelPath)
		if err != nil {
			return nil, 0, err
		}

		l.gen++
		l.server = started
	}

	if l.timer != nil {
		l.timer.Stop()
	}

	l.timerGen++
	set := l.timerGen
	l.timer = time.AfterFunc(idle, func() {
		l.mu.Lock()
		defer l.mu.Unlock()

		if set == l.timerGen {
			l.closeLocked()
		}
	})

	return l.server, l.gen, nil
}

// closeGen stops the server if it is still the one of generation gen.
func (l *Local) closeGen(gen int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if gen == l.gen {
		l.closeLocked()
	}
}

// Close stops the server; the next Score starts it again.
func (l *Local) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.closeLocked()
}

func (l *Local) closeLocked() {
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}

	if l.server != nil {
		l.server.stop()
	}

	l.server = nil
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

// child is a llama-server the app started: its address, how to stop it, and a channel closed when it has ended.
type child struct {
	base   string
	stop   func()
	exited <-chan struct{}
}

// startServer runs llama-server on a free port of 127.0.0.1, with no console window, until life ends, and waits until
// it answers. The server is named with a random alias, and only an answer that lists that alias counts: a port freed
// for it may be taken by another program before it binds (CodeRabbit on #59).
func startServer(ctx, life context.Context, server, modelPath string) (*child, error) {
	port, err := freePort(ctx)
	if err != nil {
		return nil, err
	}

	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("naming llama-server: %w", err)
	}

	alias := hex.EncodeToString(secret)

	cmd := exec.CommandContext(life, server, //nolint:gosec // The app's own download, checked by its SHA-256.
		"-m", modelPath, "--reranking", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--alias", alias,
		"-c", contextSize, "-b", batchSize, "-ub", batchSize, "--no-webui")
	agents.HideConsole(cmd)
	beforeStart(cmd)
	cmd.Dir = filepath.Dir(server)

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting llama-server: %w", err)
	}

	release, err := bindToApp(cmd)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()

		return nil, err
	}

	exited := make(chan struct{})

	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	stop := func() {
		_ = cmd.Process.Kill()
		<-exited
		release()
	}

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if err := waitReady(ctx, base, alias, exited); err != nil {
		stop()

		return nil, err
	}

	return &child{base: base, stop: stop, exited: exited}, nil
}

// waitReady polls /v1/models until the server lists the alias it was started with, it exits, or ctx ends.
func waitReady(ctx context.Context, base, alias string, exited <-chan struct{}) error {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()

	for {
		if listsAlias(ctx, base, alias) {
			select {
			case <-exited: // the answer came from another program on the port
			default:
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

// listsAlias says whether the server on base lists the model alias given.
func listsAlias(ctx context.Context, base, alias string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/models", nil)
	if err != nil {
		return false
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}

	defer func() { _ = resp.Body.Close() }()

	var models struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}

	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&models) != nil {
		return false
	}

	for _, m := range models.Data {
		if m.ID == alias {
			return true
		}
	}

	return false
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
