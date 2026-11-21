package configs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"debug/gosym"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

const (
	qualSP214NodeModule   = "github.com/multiversx/mx-chain-go"
	qualSP214CommonModule = "github.com/multiversx/mx-chain-vm-common-go"
	qualSP214VMModule     = "github.com/multiversx/mx-chain-vm-go"
	qualSP214VMVersion    = "v1.5.52"
	qualSP214VMLibrary    = "libvmexeccapi.so"
)

var qualSP214NativeModules = []string{qualSP214NodeModule, qualSP214CommonModule, qualSP214VMModule}

// Use linked function definitions on the native assembly path. Inlined
// closures and cgo wrappers can legitimately carry unrelated source paths.
var qualSP214SourceAnchors = map[string]map[string]string{
	qualSP214NodeModule: {
		"/node/chainSimulator.NewBaseChainSimulator":               "node/chainSimulator/chainSimulator.go",
		"/node/chainSimulator/configs.CreateChainSimulatorConfigs": "node/chainSimulator/configs/configs.go",
	},
	qualSP214CommonModule: {
		".(*CodeMetadata).ToBytes": "codeMetadata.go",
	},
	qualSP214VMModule: {
		"/wasmer2.CreateExecutor": "wasmer2/wasmer2Executor.go",
	},
}

func qualSP214CheckFile(path, expected string) (os.FileInfo, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("absolute admitted input path required: %s", path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if resolved != path {
		return nil, fmt.Errorf("admitted path is not canonical: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("admitted input is not a regular file: %s", path)
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return nil, err
	}
	if hex.EncodeToString(h.Sum(nil)) != expected {
		return nil, fmt.Errorf("admitted file SHA-256 mismatch: %s", path)
	}
	return fi, nil
}

func qualSP214CheckWorkspace(path, workHash, sumHash string) error {
	if _, err := qualSP214CheckFile(path, workHash); err != nil {
		return err
	}
	if sumHash == "absent" {
		if _, err := os.Lstat(path + ".sum"); os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("unexpected workspace checksum file: %s.sum", path)
	}
	_, err := qualSP214CheckFile(path+".sum", sumHash)
	return err
}

// The caller must independently admit the case oracle under the owning rules.
// This byte check binds that admitted input to execution; it grants no approval.
func qualSP214CheckCaseOracle() error {
	path, digest := os.Getenv("SP214_CASE_ORACLE"), os.Getenv("SP214_CASE_ORACLE_SHA256")
	if path == "" || digest == "" {
		return fmt.Errorf("missing admitted SP2-14 case oracle")
	}
	_, err := qualSP214CheckFile(path, digest)
	return err
}

func qualSP214ReadModules(root, work string, modules ...string) (map[string]qualSP214Module, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	args := append([]string{"list", "-m", "-json"}, modules...)
	cmd := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), args...)
	cmd.Dir = root
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GOWORK=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GOWORK="+work)
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("offline module metadata in %s: %w", root, err)
	}
	if len(raw) > 1<<20 {
		return nil, fmt.Errorf("module metadata exceeds bound")
	}
	result := make(map[string]qualSP214Module)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for {
		var module qualSP214Module
		if err := decoder.Decode(&module); err != nil {
			if err == io.EOF {
				return result, nil
			}
			return nil, err
		}
		if module.Path == "" || module.Error != nil {
			return nil, fmt.Errorf("unavailable selected module %s", module.Path)
		}
		if _, exists := result[module.Path]; exists {
			return nil, fmt.Errorf("duplicate module %s", module.Path)
		}
		result[module.Path] = module
	}
}

func qualSP214CheckNativeSelection(nodeRoot, commonCommit string, simulator, node map[string]qualSP214Module) error {
	for _, name := range qualSP214NativeModules {
		a, aOK := simulator[name]
		b, bOK := node[name]
		if !aOK || !bOK || a.effectiveIdentity() != b.effectiveIdentity() ||
			a.effective().Dir != b.effective().Dir || a.effective().Sum != b.effective().Sum {
			return fmt.Errorf("effective native graph disagrees for %s", name)
		}
	}
	n := simulator[qualSP214NodeModule]
	if n.effective().Dir != nodeRoot || n.Replace == nil || n.Replace.Version != "" {
		return fmt.Errorf("effective node differs from admitted config source")
	}
	common := simulator[qualSP214CommonModule].effective()
	if common.Version != "" {
		return fmt.Errorf("common must be the exact admitted local workspace source")
	}
	if err := qualSP214CheckCommit(common.Dir, commonCommit, true); err != nil {
		return err
	}
	vm := simulator[qualSP214VMModule].effective()
	if vm.Path != qualSP214VMModule || vm.Version != qualSP214VMVersion || vm.Sum == "" || !filepath.IsAbs(vm.Dir) {
		return fmt.Errorf("VM must be the admitted versioned module %s", qualSP214VMVersion)
	}
	return nil
}

