package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQualSP214OrdinaryMainConfigLoader(t *testing.T) {
	t.Parallel()

	// Only local report formatting values; no simulator or listener is started.
	const contents = `
[config.logs]
log-file-life-span-in-mb = 12
log-file-life-span-in-sec = 90
log-file-prefix = "sample-report"
logs-path = "sample-logs"
`
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0600))

	got, err := loadMainConfig(path)
	require.NoError(t, err)
	require.Equal(t, 12, got.Config.Logs.LogFileLifeSpanInMB)
	require.Equal(t, 90, got.Config.Logs.LogFileLifeSpanInSec)
	require.Equal(t, "sample-report", got.Config.Logs.LogFilePrefix)
	require.Equal(t, "sample-logs", got.Config.Logs.LogsPath)
}
