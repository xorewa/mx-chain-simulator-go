package configs

import (
	"errors"
	"os"
	"path"
	"runtime/debug"
	"testing"

	"github.com/multiversx/mx-chain-simulator-go/testscommon"
	"github.com/stretchr/testify/require"
)

const (
	mxNodeRepo  = "https://github.com/multiversx/mx-chain-go"
	mxProxyRepo = "https://github.com/multiversx/mx-chain-proxy-go"
)

var expectedErr = errors.New("expected error")

func TestConfigsFetcher(t *testing.T) {
	t.Run("FetchProxyConfigs dir already exists should early exit", func(t *testing.T) {
		cf, _ := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
			CloneCalled: func(r, d string) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		})

		err := cf.FetchProxyConfigs(&debug.BuildInfo{
			Deps: []*debug.Module{
				{
					Path:    "github.com/multiversx/mx-chain-proxy-go",
					Version: "v1.1.41",
				},
			},
		}, t.TempDir()) // directory already exists
		require.Nil(t, err)
	})
	t.Run("FetchProxyConfigs Clone error should error", func(t *testing.T) {
		dir := path.Join(t.TempDir(), "shouldWorkTest")
		cf, _ := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
			CloneCalled: func(r, d string) error {
				return expectedErr
			},
		})

		err := cf.FetchProxyConfigs(&debug.BuildInfo{
			Deps: []*debug.Module{
				{
					Path:    "github.com/multiversx/mx-chain-proxy-go",
					Version: "v1.1.41",
				},
			},
		}, dir)
		require.Equal(t, expectedErr, err)
	})
	t.Run("FetchProxyConfigs Checkout error should error", func(t *testing.T) {
		dir := path.Join(t.TempDir(), "shouldWorkTest")
		cf, _ := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
			CheckoutCalled: func(repoDir string, commitHashOrBranch string) error {
				return expectedErr
			},
		})

		err := cf.FetchProxyConfigs(&debug.BuildInfo{
			Deps: []*debug.Module{
				{
					Path:    "github.com/multiversx/mx-chain-proxy-go",
					Version: "v1.1.41",
				},
			},
		}, dir)
		require.Equal(t, expectedErr, err)
	})
	t.Run("FetchProxyConfigs errors while copying should error", func(t *testing.T) {
		dir := path.Join(t.TempDir(), "shouldWorkTest")
		cf, _ := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
			CloneCalled: func(r, d string) error {
				return nil
			},
		})

		err := cf.FetchProxyConfigs(&debug.BuildInfo{
			Deps: []*debug.Module{
				{
					Path:    "github.com/multiversx/mx-chain-go",
					Version: "v1.6.4-0.20231113110318-c71f3fc323f4",
				},
				{
					Path:    "github.com/multiversx/mx-chain-proxy-go",
					Version: "v1.1.41",
				},
			},
		}, dir)
		require.Error(t, err)
	})
	t.Run("FetchProxyConfigs should work", func(t *testing.T) {
		dir := path.Join(t.TempDir(), "shouldWorkTest")
		configBytes := []byte("[GeneralSettings]\n")
		var clonedDir string
		var checkedOut bool
		cf, _ := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
			CloneCalled: func(r, d string) error {
				require.Equal(t, mxProxyRepo, r)
				clonedDir = d
				configDir := path.Join(d, "cmd/proxy/config")
				require.NoError(t, os.MkdirAll(configDir, os.ModePerm))
				return os.WriteFile(path.Join(configDir, "config.toml"), configBytes, 0600)
			},
			CheckoutCalled: func(repoDir, revision string) error {
				require.NotEmpty(t, clonedDir)
				require.Equal(t, clonedDir, repoDir)
				require.Equal(t, "v1.1.41", revision)
				checkedOut = true
				return nil
			},
		})

		err := cf.FetchProxyConfigs(&debug.BuildInfo{
			Deps: []*debug.Module{
				{
					Path:    "github.com/multiversx/mx-chain-go",
					Version: "v1.6.4-0.20231113110318-c71f3fc323f4",
				},
				{
					Path:    "github.com/multiversx/mx-chain-proxy-go",
					Version: "v1.1.41",
				},
			},
		}, dir)
		require.Nil(t, err)
		require.True(t, checkedOut)
		actual, err := os.ReadFile(path.Join(dir, "config.toml"))
		require.NoError(t, err)
		require.Equal(t, configBytes, actual)
	})
	t.Run("FetchNodeConfigs dir already exists should early exit", func(t *testing.T) {
		cf, _ := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
			CloneCalled: func(r, d string) error {
				require.Fail(t, "should have not been called")
				return nil
			},
		})

		err := cf.FetchNodeConfigs(&debug.BuildInfo{
			Deps: []*debug.Module{
				{
					Path:    "github.com/multiversx/mx-chain-go",
					Version: "v1.6.4-0.20231113110318-c71f3fc323f4",
				},
			},
		}, t.TempDir()) // directory already exists
		require.Nil(t, err)
	})
	t.Run("FetchNodeConfigs should work", func(t *testing.T) {
		dir := path.Join(t.TempDir(), "shouldWorkTest")
		configBytes := []byte("[Hasher]\nType = \"sha256\"\n")
		var clonedDir string
		var checkedOut bool
		cf, _ := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
			CloneCalled: func(r, d string) error {
				require.Equal(t, mxNodeRepo, r)
				clonedDir = d
				configDir := path.Join(d, "cmd/node/config")
				require.NoError(t, os.MkdirAll(configDir, os.ModePerm))
				return os.WriteFile(path.Join(configDir, "config.toml"), configBytes, 0600)
			},
			CheckoutCalled: func(repoDir, revision string) error {
				require.NotEmpty(t, clonedDir)
				require.Equal(t, clonedDir, repoDir)
				require.Equal(t, "c71f3fc323f4", revision)
				checkedOut = true
				return nil
			},
		})

		err := cf.FetchNodeConfigs(&debug.BuildInfo{
			Deps: []*debug.Module{
				{
					Path:    "github.com/multiversx/mx-chain-go",
					Version: "v1.6.4-0.20231113110318-c71f3fc323f4",
				},
				{
					Path:    "github.com/multiversx/mx-chain-proxy-go",
					Version: "v1.1.41",
				},
			},
		}, dir)
		require.Nil(t, err)
		require.True(t, checkedOut)
		actual, err := os.ReadFile(path.Join(dir, "config.toml"))
		require.NoError(t, err)
		require.Equal(t, configBytes, actual)
	})
}
