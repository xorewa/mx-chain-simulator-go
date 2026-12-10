//go:build drwa_qualification

package configs

import (
	"bytes"
	"context"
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
	"golang.org/x/mod/module"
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

func qualSP214BuildBoundCLI(t *testing.T, inputs qualSP214CaseInputs) (string, *debug.BuildInfo) {
	t.Helper()
	goBinary := filepath.Join(runtime.GOROOT(), "bin", "go")
	binary := filepath.Join(t.TempDir(), "chainsimulator")
	qualSP214RunCLICommand(t, 75*time.Second, inputs.simulator, os.Environ(), goBinary, "build", "-o", binary, "./cmd/chainsimulator")
	info, err := qualSP214CheckExecutable(binary, inputs.modules, nil)
	require.NoError(t, err)
	require.Equal(t, "github.com/multiversx/mx-chain-simulator-go/cmd/chainsimulator", info.Path)
	return binary, info
}

func TestQualSP214CompiledCLIIdentity(t *testing.T) {
	inputs, err := qualSP214AdmitCaseInputs()
	require.NoError(t, err)
	proxy, err := qualSP214AdmitProxySource(inputs)
	require.NoError(t, err)
	_, info := qualSP214BuildBoundCLI(t, inputs)
	require.NoError(t, proxy.admitCompiled(info))
}

// A child-only Git gate: allow exactly the versioned Node acquisition's
// clone and checkout, from the authenticated local source. No general Git
// passthrough, remote transport, or change to the production fetcher.
func qualSP214OfflineNodeGit(t *testing.T, inputs qualSP214CaseInputs, env []string) ([]string, string) {
	t.Helper()
	require.NoError(t, qualSP214CheckCommit(inputs.node, inputs.pin, true))
	selected := inputs.modules[qualSP214NodeModule].effective()
	revision, err := module.PseudoVersionRev(selected.Version)
	require.NoError(t, err)
	require.Len(t, revision, 12)
	require.True(t, strings.HasPrefix(inputs.pin, revision))
	require.Equal(t, "github.com/xorewa/mx-chain-go", selected.Path)
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	require.True(t, filepath.IsAbs(git))
	tree, err := qualSP214Git(inputs.node, "rev-parse", inputs.pin+"^{tree}")
	require.NoError(t, err)
	gate, scratch := t.TempDir(), t.TempDir()
	marker := filepath.Join(gate, "cloned")
	checked := filepath.Join(gate, "checked")
	wrapper := `#!/bin/sh
set -eu
deny() { echo "SP214 offline Git: refused" >&2; exit 79; }
if [ "$#" -eq 3 ] && [ "$1" = clone ] && [ "$2" = "$SP214_FETCH_URL" ]; then
    [ ! -e "$SP214_FETCH_CLONED" ] || deny
    case "$3" in "$SP214_FETCH_TMP"/mx-chain-configs-*) ;; *) deny;; esac
    [ "$(dirname "$3")" = "$SP214_FETCH_TMP" ] && [ -d "$3" ] && [ ! -L "$3" ] || deny
    "$SP214_FETCH_GIT" -c protocol.allow=never -c protocol.file.allow=always clone --shared --no-checkout "$SP214_FETCH_SOURCE" "$3"
    printf '%s\n' "$3" > "$SP214_FETCH_CLONED"
elif [ "$#" -eq 2 ] && [ "$1" = checkout ] && [ "$2" = "$SP214_FETCH_REVISION" ]; then
    [ -f "$SP214_FETCH_CLONED" ] && [ ! -e "$SP214_FETCH_CHECKED" ] || deny
    [ "$(pwd -P)" = "$(cat "$SP214_FETCH_CLONED")" ] || deny
    "$SP214_FETCH_GIT" -c protocol.allow=never checkout --detach "$SP214_FETCH_PIN"
    [ "$("$SP214_FETCH_GIT" -c protocol.allow=never rev-parse HEAD)" = "$SP214_FETCH_PIN" ] || deny
    [ "$("$SP214_FETCH_GIT" -c protocol.allow=never rev-parse HEAD^{tree})" = "$SP214_FETCH_TREE" ] || deny
    [ -z "$("$SP214_FETCH_GIT" -c protocol.allow=never status --porcelain --untracked-files=all)" ] || deny
    printf '%s\n' "$SP214_FETCH_PIN" > "$SP214_FETCH_CHECKED"
else
    deny
fi
`
	require.NoError(t, os.WriteFile(filepath.Join(gate, "git"), []byte(wrapper), 0700))
	override := map[string]string{
		"PATH":   gate + string(os.PathListSeparator) + "/usr/bin:/bin",
		"TMPDIR": scratch, "GIT_ALLOW_PROTOCOL": "file", "GIT_NO_LAZY_FETCH": "1",
		"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_SYSTEM": "/dev/null", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_COUNT": "0",
		"SP214_FETCH_URL": "https://" + selected.Path, "SP214_FETCH_GIT": git,
		"SP214_FETCH_SOURCE": inputs.node, "SP214_FETCH_PIN": inputs.pin, "SP214_FETCH_TREE": strings.TrimSpace(string(tree)),
		"SP214_FETCH_REVISION": revision, "SP214_FETCH_TMP": scratch,
		"SP214_FETCH_CLONED": marker, "SP214_FETCH_CHECKED": checked,
	}
	child := make([]string, 0, len(env)+len(override))
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		if _, replaced := override[key]; !replaced && !strings.HasPrefix(key, "GIT_") {
			child = append(child, item)
		}
	}
	for key, value := range override {
		child = append(child, key+"="+value)
	}
	// Prove both guards refuse unrelated commands without invoking Git.
	for _, args := range [][]string{{"status"}, {"clone", "https://example.invalid/unselected", filepath.Join(scratch, "mx-chain-configs-refused")}, {"checkout", revision}} {
		cmd := exec.Command(filepath.Join(gate, "git"), args...)
		cmd.Env = child
		out, err := cmd.CombinedOutput()
		var e *exec.ExitError
		require.ErrorAs(t, err, &e)
		require.Equal(t, 79, e.ExitCode())
		require.Contains(t, string(out), "SP214 offline Git: refused")
	}
	require.NoFileExists(t, marker)
	require.NoFileExists(t, checked)
	return child, checked
}

