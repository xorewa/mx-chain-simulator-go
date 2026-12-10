//go:build drwa_qualification

package configs

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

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
		// The standalone Node main module and versioned replacement are
		// proved equivalent by checkNativeSelection below.
		if path == qualSP214NodeModule && inputs.simWork == "off" {
			continue
		}
		if actual.effectiveIdentity() != want.effectiveIdentity() {
			t.Errorf("shared dependency %s: simulator=%s node=%s", path, actual.effectiveIdentity(), want.effectiveIdentity())
		}
	}
	if shared == 0 {
		t.Fatal("no shared graph was compared")
	}
	if err = inputs.checkNativeSelection(simulator, node); err != nil {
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
