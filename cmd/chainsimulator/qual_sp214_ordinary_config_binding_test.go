package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/multiversx/mx-chain-core-go/core"
	nodeConfig "github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/node/chainSimulator"
	"github.com/multiversx/mx-chain-simulator-go/config"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
)

// Exercise the exact loader shared by normal startup and the read-only
// binding command against ordinary fixture scalars and ordered display
// override entries. No simulator action, configuration fetch, or listener.
func TestQualSP214OrdinaryStartupBindingProjection(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("config", 0700))
	const main = `
[config.simulator]
num-of-shards = 3
rounds-per-epoch = 20
supernova-rounds-per-epoch = 200
round-duration-in-milliseconds = 6000
supernova-round-duration-in-milliseconds = 600
initial-round = 2
initial-nonce = 3
initial-epoch = 4
server-port = 8123
[config.blocks-generator]
auto-generate-blocks = true
block-time-in-milliseconds = 6000
[config.logs]
log-file-prefix = "sample-display"
`
	const first = `OverridableConfigTomlValues = [{ File = "display.toml", Path = "Label", Value = "first" }]`
	const second = `OverridableConfigTomlValues = [{ File = "display.toml", Path = "Label", Value = "second" }]`
	for name, body := range map[string]string{
		"config/config.toml": main, "config/nodeOverrideDefault.toml": first, "extra.toml": second,
	} {
		require.NoError(t, os.WriteFile(name, []byte(body), 0600))
	}
	wantMembers := make([]configInputIdentity, 0, 3)
	for i, body := range []string{main, first, second} {
		role := "node_override"
		if i == 0 {
			role = "main"
		}
		sum := sha256.Sum256([]byte(body))
		wantMembers = append(wantMembers, configInputIdentity{Role: role, Ordinal: i, Size: len(body), SHA256: hex.EncodeToString(sum[:])})
	}
	expected := ordinaryStartupProjection{
		NumOfShards: 2, RoundsPerEpoch: 20, SupernovaRoundsPerEpoch: 200,
		RoundDurationInMs: 6000, SupernovaRoundDurationInMs: 600,
		InitialRound: 2, InitialNonce: 3, InitialEpoch: 4, ServerPort: 8123,
		AutoGenerateBlocks: false, BlockTimeInMs: 6000, OverrideEntries: 2,
		SkipConfigsDownload: true,
	}

	app := newSimulatorApp()
	calls := 0
	check := func(ctx *cli.Context) error {
		calls++
		var observed []string
		inputs, err := loadSelectedStartupInputs(ctx, func(files []string) {
			observed = append([]string(nil), files...)
		})
		require.NoError(t, err)
		require.Equal(t, []string{nodeOverrideDefaultPath, "extra.toml"}, observed)
		require.Equal(t, wantMembers, inputs.members)
		projection := startupProjection(inputs)
		require.Equal(t, expected, projection)
		// The projected values are now actually consumed by normal startup.
		// Use the concrete upstream constructor DTO, not a duplicate DTO or
		// a native factory invocation. Independently fixed expected numbers
		// also establish that unrelated constructor inputs are untouched.
		native := chainSimulator.ArgsChainSimulator{PathToInitialConfig: "specimen", MinNodesPerShard: 5, MetaChainMinNodes: 7}
		projection.applyNativeStartupScalars(&native)
		require.Equal(t, chainSimulator.ArgsChainSimulator{
			PathToInitialConfig: "specimen", MinNodesPerShard: 5, MetaChainMinNodes: 7,
			NumOfShards: 2, RoundDurationInMillis: 6000, SupernovaRoundDurationInMillis: 600,
			RoundsPerEpoch:          core.OptionalUint64{HasValue: true, Value: 20},
			SupernovaRoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 200},
			InitialRound:            2, InitialNonce: 3, InitialEpoch: 4,
		}, native)
		require.Equal(t, config.BlocksGeneratorConfig{AutoGenerateBlocks: false, BlockTimeInMs: 6000}, projection.blocksGeneratorConfig())
		require.Equal(t, "sample-display", inputs.config.Config.Logs.LogFilePrefix)
		require.Equal(t, []nodeConfig.OverridableConfig{
			{File: "display.toml", Path: "Label", Value: "first"},
			{File: "display.toml", Path: "Label", Value: "second"},
		}, inputs.overrides.OverridableConfigTomlValues)
		require.Equal(t, filepath.Join("local", "node"), inputs.nodeConfigPath)
		require.Equal(t, filepath.Join("local", "proxy"), inputs.proxyConfigPath)
		return nil
	}
	args := []string{"simulator", "--node-override-config", "extra.toml",
		"--node-configs", filepath.Join("local", "node"), "--proxy-configs", filepath.Join("local", "proxy"),
		"--num-of-shards", "2", "--auto-generate-blocks=false", "--skip-configs-download"}
	app.Action = check
	require.NoError(t, app.Run(args))
	require.Equal(t, 1, calls)

	// The metadata command receives a child context. The ordinary explicit
	// startup settings must retain identical interpretation in that context.
	app = newSimulatorApp()
	app.Commands = append(app.Commands, cli.Command{Name: "ordinary-check", Action: check})
	require.NoError(t, app.Run(append(append([]string(nil), args...), "ordinary-check")))
	require.Equal(t, 2, calls)
}
