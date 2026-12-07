package configs

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	nodeConfig "github.com/multiversx/mx-chain-go/config"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/dirhash"
)

// This is the public expected-data consumer, not an admission mechanism.
// The existing case-oracle gate and independent reviewer remain mandatory.
const qualSP214PublicOracleSchema = "sp214-public-config-oracle-v1"

type qualSP214PublicExpectedConfig struct {
	GroupDigests    map[string]string `json:"group_digests"`
	GasRelativeFile string            `json:"gas_relative_file"`
	GasSHA256       string            `json:"gas_sha256"`
}

type qualSP214PublicExpectedAcquisition struct {
	NodeTreeHash1        string `json:"node_tree_hash1"`
	ProxyTreeHash1       string `json:"proxy_tree_hash1"`
	NodeFileCount        int    `json:"node_file_count"`
	ProxyFileCount       int    `json:"proxy_file_count"`
	MainConfigSHA256     string `json:"main_config_sha256"`
	OverrideConfigSHA256 string `json:"override_config_sha256"`
}

type qualSP214PublicExpectedCLI struct {
	Acquisition qualSP214PublicExpectedAcquisition `json:"acquisition"`
	InProcess   qualSP214PublicExpectedConfig      `json:"in_process"`
}

type qualSP214PublicExpectedOracle struct {
	Schema               string                         `json:"schema"`
	SimulatorCommit      string                         `json:"simulator_commit"`
	SimulatorSourceHash1 string                         `json:"simulator_source_hash1"`
	NodeCommit           string                         `json:"node_commit"`
	CommonCommit         string                         `json:"common_commit"`
	ProxyCommit          string                         `json:"proxy_commit"`
	SelectedNodeConfig   *qualSP214PublicExpectedConfig `json:"selected_node_config,omitempty"`
	CompiledCLIConfig    *qualSP214PublicExpectedCLI    `json:"compiled_cli_config,omitempty"`
}

func qualSP214PublicSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func qualSP214PublicIsSHA256(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && value == strings.ToLower(value)
}

func qualSP214PublicIsHash1(value string) bool {
	suffix, ok := strings.CutPrefix(value, "h1:")
	if !ok {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(suffix)
	return err == nil && len(decoded) == sha256.Size
}

func qualSP214RequirePublicConfigExpected(t *testing.T, expected qualSP214PublicExpectedConfig) {
	t.Helper()
	require.Len(t, expected.GroupDigests, 6)
	for _, name := range []string{"Hasher", "Marshalizer", "VMExecution", "VMQuerying", "VMGasConfig", "General"} {
		require.True(t, qualSP214PublicIsSHA256(expected.GroupDigests[name]), "independent public group digest: %s", name)
	}
	require.True(t, qualSP214PublicIsSHA256(expected.GasSHA256), "independent selected gas digest")
	require.NotEmpty(t, expected.GasRelativeFile)
	require.False(t, filepath.IsAbs(expected.GasRelativeFile))
	require.Equal(t, filepath.ToSlash(filepath.Clean(expected.GasRelativeFile)), expected.GasRelativeFile)
}

func qualSP214RequirePublicAcquisitionExpected(t *testing.T, expected qualSP214PublicExpectedAcquisition) {
	t.Helper()
	require.True(t, qualSP214PublicIsHash1(expected.NodeTreeHash1))
	require.True(t, qualSP214PublicIsHash1(expected.ProxyTreeHash1))
	require.Positive(t, expected.NodeFileCount)
	require.Positive(t, expected.ProxyFileCount)
	require.True(t, qualSP214PublicIsSHA256(expected.MainConfigSHA256))
	require.True(t, qualSP214PublicIsSHA256(expected.OverrideConfigSHA256))
}

func qualSP214ParsePublicExpectedOracle(body []byte) (qualSP214PublicExpectedOracle, error) {
	var expected qualSP214PublicExpectedOracle
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&expected); err != nil {
		return expected, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return expected, fmt.Errorf("unexpected trailing public expected data")
	}
	if expected.Schema != qualSP214PublicOracleSchema {
		return expected, fmt.Errorf("unsupported public expected-data schema")
	}
	return expected, nil
}

