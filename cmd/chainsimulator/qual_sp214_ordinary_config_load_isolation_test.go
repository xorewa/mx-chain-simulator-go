package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/multiversx/mx-chain-simulator-go/config"
	"github.com/stretchr/testify/require"
)

// Two independent local configuration reads must not carry display values
// from one file into another. No simulator process or service is started.
func TestQualSP214OrdinaryConfigLoadIsolation(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	firstFile := filepath.Join(dir, "first.toml")
	secondFile := filepath.Join(dir, "second.toml")
	require.NoError(t, os.WriteFile(firstFile, []byte("[config.logs]\nlog-file-prefix = \"first-report\"\n"), 0600))
	require.NoError(t, os.WriteFile(secondFile, []byte("[config.logs]\nlogs-path = \"second-report\"\n"), 0600))

	var wantFirst, wantSecond config.Config
	wantFirst.Config.Logs.LogFilePrefix = "first-report"
	wantSecond.Config.Logs.LogsPath = "second-report"

	first, err := loadMainConfig(firstFile)
	require.NoError(t, err)
	second, err := loadMainConfig(secondFile)
	require.NoError(t, err)
	require.Equal(t, wantFirst, first)
	require.Equal(t, wantSecond, second)

	again, err := loadMainConfig(firstFile)
	require.NoError(t, err)
	require.Equal(t, wantFirst, again)
}
