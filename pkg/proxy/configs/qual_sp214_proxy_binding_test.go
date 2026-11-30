//go:build drwa_qualification

package configs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/multiversx/mx-chain-simulator-go/pkg/proxy/configs/git"
	"github.com/multiversx/mx-chain-simulator-go/testscommon"
	"github.com/stretchr/testify/require"
)

const (
	qualSP214ProxyModule = "github.com/multiversx/mx-chain-proxy-go"
	qualSP214ProxyConfig = "cmd/proxy/config"
)

type qualSP214ProxySource struct {
	root, commit string
	module       qualSP214Module
}

func qualSP214AdmitProxySource(inputs qualSP214CaseInputs) (qualSP214ProxySource, error) {
	proxy := qualSP214ProxySource{root: os.Getenv("SP214_PROXY_SOURCE"), commit: os.Getenv("SP214_PROXY_COMMIT")}
	if err := qualSP214CheckCommit(proxy.root, proxy.commit, true); err != nil {
		return proxy, err
	}
	modules, err := qualSP214ReadModules(inputs.simulator, inputs.simWork, qualSP214ProxyModule)
	if err != nil {
		return proxy, err
	}
	selected, ok := modules[qualSP214ProxyModule]
	if !ok || selected.Replace != nil || selected.Version == "" || selected.Sum == "" || !filepath.IsAbs(selected.Dir) {
		return proxy, fmt.Errorf("missing admitted versioned proxy module")
	}
	proxy.module = selected
	// Git is the expected tree. Independently compare the versioned Go module
	// used by the build instead of taking expected bytes from the fetch output.
	if err := proxy.admitConfigs(filepath.Join(selected.Dir, qualSP214ProxyConfig)); err != nil {
		return proxy, fmt.Errorf("compiled proxy module configuration: %w", err)
	}
	return proxy, nil
}

func (p qualSP214ProxySource) admitCompiled(info *debug.BuildInfo) error {
	if info == nil {
		return fmt.Errorf("compiled proxy dependency information is unavailable")
	}
	var actual *debug.Module
	for _, dep := range info.Deps {
		if dep == nil || dep.Path != qualSP214ProxyModule {
			continue
		}
		if actual != nil {
			return fmt.Errorf("ambiguous compiled proxy dependency")
		}
		actual = dep
	}
	if actual == nil || actual.Replace != nil || actual.Version != p.module.Version || actual.Sum != p.module.Sum {
		return fmt.Errorf("compiled proxy dependency does not match the admitted module")
	}
	return nil
}

func (p qualSP214ProxySource) admitConfigs(target string) error {
	return qualSP214AdmitTrackedConfigs(p.root, p.commit, qualSP214ProxyConfig, target)
}

func (p qualSP214ProxySource) fetchOffline(target string) error {
	// Keep the production clone, checkout and publish mechanisms. Only the
	// transport and release ref are mapped to already-pinned local objects.
	gitFetcher := git.NewGitFetcher()
	fetcher, err := NewConfigsFetcher(mxNodeRepo, mxProxyRepo, &testscommon.GitFetcherStub{
		CloneCalled: func(repo, destination string) error {
			if repo != mxProxyRepo {
				return fmt.Errorf("unexpected proxy repository %s", repo)
			}
			return gitFetcher.Clone(p.root, destination)
		},
		CheckoutCalled: func(root, version string) error {
			if version != p.module.Version {
				return fmt.Errorf("unexpected proxy release %s", version)
			}
			return gitFetcher.Checkout(root, p.commit)
		},
	})
	if err != nil {
		return err
	}
	return fetcher.FetchProxyConfigs(&debug.BuildInfo{Deps: []*debug.Module{
		{Path: p.module.Path, Version: p.module.Version, Sum: p.module.Sum},
	}}, target)
}

func TestQualSP214ProxyConfigurationBinding(t *testing.T) {
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	inputs, err := qualSP214AdmitCaseInputs()
	require.NoError(t, err)
	proxy, err := qualSP214AdmitProxySource(inputs)
	require.NoError(t, err)
	t.Run("compiled proxy identity", func(t *testing.T) {
		dep := &debug.Module{Path: proxy.module.Path, Version: proxy.module.Version, Sum: proxy.module.Sum}
		info := &debug.BuildInfo{Deps: []*debug.Module{dep}}
		require.NoError(t, proxy.admitCompiled(info))
		require.ErrorContains(t, proxy.admitCompiled(nil), "information is unavailable")
		info.Deps = append(info.Deps, dep)
		require.ErrorContains(t, proxy.admitCompiled(info), "ambiguous")
		info.Deps = info.Deps[:1]
		dep.Replace = &debug.Module{Path: t.TempDir(), Version: "(devel)"}
		require.ErrorContains(t, proxy.admitCompiled(info), "does not match")
		dep.Replace = nil
		dep.Version = "v0.0.0"
		require.ErrorContains(t, proxy.admitCompiled(info), "does not match")
		dep.Version = proxy.module.Version
		dep.Sum = ""
		require.ErrorContains(t, proxy.admitCompiled(info), "does not match")
		info.Deps = nil
		require.ErrorContains(t, proxy.admitCompiled(info), "does not match")
	})
	t.Run("unselected proxy source", func(t *testing.T) {
		t.Setenv("SP214_PROXY_COMMIT", inputs.pin)
		_, err := qualSP214AdmitProxySource(inputs)
		require.ErrorContains(t, err, "source identity changed")
	})
	t.Run("local clone through the normal fetcher", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "proxy config")
		require.NoError(t, proxy.fetchOffline(target))
		require.NoError(t, proxy.admitConfigs(target))
		output, err := CreateProxyConfigs(ArgsProxyConfigs{TemDir: t.TempDir(), PathToProxyConfig: target})
		require.NoError(t, err)
		require.True(t, output.Config.GeneralSettings.AllowEntireTxPoolFetch)
		body, err := os.ReadFile(filepath.Join(target, "config.toml"))
		require.NoError(t, err)
		loaded, err := os.ReadFile(filepath.Join(output.PathToTempConfig, "config.toml"))
		require.NoError(t, err)
		require.True(t, bytes.Equal(body, loaded), "proxy config consumed by the native loader")
		require.NoError(t, os.WriteFile(filepath.Join(target, "config.toml"), []byte("# unrelated configuration\n"), 0600))
		require.NoError(t, proxy.fetchOffline(target), "legacy existing-directory behaviour")
		require.ErrorContains(t, proxy.admitConfigs(target), "config differs from pinned compiled source")
	})
}