func qualSP214LoadPublicExpectedOracle(t *testing.T) qualSP214PublicExpectedOracle {
	t.Helper()
	// Bind the exact bytes consumed here as well as the original outer gate.
	body, err := os.ReadFile(os.Getenv("SP214_CASE_ORACLE"))
	require.NoError(t, err)
	require.Equal(t, os.Getenv("SP214_CASE_ORACLE_SHA256"), qualSP214PublicSHA256(body))
	expected, err := qualSP214ParsePublicExpectedOracle(body)
	require.NoError(t, err)
	commit, sourceSum, err := qualSP214OracleBasis(os.Getenv("SP214_CASE_ORACLE_SHA256"), qualSP214ReviewedPublicSHA)
	require.NoError(t, err)
	require.Equal(t, commit, expected.SimulatorCommit)
	require.Equal(t, sourceSum, expected.SimulatorSourceHash1)
	require.Equal(t, os.Getenv("SP214_NODE_COMMIT"), expected.NodeCommit)
	require.Equal(t, os.Getenv("SP214_COMMON_COMMIT"), expected.CommonCommit)
	require.Equal(t, os.Getenv("SP214_PROXY_COMMIT"), expected.ProxyCommit)
	require.NotEmpty(t, expected.ProxyCommit)
	return expected
}

// JSON round-tripping through UseNumber sorts object keys without rounding
// exact integer fields; independent expected data use the same public JSON
// shape, not a second call to the native configuration loader.
func qualSP214PublicCanonicalDigest(value any) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var canonical any
	if err = dec.Decode(&canonical); err != nil {
		return "", err
	}
	body, err = json.Marshal(canonical)
	if err != nil {
		return "", err
	}
	return qualSP214PublicSHA256(body), nil
}

func qualSP214AssertPublicConfigExpected(t *testing.T, expected qualSP214PublicExpectedConfig, cfg *nodeConfig.Config, gasDirectory, gasFilename string) {
	t.Helper()
	qualSP214RequirePublicConfigExpected(t, expected)
	require.NotNil(t, cfg)
	groups := map[string]any{
		"Hasher":      cfg.Hasher,
		"Marshalizer": cfg.Marshalizer,
		"VMExecution": cfg.VirtualMachine.Execution,
		"VMQuerying":  cfg.VirtualMachine.Querying,
		"VMGasConfig": cfg.VirtualMachine.GasConfig,
		"General": map[string]any{
			"ChainID":             cfg.GeneralSettings.ChainID,
			"StartInEpochEnabled": cfg.GeneralSettings.StartInEpochEnabled,
		},
	}
	require.Len(t, expected.GroupDigests, len(groups))
	for _, name := range []string{"Hasher", "Marshalizer", "VMExecution", "VMQuerying", "VMGasConfig", "General"} {
		digest, err := qualSP214PublicCanonicalDigest(groups[name])
		require.NoError(t, err)
		require.Equal(t, expected.GroupDigests[name], digest, "independent public group %s", name)
	}
	// The owning loader returns the selected directory-joined path, not a
	// basename. Bind its actual member to the independently expected path.
	actualDirectory, err := filepath.Abs(gasDirectory)
	require.NoError(t, err)
	actualFile, err := filepath.Abs(gasFilename)
	require.NoError(t, err)
	require.Equal(t, actualDirectory, filepath.Dir(actualFile))
	actualRelative := filepath.ToSlash(filepath.Join(filepath.Base(actualDirectory), filepath.Base(actualFile)))
	require.Equal(t, expected.GasRelativeFile, actualRelative)
	_, err = qualSP214CheckFile(actualFile, expected.GasSHA256)
	require.NoError(t, err)
}

func qualSP214AssertPublicAcquisitionExpected(t *testing.T, expected qualSP214PublicExpectedAcquisition, nodeRoot, proxyRoot, mainConfig, overrideConfig string) {
	t.Helper()
	qualSP214RequirePublicAcquisitionExpected(t, expected)
	for _, input := range []struct {
		root      string
		wantHash  string
		wantCount int
	}{{nodeRoot, expected.NodeTreeHash1, expected.NodeFileCount}, {proxyRoot, expected.ProxyTreeHash1, expected.ProxyFileCount}} {
		got, err := dirhash.HashDir(input.root, "", dirhash.Hash1)
		require.NoError(t, err)
		require.Equal(t, input.wantHash, got)
		count := 0
		require.NoError(t, filepath.WalkDir(input.root, func(_ string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				count++
			}
			return nil
		}))
		require.Equal(t, input.wantCount, count)
	}
	_, err := qualSP214CheckFile(mainConfig, expected.MainConfigSHA256)
	require.NoError(t, err)
	_, err = qualSP214CheckFile(overrideConfig, expected.OverrideConfigSHA256)
	require.NoError(t, err)
}

