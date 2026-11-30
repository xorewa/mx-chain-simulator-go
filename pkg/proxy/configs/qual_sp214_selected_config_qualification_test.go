//go:build drwa_qualification

package configs

import (
	"github.com/multiversx/mx-chain-core-go/core"
	"github.com/multiversx/mx-chain-go/common"
	nodeConfig "github.com/multiversx/mx-chain-go/config"
	nativeConfigs "github.com/multiversx/mx-chain-go/node/chainSimulator/configs"
	"github.com/stretchr/testify/require"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// Opt-in source-bound smoke: native config assembly only, without a node,
// service, transaction, finality or restart claim. The caller pins this input.
func TestQualSP214SelectedNodeRuntimeConfiguration(t *testing.T) {
	require.NoError(t, qualSP214CheckCaseOracle())
	inputs, admissionErr := qualSP214AdmitCaseInputs()
	require.NoError(t, admissionErr)
	expected := qualSP214LoadPublicExpectedOracle(t)
	require.NotNil(t, expected.SelectedNodeConfig)
	qualSP214RequirePublicConfigExpected(t, *expected.SelectedNodeConfig)
	source := inputs.node
	source, err := filepath.Abs(source)
	require.NoError(t, err)
	codeFile, _ := runtime.FuncForPC(reflect.ValueOf(nativeConfigs.CreateChainSimulatorConfigs).Pointer()).FileLine(0)
	require.True(t, strings.HasPrefix(codeFile, source+string(filepath.Separator)), "actual native factory: %s", codeFile)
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
