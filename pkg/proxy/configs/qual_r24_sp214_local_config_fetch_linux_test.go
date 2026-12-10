package configs

import (
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/multiversx/mx-chain-go/common"
	configgit "github.com/multiversx/mx-chain-simulator-go/pkg/proxy/configs/git"
	"github.com/stretchr/testify/require"
)

// FA-02/UQ-06 ordinary, local-only fixture: exercise the actual clone, checkout,
// publish and typed config readers, not an authenticated compiled-module record.
func TestQualR24SP214LocalRepositoryConfigurationFetch(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repository")
	scratch := filepath.Join(root, "scratch")
	require.NoError(t, os.Mkdir(repo, 0700))
	require.NoError(t, os.Mkdir(scratch, 0700))
	t.Setenv("TMPDIR", scratch)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")

	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		return strings.TrimSpace(string(out))
	}
	runGit("init", "--quiet")
	nodePath := filepath.Join(repo, "cmd", "node", "config", "config.toml")
	proxyPath := filepath.Join(repo, "cmd", "proxy", "config", "config.toml")
	require.NoError(t, os.MkdirAll(filepath.Dir(nodePath), 0700))
	require.NoError(t, os.MkdirAll(filepath.Dir(proxyPath), 0700))
	node := []byte("[Hasher]\nType = \"sha256\"\n")
	proxy := []byte("[GeneralSettings]\nServerPort = 1234\n")
	commit := func(nodeBytes, proxyBytes []byte) {
		t.Helper()
		require.NoError(t, os.WriteFile(nodePath, nodeBytes, 0600))
		require.NoError(t, os.WriteFile(proxyPath, proxyBytes, 0600))
		runGit("add", "cmd")
		runGit("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "ordinary configuration fixture")
	}
	commit(node, proxy)
	runGit("tag", "v0.0.1")
	selected := runGit("rev-parse", "HEAD")
	headNode := []byte("[Hasher]\nType = \"blake2b\"\n")
	headProxy := []byte("[GeneralSettings]\nServerPort = 4321\n")
	commit(headNode, headProxy)
	head := runGit("rev-parse", "HEAD")
	require.NotEqual(t, selected, head)

	repoURL := (&url.URL{Scheme: "file", Path: repo}).String()
	fetcher, err := NewConfigsFetcher(repoURL, repoURL, configgit.NewGitFetcher())
	require.NoError(t, err)
	info := &debug.BuildInfo{Deps: []*debug.Module{{Path: repoURL, Version: "v0.0.1"}}}
	checkSource := func() {
		t.Helper()
		require.Equal(t, head, runGit("rev-parse", "HEAD"))
		require.Equal(t, selected, runGit("rev-parse", "v0.0.1"))
		require.Empty(t, runGit("status", "--porcelain"))
		r24SP214CheckFile(t, nodePath, headNode)
		r24SP214CheckFile(t, proxyPath, headProxy)
	}
	checkScratch := func() {
		t.Helper()
		entries, err := os.ReadDir(scratch)
		require.NoError(t, err)
		require.Empty(t, entries, "the fetch must release its owned checkout")
	}
	control := func(name string) {
		t.Helper()
		nodeTarget := filepath.Join(root, name+"-node")
		proxyTarget := filepath.Join(root, name+"-proxy")
		require.NoError(t, fetcher.FetchNodeConfigs(info, nodeTarget))
		require.NoError(t, fetcher.FetchProxyConfigs(info, proxyTarget))
		r24SP214CheckFile(t, filepath.Join(nodeTarget, "config.toml"), node)
		r24SP214CheckFile(t, filepath.Join(proxyTarget, "config.toml"), proxy)
		n, err := common.LoadMainConfig(filepath.Join(nodeTarget, "config.toml"))
		require.NoError(t, err)
		require.Equal(t, "sha256", n.Hasher.Type)
		p, err := loadProxyMainConfig(filepath.Join(proxyTarget, "config.toml"))
		require.NoError(t, err)
		require.EqualValues(t, 1234, p.GeneralSettings.ServerPort)
		checkScratch()
		checkSource()
	}
	control("before")

	// No clone can begin when the ordinary temporary directory is unavailable.
	missing := filepath.Join(root, "missing-scratch")
	t.Setenv("TMPDIR", missing)
	target := filepath.Join(root, "refused")
	err = fetcher.FetchNodeConfigs(info, target)
	require.ErrorIs(t, err, os.ErrNotExist)
	var pathErr *os.PathError
	require.ErrorAs(t, err, &pathErr)
	// MkdirTemp reports Stat(dir) when the temporary parent is absent.
	require.Equal(t, "stat", pathErr.Op)
	require.Equal(t, missing, pathErr.Path)
	require.NoDirExists(t, target)
	require.NoDirExists(t, missing)
	checkScratch()
	checkSource()
	t.Setenv("TMPDIR", scratch)
	control("after")
}

