package keyring

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
)

// System over go-keyring's in-memory provider: a missing secret is ErrNotFound, and deleting one twice is no error.
func TestSystem(t *testing.T) { //nolint:paralleltest // MockInit swaps go-keyring's global provider.
	keyring.MockInit()

	var k System

	_, err := k.Get("gemini-api")
	require.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, k.Set("gemini-api", "AIza-test"))

	got, err := k.Get("gemini-api")
	require.NoError(t, err)
	assert.Equal(t, "AIza-test", got)

	require.NoError(t, k.Delete("gemini-api"))
	require.NoError(t, k.Delete("gemini-api"))

	_, err = k.Get("gemini-api")
	require.ErrorIs(t, err, ErrNotFound)
}

// A write that times out while another holds the lock writes nothing when it gets the lock, so it cannot overwrite a
// later write that succeeded (CodeRabbit on #26).
func TestAbandonedWriteDoesNotOverwriteALaterOne(t *testing.T) { //nolint:paralleltest // Shares the package's lock.
	saved := timeout
	timeout = 50 * time.Millisecond

	t.Cleanup(func() { timeout = saved })

	var (
		mu     sync.Mutex
		landed []string
	)

	record := func(v string) func() error {
		return func() error {
			mu.Lock()
			defer mu.Unlock()

			landed = append(landed, v)

			return nil
		}
	}

	before := skipped.Load()

	writes.Lock()
	require.Error(t, write(record("A")))
	writes.Unlock()

	require.NoError(t, write(record("B")))
	require.Eventually(t, func() bool { return skipped.Load() == before+1 }, time.Second, 5*time.Millisecond)

	mu.Lock()
	defer mu.Unlock()

	assert.Equal(t, []string{"B"}, landed)
}
