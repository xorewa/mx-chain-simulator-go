package configs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/dirhash"
)

func TestQualR24SP214QualificationManifestExactRefusals(t *testing.T) {
	f := qualLanetStageFixture(t)
	run := func(info *debug.BuildInfo, raw []byte, target string) error {
		return StageQualificationConfigs(info, raw, digestBytes(raw), f.node, f.proxy, target)
	}
	target := filepath.Join(t.TempDir(), "output")
	control := func(t *testing.T) {
		t.Helper()
		require.NoError(t, run(f.info, []byte(f.manifest), target))
		for _, v := range []struct{ role, want string }{{"node", f.node}, {"proxy", f.proxy}} {
			expected, err := os.ReadFile(filepath.Join(v.want, "config.toml"))
			require.NoError(t, err)
			r24SP214CheckFile(t, filepath.Join(target, v.role, "config.toml"), expected)
		}
		require.NoError(t, os.RemoveAll(target))
	}
	noChanges := func(t *testing.T) {
		t.Helper()
		require.NoDirExists(t, target)
		r24SP214CheckFile(t, filepath.Join(f.node, "config.toml"), []byte("id = 'node'\n"))
		r24SP214CheckFile(t, filepath.Join(f.proxy, "config.toml"), []byte("id = 'proxy'\n"))
	}
	control(t)
	for _, tc := range []struct {
		name string
		raw  []byte
		info *debug.BuildInfo
		want string
	}{
		{"invalid JSON", []byte("{"), f.info, "unexpected EOF"},
		{"unknown field", []byte(strings.TrimSuffix(f.manifest, "}") + `,"unused_ordinary_field":true}`), f.info, `json: unknown field "unused_ordinary_field"`},
		{"no build info", []byte(f.manifest), nil, "missing qualification module identity: github.com/multiversx/mx-chain-go"},
		{"missing node module", []byte(f.manifest), &debug.BuildInfo{Deps: []*debug.Module{f.info.Deps[len(f.info.Deps)-1]}}, "missing compiled module: github.com/multiversx/mx-chain-go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			require.NotPanics(t, func() { err = run(tc.info, tc.raw, target) })
			require.EqualError(t, err, tc.want)
			noChanges(t)
			control(t)
		})
	}
	t.Run("node identity differs while proxy is valid", func(t *testing.T) {
		var pins QualificationConfigManifest
		require.NoError(t, json.Unmarshal([]byte(f.manifest), &pins))
		pins.Node.Version = "v2.0.0"
		raw, err := json.Marshal(pins)
		require.NoError(t, err)
		require.NoError(t, checkQualificationModule(f.info, "github.com/multiversx/mx-chain-proxy-go", pins.Proxy))
		require.EqualError(t, run(f.info, raw, target), "compiled module differs from selected qualification identity: github.com/multiversx/mx-chain-go")
		noChanges(t)
		control(t)
	})
	t.Run("empty subdirectory", func(t *testing.T) {
		empty := filepath.Join(f.node, "empty")
		require.NoError(t, os.Mkdir(empty, 0700))
		// Hash1 identifies files, so adding an empty directory does not change the pin.
		hash, err := dirhash.HashDir(f.node, "", dirhash.Hash1)
		require.NoError(t, err)
		require.Equal(t, f.nodeSum, hash)
		require.EqualError(t, run(f.info, []byte(f.manifest), target), "node configuration: empty qualification config directory")
		noChanges(t)
		require.DirExists(t, empty)
		require.NoError(t, os.Remove(empty))
		control(t)
	})
	t.Run("missing tree", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing")
		var got map[string][]byte
		var err error
		require.NotPanics(t, func() { got, err = readPinnedQualificationTree(missing, f.nodeSum) })
		require.ErrorIs(t, err, os.ErrNotExist)
		var pe *os.PathError
		require.ErrorAs(t, err, &pe)
		require.Equal(t, missing, pe.Path)
		require.Nil(t, got)
		noChanges(t)
		control(t)
	})
}

// Construct a pathname in the test-owned tree of an exact byte length.
// Each individual directory component is well within NAME_MAX.
func r24SP214LongDir(t *testing.T, base string, length int) string {
	t.Helper()
	require.Less(t, len(base), length)
	for len(base) < length {
		n := min(100, length-len(base)-1)
		if n < 1 {
			t.Fatal("cannot construct exact directory length")
		}
		if length-len(base)-1 > 100 && length-len(base)-1-100 == 1 {
			n--
		}
		base = filepath.Join(base, strings.Repeat("d", n))
		require.NoError(t, os.Mkdir(base, 0700))
	}
	require.Len(t, base, length)
	return base
}

func TestQualR24SP214StageOutputFilesystemRefusals(t *testing.T) {
	for _, tc := range []struct {
		name      string
		parentLen int
		member    string
		wantStage string
	}{
		{"role mkdir", 4090, "config.toml", "role"},
		{"member parent mkdir", 4045, strings.Repeat("d", 80) + "/item.toml", "parent"},
		{"member write", 4045, strings.Repeat("m", 80) + ".toml", "write"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := qualLanetStageFixture(t)
			if tc.member != "config.toml" {
				path := filepath.Join(f.node, tc.member)
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
				require.NoError(t, os.WriteFile(path, []byte("ordinary fixture\n"), 0600))
				var pins QualificationConfigManifest
				require.NoError(t, json.Unmarshal([]byte(f.manifest), &pins))
				sum, err := dirhash.HashDir(f.node, "", dirhash.Hash1)
				require.NoError(t, err)
				pins.Node.TreeSum = sum
				raw, err := json.Marshal(pins)
				require.NoError(t, err)
				f.manifest = string(raw)
				f.digest = digestBytes(raw)
			}
			control := filepath.Join(t.TempDir(), "out")
			require.NoError(t, StageQualificationConfigs(f.info, []byte(f.manifest), f.digest, f.node, f.proxy, control))
			require.NoError(t, os.RemoveAll(control))
			parent := r24SP214LongDir(t, t.TempDir(), tc.parentLen)
			target := filepath.Join(parent, "xx")
			require.NoDirExists(t, target)
			err := StageQualificationConfigs(f.info, []byte(f.manifest), f.digest, f.node, f.proxy, target)
			require.ErrorIs(t, err, syscall.ENAMETOOLONG)
			var pe *os.PathError
			require.ErrorAs(t, err, &pe)
			switch tc.wantStage {
			case "role":
				require.Equal(t, "mkdir", pe.Op)
				require.Equal(t, filepath.Join(target, "node"), pe.Path)
			case "parent":
				require.Equal(t, filepath.Join(target, "node", filepath.Dir(tc.member)), pe.Path)
			case "write":
				require.Equal(t, "open", pe.Op)
				require.Equal(t, filepath.Join(target, "node", tc.member), pe.Path)
			}
			require.NoDirExists(t, target)
			entries, e := os.ReadDir(parent)
			require.NoError(t, e)
			require.Empty(t, entries)
			r24SP214CheckFile(t, filepath.Join(f.node, "config.toml"), []byte("id = 'node'\n"))
			r24SP214CheckFile(t, filepath.Join(f.proxy, "config.toml"), []byte("id = 'proxy'\n"))
			require.NoError(t, StageQualificationConfigs(f.info, []byte(f.manifest), f.digest, f.node, f.proxy, control))
		})
	}
}