func r24SP214CheckFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestQualR24SP214PublishDirectoryCreationRefusals(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	require.NoError(t, os.Mkdir(source, 0700))
	body := []byte("label = \"ordinary fixture\"\n")
	file := filepath.Join(source, "config.toml")
	require.NoError(t, os.WriteFile(file, body, 0600))
	control := func(target string) {
		t.Helper()
		require.NoError(t, publishConfigFolder(source, target))
		r24SP214CheckFile(t, filepath.Join(target, "config.toml"), body)
		r24SP214CheckFile(t, file, body)
	}
	control(filepath.Join(root, "before"))

	parent := filepath.Join(root, "not-directory")
	marker := []byte("unchanged ordinary file")
	require.NoError(t, os.WriteFile(parent, marker, 0600))
	err := publishConfigFolder(source, filepath.Join(parent, "config"))
	require.ErrorIs(t, err, syscall.ENOTDIR)
	var parentErr *os.PathError
	require.ErrorAs(t, err, &parentErr)
	require.Equal(t, "mkdir", parentErr.Op)
	require.Equal(t, parent, parentErr.Path)
	r24SP214CheckFile(t, parent, marker)
	r24SP214CheckFile(t, file, body)

	// Existing Linux directory name fits PATH_MAX; an appended temporary
	// staging basename does not. No permission tricks or privileged setup.
	long := root
	for len(long) < 4080 {
		n := min(100, 4080-len(long)-1)
		if n == 0 {
			break
		}
		long = filepath.Join(long, strings.Repeat("d", n))
		require.NoError(t, os.Mkdir(long, 0700))
	}
	target := filepath.Join(long, "x")
	err = publishConfigFolder(source, target)
	require.ErrorIs(t, err, syscall.ENAMETOOLONG)
	var pathErr *os.PathError
	require.ErrorAs(t, err, &pathErr)
	require.Equal(t, "mkdir", pathErr.Op)
	require.Equal(t, long, filepath.Dir(pathErr.Path))
	require.NoDirExists(t, target)
	entries, err := os.ReadDir(long)
	require.NoError(t, err)
	require.Empty(t, entries)
	r24SP214CheckFile(t, file, body)
	control(filepath.Join(root, "after"))
}

// Copying a local stream can finish after its input directory has been moved.
// An unavailable source metadata read must refuse without publishing a target.
func TestQualR24SP214PublishSourceUnavailableAfterCopy(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	require.NoError(t, os.Mkdir(source, 0700))
	marker := []byte("ordinary fixture")
	require.NoError(t, os.WriteFile(filepath.Join(source, "a-marker"), marker, 0600))
	pipe := filepath.Join(source, "z-stream")
	require.NoError(t, syscall.Mkfifo(pipe, 0600))
	stream := []byte("ordinary streamed bytes")
	before, err := os.Lstat(pipe)
	require.NoError(t, err)

	// The open writer synchronizes with the actual blocking input reader.
	// No sleep-based ordering of the move and the final source stat is needed.
	run := func(target string, beforeClose func()) error {
		t.Helper()
		type copyResult struct {
			err             error
			unexpectedPanic any
		}
		done := make(chan copyResult, 1)
		go func() {
			var result copyResult
			defer func() { result.unexpectedPanic = recover(); done <- result }()
			result.err = publishConfigFolder(source, target)
		}()
		deadline := time.Now().Add(5 * time.Second)
		var writer *os.File
		for {
			writer, err = os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0600)
			if err == nil {
				break
			}
			require.ErrorIs(t, err, syscall.ENXIO)
			select {
			case early := <-done:
				t.Fatalf("copy returned before opening stream: %v", early)
			default:
			}
			require.True(t, time.Now().Before(deadline), "copy did not open stream")
			time.Sleep(time.Millisecond)
		}
		defer writer.Close()
		if beforeClose != nil {
			beforeClose()
		}
		_, err = writer.Write(stream)
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		select {
		case result := <-done:
			require.Nil(t, result.unexpectedPanic, "source stat failure must return, not panic")
			return result.err
		case <-time.After(5 * time.Second):
			t.Fatal("copy did not finish after closing stream")
			return errors.New("test timeout")
		}
	}
	control := func(target string) {
		t.Helper()
		require.NoError(t, run(target, nil))
		r24SP214CheckFile(t, filepath.Join(target, "a-marker"), marker)
		r24SP214CheckFile(t, filepath.Join(target, "z-stream"), stream)
	}
	control(filepath.Join(root, "before"))
	moved := filepath.Join(root, "moved")
	target := filepath.Join(root, "refused")
	err = run(target, func() { require.NoError(t, os.Rename(source, moved)) })
	require.ErrorIs(t, err, os.ErrNotExist)
	var pathErr *os.PathError
	require.ErrorAs(t, err, &pathErr)
	require.Equal(t, "stat", pathErr.Op)
	require.Equal(t, source, pathErr.Path)
	require.NoDirExists(t, target)
	require.NoDirExists(t, source)
	r24SP214CheckFile(t, filepath.Join(moved, "a-marker"), marker)
	after, err := os.Lstat(filepath.Join(moved, "z-stream"))
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after))
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	for _, entry := range entries {
		require.False(t, strings.HasPrefix(entry.Name(), ".mx-chain-configs-"), "no partial staging output")
	}
	require.NoError(t, os.Rename(moved, source))
	control(filepath.Join(root, "after"))
}
