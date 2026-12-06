package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Exercise only the existing no-fetch, close-before-launch branch of the
// normal app and its ordinary configuration reads. No listener or native
// node/proxy initialization is reached.
func TestQualSP214OrdinaryStartupReadAndClose(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("config", 0700))
	main := filepath.Join("config", "config.toml")
	overrides := filepath.Join("config", "nodeOverrideDefault.toml")
	args := []string{"simulator", "--skip-configs-download", "--fetch-configs-and-close"}

	require.ErrorContains(t, newSimulatorApp().Run(args), "while loading the config file")
	require.NoError(t, os.WriteFile(main, []byte("[config.simulator]\nserver-port = 8123\n"), 0600))
	require.ErrorContains(t, newSimulatorApp().Run(args), "while loading the node override config files")
	require.NoError(t, os.WriteFile(overrides, []byte(`OverridableConfigTomlValues = [{ File = "display.toml", Path = "Label", Value = "first" }]`), 0600))
	before, err := os.ReadDir("config")
	require.NoError(t, err)
	require.NoError(t, newSimulatorApp().Run(args))
	after, err := os.ReadDir("config")
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.NoDirExists(t, filepath.Join("config", "node"))
	require.NoDirExists(t, filepath.Join("config", "proxy"))
}

// Ordinary incomplete inputs must be reported as a read failure rather than
// an emitted metadata report. No synthetic compiled identity is injected.
func TestQualSP214OrdinaryBindingCommandReadFailures(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("config", 0700))
	var out bytes.Buffer
	run := func(args ...string) error {
		out.Reset()
		app := newSimulatorApp()
		app.Writer = &out
		return app.Run(append([]string{"simulator", "qualification-config-binding"}, args...))
	}
	require.ErrorContains(t, run(), "missing qualification argument manifest")
	require.Empty(t, out.String())
	manifest := []byte("{}")
	sum := sha256.Sum256(manifest)
	manifestHash := hex.EncodeToString(sum[:])
	require.ErrorContains(t, run("--manifest", "manifest.json"), "missing qualification argument manifest-sha256")
	require.Empty(t, out.String())
	require.ErrorContains(t, run("--manifest", "manifest.json", "--manifest-sha256", manifestHash), "cannot read qualification configuration manifest")
	require.Empty(t, out.String())
	require.NoError(t, os.WriteFile("manifest.json", manifest, 0600))
	args := []string{"--manifest", "manifest.json", "--manifest-sha256", manifestHash}
	require.ErrorContains(t, run(args...), "cannot load selected ordinary startup inputs")
	require.Empty(t, out.String())
	require.NoError(t, os.WriteFile(filepath.Join("config", "config.toml"), []byte("[config.simulator]\nserver-port = 8123\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join("config", "nodeOverrideDefault.toml"), []byte("OverridableConfigTomlValues = [\n"), 0600))
	require.ErrorContains(t, run(args...), "cannot load selected ordinary startup inputs")
	require.Empty(t, out.String())
}

// The new typed source report is a separate metadata-only command sharing
// the ordinary app selection, not a replacement for ordinary startup.
func TestQualSP214OrdinaryNativeInputCommandReadFailure(t *testing.T) {
	var out bytes.Buffer
	app := newSimulatorApp()
	app.Writer = &out
	require.ErrorContains(t, app.Run([]string{"simulator", "qualification-native-ordinary-inputs"}), "missing qualification argument manifest")
	require.Empty(t, out.String())
}
