package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/multiversx/mx-chain-simulator-go/pkg/proxy/configs"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
)

// Exercise the actual registered CLI actions and real compiled dependency
// identity. The small ordinary specimen trees are intentionally not a selected
// runtime configuration, qualification oracle or node/proxy launch input.
func TestQualSP214OrdinaryBindingCommandsReadLocalSpecimen(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll("node/gasSchedules", 0700))
	for _, dir := range []string{"config", "proxy"} {
		require.NoError(t, os.Mkdir(dir, 0700))
	}
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "scratch"))
	require.NoError(t, os.Mkdir(os.Getenv("TMPDIR"), 0700))

	const main = "[config.simulator]\nnum-of-shards = 3\nserver-port = 8123\n"
	const override = "# ordinary display specimen\n"
	const nodeMain = "[GeneralSettings]\nChainParametersByEpoch = [{ EnableEpoch = 2, RoundDuration = 6000, RoundsPerEpoch = 12 }]\n"
	const economics = "[FeeSettings]\nGasPerDataByte = \"17\"\nMinGasPrice = \"23\"\nGasPriceModifier = 0.25\n"
	const epochs = "[GasSchedule]\nGasScheduleByEpochs = [{ StartEpoch = 2, FileName = \"gasScheduleV1.toml\" }]\n"
	const schedule = "[BuiltInCost]\nESDTTransfer = 17\nESDTNFTMultiTransfer = 23\nESDTLocalMint = 29\n[BaseOperationCost]\nStorePerByte = 3\n"
	const proxyMain = "[GeneralSettings]\nServerPort = 8123\nRequestTimeoutSec = 5\nBlockCacheDurationSec = 13\n"
	for name, body := range map[string]string{
		"config/config.toml":                   main,
		"config/nodeOverrideDefault.toml":      override,
		"node/config.toml":                     nodeMain,
		"node/economics.toml":                  economics,
		"node/enableEpochs.toml":               epochs,
		"node/gasSchedules/gasScheduleV1.toml": schedule,
		"proxy/config.toml":                    proxyMain,
	} {
		require.NoError(t, os.WriteFile(name, []byte(body), 0600))
	}

	// Use the actual linked identities, not an injected or invented build
	// descriptor. The ordinary suite uses the versioned distributed lock.
	info, ok := debug.ReadBuildInfo()
	require.True(t, ok)
	pin := func(path, tree string) configs.QualificationConfigPin {
		var result configs.QualificationConfigPin
		for _, module := range info.Deps {
			if module.Path != path {
				continue
			}
			require.Empty(t, result)
			if module.Replace != nil {
				module = module.Replace
			}
			result = configs.QualificationConfigPin{Path: module.Path, Version: module.Version, Sum: module.Sum, TreeSum: tree}
		}
		require.NotEmpty(t, result.Path)
		require.NotEmpty(t, result.Version)
		require.NotEmpty(t, result.Sum)
		return result
	}
	manifest := configs.QualificationConfigManifest{
		Node:  pin("github.com/multiversx/mx-chain-go", "h1:yqcyYBQuYfJHtVT6nIMz1iVC/81L4f4bRG5+0/SfHiU="),
		Proxy: pin("github.com/multiversx/mx-chain-proxy-go", "h1:mgN27Bu2+mvNDCISBocfiT+Sah6bs4rpdJypzWdQob4="),
	}
	raw, err := json.Marshal(manifest)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile("manifest.json", raw, 0600))
	sum := func(body []byte) string {
		digest := sha256.Sum256(body)
		return hex.EncodeToString(digest[:])
	}
	digest := sum(raw)
	treeReceipt := func(p configs.QualificationConfigPin, count int) configs.QualificationConfigTreeReceipt {
		return configs.QualificationConfigTreeReceipt{ModulePathSHA256: sum([]byte(p.Path)), ModuleVersion: p.Version,
			ModuleSum: p.Sum, TreeSum: p.TreeSum, FileCount: count}
	}
	wantTrees := configs.QualificationConfigInspection{ManifestSHA256: digest, Node: treeReceipt(manifest.Node, 4), Proxy: treeReceipt(manifest.Proxy, 1)}
	wantMembers := []configInputIdentity{
		{Role: "main", Ordinal: 0, Size: len(main), SHA256: sum([]byte(main))},
		{Role: "node_override", Ordinal: 1, Size: len(override), SHA256: sum([]byte(override))},
	}
	wantProjection := ordinaryStartupProjection{NumOfShards: 2, ServerPort: 8124, SkipConfigsDownload: true}
	var buffer bytes.Buffer
	run := func(name, nodeDir string) error {
		buffer.Reset()
		app := newSimulatorApp()
		app.Writer = &buffer
		app.Action = func(*cli.Context) error {
			t.Fatal("ordinary metadata commands must not invoke normal startup")
			return nil
		}
		return app.Run([]string{"simulator", "--node-configs", nodeDir, "--proxy-configs", "proxy",
			"--num-of-shards", "2", "--server-port", "8124", "--skip-configs-download", name,
			"--manifest", "manifest.json", "--manifest-sha256", digest})
	}

	require.NoError(t, run("qualification-config-binding", "node"))
	var configReport qualificationConfigBindingReport
	require.NoError(t, json.Unmarshal(buffer.Bytes(), &configReport))
	require.Equal(t, qualificationConfigBindingReport{Scope: qualificationConfigBindingScope, Trees: wantTrees,
		Members: wantMembers, Projection: wantProjection}, configReport)

	require.NoError(t, run("qualification-native-ordinary-inputs", "node"))
	var nativeReport qualificationNativeOrdinaryReport
	require.NoError(t, json.Unmarshal(buffer.Bytes(), &nativeReport))
	nativeMembers := make([]configs.OrdinaryNativeSourceMember, 0, 5)
	for i, entry := range []struct{ role, body string }{
		{"node-main", nodeMain}, {"node-economics", economics}, {"node-epochs", epochs},
		{"node-gas-schedule", schedule}, {"proxy-main", proxyMain},
	} {
		nativeMembers = append(nativeMembers, configs.OrdinaryNativeSourceMember{Role: entry.role, Ordinal: i,
			Size: len(entry.body), SHA256: sum([]byte(entry.body))})
	}
	require.Equal(t, qualificationNativeOrdinaryReport{Scope: qualificationNativeOrdinaryScope, Members: wantMembers,
		Projection: wantProjection, Native: configs.QualificationNativeOrdinaryInspection{
			Trees: wantTrees, Members: nativeMembers,
			ChainPeriods: []configs.OrdinaryChainPeriod{{EnableEpoch: 2, RoundDuration: 6000, RoundsPerEpoch: 12}},
			Fees:         configs.OrdinaryFeeSource{GasPerDataByte: 17, MinGasPrice: 23, GasPriceModifier: 0.25},
			Schedules: []configs.OrdinaryGasSource{{StartEpoch: 2, NameSHA256: sum([]byte("gasScheduleV1.toml")),
				SourceSHA256: sum([]byte(schedule)), ESDTTransfer: 17, ESDTNFTMultiTransfer: 23, ESDTLocalMint: 29, StorePerByte: 3}},
			Proxy: configs.OrdinaryProxySource{ServerPort: 8123, RequestTimeoutSec: 5, BlockCacheSec: 13},
		}}, nativeReport)
	require.NotContains(t, buffer.String(), "ordinary display specimen")
	require.NotContains(t, buffer.String(), os.Getenv("TMPDIR"))

	// Genuine unavailable input tree: no output from either ordinary command.
	for _, entry := range []struct{ name, message string }{
		{"qualification-config-binding", "cannot bind pinned qualification configuration trees"},
		{"qualification-native-ordinary-inputs", "cannot load pinned ordinary native source inputs"},
	} {
		var refusal error
		require.NotPanics(t, func() { refusal = run(entry.name, "unavailable") })
		require.ErrorContains(t, refusal, entry.message)
		require.Empty(t, buffer.String())
	}
	scratch, err := os.ReadDir(os.Getenv("TMPDIR"))
	require.NoError(t, err)
	require.Empty(t, scratch)
}
