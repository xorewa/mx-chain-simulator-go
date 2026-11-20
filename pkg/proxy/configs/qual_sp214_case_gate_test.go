package configs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/multiversx/mx-chain-simulator-go/testscommon"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"golang.org/x/mod/sumdb/dirhash"
)

// This is a qualification pre-case gate, not a native authority or source-lock
// acceptance. Cases cannot start from unchecked caller paths or copied configs.
// The owner supplies exact source inputs; Go's existing Hash1 binds even an
// uncommitted producer candidate without inventing a protocol hash/namespace.
type qualSP214CaseInputs struct{ simulator, node, pin string }

func qualSP214Git(root string, args ...string) ([]byte, error) {
	argv := append([]string{"-c", "protocol.allow=never", "-C", root}, args...)
	cmd := exec.Command("git", argv...)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
	return cmd.Output()
}

func qualSP214CheckCommit(root, pin string, clean bool) error {
	if !filepath.IsAbs(root) || len(pin) != 40 {
		return fmt.Errorf("exact source path/full commit required: %s", root)
	}
	head, err := qualSP214Git(root, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(head)) != pin {
		return fmt.Errorf("source identity changed: %s %s %v", root, head, err)
	}
	if clean {
		dirty, e := qualSP214Git(root, "status", "--porcelain", "--untracked-files=all")
		if e != nil || len(dirty) != 0 {
			return fmt.Errorf("source differs from pinned commit: %s %s %v", root, dirty, e)
		}
	}
	return nil
}

func qualSP214AdmitCaseInputs() (qualSP214CaseInputs, error) {
	var in qualSP214CaseInputs
	for _, key := range []string{"SP214_SIMULATOR_SOURCE", "SP214_SIMULATOR_COMMIT", "SP214_SIMULATOR_SOURCE_SUM", "SP214_NODE_SOURCE", "SP214_NODE_COMMIT", "SP214_COMMON_COMMIT", "SP214_NODE_WORKSPACE", "SP214_SIMULATOR_WORKSPACE"} {
		if os.Getenv(key) == "" {
			return in, fmt.Errorf("missing required pre-case input %s", key)
		}
	}
	for _, key := range []string{"GOTOOLCHAIN", "GOENV", "GOPROXY", "GOSUMDB"} {
		want := "off"
		if key == "GOTOOLCHAIN" {
			want = "local"
		}
		if os.Getenv(key) != want {
			return in, fmt.Errorf("pre-case offline tool setting %s must be %s", key, want)
		}
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return in, fmt.Errorf("compiled source locator unavailable")
	}
	actual := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	in = qualSP214CaseInputs{os.Getenv("SP214_SIMULATOR_SOURCE"), os.Getenv("SP214_NODE_SOURCE"), os.Getenv("SP214_NODE_COMMIT")}
	if filepath.Clean(in.simulator) != actual {
		return in, fmt.Errorf("simulator path is not the actual compiled source: %s != %s", in.simulator, actual)
	}
	if err := qualSP214CheckCommit(in.simulator, os.Getenv("SP214_SIMULATOR_COMMIT"), false); err != nil {
		return in, err
	}
	names, err := qualSP214Git(in.simulator, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return in, err
	}
	files := strings.Split(strings.TrimSuffix(string(names), "\x00"), "\x00")
	actualSum, err := dirhash.Hash1(files, func(name string) (io.ReadCloser, error) { return os.Open(filepath.Join(in.simulator, name)) })
	if err != nil {
		return in, err
	}
	if actualSum != os.Getenv("SP214_SIMULATOR_SOURCE_SUM") {
		return in, fmt.Errorf("simulator source bytes differ from admitted source sum")
	}
	if err = qualSP214CheckCommit(in.node, in.pin, true); err != nil {
		return in, err
	}
	for _, key := range []string{"SP214_NODE_WORKSPACE", "SP214_SIMULATOR_WORKSPACE"} {
		if !filepath.IsAbs(os.Getenv(key)) {
			return in, fmt.Errorf("absolute workspace required: %s", key)
		}
	}
	if os.Getenv("GOWORK") != os.Getenv("SP214_SIMULATOR_WORKSPACE") {
		return in, fmt.Errorf("executing workspace differs from admitted simulator workspace")
	}
	cmd := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "list", "-m", "-json", "github.com/multiversx/mx-chain-vm-common-go")
	cmd.Dir = in.simulator
	raw, err := cmd.Output()
	if err != nil {
		return in, err
	}
	var common qualSP214Module
	if err = json.Unmarshal(raw, &common); err != nil {
		return in, err
	}
	if common.Replace != nil {
		common = *common.Replace
	}
	if err = qualSP214CheckCommit(common.Dir, os.Getenv("SP214_COMMON_COMMIT"), true); err != nil {
		return in, err
	}
	return in, nil
}

