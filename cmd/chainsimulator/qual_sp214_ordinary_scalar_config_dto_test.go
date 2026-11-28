package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/multiversx/mx-chain-simulator-go/config"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
)

func TestQualSP214OrdinaryScalarConfigDTO(t *testing.T) {
	const contents = `
[config.simulator]
num-of-shards = 3
rounds-per-epoch = 20
supernova-rounds-per-epoch = 200
round-duration-in-milliseconds = 6000
supernova-round-duration-in-milliseconds = 600
initial-round = 0
initial-nonce = 0
initial-epoch = 0
server-port = 8123
[config.blocks-generator]
auto-generate-blocks = true
block-time-in-milliseconds = 6000
[config.logs]
log-file-prefix = "ordinary-label"
`
	path := filepath.Join(t.TempDir(), "scalar.toml")
	require.NoError(t, os.WriteFile(path, []byte(contents), 0600))
	loaded, err := loadMainConfig(path)
	require.NoError(t, err)

	// Synthetic scalar DTO values only; no app action or service is started.
	var base config.Config
	base.Config.Simulator.NumOfShards = 3
	base.Config.Simulator.RoundsPerEpoch = 20
	base.Config.Simulator.SupernovaRoundsPerEpoch = 200
	base.Config.Simulator.RoundDurationInMs = 6000
	base.Config.Simulator.SupernovaRoundDurationInMs = 600
	base.Config.Simulator.ServerPort = 8123
	base.Config.BlocksGenerator.AutoGenerateBlocks = true
	base.Config.BlocksGenerator.BlockTimeInMs = 6000
	base.Config.Logs.LogFilePrefix = "ordinary-label"
	require.Equal(t, base, loaded)

	updated := base
	updated.Config.Simulator.NumOfShards = 2
	updated.Config.Simulator.RoundsPerEpoch = 25
	updated.Config.Simulator.SupernovaRoundsPerEpoch = 250
	updated.Config.Simulator.RoundDurationInMs = 6100
	updated.Config.Simulator.SupernovaRoundDurationInMs = 650
	updated.Config.Simulator.InitialRound = 1
	updated.Config.Simulator.InitialNonce = 2
	updated.Config.Simulator.InitialEpoch = 3
	updated.Config.BlocksGenerator.AutoGenerateBlocks = false
	updated.Config.BlocksGenerator.BlockTimeInMs = 6200

	for _, tc := range []struct {
		name string
		args []string
		want config.Config
	}{
		{"unset preserves file fields", nil, base},
		{"explicit fields replace only their DTO values", []string{
			"--num-of-shards", "2", "--rounds-per-epoch", "25", "--supernova-rounds-per-epoch", "250",
			"--round-duration", "6100", "--supernova-round-duration", "650",
			"--initial-round", "1", "--initial-nonce", "2", "--initial-epoch", "3",
			"--auto-generate-blocks=false", "--block-time-in-milliseconds", "6200",
		}, updated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := flag.NewFlagSet("ordinary-scalar-dto", flag.ContinueOnError)
			for _, f := range []cli.Flag{
				numOfShards, roundsPerEpoch, supernovaRoundsPerEpoch, roundDurationInMs,
				supernovaRoundDurationInMs, initialRound, initialNonce, initialEpoch,
				autoGenerateBlocks, blockTimeInMs, serverPort,
			} {
				f.Apply(set)
			}
			require.NoError(t, set.Parse(tc.args))
			got := loaded
			applyFlags(cli.NewContext(cli.NewApp(), set, nil), &got)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestQualSP214OrdinaryConfigIdentitySchema(t *testing.T) {
	// The default-only invocation is a local identity report, not a runtime configuration.
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("config", 0700))
	mainBytes := []byte("[config.logs]\nlog-file-prefix = \"ordinary-label\"\n")
	overrideBytes := []byte("# ordinary display fixture\nOverridableConfigTomlValues = [{ File = \"display.toml\", Path = \"Label\", Value = \"sample\" }]\n")
	require.NoError(t, os.WriteFile("config/config.toml", mainBytes, 0600))
	require.NoError(t, os.WriteFile("config/nodeOverrideDefault.toml", overrideBytes, 0600))

	app := newSimulatorApp()
	var output bytes.Buffer
	app.Writer = &output
	app.Action = func(_ *cli.Context) error {
		t.Fatal("identity reporting must not launch a service")
		return nil
	}
	require.NoError(t, app.Run([]string{"simulator", "config-identities"}))

	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(output.Bytes(), &fields))
	require.Len(t, fields, 2)
	require.Contains(t, fields, "scope")
	require.Contains(t, fields, "members")
	var members []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(fields["members"], &members))
	require.Len(t, members, 2)
	for _, member := range members {
		require.Len(t, member, 4)
		for _, key := range []string{"role", "ordinal", "size", "sha256"} {
			require.Contains(t, member, key)
		}
	}
	var got configInputIdentityReport
	require.NoError(t, json.Unmarshal(output.Bytes(), &got))
	mainSum, overrideSum := sha256.Sum256(mainBytes), sha256.Sum256(overrideBytes)
	require.Equal(t, configInputIdentityReport{
		Scope: "selected local simulator configuration inputs; not effective runtime configuration",
		Members: []configInputIdentity{
			{Role: "main", Ordinal: 0, Size: len(mainBytes), SHA256: hex.EncodeToString(mainSum[:])},
			{Role: "node_override", Ordinal: 1, Size: len(overrideBytes), SHA256: hex.EncodeToString(overrideSum[:])},
		},
	}, got)
	require.NotContains(t, output.String(), "ordinary-label")
}
