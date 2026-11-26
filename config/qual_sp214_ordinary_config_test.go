package config

import (
	"testing"

	"github.com/pelletier/go-toml"
	"github.com/stretchr/testify/require"
)

func TestQualSP214OrdinaryEmptyOverrideList(t *testing.T) {
	t.Parallel()

	got, err := NewOverrideConfigsHandler().ReadAll()
	require.NoError(t, err)
	require.Equal(t, OverrideConfigs{}, got)
}

func TestQualSP214OrdinaryLoggingConfigDTO(t *testing.T) {
	t.Parallel()

	const input = `
[config.logs]
log-file-life-span-in-mb = 8
log-file-life-span-in-sec = 60
log-file-prefix = "toy-report"
logs-path = "toy-logs"
`
	var got Config
	require.NoError(t, toml.Unmarshal([]byte(input), &got))
	require.Equal(t, 8, got.Config.Logs.LogFileLifeSpanInMB)
	require.Equal(t, 60, got.Config.Logs.LogFileLifeSpanInSec)
	require.Equal(t, "toy-report", got.Config.Logs.LogFilePrefix)
	require.Equal(t, "toy-logs", got.Config.Logs.LogsPath)

	encoded, err := toml.Marshal(got)
	require.NoError(t, err)
	var roundTrip Config
	require.NoError(t, toml.Unmarshal(encoded, &roundTrip))
	require.Equal(t, got.Config.Logs, roundTrip.Config.Logs)
}
