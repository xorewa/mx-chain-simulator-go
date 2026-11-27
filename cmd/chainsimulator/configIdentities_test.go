package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
)

func TestQualSP214ConfigIdentitiesCommandReportsSelectedInputs(t *testing.T) {
	dir := t.TempDir()
	inputs := []struct {
		name, role, text string
	}{
		{"main.toml", "main", "[config.logs]\nlog-file-prefix = \"measurement-only\"\n"},
		{"nodeOverrideDefault.toml", "node_override", "OverridableConfigTomlValues = [{ File = \"display.toml\", Path = \"Label\", Value = \"sample\" }]\n"},
		{"additional.toml", "node_override", "# ordinary supplementary configuration\nOverridableConfigTomlValues = [{ File = \"display.toml\", Path = \"Label\", Value = \"sample\" }]\n"},
	}
	paths := make([]string, len(inputs))
	expected := configInputIdentityReport{Scope: configIdentitiesScope}
	for i, entry := range inputs {
		paths[i] = filepath.Join(dir, entry.name)
		raw := []byte(entry.text)
		require.NoError(t, os.WriteFile(paths[i], raw, 0600))
		sum := sha256.Sum256(raw)
		expected.Members = append(expected.Members, configInputIdentity{
			Role: entry.role, Ordinal: i, Size: len(raw), SHA256: hex.EncodeToString(sum[:]),
		})
	}

	app := newSimulatorApp()
	var output bytes.Buffer
	app.Writer = &output
	app.Action = func(_ *cli.Context) error {
		t.Fatal("configuration identity reporting must not start the simulator")
		return nil
	}
	require.NoError(t, app.Run([]string{
		"simulator", "--config", paths[0], "--node-override-config",
		strings.Join(paths[1:], ","), "config-identities",
	}))
	var actual configInputIdentityReport
	require.NoError(t, json.Unmarshal(output.Bytes(), &actual))
	require.Equal(t, expected, actual)
	require.NotContains(t, output.String(), dir)
	require.NotContains(t, output.String(), "measurement-only")
}

func TestQualSP214ConfigIdentitiesCommandUsesOrdinaryDefaultSelection(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.Mkdir("config", 0700))
	require.NoError(t, os.WriteFile(filepath.Join("config", "config.toml"), []byte("[config.logs]\n"), 0600))
	defaultBytes := []byte("OverridableConfigTomlValues = [{ File = \"display.toml\", Path = \"Label\", Value = \"sample\" }]\n")
	require.NoError(t, os.WriteFile(filepath.Join("config", "nodeOverrideDefault.toml"), defaultBytes, 0600))
	extraBytes := []byte("# local reporting fixture\nOverridableConfigTomlValues = [{ File = \"display.toml\", Path = \"Label\", Value = \"sample\" }]\n")
	require.NoError(t, os.WriteFile("extra.toml", extraBytes, 0600))

	app := newSimulatorApp()
	var output bytes.Buffer
	app.Writer = &output
	app.Action = func(_ *cli.Context) error {
		t.Fatal("configuration identity reporting must not start the simulator")
		return nil
	}
	require.NoError(t, app.Run([]string{"simulator", "--node-override-config", "extra.toml", "config-identities"}))
	var actual configInputIdentityReport
	require.NoError(t, json.Unmarshal(output.Bytes(), &actual))
	require.Len(t, actual.Members, 3)
	defaultSum, extraSum := sha256.Sum256(defaultBytes), sha256.Sum256(extraBytes)
	require.Equal(t, hex.EncodeToString(defaultSum[:]), actual.Members[1].SHA256)
	require.Equal(t, hex.EncodeToString(extraSum[:]), actual.Members[2].SHA256)
}

func TestQualSP214ConfigIdentitiesOrdinaryReadFailure(t *testing.T) {
	report, err := selectedConfigIdentities(filepath.Join(t.TempDir(), "missing.toml"), nil)
	require.EqualError(t, err, "cannot read selected main configuration member 0")
	require.Empty(t, report.Members)
}

func TestQualSP214ConfigIdentitiesOrdinaryOverrideDecodeFailure(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.toml")
	invalid := filepath.Join(dir, "override.toml")
	require.NoError(t, os.WriteFile(main, []byte("[config.logs]\n"), 0600))
	require.NoError(t, os.WriteFile(invalid, []byte("ordinary = [\n"), 0600))
	report, err := selectedConfigIdentities(main, []string{invalid})
	require.EqualError(t, err, "cannot decode selected node_override configuration member 1")
	require.Empty(t, report.Members)
}

func TestQualSP214ConfigIdentitiesCommandReportsOrdinaryReadFailure(t *testing.T) {
	app := newSimulatorApp()
	var output bytes.Buffer
	app.Writer = &output
	app.Action = func(_ *cli.Context) error {
		t.Fatal("configuration identity reporting must not start the simulator")
		return nil
	}
	err := app.Run([]string{"simulator", "--config", filepath.Join(t.TempDir(), "missing.toml"), "config-identities"})
	require.EqualError(t, err, "cannot read selected main configuration member 0")
	require.Empty(t, output.Bytes())
}

func TestQualSP214ConfigIdentitiesCommandAppearsInHelp(t *testing.T) {
	app := newSimulatorApp()
	var output bytes.Buffer
	app.Writer = &output
	app.Action = func(_ *cli.Context) error {
		t.Fatal("help must not start the simulator")
		return nil
	}
	require.NoError(t, app.Run([]string{"simulator", "--help"}))
	if !strings.Contains(output.String(), "config-identities - Report selected local main and override configuration file identities") {
		t.Fatal("configuration identity command is not listed in help")
	}
}
