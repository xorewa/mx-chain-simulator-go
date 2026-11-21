package configs

import (
	"bufio"
	"bytes"
	"golang.org/x/mod/modfile"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type qualSP214Module struct {
	Path, Version, Dir, Sum string
	Replace                 *qualSP214Module
	Error                   *struct{ Err string }
}

func (m qualSP214Module) effective() qualSP214Module {
	if m.Replace != nil {
		return *m.Replace
	}
	return m
}

func (m qualSP214Module) effectiveIdentity() string {
	m = m.effective()
	if m.Version == "" {
		return m.Dir
	}
	return m.Path + "@" + m.Version
}

// Read the whole shared graph separately from the per-case native identity
// gate. Neither the metadata tool nor this test starts a simulator.
func TestQualSP214SharedDependencyGraph(t *testing.T) {
	inputs, err := qualSP214AdmitCaseInputs()
	if err != nil {
		t.Fatal(err)
	}
	node, err := qualSP214ReadModules(inputs.node, inputs.nodeWork, "all")
	if err != nil {
		t.Fatal(err)
	}
	simulator, err := qualSP214ReadModules(inputs.simulator, inputs.simWork, "all")
	if err != nil {
		t.Fatal(err)
	}
	shared := 0
	for path, want := range node {
		actual, exists := simulator[path]
		if !exists {
			continue
		}
		shared++
		if actual.effectiveIdentity() != want.effectiveIdentity() {
			t.Errorf("shared dependency %s: simulator=%s node=%s", path, actual.effectiveIdentity(), want.effectiveIdentity())
		}
	}
	if shared == 0 {
		t.Fatal("no shared graph was compared")
	}
	if err = qualSP214CheckNativeSelection(inputs.node, os.Getenv("SP214_COMMON_COMMIT"), simulator, node); err != nil {
		t.Fatal(err)
	}
	for _, path := range qualSP214NativeModules {
		t.Logf("effective %s=%s", path, simulator[path].effectiveIdentity())
	}
}

func TestQualSP214SharedDependencyGraphRejectsWrongSource(t *testing.T) {
	if _, err := qualSP214AdmitCaseInputs(); err != nil {
		t.Fatal(err)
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

// Workspaces must not hide missing sums in the committed replacement graph.
func TestQualSP214CommittedReplacementSums(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate compiled simulator source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	mod, err := modfile.Parse("go.mod", raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	sums, err := os.Open(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	defer sums.Close()
	entries := make(map[string]string)
	scanner := bufio.NewScanner(sums)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 3 {
			t.Fatalf("malformed sum entry: %q", scanner.Text())
		}
		key := fields[0] + " " + fields[1]
		if previous, exists := entries[key]; exists && previous != fields[2] {
			t.Fatalf("conflicting sum for %s", key)
		}
		entries[key] = fields[2]
	}
	if err = scanner.Err(); err != nil {
		t.Fatal(err)
	}
	for _, replacement := range mod.Replace {
		if replacement.New.Version == "" {
			t.Errorf("committed local replacement is forbidden: %s", replacement.New.Path)
			continue
		}
		key := replacement.New.Path + " " + replacement.New.Version + "/go.mod"
		if _, exists := entries[key]; !exists {
			t.Errorf("committed replacement lacks go.mod sum: %s", key)
		}
	}
}
