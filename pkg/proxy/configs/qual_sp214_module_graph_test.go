package configs

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type qualSP214Module struct {
	Path, Version, Dir string
	Replace            *qualSP214Module
	Error              *struct{ Err string }
}

// Go itself resolves both graphs offline. This test does not emulate module
// selection, fetch missing dependencies, start a simulator or accept a baseline.
// It may run as a named-file test before a broken simulator graph can compile.
func TestQualSP214SharedDependencyGraph(t *testing.T) {
	simulatorWork := os.Getenv("SP214_SIMULATOR_WORKSPACE")
	if simulatorWork == "" {
		t.Skip("requires exact offline simulator and node workspaces")
	}
	read := func(root, workspace string) map[string]qualSP214Module {
		t.Helper()
		if !filepath.IsAbs(root) || !filepath.IsAbs(workspace) {
			t.Fatal("absolute source and workspace inputs are required")
		}
		command := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "list", "-m", "-e", "-json", "all")
		command.Dir = root
		for _, variable := range os.Environ() {
			if !strings.HasPrefix(variable, "GOWORK=") {
				command.Env = append(command.Env, variable)
			}
		}
		command.Env = append(command.Env, "GOWORK="+workspace)
		raw, err := command.Output()
		if err != nil {
			t.Fatalf("offline module metadata: %v", err)
		}
		if len(raw) > 1<<20 {
			t.Fatal("module metadata exceeds bounded test input")
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		modules := make(map[string]qualSP214Module)
		for {
			var module qualSP214Module
			err = decoder.Decode(&module)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if module.Error != nil {
				t.Errorf("unavailable selected module %s@%s: %s", module.Path, module.Version, module.Error.Err)
			}
			if _, duplicate := modules[module.Path]; duplicate {
				t.Fatalf("duplicate module identity %s", module.Path)
			}
			modules[module.Path] = module
		}
		return modules
	}
	checkSource := func(root, expected string) {
		t.Helper()
		if !filepath.IsAbs(root) || len(expected) != 40 {
			t.Fatal("exact source path and full commit are required")
		}
		command := exec.Command("git", "-C", root, "rev-parse", "HEAD")
		actual, err := command.Output()
		if err != nil || strings.TrimSpace(string(actual)) != expected {
			t.Fatalf("source identity changed: %s %s %v", root, actual, err)
		}
		command = exec.Command("git", "-C", root, "status", "--porcelain", "--untracked-files=all")
		dirty, err := command.Output()
		if err != nil || len(dirty) != 0 {
			t.Fatalf("source differs from pinned commit: %s %s %v", root, dirty, err)
		}
	}
	nodeRoot := os.Getenv("SP214_NODE_SOURCE")
	checkSource(nodeRoot, os.Getenv("SP214_NODE_COMMIT"))
	node := read(nodeRoot, os.Getenv("SP214_NODE_WORKSPACE"))
	loadedNode, exists := node["github.com/multiversx/mx-chain-go"]
	if !exists {
		t.Fatal("missing selected node module")
	}
	if loadedNode.Replace != nil {
		loadedNode = *loadedNode.Replace
	}
	if filepath.Clean(loadedNode.Dir) != filepath.Clean(nodeRoot) {
		t.Fatal("node workspace selects a different source")
	}
	simulator := read(os.Getenv("SP214_SIMULATOR_SOURCE"), simulatorWork)
	common, exists := node["github.com/multiversx/mx-chain-vm-common-go"]
	if !exists {
		t.Fatal("missing selected native common source")
	}
	checkSource(common.Dir, os.Getenv("SP214_COMMON_COMMIT"))
	effective := func(module qualSP214Module) string {
		if module.Replace != nil {
			module = *module.Replace
		}
		if module.Version == "" || module.Version == "(devel)" {
			return filepath.Clean(module.Dir)
		}
		return module.Path + "@" + module.Version
	}
	shared := 0
	for path, want := range node {
		actual, exists := simulator[path]
		if !exists {
			continue
		}
		shared++
		if effective(actual) != effective(want) {
			t.Errorf("shared dependency %s: simulator=%s node=%s", path, effective(actual), effective(want))
		}
	}
	if shared == 0 {
		t.Fatal("no shared graph was compared")
	}
	for _, path := range []string{"github.com/multiversx/mx-chain-go", "github.com/multiversx/mx-chain-vm-common-go", "github.com/multiversx/mx-chain-vm-go"} {
		want, exists := node[path]
		actual, loaded := simulator[path]
		if !exists || !loaded {
			t.Fatalf("missing native module %s", path)
		}
		t.Logf("effective %s=%s", path, effective(actual))
		if effective(actual) != effective(want) {
			t.Errorf("native module %s differs", path)
		}
	}
}

func TestQualSP214SharedDependencyGraphRejectsWrongSource(t *testing.T) {
	if os.Getenv("SP214_SIMULATOR_WORKSPACE") == "" {
		t.Skip("requires exact offline source/workspace inputs")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(executable, "-test.run=^TestQualSP214SharedDependencyGraph$", "-test.timeout=30s")
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "SP214_NODE_COMMIT=") {
			command.Env = append(command.Env, value)
		}
	}
	command.Env = append(command.Env, "SP214_NODE_COMMIT="+strings.Repeat("0", 40))
	raw, err := command.CombinedOutput()
	if err == nil || !bytes.Contains(raw, []byte("source identity changed:")) {
		t.Fatalf("wrong-source control must be rejected by the identity check: %v %s", err, raw)
	}
}
