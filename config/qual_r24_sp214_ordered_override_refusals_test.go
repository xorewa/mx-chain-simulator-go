package config

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
)

// Ordinary display specimens, not a selected runtime configuration. The
// installed loader must return the ordered identities only for a complete
// read of the input list, never the prefix of an incomplete load.
func TestQualR24SP214OrderedOverrideRefusalIsAtomic(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.toml")
	second := filepath.Join(dir, "second.toml")
	one := []byte("OverridableConfigTomlValues = [{ File = \"display.toml\", Path = \"Label\", Value = \"first\" }]\n")
	two := []byte("OverridableConfigTomlValues = [{ File = \"display.toml\", Path = \"Label\", Value = \"second\" }]\n")
	require.NoError(t, os.WriteFile(first, one, 0600))
	require.NoError(t, os.WriteFile(second, two, 0600))
	handler := NewOverrideConfigsHandler()
	id := func(raw []byte) TOMLFileIdentity {
		sum := sha256.Sum256(raw)
		return TOMLFileIdentity{Size: len(raw), SHA256: hex.EncodeToString(sum[:])}
	}
	checkBytes := func(path string, want []byte) {
		t.Helper()
		actual, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, want, actual)
	}
	control := func() {
		t.Helper()
		got, identities, err := handler.ReadAllWithIdentities(first, second)
		require.NoError(t, err)
		require.Equal(t, OverrideConfigs{OverridableConfigTomlValues: []config.OverridableConfig{
			{File: "display.toml", Path: "Label", Value: "first"},
			{File: "display.toml", Path: "Label", Value: "second"},
		}}, got)
		require.Equal(t, []TOMLFileIdentity{id(one), id(two)}, identities)
		checkBytes(first, one)
		checkBytes(second, two)
	}
	control()

	bad := []byte("OverridableConfigTomlValues = [\n")
	require.NoError(t, os.WriteFile(second, bad, 0600))
	merged, identities, err := handler.ReadAllWithIdentities(first, second)
	require.EqualError(t, err, "(2, 1): unterminated array")
	require.Equal(t, OverrideConfigs{}, merged)
	require.Nil(t, identities)
	checkBytes(first, one)
	checkBytes(second, bad)
	require.NoError(t, os.WriteFile(second, two, 0600))
	control()

	require.NoError(t, os.Remove(second))
	merged, identities, err = handler.ReadAllWithIdentities(first, second)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Equal(t, OverrideConfigs{}, merged)
	require.Nil(t, identities)
	checkBytes(first, one)
	require.NoFileExists(t, second)
	require.NoError(t, os.WriteFile(second, two, 0600))
	control()
}
