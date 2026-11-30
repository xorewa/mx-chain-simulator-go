package configs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/mod/sumdb/dirhash"
)

// Lane T, SP2-14 (owner entry 123): behaviour tests of the error returns of
// checkQualificationOutput and readPinnedQualificationTree with real file
// system fixtures. Each refusal must leave no output and change no input.

type qualLanetStage struct {
	info             *debug.BuildInfo
	manifest, digest string
	node, proxy      string
	nodeSum          string
}

// qualLanetStageFixture builds two valid pinned trees and a manifest that
// admits them, so that a single altered input isolates one refusal.
func qualLanetStageFixture(t *testing.T) qualLanetStage {
	node, proxy := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(node, "config.toml"), []byte("id = 'node'\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(proxy, "config.toml"), []byte("id = 'proxy'\n"), 0600))
	nodeSum, err := dirhash.HashDir(node, "", dirhash.Hash1)
	require.NoError(t, err)
	proxySum, err := dirhash.HashDir(proxy, "", dirhash.Hash1)
	require.NoError(t, err)
	nodePin := QualificationConfigPin{Path: "example.test/node", Version: "v1.0.0", Sum: "h1:synthetic-node", TreeSum: nodeSum}
	proxyPin := QualificationConfigPin{Path: "example.test/proxy", Version: "v1.0.0", Sum: "h1:synthetic-proxy", TreeSum: proxySum}
	info := &debug.BuildInfo{Deps: []*debug.Module{
		{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: nodePin.Path, Version: nodePin.Version, Sum: nodePin.Sum}},
		{Path: "github.com/multiversx/mx-chain-proxy-go", Replace: &debug.Module{Path: proxyPin.Path, Version: proxyPin.Version, Sum: proxyPin.Sum}},
	}}
	raw, err := json.Marshal(QualificationConfigManifest{Node: nodePin, Proxy: proxyPin})
	require.NoError(t, err)
	h := sha256.Sum256(raw)
	return qualLanetStage{info: info, manifest: string(raw), digest: hex.EncodeToString(h[:]), node: node, proxy: proxy, nodeSum: nodeSum}
}

func qualLanetTreeSum(t *testing.T, root string) string {
	sum, err := dirhash.HashDir(root, "", dirhash.Hash1)
	require.NoError(t, err)
	return sum
}

// Without a working directory a relative path cannot be made absolute, so the
// containment check cannot be decided and must refuse (L133–135 for the
// output's parent, L142–144 for a pinned source). Nothing may be created.
func TestQualLanetQualificationOutputWithoutWorkingDirectory(t *testing.T) {
	f := qualLanetStageFixture(t)
	gone := filepath.Join(t.TempDir(), "removed-cwd")
	require.NoError(t, os.Mkdir(gone, 0700))
	t.Chdir(gone)
	require.NoError(t, os.Remove(gone))

	t.Run("relative output parent", func(t *testing.T) {
		err := checkQualificationOutput(f.node, f.proxy, "qualification")
		require.Error(t, err)
		require.True(t, errors.Is(err, syscall.ENOENT), "getwd failure expected, got %v", err)
		require.NotContains(t, err.Error(), "must not change a pinned input tree")
		err = StageQualificationConfigs(f.info, []byte(f.manifest), f.digest, f.node, f.proxy, "qualification")
		require.True(t, errors.Is(err, syscall.ENOENT), "staging must refuse before creating output, got %v", err)
	})
	t.Run("relative pinned source", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "qualification")
		err := checkQualificationOutput(".", f.proxy, target)
		require.Error(t, err)
		require.True(t, errors.Is(err, syscall.ENOENT), "getwd failure expected, got %v", err)
		require.NoDirExists(t, target)
	})
	require.Equal(t, f.nodeSum, qualLanetTreeSum(t, f.node), "pinned input unchanged")
}