// The linker's metadata binds module versions and replacements. Its PC table
// independently binds a workspace module recorded only as (devel) to its actual
// source directory. These checks depend on the admitted immutable build inputs.
func qualSP214CheckCompiledModules(info *debug.BuildInfo, modules map[string]qualSP214Module, hasSource func(string, string) bool) error {
	if info == nil {
		return fmt.Errorf("compiled Go module identity is unavailable")
	}
	for _, name := range qualSP214NativeModules {
		selected, ok := modules[name]
		if !ok {
			return fmt.Errorf("missing selected module %s", name)
		}
		expect := selected.effective()
		var actual *debug.Module
		for _, dep := range info.Deps {
			if dep == nil || dep.Path != name {
				continue
			}
			if actual != nil {
				return fmt.Errorf("duplicate compiled module %s", name)
			}
			actual = dep
		}
		if actual == nil {
			return fmt.Errorf("missing compiled module %s", name)
		}
		if expect.Version == "" && selected.Replace != nil {
			if actual.Replace == nil || actual.Replace.Version != "(devel)" || actual.Replace.Path != expect.Dir || actual.Replace.Sum != "" {
				return fmt.Errorf("compiled replacement differs for %s", name)
			}
		} else if expect.Version == "" {
			if actual.Replace != nil || actual.Version != "(devel)" {
				return fmt.Errorf("compiled workspace module differs for %s", name)
			}
		} else {
			effective := actual
			if actual.Replace != nil {
				effective = actual.Replace
			}
			if effective.Path != expect.Path || effective.Version != expect.Version || effective.Sum != expect.Sum {
				return fmt.Errorf("compiled version or sum differs for %s", name)
			}
		}
		if !hasSource(name, expect.Dir) {
			return fmt.Errorf("compiled source differs for %s", name)
		}
	}
	return nil
}

func qualSP214ReadMappings() ([]byte, error) {
	return os.ReadFile("/proc/self/maps")
}

func qualSP214CheckExecutable(path string, modules map[string]qualSP214Module, readMappings func() ([]byte, error)) (*debug.BuildInfo, error) {
	vm := modules[qualSP214VMModule].effective()
	library := filepath.Join(vm.Dir, "wasmer2", qualSP214VMLibrary)
	return qualSP214CheckExecutableBindings(path, modules, library, os.Getenv("SP214_VM_LIBRARY_SHA256"), readMappings)
}

func qualSP214CheckExecutableBindings(path string, modules map[string]qualSP214Module, library, libraryHash string, readMappings func() ([]byte, error)) (*debug.BuildInfo, error) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("native qualification requires the admitted Linux/amd64 linker inputs")
	}
	for _, key := range []string{"LD_LIBRARY_PATH", "LD_PRELOAD", "LD_AUDIT"} {
		if os.Getenv(key) != "" {
			return nil, fmt.Errorf("unexpected native loader override: %s", key)
		}
	}
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return nil, err
	}
	image, err := elf.Open(path)
	if err != nil {
		return nil, err
	}
	defer image.Close()
	pcln, text := image.Section(".gopclntab"), image.Section(".text")
	if pcln == nil || text == nil {
		return nil, fmt.Errorf("compiled Go source table is unavailable")
	}
	lines, err := pcln.Data()
	if err != nil {
		return nil, err
	}
	symbols, err := gosym.NewTable(nil, gosym.NewLineTable(lines, text.Addr))
	if err != nil {
		return nil, err
	}
	hasSource := func(module, root string) bool {
		anchors := qualSP214SourceAnchors[module]
		if !filepath.IsAbs(root) || len(anchors) == 0 {
			return false
		}
		for suffix, relative := range anchors {
			function := symbols.LookupFunc(module + suffix)
			if function == nil {
				return false
			}
			file, _, _ := symbols.PCToLine(function.Entry)
			if file != filepath.Join(root, relative) {
				return false
			}
		}
		return true
	}
	if readMappings != nil && len(info.Deps) == 0 && info.Path == "github.com/multiversx/mx-chain-simulator-go/pkg/proxy/configs.test" {
		// The pinned Go test linker omits dependency records. Its actual PC
		// table still binds all three physical source roots, including the
		// versioned VM module in the previously admitted offline cache.
		for _, name := range qualSP214NativeModules {
			module, ok := modules[name]
			if !ok || !hasSource(name, module.effective().Dir) {
				return nil, fmt.Errorf("compiled test source differs for %s", name)
			}
		}
	} else {
		if err = qualSP214CheckCompiledModules(info, modules, hasSource); err != nil {
			return nil, err
		}
	}
	fi, err := qualSP214CheckFile(library, libraryHash)
	if err != nil {
		return nil, err
	}
	if err = qualSP214CheckLibraryLink(image, library); err != nil {
		return nil, err
	}
	if readMappings != nil {
		maps, err := readMappings()
		if err != nil {
			return nil, err
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return nil, fmt.Errorf("native library file identity is unavailable")
		}
		if err = qualSP214CheckLibraryMapping(string(maps), library, st.Ino, uint64(st.Dev)); err != nil {
			return nil, err
		}
	}
	return info, nil
}

