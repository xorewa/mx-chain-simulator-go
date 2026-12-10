package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	logger "github.com/multiversx/mx-chain-logger-go"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
)

func TestQualR24SP214QualificationManifestReadRefusal(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "missing.json")
	target := filepath.Join(root, "output")
	args := []string{"simulator", "qualification-configs", "--manifest", manifest,
		"--manifest-sha256", "invalid", "--node-source", root, "--proxy-source", root, "--output", target}
	var out bytes.Buffer
	app := newSimulatorApp()
	app.Writer = &out
	err := app.Run(args)
	require.EqualError(t, err, (&os.PathError{Op: "open", Path: manifest, Err: syscall.ENOENT}).Error())
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Empty(t, out.String())
	require.NoFileExists(t, manifest)
	require.NoDirExists(t, target)
	require.NoError(t, os.WriteFile(manifest, []byte("{}"), 0600))
	require.EqualError(t, app.Run(args), "qualification configuration manifest digest differs")
	require.NoDirExists(t, target)
	raw, err := os.ReadFile(manifest)
	require.NoError(t, err)
	require.Equal(t, []byte("{}"), raw)
}

func TestQualR24SP214FetchOnlyMainExit(t *testing.T) {
	const childVariable = "R24_SP214_FETCH_ONLY_CHILD"
	if os.Getenv(childVariable) == "1" {
		logger.ClearLogObservers()
		require.NoError(t, logger.AddLogObserver(os.Stdout, &qualR24SP214ExactMessageFormatter{}))
		root := os.Getenv("R24_SP214_FETCH_ONLY_ROOT")
		t.Setenv("TMPDIR", filepath.Join(root, "not-created"))
		os.Args = []string{"simulator", "--config", filepath.Join(root, "config.toml"),
			"--node-override-config", filepath.Join(root, "override.toml"), "--node-configs", filepath.Join(root, "node"),
			"--proxy-configs", filepath.Join(root, "proxy"), "--fetch-configs-and-close"}
		main()
		fmt.Println("fetch-only action returned normally")
		return
	}
	root := t.TempDir()
	for _, dir := range []string{"node", "proxy"} {
		require.NoError(t, os.Mkdir(filepath.Join(root, dir), 0700))
	}
	for _, file := range []string{"config.toml", "override.toml"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, file), []byte("# ordinary fixture\n"), 0600))
	}
	exe, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.Command(exe, "-test.run=^TestQualR24SP214FetchOnlyMainExit$")
	cmd.Env = append(os.Environ(), childVariable+"=1", "R24_SP214_FETCH_ONLY_ROOT="+root, "GIT_ALLOW_PROTOCOL=file")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Equal(t, 0, cmd.ProcessState.ExitCode())
	const expected = "using the override config files\nfetch-only action returned normally\nPASS\n"
	if testing.CoverMode() != "" {
		// The only additional line is the test binary's own coverage receipt.
		require.Regexp(t, "^using the override config files\nfetch-only action returned normally\nPASS\ncoverage: [0-9]+[.][0-9]+% of statements\n$", string(output))
	} else {
		require.Equal(t, expected, string(output))
	}
	require.NoDirExists(t, filepath.Join(root, "not-created"))
	for _, dir := range []string{"node", "proxy"} {
		entries, e := os.ReadDir(filepath.Join(root, dir))
		require.NoError(t, e)
		require.Empty(t, entries)
	}
}

func TestQualR24SP214StartupOverrideObserverOptional(t *testing.T) {
	args, _, _, _ := qualR24SP214LocalCLI(t)
	app := newSimulatorApp()
	set := flag.NewFlagSet("ordinary-startup", flag.ContinueOnError)
	for _, f := range app.Flags {
		f.Apply(set)
	}
	require.NoError(t, set.Parse(args[1:]))
	ctx := cli.NewContext(app, set, nil)
	var observed []string
	withObserver, err := loadSelectedStartupInputs(ctx, func(files []string) { observed = append(observed, files...) })
	require.NoError(t, err)
	require.Equal(t, []string{args[4]}, observed)
	var without selectedStartupInputs
	require.NotPanics(t, func() { without, err = loadSelectedStartupInputs(ctx, nil) })
	require.NoError(t, err)
	require.Equal(t, withObserver, without)
}
