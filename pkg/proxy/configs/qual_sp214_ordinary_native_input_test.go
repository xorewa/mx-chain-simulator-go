package configs

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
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
	nodeFiles, proxyFiles := ordinaryNativeFixtureFiles()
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

func ordinaryNativeFixtureFiles() (map[string]string, map[string]string) {
	nodeFiles := map[string]string{
		"config.toml":                     "[GeneralSettings]\nChainParametersByEpoch = [{ EnableEpoch = 2, RoundDuration = 6000, RoundsPerEpoch = 12 }]\n",
		"economics.toml":                  "[FeeSettings]\nGasPerDataByte = \"17\"\nMinGasPrice = \"23\"\nGasPriceModifier = 0.25\n",
		"enableEpochs.toml":               "[GasSchedule]\nGasScheduleByEpochs = [{ StartEpoch = 2, FileName = \"gasScheduleV1.toml\" }]\n",
		"gasSchedules/gasScheduleV1.toml": "[BuiltInCost]\nESDTTransfer = 17\nESDTNFTMultiTransfer = 23\nESDTLocalMint = 29\n[BaseOperationCost]\nStorePerByte = 3\n",
	}
	proxyFiles := map[string]string{"config.toml": "[GeneralSettings]\nServerPort = 8123\nRequestTimeoutSec = 5\nBlockCacheDurationSec = 13\n"}
	return nodeFiles, proxyFiles
}

func ordinaryFixtureTreeSum(files map[string]string) string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		_, _ = fmt.Fprintf(h, "%x  %s\n", sha256.Sum256([]byte(files[name])), name)
	}
	return "h1:" + base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// Ordinary incomplete inputs and ordinary TOML read failures do not produce
