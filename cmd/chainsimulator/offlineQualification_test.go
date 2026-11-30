package main

import (
	"bytes"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestQualificationConfigsCommandIsSeparate(t *testing.T) {
	app := newSimulatorApp()
	var output bytes.Buffer
	app.Writer = &output
	require.NoError(t, app.Run([]string{"chainsimulator", "qualification-configs", "--help"}))
	require.Contains(t, output.String(), "manifest-sha256")
	require.Contains(t, output.String(), "without launching the simulator")
}

func TestQualificationConfigsCommandValidatesArguments(t *testing.T) {
	app := newSimulatorApp()
	require.ErrorContains(t, app.Run([]string{"chainsimulator", "qualification-configs"}), "missing qualification argument")
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	root := t.TempDir()
	args := []string{"chainsimulator", "qualification-configs", "--manifest", manifest, "--manifest-sha256", "invalid", "--node-source", root, "--proxy-source", root, "--output", filepath.Join(root, "out")}
	require.Error(t, newSimulatorApp().Run(args))
	require.NoError(t, os.WriteFile(manifest, []byte("{}"), 0600))
	require.ErrorContains(t, newSimulatorApp().Run(args), "manifest digest differs")
}
