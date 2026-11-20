package configs

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"debug/elf"
	"debug/gosym"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-core-go/core"
	nodeConfig "github.com/multiversx/mx-chain-go/config"
	"github.com/multiversx/mx-chain-go/config/overridableConfig"
	nativeConfigs "github.com/multiversx/mx-chain-go/node/chainSimulator/configs"
	simulatorConfig "github.com/multiversx/mx-chain-simulator-go/config"
	"github.com/stretchr/testify/require"
)

// Build and execute only the existing fetch-and-exit CLI branch. No simulator,
// listener, block, transaction, signature bypass or live profile is exercised.
func TestQualSP214CompiledCLIConfigurationBinding(t *testing.T) {
	inputs, admissionErr := qualSP214AdmitCaseInputs()
	require.NoError(t, admissionErr)
	root, node := inputs.simulator, inputs.node
	require.True(t, filepath.IsAbs(root))
	require.True(t, filepath.IsAbs(node))
	run := func(seconds time.Duration, dir string, env []string, name string, args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), seconds*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir, cmd.Env = dir, env
		raw, err := cmd.CombinedOutput()
		require.LessOrEqual(t, len(raw), 1<<20)
		require.NoError(t, err, "%s %v: %s", name, args, raw)
		return raw
	}
	goBinary := filepath.Join(runtime.GOROOT(), "bin", "go")
	binary := filepath.Join(t.TempDir(), "chainsimulator")
	run(75, root, os.Environ(), goBinary, "build", "-o", binary, "./cmd/chainsimulator")
	info, err := buildinfo.ReadFile(binary)
	require.NoError(t, err)
	require.Equal(t, "github.com/multiversx/mx-chain-simulator-go/cmd/chainsimulator", info.Path)
	effective := func(m *debug.Module) string {
		if m.Replace != nil {
			m = m.Replace
		}
		if filepath.IsAbs(m.Path) && (m.Version == "" || m.Version == "(devel)") {
			return filepath.Clean(m.Path)
		}
		return m.Path + "@" + m.Version
	}
	image, err := elf.Open(binary)
	require.NoError(t, err)
	defer image.Close()
	pcln, text := image.Section(".gopclntab"), image.Section(".text")
	require.NotNil(t, pcln)
	require.NotNil(t, text)
	lines, err := pcln.Data()
	require.NoError(t, err)
	symbols, err := gosym.NewTable(nil, gosym.NewLineTable(lines, text.Addr))
	require.NoError(t, err)
	// Compare the actual executable, not a fabricated BuildInfo, to Go's native
	// dependency selection. Both commands are strictly offline under the caller.
	for _, module := range []string{"github.com/multiversx/mx-chain-go", "github.com/multiversx/mx-chain-vm-common-go", "github.com/multiversx/mx-chain-vm-go"} {
		env := append([]string(nil), os.Environ()...)
		for i, v := range env {
			if len(v) >= 7 && v[:7] == "GOWORK=" {
				env[i] = "GOWORK=" + os.Getenv("SP214_NODE_WORKSPACE")
			}
		}
		raw := run(10, node, env, goBinary, "list", "-m", "-json", module)
		var selected qualSP214Module
		require.NoError(t, json.Unmarshal(raw, &selected))
		if selected.Replace != nil {
			selected = *selected.Replace
		}
		expected := selected.Path + "@" + selected.Version
		if selected.Version == "" || selected.Version == "(devel)" {
			expected = filepath.Clean(selected.Dir)
		}
		found := false
		for _, dep := range info.Deps {
			if dep.Path != module {
				continue
			}
			found = true
			if selected.Version == "" && dep.Replace == nil {
				// Go records a workspace main module without a replacement path.
				// Prove its physical source from executable PC/file line tables.
				require.Equal(t, selected.Path, dep.Path)
				require.Equal(t, "(devel)", dep.Version)
				matched := 0
				for _, function := range symbols.Funcs {
					if !strings.HasPrefix(function.Name, module+".") {
						continue
					}
					file, _, _ := symbols.PCToLine(function.Entry)
					if strings.HasPrefix(file, filepath.Clean(selected.Dir)+string(filepath.Separator)) {
						matched++
					}
				}
				require.Positive(t, matched, "no executable source binding for workspace module %s at %s", module, selected.Dir)
			} else {
				require.Equal(t, expected, effective(dep), module)
			}
			if module == "github.com/multiversx/mx-chain-go" {
				require.NotNil(t, dep.Replace)
				require.Equal(t, node, dep.Replace.Path)
			}
		}
		require.True(t, found, "actual executable omits %s", module)
	}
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
	run(10, root, env, binary, "--config", cfgPath, "--node-override-config", overridePath, "--node-configs", target, "--proxy-configs", proxy, "--fetch-configs-and-close")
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
		run(10, root, env, binary, args...)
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
