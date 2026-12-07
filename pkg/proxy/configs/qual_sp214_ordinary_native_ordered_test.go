package configs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"
)

// An ordinary detached two-period/two-schedule specimen exercises ordered
// native source projection; no actual candidate selection or startup occurs.
func TestQualSP214OrdinaryNativeOrderedSourceRevisions(t *testing.T) {
	root := t.TempDir()
	node, proxy, scratch := filepath.Join(root, "node"), filepath.Join(root, "proxy"), filepath.Join(root, "scratch")
	require.NoError(t, os.MkdirAll(filepath.Join(node, "gasSchedules"), 0700))
	require.NoError(t, os.Mkdir(proxy, 0700))
	require.NoError(t, os.Mkdir(scratch, 0700))
	t.Setenv("TMPDIR", scratch)
	nodeFiles, proxyFiles := ordinaryNativeFixtureFiles()
	nodeFiles["config.toml"] = "[GeneralSettings]\nChainParametersByEpoch = [{ EnableEpoch = 1, RoundDuration = 6000, RoundsPerEpoch = 12 }, { EnableEpoch = 3, RoundDuration = 5000, RoundsPerEpoch = 18 }]\n"
	nodeFiles["enableEpochs.toml"] = "[GasSchedule]\nGasScheduleByEpochs = [{ StartEpoch = 1, FileName = \"gasScheduleV1.toml\" }, { StartEpoch = 3, FileName = \"gasScheduleV2.toml\" }]\n"
	nodeFiles["gasSchedules/gasScheduleV2.toml"] = "[BuiltInCost]\nESDTTransfer = 31\nESDTNFTMultiTransfer = 37\nESDTLocalMint = 41\n[BaseOperationCost]\nStorePerByte = 5\n"

	for base, files := range map[string]map[string]string{node: nodeFiles, proxy: proxyFiles} {
		for name, body := range files {
			require.NoError(t, os.WriteFile(filepath.Join(base, name), []byte(body), 0600))
		}
	}
	// Independent pre-run SHA-256 tree and member commitments, not generated
	// from the adapter result. These module labels identify the local unit
	// specimen only, and are never used for an actual selected module.
	pins := QualificationConfigManifest{
		Node:  QualificationConfigPin{Path: "github.com/multiversx/mx-chain-go", Version: "v1.0.0", Sum: "ordinary-node-specimen", TreeSum: "h1:a/IFiIP2y0/oPaGw34wfeDTGSd1qptnRV9sIj/aGcak="},
		Proxy: QualificationConfigPin{Path: "github.com/multiversx/mx-chain-proxy-go", Version: "v1.0.0", Sum: "ordinary-proxy-specimen", TreeSum: "h1:mgN27Bu2+mvNDCISBocfiT+Sah6bs4rpdJypzWdQob4="},
	}
	raw, err := json.Marshal(pins)
	require.NoError(t, err)
	info := &debug.BuildInfo{Deps: []*debug.Module{
		{Path: pins.Node.Path, Version: pins.Node.Version, Sum: pins.Node.Sum},
		{Path: pins.Proxy.Path, Version: pins.Proxy.Version, Sum: pins.Proxy.Sum},
	}}
	got, err := InspectQualificationNativeOrdinaryInputs(info, raw, digestBytes(raw), node, proxy)
	require.NoError(t, err)
	require.Equal(t, []OrdinaryChainPeriod{
		{EnableEpoch: 1, RoundDuration: 6000, RoundsPerEpoch: 12},
		{EnableEpoch: 3, RoundDuration: 5000, RoundsPerEpoch: 18},
	}, got.ChainPeriods)
	require.Equal(t, []OrdinaryNativeSourceMember{
		{Role: "node-main", Ordinal: 0, Size: 172, SHA256: "e1f0449402448f1538200b81a80e86d72bdd47952a27ddc10afa190f219b9015"},
		{Role: "node-economics", Ordinal: 1, Size: 79, SHA256: "a9bf9c568c88e6c442ea946173f695c5c35c24dfd9616c7dac61ce28a77826bb"},
		{Role: "node-epochs", Ordinal: 2, Size: 143, SHA256: "6a63769b699b797d115ce0022d55a2bd4deff1480e5d903d7ec51d3c3a06dda2"},
		{Role: "node-gas-schedule", Ordinal: 3, Size: 114, SHA256: "dd6cd8832734ccc969a87e0eb64d654739af86f9f683cd06ee4a0ee92a22bb70"},
		{Role: "node-gas-schedule", Ordinal: 4, Size: 114, SHA256: "81cd625445ef01aedfdf149b13dd72026e02475d0d3676b3d861626bf8bd39f9"},
		{Role: "proxy-main", Ordinal: 5, Size: 85, SHA256: "5bbabe005702fb0608908b411d26f9a3a2d30409c1baa707f7e0b11a3dec65cf"},
	}, got.Members)
	require.Equal(t, []OrdinaryGasSource{
		{StartEpoch: 1, NameSHA256: "16713ed53a1acf955cee672ce2a4251e7a35e78fe3028da59a4f6e783fac2fa3", SourceSHA256: "dd6cd8832734ccc969a87e0eb64d654739af86f9f683cd06ee4a0ee92a22bb70", ESDTTransfer: 17, ESDTNFTMultiTransfer: 23, ESDTLocalMint: 29, StorePerByte: 3},
		{StartEpoch: 3, NameSHA256: "6f0f80995f41e23a8554aedc6010a56d522e54fb32405da15e2c3194ee9613fe", SourceSHA256: "81cd625445ef01aedfdf149b13dd72026e02475d0d3676b3d861626bf8bd39f9", ESDTTransfer: 31, ESDTNFTMultiTransfer: 37, ESDTLocalMint: 41, StorePerByte: 5},
	}, got.Schedules)
	require.Equal(t, OrdinaryFeeSource{GasPerDataByte: 17, MinGasPrice: 23, GasPriceModifier: 0.25}, got.Fees)
	require.Equal(t, OrdinaryProxySource{ServerPort: 8123, RequestTimeoutSec: 5, BlockCacheSec: 13}, got.Proxy)
	identity, err := InspectQualificationConfigs(info, raw, digestBytes(raw), node, proxy)
	require.NoError(t, err)
	require.Equal(t, identity, got.Trees)
	entries, err := os.ReadDir(scratch)
	require.NoError(t, err)
	require.Empty(t, entries)
	for base, files := range map[string]map[string]string{node: nodeFiles, proxy: proxyFiles} {
		for name, body := range files {
			actual, readErr := os.ReadFile(filepath.Join(base, name))
			require.NoError(t, readErr)
			require.Equal(t, body, string(actual))
		}
	}
}
