// Package keyring keeps the person's secrets, such as the Gemini API key, in the operating system's keyring: Windows
// Credential Manager, the macOS Keychain or the Secret Service on Linux (issue #4, "The key"). It wraps
// zalando/go-keyring with a timeout, as gh's internal/keyring does (cli/cli at aec3808), because the Secret Service can
// hang waiting for a prompt nobody answers. Secrets never go into the SQLite file.
package keyring

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zalando/go-keyring"
)

// service is the name every secret of NicheGraph is filed under.
const service = "nichegraph"

// timeout bounds each call, as gh bounds its own; tests shorten it.
var timeout = 60 * time.Second

// writes keeps Set and Delete in order (CodeRabbit on #26). A call that timed out keeps running in its goroutine: if it
// is already writing, it holds the lock, so a later write waits for it and lands after it; if it is still waiting for
// the lock, it finds itself abandoned when it gets it and writes nothing.
var writes sync.Mutex

// skipped counts the writes dropped because their caller had given up, for the tests.
var skipped atomic.Int64

// errAbandoned is what an abandoned write returns to nobody.
var errAbandoned = errors.New("abandoned after the timeout")

// ErrNotFound is returned by Get when no secret of that name is kept.
var ErrNotFound = errors.New("no secret of that name in the keyring")

// Keyring reads and writes named secrets.
type Keyring interface {
	Get(name string) (string, error)
	Set(name, secret string) error
	Delete(name string) error
}

// System is the operating system's keyring.
type System struct{}

// Get implements Keyring.
func (System) Get(name string) (string, error) {
	v, err := within(func() (string, error) { return keyring.Get(service, name) }, nil)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}

	return v, err
}

// Set implements Keyring.
func (System) Set(name, secret string) error {
	return write(func() error { return keyring.Set(service, name, secret) })
}

// Delete implements Keyring; deleting a secret that is not kept is not an error.
func (System) Delete(name string) error {
	err := write(func() error { return keyring.Delete(service, name) })
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}

	return err
}

// write runs op under the writes lock unless its caller has already given up.
func write(op func() error) error {
	var abandoned atomic.Bool

	_, err := within(func() (string, error) {
		writes.Lock()
		defer writes.Unlock()

		if abandoned.Load() {
			skipped.Add(1)

			return "", errAbandoned
		}

		return "", op()
	}, func() { abandoned.Store(true) })

	return err
}

// within runs f in a goroutine and waits for it at most timeout; onTimeout, if given, runs when it gives up.
func within(f func() (string, error), onTimeout func()) (string, error) {
	type result struct {
		v   string
		err error
	}

	ch := make(chan result, 1)

	go func() {
		v, err := f()
		ch <- result{v, err}
	}()

	select {
	case r := <-ch:
		if r.err != nil && !errors.Is(r.err, keyring.ErrNotFound) {
			return "", fmt.Errorf("the system keyring: %w", r.err)
		}

		return r.v, r.err
	case <-time.After(timeout):
		if onTimeout != nil {
			onTimeout()
		}

		return "", errors.New("the system keyring did not answer in time")
	}
}

// Memory keeps secrets in memory, for tests.
type Memory map[string]string

// Get implements Keyring.
func (m Memory) Get(name string) (string, error) {
	v, ok := m[name]
	if !ok {
		return "", ErrNotFound
	}

	return v, nil
}

// Set implements Keyring.
func (m Memory) Set(name, secret string) error {
	m[name] = secret

	return nil
}

// Delete implements Keyring.
func (m Memory) Delete(name string) error {
	delete(m, name)

	return nil
}
