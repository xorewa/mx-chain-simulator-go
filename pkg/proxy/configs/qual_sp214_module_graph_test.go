package configs

import (
	"bufio"
	"encoding/json"
	"golang.org/x/mod/modfile"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type qualSP214Module struct {
	Path, Version, Dir, Sum, GoMod, GoModSum string
	Replace                                  *qualSP214Module
	Error                                    *struct{ Err string }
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

// Finding 1: name the immutable distributable node in the committed module
// rather than a mutable checkout. Resolve the standalone module graph, so a
// historical qualification workspace cannot hide a different active pin.
func TestQualSP214ExactActiveNodePin(t *testing.T) {
	const upstream = "github.com/multiversx/mx-chain-go"
	const fork = "github.com/xorewa/mx-chain-go"
	const version = "v0.0.0-20261207063541-286d0e659096"
	const archiveSum = "h1:Ssf7eHAOM7Bm4SPkSPobaVoOI52r8BkW+h1sEYIzT8A="
	const modSum = "h1:TV2QyTv7sNdXYqB1jBPgIVzPFltz9h3WP56rtX7frt0="
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate simulator source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := modfile.Parse("go.mod", raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, r := range manifest.Replace {
		if r.Old.Path != upstream {
			continue
		}
		count++
		if r.Old.Version != "" || r.New.Path != fork || r.New.Version != version {
			t.Fatalf("unexpected node replacement: %v", r)
		}
	}
	if count != 1 {
		t.Fatalf("expected exactly one node replacement, got %d", count)
	}

	raw, err = os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{fork + " " + version + " " + archiveSum, fork + " " + version + "/go.mod " + modSum} {
		if !strings.Contains("\n"+string(raw), "\n"+entry+"\n") {
			t.Fatalf("missing exact checksum: %s", entry)
		}
	}
	cmd := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "list", "-m", "-json", upstream)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly", "GOPROXY=off", "GOSUMDB=off")
	raw, err = cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var selected qualSP214Module
	if err = json.Unmarshal(raw, &selected); err != nil {
		t.Fatal(err)
	}
	if selected.Path != upstream || selected.Replace == nil || selected.Replace.Path != fork || selected.Replace.Version != version || selected.Replace.Sum != archiveSum {
		t.Fatalf("unexpected resolved node identity: %+v", selected.Replace)
	}
}