// Expected bytes come directly from the admitted pinned Git tree, independently
// of the fetch/copy implementation. Both directions are checked, including extra
// files/directories and symlinks. This gate runs after fetch/existing/skip loading
// and BEFORE any native simulator case; standalone runtime remains unadmitted.
func qualSP214AdmitNodeConfigs(in qualSP214CaseInputs, target string) error {
	prefix := "cmd/node/config/"
	raw, err := qualSP214Git(in.node, "ls-tree", "-rz", in.pin, "--", "cmd/node/config")
	if err != nil {
		return err
	}
	expected := make(map[string][]byte)
	dirs := map[string]bool{".": true}
	for _, entry := range bytes.Split(raw, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		pieces := bytes.SplitN(entry, []byte{'\t'}, 2)
		if len(pieces) != 2 {
			return fmt.Errorf("invalid pinned config tree entry")
		}
		header := strings.Fields(string(pieces[0]))
		name := string(pieces[1])
		if len(header) != 3 || header[1] != "blob" || (header[0] != "100644" && header[0] != "100755") || !strings.HasPrefix(name, prefix) {
			return fmt.Errorf("unsupported pinned config member: %s", name)
		}
		rel := strings.TrimPrefix(name, prefix)
		body, e := qualSP214Git(in.node, "cat-file", "blob", header[2])
		if e != nil {
			return e
		}
		expected[filepath.FromSlash(rel)] = body
		for d := filepath.Dir(filepath.FromSlash(rel)); d != "."; d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	if len(expected) == 0 {
		return fmt.Errorf("pinned config tree is empty")
	}
	seen := make(map[string]bool)
	err = filepath.WalkDir(target, func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(target, name)
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink is not an admitted config: %s", rel)
		}
		if d.IsDir() {
			if !dirs[rel] {
				return fmt.Errorf("extra config directory: %s", rel)
			}
			return nil
		}
		want, exists := expected[rel]
		if !exists {
			return fmt.Errorf("extra config file: %s", rel)
		}
		actual, e := os.ReadFile(name)
		if e != nil {
			return e
		}
		if !bytes.Equal(want, actual) {
			return fmt.Errorf("config differs from pinned compiled source: %s", rel)
		}
		seen[rel] = true
		return nil
	})
	if err != nil {
		return err
	}
	if len(seen) != len(expected) {
		return fmt.Errorf("missing pinned config members: got %d want %d", len(seen), len(expected))
	}
	return nil
}

func TestQualSP214PreCaseRejectsMissingAndSubstitutedInputs(t *testing.T) {
	if _, err := qualSP214AdmitCaseInputs(); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"SP214_SIMULATOR_SOURCE", "SP214_SIMULATOR_COMMIT", "SP214_SIMULATOR_SOURCE_SUM", "SP214_NODE_SOURCE", "SP214_NODE_COMMIT", "SP214_COMMON_COMMIT", "SP214_NODE_WORKSPACE", "SP214_SIMULATOR_WORKSPACE"} {
		t.Run("missing_"+key, func(t *testing.T) {
			t.Setenv(key, "")
			if _, err := qualSP214AdmitCaseInputs(); err == nil {
				t.Fatal("missing input admitted")
			}
		})
	}
	for key, value := range map[string]string{"SP214_SIMULATOR_SOURCE": t.TempDir(), "SP214_SIMULATOR_COMMIT": strings.Repeat("0", 40), "SP214_SIMULATOR_SOURCE_SUM": "h1:unadmitted", "SP214_NODE_COMMIT": strings.Repeat("0", 40), "SP214_COMMON_COMMIT": strings.Repeat("0", 40), "GOPROXY": "direct"} {
		t.Run("substituted_"+key, func(t *testing.T) {
			t.Setenv(key, value)
			if _, err := qualSP214AdmitCaseInputs(); err == nil {
				t.Fatal("substituted input admitted")
			}
		})
	}
}

func TestQualSP214PreCaseRejectsConfigurationSubstitution(t *testing.T) {
	inputs, err := qualSP214AdmitCaseInputs()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"wrong-body", "extra-file", "extra-directory", "missing-file", "symlink", "fetched-marker"} {
		t.Run(mode, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "configs")
			if mode == "fetched-marker" {
				f, e := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{CloneCalled: func(_ string, root string) error {
					dir := filepath.Join(root, "cmd", "node", "config")
					if e := os.MkdirAll(dir, 0700); e != nil {
						return e
					}
					return os.WriteFile(filepath.Join(dir, "config.toml"), []byte("synthetic wrong clone"), 0600)
				}})
				if e != nil {
					t.Fatal(e)
				}
				e = f.FetchNodeConfigs(&debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Version: "v2.1.9"}}}, target)
				if e != nil {
					t.Fatal(e)
				}
			} else {
				if e := copyFolderWithAllFiles(filepath.Join(inputs.node, "cmd", "node", "config"), target); e != nil {
					t.Fatal(e)
				}
				name := filepath.Join(target, "config.toml")
				switch mode {
				case "wrong-body":
					err = os.WriteFile(name, []byte("synthetic wrong existing body"), 0600)
				case "extra-file":
					err = os.WriteFile(filepath.Join(target, "unadmitted"), []byte("extra"), 0600)
				case "extra-directory":
					err = os.Mkdir(filepath.Join(target, "unadmitted"), 0700)
				case "missing-file":
					err = os.Remove(name)
				case "symlink":
					if err = os.Remove(name); err == nil {
						err = os.Symlink(filepath.Join(inputs.node, "cmd", "node", "config", "config.toml"), name)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err = qualSP214AdmitNodeConfigs(inputs, target); err == nil {
				t.Fatal("unbound configuration passed pre-case gate")
			}
		})
	}
}
