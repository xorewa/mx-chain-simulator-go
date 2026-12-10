//go:build drwa_qualification

package configs

import (
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestQualSP214NativeSelectionControls(t *testing.T) {
	inputs, err := qualSP214AdmitCaseInputs()
	require.NoError(t, err)
	node, err := qualSP214ReadModules(inputs.node, inputs.nodeWork, qualSP214NativeModules...)
	require.NoError(t, err)
	require.NoError(t, inputs.checkNativeSelection(inputs.modules, node))

	t.Run("selected factory source", func(t *testing.T) {
		codeFile := qualSP214SelectedFactoryCodeFile()
		require.NoError(t, qualSP214CheckSelectedFactorySource(inputs, codeFile))
		require.ErrorContains(t, qualSP214CheckSelectedFactorySource(inputs, filepath.Join(t.TempDir(), "node", "chainSimulator", "configs", "configs.go")), "actual native factory differs")
		require.ErrorContains(t, qualSP214CheckSelectedFactorySource(inputs, codeFile+".other"), "actual native factory differs")
		missing := inputs
		missing.modules = qualSP214CopyModules(inputs.modules)
		delete(missing.modules, qualSP214NodeModule)
		require.ErrorContains(t, qualSP214CheckSelectedFactorySource(missing, codeFile), "directory unavailable")
		if inputs.simWork == "off" {
			localFile := filepath.Join(inputs.node, "node", "chainSimulator", "configs", "configs.go")
			require.ErrorContains(t, qualSP214CheckSelectedFactorySource(inputs, localFile), "actual native factory differs")
			local := inputs
			local.modules = qualSP214CopyModules(inputs.modules)
			local.modules[qualSP214NodeModule] = qualSP214Module{Path: qualSP214NodeModule, Dir: inputs.node}
			require.ErrorContains(t, qualSP214CheckSelectedFactorySource(local, localFile), "must use versioned module")
		}
	})

	t.Run("different node directory", func(t *testing.T) {
		bad := inputs
		bad.node = t.TempDir()
		require.ErrorContains(t, bad.checkNativeSelection(inputs.modules, node),
			"effective node differs from admitted config source")
	})
	t.Run("workspaces disagree", func(t *testing.T) {
		other := qualSP214CopyModules(node)
		vm := other[qualSP214VMModule].effective()
		vm.Dir = t.TempDir()
		other[qualSP214VMModule] = qualSP214Module{Path: qualSP214VMModule, Replace: &vm}
		require.ErrorContains(t, inputs.checkNativeSelection(inputs.modules, other),
			"effective native graph disagrees for "+qualSP214VMModule)
	})
	t.Run("both workspaces name a different VM version", func(t *testing.T) {
		other := qualSP214CopyModules(inputs.modules)
		vm := other[qualSP214VMModule].effective()
		vm.Version = "v0.0.0"
		other[qualSP214VMModule] = qualSP214Module{Path: qualSP214VMModule, Replace: &vm}
		otherNode := qualSP214CopyModules(node)
		otherNode[qualSP214VMModule] = other[qualSP214VMModule]
		require.ErrorContains(t, inputs.checkNativeSelection(other, otherNode),
			"VM must be the admitted versioned module")
	})
	if inputs.simWork == "off" {
		t.Run("wrong versioned revision", func(t *testing.T) {
			other := qualSP214CopyModules(inputs.modules)
			n := other[qualSP214NodeModule]
			e := n.effective()
			e.Version = "v0.0.0-20261207063541-000000000000"
			n.Replace = &e
			other[qualSP214NodeModule] = n
			require.ErrorContains(t, inputs.checkNativeSelection(other, node), "versioned replacement revision differs")
		})
		t.Run("wrong versioned timestamp", func(t *testing.T) {
			other := qualSP214CopyModules(inputs.modules)
			n := other[qualSP214NodeModule]
			e := n.effective()
			e.Version = "v0.0.0-20000101000000-" + inputs.pin[:12]
			n.Replace = &e
			other[qualSP214NodeModule] = n
			require.ErrorContains(t, inputs.checkNativeSelection(other, node), "versioned replacement timestamp differs")
		})
		t.Run("wrong versioned module-file checksum", func(t *testing.T) {
			other := qualSP214CopyModules(inputs.modules)
			n := other[qualSP214NodeModule]
			e := n.effective()
			e.GoModSum = "h1:not-admitted"
			n.Replace = &e
			other[qualSP214NodeModule] = n
			require.ErrorContains(t, inputs.checkNativeSelection(other, node), "versioned module-file checksum differs")
		})
		t.Run("different versioned module-file bytes", func(t *testing.T) {
			other := qualSP214CopyModules(inputs.modules)
			n := other[qualSP214NodeModule]
			e := n.effective()
			e.GoMod = filepath.Join(t.TempDir(), "go.mod")
			require.NoError(t, os.WriteFile(e.GoMod, []byte("module example.invalid/fixture\n"), 0600))
			n.Replace = &e
			other[qualSP214NodeModule] = n
			require.ErrorContains(t, inputs.checkNativeSelection(other, node), "versioned module-file bytes differ")
		})
		t.Run("wrong versioned checksum", func(t *testing.T) {
			other := qualSP214CopyModules(inputs.modules)
			n := other[qualSP214NodeModule]
			e := n.effective()
			e.Sum = "h1:not-admitted"
			n.Replace = &e
			other[qualSP214NodeModule] = n
			require.ErrorContains(t, inputs.checkNativeSelection(other, node), "versioned archive differs")
		})
		t.Run("different expanded module", func(t *testing.T) {
			other := qualSP214CopyModules(inputs.modules)
			n := other[qualSP214NodeModule]
			e := n.effective()
			e.Dir = t.TempDir()
			n.Replace = &e
			other[qualSP214NodeModule] = n
			require.ErrorContains(t, inputs.checkNativeSelection(other, node), "versioned module source bytes differ")
		})
	}
}

func TestQualSP214ExecutableIdentityControls(t *testing.T) {
	inputs, err := qualSP214AdmitCaseInputs()
	require.NoError(t, err)
	executable, err := os.Executable()
	require.NoError(t, err)

	t.Run("different linked Go source", func(t *testing.T) {
		other := qualSP214CopyModules(inputs.modules)
		node := other[qualSP214NodeModule]
		replacement := node.effective()
		replacement.Dir = t.TempDir()
		node.Replace = &replacement
		other[qualSP214NodeModule] = node
		_, err := qualSP214CheckExecutable(executable, other, qualSP214ReadMappings)
		require.ErrorContains(t, err, "compiled test source differs for "+qualSP214NodeModule)
	})
	t.Run("missing mapping observation", func(t *testing.T) {
		// No changes to the executable, loaded library, or process.
		_, err := qualSP214CheckExecutable(executable, inputs.modules, func() ([]byte, error) { return nil, nil })
		require.ErrorContains(t, err, "admitted native VM library is not mapped")
	})
	t.Run("different RUNPATH library", func(t *testing.T) {
		library := filepath.Join(inputs.modules[qualSP214VMModule].effective().Dir, "wasmer2", qualSP214VMLibrary)
		body, err := os.ReadFile(library)
		require.NoError(t, err)
		other := filepath.Join(t.TempDir(), qualSP214VMLibrary)
		require.NoError(t, os.WriteFile(other, body, 0600))
		// The copy has identical bytes and is never mapped. The actual
		// executable must reject the different expectation at RUNPATH,
		// before consulting process mappings.
		_, err = qualSP214CheckExecutableBindings(executable, inputs.modules, other,
			os.Getenv("SP214_VM_LIBRARY_SHA256"), qualSP214ReadMappings)
		require.ErrorContains(t, err, "compiled native RUNPATH selects a different library")
	})
}
