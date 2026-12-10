package configs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-simulator-go/testscommon"
	"github.com/stretchr/testify/require"
)

func TestQualR24SP214FetcherExactInputRefusals(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "config")
	source := t.TempDir()
	file := filepath.Join(source, "cmd", "node", "config", "config.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0700))
	body := []byte("label = 'fixture'\n")
	require.NoError(t, os.WriteFile(file, body, 0600))
	f, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
		CloneCalled: func(string, string) error {
			t.Error("local inputs must not fetch")
			return errors.New("unexpected clone")
		},
	})
	require.NoError(t, err)
	control := func() {
		t.Helper()
		info := &debug.BuildInfo{Deps: []*debug.Module{{Path: "github.com/multiversx/mx-chain-go", Replace: &debug.Module{Path: source}}}}
		require.NoError(t, f.FetchNodeConfigs(info, target))
		r24SP214CheckFile(t, filepath.Join(target, "config.toml"), body)
		require.NoError(t, os.RemoveAll(target))
	}
	control()
	require.NotPanics(t, func() { err = f.FetchNodeConfigs(nil, target) })
	require.EqualError(t, err, "missing build information for "+mxNodeRepo)
	require.NoDirExists(t, target)
	r24SP214CheckFile(t, file, body)
	control()
	invalid := filepath.Join(root, "file")
	require.NoError(t, os.WriteFile(invalid, body, 0600))
	var exists bool
	require.NotPanics(t, func() { exists, err = folderExists(filepath.Join(invalid, "config")) })
	require.False(t, exists)
	require.ErrorIs(t, err, syscall.ENOTDIR)
	var pe *os.PathError
	require.ErrorAs(t, err, &pe)
	require.Equal(t, "stat", pe.Op)
	require.Equal(t, filepath.Join(invalid, "config"), pe.Path)
	r24SP214CheckFile(t, invalid, body)
	r24SP214CheckFile(t, file, body)
	control()
}

func TestQualR24SP214FetchCleanupErrorRetained(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires an ordinary uid for the Unix permission refusal")
	}
	scratch := t.TempDir()
	t.Setenv("TMPDIR", scratch)
	fault := errors.New("ordinary clone failed")
	var owned, blocked string
	denyCleanup := false
	f, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
		CloneCalled: func(_, dir string) error {
			owned = dir
			blocked = filepath.Join(dir, "restricted")
			require.NoError(t, os.Mkdir(blocked, 0700))
			require.NoError(t, os.WriteFile(filepath.Join(blocked, "marker"), []byte("ordinary fixture"), 0600))
			if denyCleanup {
				require.NoError(t, os.Chmod(blocked, 0))
			}
			return fault
		},
	})
	require.NoError(t, err)
	target := filepath.Join(t.TempDir(), "out")
	run := func() error { return f.fetchConfigFolder(mxNodeRepo, "v1.0.0", target, appNode) }
	require.ErrorIs(t, run(), fault)
	require.NoDirExists(t, owned)
	require.NoDirExists(t, target)
	denyCleanup = true
	err = run()
	t.Cleanup(func() { _ = os.Chmod(blocked, 0700); _ = os.RemoveAll(owned) })
	require.ErrorIs(t, err, fault)
	require.ErrorIs(t, err, os.ErrPermission)
	var pe *os.PathError
	require.ErrorAs(t, err, &pe)
	require.Contains(t, pe.Path, "restricted")
	require.NoDirExists(t, target)
	require.NoError(t, os.Chmod(blocked, 0700))
	r24SP214CheckFile(t, filepath.Join(blocked, "marker"), []byte("ordinary fixture"))
	require.NoError(t, os.RemoveAll(owned))
	denyCleanup = false
	require.ErrorIs(t, run(), fault)
	require.NoDirExists(t, owned)
	require.NoDirExists(t, target)
}

// A local stream blocks the ordinary copy until its reader and destination
// are established. Remove the staged pathname by moving the test-owned
// directory, so the subsequent Chmod returns its own ENOENT.
func TestQualR24SP214PublishStagingChmodRefusal(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	require.NoError(t, os.Mkdir(source, 0700))
	fifo := filepath.Join(source, "stream")
	require.NoError(t, syscall.Mkfifo(fifo, 0600))
	body := []byte("ordinary fixture bytes")
	run := func(t *testing.T, target string, unavailable bool) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- publishConfigFolder(source, target) }()
		deadline := time.Now().Add(5 * time.Second)
		var writer *os.File
		for {
			var err error
			writer, err = os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0600)
			if err == nil {
				break
			}
			require.ErrorIs(t, err, syscall.ENXIO)
			require.True(t, time.Now().Before(deadline))
			time.Sleep(time.Millisecond)
		}
		defer writer.Close()
		var stage, moved string
		if unavailable {
			for {
				entries, err := os.ReadDir(root)
				require.NoError(t, err)
				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), ".mx-chain-configs-") {
						candidate := filepath.Join(root, entry.Name())
						if _, err = os.Stat(filepath.Join(candidate, "stream")); err == nil {
							stage = candidate
							break
						}
					}
				}
				if stage != "" {
					break
				}
				require.True(t, time.Now().Before(deadline))
				time.Sleep(time.Millisecond)
			}
			moved = filepath.Join(root, "moved-stage")
			require.NoError(t, os.Rename(stage, moved))
		}
		_, err := writer.Write(body)
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		select {
		case err := <-done:
			if unavailable {
				require.ErrorIs(t, err, os.ErrNotExist)
				var pe *os.PathError
				require.ErrorAs(t, err, &pe)
				require.Equal(t, "chmod", pe.Op)
				require.Equal(t, stage, pe.Path)
				require.NoDirExists(t, target)
				r24SP214CheckFile(t, filepath.Join(moved, "stream"), body)
				require.NoError(t, os.RemoveAll(moved))
			} else {
				require.NoError(t, err)
				r24SP214CheckFile(t, filepath.Join(target, "stream"), body)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("ordinary copy did not return")
		}
	}
	run(t, filepath.Join(root, "before"), false)
	run(t, filepath.Join(root, "refused"), true)
	run(t, filepath.Join(root, "after"), false)
	info, err := os.Lstat(fifo)
	require.NoError(t, err)
	require.NotZero(t, info.Mode()&os.ModeNamedPipe)
}