// Only regular files under directories are admitted (L177–179). A symlink, a
// FIFO and a name with a newline are each refused by the tree reader, the
// refusal ends the walk (L193–195), and staging creates no output.
func TestQualLanetQualificationTreeUnsupportedMembers(t *testing.T) {
	for _, member := range []string{"symlink", "fifo", "newline"} {
		t.Run(member, func(t *testing.T) {
			f := qualLanetStageFixture(t)
			switch member {
			case "symlink":
				require.NoError(t, os.Symlink(filepath.Join(f.node, "config.toml"), filepath.Join(f.node, "link.toml")))
			case "fifo":
				require.NoError(t, syscall.Mkfifo(filepath.Join(f.node, "pipe"), 0600))
			case "newline":
				require.NoError(t, os.WriteFile(filepath.Join(f.node, "two\nlines.toml"), []byte("x = 1\n"), 0600))
			}
			_, err := readPinnedQualificationTree(f.node, f.nodeSum)
			require.EqualError(t, err, "unsupported qualification config member")
			target := filepath.Join(t.TempDir(), "qualification")
			err = StageQualificationConfigs(f.info, []byte(f.manifest), f.digest, f.node, f.proxy, target)
			require.ErrorContains(t, err, "node configuration: unsupported qualification config member")
			require.NoDirExists(t, target)
		})
	}
}

// A directory the walk cannot list ends the read with the walk's own error
// (L165–167). The fixture nests directories past the system path limit, so
// listing the deepest one fails with ENAMETOOLONG for every user, root included.
func TestQualLanetQualificationTreeWalkError(t *testing.T) {
	f := qualLanetStageFixture(t)
	root, err := os.OpenRoot(f.node)
	require.NoError(t, err)
	defer root.Close()
	component := strings.Repeat("d", 250)
	rel := ""
	for i := 0; i < 20; i++ { // 20 × 251 bytes > PATH_MAX (4096)
		rel = filepath.Join(rel, component)
		require.NoError(t, root.Mkdir(rel, 0700))
	}
	require.NoError(t, root.WriteFile(filepath.Join(rel, "deep.toml"), []byte("x = 1\n"), 0600))
	_, err = readPinnedQualificationTree(f.node, f.nodeSum)
	require.Error(t, err)
	require.True(t, errors.Is(err, syscall.ENAMETOOLONG), "walk error expected, got %v", err)
	target := filepath.Join(t.TempDir(), "qualification")
	err = StageQualificationConfigs(f.info, []byte(f.manifest), f.digest, f.node, f.proxy, target)
	require.True(t, errors.Is(err, syscall.ENAMETOOLONG), "staging must return the walk error, got %v", err)
	require.NoDirExists(t, target)
}

// A member the reader may not open ends the read with the open error
// (L181–183, and L165–167 for an unlistable directory). Permission bits do not
// bind root or a user-namespace root, so these run only for an ordinary user.
func TestQualLanetQualificationTreeUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission bits do not bind uid 0 (including a mapped root); run as an ordinary user")
	}
	t.Run("unreadable file", func(t *testing.T) {
		f := qualLanetStageFixture(t)
		name := filepath.Join(f.node, "config.toml")
		require.NoError(t, os.Chmod(name, 0))
		t.Cleanup(func() { _ = os.Chmod(name, 0600) })
		_, err := readPinnedQualificationTree(f.node, f.nodeSum)
		require.True(t, errors.Is(err, os.ErrPermission), "read refusal expected, got %v", err)
		target := filepath.Join(t.TempDir(), "qualification")
		err = StageQualificationConfigs(f.info, []byte(f.manifest), f.digest, f.node, f.proxy, target)
		require.True(t, errors.Is(err, os.ErrPermission), "staging must return the read error, got %v", err)
		require.NoDirExists(t, target)
	})
	t.Run("unlistable directory", func(t *testing.T) {
		f := qualLanetStageFixture(t)
		dir := filepath.Join(f.node, "nested")
		require.NoError(t, os.Mkdir(dir, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "inner.toml"), []byte("x = 1\n"), 0600))
		require.NoError(t, os.Chmod(dir, 0))
		t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
		_, err := readPinnedQualificationTree(f.node, f.nodeSum)
		require.True(t, errors.Is(err, os.ErrPermission), "walk refusal expected, got %v", err)
	})
}
