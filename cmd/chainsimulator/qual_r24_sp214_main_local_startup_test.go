package main

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	logger "github.com/multiversx/mx-chain-logger-go"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
)

// The specimen is ordinary configuration DATA only. No native assembly,
// authenticated runtime evidence, or selected-release oracle is claimed.
func qualR24SP214LocalCLI(t *testing.T) (args []string, scratch, node, proxy string) {
	t.Helper()
	root := t.TempDir()
	scratch, node, proxy = filepath.Join(root, "scratch"), filepath.Join(root, "node"), filepath.Join(root, "proxy")
	for _, dir := range []string{scratch, node, proxy} {
		require.NoError(t, os.Mkdir(dir, 0700))
	}
	t.Setenv("TMPDIR", scratch)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	cfg, override := filepath.Join(root, "config.toml"), filepath.Join(root, "nodeOverrideDefault.toml")
	require.NoError(t, os.WriteFile(cfg, []byte("[config.simulator]\nnum-of-shards = 1\n"), 0600))
	require.NoError(t, os.WriteFile(override, []byte("# ordinary fixture\n"), 0600))
	args = []string{"chainsimulator", "--config", cfg, "--node-override-config", override,
		"--node-configs", node, "--proxy-configs", proxy}
	return
}

func TestQualR24SP214MainLocalFetchOnly(t *testing.T) {
	args, scratch, node, proxy := qualR24SP214LocalCLI(t)
	for _, dir := range []string{node, proxy} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "ordinary-marker"), []byte("unchanged"), 0600))
	}
	// Assert the action result before invoking main. A lost fetch-only
	// return now fails here with a normal error instead of exiting the
	// test binary; the absent temp parent prevents native construction.
	// The separate subprocess test also pins main's complete exit outcome.
	missing := filepath.Join(scratch, "not-created")
	t.Setenv("TMPDIR", missing)
	args = append(args, "--fetch-configs-and-close")
	require.NoError(t, newSimulatorApp().Run(args))
	before := os.Args
	t.Cleanup(func() { os.Args = before })
	os.Args = args
	main()
	require.NoDirExists(t, missing)
	for _, dir := range []string{node, proxy} {
		raw, err := os.ReadFile(filepath.Join(dir, "ordinary-marker"))
		require.NoError(t, err)
		require.Equal(t, []byte("unchanged"), raw)
	}
	files, err := os.ReadDir(scratch)
	require.NoError(t, err)
	require.Empty(t, files, "fetch-only must return before constructing a native simulator")
}

// Observe the complete diagnostic message without timestamps or ANSI framing.
type qualR24SP214ExactMessageFormatter struct{}

func (*qualR24SP214ExactMessageFormatter) Output(line logger.LogLineHandler) []byte {
	return []byte(line.GetMessage() + "\n")
}

func (f *qualR24SP214ExactMessageFormatter) IsInterfaceNil() bool { return f == nil }

func TestQualR24SP214MainLocalRefusalExit(t *testing.T) {
	if os.Getenv("R24_SP214_MAIN_CHILD") == "1" {
		os.Args = []string{"chainsimulator", "--config", os.Getenv("R24_SP214_MISSING_CONFIG"), "--skip-configs-download", "--fetch-configs-and-close"}
		logger.ClearLogObservers()
		require.NoError(t, logger.AddLogObserver(os.Stdout, &qualR24SP214ExactMessageFormatter{}))
		main()
		// A normal return is distinct from the required CLI exit (1).
		os.Exit(42)
	}
	missing := filepath.Join(t.TempDir(), "not-created.toml")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	exe, err := os.Executable()
	require.NoError(t, err)
	child := exec.CommandContext(ctx, exe, "-test.run=^TestQualR24SP214MainLocalRefusalExit$")
	child.Env = append(os.Environ(), "R24_SP214_MAIN_CHILD=1", "R24_SP214_MISSING_CONFIG="+missing)
	out, err := child.CombinedOutput()
	var exited *exec.ExitError
	require.ErrorAs(t, err, &exited)
	require.Equal(t, 1, exited.ExitCode())
	expected := (&os.PathError{Op: "open", Path: missing, Err: syscall.ENOENT}).Error() + " while loading the config file\n"
	require.Equal(t, expected, string(out))
	require.NoFileExists(t, missing)
}