// typed metadata; all existing selected files and the owned temp area remain
// intact. No production config or authority is constructed by these fixtures.
func TestQualSP214OrdinaryNativeSourceUnavailable(t *testing.T) {
	const schedule = "gasSchedules/gasScheduleV1.toml"
	for _, tc := range []struct {
		name    string
		target  string
		member  string
		replace string
		remove  bool
	}{
		{"main absent", "node", "config.toml", "", true},
		{"economics absent", "node", "economics.toml", "", true},
		{"epochs absent", "node", "enableEpochs.toml", "", true},
		{"schedule absent", "node", schedule, "", true},
		{"proxy absent", "proxy", "config.toml", "", true},
		{"main ordinary parse", "node", "config.toml", "label = [\n", false},
		{"economics ordinary parse", "node", "economics.toml", "label = [\n", false},
		{"epochs ordinary parse", "node", "enableEpochs.toml", "label = [\n", false},
		{"schedule ordinary parse", "node", schedule, "label = [\n", false},
		{"proxy ordinary parse", "proxy", "config.toml", "label = [\n", false},
		{"gas per byte absent", "node", "economics.toml", "GasPerDataByte", false},
		{"minimum gas price absent", "node", "economics.toml", "MinGasPrice", false},
		{"ordinary transfer cost absent", "node", schedule, "ESDTTransfer", false},
		{"ordinary multi transfer cost absent", "node", schedule, "ESDTNFTMultiTransfer", false},
		{"ordinary mint cost absent", "node", schedule, "ESDTLocalMint", false},
		{"ordinary storage cost absent", "node", schedule, "StorePerByte", false},
		{"ordinary temp directory absent", "", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			node, proxy, scratch := filepath.Join(root, "node"), filepath.Join(root, "proxy"), filepath.Join(root, "scratch")
			require.NoError(t, os.MkdirAll(filepath.Join(node, "gasSchedules"), 0700))
			require.NoError(t, os.Mkdir(proxy, 0700))
			require.NoError(t, os.Mkdir(scratch, 0700))
			tmp := scratch
			if tc.target == "" {
				tmp = filepath.Join(root, "ordinary-missing-temp")
			}
			t.Setenv("TMPDIR", tmp)

			nodeFiles, proxyFiles := ordinaryNativeFixtureFiles()
			if tc.target != "" {
				files := nodeFiles
				if tc.target == "proxy" {
					files = proxyFiles
				}
				if tc.remove {
					delete(files, tc.member)
				} else if tc.replace == "label = [\n" {
					files[tc.member] = tc.replace
				} else {
					lines := strings.Split(files[tc.member], "\n")
					kept := make([]string, 0, len(lines))
					removed := 0
					for _, line := range lines {
						if strings.HasPrefix(line, tc.replace+" = ") {
							removed++
							continue
						}
						kept = append(kept, line)
					}
					require.Equal(t, 1, removed)
					files[tc.member] = strings.Join(kept, "\n")
				}
			}
			// Even the missing-member fixtures intentionally remain complete
			// independently checked ordinary tree inputs; the missing
			// expected file is handled by the typed source adapter.
			if len(proxyFiles) == 0 {
				proxyFiles["ordinary-readme.txt"] = "ordinary fixture\n"
			}
			if _, present := nodeFiles[schedule]; !present {
				nodeFiles["gasSchedules/ordinary-readme.txt"] = "ordinary fixture\n"
			}
			for base, files := range map[string]map[string]string{node: nodeFiles, proxy: proxyFiles} {
				for name, body := range files {
					require.NoError(t, os.WriteFile(filepath.Join(base, name), []byte(body), 0600))
				}
			}
			pins := QualificationConfigManifest{
				Node:  QualificationConfigPin{Path: "github.com/multiversx/mx-chain-go", Version: "v1.0.0", Sum: "ordinary-node-specimen", TreeSum: ordinaryFixtureTreeSum(nodeFiles)},
				Proxy: QualificationConfigPin{Path: "github.com/multiversx/mx-chain-proxy-go", Version: "v1.0.0", Sum: "ordinary-proxy-specimen", TreeSum: ordinaryFixtureTreeSum(proxyFiles)},
			}
			manifest, err := json.Marshal(pins)
			require.NoError(t, err)
			digest := fmt.Sprintf("%x", sha256.Sum256(manifest))
			info := &debug.BuildInfo{Deps: []*debug.Module{
				{Path: pins.Node.Path, Version: pins.Node.Version, Sum: pins.Node.Sum},
				{Path: pins.Proxy.Path, Version: pins.Proxy.Version, Sum: pins.Proxy.Sum},
			}}
			// First show that these independently fixed source bytes are
			// accepted by the ordinary tree identity read.
			_, err = InspectQualificationConfigs(info, manifest, digest, node, proxy)
			require.NoError(t, err)
			incomplete, err := InspectQualificationNativeOrdinaryInputs(info, manifest, digest, node, proxy)
			require.Error(t, err)
			switch {
			case tc.remove:
				require.ErrorContains(t, err, "ordinary source member unavailable")
			case tc.target == "":
				require.ErrorIs(t, err, os.ErrNotExist)
			case tc.replace == "GasPerDataByte":
				require.ErrorContains(t, err, "ordinary gas-per-byte source")
			case tc.replace == "MinGasPrice":
				require.ErrorContains(t, err, "ordinary minimum gas-price source")
			case tc.member == schedule && tc.replace != "label = [\n":
				require.ErrorContains(t, err, "ordinary gas source entry unavailable")
			}
			require.Empty(t, incomplete)
			if tmp != scratch {
				require.NoDirExists(t, tmp)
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
		})
	}
}

// Selecting an ordinary display document instead of a numeric schedule
// produces a normal typed-file validation error, without invoking the
// native schedule parser or producing a typed source report.
func TestQualSP214OrdinaryGasSourceDocumentType(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"display scalar", "label = \"compact\"\n", "ordinary gas source must contain integer tables"},
		{"display table", "[Display]\nLabel = \"compact\"\n", "ordinary gas source entries must be nonnegative integers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filename := filepath.Join(t.TempDir(), "display.toml")
			require.NoError(t, os.WriteFile(filename, []byte(tc.body), 0600))
			got, err := loadOrdinaryGasSource(filename)
			require.EqualError(t, err, tc.want)
			require.Nil(t, got)
			after, err := os.ReadFile(filename)
			require.NoError(t, err)
			require.Equal(t, tc.body, string(after))
		})
	}
}
