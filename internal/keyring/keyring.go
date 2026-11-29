// Package keyring keeps the person's secrets, such as the Gemini API key, in the operating system's keyring: Windows
// Credential Manager, the macOS Keychain or the Secret Service on Linux (issue #4, "The key"). It wraps
// zalando/go-keyring with a timeout, as gh's internal/keyring does (cli/cli at aec3808), because the Secret Service can
// hang waiting for a prompt nobody answers. Secrets never go into the SQLite file.
package keyring

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

// service is the name every secret of NicheGraph is filed under.
const service = "nichegraph"

// timeout bounds each call, as gh bounds its own.
const timeout = 60 * time.Second

// writes keeps Set and Delete in the order they were asked: a call that timed out still finishes in its goroutine, and
// holding the lock there makes a later Set wait for it rather than be overwritten by it (CodeRabbit on #26).
var writes sync.Mutex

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
	v, err := within(func() (string, error) { return keyring.Get(service, name) })
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}

	return v, err
}

// Set implements Keyring.
func (System) Set(name, secret string) error {
	_, err := within(func() (string, error) {
		writes.Lock()
		defer writes.Unlock()

		return "", keyring.Set(service, name, secret)
	})

	return err
}

// Delete implements Keyring; deleting a secret that is not kept is not an error.
func (System) Delete(name string) error {
	_, err := within(func() (string, error) {
		writes.Lock()
		defer writes.Unlock()

		return "", keyring.Delete(service, name)
	})
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}

	return err
}

func within(f func() (string, error)) (string, error) {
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