// Pure in-memory and small public text fixture only. The golden digests were
// independently calculated from the literal public values with Python; this
// does not create an admitted case oracle, start a simulator, or run FINAL-1.
func TestQualSP214IndependentPublicOracleComparatorPositiveFixture(t *testing.T) {
	const configExpected = `{"group_digests":{
		"Hasher":"443e34a5355dfd80f484a2e41d085adf6d58bba23d93f7001535f4cb5f9b5a09",
		"Marshalizer":"134465c3582502c45842170067a13cf6dad484d3ad3532922690780ad22c972a",
		"VMExecution":"82ea489fbdb35fe81001906ec6bf71f26495ba32c630ee9bad1000060f00c057",
		"VMQuerying":"2e1b1c2a0320b1cf3225c1e5c24830366fe7d1de72480a03cf1f3f90925048e5",
		"VMGasConfig":"cc7367110cc2eedae25015e71e6e2e2db12da72037f68e42e64544590221abd2",
		"General":"3e1b389f381a3cbe22cbd2a16a9a7717fed037482787c381a3863d5b8011eabb"},
		"gas_relative_file":"gasSchedules/gasFixture.toml",
		"gas_sha256":"12c73c6b93089015958380ab3a61a27ca38b9c268e50ef557868b2064bf41a23"}`
	const body = `{"schema":"sp214-public-config-oracle-v1",
		"simulator_commit":"fixture-simulator","simulator_source_hash1":"fixture-source",
		"node_commit":"fixture-node","common_commit":"fixture-common","proxy_commit":"fixture-proxy",
		"selected_node_config":` + configExpected + `,"compiled_cli_config":{"acquisition":{
		"node_tree_hash1":"h1:1DcNcoVpET+1irvPqUWKG+hv40fekjeCWpJFxeuAzhk=",
		"proxy_tree_hash1":"h1:R/XtRytT29U9hGMfvoQLxcXgIWxIzasdERiG6WO+xX4=",
		"node_file_count":1,"proxy_file_count":1,
		"main_config_sha256":"22bde942b9ebb6cdf3730889eabe93d5ea39d22ade221cc3156dc8a03cba3c12",
		"override_config_sha256":"fec9d159121f5d1896542e86389b6f4694ee1f73a81c76809e1cd39a50cdb60b"},
		"in_process":` + configExpected + `}}`
	expected, err := qualSP214ParsePublicExpectedOracle([]byte(body))
	require.NoError(t, err)
	require.NotNil(t, expected.SelectedNodeConfig)
	require.NotNil(t, expected.CompiledCLIConfig)
	qualSP214RequirePublicConfigExpected(t, expected.CompiledCLIConfig.InProcess)
	vm := nodeConfig.VirtualMachineConfig{
		WasmVMVersions:                      []nodeConfig.WasmVMVersionByEpoch{{StartEpoch: 0, Version: "fixture-vm"}},
		TimeOutForSCExecutionInMilliseconds: 11,
		TransferAndExecuteByUserAddresses:   []string{},
	}
	cfg := &nodeConfig.Config{
		Hasher:      nodeConfig.TypeConfig{Type: "fixture-hasher"},
		Marshalizer: nodeConfig.MarshalizerConfig{Type: "fixture-marshalizer", SizeCheckDelta: 3},
		VirtualMachine: nodeConfig.VirtualMachineServicesConfig{
			Execution: vm,
			Querying:  nodeConfig.QueryVirtualMachineConfig{VirtualMachineConfig: vm, NumConcurrentVMs: 2},
			GasConfig: nodeConfig.VirtualMachineGasConfig{ShardMaxGasPerVmQuery: 17, MetaMaxGasPerVmQuery: ^uint64(0)},
		},
		GeneralSettings: nodeConfig.GeneralSettingsConfig{ChainID: "fixture"},
	}
	root := t.TempDir()
	nodeRoot, proxyRoot, gasRoot := filepath.Join(root, "node"), filepath.Join(root, "proxy"), filepath.Join(root, "gasSchedules")
	for _, dir := range []string{nodeRoot, proxyRoot, gasRoot} {
		require.NoError(t, os.Mkdir(dir, 0700))
	}
	mainConfig, overrideConfig := filepath.Join(root, "main.toml"), filepath.Join(root, "override.toml")
	for file, value := range map[string]string{
		filepath.Join(nodeRoot, "a.toml"):         "fixture-a\n",
		filepath.Join(proxyRoot, "b.toml"):        "fixture-b\n",
		filepath.Join(gasRoot, "gasFixture.toml"): "fixture-gas\n",
		mainConfig:     "fixture-main\n",
		overrideConfig: "fixture-override\n",
	} {
		require.NoError(t, os.WriteFile(file, []byte(value), 0600))
	}
	qualSP214AssertPublicConfigExpected(t, *expected.SelectedNodeConfig, cfg, gasRoot, filepath.Join(gasRoot, "gasFixture.toml"))
	qualSP214AssertPublicAcquisitionExpected(t, expected.CompiledCLIConfig.Acquisition, nodeRoot, proxyRoot, mainConfig, overrideConfig)
	qualSP214AssertPublicConfigExpected(t, expected.CompiledCLIConfig.InProcess, cfg, gasRoot, filepath.Join(gasRoot, "gasFixture.toml"))
}