func qualSP214CheckLibraryLink(image *elf.File, library string) error {
	needed, err := image.ImportedLibraries()
	if err != nil {
		return err
	}
	count := 0
	for _, name := range needed {
		if name == qualSP214VMLibrary {
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("compiled native VM dependency is missing or ambiguous")
	}
	paths, err := image.DynString(elf.DT_RUNPATH)
	if err != nil {
		return err
	}
	for _, path := range paths {
		for _, dir := range strings.Split(path, ":") {
			if !filepath.IsAbs(dir) {
				return fmt.Errorf("nonabsolute native RUNPATH: %q", dir)
			}
			found := filepath.Join(dir, qualSP214VMLibrary)
			_, err := os.Lstat(found)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if found != library {
				return fmt.Errorf("compiled native RUNPATH selects a different library: %s", found)
			}
			return nil
		}
	}
	return fmt.Errorf("compiled native RUNPATH omits the admitted library")
}

func qualSP214CheckLibraryMapping(maps, library string, inode, device uint64) error {
	found := false
	for _, line := range strings.Split(maps, "\n") {
		if !strings.Contains(line, qualSP214VMLibrary) {
			continue
		}
		// Split only the fixed columns. The absolute path may contain spaces.
		fields := strings.Fields(line)
		if len(fields) < 6 {
			return fmt.Errorf("malformed native library mapping")
		}
		major, minor, _ := strings.Cut(fields[3], ":")
		gotMajor, majorErr := strconv.ParseUint(major, 16, 32)
		gotMinor, minorErr := strconv.ParseUint(minor, 16, 32)
		gotInode, err := strconv.ParseUint(fields[4], 10, 64)
		if err != nil || majorErr != nil || minorErr != nil || gotInode != inode ||
			unix.Mkdev(uint32(gotMajor), uint32(gotMinor)) != device || !strings.HasSuffix(line, " "+library) {
			return fmt.Errorf("native mapping differs from admitted VM library: %s", library)
		}
		found = true
	}
	if !found {
		return fmt.Errorf("admitted native VM library is not mapped")
	}
	return nil
}

func TestQualSP214NativeIdentityControls(t *testing.T) {
	t.Run("workspace exact bytes", func(t *testing.T) {
		workspace := filepath.Join(t.TempDir(), "test.work")
		body, sums := []byte("synthetic frozen workspace"), []byte("synthetic frozen checksums")
		require.NoError(t, os.WriteFile(workspace, body, 0600))
		bodyHash, sumHash := fmt.Sprintf("%x", sha256.Sum256(body)), fmt.Sprintf("%x", sha256.Sum256(sums))
		require.NoError(t, qualSP214CheckWorkspace(workspace, bodyHash, "absent"))
		require.NoError(t, os.WriteFile(workspace+".sum", sums, 0600))
		require.NoError(t, qualSP214CheckWorkspace(workspace, bodyHash, sumHash))
		require.Error(t, qualSP214CheckWorkspace(workspace, bodyHash, "absent"))
		require.Error(t, qualSP214CheckWorkspace(workspace, sumHash, sumHash))
		require.Error(t, qualSP214CheckWorkspace(workspace, bodyHash, bodyHash))
	})
	t.Run("compiled node common and VM", func(t *testing.T) {
		newInputs := func() (*debug.BuildInfo, map[string]qualSP214Module) {
			vm := &debug.Module{Path: qualSP214VMModule, Version: qualSP214VMVersion, Sum: "fixture VM sum"}
			return &debug.BuildInfo{Deps: []*debug.Module{
					{Path: qualSP214NodeModule, Replace: &debug.Module{Path: "/fixture/node", Version: "(devel)"}},
					{Path: qualSP214CommonModule, Version: "(devel)"},
					{Path: qualSP214VMModule, Replace: vm},
				}}, map[string]qualSP214Module{
					qualSP214NodeModule:   {Replace: &qualSP214Module{Dir: "/fixture/node"}},
					qualSP214CommonModule: {Dir: "/fixture/common"},
					qualSP214VMModule:     {Path: qualSP214VMModule, Version: qualSP214VMVersion, Sum: "fixture VM sum", Dir: "/fixture/vm"},
				}
		}
		info, modules := newInputs()
		match := func(name, dir string) bool {
			return dir == map[string]string{qualSP214NodeModule: "/fixture/node", qualSP214CommonModule: "/fixture/common", qualSP214VMModule: "/fixture/vm"}[name]
		}
		require.NoError(t, qualSP214CheckCompiledModules(info, modules, match))
		info.Deps[0].Replace.Path = "/fixture/different-node"
		require.ErrorContains(t, qualSP214CheckCompiledModules(info, modules, match), qualSP214NodeModule)
		info, modules = newInputs()
		require.ErrorContains(t, qualSP214CheckCompiledModules(info, modules, func(name, dir string) bool {
			return name != qualSP214CommonModule && match(name, dir)
		}), qualSP214CommonModule)
		info.Deps[2].Replace.Sum = "wrong VM sum"
		require.ErrorContains(t, qualSP214CheckCompiledModules(info, modules, match), qualSP214VMModule)
	})
	t.Run("mapped file identity", func(t *testing.T) {
		path := "/fixture/vm dir/" + qualSP214VMLibrary
		raw := "0001-0002 r-xp 0 00:1a 42 " + path
		require.NoError(t, qualSP214CheckLibraryMapping(raw, path, 42, unix.Mkdev(0, 0x1a)))
		require.Error(t, qualSP214CheckLibraryMapping(raw+" (deleted)", path, 42, unix.Mkdev(0, 0x1a)))
		require.Error(t, qualSP214CheckLibraryMapping(raw, path, 43, unix.Mkdev(0, 0x1a)))
		require.Error(t, qualSP214CheckLibraryMapping(raw, path, 42, unix.Mkdev(0, 0x1b)))
	})
	t.Run("native oracle required", func(t *testing.T) {
		t.Setenv("SP214_CASE_ORACLE", "")
		require.ErrorContains(t, qualSP214CheckCaseOracle(), "missing admitted")
	})
}

func TestQualSP214NativeSelectionControls(t *testing.T) {
	inputs, err := qualSP214AdmitCaseInputs()
	require.NoError(t, err)
	node, err := qualSP214ReadModules(inputs.node, inputs.nodeWork, qualSP214NativeModules...)
	require.NoError(t, err)
	common := os.Getenv("SP214_COMMON_COMMIT")
	require.NoError(t, qualSP214CheckNativeSelection(inputs.node, common, inputs.modules, node))

	t.Run("different node directory", func(t *testing.T) {
		require.ErrorContains(t, qualSP214CheckNativeSelection(t.TempDir(), common, inputs.modules, node),
			"effective node differs from admitted config source")
	})
	t.Run("workspaces disagree", func(t *testing.T) {
		other := qualSP214CopyModules(node)
		vm := other[qualSP214VMModule].effective()
		vm.Dir = t.TempDir()
		other[qualSP214VMModule] = qualSP214Module{Path: qualSP214VMModule, Replace: &vm}
		require.ErrorContains(t, qualSP214CheckNativeSelection(inputs.node, common, inputs.modules, other),
			"effective native graph disagrees for "+qualSP214VMModule)
	})
	t.Run("both workspaces name a different VM version", func(t *testing.T) {
		other := qualSP214CopyModules(inputs.modules)
		vm := other[qualSP214VMModule].effective()
		vm.Version = "v0.0.0"
		other[qualSP214VMModule] = qualSP214Module{Path: qualSP214VMModule, Replace: &vm}
		require.ErrorContains(t, qualSP214CheckNativeSelection(inputs.node, common, other, other),
			"VM must be the admitted versioned module")
	})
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

func qualSP214CopyModules(modules map[string]qualSP214Module) map[string]qualSP214Module {
	result := make(map[string]qualSP214Module, len(modules))
	for name, selected := range modules {
		result[name] = selected
	}
	return result
}
