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
	require.NoError(t, os.WriteFile(path, []byte("label = [\n"), 0600))
	var dst struct{ Label string }
	identity, err := LoadTOMLWithIdentity(&dst, path)
	require.Error(t, err)
	require.Empty(t, identity)
}