// Execute only the existing fetch-and-exit CLI branch.
func TestQualSP214CompiledCLIConfigurationBinding(t *testing.T) {
	require.NoError(t, qualSP214CheckCaseOracle())
	inputs, admissionErr := qualSP214AdmitCaseInputs()
	require.NoError(t, admissionErr)
	expected := qualSP214LoadPublicExpectedOracle(t)
	require.NotNil(t, expected.CompiledCLIConfig)
	qualSP214RequirePublicAcquisitionExpected(t, expected.CompiledCLIConfig.Acquisition)
	qualSP214RequirePublicConfigExpected(t, expected.CompiledCLIConfig.InProcess)
	proxySource, err := qualSP214AdmitProxySource(inputs)
	require.NoError(t, err)
	binary, info := qualSP214BuildBoundCLI(t, inputs)
	require.NoError(t, proxySource.admitCompiled(info))
	root, node := inputs.simulator, inputs.node
	cfgPath := filepath.Join(root, "cmd", "chainsimulator", "config", "config.toml")
	overridePath := filepath.Join(root, "cmd", "chainsimulator", "config", "nodeOverrideDefault.toml")
	target := filepath.Join(t.TempDir(), "node configs")
	// Keep the CLI offline while supplying the versioned proxy config through
	// the same clone/copy implementation and checking its independent pin.
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	proxy := filepath.Join(t.TempDir(), "proxy configs")
	require.NoError(t, proxySource.fetchOffline(proxy))
	require.NoError(t, proxySource.admitConfigs(proxy))
	noGit := t.TempDir()
	require.NoError(t, os.Symlink("/bin/false", filepath.Join(noGit, "git")))
	env := append([]string(nil), os.Environ()...)
	for i, v := range env {
		if len(v) >= 5 && v[:5] == "PATH=" {
			env[i] = "PATH=" + noGit
		}
	}
	acquisitionEnv := env
	var checked string
	if inputs.simWork == "off" {
		acquisitionEnv, checked = qualSP214OfflineNodeGit(t, inputs, os.Environ())
	}
	qualSP214RunCLICommand(t, 75*time.Second, root, acquisitionEnv, binary, "--config", cfgPath, "--node-override-config", overridePath, "--node-configs", target, "--proxy-configs", proxy, "--fetch-configs-and-close")
	if checked != "" {
		body, err := os.ReadFile(checked)
		require.NoError(t, err)
		require.Equal(t, inputs.pin+"\n", string(body))
		t.Log("versioned Node clone and checkout confirmed at exact admitted commit; unrelated Git commands refused")
	}
	require.NoError(t, qualSP214AdmitNodeConfigs(inputs, target))
	require.NoError(t, proxySource.admitConfigs(proxy))
	qualSP214AssertPublicAcquisitionExpected(t, expected.CompiledCLIConfig.Acquisition, target, proxy, cfgPath, overridePath)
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
		before, err := os.ReadFile(filepath.Join(bad, "config.toml"))
		require.NoError(t, err)
		require.Equal(t, []byte("synthetic substituted existing configuration"), before)
		qualSP214AssertConfigBodyRefusal(t, inputs, bad, before)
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
	qualSP214AssertPublicConfigExpected(t, expected.CompiledCLIConfig.InProcess, output.Configs.GeneralConfig,
		output.Configs.ConfigurationPathsHolder.GasScheduleDirectoryName, output.GasScheduleFilename)
}

// The precise refusal and immutable input assertions are shared with the
// source-only test, which does not launch the compiled simulator.
func qualSP214AssertConfigBodyRefusal(t *testing.T, inputs qualSP214CaseInputs, target string, before []byte) {
	t.Helper()
	require.EqualError(t, qualSP214AdmitNodeConfigs(inputs, target), "config differs from pinned compiled source: config.toml", "existing/skipped configuration must not enter a native case")
	after, err := os.ReadFile(filepath.Join(target, "config.toml"))
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestQualR24SP214ConfigurationBodyRefusal(t *testing.T) {
	root := t.TempDir()
	_, err := qualSP214Git(root, "init", "--quiet")
	require.NoError(t, err)
	dir := filepath.Join(root, "cmd", "node", "config")
	require.NoError(t, os.MkdirAll(dir, 0700))
	control := []byte("label = \"ordinary synthetic fixture\"\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), control, 0600))
	_, err = qualSP214Git(root, "add", "cmd/node/config/config.toml")
	require.NoError(t, err)
	tree, err := qualSP214Git(root, "write-tree")
	require.NoError(t, err)
	inputs := qualSP214CaseInputs{node: root, pin: string(bytes.TrimSpace(tree))}
	target := t.TempDir()
	path := filepath.Join(target, "config.toml")
	require.NoError(t, os.WriteFile(path, control, 0600))
	require.NoError(t, qualSP214AdmitNodeConfigs(inputs, target))
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, control, got)
	bad := []byte("synthetic substituted existing configuration")
	require.NoError(t, os.WriteFile(path, bad, 0600))
	qualSP214AssertConfigBodyRefusal(t, inputs, target, bad)
}
