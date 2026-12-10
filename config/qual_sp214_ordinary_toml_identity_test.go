package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// The ordinary decoder must not publish a completed input identity for a
// document it could not read as TOML.
func TestQualSP214OrdinaryTOMLIdentityReadFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "display.toml")
	require.NoError(t, os.WriteFile(path, []byte("label = \"ordinary\"\n"), 0600))
	var dst struct{ Label string }
	identity, err := LoadTOMLWithIdentity(&dst, path)
	require.NoError(t, err)
	require.NotEmpty(t, identity)
	require.Equal(t, "ordinary", dst.Label)
	bad := []byte("label = [\n")
	require.NoError(t, os.WriteFile(path, bad, 0600))
	before := dst
	identity, err = LoadTOMLWithIdentity(&dst, path)
	require.EqualError(t, err, "(2, 1): unterminated array")
	require.Empty(t, identity)
	require.Equal(t, before, dst)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, bad, after)
}