func TestQualR24SP214LocalStartupPreflightRefusals(t *testing.T) {
	args, scratch, node, proxy := qualR24SP214LocalCLI(t)
	run := func(flags ...string) error {
		return newSimulatorApp().Run(append(append([]string(nil), args...), flags...))
	}
	checkScratch := func(want int) {
		t.Helper()
		entries, err := os.ReadDir(scratch)
		require.NoError(t, err)
		require.Len(t, entries, want)
	}
	require.NoError(t, run("--fetch-configs-and-close"))
	checkScratch(0)

	for _, tc := range []struct{ flag, value, expected string }{
		{"--num-validators-per-shard", "0", "invalid value for the number of validators per shard"},
		{"--num-waiting-validators-per-shard", "-1", "invalid value for the number of waiting validators per shard"},
		{"--num-validators-meta", "0", "invalid value for the number of validators for metachain"},
		{"--num-waiting-validators-meta", "-1", "invalid value for the number of waiting validators for metachain"},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			require.EqualError(t, run("--skip-configs-download", tc.flag, tc.value), tc.expected)
			checkScratch(0)
		})
	}

	// On the same startup path and config, valid validator values reach
	// MkdirTemp. A deliberately absent temporary parent stops native assembly
	// after validation; only one validator flag is changed for each refusal.
	t.Run("validatorControls", func(t *testing.T) {
		missingParent := filepath.Join(scratch, "not-created")
		t.Setenv("TMPDIR", missingParent)
		valid := []string{"--skip-configs-download", "--num-validators-per-shard", "1",
			"--num-waiting-validators-per-shard", "0", "--num-validators-meta", "1",
			"--num-waiting-validators-meta", "0"}
		checkUnchanged := func(t *testing.T) {
			t.Helper()
			require.NoDirExists(t, missingParent)
			for _, dir := range []string{scratch, node, proxy} {
				entries, e := os.ReadDir(dir)
				require.NoError(t, e)
				require.Empty(t, entries)
			}
		}
		control := func(t *testing.T) {
			t.Helper()
			var pathErr *os.PathError
			e := run(valid...)
			require.ErrorAs(t, e, &pathErr)
			require.ErrorIs(t, e, syscall.ENOENT)
			require.Equal(t, "stat", pathErr.Op)
			require.Equal(t, missingParent, pathErr.Path)
			checkUnchanged(t)
		}
		control(t)
		for _, tc := range []struct{ flag, value, expected string }{
			{"--num-validators-per-shard", "0", "invalid value for the number of validators per shard"},
			{"--num-waiting-validators-per-shard", "-1", "invalid value for the number of waiting validators per shard"},
			{"--num-validators-meta", "0", "invalid value for the number of validators for metachain"},
			{"--num-waiting-validators-meta", "-1", "invalid value for the number of waiting validators for metachain"},
		} {
			t.Run(tc.flag, func(t *testing.T) {
				flags := append([]string(nil), valid...)
				for i := 1; i < len(flags); i += 2 {
					if flags[i] == tc.flag {
						flags[i+1] = tc.value
					}
				}
				require.EqualError(t, run(flags...), tc.expected)
				checkUnchanged(t)
				control(t)
			})
		}
	})

	// A pre-existing non-directory is refused before any configuration copy.
	require.NoError(t, os.Remove(node))
	require.NoError(t, os.WriteFile(node, []byte("ordinary file"), 0600))
	require.EqualError(t, run("--fetch-configs-and-close"), "configuration path is not a directory: "+node+" while fetching configs")
	raw, err := os.ReadFile(node)
	require.NoError(t, err)
	require.Equal(t, []byte("ordinary file"), raw)
	checkScratch(0)
	require.NoError(t, os.Remove(node))

	// The actual native config constructor sees the missing input directory.
	// The copy must fail before node construction, genesis keys or listeners.
	app := newSimulatorApp()
	set := flag.NewFlagSet("ordinary-startup", flag.ContinueOnError)
	for _, f := range app.Flags {
		f.Apply(set)
	}
	require.NoError(t, set.Parse(append(append([]string(nil), args[1:]...), "--skip-configs-download")))
	require.NotPanics(t, func() { err = startChainSimulator(cli.NewContext(app, set, nil)) })
	var exited *exec.ExitError
	require.ErrorAs(t, err, &exited)
	require.Equal(t, 1, exited.ExitCode())
	checkScratch(1)
	entries, err := os.ReadDir(scratch)
	require.NoError(t, err)
	require.NoFileExists(t, filepath.Join(scratch, entries[0].Name(), "config", "genesis.json"))
	require.NoDirExists(t, filepath.Join(scratch, entries[0].Name(), "config"))
	require.NoDirExists(t, node)
	require.DirExists(t, proxy)
}
