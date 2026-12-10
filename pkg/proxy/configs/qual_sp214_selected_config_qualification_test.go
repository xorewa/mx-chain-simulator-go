//go:build drwa_qualification

package configs

import (
	"fmt"
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-go/common"
	nodeConfig "github.com/multiversx/mx-chain-go/config"
	nativeConfigs "github.com/multiversx/mx-chain-go/node/chainSimulator/configs"
	"github.com/stretchr/testify/require"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func qualSP214SelectedFactoryCodeFile() string {
	f := runtime.FuncForPC(reflect.ValueOf(nativeConfigs.CreateChainSimulatorConfigs).Pointer())
	if f == nil {
		return ""
	}
	file, _ := f.FileLine(0)
	return file
}

// The gate has already authenticated the selected module's bytes against the
// clean pinned Git checkout. Bind the linked factory to that exact selection,
// not to the checkout used separately for independently pinned config inputs.
func qualSP214CheckSelectedFactorySource(in qualSP214CaseInputs, codeFile string) error {
	selected, ok := in.modules[qualSP214NodeModule]
	if !ok || !filepath.IsAbs(selected.effective().Dir) {
		return fmt.Errorf("selected native factory module directory unavailable")
	}
	root := selected.effective().Dir
	if in.simWork == "off" {
		if selected.Replace == nil || selected.effective().Version == "" {
			return fmt.Errorf("selected native factory must use versioned module")
		}
	} else if root != in.node || selected.effective().Version != "" {
		return fmt.Errorf("selected native factory differs from admitted local source")
	}
	expected := filepath.Join(root, "node", "chainSimulator", "configs", "configs.go")
	if codeFile != expected {
		return fmt.Errorf("actual native factory differs from selected module: %s != %s", codeFile, expected)
	}
	return nil
}

// Opt-in source-bound smoke: native config assembly only, without a node,
// service, transaction, finality or restart claim. The caller pins this input.
func TestQualSP214SelectedNodeRuntimeConfiguration(t *testing.T) {
	require.NoError(t, qualSP214CheckCaseOracle())
	inputs, admissionErr := qualSP214AdmitCaseInputs()
	require.NoError(t, admissionErr)
	expected := qualSP214LoadPublicExpectedOracle(t)
	require.NotNil(t, expected.SelectedNodeConfig)
	qualSP214RequirePublicConfigExpected(t, *expected.SelectedNodeConfig)
	codeFile := qualSP214SelectedFactoryCodeFile()
	require.NoError(t, qualSP214CheckSelectedFactorySource(inputs, codeFile))
	source := inputs.node
	copied := filepath.Join(t.TempDir(), "configs")
	require.NoError(t, qualSP214CopyNodeConfigs(inputs, copied))
	original, err := common.LoadMainConfig(filepath.Join(source, "cmd", "node", "config", "config.toml"))
	require.NoError(t, err)
	output, err := nativeConfigs.CreateChainSimulatorConfigs(nativeConfigs.ArgsChainSimulatorConfigs{
		NumOfShards: 1, OriginalConfigsPath: copied, TempDir: t.TempDir(), MinNodesPerShard: 1, ConsensusGroupSize: 1, MetaChainMinNodes: 1, MetaChainConsensusGroupSize: 1,
		RoundDurationInMillis: 6000, SupernovaRoundDurationInMillis: 600, RoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 20}, SupernovaRoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 200},
		AlterConfigsFunction: func(cfg *nodeConfig.Configs) { cfg.GeneralConfig.GeneralSettings.ChainID = "synthetic-sp214" },
	})
	require.NoError(t, err)
	require.Equal(t, "synthetic-sp214", output.Configs.GeneralConfig.GeneralSettings.ChainID)
	require.Equal(t, original.VirtualMachine, output.Configs.GeneralConfig.VirtualMachine)
	require.Equal(t, original.Hasher, output.Configs.GeneralConfig.Hasher)
	require.Equal(t, original.Marshalizer, output.Configs.GeneralConfig.Marshalizer)
	require.False(t, output.Configs.GeneralConfig.GeneralSettings.StartInEpochEnabled)
	require.NotEmpty(t, output.GasScheduleFilename)
	qualSP214AssertPublicConfigExpected(t, *expected.SelectedNodeConfig, output.Configs.GeneralConfig,
		output.Configs.ConfigurationPathsHolder.GasScheduleDirectoryName, output.GasScheduleFilename)
	t.Logf("native_factory=%s vm=%+v gas=%s", codeFile, output.Configs.GeneralConfig.VirtualMachine, output.GasScheduleFilename)
}
