package configs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"
)

// Independently fixed, ordinary public-like DTO specimen. The synthetic
// module entries exist only in this isolated metadata unit fixture.
func TestQualSP214OrdinaryNativeSourceProjection(t *testing.T) {
	root := t.TempDir()
	node, proxy, scratch := filepath.Join(root, "node"), filepath.Join(root, "proxy"), filepath.Join(root, "scratch")
	require.NoError(t, os.MkdirAll(filepath.Join(node, "gasSchedules"), 0700))
	require.NoError(t, os.Mkdir(proxy, 0700))
	require.NoError(t, os.Mkdir(scratch, 0700))
	t.Setenv("TMPDIR", scratch)
	nodeFiles := map[string]string{
		"config.toml":                     "[GeneralSettings]\nChainParametersByEpoch = [{ EnableEpoch = 2, RoundDuration = 6000, RoundsPerEpoch = 12 }]\n",
		"economics.toml":                  "[FeeSettings]\nGasPerDataByte = \"17\"\nMinGasPrice = \"23\"\nGasPriceModifier = 0.25\n",
		"enableEpochs.toml":               "[GasSchedule]\nGasScheduleByEpochs = [{ StartEpoch = 2, FileName = \"gasScheduleV1.toml\" }]\n",
		"gasSchedules/gasScheduleV1.toml": "[BuiltInCost]\nESDTTransfer = 17\nESDTNFTMultiTransfer = 23\nESDTLocalMint = 29\n[BaseOperationCost]\nStorePerByte = 3\n",
	}
	proxyFiles := map[string]string{"config.toml": "[GeneralSettings]\nServerPort = 8123\nRequestTimeoutSec = 5\nBlockCacheDurationSec = 13\n"}
	for base, files := range map[string]map[string]string{node: nodeFiles, proxy: proxyFiles} {
		for name, body := range files {
			require.NoError(t, os.WriteFile(filepath.Join(base, name), []byte(body), 0600))
		}
	}
	pins := QualificationConfigManifest{
		Node:  QualificationConfigPin{Path: "github.com/multiversx/mx-chain-go", Version: "v1.0.0", Sum: "ordinary-node-specimen", TreeSum: "h1:yqcyYBQuYfJHtVT6nIMz1iVC/81L4f4bRG5+0/SfHiU="},
		Proxy: QualificationConfigPin{Path: "github.com/multiversx/mx-chain-proxy-go", Version: "v1.0.0", Sum: "ordinary-proxy-specimen", TreeSum: "h1:mgN27Bu2+mvNDCISBocfiT+Sah6bs4rpdJypzWdQob4="},
	}
	manifest, err := json.Marshal(pins)
	require.NoError(t, err)
	digest := digestBytes(manifest)
	info := &debug.BuildInfo{Deps: []*debug.Module{
		{Path: pins.Node.Path, Version: pins.Node.Version, Sum: pins.Node.Sum},
		{Path: pins.Proxy.Path, Version: pins.Proxy.Version, Sum: pins.Proxy.Sum},
	}}
	got, err := InspectQualificationNativeOrdinaryInputs(info, manifest, digest, node, proxy)
	require.NoError(t, err)
	identity, err := InspectQualificationConfigs(info, manifest, digest, node, proxy)
	require.NoError(t, err)
	require.Equal(t, identity, got.Trees)
	require.Equal(t, []OrdinaryChainPeriod{{EnableEpoch: 2, RoundDuration: 6000, RoundsPerEpoch: 12}}, got.ChainPeriods)
	require.Equal(t, OrdinaryFeeSource{GasPerDataByte: 17, MinGasPrice: 23, GasPriceModifier: 0.25}, got.Fees)
	require.Equal(t, []OrdinaryGasSource{{
		StartEpoch: 2, NameSHA256: digestBytes([]byte("gasScheduleV1.toml")), SourceSHA256: digestBytes([]byte(nodeFiles["gasSchedules/gasScheduleV1.toml"])),
		ESDTTransfer: 17, ESDTNFTMultiTransfer: 23, ESDTLocalMint: 29, StorePerByte: 3,
	}}, got.Schedules)
	require.Equal(t, OrdinaryProxySource{ServerPort: 8123, RequestTimeoutSec: 5, BlockCacheSec: 13}, got.Proxy)
	bodies := []string{nodeFiles["config.toml"], nodeFiles["economics.toml"], nodeFiles["enableEpochs.toml"], nodeFiles["gasSchedules/gasScheduleV1.toml"], proxyFiles["config.toml"]}
	roles := []string{"node-main", "node-economics", "node-epochs", "node-gas-schedule", "proxy-main"}
	require.Len(t, got.Members, len(bodies))
	for i, body := range bodies {
		require.Equal(t, OrdinaryNativeSourceMember{Role: roles[i], Ordinal: i, Size: len(body), SHA256: digestBytes([]byte(body))}, got.Members[i])
	}
	entries, err := os.ReadDir(scratch)
	require.NoError(t, err)
	require.Empty(t, entries)
	for base, files := range map[string]map[string]string{node: nodeFiles, proxy: proxyFiles} {
		for name, want := range files {
			actual, err := os.ReadFile(filepath.Join(base, name))
			require.NoError(t, err)
			require.Equal(t, want, string(actual))
		}
	}
}
