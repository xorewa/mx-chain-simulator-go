package configs

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	nodeConfig "github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/config/overridableConfig"
	nativeConfigs "github.com/multiversx/mx-chain-go/node/chainSimulator/configs"
	simulatorConfig "github.com/multiversx/mx-chain-simulator-go/config"
	"github.com/stretchr/testify/require"
)

func qualSP214RunCLICommand(t *testing.T, timeout time.Duration, dir string, env []string, name string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env = dir, env
	raw, err := cmd.CombinedOutput()
	require.LessOrEqual(t, len(raw), 1<<20)
	require.NoError(t, err, "%s %v: %s", name, args, raw)
}

func qualSP214BuildBoundCLI(t *testing.T, inputs qualSP214CaseInputs) string {
	t.Helper()
	goBinary := filepath.Join(runtime.GOROOT(), "bin", "go")
	binary := filepath.Join(t.TempDir(), "chainsimulator")
	qualSP214RunCLICommand(t, 75*time.Second, inputs.simulator, os.Environ(), goBinary, "build", "-o", binary, "./cmd/chainsimulator")
	info, err := qualSP214CheckExecutable(binary, inputs.modules, false)
	require.NoError(t, err)
	require.Equal(t, "github.com/multiversx/mx-chain-simulator-go/cmd/chainsimulator", info.Path)
	return binary
}

func TestQualSP214CompiledCLIIdentity(t *testing.T) {
	inputs, err := qualSP214AdmitCaseInputs()
	require.NoError(t, err)
	qualSP214BuildBoundCLI(t, inputs)
}

// Execute only the existing fetch-and-exit CLI branch.
func TestQualSP214CompiledCLIConfigurationBinding(t *testing.T) {
	require.NoError(t, qualSP214CheckCaseOracle())
	inputs, admissionErr := qualSP214AdmitCaseInputs()
	require.NoError(t, admissionErr)
	binary := qualSP214BuildBoundCLI(t, inputs)
	root, node := inputs.simulator, inputs.node
	cfgPath := filepath.Join(root, "cmd", "chainsimulator", "config", "config.toml")
	overridePath := filepath.Join(root, "cmd", "chainsimulator", "config", "nodeOverrideDefault.toml")
	target := filepath.Join(t.TempDir(), "node configs")
	// Proxy config is explicitly supplied; this test checks the node fetch path.
	proxy := t.TempDir()
	noGit := t.TempDir()
	require.NoError(t, os.Symlink("/bin/false", filepath.Join(noGit, "git")))
	env := append([]string(nil), os.Environ()...)
	for i, v := range env {
		if len(v) >= 5 && v[:5] == "PATH=" {
			env[i] = "PATH=" + noGit
		}
	}
	qualSP214RunCLICommand(t, 10*time.Second, root, env, binary, "--config", cfgPath, "--node-override-config", overridePath, "--node-configs", target, "--proxy-configs", proxy, "--fetch-configs-and-close")
	require.NoError(t, qualSP214AdmitNodeConfigs(inputs, target))
	// Legacy fetch-and-exit accepts caller-supplied existing directories, and
	// skip-download deliberately does no fetching. Neither may admit a case:
	// the mandatory pre-case gate must reject their substituted bodies first.
	for _, skip := range []bool{false, true} {
		bad := filepath.Join(t.TempDir(), "existing")
		require.NoError(t, copyFolderWithAllFiles(target, bad))
		require.NoError(t, os.WriteFile(filepath.Join(bad, "config.toml"), []byte("synthetic substituted existing configuration"), 0600))
		args := []string{"--config", cfgPath, "--node-override-config", overridePath, "--node-configs", bad, "--proxy-configs", proxy, "--fetch-configs-and-close"}
		if skip {
			args = append(args, "--skip-configs-download")
		}
		qualSP214RunCLICommand(t, 10*time.Second, root, env, binary, args...)
		require.Error(t, qualSP214AdmitNodeConfigs(inputs, bad), "existing/skipped configuration must not enter a native case")
	}

	count := 0
	sourceConfigs := filepath.Join(node, "cmd", "node", "config")
	require.NoError(t, filepath.WalkDir(sourceConfigs, func(name string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(sourceConfigs, name)
		if err != nil {
			return err
		}
		original, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		copied, err := os.ReadFile(filepath.Join(target, rel))
		if err != nil {
			return err
		}
		require.True(t, bytes.Equal(original, copied), "effective CLI config differs: %s", rel)
		count++
		return nil
	}))
	require.Positive(t, count)
	// Exercise native config assembly and the same override mechanism as main,
	// including the default VM overrides and a labelled synthetic final override.
	synthetic := filepath.Join(t.TempDir(), "synthetic.toml")
	require.NoError(t, os.WriteFile(synthetic, []byte(`OverridableConfigTomlValues = [{File="config.toml",Path="GeneralSettings.ChainID",Value="synthetic-sp214-cli"}]`), 0600))
	overrides, err := simulatorConfig.NewOverrideConfigsHandler().ReadAll(overridePath, synthetic)
	require.NoError(t, err)
	var overrideErr error
	output, err := nativeConfigs.CreateChainSimulatorConfigs(nativeConfigs.ArgsChainSimulatorConfigs{
		NumOfShards: 1, OriginalConfigsPath: target, TempDir: t.TempDir(), MinNodesPerShard: 1, ConsensusGroupSize: 1, MetaChainMinNodes: 1, MetaChainConsensusGroupSize: 1,
		RoundDurationInMillis: 6000, SupernovaRoundDurationInMillis: 600, RoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 20}, SupernovaRoundsPerEpoch: core.OptionalUint64{HasValue: true, Value: 200},
		AlterConfigsFunction: func(c *nodeConfig.Configs) {
			overrideErr = overridableConfig.OverrideConfigValues(overrides.OverridableConfigTomlValues, c)
		},
	})
	require.NoError(t, err)
	require.NoError(t, overrideErr)
	require.Equal(t, "synthetic-sp214-cli", output.Configs.GeneralConfig.GeneralSettings.ChainID)
	want := []nodeConfig.WasmVMVersionByEpoch{{StartEpoch: 0, Version: "1.5"}}
	require.Equal(t, want, output.Configs.GeneralConfig.VirtualMachine.Execution.WasmVMVersions)
	require.Equal(t, want, output.Configs.GeneralConfig.VirtualMachine.Querying.WasmVMVersions)
	require.NotEmpty(t, output.GasScheduleFilename)
}
