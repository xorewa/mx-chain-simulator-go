package configs

import (
	"bufio"
	"golang.org/x/mod/modfile"
	"os"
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
