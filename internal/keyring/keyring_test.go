package keyring

import (
	"testing"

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
